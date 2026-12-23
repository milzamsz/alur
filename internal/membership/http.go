package membership

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Mount registers the member and invitation routes behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	uid := func(r *http.Request, name string) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, name))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Patch("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Name string `json:"name"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := s.Rename(r.Context(), actor(r), in.Name); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Confirm string `json:"confirm"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if _, viaToken := auth.TokenFrom(r.Context()); viaToken {
			return httpx.Forbidden("a token cannot delete a workspace")
		}
		if err := s.Delete(r.Context(), actor(r), in.Confirm); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/profile", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		p, err := s.Profile(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	r.Put("/profile", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Profile
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		p, err := s.SetProfile(r.Context(), actor(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	r.Get("/members", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		m, err := s.Members(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": m})
		return nil
	}))
	r.Patch("/members/{user}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uid(r, "user")
		if err != nil {
			return err
		}
		var in struct {
			Role string `json:"role"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := s.SetRole(r.Context(), actor(r), id, in.Role); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete("/members/{user}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uid(r, "user")
		if err != nil {
			return err
		}
		if err := s.Remove(r.Context(), actor(r), id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/invitations", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		inv, err := s.Invitations(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": inv})
		return nil
	}))
	r.Post("/invitations", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Email    string `json:"email"`
			Role     string `json:"role"`
			Projects []struct {
				Project string `json:"project"`
				Role    string `json:"role"`
			} `json:"projects"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		ii := InviteInput{Email: in.Email, Role: in.Role}
		for _, p := range in.Projects {
			ii.Projects = append(ii.Projects, struct{ Project, Role string }{p.Project, p.Role})
		}
		inv, err := s.Invite(r.Context(), actor(r), ii)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, inv)
		return nil
	}))
	r.Delete("/invitations/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uid(r, "id")
		if err != nil {
			return err
		}
		if err := s.RevokeInvitation(r.Context(), actor(r), id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}

// AcceptRoutes mounts POST /accept for a signed-in person. A token cannot accept
// an invitation: joining is the person's own act, from a session.
func (s *Service) AcceptRoutes() http.Handler {
	r := chi.NewRouter()
	r.Use(auth.Require)
	r.Post("/accept", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		if _, viaToken := auth.TokenFrom(r.Context()); viaToken {
			return httpx.Forbidden("an invitation is accepted from the signed-in app, not with a token")
		}
		u, _ := auth.FromContext(r.Context())
		var in struct {
			Token string `json:"token"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		slug, err := s.Accept(r.Context(), u, in.Token)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"workspace": slug})
		return nil
	}))
	return r
}
