package server

import (
	"io/fs"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestThePagePolicyIsSentAsAHeaderWithFrameAncestors(t *testing.T) {
	web := fstest.MapFS{
		"index.html": {Data: []byte(`<html><head><meta http-equiv="content-security-policy" content="default-src 'none'; script-src 'self' 'sha256-abc'"></head></html>`)},
		"app.js":     {Data: []byte(`1`)},
	}
	policy := pagePolicy(web)
	if !strings.HasPrefix(policy, "default-src 'none'; script-src 'self' 'sha256-abc'") || !strings.HasSuffix(policy, "frame-ancestors 'none'") {
		t.Fatalf("policy: %q", policy)
	}
	// every page path gets the shell, and with it the header; a script does not need one
	for _, p := range []string{"/", "/auth", "/app/acme/wiki"} {
		rec := httptest.NewRecorder()
		spa(web, policy, rec, httptest.NewRequest("GET", p, nil))
		if rec.Header().Get("Content-Security-Policy") != policy {
			t.Errorf("%s: header %q", p, rec.Header().Get("Content-Security-Policy"))
		}
	}
	rec := httptest.NewRecorder()
	spa(web, policy, rec, httptest.NewRequest("GET", "/app.js", nil))
	if rec.Header().Get("Content-Security-Policy") != "" {
		t.Errorf("a script carries the page policy")
	}
	// no policy in the build, no header: a binary built without it must still serve
	if pagePolicy(fstest.MapFS{"index.html": {Data: []byte(`<html></html>`)}}) != "" || pagePolicy(nil) != "" {
		t.Error("a policy came from nowhere")
	}
}

func TestTheBucketIsAddedToConnectSrcOnlyWhenThereIsOne(t *testing.T) {
	meta := `<html><head><meta http-equiv="content-security-policy" content="default-src 'none'; connect-src 'self'; script-src 'self' 'sha256-abc'"></head><body>shell</body></html>`
	web := fstest.MapFS{"index.html": {Data: []byte(meta)}, "200.html": {Data: []byte(meta)}, "app.js": {Data: []byte(`1`)}, "about.txt": {Data: []byte(meta)}}

	// no bucket: served as built
	if got := withConnectOrigin(web, ""); got == nil || pagePolicy(got) != pagePolicy(web) || strings.Contains(pagePolicy(got), "r2.example") {
		t.Fatalf("without a bucket the policy changed: %q", pagePolicy(got))
	}
	// a bucket: its origin, and only its origin (no path, no credentials), is let in, in the header and in the page
	got := withConnectOrigin(web, "https://acct.r2.example/bucket?x=1")
	policy := pagePolicy(got)
	if !strings.Contains(policy, "connect-src 'self' https://acct.r2.example;") || strings.Contains(policy, "/bucket") || !strings.HasSuffix(policy, "frame-ancestors 'none'") {
		t.Fatalf("policy: %q", policy)
	}
	for _, name := range []string{"index.html", "200.html"} {
		b, err := fs.ReadFile(got, name)
		if err != nil || !strings.Contains(string(b), "connect-src 'self' https://acct.r2.example;") || !strings.Contains(string(b), "<body>shell</body>") {
			t.Fatalf("%s: %v %q", name, err, b)
		}
	}
	// other files are untouched, the wrapper still serves through http, and the rest of the policy is as built
	if b, _ := fs.ReadFile(got, "about.txt"); string(b) != meta {
		t.Fatalf("a text file was rewritten: %q", b)
	}
	rec := httptest.NewRecorder()
	spa(got, policy, rec, httptest.NewRequest("GET", "/app/acme/wiki", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "https://acct.r2.example") || rec.Header().Get("Content-Security-Policy") != policy {
		t.Fatalf("serving: %d %q", rec.Code, rec.Header().Get("Content-Security-Policy"))
	}
	for _, other := range []string{"default-src 'none'", "script-src 'self' 'sha256-abc'"} {
		if !strings.Contains(policy, other) {
			t.Errorf("the policy lost %q", other)
		}
	}
	// a bad endpoint changes nothing
	if pagePolicy(withConnectOrigin(web, "::::")) != pagePolicy(web) || pagePolicy(withConnectOrigin(web, "no-scheme.example")) != pagePolicy(web) {
		t.Error("a bad endpoint changed the policy")
	}
	if withConnectOrigin(nil, "https://x.example") != nil {
		t.Error("no web build must stay none")
	}
}
