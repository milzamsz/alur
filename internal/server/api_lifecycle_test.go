package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestErrorBodiesCarryTheRequestID(t *testing.T) {
	e, _, _ := setup(t)
	get := func(path, id string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
		if id != "" {
			req.Header.Set("X-Request-ID", id)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	res, body := get("/api/v2/me", "")
	hdr := res.Header.Get("X-Request-ID")
	if res.StatusCode != 401 || hdr == "" || !strings.Contains(body, `"request_id":"`+hdr+`"`) {
		t.Errorf("a generated id must be in the header and the body: %d %q %s", res.StatusCode, hdr, body)
	}
	// an id the caller sends is kept, so a person can quote their own
	res, body = get("/api/v2/workspaces/none/projects", "client-chosen-123")
	if res.Header.Get("X-Request-ID") != "client-chosen-123" || !strings.Contains(body, `"request_id":"client-chosen-123"`) {
		t.Errorf("a caller's id must be echoed: %q %s", res.Header.Get("X-Request-ID"), body)
	}
	// every kind of failure has one: validation, not found, and a missing route
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	for name, f := range map[string]func() map[string]any{
		"validation": func() map[string]any {
			_, b := ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "!", "name": ""}, nil)
			return b
		},
		"not found": func() map[string]any {
			_, b := ada.do("GET", "/api/v2/workspaces/nope/projects", nil, nil)
			return b
		},
		"no such route": func() map[string]any {
			_, b := ada.do("GET", "/api/v2/does-not-exist", nil, nil)
			return b
		},
	} {
		b := f()
		inner, _ := b["error"].(map[string]any)
		if id, _ := inner["request_id"].(string); id == "" {
			t.Errorf("%s: the error has no request_id: %v", name, b)
		}
	}
}

func TestAPITokensExpireUnlessTheyAreToldNotTo(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	create := func(extra map[string]any) (int, map[string]any) {
		body := map[string]any{"name": "t", "workspace": "acme", "scope": "read"}
		for k, v := range extra {
			body[k] = v
		}
		return ada.do("POST", "/api/v2/tokens", body, nil)
	}
	days := func(m map[string]any) float64 {
		s, ok := m["expires_at"].(string)
		if !ok {
			return -1
		}
		at, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return time.Until(at).Hours() / 24
	}
	near := func(got, want float64) bool { return got > want-0.01 && got < want+0.01 }

	code, left := create(nil)
	if code != 201 || !near(days(left), 90) {
		t.Errorf("a token that is not told how long to live must get 90 days: %d %v (%.2f days)", code, left, days(left))
	}
	if _, thirty := create(map[string]any{"expires_in_days": 30}); !near(days(thirty), 30) {
		t.Errorf("30 days = %.2f", days(thirty))
	}
	// never has to be asked for out loud
	if code, never := create(map[string]any{"expires_in_days": 0}); code != 201 || never["expires_at"] != nil {
		t.Errorf("0 must mean it never expires: %d %v", code, never)
	}
	for _, bad := range []int{-1, 366, 4000} {
		if code, _ := create(map[string]any{"expires_in_days": bad}); code != 422 {
			t.Errorf("%d days = %d, want 422", bad, code)
		}
	}
	// the list shows it, so a person can see what is about to run out
	_, list := ada.do("GET", "/api/v2/tokens", nil, nil)
	withExpiry := 0
	for _, it := range list["items"].([]any) {
		if it.(map[string]any)["expires_at"] != nil {
			withExpiry++
		}
	}
	if withExpiry != 2 {
		t.Errorf("two of the three tokens expire, the list shows %d", withExpiry)
	}
}
