package server_test

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"

	"alur.work/v2/internal/mcp"
)

// A tool result that does not match its output schema is recorded here by the server and fails the test that
// made the call: see tool() in mcp_test.go.
var (
	mismatchMu sync.Mutex
	mismatches []string
)

func init() {
	mcp.OnOutputMismatch = func(tool string, problems map[string]string) {
		mismatchMu.Lock()
		defer mismatchMu.Unlock()
		mismatches = append(mismatches, fmt.Sprintf("%s: %v", tool, problems))
	}
}

func failOnOutputMismatch(t testing.TB) {
	t.Helper()
	mismatchMu.Lock()
	defer mismatchMu.Unlock()
	if len(mismatches) > 0 {
		t.Errorf("a tool result does not match its output schema: %v", mismatches)
		mismatches = nil
	}
}

// ---- helpers ----

// fixture is a workspace "acme" with an owner and a read and a write token for the owner.
type fixture struct {
	e           *env
	login       func(string) *person
	sql         func(string, ...any)
	ada         *person
	read, write *person
}

func newFixture(t *testing.T, projects ...[2]string) *fixture {
	t.Helper()
	e, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for _, p := range projects {
		if code, r := ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": p[0], "name": p[1]}, nil); code != 201 {
			t.Fatalf("create project %s: %d %v", p[0], code, r)
		}
	}
	f := &fixture{e: e, login: login, sql: sql, ada: ada}
	f.read, f.write = f.tokens(ada, "acme")
	return f
}

func (f *fixture) tokens(p *person, ws string) (read, write *person) {
	_, rt := p.do("POST", "/api/v2/tokens", map[string]any{"name": "r", "workspace": ws, "scope": "read"}, nil)
	_, wt := p.do("POST", "/api/v2/tokens", map[string]any{"name": "w", "workspace": ws, "scope": "write"}, nil)
	return bearer(f.e, rt["token"].(string)), bearer(f.e, wt["token"].(string))
}

func items(r map[string]any) []map[string]any {
	var out []map[string]any
	list, _ := structured(r)["items"].([]any)
	for _, it := range list {
		out = append(out, it.(map[string]any))
	}
	return out
}

func idents(r map[string]any) []string {
	var out []string
	for _, it := range items(r) {
		out = append(out, it["identifier"].(string))
	}
	return out
}

func fieldsOf(r map[string]any) map[string]any {
	e, _ := structured(r)["error"].(map[string]any)
	f, _ := e["fields"].(map[string]any)
	return f
}

func mustOK(t *testing.T, r map[string]any) map[string]any {
	t.Helper()
	if r["isError"] == true {
		t.Fatalf("tool failed: %v", r)
	}
	return structured(r)
}

