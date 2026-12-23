package server_test

import (
	"crypto/rand"
	"crypto/rsa"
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
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"alur.work/v2/internal/auth"
)

// fakeIdP stands in for an OpenID Connect provider such as Casdoor: discovery, keys and a token endpoint that signs an
// id_token. Each field is something a test can get wrong on purpose.
type fakeIdP struct {
	*httptest.Server
	mu        sync.Mutex
	key       *rsa.PrivateKey // signs the tokens
	published *rsa.PrivateKey // what the key set shows: another key means a forged signature
	challenge string
	nonce     string // what the client sent
	// the next token
	subject, email string
	verified       bool
	aud            string
	nonceSent      string // "" means the nonce the client sent
	expires        time.Duration
	noIDToken      bool
	issuerClaim    string // "" means this server
	amr            []string
	extra          map[string]any // more claims, as a provider with its own names puts them
}

func newFakeIdP(t *testing.T) *fakeIdP {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{key: key, published: key, subject: "sub-1", email: "ada@example.com", verified: true, aud: "cid", expires: time.Hour}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.URL, "authorization_endpoint": f.URL + "/authorize", "token_endpoint": f.URL + "/token", "jwks_uri": f.URL + "/jwks",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.published.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defer f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if r.Form.Get("code") != "good" || base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || r.Form.Get("client_secret") != "shh" {
			http.Error(w, `{"error":"invalid_grant"}`, 400)
			return
		}
		if f.noIDToken {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "bearer"})
			return
		}
		signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
		nonce := f.nonce
		if f.nonceSent != "" {
			nonce = f.nonceSent
		}
		iss := f.URL
		if f.issuerClaim != "" {
			iss = f.issuerClaim
		}
		raw, err := jwt.Signed(signer).Claims(jwt.Claims{Issuer: iss, Subject: f.subject, Audience: jwt.Audience{f.aud}, Expiry: jwt.NewNumericDate(time.Now().Add(f.expires)), IssuedAt: jwt.NewNumericDate(time.Now())}).
			Claims(claimsOf(nonce, f)).Serialize()
		if err != nil {
			t.Error(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "token_type": "bearer", "id_token": raw})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

// oidcSignIn runs the browser side: start, then the callback with the code and the state the provider was sent.
func oidcSignIn(t *testing.T, e *env, f *fakeIdP, name string) (*http.Client, *http.Response) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Get(e.srv.URL + "/api/v2/auth/" + name + "/start")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 302 {
		return c, res
	}
	loc, _ := url.Parse(res.Header.Get("Location"))
	q := loc.Query()
	if !strings.HasPrefix(res.Header.Get("Location"), f.URL+"/authorize") || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("scope") != "openid email profile" {
		t.Fatalf("authorize URL: %s", loc)
	}
	f.mu.Lock()
	f.challenge, f.nonce = q.Get("code_challenge"), q.Get("nonce")
	f.mu.Unlock()
	cb := e.srv.URL + "/api/v2/auth/" + name + "/callback?" + url.Values{"code": {"good"}, "state": {q.Get("state")}}.Encode()
	res, err = c.Get(cb)
	if err != nil {
		t.Fatal(err)
	}
	return c, res
}

func oidcEnv(t *testing.T) (*env, func(string) *person, *fakeIdP) {
	e, login, _ := setup(t)
	f := newFakeIdP(t)
	e.auth.Providers = map[string]auth.Provider{"casdoor": auth.OIDC("casdoor", f.URL, "cid", "shh")}
	e.auth.BaseURL = e.srv.URL
	return e, login, f
}

