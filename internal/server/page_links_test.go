package server_test

import (
	"os"
	"strings"
	"testing"
)

// Pages linked to work items: a real link between an item and a page, the rules for who may make it, and
// the backlinks a page shows.

type pageLinkEnv struct {
	*env
	ada, bob, gus *person
	sql           func(string, ...any)
	login         func(string) *person
	base          string
	wiki, alur    string // a wiki page and a page of ALUR
	web           string // a page of WEB
	secret        string // a restricted wiki page only ada can see
}

func pageLinkSetup(t *testing.T) *pageLinkEnv {
	t.Helper()
	e, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "WEB", "name": "Web"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	for _, p := range []string{"ALUR", "WEB", "SEC"} {
		if code, r := ada.do("POST", base+"/projects/"+p+"/work-items", map[string]any{"title": p + " item"}, nil); code != 201 {
			t.Fatalf("item %s = %d %v", p, code, r)
		}
	}
	mk := func(path, title string) string {
		code, p := ada.do("POST", base+path, map[string]any{"title": title}, nil)
		if code != 201 {
			t.Fatalf("page %s = %d %v", title, code, p)
		}
		return p["id"].(string)
	}
	x := &pageLinkEnv{env: e, ada: ada, bob: bob, gus: gus, sql: sql, login: login, base: base}
	x.wiki, x.alur, x.web = mk("/wiki/pages", "Handbook"), mk("/projects/ALUR/pages", "Design"), mk("/projects/WEB/pages", "Site")
	x.secret = mk("/wiki/pages", "Salaries")
	sql(`UPDATE pages SET restricted = true WHERE id = $1`, x.secret)
	return x
}

func (x *pageLinkEnv) pages(p *person, project string, seq int) string {
	return x.base + "/projects/" + project + "/work-items/" + string(rune('0'+seq)) + "/pages"
}

func linkedIDs(l map[string]any) []string {
	var out []string
	for _, it := range l["items"].([]any) {
		out = append(out, it.(map[string]any)["page_id"].(string))
	}
	return out
}

func TestPageLinksAreIdempotentAndUnlinkKeepsThePage(t *testing.T) {
	x := pageLinkSetup(t)
	url := x.pages(x.ada, "ALUR", 1)

	code, first := x.ada.do("POST", url, map[string]any{"page_id": x.wiki}, nil)
	if code != 200 || first["page_id"] != x.wiki || first["title"] != "Handbook" || first["project"] != nil || first["archived"] != false || first["linked_by"] != x.ada.id() {
		t.Fatalf("link wiki page = %d %v", code, first)
	}
	code, proj := x.ada.do("POST", url, map[string]any{"page_id": x.alur}, nil)
	if code != 200 || proj["project"] != "ALUR" {
		t.Fatalf("link project page = %d %v", code, proj)
	}
	// Linking twice is not an error, returns the same link and adds nothing (not even an activity row).
	code, again := x.ada.do("POST", url, map[string]any{"page_id": x.wiki}, nil)
	if code != 200 || again["linked_at"] != first["linked_at"] {
		t.Fatalf("second link = %d %v (first %v)", code, again, first)
	}
	_, l := x.ada.do("GET", url, nil, nil)
	if got := linkedIDs(l); len(got) != 2 || got[0] != x.wiki || got[1] != x.alur {
		t.Fatalf("list = %v", l)
	}
	var rows int
	x.pool.QueryRow(t.Context(), `SELECT count(*) FROM work_item_pages`).Scan(&rows)
	if rows != 2 {
		t.Fatalf("%d link rows, want 2", rows)
	}

	// page_count counts the links, in the list and on the single item.
	_, list := x.ada.do("GET", x.base+"/projects/ALUR/work-items", nil, nil)
	if pc := list["items"].([]any)[0].(map[string]any)["page_count"]; pc != float64(2) {
		t.Fatalf("page_count = %v", pc)
	}

	// The activity records both links, once each.
	_, act := x.ada.do("GET", x.base+"/projects/ALUR/work-items/1/activity", nil, nil)
	n := 0
	for _, a := range act["items"].([]any) {
		if a.(map[string]any)["field"] == "page" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("%d page activity rows, want 2: %v", n, act)
	}

	// Unlink removes only the link.
	if code, _ := x.ada.do("DELETE", url+"/"+x.wiki, nil, nil); code != 204 {
		t.Fatalf("unlink = %d", code)
	}
	if code, _ := x.ada.do("DELETE", url+"/"+x.wiki, nil, nil); code != 404 {
		t.Fatalf("unlink again = %d", code)
	}
	if code, _ := x.ada.do("DELETE", url+"/"+x.web, nil, nil); code != 404 {
		t.Fatalf("unlink a page that was never linked = %d", code)
	}
	if code, p := x.ada.do("GET", x.base+"/pages/"+x.wiki, nil, nil); code != 200 || p["title"] != "Handbook" {
		t.Fatalf("the page after unlink = %d %v", code, p)
	}
	_, l = x.ada.do("GET", url, nil, nil)
	if got := linkedIDs(l); len(got) != 1 || got[0] != x.alur {
		t.Fatalf("list after unlink = %v", l)
	}

	// An archived page stays listed and is flagged.
	if code, _ := x.ada.do("DELETE", x.base+"/pages/"+x.alur, nil, nil); code != 204 {
		t.Fatalf("archive page = %d", code)
	}
	_, l = x.ada.do("GET", url, nil, nil)
	items := l["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["archived"] != true {
		t.Fatalf("archived page not listed and flagged: %v", l)
	}
	// ... while an archived page cannot be linked anew: like everywhere else it looks absent.
	if code, _ := x.ada.do("POST", url, map[string]any{"page_id": x.alur}, nil); code != 404 {
		t.Fatalf("link an archived page = %d", code)
	}
}

