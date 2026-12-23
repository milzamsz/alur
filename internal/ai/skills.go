package ai

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Skill is a question kept under a short name.
type Skill struct {
	ID          uuid.UUID `json:"id"`
	Scope       string    `json:"scope"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Prompt      string    `json:"prompt"`
	CreatedAt   time.Time `json:"created_at"`
}

var skillName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,29}$`)

const maxSkills = 30 // per workspace, and per person

func (s *Service) skills(r chi.Router, actor func(*http.Request) tenant.Actor) {
	r.Get("/ai/skills", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		rows, err := s.Pool.Query(r.Context(), `SELECT id, scope, name, description, prompt, created_at FROM ai_skills WHERE workspace_id = $1 AND (scope = 'workspace' OR owner_id = $2) ORDER BY scope DESC, name`, a.WorkspaceID, a.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []Skill{}
		for rows.Next() {
			var k Skill
			if err := rows.Scan(&k.ID, &k.Scope, &k.Name, &k.Description, &k.Prompt, &k.CreatedAt); err != nil {
				return err
			}
			out = append(out, k)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return rows.Err()
	}))
	r.Post("/ai/skills", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		var in Skill
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		in.Name, in.Description, in.Prompt = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(in.Name)), "/"), strings.TrimSpace(in.Description), strings.TrimSpace(in.Prompt)
		bad := map[string]string{}
		if in.Scope != "workspace" && in.Scope != "personal" {
			bad["scope"] = "workspace or personal"
		}
		if !skillName.MatchString(in.Name) {
			bad["name"] = "letters, digits and hyphens, up to 30"
		}
		if len([]rune(in.Description)) > 200 {
			bad["description"] = "at most 200 characters"
		}
		if n := len([]rune(in.Prompt)); n < 3 || n > 500 {
			bad["prompt"] = "3 to 500 characters"
		}
		if len(bad) > 0 {
			return httpx.Validation("invalid skill", bad)
		}
		if in.Scope == "workspace" {
			if err := staff(a); err != nil {
				return err
			}
		}
		var owner any
		if in.Scope == "personal" {
			owner = a.UserID
		}
		var n int
		if err := s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM ai_skills WHERE workspace_id = $1 AND scope = $2 AND owner_id IS NOT DISTINCT FROM $3`, a.WorkspaceID, in.Scope, owner).Scan(&n); err != nil {
			return err
		}
		if n >= maxSkills {
			return httpx.Validation("too many skills", map[string]string{"name": "at most 30"})
		}
		in.ID = uuid.New()
		err := s.Pool.QueryRow(r.Context(), `INSERT INTO ai_skills (id, workspace_id, scope, owner_id, name, description, prompt) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING created_at`,
			in.ID, a.WorkspaceID, in.Scope, owner, in.Name, in.Description, in.Prompt).Scan(&in.CreatedAt)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return httpx.Conflict("a skill with this name exists", map[string]string{"name": "taken"})
		}
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, in)
		return nil
	}))
	r.Delete("/ai/skills/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		// A personal skill is its owner's; a workspace skill is for owners and admins. Anyone else finds nothing.
		tag, err := s.Pool.Exec(r.Context(), `DELETE FROM ai_skills WHERE id = $1 AND workspace_id = $2 AND ((scope = 'personal' AND owner_id = $3) OR (scope = 'workspace' AND $4))`, id, a.WorkspaceID, a.UserID, a.Staff())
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
