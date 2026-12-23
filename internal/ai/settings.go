package ai

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Settings is what a workspace lets the assistant do. A workspace that never chose has everything on.
type Settings struct {
	Enabled bool `json:"enabled"`
	Agents  bool `json:"agents_enabled"`
	Memory  bool `json:"memory_enabled"`
}

func (s *Service) settings(ctx context.Context, ws uuid.UUID) Settings {
	out := Settings{Enabled: true, Agents: true, Memory: true}
	_ = s.Pool.QueryRow(ctx, `SELECT enabled, agents_enabled, memory_enabled FROM ai_settings WHERE workspace_id = $1`, ws).Scan(&out.Enabled, &out.Agents, &out.Memory)
	return out
}

func (s *Service) settingsRoutes(r chi.Router, actor func(*http.Request) tenant.Actor) {
	// Open to every member: the app needs it to know which parts of the assistant to show.
	r.Get("/ai/settings", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		httpx.WriteJSON(w, http.StatusOK, s.settings(r.Context(), actor(r).WorkspaceID))
		return nil
	}))
	r.Put("/ai/settings", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := staff(a); err != nil {
			return err
		}
		var in Settings
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if _, err := s.Pool.Exec(r.Context(), `
			INSERT INTO ai_settings (workspace_id, enabled, agents_enabled, memory_enabled) VALUES ($1, $2, $3, $4)
			ON CONFLICT (workspace_id) DO UPDATE SET enabled = $2, agents_enabled = $3, memory_enabled = $4, updated_at = now()`,
			a.WorkspaceID, in.Enabled, in.Agents, in.Memory); err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, in)
		return nil
	}))
}
