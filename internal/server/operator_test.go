package server_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"alur.work/v2/internal/platform/config"
)

func withOperators(t *testing.T, emails ...string) {
	configure = func(c *config.Config) { c.OperatorEmails = emails }
	t.Cleanup(func() { configure = nil })
}

func rows(t *testing.T, e *env, q string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTheOperatorPagesExistOnlyForOperators(t *testing.T) {
	withOperators(t, "Ops@example.com")
	e, login, sql := setup(t)
	ada, bob, ops := login("ada@example.com"), login("bob@example.com"), login("ops@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ops.do("POST", "/api/v2/workspaces", map[string]string{"slug": "ops-ws", "name": "Ops"}, nil)
	_, tk := ops.do("POST", "/api/v2/tokens", map[string]any{"name": "agent", "workspace": "ops-ws", "scope": "write"}, nil)
	for name, c := range map[string]struct {
		p    *person
		code int
	}{
		"owner":               {ada, 404},
		"member":              {bob, 404},
		"nobody signed in":    {&person{e: e, client: http.DefaultClient}, 401},
		"an operator's token": {bearer(e, tk["token"].(string)), 404},
	} {
		if code, _ := c.p.do("GET", "/api/v2/operator/adoption", nil, nil); code != c.code {
			t.Errorf("%s = %d, want %d", name, code, c.code)
		}
	}

	// the operator sees how far workspaces get, as numbers that name no workspace and no person
	code, ad := ops.do("GET", "/api/v2/operator/adoption", nil, nil)
	if code != 200 || ad["workspaces"].(float64) < 2 || ad["activated"].(float64) != 0 || ad["with_colleague"].(float64) < 1 {
		t.Fatalf("adoption: %d %v", code, ad)
	}
	for k, v := range ad {
		if k == "cohorts" {
			continue // months and counts, checked by the cohort test
		}
		if _, isNumber := v.(float64); !isNumber {
			t.Errorf("adoption field %s is not a number: %v (the numbers must not name anyone)", k, v)
		}
	}
}

func TestAdoptionCohortsShowOnlyGroupsTooBigToPointAtAnyone(t *testing.T) {
	withOperators(t, "ops@example.com")
	_, login, sql := setup(t)
	ada, ops := login("ada@example.com"), login("ops@example.com")
	cohorts := func() []any {
		code, ad := ops.do("GET", "/api/v2/operator/adoption", nil, nil)
		if code != 200 {
			t.Fatalf("adoption: %d", code)
		}
		return ad["cohorts"].([]any)
	}
	for i := 1; i <= 4; i++ {
		ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": fmt.Sprintf("ws-%d", i), "name": "W"}, nil)
	}
	if c := cohorts(); len(c) != 0 {
		t.Fatalf("four workspaces in a month are shown: %v", c)
	}
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "ws-5", "name": "W"}, nil)
	c := cohorts()
	if len(c) != 1 || c[0].(map[string]any)["workspaces"] != float64(5) || c[0].(map[string]any)["activated"] != float64(0) {
		t.Fatalf("five workspaces in a month: %v", c)
	}
	sql(`UPDATE workspaces SET created_at = '2020-01-15' WHERE slug = 'ws-5'`)
	if c := cohorts(); len(c) != 0 {
		t.Fatalf("a month of four and a month of one are shown: %v", c)
	}
}

// Workspaces used to become read-only when nobody paid. Nothing is paid for now, whatever an old workspace's records say.
func TestAnOldWorkspaceCanAlwaysBeChanged(t *testing.T) {
	_, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`UPDATE workspaces SET created_at = now() - interval '400 days'`)
	if code, b := ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]string{"name": "App", "identifier": "APP"}, nil); code != 201 {
		t.Fatalf("a new project in an old workspace: %d %v", code, b)
	}
	if code, _ := ada.do("GET", "/api/v2/workspaces/acme/billing", nil, nil); code != 404 {
		t.Fatalf("the billing route is still there: %d", code)
	}
}
