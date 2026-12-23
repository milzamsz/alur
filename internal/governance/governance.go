// Package governance holds the rules of a workspace: who may start projects, who may invite people, and whether
// projects may take requests from a public form. Other modules ask it before they act.
package governance

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Policy is the rules of a workspace.
type Policy struct {
	ProjectCreation string `json:"project_creation"` // members or admins
	MemberInvites   string `json:"member_invites"`   // members or admins
	PublicIntake    bool   `json:"public_intake"`
	// PublicProjects lets a project be published as a read-only page for anyone with its link. Off until a workspace allows it.
	PublicProjects bool `json:"public_projects"`
}

// Default is what a workspace has until it sets its rules.
var Default = Policy{ProjectCreation: "members", MemberInvites: "admins", PublicIntake: true}

// Querier is a pool or a transaction.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Load returns the rules of a workspace.
func Load(ctx context.Context, q Querier, workspace uuid.UUID) (Policy, error) {
	p := Default
	err := q.QueryRow(ctx, `SELECT project_creation, member_invites, public_intake, public_projects FROM workspace_policies WHERE workspace_id = $1`, workspace).Scan(&p.ProjectCreation, &p.MemberInvites, &p.PublicIntake, &p.PublicProjects)
	if errors.Is(err, pgx.ErrNoRows) {
		return Default, nil
	}
	return p, err
}

// MayCreateProject says whether the person may start a project here: never a guest, and when the workspace asks
// for it, only owners and admins.
func (p Policy) MayCreateProject(a tenant.Actor) bool {
	if !a.CanCreateProject() {
		return false
	}
	return p.ProjectCreation != "admins" || a.Staff()
}

// MayInvite says whether the person may invite people: owners and admins always, and members when the workspace lets them.
func (p Policy) MayInvite(a tenant.Actor) bool {
	return a.CanManageMembers() || (p.MemberInvites == "members" && a.Role == tenant.RoleMember)
}

// Service serves the rules.
type Service struct{ Pool *pgxpool.Pool }

// Set changes the rules; owners and admins only.
func (s *Service) Set(ctx context.Context, a tenant.Actor, in Policy) (Policy, error) {
	if !a.Staff() {
		return Policy{}, httpx.Forbidden("only a workspace owner or admin can change the rules")
	}
	bad := map[string]string{}
	if in.ProjectCreation != "members" && in.ProjectCreation != "admins" {
		bad["project_creation"] = "members or admins"
	}
	if in.MemberInvites != "members" && in.MemberInvites != "admins" {
		bad["member_invites"] = "members or admins"
	}
	if len(bad) > 0 {
		return Policy{}, httpx.Validation("invalid rules", bad)
	}
	_, err := s.Pool.Exec(ctx, `INSERT INTO workspace_policies (workspace_id, project_creation, member_invites, public_intake, public_projects) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (workspace_id) DO UPDATE SET project_creation = EXCLUDED.project_creation, member_invites = EXCLUDED.member_invites, public_intake = EXCLUDED.public_intake, public_projects = EXCLUDED.public_projects, updated_at = now()`,
		a.WorkspaceID, in.ProjectCreation, in.MemberInvites, in.PublicIntake, in.PublicProjects)
	return in, err
}

// Mount registers the routes.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	r.Get("/policies", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		p, err := Load(r.Context(), s.Pool, actor(r).WorkspaceID)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	r.Put("/policies", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Policy
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		p, err := s.Set(r.Context(), actor(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
}
