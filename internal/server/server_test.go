package server

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/madworx/keybin/internal"
	"github.com/madworx/keybin/internal/crypto"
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

func TestStatusPage(t *testing.T) {
	ts, _ := newTestServer(t, Options{})

	// No key is stored under this UUID.
	resp, _ := do(t, "GET", ts.URL+"/0b0e4b3c-6f0d-4c59-9a55-3c1f0d2f6b11/", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown UUID: status = %d, want 404", resp.StatusCode)
	}

	_, statusURL := uploadKey(t, ts, alicePublicKey(t))
	resp, body := do(t, "GET", statusURL, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if want := "EB85 BB5F A33A 75E1 5E94 4E63 F231 550C 4F47 E38E"; !strings.Contains(body, want) {
		t.Errorf("status page does not show the fingerprint %s", want)
	}
	validateHTML(t, []byte(body), "status page")

	if resp, _ := do(t, "POST", statusURL, nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: status = %d, want 405", resp.StatusCode)
	}
}

func TestStorageFull(t *testing.T) {
	baseDir := t.TempDir()
	key := alicePublicKey(t)
	store, err := storage.NewFileSystemStorageWithQuota(baseDir, 2*4096)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(New(store, nil, Options{}).Handler())
	defer ts.Close()
	defer store.Close()

	_, statusURL := uploadKey(t, ts, key)
	if resp, _ := do(t, "POST", statusURL+"data", strings.NewReader("0123456789")); resp.StatusCode != http.StatusOK {
		t.Fatalf("upload within quota: status = %d, want 200", resp.StatusCode)
	}
	// The key and the data file take up one block each.
	if resp, _ := do(t, "POST", statusURL+"data", strings.NewReader("x")); resp.StatusCode != http.StatusInsufficientStorage {
		t.Errorf("upload over quota: status = %d, want 507", resp.StatusCode)
	}
	if resp, _ := uploadKey(t, ts, key); resp.StatusCode != http.StatusInsufficientStorage {
		t.Errorf("key over quota: status = %d, want 507", resp.StatusCode)
	}
}

func TestSeparateMetricsListener(t *testing.T) {
	// By default, metrics are served together with everything else.
	ts, _ := newTestServer(t, Options{})
	if resp, body := do(t, "GET", ts.URL+"/metrics", nil); resp.StatusCode != http.StatusOK || !strings.Contains(body, "# HELP") {
		t.Errorf("default: /metrics status = %d, want 200 with metrics", resp.StatusCode)
	}

	store, err := storage.NewDummyStorage()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(store, nil, Options{MetricsBind: "127.0.0.1:0"})

	main := httptest.NewServer(srv.Handler())
	defer main.Close()
	if resp, _ := do(t, "GET", main.URL+"/metrics", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("main listener: /metrics status = %d, want 404", resp.StatusCode)
	}

	metricsServer := httptest.NewServer(srv.MetricsHandler())
	defer metricsServer.Close()
	if resp, body := do(t, "GET", metricsServer.URL+"/metrics", nil); resp.StatusCode != http.StatusOK || !strings.Contains(body, "# HELP") {
		t.Errorf("metrics listener: /metrics status = %d, want 200 with metrics", resp.StatusCode)
	}
	if resp, _ := do(t, "GET", metricsServer.URL+"/", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("metrics listener: / status = %d, want 404", resp.StatusCode)
	}
}

// encryptFor returns data encrypted for an armored public key.
func encryptFor(t *testing.T, publicKey []byte, data string) []byte {
	t.Helper()
	recipient, err := crypto.ParsePublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	var message bytes.Buffer
	w, err := openpgp.Encrypt(&message, openpgp.EntityList{recipient}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, data)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return message.Bytes()
}

func TestKeyToken(t *testing.T) {
	ts, _ := newTestServer(t, Options{KeyToken: "secret"})

	_, page := do(t, "GET", ts.URL+"/", nil)
	if !strings.Contains(page, `name="token"`) {
		t.Error("upload page has no field for the access token")
	}

	post := func(token string) *http.Response {
		form := url.Values{}
		form.Set("publicKey", string(alicePublicKey(t)))
		form.Set("duration", internal.ServerAvailableDurations[0].String())
		if token != "" {
			form.Set("token", token)
		}
		resp, err := noRedirectClient().PostForm(ts.URL+"/", form)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	for _, token := range []string{"", "wrong", "secre", "secret2"} {
		if resp := post(token); resp.StatusCode != http.StatusForbidden {
			t.Errorf("token %q: status = %d, want 403", token, resp.StatusCode)
		}
	}
	if resp := post("secret"); resp.StatusCode != http.StatusSeeOther {
		t.Errorf("right token: status = %d, want 303", resp.StatusCode)
	}

	// Without a token configured, there is no field for one.
	open, _ := newTestServer(t, Options{})
	if _, page := do(t, "GET", open.URL+"/", nil); strings.Contains(page, `name="token"`) {
		t.Error("upload page asks for a token that is not required")
	}
}

func TestRequireEncryptedData(t *testing.T) {
	ts, _ := newTestServer(t, Options{RequireEncryptedData: true})
	key := alicePublicKey(t)
	_, statusURL := uploadKey(t, ts, key)

	other, err := openpgp.NewEntity("Mallory", "", "mallory@example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	var otherKey bytes.Buffer
	armorWriter, _ := armor.Encode(&otherKey, openpgp.PublicKeyType, nil)
	other.Serialize(armorWriter)
	armorWriter.Close()

	for name, data := range map[string][]byte{
		"empty":             nil,
		"plain text":        []byte("MZ this is not pgp"),
		"for another key":   encryptFor(t, otherKey.Bytes(), "secret"),
		"public key":        key,
		"truncated message": encryptFor(t, key, "secret")[:10],
	} {
		if resp, _ := do(t, "POST", statusURL+"data", bytes.NewReader(data)); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, resp.StatusCode)
		}
	}
	if resp, _ := do(t, "GET", statusURL+"data", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("after rejected uploads: status = %d, want 404", resp.StatusCode)
	}

	message := encryptFor(t, key, strings.Repeat("secret ", 100_000))
	if resp, body := do(t, "POST", statusURL+"data", bytes.NewReader(message)); resp.StatusCode != http.StatusOK {
		t.Fatalf("encrypted message: status = %d (%s), want 200", resp.StatusCode, body)
	}
	if _, body := do(t, "GET", statusURL+"data", nil); body != string(message) {
		t.Error("downloaded file differs from the uploaded message")
	}

	// ASCII armored messages are accepted as well.
	_, statusURL = uploadKey(t, ts, key)
	var armored bytes.Buffer
	armorWriter, _ = armor.Encode(&armored, "PGP MESSAGE", nil)
	armorWriter.Write(encryptFor(t, key, "secret"))
	armorWriter.Close()
	if resp, body := do(t, "POST", statusURL+"data", &armored); resp.StatusCode != http.StatusOK {
		t.Errorf("armored message: status = %d (%s), want 200", resp.StatusCode, body)
	}
}

func TestWriteOnce(t *testing.T) {
	baseDir := t.TempDir()
	store, err := storage.NewFileSystemStorage(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	store.WriteOnce = true
	ts := httptest.NewServer(New(store, nil, Options{WriteOnce: true}).Handler())
	defer ts.Close()
	defer store.Close()

	_, statusURL := uploadKey(t, ts, alicePublicKey(t))
	if resp, _ := do(t, "POST", statusURL+"data", strings.NewReader("first")); resp.StatusCode != http.StatusOK {
		t.Fatalf("first upload: status = %d, want 200", resp.StatusCode)
	}
	if resp, _ := do(t, "POST", statusURL+"data", strings.NewReader("second")); resp.StatusCode != http.StatusConflict {
		t.Errorf("second upload: status = %d, want 409", resp.StatusCode)
	}
	if _, body := do(t, "GET", statusURL+"data", nil); body != "first" {
		t.Errorf("data = %q, want the first upload", body)
	}
}

func TestUploadBytesPerDay(t *testing.T) {
	ts, _ := newTestServer(t, Options{UploadBytesPerDay: 1000})
	key := alicePublicKey(t)

	_, statusURL := uploadKey(t, ts, key)
	if resp, _ := do(t, "POST", statusURL+"data", strings.NewReader(strings.Repeat("x", 800))); resp.StatusCode != http.StatusOK {
		t.Fatalf("upload within allowance: status = %d, want 200", resp.StatusCode)
	}
	_, statusURL = uploadKey(t, ts, key)
	resp, _ := do(t, "POST", statusURL+"data", strings.NewReader(strings.Repeat("x", 800)))
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("upload over allowance: status = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Error("no Retry-After header")
	}
	if resp, _ := do(t, "GET", statusURL+"data", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("rejected upload was stored: status = %d, want 404", resp.StatusCode)
	}
}

func TestNoMetrics(t *testing.T) {
	ts, _ := newTestServer(t, Options{NoMetrics: true})
	if resp, _ := do(t, "GET", ts.URL+"/metrics", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestLogPath(t *testing.T) {
	const id = "0b0e4b3c-6f0d-4c59-9a55-3c1f0d2f6b11"
	for path, want := range map[string]string{
		"/":                 `"/"`,
		"/" + id + "/":      "/0b0e4b3c…/",
		"/" + id + "/data":  "/0b0e4b3c…/data",
		"/" + id + "/key":   "/0b0e4b3c…/key",
		"/" + id + "/other": "(other)",
		"/a\nb":             "(other)",
		"/debug/x\ny":       `"/debug/x\ny"`,
	} {
		if got := logPath(path); got != want {
			t.Errorf("logPath(%q) = %s, want %s", path, got, want)
		}
		if strings.Contains(logPath(path), id) {
			t.Errorf("logPath(%q) contains the whole UUID", path)
		}
	}
}

func TestRequestLog(t *testing.T) {
	var output bytes.Buffer
	log.SetOutput(&output)
	defer log.SetOutput(os.Stderr)

	ts, _ := newTestServer(t, Options{LogRequests: true})
	_, statusURL := uploadKey(t, ts, alicePublicKey(t))
	do(t, "GET", statusURL+"key", nil)

	logged := output.String()
	for _, want := range []string{"client=127.0.0.1 method=POST path=\"/\" status=303", "method=GET path=/", "…/key status=200"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log does not contain %q:\n%s", want, logged)
		}
	}
	if id := strings.Trim(strings.TrimPrefix(statusURL, ts.URL), "/"); strings.Contains(logged, id) {
		t.Error("log contains the whole UUID")
	}
}
