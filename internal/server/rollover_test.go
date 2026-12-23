package server_test

import (
	"testing"

	"alur.work/v2/internal/planning"
)

func TestCycleRollover(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	p := "/api/v2/workspaces/acme/projects/A"
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"cycles": true}}, nil)
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'member' FROM projects WHERE identifier = 'A'`, bob.id())
	cycle := func(name string) string {
		_, c := ada.do("POST", p+"/cycles", map[string]any{"name": name}, nil)
		return c["id"].(string)
	}
	old, next, later, current := cycle("Old"), cycle("Next"), cycle("Later"), cycle("Current")
	sql(`UPDATE cycles SET start_date = current_date - 20, end_date = current_date - 10 WHERE name = 'Old'`)
	sql(`UPDATE cycles SET start_date = current_date - 9, end_date = current_date + 5 WHERE name = 'Next'`)
	sql(`UPDATE cycles SET start_date = current_date + 6, end_date = current_date + 20 WHERE name = 'Later'`)
	sql(`UPDATE cycles SET start_date = current_date - 3, end_date = current_date + 3 WHERE name = 'Current'`)
	for _, w := range []string{"todo", "done", "doing", "dropped"} {
		ada.do("POST", p+"/work-items", map[string]any{"title": w}, nil)
	}
	sql(`UPDATE work_items SET state_id = (SELECT id FROM states WHERE project_id = work_items.project_id AND state_group = 'completed' LIMIT 1) WHERE title = 'done'`)
	sql(`UPDATE work_items SET state_id = (SELECT id FROM states WHERE project_id = work_items.project_id AND state_group = 'started' LIMIT 1) WHERE title = 'doing'`)
	sql(`UPDATE work_items SET state_id = (SELECT id FROM states WHERE project_id = work_items.project_id AND state_group = 'cancelled' LIMIT 1) WHERE title = 'dropped'`)
	place := func(cycleName string) {
		sql(`UPDATE work_items SET cycle_id = (SELECT id FROM cycles WHERE name = $1)`, cycleName)
	}
	where := func(title string) string {
		var n string
		_ = e.pool.QueryRow(t.Context(), `SELECT COALESCE(c.name, '') FROM work_items w LEFT JOIN cycles c ON c.id = w.cycle_id WHERE w.title = $1`, title).Scan(&n)
		return n
	}
	place("Old")

	// By hand: the unfinished work moves, the finished work stays.
	if c, _ := ada.do("POST", p+"/cycles/"+old+"/rollover", map[string]any{"to_cycle_id": old}, nil); c != 422 {
		t.Errorf("to the same cycle = %d, want 422", c)
	}
	if c, _ := ada.do("POST", p+"/cycles/"+old+"/rollover", map[string]any{"to_cycle_id": "00000000-0000-0000-0000-000000000001"}, nil); c != 422 {
		t.Errorf("to a cycle that is not there = %d, want 422", c)
	}
	if c, _ := ada.do("POST", p+"/cycles/00000000-0000-0000-0000-000000000001/rollover", map[string]any{"to_cycle_id": next}, nil); c != 404 {
		t.Errorf("from a cycle that is not there = %d, want 404", c)
	}
	c, got := bob.do("POST", p+"/cycles/"+old+"/rollover", map[string]any{"to_cycle_id": next}, nil)
	if c != 200 || got["moved"] != float64(2) {
		t.Fatalf("rollover = %d %v", c, got)
	}
	if where("todo") != "Next" || where("doing") != "Next" || where("done") != "Old" || where("dropped") != "Old" {
		t.Errorf("after rollover: todo %q doing %q done %q dropped %q", where("todo"), where("doing"), where("done"), where("dropped"))
	}
	var logged int
	_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM work_item_activity WHERE field = 'cycle' AND old_value = 'Old' AND new_value = 'Next'`).Scan(&logged)
	if logged != 2 {
		t.Errorf("activity entries = %d, want 2", logged)
	}

	// The setting: anyone may read it, a project admin sets it.
	_, st := bob.do("GET", p+"/cycle-settings", nil, nil)
	if st["auto_rollover"] != false {
		t.Errorf("default = %v", st)
	}
	if c, _ := bob.do("PUT", p+"/cycle-settings", map[string]any{"auto_rollover": true}, nil); c != 403 {
		t.Errorf("a member sets it = %d, want 403", c)
	}
	svc := &planning.Service{Pool: e.pool}
	place("Old")
	if n, err := svc.RolloverDue(t.Context()); err != nil || n != 0 {
		t.Fatalf("rollover with the setting off = %d %v", n, err)
	}
	ada.do("PUT", p+"/cycle-settings", map[string]any{"auto_rollover": false}, nil)
	if n, err := svc.RolloverDue(t.Context()); err != nil || n != 0 {
		t.Fatalf("rollover with the setting saved as off = %d %v", n, err)
	}
	if c, st := ada.do("PUT", p+"/cycle-settings", map[string]any{"auto_rollover": true}, nil); c != 200 || st["auto_rollover"] != true {
		t.Fatalf("set = %d %v", c, st)
	}

	// By itself: the cycle that ended hands its unfinished work to the next one that is running or coming.
	n, err := svc.RolloverDue(t.Context())
	if err != nil || n != 2 {
		t.Fatalf("rollover = %d %v", n, err)
	}
	if where("todo") != "Next" || where("doing") != "Next" || where("done") != "Old" || where("dropped") != "Old" {
		t.Errorf("after auto: todo %q doing %q done %q dropped %q", where("todo"), where("doing"), where("done"), where("dropped"))
	}
	if n, _ := svc.RolloverDue(t.Context()); n != 0 {
		t.Errorf("a second pass moved %d", n)
	}
	// A cycle that has not ended keeps its work; and with nothing after it, an ended cycle keeps it too.
	place("Current")
	if n, _ := svc.RolloverDue(t.Context()); n != 0 {
		t.Errorf("a running cycle lost work: %d", n)
	}
	sql(`UPDATE cycles SET archived_at = now() WHERE name IN ('Later', 'Current')`)
	sql(`UPDATE cycles SET start_date = current_date - 30, end_date = current_date - 25 WHERE name = 'Next'`)
	place("Next")
	if c, _ := ada.do("POST", p+"/cycles/"+next+"/rollover", map[string]any{"to_cycle_id": later}, nil); c != 422 {
		t.Errorf("to an archived cycle = %d, want 422", c)
	}
	if n, _ := svc.RolloverDue(t.Context()); n != 0 {
		t.Errorf("work moved with no cycle to go to: %d", n)
	}
	_ = current
}
