// Package oauthmcp is the OAuth 2.1 server MCP clients (Claude, ChatGPT) use to
// get access: dynamic client registration, authorization code with PKCE (S256),
// a consent step the signed-in person must approve, and rotating refresh tokens.
// The access token it issues is an ordinary API token bound to one workspace.
package oauthmcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/oauthmcp/oauthdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
)

// Service is the authorization server.
type Service struct {
	Pool    *pgxpool.Pool
	Auth    *auth.Service
	BaseURL string
	// AccessTTL is how long an access token lives; it defaults to one hour.
	AccessTTL time.Duration
}

func hash(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

func random(prefix string) string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) accessTTL() time.Duration {
	if s.AccessTTL > 0 {
		return s.AccessTTL
	}
	return time.Hour
}

// validRedirect accepts https URLs and http only for localhost, never a fragment.
func validRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || u.Host == "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	h := u.Hostname()
	return u.Scheme == "http" && (h == "localhost" || h == "127.0.0.1" || h == "[::1]" || h == "::1")
}

// Mount registers the OAuth endpoints and the discovery documents at the server root.
func (s *Service) Mount(r chi.Router) {
	r.Get("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"resource": s.BaseURL + "/mcp", "authorization_servers": []string{s.BaseURL},
			"bearer_methods_supported": []string{"header"}, "scopes_supported": []string{"read", "write"},
		})
	})
	r.Get("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{
			"issuer": s.BaseURL, "authorization_endpoint": s.BaseURL + "/oauth/authorize",
			"token_endpoint": s.BaseURL + "/oauth/token", "registration_endpoint": s.BaseURL + "/oauth/register",
			"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"},
			"scopes_supported": []string{"read", "write"},
		})
	})
	r.Post("/oauth/register", s.register)
	r.Get("/oauth/authorize", s.authorize)
	r.Post("/oauth/token", s.token)
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, status, map[string]any{"error": code, "error_description": desc})
}

// register is dynamic client registration (RFC 7591) for public clients.
func (s *Service) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		oauthError(w, 400, "invalid_client_metadata", "invalid JSON")
		return
	}
	name := strings.TrimSpace(in.ClientName)
	if name == "" || len(name) > 80 || len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		oauthError(w, 400, "invalid_client_metadata", "client_name (at most 80 characters) and one to ten redirect_uris are required")
		return
	}
	for _, u := range in.RedirectURIs {
		if !validRedirect(u) {
			oauthError(w, 400, "invalid_redirect_uri", "redirect URIs must be https, or http on localhost, without a fragment")
			return
		}
	}
	id := random("mcp_")
	if err := oauthdb.New(s.Pool).InsertClient(r.Context(), oauthdb.InsertClientParams{ClientID: id, Name: name, RedirectUris: in.RedirectURIs}); err != nil {
		oauthError(w, 500, "server_error", "could not register")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"client_id": id, "client_name": name, "redirect_uris": in.RedirectURIs,
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}, "token_endpoint_auth_method": "none",
	})
}

// client loads a registered client and checks the redirect URI against its list, exactly.
func (s *Service) client(ctx context.Context, id, redirect string) (oauthdb.GetClientRow, error) {
	c, err := oauthdb.New(s.Pool).GetClient(ctx, id)
	if err != nil {
		return c, errors.New("unknown client")
	}
	for _, u := range c.RedirectUris {
		if u == redirect {
			return c, nil
		}
	}
	return c, errors.New("redirect_uri is not registered for this client")
}

// authorize checks the request and sends the browser to the consent page. A bad
// client or redirect is an error page, never a redirect: sending the browser to
// an unregistered address would make this an open redirect.
func (s *Service) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if _, err := s.client(r.Context(), q.Get("client_id"), q.Get("redirect_uri")); err != nil {
		http.Error(w, "invalid authorization request: "+err.Error(), http.StatusBadRequest)
		return
	}
	redirectErr := func(code string) {
		u, _ := url.Parse(q.Get("redirect_uri"))
		v := u.Query()
		v.Set("error", code)
		if st := q.Get("state"); st != "" {
			v.Set("state", st)
		}
		u.RawQuery = v.Encode()
		http.Redirect(w, r, u.String(), http.StatusFound) // #nosec G710 -- redirect_uri was matched exactly against the registered client before authorize reaches here
	}
	if q.Get("response_type") != "code" {
		redirectErr("unsupported_response_type")
		return
	}
	if q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		redirectErr("invalid_request")
		return
	}
	http.Redirect(w, r, "/oauth/consent?"+q.Encode(), http.StatusFound) // #nosec G710 -- fixed same-origin path
}

