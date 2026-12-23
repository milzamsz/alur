package server_test

import (
	"context"
	"math"
	"testing"
)

// Completed/total over eligible direct children (cancelled, archived and trashed excluded),
// exposed identically on the REST item read and on MCP get_work_item.

func restProgress(t *testing.T, p *person, project string, seq int) (map[string]any, map[string]any) {
	t.Helper()
	item := getItem(t, p, project, seq)
	cp, _ := item["child_progress"].(map[string]any)
	if cp == nil {
		t.Fatalf("GET %s-%d has no child_progress: %v", project, seq, item)
	}
	return cp, item
}

func mcpProgress(t *testing.T, p *person, ident string) map[string]any {
	t.Helper()
	g := mustOK(t, tool(t, p, "get_work_item", map[string]any{"work_item": ident}))
	cp, _ := g["child_progress"].(map[string]any)
	if cp == nil {
		t.Fatalf("get_work_item %s has no child_progress: %v", ident, g)
	}
	return cp
}

func checkProgress(t *testing.T, where string, cp map[string]any, total, completed int) {
	t.Helper()
	if cp["total"] != float64(total) || cp["completed"] != float64(completed) {
		t.Errorf("%s child_progress = %v, want total %d completed %d", where, cp, total, completed)
	}
	ratio, has := cp["ratio"]
	if total == 0 {
		if has {
			t.Errorf("%s ratio = %v at total 0, want omitted (never 0 or NaN)", where, ratio)
		}
		return
	}
	want := float64(completed) / float64(total)
	if !has || math.Abs(ratio.(float64)-want) > 1e-9 {
		t.Errorf("%s ratio = %v, want %v", where, ratio, want)
	}
}

func seqOf(w map[string]any) int { return int(w["sequence"].(float64)) }

func setStateGroup(f *fixture, project string, seq int, group string) {
	f.sql(`UPDATE work_items SET state_id = (SELECT id FROM states WHERE project_id = work_items.project_id AND state_group = $2 LIMIT 1)
		WHERE sequence = $1 AND project_id = (SELECT id FROM projects WHERE identifier = $3)`, seq, group, project)
}

func TestChildProgress(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.create(t, "ALUR", "Parent", nil)
	cp0, _ := restProgress(t, f.ada, "ALUR", 1)
	checkProgress(t, "rest no children", cp0, 0, 0)
	checkProgress(t, "mcp no children", mcpProgress(t, f.read, "ALUR-1"), 0, 0)

	kids := make([]map[string]any, 6)
	for i := range kids {
		kids[i] = f.create(t, "ALUR", "Kid", map[string]any{"parent": "ALUR-1"})
	}
	cp, _ := restProgress(t, f.ada, "ALUR", 1)
	checkProgress(t, "rest 0/6", cp, 6, 0)
	stateID := getItem(t, f.ada, "ALUR", 1)["state_id"]

	for _, k := range kids[:2] {
		mustOK(t, tool(t, f.write, "update_work_item", map[string]any{"work_item": k["identifier"], "state": "Done"}))
	}
	cp, row := restProgress(t, f.ada, "ALUR", 1)
	checkProgress(t, "rest 2/6", cp, 6, 2)
	checkProgress(t, "mcp 2/6", mcpProgress(t, f.read, "ALUR-1"), 6, 2)
	if row["state_id"] != stateID || row["completed"] != false {
		t.Errorf("parent changed when children completed: state_id %v (was %v), completed %v", row["state_id"], stateID, row["completed"])
	}

	// A grandchild counts for its own parent only, never for the grandparent.
	f.create(t, "ALUR", "Grandkid", map[string]any{"parent": kids[0]["identifier"]})
	cp, _ = restProgress(t, f.ada, "ALUR", 1)
	checkProgress(t, "rest after grandchild", cp, 6, 2)
	kidCP, _ := restProgress(t, f.ada, "ALUR", seqOf(kids[0]))
	checkProgress(t, "kid with grandchild", kidCP, 1, 0)
}

