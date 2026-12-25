// Package auth handles sign-in without passwords: magic links now, Google and
// GitHub next. A session is an opaque random token whose hash is stored.
package auth

import (
	"sync"

	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"github.com/coreos/go-oidc/v3/oidc"
	"log/slog"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/auth/authdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
)

// Mailer sends the sign-in link. Production uses a real sender; dev logs it.
type Mailer interface {
	SendMagicLink(ctx context.Context, email, link string) error
}

// LogMailer writes the link to the log. Only for dev.
type LogMailer struct{ Log *slog.Logger }

func (m LogMailer) SendMagicLink(_ context.Context, email, link string) error {
	m.Log.Info("magic link (dev)", "email", email, "link", link)
	return nil
}

// SendInvitation writes the invitation link to the log. Only for dev.
func (m LogMailer) SendInvitation(_ context.Context, email, workspace, inviter, link string) error {
	m.Log.Info("invitation (dev)", "email", email, "workspace", workspace, "inviter", inviter, "link", link)
	return nil
}

// User is the signed-in person.
type User struct {
	ID    uuid.UUID
	Email string
	Name  string
	// MFA is true when the session began with more than one factor, as the identity provider said.
	MFA bool
}

// Service owns magic links and sessions.
type Service struct {
	Pool         *pgxpool.Pool
	Mailer       Mailer
	BaseURL      string
	LinkTTL      time.Duration
	SessionTTL   time.Duration
	LinksPerHour int
	Now          func() time.Time
	// Providers lists the configured OAuth providers by name. A provider with an
	// empty client id is treated as not configured.
	Providers map[string]Provider
	HTTP      *http.Client
	// InviteOnly refuses to create an account, however the person signs in, unless their address has a live workspace
	// invitation or is one of OperatorEmails.
	InviteOnly     bool
	OperatorEmails []string

	oidcMu        sync.Mutex
	oidcProviders map[string]*oidc.Provider // discovered once per provider name
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// mayEnter reports whether an address may sign in: it has an account already, or may get one.
func (s *Service) mayEnter(ctx context.Context, q *authdb.Queries, email string) (bool, error) {
	if !s.InviteOnly || slices.ContainsFunc(s.OperatorEmails, func(e string) bool { return strings.EqualFold(e, email) }) {
		return true, nil
	}
	return q.HasAccountOrInvitation(ctx, email)
}

func hash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// NormalizeEmail lower-cases and validates an address.
func NormalizeEmail(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	a, err := mail.ParseAddress(raw)
	if err != nil || a.Address != raw || len(raw) > 254 {
		return "", httpx.Validation("invalid email", map[string]string{"email": "invalid"})
	}
	return strings.ToLower(raw), nil
}

// RequestMagicLink emails a one-time sign-in link. It answers the same way
// whether or not the address has an account, and quietly stops sending after
// LinksPerHour requests so the endpoint cannot be used to flood a mailbox.
func (s *Service) RequestMagicLink(ctx context.Context, rawEmail string) error {
	email, err := NormalizeEmail(rawEmail)
	if err != nil {
		return err
	}
	q := authdb.New(s.Pool)
	limit := s.LinksPerHour
	if limit == 0 {
		limit = 5
	}
	n, err := q.CountRecentMagicLinks(ctx, authdb.CountRecentMagicLinksParams{Email: email, CreatedAt: s.now().Add(-time.Hour)})
	if err != nil {
		return err
	}
	if int(n) >= limit {
		return nil
	}
	token, err := newToken()
	if err != nil {
		return err
	}
	ttl := s.LinkTTL
	if ttl == 0 {
		ttl = 15 * time.Minute
	}
	if err := q.InsertMagicLink(ctx, authdb.InsertMagicLinkParams{
		ID: uuid.New(), Email: email, TokenHash: hash(token), ExpiresAt: s.now().Add(ttl),
	}); err != nil {
		return err
	}
	link := s.BaseURL + "/auth/magic-link/" + token
	if !s.InviteOnly {
		return s.Mailer.SendMagicLink(ctx, email, link)
	}
	// Up to here everyone is treated alike. The mail goes out in the background, so that neither the time the answer takes
	// nor a failing mail server tells which addresses may enter.
	ok, err := s.mayEnter(ctx, q, email)
	if err != nil || !ok {
		return err
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if err := s.Mailer.SendMagicLink(ctx, email, link); err != nil {
			slog.Error("sign-in link not sent", "error", err)
		}
	}()
	return nil
}

// ErrInvalidLink is returned for an unknown, used or expired link.
var ErrInvalidLink = httpx.Validation("this link is invalid or has expired", map[string]string{"token": "invalid"})

// ConsumeMagicLink exchanges a link token for a session token. A link works once.
func (s *Service) ConsumeMagicLink(ctx context.Context, token, userAgent string) (string, error) {
	if token == "" {
		return "", ErrInvalidLink
	}
	session, err := newToken()
	if err != nil {
		return "", err
	}
	ttl := s.SessionTTL
	if ttl == 0 {
		ttl = 30 * 24 * time.Hour
	}
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := authdb.New(tx)
		email, err := q.ConsumeMagicLink(ctx, hash(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidLink
		}
		if err != nil {
			return err
		}
		if ok, err := s.mayEnter(ctx, q, email); err != nil {
			return err
		} else if !ok { // the invitation ended after the link was sent
			return ErrInvalidLink
		}
		u, err := q.UpsertUserByEmail(ctx, authdb.UpsertUserByEmailParams{ID: uuid.New(), Email: email})
		if err != nil {
			return err
		}
		if u.DisabledAt.Valid {
			return httpx.Forbidden("this account is disabled")
		}
		if len(userAgent) > 255 {
			userAgent = userAgent[:255]
		}
		return q.InsertSession(ctx, authdb.InsertSessionParams{
			ID: uuid.New(), UserID: u.ID, TokenHash: hash(session), ExpiresAt: s.now().Add(ttl), UserAgent: userAgent, Mfa: false,
		})
	})
	if err != nil {
		return "", err
	}
	return session, nil
}

// Authenticate returns the user of a session token, or httpx.Unauthorized.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, httpx.Unauthorized()
	}
	row, err := authdb.New(s.Pool).GetSessionUser(ctx, hash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, httpx.Unauthorized()
	}
	if err != nil {
		return User{}, err
	}
	if row.DisabledAt.Valid {
		return User{}, httpx.Unauthorized()
	}
	return User{ID: row.ID, Email: row.Email, Name: row.Name, MFA: row.Mfa}, nil
}

// Logout deletes the session.
func (s *Service) Logout(ctx context.Context, token string) error {
	return authdb.New(s.Pool).DeleteSession(ctx, hash(token))
}

// UserByID loads a user. A disabled account looks like it does not exist.
func (s *Service) UserByID(ctx context.Context, id uuid.UUID) (User, error) {
	u, err := authdb.New(s.Pool).GetUser(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && u.DisabledAt.Valid) {
		return User{}, httpx.NotFound()
	}
	if err != nil {
		return User{}, err
	}
	return User{ID: u.ID, Email: u.Email, Name: u.Name}, nil
}
