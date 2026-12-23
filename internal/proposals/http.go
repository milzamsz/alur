package proposals

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Mount registers the proposals of a workspace. Reading is open to a person and to a token; deciding (apply, reject) is
// only for a person in the signed-in app, never a token: if a token could apply, the agent that proposed could apply its
// own proposal and the person's approval would mean nothing.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	personOnly := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if _, viaToken := auth.TokenFrom(r.Context()); viaToken {
				httpx.WriteError(w, httpx.Forbidden("a proposal is applied or rejected by a person in the signed-in app, not with a token"))
				return
			}
			h(w, r)
		}
	}
	r.Get("/proposals", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r), r.URL.Query().Get("status"))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Get("/proposals/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		d, err := s.Get(r.Context(), actor(r), pid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, d)
		return nil
	}))
	r.Post("/proposals/{id}/apply", personOnly(httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		var in struct {
			Refs           []string `json:"refs"`
			IdempotencyKey string   `json:"idempotency_key"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		d, err := s.Apply(r.Context(), actor(r), pid, in.Refs, in.IdempotencyKey)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, d)
		return nil
	})))
	r.Post("/proposals/{id}/reject", personOnly(httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		d, err := s.Reject(r.Context(), actor(r), pid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, d)
		return nil
	})))
}
