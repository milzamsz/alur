package db_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/testdb"
)

// The table that will let Alur and another system point at each other (D2, the bridge is built after cutover). Its
// constraints are what make "create or link" safe to repeat, so they are what is tested.
func TestExternalMappingIsUniqueInBothDirectionsAndPerWorkspace(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	user, ws1, ws2 := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, email) VALUES ($1, 'a@example.com')`, []any{user}},
		{`INSERT INTO workspaces (id, slug, name, created_by) VALUES ($1, 'one', 'One', $2)`, []any{ws1, user}},
		{`INSERT INTO workspaces (id, slug, name, created_by) VALUES ($1, 'two', 'Two', $2)`, []any{ws2, user}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	add := func(ws uuid.UUID, system, typ string, entity uuid.UUID, external string) error {
		_, err := pool.Exec(ctx, `INSERT INTO external_mapping (id, workspace_id, system, entity_type, entity_id, external_id) VALUES ($1,$2,$3,$4,$5,$6)`, uuid.New(), ws, system, typ, entity, external)
		return err
	}
	item := uuid.New()
	if err := add(ws1, "producthub", "work_item", item, "PH-1"); err != nil {
		t.Fatal(err)
	}
	if add(ws1, "producthub", "work_item", item, "PH-2") == nil {
		t.Error("one Alur thing was given two counterparts in the same system")
	}
	if add(ws1, "producthub", "work_item", uuid.New(), "PH-1") == nil {
		t.Error("one outside thing was mapped to two Alur things")
	}
	if err := add(ws1, "helpdesk", "work_item", item, "HD-1"); err != nil {
		t.Errorf("another system may have its own counterpart: %v", err)
	}
	if err := add(ws2, "producthub", "work_item", uuid.New(), "PH-1"); err != nil {
		t.Errorf("another workspace may use the same outside id: %v", err)
	}
	if add(ws1, "Bad System", "work_item", uuid.New(), "x") == nil || add(ws1, "producthub", "work_item", uuid.New(), "") == nil {
		t.Error("a malformed system or an empty outside id was accepted")
	}
	// leaving a workspace takes its mappings with it
	if _, err := pool.Exec(ctx, `DELETE FROM workspaces WHERE id = $1`, ws2); err != nil {
		t.Fatal(err)
	}
	var left int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM external_mapping WHERE workspace_id = $1`, ws2).Scan(&left)
	if left != 0 {
		t.Errorf("%d mappings survived their workspace", left)
	}
}
