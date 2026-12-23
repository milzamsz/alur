// Package releases owns the releases of a project: a version with a day, notes and the work items that went into it.
package releases

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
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
	"alur.work/v2/internal/releases/releasesdb"
	"alur.work/v2/internal/tenant"
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
}

// Service holds the release use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
}

// Release is the API shape of a release in a list.
type Release struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Notes       string     `json:"notes"`
	Status      string     `json:"status"`
	ReleaseDate *string    `json:"release_date"`
	ReleasedAt  *time.Time `json:"released_at"`
	Items       int        `json:"items"`
	Completed   int        `json:"completed"`
	CreatedBy   uuid.UUID  `json:"created_by"`
}

// Item is a work item in a release.
type Item struct {
	Key        string `json:"key"` // such as ALUR-12
	Title      string `json:"title"`
	StateGroup string `json:"state_group"`
}

// Detail is a release with its work items.
type Detail struct {
	Release
	WorkItems []Item `json:"work_items"`
}

// Input is what a person supplies. An empty ReleaseDate clears it.
type Input struct {
	Name        *string `json:"name"`
	Notes       *string `json:"notes"`
	Status      *string `json:"status"`
	ReleaseDate *string `json:"release_date"`
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func day(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	s := d.Time.Format("2006-01-02")
	return &s
}

func (in Input) check() (name, notes, status pgtype.Text, date pgtype.Date, setDate bool, err error) {
	bad := map[string]string{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 80 {
			bad["name"] = "required, at most 80 characters"
		}
		name = pgtype.Text{String: n, Valid: true}
	}
	if in.Notes != nil {
		if len(*in.Notes) > 20000 {
			bad["notes"] = "at most 20000 characters"
		}
		notes = pgtype.Text{String: *in.Notes, Valid: true}
	}
	if in.Status != nil {
		if *in.Status != "planned" && *in.Status != "released" {
			bad["status"] = "planned or released"
		}
		status = pgtype.Text{String: *in.Status, Valid: true}
	}
	if in.ReleaseDate != nil {
		setDate = true
		if t := strings.TrimSpace(*in.ReleaseDate); t != "" {
			d, e := time.Parse("2006-01-02", t)
			if e != nil {
				bad["release_date"] = "use YYYY-MM-DD"
			}
			date = pgtype.Date{Time: d, Valid: e == nil}
		}
	}
	if len(bad) > 0 {
		err = httpx.Validation("invalid release", bad)
	}
	return
}

func fromRow(r releasesdb.Release, items, completed int32) Release {
	out := Release{ID: r.ID, Name: r.Name, Notes: r.Notes, Status: r.Status, ReleaseDate: day(r.ReleaseDate), Items: int(items), Completed: int(completed), CreatedBy: r.CreatedBy}
	if r.ReleasedAt.Valid {
		out.ReleasedAt = &r.ReleasedAt.Time
	}
	return out
}

// List returns a project's releases: the coming ones first by day, then those that are out.
func (s *Service) List(ctx context.Context, a tenant.Actor, project string) ([]Release, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := releasesdb.New(s.Pool).List(ctx, releasesdb.ListParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(releasesdb.Release{ID: r.ID, Name: r.Name, Notes: r.Notes, Status: r.Status, ReleaseDate: r.ReleaseDate, ReleasedAt: r.ReleasedAt, CreatedBy: r.CreatedBy}, r.Items, r.Completed))
	}
	return out, nil
}

// Create adds a planned release.
func (s *Service) Create(ctx context.Context, a tenant.Actor, project string, in Input) (Release, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.Edit)
	if err != nil {
		return Release{}, err
	}
	if in.Name == nil {
		return Release{}, httpx.Validation("invalid release", map[string]string{"name": "required"})
	}
	name, notes, _, date, _, err := in.check()
	if err != nil {
		return Release{}, err
	}
	r, err := releasesdb.New(s.Pool).Insert(ctx, releasesdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Name: name.String, Notes: notes.String, ReleaseDate: date, CreatedBy: a.UserID})
	if isUnique(err) {
		return Release{}, httpx.Conflict("a release with this name exists", map[string]string{"name": "taken"})
	}
	return fromRow(r, 0, 0), err
}

