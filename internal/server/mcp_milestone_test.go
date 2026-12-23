package server_test

import (
	"fmt"
	"testing"
)

func milestoneGroups(t *testing.T, p *person, args map[string]any) []any {
	t.Helper()
	r := tool(t, p, "list_milestones", args)
	if r["isError"] == true {
		t.Fatalf("list_milestones = %v", r)
	}
	return structured(r)["modules"].([]any)
}

func milestoneNames(g map[string]any) []string {
	var out []string
	for _, m := range g["milestones"].([]any) {
		out = append(out, m.(map[string]any)["name"].(string))
	}
	return out
}

// create_milestone and list_milestones: scopes, progress, next, and what is refused.
func TestMCPMilestones(t *testing.T) {
	read, write, ada, _ := mcpSetup(t)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "WEB", "name": "Web"}, nil)
	// Off by default: the tools say so, and then the features are turned on.
	if code := toolErrCode(tool(t, write, "create_milestone", map[string]any{"project": "ALUR", "name": "Early"})); code != "validation_failed" {
		t.Fatalf("milestones off = %q", code)
	}
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"milestones": true, "modules": true}}, nil)
	for _, title := range []string{"one", "two", "three", "four"} {
		tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": title})
	}
	tool(t, write, "create_work_item", map[string]any{"project": "WEB", "title": "elsewhere"})
	done := func(key, state string) {
		if r := tool(t, write, "update_work_item", map[string]any{"work_item": key, "state": state}); r["isError"] == true {
			t.Fatalf("%s to %s = %v", key, state, r)
		}
	}
	create := func(args map[string]any) map[string]any {
		args["project"] = "ALUR"
		return tool(t, write, "create_milestone", args)
	}

	// The project's own milestones, in the order they were made.
	m1 := create(map[string]any{"name": "Beta", "target_date": "2026-12-31", "work_items": []string{"ALUR-1", "ALUR-2"}})
	if m1["isError"] == true || structured(m1)["name"] != "Beta" || structured(m1)["target_date"] != "2026-12-31" || len(structured(m1)["work_items"].([]any)) != 2 {
		t.Fatalf("create = %v", m1)
	}
	create(map[string]any{"name": "Launch", "description": "go live"})
	g := milestoneGroups(t, read, map[string]any{"project": "ALUR"})
	if len(g) != 1 || g[0].(map[string]any)["module"] != nil || fmt.Sprint(milestoneNames(g[0].(map[string]any))) != "[Beta Launch]" {
		t.Fatalf("groups = %v", g)
	}
	beta := g[0].(map[string]any)["milestones"].([]any)[0].(map[string]any)
	launch := g[0].(map[string]any)["milestones"].([]any)[1].(map[string]any)
	if beta["next"] != true || launch["next"] != false || beta["progress"].(map[string]any)["items"].(float64) != 2 || beta["progress"].(map[string]any)["completed"].(float64) != 0 {
		t.Fatalf("fresh progress: %v %v", beta, launch)
	}

	// Progress follows the states; "next" moves on once a milestone is finished; cancelled items do not count.
	done("ALUR-1", "Done")
	beta = milestoneGroups(t, read, map[string]any{"project": "ALUR"})[0].(map[string]any)["milestones"].([]any)[0].(map[string]any)
	if beta["progress"].(map[string]any)["completed"].(float64) != 0.5 {
		t.Fatalf("half done: %v", beta["progress"])
	}
	done("ALUR-2", "Done")
	gm := milestoneGroups(t, read, map[string]any{"project": "ALUR"})[0].(map[string]any)["milestones"].([]any)
	if gm[0].(map[string]any)["next"] != false || gm[1].(map[string]any)["next"] != true {
		t.Fatalf("next after Beta is finished: %v", gm)
	}
	create(map[string]any{"name": "Cleanup", "work_items": []string{"ALUR-3", "ALUR-4"}})
	done("ALUR-3", "Cancelled")
	done("ALUR-4", "Done")
	var cleanup map[string]any
	for _, m := range milestoneGroups(t, read, map[string]any{"project": "ALUR"})[0].(map[string]any)["milestones"].([]any) {
		if m.(map[string]any)["name"] == "Cleanup" {
			cleanup = m.(map[string]any)
		}
	}
	if p := cleanup["progress"].(map[string]any); p["items"].(float64) != 1 || p["completed"].(float64) != 1 {
		t.Fatalf("a cancelled item does not count: %v", p)
	}

	// A module's milestones are their own list, and their items join the module.
	if code, _ := ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/modules", map[string]any{"name": "Phase one"}, nil); code != 201 {
		t.Fatal("module")
	}
	mm := create(map[string]any{"name": "Alpha", "module": "Phase one", "work_items": []string{"ALUR-1"}})
	if mm["isError"] == true {
		t.Fatalf("module milestone = %v", mm)
	}
	all := milestoneGroups(t, read, map[string]any{"project": "ALUR"})
	if len(all) != 2 || all[1].(map[string]any)["module"].(map[string]any)["name"] != "Phase one" {
		t.Fatalf("project group first, then modules: %v", all)
	}
	only := milestoneGroups(t, read, map[string]any{"project": "ALUR", "module": "phase one"})
	if len(only) != 1 || fmt.Sprint(milestoneNames(only[0].(map[string]any))) != "[Alpha]" {
		t.Fatalf("one module = %v", only)
	}
	moduleID := all[1].(map[string]any)["module"].(map[string]any)["id"].(string)
	if code, in := ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/work-items?module="+moduleID, nil, nil); code != 200 || len(in["items"].([]any)) != 1 {
		t.Fatalf("the item joined the module too: %d %v", code, in)
	}

	// What is refused creates nothing.
	count := func() int {
		n := 0
		for _, g := range milestoneGroups(t, read, map[string]any{"project": "ALUR"}) {
			n += len(g.(map[string]any)["milestones"].([]any))
		}
		return n
	}
	before := count()
	many := make([]string, 201)
	for i := range many {
		many[i] = "ALUR-1"
	}
	for name, c := range map[string]struct {
		args map[string]any
		code string
	}{
		"unknown item":       {map[string]any{"name": "X1", "work_items": []string{"ALUR-1", "ALUR-99"}}, "validation_failed"},
		"foreign item":       {map[string]any{"name": "X2", "work_items": []string{"WEB-1"}}, "validation_failed"},
		"not a key":          {map[string]any{"name": "X3", "work_items": []string{"nonsense"}}, "validation_failed"},
		"too many":           {map[string]any{"name": "X4", "work_items": many}, "validation_failed"},
		"empty list":         {map[string]any{"name": "X5", "work_items": []string{}}, "validation_failed"},
		"bad date":           {map[string]any{"name": "X6", "target_date": "31/12/2026"}, "validation_failed"},
		"no name":            {map[string]any{"name": "  "}, "validation_failed"},
		"unknown module":     {map[string]any{"name": "X7", "module": "nope"}, "validation_failed"},
		"name taken":         {map[string]any{"name": "beta"}, "conflict"},
		"second own pairing": {map[string]any{"name": "X8", "work_items": []string{"ALUR-1"}}, "conflict"}, // ALUR-1 already has a project milestone
	} {
		if got := toolErrCode(create(c.args)); got != c.code {
			t.Errorf("%s: %q, want %q", name, got, c.code)
		}
	}
	if count() != before {
		t.Fatalf("a refused call created something: %d -> %d", before, count())
	}
	if code := toolErrCode(tool(t, read, "create_milestone", map[string]any{"project": "ALUR", "name": "Nope"})); code != "insufficient_scope" {
		t.Fatalf("read token = %q", code)
	}

	// Moving a work item to another project cuts its milestone links.
	tool(t, write, "move_work_item", map[string]any{"work_item": "ALUR-2", "project": "WEB"})
	for _, m := range milestoneGroups(t, read, map[string]any{"project": "ALUR"})[0].(map[string]any)["milestones"].([]any) {
		if m.(map[string]any)["name"] == "Beta" && len(m.(map[string]any)["work_items"].([]any)) != 1 {
			t.Fatalf("Beta after ALUR-2 left: %v", m)
		}
	}
}