func (f *fixture) create(t *testing.T, project, title string, extra map[string]any) map[string]any {
	t.Helper()
	a := map[string]any{"project": project, "title": title}
	for k, v := range extra {
		a[k] = v
	}
	return mustOK(t, tool(t, f.write, "create_work_item", a))
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func toolList(t *testing.T, p *person) map[string]map[string]any {
	t.Helper()
	code, res := rpc(p, "tools/list", nil)
	if code != 200 {
		t.Fatalf("tools/list = %d", code)
	}
	out := map[string]map[string]any{}
	for _, it := range res["result"].(map[string]any)["tools"].([]any) {
		m := it.(map[string]any)
		out[m["name"].(string)] = m
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	var k []string
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}

// ---- 1. what is advertised is what the handler does ----

// sample makes a value of the kind a property's schema describes. It is wrong on purpose where the tool will
// look the value up (a project called x does not exist), so a call made with it changes nothing.
func sample(s map[string]any) any {
	if en, ok := s["enum"].([]any); ok && len(en) > 0 {
		return en[0]
	}
	typ := s["type"]
	if l, ok := typ.([]any); ok {
		for _, x := range l {
			if x != "null" {
				typ = x
			}
		}
	}
	switch typ {
	case "integer", "number":
		if m, ok := s["minimum"].(float64); ok {
			return m
		}
		return 1
	case "boolean":
		return true
	case "array":
		if it, ok := s["items"].(map[string]any); ok && it["type"] == "object" {
			return []any{map[string]any{}}
		}
		return []any{"x"}
	case "object":
		return map[string]any{}
	}
	return "x"
}

// Every argument a tool advertises is either carried out or refused by name, never silently dropped: an
// argument marked "Not available yet" in the catalog is refused, and every other one is not.
func TestMCPEveryAdvertisedArgumentIsHonouredOrRefused(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	tools := toolList(t, f.write)
	if len(tools) < 40 {
		t.Fatalf("only %d tools listed", len(tools))
	}
	checked, refused := 0, 0
	for _, name := range sortedKeys(tools) {
		schema := tools[name]["inputSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		required, _ := schema["required"].([]any)
		for _, prop := range sortedKeys(props) {
			args := map[string]any{}
			for _, r := range required {
				args[r.(string)] = sample(props[r.(string)].(map[string]any))
			}
			ps := props[prop].(map[string]any)
			args[prop] = sample(ps)
			r := tool(t, f.write, name, args)
			got := fieldsOf(r)[prop]
			wantRefused := strings.HasPrefix(fmt.Sprint(ps["description"]), "Not available yet")
			switch {
			case wantRefused && got != "not supported yet":
				t.Errorf("%s.%s is marked not available yet but was not refused: %v", name, prop, got)
			case !wantRefused && got == "not supported yet":
				t.Errorf("%s.%s is advertised as available but is refused", name, prop)
			}
			checked++
			if wantRefused {
				refused++
			}
		}
	}
	t.Logf("%d arguments of %d tools checked, %d refused by name", checked, len(tools), refused)
	if refused == 0 {
		t.Fatal("no deferred argument was exercised")
	}
}

// ---- 2. filters ----

func TestMCPListWorkItemsFiltersByManyPrioritiesAndStateGroups(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	f.create(t, "ALUR", "u1", map[string]any{"priority": "urgent", "state": "Backlog"})
	f.create(t, "ALUR", "h1", map[string]any{"priority": "high", "state": "In Progress"})
	f.create(t, "ALUR", "m1", map[string]any{"priority": "medium", "state": "Done"})
	f.create(t, "WEB", "l1", map[string]any{"priority": "low", "state": "In Progress"})
	f.create(t, "WEB", "u2", map[string]any{"priority": "urgent", "state": "Done", "description": "mentions Needle here"})
	f.create(t, "WEB", "n1", map[string]any{"priority": "none", "state": "Cancelled"})

	list := func(a map[string]any) []string {
		return idents(tool(t, f.read, "list_work_items", a))
	}
	want := func(name string, got []string, w ...string) {
		t.Helper()
		sort.Strings(got)
		sort.Strings(w)
		if !sameStrings(got, w) {
			t.Errorf("%s = %v, want %v", name, got, w)
		}
	}
	want("two priorities", list(map[string]any{"priorities": []string{"urgent", "high"}}), "ALUR-1", "ALUR-2", "WEB-2")
	want("one priority", list(map[string]any{"priorities": []string{"low"}}), "WEB-1")
	want("two state groups", list(map[string]any{"state_groups": []string{"started", "completed"}}), "ALUR-2", "ALUR-3", "WEB-1", "WEB-2")
	want("priorities and state groups together", list(map[string]any{"priorities": []string{"urgent", "high"}, "state_groups": []string{"started", "completed"}}), "ALUR-2", "WEB-2")
	want("a project and a state group", list(map[string]any{"project": "WEB", "state_groups": []string{"cancelled"}}), "WEB-3")
	want("text in the description", list(map[string]any{"query": "needle"}), "WEB-2")
	want("text in the title", list(map[string]any{"query": "U1"}), "ALUR-1")
	want("nothing matches", list(map[string]any{"priorities": []string{"urgent"}, "state_groups": []string{"cancelled"}}))

	// A filter that matches several items must not be thinned by the page: two matches, a page of two.
	for i := 0; i < 6; i++ {
		f.create(t, "ALUR", fmt.Sprintf("low %d", i), map[string]any{"priority": "low"})
	}
	r := tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR", "priorities": []string{"urgent", "high"}, "limit": 2})
	if got := idents(r); len(got) != 2 || structured(r)["total"] != float64(2) || structured(r)["has_more"] != false {
		t.Errorf("filtering after paging: %v %v", got, structured(r))
	}
}

func TestMCPListWorkItemsByAssigneeParentCycleModuleAndItems(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"cycles": true, "modules": true}}, nil)
	gus := f.login("gus@example.com")
	f.sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, gus.id())
	a := f.create(t, "ALUR", "parent", nil)
	f.create(t, "ALUR", "child 1", map[string]any{"parent": "ALUR-1"})
	f.create(t, "ALUR", "child 2", map[string]any{"parent": "ALUR-1"})
	f.create(t, "ALUR", "loner", nil)
	cy := mustOK(t, tool(t, f.write, "create_cycle", map[string]any{"project": "ALUR", "name": "Sprint 1", "start_date": "2026-01-05", "end_date": "2026-01-18"}))
	mo := mustOK(t, tool(t, f.write, "create_module", map[string]any{"project": "ALUR", "name": "Onboarding"}))
	f.sql(`UPDATE work_items SET cycle_id = $1 WHERE project_id = (SELECT id FROM projects WHERE identifier='ALUR') AND sequence = 4`, cy["id"])
	f.sql(`INSERT INTO module_work_items (workspace_id, project_id, module_id, work_item_id) SELECT workspace_id, project_id, $1, id FROM work_items WHERE sequence = 3`, mo["id"])
	f.sql(`INSERT INTO work_item_assignees (workspace_id, work_item_id, user_id) SELECT workspace_id, id, $1 FROM work_items WHERE sequence = 4`, f.ada.id())
	f.sql(`INSERT INTO work_item_assignees (workspace_id, work_item_id, user_id) SELECT workspace_id, id, $1 FROM work_items WHERE sequence = 2`, gus.id())

	ids := func(a map[string]any) []string {
		r := tool(t, f.read, "list_work_items", a)
		if r["isError"] == true {
			t.Fatalf("%v: %v", a, r)
		}
		return idents(r)
	}
	for name, c := range map[string]struct {
		args map[string]any
		want []string
	}{
		"assigned to me":          {map[string]any{"assigned_to": "me"}, []string{"ALUR-4"}},
		"assigned by email":       {map[string]any{"assigned_to": "GUS@example.com"}, []string{"ALUR-2"}},
		"sub-items by identifier": {map[string]any{"parent": "ALUR-1"}, []string{"ALUR-3", "ALUR-2"}},
		"sub-items by id":         {map[string]any{"parent": a["id"]}, []string{"ALUR-3", "ALUR-2"}},
		"cycle by name":           {map[string]any{"project": "ALUR", "cycle": "sprint 1"}, []string{"ALUR-4"}},
		"cycle by id":             {map[string]any{"project": "ALUR", "cycle": cy["id"]}, []string{"ALUR-4"}},
		"module by name":          {map[string]any{"project": "alur", "module": "Onboarding"}, []string{"ALUR-3"}},
		"exactly these, in order": {map[string]any{"items": []string{"ALUR-4", "ALUR-1", "ALUR-4"}}, []string{"ALUR-4", "ALUR-1"}},
	} {
		if got := ids(c.args); !sameStrings(got, c.want) {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
	// items takes ids too, answers in the order given, and names what it could not find.
	r := mustOK(t, tool(t, f.read, "list_work_items", map[string]any{"items": []any{"NOPE-1", a["id"], "ALUR-3", "not a key"}}))
	if got := idents(map[string]any{"structuredContent": r}); !sameStrings(got, []string{"ALUR-1", "ALUR-3"}) {
		t.Errorf("items = %v", got)
	}
	if miss := fmt.Sprint(r["missing"]); miss != "[NOPE-1 not a key]" {
		t.Errorf("missing = %s", miss)
	}
	// Mistakes are named, not ignored.
	for name, c := range map[string]struct {
		args  map[string]any
		field string
	}{
		"cycle needs a project":  {map[string]any{"cycle": "Sprint 1"}, "cycle"},
		"no such cycle":          {map[string]any{"project": "ALUR", "cycle": "nope"}, "cycle"},
		"no such module":         {map[string]any{"project": "ALUR", "module": "nope"}, "module"},
		"no such parent":         {map[string]any{"parent": "ALUR-99"}, "parent"},
		"no such assignee":       {map[string]any{"assigned_to": "nobody@example.com"}, "assigned_to"},
		"nested filter deferred": {map[string]any{"filter": `{"field":"priority","op":"is","value":"high"}`}, "filter"},
		"intake deferred":        {map[string]any{"intake": true}, "intake"},
	} {
		r := tool(t, f.read, "list_work_items", c.args)
		if toolErrCode(r) != "validation_failed" || fieldsOf(r)[c.field] == nil {
			t.Errorf("%s: %v", name, r)
		}
	}
}

// ---- 3. pagination ----

func TestMCPCrossProjectPaginationIsGlobalAndStable(t *testing.T) {
	f := newFixture(t, [2]string{"GAM", "Gamma"}, [2]string{"ALP", "Alpha"}, [2]string{"BET", "Beta"})
	for i := 1; i <= 5; i++ {
		f.create(t, "ALP", fmt.Sprintf("a%d", i), nil)
	}
	for i := 1; i <= 3; i++ {
		f.create(t, "BET", fmt.Sprintf("b%d", i), nil)
	}
	for i := 1; i <= 4; i++ {
		f.create(t, "GAM", fmt.Sprintf("g%d", i), nil)
	}
	all := idents(tool(t, f.read, "list_work_items", map[string]any{"limit": 200}))
	// By project name, then newest first within the project.
	want := []string{"ALP-5", "ALP-4", "ALP-3", "ALP-2", "ALP-1", "BET-3", "BET-2", "BET-1", "GAM-4", "GAM-3", "GAM-2", "GAM-1"}
	if !sameStrings(all, want) {
		t.Fatalf("order = %v", all)
	}
	// A page of 2 across three projects is 2 items, not 2 per project.
	r := tool(t, f.read, "list_work_items", map[string]any{"limit": 2})
	if got := idents(r); len(got) != 2 {
		t.Fatalf("limit 2 over 3 projects gave %v", got)
	}
	// Walking the pages by offset visits every item once, in the same order, whatever the page size.
	for _, size := range []int{1, 2, 5, 7, 12, 50} {
		var seen []string
		offset := 0
		for pages := 0; pages < 20; pages++ {
			r := tool(t, f.read, "list_work_items", map[string]any{"limit": size, "offset": offset})
			s := structured(r)
			if s["total"] != float64(12) || s["limit"] != float64(size) || s["offset"] != float64(offset) {
				t.Fatalf("size %d offset %d: %v", size, offset, s)
			}
			page := idents(r)
			seen = append(seen, page...)
			if s["has_more"] != true {
				if s["next_offset"] != nil {
					t.Fatalf("last page has next_offset: %v", s)
				}
				break
			}
			if s["next_offset"] != float64(offset+len(page)) {
				t.Fatalf("next_offset = %v after %d at %d", s["next_offset"], len(page), offset)
			}
			offset += len(page)
		}
		if !sameStrings(seen, want) {
			t.Errorf("page size %d visited %v", size, seen)
		}
	}
	// Past the end there is nothing to show but the total is still told.
	r = tool(t, f.read, "list_work_items", map[string]any{"offset": 40})
	if s := structured(r); len(idents(r)) != 0 || s["total"] != float64(12) || s["has_more"] != false {
		t.Errorf("past the end: %v", s)
	}
	// One project pages by the same rules.
	r = tool(t, f.read, "list_work_items", map[string]any{"project": "ALP", "limit": 2, "offset": 4})
	if got := idents(r); !sameStrings(got, []string{"ALP-1"}) || structured(r)["total"] != float64(5) {
		t.Errorf("project page = %v %v", got, structured(r))
	}
}

func TestMCPListsMoreThanTwoHundredWorkItems(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	// Bulk rows go in directly: 150 + 100 items, priorities cycling urgent, high, medium, low, none.
	for _, p := range []struct {
		code     string
		from, to int
	}{{"ALUR", 1, 150}, {"WEB", 1, 100}} {
		f.sql(`INSERT INTO work_items (id, workspace_id, project_id, sequence, title, state_id, created_by, priority)
			SELECT gen_random_uuid(), p.workspace_id, p.id, g, 'Bulk ' || g, s.id, $1,
			       (ARRAY['urgent','high','medium','low','none'])[1 + g % 5]
			FROM projects p JOIN states s ON s.project_id = p.id AND s.is_default
			CROSS JOIN generate_series($3::int, $4::int) g WHERE p.identifier = $2`, f.ada.id(), p.code, p.from, p.to)
		f.sql(`UPDATE projects SET item_sequence = $2 WHERE identifier = $1`, p.code, p.to)
	}
	seen := map[string]bool{}
	var order []string
	for offset := 0; ; {
		r := tool(t, f.read, "list_work_items", map[string]any{"limit": 200, "offset": offset})
		s := structured(r)
		if s["total"] != float64(250) {
			t.Fatalf("total = %v", s["total"])
		}
		for _, id := range idents(r) {
			if seen[id] {
				t.Fatalf("%s listed twice", id)
			}
			seen[id] = true
			order = append(order, id)
		}
		if s["has_more"] != true {
			break
		}
		offset = int(s["next_offset"].(float64))
	}
	if len(seen) != 250 || order[0] != "ALUR-150" || order[149] != "ALUR-1" || order[150] != "WEB-100" {
		t.Fatalf("saw %d items, order starts %v", len(seen), order[:3])
	}
	// Filters see past the first 200 too: 2 in 5 are urgent or high.
	r := tool(t, f.read, "list_work_items", map[string]any{"priorities": []string{"urgent", "high"}, "limit": 200})
	if structured(r)["total"] != float64(100) || len(items(r)) != 100 {
		t.Errorf("urgent or high: %v of %v", len(items(r)), structured(r)["total"])
	}
	// The newest item of a project is reachable by its page, wherever it falls.
	r = tool(t, f.read, "list_work_items", map[string]any{"project": "ALUR", "offset": 149, "limit": 5})
	if got := idents(r); !sameStrings(got, []string{"ALUR-1"}) {
		t.Errorf("last of ALUR = %v", got)
	}
	// Counts see every item.
	for _, p := range items(tool(t, f.read, "list_projects", nil)) {
		c := p["work_item_counts"].(map[string]any)
		want := map[string]float64{"ALUR": 150, "WEB": 100}[p["identifier"].(string)]
		if c["total"] != want || c["open"] != want {
			t.Errorf("%v counts = %v", p["identifier"], c)
		}
	}
}

// ---- 4. who may see what ----

func TestMCPPrivateProjectsAndTenantsStayIsolated(t *testing.T) {
	f := newFixture(t, [2]string{"PUB", "Public"})
	f.ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	pub := f.create(t, "PUB", "open item", nil)
	sec := f.create(t, "SEC", "secret item", nil)
	// A second workspace with the same project code, and an outsider of the first.
	f.ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "beta", "name": "Beta"}, nil)
	f.ada.do("POST", "/api/v2/workspaces/beta/projects", map[string]any{"identifier": "SEC", "name": "Other secret"}, nil)
	_, betaWrite := f.tokens(f.ada, "beta")
	betaItem := mustOK(t, tool(t, betaWrite, "create_work_item", map[string]any{"project": "SEC", "title": "beta item"}))

	// Gus is a member of acme but not of SEC; Ned is a guest with a grant on SEC only.
	gus, ned := f.login("gus@example.com"), f.login("ned@example.com")
	f.sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, gus.id())
	f.sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, ned.id())
	f.ada.do("PUT", "/api/v2/workspaces/acme/projects/SEC/members/"+ned.id(), map[string]any{"role": "viewer"}, nil)
	gusRead, _ := f.tokens(gus, "acme")
	nedRead, _ := f.tokens(ned, "acme")

	// Gus: the public project only, whichever way he asks.
	if got := idents(tool(t, gusRead, "list_work_items", nil)); !sameStrings(got, []string{"PUB-1"}) {
		t.Errorf("gus lists %v", got)
	}
	if got := idents(tool(t, gusRead, "list_work_items", map[string]any{"query": "secret"})); len(got) != 0 {
		t.Errorf("gus finds %v by text", got)
	}
	if code := toolErrCode(tool(t, gusRead, "list_work_items", map[string]any{"project": "SEC"})); code != "not_found" {
		t.Errorf("gus lists SEC = %q", code)
	}
	for name, ref := range map[string]string{"identifier": "SEC-1", "id": sec["id"].(string)} {
		if code := toolErrCode(tool(t, gusRead, "get_work_item", map[string]any{"work_item": ref})); code != "not_found" {
			t.Errorf("gus gets SEC by %s = %q", name, code)
		}
	}
	r := mustOK(t, tool(t, gusRead, "list_work_items", map[string]any{"items": []any{sec["id"], "SEC-1", pub["id"]}}))
	if got := idents(map[string]any{"structuredContent": r}); !sameStrings(got, []string{"PUB-1"}) || fmt.Sprint(r["missing"]) != fmt.Sprintf("[%s SEC-1]", sec["id"]) {
		t.Errorf("gus asks for SEC by items: %v %v", got, r)
	}
	if code := toolErrCode(tool(t, gusRead, "get_project", map[string]any{"project": "SEC"})); code != "not_found" {
		t.Errorf("gus gets SEC = %q", code)
	}
	var codes []string
	for _, p := range items(tool(t, gusRead, "list_projects", nil)) {
		codes = append(codes, p["identifier"].(string))
	}
	if !sameStrings(codes, []string{"PUB"}) {
		t.Errorf("gus sees projects %v", codes)
	}
	// The parent filter and the sub-item list do not open a way in either.
	if code := toolErrCode(tool(t, gusRead, "list_work_items", map[string]any{"parent": "SEC-1"})); code != "validation_failed" {
		t.Errorf("gus lists sub-items of SEC-1 = %q", code)
	}

	// Ned, a guest, sees the one project he was given and cannot list the people of the workspace.
	if got := idents(tool(t, nedRead, "list_work_items", nil)); !sameStrings(got, []string{"SEC-1"}) {
		t.Errorf("ned lists %v", got)
	}
	if code := toolErrCode(tool(t, nedRead, "list_work_items", map[string]any{"assigned_to": "gus@example.com"})); code != "validation_failed" {
		t.Errorf("a guest looking up a person by email = %q", code)
	}
	if got := structured(tool(t, nedRead, "get_project", map[string]any{"project": "SEC"}))["workflow"].(map[string]any)["members"]; len(got.([]any)) != 0 {
		t.Errorf("a guest sees the members: %v", got)
	}

	// Tenants: the same code in another workspace is another project, and an id does not cross over.
	if code := toolErrCode(tool(t, f.read, "get_work_item", map[string]any{"work_item": betaItem["id"]})); code != "not_found" {
		t.Errorf("acme token gets a beta item by id = %q", code)
	}
	if code := toolErrCode(tool(t, betaWrite, "get_work_item", map[string]any{"work_item": sec["id"]})); code != "not_found" {
		t.Errorf("beta token gets an acme item by id = %q", code)
	}
	if code := toolErrCode(tool(t, betaWrite, "update_work_item", map[string]any{"work_item": sec["id"], "title": "taken"})); code != "not_found" {
		t.Errorf("beta token updates an acme item by id = %q", code)
	}
	if code := toolErrCode(tool(t, betaWrite, "add_comment", map[string]any{"work_item": sec["id"], "body": "hi"})); code != "not_found" {
		t.Errorf("beta token comments on an acme item by id = %q", code)
	}
	if got := mustOK(t, tool(t, betaWrite, "get_work_item", map[string]any{"work_item": "SEC-1"})); got["title"] != "beta item" {
		t.Errorf("SEC-1 in beta = %v", got["title"])
	}
	if got := idents(tool(t, betaWrite, "list_work_items", nil)); !sameStrings(got, []string{"SEC-1"}) {
		t.Errorf("beta lists %v", got)
	}
	if code := toolErrCode(tool(t, f.read, "list_work_items", map[string]any{"workspace": "beta"})); code != "not_found" {
		t.Errorf("another workspace by argument = %q", code)
	}
	// The counts of a project are not told to someone who cannot see it, and the secret item is counted once.
	for _, p := range items(tool(t, f.read, "list_projects", nil)) {
		if c := p["work_item_counts"].(map[string]any); c["total"] != float64(1) {
			t.Errorf("%v counts %v", p["identifier"], c)
		}
	}
}

