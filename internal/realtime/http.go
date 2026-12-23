package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/tenant/tenantdb"
)

// Streams serves the event stream of a workspace.
type Streams struct {
	Hub  *Hub
	Pool *pgxpool.Pool
	// Heartbeat keeps proxies from closing an idle stream; 20 s when zero.
	Heartbeat time.Duration
	// Recheck is how often a stream confirms its person still belongs to the workspace; 30 s when zero.
	Recheck time.Duration
	// MaxAge ends a stream so the browser reconnects and signs in again, which bounds how long a revoked
	// session or token can keep listening; 10 minutes when zero.
	MaxAge time.Duration
	// MaxReplay is how many missed events are replayed before a browser is told to fetch everything again.
	MaxReplay int
}

func (s *Streams) defaults() (hb, recheck, maxAge time.Duration, replay int) {
	hb, recheck, maxAge, replay = s.Heartbeat, s.Recheck, s.MaxAge, s.MaxReplay
	if hb == 0 {
		hb = 20 * time.Second
	}
	if recheck == 0 {
		recheck = 30 * time.Second
	}
	if maxAge == 0 {
		maxAge = 10 * time.Minute
	}
	if replay == 0 {
		replay = 1000
	}
	return
}

// Mount registers GET /events behind tenant.ActorMiddleware.
func (s *Streams) Mount(r chi.Router) { r.Get("/events", s.serve) }

// visible decides, per stream, whether an event may be told to its person. Answers about a project are kept for
// a few seconds so that a burst of events costs one query, not one each.
type visible struct {
	pool  *pgxpool.Pool
	actor tenant.Actor
	mu    sync.Mutex
	known map[uuid.UUID]struct {
		ok bool
		at time.Time
	}
}

const accessTTL = 10 * time.Second

func (v *visible) project(ctx context.Context, project uuid.UUID) (bool, error) {
	v.mu.Lock()
	c, hit := v.known[project]
	v.mu.Unlock()
	if hit && time.Since(c.at) < accessTTL {
		return c.ok, nil
	}
	var visibility, role string
	err := v.pool.QueryRow(ctx, `SELECT p.visibility, COALESCE(pm.role, '') FROM projects p
		LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = $3
		WHERE p.workspace_id = $1 AND p.id = $2`, v.actor.WorkspaceID, project, v.actor.UserID).Scan(&visibility, &role)
	ok := false
	switch {
	case err == nil:
		ok = v.actor.Can(tenant.View, tenant.ProjectAccess{Visibility: visibility, ProjectRole: role})
	case errors.Is(err, pgx.ErrNoRows):
	default:
		return false, err
	}
	v.mu.Lock()
	if v.known == nil {
		v.known = map[uuid.UUID]struct {
			ok bool
			at time.Time
		}{}
	}
	v.known[project] = struct {
		ok bool
		at time.Time
	}{ok, time.Now()}
	v.mu.Unlock()
	return ok, nil
}

func (v *visible) reset() {
	v.mu.Lock()
	v.known = nil
	v.mu.Unlock()
}

// entityTables maps an id in a payload to the table that says which project it belongs to.
var entityTables = []struct{ key, query string }{
	{"work_item_id", `SELECT project_id FROM work_items WHERE workspace_id = $1 AND id = $2`},
	{"page_id", `SELECT project_id FROM pages WHERE workspace_id = $1 AND id = $2`},
	{"cycle_id", `SELECT project_id FROM cycles WHERE workspace_id = $1 AND id = $2`},
	{"module_id", `SELECT project_id FROM modules WHERE workspace_id = $1 AND id = $2`},
}

func uuidOf(m map[string]any, key string) (uuid.UUID, bool) {
	s, _ := m[key].(string)
	id, err := uuid.Parse(s)
	return id, err == nil
}

