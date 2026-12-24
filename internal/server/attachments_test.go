package server_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"alur.work/v2/internal/platform/config"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/platform/storage/storagetest"
)

// put sends bytes where the presigned upload says, as a browser would.
func put(t *testing.T, grant map[string]any, data []byte) int {
	t.Helper()
	up := grant["upload"].(map[string]any)
	req, err := http.NewRequest(up["method"].(string), up["url"].(string), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range up["headers"].(map[string]any) {
		req.Header.Set(k, v.(string))
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode
}

func withStorage(t *testing.T, max int64) *storagetest.Server {
	t.Helper()
	fake := storagetest.New(t, "alur")
	configure = func(c *config.Config) {
		c.Storage = storage.Config{Endpoint: fake.URL, Bucket: "alur", AccessKeyID: "k", SecretAccessKey: "s"}
		c.AttachmentMaxBytes = max
	}
	t.Cleanup(func() { configure = nil })
	return fake
}

// waitForLock returns once a statement that contains text waits for a lock.
func waitForLock(t *testing.T, e *env, text string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		var n int
		if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid() AND wait_event_type = 'Lock' AND strpos(query, $1) > 0`, text).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	t.Fatalf("no statement with %q waits for a lock", text)
}

func TestAttachmentsSayWhenThereIsNoStorage(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "x"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items/1/attachments"
	if code, r := ada.do("POST", base, map[string]any{"filename": "a.txt", "content_type": "text/plain", "size": 3}, nil); code != 503 || errCode(r) != "storage_unavailable" {
		t.Fatalf("upload without storage = %d %v", code, r)
	}
	if code, l := ada.do("GET", base, nil, nil); code != 200 || len(l["items"].([]any)) != 0 {
		t.Fatalf("listing needs no storage: %d %v", code, l)
	}
}

func TestAttachmentLifecycleAndWhoMaySeeWhat(t *testing.T) {
	fake := withStorage(t, 1024)
	_, login, sql := setup(t)
	ada, bob, gus, cy := login("ada@example.com"), login("bob@example.com"), login("gus@example.com"), login("cy@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, cy.id())
	for _, p := range [][2]string{{"ALUR", "public"}, {"SEC", "private"}, {"WEB", "public"}} {
		ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": p[0], "name": p[0], "visibility": p[1]}, nil)
		ada.do("POST", "/api/v2/workspaces/acme/projects/"+p[0]+"/work-items", map[string]any{"title": "item " + p[0]}, nil)
	}
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+gus.id(), map[string]any{"role": "viewer"}, nil)
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+bob.id(), map[string]any{"role": "editor"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items/1/attachments"
	data := []byte("the quarterly numbers")
	ask := func(p *person, name string, size int) (int, map[string]any) {
		return p.do("POST", base, map[string]any{"filename": name, "content_type": "application/pdf", "size": size}, nil)
	}

	// Ask, and it is pending: not listed, no link, cannot be completed before the bytes arrive.
	code, grant := ask(bob, "report.pdf", len(data))
	if code != 201 {
		t.Fatalf("request = %d %v", code, grant)
	}
	att := grant["attachment"].(map[string]any)
	id := att["id"].(string)
	if att["filename"] != "report.pdf" || att["size"] != float64(len(data)) || att["created_by"] != bob.id() {
		t.Fatalf("attachment = %v", att)
	}
	if _, l := bob.do("GET", base, nil, nil); len(l["items"].([]any)) != 0 {
		t.Fatalf("a pending upload is listed: %v", l)
	}
	if code, _ := bob.do("GET", base+"/"+id, nil, nil); code != 404 {
		t.Fatalf("a pending upload has a link: %d", code)
	}
	if code, r := bob.do("POST", base+"/"+id+"/complete", nil, nil); code != 422 {
		t.Fatalf("complete before the upload = %d %v", code, r)
	}
	// Somebody else cannot complete Bob's upload.
	if code, _ := ada.do("POST", base+"/"+id+"/complete", nil, nil); code != 404 {
		t.Fatalf("another person completes = %d", code)
	}

	// Upload, complete, and it is there.
	if code := put(t, grant, data); code != 200 {
		t.Fatalf("upload = %d", code)
	}
	code, done := bob.do("POST", base+"/"+id+"/complete", nil, nil)
	if code != 200 || done["id"] != id {
		t.Fatalf("complete = %d %v", code, done)
	}
	if _, l := bob.do("GET", base, nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("list = %v", l)
	}
	if code, _ := bob.do("POST", base+"/"+id+"/complete", nil, nil); code != 404 {
		t.Fatalf("completing twice = %d", code)
	}

	// A PDF is never shown inline: the content address hands it over as a download instead.
	{
		cl := *gus.client
		cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		req, _ := http.NewRequest("GET", gus.e.srv.URL+base+"/"+id+"/content", nil)
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 302 || res.Header.Get("Location") == "" {
			t.Fatalf("a PDF at the content address = %d %q, want a download redirect", res.StatusCode, res.Header.Get("Location"))
		}
	}

	// Download: a link that serves the bytes as an attachment under the file's name.
	code, link := gus.do("GET", base+"/"+id, nil, nil) // a viewer may read
	if code != 200 || link["expires_in"] != float64(300) {
		t.Fatalf("link = %d %v", code, link)
	}
	res, err := http.Get(link["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || string(got) != string(data) || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") || !strings.Contains(res.Header.Get("Content-Disposition"), "report.pdf") {
		t.Fatalf("download = %d %q %q", res.StatusCode, got, res.Header.Get("Content-Disposition"))
	}
	// A link stops working when it expires.
	fake.Now = func() time.Time { return time.Now().Add(10 * time.Minute) }
	if r2, err := http.Get(link["url"].(string)); err != nil || r2.StatusCode != 403 {
		t.Fatalf("expired link = %v %v", r2, err)
	}
	fake.Now = time.Now

	// Who may do what: a viewer reads but cannot attach; nobody sees a private project's files.
	if code, _ := ask(gus, "no.pdf", 3); code != 403 && code != 404 {
		t.Fatalf("a viewer attaches = %d", code)
	}
	if code, _ := cy.do("GET", "/api/v2/workspaces/acme/projects/SEC/work-items/1/attachments", nil, nil); code != 404 {
		t.Fatalf("a member without access lists files of a private project = %d", code)
	}
	// Deleting: another editor cannot, the uploader can, and the object goes with it.
	ada.do("PUT", "/api/v2/workspaces/acme/projects/ALUR/members/"+cy.id(), map[string]any{"role": "editor"}, nil)
	if code, _ := cy.do("DELETE", base+"/"+id, nil, nil); code != 403 {
		t.Fatalf("another editor deletes = %d", code)
	}
	key := ""
	for _, k := range fake.Keys() {
		key = k
	}
	if code, _ := bob.do("DELETE", base+"/"+id, nil, nil); code != 204 || fake.Has(key) {
		t.Fatalf("the uploader deletes = %d, object still there: %v", code, fake.Has(key))
	}
	// An owner may remove anyone's file.
	_, g2 := ask(bob, "again.pdf", len(data))
	put(t, g2, data)
	bob.do("POST", base+"/"+g2["attachment"].(map[string]any)["id"].(string)+"/complete", nil, nil)
	if code, _ := ada.do("DELETE", base+"/"+g2["attachment"].(map[string]any)["id"].(string), nil, nil); code != 204 {
		t.Fatalf("an owner deletes = %d", code)
	}

	// What is refused when asking.
	for name, c := range map[string]struct {
		file, ct string
		size     int
	}{
		"empty name":      {"   ", "text/plain", 3},
		"zero size":       {"a.txt", "text/plain", 0},
		"over the limit":  {"a.txt", "text/plain", 1025},
		"not a type":      {"a.txt", "plain", 3},
		"no type":         {"a.txt", "", 3},
		"dot dot":         {"..", "text/plain", 3},
		"only separators": {"///", "text/plain", 3},
	} {
		code, _ := bob.do("POST", base, map[string]any{"filename": c.file, "content_type": c.ct, "size": c.size}, nil)
		if code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	// A path in the name is cut to its last part; control characters go.
	_, g3 := bob.do("POST", base, map[string]any{"filename": "../../etc/pass\x00wd", "content_type": "text/plain", "size": 3}, nil)
	if g3["attachment"].(map[string]any)["filename"] != "passwd" {
		t.Fatalf("a path in a name = %v", g3["attachment"])
	}
}

func TestAttachmentOfTheWrongSizeIsThrownAway(t *testing.T) {
	fake := withStorage(t, 1024)
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "x"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items/1/attachments"
	// The announced size is 10 and the bytes are 5. The bucket would take them, so the application must notice.
	_, grant := ada.do("POST", base, map[string]any{"filename": "a.bin", "content_type": "application/octet-stream", "size": 10}, nil)
	fake.Put(strings.TrimPrefix(strings.SplitN(grant["upload"].(map[string]any)["url"].(string), "?", 2)[0], fake.URL+"/alur/"), []byte("12345"), "application/octet-stream")
	id := grant["attachment"].(map[string]any)["id"].(string)
	if code, r := ada.do("POST", base+"/"+id+"/complete", nil, nil); code != 422 {
		t.Fatalf("a short upload completes = %d %v", code, r)
	}
	if len(fake.Keys()) != 0 {
		t.Fatalf("the object stays after a wrong size: %v", fake.Keys())
	}
	if code, _ := ada.do("POST", base+"/"+id+"/complete", nil, nil); code != 404 {
		t.Fatalf("the record stays after a wrong size: %d", code)
	}
}

func TestAttachmentLimitsAbandonedUploadsAndMoves(t *testing.T) {
	fake := withStorage(t, 1024)
	_, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for _, p := range []string{"ALUR", "WEB"} {
		ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": p, "name": p}, nil)
	}
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "x"}, nil)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items/1/attachments"
	ask := func() (int, map[string]any) {
		return ada.do("POST", base, map[string]any{"filename": "f.txt", "content_type": "text/plain", "size": 1}, nil)
	}

	// An upload nobody finished for over an hour is cleaned out, with its object, the next time someone asks.
	_, old := ask()
	oldKey := strings.TrimPrefix(strings.SplitN(old["upload"].(map[string]any)["url"].(string), "?", 2)[0], fake.URL+"/alur/")
	fake.Put(oldKey, []byte("x"), "text/plain")
	sql(`UPDATE attachments SET created_at = now() - interval '2 hours'`)
	if code, _ := ask(); code != 201 {
		t.Fatalf("ask after a stale upload = %d", code)
	}
	if fake.Has(oldKey) {
		t.Fatal("the object of an abandoned upload is still there")
	}

	// At most 50 per work item.
	for i := 0; i < 49; i++ { // one is pending already
		if code, _ := ask(); code != 201 {
			t.Fatalf("attachment %d = %d", i+2, code)
		}
	}
	if code, _ := ask(); code != 422 {
		t.Fatalf("the 51st = %d, want 422", code)
	}

	// A completed file follows its work item to another project.
	sql(`DELETE FROM attachments`)
	_, g := ask()
	put(t, g, []byte("x"))
	id := g["attachment"].(map[string]any)["id"].(string)
	if code, _ := ada.do("POST", base+"/"+id+"/complete", nil, nil); code != 200 {
		t.Fatal("complete")
	}
	if code, r := ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items/1/move", map[string]any{"project": "WEB"}, nil); code != 200 {
		t.Fatalf("move = %d %v", code, r)
	}
	if _, l := ada.do("GET", "/api/v2/workspaces/acme/projects/WEB/work-items/1/attachments", nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("the file after the move = %v", l)
	}
	if code, _ := ada.do("GET", "/api/v2/workspaces/acme/projects/WEB/work-items/1/attachments/"+id, nil, nil); code != 200 {
		t.Fatalf("download after the move = %d", code)
	}
}

// oldUpload is a work item with one upload that has its bytes, is two hours old and was never completed.
func oldUpload(t *testing.T) (e *env, ada *person, sql func(string, ...any), base, id string, inBucket func() bool) {
	t.Helper()
	fake := withStorage(t, 1024)
	e, login, sql := setup(t)
	ada = login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "x"}, nil)
	base = "/api/v2/workspaces/acme/projects/ALUR/work-items/1/attachments"
	_, grant := ada.do("POST", base, map[string]any{"filename": "f.txt", "content_type": "text/plain", "size": 1}, nil)
	if put(t, grant, []byte("x")) != 200 {
		t.Fatal("the upload was refused")
	}
	sql(`UPDATE attachments SET created_at = now() - interval '2 hours'`)
	key := fake.Keys()[0]
	return e, ada, sql, base, grant["attachment"].(map[string]any)["id"].(string), func() bool { return fake.Has(key) }
}

func TestAnUploadCompletedDuringTheCleanupIsKept(t *testing.T) {
	e, ada, _, base, id, inBucket := oldUpload(t)
	ctx := context.Background()
	// Completing marks the file ready and then writes its event: holding the outbox stops it between the two.
	hold, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `LOCK TABLE outbox_events IN EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	completed, asked := make(chan int, 1), make(chan int, 1)
	go func() {
		code, _ := ada.do("POST", base+"/"+id+"/complete", nil, nil)
		completed <- code
	}()
	waitForLock(t, e, "outbox_events")
	go func() {
		code, _ := ada.do("POST", base, map[string]any{"filename": "g.txt", "content_type": "text/plain", "size": 1}, nil)
		asked <- code
	}()
	waitForLock(t, e, "DELETE FROM attachments")
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if c, a := <-completed, <-asked; c != 200 || a != 201 {
		t.Fatalf("complete = %d, ask = %d", c, a)
	}
	if code, _ := ada.do("GET", base+"/"+id, nil, nil); code != 200 || !inBucket() {
		t.Fatalf("the completed file = %d, in the bucket: %v", code, inBucket())
	}
}

func TestARefusedUploadLeavesOldUploadsAlone(t *testing.T) {
	_, ada, sql, base, id, inBucket := oldUpload(t)
	sql(`INSERT INTO attachments (id, workspace_id, work_item_id, object_key, filename, content_type, size_bytes, created_by, status)
		SELECT gen_random_uuid(), workspace_id, work_item_id, 'full/' || n, filename, content_type, size_bytes, created_by, 'ready' FROM attachments, generate_series(1, 50) n`)
	if code, _ := ada.do("POST", base, map[string]any{"filename": "g.txt", "content_type": "text/plain", "size": 1}, nil); code != 422 {
		t.Fatalf("ask on a full work item = %d, want 422", code)
	}
	if !inBucket() {
		t.Fatal("the refused request deleted the object of an upload whose row is still there")
	}
	if code, r := ada.do("POST", base+"/"+id+"/complete", nil, nil); code != 200 {
		t.Fatalf("complete = %d %v", code, r)
	}
}
