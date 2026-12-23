package server_test

import (
	"fmt"
	"testing"
)

// The attention queue and the blocked flag on cards.

func attIDs(g any) []string {
	var out []string
	for _, it := range g.(map[string]any)["items"].([]any) {
		out = append(out, it.(map[string]any)["identifier"].(string))
	}
	return out
}

func attHas(t *testing.T, a map[string]any, group string, total int, want ...string) {
	t.Helper()
	g := a[group].(map[string]any)
	got := attIDs(g)
	if int(g["total"].(float64)) != total || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s = total %v items %v, want total %d items %v", group, g["total"], got, total, want)
	}
}

func TestAttentionQueueGroupsAndTotals(t *testing.T) {
	x := pageLinkSetup(t)
	p := x.base + "/projects/ALUR"
	// ALUR-1 exists. Make ALUR-2..ALUR-9.
	for i := 2; i <= 9; i++ {
		if code, r := x.ada.do("POST", p+"/work-items", map[string]any{"title": fmt.Sprintf("item %d", i)}, nil); code != 201 {
			t.Fatal(code, r)
		}
	}
	rel := func(from, to, typ string) {
		t.Helper()
		if code, r := x.ada.do("POST", p+"/work-items/"+from+"/relations", map[string]any{"target": to, "type": typ}, nil); code != 204 {
			t.Fatalf("relation %s %s %s = %d %v", from, typ, to, code, r)
		}
	}
	state := func(seq int, group string) {
		x.sql(`UPDATE work_items w SET state_id = (SELECT s.id FROM states s WHERE s.project_id = w.project_id AND s.state_group = $2 ORDER BY s.sequence LIMIT 1),
		       completed_at = CASE WHEN $2 = 'completed' THEN now() END WHERE w.sequence = $1 AND w.project_id = (SELECT id FROM projects WHERE identifier = 'ALUR')`, seq, group)
	}
	setItem := func(seq int, set string) {
		x.sql(`UPDATE work_items SET `+set+` WHERE sequence = $1 AND project_id = (SELECT id FROM projects WHERE identifier = 'ALUR')`, seq)
	}
	// 1 is blocked by 2 (open) and by 3 (completed: does not count); 4 is blocked only by a completed one; 5 blocks nobody.
	rel("1", "ALUR-2", "blocked_by")
	rel("1", "ALUR-3", "blocked_by")
	rel("4", "ALUR-3", "blocked_by")
	state(3, "completed")
	// 1 is also high priority: blocked, so not in urgent. 5 is urgent, 6 high, 7 medium.
	setItem(1, `priority = 'high'`)
	setItem(5, `priority = 'urgent'`)
	setItem(6, `priority = 'high'`)
	setItem(7, `priority = 'medium'`)
	// A completed high item is not open: 3 is completed already, give it high priority and a past due date too.
	setItem(3, `priority = 'high', due_date = CURRENT_DATE - 3`)
	// overdue: 7 (open) and 8 (open); 9 due today is not overdue.
	setItem(7, `due_date = CURRENT_DATE - 1`)
	setItem(8, `due_date = CURRENT_DATE - 5`)
	setItem(9, `due_date = CURRENT_DATE`)
	// started: 6 (fresh, no assignee), 7 (stale 20 days, assigned to ada), 8 (stale 13 days: not stale), 9 (started, assigned, fresh).
	state(6, "started")
	state(7, "started")
	state(8, "started")
	state(9, "started")
	setItem(7, `updated_at = now() - interval '20 days'`)
	setItem(8, `updated_at = now() - interval '13 days'`)
	x.sql(`INSERT INTO work_item_assignees (workspace_id, work_item_id, user_id) SELECT w.workspace_id, w.id, $1 FROM work_items w WHERE w.sequence IN (7, 8, 9) AND w.project_id = (SELECT id FROM projects WHERE identifier = 'ALUR')`, x.ada.id())
	// Another project's items never leak in.
	x.sql(`UPDATE work_items SET priority = 'urgent', due_date = CURRENT_DATE - 9 WHERE project_id = (SELECT id FROM projects WHERE identifier = 'WEB')`)

	code, a := x.ada.do("GET", p+"/attention", nil, nil)
	if code != 200 {
		t.Fatal(code, a)
	}
	attHas(t, a, "blocked", 1, "ALUR-1")
	attHas(t, a, "urgent", 2, "ALUR-5", "ALUR-6")
	attHas(t, a, "overdue", 2, "ALUR-8", "ALUR-7")
	attHas(t, a, "stale", 1, "ALUR-7")
	attHas(t, a, "unassigned_started", 1, "ALUR-6")
	b := a["blocked"].(map[string]any)["items"].([]any)[0].(map[string]any)
	if fmt.Sprint(b["blockers"]) != "[ALUR-2]" || b["state_group"] != "backlog" || b["priority"] != "high" || b["id"] == nil || b["updated_at"] == nil {
		t.Errorf("blocked entry = %v", b)
	}
	u := a["urgent"].(map[string]any)["items"].([]any)[1].(map[string]any)
	if u["state_group"] != "started" || fmt.Sprint(u["assignee_ids"]) != "[]" || u["due_date"] != nil || u["title"] != "item 6" {
		t.Errorf("urgent entry = %v", u)
	}
	o := a["overdue"].(map[string]any)["items"].([]any)[1].(map[string]any)
	if fmt.Sprint(o["assignee_ids"]) != "["+x.ada.id()+"]" || o["due_date"] == nil {
		t.Errorf("overdue entry = %v", o)
	}

	// Completing the open blocker releases the item.
	state(2, "completed")
	_, a = x.ada.do("GET", p+"/attention", nil, nil)
	attHas(t, a, "blocked", 0)
	attHas(t, a, "urgent", 3, "ALUR-5", "ALUR-1", "ALUR-6")
	// Archiving a blocker releases it too.
	rel("4", "ALUR-9", "blocked_by")
	_, a = x.ada.do("GET", p+"/attention", nil, nil)
	attHas(t, a, "blocked", 1, "ALUR-4")
	setItem(9, `archived_at = now()`)
	_, a = x.ada.do("GET", p+"/attention", nil, nil)
	attHas(t, a, "blocked", 0)
}

