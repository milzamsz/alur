// Package collab lets several people edit one page at once.
//
// The editing itself happens in a collaboration server (Hocuspocus, a small Node process) that holds no rules: it
// asks this package who may connect and where to load and store a page's live document. Go stays the authority.
//
//   - A browser asks for a token for one page. The token is signed, names the person and the page, and lives for two
//     minutes. It only gets a connection started.
//   - The collaboration server hands the token back to Go, which checks the signature and then checks access again,
//     now, so someone removed a moment ago is refused. Go answers whether the person may edit or only watch.
//   - Go stores the document as Yjs updates and snapshots without reading them, and folds the updates into a
//     snapshot when asked. It also says, now and then, whether a person still has access, so a connection that has
//     lost it can be closed.
package collab

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/collab/collabdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/tenant/tenantdb"
)

const (
	// TokenTTL is how long a token can start a connection.
	TokenTTL = 2 * time.Minute
	// MaxUpdate is the largest single update accepted, and MaxSnapshot the largest snapshot.
	MaxUpdate   = 1 << 20
	MaxSnapshot = 16 << 20
)

// Pages is what this package needs from the pages module.
type Pages interface {
	Authorize(ctx context.Context, a tenant.Actor, id uuid.UUID, act tenant.Action) error
	// ApplyLiveText sets the page's text to what the live document holds.
	ApplyLiveText(ctx context.Context, workspace, page, by uuid.UUID, text string) error
	// ApplyConvertedText is the same for the first text after a page's live document was converted to nodes: the old text is
	// kept in the page's history.
	ApplyConvertedText(ctx context.Context, workspace, page, by uuid.UUID, text string) error
}

// Service holds the collaboration use cases.
type Service struct {
	Pool  *pgxpool.Pool
	Pages Pages
	// TokenSecret signs tokens; InternalSecret is what the collaboration server shows to call the internal API.
	// Collaboration is off when either is empty.
	TokenSecret    []byte
	InternalSecret string
	// ServerURL is where the collaboration server answers (for example http://127.0.0.1:8091). When set, Reset tells it
	// to drop a document it holds in memory; when empty the server only notices at its next load.
	ServerURL string
	Now       func() time.Time
}

// Enabled says whether collaboration is configured.
func (s *Service) Enabled() bool { return len(s.TokenSecret) > 0 && s.InternalSecret != "" }

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

type claims struct {
	User      uuid.UUID `json:"u"`
	Workspace uuid.UUID `json:"w"`
	Slug      string    `json:"s"`
	Page      uuid.UUID `json:"p"`
	Expires   int64     `json:"x"`
}

func (s *Service) sign(payload string) string {
	m := hmac.New(sha256.New, s.TokenSecret)
	m.Write([]byte("alur-collab-v1|" + payload))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// Token is what a browser receives.
type Token struct {
	Token     string    `json:"token"`
	CanEdit   bool      `json:"can_edit"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Issue gives a person a token for a page they may see. Whether they may also edit is told to the browser so it
// can show the right state, but it is decided again, from the data, when the connection is made.
func (s *Service) Issue(ctx context.Context, a tenant.Actor, page uuid.UUID) (Token, error) {
	if !s.Enabled() {
		return Token{}, httpx.NotFound() // collaboration is off: the editor works on its own
	}
	if err := s.Pages.Authorize(ctx, a, page, tenant.View); err != nil {
		return Token{}, err
	}
	exp := s.now().Add(TokenTTL)
	raw, _ := json.Marshal(claims{User: a.UserID, Workspace: a.WorkspaceID, Slug: a.Slug, Page: page, Expires: exp.Unix()})
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return Token{Token: "c1." + payload + "." + s.sign(payload), CanEdit: s.Pages.Authorize(ctx, a, page, tenant.Edit) == nil, ExpiresAt: exp}, nil
}

// ErrToken says a token is not valid: forged, expired, or for something else.
var ErrToken = errors.New("collab: invalid token")

func (s *Service) verify(token string) (claims, error) {
	var c claims
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "c1" || !s.Enabled() {
		return c, ErrToken
	}
	if subtle.ConstantTimeCompare([]byte(parts[2]), []byte(s.sign(parts[1]))) != 1 {
		return c, ErrToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(raw, &c) != nil || s.now().Unix() > c.Expires {
		return c, ErrToken
	}
	return c, nil
}

// Identity is who connected and what they may do.
type Identity struct {
	UserID      uuid.UUID `json:"user_id"`
	Name        string    `json:"name"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	PageID      uuid.UUID `json:"page_id"`
	CanEdit     bool      `json:"can_edit"`
}

// access evaluates, now, what a person may do to a page.
func (s *Service) access(ctx context.Context, user uuid.UUID, slug string, page uuid.UUID) (canView, canEdit bool, a tenant.Actor, err error) {
	a, err = tenant.Load(ctx, tenantdb.New(s.Pool), slug, user)
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Status == 404 {
			return false, false, a, nil // no longer a member
		}
		return false, false, a, err
	}
	if err := s.Pages.Authorize(ctx, a, page, tenant.View); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return false, false, a, nil
		}
		return false, false, a, err
	}
	return true, s.Pages.Authorize(ctx, a, page, tenant.Edit) == nil, a, nil
}

