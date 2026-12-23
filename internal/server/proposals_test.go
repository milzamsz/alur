package server_test

import (
	"strings"
	"testing"
)

// Plan proposals: an agent proposes over MCP, a person previews, selects and applies in the app, all
// selected operations in one transaction.

type propEnv struct {
	*fixture
	bob, gus *person
	ws       string
}

func propSetup(t *testing.T) *propEnv {
	t.Helper()
	f := newFixture(t, [2]string{"OG", "Offers"}, [2]string{"WEB", "Web"})
	bob, gus := f.login("bob@example.com"), f.login("gus@example.com")
	f.sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	f.sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	x := &propEnv{fixture: f, bob: bob, gus: gus, ws: "/api/v2/workspaces/acme"}
	f.create(t, "OG", "Beta program", nil)
	f.create(t, "OG", "Launch offer", nil)
	f.create(t, "WEB", "Site", nil)
	if code, r := f.ada.do("POST", x.ws+"/projects/OG/labels", map[string]any{"name": "growth"}, nil); code != 201 {
		t.Fatalf("label: %d %v", code, r)
	}
	return x
}

func (x *propEnv) count(q string, args ...any) int { return rows(x.t(), x.e, q, args...) }
func (x *propEnv) t() *testing.T                   { return x.e.t }

// state is what a proposal must leave alone: how many of the things it could create exist.
func (x *propEnv) state() [5]int {
	return [5]int{
		x.count(`SELECT count(*) FROM work_items`), x.count(`SELECT count(*) FROM pages`), x.count(`SELECT count(*) FROM labels`),
		x.count(`SELECT count(*) FROM work_item_relations`), x.count(`SELECT count(*) FROM work_item_criteria`),
	}
}

type op = map[string]any

func (x *propEnv) propose(t *testing.T, extra map[string]any, ops ...op) map[string]any {
	t.Helper()
	list := make([]any, len(ops))
	for i, o := range ops {
		list[i] = o
	}
	a := map[string]any{"project": "OG", "title": "Plan", "operations": list}
	for k, v := range extra {
		a[k] = v
	}
	return tool(t, x.write, "propose_plan", a)
}

func (x *propEnv) proposed(t *testing.T, extra map[string]any, ops ...op) string {
	t.Helper()
	r := mustOK(t, x.propose(t, extra, ops...))
	return r["proposal_id"].(string)
}

func (x *propEnv) apply(p *person, id string, refs ...string) (int, map[string]any) {
	l := make([]any, len(refs))
	for i, r := range refs {
		l[i] = r
	}
	return p.do("POST", x.ws+"/proposals/"+id+"/apply", map[string]any{"refs": l}, nil)
}

func scenarioF() (map[string]any, []op) {
	extra := map[string]any{
		"title": "Beta launch: 25 hours plus one free month", "source_idea": "Beta launch: 25 hours plus one free month",
		"summary": "Terms, three companies, a brief", "assumptions": []any{"Three companies is proposed, not approved", "Quota and pricing remain proposed"},
		"new_labels": []any{map[string]any{"name": "beta"}},
	}
	return extra, []op{
		{"ref": "metadata", "kind": "update_work_item", "target": "OG-2", "priority": "high", "add_labels": []any{"beta", "growth"}},
		{"ref": "offer", "kind": "create_work_item", "title": "Finalize beta terms", "parent": "OG-2", "labels": []any{"beta"}, "acceptance_criteria": []any{"Terms signed off"}},
		{"ref": "companies", "kind": "create_work_item", "title": "Recruit three companies (proposed)", "parent": "OG-2"},
		{"ref": "relate", "kind": "add_relation", "from": op{"ref": "offer"}, "to": "OG-1", "relation": "relates_to"},
		{"ref": "brief", "kind": "create_page", "title": "Beta offer brief", "content": "# Offer\n\nThe terms.", "work_item": "OG-2"},
		{"ref": "crit", "kind": "add_criteria", "work_item": "OG-2", "items": []any{"Offer approved", "Companies chosen"}},
	}
}

