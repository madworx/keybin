package main

import (
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/madworx/keybin/internal/client"
)

// Exit codes
const (
	ExitSuccess         = 0
	ExitUsageError      = 1
	ExitFileNotFound    = 2
	ExitNetworkError    = 3
	ExitInvalidServer   = 4
	ExitEncryptionError = 5
	ExitUploadError     = 6
	ExitUnknownError    = 99
)

func main() {
	urlPtr := flag.String("url", "", "URL to fetch GPG key and PUT encrypted file")
	filenamePtr := flag.String("filename", "", "Filename to encrypt")
	flag.Parse()

	if *urlPtr == "" || *filenamePtr == "" {
		fmt.Println("Usage: program -url <URL> -filename <filename>")
		os.Exit(ExitUsageError)
	}

	if _, err := os.Stat(*filenamePtr); os.IsNotExist(err) {
		fmt.Println("File does not exist")
		os.Exit(ExitFileNotFound)
	}

	keyBytes, _, err := client.DownloadPublicKey(*urlPtr + "/key") // TODO fix
	if err != nil {
		fmt.Println(err)
		os.Exit(classifyDownloadError(err))
	}

	if err := client.EncryptAndUpload(*urlPtr, *filenamePtr, keyBytes); err != nil {
		fmt.Println(err)
		os.Exit(classifyUploadError(err))
	}

	fmt.Println("File encrypted and uploaded successfully.")
}

// classifyDownloadError determines the appropriate exit code for download errors
func classifyDownloadError(err error) int {
	errStr := err.Error()

	// Network connectivity issues
	if strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "no such host") ||
		strings.Contains(errStr, "network is unreachable") ||
		isNetError(err) {
		return ExitNetworkError
	}

	// Server returned non-200 (not a valid keybin server or wrong endpoint)
	if strings.Contains(errStr, "could not download public key") {
		return ExitInvalidServer
	}

	// URL parsing errors
	if strings.Contains(errStr, "invalid URL") {
		return ExitUsageError
	}

	return ExitUnknownError
}

// classifyUploadError determines the appropriate exit code for upload errors
func classifyUploadError(err error) int {
	errStr := err.Error()

	// Network connectivity issues
	if strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "no such host") ||
		strings.Contains(errStr, "network is unreachable") ||
		isNetError(err) {
		return ExitNetworkError
	}

	// Encryption-related errors
	if strings.Contains(errStr, "failed to load public key") ||
		strings.Contains(errStr, "failed to initialize encryption") ||
		strings.Contains(errStr, "failed to encrypt file") ||
		strings.Contains(errStr, "failed to finish encryption") {
		return ExitEncryptionError
	}

	// Upload/POST errors
	if strings.Contains(errStr, "failed to POST encrypted file") ||
		strings.Contains(errStr, "server responded with status code") {
		return ExitUploadError
	}

	// File I/O errors
	if strings.Contains(errStr, "failed to open file") ||
		strings.Contains(errStr, "failed to get file info") {
		return ExitFileNotFound
	}

	return ExitUnknownError
}

// isNetError checks if an error is a network-related error
func isNetError(err error) bool {
	if _, ok := err.(*url.Error); ok {
		return true
	}
	if _, ok := err.(*net.OpError); ok {
		return true
	}
	return false
}
