package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	platdb "alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/testdb"
)

func TestTxCommitsAndRollsBack(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	boom := errors.New("boom")

	err := platdb.Tx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO users (id, email) VALUES (gen_random_uuid(), 'a@example.com')`); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v", err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	if n != 0 {
		t.Fatalf("rollback left %d rows", n)
	}

	if err := platdb.Tx(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO users (id, email) VALUES (gen_random_uuid(), 'a@example.com')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	if n != 1 {
		t.Fatalf("commit left %d rows", n)
	}
}

func TestMigrationsRoundTrip(t *testing.T) {
	pool := testdb.New(t)
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('users','workspaces','projects','states')`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestServerIsPostgres19OrNewer(t *testing.T) {
	pool := testdb.New(t)
	if err := platdb.RequireVersion(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	var v int
	if err := pool.QueryRow(context.Background(), `SELECT current_setting('server_version_num')::int`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v < platdb.MinServerVersion {
		t.Fatalf("server_version_num = %d", v)
	}
}
