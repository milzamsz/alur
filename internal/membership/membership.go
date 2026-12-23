// Package membership owns who belongs to a workspace: invitations, roles and removal.
package membership

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/governance"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/tenant/tenantdb"
)

// Mailer sends invitations.
type Mailer interface {
	SendInvitation(ctx context.Context, to, workspace, inviter, link string) error
}

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
}

// Service holds the membership use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
	Mailer   Mailer
	BaseURL  string
	TTL      time.Duration
}

// Grant gives a project role on accept.
type Grant struct {
	ProjectID  uuid.UUID `json:"project_id"`
	Identifier string    `json:"identifier,omitempty"`
	Role       string    `json:"role"`
}

// InviteInput is what a person supplies. Projects use a project reference and a project role.
type InviteInput struct {
	Email    string
	Role     string
	Projects []struct{ Project, Role string }
}

// Invitation is the API shape of a pending invitation.
type Invitation struct {
	ID        uuid.UUID `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Grants    []Grant   `json:"projects"`
	ExpiresAt time.Time `json:"expires_at"`
}

var projectRoles = map[string]bool{"admin": true, "member": true, "editor": true, "commenter": true, "viewer": true}

func hash(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

func token() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "inv_" + base64.RawURLEncoding.EncodeToString(b), nil
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// Invite emails an invitation. Owners and admins invite; only an owner can invite an
// admin. A person already in the workspace cannot be invited again, and a new
// invitation to the same address replaces the old one.
func (s *Service) Invite(ctx context.Context, a tenant.Actor, in InviteInput) (Invitation, error) {
	pol, err := governance.Load(ctx, s.Pool, a.WorkspaceID)
	if err != nil {
		return Invitation{}, err
	}
	if !pol.MayInvite(a) {
		return Invitation{}, httpx.Forbidden("only workspace owners and admins can invite people")
	}
	email, err := auth.NormalizeEmail(in.Email)
	if err != nil {
		return Invitation{}, err
	}
	switch in.Role {
	case "member", "guest":
	case "admin":
		if a.Role != tenant.RoleOwner {
			return Invitation{}, httpx.Forbidden("only a workspace owner can invite an admin")
		}
	default:
		return Invitation{}, httpx.Validation("invalid invitation", map[string]string{"role": "admin, member or guest"})
	}
	var out Invitation
	var plain string
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		if already, err := q.IsMemberEmail(ctx, tenantdb.IsMemberEmailParams{WorkspaceID: a.WorkspaceID, Email: email}); err != nil {
			return err
		} else if already {
			return httpx.Conflict("this person is already in the workspace", map[string]string{"email": "already a member"})
		}
		var grants []Grant
		for _, p := range in.Projects {
			if !projectRoles[p.Role] {
				return httpx.Validation("invalid invitation", map[string]string{"projects": "role must be admin, member, editor, commenter or viewer"})
			}
			ref, err := s.Projects.Authorize(ctx, tx, a, p.Project, tenant.Admin) // you can only share what you administer
			if err != nil {
				return err
			}
			grants = append(grants, Grant{ProjectID: ref.ID, Identifier: ref.Identifier, Role: p.Role})
		}
		if in.Role == "guest" && len(grants) == 0 {
			return httpx.Validation("a guest needs at least one project", map[string]string{"projects": "name the project to share"})
		}
		raw, _ := json.Marshal(grants)
		plain, err = token()
		if err != nil {
			return err
		}
		ttl := s.TTL
		if ttl == 0 {
			ttl = 7 * 24 * time.Hour
		}
		if err := q.RevokePendingInvitation(ctx, tenantdb.RevokePendingInvitationParams{WorkspaceID: a.WorkspaceID, Email: email}); err != nil {
			return err
		}
		row, err := q.InsertInvitation(ctx, tenantdb.InsertInvitationParams{
			ID: uuid.New(), WorkspaceID: a.WorkspaceID, Email: email, Role: in.Role, Grants: raw, TokenHash: hash(plain), InvitedBy: a.UserID, ExpiresAt: time.Now().Add(ttl),
		})
		if err != nil {
			return err
		}
		if grants == nil {
			grants = []Grant{} // the API says [] and never null
		}
		out = Invitation{ID: row.ID, Email: row.Email, Role: row.Role, Grants: grants, ExpiresAt: row.ExpiresAt}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "invitation.created", "invitation", row.ID.String(), map[string]any{"email": email, "role": in.Role})
	})
	if err != nil {
		return Invitation{}, err
	}
	d, err := tenantdb.New(s.Pool).InviterDetails(ctx, tenantdb.InviterDetailsParams{ID: a.WorkspaceID, ID_2: a.UserID})
	if err != nil {
		return Invitation{}, err
	}
	if err := s.Mailer.SendInvitation(ctx, email, d.WorkspaceName, d.InviterEmail, s.BaseURL+"/invitations/"+plain); err != nil {
		return Invitation{}, err
	}
	return out, nil
}

// Invitations lists the live invitations. Owners and admins only.
func (s *Service) Invitations(ctx context.Context, a tenant.Actor) ([]Invitation, error) {
	if !a.CanManageMembers() {
		return nil, httpx.Forbidden("only workspace owners and admins can see invitations")
	}
	rows, err := tenantdb.New(s.Pool).ListInvitations(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]Invitation, 0, len(rows))
	for _, r := range rows {
		g := []Grant{} // the API says [] and never null
		_ = json.Unmarshal(r.Grants, &g)
		if g == nil { // a stored JSON null
			g = []Grant{}
		}
		out = append(out, Invitation{ID: r.ID, Email: r.Email, Role: r.Role, Grants: g, ExpiresAt: r.ExpiresAt})
	}
	return out, nil
}

// RevokeInvitation cancels a pending invitation.
func (s *Service) RevokeInvitation(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	if !a.CanManageMembers() {
		return httpx.Forbidden("only workspace owners and admins can cancel invitations")
	}
	n, err := tenantdb.New(s.Pool).RevokeInvitation(ctx, tenantdb.RevokeInvitationParams{WorkspaceID: a.WorkspaceID, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound()
	}
	return nil
}

// Accept joins the signed-in person to the workspace. The invitation must be
// live and addressed to the e-mail of the person accepting; someone else's
// link does nothing and does not use the invitation up.
func (s *Service) Accept(ctx context.Context, user auth.User, plain string) (string, error) {
	bad := httpx.Validation("this invitation is invalid or has expired", map[string]string{"token": "invalid"})
	if !strings.HasPrefix(plain, "inv_") {
		return "", bad
	}
	var slug string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		inv, err := q.ClaimInvitation(ctx, hash(plain))
		if errors.Is(err, pgx.ErrNoRows) {
			return bad
		}
		if err != nil {
			return err
		}
		if !strings.EqualFold(inv.Email, user.Email) { // rolls the claim back
			return httpx.Forbidden("this invitation was sent to a different e-mail address")
		}
		if err := q.AddWorkspaceMember(ctx, tenantdb.AddWorkspaceMemberParams{WorkspaceID: inv.WorkspaceID, UserID: user.ID, Role: inv.Role}); err != nil {
			return err
		}
		var grants []Grant
		_ = json.Unmarshal(inv.Grants, &grants)
		pq := projectsdb.New(tx)
		for _, g := range grants {
			if err := pq.UpsertProjectMember(ctx, projectsdb.UpsertProjectMemberParams{WorkspaceID: inv.WorkspaceID, ProjectID: g.ProjectID, UserID: user.ID, Role: g.Role}); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `SELECT slug FROM workspaces WHERE id = $1`, inv.WorkspaceID).Scan(&slug); err != nil {
			return err
		}
		return audit.Record(ctx, tx, inv.WorkspaceID, user.ID, "invitation.accepted", "user", user.ID.String(), map[string]any{"role": inv.Role})
	})
	return slug, err
}

// Member is the API shape of a workspace member.
type Member struct {
	UserID uuid.UUID `json:"user_id"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	Role   string    `json:"role"`
}

