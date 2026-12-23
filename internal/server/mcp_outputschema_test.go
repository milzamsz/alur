package server_test

import (
	"encoding/json"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
)

// What a tool advertises as its output schema is what it returns. The check uses the SDK's own JSON schema
// library, not the validator the server runs, so the two cannot agree on a mistake.
func TestMCPResultsMatchTheAdvertisedOutputSchemas(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	f.ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"cycles": true, "modules": true}}, nil)
	tools := toolList(t, f.write)

	// The tools described so far; a tool is added here when its schema is.
	described := []string{"add_criteria", "list_templates", "remove_criterion", "update_criterion", "create_work_item", "create_work_items", "get_project", "get_work_item", "get_workspace", "link_page", "list_page_backlinks", "list_projects", "list_work_item_pages", "list_work_items", "list_workspaces", "unlink_page", "propose_plan", "get_proposal", "get_attention", "update_work_item", "update_work_items", "whoami"}
	var have []string
	for name, m := range tools {
		if m["outputSchema"] != nil {
			have = append(have, name)
		}
	}
	if len(have) != len(described) {
		t.Errorf("tools with an output schema: %v, want %v", sortedStrings(have), described)
	}
	check := func(name string, r map[string]any) {
		t.Helper()
		if r["isError"] == true {
			t.Fatalf("%s: %v", name, r)
		}
		raw, err := json.Marshal(tools[name]["outputSchema"])
		if err != nil {
			t.Fatal(err)
		}
		var s jsonschema.Schema
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatalf("%s: output schema: %v", name, err)
		}
		rs, err := s.Resolve(nil)
		if err != nil {
			t.Fatalf("%s: output schema: %v", name, err)
		}
		if err := rs.Validate(r["structuredContent"]); err != nil {
			t.Errorf("%s: %v\n%v", name, err, r["structuredContent"])
		}
		// The text content carries the same JSON.
		var again any
		if err := json.Unmarshal([]byte(r["content"].([]any)[1].(map[string]any)["text"].(string)), &again); err != nil {
			t.Errorf("%s: text content is not JSON: %v", name, err)
		}
	}

	a := f.create(t, "ALUR", "one", map[string]any{"description": "d", "due_date": "2026-12-24", "state": "In Progress"})
	f.create(t, "ALUR", "two", map[string]any{"parent": "ALUR-1"})
	tool(t, f.write, "add_comment", map[string]any{"work_item": "ALUR-1", "body": "hi"})
	tool(t, f.write, "add_relation", map[string]any{"work_item": "ALUR-1", "other": "ALUR-2", "type": "blocks"})
	tool(t, f.write, "create_cycle", map[string]any{"project": "ALUR", "name": "S1", "start_date": "2026-01-05", "end_date": "2026-01-18"})
	tool(t, f.write, "create_module", map[string]any{"project": "ALUR", "name": "M1"})
	tool(t, f.write, "create_label", map[string]any{"project": "ALUR", "name": "bug"})

	check("whoami", tool(t, f.read, "whoami", nil))
	check("list_workspaces", tool(t, f.read, "list_workspaces", nil))
	check("get_workspace", tool(t, f.read, "get_workspace", nil))
	check("list_projects", tool(t, f.read, "list_projects", nil))
	check("get_project", tool(t, f.read, "get_project", map[string]any{"project": "ALUR"}))
	check("get_project", tool(t, f.read, "get_project", map[string]any{"project": "WEB"}))
	check("create_work_item", tool(t, f.write, "create_work_item", map[string]any{"project": "WEB", "title": "three"}))
	check("update_work_item", tool(t, f.write, "update_work_item", map[string]any{"work_item": a["id"], "state": "Done", "due_date": "none"}))
	check("get_work_item", tool(t, f.read, "get_work_item", map[string]any{"work_item": "ALUR-1"}))
	check("get_work_item", tool(t, f.read, "get_work_item", map[string]any{"work_item": "WEB-1"}))
	check("list_work_items", tool(t, f.read, "list_work_items", nil))
	check("list_work_items", tool(t, f.read, "list_work_items", map[string]any{"items": []string{"ALUR-1", "NOPE-1"}}))
	check("list_work_items", tool(t, f.read, "list_work_items", map[string]any{"offset": 99}))
	check("add_criteria", tool(t, f.write, "add_criteria", map[string]any{"work_item": "ALUR-1", "items": []any{"one", "two"}}))
	check("get_work_item", tool(t, f.read, "get_work_item", map[string]any{"work_item": "ALUR-1"}))
	_, cr := f.ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/work-items/1/criteria", nil, nil)
	cid := cr["items"].([]any)[0].(map[string]any)["id"]
	check("update_criterion", tool(t, f.write, "update_criterion", map[string]any{"work_item": "ALUR-1", "criterion_id": cid, "done": true}))
	check("remove_criterion", tool(t, f.write, "remove_criterion", map[string]any{"work_item": "ALUR-1", "criterion_id": cid}))
	check("list_templates", tool(t, f.read, "list_templates", map[string]any{"project": "ALUR"}))
	f.ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/templates/starter", nil, nil)
	check("list_templates", tool(t, f.read, "list_templates", map[string]any{"project": "ALUR"}))
	check("get_attention", tool(t, f.read, "get_attention", map[string]any{"project": "ALUR"}))
	pr := tool(t, f.write, "propose_plan", map[string]any{"project": "ALUR", "title": "Plan", "operations": []any{
		map[string]any{"ref": "a", "kind": "create_work_item", "title": "New"},
		map[string]any{"ref": "b", "kind": "update_work_item", "target": "ALUR-1", "priority": "high"},
	}})
	check("propose_plan", pr)
	check("get_proposal", tool(t, f.read, "get_proposal", map[string]any{"proposal_id": structured(pr)["proposal_id"]}))
	check("create_work_items", tool(t, f.write, "create_work_items", map[string]any{"project": "WEB", "items": []any{map[string]any{"title": "ok"}, map[string]any{"title": "bad", "priority": "asap"}}}))
	check("update_work_items", tool(t, f.write, "update_work_items", map[string]any{"project": "WEB", "updates": []any{map[string]any{"work_item": "WEB-1", "priority": "low"}, map[string]any{"work_item": "WEB-77"}}}))
}

func sortedStrings(l []string) []string {
	out := append([]string(nil), l...)
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}
