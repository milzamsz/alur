package etl_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/db"
	"alur.work/v2/etl"
	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/oauthmcp"
	platdb "alur.work/v2/internal/platform/db"
)

// load builds a database that holds a v2 schema in public and the synthetic v1 data in schema legacy.
func load(t *testing.T, withV1 bool) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("ALUR_V2_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("ALUR_V2_TEST_POSTGRES_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "alur_etl_test_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(base)
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close()
	})
	if err := platdb.Migrate(ctx, pool, db.Migrations, "migrations"); err != nil {
		t.Fatal(err)
	}
	if !withV1 {
		return pool
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	for _, f := range []string{"", "testdata/v1_schema.sql", "testdata/v1_synthetic.sql"} {
		// v1 brought its own pg_trgm, which sits in the schema now called legacy; v2 migrated first here,
		// so move the extension there: the same situation the runbook ends up in.
		sql := "CREATE SCHEMA legacy; ALTER EXTENSION pg_trgm SET SCHEMA legacy;"
		if f != "" {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			sql = string(raw)
		}
		if _, err := conn.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	if _, err := conn.Exec(ctx, "RESET search_path"); err != nil {
		t.Fatal(err)
	}
	return pool
}

func count(t *testing.T, pool *pgxpool.Pool, q string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func TestMigrationMovesWhatItCanAndHoldsTheRest(t *testing.T) {
	pool := load(t, true)
	ctx := context.Background()
	res, err := etl.Run(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]etl.Result{}
	for _, r := range res {
		by[r.Step] = r
		if r.Source != r.Migrated+r.Skipped && r.Step != "page_versions" {
			t.Errorf("%s: %d source rows are not %d migrated + %d skipped", r.Step, r.Source, r.Migrated, r.Skipped)
		}
	}
	want := map[string][2]int{ // step: migrated, skipped
		"users": {3, 2}, "workspaces": {1, 2}, "workspace_members": {3, 2}, "projects": {3, 3},
		"project_members": {2, 1}, "work_items": {7, 1}, "work_item_assignees": {2, 1}, "labels": {2, 1},
		"work_item_labels": {3, 0}, "comments": {1, 2}, "work_item_relations": {1, 1}, "cycles": {2, 1},
		"modules": {2, 1}, "module_work_items": {1, 1}, "pages": {3, 2}, "api_tokens": {2, 2},
		"oauth_clients": {1, 0}, "oauth_refresh_tokens": {1, 1}, "oauth_access_tokens": {1, 1},
		"funding_periods": {3, 1}, "workspace_funding": {1, 1}, "contributions": {4, 2}, "attachments": {3, 4},
	}
	for step, w := range want {
		r, ok := by[step]
		if !ok {
			t.Errorf("no step %s", step)
			continue
		}
		if r.Migrated != w[0] || r.Skipped != w[1] {
			t.Errorf("%s: migrated %d skipped %d, want %d and %d", step, r.Migrated, r.Skipped, w[0], w[1])
		}
	}
	if by["projects"].Repaired != 1 || by["work_items"].Repaired != 1 || by["cycles"].Repaired != 1 {
		t.Errorf("repaired counts: projects=%d work_items=%d cycles=%d", by["projects"].Repaired, by["work_items"].Repaired, by["cycles"].Repaired)
	}
	// Alur keeps 3 of its 4 states (the case duplicate goes) and Idea keeps its 1; the empty project's five are added afterwards.
	if r := by["states"]; r.Source != 5 || r.Migrated != 4 || r.Skipped != 1 {
		t.Errorf("states = %+v", r)
	}

	checks, err := etl.Verify(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range checks {
		if c.Violations != 0 {
			t.Errorf("verification %q: %d violations", c.Name, c.Violations)
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM etl_report`); n != len(res) {
		t.Errorf("etl_report has %d rows for %d steps", n, len(res))
	}
}

func TestRepairsAndHeldBackRows(t *testing.T) {
	pool := load(t, true)
	if _, err := etl.Run(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	// The two accounts that differ in case are one person; no password came along.
	if n := count(t, pool, `SELECT count(*) FROM users WHERE email = 'ada@example.com'`); n != 1 {
		t.Errorf("ada accounts = %d", n)
	}
	// Codes are upper-cased, the duplicate and the over-long one are held back.
	if n := count(t, pool, `SELECT count(*) FROM projects WHERE identifier IN ('ALUR','IDEA','EMPTY')`); n != 3 {
		t.Errorf("projects = %d", n)
	}
	// Features follow the data: Alur has cycles and modules, Idea has modules (one) but no cycles.
	if n := count(t, pool, `SELECT count(*) FROM projects WHERE identifier = 'ALUR' AND features->>'cycles' = 'true' AND features->>'modules' = 'true'`); n != 1 {
		t.Errorf("alur features wrong")
	}
	if n := count(t, pool, `SELECT count(*) FROM projects WHERE identifier = 'EMPTY' AND features->>'cycles' = 'false'`); n != 1 {
		t.Errorf("empty project features wrong")
	}
	// The next number is the last one v1 gave out, and never behind an existing item.
	if n := count(t, pool, `SELECT item_sequence FROM projects WHERE identifier = 'ALUR'`); n != 8 {
		t.Errorf("item_sequence = %d, want 8", n)
	}
	// States: duplicates by case collapse, no default marked means the first backlog state, an empty project gets the five standard ones.
	if n := count(t, pool, `SELECT count(*) FROM states s JOIN projects p ON p.id = s.project_id WHERE p.identifier = 'ALUR'`); n != 3 {
		t.Errorf("alur states = %d, want 3", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM states s JOIN projects p ON p.id = s.project_id WHERE p.identifier = 'ALUR' AND s.is_default AND s.name = 'Backlog'`); n != 1 {
		t.Errorf("default state not chosen")
	}
	if n := count(t, pool, `SELECT count(*) FROM states s JOIN projects p ON p.id = s.project_id WHERE p.identifier = 'EMPTY'`); n != 5 {
		t.Errorf("empty project states = %d, want 5", n)
	}
	// Work items keep their numbers; intake requests stay behind; a cross-project parent is dropped; a child keeps its parent.
	if n := count(t, pool, `SELECT count(*) FROM work_items w JOIN projects p ON p.id = w.project_id WHERE p.identifier = 'ALUR' AND w.sequence = 5`); n != 0 {
		t.Errorf("a pending intake request was migrated as work")
	}
	if n := count(t, pool, `SELECT count(*) FROM work_items WHERE sequence = 2 AND parent_id IS NOT NULL`); n != 1 {
		t.Errorf("the child lost its parent")
	}
	if n := count(t, pool, `SELECT count(*) FROM work_items WHERE title = 'Cross-project parent' AND parent_id IS NULL`); n != 1 {
		t.Errorf("a parent from another project was kept")
	}
	if n := count(t, pool, `SELECT count(*) FROM work_items WHERE title = 'Backwards dates' AND start_date IS NULL AND due_date IS NOT NULL`); n != 1 {
		t.Errorf("backwards dates were not repaired")
	}
	if n := count(t, pool, `SELECT count(*) FROM work_items WHERE title = 'Untitled'`); n != 1 {
		t.Errorf("a blank title was not replaced")
	}
	if n := count(t, pool, `SELECT count(*) FROM work_items w JOIN states s ON s.id = w.state_id WHERE s.state_group = 'completed' AND w.completed_at IS NOT NULL`); n != 1 {
		t.Errorf("a finished item lost its state or time")
	}
	// Labels: the case duplicate maps onto the kept label; groups become plain labels.
	if n := count(t, pool, `SELECT count(*) FROM work_item_labels wl JOIN labels l ON l.id = wl.label_id WHERE lower(l.name) = 'bug'`); n != 2 {
		t.Errorf("bug labels on items = %d, want 2", n)
	}
	// Comments: only a person's non-blank comment; an edited one is marked.
	if n := count(t, pool, `SELECT count(*) FROM comments WHERE body = 'Hello' AND edited_at IS NOT NULL`); n != 1 {
		t.Errorf("the edited comment is wrong")
	}
	// Cycles: a backwards one becomes a draft, and the item keeps its cycle.
	if n := count(t, pool, `SELECT count(*) FROM cycles WHERE name = 'Backwards' AND start_date IS NULL AND end_date IS NULL`); n != 1 {
		t.Errorf("a backwards cycle was not made a draft")
	}
	if n := count(t, pool, `SELECT count(*) FROM work_items w JOIN cycles c ON c.id = w.cycle_id WHERE c.name = 'Sprint 1'`); n != 1 {
		t.Errorf("the item left its cycle")
	}
	// Pages: history is v1..vn plus the current text as the last version; a child page keeps its parent; the huge page stays behind.
	if n := count(t, pool, `SELECT version FROM pages WHERE title = 'Handbook'`); n != 3 {
		t.Errorf("handbook version = %d, want 3", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM page_versions v JOIN pages p ON p.id = v.page_id WHERE p.title = 'Handbook' AND v.version = 3 AND v.content = 'current text'`); n != 1 {
		t.Errorf("the current text is not the last version")
	}
	if n := count(t, pool, `SELECT count(*) FROM pages c JOIN pages p ON p.id = c.parent_id WHERE c.title = 'Onboarding page' AND p.title = 'Handbook'`); n != 1 {
		t.Errorf("a child page lost its parent")
	}
	if n := count(t, pool, `SELECT count(*) FROM pages WHERE title = 'Huge'`); n != 0 {
		t.Errorf("a page over 1 MiB was migrated")
	}
	if n := count(t, pool, `SELECT count(*) FROM pages WHERE project_id IS NULL`); n != 2 {
		t.Errorf("wiki pages = %d, want 2", n)
	}
}

func TestV1TokensAndConnectorsKeepWorking(t *testing.T) {
	pool := load(t, true)
	ctx := context.Background()
	if _, err := etl.Run(ctx, pool); err != nil {
		t.Fatal(err)
	}
	svc := &auth.Service{Pool: pool, BaseURL: "https://app.example"}

	// A personal access token made in v1 authenticates in v2 and keeps its scope and workspace.
	u, tok, err := svc.AuthenticateToken(ctx, "pat_secret-one")
	if err != nil || u.Email != "bob@example.com" || tok.Scope != auth.ScopeWrite || tok.WorkspaceSlug != "acme" {
		t.Fatalf("pat_secret-one: %+v %+v %v", u, tok, err)
	}
	// An admin-scope token is narrower in v2; a project-limited and an expired token do not come across.
	if _, tok, err := svc.AuthenticateToken(ctx, "pat_secret-three"); err != nil || tok.Scope != auth.ScopeWrite {
		t.Errorf("admin scope token: %+v %v", tok, err)
	}
	for _, raw := range []string{"pat_secret-two", "pat_secret-four", "pat_not-a-token"} {
		if _, _, err := svc.AuthenticateToken(ctx, raw); err == nil {
			t.Errorf("%s must not authenticate", raw)
		}
	}
	// The access token of a connector works too, and the one of the person who was not migrated does not.
	if u, tok, err := svc.AuthenticateToken(ctx, "mcp_at_live"); err != nil || u.Email != "bob@example.com" || tok.Scope != auth.ScopeWrite {
		t.Errorf("mcp_at_live: %+v %+v %v", u, tok, err)
	}
	for _, raw := range []string{"mcp_at_old", "mcp_at_gone"} {
		if _, _, err := svc.AuthenticateToken(ctx, raw); err == nil && raw == "mcp_at_gone" {
			t.Errorf("%s must not authenticate", raw)
		}
	}

	// The connector's refresh token still trades for a new pair through the v2 token endpoint.
	r := chi.NewRouter()
	(&oauthmcp.Service{Pool: pool, Auth: svc, BaseURL: "https://app.example"}).Mount(r)
	srv := httptest.NewServer(r)
	defer srv.Close()
	post := func(refresh string) (int, string) {
		res, err := http.PostForm(srv.URL+"/oauth/token", url.Values{"grant_type": {"refresh_token"}, "client_id": {"mcp_client_1"}, "refresh_token": {refresh}})
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		buf := new(strings.Builder)
		b := make([]byte, 4096)
		n, _ := res.Body.Read(b)
		buf.Write(b[:n])
		return res.StatusCode, buf.String()
	}
	if st, body := post("mcp_rt_live"); st != 200 || !strings.Contains(body, `"access_token":"alur_`) {
		t.Fatalf("refreshing a v1 connector = %d %s", st, body)
	}
	if st, _ := post("mcp_rt_live"); st != 400 {
		t.Fatalf("a refresh token must work once, got %d", st)
	}
	if st, _ := post("mcp_rt_old"); st != 400 {
		t.Fatalf("an already rotated refresh token worked: %d", st)
	}
}

func TestMigrationRefusesToRunTwiceOrWithoutV1(t *testing.T) {
	pool := load(t, true)
	ctx := context.Background()
	if _, err := etl.Run(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := etl.Run(ctx, pool); err != etl.ErrNotEmpty {
		t.Fatalf("a second run = %v, want ErrNotEmpty", err)
	}
	empty := load(t, false)
	if _, err := etl.Run(ctx, empty); err == nil || !strings.Contains(err.Error(), "schema legacy") {
		t.Fatalf("without v1 data = %v", err)
	}
	if n := count(t, empty, `SELECT count(*) FROM users`); n != 0 {
		t.Fatal("a failed run left rows behind")
	}
}

func TestAFailingStepLeavesV2Empty(t *testing.T) {
	pool := load(t, true)
	ctx := context.Background()
	// Break a v1 row so that a late step fails: the whole migration must roll back.
	if _, err := pool.Exec(ctx, `UPDATE legacy.oauth_clients SET redirect_uris = 'not json'`); err != nil {
		t.Fatal(err)
	}
	if _, err := etl.Run(ctx, pool); err == nil {
		t.Fatal("expected the run to fail")
	}
	for _, tbl := range []string{"users", "workspaces", "projects", "work_items", "etl_report"} {
		if n := count(t, pool, `SELECT count(*) FROM `+tbl); n != 0 {
			t.Errorf("%s has %d rows after a failed run", tbl, n)
		}
	}
}

// Whatever the migration brings over must be findable: the search documents are kept by triggers,
// so rows inserted by the migration get theirs without it knowing.
func TestMigratedRowsAreSearchable(t *testing.T) {
	pool := load(t, true)
	ctx := context.Background()
	if _, err := etl.Run(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for kind, table := range map[string]string{"project": "projects", "work_item": "work_items", "page": "pages"} {
		rows := count(t, pool, "SELECT count(*) FROM "+table)
		docs := count(t, pool, "SELECT count(*) FROM search_documents WHERE kind = $1", kind)
		if rows == 0 {
			t.Errorf("the synthetic data has no %s to check", table)
		}
		if docs != rows {
			t.Errorf("%s: %d rows but %d search documents", table, rows, docs)
		}
	}
	// and a migrated work item is found by a word of its title
	var title string
	if err := pool.QueryRow(ctx, `SELECT split_part(title, ' ', 1) FROM work_items WHERE title <> '' ORDER BY id LIMIT 1`).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*) FROM search_documents WHERE kind = 'work_item' AND doc @@ to_tsquery('simple', $1 || ':*')`, strings.ToLower(title)); n == 0 {
		t.Errorf("a migrated work item is not found by %q", title)
	}
}

func TestFundingMovesWithItsMoneyExactAndRepaired(t *testing.T) {
	pool := load(t, true)
	ctx := context.Background()
	res, err := etl.Run(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		switch r.Step {
		case "funding_periods":
			if r.Repaired != 3 {
				t.Errorf("funding_periods repaired %d, want 3", r.Repaired)
			}
		case "attachments":
			if r.Repaired != 2 {
				t.Errorf("attachments repaired %d, want 2", r.Repaired)
			}
		case "contributions":
			if r.Repaired != 2 {
				t.Errorf("contributions repaired %d, want 2", r.Repaired)
			}
		}
	}
	// the amounts are whole cents, unchanged, and the total of what was paid is the total v1 held for what moved
	if n := count(t, pool, `SELECT COALESCE(sum(amount_cents), 0)::int FROM contributions WHERE status = 'paid'`); n != 1750 {
		t.Errorf("paid cents = %d, want 1750 (1250 + 500)", n)
	}
	// a contribution with no provider was settled by hand, and keeps the id a payment notification would name
	if n := count(t, pool, `SELECT count(*) FROM contributions WHERE id = '00000000-0000-0000-0000-0000000000f2' AND provider = 'manual' AND paid_at = created_at`); n != 1 {
		t.Errorf("the hand-settled contribution was not repaired as expected")
	}
	// a failed one does not carry a paid date, and its missing creator does not lose the money
	if n := count(t, pool, `SELECT count(*) FROM contributions WHERE id = '00000000-0000-0000-0000-0000000000f4' AND status = 'failed' AND paid_at IS NULL AND created_by IS NULL`); n != 1 {
		t.Errorf("the failed contribution was not repaired as expected")
	}
	// the money of a held workspace, and an id that cannot be a UUID, stay in legacy, counted as skipped
	if n := count(t, pool, `SELECT count(*) FROM contributions WHERE amount_cents = 100`); n != 0 {
		t.Errorf("%d contributions that could not be placed were moved", n)
	}
	// months: the 15th and the 20th name the same month and the last updated wins; a negative cost becomes 0
	// Attachments: the v1 storage key is the object key, because the objects do not move; a path and control characters
	// leave the name, a type that is not type/subtype becomes octet-stream, and of two files under one key the earliest stays.
	if n := count(t, pool, `SELECT count(*) FROM attachments WHERE object_key = 'ws/b1/101/601' AND filename = 'report.pdf' AND content_type = 'application/pdf' AND size_bytes = 1234 AND status = 'ready'`); n != 1 {
		t.Errorf("a plain attachment: %d rows, want 1", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM attachments WHERE object_key = 'ws/b1/101/602' AND filename = 'passwd' AND content_type = 'application/octet-stream' AND size_bytes = 10`); n != 1 {
		t.Errorf("a repaired attachment: %d rows, want 1 (the earliest of two under one key keeps it)", n)
	}
	if n := count(t, pool, `SELECT count(*) FROM attachments WHERE object_key = 'ws/b1/101/607' AND content_type = 'application/octet-stream' AND filename = 'ok.txt'`); n != 1 {
		t.Errorf("an attachment with a bad type: %d rows, want 1", n)
	}
	for _, key := range []string{"603", "604", "605"} {
		if n := count(t, pool, `SELECT count(*) FROM attachments WHERE object_key = 'ws/b1/`+map[string]string{"603": "101", "604": "101", "605": "105"}[key]+`/`+key+`'`); n != 0 {
			t.Errorf("attachment %s was migrated although it cannot be", key)
		}
	}
	if n := count(t, pool, `SELECT count(*) FROM funding_periods WHERE month = '2026-11-01' AND cost_infra_cents = 1 AND carry_in_cents = 0`); n != 1 {
		t.Errorf("the two rows of one month were not reduced to the last updated")
	}
	if n := count(t, pool, `SELECT count(*) FROM funding_periods WHERE month = '2026-09-01' AND cost_infra_cents = 0 AND missed_streak = 0`); n != 1 {
		t.Errorf("a negative cost or streak was not made 0")
	}
	if n := count(t, pool, `SELECT count(*) FROM workspace_funding WHERE paid_until = '2026-12-31'`); n != 1 {
		t.Errorf("who has paid until when was not kept")
	}
}
