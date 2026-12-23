package server_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// Work item metadata over MCP: labels, assignees, cycle, modules, estimate and archived are carried out by
// the same services REST uses, resolved by name, e-mail or id, and checked all together before anything is written.

func (f *fixture) label(t *testing.T, project, name string) string {
	t.Helper()
	return mustOK(t, tool(t, f.write, "create_label", map[string]any{"project": project, "name": name}))["id"].(string)
}

func (f *fixture) update(t *testing.T, item string, a map[string]any) map[string]any {
	t.Helper()
	args := map[string]any{"work_item": item}
	for k, v := range a {
		args[k] = v
	}
	return mustOK(t, tool(t, f.write, "update_work_item", args))
}

func (f *fixture) get(t *testing.T, item string) map[string]any {
	t.Helper()
	return mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": item}))
}

func strList(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	sort.Strings(out)
	return out
}

func sorted(l ...string) []string {
	sort.Strings(l)
	return l
}

func TestMCPLabelsReplaceByNameAndIdAndChangeByDelta(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	bug, ui, ops := f.label(t, "ALUR", "Bug"), f.label(t, "ALUR", "ui"), f.label(t, "ALUR", "ops")
	foreign := f.label(t, "WEB", "elsewhere")

	// Created with labels, by name in any case and by id.
	c := f.create(t, "ALUR", "labelled", map[string]any{"labels": []string{"BUG", ui}})
	if got := strList(c["label_ids"]); !sameStrings(got, sorted(bug, ui)) {
		t.Fatalf("created with %v, want %v", got, sorted(bug, ui))
	}
	// labels replaces the list.
	if got := strList(f.update(t, "ALUR-1", map[string]any{"labels": []string{"ops"}})["label_ids"]); !sameStrings(got, []string{ops}) {
		t.Fatalf("replace by name: %v", got)
	}
	if got := strList(f.update(t, "ALUR-1", map[string]any{"labels": []string{bug, ops}})["label_ids"]); !sameStrings(got, sorted(bug, ops)) {
		t.Fatalf("replace by id: %v", got)
	}
	// add_labels keeps the others; remove_labels takes one off and keeps the rest; both can be given together.
	if got := strList(f.update(t, "ALUR-1", map[string]any{"add_labels": []string{"UI"}})["label_ids"]); !sameStrings(got, sorted(bug, ops, ui)) {
		t.Fatalf("add: %v", got)
	}
	if got := strList(f.update(t, "ALUR-1", map[string]any{"remove_labels": []string{"ops"}})["label_ids"]); !sameStrings(got, sorted(bug, ui)) {
		t.Fatalf("remove: %v", got)
	}
	if got := strList(f.update(t, "ALUR-1", map[string]any{"add_labels": []string{"ops"}, "remove_labels": []string{bug}})["label_ids"]); !sameStrings(got, sorted(ui, ops)) {
		t.Fatalf("add and remove: %v", got)
	}
	// Removing a label the item does not have, and adding one it has, change nothing.
	if got := strList(f.update(t, "ALUR-1", map[string]any{"add_labels": []string{"ui"}, "remove_labels": []string{"bug"}})["label_ids"]); !sameStrings(got, sorted(ui, ops)) {
		t.Fatalf("no-op delta: %v", got)
	}
	// Something else changed in the same call does not disturb the labels, and an empty list clears them.
	if v := f.update(t, "ALUR-1", map[string]any{"title": "renamed"}); v["title"] != "renamed" || len(strList(v["label_ids"])) != 2 {
		t.Fatalf("title only: %v", v)
	}

	// Mistakes: replace and delta together, an unknown label, a label of another project (by id and by name).
	for name, a := range map[string]map[string]any{
		"replace with delta":  {"labels": []string{"bug"}, "add_labels": []string{"ui"}},
		"replace with remove": {"labels": []string{"bug"}, "remove_labels": []string{"ui"}},
		"unknown":             {"labels": []string{"bug", "nope"}},
		"unknown to add":      {"add_labels": []string{"nope"}},
		"unknown to remove":   {"remove_labels": []string{"nope"}},
		"foreign by id":       {"labels": []string{foreign}},
		"foreign by name":     {"add_labels": []string{"elsewhere"}},
	} {
		a["title"] = "must not be written"
		args := map[string]any{"work_item": "ALUR-1"}
		for k, v := range a {
			args[k] = v
		}
		r := tool(t, f.write, "update_work_item", args)
		if toolErrCode(r) != "validation_failed" {
			t.Errorf("%s: %v", name, r)
			continue
		}
		bad := fieldsOf(r)
		if len(bad) != 1 && name != "replace with delta" {
			t.Errorf("%s: fields %v", name, bad)
		}
		if got := f.get(t, "ALUR-1"); got["title"] != "renamed" || !sameStrings(strList(got["label_ids"]), sorted(ui, ops)) {
			t.Errorf("%s wrote something: %v", name, got)
		}
	}
	// The error names the label it could not find.
	r := tool(t, f.write, "update_work_item", map[string]any{"work_item": "ALUR-1", "labels": []string{"bug", "Nope"}})
	if msg := fmt.Sprint(fieldsOf(r)["labels"]); !strings.Contains(msg, `"Nope"`) || strings.Contains(msg, `"bug"`) {
		t.Errorf("message = %q", msg)
	}
	// A new item with a bad label is not created.
	if r := tool(t, f.write, "create_work_item", map[string]any{"project": "ALUR", "title": "ghost", "labels": []string{"nope"}}); toolErrCode(r) != "validation_failed" {
		t.Fatalf("create with a bad label: %v", r)
	}
	if r := tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR", "query": "ghost"}); len(idents(r)) != 0 {
		t.Errorf("the item was created anyway: %v", idents(r))
	}
	if got := f.update(t, "ALUR-1", map[string]any{"labels": []string{}})["label_ids"].([]any); len(got) != 0 {
		t.Errorf("clear: %v", got)
	}

	// In a batch each item is resolved by the same rules.
	f.create(t, "ALUR", "second", nil)
	res := results(tool(t, f.write, "update_work_items", map[string]any{"project": "ALUR", "updates": []map[string]any{
		{"work_item": "ALUR-1", "labels": []string{"bug"}},
		{"work_item": "ALUR-2", "add_labels": []string{"nope"}},
	}}))
	if res[0]["ok"] != true || res[1]["ok"] != false {
		t.Fatalf("batch update = %v", res)
	}
	res = results(tool(t, f.write, "create_work_items", map[string]any{"project": "ALUR", "items": []map[string]any{
		{"title": "b1", "labels": []string{"ui"}}, {"title": "b2", "labels": []string{"nope"}},
	}}))
	if res[0]["ok"] != true || res[1]["ok"] != false {
		t.Fatalf("batch create = %v", res)
	}
	if got := strList(f.get(t, "ALUR-3")["label_ids"]); !sameStrings(got, []string{ui}) {
		t.Errorf("batch created labels: %v", got)
	}
}

