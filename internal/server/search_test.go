package server_test

import (
	"net/url"
	"testing"
)

func hits(t *testing.T, p *person, q string) []map[string]any {
	t.Helper()
	code, l := p.do("GET", "/api/v2/workspaces/acme/search?q="+url.QueryEscape(q), nil, nil)
	if code != 200 {
		t.Fatalf("search %q = %d %v", q, code, l)
	}
	var out []map[string]any
	for _, it := range l["items"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

func titles(h []map[string]any) map[string]bool {
	m := map[string]bool{}
	for _, x := range h {
		m[x["title"].(string)] = true
	}
	return m
}

func TestSearchFindsOnlyWhatThePersonMaySee(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "PUB", "name": "Public launch"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "SEC", "name": "Secret launch", "visibility": "private"}, nil)
	ada.do("POST", base+"/projects/PUB/work-items", map[string]any{"title": "Launch checklist", "description": "the plan"}, nil)
	ada.do("POST", base+"/projects/SEC/work-items", map[string]any{"title": "Launch codes", "description": "keep quiet"}, nil)
	ada.do("POST", base+"/projects/SEC/pages", map[string]any{"title": "Launch notes", "content": "private text"}, nil)
	ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Launch handbook", "content": "for everyone"}, nil)

	all := titles(hits(t, ada, "launch"))
	for _, w := range []string{"Public launch", "Secret launch", "Launch checklist", "Launch codes", "Launch notes", "Launch handbook"} {
		if !all[w] {
			t.Errorf("the owner does not find %q: %v", w, all)
		}
	}
	// A member never sees a private project or what is in it, and nothing leaks through its title.
	m := titles(hits(t, bob, "launch"))
	if !m["Public launch"] || !m["Launch checklist"] || !m["Launch handbook"] {
		t.Errorf("member misses public results: %v", m)
	}
	for _, hidden := range []string{"Secret launch", "Launch codes", "Launch notes"} {
		if m[hidden] {
			t.Errorf("member found %q, which is private", hidden)
		}
	}
	if m2 := titles(hits(t, bob, "keep quiet")); len(m2) != 0 {
		t.Errorf("member found text inside a private work item: %v", m2)
	}
	// A guest with no grant finds nothing, not even the wiki.
	if g := hits(t, gus, "launch"); len(g) != 0 {
		t.Errorf("an ungranted guest found %v", g)
	}
	ada.do("PUT", base+"/projects/SEC/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	g := titles(hits(t, gus, "launch"))
	if !g["Launch codes"] || !g["Launch notes"] || g["Launch checklist"] || g["Launch handbook"] {
		t.Errorf("the guest sees the granted project only: %v", g)
	}
	// An identifier finds its work item, a wildcard is just text, and a bad query is refused.
	if h := hits(t, ada, "PUB-1"); len(h) == 0 || h[0]["identifier"] != "PUB-1" {
		t.Errorf("identifier search = %v", h)
	}
	if h := hits(t, ada, "%%"); len(h) != 0 {
		t.Errorf("percent signs matched everything: %v", h)
	}
	if code, _ := ada.do("GET", base+"/search?q=a", nil, nil); code != 422 {
		t.Errorf("a one-letter query = %d", code)
	}
	if code, _ := ada.do("GET", base+"/search?q=launch&mode=semantic", nil, nil); code != 422 {
		t.Errorf("semantic mode = %d, want refused until it exists", code)
	}
}

func TestMCPMoreTools(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "Findable thing"})
	if r := tool(t, write, "search", map[string]any{"query": "findable"}); r["isError"] == true || len(structured(r)["items"].([]any)) != 1 {
		t.Fatalf("search = %v", r)
	}
	if code := toolErrCode(tool(t, write, "search", map[string]any{"query": "findable", "mode": "semantic"})); code != "validation_failed" {
		t.Fatalf("semantic = %q", code)
	}
	// rename_workspace: name rules and who may.
	if r := tool(t, write, "rename_workspace", map[string]any{"name": "Acme Inc"}); r["isError"] == true {
		t.Fatalf("rename = %v", r)
	}
	if code := toolErrCode(tool(t, write, "rename_workspace", map[string]any{"name": "A"})); code != "validation_failed" {
		t.Fatalf("one-letter name = %q", code)
	}
	if _, ws := ada.do("GET", "/api/v2/workspaces", nil, nil); ws["items"].([]any)[0].(map[string]any)["name"] != "Acme Inc" || ws["items"].([]any)[0].(map[string]any)["slug"] != "acme" {
		t.Fatalf("the name changes, the address does not: %v", ws)
	}
	// update_label.
	tool(t, write, "create_label", map[string]any{"project": "ALUR", "name": "Bug"})
	tool(t, write, "create_label", map[string]any{"project": "ALUR", "name": "Chore"})
	if r := tool(t, write, "update_label", map[string]any{"project": "ALUR", "label": "bug", "name": "Defect", "color": "#ef4444"}); r["isError"] == true || structured(r)["name"] != "Defect" || structured(r)["color"] != "#ef4444" {
		t.Fatalf("update_label = %v", r)
	}
	if code := toolErrCode(tool(t, write, "update_label", map[string]any{"project": "ALUR", "label": "Defect", "name": "chore"})); code != "conflict" && code != "validation_failed" {
		t.Fatalf("a taken name = %q", code)
	}
	if code := toolErrCode(tool(t, write, "update_label", map[string]any{"project": "ALUR", "label": "Defect", "group": "single"})); code != "validation_failed" {
		t.Fatalf("label groups are not supported yet, got %q", code)
	}
	// create_cycles is all or nothing.
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"cycles": true}}, nil)
	r := tool(t, write, "create_cycles", map[string]any{"project": "ALUR", "name_prefix": "Sprint", "first_start_date": day(0), "length_days": 7, "count": 3})
	items := structured(r)["items"].([]any)
	if r["isError"] == true || len(items) != 3 || items[0].(map[string]any)["name"] != "Sprint 1" || items[2].(map[string]any)["name"] != "Sprint 3" {
		t.Fatalf("create_cycles = %v", r)
	}
	if items[1].(map[string]any)["start_date"] != day(7) || items[1].(map[string]any)["end_date"] != day(13) {
		t.Fatalf("cycles are not back to back: %v", items[1])
	}
	if code := toolErrCode(tool(t, write, "create_cycles", map[string]any{"project": "ALUR", "name_prefix": "Sprint", "first_start_date": day(30), "length_days": 7, "count": 2})); code != "conflict" && code != "validation_failed" {
		t.Fatalf("taken names = %q", code)
	}
	_, l := ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/cycles", nil, nil)
	if n := len(l["items"].([]any)); n != 3 {
		t.Fatalf("a failed create_cycles left cycles behind: %d", n)
	}
	for name, a := range map[string]map[string]any{
		"count 0":   {"project": "ALUR", "name_prefix": "X", "first_start_date": day(0), "length_days": 7, "count": 0},
		"count 53":  {"project": "ALUR", "name_prefix": "X", "first_start_date": day(0), "length_days": 7, "count": 53},
		"length 91": {"project": "ALUR", "name_prefix": "X", "first_start_date": day(0), "length_days": 91, "count": 1},
		"bad date":  {"project": "ALUR", "name_prefix": "X", "first_start_date": "soon", "length_days": 7, "count": 1},
	} {
		if code := toolErrCode(tool(t, write, "create_cycles", a)); code != "validation_failed" {
			t.Errorf("%s = %q", name, code)
		}
	}
	// get_cycle_report: current cycle, success = (completed + a quarter of started) / scope.
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "Done one", "state": "Done"})
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "Started one", "state": "In Progress"})
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "Open one"})
	for i, id := range []string{"ALUR-2", "ALUR-3", "ALUR-4"} {
		_ = i
		ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/work-items/"+id[5:]+"/cycle", map[string]any{"cycle_id": items[0].(map[string]any)["id"]}, nil)
	}
	rep := structured(tool(t, write, "get_cycle_report", map[string]any{"project": "ALUR"}))
	if rep["scope"] != float64(3) || rep["success_percent"] != 41.7 {
		t.Fatalf("report = %v", rep)
	}
	if rep2 := structured(tool(t, write, "get_cycle_report", map[string]any{"project": "ALUR", "cycle": "sprint 3"})); rep2["scope"] != float64(0) || rep2["success_percent"] != float64(0) {
		t.Fatalf("an empty cycle = %v", rep2)
	}
}
