package server_test

import (
	"sort"
	"strings"
	"testing"
)

func TestSavedViewsOverHTTP(t *testing.T) {
	e, login, _ := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "APP", "name": "App"}, nil)
	base := ws + "/projects/APP/views"

	ada.do("POST", ws+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)
	ada.do("POST", ws+"/invitations", map[string]any{"email": "gus@example.com", "role": "guest", "projects": []map[string]string{{"project": "APP", "role": "viewer"}}}, nil)
	gus.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "gus@example.com")}, nil)

	// a shared view with filters and a layout
	code, v := ada.do("POST", base, map[string]any{"name": "Urgent", "layout": "board", "filters": map[string]string{"priority": "urgent", "assignee": "me"}}, nil)
	if code != 201 || v["layout"] != "board" || v["visibility"] != "shared" || v["mine"] != true || v["filters"].(map[string]any)["priority"] != "urgent" {
		t.Fatalf("create: %d %v", code, v)
	}
	id := v["id"].(string)

	// defaults, and a name that differs only in case is the same name
	if code, d := ada.do("POST", base, map[string]any{"name": "Plain"}, nil); code != 201 || d["layout"] != "list" || len(d["filters"].(map[string]any)) != 0 {
		t.Fatalf("defaults: %d %v", code, d)
	}
	if code, _ := ada.do("POST", base, map[string]any{"name": "URGENT"}, nil); code != 409 {
		t.Fatalf("a shared name is unique ignoring case: %d", code)
	}

	// the calendar and the timeline are layouts too
	for _, l := range []string{"calendar", "timeline"} {
		if code, v := ada.do("POST", base, map[string]any{"name": "By time " + l, "layout": l, "visibility": "private"}, nil); code != 201 || v["layout"] != l {
			t.Fatalf("layout %s = %d %v", l, code, v)
		} else if code, _ := ada.do("DELETE", base+"/"+v["id"].(string), nil, nil); code != 204 {
			t.Fatalf("delete the %s view = %d", l, code)
		}
	}

	// what is refused, field by field
	for name, body := range map[string]map[string]any{
		"no name":          {},
		"blank name":       {"name": "   "},
		"long name":        {"name": string(make([]byte, 81))},
		"bad layout":       {"name": "x", "layout": "gantt"},
		"bad visibility":   {"name": "x", "visibility": "world"},
		"unknown filter":   {"name": "x", "filters": map[string]string{"owner": "me"}},
		"bad priority":     {"name": "x", "filters": map[string]string{"priority": "now"}},
		"bad state id":     {"name": "x", "filters": map[string]string{"state": "open"}},
		"bad assignee":     {"name": "x", "filters": map[string]string{"assignee": "someone"}},
		"long search text": {"name": "x", "filters": map[string]string{"q": string(make([]byte, 201))}},
	} {
		if code, body := ada.do("POST", base, body, nil); code != 422 {
			t.Errorf("%s: %d %v", name, code, body)
		}
	}

	// privacy: Bob sees the shared views, not Ada's private one, and cannot fetch it by id
	_, priv := ada.do("POST", base, map[string]any{"name": "Mine", "visibility": "private"}, nil)
	pid := priv["id"].(string)
	_, l := bob.do("GET", base, nil, nil)
	if got := names(l); got != "Plain,Urgent" {
		t.Fatalf("bob sees %s", got)
	}
	if code, _ := bob.do("GET", base+"/"+pid, nil, nil); code != 404 {
		t.Fatalf("someone else's private view must look absent: %d", code)
	}
	if code, _ := bob.do("PATCH", base+"/"+pid, map[string]any{"name": "Taken over"}, nil); code != 404 {
		t.Fatalf("nor may it be changed: %d", code)
	}
	if code, _ := bob.do("DELETE", base+"/"+pid, nil, nil); code != 404 {
		t.Fatalf("nor deleted: %d", code)
	}
	_, l = ada.do("GET", base, nil, nil)
	if got := names(l); got != "Mine,Plain,Urgent" {
		t.Fatalf("ada sees %s", got)
	}
	// the same private name may exist for two people, and next to a shared one of another name
	if code, _ := bob.do("POST", base, map[string]any{"name": "Mine", "visibility": "private"}, nil); code != 201 {
		t.Fatalf("private names are per person: %d", code)
	}
	if code, _ := bob.do("POST", base, map[string]any{"name": "mine", "visibility": "private"}, nil); code != 409 {
		t.Fatalf("but unique for one person: %d", code)
	}

	// changing: the owner may; a plain member may not touch someone else's shared view
	if code, p := ada.do("PATCH", base+"/"+id, map[string]any{"layout": "table"}, nil); code != 200 || p["layout"] != "table" || p["name"] != "Urgent" || p["filters"].(map[string]any)["priority"] != "urgent" {
		t.Fatalf("a partial change keeps the rest: %d %v", code, p)
	}
	if code, _ := bob.do("PATCH", base+"/"+id, map[string]any{"name": "Mine now"}, nil); code != 403 {
		t.Fatalf("a member changing another's shared view: %d", code)
	}
	if code, _ := bob.do("DELETE", base+"/"+id, nil, nil); code != 403 {
		t.Fatalf("a member deleting another's shared view: %d", code)
	}
	if code, _ := ada.do("PATCH", base+"/"+id, map[string]any{"filters": map[string]string{"priority": "bogus"}}, nil); code != 422 {
		t.Fatalf("a patch is validated too: %d", code)
	}
	if code, p := ada.do("PATCH", base+"/"+id, map[string]any{"filters": map[string]string{}}, nil); code != 200 || len(p["filters"].(map[string]any)) != 0 {
		t.Fatalf("an empty filter set clears the filters: %d %v", code, p)
	}

	// sharing a private view needs edit access, which a viewer guest lacks
	if code, g := gus.do("POST", base, map[string]any{"name": "Guest shared"}, nil); code != 403 {
		t.Fatalf("a viewer must not publish a shared view: %d %v", code, g)
	}
	code, gp := gus.do("POST", base, map[string]any{"name": "Guest private", "visibility": "private"}, nil)
	if code != 201 {
		t.Fatalf("a viewer may keep a private view: %d %v", code, gp)
	}
	if code, _ := gus.do("PATCH", base+"/"+gp["id"].(string), map[string]any{"visibility": "shared"}, nil); code != 403 {
		t.Fatalf("a viewer must not share it later: %d", code)
	}
	if code, _ := bob.do("PATCH", base+"/"+pid, map[string]any{"visibility": "shared"}, nil); code != 404 {
		t.Fatalf("still absent to bob: %d", code)
	}
	if code, s := ada.do("PATCH", base+"/"+pid, map[string]any{"visibility": "shared"}, nil); code != 200 || s["visibility"] != "shared" {
		t.Fatalf("the owner shares it: %d %v", code, s)
	}
	if code, _ := ada.do("PATCH", base+"/"+pid, map[string]any{"name": "Plain"}, nil); code != 409 {
		t.Fatalf("a rename onto a taken name: %d", code)
	}

	// a stranger learns nothing; deleting works and a deleted view is gone
	eve := login("eve@example.com")
	if code, _ := eve.do("GET", base, nil, nil); code != 404 {
		t.Fatalf("a stranger must not learn the project exists: %d", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+id, nil, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := ada.do("GET", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("gone: %d", code)
	}
	if code, _ := ada.do("GET", base+"/not-a-uuid", nil, nil); code != 404 {
		t.Fatalf("a malformed id: %d", code)
	}
}

func names(list map[string]any) string {
	out := ""
	for i, it := range list["items"].([]any) {
		if i > 0 {
			out += ","
		}
		out += it.(map[string]any)["name"].(string)
	}
	return out
}

// Views belong to their project: deleting the project takes them away, and another project has its own.
func TestViewsStayInTheirProject(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "ONE", "name": "One"}, nil)
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "TWO", "name": "Two"}, nil)
	_, v := ada.do("POST", ws+"/projects/ONE/views", map[string]any{"name": "Open"}, nil)
	if code, _ := ada.do("GET", ws+"/projects/TWO/views/"+v["id"].(string), nil, nil); code != 404 {
		t.Fatalf("a view of one project must not open under another: %d", code)
	}
	if code, _ := ada.do("POST", ws+"/projects/TWO/views", map[string]any{"name": "Open"}, nil); code != 201 {
		t.Fatalf("names are unique per project: %d", code)
	}
}

