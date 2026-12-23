package server_test

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"alur.work/v2/internal/platform/config"
)

// limited runs a test with rate limits on for its own server and puts the default back afterwards.
func limited(t *testing.T, l config.RateLimits, ipHeader string) {
	t.Helper()
	testRateLimits, testClientIPHeader = l, ipHeader
	t.Cleanup(func() { testRateLimits, testClientIPHeader = config.RateLimits{Off: true}, "remote" })
}

// call sends one request and reports the status, the Retry-After header and the body.
func call(t *testing.T, method, url, body string, headers map[string]string) (int, string, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Retry-After"), string(b)
}

func TestSignInIsLimitedPerAddress(t *testing.T) {
	limited(t, config.RateLimits{AuthPerMinute: 6, APIPerMinute: 100000, MCPPerMinute: 100000}, "remote")
	e, _, _ := setup(t)
	url := e.srv.URL + "/api/v2/auth/magic-link"
	// a burst of five is served, the sixth is not
	for i := 1; i <= 5; i++ {
		if code, _, body := call(t, "POST", url, `{"email":"flood@example.com"}`, nil); code != 202 {
			t.Fatalf("request %d: %d %s", i, code, body)
		}
	}
	code, retry, body := call(t, "POST", url, `{"email":"flood@example.com"}`, nil)
	secs, err := strconv.Atoi(retry)
	if code != 429 || err != nil || secs < 1 || secs > 60 {
		t.Fatalf("the sixth must be refused with a wait: %d Retry-After=%q", code, retry)
	}
	if !strings.Contains(body, `"code":"rate_limited"`) || !strings.Contains(body, `"request_id"`) {
		t.Errorf("the refusal is the API's own error with a request id: %s", body)
	}
	// it is the address that is limited: another e-mail address from the same place is refused too
	if code, _, _ := call(t, "POST", url, `{"email":"someone.else@example.com"}`, nil); code != 429 {
		t.Errorf("a different address from the same client must share the limit: %d", code)
	}
	// reading is not counted
	for i := 0; i < 30; i++ {
		if code, _, _ := call(t, "GET", e.srv.URL+"/api/v2/auth/providers", "", nil); code == 429 {
			t.Fatal("reads must not use up the sign-in allowance")
		}
	}
}

func TestSpoofedAddressHeadersDoNotBuyFreshLimits(t *testing.T) {
	limited(t, config.RateLimits{AuthPerMinute: 6, APIPerMinute: 100000, MCPPerMinute: 100000}, "remote")
	e, _, _ := setup(t)
	url := e.srv.URL + "/api/v2/auth/magic-link"
	refused := 0
	for i := 1; i <= 8; i++ {
		// a caller that makes up a new address every time, in every header it can think of
		h := map[string]string{"X-Forwarded-For": "198.51.100." + strconv.Itoa(i), "CF-Connecting-IP": "203.0.113." + strconv.Itoa(i), "X-Real-IP": "192.0.2." + strconv.Itoa(i)}
		if code, _, _ := call(t, "POST", url, `{"email":"spoof@example.com"}`, h); code == 429 {
			refused++
		}
	}
	if refused != 3 {
		t.Fatalf("with no trusted header the connection's address counts: 5 allowed and 3 refused, got %d refused", refused)
	}
}

func TestATrustedHeaderSeparatesCallersBehindAProxy(t *testing.T) {
	limited(t, config.RateLimits{AuthPerMinute: 6, APIPerMinute: 100000, MCPPerMinute: 100000}, "CF-Connecting-IP")
	e, _, _ := setup(t)
	url := e.srv.URL + "/api/v2/auth/magic-link"
	a := map[string]string{"CF-Connecting-IP": "198.51.100.1"}
	b := map[string]string{"CF-Connecting-IP": "198.51.100.2"}
	for i := 0; i < 5; i++ {
		call(t, "POST", url, `{"email":"a@example.com"}`, a)
	}
	if code, _, _ := call(t, "POST", url, `{"email":"a@example.com"}`, a); code != 429 {
		t.Errorf("the first caller is out of requests: %d", code)
	}
	if code, _, _ := call(t, "POST", url, `{"email":"b@example.com"}`, b); code != 202 {
		t.Errorf("a different caller behind the same proxy must not be held up: %d", code)
	}
}

func TestTheAPILimitIsPerPersonAndPerToken(t *testing.T) {
	limited(t, config.RateLimits{AuthPerMinute: 100000, APIPerMinute: 40, MCPPerMinute: 100000}, "remote")
	e, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	_, tk := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "t", "workspace": "acme", "scope": "read"}, nil)
	agent := bearer(e, tk["token"].(string))

	// ada's browser runs out…
	var got429 bool
	var retry string
	for i := 0; i < 80 && !got429; i++ {
		req, _ := http.NewRequest("GET", e.srv.URL+"/api/v2/workspaces", nil)
		res, err := ada.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode == 429 {
			got429, retry = true, res.Header.Get("Retry-After")
		}
	}
	if !got429 || retry == "" {
		t.Fatal("a person who keeps asking must eventually be told to wait")
	}
	// …and nobody else is held up by it: another person, and ada's own agent, have their own allowance
	if code, _ := bob.do("GET", "/api/v2/workspaces", nil, nil); code != 200 {
		t.Errorf("another person must not be limited by ada's requests: %d", code)
	}
	if code, _ := agent.do("GET", "/api/v2/workspaces", nil, nil); code != 200 {
		t.Errorf("a token has its own allowance, so a runaway agent cannot lock its owner out and the reverse: %d", code)
	}
	// health checks are never limited: a load balancer must always get an answer
	for i := 0; i < 40; i++ {
		if code, _, _ := call(t, "GET", e.srv.URL+"/readyz", "", nil); code != 200 {
			t.Fatalf("readyz was limited: %d", code)
		}
	}
}

func TestMCPCallsAreLimitedPerToken(t *testing.T) {
	limited(t, config.RateLimits{AuthPerMinute: 100000, APIPerMinute: 100000, MCPPerMinute: 8}, "remote")
	read, write, _, _ := mcpSetup(t)
	ok, refused := 0, 0
	for i := 0; i < 12; i++ {
		code, res := rpc(write, "tools/call", map[string]any{"name": "whoami", "arguments": map[string]any{}})
		switch {
		case code == 429:
			refused++
		case code == 200 && res["result"] != nil:
			ok++
		default:
			t.Fatalf("unexpected: %d %v", code, res)
		}
	}
	if ok != 5 || refused != 7 {
		t.Fatalf("a token gets a burst of 5, then waits: %d served, %d refused", ok, refused)
	}
	// another token is a different caller
	if code, _ := rpc(read, "tools/call", map[string]any{"name": "whoami", "arguments": map[string]any{}}); code != 200 {
		t.Errorf("another token must have its own allowance: %d", code)
	}
}
