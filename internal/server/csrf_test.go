package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// raw sends a request with the person's cookie jar and exactly the headers given.
func (p *person) raw(method, path, body string, headers map[string]string) (int, string) {
	p.e.t.Helper()
	req, _ := http.NewRequest(method, p.e.srv.URL+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := p.client.Do(req)
	if err != nil {
		p.e.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestSessionRequestsThatChangeDataNeedTheAntiForgeryToken(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	bob := login("bob@example.com")
	create := `{"slug":"acme","name":"Acme"}`
	adaToken, bobToken := ada.csrfToken(), bob.csrfToken()
	if adaToken == "" || adaToken == bobToken {
		t.Fatalf("each session needs its own token: ada=%q bob=%q", adaToken, bobToken)
	}

	for name, headers := range map[string]map[string]string{
		"no token":                             nil,
		"an empty token":                       {"X-CSRF-Token": ""},
		"a made-up token":                      {"X-CSRF-Token": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		"another session token":                {"X-CSRF-Token": bobToken},
		"the right token and a foreign origin": {"X-CSRF-Token": adaToken, "Origin": "https://evil.example"},
	} {
		code, body := ada.raw("POST", "/api/v2/workspaces", create, headers)
		if code != 403 {
			t.Errorf("%s: want 403, got %d %s", name, code, body)
		}
		if name != "the right token and a foreign origin" && !strings.Contains(body, "csrf_token_invalid") {
			t.Errorf("%s: the answer must name the problem: %s", name, body)
		}
	}
	if _, list := ada.do("GET", "/api/v2/workspaces", nil, nil); len(list["items"].([]any)) != 0 {
		t.Fatalf("a refused request must change nothing: %v", list)
	}

	if code, body := ada.raw("POST", "/api/v2/workspaces", create, map[string]string{"X-CSRF-Token": adaToken}); code != 201 {
		t.Fatalf("the right token: %d %s", code, body)
	}
	// Reading never needs it.
	if code, _ := ada.raw("GET", "/api/v2/workspaces", "", nil); code != 200 {
		t.Fatalf("GET without a token: %d", code)
	}
	// Every unsafe method is covered, not just POST.
	for _, m := range []string{"PATCH", "PUT", "DELETE"} {
		code, body := ada.raw(m, "/api/v2/workspaces/acme", `{"name":"X"}`, nil)
		if code != 403 || !strings.Contains(body, "csrf_token_invalid") {
			t.Errorf("%s without a token: %d %s", m, code, body)
		}
	}
	// After logout the old token is worth nothing.
	ada.do("POST", "/api/v2/auth/logout", nil, nil)
	if code, _ := ada.raw("POST", "/api/v2/workspaces", `{"slug":"again","name":"Again"}`, map[string]string{"X-CSRF-Token": adaToken}); code != 401 {
		t.Fatalf("a token of an ended session must not authenticate anything: %d", code)
	}
}

func TestAPITokensAndSignInDoNotNeedTheAntiForgeryToken(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	_, tk := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "ci", "workspace": "acme", "scope": "write"}, nil)
	bot := &person{e: e, client: &http.Client{}, token: tk["token"].(string)}
	// no cookie, no CSRF header: a script with a bearer token is not forgeable by a web page
	if code, body := bot.raw("POST", "/api/v2/workspaces/acme/projects", `{"identifier":"APP","name":"App"}`, map[string]string{"Authorization": "Bearer " + bot.token}); code != 201 {
		t.Fatalf("bearer token: %d %s", code, body)
	}
	// and /me does not hand a token to something that has no use for one
	_, me := bot.do("GET", "/api/v2/me", nil, nil)
	if _, has := me["csrf_token"]; has {
		t.Fatalf("an API token must not be given an anti-forgery token: %v", me)
	}
	// asking for a sign-in link happens before there is a session
	anon := &person{e: e, client: &http.Client{}}
	if code, body := anon.raw("POST", "/api/v2/auth/magic-link", `{"email":"new@example.com"}`, nil); code != 202 {
		t.Fatalf("magic link without a session: %d %s", code, body)
	}
}
