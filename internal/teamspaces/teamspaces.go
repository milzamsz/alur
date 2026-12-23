// Package teamspaces owns teamspaces: a named group of people and projects. A teamspace helps to find and follow
// them; it changes nobody's access to a project.
package teamspaces

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/teamspaces/teamspacesdb"
	"alur.work/v2/internal/tenant"
)

// Gate is the part of the projects module this one needs: the projects a person may see.
type Gate interface {
	List(ctx context.Context, a tenant.Actor, includeArchived bool) ([]projects.Project, error)
}

// Service holds the teamspace use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
}

// ProjectRef names a project of a teamspace.
type ProjectRef struct {
	ID         uuid.UUID `json:"id"`
	Identifier string    `json:"identifier"`
	Name       string    `json:"name"`
}

// Member is a person in a teamspace.
type Member struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
}

// Teamspace is the API shape.
type Teamspace struct {
	ID          uuid.UUID    `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	CreatedBy   uuid.UUID    `json:"created_by"`
	Members     []Member     `json:"members"`
	Projects    []ProjectRef `json:"projects"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// Input is what a person supplies.
type Input struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func editor(a tenant.Actor) error {
	if a.Role == tenant.RoleGuest {
		return httpx.Forbidden("a guest cannot change teamspaces")
	}
	return nil
}

func (in Input) check() (name, desc pgtype.Text, err error) {
	bad := map[string]string{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 80 {
			bad["name"] = "required, at most 80 characters"
		}
		name = pgtype.Text{String: n, Valid: true}
	}
	if in.Description != nil {
		if len(*in.Description) > 2000 {
			bad["description"] = "at most 2000 characters"
		}
		desc = pgtype.Text{String: *in.Description, Valid: true}
	}
	if len(bad) > 0 {
		err = httpx.Validation("invalid teamspace", bad)
	}
	return
}

// build assembles teamspaces from their rows. A guest does not get the people, as a guest does not get the
// member list of the workspace; projects the person may not see are left out.
func (s *Service) build(ctx context.Context, a tenant.Actor, rows []teamspacesdb.Teamspace) ([]Teamspace, error) {
	q := teamspacesdb.New(s.Pool)
	mem, err := q.Members(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	links, err := q.Projects(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	ps, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return nil, err
	}
	vis := map[uuid.UUID]ProjectRef{}
	for _, p := range ps {
		vis[p.ID] = ProjectRef{ID: p.ID, Identifier: p.Identifier, Name: p.Name}
	}
	out := make([]Teamspace, 0, len(rows))
	idx := map[uuid.UUID]int{}
	for _, r := range rows {
		idx[r.ID] = len(out)
		out = append(out, Teamspace{ID: r.ID, Name: r.Name, Description: r.Description, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt, Members: []Member{}, Projects: []ProjectRef{}})
	}
	if a.Role != tenant.RoleGuest {
		for _, m := range mem {
			if i, ok := idx[m.TeamspaceID]; ok {
				out[i].Members = append(out[i].Members, Member{m.UserID, m.Person})
			}
		}
	}
	for _, l := range links {
		if i, ok := idx[l.TeamspaceID]; ok {
			if p, ok := vis[l.ProjectID]; ok {
				out[i].Projects = append(out[i].Projects, p)
			}
		}
	}
	for i := range out {
		sort.Slice(out[i].Projects, func(x, y int) bool {
			return strings.ToLower(out[i].Projects[x].Name) < strings.ToLower(out[i].Projects[y].Name)
		})
	}
	return out, nil
}

// List returns the teamspaces of the workspace by name.
func (s *Service) List(ctx context.Context, a tenant.Actor) ([]Teamspace, error) {
	rows, err := teamspacesdb.New(s.Pool).List(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	return s.build(ctx, a, rows)
}

// Get returns one teamspace.
func (s *Service) Get(ctx context.Context, a tenant.Actor, id uuid.UUID) (Teamspace, error) {
	r, err := teamspacesdb.New(s.Pool).Get(ctx, teamspacesdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Teamspace{}, httpx.NotFound()
	}
	if err != nil {
		return Teamspace{}, err
	}
	l, err := s.build(ctx, a, []teamspacesdb.Teamspace{r})
	if err != nil {
		return Teamspace{}, err
	}
	return l[0], nil
}

// Create adds a teamspace; its maker is its first member.
func (s *Service) Create(ctx context.Context, a tenant.Actor, in Input) (Teamspace, error) {
	if err := editor(a); err != nil {
		return Teamspace{}, err
	}
	if in.Name == nil {
		return Teamspace{}, httpx.Validation("invalid teamspace", map[string]string{"name": "required"})
	}
	name, desc, err := in.check()
	if err != nil {
		return Teamspace{}, err
	}
	q := teamspacesdb.New(s.Pool)
	r, err := q.Insert(ctx, teamspacesdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, Name: name.String, Description: desc.String, CreatedBy: a.UserID})
	if isUnique(err) {
		return Teamspace{}, httpx.Conflict("a teamspace with this name exists", map[string]string{"name": "taken"})
	}
	if err != nil {
		return Teamspace{}, err
	}
	if err := q.AddMember(ctx, teamspacesdb.AddMemberParams{TeamspaceID: r.ID, UserID: a.UserID, WorkspaceID: a.WorkspaceID}); err != nil {
		return Teamspace{}, err
	}
	return s.Get(ctx, a, r.ID)
}

// Change edits a teamspace.
func (s *Service) Change(ctx context.Context, a tenant.Actor, id uuid.UUID, in Input) (Teamspace, error) {
	if err := editor(a); err != nil {
		return Teamspace{}, err
	}
	name, desc, err := in.check()
	if err != nil {
		return Teamspace{}, err
	}
	_, err = teamspacesdb.New(s.Pool).Update(ctx, teamspacesdb.UpdateParams{WorkspaceID: a.WorkspaceID, ID: id, Name: name, Description: desc})
	if errors.Is(err, pgx.ErrNoRows) {
		return Teamspace{}, httpx.NotFound()
	}
	if isUnique(err) {
		return Teamspace{}, httpx.Conflict("a teamspace with this name exists", map[string]string{"name": "taken"})
	}
	if err != nil {
		return Teamspace{}, err
	}
	return s.Get(ctx, a, id)
}

// Delete removes a teamspace: its maker may, and a workspace owner or admin.
func (s *Service) Delete(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	q := teamspacesdb.New(s.Pool)
	r, err := q.Get(ctx, teamspacesdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	}
	if err != nil {
		return err
	}
	if r.CreatedBy != a.UserID && a.Role != tenant.RoleOwner && a.Role != tenant.RoleAdmin {
		return httpx.Forbidden("only its maker or a workspace admin can delete a teamspace")
	}
	return q.Delete(ctx, teamspacesdb.DeleteParams{WorkspaceID: a.WorkspaceID, ID: id})
}

func (s *Service) exists(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	_, err := teamspacesdb.New(s.Pool).Get(ctx, teamspacesdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	}
	return err
}

// SetMember puts a member of the workspace into the teamspace, or takes them out.
func (s *Service) SetMember(ctx context.Context, a tenant.Actor, id, user uuid.UUID, on bool) error {
	if err := editor(a); err != nil {
		return err
	}
	if err := s.exists(ctx, a, id); err != nil {
		return err
	}
	q := teamspacesdb.New(s.Pool)
	if !on {
		return q.RemoveMember(ctx, teamspacesdb.RemoveMemberParams{WorkspaceID: a.WorkspaceID, TeamspaceID: id, UserID: user})
	}
	n, err := q.IsWorkspaceMember(ctx, teamspacesdb.IsWorkspaceMemberParams{WorkspaceID: a.WorkspaceID, UserID: user})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound()
	}
	return q.AddMember(ctx, teamspacesdb.AddMemberParams{TeamspaceID: id, UserID: user, WorkspaceID: a.WorkspaceID})
}

// SetProject puts a project the person may see into the teamspace, or takes it out.
func (s *Service) SetProject(ctx context.Context, a tenant.Actor, id, project uuid.UUID, on bool) error {
	if err := editor(a); err != nil {
		return err
	}
	if err := s.exists(ctx, a, id); err != nil {
		return err
	}
	q := teamspacesdb.New(s.Pool)
	if !on {
		return q.RemoveProject(ctx, teamspacesdb.RemoveProjectParams{WorkspaceID: a.WorkspaceID, TeamspaceID: id, ProjectID: project})
	}
	ps, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return err
	}
	for _, p := range ps {
		if p.ID == project {
			return q.AddProject(ctx, teamspacesdb.AddProjectParams{TeamspaceID: id, ProjectID: project, WorkspaceID: a.WorkspaceID})
		}
	}
	return httpx.NotFound()
}

// Mount registers the routes.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	uid := func(r *http.Request, name string) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, name))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/teamspaces", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/teamspaces", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Create(r.Context(), actor(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Get("/teamspaces/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		v, err := s.Get(r.Context(), actor(r), i)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Patch("/teamspaces/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Change(r.Context(), actor(r), i, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/teamspaces/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		if err := s.Delete(r.Context(), actor(r), i); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	link := func(param string, on bool, set func(ctx context.Context, a tenant.Actor, id, other uuid.UUID, on bool) error) http.HandlerFunc {
		return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			i, err := uid(r, "id")
			if err != nil {
				return err
			}
			o, err := uid(r, param)
			if err != nil {
				return err
			}
			if err := set(r.Context(), actor(r), i, o, on); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		})
	}
	r.Put("/teamspaces/{id}/members/{user}", link("user", true, s.SetMember))
	r.Delete("/teamspaces/{id}/members/{user}", link("user", false, s.SetMember))
	r.Put("/teamspaces/{id}/projects/{project}", link("project", true, s.SetProject))
	r.Delete("/teamspaces/{id}/projects/{project}", link("project", false, s.SetProject))
}
