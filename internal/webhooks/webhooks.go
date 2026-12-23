// Package webhooks owns webhooks: it posts the events of a workspace to the addresses its admins chose, signed
// with a secret, and keeps the last deliveries so a person can see whether it works.
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/outbox"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/webhooks/webhooksdb"
)

// EventTypes are the events a webhook can ask for.
var EventTypes = []string{
	"work_item.created", "work_item.updated", "work_item.deleted", "work_item.restored", "work_item.moved",
	"comment.created", "comment.updated", "comment.deleted", "attachment.added", "attachment.removed",
	"project.created", "project.updated", "state.changed", "cycle.created", "cycle.updated", "module.created",
	"milestone.created", "module_update.posted", "page.created", "page.updated", "page.deleted",
}

// MaxWebhooks is how many webhooks one workspace has.
const MaxWebhooks = 20

// Options tune delivery. AllowPrivate lets a webhook reach private addresses; it is for tests and local setups,
// never for production, where a webhook must not be a way into the network behind the server.
type Options struct {
	AllowPrivate bool
	Timeout      time.Duration
}

// Service holds the webhook use cases.
type Service struct {
	Pool *pgxpool.Pool
	Options
	client *http.Client
}

// New builds the service.
func New(pool *pgxpool.Pool, o Options) *Service {
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	s := &Service{Pool: pool, Options: o}
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if !o.AllowPrivate && (ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()) {
			return errors.New("webhooks cannot reach private addresses")
		}
		return nil
	}}
	s.client = &http.Client{
		Timeout:       o.Timeout,
		Transport:     &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return s
}

