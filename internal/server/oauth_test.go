package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"alur.work/v2/internal/auth"
)

// fakeProvider stands in for Google and GitHub. It checks the PKCE verifier like the real ones.
type fakeProvider struct {
	*httptest.Server
	mu        sync.Mutex
	challenge string
	profile   map[string]any
	emails    []map[string]any
}

func newFakeProvider(t *testing.T) *fakeProvider {
	f := &fakeProvider{profile: map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if r.Form.Get("code") != "good" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || r.Form.Get("client_secret") != "shh" {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "bearer"})
	})
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "no", 401)
				return
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			h(w, r)
		}
	}
	mux.HandleFunc("/userinfo", auth(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(f.profile) }))
	mux.HandleFunc("/user", auth(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(f.profile) }))
	mux.HandleFunc("/emails", auth(func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(f.emails) }))
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

// signIn runs the browser side of the flow and returns the callback response.
func signIn(t *testing.T, e *env, f *fakeProvider, provider, code string, tamper func(cb *url.URL) *url.URL) (*http.Client, *http.Response) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(e.srv.URL + "/api/v2/auth/" + provider + "/start")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 302 {
		return c, res
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	if loc.Query().Get("code_challenge_method") != "S256" || loc.Query().Get("redirect_uri") == "" {
		t.Fatalf("authorize URL lacks PKCE: %s", loc)
	}
	f.mu.Lock()
	f.challenge = loc.Query().Get("code_challenge")
	f.mu.Unlock()
	cb, _ := url.Parse(e.srv.URL + "/api/v2/auth/" + provider + "/callback")
	q := cb.Query()
	q.Set("code", code)
	q.Set("state", loc.Query().Get("state"))
	cb.RawQuery = q.Encode()
	if tamper != nil {
		cb = tamper(cb)
	}
	res, err = c.Get(cb.String())
	if err != nil {
		t.Fatal(err)
	}
	return c, res
}

func oauthEnv(t *testing.T) (*env, func(string) *person, *fakeProvider) {
	e, login, _ := setup(t)
	f := newFakeProvider(t)
	e.auth.Providers = map[string]auth.Provider{
		"google": {Name: "google", ClientID: "gid", ClientSecret: "shh", AuthURL: f.URL + "/authorize", TokenURL: f.URL + "/token", UserURL: f.URL + "/userinfo", Scope: "openid email"},
		"github": {Name: "github", ClientID: "hid", ClientSecret: "shh", AuthURL: f.URL + "/authorize", TokenURL: f.URL + "/token", UserURL: f.URL + "/user", EmailsURL: f.URL + "/emails", Scope: "user:email"},
	}
	e.auth.BaseURL = e.srv.URL
	return e, login, f
}

func signedInAs(t *testing.T, e *env, c *http.Client) string {
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v2/me", nil)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ""
	}
	var me map[string]any
	_ = json.NewDecoder(res.Body).Decode(&me)
	return me["email"].(string)
}

