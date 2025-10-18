package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/madworx/keybin/internal"
	"github.com/madworx/keybin/internal/metrics"
	"github.com/madworx/keybin/internal/storage"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Server struct {
	storage storage.StorageProvider
	server  *http.Server
	ctx     context.Context
	debug   bool
}

func New(storageProvider storage.StorageProvider, serverConfig *http.Server, debug bool) *Server {
	if serverConfig == nil {
		serverConfig = &http.Server{
			Addr: ":9898",
		}
	}

	return &Server{
		storage: storageProvider,
		server:  serverConfig,
		ctx:     context.Background(),
		debug:   debug,
	}
}

func (s *Server) Serve() error {
	mux := http.NewServeMux()

	// Register handlers
	if s.debug {
		mux.HandleFunc("/debug/", s.debugHandler)
	}
	mux.HandleFunc("/", s.rootHandler)
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("./static"))))

	// Expose Prometheus metrics endpoint
	mux.Handle("/metrics", promhttp.Handler())

	// Wrap with metrics middleware
	s.server.Handler = metrics.HTTPMetricsMiddleware(mux)

	return s.server.ListenAndServe()
}

func (s *Server) debugHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/debug/shutdown" {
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
	r.ParseForm()
	publicKey := r.FormValue("publicKey")
	durationStr := r.FormValue("duration")

	if publicKey == "" || durationStr == "" {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Check if the uploaded key exceeds the maximum allowed size.
	if len(publicKey) > internal.KEY_MAX_SIZE {
		http.Error(w, "Key size exceeds the maximum limit", http.StatusRequestEntityTooLarge)
		return
	}

	/*
		duration, err := time.ParseDuration(durationStr)
		if err != nil {
			http.Error(w, "Invalid duration", http.StatusBadRequest)
			return
		}

		var expirationDuration time.Duration = 0

		for _, d := range internal.ServerAvailableDurations {
			if d == duration {
				expirationDuration = duration
			}
		}

		if expirationDuration == 0 {
			http.Error(w, "Invalid duration", http.StatusBadRequest)
			return
		}
	*/
	expirationDuration, ok := durCache[durationStr]
	if !ok {
		http.Error(w, "Invalid duration", http.StatusBadRequest)
		return
	}

	uuidStr := uuid.New().String()
	err := s.storage.StoreKey(uuid.MustParse(uuidStr), []byte(publicKey), expirationDuration)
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

	if parts[1] == "" {
		_, _, err := s.storage.RetrieveData(uuid.MustParse(uuidStr))
		baseTemplate("Download file", infoTemplate(err == nil)).Render(s.ctx, w)
		return
	}

	uuid := uuid.MustParse(uuidStr)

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
	err := s.storage.StoreData(uuid, r.Body)
	if err != nil {
		http.Error(w, "Failed to open data file for writing", http.StatusInternalServerError)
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

	w.Header().Set("Content-Type", "application/pgp-encrypted")
	w.Header().Set("Content-Disposition", `attachment; filename="`+uuid.String()+`.gpg"`)
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))

	_, err = io.Copy(w, data)
	if err != nil {
		fmt.Printf("error: failed to copy data file: %#v\n", err)
		http.Error(w, "Failed to copy data file", http.StatusInternalServerError)
		return
	}
}
