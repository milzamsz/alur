package projects

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/testdb"
	"alur.work/v2/internal/tenant"
)

func TestReorderStates(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	s := Service{Pool: pool}
	admin := tenant.Actor{WorkspaceID: uuid.New(), UserID: uuid.New(), Role: tenant.RoleMember}
	member := tenant.Actor{WorkspaceID: admin.WorkspaceID, UserID: uuid.New(), Role: tenant.RoleMember}
	other := tenant.Actor{WorkspaceID: uuid.New(), UserID: admin.UserID, Role: tenant.RoleMember}

	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO users (id, email) VALUES ($1, 'admin@example.test'), ($2, 'member@example.test')", admin.UserID, member.UserID)
	exec("INSERT INTO workspaces (id, slug, name, created_by) VALUES ($1, 'local', 'Local', $3), ($2, 'other', 'Other', $3)", admin.WorkspaceID, other.WorkspaceID, admin.UserID)
	exec("INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1, $2, 'member'), ($1, $3, 'member'), ($4, $2, 'member')",
		admin.WorkspaceID, admin.UserID, member.UserID, other.WorkspaceID)

	create := func(a tenant.Actor, ref string) []State {
		t.Helper()
		if _, err := s.Create(ctx, a, CreateInput{Identifier: ref, Name: ref}); err != nil {
			t.Fatal(err)
		}
		states, err := s.ListStates(ctx, a, ref)
		if err != nil || len(states) < 2 {
			t.Fatalf("initial states: %v, %v", states, err)
		}
		return states
	}
	original := create(admin, "LOCAL")
	foreignProject := create(admin, "SECOND")
	foreignWorkspace := create(other, "OTHER")

	ids := make([]uuid.UUID, len(original))
	for i, state := range original {
		ids[i] = state.ID
	}
	duplicate := slices.Clone(ids)
	duplicate[0] = ids[1]
	fromProject := slices.Clone(ids)
	fromProject[0] = foreignProject[0].ID
	fromWorkspace := slices.Clone(ids)
	fromWorkspace[0] = foreignWorkspace[0].ID

	for _, tc := range []struct {
		name   string
		actor  tenant.Actor
		ids    []uuid.UUID
		status int
	}{
		{"non-admin", member, ids, http.StatusForbidden},
		{"duplicate", admin, duplicate, http.StatusConflict},
		{"missing", admin, ids[1:], http.StatusConflict},
		{"extra", admin, append(slices.Clone(ids), uuid.New()), http.StatusConflict},
		{"foreign project", admin, fromProject, http.StatusConflict},
		{"foreign workspace", admin, fromWorkspace, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.ReorderStates(ctx, tc.actor, "LOCAL", tc.ids)
			var apiErr *httpx.Error
			if !errors.As(err, &apiErr) || apiErr.Status != tc.status {
				t.Fatalf("want status %d, got %v", tc.status, err)
			}
			persisted, err := s.ListStates(ctx, admin, "LOCAL")
			if err != nil || !slices.Equal(persisted, original) {
				t.Fatalf("rejected reorder changed states: %v, %v", persisted, err)
			}
		})
	}

	slices.Reverse(ids)
	expected := slices.Clone(original)
	slices.Reverse(expected)
	saved, err := s.ReorderStates(ctx, admin, "LOCAL", ids)
	if err != nil || !slices.Equal(saved, expected) {
		t.Fatalf("reorder: %v, %v", saved, err)
	}
	persisted, err := s.ListStates(ctx, admin, "LOCAL")
	if err != nil || !slices.Equal(persisted, expected) {
		t.Fatalf("persisted order: %v, %v", persisted, err)
	}
	for i, id := range ids {
		var sequence int
		if err := pool.QueryRow(ctx, "SELECT sequence FROM states WHERE id = $1", id).Scan(&sequence); err != nil || sequence != i {
			t.Fatalf("sequence at index %d: got %d, %v", i, sequence, err)
		}
	}
}
