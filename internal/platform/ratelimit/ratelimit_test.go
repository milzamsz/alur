package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTest(perMinute, burst int) (*Limiter, *clock) {
	c := &clock{t: time.Unix(1_700_000_000, 0)}
	l := New(perMinute, burst)
	l.now = c.now
	return l, c
}

func TestABurstIsAllowedThenRefusedThenRefills(t *testing.T) {
	l, c := newTest(60, 3) // one a second, up to 3 at once
	for i := 0; i < 3; i++ {
		if ok, _ := l.Take("a"); !ok {
			t.Fatalf("request %d of the burst was refused", i+1)
		}
	}
	ok, wait := l.Take("a")
	if ok || wait <= 0 || wait > time.Second {
		t.Fatalf("the fourth must be refused with a wait of up to a second, got %v %v", ok, wait)
	}
	// a refusal does not borrow from the future: after the wait the very next request passes
	c.advance(wait)
	if ok, _ := l.Take("a"); !ok {
		t.Fatal("after the stated wait the request must be allowed")
	}
	if ok, _ := l.Take("a"); ok {
		t.Fatal("and only one: the bucket was empty again")
	}
	// ten refused requests in a row cost nothing: a second later there is exactly one token
	for i := 0; i < 10; i++ {
		l.Take("a")
	}
	c.advance(time.Second)
	if ok, _ := l.Take("a"); !ok {
		t.Fatal("refusals must not push the next allowed request further away")
	}
}

func TestKeysAreIndependent(t *testing.T) {
	l, _ := newTest(60, 1)
	if ok, _ := l.Take("a"); !ok {
		t.Fatal("first request refused")
	}
	if ok, _ := l.Take("b"); !ok {
		t.Fatal("another caller must not be held up by the first")
	}
	if ok, _ := l.Take("a"); ok {
		t.Fatal("the first caller is out of requests")
	}
}

func TestIdleBucketsAreForgottenWithoutChangingAnyone(t *testing.T) {
	l, c := newTest(60, 5)
	for i := 0; i < 1000; i++ {
		l.Take("ip:" + strconv.Itoa(i))
	}
	if l.Size() != 1000 {
		t.Fatalf("tracking %d", l.Size())
	}
	c.advance(2 * time.Minute)
	l.Take("new") // any request triggers the sweep
	if l.Size() != 1 {
		t.Fatalf("idle keys must be dropped, still tracking %d", l.Size())
	}
	// a caller that was dropped starts with a full bucket, which is what it would have had anyway
	for i := 0; i < 5; i++ {
		if ok, _ := l.Take("ip:7"); !ok {
			t.Fatal("a returning caller has a full bucket")
		}
	}
	// a caller that is still draining is NOT dropped early
	l2, c2 := newTest(6, 2) // one every ten seconds, fills in 20s
	l2.Take("busy")
	l2.Take("busy")
	c2.advance(61 * time.Second) // sweeps happen, but fill time is 21s so this one is idle past it
	if ok, _ := l2.Take("busy"); !ok {
		t.Fatal("after the bucket has refilled the caller is served")
	}
}

func TestMiddlewareAnswersTheStandardWay(t *testing.T) {
	l, _ := newTest(60, 1)
	h := l.Middleware(func(*http.Request) string { return "k" }, false)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(204)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 204 {
		t.Fatalf("first: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	secs, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if rec.Code != 429 || err != nil || secs < 1 {
		t.Fatalf("second: %d Retry-After=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if body := rec.Body.String(); !strings.Contains(body, `"code":"rate_limited"`) || !strings.Contains(body, "try again in") {
		t.Fatalf("the refusal uses the API's error shape: %s", body)
	}
}

func TestOnlyUnsafeRequestsAreCountedWhenAsked(t *testing.T) {
	l, _ := newTest(60, 1)
	h := l.Middleware(func(*http.Request) string { return "k" }, true)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	for i := 0; i < 20; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		if rec.Code == 429 {
			t.Fatal("reads must not be counted")
		}
	}
	post := func() int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/", nil))
		return rec.Code
	}
	if post() == 429 || post() != 429 {
		t.Fatal("the first POST passes and the second is refused")
	}
}

func TestClientIP(t *testing.T) {
	req := func(remote string, hdr map[string]string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		return r
	}
	for _, c := range []struct {
		name   string
		header string
		r      *http.Request
		want   string
	}{
		{"connection address by default", "remote", req("203.0.113.9:5555", nil), "ip:203.0.113.9"},
		{"empty setting is the connection too", "", req("203.0.113.9:5555", nil), "ip:203.0.113.9"},
		{"a header nobody trusts is ignored", "remote", req("203.0.113.9:5555", map[string]string{"CF-Connecting-IP": "1.2.3.4", "X-Forwarded-For": "1.2.3.4"}), "ip:203.0.113.9"},
		{"the trusted header wins", "CF-Connecting-IP", req("10.0.0.2:80", map[string]string{"CF-Connecting-IP": "198.51.100.7"}), "ip:198.51.100.7"},
		{"x-forwarded-for takes the address the proxy added, the last", "X-Forwarded-For", req("10.0.0.2:80", map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.7"}), "ip:198.51.100.7"},
		{"a missing header falls back to the connection", "CF-Connecting-IP", req("203.0.113.9:5555", nil), "ip:203.0.113.9"},
		{"a garbage header falls back to the connection", "CF-Connecting-IP", req("203.0.113.9:5555", map[string]string{"CF-Connecting-IP": "not-an-ip"}), "ip:203.0.113.9"},
		{"ipv6 is grouped by /64", "remote", req("[2001:db8:1:2:aaaa:bbbb:cccc:dddd]:80", nil), "ip:2001:db8:1:2::/64"},
		{"another address of the same /64 is the same key", "remote", req("[2001:db8:1:2:1111:2222:3333:4444]:80", nil), "ip:2001:db8:1:2::/64"},
	} {
		if got := ClientIP(c.header)(c.r); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBearerKeyDoesNotKeepTheToken(t *testing.T) {
	ip := func(*http.Request) string { return "ip:x" }
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer alur_supersecrettoken")
	k := Bearer(ip)(r)
	if !strings.HasPrefix(k, "bearer:") || strings.Contains(k, "supersecret") {
		t.Fatalf("the key must stand for the token without containing it: %q", k)
	}
	if Bearer(ip)(httptest.NewRequest("POST", "/mcp", nil)) != "ip:x" {
		t.Fatal("without a token it is the address")
	}
}
