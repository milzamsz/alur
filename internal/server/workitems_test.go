package server_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

func stateID(t *testing.T, e *env, project, name string) string {
	t.Helper()
	var id string
	err := e.pool.QueryRow(context.Background(),
		`SELECT s.id FROM states s JOIN projects p ON p.id = s.project_id WHERE p.identifier = $1 AND s.name = $2`, project, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestWorkItemSequencesAndDefaults(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items"

	code, a := ada.do("POST", base, map[string]any{"title": "First"}, nil)
	if code != 201 || a["identifier"] != "ALUR-1" || a["priority"] != "none" || a["state_id"] != stateID(t, e, "ALUR", "Backlog") {
		t.Fatalf("create = %d %v", code, a)
	}
	_, b := ada.do("POST", base, map[string]any{"title": "Second", "parent": 1, "priority": "high"}, nil)
	if b["identifier"] != "ALUR-2" || b["parent_id"] != a["id"] {
		t.Fatalf("second = %v", b)
	}
	if code, _ := ada.do("POST", base, map[string]any{"title": " "}, nil); code != 422 {
		t.Fatalf("empty title = %d", code)
	}
	if code, _ := ada.do("POST", base, map[string]any{"title": "x", "priority": "asap"}, nil); code != 422 {
		t.Fatalf("bad priority = %d", code)
	}
	if code, _ := ada.do("POST", base, map[string]any{"title": "x", "parent": 99}, nil); code != 422 {
		t.Fatalf("missing parent = %d", code)
	}
	if code, _ := ada.do("POST", base, map[string]any{"title": "x", "start_date": "2026-12-10", "due_date": "2026-12-01"}, nil); code != 422 {
		t.Fatalf("due before start = %d", code)
	}
	if code, _ := ada.do("POST", base, map[string]any{"title": "x", "unknown": 1}, nil); code != 422 {
		t.Fatalf("unknown field = %d", code)
	}
}

func TestConcurrentCreatesNeverRepeatASequence(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items"

	const n = 20
	var wg sync.WaitGroup
	seqs := make(chan float64, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code, it := ada.do("POST", base, map[string]any{"title": fmt.Sprintf("item %d", i)}, nil)
			if code != 201 {
				t.Errorf("create = %d %v", code, it)
				return
			}
			seqs <- it["sequence"].(float64)
		}(i)
	}
	wg.Wait()
	close(seqs)
	seen := map[float64]bool{}
	for s := range seqs {
		if seen[s] {
			t.Fatalf("sequence %v issued twice", s)
		}
		seen[s] = true
	}
	for i := 1; i <= n; i++ {
		if !seen[float64(i)] {
			t.Fatalf("sequence %d missing: %v", i, seen)
		}
	}
}

func TestStatesParentsAndCompletion(t *testing.T) {
	e, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "IDEA", "name": "Idea"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items"
	ada.do("POST", base, map[string]any{"title": "One"}, nil)

	// A state of another project is refused.
	if code, _ := ada.do("PATCH", base+"/1", map[string]any{"state_id": stateID(t, e, "IDEA", "Done")}, nil); code != 422 {
		t.Fatalf("foreign state = %d", code)
	}
	// Done stamps completion, and leaving Done clears it.
	if _, w := ada.do("PATCH", base+"/1", map[string]any{"state_id": stateID(t, e, "ALUR", "Done")}, nil); w["completed"] != true {
		t.Fatalf("done = %v", w)
	}
	if _, w := ada.do("PATCH", base+"/1", map[string]any{"state_id": stateID(t, e, "ALUR", "In Progress")}, nil); w["completed"] != false {
		t.Fatalf("reopened = %v", w)
	}
	// Dates: set, then null clears, absent leaves alone.
	ada.do("PATCH", base+"/1", map[string]any{"start_date": "2026-12-01", "due_date": "2026-12-10"}, nil)
	_, w := ada.do("PATCH", base+"/1", map[string]any{"due_date": nil}, nil)
	if w["due_date"] != nil || w["start_date"] != "2026-12-01" {
		t.Fatalf("clear due = %v", w)
	}
	// A work item is not its own parent.
	if code, _ := ada.do("PATCH", base+"/1", map[string]any{"parent": 1}, nil); code != 422 {
		t.Fatalf("self parent = %d", code)
	}
	// The database itself refuses a parent in another project and a state from another project.
	ada.do("POST", "/api/v2/workspaces/acme/projects/IDEA/work-items", map[string]any{"title": "Other"}, nil)
	_, err := e.pool.Exec(context.Background(),
		`UPDATE work_items SET parent_id = (SELECT id FROM work_items WHERE title = 'Other') WHERE title = 'One'`)
	if err == nil {
		t.Fatal("the database must refuse a parent from another project")
	}
	_ = sql
}

func TestWorkItemAccessAndAssignees(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus, eve := login("ada@example.com"), login("bob@example.com"), login("gus@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme/projects/SEC/work-items"
	ada.do("POST", base, map[string]any{"title": "Hidden"}, nil)

	if code, _ := bob.do("GET", base, nil, nil); code != 404 {
		t.Fatalf("member on a private project = %d", code)
	}
	if code, _ := bob.do("GET", "/api/v2/workspaces/acme/work-items/SEC-1", nil, nil); code != 404 {
		t.Fatalf("member by identifier = %d", code)
	}
	ada.do("PUT", "/api/v2/workspaces/acme/projects/SEC/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	if code, _ := gus.do("GET", base+"/1", nil, nil); code != 200 {
		t.Fatalf("viewer read = %d", code)
	}
	if code, _ := gus.do("POST", base, map[string]any{"title": "x"}, nil); code != 403 {
		t.Fatalf("viewer create = %d", code)
	}
	ada.do("PUT", "/api/v2/workspaces/acme/projects/SEC/members/"+gus.id(), map[string]any{"role": "commenter"}, nil)
	if code, _ := gus.do("PATCH", base+"/1", map[string]any{"title": "x"}, nil); code != 403 {
		t.Fatalf("commenter edit = %d", code)
	}
	ada.do("PUT", "/api/v2/workspaces/acme/projects/SEC/members/"+gus.id(), map[string]any{"role": "editor"}, nil)
	if code, _ := gus.do("PATCH", base+"/1", map[string]any{"title": "Edited by guest"}, nil); code != 200 {
		t.Fatalf("editor edit = %d", code)
	}

	// Assignees must be able to see the project: gus (editor) yes, bob (private, no grant) no, eve (not in workspace) no.
	if code, w := ada.do("PATCH", base+"/1", map[string]any{"assignees": []string{gus.id()}}, nil); code != 200 || len(w["assignee_ids"].([]any)) != 1 {
		t.Fatalf("assign gus = %d %v", code, w)
	}
	if code, _ := ada.do("PATCH", base+"/1", map[string]any{"assignees": []string{bob.id()}}, nil); code != 422 {
		t.Fatalf("assign bob = %d", code)
	}
	if code, _ := ada.do("PATCH", base+"/1", map[string]any{"assignees": []string{eve.id()}}, nil); code != 422 {
		t.Fatalf("assign outsider = %d", code)
	}
	if _, w := ada.do("GET", base+"/1", nil, nil); len(w["assignee_ids"].([]any)) != 1 {
		t.Fatalf("a refused assignment must not change the list: %v", w)
	}
}

func TestOldProjectCodeStillFindsWorkItems(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "Keep my link"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/identifier", map[string]any{"identifier": "AL"}, nil)

	code, w := ada.do("GET", "/api/v2/workspaces/acme/work-items/ALUR-1", nil, nil)
	if code != 200 || w["identifier"] != "AL-1" {
		t.Fatalf("old identifier = %d %v", code, w)
	}
	ada.do("POST", "/api/v2/workspaces/acme/projects/AL/work-items", map[string]any{"title": "Next"}, nil)
	if _, w := ada.do("GET", "/api/v2/workspaces/acme/work-items/AL-2", nil, nil); w["title"] != "Next" {
		t.Fatalf("numbering continues after a rename: %v", w)
	}
	if code, _ := ada.do("GET", "/api/v2/workspaces/acme/work-items/nonsense", nil, nil); code != 404 {
		t.Fatalf("bad key = %d", code)
	}
}

func TestWorkItemFiltersAndCrossWorkspace(t *testing.T) {
	e, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	bob.do("POST", "/api/v2/workspaces", map[string]string{"slug": "beta", "name": "Beta"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	base := "/api/v2/workspaces/acme/projects/A/work-items"
	ada.do("POST", base, map[string]any{"title": "Fix login bug", "priority": "urgent"}, nil)
	ada.do("POST", base, map[string]any{"title": "Write docs", "state_id": stateID(t, e, "A", "Todo")}, nil)
	ada.do("POST", base, map[string]any{"title": "Login page polish"}, nil)

	count := func(q string) int { _, l := ada.do("GET", base+q, nil, nil); return len(l["items"].([]any)) }
	if n := count(""); n != 3 {
		t.Fatalf("all = %d", n)
	}
	if n := count("?q=login"); n != 2 {
		t.Fatalf("search = %d", n)
	}
	if n := count("?priority=urgent"); n != 1 {
		t.Fatalf("priority = %d", n)
	}
	if n := count("?state=" + stateID(t, e, "A", "Todo")); n != 1 {
		t.Fatalf("state = %d", n)
	}
	if n := count("?limit=2"); n != 2 {
		t.Fatalf("limit = %d", n)
	}
	if code, _ := ada.do("GET", base+"?state=oops", nil, nil); code != 422 {
		t.Fatalf("bad filter = %d", code)
	}
	if code, _ := bob.do("GET", "/api/v2/workspaces/beta/projects/A/work-items", nil, nil); code != 404 {
		t.Fatalf("another workspace's project code = %d", code)
	}
}