// Members lists the workspace's people. Guests do not see it.
func (s *Service) Members(ctx context.Context, a tenant.Actor) ([]Member, error) {
	if a.Role == tenant.RoleGuest {
		return nil, httpx.NotFound()
	}
	rows, err := tenantdb.New(s.Pool).ListMembers(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(rows))
	for _, r := range rows {
		out = append(out, Member{r.UserID, r.Email, r.Name, r.Role})
	}
	return out, nil
}

func (s *Service) guardOwners(ctx context.Context, q *tenantdb.Queries, a tenant.Actor, target uuid.UUID, newRole string) (string, error) {
	cur, err := q.GetMemberRole(ctx, tenantdb.GetMemberRoleParams{WorkspaceID: a.WorkspaceID, UserID: target})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", httpx.NotFound()
	}
	if err != nil {
		return "", err
	}
	// Touching an owner or an admin, or making one, is an owner's job.
	if (cur == tenant.RoleOwner || cur == tenant.RoleAdmin || newRole == tenant.RoleOwner || newRole == tenant.RoleAdmin) && a.Role != tenant.RoleOwner {
		return "", httpx.Forbidden("only a workspace owner can change an owner or an admin")
	}
	if cur == tenant.RoleOwner && newRole != tenant.RoleOwner {
		n, err := q.CountOwners(ctx, a.WorkspaceID)
		if err != nil {
			return "", err
		}
		if n <= 1 {
			return "", httpx.Conflict("a workspace needs at least one owner", map[string]string{"role": "last owner"})
		}
	}
	return cur, nil
}

