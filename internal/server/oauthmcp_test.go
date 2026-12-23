package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type oauthClient struct {
	t        *testing.T
	e        *env
	id       string
	redirect string
	verifier string
}

var noFollow = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c *oauthClient) challenge() string {
	sum := sha256.Sum256([]byte(c.verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func registerClient(t *testing.T, e *env) *oauthClient {
	t.Helper()
	body := `{"client_name":"Claude","redirect_uris":["https://claude.ai/api/mcp/auth_callback"]}`
	res, err := http.Post(e.srv.URL+"/oauth/register", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.StatusCode != 201 || !strings.HasPrefix(out["client_id"].(string), "mcp_") {
		t.Fatalf("register = %d %v", res.StatusCode, out)
	}
	return &oauthClient{t: t, e: e, id: out["client_id"].(string), redirect: "https://claude.ai/api/mcp/auth_callback", verifier: strings.Repeat("v", 43)}
}

func (c *oauthClient) authorizeURL(extra url.Values) string {
	q := url.Values{"response_type": {"code"}, "client_id": {c.id}, "redirect_uri": {c.redirect}, "code_challenge": {c.challenge()}, "code_challenge_method": {"S256"}, "state": {"xyz"}, "scope": {"read write"}}
	for k, v := range extra {
		q[k] = v
	}
	return c.e.srv.URL + "/oauth/authorize?" + q.Encode()
}

// consent approves as a signed-in person and returns the code from the redirect.
func (c *oauthClient) consent(p *person, workspace string, approve bool) (int, url.Values) {
	code, res := p.do("POST", "/api/v2/oauth/consent", map[string]any{
		"client_id": c.id, "redirect_uri": c.redirect, "code_challenge": c.challenge(), "scope": "read write",
		"state": "xyz", "workspace": workspace, "approve": approve,
	}, nil)
	if code != 200 {
		return code, nil
	}
	u, _ := url.Parse(res["redirect"].(string))
	return code, u.Query()
}

func (c *oauthClient) token(form url.Values) (int, map[string]any) {
	form.Set("client_id", c.id)
	res, err := http.PostForm(c.e.srv.URL+"/oauth/token", form)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (c *oauthClient) exchange(code string) (int, map[string]any) {
	return c.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.redirect}, "code_verifier": {c.verifier}})
}

func TestMCPOAuthFullFlow(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "beta", "name": "Beta"}, nil)
	bob := login("bob@example.com")

	// Discovery.
	res, _ := http.Get(e.srv.URL + "/.well-known/oauth-authorization-server")
	var meta map[string]any
	_ = json.NewDecoder(res.Body).Decode(&meta)
	if meta["token_endpoint"] == nil || meta["registration_endpoint"] == nil || meta["code_challenge_methods_supported"].([]any)[0] != "S256" {
		t.Fatalf("metadata = %v", meta)
	}
	// An unauthenticated MCP call says where to sign in.
	res, _ = http.Post(e.srv.URL+"/mcp", "application/json", strings.NewReader(`{}`))
	if res.StatusCode != 401 || !strings.Contains(res.Header.Get("WWW-Authenticate"), "/.well-known/oauth-protected-resource") {
		t.Fatalf("401 = %d %q", res.StatusCode, res.Header.Get("WWW-Authenticate"))
	}

	c := registerClient(t, e)
	// Redirect addresses are checked: plain http to a real host is refused at registration.
	bad, _ := http.Post(e.srv.URL+"/oauth/register", "application/json", strings.NewReader(`{"client_name":"x","redirect_uris":["http://evil.example/cb"]}`))
	if bad.StatusCode != 400 {
		t.Fatalf("an http redirect = %d", bad.StatusCode)
	}

	// Authorization request: good ones go to the consent page, bad clients and redirects get an error page.
	r1, _ := noFollow.Get(c.authorizeURL(nil))
	if r1.StatusCode != 302 || !strings.HasPrefix(r1.Header.Get("Location"), "/oauth/consent?") {
		t.Fatalf("authorize = %d %s", r1.StatusCode, r1.Header.Get("Location"))
	}
	r2, _ := noFollow.Get(c.authorizeURL(url.Values{"redirect_uri": {"https://evil.example/steal"}}))
	if r2.StatusCode != 400 || r2.Header.Get("Location") != "" {
		t.Fatalf("an unregistered redirect must never be followed: %d %q", r2.StatusCode, r2.Header.Get("Location"))
	}
	r3, _ := noFollow.Get(c.authorizeURL(url.Values{"client_id": {"mcp_unknown"}}))
	if r3.StatusCode != 400 {
		t.Fatalf("an unknown client = %d", r3.StatusCode)
	}
	r4, _ := noFollow.Get(c.authorizeURL(url.Values{"code_challenge_method": {"plain"}}))
	if r4.StatusCode != 302 || !strings.Contains(r4.Header.Get("Location"), "error=invalid_request") || !strings.HasPrefix(r4.Header.Get("Location"), c.redirect) {
		t.Fatalf("no PKCE = %d %s", r4.StatusCode, r4.Header.Get("Location"))
	}

	// Consent needs a signed-in person, and names the client and the person's workspaces.
	anon := &person{e: e, client: http.DefaultClient}
	if code, _ := anon.do("POST", "/api/v2/oauth/consent", map[string]any{}, nil); code != 401 {
		t.Fatalf("anonymous consent = %d", code)
	}
	_, info := ada.do("GET", "/api/v2/oauth/info?client_id="+c.id+"&redirect_uri="+url.QueryEscape(c.redirect), nil, nil)
	if info["client_name"] != "Claude" || len(info["workspaces"].([]any)) != 2 {
		t.Fatalf("info = %v", info)
	}
	// Denying goes back to the client with access_denied and the state, and issues nothing.
	if _, q := c.consent(ada, "acme", false); q.Get("error") != "access_denied" || q.Get("state") != "xyz" || q.Get("code") != "" {
		t.Fatalf("deny = %v", q)
	}
	// A person cannot approve for a workspace they are not in.
	if code, _ := c.consent(bob, "acme", true); code != 404 {
		t.Fatalf("approving for another workspace = %d", code)
	}

	_, q := c.consent(ada, "acme", true)
	code := q.Get("code")
	if code == "" || q.Get("state") != "xyz" {
		t.Fatalf("approve = %v", q)
	}
	// A wrong verifier is refused and burns the code.
	good := c.verifier
	c.verifier = strings.Repeat("w", 43)
	if st, out := c.exchange(code); st != 400 || out["error"] != "invalid_grant" {
		t.Fatalf("wrong verifier = %d %v", st, out)
	}
	c.verifier = good
	if st, _ := c.exchange(code); st != 400 {
		t.Fatalf("a burned code worked: %d", st)
	}

	_, q = c.consent(ada, "acme", true)
	code = q.Get("code")
	// The code is bound to the redirect address too.
	if st, _ := c.token(url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {"https://claude.ai/other"}, "code_verifier": {c.verifier}}); st != 400 {
		t.Fatalf("another redirect = %d", st)
	}
	_, q = c.consent(ada, "acme", true)
	code = q.Get("code")
	st, tok := c.exchange(code)
	if st != 200 || tok["token_type"] != "Bearer" || !strings.HasPrefix(tok["access_token"].(string), "alur_") || tok["refresh_token"] == nil || tok["scope"] != "write" {
		t.Fatalf("token = %d %v", st, tok)
	}
	if st, _ := c.exchange(code); st != 400 {
		t.Fatalf("a used code worked again: %d", st)
	}

	// The access token is a normal MCP token bound to the approved workspace.
	mcpTok := bearer(e, tok["access_token"].(string))
	who := structured(tool(t, mcpTok, "whoami", nil))
	if who["workspace"] != "acme" || who["access"] != "write" {
		t.Fatalf("whoami = %v", who)
	}
	if code := toolErrCode(tool(t, mcpTok, "get_workspace", map[string]any{"workspace": "beta"})); code != "not_found" {
		t.Fatalf("the other workspace = %q", code)
	}

	// Refreshing rotates: the old refresh token dies, the new pair works.
	old := tok["refresh_token"].(string)
	st, tok2 := c.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {old}})
	if st != 200 || tok2["refresh_token"] == old || tok2["access_token"] == tok["access_token"] {
		t.Fatalf("refresh = %d %v", st, tok2)
	}
	if st, _ := c.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {old}}); st != 400 {
		t.Fatalf("a used refresh token = %d", st)
	}
	if structured(tool(t, bearer(e, tok2["access_token"].(string)), "whoami", nil))["workspace"] != "acme" {
		t.Fatal("the refreshed token does not work")
	}
	// Another client cannot use this client's refresh token.
	other := registerClient(t, e)
	if st, _ := other.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok2["refresh_token"].(string)}}); st != 400 {
		t.Fatalf("another client's refresh = %d", st)
	}
	if st, out := c.token(url.Values{"grant_type": {"password"}}); st != 400 || out["error"] != "unsupported_grant_type" {
		t.Fatalf("password grant = %d %v", st, out)
	}
}

func TestMCPOAuthEndsWhenThePersonLeaves(t *testing.T) {
	e, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)

	c := registerClient(t, e)
	_, q := c.consent(bob, "acme", true)
	_, tok := c.exchange(q.Get("code"))
	access := bearer(e, tok["access_token"].(string))
	if code, _ := access.do("GET", "/api/v2/workspaces/acme/projects", nil, nil); code != 200 {
		t.Fatalf("before removal = %d", code)
	}
	ada.do("DELETE", "/api/v2/workspaces/acme/members/"+bob.id(), nil, nil)
	if code, _ := access.do("GET", "/api/v2/workspaces/acme/projects", nil, nil); code != 401 {
		t.Fatalf("the access token outlived the membership: %d", code)
	}
	if st, _ := c.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tok["refresh_token"].(string)}}); st != 400 {
		t.Fatalf("the refresh token outlived the membership: %d", st)
	}
	// A token cannot approve a client either.
	_, wr := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "w", "workspace": "acme", "scope": "write"}, nil)
	if code, _ := bearer(e, wr["token"].(string)).do("POST", "/api/v2/oauth/consent", map[string]any{"client_id": c.id}, nil); code != 403 {
		t.Fatalf("a token approved a client: %d", code)
	}
}
