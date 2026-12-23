package server_test

// Characterization: what the server actually does with a work-item
// description across REST and MCP. Every expectation is the observed behavior
// on the unmodified baseline; gaps are pinned as-is and recorded in
// docs/work-items-markdown-contract.md.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type mdFixture struct{ name, desc string }

var mdFixtures = []mdFixture{
	{"heading-question", "# heading?"},
	{"unicode", "Pajak — rekonsiliasi"},
	{"unicode-emoji-combining", "Emoji \U0001F600 combining é 日本語"},
	{"headings", "# H1\n\n## H2\n\n###### H6"},
	{"marks", "A **bold** and *italic* and `code` and _under_."},
	{"nested-bullet", "- one\n  - nested\n  - nested2\n- two"},
	{"ordered", "1. first\n2. second\n   1. sub"},
	{"gfm-table", "| a | b |\n| --- | --- |\n| 1 | 2 |"},
	{"checklist", "- [ ] open\n- [x] done"},
	{"link-https", "[site](https://example.com/x)"},
	{"link-mailto", "[mail](mailto:a@example.com)"},
	{"link-relative", "[rel](/app/acme/wiki) and [bare](page-2)"},
	{"link-javascript", "[x](javascript:alert(1))"},
	{"link-data", "[x](data:text/html;base64,PHNjcmlwdD4=)"},
	{"script", "\x3cscript\x3ealert(1)\x3c/script\x3e"},
	{"inline-html", "Text with \x3cb\x3ebold-html\x3c/b\x3e and \x3cimg src=x onerror=alert(1)\x3e end"},
	{"fenced", "\x60\x60\x60js\nconst x = \"\x3cb\x3e**y**\x3c/b\x3e\";\n\x60\x60\x60"},
	{"blockquote", "> quoted **text**\n> second line"},
	{"image-ref", "![pic](/api/v2/file) and ![ext](https://evil.example/x.png)"},
	{"footnote", "Text[^1] here.\n\n[^1]: The note."},
	{"empty", ""},
	{"whitespace-only", "  \n\t \n "},
	{"crlf", "one\r\ntwo\r\n\r\nthree"},
	{"raw-html-block", "\x3cdiv class=\"x\"\x3e\nRaw block\n\x3c/div\x3e"},
	{"details-block", "\x3cdetails\x3e\n\x3csummary\x3eMore\x3c/summary\x3e\n\nhidden\n\n\x3c/details\x3e"},
}

func mdDesc(t *testing.T, where string, m map[string]any, want string) {
	t.Helper()
	got, ok := m["description"].(string)
	if !ok || got != want {
		t.Fatalf("%s: description = %q (present %v), want %q", where, got, ok, want)
	}
}

func mdToolItem(t *testing.T, p *person, name string, args map[string]any) map[string]any {
	t.Helper()
	r := tool(t, p, name, args)
	if r["isError"] == true {
		t.Fatalf("%s: %v", name, r)
	}
	sc, _ := r["structuredContent"].(map[string]any)
	if sc == nil {
		t.Fatalf("%s: no structuredContent in %v", name, r)
	}
	return sc
}

func mdSeq(t *testing.T, m map[string]any) string {
	t.Helper()
	f, ok := m["sequence"].(float64)
	if !ok {
		t.Fatalf("no sequence in %v", m)
	}
	return fmt.Sprintf("%d", int64(f))
}

func mdFind(t *testing.T, items []any, ident string) map[string]any {
	t.Helper()
	for _, it := range items {
		m, _ := it.(map[string]any)
		if m["identifier"] == ident {
			return m
		}
	}
	t.Fatalf("list has no %s", ident)
	return nil
}

