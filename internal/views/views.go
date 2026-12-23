// Package views owns saved views: named filters and a layout on a project's work items.
package views

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/views/viewsdb"
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
}

// Service holds the view use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
}

// View is the API shape.
type View struct {
	ID         uuid.UUID         `json:"id"`
	Name       string            `json:"name"`
	Layout     string            `json:"layout"`
	Filters    map[string]string `json:"filters"`
	Visibility string            `json:"visibility"`
	OwnerID    uuid.UUID         `json:"owner_id"`
	Mine       bool              `json:"mine"`
	UpdatedAt  time.Time         `json:"updated_at"`
}

var priorities = map[string]bool{"urgent": true, "high": true, "medium": true, "low": true, "none": true}

func out(v viewsdb.View, me uuid.UUID) View {
	f := map[string]string{}
	_ = json.Unmarshal(v.Filters, &f)
	return View{v.ID, v.Name, v.Layout, f, v.Visibility, v.OwnerID, v.OwnerID == me, v.UpdatedAt}
}

// checkFilters accepts only the filters the work item list understands, with valid values.
func checkFilters(f map[string]string) error {
	bad := map[string]string{}
	for k, v := range f {
		switch k {
		case "state", "cycle", "module":
			if _, err := uuid.Parse(v); err != nil {
				bad[k] = "not a valid id"
			}
		case "priority":
			if !priorities[v] {
				bad[k] = "urgent, high, medium, low or none"
			}
		case "assignee":
			if _, err := uuid.Parse(v); err != nil && v != "me" {
				bad[k] = "me or a person's id"
			}
		case "q":
			if len(v) > 200 {
				bad[k] = "at most 200 characters"
			}
		default:
			bad[k] = "unknown filter"
		}
	}
	if len(bad) > 0 {
		return httpx.Validation("invalid filters", bad)
	}
	return nil
}

func validName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || len(n) > 80 {
		return "", httpx.Validation("invalid view", map[string]string{"name": "required, at most 80 characters"})
	}
	return n, nil
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// Input is what a person supplies.
type Input struct {
	Name       *string
	Layout     *string
	Filters    map[string]string
	Visibility *string
}

var layouts = map[string]bool{"list": true, "board": true, "table": true, "calendar": true, "timeline": true}

func (in Input) check() (map[string]string, error) {
	f := map[string]string{}
	if in.Layout != nil && !layouts[*in.Layout] {
		f["layout"] = "list, board, table, calendar or timeline"
	}
	if in.Visibility != nil && *in.Visibility != "shared" && *in.Visibility != "private" {
		f["visibility"] = "shared or private"
	}
	if len(f) > 0 {
		return f, httpx.Validation("invalid view", f)
	}
	return f, nil
}

// Create saves a view. A private view needs only view access to the project; a shared one needs edit access.
func (s *Service) Create(ctx context.Context, a tenant.Actor, projectRef string, in Input) (View, error) {
	if in.Name == nil {
		return View{}, httpx.Validation("invalid view", map[string]string{"name": "required"})
	}
	name, err := validName(*in.Name)
	if err != nil {
		return View{}, err
	}
	if _, err := in.check(); err != nil {
		return View{}, err
	}
	if err := checkFilters(in.Filters); err != nil {
		return View{}, err
	}
	vis, layout := "shared", "list"
	if in.Visibility != nil {
		vis = *in.Visibility
	}
	if in.Layout != nil {
		layout = *in.Layout
	}
	need := tenant.Edit
	if vis == "private" {
		need = tenant.View
	}
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, need)
	if err != nil {
		return View{}, err
	}
	raw, _ := json.Marshal(in.Filters)
	if in.Filters == nil {
		raw = []byte("{}")
	}
	v, err := viewsdb.New(s.Pool).Insert(ctx, viewsdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Name: name, Layout: layout, Filters: raw, Visibility: vis, OwnerID: a.UserID})
	if isUnique(err) {
		return View{}, httpx.Conflict("a view with this name exists", map[string]string{"name": "taken"})
	}
	return out(v, a.UserID), err
}