// ---- 5. one work item, by id or by identifier ----

func TestMCPWorkItemsResolveByIdOrIdentifier(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	a := f.create(t, "ALUR", "First", map[string]any{"description": "Body text"})
	id := a["id"].(string)
	for _, ref := range []string{"ALUR-1", "alur-1", " ALUR-1 ", id, strings.ToUpper(id)} {
		g := mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": ref}))
		if g["id"] != id || g["identifier"] != "ALUR-1" || g["description"] != "Body text" {
			t.Errorf("get %q = %v", ref, g)
		}
	}
	// The same for the tools that change a work item.
	u := mustOK(t, tool(t, f.write, "update_work_item", map[string]any{"work_item": id, "title": "First, renamed", "state": "Done"}))
	if u["identifier"] != "ALUR-1" || u["title"] != "First, renamed" || u["state"] != "Done" || u["state_group"] != "completed" || u["completed"] != true || u["completed_at"] == nil {
		t.Errorf("update by id = %v", u)
	}
	if r := tool(t, f.write, "add_comment", map[string]any{"work_item": id, "body": "by id"}); r["isError"] == true {
		t.Errorf("comment by id = %v", r)
	}
	f.create(t, "ALUR", "Second", nil)
	mustOK(t, tool(t, f.write, "add_relation", map[string]any{"work_item": id, "other": "ALUR-2", "type": "relates"}))
	// A moved item answers to its old identifier and to its id.
	mustOK(t, tool(t, f.write, "move_work_item", map[string]any{"work_item": id, "project": "WEB"}))
	for _, ref := range []string{"ALUR-1", id, "WEB-1"} {
		if g := mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": ref})); g["identifier"] != "WEB-1" || g["project"] != "WEB" {
			t.Errorf("moved item by %q = %v", ref, g["identifier"])
		}
	}
	// What cannot be an identifier or an id is a validation error naming the argument.
	for _, ref := range []string{"nonsense", "ALUR", "ALUR-0", "ALUR-x", "-1", "00000000-0000-0000-0000-00000000000x"} {
		if r := tool(t, f.read, "get_work_item", map[string]any{"work_item": ref}); toolErrCode(r) != "validation_failed" || fieldsOf(r)["work_item"] == nil {
			t.Errorf("get %q = %v", ref, r)
		}
	}
	if code := toolErrCode(tool(t, f.read, "get_work_item", map[string]any{"work_item": "ALUR-77"})); code != "not_found" {
		t.Errorf("a missing identifier = %q", code)
	}
	if code := toolErrCode(tool(t, f.read, "get_work_item", map[string]any{"work_item": "6f1c2d3e-0000-4000-8000-000000000000"})); code != "not_found" {
		t.Errorf("a missing id = %q", code)
	}
}

