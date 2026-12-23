package server_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"alur.work/v2/internal/workitems"
)

func itemTitles(items []any) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.(map[string]any)["title"].(string))
	}
	return out
}

func TestArchivingHidesAnItemEverywhereUntilItIsRestored(t *testing.T) {
	ada, bob, _, p := engageSetup(t) // A-1 "Ship it", by ada
	ada.do("POST", p+"/work-items", map[string]any{"title": "Keep", "assignees": []string{bob.id()}}, nil)
	w := p + "/work-items/1"

	if code, _ := bob.do("POST", w+"/archive", nil, nil); code != 204 { // a member may edit
		t.Fatalf("archive = %d", code)
	}
	_, list := ada.do("GET", p+"/work-items", nil, nil)
	if got := itemTitles(list["items"].([]any)); len(got) != 1 || got[0] != "Keep" {
		t.Fatalf("list = %v, an archived item is not in it", got)
	}
	if h := hits(t, ada, "Ship"); len(h) != 0 {
		t.Fatalf("search finds an archived item: %v", h)
	}
	_, ov := ada.do("GET", p+"/overview", nil, nil)
	if ov["open"] != float64(1) {
		t.Fatalf("overview counts an archived item: %v", ov)
	}
	_, arch := ada.do("GET", p+"/archive/work-items", nil, nil)
	items := arch["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["title"] != "Ship it" || items[0].(map[string]any)["archived_at"] == nil || items[0].(map[string]any)["deleted_at"] != nil {
		t.Fatalf("archive = %v", arch)
	}
	if _, tr := ada.do("GET", p+"/trash/work-items", nil, nil); len(tr["items"].([]any)) != 0 {
		t.Fatalf("an archived item is not in the trash: %v", tr)
	}
	if code, _ := ada.do("DELETE", w+"/archive", nil, nil); code != 204 {
		t.Fatalf("restore = %d", code)
	}
	_, list = ada.do("GET", p+"/work-items", nil, nil)
	if len(list["items"].([]any)) != 2 {
		t.Fatalf("restored item is back: %v", itemTitles(list["items"].([]any)))
	}
	if _, arch = ada.do("GET", p+"/archive/work-items", nil, nil); len(arch["items"].([]any)) != 0 {
		t.Fatalf("archive after restore = %v", arch)
	}
}

