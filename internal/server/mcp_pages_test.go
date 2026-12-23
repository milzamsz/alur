package server_test

import "testing"

// Page links over MCP: link_page, unlink_page, list_work_item_pages, list_page_backlinks and
// save_page with work_item.

func TestMCPPageLinkTools(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	item := f.create(t, "ALUR", "Needs a spec", nil)
	id := item["id"].(string)
	wiki := mustOK(t, tool(t, f.write, "save_page", map[string]any{"title": "Handbook", "content": "x"}))["id"].(string)
	web := mustOK(t, tool(t, f.write, "save_page", map[string]any{"project": "WEB", "title": "Site"}))["id"].(string)

	l := mustOK(t, tool(t, f.write, "link_page", map[string]any{"work_item": "ALUR-1", "page_id": wiki}))
	if l["page_id"] != wiki || l["title"] != "Handbook" || l["project"] != nil || l["archived"] != false {
		t.Fatalf("link_page = %v", l)
	}
	// Idempotent, and the work item may be given by id.
	again := mustOK(t, tool(t, f.write, "link_page", map[string]any{"work_item": id, "page_id": wiki}))
	if again["linked_at"] != l["linked_at"] {
		t.Fatalf("second link = %v", again)
	}
	if got := items(tool(t, f.read, "list_work_item_pages", map[string]any{"work_item": "ALUR-1"})); len(got) != 1 || got[0]["page_id"] != wiki {
		t.Fatalf("list_work_item_pages = %v", got)
	}
	if bl := items(tool(t, f.read, "list_page_backlinks", map[string]any{"page_id": wiki})); len(bl) != 1 || bl[0]["identifier"] != "ALUR-1" || bl[0]["project"] != "ALUR" {
		t.Fatalf("list_page_backlinks = %v", bl)
	}
	if pc := f.get(t, "ALUR-1")["page_count"]; pc != float64(1) {
		t.Fatalf("page_count = %v", pc)
	}

	// A page of another project is refused naming page_id; a made-up page is not found.
	r := tool(t, f.write, "link_page", map[string]any{"work_item": "ALUR-1", "page_id": web})
	if toolErrCode(r) != "validation_failed" || fieldsOf(r)["page_id"] == nil {
		t.Fatalf("other project = %v", r)
	}
	if c := toolErrCode(tool(t, f.write, "link_page", map[string]any{"work_item": "ALUR-1", "page_id": "00000000-0000-0000-0000-000000000000"})); c != "not_found" {
		t.Fatalf("unknown page = %q", c)
	}
	if c := toolErrCode(tool(t, f.write, "link_page", map[string]any{"work_item": "ALUR-1", "page_id": "nope"})); c != "validation_failed" {
		t.Fatalf("bad page id = %q", c)
	}

	// A read token reads and cannot change links.
	for _, name := range []string{"link_page", "unlink_page"} {
		if c := toolErrCode(tool(t, f.read, name, map[string]any{"work_item": "ALUR-1", "page_id": wiki})); c != "insufficient_scope" {
			t.Fatalf("read token %s = %q", name, c)
		}
	}
	if got := items(tool(t, f.read, "list_work_item_pages", map[string]any{"work_item": "ALUR-1"})); len(got) != 1 {
		t.Fatalf("the refused calls changed the links: %v", got)
	}

	// Unlink removes the link only.
	u := mustOK(t, tool(t, f.write, "unlink_page", map[string]any{"work_item": "ALUR-1", "page_id": wiki}))
	if u["unlinked"] != true || u["work_item"] != "ALUR-1" {
		t.Fatalf("unlink_page = %v", u)
	}
	if c := toolErrCode(tool(t, f.write, "unlink_page", map[string]any{"work_item": "ALUR-1", "page_id": wiki})); c != "not_found" {
		t.Fatalf("unlink again = %q", c)
	}
	if got := items(tool(t, f.read, "list_work_item_pages", map[string]any{"work_item": "ALUR-1"})); len(got) != 0 {
		t.Fatalf("links after unlink = %v", got)
	}
	if p := mustOK(t, tool(t, f.read, "get_page", map[string]any{"page_id": wiki})); p["title"] != "Handbook" {
		t.Fatalf("the page after unlink = %v", p)
	}
}

func TestMCPSavePageWithWorkItemLinksInTheSameCall(t *testing.T) {
	f := newFixture(t, [2]string{"ALUR", "Alur"}, [2]string{"WEB", "Web"})
	f.create(t, "ALUR", "One", nil)

	// A new wiki page, a new page of the item's project, and an existing page: each is saved and linked.
	w := mustOK(t, tool(t, f.write, "save_page", map[string]any{"title": "Notes", "content": "a", "work_item": "ALUR-1"}))
	if w["work_item"] != "ALUR-1" || w["title"] != "Notes" {
		t.Fatalf("new wiki page = %v", w)
	}
	p := mustOK(t, tool(t, f.write, "save_page", map[string]any{"project": "ALUR", "title": "Spec", "work_item": "ALUR-1"}))
	existing := mustOK(t, tool(t, f.write, "save_page", map[string]any{"title": "Old"}))["id"].(string)
	up := mustOK(t, tool(t, f.write, "save_page", map[string]any{"page_id": existing, "content": "new text", "work_item": "ALUR-1"}))
	if up["content"] != "new text" || up["work_item"] != "ALUR-1" {
		t.Fatalf("updated page = %v", up)
	}
	if got := items(tool(t, f.read, "list_work_item_pages", map[string]any{"work_item": "ALUR-1"})); len(got) != 3 {
		t.Fatalf("%d linked pages, want 3: %v", len(got), got)
	}
	_ = p

	// Nothing is written when the link would be refused: a page of another project, an unknown item.
	r := tool(t, f.write, "save_page", map[string]any{"project": "WEB", "title": "Elsewhere", "work_item": "ALUR-1"})
	if toolErrCode(r) != "validation_failed" || fieldsOf(r)["project"] == nil {
		t.Fatalf("new page of another project = %v", r)
	}
	web := mustOK(t, tool(t, f.write, "save_page", map[string]any{"project": "WEB", "title": "Site", "content": "keep"}))["id"].(string)
	r = tool(t, f.write, "save_page", map[string]any{"page_id": web, "content": "changed", "work_item": "ALUR-1"})
	if toolErrCode(r) != "validation_failed" || fieldsOf(r)["page_id"] == nil {
		t.Fatalf("existing page of another project = %v", r)
	}
	if got := mustOK(t, tool(t, f.read, "get_page", map[string]any{"page_id": web})); got["content"] != "keep" {
		t.Fatalf("a refused save changed the page: %v", got)
	}
	if c := toolErrCode(tool(t, f.write, "save_page", map[string]any{"title": "Ghost", "work_item": "ALUR-99"})); c != "not_found" {
		t.Fatalf("unknown work item = %q", c)
	}
	var n int
	f.e.pool.QueryRow(t.Context(), `SELECT count(*) FROM pages WHERE title IN ('Ghost', 'Elsewhere')`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d pages were created by refused calls", n)
	}
	// A read token cannot save.
	if c := toolErrCode(tool(t, f.read, "save_page", map[string]any{"title": "x", "work_item": "ALUR-1"})); c != "insufficient_scope" {
		t.Fatalf("read token save_page = %q", c)
	}
}
