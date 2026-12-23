package server_test

import "testing"

func TestTeamspaces(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	outsider := login("zed@example.com")
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	_, ps := ada.do("GET", base+"/projects", nil, nil)
	ids := map[string]string{}
	for _, p := range ps["items"].([]any) {
		m := p.(map[string]any)
		ids[m["identifier"].(string)] = m["id"].(string)
	}
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'viewer' FROM projects WHERE identifier = 'A'`, gus.id())

	if c, _ := gus.do("POST", base+"/teamspaces", map[string]any{"name": "Nope"}, nil); c != 403 {
		t.Errorf("a guest makes a teamspace = %d, want 403", c)
	}
	c, ts := bob.do("POST", base+"/teamspaces", map[string]any{"name": "Platform", "description": "the core"}, nil)
	if c != 201 || ts["description"] != "the core" || len(ts["members"].([]any)) != 1 || ts["members"].([]any)[0].(map[string]any)["user_id"] != bob.id() {
		t.Fatalf("create = %d %v", c, ts)
	}
	id := ts["id"].(string)
	if c, _ := ada.do("POST", base+"/teamspaces", map[string]any{"name": "PLATFORM"}, nil); c != 409 {
		t.Errorf("same name = %d, want 409", c)
	}
	for _, bad := range []map[string]any{{"name": " "}, {}, {"name": "x", "description": string(make([]byte, 2001))}} {
		if c, _ := ada.do("POST", base+"/teamspaces", bad, nil); c != 422 {
			t.Errorf("%.30v = %d, want 422", bad, c)
		}
	}

	do := func(who *person, method, path string) int {
		c, _ := who.do(method, base+"/teamspaces/"+id+path, nil, nil)
		return c
	}
	if do(ada, "PUT", "/members/"+ada.id()) != 204 || do(ada, "PUT", "/members/"+ada.id()) != 204 {
		t.Fatal("add a member twice")
	}
	if c := do(ada, "PUT", "/members/"+outsider.id()); c != 404 {
		t.Errorf("add someone from outside the workspace = %d, want 404", c)
	}
	if c := do(gus, "PUT", "/members/"+gus.id()); c != 403 {
		t.Errorf("a guest adds a member = %d, want 403", c)
	}
	if do(ada, "PUT", "/projects/"+ids["A"]) != 204 {
		t.Fatal("add a project")
	}
	if c := do(bob, "PUT", "/projects/"+ids["S"]); c != 404 {
		t.Errorf("add a private project that is not theirs = %d, want 404", c)
	}
	if do(ada, "PUT", "/projects/"+ids["S"]) != 204 {
		t.Fatal("add the private project")
	}
	if c := do(ada, "PUT", "/projects/00000000-0000-0000-0000-000000000001"); c != 404 {
		t.Errorf("a project that is not there = %d, want 404", c)
	}

	_, got := ada.do("GET", base+"/teamspaces/"+id, nil, nil)
	if len(got["members"].([]any)) != 2 || len(got["projects"].([]any)) != 2 {
		t.Errorf("ada sees %v", got)
	}
	_, got = bob.do("GET", base+"/teamspaces/"+id, nil, nil)
	if len(got["projects"].([]any)) != 1 || got["projects"].([]any)[0].(map[string]any)["identifier"] != "A" {
		t.Errorf("bob sees the private project: %v", got["projects"])
	}
	_, got = gus.do("GET", base+"/teamspaces/"+id, nil, nil)
	if len(got["members"].([]any)) != 0 || len(got["projects"].([]any)) != 1 {
		t.Errorf("a guest sees the people: %v", got)
	}
	if do(ada, "DELETE", "/members/"+ada.id()) != 204 || do(ada, "DELETE", "/projects/"+ids["S"]) != 204 {
		t.Fatal("take out")
	}
	_, got = ada.do("GET", base+"/teamspaces/"+id, nil, nil)
	if len(got["members"].([]any)) != 1 || len(got["projects"].([]any)) != 1 {
		t.Errorf("after take out %v", got)
	}

	c, got = ada.do("PATCH", base+"/teamspaces/"+id, map[string]any{"name": "Core"}, nil)
	if c != 200 || got["name"] != "Core" || got["description"] != "the core" {
		t.Errorf("patch = %d %v", c, got)
	}
	if c, _ := gus.do("PATCH", base+"/teamspaces/"+id, map[string]any{"name": "x"}, nil); c != 403 {
		t.Error("a guest changes a teamspace")
	}
	_, all := gus.do("GET", base+"/teamspaces", nil, nil)
	if len(all["items"].([]any)) != 1 {
		t.Errorf("list %v", all)
	}
	other := func() string {
		_, o := ada.do("POST", base+"/teamspaces", map[string]any{"name": "Other"}, nil)
		return o["id"].(string)
	}()
	if c, _ := bob.do("DELETE", base+"/teamspaces/"+other, nil, nil); c != 403 {
		t.Errorf("a member deletes what they did not make = %d, want 403", c)
	}
	if do(bob, "DELETE", "") != 204 {
		t.Error("the maker deletes")
	}
	if do(ada, "GET", "") != 404 {
		t.Error("get after delete")
	}
	var n int
	if err := func() error {
		_, p := ada.do("GET", base+"/projects", nil, nil)
		n = len(p["items"].([]any))
		return nil
	}(); err != nil || n != 2 {
		t.Errorf("the projects stay: %d", n)
	}
}
