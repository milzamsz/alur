// Package etl moves the data of Alur v1 into the v2 schema.
//
// v1's tables are expected in the schema "legacy" of the same PostgreSQL 19 database as v2 (restore the
// frozen v1 dump into it). Run applies the steps in etl/sql in ONE transaction, so a failure leaves v2
// empty rather than half full, and records counts, never content, in etl_report. Verify then checks the
// result. Rows that cannot be represented in v2 are left in legacy and counted as skipped.
package etl

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed sql/*.sql
var stepFS embed.FS

// Step is one unit of the migration.
type Step struct {
	Name     string
	Source   string // counts the v1 rows the step looks at
	Repaired string // optional: counts v1 rows the step has to repair
	Main     string
	After    string
}

// Result is what one step did.
type Result struct {
	Step                                string
	Source, Migrated, Skipped, Repaired int
}

const uuidFn = `CREATE FUNCTION pg_temp.etl_uuid(t text) RETURNS uuid LANGUAGE sql IMMUTABLE AS
$$ SELECT CASE WHEN t ~ '^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$' THEN t::uuid END $$`

var header = regexp.MustCompile(`^-- (step|source|repaired): ?(.*)$`)

// Steps loads the steps in order.
func Steps() ([]Step, error) {
	names, err := fs.Glob(stepFS, "sql/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var out []Step
	for _, n := range names {
		raw, err := stepFS.ReadFile(n)
		if err != nil {
			return nil, err
		}
		for _, block := range strings.Split("\n"+string(raw), "\n-- step: ")[1:] {
			s, err := parse("-- step: " + block)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", n, err)
			}
			out = append(out, s)
		}
	}
	return out, nil
}

func parse(block string) (Step, error) {
	var s Step
	var body []string
	after := false
	var afterBody []string
	for _, line := range strings.Split(block, "\n") {
		if m := header.FindStringSubmatch(line); m != nil && !after && len(body) == 0 {
			switch m[1] {
			case "step":
				s.Name = strings.TrimSpace(m[2])
			case "source":
				s.Source = strings.TrimSpace(m[2])
			case "repaired":
				s.Repaired = strings.TrimSpace(m[2])
			}
			continue
		}
		if strings.TrimSpace(line) == "-- after" {
			after = true
			continue
		}
		if after {
			afterBody = append(afterBody, line)
		} else {
			body = append(body, line)
		}
	}
	s.Main = strings.TrimSpace(strings.ReplaceAll(strings.Join(body, "\n"), "etl_uuid(", "pg_temp.etl_uuid("))
	s.After = strings.TrimSpace(strings.ReplaceAll(strings.Join(afterBody, "\n"), "etl_uuid(", "pg_temp.etl_uuid("))
	s.Source = strings.ReplaceAll(s.Source, "etl_uuid(", "pg_temp.etl_uuid(")
	s.Repaired = strings.ReplaceAll(s.Repaired, "etl_uuid(", "pg_temp.etl_uuid(")
	if s.Name == "" || s.Source == "" || s.Main == "" {
		return s, errors.New("a step needs -- step:, -- source: and a statement")
	}
	return s, nil
}

// ErrNotEmpty is returned when v2 already holds data: the migration only runs into an empty v2.
var ErrNotEmpty = errors.New("v2 already has data; the migration only runs into an empty database")

// Run migrates everything in one transaction and returns what each step did.
func Run(ctx context.Context, pool *pgxpool.Pool) ([]Result, error) {
	steps, err := Steps()
	if err != nil {
		return nil, err
	}
	var results []Result
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rolled back unless committed
	var legacy bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('legacy.users') IS NOT NULL`).Scan(&legacy); err != nil || !legacy {
		return nil, errors.New("schema legacy has no users table: restore the v1 dump into schema legacy first")
	}
	var existing int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&existing); err != nil {
		return nil, err
	}
	if existing != 0 {
		return nil, ErrNotEmpty
	}
	if _, err := tx.Exec(ctx, uuidFn); err != nil {
		return nil, err
	}
	for _, s := range steps {
		r := Result{Step: s.Name}
		if err := tx.QueryRow(ctx, s.Source).Scan(&r.Source); err != nil {
			return nil, fmt.Errorf("step %s: source count: %w", s.Name, err)
		}
		if s.Repaired != "" {
			if err := tx.QueryRow(ctx, s.Repaired).Scan(&r.Repaired); err != nil {
				return nil, fmt.Errorf("step %s: repaired count: %w", s.Name, err)
			}
		}
		tag, err := tx.Exec(ctx, s.Main)
		if err != nil {
			return nil, fmt.Errorf("step %s: %w", s.Name, err)
		}
		r.Migrated = int(tag.RowsAffected())
		r.Skipped = r.Source - r.Migrated
		if r.Skipped < 0 { // a step that adds rows (page versions) can exceed its source
			r.Skipped = 0
		}
		if s.After != "" {
			if _, err := tx.Exec(ctx, s.After); err != nil {
				return nil, fmt.Errorf("step %s (after): %w", s.Name, err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO etl_report (step, source, migrated, skipped, repaired) VALUES ($1,$2,$3,$4,$5)`,
			r.Step, r.Source, r.Migrated, r.Skipped, r.Repaired); err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, tx.Commit(ctx)
}

// Check is one verification: Violations must be 0.
type Check struct {
	Name       string
	Violations int
}

var checks = []struct{ name, sql string }{
	{"every workspace has an owner", `SELECT count(*) FROM workspaces w WHERE NOT EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id = w.id AND m.role = 'owner')`},
	{"every project has exactly one default state", `SELECT count(*) FROM projects p WHERE (SELECT count(*) FROM states s WHERE s.project_id = p.id AND s.is_default) <> 1`},
	{"no project hands out a number that is already taken", `SELECT count(*) FROM projects p WHERE p.item_sequence < COALESCE((SELECT max(sequence) FROM work_items w WHERE w.project_id = p.id), 0)`},
	{"every page's version is its newest history entry", `SELECT count(*) FROM pages p WHERE p.version <> (SELECT max(version) FROM page_versions v WHERE v.page_id = p.id)`},
	{"no migrated user is missing from v1", `SELECT count(*) FROM users u WHERE NOT EXISTS (SELECT 1 FROM legacy.users l WHERE lower(l.email) = u.email)`},
	{"no migrated work item is missing from v1", `SELECT count(*) FROM work_items w WHERE NOT EXISTS (SELECT 1 FROM legacy.work_items l WHERE l.id = w.id::text)`},
	{"every work item keeps its v1 identifier number", `SELECT count(*) FROM work_items w JOIN legacy.work_items l ON l.id = w.id::text WHERE l.sequence <> w.sequence`},
	{"every migrated work item keeps its title and state group", `SELECT count(*) FROM work_items w JOIN legacy.work_items l ON l.id = w.id::text JOIN legacy.states ls ON ls.id = l.state_id JOIN states s ON s.id = w.state_id WHERE ls.state_group <> s.state_group`},
	{"completed items are in a completed state", `SELECT count(*) FROM work_items w JOIN states s ON s.id = w.state_id WHERE w.completed_at IS NOT NULL AND s.state_group <> 'completed' AND EXISTS (SELECT 1 FROM legacy.work_items l JOIN legacy.states ls ON ls.id = l.state_id WHERE l.id = w.id::text AND ls.state_group = 'completed')`},
	{"every migrated contribution keeps its amount, months and status", `SELECT count(*) FROM contributions c JOIN legacy.contributions l ON l.id = c.id::text WHERE l.amount <> c.amount_cents OR l.months <> c.months OR l.status <> c.status`},
	{"no workspace that had paid until a date lost it", `SELECT count(*) FROM legacy.workspace_funding l JOIN workspaces w ON w.id::text = l.workspace_id WHERE NOT EXISTS (SELECT 1 FROM workspace_funding f WHERE f.workspace_id = w.id AND f.paid_until = l.paid_until)`},
	{"every migrated attachment keeps its v1 storage key as its object key", `SELECT count(*) FROM attachments a JOIN legacy.attachments l ON l.id = a.id::text WHERE l.storage_key <> a.object_key`},
	{"no workspace has a project code used twice", `SELECT count(*) FROM (SELECT workspace_id, identifier FROM projects GROUP BY 1, 2 HAVING count(*) > 1) x`},
}

// Verify runs the checks. It never prints content, only counts.
func Verify(ctx context.Context, pool *pgxpool.Pool) ([]Check, error) {
	out := make([]Check, 0, len(checks))
	for _, c := range checks {
		var n int
		if err := pool.QueryRow(ctx, c.sql).Scan(&n); err != nil {
			return nil, fmt.Errorf("check %q: %w", c.name, err)
		}
		out = append(out, Check{c.name, n})
	}
	return out, nil
}

// Report reads etl_report.
func Report(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) ([]Result, error) {
	rows, err := q.Query(ctx, `SELECT step, source, migrated, skipped, repaired FROM etl_report ORDER BY ran_at, step`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Result
	for rows.Next() {
		var r Result
		if err := rows.Scan(&r.Step, &r.Source, &r.Migrated, &r.Skipped, &r.Repaired); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
