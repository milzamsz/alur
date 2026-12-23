// Package stickies keeps quick notes. A sticky is private to its author and belongs to one workspace; nobody else
// reads, changes or deletes it. The text is plain text with a little markup the web app understands, so the server
// only limits its size.
package stickies

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/stickies/stickiesdb"
	"alur.work/v2/internal/tenant"
)

const (
	maxPerPerson = 200
	maxBody      = 10000
	maxSearch    = 100
)

var colors = map[string]bool{"yellow": true, "orange": true, "red": true, "pink": true, "purple": true, "blue": true, "teal": true, "green": true, "gray": true}

// Sticky is the API shape.
type Sticky struct {
	ID        uuid.UUID `json:"id"`
	Body      string    `json:"body"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Service serves stickies.
type Service struct{ Pool *pgxpool.Pool }

func check(body, color *string) error {
	fields := map[string]string{}
	if body != nil && utf8.RuneCountInString(*body) > maxBody {
		fields["body"] = "at most 10000 characters"
	}
	if color != nil && !colors[*color] {
		fields["color"] = "yellow, orange, red, pink, purple, blue, teal, green or gray"
	}
	if len(fields) > 0 {
		return httpx.Validation("invalid sticky", fields)
	}
	return nil
}

// Mount registers the sticky routes behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	idOf := func(r *http.Request) (uuid.UUID, error) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return uuid.Nil, httpx.NotFound()
		}
		return id, nil
	}
	r.Get("/stickies", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		p := stickiesdb.ListParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID}
		if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
			if utf8.RuneCountInString(q) > maxSearch {
				return httpx.Validation("invalid search", map[string]string{"q": "at most 100 characters"})
			}
			p.Q = pgtype.Text{String: q, Valid: true}
		}
		rows, err := stickiesdb.New(s.Pool).List(r.Context(), p)
		if err != nil {
			return err
		}
		items := make([]Sticky, 0, len(rows))
		for _, x := range rows {
			items = append(items, Sticky{ID: x.ID, Body: x.Body, Color: x.Color, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt})
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
	r.Post("/stickies", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Body  string `json:"body"`
			Color string `json:"color"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if in.Color == "" {
			in.Color = "yellow"
		}
		if err := check(&in.Body, &in.Color); err != nil {
			return err
		}
		a := actor(r)
		q := stickiesdb.New(s.Pool)
		n, err := q.Count(r.Context(), stickiesdb.CountParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID})
		if err != nil {
			return err
		}
		if n >= maxPerPerson {
			return httpx.Conflict("too many stickies: delete some", map[string]string{"stickies": "at most 200"})
		}
		x, err := q.Insert(r.Context(), stickiesdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, Body: in.Body, Color: in.Color})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, Sticky{ID: x.ID, Body: x.Body, Color: x.Color, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt})
		return nil
	}))
	r.Patch("/stickies/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := idOf(r)
		if err != nil {
			return err
		}
		var in struct {
			Body  *string `json:"body"`
			Color *string `json:"color"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := check(in.Body, in.Color); err != nil {
			return err
		}
		a := actor(r)
		p := stickiesdb.UpdateParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, ID: id}
		if in.Body != nil {
			p.Body = pgtype.Text{String: *in.Body, Valid: true}
		}
		if in.Color != nil {
			p.Color = pgtype.Text{String: *in.Color, Valid: true}
		}
		x, err := stickiesdb.New(s.Pool).Update(r.Context(), p)
		if err == pgx.ErrNoRows {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, Sticky{ID: x.ID, Body: x.Body, Color: x.Color, CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt})
		return nil
	}))
	r.Delete("/stickies/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := idOf(r)
		if err != nil {
			return err
		}
		a := actor(r)
		n, err := stickiesdb.New(s.Pool).Delete(r.Context(), stickiesdb.DeleteParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