// List returns the shared views and the person's own private ones.
func (s *Service) List(ctx context.Context, a tenant.Actor, projectRef string) ([]View, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := viewsdb.New(s.Pool).List(ctx, viewsdb.ListParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, OwnerID: a.UserID})
	if err != nil {
		return nil, err
	}
	res := make([]View, 0, len(rows))
	for _, v := range rows {
		res = append(res, out(v, a.UserID))
	}
	return res, nil
}

// Get returns one view. Someone else's private view looks absent.
func (s *Service) Get(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) (View, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return View{}, err
	}
	v, err := viewsdb.New(s.Pool).Get(ctx, viewsdb.GetParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id, OwnerID: a.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, httpx.NotFound()
	}
	return out(v, a.UserID), err
}

// canChange: the owner may, and a project admin may change a shared view that is not theirs.
func (s *Service) canChange(ctx context.Context, a tenant.Actor, projectRef string, v viewsdb.View) error {
	if v.OwnerID == a.UserID {
		return nil
	}
	if v.Visibility == "shared" {
		if _, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin); err == nil {
			return nil
		}
	}
	return httpx.Forbidden("only the owner or a project admin can change this view")
}

// Update changes a view. Making a view shared needs edit access to the project.
func (s *Service) Update(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID, in Input) (View, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return View{}, err
	}
	q := viewsdb.New(s.Pool)
	cur, err := q.Get(ctx, viewsdb.GetParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id, OwnerID: a.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, httpx.NotFound()
	}
	if err != nil {
		return View{}, err
	}
	if err := s.canChange(ctx, a, projectRef, cur); err != nil {
		return View{}, err
	}
	if _, err := in.check(); err != nil {
		return View{}, err
	}
	p := viewsdb.UpdateParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id}
	if in.Name != nil {
		n, err := validName(*in.Name)
		if err != nil {
			return View{}, err
		}
		p.Name = pgtype.Text{String: n, Valid: true}
	}
	if in.Layout != nil {
		p.Layout = pgtype.Text{String: *in.Layout, Valid: true}
	}
	if in.Filters != nil {
		if err := checkFilters(in.Filters); err != nil {
			return View{}, err
		}
		p.Filters, _ = json.Marshal(in.Filters)
	}
	if in.Visibility != nil {
		if *in.Visibility == "shared" && cur.Visibility == "private" {
			if _, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Edit); err != nil {
				return View{}, err
			}
		}
		p.Visibility = pgtype.Text{String: *in.Visibility, Valid: true}
	}
	v, err := q.Update(ctx, p)
	if isUnique(err) {
		return View{}, httpx.Conflict("a view with this name exists", map[string]string{"name": "taken"})
	}
	return out(v, a.UserID), err
}

// Delete removes a view.
func (s *Service) Delete(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) error {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return err
	}
	q := viewsdb.New(s.Pool)
	cur, err := q.Get(ctx, viewsdb.GetParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id, OwnerID: a.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	}
	if err != nil {
		return err
	}
	if err := s.canChange(ctx, a, projectRef, cur); err != nil {
		return err
	}
	return q.Delete(ctx, viewsdb.DeleteParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id})
}

// Mount registers the view routes behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	s.mountWorkspace(r)
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	ref := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	type body struct {
		Name       *string           `json:"name"`
		Layout     *string           `json:"layout"`
		Filters    map[string]string `json:"filters"`
		Visibility *string           `json:"visibility"`
	}
	r.Get("/projects/{ref}/views", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/projects/{ref}/views", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in body
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Create(r.Context(), actor(r), ref(r), Input(in))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Get("/projects/{ref}/views/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		vid, err := id(r)
		if err != nil {
			return err
		}
		v, err := s.Get(r.Context(), actor(r), ref(r), vid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Patch("/projects/{ref}/views/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		vid, err := id(r)
		if err != nil {
			return err
		}
		var in body
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Update(r.Context(), actor(r), ref(r), vid, Input(in))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/projects/{ref}/views/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		vid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.Delete(r.Context(), actor(r), ref(r), vid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