// ---- 6. the shape of what comes back ----

func TestMCPWorkItemsCarryStateNamesAndTimestamps(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	c := f.create(t, "ALUR", "Shape", map[string]any{"description": "d", "state": "In Progress", "priority": "high", "due_date": "2026-12-24"})
	f.create(t, "ALUR", "Kid", map[string]any{"parent": "ALUR-1"})
	f.create(t, "ALUR", "Other", nil)
	mustOK(t, tool(t, f.write, "add_relation", map[string]any{"work_item": "ALUR-1", "other": "ALUR-3", "type": "blocks"}))
	for i := 0; i < 3; i++ {
		tool(t, f.write, "add_comment", map[string]any{"work_item": "ALUR-1", "body": fmt.Sprintf("note %d", i)})
	}
	check := func(where string, w map[string]any) {
		t.Helper()
		for _, k := range []string{"id", "identifier", "sequence", "project", "project_id", "project_name", "title", "state_id", "state", "state_group", "priority", "created_at", "updated_at", "completed_at", "due_date", "assignee_ids", "label_ids", "created_by", "completed", "page_count"} {
			if _, ok := w[k]; !ok {
				t.Errorf("%s lacks %s: %v", where, k, w)
			}
		}
		if w["state"] != "In Progress" || w["state_group"] != "started" || w["priority"] != "high" || w["project"] != "ALUR" || w["project_name"] != "Alur" || w["due_date"] != "2026-12-24" || w["completed"] != false {
			t.Errorf("%s = %v", where, w)
		}
	}
	check("create", c)
	check("get", mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": "ALUR-1"})))
	l := items(tool(t, f.read, "list_work_items", map[string]any{"query": "shape"}))
	if len(l) != 1 {
		t.Fatalf("list = %v", l)
	}
	check("list", l[0])
	if _, has := l[0]["description"]; has {
		t.Error("a list carries descriptions, which the catalog says it leaves out")
	}
	u := mustOK(t, tool(t, f.write, "update_work_item", map[string]any{"work_item": "ALUR-1", "priority": "low"}))
	if u["priority"] != "low" || u["state"] != "In Progress" || u["updated_at"] == "" {
		t.Errorf("update = %v", u)
	}

	g := mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": "ALUR-1"}))
	if subs := g["sub_items"].([]any); len(subs) != 1 || subs[0].(map[string]any)["identifier"] != "ALUR-2" {
		t.Errorf("sub_items = %v", g["sub_items"])
	}
	if rels := g["relations"].([]any); len(rels) != 1 || rels[0].(map[string]any)["identifier"] != "ALUR-3" || rels[0].(map[string]any)["type"] != "blocks" {
		t.Errorf("relations = %v", g["relations"])
	}
	if cs := g["comments"].([]any); len(cs) != 3 || g["comments_total"] != float64(3) {
		t.Errorf("comments = %v", g["comments"])
	}
	if g["description"] != "d" {
		t.Errorf("description = %v", g["description"])
	}
	// The older shape is still there: a reader of the fields the REST API has finds them under the same names.
	rest := getItem(t, f.ada, "ALUR", 1)
	for k := range rest {
		if _, ok := g[k]; !ok {
			t.Errorf("REST field %s is missing from get_work_item", k)
		}
	}
}

func TestMCPProjectsCarryCountsAndWorkflow(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"cycles": true, "modules": true}}, nil)
	for _, c := range []struct{ title, state string }{{"a", "Backlog"}, {"b", "Todo"}, {"c", "In Progress"}, {"d", "In Progress"}, {"e", "Done"}, {"f", "Cancelled"}} {
		f.create(t, "ALUR", c.title, map[string]any{"state": c.state})
	}
	tool(t, f.write, "create_label", map[string]any{"project": "ALUR", "name": "bug", "color": "#ff0000"})
	cy := mustOK(t, tool(t, f.write, "create_cycle", map[string]any{"project": "ALUR", "name": "Sprint 1", "start_date": "2026-01-05", "end_date": "2026-01-18"}))
	mo := mustOK(t, tool(t, f.write, "create_module", map[string]any{"project": "ALUR", "name": "Onboarding"}))
	mustOK(t, tool(t, f.write, "create_module", map[string]any{"project": "ALUR", "name": "Empty"}))
	f.sql(`UPDATE work_items SET cycle_id = $1 WHERE sequence IN (3, 5)`, cy["id"])
	f.sql(`INSERT INTO module_work_items (workspace_id, project_id, module_id, work_item_id) SELECT workspace_id, project_id, $1, id FROM work_items WHERE sequence IN (3, 4, 6)`, mo["id"])
	// An archived item counts nowhere.
	f.sql(`UPDATE work_items SET archived_at = now() WHERE sequence = 2`)

	p := mustOK(t, tool(t, f.read, "get_project", map[string]any{"project": "alur"}))
	counts := p["work_item_counts"].(map[string]any)
	by := counts["by_state_group"].(map[string]any)
	if counts["total"] != float64(5) || counts["open"] != float64(3) || by["backlog"] != float64(1) || by["unstarted"] != float64(0) || by["started"] != float64(2) || by["completed"] != float64(1) || by["cancelled"] != float64(1) {
		t.Errorf("counts = %v", counts)
	}
	for _, k := range []string{"id", "identifier", "name", "visibility", "role", "created_at"} {
		if p[k] == nil {
			t.Errorf("project lacks %s", k)
		}
	}
	wf := p["workflow"].(map[string]any)
	var states []string
	for _, s := range wf["states"].([]any) {
		s := s.(map[string]any)
		states = append(states, s["name"].(string)+":"+s["state_group"].(string))
	}
	if !sameStrings(states, []string{"Backlog:backlog", "Todo:unstarted", "In Progress:started", "Done:completed", "Cancelled:cancelled"}) {
		t.Errorf("states = %v", states)
	}
	if ls := wf["labels"].([]any); len(ls) != 1 || ls[0].(map[string]any)["name"] != "bug" {
		t.Errorf("labels = %v", ls)
	}
	cycles := wf["cycles"].([]any)
	if len(cycles) != 1 || cycles[0].(map[string]any)["name"] != "Sprint 1" || fmt.Sprint(cycles[0].(map[string]any)["progress"]) != "map[completed:1 started:1]" {
		t.Errorf("cycles = %v", cycles)
	}
	modules := wf["modules"].([]any)
	if len(modules) != 2 {
		t.Fatalf("modules = %v", modules)
	}
	for _, m := range modules {
		m := m.(map[string]any)
		if got, want := fmt.Sprint(m["progress"]), map[string]string{"Onboarding": "map[cancelled:1 started:2]", "Empty": "<nil>"}[m["name"].(string)]; got != want {
			t.Errorf("module %v progress = %s", m["name"], got)
		}
	}
	if ms := wf["members"].([]any); len(ms) != 1 || ms[0].(map[string]any)["email"] != "ada@example.com" {
		t.Errorf("members = %v", ms)
	}
	if wf["cycles_enabled"] != true || wf["modules_enabled"] != true {
		t.Errorf("features = %v", wf)
	}

	// With the features off the lists are empty and say why, instead of the call failing.
	f.ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"cycles": false, "modules": false}}, nil)
	wf = mustOK(t, tool(t, f.read, "get_project", map[string]any{"project": "ALUR"}))["workflow"].(map[string]any)
	if wf["cycles_enabled"] != false || wf["modules_enabled"] != false || len(wf["cycles"].([]any)) != 0 || len(wf["modules"].([]any)) != 0 {
		t.Errorf("features off = %v", wf)
	}

	l := items(tool(t, f.read, "list_projects", nil))
	if len(l) != 1 || l[0]["work_item_counts"].(map[string]any)["total"] != float64(5) {
		t.Errorf("list_projects = %v", l)
	}
	if _, has := l[0]["workflow"]; has {
		t.Error("list_projects carries the workflow of every project")
	}
}

