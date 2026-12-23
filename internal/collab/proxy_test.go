package collab

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTheProxyForwardsOnlyUpgradesToTheRootOfTheCollaborationServer(t *testing.T) {
	var path, cookie string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, cookie = r.URL.Path, r.Header.Get("Cookie")
		w.WriteHeader(http.StatusTeapot)
	}))
	defer up.Close()
	s := &Service{ServerURL: up.URL}
	h := s.Proxy()

	// Anything but a WebSocket upgrade never reaches it: not the health check, not the internal API.
	for _, p := range []string{"/collab", "/collab/healthz", "/collab/internal/reset"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound || path != "" {
			t.Fatalf("%s: status %d, upstream saw %q", p, rec.Code, path)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/collab/internal/reset?x=1", nil)
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Cookie", "session=secret")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if path != "/" {
		t.Fatalf("the upstream path is %q, want the root", path)
	}
	if cookie != "" {
		t.Fatalf("the session cookie was handed to the collaboration server: %q", cookie)
	}

	// Without a server to forward to there is no route.
	rec = httptest.NewRecorder()
	(&Service{}).Proxy().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("no server: status %d", rec.Code)
	}
}
