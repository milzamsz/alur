package server_test

import (
	"context"
	"testing"
)

func seed(t *testing.T) (*env, *person, string) {
	t.Helper()
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	return e, ada, "/api/v2/workspaces/acme/projects/ALUR"
}

func TestLabels(t *testing.T) {
	e, ada, p := seed(t)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "IDEA", "name": "Idea"}, nil)
	ada.do("POST", p+"/work-items", map[string]any{"title": "One"}, nil)

	code, l := ada.do("POST", p+"/labels", map[string]any{"name": "Bug", "color": "#f00"}, nil)
	if code != 201 {
		t.Fatalf("create label = %d %v", code, l)
	}
	if code, _ := ada.do("POST", p+"/labels", map[string]any{"name": "bug"}, nil); code != 409 {
		t.Fatalf("names are unique ignoring case, got %d", code)
	}
	_, other := ada.do("POST", "/api/v2/workspaces/acme/projects/IDEA/labels", map[string]any{"name": "Other"}, nil)

	id := l["id"].(string)
	if code, got := ada.do("PUT", p+"/work-items/1/labels", map[string]any{"label_ids": []string{id}}, nil); code != 200 || len(got["label_ids"].([]any)) != 1 {
		t.Fatalf("set labels = %d %v", code, got)
	}
	if code, _ := ada.do("PUT", p+"/work-items/1/labels", map[string]any{"label_ids": []string{other["id"].(string)}}, nil); code != 422 {
		t.Fatalf("a label of another project = %d", code)
	}
	// The list carries each item's labels, so a board can show them on its cards.
	if _, list := ada.do("GET", p+"/work-items", nil, nil); len(list["items"].([]any)) != 1 || len(list["items"].([]any)[0].(map[string]any)["label_ids"].([]any)) != 1 {
		t.Fatalf("list does not carry the labels of an item: %v", list)
	}
	// The database refuses it too, whatever the service does.
	if _, err := e.pool.Exec(context.Background(),
		`INSERT INTO work_item_labels (workspace_id, project_id, work_item_id, label_id)
		 SELECT w.workspace_id, w.project_id, w.id, $1 FROM work_items w LIMIT 1`, other["id"].(string)); err == nil {
		t.Fatal("the database must refuse a label from another project")
	}
	// Deleting a label never deletes work items.
	if code, _ := ada.do("DELETE", p+"/labels/"+id, nil, nil); code != 204 {
		t.Fatalf("delete label = %d", code)
	}
	if code, _ := ada.do("GET", p+"/work-items/1", nil, nil); code != 200 {
		t.Fatalf("the item must survive = %d", code)
	}
	if _, got := ada.do("GET", p+"/work-items/1/labels", nil, nil); len(got["label_ids"].([]any)) != 0 {
		t.Fatalf("labels after delete = %v", got)
	}
}

