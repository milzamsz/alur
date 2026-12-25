package server_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// rpc calls the MCP endpoint and returns the JSON-RPC response.
func rpc(p *person, method string, params any) (int, map[string]any) {
	body := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		body["params"] = params
	}
	return p.do("POST", "/mcp", body, nil)
}

// tool calls one tool and returns the result map.
func tool(t *testing.T, p *person, name string, args map[string]any) map[string]any {
	t.Helper()
	code, res := rpc(p, "tools/call", map[string]any{"name": name, "arguments": args})
	failOnOutputMismatch(t) // every tool result in every MCP test is checked against the tool's output schema
	if code != 200 {
		t.Fatalf("%s: HTTP %d %v", name, code, res)
	}
	r, ok := res["result"].(map[string]any)
	if !ok {
		t.Fatalf("%s: no result: %v", name, res)
	}
	return r
}

func toolErrCode(r map[string]any) string {
	if r["isError"] != true {
		return ""
	}
	sc, _ := r["structuredContent"].(map[string]any)
	return errCode(sc)
}

func mcpSetup(t *testing.T) (read, write *person, ada *person, e *env) {
	t.Helper()
	e, login, _ := setup(t)
	ada = login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	_, rt := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "r", "workspace": "acme", "scope": "read"}, nil)
	_, wt := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "w", "workspace": "acme", "scope": "write"}, nil)
	return bearer(e, rt["token"].(string)), bearer(e, wt["token"].(string)), ada, e
}

// The contract: every implemented tool is advertised with exactly the v1 schema.
func TestImplementedToolsMatchTheV1Catalog(t *testing.T) {
	_, w, _, _ := mcpSetup(t)
	raw, err := os.ReadFile("../mcp/baseline-tools.json")
	if err != nil {
		t.Fatal(err)
	}
	var base struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &base); err != nil {
		t.Fatal(err)
	}
	if len(base.Tools) != 65 {
		t.Fatalf("the baseline has %d tools, want 65", len(base.Tools))
	}
	byName := map[string]int{}
	for i, b := range base.Tools {
		byName[b.Name] = i
	}
	code, res := rpc(w, "tools/list", nil)
	if code != 200 {
		t.Fatal(code)
	}
	listed := res["result"].(map[string]any)["tools"].([]any)
	if len(listed) < 10 {
		t.Fatalf("only %d tools implemented", len(listed))
	}
	for _, it := range listed {
		m := it.(map[string]any)
		b := base.Tools[byName[m["name"].(string)]]
		if !reflect.DeepEqual(m["inputSchema"], any(b.InputSchema)) {
			t.Errorf("%s: input schema differs from the v1 catalog", b.Name)
		}
		if m["description"] != b.Description {
			t.Errorf("%s: description differs from the v1 catalog", b.Name)
		}
	}
	t.Logf("%d of 65 catalog tools implemented", len(listed))
}

func TestMCPNeedsAValidToken(t *testing.T) {
	_, _, _, e := mcpSetup(t)
	if code, _ := rpc(&person{e: e, client: bearer(e, "").client}, "tools/list", nil); code != 401 {
		t.Fatalf("no token = %d", code)
	}
	if code, _ := rpc(bearer(e, "alur_made_up"), "tools/list", nil); code != 401 {
		t.Fatalf("bad token = %d", code)
	}
}

func TestMCPWorkItemFlow(t *testing.T) {
	read, write, _, _ := mcpSetup(t)

	if code, res := rpc(write, "initialize", map[string]any{}); code != 200 || res["result"].(map[string]any)["serverInfo"] == nil {
		t.Fatalf("initialize = %d %v", code, res)
	}
	who := tool(t, read, "whoami", nil)["structuredContent"].(map[string]any)
	if who["workspace"] != "acme" || who["access"] != "read" {
		t.Fatalf("whoami = %v", who)
	}

	// A read token may read and is refused on every write tool.
	if r := tool(t, read, "list_projects", nil); r["isError"] == true {
		t.Fatalf("list_projects = %v", r)
	}
	if code := toolErrCode(tool(t, read, "create_work_item", map[string]any{"project": "ALUR", "title": "x"})); code != "insufficient_scope" {
		t.Fatalf("read token create = %q", code)
	}

	c := tool(t, write, "create_work_item", map[string]any{"project": "alur", "title": "Icon sidebar", "priority": "high", "state": "todo", "due_date": "2026-12-24"})
	item, _ := c["structuredContent"].(map[string]any)
	if c["isError"] == true || item["identifier"] != "ALUR-1" || item["priority"] != "high" || item["due_date"] != "2026-12-24" {
		t.Fatalf("create = %v", c)
	}
	g := tool(t, read, "get_work_item", map[string]any{"work_item": "ALUR-1"})["structuredContent"].(map[string]any)
	if g["title"] != "Icon sidebar" {
		t.Fatalf("get = %v", g)
	}
	u := tool(t, write, "update_work_item", map[string]any{"work_item": "ALUR-1", "state": "Done", "due_date": "none", "title": "Icon sidebar v2"})
	got, _ := u["structuredContent"].(map[string]any)
	if u["isError"] == true || got["completed"] != true || got["due_date"] != nil || got["title"] != "Icon sidebar v2" {
		t.Fatalf("update = %v", u)
	}
	if r := tool(t, write, "add_comment", map[string]any{"work_item": "ALUR-1", "body": "Shipped."}); r["isError"] == true {
		t.Fatalf("comment = %v", r)
	}
	l := tool(t, read, "list_work_items", map[string]any{"priorities": []string{"high"}, "query": "icon"})["structuredContent"].(map[string]any)
	if n := len(l["items"].([]any)); n != 1 {
		t.Fatalf("list = %v", l)
	}
	all := tool(t, read, "list_work_items", map[string]any{})["structuredContent"].(map[string]any)
	if n := len(all["items"].([]any)); n != 1 {
		t.Fatalf("list across projects = %v", all)
	}
}