// The same over REST: the contract describes both operations, so each response is checked against it too.
func TestMilestonesOverREST(t *testing.T) {
	_, login, sql := setup(t)
	ada, gus := login("ada@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur", "visibility": "private"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/milestones"
	if code, _ := ada.do("GET", base, nil, nil); code != 422 {
		t.Fatalf("feature off = %d", code)
	}
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"milestones": true, "modules": true}}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "one"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/modules", map[string]any{"name": "Phase one"}, nil)

	code, m := ada.do("POST", base, map[string]any{"name": "Beta", "target_date": "2026-12-31", "work_items": []string{"ALUR-1"}}, nil)
	if code != 201 || m["name"] != "Beta" || m["position"].(float64) != 1 {
		t.Fatalf("create = %d %v", code, m)
	}
	if code, _ := ada.do("POST", base, map[string]any{"name": "beta"}, nil); code != 409 {
		t.Fatalf("same name = %d", code)
	}
	if code, _ := ada.do("POST", base, map[string]any{"name": "Bad", "work_items": []string{"ALUR-9"}}, nil); code != 422 {
		t.Fatalf("unknown item = %d", code)
	}
	if code, _ := ada.do("POST", base, map[string]any{"name": "In module", "module": "Phase one"}, nil); code != 201 {
		t.Fatalf("module milestone = %d", code)
	}
	code, l := ada.do("GET", base, nil, nil)
	groups, _ := l["items"].([]any)
	if code != 200 || len(groups) != 2 || groups[0].(map[string]any)["module"] != nil {
		t.Fatalf("list = %d %v", code, l)
	}
	if code, l := ada.do("GET", base+"?module=Phase+one", nil, nil); code != 200 || len(l["items"].([]any)) != 1 {
		t.Fatalf("one module = %d %v", code, l)
	}
	if code, _ := ada.do("GET", base+"?module=nope", nil, nil); code != 422 {
		t.Fatalf("unknown module = %d", code)
	}
	if code, _ := gus.do("GET", base, nil, nil); code != 200 {
		t.Fatalf("a viewer reads = %d", code)
	}
	if code, _ := gus.do("POST", base, map[string]any{"name": "Nope"}, nil); code != 403 && code != 404 {
		t.Fatalf("a viewer creates = %d", code)
	}
}