// SetRole changes a member's workspace role.
func (s *Service) SetRole(ctx context.Context, a tenant.Actor, target uuid.UUID, role string) error {
	if !a.CanManageMembers() {
		return httpx.Forbidden("only workspace owners and admins can change roles")
	}
	switch role {
	case "owner", "admin", "member", "guest":
	default:
		return httpx.Validation("invalid role", map[string]string{"role": "owner, admin, member or guest"})
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		cur, err := s.guardOwners(ctx, q, a, target, role)
		if err != nil {
			return err
		}
		if err := q.SetMemberRole(ctx, tenantdb.SetMemberRoleParams{WorkspaceID: a.WorkspaceID, UserID: target, Role: role}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "member.role_changed", "user", target.String(), map[string]any{"from": cur, "to": role})
	})
}

// Remove takes a person out of the workspace, or lets a person leave it. Their
// project access and their API tokens for the workspace go with them. The last owner cannot go.
func (s *Service) Remove(ctx context.Context, a tenant.Actor, target uuid.UUID) error {
	if target != a.UserID && !a.CanManageMembers() {
		return httpx.Forbidden("only workspace owners and admins can remove people")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := tenantdb.New(tx)
		role := "member"
		if target != a.UserID {
			var err error
			if role, err = s.guardOwners(ctx, q, a, target, ""); err != nil {
				return err
			}
		} else if r, err := q.GetMemberRole(ctx, tenantdb.GetMemberRoleParams{WorkspaceID: a.WorkspaceID, UserID: target}); err == nil {
			role = r
			if r == tenant.RoleOwner {
				if n, err := q.CountOwners(ctx, a.WorkspaceID); err != nil {
					return err
				} else if n <= 1 {
					return httpx.Conflict("a workspace needs at least one owner", map[string]string{"role": "last owner"})
				}
			}
		}
		if err := q.RevokeUserTokens(ctx, tenantdb.RevokeUserTokensParams{WorkspaceID: a.WorkspaceID, UserID: target}); err != nil {
			return err
		}
		if err := q.RemoveProjectGrants(ctx, tenantdb.RemoveProjectGrantsParams{WorkspaceID: a.WorkspaceID, UserID: target}); err != nil {
			return err
		}
		n, err := q.RemoveMember(ctx, tenantdb.RemoveMemberParams{WorkspaceID: a.WorkspaceID, UserID: target})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "member.removed", "user", target.String(), map[string]any{"role": role, "self": target == a.UserID})
	})
}

