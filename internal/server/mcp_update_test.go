package server_test

import "testing"

// post_update and list_updates for modules: health, the progress rule, the feed, and who may see what.
func TestMCPModuleUpdates(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	for _, p := range [][2]string{{"ALUR", "public"}, {"SEC", "private"}} {
		ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": p[0], "name": p[0], "visibility": p[1]}, nil)
		ada.do("PATCH", "/api/v2/workspaces/acme/projects/"+p[0], map[string]any{"features": map[string]bool{"modules": true}}, nil)
	}
	_, mod := ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/modules", map[string]any{"name": "Phase one"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/SEC/modules", map[string]any{"name": "Hidden"}, nil)
	tok := func(p *person, scope string) *person {
		_, r := p.do("POST", "/api/v2/tokens", map[string]any{"name": scope, "workspace": "acme", "scope": scope}, nil)
		return bearer(e, r["token"].(string))
	}
	write, read, bobRead := tok(ada, "write"), tok(ada, "read"), tok(bob, "read")

	for _, title := range []string{"a", "b", "c", "d", "e"} {
		ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": title}, nil)
	}
	post := func(args map[string]any) map[string]any {
		if _, ok := args["project"]; !ok {
			args["project"], args["module"] = "ALUR", "Phase one"
		}
		return tool(t, write, "post_update", args)
	}
	state := func(key, name string) {
		if r := tool(t, write, "update_work_item", map[string]any{"work_item": key, "state": name}); r["isError"] == true {
			t.Fatalf("%s to %s = %v", key, name, r)
		}
	}

	// First update: the progress is shown, and nothing is done yet, so it is 0.
	first := post(map[string]any{"health": "on_track", "body": "Kicked off"})
	u := structured(first)
	if first["isError"] == true || u["health"] != "on_track" || u["body"] != "Kicked off" || u["progress"] != float64(0) || u["project"] != "ALUR" {
		t.Fatalf("first update = %v", first)
	}
	// Nothing moved: the progress is not shown again.
	if second := structured(post(map[string]any{"health": "at_risk"})); second["progress"] != nil {
		t.Fatalf("progress did not move: %v", second)
	}
	for i := 1; i <= 5; i++ {
		if code, _ := ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/modules/"+mod["id"].(string)+"/work-items/"+string(rune('0'+i)), nil, nil); code != 204 {
			t.Fatalf("ALUR-%d into the module = %d", i, code)
		}
	}
	state("ALUR-1", "Done") // 1 of 5 is 20%: more than 2 points
	if third := structured(post(map[string]any{"health": "on_track"})); third["progress"] != float64(20) {
		t.Fatalf("progress moved to 20: %v", third)
	}
	// A cancelled item does not count: 1 of 4 is 25%, five points up.
	state("ALUR-2", "Cancelled")
	if fourth := structured(post(map[string]any{"health": "off_track", "body": "Slipping"})); fourth["progress"] != float64(25) || fourth["health"] != "off_track" {
		t.Fatalf("progress after a cancel: %v", fourth)
	}
	l := structured(tool(t, read, "list_updates", map[string]any{"project": "ALUR", "module": "Phase one"}))["items"].([]any)
	if len(l) != 4 || l[0].(map[string]any)["body"] != "Slipping" || l[3].(map[string]any)["body"] != "Kicked off" {
		t.Fatalf("list = %v", l)
	}
	if feed := structured(tool(t, read, "list_updates", map[string]any{}))["items"].([]any); len(feed) != 4 {
		t.Fatalf("feed = %d", len(feed))
	}

	// What is refused.
	for name, c := range map[string]struct {
		args map[string]any
		code string
	}{
		"no health":      {map[string]any{"project": "ALUR", "module": "Phase one", "health": ""}, "validation_failed"},
		"bad health":     {map[string]any{"project": "ALUR", "module": "Phase one", "health": "fine"}, "validation_failed"},
		"unknown module": {map[string]any{"project": "ALUR", "module": "nope", "health": "on_track"}, "validation_failed"},
		"no module":      {map[string]any{"project": "ALUR", "health": "on_track"}, "validation_failed"},
		"initiative":     {map[string]any{"initiative": "x", "health": "on_track"}, "validation_failed"},
	} {
		if got := toolErrCode(tool(t, write, "post_update", c.args)); got != c.code {
			t.Errorf("%s = %q, want %q", name, got, c.code)
		}
	}
	if code := toolErrCode(tool(t, read, "list_updates", map[string]any{"tab": "popular"})); code != "validation_failed" {
		t.Errorf("popular is not supported yet: %q", code)
	}
	if code := toolErrCode(tool(t, read, "post_update", map[string]any{"project": "ALUR", "module": "Phase one", "health": "on_track"})); code != "insufficient_scope" {
		t.Errorf("a read token posts = %q", code)
	}

	// A private project's update stays out of the feed of a member who cannot see the project.
	if r := post(map[string]any{"project": "SEC", "module": "Hidden", "health": "on_track", "body": "secret news"}); r["isError"] == true {
		t.Fatalf("an owner posts in SEC: %v", r)
	}
	if feed := structured(tool(t, bobRead, "list_updates", map[string]any{}))["items"].([]any); len(feed) != 4 {
		t.Fatalf("Bob sees %d updates, want the 4 of the public project", len(feed))
	}
	if feed := structured(tool(t, read, "list_updates", map[string]any{}))["items"].([]any); len(feed) != 5 {
		t.Fatalf("the owner sees %d updates, want 5", len(feed))
	}
	if code := toolErrCode(tool(t, bobRead, "list_updates", map[string]any{"project": "SEC", "module": "Hidden"})); code != "not_found" {
		t.Errorf("Bob asks for the hidden module's updates = %q", code)
	}
}