// scopeFrom picks write only when it was asked for.
func scopeFrom(s string) string {
	for _, f := range strings.Fields(s) {
		if f == "write" {
			return auth.ScopeWrite
		}
	}
	return auth.ScopeRead
}

// ConsentRoutes serves the consent page's API. Only a signed-in person in a
// browser session may use it: a token cannot approve a client.
func (s *Service) ConsentRoutes() http.Handler {
	r := chi.NewRouter()
	r.Use(auth.Require)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, viaToken := auth.TokenFrom(r.Context()); viaToken {
				httpx.WriteError(w, httpx.Forbidden("a client is approved from the signed-in app, not with a token"))
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/info", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := auth.FromContext(r.Context())
		c, err := s.client(r.Context(), r.URL.Query().Get("client_id"), r.URL.Query().Get("redirect_uri"))
		if err != nil {
			return httpx.Validation("invalid authorization request", map[string]string{"client_id": err.Error()})
		}
		ws, err := oauthdb.New(s.Pool).WorkspacesOf(r.Context(), u.ID)
		if err != nil {
			return err
		}
		items := make([]map[string]string, 0, len(ws))
		for _, x := range ws {
			items = append(items, map[string]string{"slug": x.Slug, "name": x.Name})
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"client_name": c.Name, "workspaces": items, "email": u.Email})
		return nil
	}))
	r.Post("/consent", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := auth.FromContext(r.Context())
		var in struct {
			ClientID, RedirectURI, CodeChallenge, Scope, State, Workspace string
			Approve                                                       bool
		}
		var raw struct {
			ClientID      string `json:"client_id"`
			RedirectURI   string `json:"redirect_uri"`
			CodeChallenge string `json:"code_challenge"`
			Scope         string `json:"scope"`
			State         string `json:"state"`
			Workspace     string `json:"workspace"`
			Approve       bool   `json:"approve"`
		}
		if err := httpx.Decode(r, &raw); err != nil {
			return err
		}
		in.ClientID, in.RedirectURI, in.CodeChallenge, in.Scope, in.State, in.Workspace, in.Approve = raw.ClientID, raw.RedirectURI, raw.CodeChallenge, raw.Scope, raw.State, raw.Workspace, raw.Approve
		if _, err := s.client(r.Context(), in.ClientID, in.RedirectURI); err != nil {
			return httpx.Validation("invalid authorization request", map[string]string{"client_id": err.Error()})
		}
		back, _ := url.Parse(in.RedirectURI)
		v := back.Query()
		if in.State != "" {
			v.Set("state", in.State)
		}
		finish := func() error {
			back.RawQuery = v.Encode()
			httpx.WriteJSON(w, http.StatusOK, map[string]any{"redirect": back.String()})
			return nil
		}
		if !in.Approve {
			v.Set("error", "access_denied")
			return finish()
		}
		if in.CodeChallenge == "" {
			return httpx.Validation("invalid authorization request", map[string]string{"code_challenge": "required"})
		}
		ws, err := oauthdb.New(s.Pool).SlugIfMember(r.Context(), oauthdb.SlugIfMemberParams{Slug: in.Workspace, UserID: u.ID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound() // the person is not in that workspace
		}
		if err != nil {
			return err
		}
		code := random("")
		if err := oauthdb.New(s.Pool).InsertCode(r.Context(), oauthdb.InsertCodeParams{
			CodeHash: hash(code), ClientID: in.ClientID, UserID: u.ID, WorkspaceID: ws.ID, Scope: scopeFrom(in.Scope),
			RedirectUri: in.RedirectURI, Challenge: in.CodeChallenge, ExpiresAt: time.Now().Add(10 * time.Minute),
		}); err != nil {
			return err
		}
		v.Set("code", code)
		return finish()
	}))
	return r
}