// ---- 7. input validation ----

func TestMCPValidatesInputTypesAndEnums(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.create(t, "ALUR", "x", nil)
	type bad struct {
		name  string
		tool  string
		args  map[string]any
		field string
	}
	for _, c := range []bad{
		{"priorities as a string", "list_work_items", map[string]any{"priorities": "high"}, "priorities"},
		{"priority out of the enum", "list_work_items", map[string]any{"priorities": []string{"high", "asap"}}, "priorities[1]"},
		{"state group out of the enum", "list_work_items", map[string]any{"state_groups": []string{"wip"}}, "state_groups[0]"},
		{"state groups with a number", "list_work_items", map[string]any{"state_groups": []any{1}}, "state_groups[0]"},
		{"limit as a string", "list_work_items", map[string]any{"limit": "ten"}, "limit"},
		{"limit as a fraction", "list_work_items", map[string]any{"limit": 2.5}, "limit"},
		{"limit zero", "list_work_items", map[string]any{"limit": 0}, "limit"},
		{"limit past 200", "list_work_items", map[string]any{"limit": 500}, "limit"},
		{"negative offset", "list_work_items", map[string]any{"offset": -1}, "offset"},
		{"project as a number", "list_work_items", map[string]any{"project": 5}, "project"},
		{"query as a list", "list_work_items", map[string]any{"query": []string{"a"}}, "query"},
		{"intake as a string", "list_work_items", map[string]any{"intake": "yes"}, "intake"},
		{"items too long", "list_work_items", map[string]any{"items": make([]string, 201)}, "items"},
		{"an unknown argument", "list_work_items", map[string]any{"colour": "red"}, "colour"},
		{"priority out of the enum on create", "create_work_item", map[string]any{"project": "ALUR", "title": "t", "priority": "asap"}, "priority"},
		{"title as a number", "create_work_item", map[string]any{"project": "ALUR", "title": 7}, "title"},
		{"priority as a list on update", "update_work_item", map[string]any{"work_item": "ALUR-1", "priority": []string{"low"}}, "priority"},
		{"work_item as a number", "get_work_item", map[string]any{"work_item": 12}, "work_item"},
		{"work_item missing", "get_work_item", map[string]any{}, "work_item"},
		{"work_item empty", "get_work_item", map[string]any{"work_item": ""}, "work_item"},
		{"confirm as a string", "archive_project", map[string]any{"project": "ALUR", "confirm": "true"}, "confirm"},
		{"relation type out of the enum", "add_relation", map[string]any{"work_item": "ALUR-1", "other": "ALUR-1", "type": "likes"}, "type"},
		{"state group out of the enum on create_state", "create_state", map[string]any{"project": "ALUR", "name": "s", "group": "wip"}, "group"},
		{"count as a string", "create_cycles", map[string]any{"project": "ALUR", "name_prefix": "S", "first_start_date": "2026-01-05", "length_days": 7, "count": "3"}, "count"},
		{"a deferred argument", "update_project", map[string]any{"project": "ALUR", "lead": "ada@example.com"}, "lead"},
	} {
		r := tool(t, f.write, c.tool, c.args)
		if toolErrCode(r) != "validation_failed" {
			t.Errorf("%s: code %q, %v", c.name, toolErrCode(r), r)
			continue
		}
		if fieldsOf(r)[c.field] == nil {
			t.Errorf("%s: the field %s is not named: %v", c.name, c.field, fieldsOf(r))
		}
	}
	// What the handlers have always read as "not given" still is.
	for name, a := range map[string]map[string]any{
		"nulls":       {"priorities": nil, "state_groups": nil, "project": nil, "limit": nil, "items": nil},
		"empty enums": {"query": ""},
		"limit 200":   {"limit": 200},
		"integral":    {"limit": 5.0},
	} {
		if r := tool(t, f.read, "list_work_items", a); r["isError"] == true {
			t.Errorf("%s refused: %v", name, r)
		}
	}
	if r := tool(t, f.write, "create_work_item", map[string]any{"project": "ALUR", "title": "t", "priority": ""}); r["isError"] == true {
		t.Errorf("an empty priority is refused: %v", r)
	}
	// In a batch each item is held to the same rules and fails alone.
	r := tool(t, f.write, "create_work_items", map[string]any{"project": "ALUR", "items": []any{
		map[string]any{"title": "fine"}, map[string]any{"title": "bad", "priority": "asap"}, map[string]any{"title": 5}, map[string]any{"title": "also fine", "priority": "low"},
	}})
	res := results(r)
	if len(res) != 4 || res[0]["ok"] != true || res[1]["ok"] != false || res[2]["ok"] != false || res[3]["ok"] != true {
		t.Errorf("batch = %v", res)
	}
	r = tool(t, f.write, "update_work_items", map[string]any{"project": "ALUR", "updates": []any{
		map[string]any{"work_item": "ALUR-1", "priority": "asap"}, map[string]any{"work_item": "ALUR-1", "priority": "urgent"},
	}})
	if res := results(r); len(res) != 2 || res[0]["ok"] != false || res[1]["ok"] != true {
		t.Errorf("update batch = %v", res)
	}
}