func TestProposeWritesNothingButTheProposal(t *testing.T) {
	x := propSetup(t)
	before := x.state()
	extra, ops := scenarioF()
	r := mustOK(t, x.propose(t, extra, ops...))
	if r["status"] != "proposed" || !strings.HasPrefix(r["url"].(string), "http://app.test/app/acme/proposals/") {
		t.Fatalf("propose = %v", r)
	}
	prev := r["preview"].([]any)
	if len(prev) != 6 {
		t.Fatalf("preview has %d operations", len(prev))
	}
	upd := prev[0].(map[string]any)
	ch := upd["changes"].([]any)
	if upd["kind"] != "update_work_item" || len(ch) != 2 || ch[0].(map[string]any)["field"] != "priority" || ch[0].(map[string]any)["before"] != "none" || ch[0].(map[string]any)["after"] != "high" {
		t.Fatalf("update preview = %v", upd)
	}
	if dep := prev[3].(map[string]any)["depends_on"].([]any); len(dep) != 1 || dep[0] != "offer" {
		t.Fatalf("relation depends on %v", dep)
	}
	if after := x.state(); after != before {
		t.Fatalf("propose wrote: %v -> %v", before, after)
	}
	if n := x.count(`SELECT count(*) FROM plan_proposals`); n != 1 {
		t.Fatalf("%d proposals", n)
	}
}