func TestChildProgressExcludesCancelledArchivedTrashed(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.create(t, "ALUR", "Parent", nil)
	kids := make([]map[string]any, 4)
	for i := range kids {
		kids[i] = f.create(t, "ALUR", "Kid", map[string]any{"parent": "ALUR-1"})
	}
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items/"
	progress := func() map[string]any {
		cp, _ := restProgress(t, f.ada, "ALUR", 1)
		return cp
	}
	checkProgress(t, "initial", progress(), 4, 0)

	setStateGroup(f, "ALUR", seqOf(kids[1]), "cancelled")
	checkProgress(t, "cancelled excluded", progress(), 3, 0)

	if code, r := f.ada.do("POST", base+itoaT(seqOf(kids[2]))+"/archive", nil, nil); code != 204 {
		t.Fatalf("archive kid = %d %v", code, r)
	}
	checkProgress(t, "archived excluded", progress(), 2, 0)
	if code, r := f.ada.do("DELETE", base+itoaT(seqOf(kids[2]))+"/archive", nil, nil); code != 204 {
		t.Fatalf("restore archived kid = %d %v", code, r)
	}
	checkProgress(t, "archived restored", progress(), 3, 0)

	if code, r := f.ada.do("DELETE", base+itoaT(seqOf(kids[3])), nil, nil); code != 204 {
		t.Fatalf("trash kid = %d %v", code, r)
	}
	checkProgress(t, "trashed excluded", progress(), 2, 0)
	if code, r := f.ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/trash/work-items/"+kids[3]["id"].(string)+"/restore", nil, nil); code != 204 {
		t.Fatalf("restore trashed kid = %d %v", code, r)
	}
	checkProgress(t, "trashed restored", progress(), 3, 0)

	setStateGroup(f, "ALUR", seqOf(kids[0]), "completed")
	checkProgress(t, "rest completed", progress(), 3, 1)
	checkProgress(t, "mcp completed", mcpProgress(t, f.read, "ALUR-1"), 3, 1)
}

func TestChildProgressReparentAndMove(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	f.create(t, "ALUR", "P1", nil) // ALUR-1
	f.create(t, "ALUR", "P2", nil) // ALUR-2
	k1 := f.create(t, "ALUR", "K1", map[string]any{"parent": "ALUR-1"})
	k2 := f.create(t, "ALUR", "K2", map[string]any{"parent": "ALUR-1"})
	f.create(t, "ALUR", "K3", map[string]any{"parent": "ALUR-2"})
	progress := func(seq int) map[string]any {
		cp, _ := restProgress(t, f.ada, "ALUR", seq)
		return cp
	}
	checkProgress(t, "P1 initial", progress(1), 2, 0)
	checkProgress(t, "P2 initial", progress(2), 1, 0)

	patch := func(seq int, parent any) {
		t.Helper()
		if code, r := f.ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR/work-items/"+itoaT(seq), map[string]any{"parent": parent}, nil); code != 200 {
			t.Fatalf("reparent %d = %d %v", seq, code, r)
		}
	}
	patch(seqOf(k1), 2)
	checkProgress(t, "P1 after reparent away", progress(1), 1, 0)
	checkProgress(t, "P2 after reparent in", progress(2), 2, 0)
	patch(seqOf(k1), nil)
	checkProgress(t, "P2 after detach", progress(2), 1, 0)

	// Moving a child to another project without its sub-items clears its parent: it stops counting.
	if code, r := f.ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items/"+itoaT(seqOf(k2))+"/move", map[string]any{"project": "WEB"}, nil); code != 200 {
		t.Fatalf("move kid = %d %v", code, r)
	}
	checkProgress(t, "P1 after kid moved out", progress(1), 0, 0)
	moved := mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": k2["identifier"]}))
	if moved["parent_id"] != nil {
		t.Errorf("moved kid kept its parent: %v", moved["parent_id"])
	}

	// Moving a parent with include_sub_items keeps the child under it in the new project.
	sp := f.create(t, "ALUR", "MovingParent", nil)
	f.create(t, "ALUR", "MovingKid", map[string]any{"parent": sp["identifier"]})
	if code, r := f.ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items/"+itoaT(seqOf(sp))+"/move", map[string]any{"project": "WEB", "include_sub_items": true}, nil); code != 200 {
		t.Fatalf("move parent with kids = %d %v", code, r)
	}
	got := mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": sp["identifier"]}))
	checkProgress(t, "moved parent keeps kid", got["child_progress"].(map[string]any), 1, 0)
}

