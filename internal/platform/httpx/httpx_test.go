package httpx

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestErrorEnvelope(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, Validation("bad", map[string]string{"name": "taken"}))
	var b struct {
		Error struct {
			Code   string            `json:"code"`
			Fields map[string]string `json:"fields"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || rec.Code != 422 || b.Error.Code != "validation_failed" || b.Error.Fields["name"] != "taken" {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	WriteError(rec, io.EOF)
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "EOF") {
		t.Fatalf("unknown errors must be opaque: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRecoverAndRequestID(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := WithRequestID(Recover(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 500 || rec.Header().Get("X-Request-ID") == "" {
		t.Fatalf("code=%d id=%q", rec.Code, rec.Header().Get("X-Request-ID"))
	}
}

func TestCSRF(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h := CSRF("https://app.example")(ok)
	for _, c := range []struct {
		method, origin string
		want           int
	}{
		{"POST", "", 204}, {"POST", "https://app.example", 204}, {"POST", "https://evil.example", 403}, {"GET", "https://evil.example", 204},
	} {
		req := httptest.NewRequest(c.method, "/", nil)
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		req.Header.Set("Cookie", "alur_session=x") // CSRF is about requests that carry a cookie
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Fatalf("%s %q: got %d want %d", c.method, c.origin, rec.Code, c.want)
		}
	}
}

func TestCSRFLeavesCookielessRequestsAlone(t *testing.T) {
	h := CSRF("https://app.example")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("Origin", "https://other.example")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("a request with no cookie has nothing to forge: %d", rec.Code)
	}
}

func TestDecodeRejectsUnknownFields(t *testing.T) {
	var v struct{ A string }
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"a":"x","b":1}`))
	if err := Decode(r, &v); err == nil {
		t.Fatal("unknown field must fail")
	}
}
