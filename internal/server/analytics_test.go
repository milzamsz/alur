package server_test

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestAnalytics(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	for _, w := range []string{"alpha", "beta", "gamma", "=cmd", "delta", "gone", "trash"} {
		ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": w}, nil)
	}
	ada.do("POST", base+"/projects/S/work-items", map[string]any{"title": "hidden"}, nil)
	group := func(title, g string) {
		sql(`UPDATE work_items SET state_id = (SELECT id FROM states WHERE project_id = work_items.project_id AND state_group = $2 LIMIT 1) WHERE title = $1`, title, g)
	}
	group("alpha", "completed")
	group("=cmd", "completed")
	group("delta", "completed")
	group("beta", "started")
	group("gamma", "backlog")
	group("hidden", "completed")
	sql(`UPDATE work_items SET priority = 'high', created_at = now() - interval '12 days', completed_at = now() - interval '2 days' WHERE title = 'alpha'`)
	sql(`UPDATE work_items SET priority = 'low', created_at = now() - interval '8 days' WHERE title = 'beta'`)
	sql(`UPDATE work_items SET priority = 'high', created_at = now() - interval '4 days' WHERE title = 'gamma'`)
	sql(`UPDATE work_items SET created_at = now() - interval '22 days', completed_at = now() - interval '10 days' WHERE title = '=cmd'`)
	sql(`UPDATE work_items SET created_at = now() - interval '27 days', completed_at = now() - interval '7 days' WHERE title = 'delta'`)
	sql(`UPDATE work_items SET archived_at = now() WHERE title = 'gone'`)
	sql(`UPDATE work_items SET archived_at = now(), deleted_at = now() WHERE title = 'trash'`)
	sql(`UPDATE work_items SET created_at = now() - interval '3 days', completed_at = now() - interval '1 day' WHERE title = 'hidden'`)
	assign := func(title, who string) {
		sql(`INSERT INTO work_item_assignees (workspace_id, work_item_id, user_id) SELECT workspace_id, id, $2 FROM work_items WHERE title = $1`, title, who)
	}
	assign("alpha", ada.id())
	assign("beta", ada.id())
	assign("beta", bob.id())
	assign("=cmd", bob.id())
	sql(`INSERT INTO labels (id, workspace_id, project_id, name) SELECT gen_random_uuid(), workspace_id, id, 'Bug' FROM projects WHERE identifier = 'A'`)
	sql(`INSERT INTO work_item_labels (workspace_id, project_id, work_item_id, label_id) SELECT w.workspace_id, w.project_id, w.id, l.id FROM work_items w JOIN labels l ON l.project_id = w.project_id WHERE w.title = 'alpha'`)
	sql(`INSERT INTO project_estimates (project_id, workspace_id, kind) SELECT id, workspace_id, 'points' FROM projects WHERE identifier = 'A'`)
	sql(`INSERT INTO estimate_points (id, workspace_id, project_id, label, value, position) SELECT gen_random_uuid(), workspace_id, id, '5', 5, 1 FROM projects WHERE identifier = 'A'`)
	sql(`INSERT INTO estimate_points (id, workspace_id, project_id, label, value, position) SELECT gen_random_uuid(), workspace_id, id, '3', 3, 2 FROM projects WHERE identifier = 'A'`)
	sql(`UPDATE work_items SET estimate_point_id = (SELECT id FROM estimate_points WHERE label = '5') WHERE title = 'alpha'`)
	sql(`UPDATE work_items SET estimate_point_id = (SELECT id FROM estimate_points WHERE label = '3') WHERE title = '=cmd'`)
	sql(`INSERT INTO work_item_activity (id, workspace_id, work_item_id, field, old_value, new_value, created_at) SELECT gen_random_uuid(), workspace_id, id, 'state', 'Todo', 'In Progress', now() - interval '10 days' FROM work_items WHERE title = 'alpha'`)

	get := func(who *person, q string) map[string]any {
		c, r := who.do("GET", base+"/analytics?"+q, nil, nil)
		if c != 200 {
			t.Fatalf("GET %s = %d %v", q, c, r)
		}
		return r
	}
	rows := func(r map[string]any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, x := range r["rows"].([]any) {
			m := x.(map[string]any)
			out[m["label"].(string)] = m
		}
		return out
	}

	// How many, by state group: the private project counts for ada, and not for bob.
	r := rows(get(ada, "slice=state_group"))
	if first := get(ada, "slice=state_group")["rows"].([]any)[0].(map[string]any)["label"]; first != "completed" {
		t.Errorf("the biggest slice is not first: %v", first)
	}
	if r["completed"]["value"] != float64(4) || r["started"]["value"] != float64(1) || r["backlog"]["value"] != float64(1) {
		t.Errorf("ada by state group: %v", r)
	}
	whole := get(bob, "slice=state_group")
	if rows(whole)["completed"]["value"] != float64(3) || whole["total"] != float64(5) || whole["unit"] != "items" {
		t.Errorf("bob by state group: %v", whole)
	}
	if c, _ := bob.do("GET", base+"/analytics?projects=S", nil, nil); c != 422 {
		t.Errorf("bob asks for a project he cannot see = %d, want 422", c)
	}
	if got := get(ada, "projects=A"); got["total"] != float64(5) {
		t.Errorf("only A: %v", got)
	}
	// Order: by value, the biggest first.
	pr := get(ada, "slice=priority&projects=A")["rows"].([]any)
	if pr[0].(map[string]any)["label"] != "high" || pr[0].(map[string]any)["value"] != float64(2) {
		t.Errorf("by priority: %v", pr)
	}
	// Several assignees count once each; nobody is Unassigned.
	r = rows(get(ada, "slice=assignee&projects=A"))
	if r["ada"] == nil && r["ada@example.com"] == nil {
		t.Logf("labels: %v", r)
	}
	var adaN, bobN, none float64
	for l, m := range r {
		switch {
		case strings.HasPrefix(l, "ada"):
			adaN = m["value"].(float64)
		case strings.HasPrefix(l, "bob"):
			bobN = m["value"].(float64)
		case l == "Unassigned":
			none = m["value"].(float64)
		}
	}
	if adaN != 2 || bobN != 2 || none != 2 {
		t.Errorf("by assignee: ada %v bob %v unassigned %v (%v)", adaN, bobN, none, r)
	}
	if v := rows(get(ada, "slice=label&projects=A"))["Bug"]["value"]; v != float64(1) {
		t.Errorf("by label: %v", v)
	}
	// Effort is the points; what is not estimated adds nothing.
	if got := get(ada, "measure=effort&projects=A"); got["total"] != float64(8) || got["unit"] != "points" {
		t.Errorf("effort: %v", got)
	}
	// A segment splits each slice.
	seg := get(ada, "slice=state_group&segment=priority&projects=A")
	if len(seg["series"].([]any)) < 2 || rows(seg)["completed"]["cells"].(map[string]any)["high"] != float64(1) {
		t.Errorf("segment: %v", seg)
	}
	// Time: by the week they were completed; a range leaves the old ones out.
	w := get(ada, "slice=week&date=completed&projects=A")
	if len(w["rows"].([]any)) < 1 || w["total"] != float64(3) {
		t.Errorf("by week completed: %v", w)
	}
	if got := get(ada, "date=completed&from=-5d&projects=A"); got["total"] != float64(1) {
		t.Errorf("completed in the last 5 days: %v", got)
	}
	if got := get(ada, "date=completed&from=-30d&to=-5d&projects=A"); got["total"] != float64(2) {
		t.Errorf("completed between 30 and 5 days ago: %v", got)
	}
	if got := get(ada, "date=completed&to=-1d&projects=S"); got["total"] != float64(1) {
		t.Errorf("a range ends at the end of its last day: %v", got)
	}
	sid := ""
	_, ps := ada.do("GET", base+"/projects", nil, nil)
	for _, p := range ps["items"].([]any) {
		if p.(map[string]any)["identifier"] == "S" {
			sid = p.(map[string]any)["id"].(string)
		}
	}
	if got := get(ada, "projects="+sid); got["total"] != float64(1) {
		t.Errorf("a project by its id: %v", got)
	}
	if got := get(ada, "measure=lead_time&from=-5d&projects=A"); got["total"] != float64(10) {
		t.Errorf("lead time ranges by the day it was completed: %v", got)
	}
	if got := get(ada, "q=ALP&projects=A"); got["total"] != float64(1) {
		t.Errorf("text: %v", got)
	}
	// How long it took, in days.
	lt := get(ada, "measure=lead_time&projects=A")
	st := lt["rows"].([]any)
	if lt["unit"] != "days" || lt["total"] != float64(12) || len(st) != 1 || st[0].(map[string]any)["stats"].(map[string]any)["mean"] != float64(14) || st[0].(map[string]any)["stats"].(map[string]any)["p95"] != float64(19.2) {
		t.Errorf("lead time: %v", lt)
	}
	if ct := get(ada, "measure=cycle_time&projects=A"); ct["total"] != float64(8) || ct["rows"].([]any)[0].(map[string]any)["items"] != float64(1) {
		t.Errorf("cycle time: %v", ct)
	}
	if age := get(ada, "measure=issue_age&projects=A"); age["total"] != float64(6) {
		t.Errorf("issue age: %v", age)
	}

	for _, q := range []string{"measure=speed", "measure=burn_up", "slice=sla_status", "slice=nope", "segment=priority", "from=yesterday", "date=never", "slice=state&segment=week", "projects=ZZ"} {
		if c, _ := ada.do("GET", base+"/analytics?"+q, nil, nil); c != 422 {
			t.Errorf("%s = %d, want 422", q, c)
		}
	}

	// CSV: the projects the person can see, formulas quoted.
	code, body := ada.raw("GET", base+"/work-items/export.csv", "", nil)
	if code != 200 {
		t.Fatalf("export = %d", code)
	}
	recs, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(recs) != 7 || recs[0][0] != "Identifier" {
		t.Fatalf("export has %d rows (%v): %s", len(recs), err, body)
	}
	var cmd, alpha []string
	for _, rec := range recs {
		switch rec[1] {
		case "'=cmd":
			cmd = rec
		case "alpha":
			alpha = rec
		}
	}
	if cmd == nil || alpha == nil || alpha[0] != "A-1" || alpha[2] != "Done" || alpha[6] != "Bug" || alpha[11] != "5" {
		t.Errorf("rows: alpha %v cmd %v", alpha, cmd)
	}
	_, bobBody := bob.raw("GET", base+"/work-items/export.csv", "", nil)
	if strings.Contains(bobBody, "hidden") || strings.Count(bobBody, "\n") != 6 {
		t.Errorf("bob's export: %s", bobBody)
	}
	_, one := ada.raw("GET", base+"/work-items/export.csv?projects=S", "", nil)
	if strings.Count(one, "\n") != 2 || !strings.Contains(one, "hidden") {
		t.Errorf("one project: %s", one)
	}
}

func TestMCPQueryInsight(t *testing.T) {
	read, _, ada, _ := mcpSetup(t)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "one", "priority": "high"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "two", "priority": "high"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "three", "priority": "low"}, nil)

	r := tool(t, read, "query_insight", map[string]any{"slice": "priority", "projects": []string{"alur"}})
	got, _ := r["structuredContent"].(map[string]any)
	rows, _ := got["rows"].([]any)
	if r["isError"] == true || got["total"] != float64(3) || len(rows) != 2 || rows[0].(map[string]any)["label"] != "high" || rows[0].(map[string]any)["value"] != float64(2) {
		t.Fatalf("query_insight = %v", r)
	}
	if r := tool(t, read, "query_insight", map[string]any{}); r["isError"] == true && r["structuredContent"].(map[string]any)["total"] != float64(3) {
		t.Errorf("no arguments: %v", r)
	}
	for _, bad := range []map[string]any{{"measure": "speed"}, {"measure": "burn_up"}, {"view": "x"}, {"filter": "{}"}, {"unit": "points"}, {"projects": []string{"nope"}}} {
		if r := tool(t, read, "query_insight", bad); r["isError"] != true {
			t.Errorf("%v was accepted: %v", bad, r)
		}
	}
}
