package server_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestImports(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	p := base + "/projects/A"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'member' FROM projects WHERE identifier = 'A'`, bob.id())

	csvText := "\ufeffTitle,Description,State,Priority,Labels,Assignees,Start_Date,Due_Date\n" +
		"Dark mode,\"with, a comma\",In Progress,high,\"ui; design\",bob@example.com,2026-12-01,2026-12-24\n" +
		",no title,,,,,,\n" +
		"Odd one,,Nowhere,huge,ui,nobody@example.com,someday,2026-01-01\n" +
		"Backwards,,Done,low,,,2026-12-30,2026-12-01\n"
	post := func(who *person, path string, format, content string) (int, map[string]any) {
		return who.do("POST", p+path, map[string]any{"format": format, "content": content}, nil)
	}

	if c, _ := post(bob, "/imports/preview", "csv", csvText); c != 403 {
		t.Errorf("a member previews = %d, want 403", c)
	}
	if c, _ := post(bob, "/imports", "csv", csvText); c != 403 {
		t.Errorf("a member imports = %d, want 403", c)
	}
	for _, bad := range []struct{ format, content string }{{"xml", csvText}, {"csv", "Name\nx\n"[:0]}, {"csv", "Description\nx\n"}, {"jira", "Title\nx\n"}} {
		if c, _ := post(ada, "/imports/preview", bad.format, bad.content); c != 422 {
			t.Errorf("%q %.20q = %d, want 422", bad.format, bad.content, c)
		}
	}
	var big strings.Builder
	big.WriteString("title\n")
	for i := 0; i <= 1000; i++ {
		fmt.Fprintf(&big, "row %d\n", i)
	}
	if c, _ := post(ada, "/imports/preview", "csv", big.String()); c != 422 {
		t.Errorf("1001 rows = %d, want 422", c)
	}

	// Preview: nothing is made, every row says what would happen.
	c, pv := post(ada, "/imports/preview", "csv", csvText)
	if c != 200 || pv["total"] != float64(4) || pv["valid"] != float64(3) || pv["invalid"] != float64(1) {
		t.Fatalf("preview = %d %v", c, pv)
	}
	rows := pv["rows"].([]any)
	row := func(i int) map[string]any { return rows[i].(map[string]any) }
	if row(0)["title"] != "Dark mode" || len(row(0)["warnings"].([]any)) != 0 || row(0)["line"] != float64(2) {
		t.Errorf("row 1: %v", row(0))
	}
	if len(row(1)["problems"].([]any)) != 1 {
		t.Errorf("a row without a title: %v", row(1))
	}
	if w := fmt.Sprint(row(2)["warnings"]); !strings.Contains(w, "Nowhere") || !strings.Contains(w, "huge") || !strings.Contains(w, "nobody@example.com") || !strings.Contains(w, "someday") {
		t.Errorf("row 3 warnings: %v", w)
	}
	if w := fmt.Sprint(row(3)["warnings"]); !strings.Contains(w, "start date is after") {
		t.Errorf("row 4 warnings: %v", w)
	}
	_, none := ada.do("GET", p+"/work-items", nil, nil)
	if len(none["items"].([]any)) != 0 {
		t.Fatal("a preview made work items")
	}

	// Run.
	c, out := post(ada, "/imports", "csv", csvText)
	if c != 201 || out["created"] != float64(3) || out["skipped"] != float64(1) || len(out["problems"].([]any)) != 1 || out["status"] != "done" {
		t.Fatalf("import = %d %v", c, out)
	}
	if !strings.Contains(fmt.Sprint(out["problems"]), "line 3") {
		t.Errorf("problems: %v", out["problems"])
	}
	_, one := ada.do("GET", p+"/work-items/1", nil, nil)
	if one["title"] != "Dark mode" || one["priority"] != "high" || one["description"] != "with, a comma" || one["start_date"] != "2026-12-01" || one["due_date"] != "2026-12-24" || len(one["assignee_ids"].([]any)) != 1 || one["assignee_ids"].([]any)[0] != bob.id() {
		t.Errorf("work item 1: %v", one)
	}
	_, states := ada.do("GET", p+"/states", nil, nil)
	stateOf := map[string]string{}
	for _, s := range states["items"].([]any) {
		m := s.(map[string]any)
		stateOf[m["id"].(string)] = m["name"].(string)
	}
	if stateOf[one["state_id"].(string)] != "In Progress" {
		t.Errorf("state: %v", stateOf[one["state_id"].(string)])
	}
	_, two := ada.do("GET", p+"/work-items/2", nil, nil)
	if two["priority"] != "none" || two["start_date"] != nil || stateOf[two["state_id"].(string)] != "Backlog" {
		t.Errorf("work item 2 (odd one): %v / %v", two, stateOf[two["state_id"].(string)])
	}
	_, labels := ada.do("GET", p+"/labels", nil, nil)
	names := map[string]bool{}
	for _, l := range labels["items"].([]any) {
		names[l.(map[string]any)["name"].(string)] = true
	}
	if len(names) != 2 || !names["ui"] || !names["design"] {
		t.Errorf("labels made: %v", names)
	}
	_, withLabels := ada.do("GET", p+"/work-items/1/labels", nil, nil)
	if len(withLabels["label_ids"].([]any)) != 2 {
		t.Errorf("labels on work item 1: %v", withLabels)
	}

	// Jira and Plane exports read their own columns.
	jira := "Summary,Issue key,Status,Priority,Assignee,Labels,Labels,Due date\n" +
		"Fix login,X-1,Done,Highest,Someone,web,urgent-fix,15/Dec/26 9:00 AM\n"
	c, o2 := post(ada, "/imports", "jira", jira)
	if c != 201 || o2["created"] != float64(1) {
		t.Fatalf("jira = %d %v", c, o2)
	}
	_, j := ada.do("GET", p+"/work-items/4", nil, nil)
	if j["title"] != "Fix login" || j["priority"] != "urgent" || j["due_date"] != "2026-12-15" || stateOf[j["state_id"].(string)] != "Done" {
		t.Errorf("jira item: %v", j)
	}
	_, jl := ada.do("GET", p+"/work-items/4/labels", nil, nil)
	if len(jl["label_ids"].([]any)) != 2 {
		t.Errorf("jira labels: %v", jl)
	}
	plane := "ID,Name,Description,State,Priority,Labels,Assignee,Start Date,Target Date\n" +
		"P-1,From Plane,,Todo,medium,ui,bob@example.com,2026-12-02,2026-12-03\n"
	c, o3 := post(ada, "/imports", "plane", plane)
	if c != 201 || o3["created"] != float64(1) {
		t.Fatalf("plane = %d %v", c, o3)
	}
	_, pl := ada.do("GET", p+"/work-items/5", nil, nil)
	if pl["title"] != "From Plane" || pl["priority"] != "medium" || pl["start_date"] != "2026-12-02" || pl["due_date"] != "2026-12-03" || stateOf[pl["state_id"].(string)] != "Todo" {
		t.Errorf("plane item: %v", pl)
	}

	// Undo: what an import made goes to the trash, and only that.
	id := out["id"].(string)
	ada.do("DELETE", p+"/work-items/2", nil, nil) // one was deleted by hand already
	c, u := ada.do("POST", p+"/imports/"+id+"/undo", nil, nil)
	if c != 200 || u["status"] != "undone" {
		t.Fatalf("undo = %d %v", c, u)
	}
	if c, _ := ada.do("GET", p+"/work-items/1", nil, nil); c != 404 {
		t.Errorf("an imported item after undo = %d, want 404", c)
	}
	if c, _ := ada.do("GET", p+"/work-items/4", nil, nil); c != 200 {
		t.Errorf("an item of another import = %d, want 200", c)
	}
	if c, _ := ada.do("POST", p+"/imports/"+id+"/undo", nil, nil); c != 409 {
		t.Errorf("undo twice = %d, want 409", c)
	}
	if c, _ := ada.do("POST", p+"/imports/00000000-0000-0000-0000-000000000001/undo", nil, nil); c != 404 {
		t.Errorf("undo of nothing = %d, want 404", c)
	}
	_, l := ada.do("GET", p+"/imports", nil, nil)
	li := l["items"].([]any)
	if len(li) != 3 || li[2].(map[string]any)["status"] != "undone" || li[0].(map[string]any)["format"] != "plane" {
		t.Errorf("list: %v", li)
	}
	if c, _ := bob.do("GET", p+"/imports", nil, nil); c != 403 {
		t.Errorf("a member lists imports = %d, want 403", c)
	}
}
