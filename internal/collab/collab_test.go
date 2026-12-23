package collab

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"alur.work/v2/internal/tenant"
)

type allow struct{ view, edit bool }

func (a allow) Authorize(_ context.Context, _ tenant.Actor, _ uuid.UUID, act tenant.Action) error {
	if act == tenant.View && a.view || act != tenant.View && a.edit {
		return nil
	}
	return errDenied
}

func (allow) ApplyLiveText(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string) error {
	return nil
}

func (allow) ApplyConvertedText(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, string) error {
	return nil
}

var errDenied = context.DeadlineExceeded // any error: the caller only cares that it is one

func service(now *time.Time, a allow) *Service {
	return &Service{Pages: a, TokenSecret: []byte(strings.Repeat("a", 32)), InternalSecret: strings.Repeat("b", 32), Now: func() time.Time { return *now }}
}

func TestATokenLivesTwoMinutesAndCannotBeForgedOrMoved(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s := service(&now, allow{view: true, edit: true})
	user, ws, page := uuid.New(), uuid.New(), uuid.New()
	tk, err := s.Issue(context.Background(), tenant.Actor{UserID: user, WorkspaceID: ws, Slug: "acme"}, page)
	if err != nil || !tk.CanEdit || !tk.ExpiresAt.Equal(now.Add(TokenTTL)) {
		t.Fatalf("issue: %v %+v", err, tk)
	}
	c, err := s.verify(tk.Token)
	if err != nil || c.User != user || c.Workspace != ws || c.Page != page || c.Slug != "acme" {
		t.Fatalf("verify: %v %+v", err, c)
	}

	now = now.Add(TokenTTL) // the last second still counts
	if _, err := s.verify(tk.Token); err != nil {
		t.Fatalf("at the very end: %v", err)
	}
	now = now.Add(time.Second)
	if _, err := s.verify(tk.Token); err == nil {
		t.Fatal("an expired token verified")
	}
	now = now.Add(-TokenTTL - time.Second)

	// another server's secret, a changed payload, a changed signature, and the wrong shape
	other := service(&now, allow{view: true})
	other.TokenSecret = []byte(strings.Repeat("z", 32))
	if _, err := other.verify(tk.Token); err == nil {
		t.Fatal("a token signed with another secret verified")
	}
	parts := strings.Split(tk.Token, ".")
	other2 := service(&now, allow{view: true})
	forged, _ := other2.Issue(context.Background(), tenant.Actor{UserID: uuid.New(), WorkspaceID: ws, Slug: "acme"}, page)
	fp := strings.Split(forged.Token, ".")
	for name, bad := range map[string]string{
		"payload of another token, signature of this": "c1." + fp[1] + "." + parts[2],
		"no signature":    "c1." + parts[1] + ".",
		"extra part":      tk.Token + ".x",
		"missing part":    "c1." + parts[1],
		"another version": "c2." + parts[1] + "." + parts[2],
		"empty":           "",
		"not base64":      "c1.!!!." + parts[2],
	} {
		if _, err := s.verify(bad); err == nil {
			t.Errorf("%s verified", name)
		}
	}
	// collaboration off: nothing verifies and nothing is issued
	off := &Service{Pages: allow{view: true}, Now: func() time.Time { return now }}
	if _, err := off.verify(tk.Token); err == nil {
		t.Fatal("a token verified while collaboration was off")
	}
	if _, err := off.Issue(context.Background(), tenant.Actor{}, page); err == nil {
		t.Fatal("a token was issued while collaboration was off")
	}
}

func TestWhoMayEditIsToldFromWhatIsAllowed(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		a    allow
		edit bool
		err  bool
	}{{allow{true, true}, true, false}, {allow{true, false}, false, false}, {allow{false, false}, false, true}} {
		tk, err := service(&now, c.a).Issue(context.Background(), tenant.Actor{UserID: uuid.New(), WorkspaceID: uuid.New(), Slug: "x"}, uuid.New())
		if (err != nil) != c.err || err == nil && tk.CanEdit != c.edit {
			t.Errorf("%+v: edit=%v err=%v", c.a, tk.CanEdit, err)
		}
	}
}
