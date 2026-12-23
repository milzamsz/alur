package workitems

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// PageGate is the part of the knowledge module this one needs: whether the actor may see (or change) a page. A page the
// actor may not see looks absent, exactly as reading it would.
type PageGate interface {
	Authorize(ctx context.Context, a tenant.Actor, id uuid.UUID, act tenant.Action) error
	// AuthorizeTx is Authorize on a transaction of the caller's, which sees the pages that transaction has made.
	AuthorizeTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, id uuid.UUID, act tenant.Action) error
}

// PageLink is a page kept on a work item. Project is the code of the page's project, null for a wiki page.
type PageLink struct {
	PageID   uuid.UUID `json:"page_id"`
	Title    string    `json:"title"`
	Project  *string   `json:"project"`
	Archived bool      `json:"archived"`
	LinkedAt time.Time `json:"linked_at"`
	LinkedBy uuid.UUID `json:"linked_by"`
}

// Backlink is a work item a page is linked to.
type Backlink struct {
	ID         uuid.UUID `json:"id"`
	Identifier string    `json:"identifier"`
	Title      string    `json:"title"`
	State      string    `json:"state"`
	StateGroup string    `json:"state_group"`
	Project    string    `json:"project"`
}

func (s *Service) visibleProjects(ctx context.Context, a tenant.Actor) ([]uuid.UUID, error) {
	visible, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(visible))
	for _, p := range visible {
		ids = append(ids, p.ID)
	}
	return ids, nil
}

// itemPages lists the pages linked to an item that the actor may see.
func (s *Service) itemPages(ctx context.Context, q *workitemsdb.Queries, a tenant.Actor, item uuid.UUID) ([]PageLink, error) {
	ids, err := s.visibleProjects(ctx, a)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListItemPages(ctx, workitemsdb.ListItemPagesParams{
		WorkspaceID: a.WorkspaceID, WorkItemID: item, Guest: a.Role == tenant.RoleGuest, ProjectIds: ids, UserID: a.UserID,
	})
	if err != nil {
		return nil, err
	}
	out := make([]PageLink, 0, len(rows))
	for _, r := range rows {
		var project *string
		if r.Project.Valid {
			project = &r.Project.String
		}
		out = append(out, PageLink{PageID: r.PageID, Title: r.Title, Project: project, Archived: r.Archived, LinkedAt: r.LinkedAt, LinkedBy: r.LinkedBy})
	}
	return out, nil
}

// ListPages returns the pages linked to a work item, the ones the actor may see. Archived pages are listed and flagged.
func (s *Service) ListPages(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]PageLink, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return nil, err
	}
	return s.itemPages(ctx, workitemsdb.New(s.Pool), a, w.ID)
}

// LinkPage links a page to a work item. It needs edit access to the item and view access to the page, which has to be
// in the item's project or in the workspace wiki. Linking twice changes nothing and returns the same link.
func (s *Service) LinkPage(ctx context.Context, a tenant.Actor, projectRef string, seq int32, page uuid.UUID) (PageLink, error) {
	var out PageLink
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		out, err = s.LinkPageTx(ctx, tx, a, projectRef, seq, page)
		return err
	})
	return out, err
}

// LinkPageTx is LinkPage inside a transaction of the caller's; the page may be one that transaction has just made.
func (s *Service) LinkPageTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef string, seq int32, page uuid.UUID) (PageLink, error) {
	var out PageLink
	err := func() error {
		ref, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.Edit)
		if err != nil {
			return err
		}
		if err := s.PageLinkable(ctx, tx, a, ref.ID, page); err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		n, err := q.InsertItemPage(ctx, workitemsdb.InsertItemPageParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, PageID: page, CreatedBy: a.UserID})
		if err != nil {
			return err
		}
		links, err := s.itemPages(ctx, q, a, w.ID)
		if err != nil {
			return err
		}
		for _, l := range links {
			if l.PageID == page {
				out = l
			}
		}
		if n == 0 {
			return nil
		}
		if err := record(ctx, q, a, w.ID, []change{{"page", "", out.Title}}); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": w.ID, "actor_id": a.UserID, "pages": true})
	}()
	return out, err
}

