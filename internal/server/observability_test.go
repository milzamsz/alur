package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestVersionTellsWhichBuildAnswers(t *testing.T) {
	e, _, _ := setup(t)
	res, err := http.Get(e.srv.URL + "/version")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	body := string(b)
	if res.StatusCode != 200 || !strings.Contains(body, `"version"`) || !strings.Contains(body, `"commit"`) || !strings.Contains(body, `"go"`) {
		t.Fatalf("version: %d %s", res.StatusCode, body)
	}
	for _, secret := range []string{"password", "token", "secret", "postgres://"} {
		if strings.Contains(strings.ToLower(body), secret) {
			t.Fatalf("/version must not reveal %q: %s", secret, body)
		}
	}
}

// Requests through the real router are counted by route pattern, so people's slugs, project codes and ids
// never become labels, and the route that answered is the one named.
func TestServerRequestsAreMeasuredByRoutePattern(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme-secret-name", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme-secret-name/projects", map[string]any{"identifier": "ZEBRA", "name": "Z"}, nil)
	ada.do("GET", "/api/v2/workspaces/acme-secret-name/projects/ZEBRA", nil, nil)
	ada.do("GET", "/api/v2/workspaces/acme-secret-name/projects/NOPE", nil, nil)
	var b strings.Builder
	e.reg.Write(&b)
	out := b.String()
	for _, want := range []string{
		`alur_http_requests_total{method="GET",route="/api/v2/workspaces/{ws}/projects/{ref}",status="200"} 1`,
		`alur_http_requests_total{method="GET",route="/api/v2/workspaces/{ws}/projects/{ref}",status="404"} 1`,
		`alur_http_requests_total{method="POST",route="/api/v2/workspaces/{ws}/projects",status="201"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, leak := range []string{"acme-secret-name", "ZEBRA", "NOPE", "ada@example.com"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q from a request became part of the metrics", leak)
		}
	}
}