func mdRawMCP(t *testing.T, p *person, body map[string]any) (int, string) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", p.e.srv.URL+"/mcp", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+p.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := p.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// Every fixture is stored byte for byte by both entry points, read back the
// same way, and updated cross-entry. REST list carries the description; MCP
// list_work_items always leaves it out.
func TestWorkItemMarkdownStoredVerbatimAcrossEntryPoints(t *testing.T) {
	read, write, ada, _ := mcpSetup(t)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items"
	for _, f := range mdFixtures {
		title := "MD " + f.name
		code, created := ada.do("POST", base, map[string]any{"title": title, "description": f.desc}, nil)
		if code != 201 {
			t.Fatalf("%s REST create: %d %v", f.name, code, created)
		}
		mdDesc(t, f.name+" REST create", created, f.desc)
		ident := created["identifier"].(string)
		seq := mdSeq(t, created)

		code, got := ada.do("GET", base+"/"+seq, nil, nil)
		if code != 200 {
			t.Fatalf("%s REST get: %d %v", f.name, code, got)
		}
		mdDesc(t, f.name+" REST get", got, f.desc)

		mdDesc(t, f.name+" MCP get", mdToolItem(t, read, "get_work_item", map[string]any{"work_item": ident}), f.desc)

		mcpCreated := mdToolItem(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": title + " MCP", "description": f.desc})
		// MCP string arguments are trimmed at both ends (args.str); REST is verbatim.
		mdDesc(t, f.name+" MCP create", mcpCreated, strings.TrimSpace(f.desc))
		mcpIdent := mcpCreated["identifier"].(string)
		mcpSeq := mdSeq(t, mcpCreated)

		code, cross := ada.do("GET", base+"/"+mcpSeq, nil, nil)
		if code != 200 {
			t.Fatalf("%s REST get of MCP-created: %d %v", f.name, code, cross)
		}
		mdDesc(t, f.name+" REST get of MCP-created", cross, strings.TrimSpace(f.desc))

		mcpUpdatedDesc := f.desc + "\n\nMCP update."
		mcpStored := strings.TrimSpace(mcpUpdatedDesc)
		upd := mdToolItem(t, write, "update_work_item", map[string]any{"work_item": ident, "description": mcpUpdatedDesc})
		mdDesc(t, f.name+" MCP update", upd, mcpStored)

		restUpdatedDesc := f.desc + "\n\nREST update."
		code, patched := ada.do("PATCH", base+"/"+mcpSeq, map[string]any{"description": restUpdatedDesc}, nil)
		if code != 200 {
			t.Fatalf("%s REST update: %d %v", f.name, code, patched)
		}
		mdDesc(t, f.name+" REST update", patched, restUpdatedDesc)

		mdDesc(t, f.name+" MCP get after MCP update", mdToolItem(t, read, "get_work_item", map[string]any{"work_item": ident}), mcpStored)
		code, crossAfter := ada.do("GET", base+"/"+mcpSeq, nil, nil)
		if code != 200 {
			t.Fatalf("%s REST get after REST update: %d %v", f.name, code, crossAfter)
		}
		mdDesc(t, f.name+" REST get after REST update", crossAfter, restUpdatedDesc)

		code, list := ada.do("GET", base+"?limit=200", nil, nil)
		if code != 200 {
			t.Fatalf("%s REST list: %d %v", f.name, code, list)
		}
		listItems, _ := list["items"].([]any)
		mdDesc(t, f.name+" REST list (REST-created)", mdFind(t, listItems, ident), mcpStored)
		mdDesc(t, f.name+" REST list (MCP-created)", mdFind(t, listItems, mcpIdent), restUpdatedDesc)

		lst := mdToolItem(t, read, "list_work_items", map[string]any{"project": "ALUR", "items": []string{ident, mcpIdent}})
		mcpItems, _ := lst["items"].([]any)
		if len(mcpItems) != 2 {
			t.Fatalf("%s MCP list: %d items, want 2: %v", f.name, len(mcpItems), lst)
		}
		for _, it := range mcpItems {
			m, _ := it.(map[string]any)
			if _, present := m["description"]; present {
				t.Fatalf("%s MCP list carried a description for %v", f.name, m["identifier"])
			}
		}
		mdFind(t, mcpItems, ident)
		mdFind(t, mcpItems, mcpIdent)
	}
}

// An update that omits description leaves it alone on both entry points; an
// explicit empty string clears it. Creating without description stores "".
func TestWorkItemMarkdownAbsentDescriptionUnchanged(t *testing.T) {
	read, write, ada, _ := mcpSetup(t)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items"

	code, created := ada.do("POST", base, map[string]any{"title": "Keep", "description": "keep me"}, nil)
	if code != 201 {
		t.Fatalf("create: %d %v", code, created)
	}
	ident := created["identifier"].(string)
	seq := mdSeq(t, created)

	code, patched := ada.do("PATCH", base+"/"+seq, map[string]any{"title": "Keep v2"}, nil)
	if code != 200 {
		t.Fatalf("REST patch title only: %d %v", code, patched)
	}
	mdDesc(t, "REST patch without description", patched, "keep me")

	upd := mdToolItem(t, write, "update_work_item", map[string]any{"work_item": ident, "title": "Keep v3"})
	mdDesc(t, "MCP update without description", upd, "keep me")

	upd = mdToolItem(t, write, "update_work_item", map[string]any{"work_item": ident, "description": ""})
	mdDesc(t, "MCP update with empty description", upd, "")
	mdDesc(t, "MCP get after clear", mdToolItem(t, read, "get_work_item", map[string]any{"work_item": ident}), "")

	code, patched = ada.do("PATCH", base+"/"+seq, map[string]any{"description": "back"}, nil)
	if code != 200 {
		t.Fatalf("REST patch back: %d %v", code, patched)
	}
	mdDesc(t, "MCP get after REST re-set", mdToolItem(t, read, "get_work_item", map[string]any{"work_item": ident}), "back")

	code, bare := ada.do("POST", base, map[string]any{"title": "Bare"}, nil)
	if code != 201 {
		t.Fatalf("REST create omitted: %d %v", code, bare)
	}
	mdDesc(t, "REST create without description", bare, "")

	bareMCP := mdToolItem(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "Bare MCP"})
	mdDesc(t, "MCP create without description", bareMCP, "")
}

func mdBodyField(res map[string]any) string {
	e, _ := res["error"].(map[string]any)
	fields, _ := e["fields"].(map[string]any)
	s, _ := fields["body"].(string)
	return s
}

