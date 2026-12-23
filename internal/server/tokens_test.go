package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// bearer makes a person who calls the API with a token instead of a cookie.
func bearer(e *env, token string) *person {
	return &person{e: e, client: http.DefaultClient, email: "token", token: token}
}

func TestTokensAreBoundToOneWorkspaceAndScope(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "beta", "name": "Beta"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)

	code, rd := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "ci", "workspace": "acme", "scope": "read"}, nil)
	if code != 201 || !strings.HasPrefix(rd["token"].(string), "alur_") {
		t.Fatalf("create read token = %d %v", code, rd)
	}
	_, wr := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "bot", "workspace": "acme", "scope": "write"}, nil)
	read, write := bearer(e, rd["token"].(string)), bearer(e, wr["token"].(string))

	if code, _ := read.do("GET", "/api/v2/workspaces/acme/projects", nil, nil); code != 200 {
		t.Fatalf("read token reads = %d", code)
	}
	// Another workspace of the same person looks like it does not exist.
	if code, _ := read.do("GET", "/api/v2/workspaces/beta/projects", nil, nil); code != 404 {
		t.Fatalf("read token in another workspace = %d", code)
	}
	if code, b := read.do("POST", "/api/v2/workspaces/acme/projects/A/work-items", map[string]any{"title": "x"}, nil); code != 403 || errCode(b) != "insufficient_scope" {
		t.Fatalf("read token writes = %d %v", code, b)
	}
	if code, _ := write.do("POST", "/api/v2/workspaces/acme/projects/A/work-items", map[string]any{"title": "from a bot"}, nil); code != 201 {
		t.Fatalf("write token writes = %d", code)
	}
	if code, _ := write.do("GET", "/api/v2/workspaces/beta/projects", nil, nil); code != 404 {
		t.Fatalf("write token in another workspace = %d", code)
	}
	// A token sees only its own workspace and cannot make new ones or new tokens.
	if _, l := write.do("GET", "/api/v2/workspaces", nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("workspace list through a token = %v", l)
	}
	if code, _ := write.do("POST", "/api/v2/workspaces", map[string]string{"slug": "evil", "name": "Evil"}, nil); code != 403 {
		t.Fatalf("a token created a workspace: %d", code)
	}
	if code, _ := write.do("POST", "/api/v2/tokens", map[string]any{"name": "more", "workspace": "acme", "scope": "write"}, nil); code != 403 {
		t.Fatalf("a token created a token: %d", code)
	}
	if code, _ := write.do("GET", "/api/v2/tokens", nil, nil); code != 403 {
		t.Fatalf("a token listed tokens: %d", code)
	}

	// The list never shows secrets, and a revoked token stops working at once.
	_, list := ada.do("GET", "/api/v2/tokens", nil, nil)
	raw, _ := json_(list)
	if strings.Contains(raw, "alur_") || len(list["items"].([]any)) != 2 {
		t.Fatalf("token list = %s", raw)
	}
	if code, _ := ada.do("DELETE", "/api/v2/tokens/"+wr["id"].(string), nil, nil); code != 204 {
		t.Fatalf("revoke = %d", code)
	}
	if code, _ := write.do("GET", "/api/v2/workspaces/acme/projects", nil, nil); code != 401 {
		t.Fatalf("revoked token = %d", code)
	}
}

func TestTokenCreationChecksMembershipAndInput(t *testing.T) {
	_, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	if code, _ := bob.do("POST", "/api/v2/tokens", map[string]any{"name": "x", "workspace": "acme", "scope": "read"}, nil); code != 404 {
		t.Fatalf("a stranger made a token for acme: %d", code)
	}
	for _, body := range []map[string]any{
		{"name": "", "workspace": "acme", "scope": "read"},
		{"name": "x", "workspace": "acme", "scope": "admin"},
		{"name": "x", "workspace": "acme", "scope": "read", "expires_in_days": 4000},
	} {
		if code, _ := ada.do("POST", "/api/v2/tokens", body, nil); code != 422 {
			t.Fatalf("%v = %d", body, code)
		}
	}
	if code, _ := bearer(nil2(ada), "alur_nonsense").do("GET", "/api/v2/me", nil, nil); code != 401 {
		t.Fatalf("a made-up token = %d", code)
	}
}

func json_(m map[string]any) (string, error) {
	b, err := jsonMarshal(m)
	return string(b), err
}

var _ = io.Discard
