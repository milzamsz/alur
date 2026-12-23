package server_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/notify"
	"alur.work/v2/internal/platform/outbox"
)

func withDelivery(t *testing.T) {
	t.Helper()
	busHandlers = func(p *pgxpool.Pool) map[string][]outbox.Handler { return notify.Handlers(p) }
	t.Cleanup(func() { busHandlers = nil })
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func inbox(p *person) (items []any, unread float64) {
	_, l := p.do("GET", "/api/v2/workspaces/acme/notifications", nil, nil)
	items, _ = l["items"].([]any)
	unread, _ = l["unread"].(float64)
	return
}

func TestCommentsAndAssignmentsReachTheRightPeople(t *testing.T) {
	withDelivery(t)
	_, login, sql := setup(t)
	ada, bob, eve := login("ada@example.com"), login("bob@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, eve.id())
	p := "/api/v2/workspaces/acme/projects/A"
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	ada.do("POST", p+"/work-items", map[string]any{"title": "Ship it"}, nil)

	// Assigning bob tells bob, and nobody else.
	ada.do("PATCH", p+"/work-items/1", map[string]any{"assignees": []string{bob.id()}}, nil)
	eventually(t, "bob's assignment", func() bool { i, _ := inbox(bob); return len(i) == 1 })
	first := func(p *person) map[string]any { i, _ := inbox(p); return i[0].(map[string]any) }
	if n := first(bob); n["kind"] != "assigned" || n["identifier"] != "A-1" || n["actor_email"] != "ada@example.com" {
		t.Fatalf("bob's notification = %v", n)
	}
	if i, _ := inbox(ada); len(i) != 0 {
		t.Fatalf("the person who acted was notified: %v", i)
	}
	// Re-saving the same assignees is not a new assignment.
	ada.do("PATCH", p+"/work-items/1", map[string]any{"assignees": []string{bob.id()}}, nil)

	// Bob comments: the creator (ada) hears about it, bob (the author) does not, eve (not involved) does not.
	bob.do("POST", p+"/work-items/1/comments", map[string]any{"body": "On it"}, nil)
	eventually(t, "ada's comment notice", func() bool { i, _ := inbox(ada); return len(i) == 1 })
	if n := first(ada); n["kind"] != "comment" || n["actor_email"] != "bob@example.com" {
		t.Fatalf("ada's notification = %v", n)
	}
	time.Sleep(500 * time.Millisecond)
	if i, _ := inbox(bob); len(i) != 1 {
		t.Fatalf("bob (author and assignee) has %d notifications, want only the assignment", len(i))
	}
	if i, _ := inbox(eve); len(i) != 0 {
		t.Fatalf("an uninvolved person was notified: %v", i)
	}

	// Reading: one by one, then all; and nobody can touch another person's inbox.
	_, un := inbox(ada)
	if un != 1 {
		t.Fatalf("unread = %v", un)
	}
	id := first(ada)["id"].(string)
	if code, _ := bob.do("POST", "/api/v2/workspaces/acme/notifications/"+id+"/read", nil, nil); code != 404 {
		t.Fatalf("reading someone else's notification = %d", code)
	}
	if code, _ := ada.do("POST", "/api/v2/workspaces/acme/notifications/"+id+"/read", nil, nil); code != 204 {
		t.Fatalf("mark read = %d", code)
	}
	if _, un := inbox(ada); un != 0 {
		t.Fatalf("unread after reading = %v", un)
	}
	if code, _ := bob.do("POST", "/api/v2/workspaces/acme/notifications/read-all", nil, nil); code != 204 {
		t.Fatalf("read-all = %d", code)
	}
	if _, un := inbox(bob); un != 0 {
		t.Fatalf("bob unread after read-all = %v", un)
	}
	if _, l := bob.do("GET", "/api/v2/workspaces/acme/notifications?unread=true", nil, nil); len(l["items"].([]any)) != 0 {
		t.Fatalf("unread filter = %v", l)
	}
}

func TestNobodyIsNotifiedAboutAProjectTheyCannotSee(t *testing.T) {
	withDelivery(t)
	_, login, sql := setup(t)
	ada, bob, eve := login("ada@example.com"), login("bob@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, eve.id())
	p := "/api/v2/workspaces/acme/projects/A"
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	ada.do("POST", p+"/work-items", map[string]any{"title": "Was public"}, nil)
	ada.do("PATCH", p+"/work-items/1", map[string]any{"assignees": []string{bob.id(), eve.id()}}, nil)
	eventually(t, "both assignments", func() bool { a, _ := inbox(bob); b, _ := inbox(eve); return len(a) == 1 && len(b) == 1 })

	// The project turns private; only eve is let back in. A new comment reaches eve but not bob.
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/A", map[string]any{"visibility": "private"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/A/members/"+eve.id(), map[string]any{"role": "member"}, nil)
	ada.do("POST", p+"/work-items", map[string]any{"title": "Second"}, nil)
	_, tk := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "t", "workspace": "acme", "scope": "write"}, nil)
	_ = tk
	eve.do("POST", p+"/work-items/1/comments", map[string]any{"body": "first"}, nil)
	eventually(t, "ada's notice of eve's comment", func() bool { i, _ := inbox(ada); return len(i) >= 1 })
	// ada, the item's creator, comments: eve (assignee, has access) is told, bob (assignee, lost access) is not.
	ada.do("POST", p+"/work-items/1/comments", map[string]any{"body": "update"}, nil)
	eventually(t, "eve's comment notice", func() bool { i, _ := inbox(eve); return len(i) == 2 })
	time.Sleep(500 * time.Millisecond)
	if i, _ := inbox(bob); len(i) != 1 {
		t.Fatalf("bob was notified about a project he can no longer see: %d notifications", len(i))
	}
}