func TestProposeValidation(t *testing.T) {
	x := propSetup(t)
	before := x.state()
	long := strings.Repeat("x", 280_000)
	var many []op
	for i := 0; i < 101; i++ {
		many = append(many, op{"ref": "r" + strings.Repeat("a", i%5) + string(rune('a'+i%26)) + string(rune('a'+i/26)), "kind": "create_work_item", "title": "T"})
	}
	cases := map[string]struct {
		extra map[string]any
		ops   []op
		field string // a substring of the field names or messages that must be named
	}{
		"destructive kind":       {nil, []op{{"ref": "d", "kind": "delete_work_item", "target": "OG-1"}}, `delete_work_item`},
		"archive":                {nil, []op{{"ref": "d", "kind": "archive_project"}}, "archive_project"},
		"visibility":             {nil, []op{{"ref": "d", "kind": "update_project", "visibility": "private"}}, "update_project"},
		"unknown key":            {nil, []op{{"ref": "u", "kind": "update_work_item", "target": "OG-1", "title": "x", "archived": true}}, "does not take archived"},
		"unknown label":          {nil, []op{{"ref": "c", "kind": "create_work_item", "title": "T", "labels": []any{"nope"}}}, `nope`},
		"ref before its create":  {nil, []op{{"ref": "r", "kind": "add_relation", "from": op{"ref": "later"}, "to": "OG-1", "relation": "blocks"}, {"ref": "later", "kind": "create_work_item", "title": "T"}}, "earlier create_work_item"},
		"unknown ref":            {nil, []op{{"ref": "c", "kind": "create_work_item", "title": "T", "parent": op{"ref": "ghost"}}}, "ghost"},
		"duplicate ref":          {nil, []op{{"ref": "a", "kind": "create_work_item", "title": "T"}, {"ref": "a", "kind": "create_work_item", "title": "U"}}, "unique"},
		"other project target":   {nil, []op{{"ref": "u", "kind": "update_work_item", "target": "WEB-1", "title": "x"}}, "not in project OG"},
		"missing target":         {nil, []op{{"ref": "u", "kind": "update_work_item", "target": "OG-99", "title": "x"}}, "no such work item"},
		"update changes nothing": {nil, []op{{"ref": "u", "kind": "update_work_item", "target": "OG-1"}}, "changes nothing"},
		"bad priority":           {nil, []op{{"ref": "c", "kind": "create_work_item", "title": "T", "priority": "asap"}}, "urgent, high"},
		"bad relation":           {nil, []op{{"ref": "r", "kind": "add_relation", "from": "OG-1", "to": "OG-2", "relation": "owns"}}, "blocks, blocked_by"},
		"self relation":          {nil, []op{{"ref": "r", "kind": "add_relation", "from": "OG-1", "to": "OG-1", "relation": "blocks"}}, "itself"},
		"unknown page":           {nil, []op{{"ref": "l", "kind": "link_page", "work_item": "OG-1", "page_id": "11111111-1111-1111-1111-111111111111"}}, "no such page"},
		"unknown state":          {nil, []op{{"ref": "u", "kind": "update_work_item", "target": "OG-1", "state": "Nowhere"}}, "no such state"},
		"too long":               {nil, []op{{"ref": "c", "kind": "create_work_item", "title": "T", "description": long}}, "too large"},
		"too many":               {nil, many, "1 to 100"},
		"no operations":          {nil, nil, "1 to 100"},
		"bad new label":          {map[string]any{"new_labels": []any{map[string]any{"name": " "}}}, []op{{"ref": "c", "kind": "create_work_item", "title": "T"}}, "new_labels[0]"},
		"unknown project":        {map[string]any{"project": "NOPE"}, []op{{"ref": "c", "kind": "create_work_item", "title": "T"}}, ""},
	}
	for name, c := range cases {
		r := x.propose(t, c.extra, c.ops...)
		code := toolErrCode(r)
		if code != "validation_failed" && !(name == "unknown project" && code == "not_found") {
			t.Errorf("%s: code %q (%v)", name, code, r)
			continue
		}
		if c.field != "" && !strings.Contains(strings.ToLower(mustJSON(r)), strings.ToLower(c.field)) {
			t.Errorf("%s: error does not mention %q: %v", name, c.field, truncate(mustJSON(r)))
		}
	}
	if x.state() != before || x.count(`SELECT count(*) FROM plan_proposals`) != 0 {
		t.Fatal("a refused proposal wrote something")
	}
	// a read token cannot propose
	if c := toolErrCode(tool(t, x.read, "propose_plan", map[string]any{"project": "OG", "title": "x", "operations": []any{op{"ref": "a", "kind": "create_work_item", "title": "T"}}})); c != "insufficient_scope" {
		t.Fatalf("read token: %q", c)
	}
	// someone who cannot edit the project cannot propose for it: a guest's token
	_, gt := x.gus.do("POST", "/api/v2/tokens", map[string]any{"name": "g", "workspace": "acme", "scope": "write"}, nil)
	if gt != nil && gt["token"] != nil {
		g := bearer(x.e, gt["token"].(string))
		if c := toolErrCode(tool(t, g, "propose_plan", map[string]any{"project": "OG", "title": "x", "operations": []any{op{"ref": "a", "kind": "create_work_item", "title": "T"}}})); c == "" {
			t.Fatal("a guest proposed")
		}
	}
}

