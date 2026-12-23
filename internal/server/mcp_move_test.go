package server_test

import "testing"

func getItem(t *testing.T, p *person, project string, seq int) map[string]any {
	t.Helper()
	code, r := p.do("GET", "/api/v2/workspaces/acme/projects/"+project+"/work-items/"+itoaT(seq), nil, nil)
	if code != 200 {
		t.Fatalf("GET %s-%d = %d %v", project, seq, code, r)
	}
	return r
}

func itoaT(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoaT(n/10) + string(rune('0'+n%10))
}

// move_work_item: numbers, old identifiers, state, labels, cycle, hierarchy, people and rights.
func TestMCPMoveWorkItem(t *testing.T) {
	e, login, sql := setup(t)
	ada, gus, ned := login("ada@example.com"), login("gus@example.com"), login("ned@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for _, p := range [][2]string{{"ALUR", "Alur"}, {"WEB", "Web"}} {
		ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": p[0], "name": p[1], "visibility": "private"}, nil)
	}
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, ned.id())
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+gus.id(), map[string]any{"role": "editor"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/WEB/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+ned.id(), map[string]any{"role": "editor"}, nil) // Ned sees only ALUR
	tok := func(p *person) *person {
		_, r := p.do("POST", "/api/v2/tokens", map[string]any{"name": "t", "workspace": "acme", "scope": "write"}, nil)
		return bearer(e, r["token"].(string))
	}
	adaTok, gusTok := tok(ada), tok(gus)

	mk := func(project, title string, extra map[string]any) map[string]any {
		body := map[string]any{"title": title}
		for k, v := range extra {
			body[k] = v
		}
		code, r := ada.do("POST", "/api/v2/workspaces/acme/projects/"+project+"/work-items", body, nil)
		if code != 201 {
			t.Fatalf("create %s = %d %v", title, code, r)
		}
		return r
	}
	label := func(project, name string) string {
		_, r := ada.do("POST", "/api/v2/workspaces/acme/projects/"+project+"/labels", map[string]any{"name": name, "color": "#ef4444"}, nil)
		return r["id"].(string)
	}
	bugA, onlyA, bugW := label("ALUR", "Bug"), label("ALUR", "Only here"), label("WEB", "bug")

	root := mk("ALUR", "root", map[string]any{"assignees": []string{ada.id(), ned.id()}})
	child := mk("ALUR", "child", map[string]any{"parent": 1})
	grand := mk("ALUR", "grandchild", map[string]any{"parent": 2})
	mk("ALUR", "other", nil)
	_ = grand
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/work-items/1/labels", map[string]any{"label_ids": []string{bugA, onlyA}}, nil)
	_, cyc := ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/cycles", map[string]any{"name": "C1", "start_date": "2026-12-01", "end_date": "2026-12-14"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/work-items/1/cycle", map[string]any{"cycle_id": cyc["id"]}, nil)
	_, sts := ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/states", nil, nil)
	var started string
	for _, s := range sts["items"].([]any) {
		if s.(map[string]any)["state_group"] == "started" {
			started = s.(map[string]any)["id"].(string)
		}
	}
	if started == "" {
		t.Fatalf("no started state in %v", sts)
	}
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR/work-items/1", map[string]any{"state_id": started}, nil)

	// Rights: Gus edits ALUR but only views WEB, so the move is refused and nothing changes.
	if code := toolErrCode(tool(t, gusTok, "move_work_item", map[string]any{"work_item": "ALUR-1", "project": "WEB"})); code != "forbidden" {
		t.Fatalf("a viewer of the target = %q", code)
	}
	if got := getItem(t, ada, "ALUR", 1); got["identifier"] != "ALUR-1" {
		t.Fatalf("a refused move changed the item: %v", got)
	}
	if code := toolErrCode(tool(t, adaTok, "move_work_item", map[string]any{"work_item": "ALUR-1", "project": "ALUR"})); code != "validation_failed" {
		t.Fatalf("same project = %q", code)
	}
	if code := toolErrCode(tool(t, adaTok, "move_work_item", map[string]any{"work_item": "ALUR-99", "project": "WEB"})); code != "not_found" {
		t.Fatalf("no such item = %q", code)
	}

	// Without sub-items: the root goes alone.
	r := structured(tool(t, adaTok, "move_work_item", map[string]any{"work_item": "ALUR-1", "project": "WEB"}))
	item := r["work_item"].(map[string]any)
	if item["identifier"] != "WEB-1" || len(r["moved"].([]any)) != 1 || r["moved"].([]any)[0].(map[string]any)["from"] != "ALUR-1" {
		t.Fatalf("moved = %v", r)
	}
	if item["id"] != root["id"] || item["cycle_id"] != nil {
		t.Fatalf("same item, no cycle: %v", item)
	}
	if got := getItem(t, ada, "WEB", 1); got["id"] != root["id"] {
		t.Fatalf("WEB-1 = %v", got)
	}
	// The old identifier still finds it, through the old project and through the key route.
	if old := getItem(t, ada, "ALUR", 1); old["identifier"] != "WEB-1" || old["id"] != root["id"] {
		t.Fatalf("ALUR-1 after the move = %v", old)
	}
	if code, k := ada.do("GET", "/api/v2/workspaces/acme/work-items/ALUR-1", nil, nil); code != 200 || k["identifier"] != "WEB-1" {
		t.Fatalf("by key = %d %v", code, k)
	}
	// State: started stays started. Labels: only the one the target has, by name. People: Ned cannot see WEB.
	_, lbls := ada.do("GET", "/api/v2/workspaces/acme/projects/WEB/work-items/1/labels", nil, nil)
	if ids := lbls["label_ids"].([]any); len(ids) != 1 || ids[0] != bugW {
		t.Fatalf("labels after the move = %v (want only %s)", lbls, bugW)
	}
	if as := item["assignee_ids"].([]any); len(as) != 1 || as[0] != ada.id() {
		t.Fatalf("assignees = %v (Ned cannot see WEB)", as)
	}
	_, wsts := ada.do("GET", "/api/v2/workspaces/acme/projects/WEB/states", nil, nil)
	for _, st := range wsts["items"].([]any) {
		m := st.(map[string]any)
		if m["state_group"] == "started" && item["state_id"] != m["id"] {
			t.Fatalf("the state must map to the started state of WEB: %v vs %v", item["state_id"], m["id"])
		}
	}
	// The child stayed behind, without a parent.
	if c := getItem(t, ada, "ALUR", 2); c["identifier"] != "ALUR-2" || c["parent_id"] != nil || c["id"] != child["id"] {
		t.Fatalf("the child = %v", c)
	}

	// With sub-items: the child and the grandchild go too, keeping their hierarchy and getting new numbers.
	r = structured(tool(t, adaTok, "move_work_item", map[string]any{"work_item": "ALUR-2", "project": "WEB", "include_sub_items": true}))
	mv := r["moved"].([]any)
	if len(mv) != 2 || r["work_item"].(map[string]any)["identifier"] != "WEB-2" || mv[1].(map[string]any)["work_item"].(map[string]any)["identifier"] != "WEB-3" {
		t.Fatalf("moved with sub-items = %v", r)
	}
	g := getItem(t, ada, "WEB", 3)
	if g["parent_id"] != child["id"] {
		t.Fatalf("hierarchy lost: %v", g)
	}
	if o := getItem(t, ada, "ALUR", 4); o["identifier"] != "ALUR-4" {
		t.Fatalf("an unrelated item moved: %v", o)
	}
	// A new item in ALUR does not reuse a number that was moved away.
	if n := mk("ALUR", "new", nil); n["identifier"] != "ALUR-5" {
		t.Fatalf("number reused: %v", n["identifier"])
	}
	// The move left the item readable only to people who can see the project it lives in now.
	if code, _ := ned.do("GET", "/api/v2/workspaces/acme/projects/ALUR/work-items/1", nil, nil); code != 404 {
		t.Fatalf("Ned can see ALUR but not WEB, where ALUR-1 lives now: %d", code)
	}
}