func TestOIDCSignInTrustsOnlyAVerifiedIDToken(t *testing.T) {
	e, _, f := oidcEnv(t)
	c, res := oidcSignIn(t, e, f, "casdoor")
	if res.StatusCode != 302 || res.Header.Get("Location") != "/" || signedInAs(t, e, c) != "ada@example.com" {
		t.Fatalf("a valid id_token must sign the person in: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	var issuer string
	_ = e.pool.QueryRow(t.Context(), `SELECT issuer FROM auth_identities WHERE provider = 'casdoor' AND subject = 'sub-1'`).Scan(&issuer)
	if issuer != f.URL {
		t.Fatalf("the identity must remember who issued it: %q", issuer)
	}
	// the next sign-in finds the identity, whatever the address says now
	f.email = "renamed@example.com"
	if c2, res := oidcSignIn(t, e, f, "casdoor"); res.StatusCode != 302 || signedInAs(t, e, c2) != "ada@example.com" {
		t.Fatalf("the identity must keep resolving to the same account")
	}
}

func TestOIDCRefusesATokenThatIsNotForThisSignIn(t *testing.T) {
	cases := map[string]func(f *fakeIdP){
		"another nonce":      func(f *fakeIdP) { f.nonceSent = "not-the-one-we-sent" },
		"another audience":   func(f *fakeIdP) { f.aud = "someone-elses-client" },
		"expired":            func(f *fakeIdP) { f.expires = -time.Hour },
		"unknown signature":  func(f *fakeIdP) { other, _ := rsa.GenerateKey(rand.Reader, 2048); f.published = other },
		"another issuer":     func(f *fakeIdP) { f.issuerClaim = "https://evil.example" },
		"address unverified": func(f *fakeIdP) { f.verified = false },
		"no id_token":        func(f *fakeIdP) { f.noIDToken = true },
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			e, _, f := oidcEnv(t)
			spoil(f)
			c, res := oidcSignIn(t, e, f, "casdoor")
			if res.Header.Get("Location") != "/auth?error=oauth" || signedInAs(t, e, c) != "" {
				t.Fatalf("%s: callback %d %s, signed in as %q", name, res.StatusCode, res.Header.Get("Location"), signedInAs(t, e, c))
			}
			var users int
			_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM users`).Scan(&users)
			if users != 0 {
				t.Fatalf("%s: a refused token created %d accounts", name, users)
			}
		})
	}
}

func TestOIDCAllowsAnUnverifiedAddressOnlyWhenTheOperatorSaysSo(t *testing.T) {
	e, _, f := oidcEnv(t)
	f.verified = false
	p := auth.OIDC("casdoor", f.URL, "cid", "shh")
	p.AllowUnverifiedEmail = true
	e.auth.Providers = map[string]auth.Provider{"casdoor": p}
	c, res := oidcSignIn(t, e, f, "casdoor")
	if res.StatusCode != 302 || signedInAs(t, e, c) != "ada@example.com" {
		t.Fatalf("with the switch on the person signs in: %d", res.StatusCode)
	}
}

func TestAnIdentityNewToUsDoesNotTakeOverAnAccountByAddress(t *testing.T) {
	e, login, f := oidcEnv(t)
	ada := login("ada@example.com") // the account exists, made by magic link
	id := ada.id()

	c, res := oidcSignIn(t, e, f, "casdoor")
	if res.Header.Get("Location") != "/auth?notice=link" || signedInAs(t, e, c) != "" {
		t.Fatalf("a new identity under an existing address must not sign in: %d %s, as %q", res.StatusCode, res.Header.Get("Location"), signedInAs(t, e, c))
	}
	var linked int
	_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM auth_identities WHERE provider = 'casdoor'`).Scan(&linked)
	if linked != 0 {
		t.Fatalf("the identity was linked before the address confirmed: %d", linked)
	}
	e.mail.mu.Lock()
	token := e.mail.links["ada@example.com"]
	e.mail.mu.Unlock()
	if token == "" {
		t.Fatal("the address was not asked to confirm")
	}

	// a wrong token does nothing; the right one links and signs in, once
	post := func(tok string) (*http.Client, int) {
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		body := strings.NewReader(`{"token":"` + tok + `"}`)
		req, _ := http.NewRequest("POST", e.srv.URL+"/api/v2/auth/link/consume", body)
		req.Header.Set("Content-Type", "application/json")
		r, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return cl, r.StatusCode
	}
	if _, code := post("nonsense"); code != 422 {
		t.Fatalf("a wrong token = %d", code)
	}
	cl, code := post(token)
	if code != 204 || signedInAs(t, e, cl) != "ada@example.com" {
		t.Fatalf("the confirmed link = %d, as %q", code, signedInAs(t, e, cl))
	}
	if _, code := post(token); code != 422 {
		t.Fatalf("a link used twice = %d", code)
	}
	var owner string
	_ = e.pool.QueryRow(t.Context(), `SELECT user_id::text FROM auth_identities WHERE provider = 'casdoor' AND subject = 'sub-1'`).Scan(&owner)
	if owner != id {
		t.Fatalf("the identity is linked to %s, not to the account (%s)", owner, id)
	}
	// from now on the identity signs in directly
	if c2, res := oidcSignIn(t, e, f, "casdoor"); res.Header.Get("Location") != "/" || signedInAs(t, e, c2) != "ada@example.com" {
		t.Fatalf("a linked identity must sign in: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestAnExpiredLinkLinksNothing(t *testing.T) {
	e, login, f := oidcEnv(t)
	login("ada@example.com")
	oidcSignIn(t, e, f, "casdoor")
	e.mail.mu.Lock()
	token := e.mail.links["ada@example.com"]
	e.mail.mu.Unlock()
	if _, err := e.pool.Exec(t.Context(), `UPDATE identity_link_requests SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/v2/auth/link/consume", strings.NewReader(`{"token":"`+token+`"}`))
	req.Header.Set("Content-Type", "application/json")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	var linked int
	_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM auth_identities WHERE provider = 'casdoor'`).Scan(&linked)
	if r.StatusCode != 422 || linked != 0 {
		t.Fatalf("expired link: %d, linked %d", r.StatusCode, linked)
	}
}

func TestAProviderNameThatNowPointsAtAnotherIssuerDoesNotSignAnyoneIn(t *testing.T) {
	e, _, f := oidcEnv(t)
	if _, res := oidcSignIn(t, e, f, "casdoor"); res.Header.Get("Location") != "/" {
		t.Fatalf("setup: %d", res.StatusCode)
	}
	// the same name, the same subject, but another issuer behind it
	g := newFakeIdP(t)
	e.auth.Providers = map[string]auth.Provider{"casdoor": auth.OIDC("casdoor", g.URL, "cid", "shh")}
	c, res := oidcSignIn(t, e, g, "casdoor")
	if res.Header.Get("Location") != "/auth?error=oauth" || signedInAs(t, e, c) != "" {
		t.Fatalf("another issuer under the same name signed in: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
}

func claimsOf(nonce string, f *fakeIdP) map[string]any {
	c := map[string]any{"nonce": nonce, "email": f.email, "email_verified": f.verified, "name": "Ada"}
	if f.amr != nil {
		c["amr"] = f.amr
	}
	for k, v := range f.extra {
		c[k] = v
	}
	return c
}
