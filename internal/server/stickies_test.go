package server_test

import (
	"net/url"
	"strings"
	"testing"
)

func TestStickiesArePrivateAndLimited(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "beta", "name": "Beta"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme/stickies"

	code, s := ada.do("POST", base, map[string]any{"body": "- [ ] call Cy\n**urgent**"}, nil)
	if code != 201 || s["color"] != "yellow" || s["body"] != "- [ ] call Cy\n**urgent**" {
		t.Fatalf("create = %d %v", code, s)
	}
	id := s["id"].(string)
	ada.do("POST", base, map[string]any{"body": "50% off_sale", "color": "blue"}, nil)

	// newest first; search is a plain substring (the % and _ of the search are not wildcards)
	_, l := ada.do("GET", base, nil, nil)
	if items := l["items"].([]any); len(items) != 2 || items[0].(map[string]any)["color"] != "blue" {
		t.Fatalf("list = %v", l)
	}
	for q, want := range map[string]int{"cy": 1, "URGENT": 1, "50%": 1, "off_s": 1, "%": 1, "_": 1, "nothing": 0, "50_": 0} {
		if _, r := ada.do("GET", base+"?q="+url.QueryEscape(q), nil, nil); len(r["items"].([]any)) != want {
			t.Errorf("search %q found %d, want %d", q, len(r["items"].([]any)), want)
		}
	}

	// only what is sent changes
	if code, r := ada.do("PATCH", base+"/"+id, map[string]any{"color": "teal"}, nil); code != 200 || r["color"] != "teal" || r["body"] != "- [ ] call Cy\n**urgent**" {
		t.Fatalf("recolour = %d %v", code, r)
	}
	if code, r := ada.do("PATCH", base+"/"+id, map[string]any{"body": "- [x] call Cy"}, nil); code != 200 || r["color"] != "teal" || r["body"] != "- [x] call Cy" {
		t.Fatalf("rewrite = %d %v", code, r)
	}
	// a body can be emptied
	if code, r := ada.do("PATCH", base+"/"+id, map[string]any{"body": ""}, nil); code != 200 || r["body"] != "" {
		t.Fatalf("empty = %d %v", code, r)
	}

	// private: to Bob they do not exist, in the list or by id; and another workspace has its own
	if _, bl := bob.do("GET", base, nil, nil); len(bl["items"].([]any)) != 0 {
		t.Fatalf("Bob sees Ada's stickies: %v", bl)
	}
	if code, _ := bob.do("PATCH", base+"/"+id, map[string]any{"body": "mine"}, nil); code != 404 {
		t.Fatalf("Bob changed Ada's sticky = %d", code)
	}
	if code, _ := bob.do("DELETE", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("Bob deleted Ada's sticky = %d", code)
	}
	if _, o := ada.do("GET", "/api/v2/workspaces/beta/stickies", nil, nil); len(o["items"].([]any)) != 0 {
		t.Fatalf("another workspace shares the stickies: %v", o)
	}

	// limits
	if code, _ := ada.do("POST", base, map[string]any{"body": strings.Repeat("x", 10001)}, nil); code != 422 {
		t.Errorf("a long body = %d, want 422", code)
	}
	if code, _ := ada.do("POST", base, map[string]any{"color": "chartreuse"}, nil); code != 422 {
		t.Errorf("a made-up colour = %d, want 422", code)
	}
	if code, _ := ada.do("GET", base+"?q="+strings.Repeat("a", 101), nil, nil); code != 422 {
		t.Errorf("a long search = %d, want 422", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("delete twice = %d, want 404", code)
	}
}

func TestAStickyCountIsCapped(t *testing.T) {
	_, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO stickies (id, workspace_id, owner_id) SELECT gen_random_uuid(), w.id, $1 FROM workspaces w, generate_series(1, 200) WHERE w.slug = 'acme'`, ada.id())
	if code, r := ada.do("POST", "/api/v2/workspaces/acme/stickies", map[string]any{"body": "one too many"}, nil); code != 409 {
		t.Fatalf("the 201st sticky = %d %v, want 409", code, r)
	}
}
