package server_test

import (
	"bufio"
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"alur.work/v2/internal/realtime"
)

// sseEvent is one event of a stream as a browser's EventSource would see it.
type sseEvent struct {
	id, name, data string
	comment        bool
}

type stream struct {
	t      *testing.T
	status int
	header http.Header
	events chan sseEvent
	cancel context.CancelFunc
	done   chan struct{}
}

// openStream connects like EventSource: a GET that accepts event-stream, with the cookie session of the person.
func (p *person) openStream(path, lastID string) *stream {
	p.e.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "GET", p.e.srv.URL+path, nil)
	req.Header.Set("Accept", "text/event-stream")
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	}
	res, err := p.client.Do(req)
	if err != nil {
		cancel()
		p.e.t.Fatal(err)
	}
	s := &stream{t: p.e.t, status: res.StatusCode, header: res.Header, events: make(chan sseEvent, 256), cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(s.done)
		defer close(s.events)
		defer res.Body.Close()
		sc := bufio.NewScanner(res.Body)
		var cur sseEvent
		has := false
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				if has {
					s.events <- cur
				}
				cur, has = sseEvent{}, false
			case strings.HasPrefix(line, ":"):
				s.events <- sseEvent{comment: true, data: strings.TrimSpace(line[1:])}
			case strings.HasPrefix(line, "id: "):
				cur.id, has = line[4:], true
			case strings.HasPrefix(line, "event: "):
				cur.name, has = line[7:], true
			case strings.HasPrefix(line, "data: "):
				cur.data, has = line[6:], true
			}
		}
	}()
	p.e.t.Cleanup(s.close)
	return s
}

func (s *stream) close() { s.cancel(); <-s.done }

// next waits for an event that is not a heartbeat.
func (s *stream) next(within time.Duration) (sseEvent, bool) {
	s.t.Helper()
	deadline := time.After(within)
	for {
		select {
		case e, ok := <-s.events:
			if !ok {
				return sseEvent{}, false
			}
			if !e.comment {
				return e, true
			}
		case <-deadline:
			return sseEvent{}, false
		}
	}
}

// want reads events until one with the name arrives, failing if none does in time.
func (s *stream) want(name string, within time.Duration) sseEvent {
	s.t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		e, ok := s.next(time.Until(deadline))
		if !ok {
			break
		}
		if e.name == name {
			return e
		}
	}
	s.t.Fatalf("no %q event within %s", name, within)
	return sseEvent{}
}

// quiet reports whether no event arrives for a while.
func (s *stream) quiet(d time.Duration) (sseEvent, bool) {
	e, ok := s.next(d)
	return e, !ok
}

func fastStreams(t *testing.T, tune func(*realtime.Hub, *realtime.Streams)) {
	streamTuning = func(h *realtime.Hub, s *realtime.Streams) {
		h.Poll = 50 * time.Millisecond
		if tune != nil {
			tune(h, s)
		}
	}
	t.Cleanup(func() { streamTuning = nil })
}

func TestTheStreamTellsAboutChangesWithoutContent(t *testing.T) {
	fastStreams(t, nil)
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "APP", "name": "App"}, nil)

	time.Sleep(300 * time.Millisecond) // the hub catches up with what was written before the stream opens
	s := ada.openStream("/api/v2/workspaces/acme/events", "")
	if s.status != 200 || !strings.HasPrefix(s.header.Get("Content-Type"), "text/event-stream") || s.header.Get("Cache-Control") != "no-store" || s.header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("stream: %d %v", s.status, s.header)
	}
	hello := s.want("hello", 5*time.Second)
	if hello.id == "" || !strings.Contains(hello.data, `"resync":false`) {
		t.Fatalf("hello: %+v", hello)
	}
	// nothing that happened before the stream opened is told
	if e, quiet := s.quiet(300 * time.Millisecond); !quiet {
		t.Fatalf("an event from before the stream opened: %+v", e)
	}

	ada.do("POST", "/api/v2/workspaces/acme/projects/APP/work-items", map[string]any{"title": "A secret title", "description": "and a secret description"}, nil)
	e := s.want("work_item.created", 5*time.Second)
	if e.id == "" || !strings.Contains(e.data, `"work_item_id"`) {
		t.Fatalf("event: %+v", e)
	}
	// identifiers only: no title, no description, no key
	for _, leak := range []string{"secret", "title", "APP-1", "identifier", "description"} {
		if strings.Contains(e.data, leak) {
			t.Fatalf("the event carries %q: %s", leak, e.data)
		}
	}
	ada.do("PATCH", "/api/v2/workspaces/acme/projects/APP/work-items/1", map[string]any{"title": "renamed"}, nil)
	if e := s.want("work_item.updated", 5*time.Second); strings.Contains(e.data, "renamed") {
		t.Fatalf("the event carries the new title: %s", e.data)
	}
}