func TestApplyAllIsAttributedToThePersonAndIsIdempotent(t *testing.T) {
	x := propSetup(t)
	extra, ops := scenarioF()
	id := x.proposed(t, extra, ops...)

	// the preview, read by the person
	code, d := x.bob.do("GET", x.ws+"/proposals/"+id, nil, nil)
	if code != 200 || d["status"] != "proposed" || len(d["assumptions"].([]any)) != 2 || len(d["operations"].([]any)) != 6 {
		t.Fatalf("get = %d %v", code, d)
	}
	for _, o := range d["operations"].([]any) {
		if o.(map[string]any)["stale"] == true {
			t.Fatalf("fresh proposal is stale: %v", o)
		}
	}
	if n := x.count(`SELECT count(*) FROM work_items`); n != 3 {
		t.Fatalf("opening the preview changed %d items", n)
	}

	// a token cannot apply, not even the one that proposed
	if code, r := x.apply(x.write, id, "metadata"); code != 403 {
		t.Fatalf("token apply = %d %v", code, r)
	}
	code, res := x.apply(x.bob, id, "metadata", "offer", "companies", "relate", "brief", "crit")
	if code != 200 || res["status"] != "applied" {
		t.Fatalf("apply = %d %v", code, res)
	}
	result := res["result"].(map[string]any)
	if got := result["applied"].([]any); len(got) != 6 || len(result["skipped"].([]any)) != 0 || result["labels_created"].([]any)[0] != "beta" {
		t.Fatalf("result = %v", result)
	}
	if res["decided_by"] == "" {
		t.Fatalf("decided_by empty: %v", res)
	}

	// what happened
	_, list := x.ada.do("GET", x.ws+"/projects/OG/work-items", nil, nil)
	byID := map[string]map[string]any{}
	for _, it := range list["items"].([]any) {
		m := it.(map[string]any)
		byID[m["identifier"].(string)] = m
	}
	if len(byID) != 4 {
		t.Fatalf("OG has %d items: %v", len(byID), byID)
	}
	if byID["OG-2"]["priority"] != "high" || len(byID["OG-2"]["label_ids"].([]any)) != 2 {
		t.Fatalf("OG-2 = %v", byID["OG-2"])
	}
	bobID := x.bob.id()
	for _, k := range []string{"OG-3", "OG-4"} {
		if byID[k]["created_by"] != bobID || byID[k]["parent_id"] != byID["OG-2"]["id"] {
			t.Fatalf("%s: created_by %v parent %v; want %s / OG-2", k, byID[k]["created_by"], byID[k]["parent_id"], bobID)
		}
	}
	if byID["OG-3"]["criteria_total"].(float64) != 1 || byID["OG-2"]["criteria_total"].(float64) != 2 || byID["OG-2"]["page_count"].(float64) != 1 {
		t.Fatalf("counts: %v %v", byID["OG-3"], byID["OG-2"])
	}
	_, rel := x.ada.do("GET", x.ws+"/projects/OG/work-items/3/relations", nil, nil)
	if r := rel["items"].([]any); len(r) != 1 || r[0].(map[string]any)["identifier"] != "OG-1" {
		t.Fatalf("relations of OG-3 = %v", rel)
	}
	if n := x.count(`SELECT count(*) FROM audit_log WHERE action = 'proposal.applied'`); n != 1 {
		t.Fatalf("%d audit rows", n)
	}

	// applying again returns the stored result and creates nothing more
	state := x.state()
	code, again := x.apply(x.bob, id, "metadata", "offer")
	if code != 200 || again["status"] != "applied" || mustJSON(again["result"]) != mustJSON(res["result"]) {
		t.Fatalf("second apply = %d %v", code, again)
	}
	code, _ = x.apply(x.ada, id, "crit")
	if code != 200 || x.state() != state {
		t.Fatalf("a retry by someone else changed things: %d", code)
	}

	// the agent can see the outcome
	g := mustOK(t, tool(t, x.read, "get_proposal", map[string]any{"proposal_id": id}))
	if g["status"] != "applied" || g["result"] == nil || len(g["result"].(map[string]any)["applied"].([]any)) != 6 {
		t.Fatalf("get_proposal = %v", g)
	}
}

