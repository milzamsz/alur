package server_test

import "testing"

func inviteToken(e *env, email string) string {
	e.mail.mu.Lock()
	defer e.mail.mu.Unlock()
	return e.mail.invites[email]
}

func TestInvitationFlow(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme"

	code, inv := ada.do("POST", base+"/invitations", map[string]any{"email": "Bob@Example.com", "role": "member"}, nil)
	if code != 201 || inv["email"] != "bob@example.com" || inviteToken(e, "bob@example.com") == "" {
		t.Fatalf("invite = %d %v", code, inv)
	}
	_, l := ada.do("GET", base+"/invitations", nil, nil)
	if n := len(l["items"].([]any)); n != 1 {
		t.Fatalf("pending = %d", n)
	}
	first := inviteToken(e, "bob@example.com")

	// Inviting again replaces the old invitation: the first link stops working.
	ada.do("POST", base+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	second := inviteToken(e, "bob@example.com")
	bob := login("bob@example.com")
	if code, _ := bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": first}, nil); code != 422 {
		t.Fatalf("a replaced invitation = %d", code)
	}
	// Someone else's invitation does nothing and is not used up.
	eve := login("eve@example.com")
	if code, _ := eve.do("POST", "/api/v2/invitations/accept", map[string]any{"token": second}, nil); code != 403 {
		t.Fatalf("another person accepting = %d", code)
	}
	if code, _ := (&person{e: e, client: bearer(e, "").client}).do("POST", "/api/v2/invitations/accept", map[string]any{"token": second}, nil); code != 401 {
		t.Fatalf("anonymous accepting = %d", code)
	}
	code, res := bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": second}, nil)
	if code != 200 || res["workspace"] != "acme" {
		t.Fatalf("accept = %d %v", code, res)
	}
	if code, _ := bob.do("GET", base+"/projects", nil, nil); code != 200 {
		t.Fatalf("the new member cannot enter: %d", code)
	}
	// A link works once.
	if code, _ := bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": second}, nil); code != 422 {
		t.Fatalf("a used invitation = %d", code)
	}
	if code, _ := ada.do("POST", base+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil); code != 409 {
		t.Fatalf("inviting a member = %d", code)
	}
	if _, l := ada.do("GET", base+"/invitations", nil, nil); len(l["items"].([]any)) != 0 {
		t.Fatalf("an accepted invitation is still pending: %v", l)
	}
	if code, _ := ada.do("POST", base+"/invitations", map[string]any{"email": "not-an-email", "role": "member"}, nil); code != 422 {
		t.Fatalf("bad email = %d", code)
	}
	if code, _ := ada.do("POST", base+"/invitations", map[string]any{"email": "x@example.com", "role": "owner"}, nil); code != 422 {
		t.Fatalf("inviting an owner = %d", code)
	}
	// Cancelling.
	_, inv2 := ada.do("POST", base+"/invitations", map[string]any{"email": "cy@example.com", "role": "member"}, nil)
	if code, _ := ada.do("DELETE", base+"/invitations/"+inv2["id"].(string), nil, nil); code != 204 {
		t.Fatalf("cancel = %d", code)
	}
	cy := login("cy@example.com")
	if code, _ := cy.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "cy@example.com")}, nil); code != 422 {
		t.Fatalf("a cancelled invitation = %d", code)
	}
}

func TestGuestInvitationsShareOnlyTheNamedProjects(t *testing.T) {
	e, login, _ := setup(t)
	ada, gus := login("ada@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "FS", "name": "Client FS", "visibility": "private"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "PUB", "name": "Public"}, nil)
	ada.do("POST", base+"/projects/FS/work-items", map[string]any{"title": "Client task"}, nil)

	// A guest invitation must name a project, and only a project the inviter administers.
	if code, _ := ada.do("POST", base+"/invitations", map[string]any{"email": "gus@example.com", "role": "guest"}, nil); code != 422 {
		t.Fatalf("guest without a project = %d", code)
	}
	if code, _ := ada.do("POST", base+"/invitations", map[string]any{"email": "gus@example.com", "role": "guest", "projects": []map[string]string{{"project": "NOPE", "role": "viewer"}}}, nil); code != 404 {
		t.Fatalf("a missing project = %d", code)
	}
	if code, _ := ada.do("POST", base+"/invitations", map[string]any{"email": "gus@example.com", "role": "guest", "projects": []map[string]string{{"project": "FS", "role": "god"}}}, nil); code != 422 {
		t.Fatalf("a bad project role = %d", code)
	}
	if code, _ := ada.do("POST", base+"/invitations", map[string]any{"email": "gus@example.com", "role": "guest", "projects": []map[string]string{{"project": "FS", "role": "commenter"}}}, nil); code != 201 {
		t.Fatalf("guest invitation = %d", code)
	}
	if code, _ := gus.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "gus@example.com")}, nil); code != 200 {
		t.Fatalf("accept = %d", code)
	}
	// The guest sees the shared project and nothing else.
	_, l := gus.do("GET", base+"/projects", nil, nil)
	items := l["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["identifier"] != "FS" || items[0].(map[string]any)["role"] != "commenter" {
		t.Fatalf("guest projects = %v", l)
	}
	if code, _ := gus.do("GET", base+"/projects/PUB", nil, nil); code != 404 {
		t.Fatalf("guest reads another project = %d", code)
	}
	if code, _ := gus.do("POST", base+"/projects/FS/work-items/1/comments", map[string]any{"body": "Looks right"}, nil); code != 201 {
		t.Fatalf("guest comments = %d", code)
	}
	if code, _ := gus.do("PATCH", base+"/projects/FS/work-items/1", map[string]any{"title": "x"}, nil); code != 403 {
		t.Fatalf("guest edits = %d", code)
	}
	if code, _ := gus.do("GET", base+"/members", nil, nil); code != 404 {
		t.Fatalf("a guest listed the members = %d", code)
	}
}

