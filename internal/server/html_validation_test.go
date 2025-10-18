package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/madworx/keybin/internal"
	"github.com/madworx/keybin/internal/storage"
	"golang.org/x/net/html"
)

// TestHTMLValidation_UploadPage validates the upload page HTML
func TestHTMLValidation_UploadPage(t *testing.T) {
	store, err := storage.NewDummyStorage()
	if err != nil {
		t.Fatalf("Failed to create dummy storage: %v", err)
	}
	srv := New(store, nil, false)

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()

	srv.rootHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", w.Code)
	}

	validateHTML(t, w.Body.Bytes(), "upload page")
	validateHTMLStructure(t, w.Body.Bytes(), "upload page", []string{
		"html", "head", "title", "body", "form", "textarea", "select", "input",
	})
	
	// Validate specific form elements exist
	body := w.Body.String()
	if !strings.Contains(body, `id="publicKey"`) {
		t.Error("Upload page missing publicKey textarea")
	}
	if !strings.Contains(body, `id="duration"`) {
		t.Error("Upload page missing duration select")
	}
	if !strings.Contains(body, `id="submit"`) {
		t.Error("Upload page missing submit button")
	}
	if !strings.Contains(strings.ToLower(body), `<!doctype html>`) {
		t.Error("Upload page missing DOCTYPE declaration")
	}
}

// TestHTMLValidation_InfoPageNotReady validates the info page when file is not ready
func TestHTMLValidation_InfoPageNotReady(t *testing.T) {
	// Use filesystem storage since DummyStorage always returns data
	tmpDir := t.TempDir()
	store, err := storage.NewFileSystemStorage(tmpDir)
	if err != nil {
		t.Fatalf("Failed to create filesystem storage: %v", err)
	}
	defer store.Close()
	srv := New(store, nil, false)

	// Store a key but no data
	testUUID := uuid.New()
	err = store.StoreKey(testUUID, []byte("test key"), 1*time.Hour)
	if err != nil {
		t.Fatalf("Failed to store key: %v", err)
	}

	req := httptest.NewRequest("GET", "/"+testUUID.String()+"/", nil)
	w := httptest.NewRecorder()

	srv.uuidActionHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", w.Code)
	}

	validateHTML(t, w.Body.Bytes(), "info page (not ready)")
	validateHTMLStructure(t, w.Body.Bytes(), "info page (not ready)", []string{
		"html", "head", "title", "body", "h1", "p",
	})

	// Validate content
	body := w.Body.String()
	if !strings.Contains(body, "not yet ready for download") {
		t.Error("Info page should contain 'not yet ready for download' message")
	}
	if !strings.Contains(strings.ToLower(body), `<!doctype html>`) {
		t.Error("Info page missing DOCTYPE declaration")
	}
}

// TestHTMLValidation_InfoPageReady validates the info page when file is ready
func TestHTMLValidation_InfoPageReady(t *testing.T) {
	store, err := storage.NewDummyStorage()
	if err != nil {
		t.Fatalf("Failed to create dummy storage: %v", err)
	}
	srv := New(store, nil, false)

	// Store both key and data
	testUUID := uuid.New()
	err = store.StoreKey(testUUID, []byte("test key"), 1*time.Hour)
	if err != nil {
		t.Fatalf("Failed to store key: %v", err)
	}
	err = store.StoreData(testUUID, io.NopCloser(strings.NewReader("test data")))
	if err != nil {
		t.Fatalf("Failed to store data: %v", err)
	}

	req := httptest.NewRequest("GET", "/"+testUUID.String()+"/", nil)
	w := httptest.NewRecorder()

	srv.uuidActionHandler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d", w.Code)
	}

	validateHTML(t, w.Body.Bytes(), "info page (ready)")
	validateHTMLStructure(t, w.Body.Bytes(), "info page (ready)", []string{
		"html", "head", "title", "body", "h1", "p", "a",
	})

	// Validate content
	body := w.Body.String()
	if !strings.Contains(body, "Download file here") {
		t.Error("Info page should contain 'Download file here' link")
	}
	if !strings.Contains(strings.ToLower(body), `<!doctype html>`) {
		t.Error("Info page missing DOCTYPE declaration")
	}
}

// TestHTMLValidation_AllPagesHaveDoctype ensures all HTML pages have DOCTYPE
func TestHTMLValidation_AllPagesHaveDoctype(t *testing.T) {
	store, err := storage.NewDummyStorage()
	if err != nil {
		t.Fatalf("Failed to create dummy storage: %v", err)
	}
	srv := New(store, nil, false)

	testCases := []struct {
		name    string
		method  string
		path    string
		setup   func() string
	}{
		{
			name:   "upload page",
			method: "GET",
			path:   "/",
			setup:  func() string { return "/" },
		},
		{
			name:   "info page not ready",
			method: "GET",
			path:   "",
			setup: func() string {
				testUUID := uuid.New()
				store.StoreKey(testUUID, []byte("key"), 1*time.Hour)
				return "/" + testUUID.String() + "/"
			},
		},
		{
			name:   "info page ready",
			method: "GET",
			path:   "",
			setup: func() string {
				testUUID := uuid.New()
				store.StoreKey(testUUID, []byte("key"), 1*time.Hour)
				store.StoreData(testUUID, io.NopCloser(strings.NewReader("data")))
				return "/" + testUUID.String() + "/"
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.setup()
			req := httptest.NewRequest(tc.method, path, nil)
			w := httptest.NewRecorder()

			srv.rootHandler(w, req)

			body := w.Body.String()
			if !strings.HasPrefix(strings.ToLower(body), "<!doctype html>") {
				t.Errorf("%s: missing or incorrect DOCTYPE declaration", tc.name)
			}
		})
	}
}

