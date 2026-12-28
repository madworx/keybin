package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/madworx/keybin/internal/client"
	"github.com/madworx/keybin/internal/crypto"
	"github.com/mattn/go-isatty"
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
	ExitKeyNotVerified  = 7
	ExitUnknownError    = 99
)

func main() {
	urlPtr := flag.String("url", "", "URL to fetch GPG key and PUT encrypted file")
	filenamePtr := flag.String("filename", "", "Filename to encrypt")
	fingerprintPtr := flag.String("fingerprint", "", "Expected fingerprint of the recipient's key, as given to you by the recipient")
	yesPtr := flag.Bool("yes", false, "Do not ask for confirmation of the recipient's key (it could have been replaced on the server)")
	allowHTTPPtr := flag.Bool("allow-http", false, "Allow unencrypted HTTP to hosts other than localhost (the key can be replaced in transit)")
	compressPtr := flag.Bool("compress", false, "Compress the file before encrypting (the encrypted size then reveals how compressible the content is)")
	flag.Parse()

	if *urlPtr == "" || *filenamePtr == "" {
		fmt.Println("Usage: program -url <URL> -filename <filename> [-fingerprint <fingerprint>]")
		os.Exit(ExitUsageError)
	}

	if _, err := os.Stat(*filenamePtr); os.IsNotExist(err) {
		fmt.Println("File does not exist")
		os.Exit(ExitFileNotFound)
	}

	if err := client.CheckServerURL(*urlPtr, *allowHTTPPtr); err != nil {
		fmt.Println(err)
		if errors.Is(err, client.ErrInsecureURL) {
			fmt.Println("Use an https:// URL, or -allow-http if you know the network can be trusted.")
		}
		os.Exit(ExitUsageError)
	}
	baseURL := strings.TrimRight(*urlPtr, "/")

	keyBytes, _, err := client.DownloadPublicKey(baseURL + "/key")
	if err != nil {
		fmt.Println(err)
		os.Exit(classifyDownloadError(err))
	}

	recipient, err := crypto.ParsePublicKey(keyBytes)
	if err != nil {
		fmt.Printf("failed to load public key: %v\n", err)
		os.Exit(ExitEncryptionError)
	}

	// The key comes from the server. Without checking it against something
	// received from the recipient, whoever controls the server decides who
	// can read the file.
	client.PrintKeyInfo(recipient)
	if err := verifyRecipient(crypto.Fingerprint(recipient), *fingerprintPtr, *yesPtr); err != nil {
		fmt.Println(err)
		os.Exit(ExitKeyNotVerified)
	}

	if err := client.EncryptAndUpload(baseURL+"/data", *filenamePtr, recipient, *compressPtr); err != nil {
		fmt.Println(err)
		os.Exit(classifyUploadError(err))
	}

	fmt.Println("File encrypted and uploaded successfully.")
}

// verifyRecipient decides whether the downloaded key may be used: it must
// match the expected fingerprint if one was given. Otherwise the user is
// asked, unless confirmation was explicitly waived.
func verifyRecipient(actual, expected string, skipConfirmation bool) error {
	if expected != "" {
		if crypto.NormalizeFingerprint(expected) != actual {
			return errors.New("fingerprint mismatch: the server did not return the expected key. Nothing was uploaded")
		}
		fmt.Println("Fingerprint matches.")
		return nil
	}

	if skipConfirmation {
		fmt.Println("Warning: the recipient's key was not verified.")
		return nil
	}

	if !isatty.IsTerminal(os.Stdin.Fd()) {
		return errors.New("the recipient's key is not verified: pass its fingerprint with -fingerprint (or -yes to skip verification)")
	}

	fmt.Print("Compare the fingerprint with the one given to you by the recipient.\nEncrypt for this key? [y/N] ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return nil
	}
	return errors.New("aborted: nothing was uploaded")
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

	// Upload/POST errors
	if strings.Contains(errStr, "server responded with status code") {
		return ExitUploadError
	}

	// Encryption-related errors
	if strings.Contains(errStr, "failed to load public key") ||
		strings.Contains(errStr, "failed to initialize encryption") ||
		strings.Contains(errStr, "failed to encrypt file") ||
		strings.Contains(errStr, "failed to finish encryption") {
		return ExitEncryptionError
	}

	// Network connectivity issues
	if strings.Contains(errStr, "connection refused") ||
		strings.Contains(errStr, "no such host") ||
		strings.Contains(errStr, "network is unreachable") ||
		isNetError(err) {
		return ExitNetworkError
	}

	if strings.Contains(errStr, "failed to POST encrypted file") {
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
	var urlErr *url.Error
	var opErr *net.OpError
	return errors.As(err, &urlErr) || errors.As(err, &opErr)
}
