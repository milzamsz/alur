// Package initiatives owns initiatives: a goal that gathers projects, with a status, a lead, a target date, the
// progress of the work in its projects and a thread of status updates.
package initiatives

import (
	"context"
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

	"alur.work/v2/internal/initiatives/initiativesdb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/tenant"
)

// Gate is the part of the projects module this one needs: the projects a person may see.
type Gate interface {
	List(ctx context.Context, a tenant.Actor, includeArchived bool) ([]projects.Project, error)
}

// Service holds the initiative use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
}

var statuses = map[string]bool{"draft": true, "active": true, "completed": true, "cancelled": true}
var healths = map[string]bool{"on_track": true, "at_risk": true, "off_track": true}

// ProjectRef names a project of an initiative.
type ProjectRef struct {
	ID         uuid.UUID `json:"id"`
	Identifier string    `json:"identifier"`
	Name       string    `json:"name"`
}

// Progress is how far the work is: shares of the work items that were not cancelled.
type Progress struct {
	Items     int `json:"items"`
	Completed int `json:"completed"`
	Started   int `json:"started"`
}

// Initiative is the API shape.
type Initiative struct {
	ID          uuid.UUID    `json:"id"`
	Name        string       `json:"name"`
	Description string       `json:"description"`
	Status      string       `json:"status"`
	TargetDate  *string      `json:"target_date"`
	LeadID      *uuid.UUID   `json:"lead_id"`
	CreatedBy   uuid.UUID    `json:"created_by"`
	Projects    []ProjectRef `json:"projects"`
	Progress    Progress     `json:"progress"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// Update is a status update on an initiative.
type Update struct {
	ID        uuid.UUID `json:"id"`
	AuthorID  uuid.UUID `json:"author_id"`
	Health    string    `json:"health"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Input is what a person supplies. Empty TargetDate or LeadID clears it; nil leaves it.
type Input struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Status      *string `json:"status"`
	TargetDate  *string `json:"target_date"`
	LeadID      *string `json:"lead_id"`
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// editor: a guest reads initiatives and nothing more.
func editor(a tenant.Actor) error {
	if a.Role == tenant.RoleGuest {
		return httpx.Forbidden("a guest cannot change initiatives")
	}
	return nil
}

func (in Input) parse() (name, status pgtype.Text, target pgtype.Date, setTarget bool, lead uuid.NullUUID, setLead bool, desc pgtype.Text, err error) {
	bad := map[string]string{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 120 {
			bad["name"] = "required, at most 120 characters"
		}
		name = pgtype.Text{String: n, Valid: true}
	}
	if in.Description != nil {
		if len(*in.Description) > 5000 {
			bad["description"] = "at most 5000 characters"
		}
		desc = pgtype.Text{String: *in.Description, Valid: true}
	}
	if in.Status != nil {
		if !statuses[*in.Status] {
			bad["status"] = "draft, active, completed or cancelled"
		}
		status = pgtype.Text{String: *in.Status, Valid: true}
	}
	if in.TargetDate != nil {
		setTarget = true
		if t := strings.TrimSpace(*in.TargetDate); t != "" {
			d, e := time.Parse("2006-01-02", t)
			if e != nil {
				bad["target_date"] = "use YYYY-MM-DD"
			}
			target = pgtype.Date{Time: d, Valid: e == nil}
		}
	}
	if in.LeadID != nil {
		setLead = true
		if t := strings.TrimSpace(*in.LeadID); t != "" {
			id, e := uuid.Parse(t)
			if e != nil {
				bad["lead_id"] = "a person's id"
			}
			lead = uuid.NullUUID{UUID: id, Valid: e == nil}
		}
	}
	if len(bad) > 0 {
		err = httpx.Validation("invalid initiative", bad)
	}
	return
}

// leadOK checks that the lead is a member of the workspace.
func (s *Service) leadOK(ctx context.Context, ws uuid.UUID, lead uuid.NullUUID) error {
	if !lead.Valid {
		return nil
	}
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM workspace_members WHERE workspace_id=$1 AND user_id=$2`, ws, lead.UUID).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return httpx.Validation("invalid initiative", map[string]string{"lead_id": "not a member of this workspace"})
	}
	return nil
}

// view builds the API shape; only projects the actor may see are shown and counted.
func (s *Service) view(ctx context.Context, q *initiativesdb.Queries, a tenant.Actor, in initiativesdb.Initiative, linked map[uuid.UUID]bool, visible map[uuid.UUID]ProjectRef) (Initiative, error) {
	out := Initiative{ID: in.ID, Name: in.Name, Description: in.Description, Status: in.Status, CreatedBy: in.CreatedBy, UpdatedAt: in.UpdatedAt, Projects: []ProjectRef{}}
	if in.TargetDate.Valid {
		t := in.TargetDate.Time.Format("2006-01-02")
		out.TargetDate = &t
	}
	if in.LeadID.Valid {
		out.LeadID = &in.LeadID.UUID
	}
	var ids []uuid.UUID
	for id := range linked {
		if p, ok := visible[id]; ok {
			out.Projects = append(out.Projects, p)
			ids = append(ids, id)
		}
	}
	sortRefs(out.Projects)
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Progress(ctx, initiativesdb.ProgressParams{WorkspaceID: a.WorkspaceID, InitiativeID: in.ID, Column3: ids})
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		if r.StateGroup == "cancelled" {
			continue
		}
		out.Progress.Items += int(r.N)
		switch r.StateGroup {
		case "completed":
			out.Progress.Completed += int(r.N)
		case "started":
			out.Progress.Started += int(r.N)
		}
	}
	return out, nil
}

func sortRefs(p []ProjectRef) {
	for i := 1; i < len(p); i++ {
		for j := i; j > 0 && strings.ToLower(p[j].Name) < strings.ToLower(p[j-1].Name); j-- {
			p[j], p[j-1] = p[j-1], p[j]
		}
	}
}

func (s *Service) visible(ctx context.Context, a tenant.Actor) (map[uuid.UUID]ProjectRef, error) {
	ps, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return nil, err
	}
	m := map[uuid.UUID]ProjectRef{}
	for _, p := range ps {
		m[p.ID] = ProjectRef{ID: p.ID, Identifier: p.Identifier, Name: p.Name}
	}
	return m, nil
}

// List returns the initiatives of the workspace.
func (s *Service) List(ctx context.Context, a tenant.Actor) ([]Initiative, error) {
	q := initiativesdb.New(s.Pool)
	rows, err := q.List(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	links, err := q.LinkedProjects(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	vis, err := s.visible(ctx, a)
	if err != nil {
		return nil, err
	}
	by := map[uuid.UUID]map[uuid.UUID]bool{}
	for _, l := range links {
		if by[l.InitiativeID] == nil {
			by[l.InitiativeID] = map[uuid.UUID]bool{}
		}
		by[l.InitiativeID][l.ProjectID] = true
	}
	out := make([]Initiative, 0, len(rows))
	for _, r := range rows {
		v, err := s.view(ctx, q, a, r, by[r.ID], vis)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Get returns one initiative.
func (s *Service) Get(ctx context.Context, a tenant.Actor, id uuid.UUID) (Initiative, error) {
	q := initiativesdb.New(s.Pool)
	r, err := q.Get(ctx, initiativesdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Initiative{}, httpx.NotFound()
	}
	if err != nil {
		return Initiative{}, err
	}
	links, err := q.LinkedProjects(ctx, a.WorkspaceID)
	if err != nil {
		return Initiative{}, err
	}
	mine := map[uuid.UUID]bool{}
	for _, l := range links {
		if l.InitiativeID == id {
			mine[l.ProjectID] = true
		}
	}
	vis, err := s.visible(ctx, a)
	if err != nil {
		return Initiative{}, err
	}
	return s.view(ctx, q, a, r, mine, vis)
}

// Create adds an initiative.
func (s *Service) Create(ctx context.Context, a tenant.Actor, in Input) (Initiative, error) {
	if err := editor(a); err != nil {
		return Initiative{}, err
	}
	if in.Name == nil {
		return Initiative{}, httpx.Validation("invalid initiative", map[string]string{"name": "required"})
	}
	name, status, target, _, lead, _, desc, err := in.parse()
	if err != nil {
		return Initiative{}, err
	}
	if err := s.leadOK(ctx, a.WorkspaceID, lead); err != nil {
		return Initiative{}, err
	}
	st := "draft"
	if status.Valid {
		st = status.String
	}
	r, err := initiativesdb.New(s.Pool).Insert(ctx, initiativesdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, Name: name.String, Description: desc.String, Status: st, TargetDate: target, LeadID: lead, CreatedBy: a.UserID})
	if isUnique(err) {
		return Initiative{}, httpx.Conflict("an initiative with this name exists", map[string]string{"name": "taken"})
	}
	if err != nil {
		return Initiative{}, err
	}
	return s.view(ctx, initiativesdb.New(s.Pool), a, r, nil, nil)
}

// Change edits an initiative.
func (s *Service) Change(ctx context.Context, a tenant.Actor, id uuid.UUID, in Input) (Initiative, error) {
	if err := editor(a); err != nil {
		return Initiative{}, err
	}
	name, status, target, setTarget, lead, setLead, desc, err := in.parse()
	if err != nil {
		return Initiative{}, err
	}
	if err := s.leadOK(ctx, a.WorkspaceID, lead); err != nil {
		return Initiative{}, err
	}
	q := initiativesdb.New(s.Pool)
	_, err = q.Update(ctx, initiativesdb.UpdateParams{WorkspaceID: a.WorkspaceID, ID: id, Name: name, Description: desc, Status: status, SetTarget: setTarget, TargetDate: target, SetLead: setLead, LeadID: lead})
	if errors.Is(err, pgx.ErrNoRows) {
		return Initiative{}, httpx.NotFound()
	}
	if isUnique(err) {
		return Initiative{}, httpx.Conflict("an initiative with this name exists", map[string]string{"name": "taken"})
	}
	if err != nil {
		return Initiative{}, err
	}
	return s.Get(ctx, a, id)
}

// Delete removes an initiative: its creator may, and a workspace owner or admin.
func (s *Service) Delete(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	q := initiativesdb.New(s.Pool)
	r, err := q.Get(ctx, initiativesdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	}
	if err != nil {
		return err
	}
	if r.CreatedBy != a.UserID && a.Role != tenant.RoleOwner && a.Role != tenant.RoleAdmin {
		return httpx.Forbidden("only its creator or a workspace admin can delete an initiative")
	}
	return q.Delete(ctx, initiativesdb.DeleteParams{WorkspaceID: a.WorkspaceID, ID: id})
}

// SetProject links or unlinks a project the person may see.
func (s *Service) SetProject(ctx context.Context, a tenant.Actor, id, project uuid.UUID, on bool) error {
	if err := editor(a); err != nil {
		return err
	}
	q := initiativesdb.New(s.Pool)
	if _, err := q.Get(ctx, initiativesdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	} else if err != nil {
		return err
	}
	if !on {
		return q.UnlinkProject(ctx, initiativesdb.UnlinkProjectParams{WorkspaceID: a.WorkspaceID, InitiativeID: id, ProjectID: project})
	}
	vis, err := s.visible(ctx, a)
	if err != nil {
		return err
	}
	if _, ok := vis[project]; !ok {
		return httpx.NotFound()
	}
	return q.LinkProject(ctx, initiativesdb.LinkProjectParams{InitiativeID: id, ProjectID: project, WorkspaceID: a.WorkspaceID})
}

// PostUpdate adds a status update.
func (s *Service) PostUpdate(ctx context.Context, a tenant.Actor, id uuid.UUID, health, body string) (Update, error) {
	if err := editor(a); err != nil {
		return Update{}, err
	}
	body = strings.TrimSpace(body)
	bad := map[string]string{}
	if !healths[health] {
		bad["health"] = "on_track, at_risk or off_track"
	}
	if body == "" || len(body) > 5000 {
		bad["body"] = "required, at most 5000 characters"
	}
	if len(bad) > 0 {
		return Update{}, httpx.Validation("invalid update", bad)
	}
	q := initiativesdb.New(s.Pool)
	if _, err := q.Get(ctx, initiativesdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return Update{}, httpx.NotFound()
	} else if err != nil {
		return Update{}, err
	}
	u, err := q.InsertUpdate(ctx, initiativesdb.InsertUpdateParams{ID: uuid.New(), InitiativeID: id, WorkspaceID: a.WorkspaceID, AuthorID: a.UserID, Health: health, Body: body})
	return Update{u.ID, u.AuthorID, u.Health, u.Body, u.CreatedAt}, err
}

// Updates lists the status updates, newest first.
func (s *Service) Updates(ctx context.Context, a tenant.Actor, id uuid.UUID) ([]Update, error) {
	q := initiativesdb.New(s.Pool)
	if _, err := q.Get(ctx, initiativesdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound()
	} else if err != nil {
		return nil, err
	}
	rows, err := q.ListUpdates(ctx, initiativesdb.ListUpdatesParams{WorkspaceID: a.WorkspaceID, InitiativeID: id})
	out := make([]Update, 0, len(rows))
	for _, u := range rows {
		out = append(out, Update{u.ID, u.AuthorID, u.Health, u.Body, u.CreatedAt})
	}
	return out, err
}

// Mount registers the routes.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/initiatives", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/initiatives", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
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
	r.Get("/initiatives/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := id(r)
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
	r.Patch("/initiatives/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := id(r)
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
	r.Delete("/initiatives/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := id(r)
		if err != nil {
			return err
		}
		if err := s.Delete(r.Context(), actor(r), i); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	link := func(on bool) http.HandlerFunc {
		return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			i, err := id(r)
			if err != nil {
				return err
			}
			p, err := uuid.Parse(chi.URLParam(r, "project"))
			if err != nil {
				return httpx.NotFound()
			}
			if err := s.SetProject(r.Context(), actor(r), i, p, on); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		})
	}
	r.Put("/initiatives/{id}/projects/{project}", link(true))
	r.Delete("/initiatives/{id}/projects/{project}", link(false))
	r.Get("/initiatives/{id}/updates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := id(r)
		if err != nil {
			return err
		}
		l, err := s.Updates(r.Context(), actor(r), i)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/initiatives/{id}/updates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := id(r)
		if err != nil {
			return err
		}
		var in struct {
			Health string `json:"health"`
			Body   string `json:"body"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		u, err := s.PostUpdate(r.Context(), actor(r), i, in.Health, in.Body)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, u)
		return nil
	}))
}
