package server_test

import (
	"context"
	"testing"
	"time"
)

func day(offset int) string { return time.Now().UTC().AddDate(0, 0, offset).Format("2006-01-02") }

func TestFeaturesGatePlanning(t *testing.T) {
	_, ada, p := seed(t)
	// Cycles and modules are off by default (ALUR-12).
	for _, path := range []string{"/cycles", "/modules"} {
		code, b := ada.do("GET", p+path, nil, nil)
		if code != 422 {
			t.Fatalf("%s while off = %d %v", path, code, b)
		}
	}
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"cycles": true, "modules": true}}, nil)
	if code, _ := ada.do("GET", p+"/cycles", nil, nil); code != 200 {
		t.Fatalf("cycles on = %d", code)
	}
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"cycles": false}}, nil)
	if code, _ := ada.do("POST", p+"/cycles", map[string]any{"name": "Sprint 1"}, nil); code != 422 {
		t.Fatalf("create while off = %d", code)
	}
}

func TestCycles(t *testing.T) {
	_, ada, p := seed(t)
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"cycles": true}}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "IDEA", "name": "Idea"}, nil)
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/IDEA", map[string]any{"features": map[string]bool{"cycles": true}}, nil)

	_, draft := ada.do("POST", p+"/cycles", map[string]any{"name": "Backlog grooming"}, nil)
	if draft["status"] != "draft" {
		t.Fatalf("no dates = draft: %v", draft)
	}
	cases := []struct {
		name  string
		body  map[string]any
		want  int
		state string
	}{
		{"Past", map[string]any{"name": "Past", "start_date": day(-20), "end_date": day(-7)}, 201, "completed"},
		{"Now", map[string]any{"name": "Now", "start_date": day(-2), "end_date": day(5)}, 201, "active"},
		{"Later", map[string]any{"name": "Later", "start_date": day(7), "end_date": day(14)}, 201, "upcoming"},
		{"One date", map[string]any{"name": "One", "start_date": day(1)}, 422, ""},
		{"Backwards", map[string]any{"name": "Back", "start_date": day(5), "end_date": day(1)}, 422, ""},
		{"Bad date", map[string]any{"name": "Bad", "start_date": "tomorrow", "end_date": "later"}, 422, ""},
		{"Unnamed", map[string]any{"name": "  "}, 422, ""},
		{"now", map[string]any{"name": "now"}, 409, ""}, // names are unique ignoring case
	}
	for _, c := range cases {
		code, b := ada.do("POST", p+"/cycles", c.body, nil)
		if code != c.want || (c.state != "" && b["status"] != c.state) {
			t.Fatalf("%s: %d %v", c.name, code, b)
		}
	}

	_, now := ada.do("GET", p+"/cycles", nil, nil)
	var activeID string
	for _, it := range now["items"].([]any) {
		if m := it.(map[string]any); m["name"] == "Now" {
			activeID = m["id"].(string)
		}
	}
	ada.do("POST", p+"/work-items", map[string]any{"title": "In the cycle"}, nil)
	ada.do("POST", p+"/work-items", map[string]any{"title": "Also in it"}, nil)
	if code, _ := ada.do("PUT", p+"/work-items/1/cycle", map[string]any{"cycle_id": activeID}, nil); code != 204 {
		t.Fatalf("set cycle = %d", code)
	}
	ada.do("PUT", p+"/work-items/2/cycle", map[string]any{"cycle_id": activeID}, nil)
	_, list := ada.do("GET", p+"/work-items?cycle="+activeID, nil, nil)
	if n := len(list["items"].([]any)); n != 2 {
		t.Fatalf("cycle filter = %d", n)
	}
	_, c := ada.do("GET", p+"/cycles/"+activeID, nil, nil)
	if prog, _ := c["progress"].(map[string]any); prog["backlog"] != float64(2) {
		t.Fatalf("progress = %v", c)
	}
	// A cycle of another project is refused, and the database refuses it too.
	_, other := ada.do("POST", "/api/v2/workspaces/acme/projects/IDEA/cycles", map[string]any{"name": "Other"}, nil)
	if code, _ := ada.do("PUT", p+"/work-items/1/cycle", map[string]any{"cycle_id": other["id"]}, nil); code != 422 {
		t.Fatalf("a foreign cycle = %d", code)
	}
	// An item leaves its cycle with null.
	ada.do("PUT", p+"/work-items/2/cycle", map[string]any{"cycle_id": nil}, nil)
	_, list = ada.do("GET", p+"/work-items?cycle="+activeID, nil, nil)
	if n := len(list["items"].([]any)); n != 1 {
		t.Fatalf("after removal = %d", n)
	}
	// Only a finished cycle can be archived; archiving keeps its items.
	if code, _ := ada.do("DELETE", p+"/cycles/"+activeID, nil, nil); code != 422 {
		t.Fatalf("archive an active cycle = %d", code)
	}
	var pastID string
	for _, it := range now["items"].([]any) {
		if m := it.(map[string]any); m["name"] == "Past" {
			pastID = m["id"].(string)
		}
	}
	if code, _ := ada.do("DELETE", p+"/cycles/"+pastID, nil, nil); code != 204 {
		t.Fatalf("archive a past cycle = %d", code)
	}
	// Moving the dates keeps the pair rule.
	if code, b := ada.do("PATCH", p+"/cycles/"+activeID, map[string]any{"end_date": nil}, nil); code != 422 {
		t.Fatalf("clearing one date = %d %v", code, b)
	}
	if code, b := ada.do("PATCH", p+"/cycles/"+activeID, map[string]any{"start_date": nil, "end_date": nil}, nil); code != 200 || b["status"] != "draft" {
		t.Fatalf("clearing both = %d %v", code, b)
	}
}