func TestApplySubsetNeedsItsDependencies(t *testing.T) {
	x := propSetup(t)
	extra, ops := scenarioF()
	id := x.proposed(t, extra, ops...)
	before := x.state()

	code, r := x.apply(x.ada, id, "relate", "crit")
	if code != 422 || !strings.Contains(mustJSON(r), "offer") {
		t.Fatalf("missing dependency = %d %v", code, r)
	}
	if code, _ = x.apply(x.ada, id); code != 422 {
		t.Fatalf("nothing selected = %d", code)
	}
	if code, _ = x.apply(x.ada, id, "ghost"); code != 422 {
		t.Fatalf("unknown ref = %d", code)
	}
	if x.state() != before {
		t.Fatal("a refused apply wrote something")
	}
	if code, r = x.apply(x.ada, id, "offer", "relate"); code != 200 {
		t.Fatalf("subset = %d %v", code, r)
	}
	res := r["result"].(map[string]any)
	if len(res["applied"].([]any)) != 2 || len(res["skipped"].([]any)) != 4 {
		t.Fatalf("result = %v", res)
	}
	// the label of the one applied operation was made; the proposal's other new labels are not needed
	if x.count(`SELECT count(*) FROM work_items`) != 4 || x.count(`SELECT count(*) FROM pages`) != 0 || x.count(`SELECT count(*) FROM labels WHERE name = 'beta'`) != 1 {
		t.Fatalf("state = %v", x.state())
	}
	// OG-2 is untouched: its update was skipped
	_, it := x.ada.do("GET", x.ws+"/projects/OG/work-items?limit=10", nil, nil)
	for _, v := range it["items"].([]any) {
		if m := v.(map[string]any); m["identifier"] == "OG-2" && m["priority"] != "none" {
			t.Fatalf("a skipped update ran: %v", m)
		}
	}
}

func TestApplyOfAStaleTargetIsAConflict(t *testing.T) {
	x := propSetup(t)
	id := x.proposed(t, nil,
		op{"ref": "new", "kind": "create_work_item", "title": "Brand new"},
		op{"ref": "ret", "kind": "update_work_item", "target": "OG-1", "title": "Beta programme"},
	)
	// somebody changes OG-1 meanwhile
	if code, r := x.ada.do("PATCH", x.ws+"/projects/OG/work-items/1", map[string]any{"title": "Beta (edited)"}, nil); code != 200 {
		t.Fatalf("patch = %d %v", code, r)
	}
	_, d := x.bob.do("GET", x.ws+"/proposals/"+id, nil, nil)
	ops := d["operations"].([]any)
	if ops[0].(map[string]any)["stale"] == true || ops[1].(map[string]any)["stale"] != true {
		t.Fatalf("stale flags: %v", ops)
	}
	if ch := ops[1].(map[string]any)["changes"].([]any)[0].(map[string]any); ch["before"] != "Beta (edited)" {
		t.Fatalf("the preview shows the old before: %v", ch)
	}
	before := x.state()
	code, r := x.apply(x.bob, id, "new", "ret")
	if code != 409 || errCode(r) != "stale" || !strings.Contains(mustJSON(r), "ret") {
		t.Fatalf("stale apply = %d %v", code, r)
	}
	if x.state() != before {
		t.Fatal("a stale apply wrote something")
	}
	// leaving the stale operation out is allowed: it is the person's choice
	if code, r = x.apply(x.bob, id, "new"); code != 200 {
		t.Fatalf("apply without the stale one = %d %v", code, r)
	}
}

func TestRejectedProposalsCannotBeApplied(t *testing.T) {
	x := propSetup(t)
	id := x.proposed(t, nil, op{"ref": "new", "kind": "create_work_item", "title": "Never"})
	if code, r := x.write.do("POST", x.ws+"/proposals/"+id+"/reject", nil, nil); code != 403 {
		t.Fatalf("token reject = %d %v", code, r)
	}
	code, r := x.bob.do("POST", x.ws+"/proposals/"+id+"/reject", nil, nil)
	if code != 200 || r["status"] != "rejected" {
		t.Fatalf("reject = %d %v", code, r)
	}
	if code, _ = x.bob.do("POST", x.ws+"/proposals/"+id+"/reject", nil, nil); code != 200 {
		t.Fatalf("second reject = %d", code)
	}
	if code, r = x.apply(x.bob, id, "new"); code != 409 {
		t.Fatalf("apply after reject = %d %v", code, r)
	}
	if x.count(`SELECT count(*) FROM work_items`) != 3 {
		t.Fatal("a rejected proposal created an item")
	}
	g := mustOK(t, tool(t, x.read, "get_proposal", map[string]any{"proposal_id": id}))
	if g["status"] != "rejected" {
		t.Fatalf("get_proposal = %v", g)
	}
	// an applied one cannot be rejected
	id2 := x.proposed(t, nil, op{"ref": "new", "kind": "create_work_item", "title": "Yes"})
	x.apply(x.bob, id2, "new")
	if code, _ = x.bob.do("POST", x.ws+"/proposals/"+id2+"/reject", nil, nil); code != 409 {
		t.Fatalf("reject after apply = %d", code)
	}
}

