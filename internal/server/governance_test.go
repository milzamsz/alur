package server_test

import (
	"net/http"
	"testing"
)

func TestWorkspaceRules(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus, cat := login("ada@example.com"), login("bob@example.com"), login("gus@example.com"), login("cat@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for _, m := range []struct {
		who  *person
		role string
	}{{bob, "member"}, {gus, "guest"}, {cat, "admin"}} {
		sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, $2 FROM workspaces WHERE slug='acme'`, m.who.id(), m.role)
	}
	base := "/api/v2/workspaces/acme"

	// Defaults, readable by everyone.
	for _, who := range []*person{ada, bob, gus} {
		_, d := who.do("GET", base+"/policies", nil, nil)
		if d["project_creation"] != "members" || d["member_invites"] != "admins" || d["public_intake"] != true {
			t.Fatalf("defaults: %v", d)
		}
	}
	if c, _ := bob.do("PUT", base+"/policies", map[string]any{"project_creation": "admins", "member_invites": "admins", "public_intake": true}, nil); c != 403 {
		t.Errorf("a member changes the rules = %d, want 403", c)
	}
	for _, bad := range []map[string]any{{"project_creation": "everyone", "member_invites": "admins", "public_intake": true}, {"project_creation": "admins", "member_invites": "nobody", "public_intake": true}, {}} {
		if c, _ := ada.do("PUT", base+"/policies", bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}

	// Projects: by default a member starts one, a guest does not.
	project := func(who *person, id string) int {
		c, _ := who.do("POST", base+"/projects", map[string]any{"identifier": id, "name": id}, nil)
		return c
	}
	if c := project(bob, "B1"); c != 201 {
		t.Errorf("a member starts a project by default = %d", c)
	}
	if c := project(gus, "G1"); c != 403 {
		t.Errorf("a guest starts a project = %d, want 403", c)
	}
	if c, d := cat.do("PUT", base+"/policies", map[string]any{"project_creation": "admins", "member_invites": "members", "public_intake": true}, nil); c != 200 || d["project_creation"] != "admins" {
		t.Fatalf("an admin sets the rules = %d %v", c, d)
	}
	if c := project(bob, "B2"); c != 403 {
		t.Errorf("a member starts a project when only admins may = %d, want 403", c)
	}
	if c := project(cat, "C1"); c != 201 {
		t.Errorf("an admin starts a project = %d", c)
	}
	if c := project(ada, "O1"); c != 201 {
		t.Errorf("an owner starts a project = %d", c)
	}

	// Invitations: members may invite members and guests, never admins, and a guest may not at all.
	invite := func(who *person, email, role string) int {
		c, _ := who.do("POST", base+"/invitations", map[string]any{"email": email, "role": role}, nil)
		return c
	}
	if c := invite(bob, "new1@example.com", "member"); c != 201 {
		t.Errorf("a member invites a member when allowed = %d", c)
	}
	if c := invite(bob, "new2@example.com", "admin"); c != 403 {
		t.Errorf("a member invites an admin = %d, want 403", c)
	}
	if c := invite(gus, "new3@example.com", "member"); c != 403 {
		t.Errorf("a guest invites = %d, want 403", c)
	}
	ada.do("PUT", base+"/policies", map[string]any{"project_creation": "members", "member_invites": "admins", "public_intake": false}, nil)
	if c := invite(bob, "new4@example.com", "member"); c != 403 {
		t.Errorf("a member invites when only admins may = %d, want 403", c)
	}
	if c := invite(cat, "new5@example.com", "member"); c != 201 {
		t.Errorf("an admin invites = %d", c)
	}
	if c := project(bob, "B3"); c != 201 {
		t.Errorf("a member starts a project once members may again = %d", c)
	}
}

func TestPublicFormsCanBeSwitchedOffForTheWorkspace(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	anon := &person{e: e, client: &http.Client{}}
	base := "/api/v2/workspaces/acme"
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("PATCH", base+"/projects/A", map[string]any{"features": map[string]bool{"intake": true}}, nil)
	_, st := ada.do("PUT", base+"/projects/A/intake-settings", map[string]any{"public_enabled": true}, nil)
	pub := "/api/v2/public/intake/" + st["token"].(string)
	if c, _ := anon.do("GET", pub, nil, nil); c != 200 {
		t.Fatalf("the form = %d", c)
	}
	ada.do("PUT", base+"/policies", map[string]any{"project_creation": "members", "member_invites": "admins", "public_intake": false}, nil)
	if c, _ := anon.do("GET", pub, nil, nil); c != 404 {
		t.Errorf("a form in a workspace that does not allow them = %d, want 404", c)
	}
	if c, _ := anon.do("POST", pub, map[string]any{"title": "x"}, nil); c != 404 {
		t.Errorf("a request through it = %d, want 404", c)
	}
	if c, _ := ada.do("PUT", base+"/projects/A/intake-settings", map[string]any{"public_enabled": true, "rotate": true}, nil); c != 403 {
		t.Errorf("turning a form on = %d, want 403", c)
	}
	if c, _ := ada.do("PUT", base+"/projects/A/intake-settings", map[string]any{"public_enabled": false}, nil); c != 200 {
		t.Errorf("turning a form off = %d, want 200", c)
	}
}