func TestCyclesNeedEditRights(t *testing.T) {
	_, login, sql := setup(t)
	ada, gus := login("ada@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur", "visibility": "private"}, nil)
	p := "/api/v2/workspaces/acme/projects/ALUR"
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"cycles": true, "modules": true}}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	ada.do("PUT", p+"/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	if code, _ := gus.do("GET", p+"/cycles", nil, nil); code != 200 {
		t.Fatalf("viewer lists = %d", code)
	}
	if code, _ := gus.do("POST", p+"/cycles", map[string]any{"name": "x"}, nil); code != 403 {
		t.Fatalf("viewer creates = %d", code)
	}
	if code, _ := gus.do("POST", p+"/modules", map[string]any{"name": "x"}, nil); code != 403 {
		t.Fatalf("viewer creates a module = %d", code)
	}
}

func TestModules(t *testing.T) {
	e, ada, p := seed(t)
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"modules": true}}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "IDEA", "name": "Idea"}, nil)
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/IDEA", map[string]any{"features": map[string]bool{"modules": true}}, nil)
	ada.do("POST", p+"/work-items", map[string]any{"title": "One"}, nil)
	ada.do("POST", p+"/work-items", map[string]any{"title": "Two"}, nil)

	code, m := ada.do("POST", p+"/modules", map[string]any{"name": "Onboarding"}, nil)
	if code != 201 || m["status"] != "backlog" {
		t.Fatalf("create = %d %v", code, m)
	}
	mid := m["id"].(string)
	if code, _ := ada.do("POST", p+"/modules", map[string]any{"name": "ONBOARDING"}, nil); code != 409 {
		t.Fatalf("duplicate name = %d", code)
	}
	if code, _ := ada.do("POST", p+"/modules", map[string]any{"name": "x", "status": "weird"}, nil); code != 422 {
		t.Fatalf("bad status = %d", code)
	}
	// An item can sit in several modules.
	_, m2 := ada.do("POST", p+"/modules", map[string]any{"name": "Billing"}, nil)
	for _, c := range []struct{ mod, seq string }{{mid, "1"}, {mid, "2"}, {m2["id"].(string), "1"}} {
		if code, _ := ada.do("PUT", p+"/modules/"+c.mod+"/work-items/"+c.seq, nil, nil); code != 204 {
			t.Fatalf("add %v = %d", c, code)
		}
	}
	_, list := ada.do("GET", p+"/work-items?module="+mid, nil, nil)
	if n := len(list["items"].([]any)); n != 2 {
		t.Fatalf("module filter = %d", n)
	}
	if code, _ := ada.do("PATCH", p+"/modules/"+mid, map[string]any{"status": "in_progress"}, nil); code != 200 {
		t.Fatalf("status change = %d", code)
	}
	_, got := ada.do("GET", p+"/modules/"+mid, nil, nil)
	if prog, _ := got["progress"].(map[string]any); prog["backlog"] != float64(2) || got["status"] != "in_progress" {
		t.Fatalf("module = %v", got)
	}
	if code, _ := ada.do("DELETE", p+"/modules/"+mid+"/work-items/2", nil, nil); code != 204 {
		t.Fatalf("remove = %d", code)
	}
	if code, _ := ada.do("DELETE", p+"/modules/"+mid+"/work-items/2", nil, nil); code != 404 {
		t.Fatalf("remove twice = %d", code)
	}
	// A module of another project cannot take this project's item, in the service or the database.
	_, other := ada.do("POST", "/api/v2/workspaces/acme/projects/IDEA/modules", map[string]any{"name": "Other"}, nil)
	if code, _ := ada.do("PUT", p+"/modules/"+other["id"].(string)+"/work-items/1", nil, nil); code != 404 {
		t.Fatalf("foreign module = %d", code)
	}
	if _, err := e.pool.Exec(context.Background(),
		`INSERT INTO module_work_items (workspace_id, project_id, module_id, work_item_id)
		 SELECT w.workspace_id, w.project_id, $1, w.id FROM work_items w LIMIT 1`, other["id"]); err == nil {
		t.Fatal("the database must refuse a module from another project")
	}
	// Deleting a module never deletes work items.
	if code, _ := ada.do("DELETE", p+"/modules/"+mid, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := ada.do("GET", p+"/work-items/1", nil, nil); code != 200 {
		t.Fatalf("items must survive = %d", code)
	}
}

