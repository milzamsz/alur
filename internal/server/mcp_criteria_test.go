package server_test

import (
	"strings"
	"testing"
)

// Acceptance criteria and templates over MCP.

func TestMCPCriteriaTools(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.create(t, "ALUR", "Needs a checklist", nil)

	r := mustOK(t, tool(t, f.write, "add_criteria", map[string]any{"work_item": "ALUR-1", "items": []any{" First ", "Second"}}))
	added, all := r["added"].([]any), r["items"].([]any)
	if len(added) != 2 || len(all) != 2 || added[0].(map[string]any)["text"] != "First" {
		t.Fatalf("add_criteria = %v", r)
	}
	id := added[0].(map[string]any)["id"].(string)
	more := mustOK(t, tool(t, f.write, "add_criteria", map[string]any{"work_item": "ALUR-1", "items": []any{"Third"}}))
	if len(more["items"].([]any)) != 3 {
		t.Fatalf("append = %v", more)
	}

	g := f.get(t, "ALUR-1")
	ac := g["acceptance_criteria"].([]any)
	if len(ac) != 3 || g["criteria_total"] != float64(3) || g["criteria_done"] != float64(0) || ac[2].(map[string]any)["text"] != "Third" {
		t.Fatalf("get_work_item = %v", g)
	}

	u := mustOK(t, tool(t, f.write, "update_criterion", map[string]any{"work_item": "ALUR-1", "criterion_id": id, "done": true}))
	if u["done"] != true || u["done_by"] == nil {
		t.Fatalf("update_criterion = %v", u)
	}
	u = mustOK(t, tool(t, f.write, "update_criterion", map[string]any{"work_item": "ALUR-1", "criterion_id": id, "text": "First, reworded"}))
	if u["text"] != "First, reworded" || u["done"] != true {
		t.Fatalf("edit = %v", u)
	}
	if g := f.get(t, "ALUR-1"); g["criteria_done"] != float64(1) || g["criteria_total"] != float64(3) {
		t.Fatalf("counts after check = %v", g)
	}
	if li := items(tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR"})); li[0]["criteria_total"] != float64(3) || li[0]["criteria_done"] != float64(1) {
		t.Fatalf("list counts = %v", li)
	}
	// Nothing to change, a bad id, a bad text, an empty list.
	for name, a := range map[string]map[string]any{
		"nothing": {"work_item": "ALUR-1", "criterion_id": id},
		"bad id":  {"work_item": "ALUR-1", "criterion_id": "nope", "done": true},
		"blank":   {"work_item": "ALUR-1", "criterion_id": id, "text": " "},
	} {
		if c := toolErrCode(tool(t, f.write, "update_criterion", a)); c != "validation_failed" {
			t.Fatalf("%s = %q", name, c)
		}
	}
	if c := toolErrCode(tool(t, f.write, "update_criterion", map[string]any{"work_item": "ALUR-1", "criterion_id": "00000000-0000-0000-0000-000000000000", "done": true})); c != "not_found" {
		t.Fatalf("unknown criterion = %q", c)
	}
	if c := toolErrCode(tool(t, f.write, "add_criteria", map[string]any{"work_item": "ALUR-1", "items": []any{}})); c != "validation_failed" {
		t.Fatalf("empty items = %q", c)
	}
	if c := toolErrCode(tool(t, f.write, "add_criteria", map[string]any{"work_item": "ALUR-1", "items": []any{"ok", strings.Repeat("x", 501)}})); c != "validation_failed" {
		t.Fatalf("long text = %q", c)
	}
	if g := f.get(t, "ALUR-1"); g["criteria_total"] != float64(3) {
		t.Fatalf("a refused batch wrote something: %v", g)
	}

	// A read token reads and cannot change.
	for name, a := range map[string]map[string]any{
		"add_criteria":     {"work_item": "ALUR-1", "items": []any{"x"}},
		"update_criterion": {"work_item": "ALUR-1", "criterion_id": id, "done": false},
		"remove_criterion": {"work_item": "ALUR-1", "criterion_id": id},
	} {
		if c := toolErrCode(tool(t, f.read, name, a)); c != "insufficient_scope" {
			t.Fatalf("read token %s = %q", name, c)
		}
	}
	if g := f.get(t, "ALUR-1"); g["criteria_done"] != float64(1) || g["criteria_total"] != float64(3) {
		t.Fatalf("refused calls changed the criteria: %v", g)
	}

	rm := mustOK(t, tool(t, f.write, "remove_criterion", map[string]any{"work_item": "ALUR-1", "criterion_id": id}))
	if rm["removed"] != true {
		t.Fatalf("remove_criterion = %v", rm)
	}
	if g := f.get(t, "ALUR-1"); g["criteria_total"] != float64(2) || g["criteria_done"] != float64(0) {
		t.Fatalf("after remove = %v", g)
	}
	if c := toolErrCode(tool(t, f.write, "remove_criterion", map[string]any{"work_item": "ALUR-1", "criterion_id": id})); c != "not_found" {
		t.Fatalf("remove twice = %q", c)
	}
}