// Authenticate checks a token for a connection to a page, and access again. A person without access, or a token for
// another page, is refused.
func (s *Service) Authenticate(ctx context.Context, token string, page uuid.UUID) (Identity, error) {
	c, err := s.verify(token)
	if err != nil || c.Page != page {
		return Identity{}, ErrToken
	}
	view, edit, _, err := s.access(ctx, c.User, c.Slug, c.Page)
	if err != nil {
		return Identity{}, err
	}
	if !view {
		return Identity{}, ErrToken
	}
	name := ""
	if u, err := collabdb.New(s.Pool).UserName(ctx, c.User); err == nil {
		name = u.Name
		if name == "" {
			name = u.Email
		}
	}
	return Identity{UserID: c.User, Name: name, WorkspaceID: c.Workspace, PageID: c.Page, CanEdit: edit}, nil
}

// Recheck says whether a person still has access to a page, for a connection that has been open a while.
func (s *Service) Recheck(ctx context.Context, user, workspace, page uuid.UUID) (canView, canEdit bool, err error) {
	slug, err := collabdb.New(s.Pool).WorkspaceSlug(ctx, workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	canView, canEdit, _, err = s.access(ctx, user, slug, page)
	return
}

// State is what the collaboration server needs to rebuild a page's document.
type State struct {
	Snapshot []byte
	UptoSeq  int64
	Updates  []Update
	// Seed is the page's text, for a page that has never been edited live: the editor starts from it.
	Seed string
}

// Update is one stored update with its number.
type Update struct {
	Seq  int64
	Data []byte
}

var errNoPage = httpx.NotFound()

// Load returns the stored document of a page.
func (s *Service) Load(ctx context.Context, workspace, page uuid.UUID) (State, error) {
	q := collabdb.New(s.Pool)
	if ok, err := q.PageExists(ctx, collabdb.PageExistsParams{WorkspaceID: workspace, ID: page}); err != nil {
		return State{}, err
	} else if !ok {
		return State{}, errNoPage
	}
	var st State
	snap, err := q.GetSnapshot(ctx, page)
	switch {
	case err == nil:
		st.Snapshot, st.UptoSeq = snap.State, snap.UptoSeq
	case !errors.Is(err, pgx.ErrNoRows):
		return State{}, err
	}
	rows, err := q.UpdatesAfter(ctx, collabdb.UpdatesAfterParams{PageID: page, Seq: st.UptoSeq})
	if err != nil {
		return State{}, err
	}
	for _, r := range rows {
		st.Updates = append(st.Updates, Update{Seq: r.Seq, Data: r.Update})
	}
	if st.Snapshot == nil && len(st.Updates) == 0 {
		if st.Seed, err = q.PageContent(ctx, collabdb.PageContentParams{WorkspaceID: workspace, ID: page}); err != nil {
			return State{}, err
		}
	}
	return st, nil
}

// Append stores one update and says how many are waiting to be folded into a snapshot.
func (s *Service) Append(ctx context.Context, workspace, page uuid.UUID, update []byte) (seq int64, waiting int, err error) {
	if len(update) == 0 || len(update) > MaxUpdate {
		return 0, 0, httpx.Validation("invalid update", map[string]string{"update": "between 1 byte and 1 MiB"})
	}
	q := collabdb.New(s.Pool)
	if ok, err := q.PageExists(ctx, collabdb.PageExistsParams{WorkspaceID: workspace, ID: page}); err != nil {
		return 0, 0, err
	} else if !ok {
		return 0, 0, errNoPage
	}
	if seq, err = q.AppendUpdate(ctx, collabdb.AppendUpdateParams{PageID: page, WorkspaceID: workspace, Update: update}); err != nil {
		return 0, 0, err
	}
	n, err := q.CountUpdates(ctx, page)
	return seq, int(n), err
}

// Compact stores a snapshot that covers every update up to uptoSeq and deletes those updates, in one transaction.
// A snapshot older than the one already stored changes nothing.
func (s *Service) Compact(ctx context.Context, workspace, page uuid.UUID, state []byte, uptoSeq int64) error {
	if len(state) == 0 || len(state) > MaxSnapshot || uptoSeq < 0 {
		return httpx.Validation("invalid snapshot", map[string]string{"state": "between 1 byte and 16 MiB"})
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := collabdb.New(tx)
		if ok, err := q.PageExists(ctx, collabdb.PageExistsParams{WorkspaceID: workspace, ID: page}); err != nil {
			return err
		} else if !ok {
			return errNoPage
		}
		if cur, err := q.GetSnapshot(ctx, page); err == nil && cur.UptoSeq > uptoSeq {
			return nil
		}
		if err := q.UpsertSnapshot(ctx, collabdb.UpsertSnapshotParams{PageID: page, WorkspaceID: workspace, State: state, UptoSeq: uptoSeq}); err != nil {
			return err
		}
		return q.DeleteUpdatesUpTo(ctx, collabdb.DeleteUpdatesUpToParams{PageID: page, Seq: uptoSeq})
	})
}

