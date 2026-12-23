package server_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func engageSetup(t *testing.T) (ada, bob, eve *person, p string) {
	t.Helper()
	_, login, sql := setup(t)
	ada, bob, eve = login("ada@example.com"), login("bob@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, eve.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	p = "/api/v2/workspaces/acme/projects/A"
	if code, r := ada.do("POST", p+"/work-items", map[string]any{"title": "Ship it"}, nil); code != 201 {
		t.Fatalf("create: %d %v", code, r)
	}
	return
}

func TestFollowingAnItem(t *testing.T) {
	withDelivery(t)
	ada, bob, eve, p := engageSetup(t)
	item := p + "/work-items/1/subscription"

	// the creator follows from the start; Bob does not
	if _, r := ada.do("GET", item, nil, nil); r["subscribed"] != true || r["followers"] != float64(1) {
		t.Fatalf("creator = %v", r)
	}
	if _, r := bob.do("GET", item, nil, nil); r["subscribed"] != false || r["followers"] != float64(1) {
		t.Fatalf("bob before = %v", r)
	}
	// following twice is the same as following once
	bob.do("PUT", item, nil, nil)
	if code, r := bob.do("PUT", item, nil, nil); code != 200 || r["subscribed"] != true || r["followers"] != float64(2) {
		t.Fatalf("bob after = %d %v", code, r)
	}
	// a follower hears about a comment from someone else; a stranger does not
	ada.do("POST", p+"/work-items/1/comments", map[string]any{"body": "first"}, nil)
	eventually(t, "Bob's notification", func() bool { i, _ := inbox(bob); return len(i) == 1 })
	if i, _ := inbox(eve); len(i) != 0 {
		t.Fatalf("eve follows nothing but has %d notifications", len(i))
	}
	// leaving stops them
	if _, r := bob.do("DELETE", item, nil, nil); r["subscribed"] != false || r["followers"] != float64(1) {
		t.Fatalf("after leaving = %v", r)
	}
	ada.do("POST", p+"/work-items/1/comments", map[string]any{"body": "second"}, nil)
	ada.do("POST", p+"/work-items/1/comments", map[string]any{"body": "third"}, nil)
	ada.do("POST", p+"/work-items/1/comments", map[string]any{"body": "fourth @eve@example.com"}, nil)
	eventually(t, "Eve is told", func() bool { i, _ := inbox(eve); return len(i) == 1 })
	if i, _ := inbox(bob); len(i) != 1 {
		t.Fatalf("bob left but has %d notifications, want the 1 from before", len(i))
	}
	// commenting makes you a follower, being assigned too
	if _, r := eve.do("GET", item, nil, nil); r["subscribed"] != false {
		t.Fatalf("a mention alone does not follow: %v", r)
	}
	eve.do("POST", p+"/work-items/1/comments", map[string]any{"body": "me too"}, nil)
	if _, r := eve.do("GET", item, nil, nil); r["subscribed"] != true {
		t.Fatalf("commenter = %v", r)
	}
	ada.do("PATCH", p+"/work-items/1", map[string]any{"assignees": []string{bob.id()}}, nil)
	if _, r := bob.do("GET", item, nil, nil); r["subscribed"] != true {
		t.Fatalf("assignee = %v", r)
	}
	// no such item
	if code, _ := bob.do("PUT", p+"/work-items/99/subscription", nil, nil); code != 404 {
		t.Fatalf("missing item = %d", code)
	}
}

func TestPeopleWhoCannotSeeAnItemCannotFollowOrReadIt(t *testing.T) {
	ada, _, eve, _ := engageSetup(t)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/S/work-items", map[string]any{"title": "hidden"}, nil)
	base := "/api/v2/workspaces/acme/projects/S/work-items/1"
	for _, c := range [][2]string{{"PUT", "/subscription"}, {"GET", "/subscription"}, {"GET", "/links"}, {"GET", "/activity"}} {
		if code, _ := eve.do(c[0], base+c[1], nil, nil); code != 404 {
			t.Errorf("%s %s = %d, want 404", c[0], c[1], code)
		}
	}
	if code, _ := eve.do("POST", base+"/links", map[string]any{"url": "https://example.com"}, nil); code != 404 {
		t.Errorf("add link = %d, want 404", code)
	}
}

func TestLinksOnAnItem(t *testing.T) {
	ada, bob, _, p := engageSetup(t)
	l := p + "/work-items/1/links"
	for _, bad := range []string{"", "ftp://x.test/a", "javascript:alert(1)", "example.com", "https://", strings.Repeat("a", 2001)} {
		if code, _ := ada.do("POST", l, map[string]any{"url": bad}, nil); code != 422 {
			t.Errorf("url %.30q = %d, want 422", bad, code)
		}
	}
	code, r := ada.do("POST", l, map[string]any{"url": " https://docs.example.com/spec "}, nil)
	if code != 201 || r["title"] != "docs.example.com" || r["url"] != "https://docs.example.com/spec" {
		t.Fatalf("blank title shows the host: %d %v", code, r)
	}
	id := r["id"].(string)
	ada.do("POST", l, map[string]any{"title": "Design", "url": "http://figma.test/x"}, nil)
	if _, got := bob.do("GET", l, nil, nil); len(got["items"].([]any)) != 2 || got["items"].([]any)[1].(map[string]any)["title"] != "Design" {
		t.Fatalf("list = %v", got)
	}
	if code, _ := ada.do("POST", l, map[string]any{"title": strings.Repeat("t", 201), "url": "https://a.test"}, nil); code != 422 {
		t.Errorf("long title = %d", code)
	}
	if code, _ := ada.do("DELETE", l+"/"+id, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := ada.do("DELETE", l+"/"+id, nil, nil); code != 404 {
		t.Fatalf("delete twice = %d", code)
	}
	// a link of another item cannot be removed through this one
	ada.do("POST", p+"/work-items", map[string]any{"title": "Second"}, nil)
	_, o := ada.do("POST", p+"/work-items/2/links", map[string]any{"url": "https://other.test"}, nil)
	if code, _ := ada.do("DELETE", l+"/"+o["id"].(string), nil, nil); code != 404 {
		t.Fatalf("someone else's item link = %d, want 404", code)
	}
	// at most 20 per item (one left here plus 19)
	for i := 0; i < 19; i++ {
		if code, r := ada.do("POST", l, map[string]any{"url": fmt.Sprintf("https://x.test/%d", i)}, nil); code != 201 {
			t.Fatalf("link %d = %d %v", i, code, r)
		}
	}
	if code, _ := ada.do("POST", l, map[string]any{"url": "https://x.test/over"}, nil); code != 422 {
		t.Fatalf("21st link = %d, want 422", code)
	}
}

func TestActivityRecordsWhatChanged(t *testing.T) {
	ada, bob, _, p := engageSetup(t)
	_, states := ada.do("GET", p+"/states", nil, nil)
	var done string
	for _, s := range states["items"].([]any) {
		if s.(map[string]any)["state_group"] == "completed" {
			done = s.(map[string]any)["id"].(string)
		}
	}
	w := p + "/work-items/1"
	ada.do("PATCH", w, map[string]any{"title": "Ship it now", "priority": "high", "due_date": "2026-12-01", "state_id": done, "assignees": []string{bob.id()}}, nil)
	ada.do("PATCH", w, map[string]any{"assignees": []string{}}, nil)
	ada.do("PATCH", w, map[string]any{"title": "Ship it now"}, nil) // nothing changes

	_, r := bob.do("GET", w+"/activity", nil, nil)
	got := map[string]string{}
	for _, a := range r["items"].([]any) {
		m := a.(map[string]any)
		got[m["field"].(string)+"|"+m["old"].(string)+"|"+m["new"].(string)] = m["actor"].(string)
	}
	for _, want := range []string{
		"created||Ship it", "title|Ship it|Ship it now", "priority|none|high", "due_date||2026-12-01",
		"state|Backlog|Done", "assignee||bob@example.com", "assignee|bob@example.com|",
	} {
		if actor, ok := got[want]; !ok || actor != "ada@example.com" {
			t.Errorf("missing %q by ada in %v", want, got)
		}
	}
	if n := len(r["items"].([]any)); n != 7 {
		t.Errorf("activity rows = %d, want 7 (an update that changes nothing records nothing): %v", n, r["items"])
	}
	// newest first
	if first := r["items"].([]any)[0].(map[string]any); first["field"] != "assignee" || first["new"] != "" {
		t.Errorf("newest first: %v", first)
	}
}

func TestActivityRecordsLabelsAndCycles(t *testing.T) {
	ada, _, _, p := engageSetup(t)
	ada.do("PATCH", p, map[string]any{"features": map[string]bool{"cycles": true}}, nil)
	w := p + "/work-items/1"
	_, bug := ada.do("POST", p+"/labels", map[string]any{"name": "Bug", "color": "#ff0000"}, nil)
	_, ux := ada.do("POST", p+"/labels", map[string]any{"name": "UX", "color": "#00ff00"}, nil)
	ada.do("PUT", w+"/labels", map[string]any{"label_ids": []string{bug["id"].(string), ux["id"].(string)}}, nil)
	ada.do("PUT", w+"/labels", map[string]any{"label_ids": []string{ux["id"].(string)}}, nil)
	ada.do("PUT", w+"/labels", map[string]any{"label_ids": []string{ux["id"].(string)}}, nil) // nothing changes
	_, c := ada.do("POST", p+"/cycles", map[string]any{"name": "Sprint 1"}, nil)
	if c["id"] == nil {
		t.Fatalf("cycle not made: %v", c)
	}
	ada.do("PUT", w+"/cycle", map[string]any{"cycle_id": c["id"]}, nil)
	ada.do("PUT", w+"/cycle", map[string]any{"cycle_id": c["id"]}, nil) // nothing changes
	ada.do("PUT", w+"/cycle", map[string]any{"cycle_id": nil}, nil)

	_, r := ada.do("GET", w+"/activity", nil, nil)
	got := map[string]int{}
	for _, a := range r["items"].([]any) {
		m := a.(map[string]any)
		got[m["field"].(string)+"|"+m["old"].(string)+"|"+m["new"].(string)]++
	}
	want := map[string]int{"label||Bug": 1, "label||UX": 1, "label|Bug|": 1, "cycle||Sprint 1": 1, "cycle|Sprint 1|": 1, "created||Ship it": 1}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%q recorded %d times, want %d: %v", k, got[k], n, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("extra activity: %v", got)
	}
}

func TestProjectOverviewCountsWhatIsOpen(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, eve := login("ada@example.com"), login("bob@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, eve.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	p := "/api/v2/workspaces/acme/projects/A"
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	mk := func(body map[string]any) {
		t.Helper()
		if code, r := ada.do("POST", p+"/work-items", body, nil); code != 201 {
			t.Fatalf("create %v: %d %v", body, code, r)
		}
	}
	mk(map[string]any{"title": "plain"})                                                                                  // A-1
	mk(map[string]any{"title": "late", "priority": "urgent", "due_date": "2020-01-01", "assignees": []string{bob.id()}})  // A-2
	mk(map[string]any{"title": "today", "priority": "high", "due_date": day(0), "assignees": []string{bob.id()}})         // A-3
	mk(map[string]any{"title": "soon", "priority": "high", "due_date": day(3)})                                           // A-4
	mk(map[string]any{"title": "far", "due_date": day(30), "assignees": []string{ada.id()}})                              // A-5
	mk(map[string]any{"title": "finished", "priority": "low", "due_date": "2020-01-01", "assignees": []string{ada.id()}}) // A-6
	mk(map[string]any{"title": "archived", "priority": "urgent"})                                                         // A-7
	_, states := ada.do("GET", p+"/states", nil, nil)
	var done string
	for _, s := range states["items"].([]any) {
		if s.(map[string]any)["state_group"] == "completed" {
			done = s.(map[string]any)["id"].(string)
		}
	}
	ada.do("PATCH", p+"/work-items/6", map[string]any{"state_id": done}, nil)
	sql(`UPDATE work_items SET archived_at = now() WHERE title = 'archived'`)

	code, got := eve.do("GET", p+"/overview", nil, nil)
	if code != 200 {
		t.Fatalf("overview = %d %v", code, got)
	}
	// open: A-1..A-5; done: A-6; archived counts nowhere
	for k, want := range map[string]float64{"open": 5, "done": 1, "overdue": 1, "due_soon": 2, "unassigned": 2} {
		if got[k] != want {
			t.Errorf("%s = %v, want %v (%v)", k, got[k], want, got)
		}
	}
	pr := got["priorities"].(map[string]any)
	for k, want := range map[string]float64{"urgent": 1, "high": 2, "medium": 0, "low": 0, "none": 2} {
		if pr[k] != want {
			t.Errorf("priority %s = %v, want %v", k, pr[k], want)
		}
	}
	people := got["people"].([]any)
	if len(people) != 2 || people[0].(map[string]any)["name"] != "bob@example.com" || people[0].(map[string]any)["open"] != float64(2) || people[1].(map[string]any)["open"] != float64(1) {
		t.Errorf("people = %v", people)
	}
	total := 0
	for _, s := range got["states"].([]any) {
		total += int(s.(map[string]any)["items"].(float64))
	}
	if total != 6 {
		t.Errorf("items over the states = %d, want 6", total)
	}

	// a private project is not for everyone
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	if code, _ := eve.do("GET", "/api/v2/workspaces/acme/projects/S/overview", nil, nil); code != 404 {
		t.Errorf("private project overview = %d, want 404", code)
	}
	if code, _ := ada.do("GET", "/api/v2/workspaces/acme/projects/S/overview", nil, nil); code != 200 {
		t.Errorf("owner of the private project = %d", code)
	}
}

func TestReactionsOnItemsAndComments(t *testing.T) {
	ada, bob, eve, p := engageSetup(t)
	w := p + "/work-items/1"
	react := func(who *person, method, path string) int { c, _ := who.do(method, path, nil, nil); return c }

	for _, who := range []*person{ada, bob, bob} { // Bob twice: still one
		if c := react(who, "PUT", w+"/reactions/thumbs_up"); c != 204 {
			t.Fatalf("react = %d", c)
		}
	}
	react(eve, "PUT", w+"/reactions/heart")
	if c := react(bob, "PUT", w+"/reactions/not_an_emoji"); c != 422 {
		t.Errorf("an unknown reaction = %d, want 422", c)
	}
	if c := react(bob, "PUT", w+"/reactions/%F0%9F%91%8D"); c != 422 {
		t.Errorf("a raw emoji = %d, want 422", c)
	}
	_, r := bob.do("GET", w+"/reactions", nil, nil)
	got := r["items"].([]any)
	if len(got) != 2 {
		t.Fatalf("reactions = %v", got)
	}
	up, heart := got[0].(map[string]any), got[1].(map[string]any)
	if up["emoji"] != "thumbs_up" || up["count"] != float64(2) || up["mine"] != true || heart["emoji"] != "heart" || heart["count"] != float64(1) || heart["mine"] != false {
		t.Fatalf("counts = %v", got)
	}
	// taking back is the caller's own
	if c := react(bob, "DELETE", w+"/reactions/thumbs_up"); c != 204 {
		t.Fatalf("take back = %d", c)
	}
	if c := react(bob, "DELETE", w+"/reactions/thumbs_up"); c != 204 {
		t.Fatalf("take back twice = %d", c)
	}
	_, r = ada.do("GET", w+"/reactions", nil, nil)
	if up := r["items"].([]any)[0].(map[string]any); up["count"] != float64(1) || up["mine"] != true {
		t.Fatalf("after bob took his back: %v", r)
	}

	// comments carry their own counts
	_, c1 := ada.do("POST", w+"/comments", map[string]any{"body": "first"}, nil)
	ada.do("POST", w+"/comments", map[string]any{"body": "second"}, nil)
	cid := c1["id"].(string)
	if c := react(bob, "PUT", w+"/comments/"+cid+"/reactions/rocket"); c != 204 {
		t.Fatalf("react to a comment = %d", c)
	}
	react(ada, "PUT", w+"/comments/"+cid+"/reactions/rocket")
	if c := react(bob, "PUT", w+"/comments/00000000-0000-0000-0000-000000000001/reactions/rocket"); c != 404 {
		t.Errorf("a comment that is not there = %d, want 404", c)
	}
	_, l := bob.do("GET", w+"/comments", nil, nil)
	items := l["items"].([]any)
	first, second := items[0].(map[string]any), items[1].(map[string]any)
	fr := first["reactions"].([]any)
	if len(fr) != 1 || fr[0].(map[string]any)["emoji"] != "rocket" || fr[0].(map[string]any)["count"] != float64(2) || fr[0].(map[string]any)["mine"] != true || len(second["reactions"].([]any)) != 0 {
		t.Fatalf("comment reactions = %v / %v", first["reactions"], second["reactions"])
	}
	// a comment of another item cannot be reached through this one
	ada.do("POST", p+"/work-items", map[string]any{"title": "Other"}, nil)
	if c := react(bob, "PUT", p+"/work-items/2/comments/"+cid+"/reactions/eyes"); c != 404 {
		t.Errorf("a comment through another item = %d, want 404", c)
	}
	// a viewer reads reactions but cannot leave one
	ada.do("PUT", p+"/members/"+bob.id(), map[string]any{"role": "viewer"}, nil)
	if c := react(bob, "PUT", w+"/reactions/eyes"); c != 403 {
		t.Errorf("a viewer reacts = %d, want 403", c)
	}
	if c := react(bob, "GET", w+"/reactions"); c != 200 {
		t.Errorf("a viewer reads = %d", c)
	}
	// a private project is not for outsiders
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/S/work-items", map[string]any{"title": "hidden"}, nil)
	if c := react(eve, "PUT", "/api/v2/workspaces/acme/projects/S/work-items/1/reactions/heart"); c != 404 {
		t.Errorf("reacting in a private project = %d, want 404", c)
	}
	if c := react(eve, "GET", "/api/v2/workspaces/acme/projects/S/work-items/1/reactions"); c != 404 {
		t.Errorf("reading them = %d, want 404", c)
	}
}

func TestWorkItemTemplates(t *testing.T) {
	ada, bob, eve, p := engageSetup(t)
	tp := p + "/templates"
	code, r := ada.do("POST", tp, map[string]any{"name": "Bug report", "title": "Bug: ", "description": "Steps:\n1.", "priority": "high"}, nil)
	if code != 201 || r["name"] != "Bug report" || r["priority"] != "high" || r["description"] != "Steps:\n1." {
		t.Fatalf("create = %d %v", code, r)
	}
	id := r["id"].(string)
	// a bare name is enough; the rest starts empty
	if code, r := ada.do("POST", tp, map[string]any{"name": "  Chore  "}, nil); code != 201 || r["name"] != "Chore" || r["priority"] != "none" || r["title"] != "" {
		t.Fatalf("bare = %d %v", code, r)
	}
	for name, body := range map[string]map[string]any{
		"no name": {"title": "x"}, "blank name": {"name": "  "}, "long name": {"name": strings.Repeat("n", 101)},
		"bad priority": {"name": "x", "priority": "asap"}, "long title": {"name": "x", "title": strings.Repeat("t", 501)}, "duplicate, other case": {"name": "BUG REPORT"},
	} {
		if code, _ := ada.do("POST", tp, body, nil); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	// anyone who can see the project reads them, by name; only an admin changes them
	_, l := bob.do("GET", tp, nil, nil)
	if got := l["items"].([]any); len(got) != 2 || got[0].(map[string]any)["name"] != "Bug report" || got[1].(map[string]any)["name"] != "Chore" {
		t.Fatalf("list = %v", l)
	}
	if code, _ := bob.do("POST", tp, map[string]any{"name": "Mine"}, nil); code != 403 {
		t.Errorf("a member creates = %d, want 403", code)
	}
	if code, _ := bob.do("PATCH", tp+"/"+id, map[string]any{"title": "x"}, nil); code != 403 {
		t.Errorf("a member changes = %d, want 403", code)
	}
	if code, _ := bob.do("DELETE", tp+"/"+id, nil, nil); code != 403 {
		t.Errorf("a member deletes = %d, want 403", code)
	}
	// a change keeps what it leaves out
	code, r = ada.do("PATCH", tp+"/"+id, map[string]any{"priority": "low"}, nil)
	if code != 200 || r["priority"] != "low" || r["title"] != "Bug: " || r["name"] != "Bug report" {
		t.Fatalf("patch = %d %v", code, r)
	}
	if code, _ := ada.do("PATCH", tp+"/"+id, map[string]any{"name": "chore"}, nil); code != 422 {
		t.Errorf("renaming onto another's name = %d, want 422", code)
	}
	if code, _ := ada.do("PATCH", tp+"/00000000-0000-0000-0000-000000000001", map[string]any{"title": "x"}, nil); code != 404 {
		t.Errorf("a template that is not there = %d, want 404", code)
	}
	if code, _ := ada.do("DELETE", tp+"/"+id, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := ada.do("DELETE", tp+"/"+id, nil, nil); code != 404 {
		t.Errorf("delete twice = %d, want 404", code)
	}
	// at most 50 in a project
	for i := 0; i < 49; i++ {
		if code, r := ada.do("POST", tp, map[string]any{"name": fmt.Sprintf("T%d", i)}, nil); code != 201 {
			t.Fatalf("template %d = %d %v", i, code, r)
		}
	}
	if code, _ := ada.do("POST", tp, map[string]any{"name": "one too many"}, nil); code != 422 {
		t.Errorf("the 51st = %d, want 422", code)
	}
	// a private project's templates are not for outsiders; another project's template is not reachable through this one
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	if code, _ := eve.do("GET", "/api/v2/workspaces/acme/projects/S/templates", nil, nil); code != 404 {
		t.Errorf("a private project's templates = %d, want 404", code)
	}
	_, o := ada.do("POST", "/api/v2/workspaces/acme/projects/S/templates", map[string]any{"name": "Secret one"}, nil)
	if code, _ := ada.do("PATCH", tp+"/"+o["id"].(string), map[string]any{"title": "x"}, nil); code != 404 {
		t.Errorf("a template of another project through this one = %d, want 404", code)
	}
	if code, _ := ada.do("DELETE", tp+"/"+o["id"].(string), nil, nil); code != 404 {
		t.Errorf("deleting a template of another project through this one = %d, want 404", code)
	}
	if _, l := ada.do("GET", "/api/v2/workspaces/acme/projects/S/templates", nil, nil); len(l["items"].([]any)) != 1 {
		t.Errorf("the other project's template is still there: %v", l)
	}
}

func TestEstimates(t *testing.T) {
	ada, bob, _, p := engageSetup(t) // A-1 by ada
	est := p + "/estimate"
	if _, r := bob.do("GET", est, nil, nil); r["kind"] != "" || len(r["points"].([]any)) != 0 {
		t.Fatalf("off by default: %v", r)
	}
	if code, _ := bob.do("PUT", est, map[string]any{"kind": "points"}, nil); code != 403 {
		t.Fatalf("a member turns estimates on = %d, want 403", code)
	}
	// nothing to size with while estimates are off
	if code, _ := ada.do("PATCH", p+"/work-items/1", map[string]any{"estimate_point_id": "00000000-0000-0000-0000-000000000001"}, nil); code != 422 {
		t.Fatalf("a size while estimates are off = %d, want 422", code)
	}
	code, r := ada.do("PUT", est, map[string]any{"kind": "points"}, nil)
	pts := func(r map[string]any) []map[string]any {
		out := []map[string]any{}
		for _, x := range r["points"].([]any) {
			out = append(out, x.(map[string]any))
		}
		return out
	}
	if code != 200 || r["kind"] != "points" || len(pts(r)) != 6 || pts(r)[3]["label"] != "5" || pts(r)[3]["value"] != float64(5) {
		t.Fatalf("points = %d %v", code, r)
	}
	_, r = bob.do("GET", est, nil, nil)
	byLabel := map[string]string{}
	for _, x := range pts(r) {
		byLabel[x["label"].(string)] = x["id"].(string)
	}
	if len(byLabel) != 6 {
		t.Fatalf("a member reads the scale: %v", r)
	}
	// size items: on create and on change; null clears
	code, it := ada.do("POST", p+"/work-items", map[string]any{"title": "Sized at birth", "estimate_point_id": byLabel["3"]}, nil) // A-2
	if code != 201 || it["estimate_point_id"] != byLabel["3"] {
		t.Fatalf("create with a size = %d %v", code, it)
	}
	ada.do("POST", p+"/work-items", map[string]any{"title": "Done one"}, nil) // A-3
	if code, r := bob.do("PATCH", p+"/work-items/1", map[string]any{"estimate_point_id": byLabel["5"]}, nil); code != 200 || r["estimate_point_id"] != byLabel["5"] {
		t.Fatalf("size = %d %v", code, r)
	}
	ada.do("PATCH", p+"/work-items/1", map[string]any{"estimate_point_id": byLabel["8"]}, nil)
	_, states := ada.do("GET", p+"/states", nil, nil)
	for _, s := range states["items"].([]any) {
		if s.(map[string]any)["state_group"] == "completed" {
			ada.do("PATCH", p+"/work-items/3", map[string]any{"estimate_point_id": byLabel["2"], "state_id": s.(map[string]any)["id"]}, nil)
		}
	}
	for _, s := range states["items"].([]any) {
		if s.(map[string]any)["state_group"] == "started" {
			ada.do("PATCH", p+"/work-items/2", map[string]any{"state_id": s.(map[string]any)["id"]}, nil) // sized, in progress: open, not done
			break
		}
	}
	// totals: open = 8 + 3, done = 2, one open item without a size
	ada.do("POST", p+"/work-items", map[string]any{"title": "No size"}, nil) // A-4
	_, ov := ada.do("GET", p+"/overview", nil, nil)
	e := ov["estimate"].(map[string]any)
	if e["kind"] != "points" || e["open_points"] != float64(11) || e["done_points"] != float64(2) || e["unsized"] != float64(1) {
		t.Fatalf("overview estimate = %v", e)
	}
	// history says from what to what
	_, act := bob.do("GET", p+"/work-items/1/activity", nil, nil)
	seen := map[string]bool{}
	for _, a := range act["items"].([]any) {
		m := a.(map[string]any)
		if m["field"] == "estimate" {
			seen[m["old"].(string)+">"+m["new"].(string)] = true
		}
	}
	if !seen[">5"] || !seen["5>8"] {
		t.Errorf("estimate history = %v", seen)
	}
	// a size of another project's scale is refused
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "B", "name": "B"}, nil)
	_, other := ada.do("PUT", "/api/v2/workspaces/acme/projects/B/estimate", map[string]any{"kind": "sizes"}, nil)
	if code, _ := ada.do("PATCH", p+"/work-items/1", map[string]any{"estimate_point_id": pts(other)[0]["id"]}, nil); code != 422 {
		t.Errorf("another project's size = %d, want 422", code)
	}
	if code, r := ada.do("PATCH", p+"/work-items/1", map[string]any{"estimate_point_id": nil}, nil); code != 200 || r["estimate_point_id"] != nil {
		t.Errorf("clearing = %d %v", code, r)
	}
	// a custom scale: checked, ordered, and replacing the scale clears the sizes of the items
	for name, labels := range map[string][]string{"one label": {"only"}, "duplicates": {"a", "A"}, "blank": {"a", " "}, "long": {"a", strings.Repeat("x", 21)}, "too many": make([]string, 21)} {
		if name == "too many" {
			for i := range labels {
				labels[i] = fmt.Sprintf("L%d", i)
			}
		}
		if code, _ := ada.do("PUT", est, map[string]any{"kind": "custom", "labels": labels}, nil); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	if code, _ := ada.do("PUT", est, map[string]any{"kind": "weeks"}, nil); code != 422 {
		t.Errorf("an unknown kind = %d, want 422", code)
	}
	code, r = ada.do("PUT", est, map[string]any{"kind": "custom", "labels": []string{"Small", "Big", "Huge"}}, nil)
	if code != 200 || r["kind"] != "custom" || len(pts(r)) != 3 || pts(r)[2]["label"] != "Huge" || pts(r)[2]["value"] != float64(3) {
		t.Fatalf("custom = %d %v", code, r)
	}
	if _, got := bob.do("GET", p+"/work-items/2", nil, nil); got["estimate_point_id"] != nil {
		t.Errorf("an item kept a size of the old scale: %v", got)
	}
	// and off: no sizes, no totals
	if code, r = ada.do("PUT", est, map[string]any{"kind": ""}, nil); code != 200 || r["kind"] != "" || len(pts(r)) != 0 {
		t.Fatalf("off = %d %v", code, r)
	}
	if _, ov = ada.do("GET", p+"/overview", nil, nil); ov["estimate"] != nil {
		t.Errorf("overview shows an estimate while they are off: %v", ov["estimate"])
	}
}

func TestWorkItemTypes(t *testing.T) {
	ada, bob, eve, p := engageSetup(t) // A-1 by ada
	tp := p + "/types"
	if _, l := bob.do("GET", tp, nil, nil); len(l["items"].([]any)) != 0 {
		t.Fatalf("no types to begin with: %v", l)
	}
	code, bug := ada.do("POST", tp, map[string]any{"name": " Bug ", "icon": "🐞"}, nil)
	if code != 201 || bug["name"] != "Bug" || bug["icon"] != "🐞" {
		t.Fatalf("create = %d %v", code, bug)
	}
	_, story := ada.do("POST", tp, map[string]any{"name": "Story"}, nil)
	for name, body := range map[string]map[string]any{
		"no name": {"icon": "x"}, "blank": {"name": "  "}, "long name": {"name": strings.Repeat("n", 41)},
		"long icon": {"name": "x", "icon": "123456789"}, "control icon": {"name": "x", "icon": "a\nb"}, "duplicate": {"name": "BUG"},
	} {
		if code, _ := ada.do("POST", tp, body, nil); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	if code, _ := bob.do("POST", tp, map[string]any{"name": "Mine"}, nil); code != 403 {
		t.Errorf("a member adds a type = %d, want 403", code)
	}
	if code, _ := bob.do("PATCH", tp+"/"+bug["id"].(string), map[string]any{"name": "x"}, nil); code != 403 {
		t.Errorf("a member changes one = %d, want 403", code)
	}
	if code, _ := bob.do("DELETE", tp+"/"+bug["id"].(string), nil, nil); code != 403 {
		t.Errorf("a member deletes one = %d, want 403", code)
	}
	_, l := bob.do("GET", tp, nil, nil)
	if got := l["items"].([]any); len(got) != 2 || got[0].(map[string]any)["name"] != "Bug" || got[1].(map[string]any)["name"] != "Story" {
		t.Fatalf("types in order = %v", l)
	}
	if code, r := ada.do("PATCH", tp+"/"+story["id"].(string), map[string]any{"icon": "📖"}, nil); code != 200 || r["name"] != "Story" || r["icon"] != "📖" {
		t.Fatalf("patch keeps the name: %d %v", code, r)
	}
	if code, _ := ada.do("PATCH", tp+"/"+story["id"].(string), map[string]any{"name": "bug"}, nil); code != 422 {
		t.Errorf("renaming onto another's name = %d, want 422", code)
	}

	// items: a type on create and on change; null clears; another project's type is refused
	code, it := ada.do("POST", p+"/work-items", map[string]any{"title": "Typed", "type_id": bug["id"]}, nil) // A-2
	if code != 201 || it["type_id"] != bug["id"] {
		t.Fatalf("create typed = %d %v", code, it)
	}
	if code, r := bob.do("PATCH", p+"/work-items/1", map[string]any{"type_id": story["id"]}, nil); code != 200 || r["type_id"] != story["id"] {
		t.Fatalf("type = %d %v", code, r)
	}
	ada.do("PATCH", p+"/work-items/1", map[string]any{"type_id": bug["id"]}, nil)
	_, act := bob.do("GET", p+"/work-items/1/activity", nil, nil)
	seen := map[string]bool{}
	for _, a := range act["items"].([]any) {
		m := a.(map[string]any)
		if m["field"] == "type" {
			seen[m["old"].(string)+">"+m["new"].(string)] = true
		}
	}
	if !seen[">Story"] || !seen["Story>Bug"] {
		t.Errorf("type history = %v", seen)
	}
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "B", "name": "B"}, nil)
	_, foreign := ada.do("POST", "/api/v2/workspaces/acme/projects/B/types", map[string]any{"name": "Elsewhere"}, nil)
	if code, _ := ada.do("PATCH", p+"/work-items/1", map[string]any{"type_id": foreign["id"]}, nil); code != 422 {
		t.Errorf("another project's type = %d, want 422", code)
	}
	if code, _ := ada.do("POST", p+"/work-items", map[string]any{"title": "x", "type_id": foreign["id"]}, nil); code != 422 {
		t.Errorf("create with another project's type = %d, want 422", code)
	}
	if code, r := ada.do("PATCH", p+"/work-items/1", map[string]any{"type_id": nil}, nil); code != 200 || r["type_id"] != nil {
		t.Errorf("clearing = %d %v", code, r)
	}
	// deleting a type keeps its items, without a type
	if code, _ := ada.do("DELETE", tp+"/"+bug["id"].(string), nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code, _ := ada.do("DELETE", tp+"/"+bug["id"].(string), nil, nil); code != 404 {
		t.Errorf("delete twice = %d, want 404", code)
	}
	if _, got := bob.do("GET", p+"/work-items/2", nil, nil); got["title"] != "Typed" || got["type_id"] != nil {
		t.Errorf("the item of a deleted type: %v", got)
	}
	// a private project's types are not for outsiders; a type of another project cannot be changed through this one
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	if code, _ := eve.do("GET", "/api/v2/workspaces/acme/projects/S/types", nil, nil); code != 404 {
		t.Errorf("a private project's types = %d, want 404", code)
	}
	if code, _ := ada.do("PATCH", tp+"/"+foreign["id"].(string), map[string]any{"name": "x"}, nil); code != 404 {
		t.Errorf("a type of another project through this one = %d, want 404", code)
	}
	if code, _ := ada.do("DELETE", tp+"/"+foreign["id"].(string), nil, nil); code != 404 {
		t.Errorf("deleting a type of another project through this one = %d, want 404", code)
	}
	// at most 20
	for i := 0; i < 19; i++ { // Story + 19 = 20
		if code, r := ada.do("POST", tp, map[string]any{"name": fmt.Sprintf("T%d", i)}, nil); code != 201 {
			t.Fatalf("type %d = %d %v", i, code, r)
		}
	}
	if code, _ := ada.do("POST", tp, map[string]any{"name": "one too many"}, nil); code != 422 {
		t.Errorf("the 21st = %d, want 422", code)
	}
}

func TestWorkflowLimitsChangesOfState(t *testing.T) {
	ada, bob, _, p := engageSetup(t) // A-1 by ada, in the default state
	wf := p + "/workflow"
	if _, r := bob.do("GET", wf, nil, nil); r["enabled"] != false || len(r["rules"].([]any)) != 0 {
		t.Fatalf("off by default: %v", r)
	}
	_, states := ada.do("GET", p+"/states", nil, nil)
	id := map[string]string{}
	for _, s := range states["items"].([]any) {
		m := s.(map[string]any)
		id[m["name"].(string)] = m["id"].(string)
	}
	backlog, todo, doing, done := id["Backlog"], id["Todo"], id["In Progress"], id["Done"]
	rule := func(from, to string, adminsOnly bool) map[string]any {
		return map[string]any{"from_state_id": from, "to_state_id": to, "admins_only": adminsOnly}
	}
	move := func(who *person, seq int, to string) int {
		c, _ := who.do("PATCH", p+"/work-items/"+fmt.Sprint(seq), map[string]any{"state_id": to}, nil)
		return c
	}
	if code, _ := bob.do("PUT", wf, map[string]any{"enabled": true, "rules": []any{}}, nil); code != 403 {
		t.Fatalf("a member sets the workflow = %d, want 403", code)
	}
	// rules must be among the project's own states, once each
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "B", "name": "B"}, nil)
	_, other := ada.do("GET", "/api/v2/workspaces/acme/projects/B/states", nil, nil)
	foreign := other["items"].([]any)[0].(map[string]any)["id"].(string)
	for name, rules := range map[string][]any{
		"another project's state": {rule(backlog, foreign, false)}, "to itself": {rule(todo, todo, false)},
		"twice": {rule(backlog, todo, false), rule(backlog, todo, true)}, "unknown": {rule("00000000-0000-0000-0000-000000000001", todo, false)},
	} {
		if code, _ := ada.do("PUT", wf, map[string]any{"enabled": true, "rules": rules}, nil); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	code, r := ada.do("PUT", wf, map[string]any{"enabled": true, "rules": []any{rule(backlog, todo, false), rule(todo, doing, true), rule(doing, done, false)}}, nil)
	if code != 200 || r["enabled"] != true || len(r["rules"].([]any)) != 3 {
		t.Fatalf("set = %d %v", code, r)
	}
	if _, g := bob.do("GET", wf, nil, nil); g["enabled"] != true || len(g["rules"].([]any)) != 3 {
		t.Fatalf("a member reads it: %v", g)
	}
	// a member makes the listed changes, not the others, not the admin-only ones; changing other fields is free
	if c := move(bob, 1, todo); c != 200 {
		t.Errorf("an allowed change = %d, want 200", c)
	}
	if c := move(bob, 1, doing); c != 403 {
		t.Errorf("a rule for admins only, by a member = %d, want 403", c)
	}
	if c := move(bob, 1, done); c != 403 {
		t.Errorf("a change no rule names = %d, want 403", c)
	}
	if c := move(bob, 1, backlog); c != 403 {
		t.Errorf("the way back, which no rule names = %d, want 403", c)
	}
	if c, r := bob.do("PATCH", p+"/work-items/1", map[string]any{"title": "Retitled", "state_id": todo}, nil); c != 200 || r["title"] != "Retitled" {
		t.Errorf("staying in the same state is not a change: %d %v", c, r)
	}
	// an admin moves anywhere
	if c := move(ada, 1, doing); c != 200 {
		t.Errorf("an admin makes an admin-only change = %d", c)
	}
	if c := move(ada, 1, backlog); c != 200 {
		t.Errorf("an admin makes a change no rule names = %d", c)
	}
	// a new item still starts in the default state
	if c, _ := bob.do("POST", p+"/work-items", map[string]any{"title": "New"}, nil); c != 201 {
		t.Errorf("creating = %d", c)
	}
	// another project is not limited
	if code, _ := ada.do("POST", "/api/v2/workspaces/acme/projects/B/work-items", map[string]any{"title": "Free"}, nil); code != 201 {
		t.Fatal("create in B")
	}
	_, bstates := bob.do("GET", "/api/v2/workspaces/acme/projects/B/states", nil, nil)
	var bdone string
	for _, s := range bstates["items"].([]any) {
		if s.(map[string]any)["name"] == "Done" {
			bdone = s.(map[string]any)["id"].(string)
		}
	}
	if c, _ := bob.do("PATCH", "/api/v2/workspaces/acme/projects/B/work-items/1", map[string]any{"state_id": bdone}, nil); c != 200 {
		t.Errorf("a project without a workflow = %d, want 200", c)
	}
	// off: free again, and the rules are gone
	if code, r := ada.do("PUT", wf, map[string]any{"enabled": false, "rules": []any{rule(backlog, todo, false)}}, nil); code != 200 || r["enabled"] != false || len(r["rules"].([]any)) != 0 {
		t.Fatalf("off = %d %v", code, r)
	}
	if c := move(bob, 1, done); c != 200 {
		t.Errorf("free again = %d, want 200", c)
	}
}

func TestTimeTracking(t *testing.T) {
	ada, bob, eve, p := engageSetup(t) // A-1 by ada
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	wl := p + "/work-items/1/worklogs"
	// off until the project turns it on
	if code, _ := ada.do("GET", wl, nil, nil); code != 422 {
		t.Fatalf("time tracking off = %d, want 422", code)
	}
	if code, _ := ada.do("POST", wl, map[string]any{"minutes": 30}, nil); code != 422 {
		t.Fatalf("logging while it is off = %d, want 422", code)
	}
	if code, _ := ada.do("PATCH", p, map[string]any{"features": map[string]bool{"time": true}}, nil); code != 200 {
		t.Fatal("turn time on")
	}
	for name, body := range map[string]map[string]any{
		"zero": {"minutes": 0}, "a day and a minute": {"minutes": 1441}, "no minutes": {"note": "x"},
		"bad day": {"minutes": 5, "worked_on": "yesterday"}, "future": {"minutes": 5, "worked_on": day(5)}, "long note": {"minutes": 5, "note": strings.Repeat("n", 201)},
	} {
		if code, _ := ada.do("POST", wl, body, nil); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	code, mine := ada.do("POST", wl, map[string]any{"minutes": 60, "note": " design "}, nil)
	if code != 201 || mine["minutes"] != float64(60) || mine["worked_on"] != day(0) || mine["note"] != "design" || mine["mine"] != true {
		t.Fatalf("log = %d %v", code, mine)
	}
	code, theirs := bob.do("POST", wl, map[string]any{"minutes": 30, "worked_on": day(-1)}, nil)
	if code != 201 {
		t.Fatalf("a member logs = %d", code)
	}
	if code, _ := bob.do("POST", wl, map[string]any{"minutes": 15, "worked_on": day(-40)}, nil); code != 201 { // outside the default 30 days
		t.Fatal("old log")
	}
	_, l := bob.do("GET", wl, nil, nil)
	items := l["items"].([]any)
	if l["total_minutes"] != float64(105) || len(items) != 3 || items[0].(map[string]any)["minutes"] != float64(60) || items[0].(map[string]any)["mine"] != false || items[1].(map[string]any)["person"] != "bob@example.com" {
		t.Fatalf("list = %v", l)
	}
	// a viewer reads and cannot log
	ada.do("PUT", p+"/members/"+bob.id(), map[string]any{"role": "viewer"}, nil)
	if code, _ := bob.do("POST", wl, map[string]any{"minutes": 5}, nil); code != 403 {
		t.Errorf("a viewer logs = %d, want 403", code)
	}
	if code, _ := bob.do("GET", wl, nil, nil); code != 200 {
		t.Errorf("a viewer reads = %d", code)
	}
	ada.do("PUT", p+"/members/"+bob.id(), map[string]any{"role": "member"}, nil)
	// deleting: the author, or an admin
	if code, _ := bob.do("DELETE", wl+"/"+mine["id"].(string), nil, nil); code != 403 {
		t.Errorf("a member deletes another's log = %d, want 403", code)
	}
	if code, _ := ada.do("DELETE", wl+"/"+theirs["id"].(string), nil, nil); code != 204 { // an admin deletes a member's
		t.Errorf("an admin deletes = %d", code)
	}
	if code, _ := ada.do("DELETE", wl+"/"+theirs["id"].(string), nil, nil); code != 404 {
		t.Errorf("delete twice = %d, want 404", code)
	}
	code, again := bob.do("POST", wl, map[string]any{"minutes": 45}, nil)
	if code != 201 {
		t.Fatal("log again")
	}
	if code, _ := bob.do("DELETE", wl+"/"+again["id"].(string), nil, nil); code != 204 {
		t.Errorf("the author deletes = %d", code)
	}
	// a log of another item is not reachable through this one
	ada.do("POST", p+"/work-items", map[string]any{"title": "Second"}, nil)
	if code, _ := ada.do("DELETE", p+"/work-items/2/worklogs/"+mine["id"].(string), nil, nil); code != 404 {
		t.Errorf("a log through another item = %d, want 404", code)
	}

	// the report: last 30 days by default, per person, most first
	ada.do("POST", p+"/work-items/2/worklogs", map[string]any{"minutes": 20}, nil)
	bob.do("POST", wl, map[string]any{"minutes": 90, "worked_on": day(-2)}, nil)
	_, rep := eve.do("GET", p+"/time", nil, nil)
	people := rep["people"].([]any)
	if rep["total_minutes"] != float64(60+20+90) || len(people) != 2 || people[0].(map[string]any)["name"] != "bob@example.com" || people[0].(map[string]any)["minutes"] != float64(90+15-15) || people[1].(map[string]any)["minutes"] != float64(80) {
		t.Fatalf("report = %v", rep)
	}
	_, wide := ada.do("GET", p+"/time?from="+day(-60)+"&to="+day(0), nil, nil)
	if wide["total_minutes"] != float64(60+20+90+15) {
		t.Errorf("a wider period = %v", wide["total_minutes"])
	}
	_, one := ada.do("GET", p+"/time?from="+day(-2)+"&to="+day(-2), nil, nil)
	if one["total_minutes"] != float64(90) {
		t.Errorf("one day = %v", one["total_minutes"])
	}
	for _, q := range []string{"?from=x", "?to=y", "?from=" + day(0) + "&to=" + day(-3), "?from=" + day(-400)} {
		if code, _ := ada.do("GET", p+"/time"+q, nil, nil); code != 422 {
			t.Errorf("%s = %d, want 422", q, code)
		}
	}
	// the trash takes its time with it
	ada.do("DELETE", p+"/work-items/2", nil, nil)
	if _, rep = ada.do("GET", p+"/time", nil, nil); rep["total_minutes"] != float64(60+90) {
		t.Errorf("after deleting an item: %v", rep["total_minutes"])
	}
	// a private project is not for outsiders
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/S", map[string]any{"features": map[string]bool{"time": true}}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/S/work-items", map[string]any{"title": "hidden"}, nil)
	if code, _ := eve.do("GET", "/api/v2/workspaces/acme/projects/S/time", nil, nil); code != 404 {
		t.Errorf("a private project's report = %d, want 404", code)
	}
	if code, _ := eve.do("GET", "/api/v2/workspaces/acme/projects/S/work-items/1/worklogs", nil, nil); code != 404 {
		t.Errorf("a private project's logs = %d, want 404", code)
	}
}

func TestPagesLinkedToAnItemAreCountedWhenListed(t *testing.T) {
	ada, _, _, p := engageSetup(t)
	ws := "/api/v2/workspaces/acme"
	_, spec := ada.do("POST", p+"/pages", map[string]any{"title": "Spec"}, nil)
	_, policy := ada.do("POST", ws+"/wiki/pages", map[string]any{"title": "Policy"}, nil)
	if code, r := ada.do("POST", p+"/work-items/1/pages", map[string]any{"page_id": spec["id"]}, nil); code != 200 {
		t.Fatalf("link = %d %v", code, r)
	}
	ada.do("POST", p+"/work-items/1/pages", map[string]any{"page_id": policy["id"]}, nil)
	// A web link, even one that looks like a page address, is a link and not a page: only real links count.
	l := p + "/work-items/1/links"
	ada.do("POST", l, map[string]any{"title": "Figma", "url": "https://figma.test/pages?x=1"}, nil)
	ada.do("POST", l, map[string]any{"title": "Old", "url": "https://app.test/app/acme/wiki?page=" + policy["id"].(string)}, nil)
	_, list := ada.do("GET", p+"/work-items", nil, nil)
	first := list["items"].([]any)[0].(map[string]any)
	if first["page_count"] != float64(2) {
		t.Fatalf("page_count = %v, want 2 (two linked pages, web links do not count): %v", first["page_count"], first)
	}
}

func TestProjectDefaultLayout(t *testing.T) {
	ada, bob, _, p := engageSetup(t)
	if _, r := ada.do("GET", p, nil, nil); r["default_layout"] != "list" {
		t.Fatalf("new project opens in %v, want list", r["default_layout"])
	}
	if c, _ := bob.do("PATCH", p, map[string]any{"default_layout": "board"}, nil); c != 403 {
		t.Errorf("a member changing the default = %d, want 403", c)
	}
	if c, _ := ada.do("PATCH", p, map[string]any{"default_layout": "gantt"}, nil); c != 422 {
		t.Errorf("an unknown layout = %d, want 422", c)
	}
	if c, r := ada.do("PATCH", p, map[string]any{"default_layout": "board"}, nil); c != 200 || r["default_layout"] != "board" {
		t.Fatalf("set board = %d %v", c, r)
	}
	if _, r := bob.do("GET", p, nil, nil); r["default_layout"] != "board" {
		t.Errorf("everyone sees the default, bob saw %v", r["default_layout"])
	}
	// changing something else leaves the default alone
	ada.do("PATCH", p, map[string]any{"name": "A2"}, nil)
	if _, r := ada.do("GET", p, nil, nil); r["default_layout"] != "board" {
		t.Errorf("default after renaming = %v, want board", r["default_layout"])
	}
}
