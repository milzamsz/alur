// Package tenant is the single place that decides who may do what inside a
// workspace. Handlers and services call it; they never compare roles themselves.
package tenant

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant/tenantdb"
)

// Action is something a person can do to a project and what is inside it.
type Action int

const (
	View Action = iota
	Comment
	Edit
	Admin
)

// Workspace roles.
const (
	RoleOwner  = "owner"
	RoleAdmin  = "admin"
	RoleMember = "member"
	RoleGuest  = "guest"
)

// Actor is a signed-in person acting inside one workspace.
type Actor struct {
	UserID      uuid.UUID
	WorkspaceID uuid.UUID
	Slug        string
	Role        string
}

// Staff reports whether the actor is a workspace owner or admin.
func (a Actor) Staff() bool { return a.Role == RoleOwner || a.Role == RoleAdmin }

// ProjectAccess is what the policy needs to know about a project.
type ProjectAccess struct {
	Visibility  string // "public" or "private"
	ProjectRole string // role in project_members, "" when there is no row
}

// Can reports whether the actor may perform act on a project.
//
//   - Owners and admins may do everything.
//   - A project role (admin, member, editor, commenter, viewer) decides for anyone who has one.
//   - A workspace member without a project role acts as a project member on a public project and has no access to a private one.
//   - A guest has no access without a project role.
func (a Actor) Can(act Action, p ProjectAccess) bool {
	if a.Staff() {
		return true
	}
	role := p.ProjectRole
	if role == "" && a.Role == RoleMember && p.Visibility == "public" {
		role = "member"
	}
	switch role {
	case "admin":
		return true
	case "member", "editor":
		return act <= Edit
	case "commenter":
		return act <= Comment
	case "viewer":
		return act == View
	}
	return false
}

// CanCreateProject reports whether the actor may create projects.
func (a Actor) CanCreateProject() bool { return a.Role != RoleGuest }

// CanManageMembers reports whether the actor may invite people or change roles.
func (a Actor) CanManageMembers() bool { return a.Staff() }

// Load returns the actor for a workspace slug. Someone who is not a member gets
// not_found, never forbidden, so a workspace's existence is not revealed.
func Load(ctx context.Context, q *tenantdb.Queries, slug string, user uuid.UUID) (Actor, error) {
	m, err := q.GetMembership(ctx, tenantdb.GetMembershipParams{Slug: slug, UserID: user})
	if errors.Is(err, pgx.ErrNoRows) {
		return Actor{}, httpx.NotFound()
	}
	if err != nil {
		return Actor{}, err
	}
	return Actor{UserID: user, WorkspaceID: m.WorkspaceID, Slug: m.Slug, Role: m.Role}, nil
}