// SetText records the page's text as the live document has it, on behalf of the person who last changed it.
func (s *Service) SetText(ctx context.Context, workspace, page, by uuid.UUID, text string, converted bool) error {
	if _, err := collabdb.New(s.Pool).UserName(ctx, by); errors.Is(err, pgx.ErrNoRows) {
		return httpx.Validation("invalid text", map[string]string{"user_id": "not a person"})
	} else if err != nil {
		return err
	}
	if converted {
		return s.Pages.ApplyConvertedText(ctx, workspace, page, by, text)
	}
	return s.Pages.ApplyLiveText(ctx, workspace, page, by, text)
}

// Reset forgets a page's live document, so the editor starts again from the page's text. A change made through the
// API or by an agent calls it: the text is then the truth and the old document would disagree with it. The collaboration
// server is told to drop what it holds and to send its editors away to reconnect; that part is best effort, because the
// stored document is already gone and a server that missed the call starts from the text the next time it loads.
func (s *Service) Reset(ctx context.Context, workspace, page uuid.UUID) error {
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := collabdb.New(tx)
		if err := q.ClearPage(ctx, page); err != nil {
			return err
		}
		return q.ClearSnapshot(ctx, page)
	})
	if err != nil || s.ServerURL == "" || !s.Enabled() {
		return err
	}
	body, _ := json.Marshal(map[string]string{"document": "page:" + page.String()})
	req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.ServerURL, "/")+"/internal/reset", bytes.NewReader(body))
	if rerr != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+s.InternalSecret)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 3 * time.Second}
	res, cerr := client.Do(req) // #nosec G704 -- the address is operator configuration, never user input
	if cerr != nil {
		slog.Warn("collaboration server could not be told to drop a document", "page", page, "error", cerr)
		return nil
	}
	_ = res.Body.Close()
	return nil
}
