package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"alur.work/v2/internal/platform/config"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/platform/storage/storagetest"
)

// rawGet is a GET as p that does not follow redirects, so a download redirect can be inspected.
func rawGet(t *testing.T, p *person, path string, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	cl := *p.client
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, _ := http.NewRequest("GET", p.e.srv.URL+path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(b)
}

func grantKey(t *testing.T, fake *storagetest.Server, grant map[string]any) string {
	t.Helper()
	u := grant["upload"].(map[string]any)["url"].(string)
	k := strings.TrimPrefix(strings.SplitN(u, "?", 2)[0], fake.URL+"/alur/")
	if k == u {
		t.Fatalf("upload url %q has no bucket key", u)
	}
	return k
}

// uploadItemFile asks for an upload as p, sends the bytes and completes it.
func uploadItemFile(t *testing.T, fake *storagetest.Server, p *person, base, name, ct string, data []byte, embed bool) (string, string) {
	t.Helper()
	code, g := p.do("POST", base, map[string]any{"filename": name, "content_type": ct, "size": len(data), "embed": embed}, nil)
	if code != 201 {
		t.Fatalf("ask upload %s = %d %v", name, code, g)
	}
	att := g["attachment"].(map[string]any)
	if att["embedded"] != embed {
		t.Fatalf("grant embedded = %v, want %v", att["embedded"], embed)
	}
	id := att["id"].(string)
	if code := put(t, g, data); code != 200 {
		t.Fatalf("send %s = %d", name, code)
	}
	code, done := p.do("POST", base+"/"+id+"/complete", nil, nil)
	if code != 200 || done["embedded"] != embed {
		t.Fatalf("complete %s = %d %v", name, code, done)
	}
	return id, grantKey(t, fake, g)
}

// uploadPageFile is uploadItemFile for a page's files.
func uploadPageFile(t *testing.T, fake *storagetest.Server, p *person, base, name, ct string, data []byte, embed bool) (string, string) {
	t.Helper()
	code, g := p.do("POST", base, map[string]any{"filename": name, "content_type": ct, "size": len(data), "embed": embed}, nil)
	if code != 201 {
		t.Fatalf("ask page file %s = %d %v", name, code, g)
	}
	f := g["file"].(map[string]any)
	if f["embedded"] != embed {
		t.Fatalf("grant embedded = %v, want %v", f["embedded"], embed)
	}
	id := f["id"].(string)
	if code := put(t, g, data); code != 200 {
		t.Fatalf("send %s = %d", name, code)
	}
	code, done := p.do("POST", base+"/"+id+"/complete", nil, nil)
	if code != 200 || done["embedded"] != embed {
		t.Fatalf("complete %s = %d %v", name, code, done)
	}
	return id, grantKey(t, fake, g)
}

func listedIDs(p *person, path string) (map[string]bool, int) {
	code, l := p.do("GET", path, nil, nil)
	ids := map[string]bool{}
	if items, ok := l["items"].([]any); ok {
		for _, it := range items {
			ids[it.(map[string]any)["id"].(string)] = true
		}
	}
	return ids, code
}

func TestEmbeddedWorkItemFilesFollowTheText(t *testing.T) {
	fake := withStorage(t, 1024)
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	// bob joins the workspace and may edit the project.
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+bob.id(), map[string]any{"role": "editor"}, nil)

	item := "/api/v2/workspaces/acme/projects/ALUR/work-items/1"
	att := item + "/attachments"
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "one"}, nil)
	aID, aKey := uploadItemFile(t, fake, bob, att, "a.png", "image/png", []byte("PNGDATA"), true)
	bID, bKey := uploadItemFile(t, fake, bob, att, "b.pdf", "application/pdf", []byte("PDFDATA"), true)
	cID, cKey := uploadItemFile(t, fake, bob, att, "c.txt", "text/plain", []byte("hello"), false)
	link := func(id string) string { return att + "/" + id + "/content" }
	setDesc := func(text string) {
		t.Helper()
		if code, r := bob.do("PATCH", item, map[string]any{"description": text}, nil); code != 200 {
			t.Fatalf("save description %q = %d %v", text, code, r)
		}
	}
	present := func(where string, want map[string]bool) {
		t.Helper()
		ids, code := listedIDs(bob, att)
		if code != 200 {
			t.Fatalf("%s: list = %d", where, code)
		}
		for id, w := range want {
			if ids[id] != w {
				t.Fatalf("%s: file %s present=%v want %v (all %v)", where, id, ids[id], w, ids)
			}
		}
	}

	// Saving the description with a's link marks a seen; b (never seen) and the plain file stay.
	setDesc("see ![a](" + link(aID) + ")")
	present("after first save", map[string]bool{aID: true, bID: true, cID: true})

	// A comment linking b keeps b when the description is saved without any link; a goes.
	code, cm := bob.do("POST", item+"/comments", map[string]any{"body": "and [b](" + link(bID) + ")"}, nil)
	if code != 201 {
		t.Fatalf("comment = %d %v", code, cm)
	}
	commentID := cm["id"].(string)
	setDesc("no files here")
	present("after description without a", map[string]bool{aID: false, bID: true, cID: true})
	if fake.Has(aKey) {
		t.Fatal("a's object stayed in the bucket")
	}

	// Deleting that comment removes b (row and object); the plain file is untouched.
	if code, _ := bob.do("DELETE", item+"/comments/"+commentID, nil, nil); code != 204 {
		t.Fatalf("delete comment = %d", code)
	}
	present("after comment delete", map[string]bool{bID: false, cID: true})
	if fake.Has(bKey) {
		t.Fatal("b's object stayed in the bucket")
	}

	// A plain file is never removed by text edits, even when linked and then unlinked.
	setDesc("plain [c](" + link(cID) + ")")
	setDesc("plain gone")
	present("plain file", map[string]bool{cID: true})
	if !fake.Has(cKey) {
		t.Fatal("the plain file's object was removed")
	}

	// ---- anchoring and owner scope, on two more items ----
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "two"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "three"}, nil)
	item2 := "/api/v2/workspaces/acme/projects/ALUR/work-items/2"
	item3 := "/api/v2/workspaces/acme/projects/ALUR/work-items/3"
	dID, _ := uploadItemFile(t, fake, bob, item2+"/attachments", "d.png", "image/png", []byte("D"), true)
	eID, eKey := uploadItemFile(t, fake, bob, item3+"/attachments", "e.png", "image/png", []byte("E"), true)
	link2 := func(id string) string { return item2 + "/attachments/" + id + "/content" }
	link3 := func(id string) string { return item3 + "/attachments/" + id + "/content" }

	// e is seen on item 3.
	if code, _ := bob.do("PATCH", item3, map[string]any{"description": "![e](" + link3(eID) + ")"}, nil); code != 200 {
		t.Fatalf("item3 desc = %d", code)
	}
	// Item 2's text mentions e (another item's file) and d only in the non-anchored form {d}x:
	// d is not seen by that, and e is not item 2's to keep or remove.
	badD := item2 + "/attachments/" + dID + "x"
	if code, _ := bob.do("PATCH", item2, map[string]any{"description": "![e](" + link2(eID) + ") ![d](" + badD + ")"}, nil); code != 200 {
		t.Fatalf("item2 desc = %d", code)
	}
	if ids, _ := listedIDs(bob, item2+"/attachments"); !ids[dID] {
		t.Fatal("d was removed by a non-anchored mention")
	}
	if ids, _ := listedIDs(bob, item3+"/attachments"); !ids[eID] {
		t.Fatal("e was removed by another item's save")
	}
	// Properly linked, d is seen; a later save with only the {d}x form removes it.
	bob.do("PATCH", item2, map[string]any{"description": "![d](" + link2(dID) + ")"}, nil)
	bob.do("PATCH", item2, map[string]any{"description": "![d](" + badD + ")"}, nil)
	if ids, _ := listedIDs(bob, item2+"/attachments"); ids[dID] {
		t.Fatal("d stayed after its only link became the non-anchored form")
	}
	// Item 2 now links e properly; saving item 3 without e still removes e: another owner's text does not keep it.
	bob.do("PATCH", item2, map[string]any{"description": "![e](" + link2(eID) + ")"}, nil)
	bob.do("PATCH", item3, map[string]any{"description": "nothing"}, nil)
	if ids, _ := listedIDs(bob, item3+"/attachments"); ids[eID] {
		t.Fatal("e stayed: another item's text kept it")
	}
	if fake.Has(eKey) {
		t.Fatal("e's object stayed in the bucket")
	}

	// ---- another workspace's file id in the text does nothing ----
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "other", "name": "Other"}, nil)
	ada.do("POST", "/api/v2/workspaces/other/projects", map[string]any{"identifier": "ZZZ", "name": "Zed"}, nil)
	ada.do("POST", "/api/v2/workspaces/other/projects/ZZZ/work-items", map[string]any{"title": "x"}, nil)
	otherAtt := "/api/v2/workspaces/other/projects/ZZZ/work-items/1/attachments"
	gID, _ := uploadItemFile(t, fake, ada, otherAtt, "g.png", "image/png", []byte("G"), true)
	ada.do("PATCH", "/api/v2/workspaces/other/projects/ZZZ/work-items/1", map[string]any{"description": "![g](" + otherAtt + "/" + gID + "/content)"}, nil)
	// acme's item 2 links g and then drops the link; neither save touches the other workspace.
	bob.do("PATCH", item2, map[string]any{"description": "![g](/api/v2/workspaces/other/projects/ZZZ/work-items/1/attachments/" + gID + "/content)"}, nil)
	if ids, _ := listedIDs(ada, otherAtt); !ids[gID] {
		t.Fatal("another workspace's save removed g")
	}
	ada.do("PATCH", "/api/v2/workspaces/other/projects/ZZZ/work-items/1", map[string]any{"description": "gone"}, nil)
	if ids, _ := listedIDs(ada, otherAtt); ids[gID] {
		t.Fatal("g stayed: the other workspace's text kept it")
	}
}