func TestAStreamHearsOnlyWhatItsPersonMaySee(t *testing.T) {
	fastStreams(t, nil)
	e, login, sql := setup(t)
	ada, bob, gus, eve := login("ada@example.com"), login("bob@example.com"), login("gus@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "PUB", "name": "Public"}, nil)
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	ada.do("POST", ws+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)
	ada.do("POST", ws+"/invitations", map[string]any{"email": "gus@example.com", "role": "guest", "projects": []map[string]string{{"project": "SEC", "role": "viewer"}}}, nil)
	gus.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "gus@example.com")}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "other", "name": "Other"}, nil)

	sa, sb, sg := ada.openStream(ws+"/events", ""), bob.openStream(ws+"/events", ""), gus.openStream(ws+"/events", "")
	for _, s := range []*stream{sa, sb, sg} {
		s.want("hello", 5*time.Second)
	}
	if s := eve.openStream(ws+"/events", ""); s.status != 404 {
		t.Fatalf("a stranger opening the stream: %d", s.status)
	}
	if s := (&person{e: e, client: http.DefaultClient}).openStream(ws+"/events", ""); s.status != 401 {
		t.Fatalf("an anonymous stream: %d", s.status)
	}
	// someone else's workspace is invisible to the stream of this one
	ada.do("POST", "/api/v2/workspaces/other/projects", map[string]any{"identifier": "OTH", "name": "Other"}, nil)

	// a change in the private project, then one in the public project
	ada.do("POST", ws+"/projects/SEC/work-items", map[string]any{"title": "private one"}, nil)
	ada.do("POST", ws+"/projects/PUB/work-items", map[string]any{"title": "public one"}, nil)

	// the owner hears both (and the project changes that came first are not her concern here)
	seen := map[string]int{}
	for i := 0; i < 2; i++ {
		ev := sa.want("work_item.created", 5*time.Second)
		seen[ev.id]++
	}
	if len(seen) != 2 {
		t.Fatalf("the owner must hear both items, heard %v", seen)
	}
	// a member outside the private project hears the public one only
	evB := sb.want("work_item.created", 5*time.Second)
	if ev, quiet := sb.quiet(400 * time.Millisecond); !quiet && ev.name == "work_item.created" {
		t.Fatalf("a member heard a private project's change: %+v", ev)
	}
	// the guest invited to the private project hears that one only
	evG := sg.want("work_item.created", 5*time.Second)
	if ev, quiet := sg.quiet(400 * time.Millisecond); !quiet && ev.name == "work_item.created" {
		t.Fatalf("a guest heard a project that is not shared with them: %+v", ev)
	}
	// an event whose project cannot be found is told to owners and admins only: when in doubt, tell fewer people
	sql(`INSERT INTO outbox_events (id, workspace_id, event_type, payload) SELECT gen_random_uuid(), id, 'mystery.happened', '{}' FROM workspaces WHERE slug = 'acme'`)
	sa.want("mystery.happened", 5*time.Second)
	for _, other := range []*stream{sb, sg} {
		for {
			ev, ok := other.next(400 * time.Millisecond)
			if !ok {
				break
			}
			if ev.name == "mystery.happened" {
				t.Fatalf("an event about nothing that could be found reached someone who is not an owner or admin: %+v", ev)
			}
		}
	}
	// and the two of them did not hear the same one: that is what keeps the private one private
	if evB.id == evG.id || evB.data == evG.data {
		t.Fatalf("the member and the guest heard the same item: %s / %s", evB.data, evG.data)
	}
}

func TestAnInboxSignalGoesToItsPersonOnly(t *testing.T) {
	withDelivery(t)
	fastStreams(t, nil)
	e, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "APP", "name": "App"}, nil)
	ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "for bob"}, nil)

	sa, sb := ada.openStream(ws+"/events", ""), bob.openStream(ws+"/events", "")
	sa.want("hello", 5*time.Second)
	sb.want("hello", 5*time.Second)
	ada.do("PATCH", ws+"/projects/APP/work-items/1", map[string]any{"assignees": []string{bob.id()}}, nil)

	got := sb.want("notification.created", 10*time.Second)
	if strings.Contains(got.data, "for bob") || strings.Contains(got.data, "assigned") {
		t.Fatalf("the inbox signal carries content: %s", got.data)
	}
	for {
		ev, ok := sa.next(500 * time.Millisecond)
		if !ok {
			break
		}
		if ev.name == "notification.created" {
			t.Fatalf("someone else's inbox signal reached the owner: %+v", ev)
		}
	}
}

