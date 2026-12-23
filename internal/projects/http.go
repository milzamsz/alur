package projects

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Mount registers the project routes on r, which must already run behind
// tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	r.Route("/projects", func(r chi.Router) {
		r.Get("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			items, err := s.List(r.Context(), tenant.ActorFrom(r.Context()), r.URL.Query().Get("archived") == "true")
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
			return nil
		}))
		r.Post("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			var in struct {
				Identifier  string `json:"identifier"`
				Name        string `json:"name"`
				Description string `json:"description"`
				Icon        string `json:"icon"`
				Visibility  string `json:"visibility"`
				Cover       string `json:"cover"`
				Lead        string `json:"lead_id"`
			}
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
			p, err := s.Create(r.Context(), tenant.ActorFrom(r.Context()), CreateInput(in))
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusCreated, p)
			return nil
		}))
		r.Get("/{ref}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			p, err := s.Get(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"))
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, p)
			return nil
		}))
		r.Get("/{ref}/states", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			st, err := s.ListStates(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"))
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": st})
			return nil
		}))
		r.Post("/{ref}/states", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			var in struct {
				Name    *string `json:"name"`
				Color   *string `json:"color"`
				Group   *string `json:"state_group"`
				Default *bool   `json:"is_default"`
			}
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
			st, err := s.CreateState(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), StateInput(in))
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusCreated, st)
			return nil
		}))
		r.Put("/{ref}/states/order", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			var in struct {
				IDs []uuid.UUID `json:"ids"`
			}
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
			st, err := s.ReorderStates(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), in.IDs)
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": st})
			return nil
		}))
		r.Patch("/{ref}/states/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			id, err := uuid.Parse(chi.URLParam(r, "id"))
			if err != nil {
				return httpx.NotFound()
			}
			var in struct {
				Name    *string `json:"name"`
				Color   *string `json:"color"`
				Group   *string `json:"state_group"`
				Default *bool   `json:"is_default"`
			}
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
			st, err := s.UpdateState(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), id, StateInput(in))
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, st)
			return nil
		}))
		r.Delete("/{ref}/states/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			id, err := uuid.Parse(chi.URLParam(r, "id"))
			if err != nil {
				return httpx.NotFound()
			}
			if err := s.DeleteState(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), id); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}))
		r.Post("/{ref}/join", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			if err := s.Join(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref")); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}))
		r.Post("/{ref}/leave", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			if err := s.Leave(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref")); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}))
		r.Patch("/{ref}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			var in struct {
				Name          *string           `json:"name"`
				Description   *string           `json:"description"`
				Icon          *string           `json:"icon"`
				Visibility    *string           `json:"visibility"`
				Features      map[string]bool   `json:"features"`
				FeatureLabels map[string]string `json:"feature_labels"`
				Cover         *string           `json:"cover"`
				Timezone      *string           `json:"timezone"`
				DefaultLayout *string           `json:"default_layout"`
				Lead          *string           `json:"lead_id"`
			}
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
			p, err := s.Update(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), UpdateInput(in))
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, p)
			return nil
		}))
		archive := func(archived bool) http.HandlerFunc {
			return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
				p, err := s.SetArchived(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), archived)
				if err != nil {
					return err
				}
				httpx.WriteJSON(w, http.StatusOK, p)
				return nil
			})
		}
		r.Post("/{ref}/archive", archive(true))
		r.Post("/{ref}/restore", archive(false))
		r.Put("/{ref}/identifier", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			var in struct {
				Identifier string `json:"identifier"`
			}
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
			p, err := s.ChangeIdentifier(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), in.Identifier)
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, p)
			return nil
		}))
		r.Put("/{ref}/members/{user}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			uid, err := uuid.Parse(chi.URLParam(r, "user"))
			if err != nil {
				return httpx.NotFound()
			}
			var in struct {
				Role string `json:"role"`
			}
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
			if err := s.GrantMember(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), uid, in.Role); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}))
	})
}
