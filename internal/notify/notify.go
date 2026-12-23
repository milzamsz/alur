// Package notify turns domain events into inbox notifications and serves the inbox.
package notify

import (
	"alur.work/v2/internal/platform/page"
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgtype"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/notify/notifydb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/outbox"
	"alur.work/v2/internal/tenant"
)

// Handlers returns the event handlers to give to the outbox bus.
func Handlers(pool *pgxpool.Pool) map[string][]outbox.Handler {
	s := &Service{Pool: pool}
	return map[string][]outbox.Handler{
		"comment.created":   {s.onComment},
		"work_item.updated": {s.onItemUpdated},
	}
}

// Service creates and serves notifications.
type Service struct{ Pool *pgxpool.Pool }

type commentEvent struct {
	CommentID  uuid.UUID `json:"comment_id"`
	WorkItemID uuid.UUID `json:"work_item_id"`
	ActorID    uuid.UUID `json:"actor_id"`
}

// mentionRE finds "@name@example.com" in a comment: the address of the person, written after an @.
var mentionRE = regexp.MustCompile(`@([A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,})`)

// Mentions returns the lower-cased addresses a comment names with @, each once.
func Mentions(body string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range mentionRE.FindAllStringSubmatch(body, -1) {
		a := strings.ToLower(m[1])
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

type updatedEvent struct {
	WorkItemID uuid.UUID   `json:"work_item_id"`
	ActorID    uuid.UUID   `json:"actor_id"`
	Assigned   []uuid.UUID `json:"assigned"`
}

// notify gives each person a notification for an event, except the person who
// caused it and anyone who can no longer see the project. A repeat of the same
// event adds nothing: the row is unique per event and person.
func (s *Service) notify(ctx context.Context, e outbox.Event, kind string, actor, item uuid.UUID, people []uuid.UUID) error {
	q := notifydb.New(s.Pool)
	it, err := q.ItemForNotify(ctx, notifydb.ItemForNotifyParams{WorkspaceID: e.WorkspaceID, ID: item})
	if err == pgx.ErrNoRows {
		return nil // the item is gone; nothing to tell anyone
	}
	if err != nil {
		return err
	}
	seen := map[uuid.UUID]bool{actor: true}
	for _, u := range people {
		if seen[u] {
			continue
		}
		seen[u] = true
		ok, err := q.CanSee(ctx, notifydb.CanSeeParams{WorkspaceID: e.WorkspaceID, ProjectID: it.ProjectID, UserID: u})
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := q.Insert(ctx, notifydb.InsertParams{
			ID: uuid.New(), WorkspaceID: e.WorkspaceID, UserID: u, EventID: e.ID, Kind: kind,
			ActorID: uuid.NullUUID{UUID: actor, Valid: actor != uuid.Nil}, ProjectID: it.ProjectID, WorkItemID: item,
			Identifier: it.ProjectIdentifier + "-" + strconv.Itoa(int(it.Sequence)), Title: it.Title,
		}); err != nil {
			return err
		}
		// Tell the person's open browsers to look at the inbox again. Nothing about the notification is in the
		// signal; a repeat of it only makes a browser look twice.
		if err := outbox.InsertStream(ctx, s.Pool, e.WorkspaceID, "notification.created", map[string]any{"user_id": u}); err != nil {
			return err
		}
	}
	return nil
}

// onComment tells the people a comment mentions, and the creator and the assignees of the item, about it. A person
// who is mentioned hears "mentioned you", not also "commented".
func (s *Service) onComment(ctx context.Context, e outbox.Event) error {
	var p commentEvent
	if err := json.Unmarshal(e.Payload, &p); err != nil {
		return nil
	}
	q := notifydb.New(s.Pool)
	it, err := q.ItemForNotify(ctx, notifydb.ItemForNotifyParams{WorkspaceID: e.WorkspaceID, ID: p.WorkItemID})
	if err == pgx.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	mentioned := map[uuid.UUID]bool{}
	if body, err := q.CommentBody(ctx, notifydb.CommentBodyParams{WorkspaceID: e.WorkspaceID, ID: p.CommentID}); err == nil {
		if addrs := Mentions(body); len(addrs) > 0 {
			ids, err := q.MembersByEmail(ctx, notifydb.MembersByEmailParams{WorkspaceID: e.WorkspaceID, Emails: addrs})
			if err != nil {
				return err
			}
			for _, id := range ids {
				mentioned[id] = true
			}
			if err := s.notify(ctx, e, "mention", p.ActorID, p.WorkItemID, ids); err != nil {
				return err
			}
		}
	} else if err != pgx.ErrNoRows {
		return err
	}
	people := []uuid.UUID{it.CreatedBy}
	as, err := q.ItemAssignees(ctx, notifydb.ItemAssigneesParams{WorkspaceID: e.WorkspaceID, WorkItemID: p.WorkItemID})
	if err != nil {
		return err
	}
	people = append(people, as...)
	subs, err := q.ItemSubscribers(ctx, notifydb.ItemSubscribersParams{WorkspaceID: e.WorkspaceID, WorkItemID: p.WorkItemID})
	if err != nil {
		return err
	}
	people = append(people, subs...)
	rest := people[:0:0]
	for _, u := range people {
		if !mentioned[u] {
			rest = append(rest, u)
		}
	}
	return s.notify(ctx, e, "comment", p.ActorID, p.WorkItemID, rest)
}

// onItemUpdated tells newly assigned people that work was given to them.
func (s *Service) onItemUpdated(ctx context.Context, e outbox.Event) error {
	var p updatedEvent
	if err := json.Unmarshal(e.Payload, &p); err != nil || len(p.Assigned) == 0 {
		return nil
	}
	return s.notify(ctx, e, "assigned", p.ActorID, p.WorkItemID, p.Assigned)
}

// Item is one inbox row in the API.
type Item struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	ActorEmail string     `json:"actor_email"`
	Identifier string     `json:"identifier"`
	Title      string     `json:"title"`
	CreatedAt  time.Time  `json:"created_at"`
	ReadAt     *time.Time `json:"read_at"`
}

// Mount registers the inbox routes behind tenant.ActorMiddleware. A person only
// ever sees their own notifications.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	r.Get("/notifications", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		q := r.URL.Query()
		limit := page.Limit(q.Get("limit"), 30, 100)
		p := notifydb.ListParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, UnreadOnly: q.Get("unread") == "true", PageLimit: int32(limit + 1)} // #nosec G115 -- limit is 1..100; one more says whether a page follows
		if c := q.Get("cursor"); c != "" {
			at, id, err := page.DecodeTimeID(c, "notifications")
			if err != nil {
				return httpx.Validation("invalid cursor", map[string]string{"cursor": "not a valid cursor; use the next_cursor of the previous page"})
			}
			p.AfterAt, p.AfterID = pgtype.Timestamptz{Time: at, Valid: true}, uuid.NullUUID{UUID: id, Valid: true}
		}
		db := notifydb.New(s.Pool)
		rows, err := db.List(r.Context(), p)
		if err != nil {
			return err
		}
		rows, more := page.Window(rows, limit)
		unread, err := db.UnreadCount(r.Context(), notifydb.UnreadCountParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID})
		if err != nil {
			return err
		}
		items := make([]Item, 0, len(rows))
		for _, x := range rows {
			it := Item{ID: x.ID, Kind: x.Kind, Identifier: x.Identifier, Title: x.Title, CreatedAt: x.CreatedAt}
			if x.ActorEmail != nil {
				it.ActorEmail = *x.ActorEmail
			}
			if x.ReadAt.Valid {
				t := x.ReadAt.Time
				it.ReadAt = &t
			}
			items = append(items, it)
		}
		body := map[string]any{"items": items, "unread": unread}
		if more {
			last := rows[len(rows)-1]
			body["next_cursor"] = page.EncodeTimeID("notifications", last.CreatedAt, last.ID)
		}
		httpx.WriteJSON(w, http.StatusOK, body)
		return nil
	}))
	r.Post("/notifications/read-all", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		if err := notifydb.New(s.Pool).MarkAllRead(r.Context(), notifydb.MarkAllReadParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID}); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Post("/notifications/{id}/read", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		a := actor(r)
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		n, err := notifydb.New(s.Pool).MarkRead(r.Context(), notifydb.MarkReadParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
