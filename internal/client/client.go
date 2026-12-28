package client

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/cheggaaa/pb/v3"
	"github.com/google/uuid"
	"github.com/madworx/keybin/internal"
	"github.com/madworx/keybin/internal/crypto"
)

func DownloadPublicKey(urlStr string) ([]byte, time.Duration, error) {
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return nil, -1, err
	}

	if !strings.HasSuffix(parsedURL.Path, "/") && !strings.HasSuffix(parsedURL.Path, "/key") && !strings.Contains(parsedURL.Path, "key/") {
		parsedURL.Path += "/key"
	}

	startTime := time.Now()
	resp, err := downloadHTTPClient.Get(parsedURL.String())
	responseTime := time.Since(startTime)
	if err != nil {
		return nil, -1, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, -1, fmt.Errorf("could not download public key from %s: %s", urlStr, resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, internal.KEY_MAX_SIZE))
	if err != nil {
		return nil, -1, err
	}

	return body, responseTime, nil
}

// ErrInsecureURL is returned by CheckServerURL for URLs that would expose the transfer.
var ErrInsecureURL = errors.New("insecure URL")

// CheckServerURL verifies that the server URL uses HTTPS. Plain HTTP offers
// no protection against someone on the network replacing the public key, so
// it is only accepted for the local machine, or when allowHTTP is set.
func CheckServerURL(urlStr string, allowHTTP bool) error {
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return err
	}
	switch parsedURL.Scheme {
	case "https":
		return nil
	case "http":
		if allowHTTP || isLoopbackHost(parsedURL.Hostname()) {
			return nil
		}
		return fmt.Errorf("%w: refusing to use plain HTTP for %s", ErrInsecureURL, parsedURL.Host)
	default:
		return fmt.Errorf("%w: unsupported URL scheme %q", ErrInsecureURL, parsedURL.Scheme)
	}
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// SanitizeForTerminal replaces control characters and other non-printable
// characters. User IDs are chosen by whoever created the key, and must not be
// able to send escape sequences to the terminal.
func SanitizeForTerminal(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

// FormatFingerprint splits a hex fingerprint into groups of four characters.
func FormatFingerprint(fingerprint string) string {
	var b strings.Builder
	for i, r := range fingerprint {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// PrintKeyInfo prints the fingerprint and the user IDs of a key to stdout.
func PrintKeyInfo(entity *openpgp.Entity) {
	fmt.Printf("Encrypting for:\n")
	fmt.Printf("  Fingerprint: %s\n", FormatFingerprint(crypto.Fingerprint(entity)))
	for _, ident := range entity.Identities {
		fmt.Printf("  User ID:     %s\n", SanitizeForTerminal(ident.Name))
	}
}

// EncryptAndUpload encrypts a file for the given key and uploads it to dataURL.
// Compression is optional, since the size of compressed data reveals
// information about its content.
func EncryptAndUpload(dataURL, filename string, recipient *openpgp.Entity, compress bool) error {
	inFile, err := os.Open(filename)
	if err != nil {
		return fmt.Errorf("failed to open file: %w", err)
	}
	defer inFile.Close()

	fileInfo, err := inFile.Stat()
	if err != nil {
		return fmt.Errorf("failed to get file info: %w", err)
	}
	fileSize := fileInfo.Size()

	fmt.Printf("Source file size: %d bytes.\n", fileSize)

	progressBar := pb.Full.Start64(fileSize)
	progressBar.Set(pb.Bytes, true)
	proxyReader := progressBar.NewProxyReader(inFile)

	config := &packet.Config{DefaultCompressionAlgo: packet.CompressionNone}
	if compress {
		config.DefaultCompressionAlgo = packet.CompressionZIP
		config.CompressionConfig = &packet.CompressionConfig{Level: 9}
	}

	pr, pw := io.Pipe()

	go func() {
		defer pw.Close()
		w, err := openpgp.Encrypt(pw, openpgp.EntityList{recipient}, nil,
			&openpgp.FileHints{IsBinary: true}, config)
		if err != nil {
			pw.CloseWithError(fmt.Errorf("failed to initialize encryption: %w", err))
			return
		}
		if _, err := io.Copy(w, proxyReader); err != nil {
			pw.CloseWithError(fmt.Errorf("failed to encrypt file: %w", err))
			return
		}
		if err := w.Close(); err != nil {
			pw.CloseWithError(fmt.Errorf("failed to finish encryption: %w", err))
			return
		}
		progressBar.Finish()
	}()
	uploadedCount, err := UploadEncryptedData(dataURL, pr)
	// Unblock the encryption goroutine if the upload stopped early.
	pr.CloseWithError(err)
	if err != nil {
		return err
	}
	fmt.Printf("Uploaded %d bytes. (%.2f %%)\n", uploadedCount, float64(uploadedCount)/float64(fileSize)*100)
	return nil
}

func UploadEncryptedData(url string, data io.Reader) (int64, error) {
	counterReader := &ByteCounterReader{reader: data}
	req, err := http.NewRequest("POST", url, counterReader)
	if err != nil {
		return -1, fmt.Errorf("failed to create POST request: %w", err)
	}

	resp, err := uploadHTTPClient.Do(req)
	if err != nil {
		return -1, fmt.Errorf("failed to POST encrypted file: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return -1, fmt.Errorf("server responded with status code: %d", resp.StatusCode)
	}
	return counterReader.Count, nil
}

type ByteCounterReader struct {
	reader io.Reader
	Count  int64 // Total number of bytes read
}

func (r *ByteCounterReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	r.Count += int64(n) // Update the count with the number of bytes read
	return n, err
}

// UploadPublicKey uploads a public key and duration to the server and returns the UUID.
func UploadPublicKey(baseURL *string, publicKey *[]byte, duration *string) (uuid.UUID, time.Duration, error) {
	if baseURL == nil || len(*baseURL) == 0 || publicKey == nil || duration == nil || len(*publicKey) == 0 || len(*duration) == 0 {
		return uuid.Nil, -1, fmt.Errorf("url, publicKey and duration must be provided")
	}

	formData := url.Values{}
	formData.Set("publicKey", string(*publicKey))
	formData.Set("duration", *duration)

	startTime := time.Now() // Start time measurement
	resp, err := uploadHTTPClient.PostForm(*baseURL, formData)
	responseTime := time.Since(startTime) // Calculate duration
	if err != nil {
		return uuid.Nil, -1, fmt.Errorf("failed to perform request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusSeeOther {
		location := resp.Header.Get("Location")
		matches := reUUIDLocation.FindStringSubmatch(location)
		if len(matches) != 2 {
			return uuid.Nil, -1, fmt.Errorf("failed to extract UUID from redirect location")
		}
		uuid, err := uuid.Parse(matches[1])
		return uuid, responseTime, err
	}

	body, _ := io.ReadAll(resp.Body)
	return uuid.Nil, -1, fmt.Errorf("unexpected server response (%d): %s", resp.StatusCode, body)
}

var reUUIDLocation = regexp.MustCompile(`\/([^\/]+)\/$`)

// Requests are never redirected when uploading: the encrypted file and the
// public key must only go to the server that was asked for.
var uploadHTTPClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// Downloading the public key is a small request, so it gets a timeout. Redirects
// are followed, but never from HTTPS to something else.
var downloadHTTPClient = &http.Client{
	Timeout: 30 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return errors.New("refusing redirect from HTTPS to an insecure URL")
		}
		return nil
	},
}
