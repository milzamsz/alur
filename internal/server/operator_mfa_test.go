package server_test

import (
	"context"
	"testing"
	"time"

	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/config"
)

func operatorsNeedMFA(t *testing.T, breakGlassUntil time.Time) {
	configure = func(c *config.Config) {
		c.OperatorEmails = []string{"ops@example.com"}
		c.OperatorRequireMFA = true
		c.OperatorBreakGlassUntil = breakGlassUntil
	}
	t.Cleanup(func() { configure = nil })
}

func operatorAudit(t *testing.T, e *env, action string) int {
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM operator_audit WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAnOperatorWithoutASecondFactorIsAskedForOne(t *testing.T) {
	operatorsNeedMFA(t, time.Time{})
	e, login, _ := setup(t)
	ops, ada := login("ops@example.com"), login("ada@example.com") // both by magic link: one factor
	code, body := ops.do("GET", "/api/v2/operator/adoption", nil, nil)
	if code != 403 || errCode(body) != "mfa_required" {
		t.Fatalf("an operator with one factor: %d %v", code, body)
	}
	if n := operatorAudit(t, e, "operator.mfa_refused"); n != 1 {
		t.Fatalf("the refusal is recorded: %d", n)
	}
	// someone who is not an operator still finds no such page: not even the second factor is asked for
	if code, _ := ada.do("GET", "/api/v2/operator/adoption", nil, nil); code != 404 {
		t.Fatalf("a person who is not an operator: %d", code)
	}
}

func TestAnOperatorWhoSignedInThroughTheProviderWithTwoFactorsIsLetIn(t *testing.T) {
	cases := map[string]struct {
		amr  []string
		code int
	}{
		"the provider says mfa":          {[]string{"mfa"}, 200},
		"a password and a one-time code": {[]string{"pwd", "otp"}, 200},
		"a password alone":               {[]string{"pwd"}, 403},
		"nothing said":                   {nil, 403},
		"the same method named twice":    {[]string{"pwd", "pwd"}, 403},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			operatorsNeedMFA(t, time.Time{})
			e, _, f := setup2(t)
			f.email, f.amr = "ops@example.com", c.amr
			cl, res := oidcSignIn(t, e, f, "casdoor")
			if res.Header.Get("Location") != "/" {
				t.Fatalf("sign-in: %d %s", res.StatusCode, res.Header.Get("Location"))
			}
			p := &person{e: e, client: cl, email: "ops@example.com"}
			if code, _ := p.do("GET", "/api/v2/operator/adoption", nil, nil); code != c.code {
				t.Fatalf("%s: %d, want %d", name, code, c.code)
			}
		})
	}
}

// setup2 is the server with an OpenID Connect provider that can say which factors were used.
func setup2(t *testing.T) (*env, func(string) *person, *fakeIdP) {
	e, login, f := oidcEnv(t)
	e.auth.Providers = map[string]auth.Provider{"casdoor": auth.OIDC("casdoor", f.URL, "cid", "shh")}
	return e, login, f
}

func TestBreakGlassSetsTheSecondFactorAsideForAWhileAndSaysSoEachTime(t *testing.T) {
	operatorsNeedMFA(t, time.Now().Add(time.Hour))
	e, login, _ := setup(t)
	ops := login("ops@example.com")
	for i := 0; i < 2; i++ {
		if code, _ := ops.do("GET", "/api/v2/operator/adoption", nil, nil); code != 200 {
			t.Fatalf("during the emergency: %d", code)
		}
	}
	if n := operatorAudit(t, e, "operator.mfa_set_aside"); n != 2 {
		t.Fatalf("each use is recorded: %d", n)
	}
	var path string
	_ = e.pool.QueryRow(context.Background(), `SELECT detail->>'path' FROM operator_audit WHERE action = 'operator.mfa_set_aside' LIMIT 1`).Scan(&path)
	if path != "/api/v2/operator/adoption" {
		t.Fatalf("what was done is recorded: %q", path)
	}
}

func TestBreakGlassEndsWhenItsTimeIsUp(t *testing.T) {
	operatorsNeedMFA(t, time.Now().Add(-time.Minute))
	e, login, _ := setup(t)
	ops := login("ops@example.com")
	if code, body := ops.do("GET", "/api/v2/operator/adoption", nil, nil); code != 403 || errCode(body) != "mfa_required" {
		t.Fatalf("after the emergency: %d %v", code, body)
	}
	if operatorAudit(t, e, "operator.mfa_set_aside") != 0 {
		t.Fatal("an expired window was used")
	}
}

// Casdoor has no amr: it fills preferredMfaType for a person who enrolled a factor, and then asks for it at every sign-in.
func TestAProviderWithItsOwnMFAClaimIsReadByThatName(t *testing.T) {
	cases := map[string]struct {
		extra map[string]any
		code  int
	}{
		"enrolled":        {map[string]any{"preferredMfaType": "totp"}, 200},
		"claim empty":     {map[string]any{"preferredMfaType": ""}, 403},
		"claim absent":    {nil, 403},
		"amr is not read": {map[string]any{"amr": []string{"mfa"}}, 403},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			operatorsNeedMFA(t, time.Time{})
			e, _, f := oidcEnv(t)
			f.email, f.extra = "ops@example.com", c.extra
			p := auth.OIDC("casdoor", f.URL, "cid", "shh")
			p.MFAClaim = "preferredMfaType"
			e.auth.Providers = map[string]auth.Provider{"casdoor": p}
			cl, res := oidcSignIn(t, e, f, "casdoor")
			if res.Header.Get("Location") != "/" {
				t.Fatalf("sign-in: %d %s", res.StatusCode, res.Header.Get("Location"))
			}
			op := &person{e: e, client: cl, email: "ops@example.com"}
			if code, _ := op.do("GET", "/api/v2/operator/adoption", nil, nil); code != c.code {
				t.Fatalf("%s: %d, want %d", name, code, c.code)
			}
		})
	}
}
