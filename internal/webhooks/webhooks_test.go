package webhooks

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A webhook must not be a way into the network behind the server.
func TestPrivateAddressesAreNotReached(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	s := New(nil, Options{})
	if _, err := s.client.Get(srv.URL); err == nil || !strings.Contains(err.Error(), "private addresses") || hit {
		t.Fatalf("a loopback address was reached (err %v, hit %v)", err, hit)
	}
	open := New(nil, Options{AllowPrivate: true})
	res, err := open.client.Get(srv.URL)
	if err != nil || !hit {
		t.Fatalf("with private addresses allowed: err %v, hit %v", err, hit)
	}
	_ = res.Body.Close()
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the redirect was followed") }))
	defer target.Close()
	srv := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer srv.Close()
	res, err := New(nil, Options{AllowPrivate: true}).client.Get(srv.URL)
	if err != nil || res.StatusCode != http.StatusFound {
		t.Fatalf("redirect: %v %v", res, err)
	}
	_ = res.Body.Close()
}

func TestSign(t *testing.T) {
	// Known value: HMAC-SHA256 of "body" with the key "secret".
	if got := Sign("secret", []byte("body")); got != "sha256=dc46983557fea127b43af721467eb9b3fde2338fe3e14f51952aa8478c13d355" {
		t.Fatalf("signature %s", got)
	}
}