func TestOnlyPeopleWhoCanEditTheProjectSeeProposals(t *testing.T) {
	x := propSetup(t)
	id := x.proposed(t, nil, op{"ref": "new", "kind": "create_work_item", "title": "Secret plan"})
	other := x.login("carol@example.com")
	other.do("POST", "/api/v2/workspaces", map[string]string{"slug": "other", "name": "Other"}, nil)

	for name, p := range map[string]*person{"guest": x.gus, "other workspace": other} {
		if code, _ := p.do("GET", x.ws+"/proposals/"+id, nil, nil); code != 404 {
			t.Errorf("%s GET = %d, want 404", name, code)
		}
		if code, _ := x.apply(p, id, "new"); code != 404 {
			t.Errorf("%s apply = %d, want 404", name, code)
		}
		if code, _ := p.do("POST", x.ws+"/proposals/"+id+"/reject", nil, nil); code != 404 {
			t.Errorf("%s reject = %d, want 404", name, code)
		}
	}
	code, l := x.gus.do("GET", x.ws+"/proposals", nil, nil)
	if code != 200 || len(l["items"].([]any)) != 0 {
		t.Fatalf("guest list = %d %v", code, l)
	}
	if code, l = x.bob.do("GET", x.ws+"/proposals?status=proposed", nil, nil); code != 200 || len(l["items"].([]any)) != 1 {
		t.Fatalf("member list = %d %v", code, l)
	}
	if code, l = x.bob.do("GET", x.ws+"/proposals?status=applied", nil, nil); code != 200 || len(l["items"].([]any)) != 0 {
		t.Fatalf("filtered list = %d %v", code, l)
	}
	if code, _ = x.bob.do("GET", x.ws+"/proposals?status=bogus", nil, nil); code != 422 {
		t.Fatalf("bad status = %d", code)
	}
	// a token of another project's world: a read token may read the proposal, never decide it
	if code, _ := x.read.do("GET", x.ws+"/proposals/"+id, nil, nil); code != 200 {
		t.Fatalf("read token GET = %d", code)
	}
	if g := tool(t, x.read, "get_proposal", map[string]any{"proposal_id": "11111111-1111-1111-1111-111111111111"}); toolErrCode(g) != "not_found" {
		t.Fatalf("unknown proposal: %v", g)
	}
	if g := tool(t, x.read, "get_proposal", map[string]any{"proposal_id": "nope"}); toolErrCode(g) != "validation_failed" {
		t.Fatalf("bad id: %v", g)
	}
}

