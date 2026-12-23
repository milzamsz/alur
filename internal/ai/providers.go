package ai

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Kinds of model a workspace can bring. OpenAI compatible comes first: most gateways and local servers speak it.
const (
	KindOpenAICompatible = "openai_compatible"
	KindAnthropic        = "anthropic"
	maxProviders         = 5
)

// ModelProvider is the API shape of a workspace's model. The key is never returned, only whether there is one and its
// last characters, so a person can tell which key is stored.
type ModelProvider struct {
	ID        uuid.UUID `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	BaseURL   string    `json:"base_url"`
	Model     string    `json:"model"`
	KeySet    bool      `json:"key_set"`
	KeyHint   string    `json:"key_hint"`
	Default   bool      `json:"default"`
	CreatedAt time.Time `json:"created_at"`
}

// client reaches models a person named by address, so it refuses private addresses (a model URL must not be a way into
// the network behind the server) and does not follow redirects. A test or a local setup allows them.
func (s *Service) client() *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if !s.AllowPrivate && (ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()) {
			return errors.New("the model address is private")
		}
		return nil
	}}
	return &http.Client{
		Timeout:       60 * time.Second,
		Transport:     &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type chosenKey struct{}

// choosing makes the model a person picked, from those of the workspace, answer in place of the default.
func choosing(ctx context.Context, id *uuid.UUID) context.Context {
	if id == nil {
		return ctx
	}
	return context.WithValue(ctx, chosenKey{}, *id)
}

// providerFor is the model that answers for a workspace: the one picked for the question, else the one it chose as
// default, else the server's.
func (s *Service) providerFor(ctx context.Context, ws uuid.UUID) (Provider, error) {
	var kind, base, model, key string
	var err error
	if id, ok := ctx.Value(chosenKey{}).(uuid.UUID); ok {
		err = s.Pool.QueryRow(ctx, `SELECT kind, base_url, model, api_key FROM ai_providers WHERE workspace_id = $1 AND id = $2`, ws, id).Scan(&kind, &base, &model, &key)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.NotFound() // another workspace's model, or one that was removed
		}
	} else {
		err = s.Pool.QueryRow(ctx, `SELECT kind, base_url, model, api_key FROM ai_providers WHERE workspace_id = $1 AND is_default`, ws).Scan(&kind, &base, &model, &key)
		if errors.Is(err, pgx.ErrNoRows) {
			return s.Provider, nil
		}
	}
	if err != nil {
		return nil, err
	}
	if kind == KindAnthropic {
		return &Anthropic{APIKey: key, Model: model, BaseURL: base, Client: s.client()}, nil
	}
	return &OpenAICompatible{APIKey: key, Model: model, BaseURL: base, Client: s.client()}, nil
}

// Source says where answers come from: "workspace", "server", or "" when the assistant is off.
func (s *Service) source(ctx context.Context, ws uuid.UUID) string {
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM ai_providers WHERE workspace_id = $1 AND is_default`, ws).Scan(&n); err == nil && n > 0 {
		return "workspace"
	}
	if s.Provider != nil {
		return "server"
	}
	return ""
}

func hint(key string) string {
	if len(key) < 8 {
		return ""
	}
	return "…" + key[len(key)-4:]
}

type providerInput struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	Model   string `json:"model"`
	APIKey  string `json:"api_key"`
	Default bool   `json:"default"`
}

func (s *Service) validate(in *providerInput) error {
	in.Name, in.Model, in.BaseURL, in.APIKey = strings.TrimSpace(in.Name), strings.TrimSpace(in.Model), strings.TrimSpace(in.BaseURL), strings.TrimSpace(in.APIKey)
	f := map[string]string{}
	if in.Kind != KindOpenAICompatible && in.Kind != KindAnthropic {
		f["kind"] = "choose OpenAI compatible or Anthropic"
	}
	if in.Name == "" || len([]rune(in.Name)) > 60 {
		f["name"] = "give it a name of up to 60 characters"
	}
	if in.Model == "" || len(in.Model) > 120 {
		f["model"] = "name the model, for example gpt-4o-mini"
	}
	if len(in.APIKey) > 500 {
		f["api_key"] = "that key is too long"
	}
	if in.Kind == KindAnthropic && in.APIKey == "" {
		f["api_key"] = "an Anthropic model needs a key"
	}
	if in.Kind == KindOpenAICompatible && in.BaseURL == "" {
		f["base_url"] = "give the address of the API, for example https://api.openai.com/v1"
	}
	if in.BaseURL != "" {
		u, err := url.Parse(in.BaseURL)
		ok := err == nil && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "https" || (u.Scheme == "http" && s.AllowPrivate))
		if !ok {
			f["base_url"] = "use an https address without a password or query"
		}
	}
	if len(f) > 0 {
		return httpx.Validation("check the model", f)
	}
	return nil
}

