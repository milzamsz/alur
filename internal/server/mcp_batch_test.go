package server_test

import "testing"

func results(r map[string]any) []map[string]any {
	var out []map[string]any
	for _, it := range structured(r)["items"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

func TestMCPCreateWorkItemsIsNotAtomicAndKeepsParents(t *testing.T) {
	read, write, _, _ := mcpSetup(t)
	r := tool(t, write, "create_work_items", map[string]any{"project": "ALUR", "items": []map[string]any{
		{"title": "Epic", "ref": "epic"},
		{"title": "Bad priority", "priority": "asap", "ref": "bad"},
		{"title": "Child of the epic", "parent_ref": "epic"},
		{"title": "Child of a failed item", "parent_ref": "bad"},
		{"title": "Child of a later item", "parent_ref": "later"},
		{"title": "Later", "ref": "later"},
		{"title": "Twice", "ref": "epic"},
		{"title": "Both parents", "parent": "ALUR-1", "parent_ref": "epic"},
		{"title": "With labels", "labels": []string{"x"}},
		{"title": "Unknown key", "colour": "red"},
	}})
	res := results(r)
	if r["isError"] == true || len(res) != 10 {
		t.Fatalf("batch = %v", r)
	}
	want := []struct {
		ok   bool
		code string
	}{{true, ""}, {false, "validation_failed"}, {true, ""}, {false, "validation_failed"}, {false, "validation_failed"}, {true, ""}, {false, "validation_failed"}, {false, "validation_failed"}, {false, "validation_failed"}, {false, "validation_failed"}}
	for i, w := range want {
		got := res[i]["ok"] == true
		code := ""
		if !got {
			code = res[i]["error"].(map[string]any)["code"].(string)
		}
		if got != w.ok || code != w.code {
			t.Errorf("item %d = %v, want ok=%v code=%q", i, res[i], w.ok, w.code)
		}
	}
	// A failed item does not stop the rest, and identifiers follow the order of success.
	if res[0]["identifier"] != "ALUR-1" || res[2]["identifier"] != "ALUR-2" || res[5]["identifier"] != "ALUR-3" {
		t.Fatalf("identifiers = %v %v %v", res[0], res[2], res[5])
	}
	child := structured(tool(t, read, "get_work_item", map[string]any{"work_item": "ALUR-2"}))
	parent := structured(tool(t, read, "get_work_item", map[string]any{"work_item": "ALUR-1"}))
	if child["parent_id"] != parent["id"] {
		t.Fatalf("parent_ref did not link the child: %v", child)
	}
	// Limits and scope.
	if code := toolErrCode(tool(t, write, "create_work_items", map[string]any{"project": "ALUR", "items": []map[string]any{}})); code != "validation_failed" {
		t.Fatalf("empty list = %q", code)
	}
	many := make([]map[string]any, 101)
	for i := range many {
		many[i] = map[string]any{"title": "x"}
	}
	if code := toolErrCode(tool(t, write, "create_work_items", map[string]any{"project": "ALUR", "items": many})); code != "validation_failed" {
		t.Fatalf("101 items = %q", code)
	}
	if code := toolErrCode(tool(t, read, "create_work_items", map[string]any{"project": "ALUR", "items": []map[string]any{{"title": "x"}}})); code != "insufficient_scope" {
		t.Fatalf("read token = %q", code)
	}
}

func TestMCPUpdateWorkItemsStaysInsideTheProject(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "IDEA", "name": "Idea"}, nil)
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "A", "due_date": "2026-12-24"})
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "B"})
	tool(t, write, "create_work_item", map[string]any{"project": "IDEA", "title": "Elsewhere"})

	r := tool(t, write, "update_work_items", map[string]any{"project": "ALUR", "updates": []map[string]any{
		{"work_item": "ALUR-1", "priority": "high", "due_date": "none"},
		{"work_item": "IDEA-1", "priority": "urgent"},
		{"work_item": "ALUR-99", "title": "ghost"},
		{"work_item": "ALUR-2", "state": "Done", "colour": "red"},
		{"work_item": "ALUR-2", "state": "Done"},
	}})
	res := results(r)
	if r["isError"] == true || len(res) != 5 {
		t.Fatalf("batch = %v", r)
	}
	codes := func(i int) string {
		if res[i]["ok"] == true {
			return ""
		}
		return res[i]["error"].(map[string]any)["code"].(string)
	}
	if res[0]["ok"] != true || codes(1) != "validation_failed" || codes(2) != "not_found" || codes(3) != "validation_failed" || res[4]["ok"] != true {
		t.Fatalf("results = %v", res)
	}
	if res[1]["identifier"] != "IDEA-1" {
		t.Fatalf("a failed update names its item: %v", res[1])
	}
	a := structured(tool(t, write, "get_work_item", map[string]any{"work_item": "ALUR-1"}))
	if a["priority"] != "high" || a["due_date"] != nil {
		t.Fatalf("update = %v", a)
	}
	other := structured(tool(t, write, "get_work_item", map[string]any{"work_item": "IDEA-1"}))
	if other["priority"] != "none" {
		t.Fatalf("an item of another project was changed: %v", other)
	}
	if b := structured(tool(t, write, "get_work_item", map[string]any{"work_item": "ALUR-2"})); b["completed"] != true {
		t.Fatalf("state by name = %v", b)
	}
}