// PageLinkable says whether the actor may link the page to a work item of the project: they must see it, and it must
// be in that project or in the wiki.
func (s *Service) PageLinkable(ctx context.Context, tx pgx.Tx, a tenant.Actor, project, page uuid.UUID) error {
	if s.Pages == nil {
		return httpx.NotFound()
	}
	if err := s.Pages.AuthorizeTx(ctx, tx, a, page, tenant.View); err != nil {
		return err
	}
	sc, err := workitemsdb.New(tx).PageScope(ctx, workitemsdb.PageScopeParams{WorkspaceID: a.WorkspaceID, ID: page})
	if err != nil {
		if err == pgx.ErrNoRows {
			return httpx.NotFound()
		}
		return err
	}
	if sc.ProjectID.Valid && sc.ProjectID.UUID != project {
		return httpx.Validation("invalid page", map[string]string{"page_id": "the page belongs to another project; link a page of this project or of the wiki"})
	}
	return nil
}

// UnlinkPage removes the link between a page and a work item, nothing else. A page that is not linked (or that the
// actor may not see) answers not found.
func (s *Service) UnlinkPage(ctx context.Context, a tenant.Actor, projectRef string, seq int32, page uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.Edit)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		links, err := s.itemPages(ctx, q, a, w.ID)
		if err != nil {
			return err
		}
		title, found := "", false
		for _, l := range links {
			if l.PageID == page {
				title, found = l.Title, true
			}
		}
		if !found {
			return httpx.NotFound()
		}
		if _, err := q.DeleteItemPage(ctx, workitemsdb.DeleteItemPageParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, PageID: page}); err != nil {
			return err
		}
		if err := record(ctx, q, a, w.ID, []change{{"page", title, ""}}); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": w.ID, "actor_id": a.UserID, "pages": true})
	})
}

// PageBacklinks lists the work items a page is linked to. The reader needs to see the page, and gets only the items of
// projects they may see; nothing says how many others there are.
func (s *Service) PageBacklinks(ctx context.Context, a tenant.Actor, page uuid.UUID) ([]Backlink, error) {
	if s.Pages == nil {
		return nil, httpx.NotFound()
	}
	if err := s.Pages.Authorize(ctx, a, page, tenant.View); err != nil {
		return nil, err
	}
	ids, err := s.visibleProjects(ctx, a)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ListPageBacklinks(ctx, workitemsdb.ListPageBacklinksParams{WorkspaceID: a.WorkspaceID, PageID: page, ProjectIds: ids})
	if err != nil {
		return nil, err
	}
	out := make([]Backlink, 0, len(rows))
	for _, r := range rows {
		out = append(out, Backlink{ID: r.ID, Identifier: r.Identifier, Title: r.Title, State: r.State, StateGroup: r.StateGroup, Project: r.Project})
	}
	return out, nil
}

// MountPages registers the page links of work items and the backlinks of pages.
func (s *Service) MountPages(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	item := "/projects/{ref}/work-items/{seq}/pages"
	pageParam := func(r *http.Request, name string) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, name))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get(item, httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		l, err := s.ListPages(r.Context(), actor(r), chi.URLParam(r, "ref"), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post(item, httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			PageID string `json:"page_id"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		id, perr := uuid.Parse(in.PageID)
		if perr != nil {
			return httpx.Validation("invalid page", map[string]string{"page_id": "a page id"})
		}
		l, err := s.LinkPage(r.Context(), actor(r), chi.URLParam(r, "ref"), seq, id)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, l)
		return nil
	}))
	r.Delete(item+"/{page_id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		id, err := pageParam(r, "page_id")
		if err != nil {
			return err
		}
		if err := s.UnlinkPage(r.Context(), actor(r), chi.URLParam(r, "ref"), seq, id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Get("/pages/{id}/work-items", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := pageParam(r, "id")
		if err != nil {
			return err
		}
		l, err := s.PageBacklinks(r.Context(), actor(r), id)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
}
