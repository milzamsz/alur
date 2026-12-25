// Package operator keeps the pages of the people who run the installation (OPERATOR_EMAILS) to them.
package operator

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/httpx"
)

// Policy says who the operators are and what they must have done to sign in.
type Policy struct {
	Emails []string
	// RequireMFA asks for a session that began with more than one factor.
	RequireMFA bool
	// BreakGlassUntil sets that requirement aside until then, for an emergency; every use is written to operator_audit.
	BreakGlassUntil time.Time
}

// only lets through only a person in the operator list who signed in with a browser session, and with more than
// one factor when the policy asks for it. To anyone else the routes do not exist. A token never reaches them, so an
// agent never sees the operators' pages.
func only(pool *pgxpool.Pool, pol Policy) func(http.Handler) http.Handler {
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
				if time.Now().Before(pol.BreakGlassUntil) {
					// An emergency: the second factor is set aside for a while, and each use says so.
					if err := audit.RecordOperator(r.Context(), pool, u.ID, "operator.mfa_set_aside", detail); err != nil {
						httpx.WriteError(w, err)
						return
					}
					next.ServeHTTP(w, r)
					return
				}
				_ = audit.RecordOperator(r.Context(), pool, u.ID, "operator.mfa_refused", detail)
				httpx.WriteError(w, &httpx.Error{Status: http.StatusForbidden, Code: "mfa_required", Message: "sign in again with a second factor"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Routes serves what mount registers to the operators only.
func Routes(pool *pgxpool.Pool, pol Policy, mount func(chi.Router)) http.Handler {
	r := chi.NewRouter()
	r.Use(only(pool, pol))
	mount(r)
	return r
}
