// Package home keeps what a person's Home page remembers for them: the links they add and the things they opened
// lately. Both are private to the person and belong to one workspace. Recents are filtered when read: something
// the person can no longer open (a project they lost, an archived item) does not show.
package home

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/home/homedb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/tenant"
)

const (
	maxLinks = 50
	maxTitle = 200
	maxURL   = 2000
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	List(ctx context.Context, a tenant.Actor, includeArchived bool) ([]projects.Project, error)
}

// Service serves quick links and recents.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
}

// Link is the API shape of a quick link.
type Link struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	CreatedAt time.Time `json:"created_at"`
}

// Recent is one thing the person opened lately.
type Recent struct {
	Kind      string    `json:"kind"`
	ID        uuid.UUID `json:"id"`
	Project   string    `json:"project"` // the project code, empty for a page of the workspace wiki
	Label     string    `json:"label"`   // ALUR-12 for a work item, the code for a project or a project page
	Title     string    `json:"title"`
	Sequence  int32     `json:"sequence"`
	VisitedAt time.Time `json:"visited_at"`
}

var kinds = map[string]bool{"work_item": true, "page": true, "project": true}

// cleanLink checks and tidies a link: a title (the address's host when none is given) and an http or https address.
func cleanLink(title, raw string) (string, string, error) {
	fields := map[string]string{}
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(raw) > maxURL {
		fields["url"] = "an http or https address, at most 2000 characters"
	}
	title = strings.TrimSpace(title)
	if title == "" && u != nil {
		title = strings.TrimPrefix(u.Hostname(), "www.")
	}
	if utf8.RuneCountInString(title) > maxTitle {
		fields["title"] = "at most 200 characters"
	}
	if len(fields) > 0 {
		return "", "", httpx.Validation("invalid link", fields)
	}
	return title, raw, nil
}

// Mount registers the routes behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	s.mountFavorites(r)
	idOf := func(r *http.Request) (uuid.UUID, error) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return uuid.Nil, httpx.NotFound()
		}
		return id, nil
	}
	toLink := func(id uuid.UUID, title, u string, at time.Time) Link {
		return Link{ID: id, Title: title, URL: u, CreatedAt: at}
	}

	r.Get("/quick-links", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		rows, err := homedb.New(s.Pool).ListLinks(r.Context(), homedb.ListLinksParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID})
		if err != nil {
			return err
		}
		items := make([]Link, 0, len(rows))
		for _, x := range rows {
			items = append(items, toLink(x.ID, x.Title, x.Url, x.CreatedAt))
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
	r.Post("/quick-links", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Title string `json:"title"`
			URL   string `json:"url"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		title, u, err := cleanLink(in.Title, in.URL)
		if err != nil {
			return err
		}
		a := actor(r)
		q := homedb.New(s.Pool)
		n, err := q.CountLinks(r.Context(), homedb.CountLinksParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID})
		if err != nil {
			return err
		}
		if n >= maxLinks {
			return httpx.Conflict("too many links: delete some", map[string]string{"links": "at most 50"})
		}
		x, err := q.InsertLink(r.Context(), homedb.InsertLinkParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, Title: title, Url: u})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, toLink(x.ID, x.Title, x.Url, x.CreatedAt))
		return nil
	}))
	r.Patch("/quick-links/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := idOf(r)
		if err != nil {
			return err
		}
		var in struct {
			Title *string `json:"title"`
			URL   *string `json:"url"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		a := actor(r)
		p := homedb.UpdateLinkParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, ID: id}
		if in.Title != nil || in.URL != nil {
			title, u := "", ""
			if in.Title != nil {
				title = *in.Title
			}
			if in.URL != nil {
				u = *in.URL
			}
			if in.URL == nil { // only the title changes: check it as a title, keep the address
				if strings.TrimSpace(title) == "" || utf8.RuneCountInString(title) > maxTitle {
					return httpx.Validation("invalid link", map[string]string{"title": "1 to 200 characters"})
				}
				p.Title = pgtype.Text{String: strings.TrimSpace(title), Valid: true}
			} else {
				t, cu, err := cleanLink(title, u)
				if err != nil {
					return err
				}
				p.Url = pgtype.Text{String: cu, Valid: true}
				if in.Title != nil {
					p.Title = pgtype.Text{String: t, Valid: true}
				}
			}
		}
		x, err := homedb.New(s.Pool).UpdateLink(r.Context(), p)
		if err == pgx.ErrNoRows {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, toLink(x.ID, x.Title, x.Url, x.CreatedAt))
		return nil
	}))
	r.Delete("/quick-links/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := idOf(r)
		if err != nil {
			return err
		}
		a := actor(r)
		n, err := homedb.New(s.Pool).DeleteLink(r.Context(), homedb.DeleteLinkParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	r.Post("/recents", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Kind string    `json:"kind"`
			ID   uuid.UUID `json:"id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if !kinds[in.Kind] {
			return httpx.Validation("invalid visit", map[string]string{"kind": "work_item, page or project"})
		}
		a := actor(r)
		q := homedb.New(s.Pool)
		found, err := q.EntityExists(r.Context(), homedb.EntityExistsParams{WorkspaceID: a.WorkspaceID, Column2: in.Kind, ID: in.ID})
		if err != nil {
			return err
		}
		if !found {
			return httpx.NotFound()
		}
		if err := q.RecordVisit(r.Context(), homedb.RecordVisitParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Kind: in.Kind, EntityID: in.ID}); err != nil {
			return err
		}
		if err := q.PruneVisits(r.Context(), homedb.PruneVisitsParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/recents", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		p := homedb.ListRecentsParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Wiki: a.Role != tenant.RoleGuest}
		if k := r.URL.Query().Get("kind"); k != "" {
			if !kinds[k] {
				return httpx.Validation("invalid kind", map[string]string{"kind": "work_item, page or project"})
			}
			p.Kind = pgtype.Text{String: k, Valid: true}
		}
		ps, err := s.Projects.List(r.Context(), a, false)
		if err != nil {
			return err
		}
		p.ProjectIds = make([]uuid.UUID, 0, len(ps))
		for _, x := range ps {
			p.ProjectIds = append(p.ProjectIds, x.ID)
		}
		rows, err := homedb.New(s.Pool).ListRecents(r.Context(), p)
		if err != nil {
			return err
		}
		items := make([]Recent, 0, len(rows))
		for _, x := range rows {
			items = append(items, Recent{Kind: x.Kind, ID: x.ID, Project: x.Project, Label: x.Label, Title: x.Title, Sequence: x.Sequence, VisitedAt: x.VisitedAt})
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
}
