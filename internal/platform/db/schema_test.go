package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"alur.work/v2/db"
	platdb "alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/testdb"
)

// A binary that carries migration 084 must not start on a database still at 083: that is
// the deploy that merged the migration and skipped "alur migrate".
func TestRequireSchemaRefusesAnOlderDatabase(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	if err := platdb.RequireSchema(ctx, pool, db.Migrations, "migrations"); err != nil {
		t.Fatalf("a freshly migrated database: %v", err)
	}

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
	err := platdb.RequireSchema(ctx, pool, db.Migrations, "migrations")
	if err == nil || !strings.Contains(err.Error(), "at version 83") {
		t.Fatalf("a database at 83 = %v, want a refusal naming 83", err)
	}

	if err := platdb.Migrate(ctx, pool, db.Migrations, "migrations"); err != nil {
		t.Fatal(err)
	}
	if err := platdb.RequireSchema(ctx, pool, db.Migrations, "migrations"); err != nil {
		t.Fatalf("after migrating again: %v", err)
	}
}
