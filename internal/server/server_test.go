package server

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/madworx/keybin/internal"
	"github.com/madworx/keybin/internal/storage"
)

func alicePublicKey(t *testing.T) []byte {
	t.Helper()
	key, err := os.ReadFile("../../e2e_tests/resources/openpgp-alice-public.pem")
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// newTestServer starts a server backed by filesystem storage in a temporary directory.
func newTestServer(t *testing.T, opts Options) (*httptest.Server, string) {
	t.Helper()
	baseDir := t.TempDir()
	store, err := storage.NewFileSystemStorage(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(New(store, nil, opts).Handler())
	t.Cleanup(func() {
		ts.Close()
		store.Close()
	})
	return ts, baseDir
}

func noRedirectClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

// uploadKey submits a public key and returns the URL of its status page.
func uploadKey(t *testing.T, ts *httptest.Server, key []byte) (*http.Response, string) {
	t.Helper()
	form := url.Values{}
	form.Set("publicKey", string(key))
	form.Set("duration", internal.ServerAvailableDurations[0].String())
	resp, err := noRedirectClient().PostForm(ts.URL+"/", form)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp, ts.URL + resp.Header.Get("Location")
}

func do(t *testing.T, method, url string, body io.Reader) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := noRedirectClient().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	content, _ := io.ReadAll(resp.Body)
	return resp, string(content)
}

func TestMalformedUUIDIsNotFound(t *testing.T) {
	ts, _ := newTestServer(t, Options{})
	for _, path := range []string{"/not-a-uuid/", "/not-a-uuid/key", "/not-a-uuid/data", "/favicon.ico"} {
		resp, _ := do(t, "GET", ts.URL+path, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", path, resp.StatusCode)
		}
	}
	resp, _ := do(t, "POST", ts.URL+"/not-a-uuid/data", strings.NewReader("data"))
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("POST data: status = %d, want 404", resp.StatusCode)
	}
}

func TestKeyUploadValidation(t *testing.T) {
	ts, _ := newTestServer(t, Options{})
	alicePrivate, err := os.ReadFile("../../e2e_tests/resources/openpgp-alice-private.pem")
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		key  []byte
		want int
	}{
		{"valid key", alicePublicKey(t), http.StatusSeeOther},
		{"script", []byte("<script>alert(1)</script>"), http.StatusBadRequest},
		{"private key", alicePrivate, http.StatusBadRequest},
		{"fake armor", []byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\n\ntest\n-----END PGP PUBLIC KEY BLOCK-----"), http.StatusBadRequest},
		{"too large", bytes.Repeat([]byte("a"), internal.KEY_MAX_SIZE+1), http.StatusRequestEntityTooLarge},
		{"far too large", bytes.Repeat([]byte("a"), 4*internal.KEY_MAX_SIZE), http.StatusRequestEntityTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, _ := uploadKey(t, ts, tt.key)
			if resp.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.want)
			}
		})
	}
}

func TestDataUploadLimit(t *testing.T) {
	ts, baseDir := newTestServer(t, Options{MaxUploadSize: 16})
	_, statusURL := uploadKey(t, ts, alicePublicKey(t))

	resp, _ := do(t, "POST", statusURL+"data", strings.NewReader("first"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("small upload: status = %d, want 200", resp.StatusCode)
	}

	// Both with a known length and with a chunked body of unknown length.
	tooLarge := strings.Repeat("x", 17)
	for name, body := range map[string]io.Reader{
		"content-length": strings.NewReader(tooLarge),
		"chunked":        io.MultiReader(strings.NewReader(tooLarge)),
	} {
		resp, _ := do(t, "POST", statusURL+"data", body)
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: status = %d, want 413", name, resp.StatusCode)
		}
	}

	// A rejected upload must leave the previous data in place, and no temporary files behind.
	if _, content := do(t, "GET", statusURL+"data", nil); content != "first" {
		t.Errorf("data after rejected upload = %q, want %q", content, "first")
	}
	filepath.Walk(baseDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasPrefix(info.Name(), ".") {
			t.Errorf("temporary file left behind: %s", path)
		}
		return nil
	})
}

func TestDataUploadWithoutKeyIsNotFound(t *testing.T) {
	ts, _ := newTestServer(t, Options{})
	resp, _ := do(t, "POST", ts.URL+"/0b0e4b3c-6f0d-4c59-9a55-3c1f0d2f6b11/data", strings.NewReader("data"))
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

// Every request for a status page or a download used to leak an open file.
func TestDataFilesAreClosed(t *testing.T) {
	if _, err := os.Stat("/proc/self/fd"); err != nil {
		t.Skip("needs /proc/self/fd")
	}
	openFiles := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}

	ts, _ := newTestServer(t, Options{})
	_, statusURL := uploadKey(t, ts, alicePublicKey(t))
	do(t, "POST", statusURL+"data", strings.NewReader("data"))
	do(t, "GET", statusURL, nil)

	before := openFiles()
	for i := 0; i < 50; i++ {
		do(t, "GET", statusURL, nil)
		do(t, "GET", statusURL+"data", nil)
	}
	if after := openFiles(); after > before+5 {
		t.Errorf("open files grew from %d to %d", before, after)
	}
}

func TestSecurityHeaders(t *testing.T) {
	ts, _ := newTestServer(t, Options{})
	resp, _ := do(t, "GET", ts.URL+"/", nil)
	for header, want := range map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "DENY",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'",
	} {
		if got := resp.Header.Get(header); !strings.Contains(got, want) {
			t.Errorf("%s = %q, want it to contain %q", header, got, want)
		}
	}
}

func TestDebugShutdown(t *testing.T) {
	ts, _ := newTestServer(t, Options{})
	if resp, _ := do(t, "POST", ts.URL+"/debug/shutdown", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("debug disabled: status = %d, want 404", resp.StatusCode)
	}

	ts, _ = newTestServer(t, Options{Debug: true})
	if resp, _ := do(t, "GET", ts.URL+"/debug/shutdown", nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET: status = %d, want 405", resp.StatusCode)
	}
}
