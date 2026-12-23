package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/ai"
	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/config"
	"alur.work/v2/internal/platform/metrics"
	"alur.work/v2/internal/platform/outbox"
	"alur.work/v2/internal/platform/testdb"
	"alur.work/v2/internal/realtime"
	"alur.work/v2/internal/server"
)

type mailbox struct {
	mu      sync.Mutex
	links   map[string]string
	invites map[string]string
}

func (m *mailbox) SendMagicLink(_ context.Context, email, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.links[email] = link[strings.LastIndex(link, "/")+1:]
	return nil
}

func (m *mailbox) SendInvitation(_ context.Context, email, workspace, inviter, link string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.invites[email] = link[strings.LastIndex(link, "/")+1:]
	return nil
}

type env struct {
	auth    *auth.Service
	pool    *pgxpool.Pool
	t       *testing.T
	srv     *httptest.Server
	mail    *mailbox
	handler http.Handler
	reg     *metrics.Registry
}

type person struct {
	e      *env
	client *http.Client
	email  string
	token  string
	csrf   string // the anti-forgery token of the cookie session, fetched on first use
}

// testRateLimits is what the test server limits to. Most tests make far more requests than a person would,
// so limiting is off; the rate limit tests set it for their own server.
var testRateLimits = config.RateLimits{Off: true}

// testClientIPHeader is where the test server looks for the caller's address.
var testClientIPHeader = "remote"

// busHandlers is set by a test that needs the outbox to deliver events; nil leaves the workers off.
var busHandlers func(*pgxpool.Pool) map[string][]outbox.Handler

// testAI is set by a test that needs the assistant on, with a model of its own.
var testAI ai.Provider

// configure lets a test adjust the server's configuration before it starts; nil leaves it alone.
var configure func(*config.Config)

// streamTuning shortens the timings and limits of the live update stream for a test; nil leaves them alone.
var streamTuning func(*realtime.Hub, *realtime.Streams)

var webFiles = fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}, "_app/x.js": {Data: []byte("x")}}