func TestPageLinkRules(t *testing.T) {
	x := pageLinkSetup(t)
	url := x.pages(x.ada, "ALUR", 1)

	// A page of another project is refused on page_id; nothing is linked.
	code, r := x.ada.do("POST", url, map[string]any{"page_id": x.web}, nil)
	if code != 422 || r["error"].(map[string]any)["fields"].(map[string]any)["page_id"] == nil {
		t.Fatalf("other project = %d %v", code, r)
	}
	// A page the actor cannot see looks absent, an unknown page too, and a bad body is a validation error.
	if code, _ := x.bob.do("POST", url, map[string]any{"page_id": x.secret}, nil); code != 404 {
		t.Fatalf("restricted page = %d", code)
	}
	if code, _ := x.ada.do("POST", url, map[string]any{"page_id": "00000000-0000-0000-0000-000000000000"}, nil); code != 404 {
		t.Fatalf("unknown page = %d", code)
	}
	if code, _ := x.ada.do("POST", url, map[string]any{"page_id": "nope"}, nil); code != 422 {
		t.Fatalf("bad id = %d", code)
	}
	// An item of a project the actor cannot see looks absent.
	if code, _ := x.bob.do("POST", x.pages(x.bob, "SEC", 1), map[string]any{"page_id": x.wiki}, nil); code != 404 {
		t.Fatalf("private project item = %d", code)
	}
	// A member of a public project may link.
	if code, _ := x.bob.do("POST", url, map[string]any{"page_id": x.wiki}, nil); code != 200 {
		t.Fatalf("member link = %d", code)
	}
	// A guest sees nothing until a project is shared with them; as a viewer they may read the links but not change them.
	if code, _ := x.gus.do("GET", url, nil, nil); code != 404 {
		t.Fatalf("guest without a grant = %d", code)
	}
	x.ada.do("PUT", x.base+"/projects/ALUR/members/"+x.gus.id(), map[string]any{"role": "viewer"}, nil)
	if code, _ := x.gus.do("POST", url, map[string]any{"page_id": x.alur}, nil); code != 403 {
		t.Fatalf("viewer link = %d", code)
	}
	if code, _ := x.gus.do("DELETE", url+"/"+x.wiki, nil, nil); code != 403 {
		t.Fatalf("viewer unlink = %d", code)
	}
	// The guest reads the item's links but never the titles of wiki pages, which are closed to guests.
	code, l := x.gus.do("GET", url, nil, nil)
	if code != 200 || len(l["items"].([]any)) != 0 {
		t.Fatalf("guest list = %d %v", code, l)
	}
	// And the restricted page does not show to a member, even when ada linked it.
	x.ada.do("POST", url, map[string]any{"page_id": x.secret}, nil)
	_, l = x.bob.do("GET", url, nil, nil)
	for _, id := range linkedIDs(l) {
		if id == x.secret {
			t.Fatalf("a restricted page is listed to a member: %v", l)
		}
	}
	_, l = x.ada.do("GET", url, nil, nil)
	if len(linkedIDs(l)) != 2 {
		t.Fatalf("ada's list = %v", l)
	}
	// Unlinking a page you cannot see is 404 and leaves the link.
	if code, _ := x.bob.do("DELETE", url+"/"+x.secret, nil, nil); code != 404 {
		t.Fatalf("unlink hidden page = %d", code)
	}
}

