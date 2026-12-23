package billing

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Mount registers the workspace routes behind tenant.ActorMiddleware.
func (s *Service) Mount(r chi.Router) {
	r.Get("/billing", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		st, err := s.Status(r.Context(), tenant.ActorFrom(r.Context()))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, st)
		return nil
	}))
	r.Post("/billing/contributions", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			AmountCents int64 `json:"amount_cents"`
			Months      int   `json:"months"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		out, err := s.Contribute(r.Context(), tenant.ActorFrom(r.Context()), in.AmountCents, in.Months)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, out)
		return nil
	}))
}

// OperatorPolicy says who the operators are and what they must have done to sign in.
type OperatorPolicy struct {
	Emails []string
	// RequireMFA asks for a session that began with more than one factor.
	RequireMFA bool
	// BreakGlassUntil sets that requirement aside until then, for an emergency; every use is written to operator_audit.
	BreakGlassUntil time.Time
}

// operatorOnly lets through only a person in the operator list who signed in with a browser session, and with more than
// one factor when the policy asks for it. To anyone else the routes do not exist. A token never reaches them, so an
// agent cannot settle a payment.
func (s *Service) operatorOnly(pol OperatorPolicy) func(http.Handler) http.Handler {
	allowed := map[string]bool{}
	for _, e := range pol.Emails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			allowed[e] = true
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u, ok := auth.FromContext(r.Context())
			if !ok {
				httpx.WriteError(w, httpx.Unauthorized())
				return
			}
			if _, viaToken := auth.TokenFrom(r.Context()); viaToken || !allowed[strings.ToLower(u.Email)] {
				httpx.WriteError(w, httpx.NotFound())
				return
			}
			if pol.RequireMFA && !u.MFA {
				detail := map[string]any{"method": r.Method, "path": r.URL.Path}
				if s.now().Before(pol.BreakGlassUntil) {
					// An emergency: the second factor is set aside for a while, and each use says so.
					if err := audit.RecordOperator(r.Context(), s.Pool, u.ID, "operator.mfa_set_aside", detail); err != nil {
						httpx.WriteError(w, err)
						return
					}
					next.ServeHTTP(w, r)
					return
				}
				_ = audit.RecordOperator(r.Context(), s.Pool, u.ID, "operator.mfa_refused", detail)
				httpx.WriteError(w, &httpx.Error{Status: http.StatusForbidden, Code: "mfa_required", Message: "sign in again with a second factor"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// OperatorRoutes serves the funding ledger and manual settlement to the operators.
func (s *Service) OperatorRoutes(pol OperatorPolicy) http.Handler {
	r := chi.NewRouter()
	r.Use(s.operatorOnly(pol))
	if s.OperatorExtra != nil {
		s.OperatorExtra(r)
	}
	me := func(r *http.Request) uuid.UUID { u, _ := auth.FromContext(r.Context()); return u.ID }
	r.Get("/funding", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		p, err := s.Current(r.Context())
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	r.Put("/funding/costs", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			InfraCents   int64 `json:"infra_cents"`
			PeopleCents  int64 `json:"people_cents"`
			SupportCents int64 `json:"support_cents"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		p, err := s.SetCosts(r.Context(), me(r), in.InfraCents, in.PeopleCents, in.SupportCents)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, p)
		return nil
	}))
	r.Get("/contributions/pending", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		items, err := s.Pending(r.Context())
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
	r.Post("/contributions/{id}/settle", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		var in struct {
			Paid *bool `json:"paid"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if in.Paid == nil {
			return httpx.Validation("invalid request", map[string]string{"paid": "required"})
		}
		res, err := s.SettleByHand(r.Context(), me(r), id, *in.Paid)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"result": string(res)})
		return nil
	}))
	return r
}

// publicCache keeps the public numbers for a minute, so an open endpoint cannot be used to hammer the database.
type publicCache struct {
	mu     sync.Mutex
	at     time.Time
	period *Period
}

// PublicFunding answers the running month's totals for the public site: no workspace is named, and the cost
// breakdown and the carry stay in the signed-in ledger. Browsers on the listed origins may read it, without
// credentials. legacy answers in the v1 shape (target, raised) for the site that still reads it.
func (s *Service) PublicFunding(origins []string, legacy bool) http.HandlerFunc {
	allowed := map[string]bool{}
	for _, o := range origins {
		if o = strings.TrimSpace(o); o != "" {
			allowed[o] = true
		}
	}
	var cache publicCache
	return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		if o := r.Header.Get("Origin"); o != "" && allowed[o] {
			w.Header().Set("Access-Control-Allow-Origin", o)
		}
		w.Header().Add("Vary", "Origin")
		cache.mu.Lock()
		p := cache.period
		if p == nil || s.now().Sub(cache.at) > time.Minute {
			fresh, err := s.Current(r.Context())
			if err != nil {
				cache.mu.Unlock()
				return err
			}
			cache.period, cache.at, p = fresh, s.now(), fresh
		}
		cache.mu.Unlock()
		w.Header().Set("Cache-Control", "public, max-age=60")
		if legacy {
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"month": p.Month, "currency": "USD", "target": p.TargetCents, "raised": p.CollectedCents, "days_left": p.DaysLeft, "contributors": p.Contributors})
			return nil
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"month": p.Month, "currency": "USD", "target_cents": p.TargetCents, "raised_cents": p.CollectedCents, "days_left": p.DaysLeft, "contributors": p.Contributors})
		return nil
	})
}

// PayssionWebhook receives Payssion's notifications. A notification that fails its signature is refused with
// 400 and changes nothing. A signed one is applied once and answered 200, whatever it turned out to mean, so
// that the provider stops repeating it; only a database failure answers 500, which makes the provider retry.
func (s *Service) PayssionWebhook(p *Payssion, logf func(msg string, args ...any)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p == nil { // no provider is connected: there is nothing to receive
			httpx.WriteError(w, httpx.NotFound())
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid", http.StatusBadRequest)
			return
		}
		values := map[string]string{}
		for k := range r.PostForm {
			values[k] = r.PostForm.Get(k)
		}
		n, err := p.Verify(values)
		if err != nil {
			logf("payssion notification refused", "reason", err.Error())
			http.Error(w, "invalid", http.StatusBadRequest)
			return
		}
		id, err := uuid.Parse(n.OrderID)
		if err != nil {
			logf("payssion notification for an unknown order", "order", n.OrderID)
			w.WriteHeader(http.StatusOK)
			return
		}
		res, err := s.Settle(r.Context(), p.Name(), n.OrderID+"|"+n.State+"|"+strconv.FormatInt(n.Cents, 10), n.State, n.Outcome(), id, n.Cents, uuid.Nil)
		if err != nil {
			logf("payssion notification could not be recorded", "order", n.OrderID, "error", err.Error())
			http.Error(w, "retry", http.StatusInternalServerError)
			return
		}
		if res == Rejected {
			logf("payssion notification does not match its contribution", "order", n.OrderID, "state", n.State, "cents", n.Cents)
		}
		w.WriteHeader(http.StatusOK)
	}
}

// WriteGuard refuses every change to a workspace that is read-only until it contributes, with 402. Reading goes
// on, and so do the billing routes, which are mounted outside it: a read-only workspace must be able to pay.
func (s *Service) WriteGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if err := s.Guard(r.Context(), tenant.ActorFrom(r.Context()).WorkspaceID); err != nil {
			httpx.WriteError(w, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Guard returns ErrReadOnly when the workspace may not change data.
func (s *Service) Guard(ctx context.Context, workspaceID uuid.UUID) error {
	ok, err := s.CanWrite(ctx, workspaceID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrReadOnly
	}
	return nil
}
