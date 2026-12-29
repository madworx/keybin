package server

import (
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// maxRateLimitClients bounds the memory used for rate limiting. Clients
// beyond this number share a single allowance.
const maxRateLimitClients = 100_000

// rateLimiter allows each client a number of events per minute. A client
// that has been idle can use a whole minute's allowance at once.
type rateLimiter struct {
	mu        sync.Mutex
	perSecond float64
	burst     float64
	buckets   map[string]*rateBucket
	lastSweep time.Time
	now       func() time.Time
}

type rateBucket struct {
	tokens  float64
	updated time.Time
}

// newRateLimiter returns nil, which allows everything, if perMinute is not positive.
func newRateLimiter(perMinute int) *rateLimiter {
	if perMinute <= 0 {
		return nil
	}
	return newRateLimiterPer(float64(perMinute), time.Minute)
}

// newRateLimiterPer allows each client the given amount per period. It
// returns nil, which allows everything, if amount is not positive.
func newRateLimiterPer(amount float64, period time.Duration) *rateLimiter {
	if amount <= 0 {
		return nil
	}
	return &rateLimiter{
		perSecond: amount / period.Seconds(),
		burst:     amount,
		buckets:   make(map[string]*rateBucket),
		now:       time.Now,
	}
}

// allow reports whether the client may proceed. If not, it also returns how
// long the client should wait before trying again.
func (l *rateLimiter) allow(client string) (bool, time.Duration) {
	return l.allowN(client, 1)
}

// allowN is allow for an event that uses n units of the allowance.
func (l *rateLimiter) allowN(client string, n float64) (bool, time.Duration) {
	if l == nil {
		return true, 0
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)

	bucket, ok := l.buckets[client]
	if !ok {
		if len(l.buckets) >= maxRateLimitClients {
			client = "overflow"
			bucket, ok = l.buckets[client]
		}
		if !ok {
			bucket = &rateBucket{tokens: l.burst, updated: now}
			l.buckets[client] = bucket
		}
	}

	bucket.tokens = math.Min(l.burst, bucket.tokens+now.Sub(bucket.updated).Seconds()*l.perSecond)
	bucket.updated = now

	if bucket.tokens < n {
		wait := time.Duration((n - bucket.tokens) / l.perSecond * float64(time.Second))
		return false, wait
	}
	bucket.tokens -= n
	return true, 0
}

// sweep forgets clients that have their full allowance again.
func (l *rateLimiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < time.Minute {
		return
	}
	l.lastSweep = now
	for client, bucket := range l.buckets {
		if bucket.tokens+now.Sub(bucket.updated).Seconds()*l.perSecond >= l.burst {
			delete(l.buckets, client)
		}
	}
}

// clientAddr returns the address of the client that sent the request. The
// X-Forwarded-For header is only used when the request comes from a trusted
// proxy: anyone else could put any address there.
func (s *Server) clientAddr(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	addr = addr.Unmap().WithZone("")

	if !s.isTrustedProxy(addr) {
		return addr, true
	}
	if len(r.Header.Values("X-Forwarded-For")) == 0 {
		// Either a local client, or a proxy that does not tell who its
		// clients are: they then all count as one client, a local one.
		s.warnMissingForwardedFor.Do(func() {
			log.Printf("warning: request from trusted proxy %s without X-Forwarded-For header. "+
				"If this is a reverse proxy, configure it to send the header: "+
				"otherwise all its clients share one rate limit", addr)
		})
	}

	// Each proxy appends the address it received the request from, so the
	// last address that is not one of our proxies is the client.
	forwarded := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(forwarded) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(strings.TrimSpace(forwarded[i]))
		if err != nil {
			break
		}
		hop = hop.Unmap().WithZone("")
		if !s.isTrustedProxy(hop) {
			return hop, true
		}
	}
	return addr, true
}

func (s *Server) isTrustedProxy(addr netip.Addr) bool {
	for _, prefix := range s.opts.TrustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// rateLimitKey identifies a client for rate limiting. IPv6 clients usually
// have a whole /64 network of addresses to choose from, so that is the unit.
func rateLimitKey(addr netip.Addr, ok bool) string {
	if !ok {
		return "unknown"
	}
	if addr.Is6() {
		if prefix, err := addr.Prefix(64); err == nil {
			return prefix.String()
		}
	}
	return addr.String()
}

// allowRequest applies the rate limits. If the client has exceeded one, it
// responds with "429 Too Many Requests" and returns false.
func (s *Server) allowRequest(w http.ResponseWriter, r *http.Request) bool {
	if s.requestLimiter == nil && s.uploadLimiter == nil {
		return true
	}
	client := rateLimitKey(s.clientAddr(r))

	ok, wait := s.requestLimiter.allow(client)
	if ok && r.Method == http.MethodPost {
		// Uploads use storage, so they have a stricter limit of their own.
		ok, wait = s.uploadLimiter.allow(client)
	}
	if !ok {
		tooManyRequests(w, wait)
	}
	return ok
}

func tooManyRequests(w http.ResponseWriter, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
	http.Error(w, "Too many requests. Please try again later.", http.StatusTooManyRequests)
}

// uploadBudgetError is returned by budgetReader when the client has used up
// its allowance of uploaded bytes.
type uploadBudgetError struct {
	wait time.Duration
}

func (e *uploadBudgetError) Error() string {
	return "upload allowance exceeded"
}

// budgetReader counts everything read through it against the allowance of
// uploaded bytes of a client.
type budgetReader struct {
	reader  io.Reader
	limiter *rateLimiter
	client  string
}

func (r *budgetReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		if ok, wait := r.limiter.allowN(r.client, float64(n)); !ok {
			return 0, &uploadBudgetError{wait: wait}
		}
	}
	return n, err
}

// ParseTrustedProxies parses a comma separated list of IP addresses and
// networks in CIDR notation.
func ParseTrustedProxies(list string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			addr, addrErr := netip.ParseAddr(item)
			if addrErr != nil {
				return nil, err
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}
