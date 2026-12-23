// Package ratelimit slows down callers that ask too much, and says so the standard way: 429 with
// Retry-After and the API's usual error shape.
//
// Each key (a client address, a person, a token) has a token bucket: it holds up to a burst of requests
// and refills steadily. The state is in this process, so with several instances a caller gets the limit
// per instance, which is still a limit; the point is to stop a flood of sign-in e-mails or a runaway agent,
// not to meter usage exactly.
package ratelimit

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/httpx"
)

type entry struct {
	lim  *rate.Limiter
	seen time.Time
}

// Limiter holds one bucket per key.
type Limiter struct {
	mu        sync.Mutex
	entries   map[string]*entry
	rate      rate.Limit
	burst     int
	fill      time.Duration // how long an untouched bucket takes to be full again
	lastSweep time.Time
	now       func() time.Time
}

// New makes a limiter that allows perMinute requests a minute per key, in bursts of up to burst.
func New(perMinute, burst int) *Limiter {
	r := rate.Limit(float64(perMinute) / 60)
	return &Limiter{
		entries: map[string]*entry{}, rate: r, burst: burst, now: time.Now,
		fill: time.Duration(float64(burst)/float64(r)*float64(time.Second)) + time.Second,
	}
}

// Take spends one request for key. When the bucket is empty it says how long to wait.
func (l *Limiter) Take(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	e := l.entries[key]
	if e == nil {
		e = &entry{lim: rate.NewLimiter(l.rate, l.burst)}
		l.entries[key] = e
	}
	e.seen = now
	res := e.lim.ReserveN(now, 1)
	if d := res.DelayFrom(now); d > 0 {
		res.CancelAt(now) // a refused request does not borrow against the future
		return false, d
	}
	return true, 0
}

// sweep drops buckets nobody has touched for as long as a bucket takes to refill. Such a bucket is full,
// so forgetting it changes nothing for the caller; it only keeps memory to the callers that are active.
func (l *Limiter) sweep(now time.Time) {
	if now.Sub(l.lastSweep) < time.Minute {
		return
	}
	l.lastSweep = now
	for k, e := range l.entries {
		if now.Sub(e.seen) > l.fill {
			delete(l.entries, k)
		}
	}
}

// Size is how many keys are being tracked, for tests and metrics.
func (l *Limiter) Size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.entries)
}

// Middleware refuses a request when its key is out of requests. If onlyUnsafe is set, reads pass without
// being counted: sign-in and token calls are the ones that cost something or can be abused.
func (l *Limiter) Middleware(key func(*http.Request) string, onlyUnsafe bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if onlyUnsafe && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions) {
				next.ServeHTTP(w, r)
				return
			}
			if ok, wait := l.Take(key(r)); !ok {
				secs := int(wait/time.Second) + 1 // round up: never tell a caller to retry too early
				w.Header().Set("Retry-After", strconv.Itoa(secs))
				httpx.WriteError(w, &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited",
					Message: "too many requests; try again in " + strconv.Itoa(secs) + " seconds"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RemoteAddr is the setting that means "use the address of the connection".
const RemoteAddr = "remote"

// ClientIP finds who is calling. With header "remote" it is the connection's address. With a header name
// (CF-Connecting-IP behind Cloudflare, X-Forwarded-For behind a single proxy) it is what that header says,
// which is only safe when the server cannot be reached except through that proxy: anyone who can reach it
// directly can write the header. An IPv6 address is reduced to its /64, so rotating through the addresses of
// one network does not give a caller fresh buckets.
func ClientIP(header string) func(*http.Request) string {
	return func(r *http.Request) string {
		raw := ""
		if header != "" && !strings.EqualFold(header, RemoteAddr) {
			raw = strings.TrimSpace(r.Header.Get(header))
			if strings.EqualFold(header, "X-Forwarded-For") { // the proxy appends the address it saw, last
				parts := strings.Split(raw, ",")
				raw = strings.TrimSpace(parts[len(parts)-1])
			}
		}
		ip := net.ParseIP(raw)
		if ip == nil {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			ip = net.ParseIP(host)
		}
		if ip == nil {
			return "ip:unknown"
		}
		if v4 := ip.To4(); v4 != nil {
			return "ip:" + v4.String()
		}
		return "ip:" + ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
	}
}

// Principal keys the signed-in caller: a token gets its own bucket, so a runaway agent does not slow the
// person's browser, and a person is their user id. Without either it falls back to the address.
func Principal(ip func(*http.Request) string) func(*http.Request) string {
	return func(r *http.Request) string {
		if t, ok := auth.TokenFrom(r.Context()); ok {
			return "token:" + t.ID.String()
		}
		if u, ok := auth.FromContext(r.Context()); ok {
			return "user:" + u.ID.String()
		}
		return ip(r)
	}
}

// Bearer keys a request by its bearer token without keeping the token: a hash stands for it.
func Bearer(ip func(*http.Request) string) func(*http.Request) string {
	return func(r *http.Request) string {
		if h, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && h != "" {
			sum := sha256.Sum256([]byte(h))
			return "bearer:" + hex.EncodeToString(sum[:8])
		}
		return ip(r)
	}
}