func TestDeletingKeepsAnItemInTheTrashFor30Days(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob, eve := login("ada@example.com"), login("bob@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for _, u := range []*person{bob, eve} {
		sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, u.id())
	}
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	p := "/api/v2/workspaces/acme/projects/A"
	ada.do("POST", p+"/work-items", map[string]any{"title": "Mine"}, nil)                               // A-1 by ada
	ada.do("POST", p+"/work-items", map[string]any{"title": "Ada's too"}, nil)                          // A-2 by ada
	if code, _ := bob.do("POST", p+"/work-items", map[string]any{"title": "Bob's"}, nil); code != 201 { // A-3 by bob
		t.Fatalf("bob creates = %d", code)
	}

	// only the creator or a project admin deletes
	if code, _ := eve.do("DELETE", p+"/work-items/3", nil, nil); code != 403 {
		t.Fatalf("a stranger deletes = %d, want 403", code)
	}
	if code, _ := bob.do("DELETE", p+"/work-items/1", nil, nil); code != 403 {
		t.Fatalf("bob deletes ada's item = %d, want 403", code)
	}
	if code, _ := bob.do("DELETE", p+"/work-items/3", nil, nil); code != 204 {
		t.Fatalf("creator deletes = %d", code)
	}
	if code, _ := ada.do("DELETE", p+"/work-items/2", nil, nil); code != 204 { // an admin deletes anyone's
		t.Fatalf("admin deletes = %d", code)
	}
	// gone from every door
	for _, path := range []string{p + "/work-items/3/comments", p + "/work-items/3/subscription"} {
		if code, _ := bob.do("GET", path, nil, nil); code != 404 {
			t.Errorf("GET %s = %d, want 404", path, code)
		}
	}
	if code, _ := bob.do("PATCH", p+"/work-items/3", map[string]any{"title": "x"}, nil); code != 404 {
		t.Errorf("PATCH a deleted item = %d, want 404", code)
	}
	if _, l := ada.do("GET", p+"/work-items", nil, nil); len(l["items"].([]any)) != 1 {
		t.Errorf("list = %v", itemTitles(l["items"].([]any)))
	}
	if _, a := ada.do("GET", p+"/archive/work-items", nil, nil); len(a["items"].([]any)) != 0 {
		t.Errorf("a deleted item is not in the archive: %v", a)
	}
	_, tr := ada.do("GET", p+"/trash/work-items", nil, nil)
	if got := itemTitles(tr["items"].([]any)); len(got) != 2 {
		t.Fatalf("trash = %v", got)
	}
	var bobsID string
	for _, it := range tr["items"].([]any) {
		if it.(map[string]any)["title"] == "Bob's" {
			bobsID = it.(map[string]any)["id"].(string)
			if it.(map[string]any)["deleted_at"] == nil {
				t.Errorf("deleted_at missing: %v", it)
			}
		}
	}
	// restoring brings it back under its number; strangers cannot restore, members cannot purge
	if code, _ := eve.do("POST", p+"/trash/work-items/"+bobsID+"/restore", nil, nil); code != 204 { // may edit
		t.Fatalf("restore = %d", code)
	}
	if code, _ := ada.do("POST", p+"/trash/work-items/"+bobsID+"/restore", nil, nil); code != 404 {
		t.Fatalf("restore twice = %d, want 404", code)
	}
	if _, r := bob.do("GET", p+"/work-items/3", nil, nil); r["title"] != "Bob's" || r["identifier"] != "A-3" {
		t.Fatalf("restored = %v", r)
	}
	if code, _ := bob.do("DELETE", p+"/work-items/3", nil, nil); code != 204 {
		t.Fatal("delete again")
	}
	_, tr = ada.do("GET", p+"/trash/work-items", nil, nil)
	for _, it := range tr["items"].([]any) {
		if it.(map[string]any)["title"] == "Bob's" {
			bobsID = it.(map[string]any)["id"].(string)
		}
	}
	if code, _ := bob.do("DELETE", p+"/trash/work-items/"+bobsID, nil, nil); code != 403 {
		t.Fatalf("a member purges = %d, want 403", code)
	}
	if code, _ := ada.do("DELETE", p+"/trash/work-items/"+bobsID, nil, nil); code != 204 {
		t.Fatalf("admin purges = %d", code)
	}
	if _, tr = ada.do("GET", p+"/trash/work-items", nil, nil); len(itemTitles(tr["items"].([]any))) != 1 {
		t.Fatalf("trash after purge = %v", itemTitles(tr["items"].([]any)))
	}
	// a live item cannot be purged through the trash
	if code, _ := ada.do("DELETE", p+"/trash/work-items/"+itemID(t, ada, p, 1), nil, nil); code != 404 {
		t.Fatalf("purging a live item = %d, want 404", code)
	}

	// what has been in the trash for more than 30 days goes by itself; younger stays
	sql(`UPDATE work_items SET deleted_at = now() - interval '31 days' WHERE title = 'Ada''s too'`)
	ada.do("POST", p+"/work-items", map[string]any{"title": "Young"}, nil)
	ada.do("DELETE", p+"/work-items/4", nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go workitems.RunPurge(ctx, e.pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eventually(t, "the old item to be purged", func() bool {
		_, tr := ada.do("GET", p+"/trash/work-items", nil, nil)
		return len(tr["items"].([]any)) == 1
	})
	time.Sleep(200 * time.Millisecond)
	if _, tr = ada.do("GET", p+"/trash/work-items", nil, nil); itemTitles(tr["items"].([]any))[0] != "Young" {
		t.Fatalf("the young one stays: %v", tr)
	}
}

func itemID(t *testing.T, p *person, project string, seq int) string {
	t.Helper()
	_, r := p.do("GET", project+"/work-items/"+string(rune('0'+seq)), nil, nil)
	id, _ := r["id"].(string)
	if id == "" {
		t.Fatalf("no item %d: %v", seq, r)
	}
	return id
}