func TestMCPAssigneesCycleModulesAndEstimate(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	f.ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"cycles": true, "modules": true}}, nil)
	f.ada.do("PATCH", "/api/v2/workspaces/acme/projects/WEB", map[string]any{"features": map[string]bool{"cycles": false, "modules": false}}, nil)
	gus := f.login("gus@example.com")
	f.sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, gus.id())
	f.login("outsider@example.com")
	if code, r := f.ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/estimate", map[string]any{"kind": "sizes"}, nil); code != 200 {
		t.Fatalf("estimate scale: %d %v", code, r)
	}
	_, scale := f.ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/estimate", nil, nil)
	point := map[string]string{} // label -> id
	for _, p := range scale["points"].([]any) {
		p := p.(map[string]any)
		point[p["label"].(string)] = p["id"].(string)
	}
	cy := mustOK(t, tool(t, f.write, "create_cycle", map[string]any{"project": "ALUR", "name": "Sprint 1", "start_date": "2026-01-05", "end_date": "2026-01-18"}))
	mustOK(t, tool(t, f.write, "create_module", map[string]any{"project": "ALUR", "name": "Onboarding"}))
	mo2 := mustOK(t, tool(t, f.write, "create_module", map[string]any{"project": "ALUR", "name": "Billing"}))
	inModule := func(name string) []string {
		return idents(tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR", "module": name}))
	}

	// All of it on create: assignees by e-mail and by id, cycle and modules by name, estimate by label.
	c := f.create(t, "ALUR", "full", map[string]any{
		"assignees": []string{"GUS@example.com", f.ada.id()}, "cycle": "sprint 1", "modules": []string{"onboarding", "Billing"}, "estimate": "m",
	})
	if got := strList(c["assignee_ids"]); !sameStrings(got, sorted(gus.id(), f.ada.id())) {
		t.Errorf("assignees = %v", got)
	}
	if c["cycle_id"] != cy["id"] || c["estimate_point_id"] != point["M"] {
		t.Errorf("cycle/estimate: %v %v", c["cycle_id"], c["estimate_point_id"])
	}
	if !sameStrings(inModule("Onboarding"), []string{"ALUR-1"}) || !sameStrings(inModule("Billing"), []string{"ALUR-1"}) {
		t.Errorf("modules not set")
	}

	// Update: assignees replace, modules replace, cycle by id, estimate by value, then clear what can be cleared.
	u := f.update(t, "ALUR-1", map[string]any{"assignees": []string{"me"}, "modules": []string{mo2["id"].(string)}, "estimate": 5})
	if got := strList(u["assignee_ids"]); !sameStrings(got, []string{f.ada.id()}) {
		t.Errorf("assignees after replace = %v", got)
	}
	if u["estimate_point_id"] != point["L"] {
		t.Errorf("estimate by value 5 = %v, want L", u["estimate_point_id"])
	}
	if len(inModule("Onboarding")) != 0 || !sameStrings(inModule("Billing"), []string{"ALUR-1"}) {
		t.Errorf("modules after replace: %v %v", inModule("Onboarding"), inModule("Billing"))
	}
	if u := f.update(t, "ALUR-1", map[string]any{"estimate": point["XL"], "cycle": cy["id"]}); u["estimate_point_id"] != point["XL"] || u["cycle_id"] != cy["id"] {
		t.Errorf("by id: %v", u)
	}
	for _, clear := range []any{nil, "", "none"} {
		f.update(t, "ALUR-1", map[string]any{"cycle": "Sprint 1"})
		a := map[string]any{"cycle": clear}
		if u := f.update(t, "ALUR-1", a); u["cycle_id"] != nil {
			t.Errorf("cycle %#v did not clear: %v", clear, u["cycle_id"])
		}
	}
	u = f.update(t, "ALUR-1", map[string]any{"estimate": "none", "modules": []string{}, "assignees": []string{}})
	if u["estimate_point_id"] != nil || len(u["assignee_ids"].([]any)) != 0 || len(inModule("Billing")) != 0 {
		t.Errorf("cleared: %v", u)
	}

	// Mistakes are named and nothing is written, not even the title in the same call.
	f.update(t, "ALUR-1", map[string]any{"assignees": []string{"GUS@example.com"}, "estimate": "S", "title": "before"})
	for name, c := range map[string]struct {
		args  map[string]any
		field string
	}{
		"unknown e-mail":          {map[string]any{"assignees": []string{"nobody@example.com"}}, "assignees"},
		"not in the workspace":    {map[string]any{"assignees": []string{"outsider@example.com"}}, "assignees"},
		"one good, one bad":       {map[string]any{"assignees": []string{"ada@example.com", "nobody@example.com"}}, "assignees"},
		"unknown cycle":           {map[string]any{"cycle": "Sprint 9"}, "cycle"},
		"unknown module":          {map[string]any{"modules": []string{"Onboarding", "Nope"}}, "modules"},
		"a size that is not one":  {map[string]any{"estimate": "XXL"}, "estimate"},
		"a value that is not one": {map[string]any{"estimate": 99}, "estimate"},
	} {
		args := map[string]any{"work_item": "ALUR-1", "title": "after", "priority": "urgent"}
		for k, v := range c.args {
			args[k] = v
		}
		r := tool(t, f.write, "update_work_item", args)
		if toolErrCode(r) != "validation_failed" || fieldsOf(r)[c.field] == nil {
			t.Errorf("%s: %v", name, r)
			continue
		}
		got := f.get(t, "ALUR-1")
		if got["title"] != "before" || got["priority"] != "none" || got["estimate_point_id"] != point["S"] || !sameStrings(strList(got["assignee_ids"]), []string{gus.id()}) {
			t.Errorf("%s wrote something: %v", name, got)
		}
	}
	if r := tool(t, f.write, "create_work_item", map[string]any{"project": "ALUR", "title": "ghost", "assignees": []string{"nobody@example.com"}}); toolErrCode(r) != "validation_failed" {
		t.Errorf("create with a bad assignee: %v", r)
	}
	// A project that has cycles, modules or estimates turned off says so instead of failing half way.
	f.create(t, "WEB", "plain", nil)
	for name, c := range map[string]struct {
		args  map[string]any
		field string
	}{
		"cycles off":    {map[string]any{"cycle": "Sprint 1"}, "cycle"},
		"modules off":   {map[string]any{"modules": []string{"x"}}, "modules"},
		"estimates off": {map[string]any{"estimate": "M"}, "estimate"},
	} {
		args := map[string]any{"work_item": "WEB-1", "title": "no"}
		for k, v := range c.args {
			args[k] = v
		}
		if r := tool(t, f.write, "update_work_item", args); toolErrCode(r) != "validation_failed" || fieldsOf(r)[c.field] == nil {
			t.Errorf("%s: %v", name, r)
		}
	}
	if got := f.get(t, "WEB-1"); got["title"] != "plain" {
		t.Errorf("title written: %v", got["title"])
	}
}

