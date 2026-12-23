package server_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestIntake(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	anon := &person{e: e, client: &http.Client{}}
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"
	p := base + "/projects/A"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'viewer' FROM projects WHERE identifier = 'A'`, gus.id())
	ada.do("POST", p+"/work-items", map[string]any{"title": "Passkeys"}, nil)

	// The feature has to be on.
	if c, _ := ada.do("GET", p+"/intake", nil, nil); c != 422 {
		t.Fatalf("intake off = %d, want 422", c)
	}
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"intake": true}}, nil)

	add := func(who *person, title string) (int, map[string]any) {
		return who.do("POST", p+"/intake", map[string]any{"title": title, "description": "details", "requester_name": "Grace", "requester_email": "grace@example.com"}, nil)
	}
	c, r1 := add(bob, "Dark mode")
	if c != 201 || r1["status"] != "pending" || r1["source"] != "manual" {
		t.Fatalf("add = %d %v", c, r1)
	}
	if c, _ := add(gus, "Nope"); c != 403 {
		t.Errorf("a viewer adds = %d, want 403", c)
	}
	for _, bad := range []map[string]any{{"title": ""}, {"title": "x", "requester_email": "not an email"}, {"title": strings.Repeat("x", 201)}} {
		if c, _ := ada.do("POST", p+"/intake", bad, nil); c != 422 {
			t.Errorf("%.30v = %d, want 422", bad, c)
		}
	}
	_, l := gus.do("GET", p+"/intake", nil, nil)
	if len(l["items"].([]any)) != 1 {
		t.Errorf("a viewer reads the queue: %v", l)
	}

	decide := func(who *person, id string, d map[string]any) (int, map[string]any) {
		return who.do("POST", p+"/intake/"+id+"/decide", d, nil)
	}
	id1 := r1["id"].(string)
	if c, _ := decide(gus, id1, map[string]any{"action": "decline"}); c != 403 {
		t.Errorf("a viewer decides = %d, want 403", c)
	}
	for _, bad := range []map[string]any{{"action": "ponder"}, {"action": "accept", "priority": "huge"}, {"action": "snooze"}, {"action": "snooze", "snooze_until": "2001-01-01T00:00:00Z"}, {"action": "duplicate"}, {"action": "duplicate", "duplicate_of": "B-1"}, {"action": "duplicate", "duplicate_of": "A-99"}} {
		if c, _ := decide(ada, id1, bad); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}

	// Accept: a work item is made, in the project's default state, with the priority and who asked.
	c, acc := decide(bob, id1, map[string]any{"action": "accept", "priority": "high", "comment": "yes"})
	if c != 200 || acc["status"] != "accepted" || acc["work_item"] != "A-2" || acc["decision_note"] != "yes" {
		t.Fatalf("accept = %d %v", c, acc)
	}
	_, wi := ada.do("GET", p+"/work-items/2", nil, nil)
	if wi["title"] != "Dark mode" || wi["priority"] != "high" || !strings.Contains(wi["description"].(string), "Grace grace@example.com") {
		t.Errorf("the work item: %v", wi)
	}
	if c, _ := decide(ada, id1, map[string]any{"action": "decline"}); c != 409 {
		t.Errorf("deciding twice = %d, want 409", c)
	}

	// Decline, duplicate, snooze.
	_, r2 := add(ada, "Passkey login")
	_, r3 := add(ada, "Spam")
	_, r4 := add(ada, "Later")
	if c, d := decide(ada, r3["id"].(string), map[string]any{"action": "decline", "comment": "not for us"}); c != 200 || d["status"] != "declined" || d["work_item"] != nil {
		t.Errorf("decline = %d %v", c, d)
	}
	if c, d := decide(ada, r2["id"].(string), map[string]any{"action": "duplicate", "duplicate_of": "a-1"}); c != 200 || d["status"] != "duplicate" || d["work_item"] != "A-1" {
		t.Errorf("duplicate = %d %v", c, d)
	}
	_, comments := ada.do("GET", p+"/work-items/1/comments", nil, nil)
	if cs, _ := comments["items"].([]any); len(cs) != 1 || !strings.Contains(cs[0].(map[string]any)["body"].(string), "Passkey login") {
		t.Errorf("the duplicate is noted on the work item: %v", comments)
	}
	if c, d := decide(ada, r4["id"].(string), map[string]any{"action": "snooze", "snooze_until": "2099-01-01T00:00:00Z"}); c != 200 || d["snoozed_until"] == nil {
		t.Errorf("snooze = %d %v", c, d)
	}
	view := func(v string) []any {
		_, l := ada.do("GET", p+"/intake?view="+v, nil, nil)
		return l["items"].([]any)
	}
	if len(view("pending")) != 0 || len(view("snoozed")) != 1 || len(view("closed")) != 3 {
		t.Errorf("views: pending %d snoozed %d closed %d", len(view("pending")), len(view("snoozed")), len(view("closed")))
	}
	if c, _ := ada.do("GET", p+"/intake?view=other", nil, nil); c != 422 {
		t.Errorf("a view that is not one = %d", c)
	}
	if c, d := decide(ada, r4["id"].(string), map[string]any{"action": "unsnooze"}); c != 200 || d["snoozed_until"] != nil || len(view("pending")) != 1 {
		t.Errorf("unsnooze = %d %v", c, d)
	}

	// The public form: off until an admin turns it on; the token is its address.
	if c, _ := bob.do("GET", p+"/intake-settings", nil, nil); c != 403 {
		t.Errorf("a member reads the settings = %d, want 403", c)
	}
	if c, _ := bob.do("PUT", p+"/intake-settings", map[string]any{"public_enabled": true}, nil); c != 403 {
		t.Errorf("a member turns the form on = %d, want 403", c)
	}
	_, st := ada.do("GET", p+"/intake-settings", nil, nil)
	if st["public_enabled"] != false {
		t.Errorf("settings before: %v", st)
	}
	c, st = ada.do("PUT", p+"/intake-settings", map[string]any{"public_enabled": false}, nil)
	token := st["token"].(string)
	if c != 200 || len(token) < 20 {
		t.Fatalf("settings = %d %v", c, st)
	}
	pub := "/api/v2/public/intake/" + token
	if c, _ := anon.do("GET", pub, nil, nil); c != 404 {
		t.Errorf("a form that is off = %d, want 404", c)
	}
	ada.do("PUT", p+"/intake-settings", map[string]any{"public_enabled": true}, nil)
	if _, st2 := ada.do("GET", p+"/intake-settings", nil, nil); st2["token"] != token {
		t.Errorf("the token changed without asking")
	}
	if c, f := anon.do("GET", pub, nil, nil); c != 200 || f["project"] != "Alpha" || f["workspace"] != "Acme" {
		t.Errorf("form = %d %v", c, f)
	}
	if c, _ := anon.do("GET", "/api/v2/public/intake/nonsense", nil, nil); c != 404 {
		t.Errorf("a wrong token = %d, want 404", c)
	}
	if c, _ := anon.do("POST", pub, map[string]any{"title": "From the form", "requester_email": "x@y.example"}, nil); c != 201 {
		t.Errorf("submit = %d", c)
	}
	if c, _ := anon.do("POST", pub, map[string]any{"title": "Robot", "website": "http://spam"}, nil); c != 201 {
		t.Errorf("trap = %d", c)
	}
	if c, _ := anon.do("POST", pub, map[string]any{"title": ""}, nil); c != 422 {
		t.Errorf("an empty request = %d, want 422", c)
	}
	got := view("pending")
	if len(got) != 2 || got[0].(map[string]any)["title"] != "From the form" || got[0].(map[string]any)["source"] != "form" {
		t.Errorf("the queue after the form: %v", got)
	}
	if c, d := decide(ada, got[0].(map[string]any)["id"].(string), map[string]any{"action": "accept"}); c != 200 || d["work_item"] != "A-3" {
		t.Errorf("accept without a priority = %d %v", c, d)
	} else if _, w := ada.do("GET", p+"/work-items/3", nil, nil); w["priority"] != "none" {
		t.Errorf("the priority of an accepted request without one: %v", w["priority"])
	}
	// A new address replaces the old one.
	_, st = ada.do("PUT", p+"/intake-settings", map[string]any{"public_enabled": true, "rotate": true}, nil)
	if st["token"] == token {
		t.Error("rotate kept the token")
	}
	if c, _ := anon.do("GET", pub, nil, nil); c != 404 {
		t.Errorf("the old address = %d, want 404", c)
	}
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"intake": false}}, nil)
	if c, _ := anon.do("GET", "/api/v2/public/intake/"+st["token"].(string), nil, nil); c != 404 {
		t.Errorf("a form of a project with intake off = %d, want 404", c)
	}
}