// An operation that fails in the middle leaves nothing written: not the items made before it, not the labels, not the
// proposal's status.
func TestApplyIsAllOrNothing(t *testing.T) {
	x := propSetup(t)
	id := x.proposed(t, map[string]any{"new_labels": []any{map[string]any{"name": "wave"}}},
		op{"ref": "a", "kind": "create_work_item", "title": "First", "labels": []any{"wave"}},
		op{"ref": "b", "kind": "create_work_item", "title": "Second", "parent": op{"ref": "a"}},
		op{"ref": "pg", "kind": "create_page", "title": "Notes", "content": "x", "work_item": op{"ref": "a"}},
		op{"ref": "crit", "kind": "add_criteria", "work_item": "OG-1", "items": []any{"one more"}},
	)
	// meanwhile OG-1 fills up with criteria, so the last operation cannot be done
	many := make([]any, 50)
	for i := range many {
		many[i] = "c"
	}
	mustOK(t, tool(t, x.write, "add_criteria", map[string]any{"work_item": "OG-1", "items": many}))
	before := x.state()
	code, r := x.apply(x.bob, id, "a", "b", "pg", "crit")
	if code != 422 || !strings.Contains(mustJSON(r), "crit") {
		t.Fatalf("apply = %d %v", code, r)
	}
	if x.state() != before {
		t.Fatalf("a failed apply left writes: %v -> %v", before, x.state())
	}
	if n := x.count(`SELECT count(*) FROM plan_proposals WHERE status = 'proposed'`); n != 1 {
		t.Fatalf("the proposal changed status")
	}
	if x.count(`SELECT count(*) FROM audit_log WHERE action = 'proposal.applied'`) != 0 {
		t.Fatal("an audit row was written")
	}
	// the same proposal can be applied without the operation that cannot be done
	if code, r = x.apply(x.bob, id, "a", "b", "pg"); code != 200 {
		t.Fatalf("apply without it = %d %v", code, r)
	}
}

func TestApplyFailsWhenARelationTargetWasArchived(t *testing.T) {
	x := propSetup(t)
	id := x.proposed(t, nil,
		op{"ref": "a", "kind": "create_work_item", "title": "First"},
		op{"ref": "rel", "kind": "add_relation", "from": op{"ref": "a"}, "to": "OG-1", "relation": "blocks"},
	)
	if code, r := x.ada.do("POST", x.ws+"/projects/OG/work-items/1/archive", nil, nil); code != 204 {
		t.Fatalf("archive = %d %v", code, r)
	}
	_, d := x.bob.do("GET", x.ws+"/proposals/"+id, nil, nil)
	if d["operations"].([]any)[1].(map[string]any)["stale"] != true {
		t.Fatalf("the relation to an archived item is not flagged: %v", d["operations"])
	}
	before := x.state()
	code, r := x.apply(x.bob, id, "a", "rel")
	if code != 409 || errCode(r) != "stale" {
		t.Fatalf("apply = %d %v", code, r)
	}
	if x.state() != before {
		t.Fatalf("left writes: %v -> %v", before, x.state())
	}
}

func TestApplyKeepsAnExistingRelationAsANote(t *testing.T) {
	x := propSetup(t)
	mustOK(t, tool(t, x.write, "add_relation", map[string]any{"work_item": "OG-1", "other": "OG-2", "type": "relates"}))
	id := x.proposed(t, nil,
		op{"ref": "again", "kind": "add_relation", "from": "OG-1", "to": "OG-2", "relation": "relates_to"},
		op{"ref": "new", "kind": "create_work_item", "title": "After"},
	)
	code, r := x.apply(x.bob, id, "again", "new")
	if code != 200 {
		t.Fatalf("apply = %d %v", code, r)
	}
	applied := r["result"].(map[string]any)["applied"].([]any)
	if applied[0].(map[string]any)["note"] != "already related" || len(applied) != 2 {
		t.Fatalf("result = %v", applied)
	}
}

func TestProposalsAreAudited(t *testing.T) {
	x := propSetup(t)
	id := x.proposed(t, nil, op{"ref": "new", "kind": "create_work_item", "title": "Audited"})
	x.bob.do("POST", x.ws+"/proposals/"+id+"/reject", nil, nil)
	if x.count(`SELECT count(*) FROM audit_log WHERE action = 'proposal.rejected'`) != 1 {
		t.Fatal("rejection not audited")
	}
}

func mustJSON(v any) string {
	b, _ := jsonMarshal(v)
	return string(b)
}

func truncate(s string) string {
	if len(s) > 600 {
		return s[:600] + "..."
	}
	return s
}