func TestMCPArchiveAndRestoreThroughUpdate(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.create(t, "ALUR", "keep", nil)
	f.create(t, "ALUR", "shelve", nil)

	u := f.update(t, "ALUR-2", map[string]any{"archived": true})
	if u["archived_at"] == nil {
		t.Fatalf("not archived: %v", u)
	}
	if got := idents(tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR"})); !sameStrings(got, []string{"ALUR-1"}) {
		t.Errorf("an archived item is still listed: %v", got)
	}
	if f.get(t, "ALUR-2")["archived_at"] == nil {
		t.Errorf("get does not show it archived")
	}
	// An archived item can still be edited, and restored in the same call.
	if u := f.update(t, "ALUR-2", map[string]any{"title": "shelved", "archived": false}); u["archived_at"] != nil || u["title"] != "shelved" {
		t.Errorf("restore: %v", u)
	}
	if got := idents(tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR"})); len(got) != 2 {
		t.Errorf("not listed again: %v", got)
	}
	// Restoring what is not archived, and archiving twice, are harmless; a bad value elsewhere stops the archive.
	f.update(t, "ALUR-1", map[string]any{"archived": false})
	if r := tool(t, f.write, "update_work_item", map[string]any{"work_item": "ALUR-1", "archived": true, "labels": []string{"nope"}}); toolErrCode(r) != "validation_failed" {
		t.Fatalf("%v", r)
	}
	if f.get(t, "ALUR-1")["archived_at"] != nil {
		t.Errorf("archived although the call was refused")
	}
	res := results(tool(t, f.write, "update_work_items", map[string]any{"project": "ALUR", "updates": []map[string]any{{"work_item": "ALUR-1", "archived": true}}}))
	if res[0]["ok"] != true || f.get(t, "ALUR-1")["archived_at"] == nil {
		t.Errorf("batch archive: %v", res)
	}
}