func (s *Service) providers(r chi.Router, actor func(*http.Request) tenant.Actor) {
	id := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/ai/providers", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := staff(a); err != nil {
			return err
		}
		rows, err := s.Pool.Query(r.Context(), `SELECT id, kind, name, base_url, model, api_key, is_default, created_at FROM ai_providers WHERE workspace_id = $1 ORDER BY created_at, id`, a.WorkspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		out := []ModelProvider{}
		for rows.Next() {
			var p ModelProvider
			var key string
			if err := rows.Scan(&p.ID, &p.Kind, &p.Name, &p.BaseURL, &p.Model, &key, &p.Default, &p.CreatedAt); err != nil {
				return err
			}
			p.KeySet, p.KeyHint = key != "", hint(key)
			out = append(out, p)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out, "server_model": s.Provider != nil})
		return rows.Err()
	}))
	// The models a member may pick for a question: their names, never their addresses or keys.
	r.Get("/ai/models", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		rows, err := s.Pool.Query(r.Context(), `SELECT id, name, model, is_default FROM ai_providers WHERE workspace_id = $1 ORDER BY created_at, id`, a.WorkspaceID)
		if err != nil {
			return err
		}
		defer rows.Close()
		type pick struct {
			ID      uuid.UUID `json:"id"`
			Name    string    `json:"name"`
			Model   string    `json:"model"`
			Default bool      `json:"default"`
		}
		out := []pick{}
		for rows.Next() {
			var p pick
			if err := rows.Scan(&p.ID, &p.Name, &p.Model, &p.Default); err != nil {
				return err
			}
			out = append(out, p)
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
		return rows.Err()
	}))
	r.Post("/ai/providers", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := staff(a); err != nil {
			return err
		}
		var in providerInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := s.validate(&in); err != nil {
			return err
		}
		tx, err := s.Pool.Begin(r.Context())
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(r.Context()) }()
		var n int
		if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM ai_providers WHERE workspace_id = $1`, a.WorkspaceID).Scan(&n); err != nil {
			return err
		}
		if n >= maxProviders {
			return httpx.Conflict("a workspace can keep up to 5 models", nil)
		}
		makeDefault := in.Default || n == 0
		if makeDefault {
			if _, err := tx.Exec(r.Context(), `UPDATE ai_providers SET is_default = false WHERE workspace_id = $1`, a.WorkspaceID); err != nil {
				return err
			}
		}
		p := ModelProvider{ID: uuid.New(), Kind: in.Kind, Name: in.Name, BaseURL: in.BaseURL, Model: in.Model, KeySet: in.APIKey != "", KeyHint: hint(in.APIKey), Default: makeDefault}
		if err := tx.QueryRow(r.Context(), `INSERT INTO ai_providers (id, workspace_id, kind, name, base_url, model, api_key, is_default, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING created_at`,
			p.ID, a.WorkspaceID, p.Kind, p.Name, p.BaseURL, p.Model, in.APIKey, makeDefault, a.UserID).Scan(&p.CreatedAt); err != nil {
			return err
		}
		if err := tx.Commit(r.Context()); err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, p)
		return nil
	}))
	r.Put("/ai/providers/{id}/default", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := staff(a); err != nil {
			return err
		}
		pid, err := id(r)
		if err != nil {
			return err
		}
		tx, err := s.Pool.Begin(r.Context())
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(r.Context()) }()
		var found uuid.UUID
		if err := tx.QueryRow(r.Context(), `SELECT id FROM ai_providers WHERE id = $1 AND workspace_id = $2`, pid, a.WorkspaceID).Scan(&found); err != nil {
			return httpx.NotFound()
		}
		if _, err := tx.Exec(r.Context(), `UPDATE ai_providers SET is_default = (id = $1) WHERE workspace_id = $2`, pid, a.WorkspaceID); err != nil {
			return err
		}
		if err := tx.Commit(r.Context()); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Delete("/ai/providers/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := staff(a); err != nil {
			return err
		}
		pid, err := id(r)
		if err != nil {
			return err
		}
		tx, err := s.Pool.Begin(r.Context())
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(r.Context()) }()
		var wasDefault bool
		if err := tx.QueryRow(r.Context(), `DELETE FROM ai_providers WHERE id = $1 AND workspace_id = $2 RETURNING is_default`, pid, a.WorkspaceID).Scan(&wasDefault); err != nil {
			return httpx.NotFound()
		}
		if wasDefault { // the oldest of those left answers now, so the assistant does not go quiet
			if _, err := tx.Exec(r.Context(), `UPDATE ai_providers SET is_default = true WHERE id = (SELECT id FROM ai_providers WHERE workspace_id = $1 ORDER BY created_at, id LIMIT 1)`, a.WorkspaceID); err != nil {
				return err
			}
		}
		if err := tx.Commit(r.Context()); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
