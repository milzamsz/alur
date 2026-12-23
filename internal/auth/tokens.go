package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/auth/authdb"
	"alur.work/v2/internal/platform/httpx"
)

// TokenPrefix marks an Alur API token, so one that leaks into a log or a
// repository is easy to recognise and revoke.
const TokenPrefix = "alur_"

// legacyPrefixes mark tokens made by Alur v1, which keep working after the data migration:
// personal access tokens ("pat_") and the access tokens of MCP connectors ("mcp_at_").
var legacyPrefixes = []string{"pat_", "mcp_at_"}

func knownPrefix(t string) bool {
	if strings.HasPrefix(t, TokenPrefix) {
		return true
	}
	for _, p := range legacyPrefixes {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// Token scopes.
const (
	ScopeRead  = "read"
	ScopeWrite = "write"
)

// TokenInfo describes a verified API token: whose it is, which workspace it is
// bound to and what it may do.
type TokenInfo struct {
	ID            uuid.UUID
	Scope         string
	WorkspaceID   uuid.UUID
	WorkspaceSlug string
}

// CreatedToken is returned once, when a token is made. The plaintext is never stored.
type CreatedToken struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Scope     string     `json:"scope"`
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// CreateToken makes a token for a workspace the user belongs to. The caller
// must be a member of the workspace (checked here, not trusted from the client).
func (s *Service) CreateToken(ctx context.Context, user User, workspaceSlug, name, scope string, ttl time.Duration) (CreatedToken, error) {
	name = strings.TrimSpace(name)
	f := map[string]string{}
	if name == "" || len(name) > 80 {
		f["name"] = "required, at most 80 characters"
	}
	if scope != ScopeRead && scope != ScopeWrite {
		f["scope"] = "read or write"
	}
	if len(f) > 0 {
		return CreatedToken{}, httpx.Validation("invalid token", f)
	}
	var wsID uuid.UUID
	err := s.Pool.QueryRow(ctx,
		`SELECT w.id FROM workspaces w JOIN workspace_members m ON m.workspace_id = w.id WHERE w.slug = $1 AND m.user_id = $2`,
		workspaceSlug, user.ID).Scan(&wsID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreatedToken{}, httpx.NotFound()
	}
	if err != nil {
		return CreatedToken{}, err
	}
	raw, err := newToken()
	if err != nil {
		return CreatedToken{}, err
	}
	plain := TokenPrefix + raw
	var exp *time.Time
	pgExp := authdbTimestamp(nil)
	if ttl > 0 {
		t := s.now().Add(ttl)
		exp = &t
		pgExp = authdbTimestamp(&t)
	}
	row, err := authdb.New(s.Pool).InsertToken(ctx, authdb.InsertTokenParams{
		ID: uuid.New(), UserID: user.ID, WorkspaceID: wsID, Name: name, TokenHash: hash(plain), Scope: scope, ExpiresAt: pgExp,
	})
	if err != nil {
		return CreatedToken{}, err
	}
	if err := audit.Record(ctx, s.Pool, wsID, user.ID, "token.created", "token", row.ID.String(), map[string]any{"name": row.Name, "scope": row.Scope}); err != nil {
		return CreatedToken{}, err
	}
	return CreatedToken{ID: row.ID, Name: row.Name, Scope: row.Scope, Token: plain, ExpiresAt: exp}, nil
}

// AuthenticateToken verifies an API token. Unknown, revoked and expired tokens
// and tokens of disabled users all look the same.
func (s *Service) AuthenticateToken(ctx context.Context, plain string) (User, TokenInfo, error) {
	if !knownPrefix(plain) {
		return User{}, TokenInfo{}, httpx.Unauthorized()
	}
	q := authdb.New(s.Pool)
	row, err := q.GetTokenAuth(ctx, hash(plain))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, TokenInfo{}, httpx.Unauthorized()
	}
	if err != nil {
		return User{}, TokenInfo{}, err
	}
	if row.DisabledAt.Valid {
		return User{}, TokenInfo{}, httpx.Unauthorized()
	}
	_ = q.TouchToken(ctx, row.TokenID)
	return User{ID: row.UserID, Email: row.Email, Name: row.Name},
		TokenInfo{ID: row.TokenID, Scope: row.Scope, WorkspaceID: row.WorkspaceID, WorkspaceSlug: row.WorkspaceSlug}, nil
}

// TokenSummary is one row of a person's token list.
type TokenSummary struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	Workspace  string     `json:"workspace"`
	ExpiresAt  *time.Time `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// ListTokens returns the person's live tokens, never the secrets.
func (s *Service) ListTokens(ctx context.Context, user User) ([]TokenSummary, error) {
	rows, err := authdb.New(s.Pool).ListTokens(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]TokenSummary, 0, len(rows))
	for _, r := range rows {
		ts := TokenSummary{ID: r.ID, Name: r.Name, Scope: r.Scope, Workspace: r.WorkspaceSlug}
		if r.ExpiresAt.Valid {
			t := r.ExpiresAt.Time
			ts.ExpiresAt = &t
		}
		if r.LastUsedAt.Valid {
			t := r.LastUsedAt.Time
			ts.LastUsedAt = &t
		}
		out = append(out, ts)
	}
	return out, nil
}

// RevokeToken ends one of the person's tokens.
func (s *Service) RevokeToken(ctx context.Context, user User, id uuid.UUID) error {
	row, err := authdb.New(s.Pool).RevokeToken(ctx, authdb.RevokeTokenParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	}
	if err != nil {
		return err
	}
	return audit.Record(ctx, s.Pool, row.WorkspaceID, user.ID, "token.revoked", "token", id.String(), map[string]any{"name": row.Name})
}

func authdbTimestamp(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}