func TestMCPMetadataWritesNeedTheWriteScope(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.label(t, "ALUR", "bug")
	f.create(t, "ALUR", "x", nil)
	for _, a := range []map[string]any{
		{"labels": []string{"bug"}}, {"add_labels": []string{"bug"}}, {"assignees": []string{"me"}},
		{"archived": true}, {"cycle": "none"}, {"modules": []string{}}, {"estimate": "none"},
	} {
		a["work_item"] = "ALUR-1"
		if code := toolErrCode(tool(t, f.read, "update_work_item", a)); code != "insufficient_scope" {
			t.Errorf("%v with a read token = %q", a, code)
		}
	}
	if code := toolErrCode(tool(t, f.read, "create_work_item", map[string]any{"project": "ALUR", "title": "y", "labels": []string{"bug"}})); code != "insufficient_scope" {
		t.Errorf("create with a read token = %q", code)
	}
	got := f.get(t, "ALUR-1")
	if len(got["label_ids"].([]any)) != 0 || got["archived_at"] != nil || len(got["assignee_ids"].([]any)) != 0 {
		t.Errorf("the item changed: %v", got)
	}
}

// ---- child progress ----

func TestSubItemProgressCountsDirectChildrenOnly(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.create(t, "ALUR", "parent", map[string]any{"state": "Done"}) // its own state plays no part
	f.create(t, "ALUR", "lone", nil)
	kids := []struct{ title, state string }{
		{"done 1", "Done"}, {"started", "In Progress"}, {"cancelled", "Cancelled"}, {"done but archived", "Done"}, {"backlog", "Backlog"}, {"done 2", "Done"},
	}
	for _, k := range kids {
		f.create(t, "ALUR", k.title, map[string]any{"parent": "ALUR-1", "state": k.state})
	}
	f.create(t, "ALUR", "grandchild", map[string]any{"parent": "ALUR-4", "state": "Done"}) // child of "started": not counted for ALUR-1
	f.update(t, "ALUR-6", map[string]any{"archived": true})                                // "done but archived" is not counted

	check := func(what string, v map[string]any, total, done float64) {
		t.Helper()
		if v["sub_items_total"] != total || v["sub_items_done"] != done {
			t.Errorf("%s: %v done of %v, want %v of %v", what, v["sub_items_done"], v["sub_items_total"], done, total)
		}
	}
	// Children: done 1, started, backlog, done 2 count (4); cancelled and archived do not; two are completed.
	check("get_work_item", f.get(t, "ALUR-1"), 4, 2)
	check("a leaf", f.get(t, "ALUR-2"), 0, 0)
	check("a child with a child", f.get(t, "ALUR-4"), 1, 1)
	if f.get(t, "ALUR-1")["state_group"] != "completed" {
		t.Errorf("the parent's state changed")
	}
	byID := map[string]map[string]any{}
	for _, it := range items(tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR"})) {
		byID[it["identifier"].(string)] = it
	}
	check("list_work_items", byID["ALUR-1"], 4, 2)
	check("list_work_items leaf", byID["ALUR-2"], 0, 0)
	// The sub-items of get_work_item carry their own progress.
	for _, s := range f.get(t, "ALUR-1")["sub_items"].([]any) {
		if s := s.(map[string]any); s["identifier"] == "ALUR-4" {
			check("sub_items entry", s, 1, 1)
		}
	}
	// Moving the last counted children out of the way changes the numbers with them.
	f.update(t, "ALUR-4", map[string]any{"state": "Done"})
	check("after a child is completed", f.get(t, "ALUR-1"), 4, 3)
	f.update(t, "ALUR-7", map[string]any{"state": "Cancelled"})
	check("after a child is cancelled", f.get(t, "ALUR-1"), 3, 3)

	// The REST API says the same, in the list, in one item and after a change.
	code, list := f.ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/work-items", nil, nil)
	if code != 200 {
		t.Fatalf("list: %d", code)
	}
	for _, it := range list["items"].([]any) {
		if it := it.(map[string]any); it["identifier"] == "ALUR-1" {
			check("REST list", it, 3, 3)
		}
		if it := it.(map[string]any); it["identifier"] == "ALUR-2" {
			check("REST list leaf", it, 0, 0)
		}
	}
	_, one := f.ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/work-items/1", nil, nil)
	check("REST get", one, 3, 3)
	_, patched := f.ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR/work-items/1", map[string]any{"title": "parent!"}, nil)
	check("REST patch", patched, 3, 3)
}

