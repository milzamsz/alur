package server_test

import (
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func fetch(t *testing.T, url string) (*http.Response, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

// The contract the server publishes is the file its tests were checked against, byte for byte.
func TestThePublishedContractIsTheCheckedOne(t *testing.T) {
	e, _, _ := setup(t)
	res, body := fetch(t, e.srv.URL+"/api/openapi.yaml")
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/yaml") {
		t.Fatalf("%d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	onDisk, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	if body != string(onDisk) {
		t.Fatal("the published contract differs from api/openapi.yaml")
	}
	doc, err := openapi3.NewLoader().LoadFromData([]byte(body))
	if err != nil || doc.Validate(t.Context()) != nil {
		t.Fatalf("the published contract must be a valid OpenAPI document: %v", err)
	}
	// it is a description, not data: no secrets, no addresses of this installation
	for _, leak := range []string{"postgres://", "BEGIN PRIVATE KEY", "AKIA"} {
		if strings.Contains(body, leak) {
			t.Errorf("the contract must not contain %q", leak)
		}
	}
}

func TestTheReferencePageRunsOneCheckedScriptUnderATightPolicy(t *testing.T) {
	e, _, _ := setup(t)
	res, page := fetch(t, e.srv.URL+"/api/docs")
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("%d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	// exactly one script, from a pinned version, with a hash and without credentials
	if n := strings.Count(page, "<script"); n != 1 {
		t.Fatalf("the page must have one script tag, has %d", n)
	}
	tag := regexp.MustCompile(`<script[^>]*>`).FindString(page)
	version := regexp.MustCompile(`@scalar/api-reference@(\d+\.\d+\.\d+)/`).FindStringSubmatch(tag)
	if version == nil {
		t.Fatalf("the script must come from an exact version, not a range or latest: %s", tag)
	}
	if !regexp.MustCompile(`integrity="sha384-[A-Za-z0-9+/]{64}"`).MatchString(tag) || !strings.Contains(tag, `crossorigin="anonymous"`) {
		t.Errorf("the script needs a sha384 hash and anonymous CORS: %s", tag)
	}
	if !strings.Contains(tag, `data-url="/api/openapi.yaml"`) {
		t.Errorf("the page must point Scalar at this server's own contract: %s", tag)
	}
	// no inline script: the whole page is markup plus that one tag
	if strings.Contains(page, "<script>") || regexp.MustCompile(`\son[a-z]+=`).MatchString(page) {
		t.Error("no inline script or event handlers")
	}
	// the policy
	csp := res.Header.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src https://cdn.jsdelivr.net", "connect-src 'self'", "frame-ancestors 'none'", "base-uri 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("the policy lacks %q: %s", want, csp)
		}
	}
	if strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "script-src 'unsafe-inline'") || strings.Contains(csp, "script-src *") {
		t.Errorf("the policy lets scripts do too much: %s", csp)
	}
	// it is served to people who are not signed in, and nothing here sets a cookie
	if res.Header.Get("Set-Cookie") != "" {
		t.Error("the page must not set cookies")
	}
}

func TestOnlyReadingTheContractIsAllowed(t *testing.T) {
	e, _, _ := setup(t)
	for _, path := range []string{"/api/openapi.yaml", "/api/docs"} {
		req, _ := http.NewRequest("POST", e.srv.URL+path, strings.NewReader("{}"))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 405 {
			t.Errorf("POST %s = %d, want 405", path, res.StatusCode)
		}
	}
}