func TestAStreamResumesWhereItStoppedAndResyncsWhenItCannot(t *testing.T) {
	fastStreams(t, func(h *realtime.Hub, s *realtime.Streams) { s.MaxReplay = 3 })
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "APP", "name": "App"}, nil)

	s := ada.openStream(ws+"/events", "")
	cursor := s.want("hello", 5*time.Second).id
	ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "one"}, nil)
	first := s.want("work_item.created", 5*time.Second)
	s.close()

	// two changes happen while the browser is away
	ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "two"}, nil)
	ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "three"}, nil)
	time.Sleep(300 * time.Millisecond) // the hub reads them

	r := ada.openStream(ws+"/events", first.id)
	if h := r.want("hello", 5*time.Second); !strings.Contains(h.data, `"resync":false`) {
		t.Fatalf("a short gap must not force a resync: %+v", h)
	}
	a, b := r.want("work_item.created", 5*time.Second), r.want("work_item.created", 5*time.Second)
	if a.id == first.id || b.id == first.id || a.id == b.id {
		t.Fatalf("missed events are told once each: %q %q after %q", a.id, b.id, first.id)
	}
	// live events continue after the replay, with no repeat
	ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "four"}, nil)
	c := r.want("work_item.created", 5*time.Second)
	if c.id == a.id || c.id == b.id {
		t.Fatalf("a replayed event was told again: %q", c.id)
	}
	r.close()

	// too far behind: told to fetch everything again instead of being replayed an unbounded history
	for i := 0; i < 5; i++ {
		ada.do("POST", ws+"/projects/APP/work-items", map[string]any{"title": "more"}, nil)
	}
	time.Sleep(300 * time.Millisecond)
	far := ada.openStream(ws+"/events", cursor)
	if h := far.want("hello", 5*time.Second); !strings.Contains(h.data, `"resync":true`) {
		t.Fatalf("a long gap must say resync: %+v", h)
	}
	far.want("resync", 5*time.Second)
	if ev, quiet := far.quiet(300 * time.Millisecond); !quiet {
		t.Fatalf("a resync is not followed by a replay: %+v", ev)
	}
	far.close()

	// a position this server never gave out, and one from the future
	for _, bad := range []string{"garbage", "1.2.3", "-1.5", "999999999999999999.1", ""} {
		if bad == "" {
			continue
		}
		x := ada.openStream(ws+"/events", bad)
		if h := x.want("hello", 5*time.Second); !strings.Contains(h.data, `"resync":true`) {
			t.Errorf("Last-Event-ID %q: %+v", bad, h)
		}
		x.close()
	}
}

func TestStreamsAreLimitedAndLetGoOfTheirSlot(t *testing.T) {
	fastStreams(t, func(h *realtime.Hub, s *realtime.Streams) { h.MaxPerUser = 2 })
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	path := "/api/v2/workspaces/acme/events"
	a, b := ada.openStream(path, ""), ada.openStream(path, "")
	a.want("hello", 5*time.Second)
	b.want("hello", 5*time.Second)
	c := ada.openStream(path, "")
	if c.status != 429 || c.header.Get("Retry-After") == "" {
		t.Fatalf("a third stream: %d %v", c.status, c.header)
	}
	a.close()
	eventually(t, "the slot of a closed stream to be free", func() bool {
		d := ada.openStream(path, "")
		defer d.close()
		return d.status == 200
	})
}

func TestAStreamEndsWhenItsPersonLeavesAndAfterItsMaxAge(t *testing.T) {
	fastStreams(t, func(h *realtime.Hub, s *realtime.Streams) {
		s.Recheck, s.MaxAge, s.Heartbeat = 100*time.Millisecond, 3*time.Second, 80*time.Millisecond
	})
	e, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)

	sb := bob.openStream(ws+"/events", "")
	sb.want("hello", 5*time.Second)
	// the heartbeat keeps an idle stream from looking dead to a proxy
	beat := false
	for i := 0; i < 20 && !beat; i++ {
		select {
		case ev := <-sb.events:
			beat = ev.comment
		case <-time.After(300 * time.Millisecond):
		}
	}
	if !beat {
		t.Fatal("no heartbeat on an idle stream")
	}
	sql(`DELETE FROM workspace_members WHERE user_id = $1`, bob.id())
	sb.want("revoked", 5*time.Second)
	// it must end at once, not whenever its maximum age happens to come (three seconds here)
	closed := time.After(1500 * time.Millisecond)
	for open := true; open; {
		select {
		case ev, ok := <-sb.events:
			open = ok
			if ok && ev.name != "" && ev.name != "revoked" {
				t.Fatalf("an event after the person was removed: %+v", ev)
			}
		case <-closed:
			t.Fatal("the stream stayed open after its person was removed")
		}
	}

	sa := ada.openStream(ws+"/events", "")
	sa.want("hello", 5*time.Second)
	sa.want("reconnect", 8*time.Second) // the server ends it so that the browser signs in again
}