func TestSubItemProgressOfManyParentsInOneList(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	// 120 parents; parent n has n%7 children, of which n%3 (at most the number of children) are completed, and one
	// archived and one cancelled child that must not count.
	f.sql(`INSERT INTO work_items (id, workspace_id, project_id, sequence, title, state_id, created_by)
		SELECT gen_random_uuid(), p.workspace_id, p.id, g, 'Parent ' || g, s.id, $1
		FROM projects p JOIN states s ON s.project_id = p.id AND s.is_default
		CROSS JOIN generate_series(1, 120) g WHERE p.identifier = 'ALUR'`, f.ada.id())
	f.sql(`INSERT INTO work_items (id, workspace_id, project_id, sequence, title, state_id, created_by, parent_id, archived_at)
		SELECT gen_random_uuid(), p.workspace_id, p.id, 1000 + par.sequence * 10, 'Archived child', done.id, $1, par.id, now()
		FROM projects p JOIN work_items par ON par.project_id = p.id JOIN states done ON done.project_id = p.id AND done.name = 'Done'
		WHERE p.identifier = 'ALUR' AND par.sequence <= 120`, f.ada.id())
	f.sql(`INSERT INTO work_items (id, workspace_id, project_id, sequence, title, state_id, created_by, parent_id)
		SELECT gen_random_uuid(), p.workspace_id, p.id, 1000 + par.sequence * 10 + 1, 'Cancelled child', c.id, $1, par.id
		FROM projects p JOIN work_items par ON par.project_id = p.id JOIN states c ON c.project_id = p.id AND c.name = 'Cancelled'
		WHERE p.identifier = 'ALUR' AND par.sequence <= 120`, f.ada.id())
	f.sql(`INSERT INTO work_items (id, workspace_id, project_id, sequence, title, state_id, created_by, parent_id)
		SELECT gen_random_uuid(), p.workspace_id, p.id, 1000 + par.sequence * 10 + 2 + k, 'Child', CASE WHEN k < par.sequence % 3 THEN done.id ELSE s.id END, $1, par.id
		FROM projects p
		JOIN work_items par ON par.project_id = p.id AND par.sequence <= 120
		JOIN states done ON done.project_id = p.id AND done.name = 'Done'
		JOIN states s ON s.project_id = p.id AND s.is_default
		CROSS JOIN generate_series(0, 6) k
		WHERE p.identifier = 'ALUR' AND k < par.sequence % 7`, f.ada.id())
	f.sql(`UPDATE projects SET item_sequence = 2300 WHERE identifier = 'ALUR'`)

	seen := 0
	for _, via := range []string{"mcp", "rest"} {
		var list []map[string]any
		if via == "mcp" {
			for offset := 0; ; {
				r := tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR", "limit": 200, "offset": offset})
				page := items(r)
				list = append(list, page...)
				if structured(r)["has_more"] != true {
					break
				}
				offset += len(page)
			}
		} else {
			path := "/api/v2/workspaces/acme/projects/ALUR/work-items?limit=200"
			for cursor := ""; ; {
				_, body := f.ada.do("GET", path+cursor, nil, nil)
				for _, it := range body["items"].([]any) {
					list = append(list, it.(map[string]any))
				}
				next, _ := body["next_cursor"].(string)
				if next == "" {
					break
				}
				cursor = "&cursor=" + next
			}
		}
		if len(list) < 500 {
			t.Fatalf("%s: only %d items listed", via, len(list))
		}
		for _, it := range list {
			seq := int(it["sequence"].(float64))
			if seq > 120 {
				continue
			}
			wantTotal := seq % 7
			wantDone := seq % 3
			if wantDone > wantTotal {
				wantDone = wantTotal
			}
			if it["sub_items_total"] != float64(wantTotal) || it["sub_items_done"] != float64(wantDone) {
				t.Errorf("%s: %v has %v of %v, want %d of %d", via, it["identifier"], it["sub_items_done"], it["sub_items_total"], wantDone, wantTotal)
			}
			seen++
		}
	}
	if seen != 240 {
		t.Fatalf("only %d parents were on the pages", seen)
	}
}
