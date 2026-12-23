package db_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/db"
	platdb "alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/testdb"
)

func explain(t *testing.T, pool *pgxpool.Pool, query string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	// Tables are tiny here, so the planner would scan; turning scans off asks whether an index could serve the query.
	if _, err := conn.Exec(ctx, "SET enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	rows, err := conn.Query(ctx, "EXPLAIN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, line)
	}
	return strings.Join(plan, "\n")
}

// The indexes exist to serve the two ways the search finds candidates: the text-search document and
// the trigram index on the title. If a query cannot use them, search reads every row of the table.
// An index is only chosen on a table with statistics, so this fills one with 20,000 work items first.
// Work items are the table that grows; projects and pages get their indexes from the same migration.
func TestSearchQueriesCanUseTheirIndexes(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	seed := []string{
		`INSERT INTO users (id, email) VALUES ('00000000-0000-0000-0000-0000000000aa', 'seed@example.com')`,
		`INSERT INTO workspaces (id, slug, name, created_by) SELECT gen_random_uuid(), 'w' || g, 'W' || g, '00000000-0000-0000-0000-0000000000aa' FROM generate_series(1, 40) g`,
		`INSERT INTO projects (id, workspace_id, identifier, name, created_by) SELECT gen_random_uuid(), id, 'P', 'Project', '00000000-0000-0000-0000-0000000000aa' FROM workspaces`,
		`INSERT INTO states (id, workspace_id, project_id, name, state_group, color, sequence, is_default) SELECT gen_random_uuid(), workspace_id, id, 'Todo', 'unstarted', '#000', 0, true FROM projects`,
		// every 1000th item mentions refactoring, so the term is rare and an index is worth using
		`INSERT INTO work_items (id, workspace_id, project_id, sequence, title, description, state_id, created_by)
		 SELECT gen_random_uuid(), p.workspace_id, p.id, g,
		        'item ' || md5(g::text || p.id::text) || CASE WHEN g % 100 = 0 THEN ' refactoring' ELSE '' END,
		        'body ' || md5(random()::text), s.id, '00000000-0000-0000-0000-0000000000aa'
		 FROM projects p JOIN states s ON s.project_id = p.id, generate_series(1, 500) g`,
		`ANALYZE work_items`,
		`ANALYZE search_documents`,
	}
	for _, q := range seed {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var ws string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM workspaces WHERE slug = 'w7'`).Scan(&ws); err != nil {
		t.Fatal(err)
	}
	// The shapes the search runs: a workspace and a kind, plus either a text match or a title part.
	for _, c := range []struct {
		name, query string
		indexes     []string // any of these will do; a scan of the whole table or of one kind will not
	}{
		{"finished word", `SELECT id FROM search_documents WHERE kind = 'work_item' AND workspace_id = $1 AND doc @@ to_tsquery('simple', 'refactoring')`, []string{"search_documents_doc_idx", "search_documents_workspace_idx"}},
		{"unfinished word", `SELECT id FROM search_documents WHERE kind = 'work_item' AND workspace_id = $1 AND doc @@ to_tsquery('simple', 'refactor:*')`, []string{"search_documents_doc_idx", "search_documents_workspace_idx"}},
		{"part of a title", `SELECT id FROM work_items WHERE workspace_id = $1 AND title ILIKE '%factori%'`, []string{"work_items_title_trgm_idx", "work_items_workspace_id_project_id_id_key", "work_items_workspace_id_id_key"}},
	} {
		plan := explain(t, pool, c.query, ws)
		used := false
		for _, ix := range c.indexes {
			used = used || strings.Contains(plan, ix)
		}
		if !used || strings.Contains(plan, "search_documents_pkey") || strings.Contains(plan, "Seq Scan on search_documents") {
			t.Errorf("%s: the plan does not narrow by workspace or text:\n%s", c.name, plan)
		}
	}
	// And the trigram index on its own, which the title part needs once many workspaces share a table.
	if plan := explain(t, pool, `SELECT id FROM work_items WHERE title ILIKE '%factori%'`); !strings.Contains(plan, "work_items_title_trgm_idx") {
		t.Errorf("title part without a workspace: the trigram index is not used:\n%s", plan)
	}
	if plan := explain(t, pool, `SELECT id FROM search_documents WHERE doc @@ to_tsquery('simple', 'refactoring')`); !strings.Contains(plan, "search_documents_doc_idx") {
		t.Errorf("finished word without a workspace: the GIN index is not used:\n%s", plan)
	}
}

// When v1 is restored first, its pg_trgm sits in the schema that is then renamed to legacy. The
// migration must still build its trigram indexes, using that operator class.
func TestSearchMigrationWorksWhenPgTrgmLivesInAnotherSchema(t *testing.T) {
	base := os.Getenv("ALUR_V2_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("ALUR_V2_TEST_POSTGRES_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	name := "alur_v2_trgm_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	u, _ := url.Parse(base)
	u.Path = "/" + name
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	if _, err := pool.Exec(ctx, "CREATE SCHEMA legacy; CREATE EXTENSION pg_trgm WITH SCHEMA legacy"); err != nil {
		t.Fatal(err)
	}
	if err := platdb.Migrate(ctx, pool, db.Migrations, "migrations"); err != nil {
		t.Fatalf("migrate with pg_trgm in legacy: %v", err)
	}
	var def string
	if err := pool.QueryRow(ctx, `SELECT indexdef FROM pg_indexes WHERE indexname = 'work_items_title_trgm_idx'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(def, "legacy.gin_trgm_ops") {
		t.Errorf("the index should use the operator class where the extension is: %s", def)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_extension WHERE extname = 'pg_trgm'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("there must be exactly one pg_trgm, got %d (%v)", n, err)
	}
}
