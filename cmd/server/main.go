package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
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
	metricsBind := flag.String("metrics.bind", "127.0.0.1:9899", "Bind address of the listener for Prometheus metrics. 'main' serves /metrics on the HTTP bind address, where anyone who can reach the server can read them. 'off' turns the metrics off")
	keyTokenFile := flag.String("keys.tokenFile", "", "File holding an access token that is required to upload a public key. Alternatively, set the environment variable KEYBIN_KEY_TOKEN. Without a token, anyone who can reach the server can use its storage")
	allowAnyData := flag.Bool("upload.allowAnyData", false, "Accept data files that are not OpenPGP messages encrypted for the uploaded key")
	allowOverwrite := flag.Bool("upload.allowOverwrite", false, "Allow the data file of a key to be replaced by a new upload")
	maxBytesPerDay := flag.String("ratelimit.uploadBytes", "4GiB", "Maximum total size of the data files uploaded per day by a single client ('0' for no limit)")
	logRequests := flag.Bool("log.requests", true, "Log every request")
	shutdownTimeout := flag.Duration("http.shutdownTimeout", 30*time.Second, "Time to wait for transfers in progress when the server is stopped")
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
	maxBytesPerDayBytes, err := humanize.ParseBytes(*maxBytesPerDay)
	if err != nil || maxBytesPerDayBytes > math.MaxInt64 {
		fmt.Fprintf(os.Stderr, "invalid value %q for -ratelimit.uploadBytes\n", *maxBytesPerDay)
		os.Exit(2)
	}
	if maxBytesPerDayBytes > 0 && maxUploadBytes > maxBytesPerDayBytes {
		fmt.Fprintln(os.Stderr, "-ratelimit.uploadBytes must not be less than -upload.maxSize: no client could upload a file of the maximum size")
		os.Exit(2)
	}
	keyToken := os.Getenv("KEYBIN_KEY_TOKEN")
	if *keyTokenFile != "" {
		content, err := os.ReadFile(*keyTokenFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "cannot read -keys.tokenFile: %v\n", err)
			os.Exit(2)
		}
		keyToken = strings.TrimSpace(string(content))
		if keyToken == "" {
			fmt.Fprintln(os.Stderr, "-keys.tokenFile is empty")
			os.Exit(2)
		}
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
		var fileSystemStorage *storage.FileSystemStorage
		fileSystemStorage, err = storage.NewFileSystemStorageWithQuota(*filesystemBaseDir, int64(maxTotalBytes))
		if err == nil {
			fileSystemStorage.WriteOnce = !*allowOverwrite
			storageProvider = fileSystemStorage
		}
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
	if keyToken == "" {
		log.Print("warning: no access token is set (-keys.tokenFile): anyone who can reach the server can upload keys and use its storage")
	}
	if *enableDebugging {
		log.Print("warning: debugging is enabled: never do this in production")
	}

	opts := server.Options{
		Debug:           *enableDebugging,
		MaxUploadSize:   int64(maxUploadBytes),
		TransferTimeout: *transferTimeout,
		TLSCertFile:     *tlsCert,
		TLSKeyFile:      *tlsKey,

		KeyToken:             keyToken,
		RequireEncryptedData: !*allowAnyData,
		WriteOnce:            !*allowOverwrite,
		UploadBytesPerDay:    int64(maxBytesPerDayBytes),
		LogRequests:          *logRequests,

		RequestsPerMinute: *requestsPerMinute,
		UploadsPerMinute:  *uploadsPerMinute,
		TrustedProxies:    trustedProxyPrefixes,
	}
	switch *metricsBind {
	case "main":
	case "off", "":
		opts.NoMetrics = true
	default:
		opts.MetricsBind = *metricsBind
	}

	server := server.New(instrumentedStorage, serverConfig, opts)

	// Stop on SIGINT and SIGTERM, but let transfers in progress finish.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		received, ok := <-signals
		if !ok {
			return
		}
		log.Printf("received %s: waiting up to %s for transfers in progress", received, *shutdownTimeout)
		ctx, cancel := context.WithTimeout(context.Background(), *shutdownTimeout)
		defer cancel()
		server.Shutdown(ctx)
	}()

	err = server.Serve()
	if err != nil && err != http.ErrServerClosed {
		panic(err)
	}
	// Serve returns as soon as the shutdown starts: wait for it to complete.
	signal.Stop(signals)
	close(signals)
	<-stopped

	storageProvider.Close()
	fmt.Println("Server stopped")
}
