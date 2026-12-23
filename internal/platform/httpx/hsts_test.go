package httpx

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHSTSIsSentOnlyWhenAskedAndNamesNoSubdomains(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	get := func(h http.Handler) http.Header {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
		return rec.Header()
	}
	if v := get(SecurityHeadersWith(false)(ok)).Get("Strict-Transport-Security"); v != "" {
		t.Errorf("HSTS sent when off: %q", v)
	}
	if v := get(SecurityHeaders(ok)).Get("Strict-Transport-Security"); v != "" {
		t.Errorf("the plain middleware sent HSTS: %q", v)
	}
	h := get(SecurityHeadersWith(true)(ok))
	if v := h.Get("Strict-Transport-Security"); v != "max-age=31536000" {
		t.Errorf("HSTS = %q", v)
	}
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" {
		t.Error("the other headers went missing")
	}
}
