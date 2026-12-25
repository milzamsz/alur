package auth

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
)

const cookieName = "alur_session"

type ctxKey struct{}
type tokenKey struct{}

// TokenFrom returns the API token the request was made with, if any.
func TokenFrom(ctx context.Context) (TokenInfo, bool) {
	t, ok := ctx.Value(tokenKey{}).(TokenInfo)
	return t, ok
}

// FromContext returns the signed-in user set by Middleware.
func FromContext(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(ctxKey{}).(User)
	return u, ok
}

// Middleware loads the user from an "Authorization: Bearer alur_..." token, or
// else from the session cookie. It never rejects; use Require. A request that
// carries a token is never also treated as a cookie session.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
			if u, t, err := s.AuthenticateToken(r.Context(), strings.TrimPrefix(h, "Bearer ")); err == nil {
				ctx := context.WithValue(r.Context(), ctxKey{}, u)
				next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, tokenKey{}, t)))
				return
			}
			httpx.WriteError(w, httpx.Unauthorized())
			return
		}
		if c, err := r.Cookie(cookieName); err == nil {
			if u, err := s.Authenticate(r.Context(), c.Value); err == nil {
				// A browser attaches the cookie by itself, so a request that changes state
				// must also prove it came from the app: it carries this session's token.
				if !safeMethod(r.Method) && !csrfOK(r, c.Value) {
					httpx.WriteError(w, &httpx.Error{Status: http.StatusForbidden, Code: "csrf_token_invalid", Message: "missing or invalid anti-forgery token; reload the page"})
					return
				}
				r = r.WithContext(context.WithValue(r.Context(), ctxKey{}, u))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Require rejects requests without a signed-in user.
func Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := FromContext(r.Context()); !ok {
			httpx.WriteError(w, httpx.Unauthorized())
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Routes mounts the public sign-in endpoints. secureCookie is true in prod.
// Consuming a link is a POST so that mail scanners that open links cannot use it up.
func (s *Service) Routes(secureCookie bool) http.Handler {
	r := chi.NewRouter()
	r.Post("/magic-link", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Email string `json:"email"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := s.RequestMagicLink(r.Context(), in.Email); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	}))
	r.Post("/magic-link/consume", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Token string `json:"token"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		session, err := s.ConsumeMagicLink(r.Context(), in.Token, r.UserAgent())
		if err != nil {
			return err
		}
		http.SetCookie(w, &http.Cookie{ // #nosec G124 -- HttpOnly and SameSite are set; Secure follows the environment (off only for local http)
			Name: cookieName, Value: session, Path: "/", HttpOnly: true, Secure: secureCookie,
			SameSite: http.SameSiteLaxMode, MaxAge: int(s.sessionTTL().Seconds()),
		})
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Post("/link/consume", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Token string `json:"token"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		session, err := s.ConfirmIdentityLink(r.Context(), in.Token, r.UserAgent())
		if err != nil {
			return err
		}
		http.SetCookie(w, &http.Cookie{ // #nosec G124 -- HttpOnly and SameSite are set; Secure follows the environment (off only for local http)
			Name: cookieName, Value: session, Path: "/", HttpOnly: true, Secure: secureCookie,
			SameSite: http.SameSiteLaxMode, MaxAge: int(s.sessionTTL().Seconds()),
		})
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/providers", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		names := []string{}
		for _, n := range []string{"google", "github"} {
			if p, ok := s.Providers[n]; ok && p.ClientID != "" {
				names = append(names, n)
			}
		}
		others := []string{}
		for n, p := range s.Providers {
			if n != "google" && n != "github" && p.ClientID != "" {
				others = append(others, n)
			}
		}
		sort.Strings(others)
		names = append(names, others...)
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": names, "invite_only": s.InviteOnly})
		return nil
	}))
	r.Get("/{provider}/start", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		to, err := s.StartOAuth(r.Context(), chi.URLParam(r, "provider"), w, secureCookie)
		if err != nil {
			return err
		}
		http.Redirect(w, r, to, http.StatusFound) // #nosec G710 -- URL is built from the configured provider endpoint, not from the request
		return nil
	}))
	r.Get("/{provider}/callback", func(w http.ResponseWriter, r *http.Request) {
		var cookie string
		if c, err := r.Cookie(oauthCookie); err == nil {
			cookie = c.Value
		}
		q := r.URL.Query()
		fail := func() { http.Redirect(w, r, "/auth?error=oauth", http.StatusFound) }
		if q.Get("error") != "" {
			fail()
			return
		}
		session, linkSent, err := s.FinishOAuth(r.Context(), chi.URLParam(r, "provider"), q.Get("code"), q.Get("state"), cookie, r.UserAgent())
		if errors.Is(err, errNotInvited) {
			http.Redirect(w, r, "/auth?error=not_invited", http.StatusFound)
			return
		}
		if err != nil {
			fail()
			return
		}
		if linkSent { // this address has an account: confirm by mail before linking
			http.SetCookie(w, &http.Cookie{Name: oauthCookie, Path: "/api/v2/auth", MaxAge: -1, HttpOnly: true, Secure: secureCookie, SameSite: http.SameSiteLaxMode}) // #nosec G124 -- HttpOnly and SameSite are set; Secure follows the environment (off only for local http)
			http.Redirect(w, r, "/auth?notice=link", http.StatusFound)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: oauthCookie, Path: "/api/v2/auth", MaxAge: -1, HttpOnly: true, Secure: secureCookie, SameSite: http.SameSiteLaxMode}) // #nosec G124 -- HttpOnly and SameSite are set; Secure follows the environment (off only for local http)
		http.SetCookie(w, &http.Cookie{                                                                                                                            // #nosec G124 -- HttpOnly and SameSite are set; Secure follows the environment (off only for local http)
			Name: cookieName, Value: session, Path: "/", HttpOnly: true, Secure: secureCookie,
			SameSite: http.SameSiteLaxMode, MaxAge: int(s.sessionTTL().Seconds()),
		})
		http.Redirect(w, r, "/", http.StatusFound)
	})
	r.Post("/logout", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		if c, err := r.Cookie(cookieName); err == nil {
			_ = s.Logout(r.Context(), c.Value)
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: secureCookie, SameSite: http.SameSiteLaxMode}) // #nosec G124 -- HttpOnly and SameSite are set; Secure follows the environment (off only for local http)
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	return r
}

func (s *Service) sessionTTL() time.Duration {
	if s.SessionTTL != 0 {
		return s.SessionTTL
	}
	return 30 * 24 * time.Hour
}

// DefaultTokenDays is how long an API token lives when the request does not say.
const DefaultTokenDays = 90

// TokenRoutes mounts token management. Only a signed-in person (a cookie
// session) may use it: an API token can neither list nor create tokens.
func (s *Service) TokenRoutes() http.Handler {
	r := chi.NewRouter()
	r.Use(Require)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, viaToken := TokenFrom(r.Context()); viaToken {
				httpx.WriteError(w, httpx.Forbidden("tokens are managed from the signed-in app, not with a token"))
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := FromContext(r.Context())
		items, err := s.ListTokens(r.Context(), u)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
	r.Post("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := FromContext(r.Context())
		var in struct {
			Name          string `json:"name"`
			Workspace     string `json:"workspace"`
			Scope         string `json:"scope"`
			ExpiresInDays *int   `json:"expires_in_days"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		// A token that is not told how long to live gets 90 days: a key that never expires is something a
		// person must ask for (0), not something they get by leaving a field out.
		days := DefaultTokenDays
		if in.ExpiresInDays != nil {
			days = *in.ExpiresInDays
		}
		if days < 0 || days > 365 {
			return httpx.Validation("invalid token", map[string]string{"expires_in_days": "0 (never) to 365; 90 when left out"})
		}
		t, err := s.CreateToken(r.Context(), u, in.Workspace, in.Name, in.Scope, time.Duration(days)*24*time.Hour)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, t)
		return nil
	}))
	r.Delete("/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := FromContext(r.Context())
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		if err := s.RevokeToken(r.Context(), u, id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	return r
}
