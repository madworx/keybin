package main

import (
	"flag"
	"fmt"
	"math"
	"net/http"
	"os"
	"time"

	"github.com/dustin/go-humanize"

	"github.com/madworx/keybin/internal/server"
	"github.com/madworx/keybin/internal/storage"
)

func main() {
	var storageProvider storage.StorageProvider
	var err error

	// Parse CLI arguments for HTTP bind address
	httpBind := flag.String("http.bind", ":9898", "HTTP bind address")
	storageType := flag.String("storage", "filesystem", "Type of storage provider ('filesystem' or 'dummy')")
	filesystemBaseDir := flag.String("storage.filesystem.baseDir", "./.data", "Base directory for filesystem storage provider")
	enableDebugging := flag.Bool("debug", false, "Enable debugging (ONLY FOR DEVELOPMENT USE)")

	maxUploadSize := flag.String("upload.maxSize", "1GiB", "Maximum size of an uploaded data file, e.g. '500MB' or '2GiB' ('0' for no limit)")
	maxTotalSize := flag.String("storage.maxTotalSize", "10GiB", "Maximum total size of all stored keys and data files, for the filesystem storage provider ('0' for no limit)")
	transferTimeout := flag.Duration("http.transferTimeout", time.Hour, "Maximum duration of a data file upload or download ('0' for no limit)")
	requestsPerMinute := flag.Int("ratelimit.requests", 300, "Maximum number of requests per minute from a single client ('0' for no limit)")
	uploadsPerMinute := flag.Int("ratelimit.uploads", 30, "Maximum number of uploaded keys and data files per minute from a single client ('0' for no limit)")
	trustedProxies := flag.String("http.trustedProxies", "127.0.0.0/8,::1", "Comma separated addresses or networks (CIDR) of reverse proxies. Their X-Forwarded-For header tells which client a request comes from")
	metricsBind := flag.String("metrics.bind", "", "Bind address of a separate listener for Prometheus metrics, e.g. '127.0.0.1:9899'. By default, /metrics is served on the HTTP bind address")
	tlsCert := flag.String("http.tls.cert", "", "TLS certificate file (PEM). Enables HTTPS together with -http.tls.key")
	tlsKey := flag.String("http.tls.key", "", "TLS private key file (PEM). Enables HTTPS together with -http.tls.cert")

	flag.Parse()

	maxUploadBytes, err := humanize.ParseBytes(*maxUploadSize)
	if err != nil || maxUploadBytes > math.MaxInt64 {
		fmt.Fprintf(os.Stderr, "invalid value %q for -upload.maxSize\n", *maxUploadSize)
		os.Exit(2)
	}
	maxTotalBytes, err := humanize.ParseBytes(*maxTotalSize)
	if err != nil || maxTotalBytes > math.MaxInt64 {
		fmt.Fprintf(os.Stderr, "invalid value %q for -storage.maxTotalSize\n", *maxTotalSize)
		os.Exit(2)
	}
	trustedProxyPrefixes, err := server.ParseTrustedProxies(*trustedProxies)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid value %q for -http.trustedProxies: %v\n", *trustedProxies, err)
		os.Exit(2)
	}
	if *requestsPerMinute < 0 || *uploadsPerMinute < 0 {
		fmt.Fprintln(os.Stderr, "-ratelimit.requests and -ratelimit.uploads must not be negative")
		os.Exit(2)
	}
	if *transferTimeout < 0 {
		fmt.Fprintln(os.Stderr, "-http.transferTimeout must not be negative")
		os.Exit(2)
	}
	if (*tlsCert == "") != (*tlsKey == "") {
		fmt.Fprintln(os.Stderr, "-http.tls.cert and -http.tls.key must be given together")
		os.Exit(2)
	}

	switch *storageType {
	case "filesystem":
		storageProvider, err = storage.NewFileSystemStorageWithQuota(*filesystemBaseDir, int64(maxTotalBytes))
	case "dummy":
		storageProvider, err = storage.NewDummyStorage()
	default:
		panic("unsupported storage provider")
	}

	if err != nil {
		panic(err)
	}

	instrumentedStorage := storage.NewInstrumentedStorage(storageProvider)

	serverConfig := &http.Server{
		Addr: *httpBind,
	}
	server := server.New(instrumentedStorage, serverConfig, server.Options{
		Debug:           *enableDebugging,
		MaxUploadSize:   int64(maxUploadBytes),
		TransferTimeout: *transferTimeout,
		TLSCertFile:     *tlsCert,
		TLSKeyFile:      *tlsKey,
		MetricsBind:     *metricsBind,

		RequestsPerMinute: *requestsPerMinute,
		UploadsPerMinute:  *uploadsPerMinute,
		TrustedProxies:    trustedProxyPrefixes,
	})

	err = server.Serve()
	if err != nil && err != http.ErrServerClosed {
		panic(err)
	}

	storageProvider.Close()
	fmt.Println("Server stopped")
}
