package ai

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"errors"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Memory is a fact the workspace asks the assistant to keep in mind.
type Memory struct {
	ID        uuid.UUID `json:"id"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Agent is a named way of working: standing instructions chosen when asking.
type Agent struct {
	ID           uuid.UUID `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	Instructions string    `json:"instructions"`
	Triggers     []Trigger `json:"triggers"`
}

// check trims and validates what a person wrote for an agent. It returns the problems by field.
func (g *Agent) check() map[string]string {
	g.Name, g.Description, g.Instructions = strings.TrimSpace(g.Name), strings.TrimSpace(g.Description), strings.TrimSpace(g.Instructions)
	bad := map[string]string{}
	if g.Name == "" || len([]rune(g.Name)) > 60 {
		bad["name"] = "1 to 60 characters"
	}
	if len([]rune(g.Description)) > 300 {
		bad["description"] = "at most 300 characters"
	}
	if g.Instructions == "" || len([]rune(g.Instructions)) > 2000 {
		bad["instructions"] = "1 to 2000 characters"
	}
	if g.Triggers == nil {
		g.Triggers = []Trigger{}
	}
	if len(g.Triggers) > maxTriggers {
		bad["triggers"] = "at most 3"
	}
	seen := map[string]bool{}
	for i, t := range g.Triggers {
		switch t.Kind {
		case "mention", "item_created":
			g.Triggers[i].Every = ""
		case "schedule":
			if t.Every != "daily" && t.Every != "weekly" {
				bad["triggers"] = "a schedule is daily or weekly"
			}
		default:
			bad["triggers"] = "a trigger is a mention, a new work item or a schedule"
		}
		if seen[t.Kind] {
			bad["triggers"] = "each kind of trigger once"
		}
		seen[t.Kind] = true
	}
	return bad
}

const maxMemories, maxAgents = 50, 20

func staff(a tenant.Actor) error {
	if !a.Staff() {
		return httpx.Forbidden("only a workspace owner or admin can teach the assistant")
	}
	return nil
}

