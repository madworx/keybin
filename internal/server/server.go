package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/madworx/keybin/internal"
	"github.com/madworx/keybin/internal/crypto"
	"github.com/madworx/keybin/internal/metrics"
	"github.com/madworx/keybin/internal/storage"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Options holds the optional settings of a Server.
type Options struct {
	// Debug enables the /debug/ endpoints. Only for development use.
	Debug bool
	// MaxUploadSize is the maximum size in bytes of an uploaded data file.
	// Zero means no limit.
	MaxUploadSize int64
	// TransferTimeout is the maximum time a data file upload or download
	// may take. Zero means no limit.
	TransferTimeout time.Duration
	// TLSCertFile and TLSKeyFile enable HTTPS when both are set.
	TLSCertFile string
	TLSKeyFile  string
	// MetricsBind is the address of a separate listener for the Prometheus
	// metrics. When empty, the metrics are served at /metrics by the main
	// listener, where anyone who can reach the server can read them.
	MetricsBind string
	// NoMetrics turns off serving the Prometheus metrics.
	NoMetrics bool
	// KeyToken, when set, must be given by whoever uploads a public key.
	// Without it, anyone who can reach the server can use its storage.
	KeyToken string
	// RequireEncryptedData rejects data files that are not OpenPGP messages
	// encrypted for the uploaded key.
	RequireEncryptedData bool
	// WriteOnce rejects data files for keys that already have one, instead
	// of replacing it. The storage must be set up to enforce the same.
	WriteOnce bool
	// UploadBytesPerDay is the number of bytes of data files a single client
	// may upload per day. Zero means no limit.
	UploadBytesPerDay int64
	// LogRequests writes a line to the log for every request.
	LogRequests bool
	// RequestsPerMinute is the number of requests a single client may make
	// per minute. Zero means no limit.
	RequestsPerMinute int
	// UploadsPerMinute is the number of keys and data files a single client
	// may upload per minute. Zero means no limit.
	UploadsPerMinute int
	// TrustedProxies are the reverse proxies whose X-Forwarded-For header is
	// used to find the address of the client.
	TrustedProxies []netip.Prefix
}

type Server struct {
	storage storage.StorageProvider
	server  *http.Server
	ctx     context.Context
	opts    Options

	requestLimiter     *rateLimiter
	uploadLimiter      *rateLimiter
	uploadBytesLimiter *rateLimiter

	warnMissingForwardedFor sync.Once
}

const (
	// Time allowed for a client to send the request headers.
	readHeaderTimeout = 10 * time.Second
	// Time an idle keep-alive connection is kept open.
	idleTimeout = 2 * time.Minute
	// Time allowed for a client to send the public key form.
	keyUploadTimeout = 30 * time.Second
	maxHeaderBytes   = 64 * 1024
	// A URL encoded form is at most three times the size of its content.
	maxKeyFormSize = 3*internal.KEY_MAX_SIZE + 4096
)

func New(storageProvider storage.StorageProvider, serverConfig *http.Server, opts Options) *Server {
	if serverConfig == nil {
		serverConfig = &http.Server{
			Addr: ":9898",
		}
	}

	// Protect against clients that hold connections open without sending anything.
	// Read and write timeouts for whole requests are not set here, since data
	// files can be large. Handlers set their own deadlines instead.
	if serverConfig.ReadHeaderTimeout == 0 {
		serverConfig.ReadHeaderTimeout = readHeaderTimeout
	}
	if serverConfig.IdleTimeout == 0 {
		serverConfig.IdleTimeout = idleTimeout
	}
	if serverConfig.MaxHeaderBytes == 0 {
		serverConfig.MaxHeaderBytes = maxHeaderBytes
	}

	return &Server{
		storage: storageProvider,
		server:  serverConfig,
		ctx:     context.Background(),
		opts:    opts,

		requestLimiter: newRateLimiter(opts.RequestsPerMinute),
		uploadLimiter:  newRateLimiter(opts.UploadsPerMinute),

		uploadBytesLimiter: newRateLimiterPer(float64(opts.UploadBytesPerDay), 24*time.Hour),
	}
}

