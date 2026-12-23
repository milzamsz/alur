package server_test

import (
	"fmt"
	"testing"
)

func TestWikiPagesHierarchyVersionsAndConflicts(t *testing.T) {
	_, ada, _ := seed(t)
	base := "/api/v2/workspaces/acme"

	code, root := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Handbook", "content": "# Hello"}, nil)
	if code != 201 || root["version"] != float64(1) || root["project_id"] != nil {
		t.Fatalf("create = %d %v", code, root)
	}
	rid := root["id"].(string)
	_, child := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Onboarding", "parent": rid}, nil)
	cid := child["id"].(string)
	if code, _ := ada.do("POST", base+"/wiki/pages", map[string]any{"title": " "}, nil); code != 422 {
		t.Fatalf("empty title = %d", code)
	}
	if code, _ := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "x", "parent": "00000000-0000-0000-0000-000000000000"}, nil); code != 422 {
		t.Fatalf("missing parent = %d", code)
	}
	_, l := ada.do("GET", base+"/wiki/pages", nil, nil)
	if n := len(l["items"].([]any)); n != 2 {
		t.Fatalf("list = %d", n)
	}

	// Editing needs the version you started from; a stale one is a conflict and changes nothing.
	if code, _ := ada.do("PATCH", base+"/pages/"+rid, map[string]any{"content": "no base"}, nil); code != 422 {
		t.Fatalf("no base_version = %d", code)
	}
	code, p := ada.do("PATCH", base+"/pages/"+rid, map[string]any{"base_version": 1, "content": "# Hello, world"}, nil)
	if code != 200 || p["version"] != float64(2) {
		t.Fatalf("edit = %d %v", code, p)
	}
	if code, _ := ada.do("PATCH", base+"/pages/"+rid, map[string]any{"base_version": 1, "content": "stale overwrite"}, nil); code != 409 {
		t.Fatalf("stale edit = %d", code)
	}
	if _, got := ada.do("GET", base+"/pages/"+rid, nil, nil); got["content"] != "# Hello, world" {
		t.Fatalf("a refused edit changed the page: %v", got)
	}
	// Moving a page changes no text, so it adds no version.
	ada.do("PATCH", base+"/pages/"+cid, map[string]any{"base_version": 1, "parent": nil}, nil)
	if _, got := ada.do("GET", base+"/pages/"+cid, nil, nil); got["version"] != float64(1) || got["parent_id"] != nil {
		t.Fatalf("move = %v", got)
	}
	// A page cannot be moved under its own descendant.
	ada.do("PATCH", base+"/pages/"+cid, map[string]any{"base_version": 1, "parent": rid}, nil)
	if code, _ := ada.do("PATCH", base+"/pages/"+rid, map[string]any{"base_version": 2, "parent": cid}, nil); code != 422 {
		t.Fatalf("a cycle = %d", code)
	}

	// History and restore: the old text returns as a new version.
	_, vs := ada.do("GET", base+"/pages/"+rid+"/versions", nil, nil)
	if n := len(vs["items"].([]any)); n != 2 {
		t.Fatalf("versions = %v", vs)
	}
	code, rest := ada.do("POST", base+"/pages/"+rid+"/versions/1/restore", nil, nil)
	if code != 200 || rest["content"] != "# Hello" || rest["version"] != float64(3) {
		t.Fatalf("restore = %d %v", code, rest)
	}
	if code, _ := ada.do("POST", base+"/pages/"+rid+"/versions/9/restore", nil, nil); code != 404 {
		t.Fatalf("restore a missing version = %d", code)
	}

	// Archiving hides the page and keeps the ones under it.
	if code, _ := ada.do("DELETE", base+"/pages/"+rid, nil, nil); code != 204 {
		t.Fatalf("archive = %d", code)
	}
	if code, _ := ada.do("GET", base+"/pages/"+rid, nil, nil); code != 404 {
		t.Fatalf("archived page = %d", code)
	}
	if code, _ := ada.do("GET", base+"/pages/"+cid, nil, nil); code != 200 {
		t.Fatalf("the child must stay = %d", code)
	}
}

func TestProjectPagesFollowProjectAccess(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "PUB", "name": "Public"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"

	_, secret := ada.do("POST", base+"/projects/SEC/pages", map[string]any{"title": "Plans", "content": "secret plans"}, nil)
	sid := secret["id"].(string)
	_, wiki := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Wiki"}, nil)
	_, pub := ada.do("POST", base+"/projects/PUB/pages", map[string]any{"title": "Notes"}, nil)

	// A member does not see a private project's page, and it looks absent.
	if code, _ := bob.do("GET", base+"/pages/"+sid, nil, nil); code != 404 {
		t.Fatalf("member reads a private page = %d", code)
	}
	if code, _ := bob.do("GET", base+"/projects/SEC/pages", nil, nil); code != 404 {
		t.Fatalf("member lists a private project's pages = %d", code)
	}
	if code, _ := bob.do("GET", base+"/pages/"+wiki["id"].(string), nil, nil); code != 200 {
		t.Fatalf("member reads the wiki = %d", code)
	}
	// A guest has no wiki and no page without a grant.
	if code, _ := gus.do("GET", base+"/wiki/pages", nil, nil); code != 404 {
		t.Fatalf("guest wiki = %d", code)
	}
	if code, _ := gus.do("GET", base+"/pages/"+pub["id"].(string), nil, nil); code != 404 {
		t.Fatalf("guest reads a public project's page = %d", code)
	}
	ada.do("PUT", base+"/projects/SEC/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	if code, _ := gus.do("GET", base+"/pages/"+sid, nil, nil); code != 200 {
		t.Fatalf("a viewer reads a shared page = %d", code)
	}
	if code, _ := gus.do("PATCH", base+"/pages/"+sid, map[string]any{"base_version": 1, "content": "x"}, nil); code != 403 {
		t.Fatalf("a viewer edits a page = %d", code)
	}
	ada.do("PUT", base+"/projects/SEC/members/"+gus.id(), map[string]any{"role": "editor"}, nil)
	if code, _ := gus.do("PATCH", base+"/pages/"+sid, map[string]any{"base_version": 1, "content": "guest edit"}, nil); code != 200 {
		t.Fatalf("an editor edits a page = %d", code)
	}
	// A parent must live in the same place: a wiki page cannot sit under a project page, in the service or the database.
	if code, _ := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Bad", "parent": sid}, nil); code != 422 {
		t.Fatalf("cross-scope parent = %d", code)
	}
	if _, err := e.pool.Exec(t.Context(), fmt.Sprintf(
		`UPDATE pages SET parent_id = '%s' WHERE id = '%s'`, sid, wiki["id"])); err == nil {
		t.Fatal("the database must refuse a parent from another scope")
	}
}