func teach(s *Service, r chi.Router, actor func(*http.Request) tenant.Actor) {
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/ai/memories", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := s.on(r.Context(), a.WorkspaceID); err != nil {
			return err
		}
		if err := staff(a); err != nil {
			return err
		}
		rows, err := s.Pool.Query(r.Context(), `SELECT id, body, created_at FROM ai_memories WHERE workspace_id = $1 ORDER BY created_at, id`, a.WorkspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []Memory{}
		for rows.Next() {
			var m Memory
			if err := rows.Scan(&m.ID, &m.Body, &m.CreatedAt); err != nil {
				return err
			}
			out = append(out, m)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return rows.Err()
	}))
	r.Post("/ai/memories", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := s.on(r.Context(), a.WorkspaceID); err != nil {
			return err
		}
		if err := staff(a); err != nil {
			return err
		}
		var in struct {
			Body string `json:"body"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		in.Body = strings.TrimSpace(in.Body)
		if in.Body == "" || len([]rune(in.Body)) > 500 {
			return httpx.Validation("invalid memory", map[string]string{"body": "1 to 500 characters"})
		}
		var n int
		if err := s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM ai_memories WHERE workspace_id = $1`, a.WorkspaceID).Scan(&n); err != nil {
			return err
		}
		if n >= maxMemories {
			return httpx.Validation("too many memories", map[string]string{"body": "at most 50"})
		}
		m := Memory{ID: uuid.New(), Body: in.Body}
		if err := s.Pool.QueryRow(r.Context(), `INSERT INTO ai_memories (id, workspace_id, body, created_by) VALUES ($1, $2, $3, $4) RETURNING created_at`, m.ID, a.WorkspaceID, m.Body, a.UserID).Scan(&m.CreatedAt); err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, m)
		return nil
	}))
	r.Delete("/ai/memories/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := s.on(r.Context(), a.WorkspaceID); err != nil {
			return err
		}
		if err := staff(a); err != nil {
			return err
		}
		i, err := id(r)
		if err != nil {
			return err
		}
		tag, err := s.Pool.Exec(r.Context(), `DELETE FROM ai_memories WHERE workspace_id = $1 AND id = $2`, a.WorkspaceID, i)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	// Agents may be listed by every member, so they can pick one; only staff change them.
	r.Get("/ai/agents", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := s.on(r.Context(), a.WorkspaceID); err != nil {
			return err
		}
		rows, err := s.Pool.Query(r.Context(), `SELECT id, name, description, instructions, triggers FROM ai_agents WHERE workspace_id = $1 AND $2 ORDER BY lower(name)`, a.WorkspaceID, s.settings(r.Context(), a.WorkspaceID).Agents)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []Agent{}
		for rows.Next() {
			var g Agent
			var raw []byte
			if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.Instructions, &raw); err != nil {
				return err
			}
			g.Triggers = []Trigger{}
			_ = json.Unmarshal(raw, &g.Triggers)
			if !a.Staff() {
				g.Instructions, g.Triggers = "", []Trigger{}
			}
			out = append(out, g)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return rows.Err()
	}))
	r.Post("/ai/agents", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := s.on(r.Context(), a.WorkspaceID); err != nil {
			return err
		}
		if err := staff(a); err != nil {
			return err
		}
		var in Agent
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if bad := in.check(); len(bad) > 0 {
			return httpx.Validation("invalid agent", bad)
		}
		var n int
		if err := s.Pool.QueryRow(r.Context(), `SELECT count(*) FROM ai_agents WHERE workspace_id = $1`, a.WorkspaceID).Scan(&n); err != nil {
			return err
		}
		if n >= maxAgents {
			return httpx.Validation("too many agents", map[string]string{"name": "at most 20"})
		}
		in.ID = uuid.New()
		trig, _ := json.Marshal(in.Triggers)
		_, err := s.Pool.Exec(r.Context(), `INSERT INTO ai_agents (id, workspace_id, name, description, instructions, triggers, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7)`, in.ID, a.WorkspaceID, in.Name, in.Description, in.Instructions, string(trig), a.UserID)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return httpx.Conflict("an agent with this name exists", map[string]string{"name": "taken"})
		}
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, in)
		return nil
	}))
	r.Put("/ai/agents/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := s.on(r.Context(), a.WorkspaceID); err != nil {
			return err
		}
		if err := staff(a); err != nil {
			return err
		}
		i, err := id(r)
		if err != nil {
			return err
		}
		var in Agent
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if bad := in.check(); len(bad) > 0 {
			return httpx.Validation("invalid agent", bad)
		}
		trig, _ := json.Marshal(in.Triggers)
		tag, err := s.Pool.Exec(r.Context(), `UPDATE ai_agents SET name = $3, description = $4, instructions = $5, triggers = $6 WHERE workspace_id = $1 AND id = $2`, a.WorkspaceID, i, in.Name, in.Description, in.Instructions, string(trig))
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return httpx.Conflict("an agent with this name exists", map[string]string{"name": "taken"})
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return httpx.NotFound()
		}
		in.ID = i
		httpx.WriteJSON(w, http.StatusOK, in)
		return nil
	}))
	// What an agent wrote when it ran: only owners and admins read it, since an agent reads the work of the whole workspace.
	r.Get("/ai/agents/{id}/runs", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := staff(a); err != nil {
			return err
		}
		i, err := id(r)
		if err != nil {
			return err
		}
		rows, err := s.Pool.Query(r.Context(), `SELECT id, trigger, subject_label, subject_id, output, error, created_at FROM ai_agent_runs WHERE workspace_id = $1 AND agent_id = $2 ORDER BY created_at DESC LIMIT 50`, a.WorkspaceID, i)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []AgentRun{}
		for rows.Next() {
			var x AgentRun
			if err := rows.Scan(&x.ID, &x.Trigger, &x.SubjectLabel, &x.SubjectID, &x.Output, &x.Error, &x.CreatedAt); err != nil {
				return err
			}
			out = append(out, x)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return rows.Err()
	}))
	r.Post("/ai/agents/{id}/run", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := s.on(r.Context(), a.WorkspaceID); err != nil {
			return err
		}
		if err := staff(a); err != nil {
			return err
		}
		i, err := id(r)
		if err != nil {
			return err
		}
		run, err := (&Runner{svc: s}).RunNow(r.Context(), a.WorkspaceID, i)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, run)
		return nil
	}))
	r.Delete("/ai/agents/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := s.on(r.Context(), a.WorkspaceID); err != nil {
			return err
		}
		if err := staff(a); err != nil {
			return err
		}
		i, err := id(r)
		if err != nil {
			return err
		}
		tag, err := s.Pool.Exec(r.Context(), `DELETE FROM ai_agents WHERE workspace_id = $1 AND id = $2`, a.WorkspaceID, i)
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
