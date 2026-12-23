package server_test

import (
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
)

// sortedIDsOf sorts the string ids of a JSON array value.
func sortedIDsOf(v any) []string {
	if v == nil {
		return []string{}
	}
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	sort.Strings(out)
	return out
}

// eqIDs reports whether got is exactly the wanted ids, in any order.
func eqIDs(got []string, want ...string) bool {
	sorted := append([]string(nil), want...)
	sort.Strings(sorted)
	if sorted == nil {
		sorted = []string{}
	}
	if got == nil {
		got = []string{}
	}
	return sameStrings(got, sorted)
}

func restLabelIDs(t *testing.T, p *person, itemPath string) []string {
	t.Helper()
	code, got := p.do("GET", itemPath+"/labels", nil, nil)
	if code != 200 {
		t.Fatalf("GET labels of %s = %d %v", itemPath, code, got)
	}
	return sortedIDsOf(got["label_ids"])
}

// labelActivity counts the label rows of an item's activity and keys them by old|new.
func labelActivity(t *testing.T, p *person, itemPath string) (map[string]int, map[string]bool) {
	t.Helper()
	_, r := p.do("GET", itemPath+"/activity", nil, nil)
	rows := map[string]int{}
	actors := map[string]bool{}
	for _, a := range r["items"].([]any) {
		m := a.(map[string]any)
		if m["field"] != "label" {
			continue
		}
		rows[m["old"].(string)+"|"+m["new"].(string)]++
		actors[m["actor"].(string)] = true
	}
	return rows, actors
}

func TestLabelDeltaOverHTTP(t *testing.T) {
	_, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "IDEA", "name": "Idea"}, nil)
	p := "/api/v2/workspaces/acme/projects/ALUR"
	item := p + "/work-items/1"
	ada.do("POST", p+"/work-items", map[string]any{"title": "One"}, nil)

	mkLabel := func(project, name string) string {
		code, l := ada.do("POST", project+"/labels", map[string]any{"name": name}, nil)
		if code != 201 {
			t.Fatalf("create label %s = %d %v", name, code, l)
		}
		return l["id"].(string)
	}
	bug := mkLabel(p, "Bug")
	ux := mkLabel(p, "UX")
	docs := mkLabel(p, "Docs")
	foreign := mkLabel("/api/v2/workspaces/acme/projects/IDEA", "Other")

	delta := func(body map[string]any) (int, map[string]any) {
		return ada.do("PATCH", item+"/labels", body, nil)
	}
	wantLabels := func(want ...string) {
		t.Helper()
		if got := restLabelIDs(t, ada, item); !eqIDs(got, want...) {
			t.Fatalf("labels = %v, want %v", got, want)
		}
	}

	// Baseline through the replace endpoint, then deltas on top of it.
	if code, _ := ada.do("PUT", item+"/labels", map[string]any{"label_ids": []string{bug, ux}}, nil); code != 200 {
		t.Fatalf("PUT labels = %d", code)
	}
	if code, got := delta(map[string]any{"add_label_ids": []string{docs}}); code != 200 || !eqIDs(sortedIDsOf(got["label_ids"]), bug, ux, docs) {
		t.Fatalf("add-only delta = %d %v", code, got)
	}
	wantLabels(bug, ux, docs)
	if code, got := delta(map[string]any{"remove_label_ids": []string{bug}}); code != 200 || !eqIDs(sortedIDsOf(got["label_ids"]), ux, docs) {
		t.Fatalf("remove-only delta = %d %v", code, got)
	}
	wantLabels(ux, docs)
	// Add and remove in one call; the untouched Docs label stays.
	if code, got := delta(map[string]any{"add_label_ids": []string{bug}, "remove_label_ids": []string{ux}}); code != 200 || !eqIDs(sortedIDsOf(got["label_ids"]), bug, docs) {
		t.Fatalf("add+remove delta = %d %v", code, got)
	}
	wantLabels(bug, docs)

	// A no-op delta (add present, remove absent) writes and records nothing.
	before, _ := labelActivity(t, ada, item)
	if code, _ := delta(map[string]any{"add_label_ids": []string{bug}, "remove_label_ids": []string{ux}}); code != 200 {
		t.Fatalf("no-op delta = %d", code)
	}
	if after, _ := labelActivity(t, ada, item); len(after) != len(before) {
		t.Fatalf("no-op delta recorded activity: %v -> %v", before, after)
	}
	wantLabels(bug, docs)

	// Duplicates within a list collapse to one change.
	if code, _ := delta(map[string]any{"add_label_ids": []string{ux, ux}}); code != 200 {
		t.Fatalf("duplicate delta = %d", code)
	}
	wantLabels(bug, docs, ux)
	rows, actors := labelActivity(t, ada, item)
	wantRows := map[string]int{"|Bug": 2, "Bug|": 1, "|UX": 2, "UX|": 1, "|Docs": 1}
	if len(rows) != len(wantRows) {
		t.Fatalf("label activity = %v, want %v", rows, wantRows)
	}
	for k, n := range wantRows {
		if rows[k] != n {
			t.Fatalf("label activity %q = %d, want %d (%v)", k, rows[k], n, rows)
		}
	}
	if len(actors) != 1 || !actors["ada@example.com"] {
		t.Fatalf("label activity actors = %v, want only ada", actors)
	}

	// Refusals write nothing.
	refused := []struct {
		name string
		body map[string]any
	}{
		{"overlap", map[string]any{"add_label_ids": []string{bug}, "remove_label_ids": []string{bug}}},
		{"both empty", map[string]any{}},
		{"both empty lists", map[string]any{"add_label_ids": []string{}, "remove_label_ids": []string{}}},
		{"foreign label", map[string]any{"add_label_ids": []string{foreign}}},
		{"unknown uuid", map[string]any{"add_label_ids": []string{"00000000-0000-0000-0000-000000000099"}}},
		{"not a uuid", map[string]any{"add_label_ids": []string{"not-a-uuid"}}},
	}
	for _, tc := range refused {
		if code, got := delta(tc.body); code != 422 {
			t.Errorf("%s: delta = %d %v, want 422", tc.name, code, got)
		}
		wantLabels(bug, docs, ux)
	}
	// Over 50 entries in one list.
	many := make([]string, 51)
	for i := range many {
		many[i] = bug
	}
	if code, _ := delta(map[string]any{"add_label_ids": many}); code != 422 {
		t.Errorf("51 adds = %d, want 422", code)
	}
	wantLabels(bug, docs, ux)
	// A valid add paired with a foreign remove rejects the whole call: no partial write.
	fresh := mkLabel(p, "Fresh")
	if code, _ := delta(map[string]any{"add_label_ids": []string{fresh}, "remove_label_ids": []string{foreign}}); code != 422 {
		t.Errorf("valid+foreign delta = %d, want 422", code)
	}
	wantLabels(bug, docs, ux)
	// A deleted label's id is not a label of this project any more.
	temp := mkLabel(p, "Temp")
	if code, _ := ada.do("DELETE", p+"/labels/"+temp, nil, nil); code != 204 {
		t.Fatalf("delete temp label = %d", code)
	}
	if code, _ := delta(map[string]any{"add_label_ids": []string{temp}}); code != 422 {
		t.Errorf("deleted label delta = %d, want 422", code)
	}
	wantLabels(bug, docs, ux)

	// A viewer may read labels but not delta them; a stranger sees nothing.
	bob := login("bob@example.com")
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("PUT", p+"/members/"+bob.id(), map[string]any{"role": "viewer"}, nil)
	if code, _ := bob.do("PATCH", item+"/labels", map[string]any{"add_label_ids": []string{fresh}}, nil); code != 403 {
		t.Errorf("viewer delta = %d, want 403", code)
	}
	if got := restLabelIDs(t, bob, item); !eqIDs(got, bug, docs, ux) {
		t.Errorf("viewer reads labels = %v", got)
	}
	eve := login("eve@example.com")
	if code, _ := eve.do("PATCH", item+"/labels", map[string]any{"add_label_ids": []string{fresh}}, nil); code != 404 {
		t.Errorf("stranger delta = %d, want 404", code)
	}
	wantLabels(bug, docs, ux)
}