func TestMCPRefusesWhatItCannotDoYet(t *testing.T) {
	_, write, _, _ := mcpSetup(t)
	// An argument v1 knows but v2 does not implement is refused, never silently dropped.
	r := tool(t, write, "update_project", map[string]any{"project": "ALUR", "lead": "ada@example.com"})
	if toolErrCode(r) != "validation_failed" {
		t.Fatalf("lead = %v", r)
	}
	if fields := r["structuredContent"].(map[string]any)["error"].(map[string]any)["fields"].(map[string]any); fields["lead"] == nil {
		t.Fatalf("fields = %v", fields)
	}
	// An argument the catalog does not know is refused, and a required one must be there.
	if toolErrCode(tool(t, write, "get_project", map[string]any{"project": "ALUR", "colour": "red"})) != "validation_failed" {
		t.Fatal("unknown argument accepted")
	}
	if toolErrCode(tool(t, write, "get_work_item", map[string]any{})) != "validation_failed" {
		t.Fatal("missing work_item accepted")
	}
	// A tool that does not exist yet is a protocol error, not a crash.
	if code, res := rpc(write, "tools/call", map[string]any{"name": "list_agents", "arguments": map[string]any{}}); code != 200 || res["error"] == nil {
		t.Fatalf("unimplemented tool = %d %v", code, res)
	}
	if code := toolErrCode(tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "x", "priority": "asap"})); code != "validation_failed" {
		t.Fatalf("bad priority = %q", code)
	}
	if code := toolErrCode(tool(t, write, "update_work_item", map[string]any{"work_item": "ALUR-99", "title": "x"})); code != "not_found" {
		t.Fatalf("missing item = %q", code)
	}
}