// The same move over REST: the contract describes it, so the response is checked against it as well.
func TestMoveWorkItemOverREST(t *testing.T) {
	_, login, sql := setup(t)
	ada, gus := login("ada@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for _, p := range [][2]string{{"ALUR", "Alur"}, {"WEB", "Web"}} {
		ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": p[0], "name": p[1]}, nil)
	}
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+gus.id(), map[string]any{"role": "editor"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/WEB/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "root"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "child", "parent": 1}, nil)
	url := "/api/v2/workspaces/acme/projects/ALUR/work-items/1/move"

	if code, _ := ada.do("POST", url, map[string]any{}, nil); code != 422 {
		t.Fatalf("no target project = %d", code)
	}
	if code, _ := ada.do("POST", url, map[string]any{"project": "ALUR"}, nil); code != 422 {
		t.Fatalf("same project = %d", code)
	}
	if code, _ := ada.do("POST", url, map[string]any{"project": "NOPE"}, nil); code != 404 {
		t.Fatalf("no such project = %d", code)
	}
	if code, _ := gus.do("POST", url, map[string]any{"project": "WEB"}, nil); code != 403 && code != 404 {
		t.Fatalf("a viewer of the target = %d", code)
	}
	code, r := ada.do("POST", url, map[string]any{"project": "WEB", "include_sub_items": true}, nil)
	if code != 200 || r["work_item"].(map[string]any)["identifier"] != "WEB-1" || len(r["moved"].([]any)) != 2 {
		t.Fatalf("move = %d %v", code, r)
	}
	if got := getItem(t, ada, "ALUR", 2); got["identifier"] != "WEB-2" {
		t.Fatalf("the sub-item's old identifier = %v", got["identifier"])
	}
}
