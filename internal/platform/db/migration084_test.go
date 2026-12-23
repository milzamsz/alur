package db_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"alur.work/v2/db"
	platdb "alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/testdb"
)

// Migration 084 adds embedded + seen_in_text_at to attachments and page_files. Going down drops exactly those
// columns, and going up again restores them; existing rows take embedded=false from the default.
func TestMigration084UpDownUp(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	columns := func(table string) map[string][2]string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT column_name, data_type, is_nullable FROM information_schema.columns
			WHERE table_name = $1 AND column_name IN ('embedded', 'seen_in_text_at')`, table)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string][2]string{}
		for rows.Next() {
			var name, typ, nullable string
			if err := rows.Scan(&name, &typ, &nullable); err != nil {
				t.Fatal(err)
			}
			out[name] = [2]string{typ, nullable}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	wantEmbedded := func(stage string) {
		for _, table := range []string{"attachments", "page_files"} {
			cols := columns(table)
			if cols["embedded"] != [2]string{"boolean", "NO"} {
				t.Fatalf("%s: %s.embedded = %v, want boolean NOT NULL", stage, table, cols["embedded"])
			}
			if cols["seen_in_text_at"] != [2]string{"timestamp with time zone", "YES"} {
				t.Fatalf("%s: %s.seen_in_text_at = %v, want nullable timestamptz", stage, table, cols["seen_in_text_at"])
			}
		}
	}
	wantEmbedded("up")

	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	goose.SetBaseFS(db.Migrations)
	defer goose.SetBaseFS(nil)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownToContext(ctx, sqlDB, "migrations", 83); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"attachments", "page_files"} {
		if cols := columns(table); len(cols) != 0 {
			t.Fatalf("down: %s still has %v", table, cols)
		}
	}
	if err := platdb.Migrate(ctx, pool, db.Migrations, "migrations"); err != nil {
		t.Fatal(err)
	}
	wantEmbedded("up again")

	// The default is false, so a row inserted without the column is a plain file.
	var embedded, seenNull bool
	if err := pool.QueryRow(ctx, `SELECT column_default = 'false', is_nullable = 'YES' FROM information_schema.columns
		WHERE table_name = 'attachments' AND column_name = 'embedded'`).Scan(&embedded, &seenNull); err != nil {
		t.Fatal(err)
	}
	if !embedded {
		t.Fatal("attachments.embedded does not default to false")
	}
}
