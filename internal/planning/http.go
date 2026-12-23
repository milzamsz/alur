package planning

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Mount registers the cycle and module routes on r, which must already run
// behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	r.Get("/cycles/active", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.ActiveCycles(r.Context(), tenant.ActorFrom(r.Context()))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": v})
		return nil
	}))
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	ref := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	seq := func(r *http.Request) (int32, error) {
		n, err := strconv.ParseInt(chi.URLParam(r, "seq"), 10, 32)
		if err != nil || n < 1 {
			return 0, httpx.NotFound()
		}
		return int32(n), nil
	}
	send := func(w http.ResponseWriter, status int, v any) { httpx.WriteJSON(w, status, v) }

	r.Get("/projects/{ref}/cycles", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		items, err := s.ListCycles(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		send(w, 200, map[string]any{"items": items})
		return nil
	}))
	r.Get("/projects/{ref}/modules/{id}/updates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		items, err := s.ListModuleUpdates(r.Context(), actor(r), ref(r), chi.URLParam(r, "id"))
		if err != nil {
			return err
		}
		send(w, 200, map[string]any{"items": items})
		return nil
	}))
	r.Post("/projects/{ref}/modules/{id}/updates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Health string `json:"health"`
			Body   string `json:"body"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		u, err := s.PostModuleUpdate(r.Context(), actor(r), ref(r), chi.URLParam(r, "id"), in.Health, in.Body)
		if err != nil {
			return err
		}
		send(w, 201, u)
		return nil
	}))
	r.Get("/updates", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		items, err := s.UpdatesFeed(r.Context(), actor(r))
		if err != nil {
			return err
		}
		send(w, 200, map[string]any{"items": items})
		return nil
	}))
	r.Get("/projects/{ref}/milestones", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		g, err := s.ListMilestones(r.Context(), actor(r), ref(r), r.URL.Query().Get("module"))
		if err != nil {
			return err
		}
		send(w, 200, map[string]any{"items": g})
		return nil
	}))
	r.Post("/projects/{ref}/milestones", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Name        string   `json:"name"`
			Description string   `json:"description"`
			Module      string   `json:"module"`
			TargetDate  string   `json:"target_date"`
			WorkItems   []string `json:"work_items"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		m, err := s.CreateMilestone(r.Context(), actor(r), ref(r), in.Module, in.Name, in.Description, in.TargetDate, in.WorkItems)
		if err != nil {
			return err
		}
		send(w, 201, m)
		return nil
	}))
	r.Post("/projects/{ref}/cycles", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Name        string  `json:"name"`
			Description string  `json:"description"`
			StartDate   *string `json:"start_date"`
			EndDate     *string `json:"end_date"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		c, err := s.CreateCycle(r.Context(), actor(r), ref(r), CycleInput(in))
		if err != nil {
			return err
		}
		send(w, 201, c)
		return nil
	}))
	r.Get("/projects/{ref}/cycle-settings", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		c, err := s.GetCycleSettings(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		send(w, 200, c)
		return nil
	}))
	r.Put("/projects/{ref}/cycle-settings", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in CycleSettings
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		c, err := s.SetCycleSettings(r.Context(), actor(r), ref(r), in)
		if err != nil {
			return err
		}
		send(w, 200, c)
		return nil
	}))
	r.Post("/projects/{ref}/cycles/{id}/rollover", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		cid, err := id(r)
		if err != nil {
			return err
		}
		var in struct {
			To uuid.UUID `json:"to_cycle_id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		n, err := s.Rollover(r.Context(), actor(r), ref(r), cid, in.To)
		if err != nil {
			return err
		}
		send(w, 200, map[string]int{"moved": n})
		return nil
	}))
	r.Get("/projects/{ref}/cycles/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		cid, err := id(r)
		if err != nil {
			return err
		}
		c, err := s.GetCycle(r.Context(), actor(r), ref(r), cid)
		if err != nil {
			return err
		}
		send(w, 200, c)
		return nil
	}))
	r.Patch("/projects/{ref}/cycles/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		cid, err := id(r)
		if err != nil {
			return err
		}
		var in struct {
			Name        *string           `json:"name"`
			Description *string           `json:"description"`
			StartDate   httpx.Opt[string] `json:"start_date"`
			EndDate     httpx.Opt[string] `json:"end_date"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		c, err := s.UpdateCycle(r.Context(), actor(r), ref(r), cid, in.Name, in.Description, in.StartDate, in.EndDate)
		if err != nil {
			return err
		}
		send(w, 200, c)
		return nil
	}))
	r.Delete("/projects/{ref}/cycles/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		cid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.ArchiveCycle(r.Context(), actor(r), ref(r), cid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Put("/projects/{ref}/work-items/{seq}/cycle", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		n, err := seq(r)
		if err != nil {
			return err
		}
		var in struct {
			CycleID *uuid.UUID `json:"cycle_id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := s.SetItemCycle(r.Context(), actor(r), ref(r), n, in.CycleID); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	r.Get("/projects/{ref}/modules", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		items, err := s.ListModules(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		send(w, 200, map[string]any{"items": items})
		return nil
	}))
	r.Post("/projects/{ref}/modules", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct{ Name, Description, Status string }
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		m, err := s.CreateModule(r.Context(), actor(r), ref(r), in.Name, in.Description, in.Status)
		if err != nil {
			return err
		}
		send(w, 201, m)
		return nil
	}))
	r.Get("/projects/{ref}/modules/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		mid, err := id(r)
		if err != nil {
			return err
		}
		m, err := s.GetModule(r.Context(), actor(r), ref(r), mid)
		if err != nil {
			return err
		}
		send(w, 200, m)
		return nil
	}))
	r.Patch("/projects/{ref}/modules/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		mid, err := id(r)
		if err != nil {
			return err
		}
		var in struct {
			Name        *string `json:"name"`
			Description *string `json:"description"`
			Status      *string `json:"status"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		m, err := s.UpdateModule(r.Context(), actor(r), ref(r), mid, in.Name, in.Description, in.Status)
		if err != nil {
			return err
		}
		send(w, 200, m)
		return nil
	}))
	r.Delete("/projects/{ref}/modules/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		mid, err := id(r)
		if err != nil {
			return err
		}
		if err := s.DeleteModule(r.Context(), actor(r), ref(r), mid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	for _, add := range []bool{true, false} {
		method := http.MethodPut
		if !add {
			method = http.MethodDelete
		}
		add := add
		r.Method(method, "/projects/{ref}/modules/{id}/work-items/{seq}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			mid, err := id(r)
			if err != nil {
				return err
			}
			n, err := seq(r)
			if err != nil {
				return err
			}
			if err := s.SetModuleItem(r.Context(), actor(r), ref(r), mid, n, add); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		}))
	}
}
