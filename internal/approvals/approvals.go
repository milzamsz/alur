// Package approvals lets a person approve one exact action that an AI agent asked for through MCP.
//
// A model that reads untrusted text (a work item, a page, an e-mail) can be talked into calling a
// sensitive tool. "Ask the user first" in a tool description does not stop that, because the model can
// simply claim it asked. So for the tools that matter, the server itself requires a person's approval:
//
//   - the agent calls the tool and is refused with approval_required and a link;
//   - the person opens the link in the signed-in app (a cookie session, never a token) and approves;
//   - the agent repeats the same call, and it runs once.
//
// An approval belongs to one user in one workspace, to one tool, and to one exact set of arguments (a
// hash). It expires after ten minutes, it is used up by the call it allows, and a changed argument is a
// different action that needs its own approval.
package approvals

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/approvals/approvalsdb"
	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
)

// Service keeps the approvals. BaseURL is the public address, for the link the agent shows the person.
type Service struct {
	Pool    *pgxpool.Pool
	BaseURL string
}

// canonical returns the arguments as JSON with sorted keys and no insignificant whitespace, and the
// hash that binds an approval to them. The same call always gives the same hash; any change gives
// another.
func canonical(tool string, args map[string]json.RawMessage) (body, hash []byte, err error) {
	decoded := make(map[string]any, len(args))
	for k, raw := range args {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		decoded[k] = v
	}
	body, err = json.Marshal(decoded) // map keys are sorted by the encoder
	if err != nil {
		return nil, nil, err
	}
	h := sha256.New()
	h.Write([]byte("alur-mcp-approval-v1\x00"))
	h.Write([]byte(tool))
	h.Write([]byte{0})
	h.Write(body)
	return body, h.Sum(nil), nil
}

// Gate decides whether a sensitive call may run now. It returns nil when a person has approved exactly
// this call (and uses the approval up), and otherwise an error to hand back to the agent: the approval is
// required, or the person refused it a moment ago.
func (s *Service) Gate(ctx context.Context, user auth.User, tok auth.TokenInfo, tool, summary string, args map[string]json.RawMessage) error {
	body, hash, err := canonical(tool, args)
	if err != nil {
		return httpx.Validation("invalid arguments", map[string]string{"arguments": "cannot be read"})
	}
	var verdict error
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := approvalsdb.New(tx)
		id, err := q.Consume(ctx, approvalsdb.ConsumeParams{WorkspaceID: tok.WorkspaceID, UserID: user.ID, Tool: tool, ArgsHash: hash})
		if err == nil {
			return audit.Record(ctx, tx, tok.WorkspaceID, user.ID, "mcp.approval.used", "mcp_approval", id.String(), map[string]any{"tool": tool})
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		denied, err := q.RecentlyDenied(ctx, approvalsdb.RecentlyDeniedParams{WorkspaceID: tok.WorkspaceID, UserID: user.ID, Tool: tool, ArgsHash: hash})
		if err != nil {
			return err
		}
		if denied {
			verdict = &httpx.Error{Status: http.StatusForbidden, Code: "approval_denied",
				Message: "The person said no to this action a moment ago. Do not ask again unless they ask you to."}
			return nil
		}
		if err := q.DeleteOld(ctx, user.ID); err != nil {
			return err
		}
		row, err := q.Request(ctx, approvalsdb.RequestParams{
			ID: uuid.New(), WorkspaceID: tok.WorkspaceID, UserID: user.ID, TokenID: uuid.NullUUID{UUID: tok.ID, Valid: tok.ID != uuid.Nil},
			Tool: tool, ArgsHash: hash, Summary: summary, Args: body,
		})
		if err != nil {
			return err
		}
		url := s.BaseURL + "/approvals?id=" + row.ID.String()
		verdict = &httpx.Error{Status: http.StatusForbidden, Code: "approval_required",
			Message: "A person must approve this exact action first: " + summary + ". Ask them to open " + url + " and approve it, then repeat this same call unchanged. They can refuse; do not try to get around it.",
			Fields:  map[string]string{"approval_id": row.ID.String(), "approval_url": url}}
		return nil
	})
	if err != nil {
		return err
	}
	return verdict
}

// Item is one request waiting for the person.
type Item struct {
	ID        uuid.UUID       `json:"id"`
	Workspace Workspace       `json:"workspace"`
	Tool      string          `json:"tool"`
	Summary   string          `json:"summary"`
	Args      json.RawMessage `json:"args"`
	TokenName string          `json:"token_name"`
	CreatedAt string          `json:"created_at"`
	ExpiresAt string          `json:"expires_at"`
}

// Workspace says where the action would happen.
type Workspace struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// Pending lists what is waiting for this person.
func (s *Service) Pending(ctx context.Context, user auth.User) ([]Item, error) {
	rows, err := approvalsdb.New(s.Pool).ListPending(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(rows))
	for _, r := range rows {
		out = append(out, Item{
			ID: r.ID, Workspace: Workspace{Slug: r.WorkspaceSlug, Name: r.WorkspaceName}, Tool: r.Tool, Summary: r.Summary,
			Args: r.Args, TokenName: r.TokenName, CreatedAt: r.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"), ExpiresAt: r.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	return out, nil
}

// Decide approves or refuses a request. Only the person it is for can, while it waits and before it
// expires; anything else is not found.
func (s *Service) Decide(ctx context.Context, user auth.User, id uuid.UUID, approve bool) error {
	status, action := "denied", "mcp.approval.denied"
	if approve {
		status, action = "approved", "mcp.approval.approved"
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		row, err := approvalsdb.New(tx).Decide(ctx, approvalsdb.DecideParams{ID: id, UserID: user.ID, Status: status})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, row.WorkspaceID, user.ID, action, "mcp_approval", id.String(), map[string]any{"tool": row.Tool})
	})
}

// Routes mounts the person's side of it. Only a signed-in person (a cookie session) may use it: if a token
// could approve, the agent could approve itself, and the whole point would be lost.
func (s *Service) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(auth.Require)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, viaToken := auth.TokenFrom(r.Context()); viaToken {
				httpx.WriteError(w, httpx.Forbidden("approvals are made by a person in the signed-in app, not with a token"))
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		u, _ := auth.FromContext(r.Context())
		items, err := s.Pending(r.Context(), u)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
		return nil
	}))
	decide := func(approve bool) http.HandlerFunc {
		return httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
			u, _ := auth.FromContext(r.Context())
			id, err := uuid.Parse(chi.URLParam(r, "id"))
			if err != nil {
				return httpx.NotFound()
			}
			if err := s.Decide(r.Context(), u, id, approve); err != nil {
				return err
			}
			w.WriteHeader(http.StatusNoContent)
			return nil
		})
	}
	r.Post("/{id}/approve", decide(true))
	r.Post("/{id}/deny", decide(false))
	return r
}
