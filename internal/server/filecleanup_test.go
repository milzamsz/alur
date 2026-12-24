package server_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/filecleanup"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/platform/storage/storagetest"
	"alur.work/v2/internal/workitems"
)

// hookedStore asks before each deletion whether it should fail.
type hookedStore struct {
	storage.Store
	before func(key string) error
}

func (h hookedStore) Delete(ctx context.Context, key string) error {
	if err := h.before(key); err != nil {
		return err
	}
	return h.Store.Delete(ctx, key)
}

// failing is the test's bucket, refusing to delete these keys.
func (c *cleanup) failing(keys ...string) storage.Store {
	return hookedStore{c.store, func(key string) error {
		if slices.Contains(keys, key) {
			return errors.New("the bucket is down")
		}
		return nil
	}}
}

type cleanup struct {
	t     *testing.T
	e     *env
	ada   *person
	fake  *storagetest.Server
	store storage.Store
	sql   func(string, ...any)
}

func newCleanup(t *testing.T) *cleanup {
	fake := withStorage(t, 1024)
	e, login, sql := setup(t)
	store, err := storage.NewS3(storage.Config{Endpoint: fake.URL, Bucket: "alur", AccessKeyID: "k", SecretAccessKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	c := &cleanup{t: t, e: e, ada: login("ada@example.com"), fake: fake, store: store, sql: sql}
	for slug, name := range map[string]string{"acme": "Acme", "keep": "Keep"} {
		c.want(201, "POST", "/api/v2/workspaces", map[string]string{"slug": slug, "name": name})
		c.want(201, "POST", "/api/v2/workspaces/"+slug+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"})
	}
	return c
}

func (c *cleanup) want(code int, method, path string, body any) map[string]any {
	c.t.Helper()
	got, r := c.ada.do(method, path, body, nil)
	if got != code {
		c.t.Fatalf("%s %s = %d %v, want %d", method, path, got, r, code)
	}
	return r
}

// upload sends a file the way the browser does and returns its key in the bucket.
func (c *cleanup) upload(path, field, table, contentType string) string {
	c.t.Helper()
	data := []byte("bytes")
	g := c.want(201, "POST", path, map[string]any{"filename": "a.png", "content_type": contentType, "size": len(data)})
	if code := put(c.t, g, data); code != 200 {
		c.t.Fatalf("put = %d", code)
	}
	id := g[field].(map[string]any)["id"].(string)
	c.want(200, "POST", path+"/"+id+"/complete", nil)
	return c.text(`SELECT object_key FROM `+table+` WHERE id = $1`, id)
}

func (c *cleanup) text(q string, args ...any) (out string) {
	c.t.Helper()
	if err := c.e.pool.QueryRow(context.Background(), q, args...).Scan(&out); err != nil {
		c.t.Fatal(err)
	}
	return out
}

// item adds a work item with a file.
func (c *cleanup) item(ws string) (id, seq, key string) {
	c.t.Helper()
	base := "/api/v2/workspaces/" + ws + "/projects/ALUR/work-items"
	id = c.want(201, "POST", base, map[string]any{"title": "x"})["id"].(string)
	seq = c.text(`SELECT sequence::text FROM work_items WHERE id = $1`, id)
	return id, seq, c.upload(base+"/"+seq+"/attachments", "attachment", "attachments", "image/png")
}

func (c *cleanup) page(ws string) string {
	c.t.Helper()
	id := c.want(201, "POST", "/api/v2/workspaces/"+ws+"/wiki/pages", map[string]any{"title": "p"})["id"].(string)
	return c.upload("/api/v2/workspaces/"+ws+"/pages/"+id+"/files", "file", "page_files", "image/png")
}

// conversation adds an assistant conversation whose question carries a file.
func (c *cleanup) conversation(ws string) (thread, key string) {
	c.t.Helper()
	thread = c.text(`INSERT INTO ai_threads (id, workspace_id, user_id, title) SELECT gen_random_uuid(), id, $2, 't' FROM workspaces WHERE slug = $1 RETURNING id::text`, ws, c.ada.id())
	msg := c.text(`INSERT INTO ai_messages (id, thread_id, role, body) VALUES (gen_random_uuid(), $1, 'user', 'q') RETURNING id::text`, thread)
	key = c.text(`INSERT INTO ai_attachments (id, workspace_id, user_id, object_key, filename, content_type, size_bytes, status, message_id)
		SELECT gen_random_uuid(), workspace_id, user_id, workspace_id || '/ai/' || gen_random_uuid(), 'a.png', 'image/png', 5, 'ready', $2 FROM ai_threads WHERE id = $1 RETURNING object_key`, thread, msg)
	c.fake.Put(key, []byte("bytes"), "image/png")
	return thread, key
}

func (c *cleanup) waiting() []string {
	c.t.Helper()
	rows, err := c.e.pool.Query(context.Background(), `SELECT object_key FROM deleted_files ORDER BY object_key`)
	if err != nil {
		c.t.Fatal(err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		c.t.Fatal(err)
	}
	return keys
}

// weekLater makes every waiting file due, by a minute.
func (c *cleanup) weekLater() {
	c.sql(`UPDATE deleted_files SET deleted_at = now() - interval '7 days 1 minute'`)
}

func (c *cleanup) run(store storage.Store) (int, string) {
	c.t.Helper()
	var log bytes.Buffer
	n, err := filecleanup.DeleteDue(context.Background(), c.e.pool, store, slog.New(slog.NewTextHandler(&log, nil)))
	if err != nil {
		c.t.Fatal(err)
	}
	return n, log.String()
}

// gone checks that exactly these files are waiting, that they stay for 7 days and then go, and that kept ones stay.
func (c *cleanup) gone(kept []string, deleted ...string) {
	c.t.Helper()
	slices.Sort(deleted)
	if got := c.waiting(); !slices.Equal(got, deleted) {
		c.t.Fatalf("waiting = %v, want %v", got, deleted)
	}
	c.sql(`UPDATE deleted_files SET deleted_at = now() - interval '7 days' + interval '1 minute'`)
	if n, _ := c.run(c.store); n != 0 {
		c.t.Fatalf("%d files deleted before their 7 days were over", n)
	}
	for _, k := range deleted {
		if !c.fake.Has(k) {
			c.t.Fatalf("%s left the bucket before its 7 days were over", k)
		}
	}
	c.weekLater()
	if n, log := c.run(c.store); n != len(deleted) {
		c.t.Fatalf("deleted %d files, want %d: %s", n, len(deleted), log)
	}
	for _, k := range deleted {
		if c.fake.Has(k) {
			c.t.Errorf("%s is still in the bucket", k)
		}
	}
	for _, k := range kept {
		if !c.fake.Has(k) {
			c.t.Errorf("%s belongs to something that was not deleted, and is gone", k)
		}
	}
	if w := c.waiting(); len(w) != 0 {
		c.t.Errorf("still waiting: %v", w)
	}
}

func TestFilesOfPurgedWorkItemsLeaveTheBucket(t *testing.T) {
	c := newCleanup(t)
	base := "/api/v2/workspaces/acme/projects/ALUR"
	id, seq, byHand := c.item("acme")
	_, seq2, byJob := c.item("acme")
	_, seq3, trashed := c.item("acme")
	_, _, live := c.item("acme")
	for _, s := range []string{seq, seq2, seq3} {
		c.want(204, "DELETE", base+"/work-items/"+s, nil)
	}
	if w := c.waiting(); len(w) != 0 {
		t.Fatalf("a work item in the trash can be restored, but its files wait for deletion: %v", w)
	}
	c.want(204, "DELETE", base+"/trash/work-items/"+id, nil)
	c.sql(`UPDATE work_items SET deleted_at = now() - interval '31 days' WHERE sequence = $1::int AND deleted_at IS NOT NULL`, seq2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go workitems.RunPurge(ctx, c.e.pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eventually(t, "the 30-day purge", func() bool { return len(c.waiting()) == 2 })
	c.gone([]string{trashed, live}, byHand, byJob)
}

func TestFilesOfADeletedConversationLeaveTheBucket(t *testing.T) {
	c := newCleanup(t)
	thread, key := c.conversation("acme")
	_, other := c.conversation("acme")
	c.want(204, "DELETE", "/api/v2/workspaces/acme/ai/threads/"+thread, nil)
	c.gone([]string{other}, key)
}

func TestFilesOfADeletedWorkspaceLeaveTheBucket(t *testing.T) {
	c := newCleanup(t)
	files := func(ws string) []string {
		_, _, item := c.item(ws)
		_, ai := c.conversation(ws)
		return []string{item, c.page(ws), ai}
	}
	acme, keep := files("acme"), files("keep")
	c.want(422, "DELETE", "/api/v2/workspaces/acme", map[string]string{"confirm": "wrong"})
	if w := c.waiting(); len(w) != 0 {
		t.Fatalf("a refused deletion marked files: %v", w)
	}
	c.want(204, "DELETE", "/api/v2/workspaces/acme", map[string]string{"confirm": "Acme"})
	c.gone(keep, acme...)
}

func TestARolledBackDeletionKeepsItsFiles(t *testing.T) {
	c := newCleanup(t)
	c.item("acme")
	tx, err := c.e.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(context.Background(), `DELETE FROM workspaces WHERE slug = 'acme'`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w := c.waiting(); len(w) != 0 {
		t.Fatalf("waiting after a rollback: %v", w)
	}
}

func TestAFileTheBucketDoesNotDeleteIsTriedAgain(t *testing.T) {
	c := newCleanup(t)
	_, _, item := c.item("acme")
	page := c.page("acme")
	c.want(204, "DELETE", "/api/v2/workspaces/acme", map[string]string{"confirm": "Acme"})
	c.weekLater()
	first, second := min(item, page), max(item, page)
	n, log := c.run(c.failing(first))
	if n != 1 || c.fake.Has(second) || !c.fake.Has(first) {
		t.Fatalf("one failure must not stop the others: deleted %d, %v left", n, c.fake.Keys())
	}
	if !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "the bucket is down") {
		t.Errorf("the failure is not in the log: %q", log)
	}
	if w := c.waiting(); !slices.Equal(w, []string{first}) {
		t.Fatalf("waiting = %v, want the failed file", w)
	}
	if n, _ := c.run(c.store); n != 1 || c.fake.Has(first) {
		t.Fatalf("the next run deleted %d, still there: %v", n, c.fake.Has(first))
	}
}

func TestAFileStillInUseIsKept(t *testing.T) {
	c := newCleanup(t)
	_, _, item := c.item("acme")
	page := c.page("acme")
	_, ai := c.conversation("acme")
	c.sql(`INSERT INTO deleted_files (object_key) VALUES ($1), ($2), ($3)`, item, page, ai)
	c.weekLater()
	n, log := c.run(c.store)
	if n != 0 || !c.fake.Has(item) || !c.fake.Has(page) || !c.fake.Has(ai) {
		t.Fatalf("deleted %d files that are in use, left: %v", n, c.fake.Keys())
	}
	if strings.Count(log, "still in use") != 3 || len(c.waiting()) != 0 {
		t.Errorf("log = %q, waiting = %v", log, c.waiting())
	}
}

func TestAnUploadThatArrivesAfterItsRowIsGoneIsRemoved(t *testing.T) {
	c := newCleanup(t)
	c.want(201, "POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "x"})
	g := c.want(201, "POST", "/api/v2/workspaces/acme/projects/ALUR/work-items/1/attachments", map[string]any{"filename": "a.txt", "content_type": "text/plain", "size": 5})
	key := c.text(`SELECT object_key FROM attachments`)
	c.want(204, "DELETE", "/api/v2/workspaces/acme", map[string]string{"confirm": "Acme"})
	if code := put(t, g, []byte("bytes")); code != 200 || !c.fake.Has(key) {
		t.Fatalf("the late upload = %d", code)
	}
	c.gone(nil, key)
}

// More files than fit in one page of the query, and none of the failing ones holds up the rest.
func TestCleanupGoesThroughEveryPage(t *testing.T) {
	c := newCleanup(t)
	c.manyDue(250)
	n, _ := c.run(c.failing("k001", "k100", "k250"))
	left := c.fake.Keys()
	slices.Sort(left)
	if w := c.waiting(); n != 247 || !slices.Equal(w, []string{"k001", "k100", "k250"}) || !slices.Equal(left, w) {
		t.Fatalf("deleted %d, waiting %v, in the bucket %v", n, w, left)
	}
}

// manyDue puts n files in the bucket, k001 and on, that are due.
func (c *cleanup) manyDue(n int) {
	for i := 1; i <= n; i++ {
		c.fake.Put(fmt.Sprintf("k%03d", i), []byte("x"), "text/plain")
	}
	c.sql(`INSERT INTO deleted_files (object_key) SELECT 'k' || lpad(g::text, 3, '0') FROM generate_series(1, $1::int) g`, n)
	c.weekLater()
}

// Files that can never be deleted come first in every run and must not hold up the others.
func TestFilesThatAlwaysFailDoNotHoldUpTheRest(t *testing.T) {
	c := newCleanup(t)
	c.manyDue(150)
	bad := make([]string, 120)
	for i := range bad {
		bad[i] = fmt.Sprintf("k%03d", i+1)
	}
	n, log := c.run(c.failing(bad...))
	if w := c.waiting(); n != 30 || !slices.Equal(w, bad) {
		t.Fatalf("deleted %d, waiting %v", n, w)
	}
	if strings.Count(log, "level=ERROR") != 2 || !strings.Contains(log, "files=120") {
		t.Errorf("want the first failure and the total in the log, got %q", log)
	}
}

func TestACleanupThatIsCutOffKeepsTheRestAndHasLoggedTheFailure(t *testing.T) {
	c := newCleanup(t)
	c.manyDue(5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var log bytes.Buffer
	tries := 0
	hanging := hookedStore{c.store, func(string) error {
		if tries++; tries == 2 {
			if !strings.Contains(log.String(), "the bucket is down") {
				t.Error("the first failure is not logged at once")
			}
			cancel()
		}
		return errors.New("the bucket is down")
	}}
	n, err := filecleanup.DeleteDue(ctx, c.e.pool, hanging, slog.New(slog.NewTextHandler(&log, nil)))
	if n != 0 || tries != 2 || !errors.Is(err, context.Canceled) || len(c.waiting()) != 5 {
		t.Fatalf("deleted %d after %d tries, %v, %d waiting", n, tries, err, len(c.waiting()))
	}
}

func TestAFileDeletedAgainDuringTheCleanupKeepsItsEntry(t *testing.T) {
	c := newCleanup(t)
	c.manyDue(1)
	c.run(hookedStore{c.store, func(key string) error {
		c.sql(`UPDATE deleted_files SET deleted_at = now() WHERE object_key = $1`, key)
		return nil
	}})
	if w := c.waiting(); len(w) != 1 {
		t.Fatalf("waiting = %v, want the entry that was written again", w)
	}
}
