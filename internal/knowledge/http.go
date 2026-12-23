package knowledge

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

type pageBody struct {
	Title   string     `json:"title"`
	Content string     `json:"content"`
	Parent  *uuid.UUID `json:"parent"`
}

// Mount registers the page routes on r, which must already run behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	list := func(project func(*http.Request) string) http.HandlerFunc {
		return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			items, err := s.List(r.Context(), actor(r), project(r))
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
			return nil
		})
	}
	create := func(project func(*http.Request) string) http.HandlerFunc {
		return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			var in pageBody
			if err := httpx.Decode(r, &in); err != nil {
				return err
			}
			p, err := s.Create(r.Context(), actor(r), project(r), in.Title, in.Content, in.Parent)
			if err != nil {
				return err
			}
			httpx.WriteJSON(w, http.StatusCreated, p)
			return nil
		})
	}
	wiki := func(*http.Request) string { return "" }
	proj := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	r.Get("/wiki/pages", list(wiki))
	r.Post("/wiki/pages", create(wiki))
	r.Get("/projects/{ref}/pages", list(proj))
	r.Post("/projects/{ref}/pages", create(proj))

	r.Get("/pages/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		p, err := s.Get(r.Context(), actor(r), pid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	r.Patch("/pages/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		var in struct {
			BaseVersion int32                `json:"base_version"`
			Title       *string              `json:"title"`
			Content     *string              `json:"content"`
			Parent      httpx.Opt[uuid.UUID] `json:"parent"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		p, err := s.Update(r.Context(), actor(r), pid, Change(in))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	s.mountFiles(r, actor)
	s.mountLabels(r, actor)
	s.mountSharing(r, actor)
	r.Put("/pages/{id}/labels", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		var in struct {
			Labels []string `json:"labels"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		l, err := s.SetLabels(r.Context(), actor(r), pid, in.Labels)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"labels": l})
		return nil
	}))
	r.Delete("/pages/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.Archive(r.Context(), actor(r), pid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/pages/{id}/versions", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		v, err := s.Versions(r.Context(), actor(r), pid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	r.Post("/pages/{id}/versions/{n}/restore", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		pid, err := id(r)
		if err != nil {
			return err
		}
		n, err := strconv.ParseInt(chi.URLParam(r, "n"), 10, 32)
		if err != nil || n < 1 {
			return httpx.NotFound()
		}
		p, err := s.Restore(r.Context(), actor(r), pid, int32(n))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
}