// TestHTMLValidation_FormSubmission validates that the upload form can be submitted
func TestHTMLValidation_FormSubmission(t *testing.T) {
	store, err := storage.NewDummyStorage()
	if err != nil {
		t.Fatalf("Failed to create dummy storage: %v", err)
	}
	srv := New(store, nil, false)

	// Test form submission
	formData := url.Values{}
	formData.Set("publicKey", "-----BEGIN PGP PUBLIC KEY BLOCK-----\ntest\n-----END PGP PUBLIC KEY BLOCK-----")
	formData.Set("duration", internal.ServerAvailableDurations[0].String())

	req := httptest.NewRequest("POST", "/", strings.NewReader(formData.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()

	srv.rootHandler(w, req)

	if w.Code != http.StatusSeeOther {
		t.Fatalf("Expected redirect (303), got %d", w.Code)
	}

	location := w.Header().Get("Location")
	if location == "" {
		t.Error("Expected Location header after form submission")
	}
	if !strings.HasPrefix(location, "/") || !strings.HasSuffix(location, "/") {
		t.Errorf("Expected location to be UUID path, got: %s", location)
	}
}

// TestHTMLValidation_TemplateSafety validates that templates properly escape content
func TestHTMLValidation_TemplateSafety(t *testing.T) {
	// Test that the templates don't execute JavaScript or other malicious content
	ctx := context.Background()
	buf := &bytes.Buffer{}

	// Test with potentially malicious title
	err := baseTemplate("<script>alert('xss')</script>", infoTemplate(false)).Render(ctx, buf)
	if err != nil {
		t.Fatalf("Failed to render template: %v", err)
	}

	body := buf.String()
	// Templ should escape the script tag
	if strings.Contains(body, "<script>alert") {
		t.Error("Template did not properly escape script tag in title")
	}
	if !strings.Contains(body, "&lt;script&gt;") {
		t.Error("Template should have HTML-escaped the script tag")
	}
}

// validateHTML parses HTML and ensures it's well-formed
func validateHTML(t *testing.T, htmlBytes []byte, pageName string) {
	t.Helper()

	// Parse the HTML
	doc, err := html.Parse(bytes.NewReader(htmlBytes))
	if err != nil {
		t.Errorf("%s: HTML parsing failed: %v", pageName, err)
		return
	}

	// Validate basic structure
	if doc == nil {
		t.Errorf("%s: parsed document is nil", pageName)
		return
	}

	// Check for basic HTML structure
	var errors []string
	validateNode(doc, &errors)

	if len(errors) > 0 {
		t.Errorf("%s: HTML validation errors:\n  %s", pageName, strings.Join(errors, "\n  "))
	}
}

// validateNode recursively checks HTML nodes for common issues
func validateNode(n *html.Node, errors *[]string) {
	if n.Type == html.ElementNode {
		// Check for common HTML mistakes
		switch n.Data {
		case "img":
			if !hasAttribute(n, "alt") {
				*errors = append(*errors, "img tag missing alt attribute")
			}
		case "input":
			inputType := getAttributeValue(n, "type")
			if inputType == "submit" || inputType == "button" {
				// Submit/button inputs should have a value
				if !hasAttribute(n, "value") {
					*errors = append(*errors, "submit/button input missing value attribute")
				}
			}
		case "form":
			if !hasAttribute(n, "method") {
				*errors = append(*errors, "form tag missing method attribute")
			}
		case "label":
			if !hasAttribute(n, "for") {
				*errors = append(*errors, "label tag missing for attribute")
			}
		case "textarea", "select":
			if !hasAttribute(n, "id") && !hasAttribute(n, "name") {
				*errors = append(*errors, n.Data+" tag missing id or name attribute")
			}
		}

		// Check for duplicate IDs (would need to track seen IDs across entire tree)
		// This is a simplified check - in production you'd want a more comprehensive check
	}

	// Recurse through children
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		validateNode(c, errors)
	}
}

// validateHTMLStructure ensures expected elements exist
func validateHTMLStructure(t *testing.T, htmlBytes []byte, pageName string, expectedElements []string) {
	t.Helper()

	doc, err := html.Parse(bytes.NewReader(htmlBytes))
	if err != nil {
		t.Fatalf("%s: failed to parse HTML: %v", pageName, err)
	}

	foundElements := make(map[string]bool)
	findElements(doc, foundElements)

	for _, elem := range expectedElements {
		if !foundElements[elem] {
			t.Errorf("%s: missing expected element: <%s>", pageName, elem)
		}
	}
}

// findElements recursively finds all element types in the HTML tree
func findElements(n *html.Node, found map[string]bool) {
	if n.Type == html.ElementNode {
		found[n.Data] = true
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		findElements(c, found)
	}
}

// hasAttribute checks if a node has a specific attribute
func hasAttribute(n *html.Node, attrName string) bool {
	for _, attr := range n.Attr {
		if attr.Key == attrName {
			return true
		}
	}
	return false
}

// getAttributeValue gets the value of an attribute, or empty string if not found
func getAttributeValue(n *html.Node, attrName string) string {
	for _, attr := range n.Attr {
		if attr.Key == attrName {
			return attr.Val
		}
	}
	return ""
}