func TestWorkItemsAcrossProjectsHonourVisibilityAndFilters(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "BB", "name": "Beta"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "S", "name": "Secret", "visibility": "private"}, nil)
	mk := func(p string, body map[string]any) {
		t.Helper()
		if code, r := ada.do("POST", "/api/v2/workspaces/acme/projects/"+p+"/work-items", body, nil); code != 201 {
			t.Fatalf("create %v: %d %v", body, code, r)
		}
	}
	mk("A", map[string]any{"title": "Fix the Login page", "priority": "urgent", "assignees": []string{bob.id()}}) // A-1
	mk("A", map[string]any{"title": "Write docs", "priority": "low"})                                             // A-2
	mk("BB", map[string]any{"title": "Login for partners", "priority": "urgent"})                                 // BB-1
	mk("BB", map[string]any{"title": "Old thing"})                                                                // BB-2
	mk("S", map[string]any{"title": "Secret login plan", "priority": "urgent"})                                   // S-1
	_, states := ada.do("GET", "/api/v2/workspaces/acme/projects/BB/states", nil, nil)
	for _, s := range states["items"].([]any) {
		if s.(map[string]any)["state_group"] == "completed" {
			ada.do("PATCH", "/api/v2/workspaces/acme/projects/BB/work-items/2", map[string]any{"state_id": s.(map[string]any)["id"]}, nil)
		}
	}
	ada.do("POST", "/api/v2/workspaces/acme/projects/A/work-items/2/archive", nil, nil)

	ids := func(p *person, query string) []string {
		t.Helper()
		code, r := p.do("GET", "/api/v2/workspaces/acme/work-items"+query, nil, nil)
		if code != 200 {
			t.Fatalf("list %s = %d %v", query, code, r)
		}
		return identifiers(r["items"].([]any))
	}
	sorted := func(l []string) string { sort.Strings(l); return strings.Join(l, ",") }
	// Bob does not see the private project; archived items are left out
	if got := sorted(ids(bob, "")); got != "A-1,BB-1,BB-2" {
		t.Fatalf("bob sees %s", got)
	}
	if got := sorted(ids(ada, "")); got != "A-1,BB-1,BB-2,S-1" {
		t.Fatalf("ada sees %s", got)
	}
	for q, want := range map[string]string{
		"?priority=urgent":                 "A-1,BB-1",
		"?state_group=completed":           "BB-2",
		"?state_group=backlog":             "A-1,BB-1",
		"?assignee=me":                     "A-1",
		"?project=bb":                      "BB-1,BB-2",
		"?q=LOGIN":                         "A-1,BB-1",
		"?priority=urgent&q=partners":      "BB-1",
		"?assignee=" + bob.id():            "A-1",
		"?q=%25":                           "",
		"?state_group=started":             "",
		"?project=A&priority=urgent&q=fix": "A-1",
	} {
		if got := sorted(ids(bob, q)); got != want {
			t.Errorf("%s = %q, want %q", q, got, want)
		}
	}
	// the one the filter names is not leaked by a project filter either
	if got := ids(bob, "?project=S"); len(got) != 0 {
		t.Errorf("project S for bob = %v", got)
	}
	for _, q := range []string{"?priority=asap", "?state_group=done", "?assignee=nobody", "?q=" + strings.Repeat("x", 201)} {
		if code, _ := bob.do("GET", "/api/v2/workspaces/acme/work-items"+q, nil, nil); code != 422 {
			t.Errorf("%.30s = %d, want 422", q, code)
		}
	}
	_, r := bob.do("GET", "/api/v2/workspaces/acme/work-items?project=A", nil, nil)
	first := r["items"].([]any)[0].(map[string]any)
	if first["project_name"] != "Alpha" || first["state_group"] != "backlog" || len(first["assignee_ids"].([]any)) != 1 {
		t.Errorf("an item carries its project, state and assignees: %v", first)
	}
}

