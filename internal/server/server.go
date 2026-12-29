package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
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
	// listener.
	MetricsBind string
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

	requestLimiter *rateLimiter
	uploadLimiter  *rateLimiter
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
	if s.opts.MetricsBind == "" {
		mux.Handle("/metrics", promhttp.Handler())
	}

	// Wrap with metrics middleware
	return metrics.HTTPMetricsMiddleware(securityHeadersMiddleware(mux))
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
	// Debug endpoints are only available to local clients.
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

const storageFull = "The server is out of storage space. Please try again later."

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

var _uploadTemplate templ.Component = uploadTemplate(internal.ServerAvailableDurations)

func (s *Server) serveUploadPage(w http.ResponseWriter) {
	err := baseTemplate("Upload public PGP key", _uploadTemplate).Render(s.ctx, w)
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
	const tooLarge = "Data file size exceeds the maximum limit"

	body := r.Body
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

	err := s.storage.StoreData(uuid, body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxBytesErr):
			http.Error(w, tooLarge, http.StatusRequestEntityTooLarge)
		case errors.Is(err, storage.ErrKeyNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.Is(err, storage.ErrStorageFull):
			http.Error(w, storageFull, http.StatusInsufficientStorage)
		default:
			http.Error(w, "Failed to open data file for writing", http.StatusInternalServerError)
		}
		return
	}
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("File stored successfully"))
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