// Handler returns the HTTP handler serving the application.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Register handlers
	if s.opts.Debug {
		mux.HandleFunc("/debug/", s.debugHandler)
	}
	mux.HandleFunc("/", s.rootHandler)

	// Expose Prometheus metrics endpoint, unless it has a listener of its own
	if s.opts.MetricsBind == "" && !s.opts.NoMetrics {
		mux.Handle("/metrics", promhttp.Handler())
	}

	// Wrap with metrics middleware
	handler := metrics.HTTPMetricsMiddleware(securityHeadersMiddleware(mux))
	if s.opts.LogRequests {
		handler = s.logMiddleware(handler)
	}
	return handler
}

// statusRecorder remembers the status code of a response.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap gives http.ResponseController access to the underlying ResponseWriter.
func (w *statusRecorder) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// logPath returns the path of a request as it is written to the log. The
// UUID is all it takes to access a key and its file, so only its beginning
// is logged: enough to follow what happened to one upload. Other paths are
// chosen freely by the client, and are not logged at all.
func logPath(path string) string {
	if path == "/" || path == "/metrics" || strings.HasPrefix(path, "/debug/") {
		return strconv.Quote(path)
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) == 2 {
		if id, err := uuid.Parse(parts[0]); err == nil {
			switch parts[1] {
			case "", "key", "data":
				return "/" + id.String()[:8] + "…/" + parts[1]
			}
		}
	}
	return "(other)"
}

// logMiddleware writes a line to the log for every request, as a record of
// who did what when the server has been misused.
func (s *Server) logMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)

		client := "unknown"
		if addr, ok := s.clientAddr(r); ok {
			client = addr.String()
		}
		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		log.Printf("request client=%s method=%s path=%s status=%d duration=%s",
			client, metrics.NormalizeMethod(r.Method), logPath(r.URL.Path), status,
			time.Since(start).Round(time.Millisecond))
	})
}

// Shutdown stops accepting requests and waits for those in progress, until
// ctx is done: the remaining connections are then closed.
func (s *Server) Shutdown(ctx context.Context) error {
	if err := s.server.Shutdown(ctx); err != nil {
		return s.server.Close()
	}
	return nil
}

// MetricsHandler returns the HTTP handler for the separate metrics listener.
func (s *Server) MetricsHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	return mux
}

func (s *Server) Serve() error {
	s.server.Handler = s.Handler()

	if s.opts.MetricsBind != "" {
		listener, err := net.Listen("tcp", s.opts.MetricsBind)
		if err != nil {
			return fmt.Errorf("failed to listen for metrics: %w", err)
		}
		metricsServer := &http.Server{
			Handler:           s.MetricsHandler(),
			ReadHeaderTimeout: readHeaderTimeout,
			ReadTimeout:       keyUploadTimeout,
			IdleTimeout:       idleTimeout,
			MaxHeaderBytes:    maxHeaderBytes,
		}
		go metricsServer.Serve(listener)
		defer metricsServer.Close()
	}

	if s.opts.TLSCertFile != "" || s.opts.TLSKeyFile != "" {
		return s.server.ListenAndServeTLS(s.opts.TLSCertFile, s.opts.TLSKeyFile)
	}
	return s.server.ListenAndServe()
}

