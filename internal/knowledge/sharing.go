package knowledge

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Sharing is what a page says about who may read and change it. A page is locked (read-only except for its managers) and
// restricted (seen only by its managers and the people it is shared with). Its managers are its author and the owners and
// admins of the workspace.
type Sharing struct {
	Locked     bool            `json:"locked"`
	Restricted bool            `json:"restricted"`
	CanManage  bool            `json:"can_manage"`
	CanEdit    bool            `json:"can_edit"`
	Members    []SharingMember `json:"members"`
}

// SharingMember is one person a restricted page is shared with.
type SharingMember struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
	Email  string    `json:"email"`
	Role   string    `json:"role"` // view or edit
}

func (s *Service) manages(a tenant.Actor, author uuid.UUID) bool {
	return a.Staff() || author == a.UserID
}

// Sharing reads how a page is shared. Anyone who may read the page sees whether it is locked or restricted and whether
// they may change it; only its managers see the list of people.
func (s *Service) Sharing(r *http.Request, a tenant.Actor, id uuid.UUID) (Sharing, error) {
	out := Sharing{Members: []SharingMember{}}
	err := db.Tx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := s.load(r.Context(), tx, a, id, tenant.View, false)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(r.Context(), `SELECT locked, restricted, page_allows($1, $2, true) FROM pages WHERE id = $1`, id, a.UserID).Scan(&out.Locked, &out.Restricted, &out.CanEdit); err != nil {
			return err
		}
		// The usual rules still apply: a viewer of the project cannot change a page because the page is open.
		if out.CanEdit && s.access(r.Context(), tx, a, nullable(p.ProjectID), tenant.Edit) != nil {
			out.CanEdit = false
		}
		out.CanManage = s.manages(a, p.CreatedBy)
		if !out.CanManage {
			return nil
		}
		rows, err := tx.Query(r.Context(), `
			SELECT u.id, u.name, u.email, x.role FROM page_access x JOIN users u ON u.id = x.user_id
			WHERE x.page_id = $1 ORDER BY lower(u.name), u.id`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m SharingMember
			if err := rows.Scan(&m.UserID, &m.Name, &m.Email, &m.Role); err != nil {
				return err
			}
			out.Members = append(out.Members, m)
		}
		return rows.Err()
	})
	return out, err
}

// SharingChange is the whole of a page's sharing, sent at once.
type SharingChange struct {
	Locked     bool `json:"locked"`
	Restricted bool `json:"restricted"`
	Members    []struct {
		UserID uuid.UUID `json:"user_id"`
		Role   string    `json:"role"`
	} `json:"members"`
}

// SetSharing replaces a page's sharing. Only its managers may. The people named must be members of the workspace, and
// guests cannot be given a page of the wiki, which they never see.
func (s *Service) SetSharing(r *http.Request, a tenant.Actor, id uuid.UUID, in SharingChange) (Sharing, error) {
	if len(in.Members) > 200 {
		return Sharing{}, httpx.Validation("invalid sharing", map[string]string{"members": "at most 200 people"})
	}
	seen := map[uuid.UUID]bool{}
	for _, m := range in.Members {
		if m.Role != "view" && m.Role != "edit" {
			return Sharing{}, httpx.Validation("invalid sharing", map[string]string{"members": "each person is a viewer (view) or an editor (edit)"})
		}
		if seen[m.UserID] {
			return Sharing{}, httpx.Validation("invalid sharing", map[string]string{"members": "a person is listed once"})
		}
		seen[m.UserID] = true
	}
	err := db.Tx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		p, err := s.load(r.Context(), tx, a, id, tenant.View, true)
		if err != nil {
			return err
		}
		if !s.manages(a, p.CreatedBy) {
			return httpx.Forbidden("only the author of a page and the workspace owners and admins can change who it is shared with")
		}
		for _, m := range in.Members {
			var role string
			err := tx.QueryRow(r.Context(), `SELECT role FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, a.WorkspaceID, m.UserID).Scan(&role)
			if err != nil || (role == tenant.RoleGuest && !p.ProjectID.Valid) {
				return httpx.Validation("invalid sharing", map[string]string{"members": "only members of the workspace, and not guests for a wiki page"})
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE pages SET locked = $2, restricted = $3 WHERE id = $1`, id, in.Locked, in.Restricted); err != nil {
			return err
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM page_access WHERE page_id = $1`, id); err != nil {
			return err
		}
		for _, m := range in.Members {
			if _, err := tx.Exec(r.Context(), `INSERT INTO page_access (page_id, workspace_id, user_id, role) VALUES ($1, $2, $3, $4)`, id, a.WorkspaceID, m.UserID, m.Role); err != nil {
				return err
			}
		}
		return audit.Record(r.Context(), tx, a.WorkspaceID, a.UserID, "page.sharing_changed", "page", id.String(), map[string]any{"locked": in.Locked, "restricted": in.Restricted, "people": len(in.Members)})
	})
	if err != nil {
		return Sharing{}, err
	}
	return s.Sharing(r, a, id)
}

func (s *Service) mountSharing(r chi.Router, actor func(*http.Request) tenant.Actor) {
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/pages/{id}/sharing", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		out, err := s.Sharing(r, actor(r), pid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, out)
		return nil
	}))
	r.Put("/pages/{id}/sharing", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		var in SharingChange
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		out, err := s.SetSharing(r, actor(r), pid, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, out)
		return nil
	}))
}
