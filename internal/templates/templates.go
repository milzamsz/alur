// Package templates keeps the templates of a workspace: what to start a project, a work item or a wiki page from. Every
// member may read them; owners and admins write them. Using a template is the client making an ordinary project, work
// item or page from what it holds, with the person's own rights.
package templates

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Template is a kept starting point. Data holds what the kind needs; see clean.
type Template struct {
	ID          uuid.UUID       `json:"id"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Data        json.RawMessage `json:"data"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// Service reads and writes templates.
type Service struct{ Pool *pgxpool.Pool }

const (
	maxPerKind = 50
	maxData    = 100 << 10
)

var priorities = map[string]bool{"urgent": true, "high": true, "medium": true, "low": true, "none": true}
var features = map[string]bool{"views": true, "pages": true, "cycles": true, "modules": true, "intake": true, "milestones": true, "releases": true, "time": true}

func str(m map[string]any, k string, max int) (string, bool) {
	v, ok := m[k]
	if !ok {
		return "", true
	}
	s, isStr := v.(string)
	return strings.TrimSpace(s), isStr && len([]rune(s)) <= max
}

// clean keeps only what a kind of template may hold, checked: whatever else was sent is dropped, and a value out of
// bounds is refused. It returns the data to store.
func clean(kind string, raw json.RawMessage) (json.RawMessage, map[string]string) {
	bad := map[string]string{}
	in := map[string]any{}
	if len(raw) > maxData {
		return nil, map[string]string{"data": "too large"}
	}
	if len(raw) > 0 && json.Unmarshal(raw, &in) != nil {
		return nil, map[string]string{"data": "an object"}
	}
	out := map[string]any{}
	take := func(k string, max int) {
		if v, ok := str(in, k, max); !ok {
			bad[k] = "text of at most " + itoa(max) + " characters"
		} else if v != "" {
			out[k] = v
		}
	}
	switch kind {
	case "project":
		take("description", 5000)
		take("icon", 8)
		if v, _ := str(in, "visibility", 10); v == "public" || v == "private" {
			out["visibility"] = v
		} else if v != "" {
			bad["visibility"] = "public or private"
		}
		if v, _ := str(in, "cover", 12); v != "" {
			out["cover"] = v // checked when a project is made from it
		}
		if f, ok := in["features"].(map[string]any); ok {
			fs := map[string]bool{}
			for k, v := range f {
				b, isBool := v.(bool)
				if !features[k] || !isBool {
					bad["features"] = "known features, each on or off"
					break
				}
				fs[k] = b
			}
			out["features"] = fs
		}
		if l, ok := in["labels"].([]any); ok {
			names := []string{}
			for _, x := range l {
				n, isStr := x.(string)
				n = strings.TrimSpace(n)
				if !isStr || n == "" || len([]rune(n)) > 40 || len(names) >= 20 {
					bad["labels"] = "up to 20 labels of 1 to 40 characters"
					break
				}
				names = append(names, n)
			}
			out["labels"] = names
		}
	case "work_item":
		take("title", 200)
		take("description", 20000)
		if v, _ := str(in, "priority", 10); priorities[v] {
			out["priority"] = v
		} else if v != "" {
			bad["priority"] = "urgent, high, medium, low or none"
		}
	case "page":
		take("title", 200)
		take("content", 100000)
	}
	b, _ := json.Marshal(out)
	return b, bad
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func staff(a tenant.Actor) error {
	if !a.Staff() {
		return httpx.Forbidden("only a workspace owner or admin manages templates")
	}
	return nil
}

type input struct {
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Data        json.RawMessage `json:"data"`
}

func (in *input) check() (json.RawMessage, error) {
	in.Name, in.Description = strings.TrimSpace(in.Name), strings.TrimSpace(in.Description)
	bad := map[string]string{}
	if in.Kind != "project" && in.Kind != "work_item" && in.Kind != "page" {
		bad["kind"] = "project, work_item or page"
	}
	if in.Name == "" || len([]rune(in.Name)) > 80 {
		bad["name"] = "1 to 80 characters"
	}
	if len([]rune(in.Description)) > 300 {
		bad["description"] = "at most 300 characters"
	}
	var data json.RawMessage
	if len(bad) == 0 {
		var more map[string]string
		data, more = clean(in.Kind, in.Data)
		for k, v := range more {
			bad[k] = v
		}
	}
	if len(bad) > 0 {
		return nil, httpx.Validation("invalid template", bad)
	}
	return data, nil
}

// Mount registers the routes of a workspace.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/templates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		kind := r.URL.Query().Get("kind")
		rows, err := s.Pool.Query(r.Context(), `SELECT id, kind, name, description, data, created_at, updated_at FROM workspace_templates WHERE workspace_id = $1 AND ($2 = '' OR kind = $2) ORDER BY kind, lower(name)`, a.WorkspaceID, kind)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []Template{}
		for rows.Next() {
			var t Template
			if err := rows.Scan(&t.ID, &t.Kind, &t.Name, &t.Description, &t.Data, &t.CreatedAt, &t.UpdatedAt); err != nil {
				return err
			}
			out = append(out, t)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return rows.Err()
	}))
	write := func(r *http.Request, create bool, tid uuid.UUID) (Template, error) {
		a := actor(r)
		if err := staff(a); err != nil {
			return Template{}, err
		}
		var in input
		if err := httpx.Decode(r, &in); err != nil {
			return Template{}, err
		}
		data, err := in.check()
		if err != nil {
			return Template{}, err
		}
		t := Template{Kind: in.Kind, Name: in.Name, Description: in.Description, Data: data}
		ctx := r.Context()
		if create {
			var n int
			if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM workspace_templates WHERE workspace_id = $1 AND kind = $2`, a.WorkspaceID, in.Kind).Scan(&n); err != nil {
				return t, err
			}
			if n >= maxPerKind {
				return t, httpx.Validation("too many templates", map[string]string{"name": "at most 50 of a kind"})
			}
			t.ID = uuid.New()
			err = s.Pool.QueryRow(ctx, `INSERT INTO workspace_templates (id, workspace_id, kind, name, description, data, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING created_at, updated_at`,
				t.ID, a.WorkspaceID, t.Kind, t.Name, t.Description, string(data), a.UserID).Scan(&t.CreatedAt, &t.UpdatedAt)
		} else {
			t.ID = tid
			// the kind of a template does not change: a work item template cannot become a page template
			err = s.Pool.QueryRow(ctx, `UPDATE workspace_templates SET name = $3, description = $4, data = $5, updated_at = now() WHERE workspace_id = $1 AND id = $2 AND kind = $6 RETURNING created_at, updated_at`,
				a.WorkspaceID, tid, t.Name, t.Description, string(data), t.Kind).Scan(&t.CreatedAt, &t.UpdatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return t, httpx.NotFound()
			}
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return t, httpx.Conflict("a template with this name exists", map[string]string{"name": "taken"})
		}
		return t, err
	}
	r.Post("/templates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		t, err := write(r, true, uuid.Nil)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, t)
		return nil
	}))
	r.Put("/templates/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		tid, err := id(r)
		if err != nil {
			return err
		}
		t, err := write(r, false, tid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, t)
		return nil
	}))
	r.Delete("/templates/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := staff(a); err != nil {
			return err
		}
		tid, err := id(r)
		if err != nil {
			return err
		}
		tag, err := s.Pool.Exec(r.Context(), `DELETE FROM workspace_templates WHERE workspace_id = $1 AND id = $2`, a.WorkspaceID, tid)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
