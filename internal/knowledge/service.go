// Package knowledge owns pages: the workspace wiki and the pages of a project.
package knowledge

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/knowledge/knowledgedb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
}

// EventSink records a domain event in the caller's transaction.
type EventSink interface {
	Emit(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, eventType string, payload any) error
}

// Service holds the page use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
	Events   EventSink
	// Store holds the files of pages. Without it files answer 503.
	Store storage.Store
	// OnContentChanged, when set, is told after a page's text was changed by some route other than live editing (the API,
	// an agent, a restore), so the live document can be thrown away: the text is the truth and the live document is only
	// the working copy of it.
	OnContentChanged func(ctx context.Context, workspace, page uuid.UUID)
}

func (s *Service) emit(ctx context.Context, tx pgx.Tx, ws uuid.UUID, typ string, payload any) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.Emit(ctx, tx, ws, typ, payload)
}

// Page is the API shape of a page.
type Page struct {
	ID        uuid.UUID  `json:"id"`
	ProjectID *uuid.UUID `json:"project_id"`
	ParentID  *uuid.UUID `json:"parent_id"`
	Title     string     `json:"title"`
	Content   string     `json:"content"`
	Version   int32      `json:"version"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// Summary is one row of a page list, without the text.
type Summary struct {
	ID        uuid.UUID  `json:"id"`
	ParentID  *uuid.UUID `json:"parent_id"`
	Title     string     `json:"title"`
	Version   int32      `json:"version"`
	Labels    []string   `json:"labels"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func nullable(u uuid.NullUUID) *uuid.UUID {
	if !u.Valid {
		return nil
	}
	v := uuid.UUID(u.UUID)
	return &v
}

func toPage(p knowledgedb.Page) Page {
	return Page{ID: p.ID, ProjectID: nullable(p.ProjectID), ParentID: nullable(p.ParentID), Title: p.Title, Content: p.Content, Version: p.Version, UpdatedAt: p.UpdatedAt}
}

// access checks that the actor may act on pages in a scope. A project's pages
// follow the project's access rules. The workspace wiki is open to every member
// but not to guests, who see only what a project shares with them.
func (s *Service) access(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, project *uuid.UUID, act tenant.Action) error {
	if project != nil {
		_, err := s.Projects.Authorize(ctx, q, a, project.String(), act)
		return err
	}
	if a.Role == tenant.RoleGuest {
		return httpx.NotFound()
	}
	return nil
}

func scopeOf(a tenant.Actor, project *uuid.UUID) uuid.UUID {
	if project != nil {
		return *project
	}
	return a.WorkspaceID
}

func (s *Service) projectID(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (*uuid.UUID, error) {
	if ref == "" {
		return nil, nil
	}
	r, err := s.Projects.Authorize(ctx, q, a, ref, act)
	if err != nil {
		return nil, err
	}
	return &r.ID, nil
}

func titleOK(t string) (string, error) {
	t = strings.TrimSpace(t)
	if t == "" || len(t) > 200 {
		return "", httpx.Validation("invalid page", map[string]string{"title": "required, at most 200 characters"})
	}
	return t, nil
}

func contentOK(c string) error {
	if len(c) > 1<<20 {
		return httpx.Validation("invalid page", map[string]string{"content": "at most 1 MiB"})
	}
	return nil
}

// Create adds a page to a project (projectRef set) or to the workspace wiki.
func (s *Service) Create(ctx context.Context, a tenant.Actor, projectRef, title, content string, parent *uuid.UUID) (Page, error) {
	title, err := titleOK(title)
	if err != nil {
		return Page{}, err
	}
	if err := contentOK(content); err != nil {
		return Page{}, err
	}
	var out Page
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		out, err = s.CreateTx(ctx, tx, a, projectRef, title, content, parent)
		return err
	})
	return out, err
}

