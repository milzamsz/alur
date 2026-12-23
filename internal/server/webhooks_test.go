package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/notify"
	"alur.work/v2/internal/platform/outbox"
	"alur.work/v2/internal/webhooks"
)

type hit struct {
	event, sig, id string
	body           []byte
}

func TestWebhooks(t *testing.T) {
	busHandlers = func(p *pgxpool.Pool) map[string][]outbox.Handler {
		return webhooks.Merge(notify.Handlers(p), webhooks.Handlers(p, webhooks.Options{AllowPrivate: true}))
	}
	t.Cleanup(func() { busHandlers = nil })
	var mu sync.Mutex
	var hits []hit
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		hits = append(hits, hit{r.Header.Get("X-Alur-Event"), r.Header.Get("X-Alur-Signature"), r.Header.Get("X-Alur-Delivery"), b})
		code := status
		mu.Unlock()
		w.WriteHeader(code)
	}))
	defer srv.Close()
	var e *env
	drained := func() {
		t.Helper()
		eventually(t, "the events to be handled", func() bool {
			var open int
			_ = e.pool.QueryRow(t.Context(), "SELECT count(*) FROM river_job WHERE kind = 'outbox.deliver' AND state NOT IN ('completed', 'discarded', 'cancelled')").Scan(&open)
			return open == 0
		})
	}
	count := func() int { mu.Lock(); defer mu.Unlock(); return len(hits) }

	var login func(string) *person
	var sql func(string, ...any)
	e, login, sql = setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)

	// Admins only.
	for _, c := range []struct{ method, path string }{{"GET", "/webhooks"}, {"POST", "/webhooks"}} {
		if code, _ := bob.do(c.method, base+c.path, map[string]any{"url": srv.URL}, nil); code != 403 {
			t.Errorf("a member %s %s = %d, want 403", c.method, c.path, code)
		}
	}
	for _, bad := range []map[string]any{{}, {"url": "ftp://example.com/x"}, {"url": "https://user:pw@example.com/x"}, {"url": "not a url"}, {"url": srv.URL, "events": []string{"nope"}}} {
		if code, _ := ada.do("POST", base+"/webhooks", bad, nil); code != 422 {
			t.Errorf("%v = %d, want 422", bad, code)
		}
	}
	code, wh := ada.do("POST", base+"/webhooks", map[string]any{"url": srv.URL, "events": []string{"work_item.created"}}, nil)
	secret, _ := wh["secret"].(string)
	if code != 201 || !strings.HasPrefix(secret, "whsec_") {
		t.Fatalf("create = %d %v", code, wh)
	}
	id := wh["id"].(string)
	_, l := ada.do("GET", base+"/webhooks", nil, nil)
	item := l["items"].([]any)[0].(map[string]any)
	if item["secret"] != nil || len(l["events"].([]any)) < 10 {
		t.Errorf("the list shows the secret or lacks the events: %v", l)
	}

	// An event it asked for arrives, signed; one it did not ask for does not.
	_, made := ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": "first"}, nil)
	eventually(t, "the first delivery", func() bool { return count() >= 1 })
	mu.Lock()
	first := hits[0]
	mu.Unlock()
	var payload struct {
		Type string          `json:"type"`
		Data json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(first.body, &payload)
	if first.event != "work_item.created" || payload.Type != "work_item.created" || first.sig != webhooks.Sign(secret, first.body) || first.id == "" || !strings.Contains(string(payload.Data), made["id"].(string)) {
		t.Errorf("delivery: %+v", first)
	}
	ada.do("POST", base+"/projects/A/work-items/1/comments", map[string]any{"body": "hello"}, nil)
	ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": "second"}, nil)
	eventually(t, "the second delivery", func() bool { return count() >= 2 })
	mu.Lock()
	for _, h := range hits {
		if h.event != "work_item.created" {
			t.Errorf("an event it did not ask for arrived: %s", h.event)
		}
	}
	mu.Unlock()

	// Off means nothing is sent; on again, it is. An empty list of events means all of them.
	ada.do("PATCH", base+"/webhooks/"+id, map[string]any{"active": false}, nil)
	_, off := ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": "while off"}, nil)
	drained()
	ada.do("PATCH", base+"/webhooks/"+id, map[string]any{"active": true, "events": []string{}}, nil)
	before := count()
	ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": "after on"}, nil)
	eventually(t, "a delivery after turning it on", func() bool { return count() > before })
	mu.Lock()
	for _, h := range hits {
		if strings.Contains(string(h.body), off["id"].(string)) {
			t.Error("a webhook that was off was sent an event")
		}
	}
	mu.Unlock()

	// How it went is recorded, failures included.
	mu.Lock()
	status = 500
	mu.Unlock()
	code, d := ada.do("POST", base+"/webhooks/"+id+"/test", nil, nil)
	if code != 200 || d["ok"] != false || d["event"] != "ping" || d["status_code"] != float64(500) || !strings.Contains(d["error"].(string), "500") {
		t.Errorf("a failing ping = %d %v", code, d)
	}
	mu.Lock()
	status = 200
	mu.Unlock()
	if _, d := ada.do("POST", base+"/webhooks/"+id+"/test", nil, nil); d["ok"] != true {
		t.Errorf("a ping = %v", d)
	}
	_, dl := ada.do("GET", base+"/webhooks/"+id+"/deliveries", nil, nil)
	items := dl["items"].([]any)
	if len(items) < 4 || items[0].(map[string]any)["ok"] != true || items[1].(map[string]any)["ok"] != false {
		t.Errorf("deliveries: %v", items)
	}
	if code, _ := bob.do("GET", base+"/webhooks/"+id+"/deliveries", nil, nil); code != 403 {
		t.Errorf("a member reads deliveries = %d", code)
	}

	// A Slack webhook gets one line of text, markup escaped, and no event body.
	if code, _ := ada.do("POST", base+"/webhooks", map[string]any{"url": srv.URL, "format": "teams"}, nil); code != 422 {
		t.Errorf("a format that is not one = %d, want 422", code)
	}
	code, sl := ada.do("POST", base+"/webhooks", map[string]any{"url": srv.URL, "format": "slack", "events": []string{"work_item.created"}}, nil)
	if code != 201 || sl["format"] != "slack" {
		t.Fatalf("slack webhook = %d %v", code, sl)
	}
	ada.do("PATCH", base+"/webhooks/"+id, map[string]any{"active": false}, nil)
	mu.Lock()
	hits = nil
	mu.Unlock()
	ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": "Fix <b>bold</b> & more"}, nil)
	eventually(t, "the slack delivery", func() bool { return count() >= 1 })
	mu.Lock()
	var line struct{ Text string }
	_ = json.Unmarshal(hits[0].body, &line)
	mu.Unlock()
	if !strings.Contains(line.Text, "[Acme]") || !strings.Contains(line.Text, "*A-") || !strings.Contains(line.Text, "Fix &lt;b&gt;bold&lt;/b&gt; &amp; more") || !strings.HasSuffix(line.Text, "was created") {
		t.Errorf("slack text: %q", line.Text)
	}
	if code, d := ada.do("POST", base+"/webhooks/"+sl["id"].(string)+"/test", nil, nil); code != 200 || d["ok"] != true {
		t.Errorf("slack ping = %d %v", code, d)
	}
	if code, w := ada.do("PATCH", base+"/webhooks/"+sl["id"].(string), map[string]any{"format": "json"}, nil); code != 200 || w["format"] != "json" {
		t.Errorf("change the format = %d %v", code, w)
	}
	ada.do("DELETE", base+"/webhooks/"+sl["id"].(string), nil, nil)

	// Gone.
	if code, _ := ada.do("DELETE", base+"/webhooks/"+id, nil, nil); code != 204 {
		t.Errorf("delete = %d", code)
	}
	if code, _ := ada.do("POST", base+"/webhooks/"+id+"/test", nil, nil); code != 404 {
		t.Errorf("ping after delete = %d", code)
	}
	n := count()
	ada.do("POST", base+"/projects/A/work-items", map[string]any{"title": "after delete"}, nil)
	drained()
	if count() != n {
		t.Error("a deleted webhook was sent an event")
	}
}
