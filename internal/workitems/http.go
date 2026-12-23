package workitems

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

func seqParam(r *http.Request) (int32, error) {
	n, err := strconv.ParseInt(chi.URLParam(r, "seq"), 10, 32)
	if err != nil || n < 1 {
		return 0, httpx.NotFound()
	}
	return int32(n), nil
}

// Mount registers the work item routes on r, which must already run behind
// tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	r.Get("/my-work", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		items, err := s.MyWork(r.Context(), tenant.ActorFrom(r.Context()))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
	r.Get("/projects/{ref}/work-items", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		f := Filter{Priority: q.Get("priority"), Search: q.Get("q")}
		f.Limit, _ = strconv.Atoi(q.Get("limit"))
		if c := q.Get("cursor"); c != "" {
			after, err := ParseCursor(c)
			if err != nil {
				return httpx.Validation("invalid cursor", map[string]string{"cursor": "not a valid cursor; use the next_cursor of the previous page"})
			}
			f.After = after
		}
		for key, dst := range map[string]**uuid.UUID{"state": &f.StateID, "assignee": &f.Assignee, "cycle": &f.Cycle, "module": &f.Module} {
			if v := q.Get(key); v != "" {
				id, err := uuid.Parse(v)
				if err != nil {
					return httpx.Validation("invalid filter", map[string]string{key: "not a valid id"})
				}
				*dst = &id
			}
		}
		items, next, err := s.ListPage(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), f)
		if err != nil {
			return err
		}
		body := map[string]any{"items": items}
		if next != "" {
			body["next_cursor"] = next
		}
		httpx.WriteJSON(w, http.StatusOK, body)
		return nil
	}))
	r.Post("/projects/{ref}/work-items", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Title           string      `json:"title"`
			Description     string      `json:"description"`
			StateID         *uuid.UUID  `json:"state_id"`
			Priority        string      `json:"priority"`
			Parent          *int32      `json:"parent"`
			StartDate       *string     `json:"start_date"`
			DueDate         *string     `json:"due_date"`
			Assignees       []uuid.UUID `json:"assignees"`
			EstimatePointID *uuid.UUID  `json:"estimate_point_id"`
			TypeID          *uuid.UUID  `json:"type_id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		item, err := s.Create(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), CreateInput{
			Title: in.Title, Description: in.Description, StateID: in.StateID, Priority: in.Priority,
			ParentSeq: in.Parent, StartDate: in.StartDate, DueDate: in.DueDate, Assignees: in.Assignees, EstimatePointID: in.EstimatePointID, TypeID: in.TypeID,
		})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, item)
		return nil
	}))
	r.Get("/projects/{ref}/work-items/{seq}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		get := s.Get
		if r.URL.Query().Get("active_only") == "true" {
			get = s.GetActive
		}
		item, err := get(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, item)
		return nil
	}))
	r.Patch("/projects/{ref}/work-items/{seq}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			Title         *string              `json:"title"`
			Description   *string              `json:"description"`
			StateID       *uuid.UUID           `json:"state_id"`
			Priority      *string              `json:"priority"`
			StartDate     httpx.Opt[string]    `json:"start_date"`
			DueDate       httpx.Opt[string]    `json:"due_date"`
			Parent        httpx.Opt[int32]     `json:"parent"`
			Assignees     *[]uuid.UUID         `json:"assignees"`
			EstimatePoint httpx.Opt[uuid.UUID] `json:"estimate_point_id"`
			Type          httpx.Opt[uuid.UUID] `json:"type_id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		item, err := s.Update(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), seq, UpdateInput(in))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, item)
		return nil
	}))
	r.Post("/projects/{ref}/work-items/{seq}/move", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			Project         string `json:"project"`
			IncludeSubItems bool   `json:"include_sub_items"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if strings.TrimSpace(in.Project) == "" {
			return httpx.Validation("invalid input", map[string]string{"project": "required"})
		}
		res, err := s.Move(r.Context(), tenant.ActorFrom(r.Context()), chi.URLParam(r, "ref"), seq, in.Project, in.IncludeSubItems)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, res)
		return nil
	}))
	// GET /work-items/ALUR-12 finds an item by its identifier, including an old project code.
	r.Get("/work-items/{key}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		key := chi.URLParam(r, "key")
		i := strings.LastIndexByte(key, '-')
		if i < 1 {
			return httpx.NotFound()
		}
		n, err := strconv.ParseInt(key[i+1:], 10, 32)
		if err != nil || n < 1 {
			return httpx.NotFound()
		}
		item, err := s.Get(r.Context(), tenant.ActorFrom(r.Context()), key[:i], int32(n))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, item)
		return nil
	}))
}