// CreateTx is Create inside a transaction of the caller's.
func (s *Service) CreateTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef, title, content string, parent *uuid.UUID) (Page, error) {
	title, err := titleOK(title)
	if err != nil {
		return Page{}, err
	}
	if err := contentOK(content); err != nil {
		return Page{}, err
	}
	var out Page
	err = func() error {
		project, err := s.projectID(ctx, tx, a, projectRef, tenant.Edit)
		if err != nil {
			return err
		}
		if err := s.access(ctx, tx, a, project, tenant.Edit); err != nil {
			return err
		}
		q := knowledgedb.New(tx)
		var par uuid.NullUUID
		if parent != nil {
			p, err := q.GetPage(ctx, knowledgedb.GetPageParams{WorkspaceID: a.WorkspaceID, ID: *parent})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.ScopeID != scopeOf(a, project)) {
				return httpx.Validation("invalid page", map[string]string{"parent": "not a page of this project or wiki"})
			}
			if err != nil {
				return err
			}
			par = uuid.NullUUID{UUID: *parent, Valid: true}
		}
		var pid uuid.NullUUID
		if project != nil {
			pid = uuid.NullUUID{UUID: *project, Valid: true}
		}
		row, err := q.InsertPage(ctx, knowledgedb.InsertPageParams{
			ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: pid, ScopeID: scopeOf(a, project), ParentID: par,
			Title: title, Content: content, CreatedBy: a.UserID,
		})
		if err != nil {
			return err
		}
		if err := q.InsertPageVersion(ctx, knowledgedb.InsertPageVersionParams{PageID: row.ID, Version: row.Version, Title: row.Title, Content: row.Content, CreatedBy: a.UserID}); err != nil {
			return err
		}
		out = toPage(row)
		return s.emit(ctx, tx, a.WorkspaceID, "page.created", map[string]any{"page_id": row.ID, "actor_id": a.UserID})
	}()
	return out, err
}

// List returns the pages of a project or of the wiki.
func (s *Service) List(ctx context.Context, a tenant.Actor, projectRef string) ([]Summary, error) {
	project, err := s.projectID(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return nil, err
	}
	if err := s.access(ctx, s.Pool, a, project, tenant.View); err != nil {
		return nil, err
	}
	rows, err := knowledgedb.New(s.Pool).ListPages(ctx, knowledgedb.ListPagesParams{WorkspaceID: a.WorkspaceID, ScopeID: scopeOf(a, project), Uid: a.UserID})
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(rows))
	for _, r := range rows {
		out = append(out, Summary{r.ID, nullable(r.ParentID), r.Title, r.Version, r.Labels, r.UpdatedAt})
	}
	return out, nil
}

// load finds a page and checks access. A page the actor may not see looks absent.
func (s *Service) load(ctx context.Context, tx pgx.Tx, a tenant.Actor, id uuid.UUID, act tenant.Action, lock bool) (knowledgedb.Page, error) {
	q := knowledgedb.New(tx)
	var p knowledgedb.Page
	var err error
	if lock {
		p, err = q.GetPageForUpdate(ctx, knowledgedb.GetPageForUpdateParams{WorkspaceID: a.WorkspaceID, ID: id})
	} else {
		p, err = q.GetPage(ctx, knowledgedb.GetPageParams{WorkspaceID: a.WorkspaceID, ID: id})
	}
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.ArchivedAt.Valid) {
		return p, httpx.NotFound()
	}
	if err != nil {
		return p, err
	}
	if err := s.access(ctx, tx, a, nullable(p.ProjectID), tenant.View); err != nil {
		return p, httpx.NotFound()
	}
	if act != tenant.View {
		if err := s.access(ctx, tx, a, nullable(p.ProjectID), act); err != nil {
			return p, err
		}
	}
	// The page's own sharing narrows what the rules above allow: a restricted page looks absent to anyone it is not shared
	// with, and a locked (or view-only) page cannot be changed by them.
	var seen, changeable bool
	if err := tx.QueryRow(ctx, `SELECT page_allows($1, $2, false), page_allows($1, $2, true)`, id, a.UserID).Scan(&seen, &changeable); err != nil {
		return p, err
	}
	if !seen {
		return p, httpx.NotFound()
	}
	if act != tenant.View && !changeable {
		return p, httpx.Forbidden("this page is locked or shared with you to read only")
	}
	return p, nil
}