func TestMCPKeepsTenancyAndPermissions(t *testing.T) {
	e, login, sql := setup(t)
	ada, gus := login("ada@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "beta", "name": "Beta"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	_, at := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "a", "workspace": "acme", "scope": "write"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/SEC/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	_, gt := gus.do("POST", "/api/v2/tokens", map[string]any{"name": "g", "workspace": "acme", "scope": "write"}, nil)
	adaTok, gusTok := bearer(e, at["token"].(string)), bearer(e, gt["token"].(string))

	// The workspace argument cannot reach past the token.
	if code := toolErrCode(tool(t, adaTok, "get_workspace", map[string]any{"workspace": "beta"})); code != "not_found" {
		t.Fatalf("another workspace = %q", code)
	}
	// A guest viewer's write token still cannot write: the same policy as the REST API applies.
	if code := toolErrCode(tool(t, gusTok, "create_work_item", map[string]any{"project": "SEC", "title": "x"})); code != "forbidden" {
		t.Fatalf("viewer create = %q", code)
	}
	if r := tool(t, adaTok, "create_work_item", map[string]any{"project": "SEC", "title": "secret"}); r["isError"] == true {
		t.Fatalf("admin create = %v", r)
	}
	if r := tool(t, gusTok, "get_work_item", map[string]any{"work_item": "SEC-1"}); r["isError"] == true {
		t.Fatalf("viewer read = %v", r)
	}
}

func structured(r map[string]any) map[string]any {
	m, _ := r["structuredContent"].(map[string]any)
	return m
}

func TestMCPProjectSetupTools(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	// Cycles and modules are off until the project turns them on.
	if code := toolErrCode(tool(t, write, "create_module", map[string]any{"project": "ALUR", "name": "Onboarding"})); code != "validation_failed" {
		t.Fatalf("module while off = %q", code)
	}
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"cycles": true, "modules": true}}, nil)

	m := tool(t, write, "create_module", map[string]any{"project": "ALUR", "name": "Onboarding"})
	if m["isError"] == true || structured(m)["status"] != "backlog" {
		t.Fatalf("create_module = %v", m)
	}
	if code := toolErrCode(tool(t, write, "create_module", map[string]any{"project": "ALUR", "name": "onboarding"})); code != "validation_failed" && code != "conflict" {
		t.Fatalf("duplicate module = %q", code)
	}
	if r := tool(t, write, "update_module", map[string]any{"project": "ALUR", "module": "ONBOARDING", "status": "in_progress", "name": "Onboarding v2"}); r["isError"] == true || structured(r)["status"] != "in_progress" {
		t.Fatalf("update_module (by name) = %v", r)
	}
	if code := toolErrCode(tool(t, write, "create_module", map[string]any{"project": "ALUR", "name": "x", "lead": "ada@example.com"})); code != "validation_failed" {
		t.Fatalf("module lead is not supported yet, got %q", code)
	}
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "Keep me"})
	if r := approved(t, ada, write, "delete_module", map[string]any{"project": "ALUR", "module": "Onboarding v2"}); r["isError"] == true {
		t.Fatalf("delete_module = %v", r)
	}
	if r := tool(t, write, "get_work_item", map[string]any{"work_item": "ALUR-1"}); r["isError"] == true {
		t.Fatal("delete_module must never delete work items")
	}

	cy := tool(t, write, "create_cycle", map[string]any{"project": "ALUR", "name": "Sprint 1", "start_date": day(1), "end_date": day(14)})
	if cy["isError"] == true || structured(cy)["status"] != "upcoming" {
		t.Fatalf("create_cycle = %v", cy)
	}
	if code := toolErrCode(tool(t, write, "create_cycle", map[string]any{"project": "ALUR", "name": "Bad", "start_date": day(5), "end_date": day(1)})); code != "validation_failed" {
		t.Fatalf("backwards cycle = %q", code)
	}
	if r := tool(t, write, "update_cycle", map[string]any{"project": "ALUR", "cycle": "sprint 1", "end_date": day(21)}); r["isError"] == true {
		t.Fatalf("update_cycle = %v", r)
	}

	l := tool(t, write, "create_label", map[string]any{"project": "ALUR", "name": "Bug", "color": "#ef4444"})
	if l["isError"] == true {
		t.Fatalf("create_label = %v", l)
	}
	if code := toolErrCode(tool(t, write, "create_label", map[string]any{"project": "ALUR", "name": "BUG"})); code != "conflict" && code != "validation_failed" {
		t.Fatalf("duplicate label = %q", code)
	}
	if code := toolErrCode(tool(t, write, "create_label", map[string]any{"project": "ALUR", "name": "x", "group": "single"})); code != "validation_failed" {
		t.Fatalf("label groups are not supported yet, got %q", code)
	}
	if r := approved(t, ada, write, "delete_label", map[string]any{"project": "ALUR", "label": "bug"}); r["isError"] == true {
		t.Fatalf("delete_label = %v", r)
	}
}

func TestMCPConfirmationRules(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	// There is no default for confirm and no way around it.
	for name, a := range map[string]map[string]any{
		"archive_project": {"project": "ALUR"},
		"update_project":  {"project": "ALUR", "visibility": "private"},
	} {
		r := tool(t, write, name, a)
		if toolErrCode(r) != "validation_failed" || structured(r)["error"].(map[string]any)["fields"].(map[string]any)["confirm"] == nil {
			t.Fatalf("%s without confirm = %v", name, r)
		}
		a["confirm"] = false
		if toolErrCode(tool(t, write, name, a)) != "validation_failed" {
			t.Fatalf("%s with confirm false must be refused", name)
		}
	}
	if r := tool(t, write, "update_project", map[string]any{"project": "ALUR", "name": "Alur v2"}); r["isError"] == true || structured(r)["name"] != "Alur v2" {
		t.Fatalf("a rename needs no confirmation: %v", r)
	}
	if r := approved(t, ada, write, "update_project", map[string]any{"project": "ALUR", "visibility": "private", "confirm": true}); r["isError"] == true || structured(r)["visibility"] != "private" {
		t.Fatalf("confirmed visibility change = %v", r)
	}
	if r := approved(t, ada, write, "archive_project", map[string]any{"project": "ALUR", "confirm": true}); r["isError"] == true || structured(r)["archived"] != true {
		t.Fatalf("confirmed archive = %v", r)
	}
	if r := tool(t, write, "restore_project", map[string]any{"project": "ALUR"}); r["isError"] == true || structured(r)["archived"] != false {
		t.Fatalf("restore = %v", r)
	}
	if code := toolErrCode(tool(t, write, "update_project", map[string]any{"project": "ALUR", "lead": "ada@example.com"})); code != "validation_failed" {
		t.Fatalf("project lead is not supported yet, got %q", code)
	}
}