// securityHeadersMiddleware sets headers that limit what a browser may do
// with the responses. The pages use inline styles only: no scripts, no
// external resources.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// The URL is the only secret needed to access a file: never leak it.
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy",
			"default-src 'none'; style-src 'unsafe-inline'; img-src 'self'; "+
				"form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		if r.URL.Path != "/metrics" {
			h.Set("Cache-Control", "no-store")
		}
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) debugHandler(w http.ResponseWriter, r *http.Request) {
	// Debug endpoints are only available to local clients. Note that the
	// clients of a local reverse proxy that does not send X-Forwarded-For
	// look like local clients: never enable debugging in production.
	if addr, ok := s.clientAddr(r); !ok || !addr.IsLoopback() {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}

	if r.URL.Path == "/debug/shutdown" {
		if r.Method != "POST" {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		go func() {
			time.Sleep(10 * time.Millisecond)
			s.server.Shutdown(s.ctx)
		}()
		w.WriteHeader(http.StatusOK)
	} else {
		http.NotFound(w, r)
	}
}

func (s *Server) rootHandler(w http.ResponseWriter, r *http.Request) {
	if !s.allowRequest(w, r) {
		return
	}

	if r.URL.Path == "/" {
		if r.Method == "GET" {
			s.serveUploadPage(w)
		} else if r.Method == "POST" {
			s.processPublicKeyUpload(w, r)
		} else {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	} else {
		s.uuidActionHandler(w, r)
	}
}

var durCache map[string]time.Duration

func init() {
	durCache = make(map[string]time.Duration)
	for _, d := range internal.ServerAvailableDurations {
		durCache[d.String()] = d
	}
}

func (s *Server) processPublicKeyUpload(w http.ResponseWriter, r *http.Request) {
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(keyUploadTimeout))
	r.Body = http.MaxBytesReader(w, r.Body, maxKeyFormSize)
	if err := r.ParseForm(); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			http.Error(w, "Key size exceeds the maximum limit", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "Invalid request", http.StatusBadRequest)
		}
		return
	}
	// Only URL encoded forms are accepted: multipart bodies are never parsed.
	publicKey := r.PostForm.Get("publicKey")
	durationStr := r.PostForm.Get("duration")

	if s.opts.KeyToken != "" {
		// Compare hashes, so that neither content nor length of the token
		// can be learned from how long the comparison takes.
		given := sha256.Sum256([]byte(r.PostForm.Get("token")))
		want := sha256.Sum256([]byte(s.opts.KeyToken))
		if subtle.ConstantTimeCompare(given[:], want[:]) != 1 {
			http.Error(w, "Invalid access token", http.StatusForbidden)
			return
		}
	}

	if publicKey == "" || durationStr == "" {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Check if the uploaded key exceeds the maximum allowed size.
	if len(publicKey) > internal.KEY_MAX_SIZE {
		http.Error(w, "Key size exceeds the maximum limit", http.StatusRequestEntityTooLarge)
		return
	}

	expirationDuration, ok := durCache[durationStr]
	if !ok {
		http.Error(w, "Invalid duration", http.StatusBadRequest)
		return
	}

	// Only store what a client will be able to encrypt for.
	if _, err := crypto.ParsePublicKey([]byte(publicKey)); err != nil {
		http.Error(w, "Invalid PGP public key: "+err.Error(), http.StatusBadRequest)
		return
	}

	id := uuid.New()
	uuidStr := id.String()
	err := s.storage.StoreKey(id, []byte(publicKey), expirationDuration)
	if errors.Is(err, storage.ErrStorageFull) {
		http.Error(w, storageFull, http.StatusInsufficientStorage)
		return
	}
	if err != nil {
		http.Error(w, "Failed to save the key", http.StatusInternalServerError)
		return
	}

	http.Redirect(w, r, "/"+uuidStr+"/", http.StatusSeeOther)
}

