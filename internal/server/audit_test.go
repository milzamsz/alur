package server_test

import (
	"testing"
)

func auditActions(t *testing.T, p *person) []string {
	t.Helper()
	code, l := p.do("GET", "/api/v2/workspaces/acme/audit-log", nil, nil)
	if code != 200 {
		t.Fatalf("audit-log = %d %v", code, l)
	}
	var out []string
	for _, it := range l["items"].([]any) {
		out = append(out, it.(map[string]any)["action"].(string))
	}
	return out
}

func count(l []string, a string) int {
	n := 0
	for _, x := range l {
		if x == a {
			n++
		}
	}
	return n
}

func TestAuditLogRecordsSecurityRelevantChanges(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	p := "/api/v2/workspaces/acme/projects"
	ada.do("POST", p, map[string]any{"identifier": "A", "name": "A"}, nil)

	ada.do("PATCH", p+"/A", map[string]any{"name": "Renamed"}, nil) // a rename is not a security change
	ada.do("PATCH", p+"/A", map[string]any{"visibility": "private"}, nil)
	ada.do("PATCH", p+"/A", map[string]any{"visibility": "private"}, nil) // unchanged: no second entry
	ada.do("PUT", p+"/A/identifier", map[string]any{"identifier": "AA"}, nil)
	ada.do("PUT", p+"/AA/members/"+bob.id(), map[string]any{"role": "viewer"}, nil)
	ada.do("POST", p+"/AA/archive", nil, nil)
	ada.do("POST", p+"/AA/restore", nil, nil)
	_, tk := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "ci", "workspace": "acme", "scope": "read"}, nil)
	ada.do("DELETE", "/api/v2/tokens/"+tk["id"].(string), nil, nil)

	got := auditActions(t, ada)
	want := map[string]int{"project.visibility_changed": 1, "project.identifier_changed": 1, "project.member_granted": 1,
		"project.archived": 1, "project.restored": 1, "token.created": 1, "token.revoked": 1}
	for a, n := range want {
		if count(got, a) != n {
			t.Errorf("%s recorded %d times, want %d (all: %v)", a, count(got, a), n, got)
		}
	}
	if len(got) != 7 {
		t.Errorf("unexpected entries: %v", got)
	}

	_, l := ada.do("GET", "/api/v2/workspaces/acme/audit-log?action=project.archived", nil, nil)
	items := l["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["actor_email"] != "ada@example.com" {
		t.Fatalf("filter = %v", l)
	}

	// Only owners and admins may read it; a plain member may not.
	if code, _ := bob.do("GET", "/api/v2/workspaces/acme/audit-log", nil, nil); code != 403 {
		t.Fatalf("a member read the audit log: %d", code)
	}
}

func TestAnEntryIsNotWrittenWhenTheChangeFails(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	p := "/api/v2/workspaces/acme/projects"
	ada.do("POST", p, map[string]any{"identifier": "A", "name": "A"}, nil)
	ada.do("POST", p, map[string]any{"identifier": "B", "name": "B"}, nil)
	if code, _ := ada.do("PUT", p+"/A/identifier", map[string]any{"identifier": "B"}, nil); code != 409 {
		t.Fatalf("taken code = %d", code)
	}
	if n := count(auditActions(t, ada), "project.identifier_changed"); n != 0 {
		t.Fatalf("a refused change left %d audit entries", n)
	}
}
