package server_test

import (
	"reflect"
	"testing"
)

func identifiers(items []any) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.(map[string]any)["identifier"].(string))
	}
	return out
}

func TestMyWorkListsOpenAssignedItemsInVisibleProjectsSoonestFirst(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)

	mine := []string{bob.id()}
	add := func(project, title string, extra map[string]any) {
		t.Helper()
		body := map[string]any{"title": title}
		for k, v := range extra {
			body[k] = v
		}
		if code, r := ada.do("POST", "/api/v2/workspaces/acme/projects/"+project+"/work-items", body, nil); code != 201 {
			t.Fatalf("create %s: %d %v", title, code, r)
		}
	}
	add("ALUR", "Later", map[string]any{"assignees": mine, "due_date": "2026-12-20"})                     // ALUR-1
	add("ALUR", "No date, urgent", map[string]any{"assignees": mine, "priority": "urgent"})               // ALUR-2
	add("ALUR", "Soon", map[string]any{"assignees": mine, "due_date": "2026-12-01"})                      // ALUR-3
	add("ALUR", "Done already", map[string]any{"assignees": mine})                                        // ALUR-4
	add("ALUR", "Not for Bob", map[string]any{"assignees": []string{ada.id()}, "due_date": "2026-11-01"}) // ALUR-5
	add("SEC", "Hidden from Bob", nil)                                                                    // SEC-1
	// Bob was assigned and then lost access to the private project: the API would refuse to assign him now, so it is set up directly.
	sql(`INSERT INTO work_item_assignees (workspace_id, work_item_id, user_id) SELECT w.workspace_id, w.id, $1 FROM work_items w JOIN projects p ON p.id = w.project_id WHERE p.identifier = 'SEC'`, bob.id())

	// ALUR-4 is finished
	_, states := ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/states", nil, nil)
	var done string
	for _, s := range states["items"].([]any) {
		if s.(map[string]any)["state_group"] == "completed" {
			done = s.(map[string]any)["id"].(string)
		}
	}
	if code, r := ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR/work-items/4", map[string]any{"state_id": done}, nil); code != 200 {
		t.Fatalf("complete: %d %v", code, r)
	}

	code, got := bob.do("GET", "/api/v2/workspaces/acme/my-work", nil, nil)
	if code != 200 {
		t.Fatalf("my-work = %d %v", code, got)
	}
	// soonest due first, the undated last; not finished, not someone else's, not in a project Bob cannot see
	if want := []string{"ALUR-3", "ALUR-1", "ALUR-2"}; !reflect.DeepEqual(identifiers(got["items"].([]any)), want) {
		t.Fatalf("Bob's work = %v, want %v", identifiers(got["items"].([]any)), want)
	}
	first := got["items"].([]any)[0].(map[string]any)
	if first["project"] != "ALUR" || first["project_name"] != "Alur" || first["title"] != "Soon" || first["due_date"] != "2026-12-01" || first["state_group"] == "completed" {
		t.Fatalf("an item carries where it lives and when it is due: %v", first)
	}

	// Ada sees her own, including the one in the private project she owns
	_, adas := ada.do("GET", "/api/v2/workspaces/acme/my-work", nil, nil)
	if want := []string{"ALUR-5"}; !reflect.DeepEqual(identifiers(adas["items"].([]any)), want) {
		t.Fatalf("Ada's work = %v, want %v", identifiers(adas["items"].([]any)), want)
	}

	// someone outside the workspace learns nothing
	eve := login("eve@example.com")
	if code, _ := eve.do("GET", "/api/v2/workspaces/acme/my-work", nil, nil); code != 404 {
		t.Fatalf("a stranger gets %d, want 404", code)
	}
}
