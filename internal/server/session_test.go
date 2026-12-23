package server_test

import "testing"

func TestRenameWorkspaceOverHTTP(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)

	if code, _ := ada.do("PATCH", "/api/v2/workspaces/acme", map[string]string{"name": "Acme Labs"}, nil); code != 204 {
		t.Fatalf("rename: %d", code)
	}
	_, list := ada.do("GET", "/api/v2/workspaces", nil, nil)
	items, _ := list["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["name"] != "Acme Labs" {
		t.Fatalf("the new name must show in the list: %v", list)
	}
	if code, body := ada.do("PATCH", "/api/v2/workspaces/acme", map[string]string{"name": "  "}, nil); code != 422 {
		t.Fatalf("an empty name must be refused: %d %v", code, body)
	}
	bob := login("bob@example.com")
	if code, _ := bob.do("PATCH", "/api/v2/workspaces/acme", map[string]string{"name": "Mine now"}, nil); code != 404 {
		t.Fatalf("a stranger must not even learn the workspace exists: %d", code)
	}
	_, after := ada.do("GET", "/api/v2/workspaces", nil, nil)
	if after["items"].([]any)[0].(map[string]any)["name"] != "Acme Labs" {
		t.Fatalf("a refused rename must change nothing: %v", after)
	}
}

func TestLogoutEndsTheSessionOverHTTP(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	if code, _ := ada.do("GET", "/api/v2/me", nil, nil); code != 200 {
		t.Fatalf("signed in: %d", code)
	}
	if code, _ := ada.do("POST", "/api/v2/auth/logout", nil, nil); code != 204 {
		t.Fatalf("logout: %d", code)
	}
	if code, _ := ada.do("GET", "/api/v2/me", nil, nil); code != 401 {
		t.Fatalf("after logout the session must be gone: %d", code)
	}
}

func TestDeleteWorkspaceOverHTTP(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "keep", "name": "Keep"}, nil)

	if code, _ := ada.do("DELETE", "/api/v2/workspaces/acme", map[string]string{"confirm": "acme"}, nil); code != 422 {
		t.Fatalf("a wrong name must be refused: %d", code)
	}
	bob := login("bob@example.com")
	if code, _ := bob.do("DELETE", "/api/v2/workspaces/acme", map[string]string{"confirm": "Acme"}, nil); code != 404 {
		t.Fatalf("a stranger must not learn the workspace exists: %d", code)
	}
	if code, _ := ada.do("DELETE", "/api/v2/workspaces/acme", map[string]string{"confirm": "Acme"}, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := ada.do("GET", "/api/v2/workspaces/acme/profile", nil, nil); code != 404 {
		t.Fatalf("a deleted workspace must be gone: %d", code)
	}
	_, list := ada.do("GET", "/api/v2/workspaces", nil, nil)
	items, _ := list["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["slug"] != "keep" {
		t.Fatalf("only the other workspace must remain: %v", list)
	}
}
