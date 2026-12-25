package server_test

import (
	"testing"
	"time"

	"alur.work/v2/internal/platform/config"
)

// sentTo waits for the sign-in link of an address: with InviteOnly it is sent in the background.
func sentTo(e *env, email string) string {
	for range 100 {
		e.mail.mu.Lock()
		tok := e.mail.links[email]
		e.mail.mu.Unlock()
		if tok != "" {
			return tok
		}
		time.Sleep(20 * time.Millisecond)
	}
	return ""
}

func TestAPrivateServerGivesAccountsOnlyToInvitedPeople(t *testing.T) {
	e, login, f := oauthEnv(t)
	ada := login("ada@example.com") // has an account from before
	e.auth.InviteOnly, e.auth.OperatorEmails = true, []string{"Boss@Example.com"}
	anyone := &person{e: e, client: e.srv.Client()}
	ask := func(email string) {
		t.Helper()
		e.mail.mu.Lock()
		delete(e.mail.links, email)
		e.mail.mu.Unlock()
		if code, _ := anyone.do("POST", "/api/v2/auth/magic-link", map[string]string{"email": email}, nil); code != 202 {
			t.Fatalf("asking for a link must look the same for every address: %s got %d", email, code)
		}
	}
	consume := func(tok string) int {
		code, _ := anyone.do("POST", "/api/v2/auth/magic-link/consume", map[string]string{"token": tok}, nil)
		return code
	}
	google := func(email string) string {
		t.Helper()
		f.profile = map[string]any{"sub": "g-" + email, "email": email, "email_verified": true}
		_, res := signIn(t, e, f, "google", "good", nil)
		return res.Header.Get("Location")
	}
	accounts := func(email string) int { return rows(t, e, `SELECT count(*) FROM users WHERE email = $1`, email) }

	if _, out := anyone.do("GET", "/api/v2/auth/providers", nil, nil); out["invite_only"] != true {
		t.Fatalf("the sign-in page must learn that the server is by invitation: %v", out)
	}

	// A stranger: no mail, no account, by link or by provider. Asking for an operator's link afterwards and receiving it
	// shows that the background mail had its chance.
	ask("eve@example.com")
	ask("boss@example.com")
	if sentTo(e, "boss@example.com") == "" {
		t.Fatal("an operator must be able to make the first account")
	}
	e.mail.mu.Lock()
	leaked := e.mail.links["eve@example.com"]
	e.mail.mu.Unlock()
	if leaked != "" {
		t.Fatal("a stranger got a sign-in link")
	}
	if to := google("eve@example.com"); to != "/auth?error=not_invited" {
		t.Fatalf("a stranger with a Google account was sent to %q", to)
	}
	if accounts("eve@example.com") != 0 {
		t.Fatal("a stranger got an account")
	}
	if code := consume(sentTo(e, "boss@example.com")); code != 204 {
		t.Fatalf("operator = %d", code)
	}

	// People who have an account keep it.
	ask("ada@example.com")
	if consume(sentTo(e, "ada@example.com")) != 204 {
		t.Fatal("an account that exists must keep working")
	}
	if to := google("ada@example.com"); to != "/auth?notice=link" {
		t.Fatalf("linking Google to an account that exists must keep working: %q", to)
	}

	// Invited people get in, by either way.
	ada.do("POST", "/api/v2/workspaces", map[string]string{"name": "Acme", "slug": "acme"}, nil)
	invite := func(email string) string {
		t.Helper()
		code, out := ada.do("POST", "/api/v2/workspaces/acme/invitations", map[string]any{"email": email, "role": "member"}, nil)
		if code != 201 {
			t.Fatalf("invite = %d %v", code, out)
		}
		return out["id"].(string)
	}
	invite("Bob@example.com")
	ask("bob@example.com")
	if consume(sentTo(e, "bob@example.com")) != 204 {
		t.Fatal("an invited person must be able to sign in")
	}
	invite("carl@example.com")
	if to := google("carl@example.com"); to != "/" {
		t.Fatalf("an invited person with Google was sent to %q", to)
	}

	// An invitation that ends closes the door again, also for a link that is already in the mailbox.
	revoked := invite("dan@example.com")
	ask("dan@example.com")
	tok := sentTo(e, "dan@example.com")
	if code, _ := ada.do("DELETE", "/api/v2/workspaces/acme/invitations/"+revoked, nil, nil); code != 204 {
		t.Fatalf("revoke = %d", code)
	}
	if code := consume(tok); code != 422 {
		t.Fatalf("a link of a revoked invitation = %d", code)
	}
	invite("fay@example.com")
	if _, err := e.pool.Exec(t.Context(), `UPDATE workspace_invitations SET expires_at = now() - interval '1 minute' WHERE email = 'fay@example.com'`); err != nil {
		t.Fatal(err)
	}
	if to := google("fay@example.com"); to != "/auth?error=not_invited" {
		t.Fatalf("an expired invitation led to %q", to)
	}
	if accounts("dan@example.com")+accounts("fay@example.com") != 0 {
		t.Fatal("an ended invitation gave an account")
	}
}

func TestSignupSettingIsReadFromTheEnvironment(t *testing.T) {
	for v, want := range map[string]bool{"": false, "open": false, "invite": true} {
		c, err := config.Load(func(k string) string { return map[string]string{"DATABASE_URL": "postgres://x/y", "SIGNUP": v}[k] })
		if err != nil || c.InviteOnly != want {
			t.Errorf("SIGNUP=%q: invite only = %v, err = %v", v, c.InviteOnly, err)
		}
	}
	if _, err := config.Load(func(k string) string {
		return map[string]string{"DATABASE_URL": "postgres://x/y", "SIGNUP": "closed"}[k]
	}); err == nil {
		t.Error("a misspelt SIGNUP must stop the server, not leave it open")
	}
}