// Get returns a release with its work items.
func (s *Service) Get(ctx context.Context, a tenant.Actor, project string, id uuid.UUID) (Detail, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.View)
	if err != nil {
		return Detail{}, err
	}
	q := releasesdb.New(s.Pool)
	r, err := q.Get(ctx, releasesdb.GetParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, httpx.NotFound()
	}
	if err != nil {
		return Detail{}, err
	}
	rows, err := q.Items(ctx, releasesdb.ItemsParams{WorkspaceID: a.WorkspaceID, ReleaseID: id})
	if err != nil {
		return Detail{}, err
	}
	d := Detail{WorkItems: make([]Item, 0, len(rows))}
	done := 0
	for _, w := range rows {
		d.WorkItems = append(d.WorkItems, Item{fmt.Sprintf("%s-%d", p.Identifier, w.Sequence), w.Title, w.StateGroup})
		if w.StateGroup == "completed" {
			done++
		}
	}
	d.Release = fromRow(r, int32(len(rows)), int32(done)) // #nosec G115 -- a release holds far fewer than 2^31 items
	return d, nil
}

// Change edits a release; setting it to released stamps the moment, and back to planned clears it.
func (s *Service) Change(ctx context.Context, a tenant.Actor, project string, id uuid.UUID, in Input) (Detail, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.Edit)
	if err != nil {
		return Detail{}, err
	}
	name, notes, status, date, setDate, err := in.check()
	if err != nil {
		return Detail{}, err
	}
	_, err = releasesdb.New(s.Pool).Update(ctx, releasesdb.UpdateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id, Name: name, Notes: notes, Status: status, SetDate: setDate, ReleaseDate: date})
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, httpx.NotFound()
	}
	if isUnique(err) {
		return Detail{}, httpx.Conflict("a release with this name exists", map[string]string{"name": "taken"})
	}
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, a, project, id)
}

// Delete removes a release; its work items stay.
func (s *Service) Delete(ctx context.Context, a tenant.Actor, project string, id uuid.UUID) error {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.Edit)
	if err != nil {
		return err
	}
	q := releasesdb.New(s.Pool)
	if _, err := q.Get(ctx, releasesdb.GetParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	} else if err != nil {
		return err
	}
	return q.Delete(ctx, releasesdb.DeleteParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
}

// SetItem puts a work item of the project into the release, or takes it out.
func (s *Service) SetItem(ctx context.Context, a tenant.Actor, project string, id uuid.UUID, seq int32, on bool) error {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.Edit)
	if err != nil {
		return err
	}
	q := releasesdb.New(s.Pool)
	if _, err := q.Get(ctx, releasesdb.GetParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	} else if err != nil {
		return err
	}
	wid, err := q.ItemBySequence(ctx, releasesdb.ItemBySequenceParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Sequence: seq})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	}
	if err != nil {
		return err
	}
	if !on {
		return q.RemoveItem(ctx, releasesdb.RemoveItemParams{WorkspaceID: a.WorkspaceID, ReleaseID: id, WorkItemID: wid})
	}
	return q.AddItem(ctx, releasesdb.AddItemParams{ReleaseID: id, WorkItemID: wid, WorkspaceID: a.WorkspaceID})
}

// Mount registers the routes.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	rid := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	ref := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	r.Get("/projects/{ref}/releases", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/projects/{ref}/releases", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Create(r.Context(), actor(r), ref(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Get("/projects/{ref}/releases/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := rid(r)
		if err != nil {
			return err
		}
		v, err := s.Get(r.Context(), actor(r), ref(r), i)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Patch("/projects/{ref}/releases/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := rid(r)
		if err != nil {
			return err
		}
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Change(r.Context(), actor(r), ref(r), i, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/projects/{ref}/releases/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := rid(r)
		if err != nil {
			return err
		}
		if err := s.Delete(r.Context(), actor(r), ref(r), i); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	item := func(on bool) http.HandlerFunc {
		return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			i, err := rid(r)
			if err != nil {
				return err
			}
			n, err := strconv.ParseInt(chi.URLParam(r, "seq"), 10, 32)
			if err != nil || n < 1 {
				return httpx.NotFound()
			}
			if err := s.SetItem(r.Context(), actor(r), ref(r), i, int32(n), on); err != nil { // #nosec G115 -- parsed with bitSize 32
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		})
	}
	r.Put("/projects/{ref}/releases/{id}/items/{seq}", item(true))
	r.Delete("/projects/{ref}/releases/{id}/items/{seq}", item(false))
}