func TestAttentionGroupsAreCappedAtTenWithTheTotal(t *testing.T) {
	x := pageLinkSetup(t)
	p := x.base + "/projects/ALUR"
	for i := 0; i < 14; i++ {
		x.ada.do("POST", p+"/work-items", map[string]any{"title": "late", "priority": "high"}, nil)
	}
	x.sql(`UPDATE work_items SET due_date = CURRENT_DATE - 1 WHERE project_id = (SELECT id FROM projects WHERE identifier = 'ALUR')`)
	_, a := x.ada.do("GET", p+"/attention", nil, nil)
	for _, g := range []string{"overdue", "urgent"} {
		grp := a[g].(map[string]any)
		wantTotal := 15
		if g == "urgent" {
			wantTotal = 14
		}
		if len(grp["items"].([]any)) != 10 || int(grp["total"].(float64)) != wantTotal {
			t.Errorf("%s: %d items, total %v", g, len(grp["items"].([]any)), grp["total"])
		}
	}
	// A new project has an empty queue with arrays, not nulls.
	x.ada.do("POST", x.base+"/projects", map[string]any{"identifier": "EMP", "name": "Empty"}, nil)
	code, e := x.ada.do("GET", x.base+"/projects/EMP/attention", nil, nil)
	if code != 200 {
		t.Fatal(code, e)
	}
	attHas(t, e, "blocked", 0)
	if fmt.Sprint(e["stale"].(map[string]any)["items"]) != "[]" {
		t.Errorf("empty group = %v", e["stale"])
	}
}

func TestAttentionRespectsProjectPrivacy(t *testing.T) {
	x := pageLinkSetup(t)
	carol := x.login("carol@example.com")
	for _, c := range []struct {
		who  *person
		name string
	}{{x.bob, "member without access to a private project"}, {carol, "someone outside the workspace"}} {
		if code, _ := c.who.do("GET", x.base+"/projects/SEC/attention", nil, nil); code != 404 {
			t.Errorf("%s: attention of SEC = %d, want 404", c.name, code)
		}
	}
	if code, _ := carol.do("GET", x.base+"/projects/ALUR/attention", nil, nil); code != 404 && code != 403 {
		t.Errorf("outsider attention of ALUR = %d", code)
	}
	if code, _ := x.bob.do("GET", x.base+"/projects/ALUR/attention", nil, nil); code != 200 {
		t.Errorf("member attention of ALUR = %d", code)
	}
	if code, _ := x.ada.do("GET", x.base+"/projects/SEC/attention", nil, nil); code != 200 {
		t.Errorf("owner attention of SEC = %d", code)
	}
	if code, _ := x.ada.do("GET", x.base+"/projects/NOPE/attention", nil, nil); code != 404 {
		t.Errorf("unknown project = %d", code)
	}
}

