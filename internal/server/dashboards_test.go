package server_test

import "testing"

func TestDashboards(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": "one"}, nil)
	ada.do("POST", base+"/projects/S/work-items", map[string]any{"title": "hidden"}, nil)
	ada.do("POST", base+"/projects/S/work-items", map[string]any{"title": "hidden too"}, nil)

	if c, _ := gus.do("POST", base+"/dashboards", map[string]any{"name": "Shared by a guest"}, nil); c != 403 {
		t.Errorf("a guest shares a dashboard = %d, want 403", c)
	}
	if c, _ := gus.do("POST", base+"/dashboards", map[string]any{"name": "Mine", "visibility": "private"}, nil); c != 201 {
		t.Errorf("a guest keeps a private one = %d", c)
	}
	c, d := ada.do("POST", base+"/dashboards", map[string]any{"name": "Health"}, nil)
	if c != 201 || d["visibility"] != "shared" {
		t.Fatalf("create = %d %v", c, d)
	}
	id := d["id"].(string)
	if c, _ := bob.do("POST", base+"/dashboards", map[string]any{"name": "health"}, nil); c != 409 {
		t.Errorf("same name = %d, want 409", c)
	}
	for _, bad := range []map[string]any{{"name": ""}, {}, {"name": "x", "visibility": "world"}} {
		if c, _ := ada.do("POST", base+"/dashboards", bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}

	add := func(who *person, w map[string]any) (int, map[string]any) {
		return who.do("POST", base+"/dashboards/"+id+"/widgets", w, nil)
	}
	if c, _ := add(bob, map[string]any{"title": "x", "chart": "bar", "query": map[string]any{}}); c != 403 {
		t.Errorf("a member adds a widget to someone else's dashboard = %d, want 403", c)
	}
	for _, bad := range []map[string]any{
		{"title": "x", "chart": "pie", "query": map[string]any{}},
		{"title": "", "chart": "bar", "query": map[string]any{}},
		{"title": "x", "chart": "bar", "query": map[string]any{"measure": "speed"}},
		{"title": "x", "chart": "bar"},
	} {
		if c, _ := add(ada, bad); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	c, w1 := add(ada, map[string]any{"title": "By project", "chart": "bar", "query": map[string]any{"slice": "project"}})
	if c != 201 || w1["result"] == nil || w1["error"] != "" {
		t.Fatalf("add widget = %d %v", c, w1)
	}
	c, w2 := add(ada, map[string]any{"title": "Total", "chart": "number", "query": map[string]any{"projects": []string{"S"}}})
	if c != 201 {
		t.Fatalf("add second = %d %v", c, w2)
	}

	// Measured for whoever looks: the private project counts for ada and not for bob.
	_, got := ada.do("GET", base+"/dashboards/"+id, nil, nil)
	ws := got["widget_list"].([]any)
	if len(ws) != 2 || ws[0].(map[string]any)["title"] != "By project" || ws[1].(map[string]any)["result"].(map[string]any)["total"] != float64(2) {
		t.Errorf("ada sees %v", got)
	}
	_, got = bob.do("GET", base+"/dashboards/"+id, nil, nil)
	ws = got["widget_list"].([]any)
	first := ws[0].(map[string]any)["result"].(map[string]any)
	second := ws[1].(map[string]any)
	if first["total"] != float64(1) || second["result"] != nil || second["error"] == "" {
		t.Errorf("bob sees %v", got)
	}

	// Change and order.
	wid := w1["id"].(string)
	c, up := ada.do("PATCH", base+"/dashboards/"+id+"/widgets/"+wid, map[string]any{"title": "Work by project", "position": 5}, nil)
	if c != 200 || up["title"] != "Work by project" || up["chart"] != "bar" || up["position"] != float64(5) || up["query"].(map[string]any)["slice"] != "project" {
		t.Errorf("patch widget = %d %v", c, up)
	}
	_, got = ada.do("GET", base+"/dashboards/"+id, nil, nil)
	if got["widget_list"].([]any)[0].(map[string]any)["title"] != "Total" {
		t.Errorf("order after moving: %v", got["widget_list"])
	}
	if c, _ := ada.do("PATCH", base+"/dashboards/"+id+"/widgets/00000000-0000-0000-0000-000000000001", map[string]any{"title": "x"}, nil); c != 404 {
		t.Errorf("a widget that is not there = %d, want 404", c)
	}

	// The limit.
	for i := 0; i < 18; i++ {
		if c, _ := add(ada, map[string]any{"title": "w", "chart": "number", "query": map[string]any{}}); c != 201 {
			t.Fatalf("widget %d = %d", i, c)
		}
	}
	if c, _ := add(ada, map[string]any{"title": "one too many", "chart": "number", "query": map[string]any{}}); c != 422 {
		t.Errorf("21st widget = %d, want 422", c)
	}

	// Private dashboards stay private; a shared one can be changed by its owner or an admin.
	c, pd := bob.do("POST", base+"/dashboards", map[string]any{"name": "Bob's", "visibility": "private"}, nil)
	if c != 201 {
		t.Fatalf("private = %d", c)
	}
	if c, _ := ada.do("GET", base+"/dashboards/"+pd["id"].(string), nil, nil); c != 404 {
		t.Errorf("someone else's private dashboard = %d, want 404", c)
	}
	_, l := ada.do("GET", base+"/dashboards", nil, nil)
	if len(l["items"].([]any)) != 1 || l["items"].([]any)[0].(map[string]any)["widgets"] != float64(20) {
		t.Errorf("ada's list: %v", l)
	}
	_, bs := bob.do("POST", base+"/dashboards", map[string]any{"name": "Bob shared"}, nil)
	if c, _ := ada.do("PATCH", base+"/dashboards/"+bs["id"].(string), map[string]any{"name": "Renamed by an owner"}, nil); c != 200 {
		t.Errorf("a workspace owner renames a shared dashboard = %d, want 200", c)
	}
	if c, _ := ada.do("PATCH", base+"/dashboards/"+pd["id"].(string), map[string]any{"name": "x"}, nil); c != 404 {
		t.Errorf("an owner reaches a private dashboard = %d, want 404", c)
	}
	if c, _ := bob.do("PATCH", base+"/dashboards/"+id, map[string]any{"name": "Taken over"}, nil); c != 403 {
		t.Errorf("a member renames someone else's = %d, want 403", c)
	}
	if c, r := ada.do("PATCH", base+"/dashboards/"+id, map[string]any{"name": "Health v2"}, nil); c != 200 || r["name"] != "Health v2" || r["widgets"] != float64(20) {
		t.Errorf("rename = %d %v", c, r)
	}
	if c, _ := bob.do("DELETE", base+"/dashboards/"+id, nil, nil); c != 403 {
		t.Errorf("a member deletes someone else's = %d, want 403", c)
	}
	if c, _ := ada.do("DELETE", base+"/dashboards/"+id+"/widgets/"+wid, nil, nil); c != 204 {
		t.Errorf("delete widget = %d", c)
	}
	if c, _ := ada.do("DELETE", base+"/dashboards/"+id, nil, nil); c != 204 {
		t.Errorf("delete = %d", c)
	}
	if c, _ := ada.do("GET", base+"/dashboards/"+id, nil, nil); c != 404 {
		t.Errorf("get after delete = %d", c)
	}
}
