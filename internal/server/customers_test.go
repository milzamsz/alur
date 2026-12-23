package server_test

import "testing"

// Customers and what they asked for: over REST and through the MCP tools, with who sees what.
func TestCustomerRequests(t *testing.T) {
	e, login, sql := setup(t)
	ada, mia, gus := login("ada@example.com"), login("mia@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, mia.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	for _, p := range [][2]string{{"ALUR", "public"}, {"SEC", "private"}, {"WEB", "public"}} {
		ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": p[0], "name": p[0], "visibility": p[1]}, nil)
		ada.do("POST", "/api/v2/workspaces/acme/projects/"+p[0]+"/work-items", map[string]any{"title": "item " + p[0]}, nil)
	}
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/ALUR", map[string]any{"features": map[string]bool{"modules": true}}, nil)
	_, mod := ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/modules", map[string]any{"name": "Phase one"}, nil)
	base := "/api/v2/workspaces/acme/"

	// Customers: a name is unique ignoring case; a guest does not see them.
	code, c1 := mia.do("POST", base+"customers", map[string]any{"name": "Globex", "domain": "globex.example"}, nil)
	if code != 201 || c1["name"] != "Globex" {
		t.Fatalf("create customer = %d %v", code, c1)
	}
	_, c2 := ada.do("POST", base+"customers", map[string]any{"name": "Initech"}, nil)
	if code, _ := ada.do("POST", base+"customers", map[string]any{"name": "GLOBEX"}, nil); code != 409 {
		t.Fatalf("same name = %d", code)
	}
	if code, _ := ada.do("POST", base+"customers", map[string]any{"name": " "}, nil); code != 422 {
		t.Fatalf("blank name = %d", code)
	}
	if code, l := ada.do("GET", base+"customers", nil, nil); code != 200 || len(l["items"].([]any)) != 2 || l["items"].([]any)[0].(map[string]any)["name"] != "Globex" {
		t.Fatalf("list customers = %d %v", code, l)
	}
	if code, _ := gus.do("GET", base+"customers", nil, nil); code != 403 {
		t.Fatalf("a guest sees customers = %d", code)
	}
	if code, _ := gus.do("POST", base+"customers", map[string]any{"name": "Nope"}, nil); code != 403 {
		t.Fatalf("a guest adds a customer = %d", code)
	}

	// Requests over REST: on a work item and on a module, exactly one of them.
	code, r1 := ada.do("POST", base+"customer-requests", map[string]any{"customer_id": c1["id"], "work_item": "ALUR-1", "body": "We need this by March", "important": true}, nil)
	if code != 201 || r1["work_item"] != "ALUR-1" || r1["source"] != "manual" || r1["important"] != true || r1["customer"].(map[string]any)["name"] != "Globex" {
		t.Fatalf("request on an item = %d %v", code, r1)
	}
	code, r2 := ada.do("POST", base+"customer-requests", map[string]any{"customer_id": c2["id"], "module_id": mod["id"], "body": "Phase one please"}, nil)
	if code != 201 || r2["module"].(map[string]any)["name"] != "Phase one" || r2["work_item"] != nil {
		t.Fatalf("request on a module = %d %v", code, r2)
	}
	ada.do("POST", base+"customer-requests", map[string]any{"customer_id": c1["id"], "work_item": "SEC-1", "body": "secret ask"}, nil)
	for name, body := range map[string]map[string]any{
		"neither":          {"customer_id": c1["id"]},
		"both":             {"customer_id": c1["id"], "work_item": "ALUR-1", "module_id": mod["id"]},
		"unknown customer": {"customer_id": "00000000-0000-0000-0000-000000000000", "work_item": "ALUR-1"},
		"unknown item":     {"customer_id": c1["id"], "work_item": "ALUR-99"},
		"unknown module":   {"customer_id": c1["id"], "module_id": "00000000-0000-0000-0000-000000000000"},
		"no customer":      {"work_item": "ALUR-1"},
		"not a key":        {"customer_id": c1["id"], "work_item": "nonsense"},
	} {
		if code, _ := ada.do("POST", base+"customer-requests", body, nil); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}

	// Lists, newest first, with filters; a member without access to the private project does not see its requests.
	if _, l := ada.do("GET", base+"customer-requests", nil, nil); len(l["items"].([]any)) != 3 || l["items"].([]any)[0].(map[string]any)["body"] != "secret ask" {
		t.Fatalf("all = %v", l)
	}
	if _, l := mia.do("GET", base+"customer-requests", nil, nil); len(l["items"].([]any)) != 2 {
		t.Fatalf("a member without access to SEC sees %d, want 2: %v", len(l["items"].([]any)), l)
	}
	if _, l := ada.do("GET", base+"customer-requests?important=true", nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("important = %v", l)
	}
	if _, l := ada.do("GET", base+"customer-requests?customer_id="+c2["id"].(string), nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("one customer = %v", l)
	}
	if _, l := ada.do("GET", base+"customer-requests?work_item=ALUR-1", nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("one item = %v", l)
	}
	if _, l := ada.do("GET", base+"customer-requests?module_id="+mod["id"].(string), nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("one module = %v", l)
	}
	if code, _ := ada.do("GET", base+"customer-requests?customer_id=nope", nil, nil); code != 422 {
		t.Fatalf("bad id = %d", code)
	}
	if code, _ := gus.do("GET", base+"customer-requests", nil, nil); code != 403 {
		t.Fatalf("a guest lists requests = %d", code)
	}
	// Nobody may record a request on something they cannot see: Mia has no access to SEC.
	if code, _ := mia.do("POST", base+"customer-requests", map[string]any{"customer_id": c1["id"], "work_item": "SEC-1"}, nil); code != 422 {
		t.Fatalf("a request on a hidden item = %d", code)
	}

	// A request follows its work item to another project, under the new identifier.
	tok := func(p *person, scope string) *person {
		_, r := p.do("POST", "/api/v2/tokens", map[string]any{"name": scope, "workspace": "acme", "scope": scope}, nil)
		return bearer(e, r["token"].(string))
	}
	write, read := tok(ada, "write"), tok(ada, "read")
	if r := tool(t, write, "move_work_item", map[string]any{"work_item": "ALUR-1", "project": "WEB"}); r["isError"] == true {
		t.Fatalf("move = %v", r)
	}
	if _, l := ada.do("GET", base+"customer-requests?work_item=ALUR-1", nil, nil); len(l["items"].([]any)) != 1 || l["items"].([]any)[0].(map[string]any)["work_item"] != "WEB-2" {
		t.Fatalf("the request after the move = %v", l)
	}

	// The same through MCP: source api, and the read scope only lists.
	r := tool(t, write, "add_customer_request", map[string]any{"customer_id": c2["id"], "work_item": "WEB-1", "body": "via agent", "important": true})
	if r["isError"] == true || structured(r)["source"] != "api" || structured(r)["important"] != true {
		t.Fatalf("add_customer_request = %v", r)
	}
	if code := toolErrCode(tool(t, read, "add_customer_request", map[string]any{"customer_id": c2["id"], "work_item": "WEB-1"})); code != "insufficient_scope" {
		t.Fatalf("read token adds = %q", code)
	}
	if code := toolErrCode(tool(t, write, "add_customer_request", map[string]any{"customer_id": c2["id"]})); code != "validation_failed" {
		t.Fatalf("neither = %q", code)
	}
	if code := toolErrCode(tool(t, write, "add_customer_request", map[string]any{"customer_id": "x", "work_item": "WEB-1"})); code != "validation_failed" {
		t.Fatalf("bad customer id = %q", code)
	}
	l := structured(tool(t, read, "list_customer_requests", map[string]any{"important": true}))["items"].([]any)
	if len(l) != 2 {
		t.Fatalf("important through MCP = %d, want 2", len(l))
	}
	if l := structured(tool(t, read, "list_customer_requests", map[string]any{"work_item": "WEB-1"}))["items"].([]any); len(l) != 1 || l[0].(map[string]any)["body"] != "via agent" {
		t.Fatalf("one item through MCP = %v", l)
	}
}