func TestActiveCyclesAcrossProjectsTheCallerCanSee(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	mk := func(ident, visibility string, cycles bool) string {
		ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": ident, "name": ident + " project", "visibility": visibility}, nil)
		p := "/api/v2/workspaces/acme/projects/" + ident
		ada.do("PATCH", p, map[string]any{"features": map[string]bool{"cycles": cycles}}, nil)
		return p
	}
	a, s, off := mk("A", "public", true), mk("S", "private", true), mk("N", "public", false)
	cycle := func(p, name string, from, to int) string {
		t.Helper()
		code, r := ada.do("POST", p+"/cycles", map[string]any{"name": name, "start_date": day(from), "end_date": day(to)}, nil)
		if code != 201 {
			t.Fatalf("cycle %s = %d %v", name, code, r)
		}
		return r["id"].(string)
	}
	late := cycle(a, "Ends later", -1, 10)
	soon := cycle(a, "Ends soon", -3, 2)
	cycle(a, "Next", 5, 12)       // not started
	cycle(a, "Done", -20, -10)    // over
	cycle(s, "Secret run", -1, 5) // private project
	ada.do("POST", a+"/work-items", map[string]any{"title": "one"}, nil)
	ada.do("POST", a+"/work-items", map[string]any{"title": "two"}, nil)
	ada.do("PUT", a+"/work-items/1/cycle", map[string]any{"cycle_id": soon}, nil)
	ada.do("PUT", a+"/work-items/2/cycle", map[string]any{"cycle_id": soon}, nil)
	_ = late
	_ = off

	names := func(p *person) []string {
		code, r := p.do("GET", "/api/v2/workspaces/acme/cycles/active", nil, nil)
		if code != 200 {
			t.Fatalf("active = %d %v", code, r)
		}
		out := []string{}
		for _, it := range r["items"].([]any) {
			out = append(out, it.(map[string]any)["name"].(string))
		}
		return out
	}
	// the one ending soonest first, only what is running today; Bob does not see the private project's
	if got := names(bob); len(got) != 2 || got[0] != "Ends soon" || got[1] != "Ends later" {
		t.Fatalf("bob sees %v", got)
	}
	got := names(ada)
	if len(got) != 3 || got[2] != "Secret run" && got[1] != "Secret run" {
		t.Fatalf("ada sees %v", got)
	}
	_, r := bob.do("GET", "/api/v2/workspaces/acme/cycles/active", nil, nil)
	first := r["items"].([]any)[0].(map[string]any)
	prog := first["progress"].(map[string]any)
	if first["project"] != "A" || first["project_name"] != "A project" || first["status"] != "active" || prog["backlog"] != float64(2) {
		t.Fatalf("an active cycle carries its project and progress: %v", first)
	}
	// a project that turns cycles off drops out
	ada.do("PATCH", a, map[string]any{"features": map[string]bool{"cycles": false}}, nil)
	if got := names(bob); len(got) != 0 {
		t.Fatalf("a project without cycles still lists them: %v", got)
	}
}
