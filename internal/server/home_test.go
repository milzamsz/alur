package server_test

import (
	"net/url"
	"strings"
	"testing"
)

func TestQuickLinksArePrivateAndChecked(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme/quick-links"

	code, l := ada.do("POST", base, map[string]any{"title": "Docs", "url": "https://docs.example.com/start"}, nil)
	if code != 201 || l["title"] != "Docs" {
		t.Fatalf("create = %d %v", code, l)
	}
	id := l["id"].(string)
	// no title: the host stands in
	if code, r := ada.do("POST", base, map[string]any{"url": "https://www.example.org/a/b"}, nil); code != 201 || r["title"] != "example.org" {
		t.Fatalf("a link without a title = %d %v", code, r)
	}
	for name, u := range map[string]string{"javascript": "javascript:alert(1)", "no scheme": "example.com", "ftp": "ftp://example.com", "empty": "", "data": "data:text/html,x", "long": "https://example.com/" + strings.Repeat("a", 2000)} {
		if code, _ := ada.do("POST", base, map[string]any{"title": "x", "url": u}, nil); code != 422 {
			t.Errorf("a %s address = %d, want 422", name, code)
		}
	}
	if code, _ := ada.do("POST", base, map[string]any{"title": strings.Repeat("t", 201), "url": "https://example.com"}, nil); code != 422 {
		t.Errorf("a long title = %d, want 422", code)
	}
	// change: a title alone keeps the address; a bad address is refused
	if code, r := ada.do("PATCH", base+"/"+id, map[string]any{"title": "Handbook"}, nil); code != 200 || r["title"] != "Handbook" || r["url"] != "https://docs.example.com/start" {
		t.Fatalf("retitle = %d %v", code, r)
	}
	if code, _ := ada.do("PATCH", base+"/"+id, map[string]any{"url": "javascript:x"}, nil); code != 422 {
		t.Errorf("a bad address on change = %d, want 422", code)
	}
	if code, _ := ada.do("PATCH", base+"/"+id, map[string]any{"title": "  "}, nil); code != 422 {
		t.Errorf("a blank title on change = %d, want 422", code)
	}

	// private
	if _, bl := bob.do("GET", base, nil, nil); len(bl["items"].([]any)) != 0 {
		t.Fatalf("Bob sees Ada's links: %v", bl)
	}
	if code, _ := bob.do("PATCH", base+"/"+id, map[string]any{"title": "mine"}, nil); code != 404 {
		t.Fatalf("Bob changed Ada's link = %d", code)
	}
	if code, _ := bob.do("DELETE", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("Bob deleted Ada's link = %d", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("delete twice = %d", code)
	}
}

func TestQuickLinkCountIsCapped(t *testing.T) {
	_, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO quick_links (id, workspace_id, owner_id, title, url) SELECT gen_random_uuid(), w.id, $1, 'l', 'https://example.com' FROM workspaces w, generate_series(1, 50) WHERE w.slug = 'acme'`, ada.id())
	if code, _ := ada.do("POST", "/api/v2/workspaces/acme/quick-links", map[string]any{"url": "https://example.com/x"}, nil); code != 409 {
		t.Fatalf("the 51st link = %d, want 409", code)
	}
}

func TestRecentsShowOnlyWhatThePersonMayStillOpen(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	_, item := ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "Public thing"}, nil)
	_, secret := ada.do("POST", "/api/v2/workspaces/acme/projects/SEC/work-items", map[string]any{"title": "Secret thing"}, nil)
	_, projA := ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR", nil, nil)
	_, projS := ada.do("GET", "/api/v2/workspaces/acme/projects/SEC", nil, nil)
	_, wiki := ada.do("POST", "/api/v2/workspaces/acme/wiki/pages", map[string]any{"title": "Handbook"}, nil)
	visit := func(p *person, kind, id string) int {
		c, _ := p.do("POST", "/api/v2/workspaces/acme/recents", map[string]any{"kind": kind, "id": id}, nil)
		return c
	}
	list := func(p *person, q string) []any {
		_, r := p.do("GET", "/api/v2/workspaces/acme/recents"+q, nil, nil)
		return r["items"].([]any)
	}
	titles := func(items []any) []string {
		out := []string{}
		for _, it := range items {
			out = append(out, it.(map[string]any)["title"].(string))
		}
		return out
	}

	// Ada opens things in turn: the newest is first, and opening one again moves it up
	for _, v := range [][2]string{{"project", projA["id"].(string)}, {"work_item", item["id"].(string)}, {"page", wiki["id"].(string)}, {"work_item", secret["id"].(string)}, {"project", projS["id"].(string)}} {
		if code := visit(ada, v[0], v[1]); code != 204 {
			t.Fatalf("visit %v = %d", v, code)
		}
	}
	visit(ada, "work_item", item["id"].(string))
	got := titles(list(ada, ""))
	if want := []string{"Public thing", "Secret", "Secret thing", "Handbook", "Alur"}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("Ada's recents = %v, want %v", got, want)
	}
	first := list(ada, "")[0].(map[string]any)
	if first["label"] != "ALUR-1" || first["project"] != "ALUR" || first["kind"] != "work_item" || first["sequence"] != float64(1) {
		t.Fatalf("a work item says where it lives: %v", first)
	}
	if got := titles(list(ada, "?kind=page")); len(got) != 1 || got[0] != "Handbook" {
		t.Fatalf("pages only = %v", got)
	}

	// Bob opens the same ids: he can only get back what he may open (he is not in the private project)
	for _, v := range [][2]string{{"work_item", item["id"].(string)}, {"work_item", secret["id"].(string)}, {"project", projS["id"].(string)}, {"page", wiki["id"].(string)}} {
		visit(bob, v[0], v[1])
	}
	if got := titles(list(bob, "")); strings.Join(got, "|") != "Handbook|Public thing" {
		t.Fatalf("Bob's recents = %v, want only what he may open", got)
	}
	// a guest has no wiki
	visit(gus, "page", wiki["id"].(string))
	if got := list(gus, ""); len(got) != 0 {
		t.Fatalf("a guest sees wiki pages in recents: %v", got)
	}
	// Ada's list is hers: Bob's visits did not touch it, and access lost later hides the entry
	sql(`UPDATE projects SET archived_at = now() WHERE identifier = 'ALUR'`)
	if got := titles(list(ada, "")); strings.Contains(strings.Join(got, "|"), "Public thing") || strings.Contains(strings.Join(got, "|"), "Alur") {
		t.Fatalf("an archived project's items still show: %v", got)
	}

	// checks
	if code := visit(ada, "work_item", "00000000-0000-0000-0000-000000000000"); code != 404 {
		t.Errorf("a visit to nothing = %d, want 404", code)
	}
	if code := visit(ada, "dashboard", item["id"].(string)); code != 422 {
		t.Errorf("a made-up kind = %d, want 422", code)
	}
	if code, _ := ada.do("GET", "/api/v2/workspaces/acme/recents?kind="+url.QueryEscape("x"), nil, nil); code != 422 {
		t.Errorf("a made-up filter = %d, want 422", code)
	}
	eve := login("eve@example.com")
	if code, _ := eve.do("GET", "/api/v2/workspaces/acme/recents", nil, nil); code != 404 {
		t.Errorf("a stranger = %d, want 404", code)
	}
}

func TestRecentsKeepTheNewestFifty(t *testing.T) {
	e, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	for i := 0; i < 55; i++ {
		ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "i"}, nil)
	}
	// 55 visits, ALUR-1 the newest and ALUR-55 the oldest
	sql(`INSERT INTO recent_visits (workspace_id, user_id, kind, entity_id, visited_at) SELECT w.workspace_id, $1, 'work_item', w.id, now() - (w.sequence || ' minutes')::interval FROM work_items w`, ada.id())
	_, one := ada.do("GET", "/api/v2/workspaces/acme/work-items/ALUR-1", nil, nil)
	if code, _ := ada.do("POST", "/api/v2/workspaces/acme/recents", map[string]any{"kind": "work_item", "id": one["id"]}, nil); code != 204 {
		t.Fatalf("visit = %d", code)
	}
	var kept, oldest int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE entity_id = (SELECT id FROM work_items WHERE sequence = 55)) FROM recent_visits`).Scan(&kept, &oldest); err != nil {
		t.Fatal(err)
	}
	if kept != 50 || oldest != 0 {
		t.Fatalf("kept %d visits (the oldest still there: %d), want the newest 50", kept, oldest)
	}
	if _, r := ada.do("GET", "/api/v2/workspaces/acme/recents", nil, nil); len(r["items"].([]any)) != 20 {
		t.Fatalf("the list shows 20, got %d", len(r["items"].([]any)))
	}
}