func TestDeliveringTheSameEventTwiceAddsNothing(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	_, it := ada.do("POST", "/api/v2/workspaces/acme/projects/A/work-items", map[string]any{"title": "Once"}, nil)

	var ws uuid.UUID
	_ = e.pool.QueryRow(context.Background(), `SELECT id FROM workspaces WHERE slug='acme'`).Scan(&ws)
	payload, _ := json.Marshal(map[string]any{"work_item_id": it["id"], "actor_id": bob.id()})
	ev := outbox.Event{ID: uuid.New(), WorkspaceID: ws, Type: "comment.created", Payload: payload}
	h := notify.Handlers(e.pool)["comment.created"][0]
	for i := 0; i < 3; i++ { // at-least-once delivery may repeat an event
		if err := h(context.Background(), ev); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications`).Scan(&n)
	if n != 1 {
		t.Fatalf("notifications = %d, want 1", n)
	}
}

func TestMentionsNotifyTheNamedPeopleWhoCanSeeTheProject(t *testing.T) {
	withDelivery(t)
	_, login, sql := setup(t)
	ada, bob, cy, eve := login("ada@example.com"), login("bob@example.com"), login("cy@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for _, p := range []*person{bob, cy, eve} {
		sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, p.id())
	}
	p := "/api/v2/workspaces/acme/projects/A"
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A", "visibility": "private"}, nil)
	for _, m := range []*person{bob, cy} {
		if code, r := ada.do("PUT", p+"/members/"+m.id(), map[string]any{"role": "member"}, nil); code >= 300 {
			t.Fatalf("add %s to the private project: %d %v", m.email, code, r)
		}
	}
	ada.do("POST", p+"/work-items", map[string]any{"title": "Ship it"}, nil)
	ada.do("PATCH", p+"/work-items/1", map[string]any{"assignees": []string{bob.id()}}, nil)
	eventually(t, "bob's assignment", func() bool { i, _ := inbox(bob); return len(i) == 1 })

	// Ada names Bob (who is also the assignee), Cy (who is not involved), Eve (who cannot see the project) and a
	// stranger. Bob and Cy are told they were mentioned; the others are told nothing.
	ada.do("POST", p+"/work-items/1/comments", map[string]any{"body": "@bob@example.com @cy@example.com @eve@example.com @stranger@example.org please look"}, nil)
	eventually(t, "cy's mention", func() bool { i, _ := inbox(cy); return len(i) == 1 })
	eventually(t, "bob's mention", func() bool { i, _ := inbox(bob); return len(i) == 2 })
	time.Sleep(500 * time.Millisecond)
	kinds := func(p *person) []string {
		i, _ := inbox(p)
		out := []string{}
		for _, it := range i {
			out = append(out, it.(map[string]any)["kind"].(string))
		}
		return out
	}
	if got := kinds(cy); len(got) != 1 || got[0] != "mention" {
		t.Fatalf("Cy was told %v, want one mention", got)
	}
	got := kinds(bob)
	mentions, comments := 0, 0
	for _, k := range got {
		switch k {
		case "mention":
			mentions++
		case "comment":
			comments++
		}
	}
	if mentions != 1 || comments != 0 {
		t.Fatalf("Bob (mentioned and assigned) was told %v: want one mention and no separate comment notice", got)
	}
	if i, _ := inbox(eve); len(i) != 0 {
		t.Fatalf("Eve cannot see the project and was told: %v", i)
	}
	if i, _ := inbox(ada); len(i) != 0 {
		t.Fatalf("the author was told about her own comment: %v", i)
	}
}
