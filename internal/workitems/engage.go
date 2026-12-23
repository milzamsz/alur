package workitems

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// Subscription says whether the caller follows a work item and how many people do.
type Subscription struct {
	Subscribed bool `json:"subscribed"`
	Followers  int  `json:"followers"`
}

// follow makes a person follow an item; following twice changes nothing.
func follow(ctx context.Context, q *workitemsdb.Queries, ws, item, user uuid.UUID) error {
	return q.Subscribe(ctx, workitemsdb.SubscribeParams{WorkspaceID: ws, WorkItemID: item, UserID: user})
}

func (s *Service) Subscription(ctx context.Context, a tenant.Actor, projectRef string, seq int32) (Subscription, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return Subscription{}, err
	}
	return subscriptionOf(ctx, workitemsdb.New(s.Pool), a, w.ID)
}

func subscriptionOf(ctx context.Context, q *workitemsdb.Queries, a tenant.Actor, item uuid.UUID) (Subscription, error) {
	r, err := q.SubscriptionOf(ctx, workitemsdb.SubscriptionOfParams{WorkspaceID: a.WorkspaceID, WorkItemID: item, UserID: a.UserID})
	return Subscription{Subscribed: r.Subscribed, Followers: int(r.Followers)}, err
}

// SetSubscription follows or stops following an item. Anyone who can see it may follow it.
func (s *Service) SetSubscription(ctx context.Context, a tenant.Actor, projectRef string, seq int32, on bool) (Subscription, error) {
	var out Subscription
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.View)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		if on {
			err = follow(ctx, q, a.WorkspaceID, w.ID, a.UserID)
		} else {
			err = q.Unsubscribe(ctx, workitemsdb.UnsubscribeParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, UserID: a.UserID})
		}
		if err != nil {
			return err
		}
		out, err = subscriptionOf(ctx, q, a, w.ID)
		return err
	})
	return out, err
}

// ---- links ----

// Link is a web address kept on a work item.
type Link struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	CreatedBy uuid.UUID `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

const maxLinks = 20

func (s *Service) ListLinks(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]Link, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ListLinks(ctx, workitemsdb.ListLinksParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Link, 0, len(rows))
	for _, l := range rows {
		out = append(out, Link{l.ID, l.Title, l.Url, l.CreatedBy, l.CreatedAt})
	}
	return out, nil
}

// AddLink keeps a web address on an item. The address must be http or https; a blank title shows the host.
func (s *Service) AddLink(ctx context.Context, a tenant.Actor, projectRef string, seq int32, title, link string) (Link, error) {
	title, link = strings.TrimSpace(title), strings.TrimSpace(link)
	u, perr := url.Parse(link)
	if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(link) > 2000 {
		return Link{}, httpx.Validation("invalid link", map[string]string{"url": "a web address starting with http:// or https://"})
	}
	if len(title) > 200 {
		return Link{}, httpx.Validation("invalid link", map[string]string{"title": "at most 200 characters"})
	}
	if title == "" {
		title = u.Host
	}
	var out Link
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.Edit)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		n, err := q.CountLinks(ctx, workitemsdb.CountLinksParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID})
		if err != nil {
			return err
		}
		if n >= maxLinks {
			return httpx.Validation("too many links", map[string]string{"url": "at most 20 links on one work item"})
		}
		l, err := q.InsertLink(ctx, workitemsdb.InsertLinkParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, Title: title, Url: link, CreatedBy: a.UserID})
		if err != nil {
			return err
		}
		out = Link{l.ID, l.Title, l.Url, l.CreatedBy, l.CreatedAt}
		return nil
	})
	return out, err
}

func (s *Service) DeleteLink(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.Edit)
		if err != nil {
			return err
		}
		n, err := workitemsdb.New(tx).DeleteLink(ctx, workitemsdb.DeleteLinkParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		return nil
	})
}

// ---- activity ----

// Activity is one change to a work item.
type Activity struct {
	ID        uuid.UUID  `json:"id"`
	ActorID   *uuid.UUID `json:"actor_id"`
	Actor     string     `json:"actor"`
	Field     string     `json:"field"`
	Old       string     `json:"old"`
	New       string     `json:"new"`
	CreatedAt time.Time  `json:"created_at"`
}

// ListActivity returns the latest 100 changes of an item, newest first. For assignees the values are shown as names.
func (s *Service) ListActivity(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]Activity, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return nil, err
	}
	q := workitemsdb.New(s.Pool)
	rows, err := q.ListActivity(ctx, workitemsdb.ListActivityParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Activity, 0, len(rows))
	names := map[string]string{}
	label := func(v string) string {
		id, err := uuid.Parse(v)
		if err != nil {
			return v
		}
		if n, ok := names[v]; ok {
			return n
		}
		n, err := q.UserLabel(ctx, id)
		if err != nil {
			n = ""
		}
		names[v] = n
		return n
	}
	for _, r := range rows {
		o, n := r.OldValue, r.NewValue
		if r.Field == "assignee" {
			o, n = label(o), label(n)
		}
		var actor *uuid.UUID
		if r.ActorID.Valid {
			id := r.ActorID.UUID
			actor = &id
		}
		out = append(out, Activity{r.ID, actor, r.Actor, r.Field, o, n, r.CreatedAt})
	}
	return out, nil
}

type change struct{ field, old, new string }

// record writes one activity row per change.
func record(ctx context.Context, q *workitemsdb.Queries, a tenant.Actor, item uuid.UUID, cs []change) error {
	for _, c := range cs {
		if err := q.InsertActivity(ctx, workitemsdb.InsertActivityParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, WorkItemID: item, ActorID: uuid.NullUUID{UUID: a.UserID, Valid: true}, Field: c.field, OldValue: c.old, NewValue: c.new}); err != nil {
			return err
		}
	}
	return nil
}

func dateText(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format("2006-01-02")
}