func TestOnlyTheRightPeopleManageMembers(t *testing.T) {
	e, login, _ := setup(t)
	ada, bob, cy := login("ada@example.com"), login("bob@example.com"), login("cy@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme"
	join := func(p *person, email, role string) {
		ada.do("POST", base+"/invitations", map[string]any{"email": email, "role": role}, nil)
		if code, _ := p.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, email)}, nil); code != 200 {
			t.Fatalf("%s joining = %d", email, code)
		}
	}
	join(bob, "bob@example.com", "admin")
	join(cy, "cy@example.com", "member")

	// A plain member cannot invite; an admin can invite members but not another admin.
	if code, _ := cy.do("POST", base+"/invitations", map[string]any{"email": "z@example.com", "role": "member"}, nil); code != 403 {
		t.Fatalf("member invites = %d", code)
	}
	if code, _ := bob.do("POST", base+"/invitations", map[string]any{"email": "z@example.com", "role": "member"}, nil); code != 201 {
		t.Fatalf("admin invites a member = %d", code)
	}
	if code, _ := bob.do("POST", base+"/invitations", map[string]any{"email": "y@example.com", "role": "admin"}, nil); code != 403 {
		t.Fatalf("admin invites an admin = %d", code)
	}
	// An admin cannot change or remove the owner, nor make an owner.
	if code, _ := bob.do("PATCH", base+"/members/"+ada.id(), map[string]any{"role": "member"}, nil); code != 403 {
		t.Fatalf("admin demotes the owner = %d", code)
	}
	if code, _ := bob.do("PATCH", base+"/members/"+cy.id(), map[string]any{"role": "owner"}, nil); code != 403 {
		t.Fatalf("admin makes an owner = %d", code)
	}
	if code, _ := bob.do("DELETE", base+"/members/"+ada.id(), nil, nil); code != 403 {
		t.Fatalf("admin removes the owner = %d", code)
	}
	// The last owner cannot step down or leave.
	if code, _ := ada.do("PATCH", base+"/members/"+ada.id(), map[string]any{"role": "member"}, nil); code != 409 {
		t.Fatalf("last owner steps down = %d", code)
	}
	if code, _ := ada.do("DELETE", base+"/members/"+ada.id(), nil, nil); code != 409 {
		t.Fatalf("last owner leaves = %d", code)
	}
	// Once there is a second owner the first may step down.
	ada.do("PATCH", base+"/members/"+bob.id(), map[string]any{"role": "owner"}, nil)
	if code, _ := ada.do("PATCH", base+"/members/"+ada.id(), map[string]any{"role": "member"}, nil); code != 204 {
		t.Fatalf("step down = %d", code)
	}
	if _, l := bob.do("GET", base+"/members", nil, nil); len(l["items"].([]any)) != 3 {
		t.Fatalf("members = %v", l)
	}
}

func TestRemovingAMemberEndsTheirAccess(t *testing.T) {
	e, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "A", "visibility": "private"}, nil)
	ada.do("POST", base+"/invitations", map[string]any{"email": "bob@example.com", "role": "member", "projects": []map[string]string{{"project": "A", "role": "member"}}}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)
	_, tk := bob.do("POST", "/api/v2/tokens", map[string]any{"name": "bot", "workspace": "acme", "scope": "write"}, nil)
	bot := bearer(e, tk["token"].(string))
	if code, _ := bot.do("GET", base+"/projects/A", nil, nil); code != 200 {
		t.Fatalf("the token before removal = %d", code)
	}

	if code, _ := ada.do("DELETE", base+"/members/"+bob.id(), nil, nil); code != 204 {
		t.Fatalf("remove = %d", code)
	}
	if code, _ := bob.do("GET", base+"/projects", nil, nil); code != 404 {
		t.Fatalf("a removed member still enters: %d", code)
	}
	if code, _ := bot.do("GET", base+"/projects/A", nil, nil); code != 401 {
		t.Fatalf("a removed member's token still works: %d", code)
	}
	var grants int
	_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM project_members WHERE user_id = $1`, bob.id()).Scan(&grants)
	if grants != 0 {
		t.Fatalf("project grants left behind: %d", grants)
	}
	// A member may leave on their own.
	ada.do("POST", base+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)
	if code, _ := bob.do("DELETE", base+"/members/"+bob.id(), nil, nil); code != 204 {
		t.Fatalf("leave = %d", code)
	}
	if code, _ := bob.do("GET", base+"/projects", nil, nil); code != 404 {
		t.Fatalf("after leaving = %d", code)
	}
	// Tokens cannot accept invitations.
	ada.do("POST", base+"/invitations", map[string]any{"email": "ada-bot@example.com", "role": "member"}, nil)
	_, at := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "a", "workspace": "acme", "scope": "write"}, nil)
	if code, _ := bearer(e, at["token"].(string)).do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "ada-bot@example.com")}, nil); code != 403 {
		t.Fatalf("a token accepted an invitation = %d", code)
	}
}