// allowed says whether the event may be told to this person. An event addressed to a person (an inbox signal)
// goes to that person only. An event about a project goes to whoever may see the project. An event whose
// project cannot be found goes to owners and admins only: when in doubt, tell fewer people.
func (v *visible) allowed(ctx context.Context, e Event) (bool, error) {
	if to, ok := uuidOf(e.Payload, "user_id"); ok {
		return to == v.actor.UserID, nil
	}
	if p, ok := uuidOf(e.Payload, "project_id"); ok {
		return v.project(ctx, p)
	}
	for _, t := range entityTables {
		id, ok := uuidOf(e.Payload, t.key)
		if !ok {
			continue
		}
		var p uuid.UUID
		err := v.pool.QueryRow(ctx, t.query, v.actor.WorkspaceID, id).Scan(&p)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err != nil {
			return false, err
		}
		return v.project(ctx, p)
	}
	return v.actor.Staff(), nil
}

func (s *Streams) serve(w http.ResponseWriter, r *http.Request) {
	actor := tenant.ActorFrom(r.Context())
	hb, recheck, maxAge, maxReplay := s.defaults()
	rc := http.NewResponseController(w)
	if _, ok := w.(http.Flusher); !ok {
		if err := rc.Flush(); err != nil {
			httpx.WriteError(w, &httpx.Error{Status: http.StatusNotImplemented, Code: "streaming_unavailable", Message: "this connection cannot stream"})
			return
		}
	}
	sub, start, err := s.Hub.Subscribe(r.Context(), actor.WorkspaceID, actor.UserID)
	if errors.Is(err, ErrTooMany) {
		w.Header().Set("Retry-After", "5")
		httpx.WriteError(w, &httpx.Error{Status: http.StatusTooManyRequests, Code: "too_many_streams", Message: "too many open event streams"})
		return
	}
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	defer s.Hub.Unsubscribe(sub)

	// Replay what the browser missed, before anything live. Live events are all after `start`, replayed ones
	// are all up to it, so nothing is missed and nothing is told twice.
	var replay []Event
	resync := false
	if last := r.Header.Get("Last-Event-ID"); last != "" {
		c, ok := ParseCursor(last)
		switch {
		case !ok || start.Less(c):
			resync = true // not a position this server gave out, or from before a restore
		case c != start:
			evs, ok, err := s.Hub.Replay(r.Context(), actor.WorkspaceID, c, start, maxReplay)
			if err != nil {
				httpx.WriteError(w, err)
				return
			}
			replay, resync = evs, !ok
		}
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no") // a proxy must not hold the events back
	w.WriteHeader(http.StatusOK)
	send := func(id, event string, data any) bool {
		raw, _ := json.Marshal(data)
		_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
		var err error
		if id != "" {
			_, err = fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", id, event, raw)
		} else {
			_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		}
		return err == nil && rc.Flush() == nil
	}
	if _, err := fmt.Fprint(w, "retry: 3000\n\n"); err != nil {
		return
	}
	if !send(start.String(), "hello", map[string]any{"cursor": start.String(), "resync": resync}) {
		return
	}
	if resync {
		send(start.String(), "resync", map[string]any{})
	}

	vis := &visible{pool: s.Pool, actor: actor}
	deliver := func(e Event) (alive bool) {
		ok, err := vis.allowed(r.Context(), e)
		if err != nil {
			return false
		}
		if !ok {
			return true
		}
		return send(e.Cursor.String(), e.Type, e.Public())
	}
	for _, e := range replay {
		if !deliver(e) {
			return
		}
	}

	beat, check, age := time.NewTicker(hb), time.NewTicker(recheck), time.NewTimer(maxAge)
	defer beat.Stop()
	defer check.Stop()
	defer age.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-age.C:
			send("", "reconnect", map[string]any{}) // the browser reconnects and signs in again
			return
		case <-beat.C:
			_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		case <-check.C:
			cur, err := tenant.Load(r.Context(), tenantdb.New(s.Pool), actor.Slug, actor.UserID)
			if err != nil {
				if r.Context().Err() == nil {
					send("", "revoked", map[string]any{})
				}
				return
			}
			if cur.Role != vis.actor.Role {
				vis.actor = cur // a changed role changes what may be told
				vis.reset()
			}
		case e, open := <-sub.C:
			if !open {
				if sub.Dropped() {
					send("", "resync", map[string]any{}) // too slow to keep up: fetch everything again
				}
				return
			}
			if !deliver(e) {
				return
			}
		}
	}
}