// Authorize says whether the actor may do act to the page, with the same answer as reading or editing it would
// give: a page the actor may not see looks absent.
func (s *Service) Authorize(ctx context.Context, a tenant.Actor, id uuid.UUID, act tenant.Action) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, err := s.load(ctx, tx, a, id, act, false)
		return err
	})
}

// AuthorizeTx is Authorize on a transaction of the caller's, which sees the pages that transaction has made.
func (s *Service) AuthorizeTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, id uuid.UUID, act tenant.Action) error {
	_, err := s.load(ctx, tx, a, id, act, false)
	return err
}

// Get returns one page with its text.
func (s *Service) Get(ctx context.Context, a tenant.Actor, id uuid.UUID) (Page, error) {
	var out Page
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.load(ctx, tx, a, id, tenant.View, false)
		out = toPage(p)
		return err
	})
	return out, err
}

// Change holds the edits to a page. BaseVersion is required: it is the version
// the editor started from, so two people cannot silently overwrite each other.
type Change struct {
	BaseVersion int32
	Title       *string
	Content     *string
	Parent      httpx.Opt[uuid.UUID]
}

// Update edits a page. A stale BaseVersion is a conflict and changes nothing.
// Each change to the title or text adds a version to the history.
func (s *Service) Update(ctx context.Context, a tenant.Actor, id uuid.UUID, ch Change) (Page, error) {
	if ch.BaseVersion < 1 {
		return Page{}, httpx.Validation("invalid page", map[string]string{"base_version": "required: the version you started from"})
	}
	var out Page
	textChanged := false
	var removed []string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		cur, err := s.load(ctx, tx, a, id, tenant.Edit, true)
		if err != nil {
			return err
		}
		textChanged = ch.Content != nil && *ch.Content != cur.Content
		if cur.Version != ch.BaseVersion {
			return httpx.Conflict("this page changed since you opened it", map[string]string{"base_version": "stale"})
		}
		q := knowledgedb.New(tx)
		params := knowledgedb.UpdatePageParams{WorkspaceID: a.WorkspaceID, ID: id, Actor: a.UserID}
		fields := map[string]string{}
		if ch.Title != nil {
			t, err := titleOK(*ch.Title)
			if err != nil {
				fields["title"] = "required, at most 200 characters"
			}
			params.Title = pgtype.Text{String: t, Valid: true}
		}
		if ch.Content != nil {
			if err := contentOK(*ch.Content); err != nil {
				fields["content"] = "at most 1 MiB"
			}
			params.Content = pgtype.Text{String: *ch.Content, Valid: true}
		}
		if ch.Parent.Set {
			params.SetParent = true
			if ch.Parent.Value != nil {
				np := *ch.Parent.Value
				// Walk up from the new parent: it must exist in this scope and must not lead back to the page.
				for cursor, hops := np, 0; ; hops++ {
					if cursor == id || hops > 1000 {
						fields["parent"] = "a page cannot be moved under itself"
						break
					}
					p, err := q.GetPage(ctx, knowledgedb.GetPageParams{WorkspaceID: a.WorkspaceID, ID: cursor})
					if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.ScopeID != cur.ScopeID) {
						fields["parent"] = "not a page of this project or wiki"
						break
					}
					if err != nil {
						return err
					}
					if !p.ParentID.Valid {
						break
					}
					cursor = p.ParentID.UUID
				}
				params.ParentID = uuid.NullUUID{UUID: np, Valid: true}
			}
		}
		if len(fields) > 0 {
			return httpx.Validation("invalid page", fields)
		}
		params.Bump = ch.Title != nil || ch.Content != nil
		row, err := q.UpdatePage(ctx, params)
		if err != nil {
			return err
		}
		if params.Bump {
			if err := q.InsertPageVersion(ctx, knowledgedb.InsertPageVersionParams{PageID: id, Version: row.Version, Title: row.Title, Content: row.Content, CreatedBy: a.UserID}); err != nil {
				return err
			}
		}
		if ch.Content != nil {
			if removed, err = s.reconcilePageFiles(ctx, tx, a, id, row.Content); err != nil {
				return err
			}
		}
		out = toPage(row)
		return s.emit(ctx, tx, a.WorkspaceID, "page.updated", map[string]any{"page_id": id, "actor_id": a.UserID, "version": row.Version})
	})
	if err == nil {
		s.deletePageObjects(ctx, removed)
	}
	if err == nil && textChanged && s.OnContentChanged != nil {
		s.OnContentChanged(ctx, a.WorkspaceID, id)
	}
	return out, err
}