// There is no description-specific length limit in the service or the schema:
// the only ceiling is the 1 MiB request-body cap both entry points enforce
// (REST via httpx.Decode, MCP at its HTTP boundary), JSON overhead included.
// A body of exactly 1 MiB fits; one byte more is refused and stores nothing.
func TestWorkItemMarkdownLengthLimit(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items"
	const limit = 1048576

	emptyCreate, _ := json.Marshal(map[string]any{"title": "T", "description": ""})
	fitLen := limit - len(emptyCreate)
	code, created := ada.do("POST", base, map[string]any{"title": "T", "description": strings.Repeat("a", fitLen)}, nil)
	if code != 201 {
		t.Fatalf("REST create exact-fit body: %d err=%q body=%q", code, errCode(created), mdBodyField(created))
	}
	if got := created["description"].(string); len(got) != fitLen {
		t.Fatalf("REST create exact-fit: stored %d bytes, want %d", len(got), fitLen)
	}

	code, over := ada.do("POST", base, map[string]any{"title": "T", "description": strings.Repeat("a", fitLen+1)}, nil)
	if code != 422 || errCode(over) != "validation_failed" || mdBodyField(over) != "http: request body too large" {
		t.Fatalf("REST create one past: %d code=%q body=%q", code, errCode(over), mdBodyField(over))
	}

	code, small := ada.do("POST", base, map[string]any{"title": "Small", "description": "orig"}, nil)
	if code != 201 {
		t.Fatalf("REST create small: %d %v", code, small)
	}
	seq := mdSeq(t, small)
	emptyPatch, _ := json.Marshal(map[string]any{"description": ""})
	patchLen := limit - len(emptyPatch)
	patchFit := strings.Repeat("b", patchLen)
	code, patched := ada.do("PATCH", base+"/"+seq, map[string]any{"description": patchFit}, nil)
	if code != 200 {
		t.Fatalf("REST patch exact-fit: %d err=%q body=%q", code, errCode(patched), mdBodyField(patched))
	}
	if got := patched["description"].(string); len(got) != patchLen {
		t.Fatalf("REST patch exact-fit: stored %d bytes, want %d", len(got), patchLen)
	}

	code, over = ada.do("PATCH", base+"/"+seq, map[string]any{"description": strings.Repeat("b", patchLen+1)}, nil)
	if code != 422 || errCode(over) != "validation_failed" || mdBodyField(over) != "http: request body too large" {
		t.Fatalf("REST patch one past: %d code=%q body=%q", code, errCode(over), mdBodyField(over))
	}
	code, afterPatch := ada.do("GET", base+"/"+seq, nil, nil)
	if code != 200 || afterPatch["description"] != patchFit {
		t.Fatalf("REST refused patch changed the stored description: %d unchanged=%v", code, afterPatch["description"] == patchFit)
	}

	mcpCreate := func(desc string) map[string]any {
		return map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "create_work_item",
				"arguments": map[string]any{"project": "ALUR", "title": "T", "description": desc}}}
	}
	emptyEnv, _ := json.Marshal(mcpCreate(""))
	mcpFitLen := limit - len(emptyEnv)
	mcpFit := strings.Repeat("c", mcpFitLen)
	item := mdToolItem(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "T", "description": mcpFit})
	if got := item["description"].(string); len(got) != mcpFitLen {
		t.Fatalf("MCP create exact-fit: stored %d bytes, want %d", len(got), mcpFitLen)
	}
	ident := item["identifier"].(string)
	mcpSeq := mdSeq(t, item)

	status, raw := mdRawMCP(t, write, mcpCreate(strings.Repeat("c", mcpFitLen+1)))
	if status != 413 || raw != "request body exceeds 1048576 bytes\n" {
		t.Fatalf("MCP create one past: status %d body %q", status, raw)
	}

	mcpUpdate := func(desc string) map[string]any {
		return map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "update_work_item",
				"arguments": map[string]any{"work_item": ident, "description": desc}}}
	}
	emptyUpd, _ := json.Marshal(mcpUpdate(""))
	updLen := limit - len(emptyUpd)
	updFit := strings.Repeat("d", updLen)
	upd := mdToolItem(t, write, "update_work_item", map[string]any{"work_item": ident, "description": updFit})
	if got := upd["description"].(string); len(got) != updLen {
		t.Fatalf("MCP update exact-fit: stored %d bytes, want %d", len(got), updLen)
	}

	status, raw = mdRawMCP(t, write, mcpUpdate(strings.Repeat("d", updLen+1)))
	if status != 413 || raw != "request body exceeds 1048576 bytes\n" {
		t.Fatalf("MCP update one past: status %d body %q", status, raw)
	}
	code, afterMCP := ada.do("GET", base+"/"+mcpSeq, nil, nil)
	if code != 200 || afterMCP["description"] != updFit {
		t.Fatalf("MCP refused update changed the stored description: %d unchanged=%v", code, afterMCP["description"] == updFit)
	}
}
