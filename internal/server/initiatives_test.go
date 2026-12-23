package server_test

import "testing"

func TestInitiatives(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	for _, t := range []string{"one", "two", "three", "four"} {
		ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": t}, nil)
	}
	ada.do("POST", base+"/projects/S/work-items", map[string]any{"title": "hidden"}, nil)
	sql(`UPDATE work_items SET state_id = (SELECT id FROM states WHERE project_id = work_items.project_id AND state_group = 'completed' LIMIT 1) WHERE title IN ('one', 'hidden')`)
	sql(`UPDATE work_items SET state_id = (SELECT id FROM states WHERE project_id = work_items.project_id AND state_group = 'cancelled' LIMIT 1) WHERE title = 'four'`)
	_, ps := ada.do("GET", base+"/projects", nil, nil)
	ids := map[string]string{}
	for _, p := range ps["items"].([]any) {
		m := p.(map[string]any)
		ids[m["identifier"].(string)] = m["id"].(string)
	}

	// Starting one: a guest cannot, a name is unique, a bad value is explained.
	if c, _ := gus.do("POST", base+"/initiatives", map[string]any{"name": "Nope"}, nil); c != 403 {
		t.Errorf("a guest starts an initiative = %d, want 403", c)
	}
	c, in := ada.do("POST", base+"/initiatives", map[string]any{"name": "Launch", "status": "active", "target_date": "2027-03-01", "lead_id": bob.id()}, nil)
	if c != 201 || in["status"] != "active" || in["target_date"] != "2027-03-01" || in["lead_id"] != bob.id() {
		t.Fatalf("create = %d %v", c, in)
	}
	id := in["id"].(string)
	if c, _ := bob.do("POST", base+"/initiatives", map[string]any{"name": "launch"}, nil); c != 409 {
		t.Errorf("a second Launch = %d, want 409", c)
	}
	for _, bad := range []map[string]any{{"name": " "}, {"name": "X", "status": "done"}, {"name": "X", "target_date": "soon"}, {"name": "X", "lead_id": "nobody"}} {
		if c, _ := ada.do("POST", base+"/initiatives", bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	if c, _ := ada.do("POST", base+"/initiatives", map[string]any{"name": "X", "lead_id": "00000000-0000-0000-0000-000000000001"}, nil); c != 422 {
		t.Errorf("a lead from outside the workspace = %d, want 422", c)
	}

	// Projects: linking twice is fine, an unknown project is 404, progress ignores cancelled work.
	link := func(who *person, project string) int {
		c, _ := who.do("PUT", base+"/initiatives/"+id+"/projects/"+project, nil, nil)
		return c
	}
	if c := link(ada, ids["A"]); c != 204 {
		t.Fatalf("link = %d", c)
	}
	if c := link(ada, ids["A"]); c != 204 {
		t.Errorf("link twice = %d", c)
	}
	if c := link(ada, "00000000-0000-0000-0000-000000000001"); c != 404 {
		t.Errorf("link a project that is not there = %d, want 404", c)
	}
	if c := link(bob, ids["S"]); c != 404 {
		t.Errorf("a member links a private project that is not theirs = %d, want 404", c)
	}
	if c := link(gus, ids["A"]); c != 403 {
		t.Errorf("a guest links = %d, want 403", c)
	}
	if c := link(ada, ids["S"]); c != 204 {
		t.Fatalf("link the private project = %d", c)
	}
	_, got := ada.do("GET", base+"/initiatives/"+id, nil, nil)
	pr := got["progress"].(map[string]any)
	if pr["items"] != float64(4) || pr["completed"] != float64(2) || len(got["projects"].([]any)) != 2 {
		t.Errorf("ada sees %v", got)
	}
	// Bob cannot see the private project, so it is neither listed nor counted for him.
	_, got = bob.do("GET", base+"/initiatives/"+id, nil, nil)
	pr = got["progress"].(map[string]any)
	if pr["items"] != float64(3) || pr["completed"] != float64(1) || len(got["projects"].([]any)) != 1 {
		t.Errorf("bob sees %v", got)
	}
	if c := func() int {
		c, _ := ada.do("DELETE", base+"/initiatives/"+id+"/projects/"+ids["S"], nil, nil)
		return c
	}(); c != 204 {
		t.Errorf("unlink = %d", c)
	}
	_, got = ada.do("GET", base+"/initiatives/"+id, nil, nil)
	if len(got["projects"].([]any)) != 1 {
		t.Errorf("after unlink %v", got["projects"])
	}

	// Change: status moves, a date and a lead can be cleared, a guest cannot.
	c, got = bob.do("PATCH", base+"/initiatives/"+id, map[string]any{"status": "completed", "target_date": "", "lead_id": "", "description": "done"}, nil)
	if c != 200 || got["status"] != "completed" || got["target_date"] != nil || got["lead_id"] != nil || got["description"] != "done" || got["name"] != "Launch" {
		t.Errorf("patch = %d %v", c, got)
	}
	if c, _ := gus.do("PATCH", base+"/initiatives/"+id, map[string]any{"status": "active"}, nil); c != 403 {
		t.Errorf("a guest changes = %d, want 403", c)
	}

	// Updates.
	post := func(who *person, h, b string) int {
		c, _ := who.do("POST", base+"/initiatives/"+id+"/updates", map[string]any{"health": h, "body": b}, nil)
		return c
	}
	if post(bob, "on_track", "first") != 201 || post(ada, "at_risk", "second") != 201 {
		t.Fatal("post updates")
	}
	if post(ada, "fine", "x") != 422 || post(ada, "on_track", " ") != 422 || post(gus, "on_track", "x") != 403 {
		t.Error("a bad update is refused")
	}
	_, ups := gus.do("GET", base+"/initiatives/"+id+"/updates", nil, nil)
	l := ups["items"].([]any)
	if len(l) != 2 || l[0].(map[string]any)["body"] != "second" {
		t.Errorf("updates %v", l)
	}

	// Listing, and who may delete.
	_, all := gus.do("GET", base+"/initiatives", nil, nil)
	if len(all["items"].([]any)) != 1 {
		t.Errorf("a guest reads the list: %v", all)
	}
	if c, _ := bob.do("DELETE", base+"/initiatives/"+id, nil, nil); c != 403 {
		t.Errorf("a member deletes what they did not start = %d, want 403", c)
	}
	if c, _ := ada.do("DELETE", base+"/initiatives/"+id, nil, nil); c != 204 {
		t.Errorf("delete = %d", c)
	}
	if c, _ := ada.do("GET", base+"/initiatives/"+id, nil, nil); c != 404 {
		t.Errorf("get after delete = %d, want 404", c)
	}
	if c, _ := ada.do("GET", base+"/projects/A/work-items", nil, nil); c != 200 {
		t.Errorf("the projects stay = %d", c)
	}
}
