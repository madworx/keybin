package client

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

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
	resp, err := http.Get(parsedURL.String())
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

func EncryptAndUpload(url, filename string, publicKey []byte) error {
	entityList, err := crypto.LoadPublicKey(publicKey)
	if err != nil {
		return fmt.Errorf("failed to load public key: %w", err)
	}

	// Print information on the public key to stdout:
	fmt.Printf("Encrypting for:\n")
	for _, entity := range entityList {
		for _, ident := range entity.Identities {
			fmt.Printf("  Key ID:  %s\n", entity.PrimaryKey.KeyIdString())
			fmt.Printf("  User ID: %s\n", ident.Name)
		}
	}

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

	pr, pw := io.Pipe()

	go func() {
		defer pw.Close()
		w, err := openpgp.Encrypt(pw, entityList, nil,
			&openpgp.FileHints{IsBinary: true},
			&packet.Config{
				DefaultCompressionAlgo: packet.CompressionZIP,
				CompressionConfig:      &packet.CompressionConfig{Level: 9},
			})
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
	url = url + "data" // TODO: fixme
	uploadedCount, err := UploadEncryptedData(url, pr)
	fmt.Printf("Uploaded %d bytes. (%.2f %%)\n", uploadedCount, float64(uploadedCount)/float64(fileSize)*100)
	return err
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
var uploadHTTPClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	},
}