func TestFavoritesArePrivateAndOnlyShowWhatMayBeOpened(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	_, item := ada.do("POST", "/api/v2/workspaces/acme/projects/A/work-items", map[string]any{"title": "Ship it"}, nil)
	_, hidden := ada.do("POST", "/api/v2/workspaces/acme/projects/S/work-items", map[string]any{"title": "Hidden"}, nil)
	_, projects := ada.do("GET", "/api/v2/workspaces/acme/projects", nil, nil)
	var alpha string
	for _, p := range projects["items"].([]any) {
		if p.(map[string]any)["identifier"] == "A" {
			alpha = p.(map[string]any)["id"].(string)
		}
	}
	base := "/api/v2/workspaces/acme/favorites"
	star := func(who *person, kind, id string) int {
		c, _ := who.do("PUT", base+"/"+kind+"/"+id, nil, nil)
		return c
	}

	for _, k := range []struct{ kind, id string }{{"work_item", item["id"].(string)}, {"project", alpha}, {"work_item", hidden["id"].(string)}} {
		if c := star(ada, k.kind, k.id); c != 204 {
			t.Fatalf("star %s = %d", k.kind, c)
		}
	}
	if c := star(ada, "work_item", item["id"].(string)); c != 204 { // starring again is fine
		t.Fatalf("star twice = %d", c)
	}
	// Bob stars the same project, and something that does not exist, and a kind that is not one
	if c := star(bob, "project", alpha); c != 204 {
		t.Fatalf("bob stars = %d", c)
	}
	if c := star(bob, "work_item", "00000000-0000-0000-0000-000000000001"); c != 404 {
		t.Errorf("a thing that is not there = %d, want 404", c)
	}
	if c := star(bob, "cycle", alpha); c != 404 {
		t.Errorf("a kind that is not supported = %d, want 404", c)
	}

	_, mine := ada.do("GET", base, nil, nil)
	items := mine["items"].([]any)
	if len(items) != 3 || items[0].(map[string]any)["label"] == "" {
		t.Fatalf("ada's favorites = %v", items)
	}
	_, theirs := bob.do("GET", base, nil, nil)
	got := theirs["items"].([]any)
	if len(got) != 1 || got[0].(map[string]any)["kind"] != "project" || got[0].(map[string]any)["title"] != "Alpha" {
		t.Fatalf("bob sees only his own star: %v", got)
	}
	// Bob has not starred the hidden item, and could not see it if he had
	sql(`INSERT INTO favorites (workspace_id, user_id, kind, entity_id) SELECT w.workspace_id, $1, 'work_item', w.id FROM work_items w WHERE w.title = 'Hidden'`, bob.id())
	if _, theirs = bob.do("GET", base, nil, nil); len(theirs["items"].([]any)) != 1 {
		t.Fatalf("bob sees a favorite in a project he cannot open: %v", theirs)
	}
	// removing is private and repeatable
	if c, _ := bob.do("DELETE", base+"/project/"+alpha, nil, nil); c != 204 {
		t.Fatalf("unstar = %d", c)
	}
	if c, _ := bob.do("DELETE", base+"/project/"+alpha, nil, nil); c != 204 {
		t.Fatalf("unstar twice = %d", c)
	}
	if _, mine = ada.do("GET", base, nil, nil); len(mine["items"].([]any)) != 3 {
		t.Fatalf("bob's unstar did not touch ada's: %v", mine)
	}
	// an archived item drops out
	ada.do("POST", "/api/v2/workspaces/acme/projects/A/work-items/1/archive", nil, nil)
	if _, mine = ada.do("GET", base, nil, nil); len(mine["items"].([]any)) != 2 {
		t.Fatalf("an archived item stays in favorites: %v", mine)
	}
}