func TestMCPStates(t *testing.T) {
	read, write, ada, _ := mcpSetup(t)
	st := tool(t, write, "create_state", map[string]any{"project": "ALUR", "name": "In Review", "group": "started", "color": "#3b82f6"})
	if st["isError"] == true || structured(st)["is_default"] != false || structured(st)["color"] != "#3b82f6" {
		t.Fatalf("create_state = %v", st)
	}
	for name, a := range map[string]map[string]any{
		"duplicate name": {"project": "ALUR", "name": "in review", "group": "started"},
		"bad group":      {"project": "ALUR", "name": "X", "group": "doing"},
		"bad color":      {"project": "ALUR", "name": "X", "group": "started", "color": "blue"},
		"long name":      {"project": "ALUR", "name": "this name is much longer than forty characters allow", "group": "started"},
	} {
		if code := toolErrCode(tool(t, write, "create_state", a)); code != "validation_failed" && code != "conflict" {
			t.Errorf("%s = %q", name, code)
		}
	}
	if code := toolErrCode(tool(t, read, "create_state", map[string]any{"project": "ALUR", "name": "X", "group": "started"})); code != "insufficient_scope" {
		t.Fatalf("read token = %q", code)
	}

	// ALUR-11: make a state the default; the old default stops being one and new items start there.
	r := tool(t, write, "update_state", map[string]any{"project": "ALUR", "state": "todo", "default": true})
	if r["isError"] == true || structured(r)["is_default"] != true {
		t.Fatalf("make default = %v", r)
	}
	// The default state is protected even when it is empty.
	if code := toolErrCode(approved(t, ada, write, "delete_state", map[string]any{"project": "ALUR", "state": "Todo"})); code != "state_in_use" { // approved, and still refused: an approval never overrides the rules
		t.Fatalf("delete an empty default state = %q", code)
	}
	item := structured(tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "Starts in Todo"}))
	todo := structured(tool(t, read, "get_work_item", map[string]any{"work_item": item["identifier"].(string)}))
	if todo["state_id"] != structured(r)["id"] {
		t.Fatalf("a new item started in %v, want the new default %v", todo["state_id"], structured(r)["id"])
	}
	// "default false" changes nothing.
	if r := tool(t, write, "update_state", map[string]any{"project": "ALUR", "state": "todo", "default": false}); structured(r)["is_default"] != true {
		t.Fatalf("default false moved the default: %v", r)
	}
	// Rename and recolour by name.
	if r := tool(t, write, "update_state", map[string]any{"project": "ALUR", "state": "In Review", "name": "QA", "group": "started"}); r["isError"] == true || structured(r)["name"] != "QA" {
		t.Fatalf("rename = %v", r)
	}
	// Delete: the default and a state in use are refused with state_in_use; an unused one goes.
	if code := toolErrCode(approved(t, ada, write, "delete_state", map[string]any{"project": "ALUR", "state": "Todo"})); code != "state_in_use" {
		t.Fatalf("delete the default = %q", code)
	}
	if code := toolErrCode(approved(t, ada, write, "delete_state", map[string]any{"project": "ALUR", "state": "Todo"})); code != "state_in_use" {
		t.Fatal("still the default")
	}
	tool(t, write, "update_work_item", map[string]any{"work_item": item["identifier"].(string), "state": "QA"})
	if code := toolErrCode(approved(t, ada, write, "delete_state", map[string]any{"project": "ALUR", "state": "QA"})); code != "state_in_use" {
		t.Fatalf("delete a state in use = %q", code)
	}
	tool(t, write, "update_work_item", map[string]any{"work_item": item["identifier"].(string), "state": "Done"})
	if r := approved(t, ada, write, "delete_state", map[string]any{"project": "ALUR", "state": "QA"}); r["isError"] == true {
		t.Fatalf("delete an unused state = %v", r)
	}
	// Deleting a state never deletes work items.
	if r := tool(t, read, "get_work_item", map[string]any{"work_item": item["identifier"].(string)}); r["isError"] == true {
		t.Fatal("the work item must survive")
	}
	if code := toolErrCode(tool(t, write, "update_state", map[string]any{"project": "ALUR", "state": "nope", "name": "x"})); code != "validation_failed" {
		t.Fatalf("unknown state = %q", code)
	}
}
