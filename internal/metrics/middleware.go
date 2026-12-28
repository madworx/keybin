package metrics

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ResponseWriter wrapper to capture status code
type responseWriter struct {
	http.ResponseWriter
	statusCode int
	written    bool
}

func (rw *responseWriter) WriteHeader(code int) {
	if !rw.written {
		rw.statusCode = code
		rw.written = true
		rw.ResponseWriter.WriteHeader(code)
	}
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if !rw.written {
		rw.WriteHeader(http.StatusOK)
	}
	return rw.ResponseWriter.Write(b)
}

// Unwrap gives http.ResponseController access to the underlying ResponseWriter.
func (rw *responseWriter) Unwrap() http.ResponseWriter {
	return rw.ResponseWriter
}

// normalizeMethod keeps the number of distinct label values bounded: clients
// can send any string as the request method.
func normalizeMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions:
		return method
	}
	return "OTHER"
}

// HTTPMetricsMiddleware wraps an HTTP handler with metrics collection
func HTTPMetricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		// Wrap response writer to capture status code
		wrapped := &responseWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
			written:        false,
		}

		// Call the next handler
		next.ServeHTTP(wrapped, r)

		// Record metrics
		duration := time.Since(start)
		endpoint := normalizeEndpoint(r.URL.Path)
		status := strconv.Itoa(wrapped.statusCode)
		method := normalizeMethod(r.Method)

		HTTPRequestDuration.WithLabelValues(method, endpoint, status).Observe(duration.Seconds())
		HTTPRequestsTotal.WithLabelValues(method, endpoint, status).Inc()
	})
}

// normalizeEndpoint converts specific UUIDs to generic patterns for better cardinality
func normalizeEndpoint(path string) string {
	if path == "/" {
		return "/"
	}
	if strings.HasPrefix(path, "/static/") {
		return "/static/*"
	}
	if strings.HasPrefix(path, "/debug/") {
		return "/debug/*"
	}
	if path == "/metrics" {
		return "/metrics"
	}

	// Pattern: /<uuid>/
	// Pattern: /<uuid>/key
	// Pattern: /<uuid>/data
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 1 {
		return "/:uuid/"
	}
	if len(parts) == 2 {
		switch parts[1] {
		case "key":
			return "/:uuid/key"
		case "data":
			return "/:uuid/data"
		default:
			return "/:uuid/*"
		}
	}

	return "/unknown"
}