func setup(t *testing.T) (*env, func(string) *person, func(string, ...any)) {
	t.Helper()
	pool := testdb.New(t)
	mail := &mailbox{links: map[string]string{}, invites: map[string]string{}}
	cfg := config.Config{Env: config.EnvTest, BaseURL: "http://app.test", ClientIPHeader: testClientIPHeader, RateLimits: testRateLimits}
	if configure != nil {
		configure(&cfg)
	}
	authSvc := &auth.Service{Pool: pool, Mailer: mail, BaseURL: cfg.BaseURL}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := outbox.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	var handlers map[string][]outbox.Handler
	if busHandlers != nil {
		handlers = busHandlers(pool)
	}
	bus, err := outbox.New(pool, handlers, log)
	if err != nil {
		t.Fatal(err)
	}
	if handlers != nil { // a test that needs events delivered runs the workers too
		if err := bus.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = bus.Stop(context.Background()) })
	}
	reg := metrics.NewRegistry()
	live, stopLive := context.WithCancel(context.Background())
	t.Cleanup(stopLive)
	h := server.New(cfg, pool, authSvc, mail, bus, webFiles, log, reg, server.WithContext(live), server.WithStreamTuning(streamTuning), server.WithAI(testAI))
	srv := httptest.NewServer(contract(t, h))
	t.Cleanup(srv.Close)
	e := &env{t: t, srv: srv, mail: mail, pool: pool, auth: authSvc, handler: h, reg: reg}
	login := func(email string) *person {
		jar, _ := cookiejar.New(nil)
		p := &person{e: e, client: &http.Client{Jar: jar}, email: email}
		if code, _ := p.do("POST", "/api/v2/auth/magic-link", map[string]string{"email": email}, nil); code != 202 {
			t.Fatalf("request link: %d", code)
		}
		e.mail.mu.Lock()
		tok := e.mail.links[email]
		e.mail.mu.Unlock()
		if code, _ := p.do("POST", "/api/v2/auth/magic-link/consume", map[string]string{"token": tok}, nil); code != 204 {
			t.Fatalf("consume link: %d", code)
		}
		return p
	}
	sql := func(q string, args ...any) {
		if _, err := pool.Exec(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	return e, login, sql
}

func (p *person) do(method, path string, body any, headers map[string]string) (int, map[string]any) {
	p.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, p.e.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	} else if method != "GET" && method != "HEAD" {
		// What the signed-in app does: send the session's anti-forgery token on every change.
		if tok := p.csrfToken(); tok != "" {
			req.Header.Set("X-CSRF-Token", tok)
		}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := p.client.Do(req)
	if err != nil {
		p.e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

// csrfToken reads the token from /me, as the web app does after sign-in. A person who is not
// signed in has none.
func (p *person) csrfToken() string {
	if p.csrf != "" {
		return p.csrf
	}
	res, err := p.client.Get(p.e.srv.URL + "/api/v2/me")
	if err != nil {
		p.e.t.Fatal(err)
	}
	defer res.Body.Close()
	var me struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(res.Body).Decode(&me)
	p.csrf = me.CSRFToken
	return p.csrf
}

func (p *person) id() string {
	_, me := p.do("GET", "/api/v2/me", nil, nil)
	return me["id"].(string)
}

func errCode(m map[string]any) string {
	e, _ := m["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func TestSignInAndWorkspaceIsolation(t *testing.T) {
	_, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")

	if code, _ := (&person{e: ada.e, client: http.DefaultClient}).do("GET", "/api/v2/me", nil, nil); code != 401 {
		t.Fatalf("anonymous /me = %d", code)
	}
	if code, _ := ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil); code != 201 {
		t.Fatalf("create workspace = %d", code)
	}
	if code, _ := ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Again"}, nil); code != 409 {
		t.Fatalf("duplicate workspace = %d", code)
	}
	code, body := bob.do("GET", "/api/v2/workspaces/acme/projects", nil, nil)
	if code != 404 || errCode(body) != "not_found" {
		t.Fatalf("non-member must get not_found, got %d %v", code, body)
	}
}

func TestProjectLifecycleAndAliases(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme/projects"

	code, p := ada.do("POST", base, map[string]any{"identifier": "alur", "name": "Alur"}, nil)
	if code != 201 || p["identifier"] != "ALUR" || p["role"] != "admin" {
		t.Fatalf("create = %d %v", code, p)
	}
	if code, b := ada.do("POST", base, map[string]any{"identifier": "ALUR", "name": "Dup"}, nil); code != 409 {
		t.Fatalf("duplicate code = %d %v", code, b)
	}
	if code, _ := ada.do("POST", base, map[string]any{"identifier": "bad code!", "name": "x"}, nil); code != 422 {
		t.Fatalf("invalid code = %d", code)
	}

	// ALUR-31: rename the code. The old one still resolves and cannot be taken.
	if code, b := ada.do("PUT", base+"/ALUR/identifier", map[string]any{"identifier": "AL"}, nil); code != 200 || b["identifier"] != "AL" {
		t.Fatalf("change code = %d %v", code, b)
	}
	if code, b := ada.do("GET", base+"/ALUR", nil, nil); code != 200 || b["identifier"] != "AL" {
		t.Fatalf("old code must resolve: %d %v", code, b)
	}
	if code, _ := ada.do("POST", base, map[string]any{"identifier": "ALUR", "name": "Reuse"}, nil); code != 409 {
		t.Fatalf("an old code must not be reusable, got %d", code)
	}

	// ALUR-12/13: features on and off, and renamed.
	code, b := ada.do("PATCH", base+"/AL", map[string]any{"features": map[string]bool{"cycles": true}, "feature_labels": map[string]string{"cycles": "Sprint"}}, nil)
	feats, _ := b["features"].(map[string]any)
	labels, _ := b["feature_labels"].(map[string]any)
	if code != 200 || feats["cycles"] != true || feats["pages"] != true || labels["cycles"] != "Sprint" {
		t.Fatalf("features = %d %v", code, b)
	}
	if code, _ := ada.do("PATCH", base+"/AL", map[string]any{"features": map[string]bool{"teleport": true}}, nil); code != 422 {
		t.Fatalf("unknown feature = %d", code)
	}

	ada.do("POST", base+"/AL/archive", nil, nil)
	_, list := ada.do("GET", base, nil, nil)
	if n := len(list["items"].([]any)); n != 0 {
		t.Fatalf("archived project listed: %d", n)
	}
	_, list = ada.do("GET", base+"?archived=true", nil, nil)
	if n := len(list["items"].([]any)); n != 1 {
		t.Fatalf("archived list = %d", n)
	}
}

func TestPrivateProjectsGuestsAndRoles(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme/projects"
	ada.do("POST", base, map[string]any{"identifier": "PUB", "name": "Public"}, nil)
	ada.do("POST", base, map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)

	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())

	count := func(p *person) int { _, l := p.do("GET", base, nil, nil); return len(l["items"].([]any)) }
	if n := count(bob); n != 1 {
		t.Fatalf("member sees %d projects, want 1 (public only)", n)
	}
	if n := count(gus); n != 0 {
		t.Fatalf("guest sees %d projects, want 0", n)
	}
	if code, _ := bob.do("GET", base+"/SEC", nil, nil); code != 404 {
		t.Fatalf("private project must look absent to a member, got %d", code)
	}
	if code, _ := gus.do("GET", base+"/PUB", nil, nil); code != 404 {
		t.Fatalf("a guest must not see a public project without a grant, got %d", code)
	}
	if code, _ := bob.do("PATCH", base+"/PUB", map[string]any{"name": "Hacked"}, nil); code != 403 {
		t.Fatalf("a plain member must not change settings, got %d", code)
	}
	if code, _ := gus.do("POST", base, map[string]any{"identifier": "G", "name": "G"}, nil); code != 403 {
		t.Fatalf("a guest must not create projects, got %d", code)
	}

	// ALUR-18: share one project with a guest as viewer.
	if code, _ := ada.do("PUT", base+"/SEC/members/"+gus.id(), map[string]any{"role": "viewer"}, nil); code != 204 {
		t.Fatalf("grant = %d", code)
	}
	if code, b := gus.do("GET", base+"/SEC", nil, nil); code != 200 || b["role"] != "viewer" {
		t.Fatalf("guest viewer = %d %v", code, b)
	}
	if n := count(gus); n != 1 {
		t.Fatalf("guest sees %d projects after the grant, want 1", n)
	}
	if code, _ := gus.do("PATCH", base+"/SEC", map[string]any{"name": "x"}, nil); code != 403 {
		t.Fatalf("a viewer must not edit, got %d", code)
	}
	if code, _ := gus.do("PUT", base+"/SEC/members/"+gus.id(), map[string]any{"role": "admin"}, nil); code != 403 {
		t.Fatalf("a guest must not promote themselves, got %d", code)
	}
	// A grant to someone outside the workspace is refused.
	out := login("eve@example.com")
	if code, _ := ada.do("PUT", base+"/SEC/members/"+out.id(), map[string]any{"role": "viewer"}, nil); code != 422 {
		t.Fatalf("grant outside the workspace = %d", code)
	}
}

func TestCrossWorkspaceAccessIsRefused(t *testing.T) {
	_, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	bob.do("POST", "/api/v2/workspaces", map[string]string{"slug": "beta", "name": "Beta"}, nil)
	_, p := ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	id := p["id"].(string)
	// Bob is an owner of beta; Acme's project id must not resolve through beta.
	if code, _ := bob.do("GET", "/api/v2/workspaces/beta/projects/"+id, nil, nil); code != 404 {
		t.Fatalf("cross-workspace read = %d", code)
	}
	if code, _ := bob.do("PATCH", "/api/v2/workspaces/beta/projects/"+id, map[string]any{"name": "x"}, nil); code != 404 {
		t.Fatalf("cross-workspace write = %d", code)
	}
}

func TestCSRFAndErrorEnvelope(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	code, b := ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, map[string]string{"Origin": "http://evil.test"})
	if code != 403 || errCode(b) != "forbidden" {
		t.Fatalf("cross-origin = %d %v", code, b)
	}
	code, b = ada.do("GET", "/api/v2/nope", nil, nil)
	if code != 404 || errCode(b) != "not_found" {
		t.Fatalf("unknown route = %d %v", code, b)
	}
}

