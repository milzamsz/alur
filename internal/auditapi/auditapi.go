// Package auditapi serves the audit log to workspace owners and admins.
package auditapi

import (
	"alur.work/v2/internal/platform/page"
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/audit/auditdb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// Entry is the API shape of one audit row.
type Entry struct {
	ID         uuid.UUID       `json:"id"`
	ActorID    *uuid.UUID      `json:"actor_id"`
	ActorEmail string          `json:"actor_email"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Detail     json.RawMessage `json:"detail"`
	CreatedAt  time.Time       `json:"created_at"`
}

// List returns one page of the audit log, newest first. Only workspace owners and admins may read it.
// next is empty on the last page.
func List(ctx context.Context, pool *pgxpool.Pool, a tenant.Actor, limit int, cursor, action string) (items []Entry, next string, err error) {
	if !a.Staff() {
		return nil, "", httpx.Forbidden("only workspace owners and admins can read the audit log")
	}
	p := auditdb.ListParams{WorkspaceID: a.WorkspaceID, PageLimit: int32(limit + 1)} // #nosec G115 -- limit is 1..200; one more says whether a page follows
	if action != "" {
		p.Action.String, p.Action.Valid = action, true
	}
	if cursor != "" {
		at, id, err := page.DecodeTimeID(cursor, "audit")
		if err != nil {
			return nil, "", httpx.Validation("invalid cursor", map[string]string{"cursor": "not a valid cursor; use the next_cursor of the previous page"})
		}
		p.AfterAt, p.AfterID = pgtype.Timestamptz{Time: at, Valid: true}, uuid.NullUUID{UUID: id, Valid: true}
	}
	rows, err := auditdb.New(pool).List(ctx, p)
	if err != nil {
		return nil, "", err
	}
	rows, more := page.Window(rows, limit)
	items = make([]Entry, 0, len(rows))
	for _, x := range rows {
		e := Entry{ID: x.ID, ActorEmail: deref(x.ActorEmail), Action: x.Action, TargetType: x.TargetType, TargetID: x.TargetID, Detail: x.Detail, CreatedAt: x.CreatedAt}
		if x.ActorID.Valid {
			id := uuid.UUID(x.ActorID.UUID)
			e.ActorID = &id
		}
		items = append(items, e)
	}
	if more {
		last := rows[len(rows)-1]
		next = page.EncodeTimeID("audit", last.CreatedAt, last.ID)
	}
	return items, next, nil
}

// Mount registers GET /audit-log behind tenant.ActorMiddleware.
func Mount(r chi.Router, pool *pgxpool.Pool) {
	r.Get("/audit-log", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		items, next, err := List(r.Context(), pool, tenant.ActorFrom(r.Context()), page.Limit(q.Get("limit"), 50, 200), q.Get("cursor"), q.Get("action"))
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
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
