package db_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/db"
	platdb "alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/outbox"
)

// The runtime role must be able to do the app's work and nothing that changes the schema.
func TestRuntimeRoleCannotChangeTheSchema(t *testing.T) {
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
	t.Cleanup(admin.Close) // registered first, so it runs last

	// Roles are cluster-wide, so give them names this test owns and remove them afterwards.
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	sfx := hex.EncodeToString(b)
	dbname := "alur_v2_roles_" + sfx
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
			t.Fatalf("role %s already exists on this server (left by an earlier run?). Drop it by hand; this test never touches a role it did not create", r)
		}
	}

	// Run the real script, so the test checks what an operator would run.
	u, _ := url.Parse(base)
	u.Path = "/" + dbname
	cmd := exec.Command("psql", u.String(), "-v", "ON_ERROR_STOP=1", "-q",
		"-v", "migrator_password='m-pass'", "-v", "app_password='a-pass'", "-v", "worker_password='w-pass'",
		"-v", "dbname="+dbname, "-f", "../../../deploy/db-roles.sql")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("db-roles.sql: %v\n%s", err, out)
	}

	as := func(role, pass string) *pgxpool.Pool {
		v := *u
		v.User = url.UserPassword(role, pass)
		p, err := pgxpool.New(ctx, v.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	migrator, app, worker := as("alur_migrator", "m-pass"), as("alur_app", "a-pass"), as("alur_worker", "w-pass")

	// The owner migrates; the River tables come from the same role.
	if err := platdb.Migrate(ctx, migrator, db.Migrations, "migrations"); err != nil {
		t.Fatalf("migrate as migrator: %v", err)
	}
	if err := outbox.Migrate(ctx, migrator); err != nil {
		t.Fatalf("river migrate as migrator: %v", err)
	}

	for name, p := range map[string]*pgxpool.Pool{"alur_app": app, "alur_worker": worker} {
		// It can read and write the app's tables, including River's.
		if _, err := p.Exec(ctx, `SELECT count(*) FROM users`); err != nil {
			t.Errorf("%s cannot read users: %v", name, err)
		}
		if _, err := p.Exec(ctx, `SELECT count(*) FROM river_job`); err != nil {
			t.Errorf("%s cannot read river_job: %v", name, err)
		}
		if _, err := p.Exec(ctx, `INSERT INTO users (id, email, name) VALUES (gen_random_uuid(), $1, 'x')`, name+"@example.com"); err != nil {
			t.Errorf("%s cannot insert a user: %v", name, err)
		}
		// It cannot change the schema or take over objects.
		for _, ddl := range []string{
			`CREATE TABLE sneaky (id int)`,
			`ALTER TABLE users ADD COLUMN sneaky int`,
			`DROP TABLE users`,
			`TRUNCATE users CASCADE`,
			`CREATE FUNCTION sneaky() RETURNS int LANGUAGE sql AS 'SELECT 1'`,
			`CREATE SCHEMA sneaky`,
		} {
			if _, err := p.Exec(ctx, ddl); err == nil {
				t.Errorf("%s ran DDL it must not run: %s", name, ddl)
			} else if !strings.Contains(err.Error(), "permission denied") && !strings.Contains(err.Error(), "must be owner") {
				t.Errorf("%s: %s failed for an unexpected reason: %v", name, ddl, err)
			}
		}
	}
	// Deleting a workspace as the app role hands its files to the worker role (migration 085).
	for _, q := range []string{
		`INSERT INTO workspaces (id, slug, name, created_by) SELECT gen_random_uuid(), 'acme', 'Acme', id FROM users WHERE name = 'x' LIMIT 1`,
		`INSERT INTO ai_attachments (id, workspace_id, user_id, object_key, filename, content_type, size_bytes)
			SELECT gen_random_uuid(), w.id, u.id, 'key', 'a.png', 'image/png', 1 FROM workspaces w JOIN users u ON u.id = w.created_by`,
		`DELETE FROM workspaces`,
	} {
		if _, err := app.Exec(ctx, q); err != nil {
			t.Fatalf("alur_app: %s: %v", q, err)
		}
	}
	if tag, err := worker.Exec(ctx, `DELETE FROM deleted_files WHERE object_key = 'key'`); err != nil || tag.RowsAffected() != 1 {
		t.Errorf("alur_worker finds %d deleted files, want 1: %v", tag.RowsAffected(), err)
	}
	// And the app role cannot hand out rights. PostgreSQL only warns when a non-owner
	// grants, so check the effect: nothing was granted to PUBLIC.
	_, _ = app.Exec(ctx, `GRANT ALL ON users TO PUBLIC`)
	var granted int
	if err := migrator.QueryRow(ctx, `SELECT count(*) FROM information_schema.role_table_grants WHERE grantee = 'PUBLIC' AND table_name = 'users'`).Scan(&granted); err != nil {
		t.Fatal(err)
	}
	if granted != 0 {
		t.Errorf("alur_app granted %d rights on users to PUBLIC", granted)
	}
}