// liveHistoryEvery is how often live editing adds an entry to a page's history. Every live change still moves the page's
// version on, so that someone saving from an older version is told, but a history of one entry per few seconds of typing
// would bury the entries that matter.
const liveHistoryEvery = 5 * time.Minute

// ApplyLiveText sets a page's text to what the live document holds. The collaboration server calls it, so there is no
// permission check here: access was decided when the connection was made and is rechecked while it lasts. It does
// nothing when the text is already that.
func (s *Service) ApplyLiveText(ctx context.Context, workspace, id, by uuid.UUID, text string) error {
	return s.applyLiveText(ctx, workspace, id, by, text, false)
}

// ApplyConvertedText is ApplyLiveText for the first text after the live document was converted to the editor's node format.
// Whatever the text was before is put in the page's history first (when no entry holds it yet), and the new text gets an entry
// of its own, so a conversion that read a page differently from how it was written can be undone from the history.
func (s *Service) ApplyConvertedText(ctx context.Context, workspace, id, by uuid.UUID, text string) error {
	return s.applyLiveText(ctx, workspace, id, by, text, true)
}

func (s *Service) applyLiveText(ctx context.Context, workspace, id, by uuid.UUID, text string, converted bool) error {
	if err := contentOK(text); err != nil {
		return httpx.Validation("invalid page", map[string]string{"content": "at most 1 MiB"})
	}
	var removed []string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := knowledgedb.New(tx)
		cur, err := q.GetPageForUpdate(ctx, knowledgedb.GetPageForUpdateParams{WorkspaceID: workspace, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cur.ArchivedAt.Valid) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		if cur.Content == text {
			return nil
		}
		if converted {
			if _, err := q.GetPageVersion(ctx, knowledgedb.GetPageVersionParams{PageID: id, Version: cur.Version}); errors.Is(err, pgx.ErrNoRows) {
				if err := q.InsertPageVersion(ctx, knowledgedb.InsertPageVersionParams{PageID: id, Version: cur.Version, Title: cur.Title, Content: cur.Content, CreatedBy: by}); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
		row, err := q.UpdatePage(ctx, knowledgedb.UpdatePageParams{WorkspaceID: workspace, ID: id, Actor: by, Content: pgtype.Text{String: text, Valid: true}, Bump: true})
		if err != nil {
			return err
		}
		last, err := q.LastPageVersionAt(ctx, id)
		if err != nil {
			return err
		}
		if converted || time.Since(last) >= liveHistoryEvery {
			if err := q.InsertPageVersion(ctx, knowledgedb.InsertPageVersionParams{PageID: id, Version: row.Version, Title: row.Title, Content: row.Content, CreatedBy: by}); err != nil {
				return err
			}
		}
		if removed, err = s.reconcilePageFiles(ctx, tx, tenant.Actor{WorkspaceID: workspace, UserID: by}, id, text); err != nil {
			return err
		}
		return s.emit(ctx, tx, workspace, "page.updated", map[string]any{"page_id": id, "actor_id": by, "version": row.Version})
	})
	if err == nil {
		s.deletePageObjects(ctx, removed)
	}
	return err
}

// Archive hides a page. Its history is kept. Pages under it stay where they are.
func (s *Service) Archive(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, a, id, tenant.Edit, true); err != nil {
			return err
		}
		if err := knowledgedb.New(tx).ArchivePage(ctx, knowledgedb.ArchivePageParams{WorkspaceID: a.WorkspaceID, ID: id, UpdatedBy: a.UserID}); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "page.deleted", map[string]any{"page_id": id, "actor_id": a.UserID})
	})
}