func TestProjectEventsFollowTheTransaction(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme/projects"
	count := func(typ string) int {
		var n int
		if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox_events WHERE event_type = $1`, typ).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ada.do("POST", base, map[string]any{"identifier": "A", "name": "A"}, nil)
	if n := count("project.created"); n != 1 {
		t.Fatalf("project.created events = %d, want 1", n)
	}
	// A refused create (duplicate code) must leave no event behind.
	if code, _ := ada.do("POST", base, map[string]any{"identifier": "A", "name": "Dup"}, nil); code != 409 {
		t.Fatalf("duplicate = %d", code)
	}
	if n := count("project.created"); n != 1 {
		t.Fatalf("a refused create left an event: %d", n)
	}
	ada.do("PATCH", base+"/A", map[string]any{"name": "Renamed"}, nil)
	ada.do("PUT", base+"/A/identifier", map[string]any{"identifier": "B"}, nil)
	ada.do("POST", base+"/B/archive", nil, nil)
	if n := count("project.updated"); n != 3 {
		t.Fatalf("project.updated events = %d, want 3", n)
	}
	var jobs int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM river_job WHERE kind = 'outbox.deliver'`).Scan(&jobs)
	if jobs != 4 {
		t.Fatalf("delivery jobs = %d, want one per event (4)", jobs)
	}
}

