package auth_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/testdb"
)

type capture struct {
	mu    sync.Mutex
	links []string
}

func (c *capture) SendMagicLink(_ context.Context, _, link string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.links = append(c.links, link)
	return nil
}

func (c *capture) token(t *testing.T, i int) string {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if i >= len(c.links) {
		t.Fatalf("only %d links sent", len(c.links))
	}
	return c.links[i][strings.LastIndex(c.links[i], "/")+1:]
}

func newSvc(t *testing.T) (*auth.Service, *capture) {
	pool := testdb.New(t)
	m := &capture{}
	return &auth.Service{Pool: pool, Mailer: m, BaseURL: "https://app.example"}, m
}

func TestMagicLinkSignsInOnce(t *testing.T) {
	s, m := newSvc(t)
	ctx := context.Background()
	if err := s.RequestMagicLink(ctx, "Ada@Example.com"); err != nil {
		t.Fatal(err)
	}
	tok := m.token(t, 0)
	session, err := s.ConsumeMagicLink(ctx, tok, "test")
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.Authenticate(ctx, session)
	if err != nil || u.Email != "ada@example.com" {
		t.Fatalf("u=%+v err=%v", u, err)
	}
	if _, err := s.ConsumeMagicLink(ctx, tok, "test"); err == nil {
		t.Fatal("a link must work only once")
	}
	if err := s.Logout(ctx, session); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, session); err == nil {
		t.Fatal("session must end at logout")
	}
}

func TestExpiredLinkIsRejected(t *testing.T) {
	s, m := newSvc(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	if err := s.RequestMagicLink(context.Background(), "a@example.com"); err != nil {
		t.Fatal(err)
	}
	s.Now = func() time.Time { return now.Add(time.Hour) }
	// expiry is checked by the database clock; move the stored expiry into the past.
	if _, err := s.Pool.Exec(context.Background(), `UPDATE magic_links SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConsumeMagicLink(context.Background(), m.token(t, 0), ""); err == nil {
		t.Fatal("expired link must fail")
	}
}

func TestRequestIsRateLimitedAndHidesAccounts(t *testing.T) {
	s, m := newSvc(t)
	s.LinksPerHour = 2
	for i := 0; i < 4; i++ {
		if err := s.RequestMagicLink(context.Background(), "a@example.com"); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.links) != 2 {
		t.Fatalf("sent %d links, want 2", len(m.links))
	}
	err := s.RequestMagicLink(context.Background(), "not-an-email")
	if e, ok := err.(*httpx.Error); !ok || e.Fields["email"] == "" {
		t.Fatalf("err=%v", err)
	}
}

func TestUnknownSessionIsUnauthorized(t *testing.T) {
	s, _ := newSvc(t)
	if _, err := s.Authenticate(context.Background(), "nope"); err == nil {
		t.Fatal("unknown token must fail")
	}
}
