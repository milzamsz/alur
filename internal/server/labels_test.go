package server_test

import "testing"

func TestLabelsOverHTTP(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]string{"identifier": "APP", "name": "App"}, nil)
	base := "/api/v2/workspaces/acme/projects/APP"

	code, bug := ada.do("POST", base+"/labels", map[string]string{"name": "bug", "color": "#ef4444"}, nil)
	if code != 201 || bug["name"] != "bug" {
		t.Fatalf("create: %d %v", code, bug)
	}
	id := bug["id"].(string)
	if code, body := ada.do("POST", base+"/labels", map[string]string{"name": "  "}, nil); code != 422 {
		t.Fatalf("an empty name must be refused: %d %v", code, body)
	}

	code, got := ada.do("PATCH", base+"/labels/"+id, map[string]string{"color": "#22c55e"}, nil)
	if code != 200 || got["color"] != "#22c55e" || got["name"] != "bug" {
		t.Fatalf("a partial change keeps the rest: %d %v", code, got)
	}
	code, list := ada.do("GET", base+"/labels", nil, nil)
	if items, _ := list["items"].([]any); code != 200 || len(items) != 1 {
		t.Fatalf("list: %d %v", code, list)
	}

	// put a label on a work item, read it back, then delete the label: the item loses it
	ada.do("POST", base+"/work-items", map[string]any{"title": "Crash on save"}, nil)
	if code, _ := ada.do("PUT", base+"/work-items/1/labels", map[string]any{"label_ids": []string{id}}, nil); code != 200 {
		t.Fatalf("set labels: %d", code)
	}
	if _, on := ada.do("GET", base+"/work-items/1/labels", nil, nil); len(on["label_ids"].([]any)) != 1 {
		t.Fatalf("the label must be on the item: %v", on)
	}
	if code, _ := ada.do("DELETE", base+"/labels/"+id, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if _, on := ada.do("GET", base+"/work-items/1/labels", nil, nil); len(on["label_ids"].([]any)) != 0 {
		t.Fatalf("deleting a label must take it off the items: %v", on)
	}

	bob := login("bob@example.com")
	if code, _ := bob.do("GET", base+"/labels", nil, nil); code != 404 {
		t.Fatalf("a stranger must not learn the project exists: %d", code)
	}
}
