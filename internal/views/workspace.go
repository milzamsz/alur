package views

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/views/viewsdb"

	"context"
)

// WorkspaceView is a saved view of the work items of every project the person can see.
type WorkspaceView = View

var stateGroups = map[string]bool{"backlog": true, "unstarted": true, "started": true, "completed": true, "cancelled": true}
var projectCode = regexp.MustCompile(`^[A-Za-z0-9]{1,10}$`)

func outWorkspace(v viewsdb.WorkspaceView, me uuid.UUID) View {
	f := map[string]string{}
	_ = json.Unmarshal(v.Filters, &f)
	return View{v.ID, v.Name, v.Layout, f, v.Visibility, v.OwnerID, v.OwnerID == me, v.UpdatedAt}
}

// checkWorkspaceFilters accepts only the filters the workspace work item list understands.
func checkWorkspaceFilters(f map[string]string) error {
	bad := map[string]string{}
	for k, v := range f {
		switch k {
		case "state_group":
			if !stateGroups[v] {
				bad[k] = "backlog, unstarted, started, completed or cancelled"
			}
		case "priority":
			if !priorities[v] {
				bad[k] = "urgent, high, medium, low or none"
			}
		case "assignee":
			if _, err := uuid.Parse(v); err != nil && v != "me" {
				bad[k] = "me or a person's id"
			}
		case "project":
			if !projectCode.MatchString(v) {
				bad[k] = "a project code"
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

// A guest may keep private views; a shared view is for members.
func sharer(a tenant.Actor) bool { return a.Role != tenant.RoleGuest }

// CreateWorkspaceView saves a view of the workspace.
func (s *Service) CreateWorkspaceView(ctx context.Context, a tenant.Actor, in Input) (View, error) {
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
	if err := checkWorkspaceFilters(in.Filters); err != nil {
		return View{}, err
	}
	vis, layout := "shared", "list"
	if in.Visibility != nil {
		vis = *in.Visibility
	}
	if in.Layout != nil {
		layout = *in.Layout
	}
	if layout != "list" && layout != "board" && layout != "table" {
		return View{}, httpx.Validation("invalid view", map[string]string{"layout": "list, board or table"})
	}
	if vis == "shared" && !sharer(a) {
		return View{}, httpx.Forbidden("a guest keeps private views")
	}
	raw := []byte("{}")
	if in.Filters != nil {
		raw, _ = json.Marshal(in.Filters)
	}
	v, err := viewsdb.New(s.Pool).InsertWorkspaceView(ctx, viewsdb.InsertWorkspaceViewParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, Name: name, Layout: layout, Filters: raw, Visibility: vis, OwnerID: a.UserID})
	if isUnique(err) {
		return View{}, httpx.Conflict("a view with this name exists", map[string]string{"name": "taken"})
	}
	return outWorkspace(v, a.UserID), err
}

// ListWorkspaceViews returns the shared views of the workspace and the person's own private ones.
func (s *Service) ListWorkspaceViews(ctx context.Context, a tenant.Actor) ([]View, error) {
	rows, err := viewsdb.New(s.Pool).ListWorkspaceViews(ctx, viewsdb.ListWorkspaceViewsParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID})
	if err != nil {
		return nil, err
	}
	res := make([]View, 0, len(rows))
	for _, v := range rows {
		res = append(res, outWorkspace(v, a.UserID))
	}
	return res, nil
}

// canChangeWorkspace: the owner may, and a workspace owner or admin may change a shared view that is not theirs.
func canChangeWorkspace(a tenant.Actor, v viewsdb.WorkspaceView) error {
	if v.OwnerID == a.UserID {
		return nil
	}
	if v.Visibility == "shared" && (a.Role == tenant.RoleOwner || a.Role == tenant.RoleAdmin) {
		return nil
	}
	return httpx.Forbidden("only the owner or a workspace admin can change this view")
}

// UpdateWorkspaceView changes a view of the workspace.
func (s *Service) UpdateWorkspaceView(ctx context.Context, a tenant.Actor, id uuid.UUID, in Input) (View, error) {
	q := viewsdb.New(s.Pool)
	cur, err := q.GetWorkspaceView(ctx, viewsdb.GetWorkspaceViewParams{WorkspaceID: a.WorkspaceID, ID: id, OwnerID: a.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, httpx.NotFound()
	}
	if err != nil {
		return View{}, err
	}
	if err := canChangeWorkspace(a, cur); err != nil {
		return View{}, err
	}
	if _, err := in.check(); err != nil {
		return View{}, err
	}
	p := viewsdb.UpdateWorkspaceViewParams{WorkspaceID: a.WorkspaceID, ID: id}
	if in.Name != nil {
		n, err := validName(*in.Name)
		if err != nil {
			return View{}, err
		}
		p.Name = pgtype.Text{String: n, Valid: true}
	}
	if in.Layout != nil {
		if *in.Layout != "list" && *in.Layout != "board" && *in.Layout != "table" {
			return View{}, httpx.Validation("invalid view", map[string]string{"layout": "list, board or table"})
		}
		p.Layout = pgtype.Text{String: *in.Layout, Valid: true}
	}
	if in.Filters != nil {
		if err := checkWorkspaceFilters(in.Filters); err != nil {
			return View{}, err
		}
		p.Filters, _ = json.Marshal(in.Filters)
	}
	if in.Visibility != nil {
		if *in.Visibility == "shared" && !sharer(a) {
			return View{}, httpx.Forbidden("a guest keeps private views")
		}
		p.Visibility = pgtype.Text{String: *in.Visibility, Valid: true}
	}
	v, err := q.UpdateWorkspaceView(ctx, p)
	if isUnique(err) {
		return View{}, httpx.Conflict("a view with this name exists", map[string]string{"name": "taken"})
	}
	return outWorkspace(v, a.UserID), err
}

// DeleteWorkspaceView removes a view of the workspace.
func (s *Service) DeleteWorkspaceView(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	q := viewsdb.New(s.Pool)
	cur, err := q.GetWorkspaceView(ctx, viewsdb.GetWorkspaceViewParams{WorkspaceID: a.WorkspaceID, ID: id, OwnerID: a.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	}
	if err != nil {
		return err
	}
	if err := canChangeWorkspace(a, cur); err != nil {
		return err
	}
	return q.DeleteWorkspaceView(ctx, viewsdb.DeleteWorkspaceViewParams{WorkspaceID: a.WorkspaceID, ID: id})
}

// mountWorkspace registers the routes of the views of the whole workspace.
func (s *Service) mountWorkspace(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	type body struct {
		Name       *string           `json:"name"`
		Layout     *string           `json:"layout"`
		Filters    map[string]string `json:"filters"`
		Visibility *string           `json:"visibility"`
	}
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/views", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.ListWorkspaceViews(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/views", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in body
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.CreateWorkspaceView(r.Context(), actor(r), Input(in))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Patch("/views/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		vid, err := id(r)
		if err != nil {
			return err
		}
		var in body
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.UpdateWorkspaceView(r.Context(), actor(r), vid, Input(in))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/views/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		vid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteWorkspaceView(r.Context(), actor(r), vid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
