package server_test

import "testing"

// list_activity reads the same audit log as REST, page by page, and only for owners and admins.
func TestMCPListActivity(t *testing.T) {
	e, login, sql := setup(t)
	ada, mia, gus := login("ada@example.com"), login("mia@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, mia.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'admin' FROM workspaces WHERE slug='acme'`, gus.id())
	for _, n := range []string{"Acme 2", "Acme 3", "Acme 4"} {
		ada.do("PATCH", "/api/v2/workspaces/acme", map[string]string{"name": n}, nil)
	}
	tok := func(p *person) *person {
		_, r := p.do("POST", "/api/v2/tokens", map[string]any{"name": "t", "workspace": "acme", "scope": "read"}, nil)
		return bearer(e, r["token"].(string))
	}
	adaTok, miaTok, gusTok := tok(ada), tok(mia), tok(gus)

	_, rest := ada.do("GET", "/api/v2/workspaces/acme/audit-log?limit=200", nil, nil)
	want := len(rest["items"].([]any))
	if want < 3 {
		t.Fatalf("the test needs a few audit rows, REST shows %d", want)
	}

	// Page through with limit 2: no repeats, nothing missed, the last page says null.
	seen, cursor, pages := map[string]bool{}, "", 0
	for {
		args := map[string]any{"limit": 2}
		if cursor != "" {
			args["cursor"] = cursor
		}
		r := structured(tool(t, adaTok, "list_activity", args))
		items := r["items"].([]any)
		if len(items) > 2 {
			t.Fatalf("limit 2 returned %d", len(items))
		}
		for _, it := range items {
			id := it.(map[string]any)["id"].(string)
			if seen[id] {
				t.Fatalf("event %s came twice", id)
			}
			seen[id] = true
		}
		pages++
		next, _ := r["next_cursor"].(string)
		if next == "" {
			if r["next_cursor"] != nil {
				t.Fatalf("the last page must say null, got %v", r["next_cursor"])
			}
			break
		}
		cursor = next
		if pages > 50 {
			t.Fatal("paging never ends")
		}
	}
	if len(seen) != want || pages < 2 {
		t.Fatalf("paged %d events in %d pages, REST has %d", len(seen), pages, want)
	}

	// A broken cursor is a validation error, not the first page.
	if code := toolErrCode(tool(t, adaTok, "list_activity", map[string]any{"cursor": "%%%"})); code != "validation_failed" {
		t.Fatalf("broken cursor = %q", code)
	}
	// An admin may read; a plain member may not.
	if r := tool(t, gusTok, "list_activity", map[string]any{}); r["isError"] == true {
		t.Fatalf("admin = %v", r)
	}
	if code := toolErrCode(tool(t, miaTok, "list_activity", map[string]any{})); code != "forbidden" {
		t.Fatalf("member = %q", code)
	}
}

// get_billing is for owners only, and never starts a checkout.
func TestMCPGetBilling(t *testing.T) {
	e, login, sql := setup(t)
	ada, gus := login("ada@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'admin' FROM workspaces WHERE slug='acme'`, gus.id())
	tok := func(p *person) *person {
		_, r := p.do("POST", "/api/v2/tokens", map[string]any{"name": "t", "workspace": "acme", "scope": "read"}, nil)
		return bearer(e, r["token"].(string))
	}
	r := tool(t, tok(ada), "get_billing", map[string]any{})
	st := structured(r)
	if r["isError"] == true || st["status"] != "trial" || st["enforced"] != false {
		t.Fatalf("owner = %v", r)
	}
	if _, ok := st["checkout_url"]; ok {
		t.Fatalf("billing must not hand out payment links: %v", st)
	}
	if code := toolErrCode(tool(t, tok(gus), "get_billing", map[string]any{})); code != "forbidden" {
		t.Fatalf("an admin is not an owner: %q", code)
	}
}