// Rename changes the workspace's display name. Its address and every link stay the same.
// Only owners and admins may rename it.
func (s *Service) Rename(ctx context.Context, a tenant.Actor, name string) error {
	if !a.CanManageMembers() {
		return httpx.Forbidden("only workspace owners and admins can rename the workspace")
	}
	name = strings.TrimSpace(name)
	if len(name) < 2 || len(name) > 80 {
		return httpx.Validation("invalid name", map[string]string{"name": "2 to 80 characters"})
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var old string
		if err := tx.QueryRow(ctx, `SELECT name FROM workspaces WHERE id = $1 FOR UPDATE`, a.WorkspaceID).Scan(&old); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE workspaces SET name = $2, updated_at = now() WHERE id = $1`, a.WorkspaceID, name); err != nil {
			return err
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "workspace.renamed", "workspace", a.WorkspaceID.String(), map[string]any{"from": old, "to": name})
	})
}

// Delete erases the workspace and everything in it, for every member. Only an owner can, and only by typing the
// workspace name, as the web page asks. Contribution records stay (see migration 078).
func (s *Service) Delete(ctx context.Context, a tenant.Actor, confirm string) error {
	if a.Role != tenant.RoleOwner {
		return httpx.Forbidden("only a workspace owner can delete the workspace")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, `SELECT name FROM workspaces WHERE id = $1 FOR UPDATE`, a.WorkspaceID).Scan(&name); err != nil {
			return err
		}
		if strings.TrimSpace(confirm) != name {
			return httpx.Validation("the name does not match", map[string]string{"confirm": "type the workspace name exactly"})
		}
		// The audit trail dies with the workspace; the deletion is logged in the server log instead.
		slog.InfoContext(ctx, "workspace deleted", "workspace_id", a.WorkspaceID, "slug", a.Slug, "by", a.UserID)
		_, err := tx.Exec(ctx, `DELETE FROM workspaces WHERE id = $1`, a.WorkspaceID)
		return err
	})
}

// Profile is what a workspace says about itself besides its name.
type Profile struct {
	Timezone    string `json:"timezone"`
	CompanySize string `json:"company_size"`
	LogoEmoji   string `json:"logo_emoji"`
	LogoColor   string `json:"logo_color"`
}

var logoColors = map[string]bool{"": true, "teal": true, "blue": true, "violet": true, "rose": true, "amber": true, "slate": true}

var companySizes = map[string]bool{"": true, "just-me": true, "2-10": true, "11-50": true, "51-200": true, "201-500": true, "500+": true}

// Profile reads the time zone and company size. Every member may read it.
func (s *Service) Profile(ctx context.Context, a tenant.Actor) (Profile, error) {
	var p Profile
	err := s.Pool.QueryRow(ctx, `SELECT timezone, company_size, logo_emoji, logo_color FROM workspaces WHERE id = $1`, a.WorkspaceID).Scan(&p.Timezone, &p.CompanySize, &p.LogoEmoji, &p.LogoColor)
	return p, err
}

// SetProfile changes the time zone and company size. A time zone must be one the server knows. Owners and admins only.
func (s *Service) SetProfile(ctx context.Context, a tenant.Actor, p Profile) (Profile, error) {
	if !a.CanManageMembers() {
		return Profile{}, httpx.Forbidden("only workspace owners and admins can change the workspace")
	}
	bad := map[string]string{}
	if _, err := time.LoadLocation(p.Timezone); err != nil || p.Timezone == "" || len(p.Timezone) > 64 || p.Timezone == "Local" {
		bad["timezone"] = "a time zone such as UTC or Asia/Jakarta"
	}
	if !companySizes[p.CompanySize] {
		bad["company_size"] = "one of the sizes offered"
	}
	if !logoColors[p.LogoColor] {
		bad["logo_color"] = "one of the colors offered"
	}
	if p.LogoEmoji != "" && (utf8.RuneCountInString(p.LogoEmoji) > 8 || strings.ContainsAny(p.LogoEmoji, "<>&\"' \n\t")) {
		bad["logo_emoji"] = "a single emoji"
	}
	if len(bad) > 0 {
		return Profile{}, httpx.Validation("invalid profile", bad)
	}
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE workspaces SET timezone = $2, company_size = $3, logo_emoji = $4, logo_color = $5, updated_at = now() WHERE id = $1`, a.WorkspaceID, p.Timezone, p.CompanySize, p.LogoEmoji, p.LogoColor); err != nil {
			return err
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "workspace.profile_changed", "workspace", a.WorkspaceID.String(), map[string]any{"timezone": p.Timezone, "company_size": p.CompanySize, "logo_emoji": p.LogoEmoji, "logo_color": p.LogoColor})
	})
	return p, err
}