func TestBlockedFlagOnListsRespectsTheReadersProjects(t *testing.T) {
	x := pageLinkSetup(t)
	p := x.base + "/projects/ALUR"
	// ALUR-1 is blocked by SEC-1 (private: bob cannot see it) and ALUR-2 by WEB-1 (public).
	x.ada.do("POST", p+"/work-items", map[string]any{"title": "second"}, nil)
	x.ada.do("POST", p+"/work-items", map[string]any{"title": "third"}, nil)
	for _, r := range []struct{ seq, target string }{{"1", "SEC-1"}, {"2", "WEB-1"}} {
		if code, b := x.ada.do("POST", p+"/work-items/"+r.seq+"/relations", map[string]any{"target": r.target, "type": "blocked_by"}, nil); code != 204 {
			t.Fatal(code, b)
		}
	}
	flags := func(who *person) map[string]bool {
		_, l := who.do("GET", p+"/work-items", nil, nil)
		out := map[string]bool{}
		for _, it := range l["items"].([]any) {
			m := it.(map[string]any)
			b, ok := m["blocked"].(bool)
			if !ok {
				t.Fatalf("item without blocked: %v", m)
			}
			out[m["identifier"].(string)] = b
		}
		return out
	}
	if f := flags(x.ada); !f["ALUR-1"] || !f["ALUR-2"] || f["ALUR-3"] {
		t.Errorf("ada sees %v", f)
	}
	if f := flags(x.bob); f["ALUR-1"] || !f["ALUR-2"] || f["ALUR-3"] {
		t.Errorf("bob (no access to SEC) sees %v", f)
	}
	// A single item and the MCP list agree.
	if _, w := x.ada.do("GET", p+"/work-items/2", nil, nil); w["blocked"] != true {
		t.Errorf("get = %v", w["blocked"])
	}
	// Finishing the blocker clears the flag and the update response carries the current value.
	x.sql(`UPDATE work_items SET state_id = (SELECT s.id FROM states s WHERE s.project_id = work_items.project_id AND s.state_group = 'completed' LIMIT 1) WHERE project_id = (SELECT id FROM projects WHERE identifier = 'WEB')`)
	if f := flags(x.ada); f["ALUR-2"] {
		t.Errorf("after completing the blocker: %v", f)
	}
	code, u := x.ada.do("PATCH", p+"/work-items/1", map[string]any{"priority": "low"}, nil)
	if code != 200 || u["blocked"] != true {
		t.Errorf("update response blocked = %v (%d)", u["blocked"], code)
	}
}

func TestGetAttentionOverMCP(t *testing.T) {
	x := pageLinkSetup(t)
	p := x.base + "/projects/ALUR"
	x.ada.do("POST", p+"/work-items", map[string]any{"title": "second", "priority": "urgent"}, nil)
	x.ada.do("POST", p+"/work-items/1/relations", map[string]any{"target": "ALUR-2", "type": "blocked_by"}, nil)
	_, tk := x.ada.do("POST", "/api/v2/tokens", map[string]any{"name": "r", "workspace": "acme", "scope": "read"}, nil)
	read := bearer(x.env, tk["token"].(string))
	r := structured(tool(t, read, "get_attention", map[string]any{"project": "ALUR"}))
	attHas(t, r, "blocked", 1, "ALUR-1")
	attHas(t, r, "urgent", 1, "ALUR-2")
	if fmt.Sprint(r["blocked"].(map[string]any)["items"].([]any)[0].(map[string]any)["blockers"]) != "[ALUR-2]" {
		t.Errorf("blockers: %v", r["blocked"])
	}
	// A private project the token's user cannot read is not found; here bob has no access.
	_, bt := x.bob.do("POST", "/api/v2/tokens", map[string]any{"name": "r", "workspace": "acme", "scope": "read"}, nil)
	bobRead := bearer(x.env, bt["token"].(string))
	if code := toolErrCode(tool(t, bobRead, "get_attention", map[string]any{"project": "SEC"})); code != "not_found" {
		t.Errorf("bob get_attention SEC = %q", code)
	}
}
