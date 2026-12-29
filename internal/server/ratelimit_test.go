package server

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/madworx/keybin/internal/storage"
)

func TestRateLimiter(t *testing.T) {
	now := time.Now()
	limiter := newRateLimiter(60)
	limiter.now = func() time.Time { return now }

	for i := 0; i < 60; i++ {
		if ok, _ := limiter.allow("a"); !ok {
			t.Fatalf("request %d was rejected", i+1)
		}
	}
	ok, wait := limiter.allow("a")
	if ok {
		t.Fatal("request over the limit was allowed")
	}
	if wait <= 0 || wait > time.Second {
		t.Errorf("wait = %v, want up to one second", wait)
	}
	if ok, _ := limiter.allow("b"); !ok {
		t.Error("another client was rejected")
	}

	// One request per second becomes available again.
	now = now.Add(2 * time.Second)
	for i := 0; i < 2; i++ {
		if ok, _ := limiter.allow("a"); !ok {
			t.Errorf("request %d after waiting was rejected", i+1)
		}
	}
	if ok, _ := limiter.allow("a"); ok {
		t.Error("third request after waiting two seconds was allowed")
	}

	// Idle clients are forgotten.
	now = now.Add(2 * time.Minute)
	limiter.allow("c")
	if _, exists := limiter.buckets["a"]; exists {
		t.Error("idle client was not forgotten")
	}

	if ok, _ := newRateLimiter(0).allow("a"); !ok {
		t.Error("disabled rate limiter rejected a request")
	}
}

func TestRateLimiterBoundsMemory(t *testing.T) {
	limiter := newRateLimiter(1)
	for i := 0; i < maxRateLimitClients+10; i++ {
		limiter.allow(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}).String())
	}
	if got := len(limiter.buckets); got > maxRateLimitClients+1 {
		t.Errorf("tracking %d clients, want at most %d", got, maxRateLimitClients+1)
	}
	// Clients that are not tracked share one allowance, which is used up by now.
	if ok, _ := limiter.allow("192.0.2.1"); ok {
		t.Error("untracked client was allowed beyond the shared allowance")
	}
}

func TestClientAddr(t *testing.T) {
	proxies, err := ParseTrustedProxies("127.0.0.0/8, ::1, 10.0.0.5")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(nil, nil, Options{TrustedProxies: proxies})

	tests := []struct {
		name       string
		remoteAddr string
		forwarded  []string
		want       string
	}{
		{"direct", "203.0.113.7:1234", nil, "203.0.113.7"},
		{"direct, header is not trusted", "203.0.113.7:1234", []string{"198.51.100.1"}, "203.0.113.7"},
		{"via proxy", "127.0.0.1:1234", []string{"198.51.100.1"}, "198.51.100.1"},
		{"via proxy, client sent its own header", "127.0.0.1:1234", []string{"192.0.2.99, 198.51.100.1"}, "198.51.100.1"},
		{"via two proxies", "127.0.0.1:1234", []string{"198.51.100.1, 10.0.0.5"}, "198.51.100.1"},
		{"several headers", "127.0.0.1:1234", []string{"192.0.2.99", "198.51.100.1"}, "198.51.100.1"},
		{"proxy without header", "127.0.0.1:1234", nil, "127.0.0.1"},
		{"proxy with garbage header", "127.0.0.1:1234", []string{"not an address"}, "127.0.0.1"},
		{"IPv6 proxy", "[::1]:1234", []string{"2001:db8::1"}, "2001:db8::1"},
		{"IPv4-mapped", "[::ffff:203.0.113.7]:1234", nil, "203.0.113.7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = tt.remoteAddr
			for _, value := range tt.forwarded {
				req.Header.Add("X-Forwarded-For", value)
			}
			got, ok := srv.clientAddr(req)
			if !ok || got.String() != tt.want {
				t.Errorf("clientAddr() = %v, %v, want %s", got, ok, tt.want)
			}
		})
	}

	// All addresses of an IPv6 /64 network count as one client.
	a := rateLimitKey(netip.MustParseAddr("2001:db8:1:2::1"), true)
	b := rateLimitKey(netip.MustParseAddr("2001:db8:1:2:ffff::9"), true)
	c := rateLimitKey(netip.MustParseAddr("2001:db8:1:3::1"), true)
	if a != b || a == c {
		t.Errorf("rateLimitKey: %s, %s, %s", a, b, c)
	}

	if _, err := ParseTrustedProxies("10.0.0.0/8,nonsense"); err == nil {
		t.Error("ParseTrustedProxies() accepted nonsense")
	}
}

func TestRateLimitedRequests(t *testing.T) {
	store, err := storage.NewDummyStorage()
	if err != nil {
		t.Fatal(err)
	}
	proxies, _ := ParseTrustedProxies("127.0.0.0/8,::1")
	srv := New(store, nil, Options{RequestsPerMinute: 5, UploadsPerMinute: 2, TrustedProxies: proxies})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	request := func(method, client string) *http.Response {
		req, err := http.NewRequest(method, ts.URL+"/", strings.NewReader(""))
		if err != nil {
			t.Fatal(err)
		}
		// The test server is reached through the loopback interface, like a local reverse proxy.
		req.Header.Set("X-Forwarded-For", client)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}

	// Uploads have the stricter limit. The requests are invalid, but still count.
	for i := 0; i < 2; i++ {
		if resp := request("POST", "198.51.100.1"); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("upload %d: status = %d, want 400", i+1, resp.StatusCode)
		}
	}
	resp := request("POST", "198.51.100.1")
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("upload over the limit: status = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Error("no Retry-After header")
	}

	// Other requests are still allowed, up to their own limit.
	for i := 0; i < 2; i++ {
		if resp := request("GET", "198.51.100.1"); resp.StatusCode != http.StatusOK {
			t.Errorf("request %d: status = %d, want 200", i+1, resp.StatusCode)
		}
	}
	if resp := request("GET", "198.51.100.1"); resp.StatusCode != http.StatusTooManyRequests {
		t.Errorf("request over the limit: status = %d, want 429", resp.StatusCode)
	}

	// Another client is not affected, and neither are the metrics.
	if resp := request("GET", "198.51.100.2"); resp.StatusCode != http.StatusOK {
		t.Errorf("other client: status = %d, want 200", resp.StatusCode)
	}
	metricsResp, err := http.Get(ts.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	metricsResp.Body.Close()
	if metricsResp.StatusCode != http.StatusOK {
		t.Errorf("/metrics: status = %d, want 200", metricsResp.StatusCode)
	}
}