// ---- 8. tokens, annotations, versions, output schemas ----

func TestMCPReadTokensCannotMutateAnything(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.create(t, "ALUR", "x", nil)
	tools := toolList(t, f.read)
	writes := 0
	for _, name := range sortedKeys(tools) {
		ann := tools[name]["annotations"].(map[string]any)
		if ann["readOnlyHint"] == true {
			continue
		}
		writes++
		// Whatever the arguments are, valid, empty or wrong, the answer is the same and nothing has happened.
		for _, args := range []map[string]any{{}, {"project": "ALUR", "work_item": "ALUR-1", "title": "t", "name": "n", "body": "b", "confirm": true}} {
			if code := toolErrCode(tool(t, f.read, name, args)); code != "insufficient_scope" {
				t.Errorf("%s with a read token = %q", name, code)
			}
		}
	}
	if writes < 20 {
		t.Fatalf("only %d write tools found", writes)
	}
	if got := mustOK(t, tool(t, f.read, "get_work_item", map[string]any{"work_item": "ALUR-1"})); got["title"] != "x" {
		t.Errorf("the item changed: %v", got)
	}
	if got := mustOK(t, tool(t, f.read, "get_workspace", nil)); got["name"] != "Acme" {
		t.Errorf("the workspace changed: %v", got)
	}
}