func TestWorkspaceViewsAreSharedOrPrivateAndChangedByOwnersAndAdmins(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme/views"

	code, v := ada.do("POST", base, map[string]any{"name": "Urgent everywhere", "filters": map[string]string{"priority": "urgent", "state_group": "started", "project": "ALUR", "assignee": "me", "q": "login"}}, nil)
	if code != 201 || v["visibility"] != "shared" || v["layout"] != "list" || v["mine"] != true {
		t.Fatalf("create = %d %v", code, v)
	}
	shared := v["id"].(string)
	for name, body := range map[string]map[string]any{
		"project filter":   {"name": "x", "filters": map[string]string{"state": "00000000-0000-0000-0000-000000000001"}}, // a project's own filter
		"bad priority":     {"name": "x", "filters": map[string]string{"priority": "asap"}},
		"bad group":        {"name": "x", "filters": map[string]string{"state_group": "done"}},
		"bad project code": {"name": "x", "filters": map[string]string{"project": "not a code!"}},
		"bad assignee":     {"name": "x", "filters": map[string]string{"assignee": "nobody"}},
		"no name":          {"filters": map[string]string{}},
		"blank name":       {"name": "  "},
		"long name":        {"name": strings.Repeat("n", 81)},
		"layout":           {"name": "x", "layout": "calendar"},
		"visibility":       {"name": "x", "visibility": "public"},
	} {
		if code, _ := ada.do("POST", base, body, nil); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	if code, _ := ada.do("POST", base, map[string]any{"name": "URGENT EVERYWHERE"}, nil); code != 409 {
		t.Errorf("a shared name twice = %d, want 409", code)
	}
	// a private view: others do not see it, and the same name can be private for someone else
	code, mine := bob.do("POST", base, map[string]any{"name": "My queue", "visibility": "private", "filters": map[string]string{"assignee": "me"}}, nil)
	if code != 201 {
		t.Fatalf("private = %d %v", code, mine)
	}
	if code, _ := ada.do("POST", base, map[string]any{"name": "my queue", "visibility": "private"}, nil); code != 201 {
		t.Errorf("the same private name for someone else = %d, want 201", code)
	}
	names := func(p *person) []string {
		_, l := p.do("GET", base, nil, nil)
		out := []string{}
		for _, x := range l["items"].([]any) {
			out = append(out, x.(map[string]any)["name"].(string))
		}
		return out
	}
	if got := strings.Join(names(bob), "|"); got != "My queue|Urgent everywhere" {
		t.Errorf("bob sees %q", got)
	}
	if got := strings.Join(names(ada), "|"); got != "my queue|Urgent everywhere" {
		t.Errorf("ada sees %q", got)
	}
	if code, _ := ada.do("PATCH", base+"/"+mine["id"].(string), map[string]any{"name": "mine now"}, nil); code != 404 {
		t.Errorf("changing someone's private view = %d, want 404", code)
	}
	if code, _ := ada.do("DELETE", base+"/"+mine["id"].(string), nil, nil); code != 404 {
		t.Errorf("deleting someone's private view = %d, want 404", code)
	}
	// a member does not change a shared view that is not theirs; an admin does
	if code, _ := bob.do("PATCH", base+"/"+shared, map[string]any{"name": "Bob's now"}, nil); code != 403 {
		t.Errorf("a member changes a shared view = %d, want 403", code)
	}
	if code, _ := bob.do("DELETE", base+"/"+shared, nil, nil); code != 403 {
		t.Errorf("a member deletes it = %d, want 403", code)
	}
	code, v = bob.do("POST", base, map[string]any{"name": "Bob shared"}, nil)
	if code != 201 {
		t.Fatalf("bob shares = %d", code)
	}
	if code, r := ada.do("PATCH", base+"/"+v["id"].(string), map[string]any{"layout": "table", "filters": map[string]string{"priority": "high"}}, nil); code != 200 || r["layout"] != "table" || r["filters"].(map[string]any)["priority"] != "high" {
		t.Errorf("an admin changes a member's shared view = %d %v", code, r)
	}
	if code, _ := ada.do("DELETE", base+"/"+v["id"].(string), nil, nil); code != 204 {
		t.Errorf("an admin deletes it = %d", code)
	}
	if code, _ := ada.do("PATCH", base+"/"+shared, map[string]any{"visibility": "private"}, nil); code != 200 {
		t.Errorf("the owner makes it private = %d", code)
	}
	if got := strings.Join(names(bob), "|"); got != "My queue" {
		t.Errorf("bob after it went private: %q", got)
	}
	// a guest keeps private views only
	if code, _ := gus.do("POST", base, map[string]any{"name": "Shared by a guest"}, nil); code != 403 {
		t.Errorf("a guest shares = %d, want 403", code)
	}
	if code, _ := gus.do("POST", base, map[string]any{"name": "Guest's own", "visibility": "private"}, nil); code != 201 {
		t.Errorf("a guest keeps a private view = %d, want 201", code)
	}
}
