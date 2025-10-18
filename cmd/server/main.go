package main

import (
	"flag"
	"fmt"
	"net/http"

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

	flag.Parse()

	switch *storageType {
	case "filesystem":
		storageProvider, err = storage.NewFileSystemStorage(*filesystemBaseDir)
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
	server := server.New(instrumentedStorage, serverConfig, *enableDebugging)

	err = server.Serve()
	if err != nil && err != http.ErrServerClosed {
		panic(err)
	}

	storageProvider.Close()
	fmt.Println("Server stopped")
}