func (s *Server) uuidActionHandler(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	parts := strings.Split(path, "/")

	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}

	uuidStr, action := parts[0], parts[1]

	uuid, err := uuid.Parse(uuidStr)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	if action == "" {
		s.serveInfoPage(w, r, uuid)
		return
	}

	switch action {
	case "key":
		if r.Method == "GET" {
			s.downloadPublicKey(w, r, uuid)
		} else {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	case "data":
		switch r.Method {
		case "POST":
			s.uploadDataFile(w, r, uuid)
		case "GET":
			s.downloadDataFile(w, r, uuid)
		default:
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	default:
		http.NotFound(w, r)
	}
}

const (
	storageFull     = "The server is out of storage space. Please try again later."
	tooLarge        = "Data file size exceeds the maximum limit"
	alreadyUploaded = "A file has already been uploaded for this key"
)

func (s *Server) serveInfoPage(w http.ResponseWriter, r *http.Request, uuid uuid.UUID) {
	if r.Method != "GET" {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	keyBytes, _, err := s.storage.RetrieveKey(uuid)
	if err != nil {
		http.NotFound(w, r)
		return
	}

	// The fingerprint lets the owner of the key tell the sender which key to expect.
	fingerprint := ""
	if entity, err := crypto.ParsePublicKey(keyBytes); err == nil {
		fingerprint = crypto.FormatFingerprint(crypto.Fingerprint(entity))
	}

	data, _, err := s.storage.RetrieveData(uuid)
	if err == nil {
		data.Close()
	}
	baseTemplate("Download file", infoTemplate(err == nil, fingerprint)).Render(s.ctx, w)
}

func (s *Server) serveUploadPage(w http.ResponseWriter) {
	page := uploadTemplate(internal.ServerAvailableDurations, s.opts.KeyToken != "")
	err := baseTemplate("Upload public PGP key", page).Render(s.ctx, w)
	if err != nil {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

func (s *Server) downloadPublicKey(w http.ResponseWriter, r *http.Request, uuid uuid.UUID) {
	keyBytes, _, err := s.storage.RetrieveKey(uuid)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/pgp-keys")
	w.Write(keyBytes)
}

func (s *Server) uploadDataFile(w http.ResponseWriter, r *http.Request, uuid uuid.UUID) {
	if s.opts.WriteOnce {
		// Answer before the client has sent the whole file. The storage
		// makes the final check when the upload is complete.
		if existing, _, err := s.storage.RetrieveData(uuid); err == nil {
			existing.Close()
			http.Error(w, alreadyUploaded, http.StatusConflict)
			return
		}
	}

	body := io.Reader(r.Body)
	if s.opts.MaxUploadSize > 0 {
		if r.ContentLength > s.opts.MaxUploadSize {
			http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
			return
		}
		body = http.MaxBytesReader(w, r.Body, s.opts.MaxUploadSize)
	}
	if s.opts.TransferTimeout > 0 {
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(s.opts.TransferTimeout))
	}

	if s.uploadBytesLimiter != nil {
		body = &budgetReader{reader: body, limiter: s.uploadBytesLimiter, client: rateLimitKey(s.clientAddr(r))}
	}

	if s.opts.RequireEncryptedData {
		keyBytes, _, err := s.storage.RetrieveKey(uuid)
		if err != nil {
			http.Error(w, storage.ErrKeyNotFound.Error(), http.StatusNotFound)
			return
		}
		recipient, err := crypto.ParsePublicKey(keyBytes)
		if err != nil {
			http.Error(w, storage.ErrKeyNotFound.Error(), http.StatusNotFound)
			return
		}
		// The beginning of an OpenPGP message tells who it is encrypted for.
		buffered := bufio.NewReaderSize(body, crypto.MessageHeaderSize)
		header, err := buffered.Peek(crypto.MessageHeaderSize)
		if err != nil && err != io.EOF {
			s.dataUploadError(w, err)
			return
		}
		if err := crypto.CheckEncryptedFor(header, recipient); err != nil {
			http.Error(w, "Not an OpenPGP message encrypted for the uploaded key: "+err.Error(), http.StatusBadRequest)
			return
		}
		body = buffered
	}

	if err := s.storage.StoreData(uuid, body); err != nil {
		s.dataUploadError(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("File stored successfully"))
}

// dataUploadError responds to a failed upload of a data file.
func (s *Server) dataUploadError(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	var budgetErr *uploadBudgetError
	switch {
	case errors.As(err, &maxBytesErr):
		http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
	case errors.As(err, &budgetErr):
		tooManyRequests(w, budgetErr.wait)
	case errors.Is(err, storage.ErrDataExists):
		http.Error(w, alreadyUploaded, http.StatusConflict)
	case errors.Is(err, storage.ErrKeyNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, storage.ErrStorageFull):
		http.Error(w, storageFull, http.StatusInsufficientStorage)
	default:
		http.Error(w, "Failed to open data file for writing", http.StatusInternalServerError)
	}
}

func (s *Server) downloadDataFile(w http.ResponseWriter, r *http.Request, uuid uuid.UUID) {
	data, length, err := s.storage.RetrieveData(uuid)
	if err != nil {
		http.Error(w, "Failed to read data file", http.StatusNotFound)
		return
	}
	defer data.Close()

	if s.opts.TransferTimeout > 0 {
		rc := http.NewResponseController(w)
		rc.SetWriteDeadline(time.Now().Add(s.opts.TransferTimeout))
		// The deadline would otherwise stay in effect for later requests on the same connection.
		defer rc.SetWriteDeadline(time.Time{})
	}

	w.Header().Set("Content-Type", "application/pgp-encrypted")
	w.Header().Set("Content-Disposition", `attachment; filename="`+uuid.String()+`.gpg"`)
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))

	// The headers are already sent, so a failure here cannot be reported to
	// the client other than by closing the connection.
	if _, err = io.Copy(w, data); err != nil {
		fmt.Printf("error: failed to copy data file: %v\n", err)
	}
}