// Version is one entry of a page's history.
type Version struct {
	Version   int32     `json:"version"`
	Title     string    `json:"title"`
	CreatedBy uuid.UUID `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// Versions lists a page's history, newest first.
func (s *Service) Versions(ctx context.Context, a tenant.Actor, id uuid.UUID) ([]Version, error) {
	var out []Version
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, a, id, tenant.View, false); err != nil {
			return err
		}
		rows, err := knowledgedb.New(tx).ListPageVersions(ctx, id)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, Version{r.Version, r.Title, r.CreatedBy, r.CreatedAt})
		}
		return nil
	})
	if out == nil {
		out = []Version{}
	}
	return out, err
}

// Restore makes an old version the current text again, as a new version.
func (s *Service) Restore(ctx context.Context, a tenant.Actor, id uuid.UUID, version int32) (Page, error) {
	var out Page
	restoredText := false
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		cur, err := s.load(ctx, tx, a, id, tenant.Edit, true)
		if err != nil {
			return err
		}
		q := knowledgedb.New(tx)
		old, err := q.GetPageVersion(ctx, knowledgedb.GetPageVersionParams{PageID: id, Version: version})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		row, err := q.UpdatePage(ctx, knowledgedb.UpdatePageParams{
			WorkspaceID: a.WorkspaceID, ID: id, Actor: a.UserID, Bump: true,
			Title: pgtype.Text{String: old.Title, Valid: true}, Content: pgtype.Text{String: old.Content, Valid: true},
		})
		if err != nil {
			return err
		}
		restoredText = cur.Content != old.Content
		if err := q.InsertPageVersion(ctx, knowledgedb.InsertPageVersionParams{PageID: id, Version: row.Version, Title: row.Title, Content: row.Content, CreatedBy: a.UserID}); err != nil {
			return err
		}
		out = toPage(row)
		return s.emit(ctx, tx, a.WorkspaceID, "page.updated", map[string]any{"page_id": id, "actor_id": a.UserID, "restored_from": version})
	})
	if err == nil && restoredText && s.OnContentChanged != nil {
		s.OnContentChanged(ctx, a.WorkspaceID, id)
	}
	return out, err
}

// MaxLabels is how many labels one page has.
const MaxLabels = 10

// SetLabels replaces the labels of a page. A label is 1 to 30 characters, ignoring case and spaces at the ends;
// the same label twice counts once. It needs edit access to the page.
func (s *Service) SetLabels(ctx context.Context, a tenant.Actor, id uuid.UUID, labels []string) ([]string, error) {
	seen := map[string]bool{}
	clean := []string{}
	for _, l := range labels {
		l = strings.TrimSpace(l)
		if l == "" || len([]rune(l)) > 30 {
			return nil, httpx.Validation("invalid labels", map[string]string{"labels": "each label is 1 to 30 characters"})
		}
		if k := strings.ToLower(l); !seen[k] {
			seen[k] = true
			clean = append(clean, l)
		}
	}
	if len(clean) > MaxLabels {
		return nil, httpx.Validation("invalid labels", map[string]string{"labels": "at most 10 labels"})
	}
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, a, id, tenant.Edit, true); err != nil {
			return err
		}
		q := knowledgedb.New(tx)
		if err := q.ClearPageLabels(ctx, id); err != nil {
			return err
		}
		for _, l := range clean {
			if err := q.AddPageLabel(ctx, knowledgedb.AddPageLabelParams{PageID: id, WorkspaceID: a.WorkspaceID, Label: l}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(clean, func(i, j int) bool { return strings.ToLower(clean[i]) < strings.ToLower(clean[j]) })
	return clean, nil
}
