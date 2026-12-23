package db_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/db"
	platdb "alur.work/v2/internal/platform/db"
)

// Proof of concept for row-level security. Nothing here is part of the
// schema: the policies are created by the test on a scratch database, to check the mechanism the
// design depends on before the whole system is changed to use it.
//
//   - the tenant is a transaction-local setting, never a session setting (a pooler in transaction
//     mode, such as Neon's, hands one connection to many clients);
//   - the runtime role is not the owner and cannot bypass or switch off the policies;
//   - a query with no tenant set sees nothing instead of everything.
func TestRowLevelSecurityMechanism(t *testing.T) {
	base := os.Getenv("ALUR_V2_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("ALUR_V2_TEST_POSTGRES_URL is not set")
	}
	if _, err := exec.LookPath("psql"); err != nil {
		t.Skip("psql is not installed")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	dbname := "alur_v2_rls_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+dbname); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+dbname+" WITH (FORCE)")
		for _, r := range []string{"alur_migrator", "alur_app", "alur_worker"} {
			_, _ = admin.Exec(ctx, "DROP ROLE IF EXISTS "+r)
		}
	})
	for _, r := range []string{"alur_migrator", "alur_app", "alur_worker"} {
		var exists bool
		_ = admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname=$1)", r).Scan(&exists)
		if exists {
			t.Fatalf("role %s already exists (left by an earlier run?). Drop it by hand; this test never touches a role it did not create", r)
		}
	}
	u, _ := url.Parse(base)
	u.Path = "/" + dbname
	cmd := exec.Command("psql", u.String(), "-v", "ON_ERROR_STOP=1", "-q",
		"-v", "migrator_password='m-pass'", "-v", "app_password='a-pass'", "-v", "worker_password='w-pass'",
		"-v", "dbname="+dbname, "-f", "../../../deploy/db-roles.sql")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("db-roles.sql: %v\n%s", err, out)
	}
	as := func(role, pass string, maxConns int32) *pgxpool.Pool {
		v := *u
		v.User = url.UserPassword(role, pass)
		cfg, err := pgxpool.ParseConfig(v.String())
		if err != nil {
			t.Fatal(err)
		}
		cfg.MaxConns = maxConns
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	migrator := as("alur_migrator", "m-pass", 2)
	if err := platdb.Migrate(ctx, migrator, db.Migrations, "migrations"); err != nil {
		t.Fatal(err)
	}

	// two workspaces with the same shape of data; seeded by the owner, which the policies do not bind
	user, wsA, wsB := uuid.New(), uuid.New(), uuid.New()
	seed := func(ws uuid.UUID, slug string, items int) {
		must := func(q string, args ...any) {
			if _, err := migrator.Exec(ctx, q, args...); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		pid, sid := uuid.New(), uuid.New()
		must(`INSERT INTO workspaces (id, slug, name, created_by) VALUES ($1, $2, $4, $3)`, ws, slug, user, strings.ToUpper(slug))
		must(`INSERT INTO projects (id, workspace_id, identifier, name, created_by) VALUES ($1, $2, 'P', 'Project', $3)`, pid, ws, user)
		must(`INSERT INTO states (id, workspace_id, project_id, name, state_group, is_default) VALUES ($1, $2, $3, 'Todo', 'unstarted', true)`, sid, ws, pid)
		for i := 1; i <= items; i++ {
			must(`INSERT INTO work_items (id, workspace_id, project_id, sequence, title, state_id, created_by) VALUES ($1, $2, $3, $4, 'item', $5, $6)`, uuid.New(), ws, pid, i, sid, user)
		}
	}
	if _, err := migrator.Exec(ctx, `INSERT INTO users (id, email) VALUES ($1, 'rls@example.com')`, user); err != nil {
		t.Fatal(err)
	}
	seed(wsA, "ws-a", 3)
	seed(wsB, "ws-b", 2)

	// the policy under test: a row belongs to the workspace named by the transaction-local setting
	for _, table := range []string{"projects", "work_items"} {
		for _, q := range []string{
			fmt.Sprintf(`ALTER TABLE %s ENABLE ROW LEVEL SECURITY`, table),
			fmt.Sprintf(`CREATE POLICY tenant ON %s USING (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid) WITH CHECK (workspace_id = nullif(current_setting('app.workspace_id', true), '')::uuid)`, table),
		} {
			if _, err := migrator.Exec(ctx, q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
	}

	// one connection only, so every statement below reuses the same session: the pooler situation
	app := as("alur_app", "a-pass", 1)
	count := func(q pgx.Tx, where string) int {
		var n int
		sql := `SELECT count(*) FROM work_items ` + where
		var err error
		if q != nil {
			err = q.QueryRow(ctx, sql).Scan(&n)
		} else {
			err = app.QueryRow(ctx, sql).Scan(&n)
		}
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	inTenant := func(ws uuid.UUID, fn func(tx pgx.Tx)) {
		t.Helper()
		if err := platdb.Tx(ctx, app, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, ws.String()); err != nil {
				return err
			}
			fn(tx)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	// 1. no tenant: nothing is visible, and nothing can be written
	if n := count(nil, ""); n != 0 {
		t.Errorf("with no tenant set the role saw %d work items; it must see none", n)
	}
	// 2. inside a tenant: that tenant's rows only
	inTenant(wsA, func(tx pgx.Tx) {
		if n := count(tx, ""); n != 3 {
			t.Errorf("tenant A sees %d, want 3", n)
		}
		if n := count(tx, fmt.Sprintf("WHERE workspace_id = '%s'", wsB)); n != 0 {
			t.Errorf("tenant A reached %d rows of tenant B by naming it", n)
		}
		var joined int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM work_items w JOIN projects p ON p.id = w.project_id`).Scan(&joined); err != nil || joined != 3 {
			t.Errorf("a join inside the tenant sees %d (%v), want 3", joined, err)
		}
	})
	inTenant(wsB, func(tx pgx.Tx) {
		if n := count(tx, ""); n != 2 {
			t.Errorf("tenant B sees %d, want 2", n)
		}
	})
	// 3. the setting dies with the transaction: the same connection, reused, is back to seeing nothing
	if n := count(nil, ""); n != 0 {
		t.Errorf("after the transaction the reused connection still saw %d rows: the tenant leaked", n)
	}
	// 4. writes across tenants are refused or touch nothing
	inTenant(wsA, func(tx pgx.Tx) {
		tag, err := tx.Exec(ctx, `UPDATE work_items SET title = 'hijacked' WHERE workspace_id = $1`, wsB)
		if err != nil || tag.RowsAffected() != 0 {
			t.Errorf("update across tenants: %d rows, %v", tag.RowsAffected(), err)
		}
		tag, err = tx.Exec(ctx, `DELETE FROM work_items WHERE workspace_id = $1`, wsB)
		if err != nil || tag.RowsAffected() != 0 {
			t.Errorf("delete across tenants: %d rows, %v", tag.RowsAffected(), err)
		}
	})
	// an insert into another tenant is an error, and an error inside a transaction rolls it back
	err = platdb.Tx(ctx, app, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String()); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO projects (id, workspace_id, identifier, name, created_by) VALUES ($1, $2, 'X', 'Planted', $3)`, uuid.New(), wsB, user)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "row-level security") {
		t.Errorf("planting a row in another tenant must be refused by policy, got %v", err)
	}
	if n, _ := ownerCount(ctx, migrator, `SELECT count(*) FROM work_items WHERE title = 'hijacked'`); n != 0 {
		t.Errorf("%d rows were changed across tenants", n)
	}
	// 5. the role cannot switch the policies off
	if _, err := app.Exec(ctx, `ALTER TABLE work_items DISABLE ROW LEVEL SECURITY`); err == nil {
		t.Error("the runtime role must not be able to disable row-level security")
	}
	if _, err := app.Exec(ctx, `SET row_security = off`); err != nil {
		t.Logf("SET row_security = off: %v", err)
	}
	if _, err := app.Exec(ctx, `SELECT count(*) FROM work_items`); err == nil {
		t.Error("with row_security off a query that policies would filter must fail, not return everything")
	}
	_, _ = app.Exec(ctx, `RESET row_security`)

	// 6. why the setting must be transaction-local: a session-level setting outlives the request and,
	// behind a pooler in transaction mode, reaches whoever gets the connection next
	if _, err := app.Exec(ctx, `SELECT set_config('app.workspace_id', $1, false)`, wsA.String()); err != nil {
		t.Fatal(err)
	}
	if n := count(nil, ""); n != 3 {
		t.Errorf("session-level setting: expected the hazard (3 rows visible to the next user of the connection), saw %d", n)
	} else {
		t.Log("a session-level setting stays on the connection: the next client of a pooled connection would see tenant A's rows")
	}
	_, _ = app.Exec(ctx, `RESET app.workspace_id`)
	if n := count(nil, ""); n != 0 {
		t.Errorf("after RESET the connection must see nothing, saw %d", n)
	}

	// 7. what it costs: the same point lookup with and without the transaction that carries the tenant
	var key uuid.UUID
	if err := migrator.QueryRow(ctx, `SELECT id FROM work_items WHERE workspace_id = $1 LIMIT 1`, wsA).Scan(&key); err != nil {
		t.Fatal(err)
	}
	const rounds = 1500
	measure := func(name string, f func()) time.Duration {
		f() // warm up
		start := time.Now()
		for i := 0; i < rounds; i++ {
			f()
		}
		d := time.Since(start) / rounds
		t.Logf("%-46s %8.1f µs per lookup", name, float64(d.Nanoseconds())/1000)
		return d
	}
	owner := as("alur_migrator", "m-pass", 1)
	measure("owner, no policy, plain query", func() {
		var n int
		_ = owner.QueryRow(ctx, `SELECT count(*) FROM work_items WHERE id = $1`, key).Scan(&n)
	})
	measure("runtime role, tx + set_config + query + commit", func() {
		_ = platdb.Tx(ctx, app, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String()); err != nil {
				return err
			}
			var n int
			return tx.QueryRow(ctx, `SELECT count(*) FROM work_items WHERE id = $1`, key).Scan(&n)
		})
	})
	measure("runtime role, one batch (tenant + query)", func() {
		_ = platdb.Tx(ctx, app, func(tx pgx.Tx) error {
			batch := &pgx.Batch{}
			batch.Queue(`SELECT set_config('app.workspace_id', $1, true)`, wsA.String())
			batch.Queue(`SELECT count(*) FROM work_items WHERE id = $1`, key)
			br := tx.SendBatch(ctx, batch)
			defer br.Close()
			if _, err := br.Exec(); err != nil {
				return err
			}
			var n int
			return br.QueryRow().Scan(&n)
		})
	})
	measure("runtime role, tenant once per request (10 queries)", func() {
		_ = platdb.Tx(ctx, app, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.workspace_id', $1, true)`, wsA.String()); err != nil {
				return err
			}
			for i := 0; i < 10; i++ {
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM work_items WHERE id = $1`, key).Scan(&n); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

func ownerCount(ctx context.Context, pool *pgxpool.Pool, q string) (int, error) {
	var n int
	err := pool.QueryRow(ctx, q).Scan(&n)
	return n, err
}
