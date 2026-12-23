package server_test

import (
	"strings"
	"testing"
)

func TestPageLabels(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"
	_, pg := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Handbook"}, nil)
	_, other := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Notes"}, nil)
	id := pg["id"].(string)

	put := func(who *person, labels []string) (int, map[string]any) {
		return who.do("PUT", base+"/pages/"+id+"/labels", map[string]any{"labels": labels}, nil)
	}
	c, r := put(bob, []string{" Policy ", "hr", "policy", "Onboarding"})
	got, _ := r["labels"].([]any)
	if c != 200 || len(got) != 3 || got[0] != "hr" || got[1] != "Onboarding" || got[2] != "Policy" {
		t.Fatalf("set = %d %v", c, r)
	}
	if c, _ := put(gus, []string{"x"}); c != 404 {
		t.Errorf("a guest labels a page = %d, want 404 (guests do not see the wiki)", c)
	}
	for _, bad := range [][]string{{""}, {strings.Repeat("x", 31)}, {"1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"}} {
		if c, _ := put(ada, bad); c != 422 {
			t.Errorf("%.20v = %d, want 422", bad, c)
		}
	}
	if c, _ := ada.do("PUT", base+"/pages/00000000-0000-0000-0000-000000000001/labels", map[string]any{"labels": []string{"x"}}, nil); c != 404 {
		t.Errorf("a page that is not there = %d, want 404", c)
	}
	_, l := ada.do("GET", base+"/wiki/pages", nil, nil)
	byTitle := map[string][]any{}
	for _, p := range l["items"].([]any) {
		m := p.(map[string]any)
		byTitle[m["title"].(string)] = m["labels"].([]any)
	}
	if len(byTitle["Handbook"]) != 3 || byTitle["Notes"] == nil || len(byTitle["Notes"]) != 0 {
		t.Errorf("the list: %v", byTitle)
	}
	// A set replaces what was there; empty clears.
	if c, r := put(ada, []string{"only"}); c != 200 || len(r["labels"].([]any)) != 1 {
		t.Errorf("replace = %d %v", c, r)
	}
	if c, r := put(ada, []string{}); c != 200 || len(r["labels"].([]any)) != 0 {
		t.Errorf("clear = %d %v", c, r)
	}
	_ = other

	// A viewer of a project may read its pages and not label them.
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'viewer' FROM projects WHERE identifier = 'A'`, gus.id())
	_, pp := ada.do("POST", base+"/projects/A/pages", map[string]any{"title": "Runbook"}, nil)
	if c, _ := gus.do("PUT", base+"/pages/"+pp["id"].(string)+"/labels", map[string]any{"labels": []string{"x"}}, nil); c != 403 {
		t.Errorf("a viewer labels a project page = %d, want 403", c)
	}
	if c, _ := ada.do("PUT", base+"/pages/"+pp["id"].(string)+"/labels", map[string]any{"labels": []string{"x"}}, nil); c != 200 {
		t.Errorf("an admin labels a project page = %d", c)
	}
}
