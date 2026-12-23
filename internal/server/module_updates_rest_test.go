package server_test

import "testing"

// The same updates over REST: post, list, the workspace feed, and who may see or write them.
func TestModuleUpdatesOverREST(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	for _, p := range [][2]string{{"ALUR", "public"}, {"SEC", "private"}} {
		ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": p[0], "name": p[0], "visibility": p[1]}, nil)
		ada.do("PATCH", "/api/v2/workspaces/acme/projects/"+p[0], map[string]any{"features": map[string]bool{"modules": true}}, nil)
	}
	_, mod := ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/modules", map[string]any{"name": "Phase one"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/SEC/modules", map[string]any{"name": "Hidden"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/modules/" + mod["id"].(string) + "/updates"

	code, u := ada.do("POST", base, map[string]any{"health": "on_track", "body": "Kicked off"}, nil)
	if code != 201 || u["health"] != "on_track" || u["body"] != "Kicked off" || u["project"] != "ALUR" || u["progress"] == nil {
		t.Fatalf("post = %d %v", code, u)
	}
	// the module can also be named
	if code, _ := ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/modules/Phase%20one/updates", map[string]any{"health": "at_risk"}, nil); code != 201 {
		t.Fatalf("post by module name = %d", code)
	}
	if code, r := ada.do("POST", base, map[string]any{"health": "great"}, nil); code != 422 {
		t.Fatalf("a made-up health = %d %v", code, r)
	}

	code, l := ada.do("GET", base, nil, nil)
	items, _ := l["items"].([]any)
	if code != 200 || len(items) != 2 || items[0].(map[string]any)["health"] != "at_risk" {
		t.Fatalf("list, newest first = %d %v", code, l)
	}

	// anyone who can see the project reads; only someone who can edit it writes (a viewer cannot)
	if code, _ := bob.do("GET", base, nil, nil); code != 200 {
		t.Fatalf("Bob reads a public project's updates = %d", code)
	}
	if code, r := ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+bob.id(), map[string]any{"role": "viewer"}, nil); code >= 300 {
		t.Fatalf("make Bob a viewer: %d %v", code, r)
	}
	if code, _ := bob.do("POST", base, map[string]any{"health": "on_track"}, nil); code != 403 {
		t.Fatalf("a viewer posts = %d, want 403", code)
	}
	if code, _ := bob.do("GET", base, nil, nil); code != 200 {
		t.Fatalf("a viewer still reads = %d", code)
	}

	// the feed shows what the caller may see: Bob never sees the private project's module
	ada.do("POST", "/api/v2/workspaces/acme/projects/SEC/modules/Hidden/updates", map[string]any{"health": "off_track", "body": "secret"}, nil)
	_, adas := ada.do("GET", "/api/v2/workspaces/acme/updates", nil, nil)
	if n := len(adas["items"].([]any)); n != 3 {
		t.Fatalf("Ada's feed has %d updates, want 3", n)
	}
	_, bobs := bob.do("GET", "/api/v2/workspaces/acme/updates", nil, nil)
	if n := len(bobs["items"].([]any)); n != 2 {
		t.Fatalf("Bob's feed has %d updates, want 2 (not the private project's)", n)
	}
	if code, _ := bob.do("GET", "/api/v2/workspaces/acme/projects/SEC/modules/Hidden/updates", nil, nil); code != 404 {
		t.Fatalf("Bob reads a private project's updates = %d, want 404", code)
	}
	// a project with the modules feature off says so
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "OFF", "name": "Off"}, nil)
	if code, _ := ada.do("GET", "/api/v2/workspaces/acme/projects/OFF/modules/x/updates", nil, nil); code != 422 {
		t.Fatalf("the feature off = %d, want 422", code)
	}
}
