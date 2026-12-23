package knowledge

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// WikiLabel is a label in use on wiki pages and how many pages carry it.
type WikiLabel struct {
	Label string `json:"label"`
	Count int    `json:"count"`
}

func requireStaff(a tenant.Actor) error {
	if !a.Staff() {
		return httpx.Forbidden("only a workspace owner or admin manages labels")
	}
	return nil
}

// WikiLabels lists the labels on wiki pages (those of the workspace, not of a project), without telling case apart.
func (s *Service) WikiLabels(r *http.Request, a tenant.Actor) ([]WikiLabel, error) {
	if err := requireStaff(a); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(r.Context(), `
		SELECT min(pl.label), count(*) FROM page_labels pl
		JOIN pages p ON p.id = pl.page_id AND p.workspace_id = pl.workspace_id
		WHERE pl.workspace_id = $1 AND p.project_id IS NULL AND p.archived_at IS NULL AND page_allows(p.id, $2, false)
		GROUP BY lower(pl.label) ORDER BY lower(min(pl.label))`, a.WorkspaceID, a.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WikiLabel{}
	for rows.Next() {
		var l WikiLabel
		if err := rows.Scan(&l.Label, &l.Count); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// RenameWikiLabel renames a label on every wiki page. A page that already has the new name keeps one.
func (s *Service) RenameWikiLabel(r *http.Request, a tenant.Actor, from, to string) error {
	if err := requireStaff(a); err != nil {
		return err
	}
	to = strings.TrimSpace(to)
	if to == "" || len([]rune(to)) > 30 {
		return httpx.Validation("invalid label", map[string]string{"name": "1 to 30 characters"})
	}
	return db.Tx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		ctx := r.Context()
		if !strings.EqualFold(from, to) {
			if _, err := tx.Exec(ctx, `
				DELETE FROM page_labels pl USING pages p
				WHERE p.id = pl.page_id AND p.workspace_id = $1 AND p.project_id IS NULL AND lower(pl.label) = lower($2)
				AND EXISTS (SELECT 1 FROM page_labels x WHERE x.page_id = pl.page_id AND lower(x.label) = lower($3))`, a.WorkspaceID, from, to); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `
			UPDATE page_labels pl SET label = $3 FROM pages p
			WHERE p.id = pl.page_id AND p.workspace_id = $1 AND p.project_id IS NULL AND lower(pl.label) = lower($2)`, a.WorkspaceID, from, to)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound()
		}
		return nil
	})
}

// DeleteWikiLabel takes a label off every wiki page.
func (s *Service) DeleteWikiLabel(r *http.Request, a tenant.Actor, name string) error {
	if err := requireStaff(a); err != nil {
		return err
	}
	tag, err := s.Pool.Exec(r.Context(), `
		DELETE FROM page_labels pl USING pages p
		WHERE p.id = pl.page_id AND p.workspace_id = $1 AND p.project_id IS NULL AND lower(pl.label) = lower($2)`, a.WorkspaceID, name)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return httpx.NotFound()
	}
	return nil
}

func (s *Service) mountLabels(r chi.Router, actor func(*http.Request) tenant.Actor) {
	name := func(r *http.Request) string {
		v, err := url.PathUnescape(chi.URLParam(r, "name"))
		if err != nil {
			return chi.URLParam(r, "name")
		}
		return v
	}
	r.Get("/wiki/labels", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.WikiLabels(r, actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Put("/wiki/labels/{name}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Name string `json:"name"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := s.RenameWikiLabel(r, actor(r), name(r), in.Name); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete("/wiki/labels/{name}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		if err := s.DeleteWikiLabel(r, actor(r), name(r)); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