// token is the token endpoint: authorization_code with PKCE, and refresh_token.
func (s *Service) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, 400, "invalid_request", "form body required")
		return
	}
	f := r.PostForm
	clientID := f.Get("client_id")
	q := oauthdb.New(s.Pool)
	var userID, wsID uuid.UUID
	var scope string
	mismatch := false
	err := db.Tx(r.Context(), s.Pool, func(tx pgx.Tx) error {
		tq := oauthdb.New(tx)
		switch f.Get("grant_type") {
		case "authorization_code":
			row, err := tq.ClaimCode(r.Context(), oauthdb.ClaimCodeParams{CodeHash: hash(f.Get("code")), ClientID: clientID})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Validation("invalid_grant", map[string]string{"code": "invalid, used or expired"})
			}
			if err != nil {
				return err
			}
			sum := sha256.Sum256([]byte(f.Get("code_verifier")))
			ok := subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(row.Challenge)) == 1
			if f.Get("code_verifier") == "" || !ok || f.Get("redirect_uri") != row.RedirectUri {
				// The code stays used: a wrong verifier burns it, so it cannot be guessed at.
				mismatch = true
				return nil // commit: the claim must stay
			}
			userID, wsID, scope = row.UserID, row.WorkspaceID, row.Scope
		case "refresh_token":
			row, err := tq.ClaimRefresh(r.Context(), oauthdb.ClaimRefreshParams{TokenHash: hash(f.Get("refresh_token")), ClientID: clientID})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Validation("invalid_grant", map[string]string{"refresh_token": "invalid, used or expired"})
			}
			if err != nil {
				return err
			}
			userID, wsID, scope = row.UserID, row.WorkspaceID, row.Scope
		default:
			return httpx.Validation("unsupported_grant_type", map[string]string{"grant_type": "authorization_code or refresh_token"})
		}
		return nil
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Status == 422 {
			code := "invalid_grant"
			if he.Message == "unsupported_grant_type" {
				code = he.Message
			}
			oauthError(w, 400, code, "the grant is invalid, expired or already used")
			return
		}
		oauthError(w, 500, "server_error", "could not issue a token")
		return
	}
	if mismatch {
		oauthError(w, 400, "invalid_grant", "the grant is invalid, expired or already used")
		return
	}
	// The person must still belong to the workspace, today, not just when they approved.
	slug, err := q.WorkspaceSlugIfMember(r.Context(), oauthdb.WorkspaceSlugIfMemberParams{ID: wsID, UserID: userID})
	if err != nil {
		oauthError(w, 400, "invalid_grant", "the person no longer belongs to the workspace")
		return
	}
	c, err := q.GetClient(r.Context(), clientID)
	if err != nil {
		oauthError(w, 400, "invalid_client", "unknown client")
		return
	}
	user, err := s.Auth.UserByID(r.Context(), userID)
	if err != nil {
		oauthError(w, 400, "invalid_grant", "unknown person")
		return
	}
	access, err := s.Auth.CreateToken(r.Context(), user, slug, "MCP: "+c.Name, scope, s.accessTTL())
	if err != nil {
		oauthError(w, 500, "server_error", "could not issue a token")
		return
	}
	refresh := random("rt_")
	if err := q.InsertRefresh(r.Context(), oauthdb.InsertRefreshParams{
		TokenHash: hash(refresh), ClientID: clientID, UserID: userID, WorkspaceID: wsID, Scope: scope, ExpiresAt: time.Now().Add(30 * 24 * time.Hour),
	}); err != nil {
		oauthError(w, 500, "server_error", "could not issue a token")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"access_token": access.Token, "token_type": "Bearer", "expires_in": int(s.accessTTL().Seconds()), "refresh_token": refresh, "scope": scope,
	})
}