func TestPageFilesListDeleteAndTextReconciliation(t *testing.T) {
	fake := storagetest.New(t, "alur")
	configure = func(c *config.Config) {
		c.Storage = storage.Config{Endpoint: fake.URL, Bucket: "alur", AccessKeyID: "k", SecretAccessKey: "s"}
		c.AttachmentMaxBytes = 1024
		c.CollabTokenSecret, c.CollabInternalSecret = collabTokenSecret, collabInternalSecret
	}
	t.Cleanup(func() { configure = nil })
	e, login, sql := setup(t)
	ada, bob, gus, eve := login("ada@example.com"), login("bob@example.com"), login("gus@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"
	_, pg := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Handbook"}, nil)
	pageID := pg["id"].(string)
	files := base + "/pages/" + pageID + "/files"
	version := int32(1)

	p1, p1Key := uploadPageFile(t, fake, ada, files, "p1.png", "image/png", []byte("P1"), true)
	p2, p2Key := uploadPageFile(t, fake, ada, files, "p2.pdf", "application/pdf", []byte("P2"), true)
	p3, _ := uploadPageFile(t, fake, ada, files, "p3.txt", "text/plain", []byte("P3"), false)
	p4, _ := uploadPageFile(t, fake, bob, files, "p4.png", "image/png", []byte("P4"), true)

	ids, code := listedIDs(bob, files)
	if code != 200 || len(ids) != 4 {
		t.Fatalf("list = %d %v", code, ids)
	}
	// A guest does not see the wiki's files at all.
	if _, code := listedIDs(gus, files); code != 404 {
		t.Fatalf("guest list = %d, want 404", code)
	}
	link := func(id string) string { return files + "/" + id + "/content" }
	setContent := func(text string) {
		t.Helper()
		code, r := ada.do("PATCH", base+"/pages/"+pageID, map[string]any{"base_version": version, "content": text}, nil)
		if code != 200 {
			t.Fatalf("save page %q = %d %v", text, code, r)
		}
		version = int32(r["version"].(float64))
	}

	// Linking p1 in a saved text marks it seen; saving without the link removes it (row and object).
	setContent("![p1](" + link(p1) + ")")
	setContent("no link any more")
	if ids, _ := listedIDs(ada, files); ids[p1] || !ids[p2] || !ids[p3] || !ids[p4] {
		t.Fatalf("after unlinking p1: %v", ids)
	}
	if fake.Has(p1Key) {
		t.Fatal("p1's object stayed in the bucket")
	}

	// The same through live editing: SetText is a save.
	var wsID string
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM workspaces WHERE slug='acme'`).Scan(&wsID); err != nil {
		t.Fatal(err)
	}
	setText := func(text string) {
		t.Helper()
		if code, r := internal(e, "POST", "/workspaces/"+wsID+"/pages/"+pageID+"/text", collabInternalSecret,
			map[string]any{"text": text, "user_id": ada.id(), "converted": false}); code != 204 {
			t.Fatalf("set text = %d %v", code, r)
		}
	}
	setText("[p2](" + link(p2) + ")")
	if ids, _ := listedIDs(ada, files); !ids[p2] {
		t.Fatal("p2 removed while the live text links it")
	}
	setText("live text without p2")
	if ids, _ := listedIDs(ada, files); ids[p2] || !ids[p3] || !ids[p4] {
		t.Fatalf("after live unlinking p2: %v", ids)
	}
	if fake.Has(p2Key) {
		t.Fatal("p2's object stayed in the bucket")
	}

	// ---- delete permissions on a project page ----
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'viewer' FROM projects WHERE identifier = 'A'`, gus.id())
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'editor' FROM projects WHERE identifier = 'A'`, bob.id())
	_, pp := ada.do("POST", base+"/projects/A/pages", map[string]any{"title": "Runbook"}, nil)
	pfiles := base + "/pages/" + pp["id"].(string) + "/files"
	q1, q1Key := uploadPageFile(t, fake, bob, pfiles, "q1.txt", "text/plain", []byte("Q1"), false)
	q2, _ := uploadPageFile(t, fake, ada, pfiles, "q2.txt", "text/plain", []byte("Q2"), false)

	if ids, code := listedIDs(gus, pfiles); code != 200 || !ids[q1] {
		t.Fatalf("a viewer lists = %d %v", code, ids)
	}
	if code, _ := gus.do("DELETE", pfiles+"/"+q1, nil, nil); code != 403 {
		t.Fatalf("a viewer deletes = %d, want 403", code)
	}
	if code, _ := bob.do("DELETE", pfiles+"/"+q2, nil, nil); code != 403 {
		t.Fatalf("another editor deletes = %d, want 403", code)
	}
	if code, _ := eve.do("GET", pfiles, nil, nil); code != 404 {
		t.Fatalf("a stranger lists = %d, want 404", code)
	}
	if code, _ := eve.do("DELETE", pfiles+"/"+q1, nil, nil); code != 404 {
		t.Fatalf("a stranger deletes = %d, want 404", code)
	}
	if code, _ := bob.do("DELETE", pfiles+"/"+q1, nil, nil); code != 204 {
		t.Fatalf("the uploader deletes = %d", code)
	}
	if fake.Has(q1Key) {
		t.Fatal("q1's object stayed in the bucket")
	}
	if code, _ := ada.do("DELETE", pfiles+"/"+q2, nil, nil); code != 204 {
		t.Fatalf("an owner deletes = %d", code)
	}
	if code, _ := bob.do("DELETE", pfiles+"/"+q2, nil, nil); code != 404 {
		t.Fatalf("deleting twice = %d, want 404", code)
	}
}

func TestPageFileDeleteWithoutStorage(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	_, pg := ada.do("POST", "/api/v2/workspaces/acme/wiki/pages", map[string]any{"title": "Handbook"}, nil)
	files := "/api/v2/workspaces/acme/pages/" + pg["id"].(string) + "/files"
	// Listing needs no storage (as for work items); deleting answers 503.
	if code, l := ada.do("GET", files, nil, nil); code != 200 || len(l["items"].([]any)) != 0 {
		t.Fatalf("list without storage = %d %v", code, l)
	}
	if code, r := ada.do("DELETE", files+"/00000000-0000-0000-0000-000000000001", nil, nil); code != 503 || errCode(r) != "storage_unavailable" {
		t.Fatalf("delete without storage = %d %v", code, r)
	}
}

func TestFileContentServingMatrix(t *testing.T) {
	fake := withStorage(t, 1024)
	_, login, sql := setup(t)
	ada, bob, cy := login("ada@example.com"), login("bob@example.com"), login("cy@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, cy.id())
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "x"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/SEC/work-items", map[string]any{"title": "s"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+bob.id(), map[string]any{"role": "editor"}, nil)
	att := "/api/v2/workspaces/acme/projects/ALUR/work-items/1/attachments"
	data := []byte("0123456789ABCDEF")

	inline := []string{"image/png", "image/jpeg", "image/gif", "image/webp", "video/mp4", "video/webm", "audio/mpeg", "audio/mp4", "audio/ogg", "audio/wav", "audio/webm"}
	var mp4ID string
	for i, ct := range inline {
		id, _ := uploadItemFile(t, fake, bob, att, "f"+string(rune('a'+i))+".bin", ct, data, false)
		if ct == "video/mp4" {
			mp4ID = id
		}
		code, h, body := rawGet(t, bob, att+"/"+id+"/content", nil)
		if code != 200 || body != string(data) || h.Get("Content-Type") != ct || h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("%s inline = %d ct=%q nosniff=%q csp=%q body=%q", ct, code, h.Get("Content-Type"), h.Get("X-Content-Type-Options"), h.Get("Content-Security-Policy"), body)
		}
	}
	// Range on the video file.
	code, h, body := rawGet(t, bob, att+"/"+mp4ID+"/content", map[string]string{"Range": "bytes=0-9"})
	if code != 206 || body != "0123456789" || h.Get("Content-Range") != "bytes 0-9/16" {
		t.Fatalf("range = %d %q %q", code, body, h.Get("Content-Range"))
	}

	// Everything else is a download, never inline.
	for _, ct := range []string{"image/svg+xml", "text/html", "application/xml", "application/javascript", "text/javascript", "application/pdf", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/octet-stream"} {
		id, _ := uploadItemFile(t, fake, bob, att, "d.bin", ct, data, false)
		code, h, _ := rawGet(t, bob, att+"/"+id+"/content", nil)
		loc := h.Get("Location")
		if code != 302 || !strings.Contains(loc, "response-content-disposition=attachment") {
			t.Fatalf("%s = %d Location=%q, want a download redirect", ct, code, loc)
		}
	}
	// Following that redirect downloads the bytes as an attachment from the bucket.
	{
		id, _ := uploadItemFile(t, fake, bob, att, "report.pdf", "application/pdf", data, false)
		_, h, _ := rawGet(t, bob, att+"/"+id+"/content", nil)
		res, err := http.Get(h.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || string(b) != string(data) || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") {
			t.Fatalf("download = %d %q %q", res.StatusCode, b, res.Header.Get("Content-Disposition"))
		}
	}

	// A pending file is never served.
	_, g := bob.do("POST", att, map[string]any{"filename": "wait.mp4", "content_type": "video/mp4", "size": 4}, nil)
	pending := g["attachment"].(map[string]any)["id"].(string)
	if code, _, _ := rawGet(t, bob, att+"/"+pending+"/content", nil); code != 404 {
		t.Fatalf("a pending file = %d, want 404", code)
	}

	// No view access, no bytes: a private project's file answers 404 to a member outside it.
	secAtt := "/api/v2/workspaces/acme/projects/SEC/work-items/1/attachments"
	secID, _ := uploadItemFile(t, fake, ada, secAtt, "s.mp4", "video/mp4", data, false)
	if code, _, _ := rawGet(t, cy, secAtt+"/"+secID+"/content", nil); code != 404 {
		t.Fatalf("a private project's file = %d, want 404", code)
	}

	// The same rules on a page.
	_, pg := ada.do("POST", "/api/v2/workspaces/acme/wiki/pages", map[string]any{"title": "Handbook"}, nil)
	pfiles := "/api/v2/workspaces/acme/pages/" + pg["id"].(string) + "/files"
	pngID, _ := uploadPageFile(t, fake, ada, pfiles, "p.png", "image/png", data, false)
	if code, h, body := rawGet(t, bob, pfiles+"/"+pngID+"/content", nil); code != 200 || h.Get("Content-Type") != "image/png" || body != string(data) {
		t.Fatalf("page picture = %d %q %q", code, h.Get("Content-Type"), body)
	}
	vidID, _ := uploadPageFile(t, fake, ada, pfiles, "p.mp4", "video/mp4", data, false)
	if code, h, body := rawGet(t, bob, pfiles+"/"+vidID+"/content", map[string]string{"Range": "bytes=0-9"}); code != 206 || body != "0123456789" || h.Get("Content-Range") != "bytes 0-9/16" {
		t.Fatalf("page video range = %d %q %q", code, body, h.Get("Content-Range"))
	}
	for _, ct := range []string{"image/svg+xml", "text/html", "application/pdf"} {
		id, _ := uploadPageFile(t, fake, ada, pfiles, "p.bin", ct, data, false)
		if code, h, _ := rawGet(t, bob, pfiles+"/"+id+"/content", nil); code != 302 || !strings.Contains(h.Get("Location"), "response-content-disposition=attachment") {
			t.Fatalf("page %s = %d %q, want a download redirect", ct, code, h.Get("Location"))
		}
	}
}

func TestFileLimitsUnchangedWithEmbed(t *testing.T) {
	withStorage(t, 1024)
	_, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "x"}, nil)
	att := "/api/v2/workspaces/acme/projects/ALUR/work-items/1/attachments"
	// Over the size limit, with and without embed.
	for _, body := range []map[string]any{
		{"filename": "big.mp4", "content_type": "video/mp4", "size": 1025, "embed": true},
		{"filename": "big.mp4", "content_type": "video/mp4", "size": 1025},
	} {
		if code, _ := ada.do("POST", att, body, nil); code != 422 {
			t.Fatalf("work item over limit %v = %d, want 422", body, code)
		}
	}
	// Omitting embed means a plain file.
	if code, g := ada.do("POST", att, map[string]any{"filename": "plain.txt", "content_type": "text/plain", "size": 3}, nil); code != 201 || g["attachment"].(map[string]any)["embedded"] != false {
		t.Fatalf("embed omitted = %d %v", code, g)
	}

	// A page already holding 100 files refuses the next one, embedded or not.
	_, pg := ada.do("POST", "/api/v2/workspaces/acme/wiki/pages", map[string]any{"title": "Full"}, nil)
	pageID := pg["id"].(string)
	sql(`INSERT INTO page_files (id, workspace_id, page_id, object_key, filename, content_type, size_bytes, status, created_by)
		SELECT gen_random_uuid(), w.id, $1, 'full'||g, 'f.txt', 'text/plain', 1, 'ready', $2
		FROM workspaces w, generate_series(1, 100) g WHERE w.slug = 'acme'`, pageID, ada.id())
	files := "/api/v2/workspaces/acme/pages/" + pageID + "/files"
	if code, _ := ada.do("POST", files, map[string]any{"filename": "next.mp4", "content_type": "video/mp4", "size": 4, "embed": true}, nil); code != 422 {
		t.Fatalf("page over count = %d, want 422", code)
	}
	if code, _ := ada.do("POST", files, map[string]any{"filename": "next.mp4", "content_type": "video/mp4", "size": 26 << 20, "embed": true}, nil); code != 422 {
		t.Fatalf("page over limit = %d, want 422", code)
	}
}