func TestMCPCreateWithCriteriaAndTemplate(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	base := "/api/v2/workspaces/acme/projects/ALUR/templates"
	if code, r := f.ada.do("POST", base, map[string]any{"name": "Bug report", "title": "Bug: ", "description": "## Steps\n\n1. ", "priority": "high"}, nil); code != 201 {
		t.Fatalf("template = %d %v", code, r)
	}
	_, tp := f.ada.do("POST", base, map[string]any{"name": "Plain", "description": "Template text"}, nil)

	l := items(tool(t, f.read, "list_templates", map[string]any{"project": "ALUR"}))
	if len(l) != 2 || l[0]["name"] != "Bug report" || l[1]["name"] != "Plain" {
		t.Fatalf("list_templates = %v", l)
	}
	if c := toolErrCode(tool(t, f.read, "list_templates", map[string]any{"project": "NOPE"})); c != "not_found" {
		t.Fatalf("unknown project = %q", c)
	}

	// Criteria alone, created with the item.
	w := mustOK(t, tool(t, f.write, "create_work_item", map[string]any{"project": "ALUR", "title": "With checklist", "acceptance_criteria": []any{"a", " b "}}))
	if w["criteria_total"] != float64(2) || w["criteria_done"] != float64(0) {
		t.Fatalf("create with criteria = %v", w)
	}
	if g := f.get(t, w["identifier"].(string)); len(g["acceptance_criteria"].([]any)) != 2 {
		t.Fatalf("stored criteria = %v", g["acceptance_criteria"])
	}
	// A bad criterion creates nothing at all.
	before := len(items(tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR"})))
	if c := toolErrCode(tool(t, f.write, "create_work_item", map[string]any{"project": "ALUR", "title": "Bad", "acceptance_criteria": []any{"ok", ""}})); c != "validation_failed" {
		t.Fatalf("bad criterion = %q", c)
	}
	if after := len(items(tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR"}))); after != before {
		t.Fatalf("a refused create left an item (%d -> %d)", before, after)
	}

	// Template by name: title when none given, text before the description, priority when none given.
	w = mustOK(t, tool(t, f.write, "create_work_item", map[string]any{"project": "ALUR", "template": "bug REPORT", "description": "It crashes"}))
	g := f.get(t, w["identifier"].(string))
	if g["title"] != "Bug: " && g["title"] != "Bug:" || g["priority"] != "high" || g["description"] != "## Steps\n\n1. \n\nIt crashes" {
		t.Fatalf("template by name = %q %v %q", g["title"], g["priority"], g["description"])
	}
	// Given values win; template by id; no description given leaves the template text alone.
	w = mustOK(t, tool(t, f.write, "create_work_item", map[string]any{"project": "ALUR", "template": tp["id"], "title": "Mine", "priority": "low", "acceptance_criteria": []any{"x"}}))
	g = f.get(t, w["identifier"].(string))
	if g["title"] != "Mine" || g["priority"] != "low" || g["description"] != "Template text" || g["criteria_total"] != float64(1) {
		t.Fatalf("template by id = %v", g)
	}
	// Unknown template, a template of another project, and a template that leaves the title empty.
	for name, a := range map[string]map[string]any{
		"unknown":  {"project": "ALUR", "title": "x", "template": "Nope"},
		"foreign":  {"project": "WEB", "title": "x", "template": tp["id"]},
		"no title": {"project": "ALUR", "template": "Plain"},
	} {
		if c := toolErrCode(tool(t, f.write, "create_work_item", a)); c != "validation_failed" {
			t.Fatalf("template %s = %q", name, c)
		}
	}
}
