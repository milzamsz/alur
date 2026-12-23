package server_test

import "testing"

func TestReleases(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme/projects/A/releases"
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "B", "name": "Beta"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/A/work-items", map[string]any{"title": "one"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/A/work-items", map[string]any{"title": "two"}, nil)
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'viewer' FROM projects WHERE identifier = 'A'`, gus.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects/B/work-items", map[string]any{"title": "elsewhere"}, nil)
	sql(`UPDATE work_items SET state_id = (SELECT id FROM states WHERE project_id = work_items.project_id AND state_group = 'completed' LIMIT 1) WHERE title = 'one'`)

	if c, _ := gus.do("POST", base, map[string]any{"name": "1.0"}, nil); c != 403 {
		t.Errorf("a guest plans a release = %d, want 403", c)
	}
	c, rel := ada.do("POST", base, map[string]any{"name": "1.0", "release_date": "2027-02-01", "notes": "first"}, nil)
	if c != 201 || rel["status"] != "planned" || rel["release_date"] != "2027-02-01" || rel["released_at"] != nil {
		t.Fatalf("create = %d %v", c, rel)
	}
	id := rel["id"].(string)
	if c, _ := bob.do("POST", base, map[string]any{"name": "1.0"}, nil); c != 409 {
		t.Errorf("same name = %d, want 409", c)
	}
	// The same name in another project is fine.
	if c, _ := ada.do("POST", "/api/v2/workspaces/acme/projects/B/releases", map[string]any{"name": "1.0"}, nil); c != 201 {
		t.Errorf("same name elsewhere = %d, want 201", c)
	}
	for _, bad := range []map[string]any{{"name": ""}, {"name": "x", "release_date": "tomorrow"}, {"name": "x", "status": "shipped"}, {}} {
		if c, _ := ada.do("POST", base, bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}

	put := func(who *person, seq string) int {
		c, _ := who.do("PUT", base+"/"+id+"/items/"+seq, nil, nil)
		return c
	}
	if put(ada, "1") != 204 || put(ada, "1") != 204 || put(bob, "2") != 204 {
		t.Fatal("put items")
	}
	if c := put(ada, "9"); c != 404 {
		t.Errorf("an item that is not there = %d, want 404", c)
	}
	if c := put(gus, "2"); c != 403 {
		t.Errorf("a guest puts an item = %d, want 403", c)
	}
	// Another project's release is not reachable through this project.
	_, other := ada.do("GET", "/api/v2/workspaces/acme/projects/B/releases", nil, nil)
	otherID := other["items"].([]any)[0].(map[string]any)["id"].(string)
	if c, _ := ada.do("GET", base+"/"+otherID, nil, nil); c != 404 {
		t.Errorf("a release of another project = %d, want 404", c)
	}
	_, d := gus.do("GET", base+"/"+id, nil, nil)
	items := d["work_items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["key"] != "A-1" || d["items"] != float64(2) || d["completed"] != float64(1) {
		t.Errorf("detail %v", d)
	}
	if c, _ := ada.do("DELETE", base+"/"+id+"/items/2", nil, nil); c != 204 {
		t.Errorf("take out = %d", c)
	}
	_, d = ada.do("GET", base+"/"+id, nil, nil)
	if d["items"] != float64(1) {
		t.Errorf("after take out %v", d)
	}

	// A work item that was deleted is not in the release any more, and cannot be put in one.
	sql(`UPDATE work_items SET deleted_at = now(), archived_at = now() WHERE title IN ('one', 'two')`)
	if _, d = ada.do("GET", base+"/"+id, nil, nil); d["items"] != float64(0) || d["completed"] != float64(0) {
		t.Errorf("a deleted item is still counted: %v", d)
	}
	if c := put(ada, "2"); c != 404 {
		t.Errorf("a deleted item put in a release = %d, want 404", c)
	}
	sql(`UPDATE work_items SET deleted_at = NULL, archived_at = NULL WHERE title IN ('one', 'two')`)

	// Releasing stamps the moment; planning again clears it; the date can be cleared.
	c, d = bob.do("PATCH", base+"/"+id, map[string]any{"status": "released"}, nil)
	if c != 200 || d["status"] != "released" || d["released_at"] == nil || d["name"] != "1.0" {
		t.Fatalf("release = %d %v", c, d)
	}
	stamp := d["released_at"]
	if _, d = bob.do("PATCH", base+"/"+id, map[string]any{"status": "released"}, nil); d["released_at"] != stamp {
		t.Errorf("releasing a release that is out moved the moment: %v", d)
	}
	_, d = bob.do("PATCH", base+"/"+id, map[string]any{"notes": "changed", "release_date": ""}, nil)
	if d["released_at"] != stamp || d["notes"] != "changed" || d["release_date"] != nil || d["status"] != "released" {
		t.Errorf("a change that leaves the status alone moved it: %v", d)
	}
	_, d = bob.do("PATCH", base+"/"+id, map[string]any{"status": "planned"}, nil)
	if d["released_at"] != nil || d["status"] != "planned" {
		t.Errorf("planned again %v", d)
	}
	if c, _ := gus.do("PATCH", base+"/"+id, map[string]any{"name": "x"}, nil); c != 403 {
		t.Errorf("a guest changes = %d, want 403", c)
	}

	// Listing: counts, and the project's own releases only.
	_, l := gus.do("GET", base, nil, nil)
	li := l["items"].([]any)
	if len(li) != 1 || li[0].(map[string]any)["items"] != float64(1) || li[0].(map[string]any)["completed"] != float64(1) {
		t.Errorf("list %v", li)
	}
	if c, _ := ada.do("DELETE", base+"/"+id, nil, nil); c != 204 {
		t.Errorf("delete = %d", c)
	}
	if c, _ := ada.do("GET", base+"/"+id, nil, nil); c != 404 {
		t.Errorf("get after delete = %d", c)
	}
	var left int
	for _, w := range []string{"one", "two"} {
		_, got := ada.do("GET", "/api/v2/workspaces/acme/projects/A/work-items?q="+w, nil, nil)
		left += len(got["items"].([]any))
	}
	if left != 2 {
		t.Errorf("work items left after delete = %d, want 2", left)
	}
}