func TestMCPRelations(t *testing.T) {
	_, write, _, _ := mcpSetup(t)
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "A"})
	tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "B"})
	if r := tool(t, write, "add_relation", map[string]any{"work_item": "ALUR-1", "other": "ALUR-2", "type": "blocked_by"}); r["isError"] == true {
		t.Fatalf("add_relation = %v", r)
	}
	if code := toolErrCode(tool(t, write, "add_relation", map[string]any{"work_item": "ALUR-2", "other": "ALUR-1", "type": "relates"})); code != "conflict" {
		t.Fatalf("one relation per pair, got %q", code)
	}
	if code := toolErrCode(tool(t, write, "add_relation", map[string]any{"work_item": "ALUR-1", "other": "ALUR-1", "type": "relates"})); code != "validation_failed" {
		t.Fatalf("self relation = %q", code)
	}
	if code := toolErrCode(tool(t, write, "add_relation", map[string]any{"work_item": "ALUR-1", "other": "ALUR-2", "type": "friends"})); code != "validation_failed" {
		t.Fatalf("bad type = %q", code)
	}
	if r := tool(t, write, "remove_relation", map[string]any{"work_item": "ALUR-2", "other": "ALUR-1", "type": "blocks"}); r["isError"] == true {
		t.Fatalf("remove_relation = %v", r)
	}
}

func TestMCPPages(t *testing.T) {
	_, write, _, _ := mcpSetup(t)
	c := tool(t, write, "save_page", map[string]any{"title": "Handbook", "content": "v1 text"})
	page := structured(c)
	if c["isError"] == true || page["version"] != float64(1) || page["project_id"] != nil {
		t.Fatalf("create in the wiki = %v", c)
	}
	id := page["id"].(string)
	if r := tool(t, write, "save_page", map[string]any{"page_id": id, "content": "v2 text"}); r["isError"] == true || structured(r)["version"] != float64(2) {
		t.Fatalf("update = %v", r)
	}
	if got := structured(tool(t, write, "get_page", map[string]any{"page_id": id})); got["content"] != "v2 text" {
		t.Fatalf("get = %v", got)
	}
	if r := tool(t, write, "save_page", map[string]any{"project": "ALUR", "title": "Project note"}); r["isError"] == true || structured(r)["project_id"] == nil {
		t.Fatalf("create in a project = %v", r)
	}
	if n := len(structured(tool(t, write, "list_pages", map[string]any{}))["items"].([]any)); n != 1 {
		t.Fatalf("wiki pages = %d", n)
	}
	if n := len(structured(tool(t, write, "list_pages", map[string]any{"project": "alur"}))["items"].([]any)); n != 1 {
		t.Fatalf("project pages = %d", n)
	}
	if code := toolErrCode(tool(t, write, "get_page", map[string]any{"page_id": "nope"})); code != "validation_failed" {
		t.Fatalf("bad id = %q", code)
	}
	if code := toolErrCode(tool(t, write, "save_page", map[string]any{"page_id": id, "project": "ALUR"})); code != "validation_failed" {
		t.Fatalf("moving a page between projects = %q", code)
	}
}

func TestMCPInviteMember(t *testing.T) {
	read, write, ada, e := mcpSetup(t)
	if code := toolErrCode(tool(t, read, "invite_member", map[string]any{"email": "bob@example.com", "role": "member"})); code != "insufficient_scope" {
		t.Fatalf("read token = %q", code)
	}
	r := approved(t, ada, write, "invite_member", map[string]any{"email": "bob@example.com", "role": "member"})
	if r["isError"] == true || structured(r)["email"] != "bob@example.com" || inviteToken(e, "bob@example.com") == "" {
		t.Fatalf("invite = %v", r)
	}
	if code := toolErrCode(approved(t, ada, write, "invite_member", map[string]any{"email": "ada@example.com", "role": "member"})); code != "already_member" {
		t.Fatalf("existing member = %q", code)
	}
	if code := toolErrCode(approved(t, ada, write, "invite_member", map[string]any{"email": "x@example.com", "role": "guest"})); code != "validation_failed" {
		t.Fatalf("v1 allows member or admin only; a guest invitation must name a project through REST: %q", code)
	}
}
