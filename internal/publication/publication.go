// Package publication publishes a project as a read-only page that anyone with its link can open. What the page shows is
// kept small on purpose: the project's name and description and, for each open work item, its key, title, state and
// priority. It never shows people, comments, descriptions of items, files or anything private.
package publication

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/governance"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/tenant"
)

// Service publishes projects.
type Service struct {
	Pool     *pgxpool.Pool
	Projects *projects.Service
}

// Status says whether a project is published, and at what token.
type Status struct {
	Published bool   `json:"published"`
	Token     string `json:"token"`   // empty when not published
	Allowed   bool   `json:"allowed"` // whether the workspace lets projects be published
}

func newToken() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// Get says how the project is published. Project admins only.
func (s *Service) Get(ctx context.Context, a tenant.Actor, ref string) (Status, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, ref, tenant.Admin)
	if err != nil {
		return Status{}, err
	}
	pol, err := governance.Load(ctx, s.Pool, a.WorkspaceID)
	if err != nil {
		return Status{}, err
	}
	out := Status{Allowed: pol.PublicProjects}
	err = s.Pool.QueryRow(ctx, `SELECT token FROM project_publications WHERE project_id = $1 AND workspace_id = $2`, p.ID, a.WorkspaceID).Scan(&out.Token)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	out.Published = err == nil
	return out, err
}

// Publish makes the page, or with rotate replaces its address (the old one stops working). Project admins only, and only
// where the workspace allows it.
func (s *Service) Publish(ctx context.Context, a tenant.Actor, ref string, rotate bool) (Status, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, ref, tenant.Admin)
	if err != nil {
		return Status{}, err
	}
	pol, err := governance.Load(ctx, s.Pool, a.WorkspaceID)
	if err != nil {
		return Status{}, err
	}
	if !pol.PublicProjects {
		return Status{}, httpx.Forbidden("this workspace does not allow publishing projects")
	}
	tok, err := newToken()
	if err != nil {
		return Status{}, err
	}
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		sql := `INSERT INTO project_publications (project_id, workspace_id, token, created_by) VALUES ($1, $2, $3, $4) ON CONFLICT (project_id) DO NOTHING`
		if rotate {
			sql = `INSERT INTO project_publications (project_id, workspace_id, token, created_by) VALUES ($1, $2, $3, $4) ON CONFLICT (project_id) DO UPDATE SET token = EXCLUDED.token, created_by = EXCLUDED.created_by, created_at = now()`
		}
		if _, err := tx.Exec(ctx, sql, p.ID, a.WorkspaceID, tok, a.UserID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "project.published", "project", p.ID.String(), map[string]any{"rotated": rotate})
	})
	if err != nil {
		return Status{}, err
	}
	return s.Get(ctx, a, ref)
}

// Unpublish takes the page down. Project admins only.
func (s *Service) Unpublish(ctx context.Context, a tenant.Actor, ref string) (Status, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, ref, tenant.Admin)
	if err != nil {
		return Status{}, err
	}
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM project_publications WHERE project_id = $1 AND workspace_id = $2`, p.ID, a.WorkspaceID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "project.unpublished", "project", p.ID.String(), nil)
	})
	if err != nil {
		return Status{}, err
	}
	return s.Get(ctx, a, ref)
}

// PublicState is a column of the published board.
type PublicState struct {
	Name  string `json:"name"`
	Group string `json:"group"`
	Color string `json:"color"`
}

// PublicItem is a work item as the public sees it: no people, no text.
type PublicItem struct {
	Identifier string `json:"identifier"`
	Title      string `json:"title"`
	State      string `json:"state"`
	Priority   string `json:"priority"`
}

// PublicProject is the published page.
type PublicProject struct {
	Workspace   string        `json:"workspace"`
	Name        string        `json:"name"`
	Identifier  string        `json:"identifier"`
	Description string        `json:"description"`
	Icon        string        `json:"icon"`
	Cover       string        `json:"cover"`
	States      []PublicState `json:"states"`
	Items       []PublicItem  `json:"items"`
	Truncated   bool          `json:"truncated"`
}

const maxPublicItems = 300

// Public reads a published project by its token. A token that is not live, a project that was archived and a workspace
// that no longer allows publishing all look the same: not found.
func (s *Service) Public(ctx context.Context, token string) (PublicProject, error) {
	var out PublicProject
	if len(token) != 48 {
		return out, httpx.NotFound()
	}
	var project, workspace [16]byte
	var allowed bool
	err := s.Pool.QueryRow(ctx, `
		SELECT pr.id, pr.workspace_id, w.name, pr.name, pr.identifier, pr.description, pr.icon, pr.cover, COALESCE(pol.public_projects, false)
		FROM project_publications pu
		JOIN projects pr ON pr.id = pu.project_id AND pr.workspace_id = pu.workspace_id
		JOIN workspaces w ON w.id = pr.workspace_id
		LEFT JOIN workspace_policies pol ON pol.workspace_id = pr.workspace_id
		WHERE pu.token = $1 AND pr.archived_at IS NULL`, token).Scan(&project, &workspace, &out.Workspace, &out.Name, &out.Identifier, &out.Description, &out.Icon, &out.Cover, &allowed)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !allowed) {
		return PublicProject{}, httpx.NotFound()
	}
	if err != nil {
		return PublicProject{}, err
	}
	out.States, out.Items = []PublicState{}, []PublicItem{}
	srows, err := s.Pool.Query(ctx, `SELECT name, state_group, color FROM states WHERE project_id = $1 ORDER BY sequence, name`, project)
	if err != nil {
		return PublicProject{}, err
	}
	defer srows.Close()
	for srows.Next() {
		var st PublicState
		if err := srows.Scan(&st.Name, &st.Group, &st.Color); err != nil {
			return PublicProject{}, err
		}
		out.States = append(out.States, st)
	}
	if err := srows.Err(); err != nil {
		return PublicProject{}, err
	}
	irows, err := s.Pool.Query(ctx, `
		SELECT $2::text || '-' || w.sequence, w.title, st.name, w.priority
		FROM work_items w JOIN states st ON st.id = w.state_id
		WHERE w.project_id = $1 AND w.archived_at IS NULL
		ORDER BY w.sequence DESC LIMIT $3`, project, out.Identifier, maxPublicItems+1)
	if err != nil {
		return PublicProject{}, err
	}
	defer irows.Close()
	for irows.Next() {
		var it PublicItem
		if err := irows.Scan(&it.Identifier, &it.Title, &it.State, &it.Priority); err != nil {
			return PublicProject{}, err
		}
		out.Items = append(out.Items, it)
	}
	if len(out.Items) > maxPublicItems {
		out.Items, out.Truncated = out.Items[:maxPublicItems], true
	}
	return out, irows.Err()
}

// Mount registers the routes of a workspace.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	ref := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	r.Get("/projects/{ref}/publication", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		st, err := s.Get(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, st)
		return nil
	}))
	r.Put("/projects/{ref}/publication", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Rotate bool `json:"rotate"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		st, err := s.Publish(r.Context(), actor(r), ref(r), in.Rotate)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, st)
		return nil
	}))
	r.Delete("/projects/{ref}/publication", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		st, err := s.Unpublish(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, st)
		return nil
	}))
}

// MountPublic registers the page anyone with the link may read.
func (s *Service) MountPublic(r chi.Router) {
	r.Get("/public/projects/{token}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		p, err := s.Public(r.Context(), chi.URLParam(r, "token"))
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
}