// Webhook is the API shape. The secret is only shown when it is made.
type Webhook struct {
	ID        uuid.UUID `json:"id"`
	URL       string    `json:"url"`
	Events    []string  `json:"events"`
	Active    bool      `json:"active"`
	Format    string    `json:"format"`
	Secret    string    `json:"secret,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Delivery is one try to reach a webhook.
type Delivery struct {
	ID         uuid.UUID `json:"id"`
	Event      string    `json:"event"`
	StatusCode int       `json:"status_code"`
	OK         bool      `json:"ok"`
	Error      string    `json:"error"`
	DurationMS int       `json:"duration_ms"`
	CreatedAt  time.Time `json:"created_at"`
}

// Input is what an admin supplies. Events empty means every event.
type Input struct {
	URL    *string   `json:"url"`
	Events *[]string `json:"events"`
	Active *bool     `json:"active"`
	Format *string   `json:"format"`
}

func out(w webhooksdb.Webhook) Webhook {
	ev := w.Events
	if ev == nil {
		ev = []string{}
	}
	return Webhook{ID: w.ID, URL: w.Url, Events: ev, Active: w.Active, Format: w.Format, CreatedAt: w.CreatedAt}
}

func admin(a tenant.Actor) error {
	if a.Role != tenant.RoleOwner && a.Role != tenant.RoleAdmin {
		return httpx.Forbidden("only a workspace owner or admin can manage webhooks")
	}
	return nil
}

func (s *Service) checkURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	bad := func(why string) error { return httpx.Validation("invalid webhook", map[string]string{"url": why}) }
	if err != nil || u.Host == "" || u.User != nil || len(raw) > 500 {
		return bad("an address such as https://example.com/hook")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && s.AllowPrivate) {
		return bad("must start with https://")
	}
	return nil
}

func checkFormat(f string) error {
	if f != "json" && f != "slack" {
		return httpx.Validation("invalid webhook", map[string]string{"format": "json or slack"})
	}
	return nil
}

func checkEvents(ev []string) error {
	known := map[string]bool{}
	for _, e := range EventTypes {
		known[e] = true
	}
	for _, e := range ev {
		if !known[e] {
			return httpx.Validation("invalid webhook", map[string]string{"events": e + " is not an event"})
		}
	}
	return nil
}

// List returns the webhooks of the workspace.
func (s *Service) List(ctx context.Context, a tenant.Actor) ([]Webhook, error) {
	if err := admin(a); err != nil {
		return nil, err
	}
	rows, err := webhooksdb.New(s.Pool).List(ctx, a.WorkspaceID)
	if err != nil {
		return nil, err
	}
	res := make([]Webhook, 0, len(rows))
	for _, r := range rows {
		res = append(res, out(r))
	}
	return res, nil
}

// Create adds a webhook and returns it with its secret, which is not shown again.
func (s *Service) Create(ctx context.Context, a tenant.Actor, in Input) (Webhook, error) {
	if err := admin(a); err != nil {
		return Webhook{}, err
	}
	if in.URL == nil {
		return Webhook{}, httpx.Validation("invalid webhook", map[string]string{"url": "required"})
	}
	if err := s.checkURL(*in.URL); err != nil {
		return Webhook{}, err
	}
	ev := []string{}
	if in.Events != nil {
		ev = *in.Events
	}
	if err := checkEvents(ev); err != nil {
		return Webhook{}, err
	}
	format := "json"
	if in.Format != nil {
		format = *in.Format
	}
	if err := checkFormat(format); err != nil {
		return Webhook{}, err
	}
	q := webhooksdb.New(s.Pool)
	existing, err := q.List(ctx, a.WorkspaceID)
	if err != nil {
		return Webhook{}, err
	}
	if len(existing) >= MaxWebhooks {
		return Webhook{}, httpx.Validation("too many webhooks", map[string]string{"webhooks": "a workspace has at most 20"})
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return Webhook{}, err
	}
	w, err := q.Insert(ctx, webhooksdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, Url: strings.TrimSpace(*in.URL), Secret: "whsec_" + hex.EncodeToString(raw), Events: ev, CreatedBy: a.UserID, Format: format})
	if err != nil {
		return Webhook{}, err
	}
	o := out(w)
	o.Secret = w.Secret
	return o, nil
}

// Change edits a webhook.
func (s *Service) Change(ctx context.Context, a tenant.Actor, id uuid.UUID, in Input) (Webhook, error) {
	if err := admin(a); err != nil {
		return Webhook{}, err
	}
	p := webhooksdb.UpdateParams{WorkspaceID: a.WorkspaceID, ID: id}
	if in.URL != nil {
		if err := s.checkURL(*in.URL); err != nil {
			return Webhook{}, err
		}
		p.Url = pgtype.Text{String: strings.TrimSpace(*in.URL), Valid: true}
	}
	if in.Events != nil {
		if err := checkEvents(*in.Events); err != nil {
			return Webhook{}, err
		}
		p.Events = *in.Events
		if p.Events == nil {
			p.Events = []string{}
		}
	}
	if in.Active != nil {
		p.Active = pgtype.Bool{Bool: *in.Active, Valid: true}
	}
	if in.Format != nil {
		if err := checkFormat(*in.Format); err != nil {
			return Webhook{}, err
		}
		p.Format = pgtype.Text{String: *in.Format, Valid: true}
	}
	w, err := webhooksdb.New(s.Pool).Update(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return Webhook{}, httpx.NotFound()
	}
	return out(w), err
}

// Delete removes a webhook.
func (s *Service) Delete(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	if err := admin(a); err != nil {
		return err
	}
	q := webhooksdb.New(s.Pool)
	if _, err := q.Get(ctx, webhooksdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	} else if err != nil {
		return err
	}
	return q.Delete(ctx, webhooksdb.DeleteParams{WorkspaceID: a.WorkspaceID, ID: id})
}

// Deliveries returns the last tries to reach a webhook, newest first.
func (s *Service) Deliveries(ctx context.Context, a tenant.Actor, id uuid.UUID) ([]Delivery, error) {
	if err := admin(a); err != nil {
		return nil, err
	}
	q := webhooksdb.New(s.Pool)
	if _, err := q.Get(ctx, webhooksdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound()
	} else if err != nil {
		return nil, err
	}
	rows, err := q.Deliveries(ctx, webhooksdb.DeliveriesParams{WorkspaceID: a.WorkspaceID, WebhookID: id})
	res := make([]Delivery, 0, len(rows))
	for _, r := range rows {
		res = append(res, Delivery{r.ID, r.EventType, int(r.StatusCode), r.Ok, r.Error, int(r.DurationMs), r.CreatedAt})
	}
	return res, err
}

// Sign is the signature of a body: sha256= and the hex of an HMAC with the secret.
func Sign(secret string, body []byte) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write(body)
	return "sha256=" + hex.EncodeToString(h.Sum(nil))
}

// send posts one event to one webhook and records how it went.
func (s *Service) send(ctx context.Context, w webhooksdb.Webhook, event string, eventID uuid.UUID, data json.RawMessage) Delivery {
	var body []byte
	if w.Format == "slack" {
		body, _ = json.Marshal(map[string]string{"text": s.describe(ctx, w.WorkspaceID, event, data)})
	} else {
		body, _ = json.Marshal(map[string]any{"id": eventID, "type": event, "workspace_id": w.WorkspaceID, "created_at": time.Now().UTC(), "data": data})
	}
	start := time.Now()
	d := Delivery{ID: uuid.New(), Event: event, CreatedAt: start}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Url, bytes.NewReader(body))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "alur-webhooks/1")
		req.Header.Set("X-Alur-Event", event)
		req.Header.Set("X-Alur-Delivery", d.ID.String())
		req.Header.Set("X-Alur-Signature", Sign(w.Secret, body))
		var res *http.Response
		if res, err = s.client.Do(req); err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
			_ = res.Body.Close()
			d.StatusCode = res.StatusCode
			d.OK = res.StatusCode >= 200 && res.StatusCode < 300
			if !d.OK {
				d.Error = fmt.Sprintf("the address answered %d", res.StatusCode)
			}
		}
	}
	if err != nil {
		d.Error = "could not reach the address"
		var ue *url.Error
		if errors.As(err, &ue) && strings.Contains(ue.Error(), "private addresses") {
			d.Error = "webhooks cannot reach private addresses"
		}
	}
	d.DurationMS = int(time.Since(start).Milliseconds())
	q := webhooksdb.New(s.Pool)
	// The record is made even when the request's own context is over.
	rctx := context.WithoutCancel(ctx)
	_ = q.RecordDelivery(rctx, webhooksdb.RecordDeliveryParams{ID: d.ID, WebhookID: w.ID, WorkspaceID: w.WorkspaceID, EventType: event, StatusCode: int32(d.StatusCode), Ok: d.OK, Error: d.Error, DurationMs: int32(d.DurationMS)}) // #nosec G115 -- a status code and a timeout are small
	_ = q.TrimDeliveries(rctx, w.ID)
	return d
}

var verbs = map[string]string{
	"work_item.created": "was created", "work_item.updated": "was updated", "work_item.deleted": "was deleted", "work_item.restored": "was restored", "work_item.moved": "was moved",
	"comment.created": "got a new comment", "comment.updated": "had a comment changed", "comment.deleted": "had a comment removed",
}

// describe says an event in one line a chat reads. Slack mark-up characters are escaped, so a title cannot add links.
func (s *Service) describe(ctx context.Context, workspace uuid.UUID, event string, data json.RawMessage) string {
	q := webhooksdb.New(s.Pool)
	name, _ := q.WorkspaceName(ctx, workspace)
	prefix := ""
	if name != "" {
		prefix = "[" + escape(name) + "] "
	}
	if event == "ping" {
		return prefix + "A test from Alur: this address works."
	}
	var d struct {
		WorkItemID uuid.UUID `json:"work_item_id"`
	}
	_ = json.Unmarshal(data, &d)
	if v, ok := verbs[event]; ok && d.WorkItemID != uuid.Nil {
		if it, err := q.ItemTitle(ctx, webhooksdb.ItemTitleParams{WorkspaceID: workspace, ID: d.WorkItemID}); err == nil {
			return prefix + "*" + escape(it.Key) + "* " + escape(it.Title) + " " + v
		}
	}
	return prefix + escape(event)
}

func escape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// Test sends a ping to a webhook and says how it went.
func (s *Service) Test(ctx context.Context, a tenant.Actor, id uuid.UUID) (Delivery, error) {
	if err := admin(a); err != nil {
		return Delivery{}, err
	}
	w, err := webhooksdb.New(s.Pool).Get(ctx, webhooksdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Delivery{}, httpx.NotFound()
	}
	if err != nil {
		return Delivery{}, err
	}
	return s.send(ctx, w, "ping", uuid.New(), json.RawMessage(`{}`)), nil
}

// Handlers delivers events to the webhooks that asked for them. A failed try is recorded, not retried: a webhook
// that is down must not hold up what else an event does.
func Handlers(pool *pgxpool.Pool, o Options) map[string][]outbox.Handler {
	s := New(pool, o)
	h := func(ctx context.Context, e outbox.Event) error {
		hooks, err := webhooksdb.New(pool).ForEvent(ctx, webhooksdb.ForEventParams{WorkspaceID: e.WorkspaceID, Column2: e.Type})
		if err != nil {
			return err
		}
		for _, w := range hooks {
			s.send(ctx, w, e.Type, e.ID, e.Payload)
		}
		return nil
	}
	m := map[string][]outbox.Handler{}
	for _, t := range EventTypes {
		m[t] = []outbox.Handler{h}
	}
	return m
}

// Merge combines handler sets: for an event type, every set's handlers run.
func Merge(sets ...map[string][]outbox.Handler) map[string][]outbox.Handler {
	m := map[string][]outbox.Handler{}
	for _, set := range sets {
		for k, v := range set {
			m[k] = append(m[k], v...)
		}
	}
	return m
}

// Mount registers the routes.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	uid := func(r *http.Request) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/webhooks", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l, "events": EventTypes})
		return nil
	}))
	r.Post("/webhooks", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Create(r.Context(), actor(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Patch("/webhooks/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r)
		if err != nil {
			return err
		}
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Change(r.Context(), actor(r), i, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/webhooks/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r)
		if err != nil {
			return err
		}
		if err := s.Delete(r.Context(), actor(r), i); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/webhooks/{id}/deliveries", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r)
		if err != nil {
			return err
		}
		l, err := s.Deliveries(r.Context(), actor(r), i)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/webhooks/{id}/test", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r)
		if err != nil {
			return err
		}
		d, err := s.Test(r.Context(), actor(r), i)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, d)
		return nil
	}))
}