func TestGoogleSignInCreatesAndLinksTheAccount(t *testing.T) {
	e, login, f := oauthEnv(t)
	f.profile = map[string]any{"sub": "g-1", "email": "Ada@Example.com", "email_verified": true, "name": "Ada"}

	c, res := signIn(t, e, f, "google", "good", nil)
	if res.StatusCode != 302 || res.Header.Get("Location") != "/" {
		t.Fatalf("callback = %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if got := signedInAs(t, e, c); got != "ada@example.com" {
		t.Fatalf("signed in as %q", got)
	}
	// The same person signing in again by magic link reaches the same account.
	ada := login("ada@example.com")
	var users int
	_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM users`).Scan(&users)
	if users != 1 || ada.id() == "" {
		t.Fatalf("users = %d: the address must map to one account", users)
	}
	// And a second Google sign-in uses the stored identity, not the address.
	f.profile["email"] = "ada.renamed@example.com"
	if c2, res := signIn(t, e, f, "google", "good", nil); res.StatusCode != 302 || signedInAs(t, e, c2) != "ada@example.com" {
		t.Fatalf("the identity must keep resolving to the same account")
	}
}

func TestGitHubUsesOnlyThePrimaryVerifiedEmail(t *testing.T) {
	e, _, f := oauthEnv(t)
	f.profile = map[string]any{"id": 42, "name": "Gus"}
	f.emails = []map[string]any{
		{"email": "other@example.com", "primary": false, "verified": true},
		{"email": "gus@example.com", "primary": true, "verified": true},
	}
	c, res := signIn(t, e, f, "github", "good", nil)
	if res.StatusCode != 302 || signedInAs(t, e, c) != "gus@example.com" {
		t.Fatalf("github sign-in = %d, as %q", res.StatusCode, signedInAs(t, e, c))
	}
	// A primary address that GitHub has not verified must not sign anyone in.
	f.profile = map[string]any{"id": 43}
	f.emails = []map[string]any{{"email": "victim@example.com", "primary": true, "verified": false}}
	c, res = signIn(t, e, f, "github", "good", nil)
	if res.Header.Get("Location") != "/auth?error=oauth" || signedInAs(t, e, c) != "" {
		t.Fatalf("an unverified email signed someone in: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestOAuthRejectsForgedAndReusedStates(t *testing.T) {
	e, _, f := oauthEnv(t)
	f.profile = map[string]any{"sub": "g-1", "email": "ada@example.com", "email_verified": true}
	denied := func(name string, c *http.Client, res *http.Response) {
		t.Helper()
		if res.Header.Get("Location") != "/auth?error=oauth" || signedInAs(t, e, c) != "" {
			t.Fatalf("%s: a sign-in went through (%d %s)", name, res.StatusCode, res.Header.Get("Location"))
		}
	}
	c, res := signIn(t, e, f, "google", "wrong-code", nil)
	denied("bad code", c, res)
	c, res = signIn(t, e, f, "google", "good", func(cb *url.URL) *url.URL {
		q := cb.Query()
		q.Set("state", "made-up")
		cb.RawQuery = q.Encode()
		return cb
	})
	denied("forged state", c, res)

	// A state is bound to the browser that started it: a different browser's callback is refused.
	jar, _ := cookiejar.New(nil)
	victim := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r1, _ := victim.Get(e.srv.URL + "/api/v2/auth/google/start")
	loc, _ := url.Parse(r1.Header.Get("Location"))
	f.mu.Lock()
	f.challenge = loc.Query().Get("code_challenge")
	f.mu.Unlock()
	jar2, _ := cookiejar.New(nil)
	attacker := &http.Client{Jar: jar2, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	cb := e.srv.URL + "/api/v2/auth/google/callback?code=good&state=" + loc.Query().Get("state")
	res, _ = attacker.Get(cb)
	denied("another browser", attacker, res)

	// The state works once, for the right browser, and never again.
	if res, _ = victim.Get(cb); res.Header.Get("Location") != "/" {
		t.Fatalf("the right browser = %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	res, _ = victim.Get(cb)
	if res.Header.Get("Location") != "/auth?error=oauth" {
		t.Fatalf("a replayed state = %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestOAuthProvidersAreOffUntilConfigured(t *testing.T) {
	e, _, _ := setup(t)
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, _ := c.Get(e.srv.URL + "/api/v2/auth/google/start")
	if res.StatusCode != 404 {
		t.Fatalf("an unconfigured provider = %d", res.StatusCode)
	}
	res, _ = c.Get(e.srv.URL + "/api/v2/auth/providers")
	var l map[string][]string
	_ = json.NewDecoder(res.Body).Decode(&l)
	if len(l["items"]) != 0 {
		t.Fatalf("providers = %v", l)
	}
	oauthE, _, _ := oauthEnv(t)
	res, _ = c.Get(oauthE.srv.URL + "/api/v2/auth/providers")
	l = nil
	_ = json.NewDecoder(res.Body).Decode(&l)
	if strings.Join(l["items"], ",") != "google,github" {
		t.Fatalf("providers = %v", l)
	}
}

func TestGoogleRefusesAnUnverifiedAddress(t *testing.T) {
	e, _, f := oauthEnv(t)
	f.profile = map[string]any{"sub": "g-9", "email": "victim@example.com", "email_verified": false}
	c, res := signIn(t, e, f, "google", "good", nil)
	if res.Header.Get("Location") != "/auth?error=oauth" || signedInAs(t, e, c) != "" {
		t.Fatalf("an unverified address signed someone in: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	var n int
	_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM users WHERE email = 'victim@example.com'`).Scan(&n)
	if n != 0 {
		t.Fatal("an account was created for an unverified address")
	}
}
