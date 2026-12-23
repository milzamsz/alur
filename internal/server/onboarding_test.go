package server_test

import (
	"sync"
	"testing"
)

func step(p map[string]any, id string) map[string]any {
	for _, s := range p["steps"].([]any) {
		if m := s.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

func TestOnboardingIsCountedFromWhatExists(t *testing.T) {
	e, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	get := func() map[string]any {
		code, p := ada.do("GET", ws+"/onboarding", nil, nil)
		if code != 200 {
			t.Fatalf("onboarding: %d %v", code, p)
		}
		return p
	}

	p := get()
	if p["visible"] != true || p["activated"] != false || step(p, "project")["done"] != false || step(p, "work_items")["need"] != float64(5) || step(p, "colleague")["done"] != false {
		t.Fatalf("a new workspace: %v", p)
	}
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "APP", "name": "App"}, nil)
	if p = get(); step(p, "project")["done"] != true {
		t.Fatalf("a project exists: %v", p)
	}
	for i := 1; i <= 4; i++ {
		ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "item"}, nil)
	}
	if p = get(); step(p, "work_items")["done"] != false || step(p, "work_items")["have"] != float64(4) {
		t.Fatalf("four of five: %v", p)
	}
	ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "item"}, nil)
	if p = get(); step(p, "work_items")["done"] != true || p["activated"] != false {
		t.Fatalf("five items, no colleague yet: %v", p)
	}

	// a guest is sharing, not a colleague; an invitation that was withdrawn is nothing
	ada.do("POST", ws+"/invitations", map[string]any{"email": "gus@example.com", "role": "guest", "projects": []map[string]string{{"project": "APP", "role": "viewer"}}}, nil)
	if p = get(); step(p, "colleague")["done"] != false {
		t.Fatalf("a guest is not a colleague: %v", p)
	}
	_, inv := ada.do("POST", ws+"/invitations", map[string]any{"email": "cy@example.com", "role": "member"}, nil)
	ada.do("DELETE", ws+"/invitations/"+inv["id"].(string), nil, nil)
	if p = get(); step(p, "colleague")["done"] != false {
		t.Fatalf("a withdrawn invitation counted: %v", p)
	}

	// a member cannot see the checklist or put it away
	ada.do("POST", ws+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)
	if _, bp := bob.do("GET", ws+"/onboarding", nil, nil); bp["visible"] != false || len(bp["steps"].([]any)) != 0 {
		t.Fatalf("a member sees the checklist: %v", bp)
	}
	if code, _ := bob.do("POST", ws+"/onboarding/dismiss", nil, nil); code != 403 {
		t.Fatalf("a member dismissing: %d", code)
	}

	// the invitation of a colleague completes it, and the moment is recorded once, however many look at once
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); ada.do("GET", ws+"/onboarding", nil, nil) }()
	}
	wg.Wait()
	p = get()
	if p["activated"] != true || p["activated_at"] == nil || p["visible"] != false {
		t.Fatalf("activated: %v", p)
	}
	first := p["activated_at"]
	if n := rows(t, e, `SELECT count(*) FROM audit_log WHERE action = 'workspace.activated'`); n != 1 {
		t.Fatalf("activation audited %d times", n)
	}
	if n := rows(t, e, `SELECT count(*) FROM workspace_activations`); n != 1 {
		t.Fatalf("activation recorded %d times", n)
	}

	// what was achieved is not undone: archiving the project drops the counts, not the activation
	ada.do("POST", ws+"/projects/APP/archive", nil, nil)
	p = get()
	if p["activated"] != true || p["activated_at"] != first || step(p, "project")["done"] != false || step(p, "work_items")["have"] != float64(0) {
		t.Fatalf("after archiving: %v", p)
	}
}

func TestPuttingTheChecklistAwayIsPerPerson(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "other", "name": "Other"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/invitations", map[string]any{"email": "bob@example.com", "role": "admin"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)
	_ = sql

	if code, _ := ada.do("POST", ws+"/onboarding/dismiss", nil, nil); code != 204 {
		t.Fatalf("dismiss: %d", code)
	}
	if code, _ := ada.do("POST", ws+"/onboarding/dismiss", nil, nil); code != 204 {
		t.Fatalf("dismissing twice is harmless: %d", code)
	}
	if _, p := ada.do("GET", ws+"/onboarding", nil, nil); p["visible"] != false || p["dismissed"] != true {
		t.Fatalf("ada after dismissing: %v", p)
	}
	if _, p := bob.do("GET", ws+"/onboarding", nil, nil); p["visible"] != true || p["dismissed"] != false {
		t.Fatalf("another admin keeps their own checklist: %v", p)
	}
	if _, p := ada.do("GET", "/api/v2/workspaces/other/onboarding", nil, nil); p["visible"] != true {
		t.Fatalf("putting it away in one workspace does not hide another's: %v", p)
	}
	if code, _ := login("eve@example.com").do("GET", ws+"/onboarding", nil, nil); code != 404 {
		t.Fatalf("a stranger: %d", code)
	}
}