func TestMCPToolAnnotationsTellTheTruth(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	tools := toolList(t, f.write)
	destructive := map[string]bool{"archive_project": true, "update_project": true, "delete_label": true, "delete_module": true, "delete_state": true, "remove_relation": true, "remove_criterion": true, "unlink_page": true}
	openWorld := map[string]bool{"invite_member": true}
	for _, name := range sortedKeys(tools) {
		m := tools[name]
		a := m["annotations"].(map[string]any)
		if a["title"] != m["title"] {
			t.Errorf("%s: annotation title %v", name, a["title"])
		}
		if a["destructiveHint"] == nil || a["openWorldHint"] == nil {
			t.Errorf("%s leaves a hint to its default (the spec's default for destructive is true): %v", name, a)
		}
		readOnly := a["readOnlyHint"] == true
		if readOnly != isReadTool(t, name) {
			t.Errorf("%s: readOnlyHint %v", name, a["readOnlyHint"])
		}
		if got := a["destructiveHint"] == true; got != destructive[name] {
			t.Errorf("%s: destructiveHint %v", name, a["destructiveHint"])
		}
		if got := a["openWorldHint"] == true; got != openWorld[name] {
			t.Errorf("%s: openWorldHint %v", name, a["openWorldHint"])
		}
		if readOnly && a["destructiveHint"] == true {
			t.Errorf("%s is read-only and destructive", name)
		}
	}
	for name := range destructive {
		if tools[name] == nil {
			t.Errorf("%s is expected to be destructive but is not listed", name)
		}
	}
}