func TestStatesAreListedInOrderAndHiddenWithTheProject(t *testing.T) {
	_, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	code, l := ada.do("GET", "/api/v2/workspaces/acme/projects/A/states", nil, nil)
	items, _ := l["items"].([]any)
	if code != 200 || len(items) != 5 || items[0].(map[string]any)["name"] != "Backlog" || items[0].(map[string]any)["is_default"] != true {
		t.Fatalf("states = %d %v", code, l)
	}
	if code, _ := bob.do("GET", "/api/v2/workspaces/acme/projects/A/states", nil, nil); code != 404 {
		t.Fatalf("a stranger = %d", code)
	}
}

func TestServesTheAppAndKeepsAPIErrorsAsJSON(t *testing.T) {
	e, _, _ := setup(t)
	get := func(path string) (int, string, string) {
		res, err := http.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Type"), string(b)
	}
	if code, _, body := get("/app/acme/projects"); code != 200 || !strings.Contains(body, "app") {
		t.Fatalf("a page path must serve index.html: %d %q", code, body)
	}
	if code, _, body := get("/_app/x.js"); code != 200 || body != "x" {
		t.Fatalf("a real file = %d %q", code, body)
	}
	// A missing asset is a 404, never index.html served in place of a script or an image.
	for _, gone := range []string{"/_app/immutable/gone.js", "/logo.png", "/.gitkeep"} {
		if code, _, body := get(gone); code != 404 || strings.Contains(body, "<html>") {
			t.Fatalf("%s must be 404 and not the app shell: %d %q", gone, code, body)
		}
	}
	code, ct, body := get("/api/v2/nope")
	if code != 404 || !strings.HasPrefix(ct, "application/json") || !strings.Contains(body, "not_found") {
		t.Fatalf("an unknown API path must stay JSON: %d %s %q", code, ct, body)
	}
}

var jsonMarshal = json.Marshal

func nil2(p *person) *env { return p.e }

func TestReadyzReportsDatabaseState(t *testing.T) {
	e, _, _ := setup(t)
	get := func(path string) (int, string) {
		res, err := http.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := get("/readyz"); code != 200 || body != "ok" {
		t.Fatalf("ready server: %d %q", code, body)
	}
	e.pool.Close() // the database is gone: still alive, no longer ready
	if code, body := get("/readyz"); code != 503 || strings.Contains(body, "pool") || strings.Contains(body, "closed") {
		t.Fatalf("a server without a database must be 503 and say nothing more: %d %q", code, body)
	}
	if code, _ := get("/healthz"); code != 503 {
		t.Fatalf("healthz also needs the database: %d", code)
	}
}
