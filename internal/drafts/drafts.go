// Package drafts keeps the work items a person started and did not finish. A draft is private to its author. It
// holds the title, the text and the other fields of the form as they were chosen; the web app publishes it by
// creating the work item the usual way and then deleting the draft, so a draft never bypasses any rule of a work
// item, and an old draft can name a state or person that has since gone without harm.
package drafts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/drafts/draftsdb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
)

const (
	maxPerPerson = 100
	maxTitle     = 500
	maxText      = 20000
	maxData      = 20 * 1024
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
	List(ctx context.Context, a tenant.Actor, includeArchived bool) ([]projects.Project, error)
}

// Service serves drafts.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
}

// Draft is the API shape.
type Draft struct {
	ID          uuid.UUID       `json:"id"`
	Project     *string         `json:"project"` // the project code; null when none was chosen or the person can no longer see it
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Data        json.RawMessage `json:"data"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// Input is what a draft is created or replaced with.
type Input struct {
	Project     string          `json:"project"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Data        json.RawMessage `json:"data"`
}

func (in *Input) check() error {
	fields := map[string]string{}
	if utf8.RuneCountInString(in.Title) > maxTitle {
		fields["title"] = "at most 500 characters"
	}
	if utf8.RuneCountInString(in.Description) > maxText {
		fields["description"] = "at most 20000 characters"
	}
	if len(in.Data) == 0 {
		in.Data = json.RawMessage(`{}`)
	}
	var obj map[string]any
	if len(in.Data) > maxData {
		fields["data"] = "too large"
	} else if err := json.Unmarshal(in.Data, &obj); err != nil || obj == nil {
		fields["data"] = "must be an object"
	}
	if len(fields) > 0 {
		return httpx.Validation("invalid draft", fields)
	}
	return nil
}

func (s *Service) visible(ctx context.Context, a tenant.Actor) (map[uuid.UUID]string, error) {
	ps, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return nil, err
	}
	m := make(map[uuid.UUID]string, len(ps))
	for _, p := range ps {
		m[p.ID] = p.Identifier
	}
	return m, nil
}

func shape(id uuid.UUID, project uuid.NullUUID, title, desc string, data []byte, created, updated time.Time, visible map[uuid.UUID]string) Draft {
	d := Draft{ID: id, Title: title, Description: desc, Data: json.RawMessage(data), CreatedAt: created, UpdatedAt: updated}
	if project.Valid {
		if code, ok := visible[project.UUID]; ok {
			d.Project = &code
		}
	}
	return d
}

// projectID resolves the project a draft is for, which the actor must be able to see. Empty means none.
func (s *Service) projectID(ctx context.Context, a tenant.Actor, ref string) (uuid.NullUUID, error) {
	if ref == "" {
		return uuid.NullUUID{}, nil
	}
	p, err := s.Projects.Authorize(ctx, s.Pool, a, ref, tenant.View)
	if err != nil {
		return uuid.NullUUID{}, err
	}
	return uuid.NullUUID{UUID: p.ID, Valid: true}, nil
}

// List returns the actor's drafts, most recently changed first.
func (s *Service) List(ctx context.Context, a tenant.Actor) ([]Draft, error) {
	rows, err := draftsdb.New(s.Pool).List(ctx, draftsdb.ListParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID})
	if err != nil {
		return nil, err
	}
	vis, err := s.visible(ctx, a)
	if err != nil {
		return nil, err
	}
	out := make([]Draft, 0, len(rows))
	for _, r := range rows {
		out = append(out, shape(r.ID, r.ProjectID, r.Title, r.Description, r.Data, r.CreatedAt, r.UpdatedAt, vis))
	}
	return out, nil
}

// Create keeps a new draft for the actor.
func (s *Service) Create(ctx context.Context, a tenant.Actor, in Input) (Draft, error) {
	if err := in.check(); err != nil {
		return Draft{}, err
	}
	q := draftsdb.New(s.Pool)
	n, err := q.Count(ctx, draftsdb.CountParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID})
	if err != nil {
		return Draft{}, err
	}
	if n >= maxPerPerson {
		return Draft{}, httpx.Conflict("too many drafts: publish or delete some", map[string]string{"drafts": "at most 100"})
	}
	pid, err := s.projectID(ctx, a, in.Project)
	if err != nil {
		return Draft{}, err
	}
	r, err := q.Insert(ctx, draftsdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, ProjectID: pid, Title: in.Title, Description: in.Description, Data: in.Data})
	if err != nil {
		return Draft{}, err
	}
	vis, err := s.visible(ctx, a)
	if err != nil {
		return Draft{}, err
	}
	return shape(r.ID, r.ProjectID, r.Title, r.Description, r.Data, r.CreatedAt, r.UpdatedAt, vis), nil
}

// Replace changes one of the actor's drafts. A draft that is not theirs does not exist.
func (s *Service) Replace(ctx context.Context, a tenant.Actor, id uuid.UUID, in Input) (Draft, error) {
	if err := in.check(); err != nil {
		return Draft{}, err
	}
	pid, err := s.projectID(ctx, a, in.Project)
	if err != nil {
		return Draft{}, err
	}
	r, err := draftsdb.New(s.Pool).Update(ctx, draftsdb.UpdateParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, ID: id, ProjectID: pid, Title: in.Title, Description: in.Description, Data: in.Data})
	if errors.Is(err, pgx.ErrNoRows) {
		return Draft{}, httpx.NotFound()
	}
	if err != nil {
		return Draft{}, err
	}
	vis, err := s.visible(ctx, a)
	if err != nil {
		return Draft{}, err
	}
	return shape(r.ID, r.ProjectID, r.Title, r.Description, r.Data, r.CreatedAt, r.UpdatedAt, vis), nil
}

// Delete removes one of the actor's drafts.
func (s *Service) Delete(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	n, err := draftsdb.New(s.Pool).Delete(ctx, draftsdb.DeleteParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound()
	}
	return nil
}

// Mount registers the draft routes behind tenant.ActorMiddleware, outside the read-only guard for reads only: a
// draft is a change, so it sits inside the guard like any other write.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	idOf := func(r *http.Request) (uuid.UUID, error) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return uuid.Nil, httpx.NotFound()
		}
		return id, nil
	}
	r.Get("/drafts", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		items, err := s.List(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
	r.Post("/drafts", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		d, err := s.Create(r.Context(), actor(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, d)
		return nil
	}))
	r.Put("/drafts/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := idOf(r)
		if err != nil {
			return err
		}
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		d, err := s.Replace(r.Context(), actor(r), id, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, d)
		return nil
	}))
	r.Delete("/drafts/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := idOf(r)
		if err != nil {
			return err
		}
		if err := s.Delete(r.Context(), actor(r), id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
