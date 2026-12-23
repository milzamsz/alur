package server_test

import "testing"

func TestStatesOverHTTP(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]string{"identifier": "APP", "name": "App"}, nil)
	base := "/api/v2/workspaces/acme/projects/APP/states"

	code, st := ada.do("POST", base, map[string]any{"name": "In Review", "state_group": "started", "color": "#6366f1"}, nil)
	if code != 201 || st["name"] != "In Review" || st["is_default"] != false {
		t.Fatalf("create: %d %v", code, st)
	}
	id := st["id"].(string)

	if code, body := ada.do("POST", base, map[string]any{"name": "Odd", "state_group": "sideways", "color": "#000000"}, nil); code != 422 {
		t.Fatalf("an unknown group must be refused: %d %v", code, body)
	}
	code, st = ada.do("PATCH", base+"/"+id, map[string]any{"color": "#22c55e"}, nil)
	if code != 200 || st["color"] != "#22c55e" || st["name"] != "In Review" {
		t.Fatalf("a partial change keeps the rest: %d %v", code, st)
	}

	_, list := ada.do("GET", base, nil, nil)
	var defaultID string
	for _, it := range list["items"].([]any) {
		if m := it.(map[string]any); m["is_default"] == true {
			defaultID = m["id"].(string)
		}
	}
	if code, body := ada.do("DELETE", base+"/"+defaultID, nil, nil); code != 409 {
		t.Fatalf("the default state must not be deletable: %d %v", code, body)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("deleting twice: %d", code)
	}

	bob := login("bob@example.com")
	if code, _ := bob.do("POST", base, map[string]any{"name": "Mine", "state_group": "started", "color": "#000000"}, nil); code != 404 {
		t.Fatalf("a stranger must not learn the project exists: %d", code)
	}
}