func TestPageBacklinksHideWhatTheReaderCannotSee(t *testing.T) {
	x := pageLinkSetup(t)
	x.ada.do("POST", x.pages(x.ada, "ALUR", 1), map[string]any{"page_id": x.wiki}, nil)
	x.ada.do("POST", x.pages(x.ada, "SEC", 1), map[string]any{"page_id": x.wiki}, nil)
	x.ada.do("POST", x.pages(x.ada, "WEB", 1), map[string]any{"page_id": x.wiki}, nil)
	x.ada.do("POST", x.pages(x.ada, "SEC", 1), map[string]any{"page_id": x.secret}, nil)

	idents := func(p *person, page string) []string {
		code, l := p.do("GET", x.base+"/pages/"+page+"/work-items", nil, nil)
		if code != 200 {
			t.Fatalf("backlinks = %d %v", code, l)
		}
		var out []string
		for _, it := range l["items"].([]any) {
			m := it.(map[string]any)
			if m["title"] == nil || m["state"] == nil || m["state_group"] == nil || m["project"] == nil || m["id"] == nil {
				t.Fatalf("incomplete backlink %v", m)
			}
			out = append(out, m["identifier"].(string))
		}
		return out
	}
	if got := idents(x.ada, x.wiki); !sameSet(got, "ALUR-1", "SEC-1", "WEB-1") {
		t.Fatalf("owner sees %v", got)
	}
	if got := idents(x.bob, x.wiki); !sameSet(got, "ALUR-1", "WEB-1") {
		t.Fatalf("member sees %v, want ALUR-1 and WEB-1 only", got)
	}
	// A page the reader cannot see has no backlinks to show: it looks absent.
	if code, _ := x.bob.do("GET", x.base+"/pages/"+x.secret+"/work-items", nil, nil); code != 404 {
		t.Fatalf("backlinks of a hidden page = %d", code)
	}
	// A guest cannot see the wiki at all.
	if code, _ := x.gus.do("GET", x.base+"/pages/"+x.wiki+"/work-items", nil, nil); code != 404 {
		t.Fatalf("guest backlinks = %d", code)
	}
}

func sameSet(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]bool{}
	for _, g := range got {
		seen[g] = true
	}
	for _, w := range want {
		if !seen[w] {
			return false
		}
	}
	return true
}

// The migration's backfill turns pages kept as web addresses into links; deleting an item removes only its link rows.
func TestPageLinkBackfillTurnsPageAddressesIntoLinks(t *testing.T) {
	x := pageLinkSetup(t)
	raw, err := os.ReadFile("../../db/migrations/081_work_item_pages.sql")
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	from := strings.Index(s, "INSERT INTO work_item_pages")
	to := strings.Index(s, "ON CONFLICT DO NOTHING;") + len("ON CONFLICT DO NOTHING;")
	if from < 0 || to < from {
		t.Fatal("the backfill statement is not in the migration")
	}
	backfill := s[from:to]

	item := x.base + "/projects/ALUR/work-items/1/links"
	for _, u := range []string{
		"https://app.example.com/app/acme/projects/ALUR/pages?page=" + x.alur,             // a project page
		"https://app.example.com/app/acme/wiki?page=" + x.wiki,                            // a wiki page
		"https://app.example.com/app/acme/wiki?page=" + x.wiki + "&x=1",                   // the same page again: one link
		"https://app.example.com/app/acme/wiki?page=00000000-0000-0000-0000-000000000000", // no such page
		"https://elsewhere.example.com/docs?page=" + x.web,                                // not a page address
	} {
		if code, r := x.ada.do("POST", item, map[string]any{"title": "kept", "url": u}, nil); code != 201 {
			t.Fatalf("keep %s = %d %v", u, code, r)
		}
	}
	x.sql(`DELETE FROM work_item_pages`)
	x.sql(backfill)
	x.sql(backfill) // running it again changes nothing

	_, l := x.ada.do("GET", x.pages(x.ada, "ALUR", 1), nil, nil)
	got := linkedIDs(l)
	if len(got) != 2 || !((got[0] == x.alur && got[1] == x.wiki) || (got[0] == x.wiki && got[1] == x.alur)) {
		t.Fatalf("backfilled links = %v", l)
	}
	// The old address rows stay in the table; the list leaves out the three that are now real links.
	var rows int
	x.pool.QueryRow(t.Context(), `SELECT count(*) FROM work_item_links`).Scan(&rows)
	if rows != 5 {
		t.Fatalf("%d address rows left, want 5", rows)
	}
	if _, links := x.ada.do("GET", item, nil, nil); len(links["items"].([]any)) != 2 {
		t.Fatalf("links list = %v, want the 2 that are not linked pages", links)
	}

	// Deleting the item removes its link rows and leaves the page alone.
	x.sql(`DELETE FROM work_items WHERE sequence = 1 AND project_id = (SELECT id FROM projects WHERE identifier = 'ALUR')`)
	var n int
	x.pool.QueryRow(t.Context(), `SELECT count(*) FROM work_item_pages`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d link rows after the item was deleted", n)
	}
	if code, _ := x.ada.do("GET", x.base+"/pages/"+x.wiki, nil, nil); code != 200 {
		t.Fatalf("the page after the item was deleted = %d", code)
	}
}

