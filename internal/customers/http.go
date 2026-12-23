package customers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// optionalUUID reads an id from a query string or a body; empty is none and a bad one is a validation error.
func optionalUUID(field, v string) (uuid.NullUUID, error) {
	if v == "" {
		return uuid.NullUUID{}, nil
	}
	id, err := uuid.Parse(v)
	if err != nil {
		return uuid.NullUUID{}, httpx.Validation("invalid id", map[string]string{field: "not a valid id"})
	}
	return uuid.NullUUID{UUID: id, Valid: true}, nil
}

// Mount registers the customer routes behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	r.Get("/customers", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		list, err := s.ListCustomers(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
		return nil
	}))
	r.Post("/customers", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Name   string `json:"name"`
			Domain string `json:"domain"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		c, err := s.CreateCustomer(r.Context(), actor(r), in.Name, in.Domain)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, c)
		return nil
	}))
	r.Get("/customer-requests", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		cust, err := optionalUUID("customer_id", q.Get("customer_id"))
		if err != nil {
			return err
		}
		mod, err := optionalUUID("module_id", q.Get("module_id"))
		if err != nil {
			return err
		}
		list, err := s.ListRequests(r.Context(), actor(r), Filter{CustomerID: cust, WorkItem: q.Get("work_item"), ModuleID: mod, Important: q.Get("important") == "true"})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
		return nil
	}))
	r.Post("/customer-requests", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			CustomerID string `json:"customer_id"`
			WorkItem   string `json:"work_item"`
			ModuleID   string `json:"module_id"`
			Body       string `json:"body"`
			Important  bool   `json:"important"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		cust, err := uuid.Parse(in.CustomerID)
		if err != nil {
			return httpx.Validation("invalid id", map[string]string{"customer_id": "a customer id is required"})
		}
		mod, err := optionalUUID("module_id", in.ModuleID)
		if err != nil {
			return err
		}
		req, err := s.AddRequest(r.Context(), actor(r), cust, in.WorkItem, mod, in.Body, in.Important, SourceManual)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, req)
		return nil
	}))
}
