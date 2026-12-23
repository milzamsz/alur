package server_test

import (
	"strings"
	"testing"
)

func TestAccountNameSessionsAndWhoMayUseThem(t *testing.T) {
	e, login, _ := setup(t)
	ada, adaPhone, bob := login("ada@example.com"), login("ada@example.com"), login("bob@example.com")

	// the name
	if code, r := ada.do("PATCH", "/api/v2/account", map[string]string{"name": "  Ada Lovelace "}, nil); code != 200 || r["name"] != "Ada Lovelace" {
		t.Fatalf("rename = %d %v", code, r)
	}
	if _, me := ada.do("GET", "/api/v2/me", nil, nil); me["name"] != "Ada Lovelace" {
		t.Fatalf("/me after rename = %v", me)
	}
	for name, body := range map[string]string{"empty": "", "blank": "   ", "too long": strings.Repeat("x", 81)} {
		if code, _ := ada.do("PATCH", "/api/v2/account", map[string]string{"name": body}, nil); code != 422 {
			t.Errorf("a %s name = %d, want 422", name, code)
		}
	}

	// the sessions: two for Ada (her laptop and her phone), the one asking is marked
	code, l := ada.do("GET", "/api/v2/account/sessions", nil, nil)
	items, _ := l["items"].([]any)
	if code != 200 || len(items) != 2 {
		t.Fatalf("Ada's sessions = %d %v", code, l)
	}
	current, other := "", ""
	for _, it := range items {
		s := it.(map[string]any)
		if s["current"] == true {
			current = s["id"].(string)
		} else {
			other = s["id"].(string)
		}
	}
	if current == "" || other == "" {
		t.Fatalf("exactly one session is the current one: %v", items)
	}
	_, theirs := adaPhone.do("GET", "/api/v2/account/sessions", nil, nil)
	for _, it := range theirs["items"].([]any) {
		if s := it.(map[string]any); s["current"] == true && s["id"] == current {
			t.Errorf("the phone must see itself as current, not the laptop")
		}
	}

	// nobody ends someone else's session; to them it does not exist
	if code, _ := bob.do("DELETE", "/api/v2/account/sessions/"+other, nil, nil); code != 404 {
		t.Fatalf("Bob ended Ada's session: %d", code)
	}
	if code, _ := adaPhone.do("GET", "/api/v2/me", nil, nil); code != 200 {
		t.Fatalf("the phone is still signed in = %d", code)
	}
	// Ada signs the other device out, and it is signed out at once
	if code, _ := ada.do("DELETE", "/api/v2/account/sessions/"+other, nil, nil); code != 204 {
		t.Fatalf("revoke = %d", code)
	}
	if code, _ := ada.do("DELETE", "/api/v2/account/sessions/"+other, nil, nil); code != 404 {
		t.Fatalf("revoking twice = %d, want 404", code)
	}
	signedOut := 0
	for _, p := range []*person{ada, adaPhone} {
		if code, _ := p.do("GET", "/api/v2/me", nil, nil); code == 401 {
			signedOut++
		}
	}
	if signedOut != 1 {
		t.Fatalf("exactly one of Ada's two devices is signed out, got %d", signedOut)
	}

	// a token cannot manage the account
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	signedIn := ada
	if code, _ := ada.do("GET", "/api/v2/me", nil, nil); code != 200 {
		signedIn = adaPhone
	}
	_, made := signedIn.do("POST", "/api/v2/tokens", map[string]any{"name": "bot", "workspace": "acme", "scope": "write"}, nil)
	bot := bearer(e, made["token"].(string))
	if code, _ := bot.do("PATCH", "/api/v2/account", map[string]string{"name": "x"}, nil); code != 403 {
		t.Errorf("a token renamed the account: %d", code)
	}
	if code, _ := bot.do("GET", "/api/v2/account/sessions", nil, nil); code != 403 {
		t.Errorf("a token listed sessions: %d", code)
	}
	if code, _ := (&person{e: e, client: bob.client}).do("GET", "/api/v2/account/sessions", nil, nil); code != 200 {
		t.Errorf("Bob lists his own sessions: %d", code)
	}
}