func TestLabelDeltaConcurrentAdds(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	p := "/api/v2/workspaces/acme/projects/ALUR"
	item := p + "/work-items/1"
	ada.do("POST", p+"/work-items", map[string]any{"title": "One"}, nil)
	mkLabel := func(name string) string {
		_, l := ada.do("POST", p+"/labels", map[string]any{"name": name}, nil)
		return l["id"].(string)
	}
	base, x, y := mkLabel("Base"), mkLabel("Xray"), mkLabel("Yankee")
	if code, _ := ada.do("PUT", item+"/labels", map[string]any{"label_ids": []string{base}}, nil); code != 200 {
		t.Fatalf("seed labels = %d", code)
	}

	// Two deltas at once: both adds must persist. This proves concurrent adds
	// both land; it does not prove the row lock — the insert-only delta would
	// pass without it. The lock is taken by inspection (same
	// GetWorkItemForUpdate as Update), not discriminated by this test.
	var open atomic.Bool
	var mu sync.Mutex
	var gotCodes []int
	var wg sync.WaitGroup
	for _, id := range []string{x, y} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			for !open.Load() {
				runtime.Gosched()
			}
			code, _ := ada.do("PATCH", item+"/labels", map[string]any{"add_label_ids": []string{id}}, nil)
			mu.Lock()
			gotCodes = append(gotCodes, code)
			mu.Unlock()
		}(id)
	}
	open.Store(true)
	wg.Wait()
	if len(gotCodes) != 2 {
		t.Fatalf("concurrent delta codes = %v, want two 200s", gotCodes)
	}
	for _, code := range gotCodes {
		if code != 200 {
			t.Errorf("concurrent delta = %d, want 200", code)
		}
	}
	if got := restLabelIDs(t, ada, item); !eqIDs(got, base, x, y) {
		t.Fatalf("labels after concurrent deltas = %v, want base+x+y", got)
	}
}