func isReadTool(t *testing.T, name string) bool {
	t.Helper()
	cat, err := mcp.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	return cat[name].Access == "read"
}

func TestMCPReportsItsVersions(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	_, res := rpc(f.read, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "1"}})
	info := res["result"].(map[string]any)["serverInfo"].(map[string]any)
	build := mcp.Build()
	if info["name"] != "alur" || info["version"] != build.Version || build.Version == "" {
		t.Errorf("serverInfo = %v, build %v", info, build)
	}
	who := mustOK(t, tool(t, f.read, "whoami", nil))["server"].(map[string]any)
	if who["version"] != build.Version || who["contract_version"] != mcp.ContractVersion() || who["name"] != "alur" {
		t.Errorf("whoami.server = %v", who)
	}
	if !strings.HasPrefix(mcp.ContractVersion(), "1.") || len(strings.Split(mcp.ContractVersion(), ".")) != 3 {
		t.Errorf("contract version %q", mcp.ContractVersion())
	}
	for name, m := range toolList(t, f.read) {
		if meta, _ := m["_meta"].(map[string]any); meta["alur.work/contract_version"] != mcp.ContractVersion() {
			t.Errorf("%s _meta = %v", name, m["_meta"])
		}
	}
}

// The customer tools advertise a work item "identifier such as ALUR-12, or the id" and now honour both, through
// the same resolver as every other tool; an id of an item the caller cannot see is as good as none.
func TestMCPCustomerToolsAcceptAWorkItemId(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"})
	f.ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	_, cust := f.ada.do("POST", "/api/v2/workspaces/acme/customers", map[string]any{"name": "Globex"}, nil)
	item := f.create(t, "ALUR", "asked for", nil)
	sec := f.create(t, "SEC", "hidden", nil)
	r := tool(t, f.write, "add_customer_request", map[string]any{"customer_id": cust["id"], "work_item": item["id"], "body": "by id"})
	if r["isError"] == true || structured(r)["work_item"] != "ALUR-1" {
		t.Fatalf("add by id = %v", r)
	}
	if got := items(tool(t, f.read, "list_customer_requests", map[string]any{"work_item": item["id"]})); len(got) != 1 {
		t.Errorf("list by id = %v", got)
	}
	gus := f.login("gus@example.com")
	f.sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, gus.id())
	_, gw := f.tokens(gus, "acme")
	hidden := tool(t, gw, "add_customer_request", map[string]any{"customer_id": cust["id"], "work_item": sec["id"], "body": "peek"})
	absent := tool(t, gw, "add_customer_request", map[string]any{"customer_id": cust["id"], "work_item": "6f1c2d3e-0000-4000-8000-000000000000", "body": "peek"})
	shape := func(r map[string]any) string {
		e, _ := structured(r)["error"].(map[string]any)
		return fmt.Sprint(e["code"], "|", e["message"], "|", sortedKeys(fieldsOf(r)))
	}
	if toolErrCode(hidden) == "" || shape(hidden) != shape(absent) {
		t.Errorf("a hidden item is told apart from a missing one: %v / %v", structured(hidden), structured(absent))
	}
}