func TestFavoriteFoldersAndOrderArePrivate(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "B", "name": "Beta"}, nil)
	_, projects := ada.do("GET", "/api/v2/workspaces/acme/projects", nil, nil)
	ids := map[string]string{}
	for _, p := range projects["items"].([]any) {
		ids[p.(map[string]any)["identifier"].(string)] = p.(map[string]any)["id"].(string)
	}
	base := "/api/v2/workspaces/acme/favorites"
	ada.do("PUT", base+"/project/"+ids["A"], nil, nil)
	ada.do("PUT", base+"/project/"+ids["B"], nil, nil)

	c, folder := ada.do("POST", base+"/folders", map[string]string{"name": "  Clients "}, nil)
	if c != 201 || folder["name"] != "Clients" {
		t.Fatalf("create folder = %d %v", c, folder)
	}
	if c, _ := ada.do("POST", base+"/folders", map[string]string{"name": " "}, nil); c != 422 {
		t.Errorf("an empty name = %d, want 422", c)
	}
	fid := folder["id"].(string)

	// Put Beta in the folder and Alpha after it at the top level
	order := map[string]any{"folders": []string{fid}, "items": []map[string]any{{"kind": "project", "id": ids["B"], "folder_id": fid}, {"kind": "project", "id": ids["A"], "folder_id": nil}}}
	if c, _ := ada.do("PUT", base+"/order", order, nil); c != 204 {
		t.Fatalf("order = %d", c)
	}
	_, mine := ada.do("GET", base, nil, nil)
	items := mine["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["title"] != "Beta" || items[0].(map[string]any)["folder_id"] != fid || items[1].(map[string]any)["folder_id"] != nil {
		t.Fatalf("favorites after ordering = %v", items)
	}
	if fs := mine["folders"].([]any); len(fs) != 1 {
		t.Fatalf("folders = %v", fs)
	}
	// Bob sees none of it, and cannot use or touch Ada's folder
	_, theirs := bob.do("GET", base, nil, nil)
	if len(theirs["folders"].([]any)) != 0 {
		t.Fatalf("bob sees ada's folders: %v", theirs)
	}
	if c, _ := bob.do("PUT", base+"/order", order, nil); c != 422 {
		t.Errorf("bob using ada's folder = %d, want 422", c)
	}
	if c, _ := bob.do("PATCH", base+"/folders/"+fid, map[string]string{"name": "x"}, nil); c != 404 {
		t.Errorf("bob renaming ada's folder = %d, want 404", c)
	}
	if c, _ := bob.do("DELETE", base+"/folders/"+fid, nil, nil); c != 404 {
		t.Errorf("bob deleting ada's folder = %d, want 404", c)
	}
	// Rename, then delete: the favorites stay, at the top level
	if c, r := ada.do("PATCH", base+"/folders/"+fid, map[string]string{"name": "Work"}, nil); c != 200 || r["name"] != "Work" {
		t.Fatalf("rename = %d %v", c, r)
	}
	if c, _ := ada.do("DELETE", base+"/folders/"+fid, nil, nil); c != 204 {
		t.Fatalf("delete folder = %d", c)
	}
	_, mine = ada.do("GET", base, nil, nil)
	for _, it := range mine["items"].([]any) {
		if it.(map[string]any)["folder_id"] != nil {
			t.Fatalf("a favorite is still in a deleted folder: %v", mine)
		}
	}
	if len(mine["items"].([]any)) != 2 {
		t.Fatalf("deleting a folder lost favorites: %v", mine)
	}

	// the project list order
	po := "/api/v2/workspaces/acme/project-order"
	if c, r := ada.do("GET", po, nil, nil); c != 200 || len(r["ids"].([]any)) != 0 {
		t.Fatalf("an unordered list = %d %v", c, r)
	}
	if c, _ := ada.do("PUT", po, map[string]any{"ids": []string{ids["B"], ids["A"], ids["B"], "00000000-0000-0000-0000-000000000001"}}, nil); c != 204 {
		t.Fatalf("put project order = %d", c)
	}
	_, r := ada.do("GET", po, nil, nil)
	if got := r["ids"].([]any); len(got) != 2 || got[0] != ids["B"] || got[1] != ids["A"] {
		t.Fatalf("project order = %v", got)
	}
	if _, r := bob.do("GET", po, nil, nil); len(r["ids"].([]any)) != 0 {
		t.Fatalf("bob sees ada's order: %v", r)
	}
}
