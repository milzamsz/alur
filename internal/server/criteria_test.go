package server_test

import (
	"fmt"
	"strings"
	"testing"
)

// Acceptance criteria: a checklist per work item, who may change it, and the counts lists carry.

func critIDs(l map[string]any) []string {
	var out []string
	for _, it := range l["items"].([]any) {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func TestCriteriaCRUDOrderAndDoneAttribution(t *testing.T) {
	x := pageLinkSetup(t)
	url := x.base + "/projects/ALUR/work-items/1/criteria"

	var ids []string
	for _, text := range []string{"  Login works ", "Logout works", "Docs updated"} {
		code, c := x.ada.do("POST", url, map[string]any{"text": text}, nil)
		if code != 201 || c["done"] != false || c["done_by"] != nil || c["done_at"] != nil {
			t.Fatalf("add %q = %d %v", text, code, c)
		}
		ids = append(ids, c["id"].(string))
	}
	code, l := x.ada.do("GET", url, nil, nil)
	first := l["items"].([]any)[0].(map[string]any)
	if code != 200 || len(critIDs(l)) != 3 || first["text"] != "Login works" || first["position"] != float64(0) {
		t.Fatalf("list = %d %v", code, l)
	}

	// Checking records the actor (a different person from the author) and the time; unchecking clears both.
	code, c := x.bob.do("PATCH", url+"/"+ids[0], map[string]any{"done": true}, nil)
	if code != 200 || c["done"] != true || c["done_by"] != x.bob.id() || c["done_at"] == nil {
		t.Fatalf("check = %d %v", code, c)
	}
	at := c["done_at"]
	// Checking again changes nothing (same time, same person, no second activity row).
	code, c = x.ada.do("PATCH", url+"/"+ids[0], map[string]any{"done": true}, nil)
	if code != 200 || c["done_by"] != x.bob.id() || c["done_at"] != at {
		t.Fatalf("check twice = %d %v", code, c)
	}
	// Editing the text keeps the check.
	code, c = x.ada.do("PATCH", url+"/"+ids[0], map[string]any{"text": "Sign in works"}, nil)
	if code != 200 || c["text"] != "Sign in works" || c["done"] != true || c["done_by"] != x.bob.id() {
		t.Fatalf("edit text = %d %v", code, c)
	}
	var acts int
	x.pool.QueryRow(t.Context(), `SELECT count(*) FROM work_item_activity WHERE field = 'criterion'`).Scan(&acts)
	if acts != 1 {
		t.Fatalf("%d activity rows after one check, want 1", acts)
	}
	code, c = x.ada.do("PATCH", url+"/"+ids[0], map[string]any{"done": false}, nil)
	if code != 200 || c["done"] != false || c["done_by"] != nil || c["done_at"] != nil {
		t.Fatalf("uncheck = %d %v", code, c)
	}
	x.pool.QueryRow(t.Context(), `SELECT count(*) FROM work_item_activity WHERE field = 'criterion'`).Scan(&acts)
	if acts != 2 {
		t.Fatalf("%d activity rows after check and uncheck, want 2", acts)
	}

	// Bad text.
	for _, text := range []string{"", "   ", strings.Repeat("x", 501)} {
		if code, r := x.ada.do("POST", url, map[string]any{"text": text}, nil); code != 422 {
			t.Fatalf("text %d chars = %d %v", len(text), code, r)
		}
	}
	if code, _ := x.ada.do("PATCH", url+"/"+ids[0], map[string]any{"text": " "}, nil); code != 422 {
		t.Fatalf("blank edit = %d", code)
	}

	// Order: exactly the current set, each once.
	for name, body := range map[string][]string{
		"missing":   {ids[0], ids[1]},
		"duplicate": {ids[0], ids[0], ids[1]},
		"foreign":   {ids[0], ids[1], "00000000-0000-0000-0000-000000000000"},
		"extra":     {ids[0], ids[1], ids[2], ids[2]},
		"garbage":   {ids[0], ids[1], "nope"},
		"empty":     {},
	} {
		if code, r := x.ada.do("PUT", url+"/order", map[string]any{"ids": body}, nil); code != 422 {
			t.Fatalf("order %s = %d %v", name, code, r)
		}
	}
	code, l = x.ada.do("PUT", url+"/order", map[string]any{"ids": []string{ids[2], ids[0], ids[1]}}, nil)
	if got := critIDs(l); code != 200 || got[0] != ids[2] || got[1] != ids[0] || got[2] != ids[1] {
		t.Fatalf("reorder = %d %v", code, l)
	}
	_, l = x.ada.do("GET", url, nil, nil)
	if got := critIDs(l); got[0] != ids[2] || got[2] != ids[1] {
		t.Fatalf("order not kept: %v", got)
	}

	// Delete; a second delete and a made-up id are not found. A new one goes to the end.
	if code, _ := x.ada.do("DELETE", url+"/"+ids[2], nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := x.ada.do("DELETE", url+"/"+ids[2], nil, nil); code != 404 {
		t.Fatalf("delete twice = %d", code)
	}
	if code, _ := x.ada.do("PATCH", url+"/not-an-id", map[string]any{"done": true}, nil); code != 404 {
		t.Fatalf("bad id = %d", code)
	}
	_, n := x.ada.do("POST", url, map[string]any{"text": "Last"}, nil)
	_, l = x.ada.do("GET", url, nil, nil)
	if got := critIDs(l); len(got) != 3 || got[2] != n["id"] {
		t.Fatalf("appended = %v", got)
	}
	// Item deleted with its criteria: the rows go with it (cascade).
	x.sql(`DELETE FROM work_items WHERE title = 'ALUR item'`)
	var left int
	x.pool.QueryRow(t.Context(), `SELECT count(*) FROM work_item_criteria`).Scan(&left)
	if left != 0 {
		t.Fatalf("%d criteria left after the item went", left)
	}
}

func TestCriteriaPermissionsAndLimit(t *testing.T) {
	x := pageLinkSetup(t)
	x.sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'viewer' FROM projects WHERE identifier = 'ALUR'`, x.gus.id())
	url := x.base + "/projects/ALUR/work-items/1/criteria"
	_, c := x.ada.do("POST", url, map[string]any{"text": "One"}, nil)
	id := c["id"].(string)

	// A viewer reads and cannot change anything.
	if code, l := x.gus.do("GET", url, nil, nil); code != 200 || len(critIDs(l)) != 1 {
		t.Fatalf("viewer read = %d %v", code, l)
	}
	for name, call := range map[string]func() int{
		"add":     func() int { c, _ := x.gus.do("POST", url, map[string]any{"text": "x"}, nil); return c },
		"patch":   func() int { c, _ := x.gus.do("PATCH", url+"/"+id, map[string]any{"done": true}, nil); return c },
		"delete":  func() int { c, _ := x.gus.do("DELETE", url+"/"+id, nil, nil); return c },
		"reorder": func() int { c, _ := x.gus.do("PUT", url+"/order", map[string]any{"ids": []string{id}}, nil); return c },
	} {
		if code := call(); code != 403 {
			t.Fatalf("viewer %s = %d, want 403", name, code)
		}
	}
	// Nobody who cannot see the project (private SEC) reaches its criteria; a foreign project's item answers 404 as well.
	sec := x.base + "/projects/SEC/work-items/1/criteria"
	x.ada.do("POST", sec, map[string]any{"text": "secret"}, nil)
	for _, m := range []string{"GET", "POST"} {
		if code, _ := x.bob.do(m, sec, map[string]any{"text": "x"}, nil); code != 404 {
			t.Fatalf("member %s on a private project = %d, want 404", m, code)
		}
	}
	if code, _ := x.ada.do("GET", x.base+"/projects/ALUR/work-items/99/criteria", nil, nil); code != 404 {
		t.Fatalf("unknown item = %d", code)
	}
	// A criterion of another item is not reachable through this one.
	_, other := x.ada.do("POST", x.base+"/projects/WEB/work-items/1/criteria", map[string]any{"text": "web"}, nil)
	if code, _ := x.ada.do("PATCH", url+"/"+other["id"].(string), map[string]any{"done": true}, nil); code != 404 {
		t.Fatalf("criterion of another item = %d", code)
	}
	if code, _ := x.ada.do("DELETE", url+"/"+other["id"].(string), nil, nil); code != 404 {
		t.Fatalf("delete criterion of another item = %d", code)
	}

	// At most 50.
	for i := 1; i < 50; i++ {
		if code, r := x.ada.do("POST", url, map[string]any{"text": fmt.Sprint("c", i)}, nil); code != 201 {
			t.Fatalf("criterion %d = %d %v", i+1, code, r)
		}
	}
	if code, r := x.ada.do("POST", url, map[string]any{"text": "one too many"}, nil); code != 422 {
		t.Fatalf("51st = %d %v", code, r)
	}
}

func TestCriteriaCountsOnListsAndGet(t *testing.T) {
	x := pageLinkSetup(t)
	p := x.base + "/projects/ALUR/work-items"
	// 60 more items; every third has criteria (2 each, one done).
	for i := 2; i <= 61; i++ {
		x.ada.do("POST", p, map[string]any{"title": fmt.Sprint("item ", i)}, nil)
	}
	x.sql(`INSERT INTO work_item_criteria (id, workspace_id, work_item_id, text, position, done, created_by)
	       SELECT gen_random_uuid(), w.workspace_id, w.id, 'c' || n, n, n = 0, w.created_by
	         FROM work_items w, generate_series(0, 1) n WHERE w.sequence % 3 = 0`)
	check := func(label string, w map[string]any) {
		t.Helper()
		seq := int(w["sequence"].(float64))
		wantTotal, wantDone := 0, 0
		if seq%3 == 0 {
			wantTotal, wantDone = 2, 1
		}
		if w["criteria_total"] != float64(wantTotal) || w["criteria_done"] != float64(wantDone) {
			t.Fatalf("%s #%d: %v/%v, want %d/%d", label, seq, w["criteria_done"], w["criteria_total"], wantDone, wantTotal)
		}
	}
	code, l := x.ada.do("GET", p+"?limit=100", nil, nil)
	if code != 200 || len(l["items"].([]any)) != 61 {
		t.Fatalf("list = %d (%d items)", code, len(l["items"].([]any)))
	}
	for _, it := range l["items"].([]any) {
		check("list", it.(map[string]any))
	}
	_, one := x.ada.do("GET", p+"/3", nil, nil)
	check("get", one)
	_, none := x.ada.do("GET", p+"/1", nil, nil)
	check("get", none)

	// A person who cannot see a project never gets its items, so never their counts.
	x.ada.do("POST", x.base+"/projects/SEC/work-items/1/criteria", map[string]any{"text": "s"}, nil)
	_, bl := x.bob.do("GET", x.base+"/projects/SEC/work-items", nil, nil)
	if bl["items"] != nil && len(bl["items"].([]any)) > 0 {
		t.Fatalf("member sees the private project: %v", bl)
	}
}