func pageCountOf(t *testing.T, p *person, base, project string) float64 {
	t.Helper()
	code, l := p.do("GET", base+"/projects/"+project+"/work-items", nil, nil)
	if code != 200 {
		t.Fatalf("list %s = %d %v", project, code, l)
	}
	return l["items"].([]any)[0].(map[string]any)["page_count"].(float64)
}

// page_count applies the same visibility as the list of pages: it never reveals a link to a page the reader cannot see.
func TestPageCountHidesPagesTheReaderCannotSee(t *testing.T) {
	x := pageLinkSetup(t)
	x.ada.do("POST", x.pages(x.ada, "WEB", 1), map[string]any{"page_id": x.secret}, nil) // restricted wiki page
	if n := pageCountOf(t, x.bob, x.base, "WEB"); n != 0 {
		t.Fatalf("member without access to the page sees page_count %v, want 0", n)
	}
	if n := pageCountOf(t, x.ada, x.base, "WEB"); n != 1 {
		t.Fatalf("author sees page_count %v, want 1", n)
	}
	// a wiki page counts for a member but not for a guest who may read the project
	x.ada.do("POST", x.pages(x.ada, "ALUR", 1), map[string]any{"page_id": x.wiki}, nil)
	x.ada.do("PUT", x.base+"/projects/ALUR/members/"+x.gus.id(), map[string]any{"role": "viewer"}, nil)
	if n := pageCountOf(t, x.bob, x.base, "ALUR"); n != 1 {
		t.Fatalf("member sees %v, want 1", n)
	}
	if n := pageCountOf(t, x.gus, x.base, "ALUR"); n != 0 {
		t.Fatalf("guest sees page_count %v for a wiki page, want 0", n)
	}
}

// A page kept as a web address that is now linked for real shows once, under Pages, not also under Links.
func TestLinksListLeavesOutAddressesOfLinkedPages(t *testing.T) {
	x := pageLinkSetup(t)
	links := x.base + "/projects/ALUR/work-items/1/links"
	x.ada.do("POST", links, map[string]any{"title": "Handbook", "url": "https://app.test/app/acme/wiki?page=" + x.wiki}, nil)
	x.ada.do("POST", links, map[string]any{"title": "Design", "url": "https://app.test/app/acme/projects/ALUR/pages?page=" + x.alur}, nil)
	x.ada.do("POST", links, map[string]any{"title": "Figma", "url": "https://figma.test/file"}, nil)
	count := func() int { _, l := x.ada.do("GET", links, nil, nil); return len(l["items"].([]any)) }
	if n := count(); n != 3 {
		t.Fatalf("%d links before linking, want 3", n)
	}
	x.ada.do("POST", x.pages(x.ada, "ALUR", 1), map[string]any{"page_id": x.wiki}, nil)
	_, l := x.ada.do("GET", links, nil, nil)
	got := l["items"].([]any)
	if len(got) != 2 {
		t.Fatalf("links after linking the wiki page = %v, want the other two", got)
	}
	for _, it := range got {
		if it.(map[string]any)["title"] == "Handbook" {
			t.Fatalf("the address of a linked page is still listed: %v", got)
		}
	}
	// The row stays in the table, and returns to the list when the page is unlinked.
	var rows int
	x.pool.QueryRow(t.Context(), `SELECT count(*) FROM work_item_links`).Scan(&rows)
	if rows != 3 {
		t.Fatalf("%d rows in work_item_links, want 3", rows)
	}
	x.ada.do("DELETE", x.pages(x.ada, "ALUR", 1)+"/"+x.wiki, nil, nil)
	if n := count(); n != 3 {
		t.Fatalf("%d links after unlinking, want 3", n)
	}
}