func TestCommentsAndRoles(t *testing.T) {
	_, login, sql := setup(t)
	ada, gus, bob := login("ada@example.com"), login("gus@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur", "visibility": "private"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	p := "/api/v2/workspaces/acme/projects/ALUR"
	ada.do("POST", p+"/work-items", map[string]any{"title": "One"}, nil)
	ada.do("PUT", p+"/members/"+gus.id(), map[string]any{"role": "commenter"}, nil)

	code, c := gus.do("POST", p+"/work-items/1/comments", map[string]any{"body": "Looks good"}, nil)
	if code != 201 {
		t.Fatalf("a commenter may comment: %d %v", code, c)
	}
	cid := c["id"].(string)
	if code, _ := gus.do("PATCH", p+"/work-items/1", map[string]any{"title": "x"}, nil); code != 403 {
		t.Fatalf("a commenter must not edit the item: %d", code)
	}
	if code, _ := ada.do("PATCH", p+"/work-items/1/comments/"+cid, map[string]any{"body": "rewritten"}, nil); code != 403 {
		t.Fatalf("only the author edits a comment: %d", code)
	}
	if code, got := gus.do("PATCH", p+"/work-items/1/comments/"+cid, map[string]any{"body": "Looks great"}, nil); code != 200 || got["edited_at"] == nil {
		t.Fatalf("author edit = %d %v", code, got)
	}
	if code, _ := bob.do("GET", p+"/work-items/1/comments", nil, nil); code != 404 {
		t.Fatalf("a member without access sees nothing: %d", code)
	}
	if code, _ := gus.do("POST", p+"/work-items/1/comments", map[string]any{"body": "  "}, nil); code != 422 {
		t.Fatalf("empty body = %d", code)
	}
	// A project admin may delete someone else's comment.
	if code, _ := ada.do("DELETE", p+"/work-items/1/comments/"+cid, nil, nil); code != 204 {
		t.Fatalf("admin delete = %d", code)
	}
	if _, l := ada.do("GET", p+"/work-items/1/comments", nil, nil); len(l["items"].([]any)) != 0 {
		t.Fatalf("comments = %v", l)
	}
}

func TestRelations(t *testing.T) {
	_, ada, p := seed(t)
	ada.do("POST", p+"/work-items", map[string]any{"title": "A"}, nil)
	ada.do("POST", p+"/work-items", map[string]any{"title": "B"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "IDEA", "name": "Idea"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/IDEA/work-items", map[string]any{"title": "C"}, nil)

	if code, _ := ada.do("POST", p+"/work-items/1/relations", map[string]any{"target": "ALUR-2", "type": "blocked_by"}, nil); code != 204 {
		t.Fatalf("blocked_by = %d", code)
	}
	// ALUR-2 blocks ALUR-1, seen from both sides.
	_, l1 := ada.do("GET", p+"/work-items/1/relations", nil, nil)
	_, l2 := ada.do("GET", p+"/work-items/2/relations", nil, nil)
	r1, r2 := l1["items"].([]any)[0].(map[string]any), l2["items"].([]any)[0].(map[string]any)
	if r1["type"] != "blocked_by" || r1["identifier"] != "ALUR-2" || r2["type"] != "blocks" || r2["identifier"] != "ALUR-1" {
		t.Fatalf("directions: %v / %v", r1, r2)
	}
	// One relation per pair, in either direction.
	for _, c := range []struct{ from, target, typ string }{{"1", "ALUR-2", "relates_to"}, {"2", "ALUR-1", "blocks"}} {
		if code, _ := ada.do("POST", p+"/work-items/"+c.from+"/relations", map[string]any{"target": c.target, "type": c.typ}, nil); code != 409 {
			t.Fatalf("duplicate pair %v = %d", c, code)
		}
	}
	if code, _ := ada.do("POST", p+"/work-items/1/relations", map[string]any{"target": "ALUR-1", "type": "relates_to"}, nil); code != 422 {
		t.Fatalf("self relation = %d", code)
	}
	if code, _ := ada.do("POST", p+"/work-items/1/relations", map[string]any{"target": "ALUR-99", "type": "relates_to"}, nil); code != 422 {
		t.Fatalf("missing target = %d", code)
	}
	if code, _ := ada.do("POST", p+"/work-items/1/relations", map[string]any{"target": "ALUR-2", "type": "friends"}, nil); code != 422 {
		t.Fatalf("bad type = %d", code)
	}
	// Across projects is fine.
	if code, _ := ada.do("POST", p+"/work-items/1/relations", map[string]any{"target": "IDEA-1", "type": "relates_to"}, nil); code != 204 {
		t.Fatalf("cross-project = %d", code)
	}
	// Removing works from either end.
	if code, _ := ada.do("DELETE", p+"/work-items/2/relations?target=ALUR-1", nil, nil); code != 204 {
		t.Fatalf("remove = %d", code)
	}
	if code, _ := ada.do("DELETE", p+"/work-items/2/relations?target=ALUR-1", nil, nil); code != 404 {
		t.Fatalf("remove twice = %d", code)
	}
}

func TestRelationsHideProjectsTheActorCannotSee(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "PUB", "name": "Pub"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Sec", "visibility": "private"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects/PUB/work-items", map[string]any{"title": "public item"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/SEC/work-items", map[string]any{"title": "secret item"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/PUB/work-items/1/relations", map[string]any{"target": "SEC-1", "type": "relates_to"}, nil)

	// Bob cannot even name the secret item as a target ...
	ada.do("POST", "/api/v2/workspaces/acme/projects/PUB/work-items", map[string]any{"title": "second"}, nil)
	if code, _ := bob.do("POST", "/api/v2/workspaces/acme/projects/PUB/work-items/2/relations", map[string]any{"target": "SEC-1", "type": "relates_to"}, nil); code != 422 {
		t.Fatalf("a hidden target must look absent: %d", code)
	}
	// ... and the existing link does not leak its title.
	_, l := bob.do("GET", "/api/v2/workspaces/acme/projects/PUB/work-items/1/relations", nil, nil)
	if n := len(l["items"].([]any)); n != 0 {
		t.Fatalf("hidden relation leaked: %v", l)
	}
	_, l = ada.do("GET", "/api/v2/workspaces/acme/projects/PUB/work-items/1/relations", nil, nil)
	if n := len(l["items"].([]any)); n != 1 {
		t.Fatalf("owner must see it: %v", l)
	}
}
