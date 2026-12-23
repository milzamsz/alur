package server_test

import (
	"strings"
	"testing"
)

func TestDraftsArePrivateToTheirAuthor(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	base := "/api/v2/workspaces/acme/drafts"

	code, d := ada.do("POST", base, map[string]any{"project": "alur", "title": "Half done", "description": "to finish", "data": map[string]any{"priority": "high", "labels": []string{"x"}}}, nil)
	if code != 201 || d["project"] != "ALUR" || d["title"] != "Half done" || d["data"].(map[string]any)["priority"] != "high" {
		t.Fatalf("create = %d %v", code, d)
	}
	id := d["id"].(string)
	// no project, no data: still a draft
	if code, e := ada.do("POST", base, map[string]any{"title": "Just a thought"}, nil); code != 201 || e["project"] != nil {
		t.Fatalf("a bare draft = %d %v", code, e)
	}

	code, l := ada.do("GET", base, nil, nil)
	items := l["items"].([]any)
	if code != 200 || len(items) != 2 || items[0].(map[string]any)["title"] != "Just a thought" {
		t.Fatalf("list, newest first = %d %v", code, l)
	}

	// nobody else sees, changes or deletes them
	if _, bl := bob.do("GET", base, nil, nil); len(bl["items"].([]any)) != 0 {
		t.Fatalf("Bob sees Ada's drafts: %v", bl)
	}
	if code, _ := bob.do("PUT", base+"/"+id, map[string]any{"title": "mine now"}, nil); code != 404 {
		t.Fatalf("Bob changed Ada's draft = %d", code)
	}
	if code, _ := bob.do("DELETE", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("Bob deleted Ada's draft = %d", code)
	}

	// changing keeps the identity and moves it to the top
	if code, r := ada.do("PUT", base+"/"+id, map[string]any{"project": "ALUR", "title": "Finished thinking", "data": map[string]any{}}, nil); code != 200 || r["title"] != "Finished thinking" {
		t.Fatalf("replace = %d %v", code, r)
	}
	if _, l2 := ada.do("GET", base, nil, nil); l2["items"].([]any)[0].(map[string]any)["id"] != id {
		t.Fatalf("a changed draft is the newest: %v", l2)
	}

	// a project the author cannot see cannot be named
	if code, _ := bob.do("POST", base, map[string]any{"project": "SEC", "title": "x"}, nil); code != 404 {
		t.Fatalf("a draft for a private project Bob cannot see = %d, want 404", code)
	}
	// ... and one that was visible and no longer is does not leak its code
	sql(`UPDATE projects SET visibility = 'private' WHERE identifier = 'ALUR'`)
	if _, bl := ada.do("GET", base, nil, nil); bl["items"] == nil {
		t.Fatalf("Ada still lists her drafts")
	}
	bd := func() map[string]any { _, r := bob.do("POST", base, map[string]any{"title": "bob's"}, nil); return r }()
	sql(`UPDATE work_item_drafts SET project_id = (SELECT id FROM projects WHERE identifier='ALUR') WHERE id = $1`, bd["id"])
	for _, it := range func() []any { _, r := bob.do("GET", base, nil, nil); return r["items"].([]any) }() {
		if it.(map[string]any)["project"] != nil {
			t.Fatalf("a project Bob cannot see shows its code in his draft: %v", it)
		}
	}

	// limits
	if code, _ := ada.do("POST", base, map[string]any{"title": strings.Repeat("x", 501)}, nil); code != 422 {
		t.Errorf("a long title = %d, want 422", code)
	}
	if code, _ := ada.do("POST", base, map[string]any{"title": "x", "data": []any{1}}, nil); code != 422 && code != 400 {
		t.Errorf("data that is not an object = %d, want 422", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("delete twice = %d, want 404", code)
	}
}

func TestADraftCountIsCapped(t *testing.T) {
	_, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO work_item_drafts (id, workspace_id, owner_id, title) SELECT gen_random_uuid(), w.id, $1, 'd' FROM workspaces w, generate_series(1, 100) WHERE w.slug = 'acme'`, ada.id())
	if code, r := ada.do("POST", "/api/v2/workspaces/acme/drafts", map[string]any{"title": "one too many"}, nil); code != 409 {
		t.Fatalf("the 101st draft = %d %v, want 409", code, r)
	}
}