func TestChildProgressAccessPrivateAndViewer(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	bob := f.login("bob@example.com")
	f.sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	if code, r := f.ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil); code != 201 {
		t.Fatalf("create private project = %d %v", code, r)
	}
	parent := f.create(t, "SEC", "Secret parent", nil)
	kid := f.create(t, "SEC", "Kid", map[string]any{"parent": parent["identifier"]})
	f.create(t, "SEC", "Kid2", map[string]any{"parent": parent["identifier"]})
	setStateGroup(f, "SEC", seqOf(kid), "completed")

	adaCP, _ := restProgress(t, f.ada, "SEC", seqOf(parent))
	checkProgress(t, "ada private", adaCP, 2, 1)

	// Bob is a workspace member with no role on the private project: the parent does not exist for him.
	if code, r := bob.do("GET", "/api/v2/workspaces/acme/projects/SEC/work-items/"+itoaT(seqOf(parent)), nil, nil); code != 404 {
		t.Fatalf("bob GET private parent = %d %v, want 404", code, r)
	}
	bread, _ := f.tokens(bob, "acme")
	if r := tool(t, bread, "get_work_item", map[string]any{"work_item": parent["identifier"]}); r["isError"] != true {
		t.Fatalf("bob get_work_item private parent = %v, want error", r)
	}

	// As a viewer on the project he sees the same numbers as the owner.
	if code, r := f.ada.do("PUT", "/api/v2/workspaces/acme/projects/SEC/members/"+bob.id(), map[string]any{"role": "viewer"}, nil); code >= 300 {
		t.Fatalf("grant bob viewer = %d %v", code, r)
	}
	bobCP, _ := restProgress(t, bob, "SEC", seqOf(parent))
	checkProgress(t, "bob viewer private", bobCP, 2, 1)
	checkProgress(t, "bob viewer mcp", mcpProgress(t, bread, parent["identifier"].(string)), 2, 1)

	// A child in another project cannot point at this parent at all: parent_id is bound to the parent's
	// project by foreign key, so no project's count can pick up another project's child.
	other := f.create(t, "ALUR", "Other", nil)
	if _, err := f.e.pool.Exec(context.Background(), `UPDATE work_items SET parent_id = $1 WHERE id = $2`, parent["id"], other["id"]); err == nil {
		t.Error("cross-project parent_id update succeeded, want the work_items parent foreign key to refuse it")
	}
	adaCP, _ = restProgress(t, f.ada, "SEC", seqOf(parent))
	checkProgress(t, "ada after cross-project attempt", adaCP, 2, 1)
	bobCP, _ = restProgress(t, bob, "SEC", seqOf(parent))
	checkProgress(t, "bob after cross-project attempt", bobCP, 2, 1)
}

func TestChildProgressAboveHundred(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	parent := f.create(t, "ALUR", "Parent", nil)
	for range 101 {
		f.create(t, "ALUR", "Kid", map[string]any{"parent": parent["identifier"]})
	}
	for _, seq := range []int{2, 3, 4} {
		setStateGroup(f, "ALUR", seq, "completed")
	}
	cp, _ := restProgress(t, f.ada, "ALUR", 1)
	checkProgress(t, "rest 3/101", cp, 101, 3)

	g := mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": parent["identifier"]}))
	checkProgress(t, "mcp 3/101", g["child_progress"].(map[string]any), 101, 3)
	if subs := g["sub_items"].([]any); len(subs) != 100 {
		t.Errorf("sub_items page = %d, want the 100 cap (child_progress must not come from it)", len(subs))
	}
}

// The aggregate is one statement however many children there are: the statement executions behind one
// get_work_item are the same for 6 children as for 101. Skipped where pg_stat_statements is unavailable.
func TestChildProgressQueryCountStaysFlat(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	ctx := context.Background()
	if _, err := f.e.pool.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS pg_stat_statements`); err != nil {
		t.Skipf("pg_stat_statements unavailable: %v", err)
	}
	var probe int64
	if err := f.e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_statements`).Scan(&probe); err != nil {
		t.Skipf("pg_stat_statements not usable here: %v", err)
	}
	f.create(t, "ALUR", "Parent", nil)
	for range 6 {
		f.create(t, "ALUR", "Kid", map[string]any{"parent": "ALUR-1"})
	}
	measure := func() (int64, int64) {
		t.Helper()
		if _, err := f.e.pool.Exec(ctx, `SELECT pg_stat_statements_reset()`); err != nil {
			t.Fatal(err)
		}
		mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": "ALUR-1"}))
		var total, aggregate int64
		// Only the child-progress aggregate counts here: query text carries both markers, while the
		// criteria counters that fill() also runs use FILTER without the parent_id alias.
		err := f.e.pool.QueryRow(ctx, `SELECT
			coalesce(sum(calls),0),
			coalesce(sum(calls) FILTER (WHERE query LIKE '%parent_id AS parent_id%' AND query LIKE '%FILTER%'),0)
			FROM pg_stat_statements WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
			AND query NOT LIKE '%pg_stat_statements%'`).Scan(&total, &aggregate)
		if err != nil {
			t.Fatal(err)
		}
		return total, aggregate
	}
	six, sixAgg := measure()
	for range 95 {
		f.create(t, "ALUR", "Kid", map[string]any{"parent": "ALUR-1"})
	}
	many, manyAgg := measure()
	if six != many {
		t.Errorf("get_work_item statements: 6 children = %d, 101 children = %d, want equal", six, many)
	}
	// One aggregate per view fill (the item itself and its page of children each fill once), so the
	// absolute number is two; what matters is that it does not grow with the child count.
	if sixAgg != manyAgg {
		t.Errorf("child-progress aggregate executions: 6 children = %d, 101 children = %d, want equal", sixAgg, manyAgg)
	}
	cp, _ := restProgress(t, f.ada, "ALUR", 1)
	checkProgress(t, "rest at 101", cp, 101, 0)
}
