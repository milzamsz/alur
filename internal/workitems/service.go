// Package workitems owns work items: the things people plan and do.
package workitems

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/page"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
	// List is the projects the actor may see.
	List(ctx context.Context, a tenant.Actor, includeArchived bool) ([]projects.Project, error)
}

// EventSink records a domain event in the caller's transaction.
type EventSink interface {
	Emit(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, eventType string, payload any) error
}

// Service holds the work item use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
	Events   EventSink
	// Pages decides which pages an actor may see, for the page links of work items. Without it they answer 404.
	Pages PageGate
	// Store keeps the bytes of attachments. Without it attachments answer 503 and say they are not set up.
	Store storage.Store
	// MaxAttachmentBytes caps one file; zero means 25 MiB.
	MaxAttachmentBytes int64
}

// WorkItem is the API shape.
type WorkItem struct {
	ID          uuid.UUID   `json:"id"`
	Identifier  string      `json:"identifier"`
	Sequence    int32       `json:"sequence"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	StateID     uuid.UUID   `json:"state_id"`
	CycleID     *uuid.UUID  `json:"cycle_id"`
	Priority    string      `json:"priority"`
	ParentID    *uuid.UUID  `json:"parent_id"`
	StartDate   *string     `json:"start_date"`
	DueDate     *string     `json:"due_date"`
	AssigneeIDs []uuid.UUID `json:"assignee_ids"`
	CreatedBy   uuid.UUID   `json:"created_by"`
	Completed   bool        `json:"completed"`
	// The size from the project's estimate scale, if it has one and the item has been sized.
	EstimatePointID *uuid.UUID `json:"estimate_point_id"`
	// The kind of work, from the project's types; nil for the plain default.
	TypeID *uuid.UUID `json:"type_id"`
	// The project's labels on the item. Filled in when items are listed.
	LabelIDs []uuid.UUID `json:"label_ids"`
	// How many pages are kept on the item (as links to them). Filled in when items are listed.
	PageCount int32 `json:"page_count"`
	// ChildProgress is the same direct-child progress as SubItemsTotal and SubItemsDone, in the one-read shape a
	// single item carries (with a ratio); lists and writes leave it out.
	ChildProgress *ChildProgress `json:"child_progress,omitempty"`
	// Progress of the direct children: how many are neither cancelled nor archived, and how many of those are
	// completed. Filled in when items are listed or fetched; the item's own state is not part of it.
	SubItemsTotal int32 `json:"sub_items_total"`
	SubItemsDone  int32 `json:"sub_items_done"`
	// Acceptance criteria of the item and how many are checked. Filled in when items are listed or fetched.
	CriteriaTotal int32 `json:"criteria_total"`
	CriteriaDone  int32 `json:"criteria_done"`
	// Blocked is true while an open item blocks this one (a blocker the reader cannot see does not count). Filled in
	// when items are listed or fetched.
	Blocked bool `json:"blocked"`
}

var priorities = map[string]bool{"urgent": true, "high": true, "medium": true, "low": true, "none": true}

func dateOut(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	s := d.Time.Format("2006-01-02")
	return &s
}

func parseDate(s string) (pgtype.Date, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return pgtype.Date{}, err
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

func (s *Service) emit(ctx context.Context, tx pgx.Tx, ws uuid.UUID, typ string, payload any) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.Emit(ctx, tx, ws, typ, payload)
}

func out(w workitemsdb.WorkItem, code string, assignees []uuid.UUID) WorkItem {
	var parent *uuid.UUID
	if w.ParentID.Valid {
		p := uuid.UUID(w.ParentID.UUID)
		parent = &p
	}
	if assignees == nil {
		assignees = []uuid.UUID{}
	}
	var cycle *uuid.UUID
	if w.CycleID.Valid {
		c := uuid.UUID(w.CycleID.UUID)
		cycle = &c
	}
	var est *uuid.UUID
	if w.EstimatePointID.Valid {
		e := w.EstimatePointID.UUID
		est = &e
	}
	var typ *uuid.UUID
	if w.TypeID.Valid {
		t := w.TypeID.UUID
		typ = &t
	}
	return WorkItem{w.ID, code + "-" + itoa(w.Sequence), w.Sequence, w.Title, w.Description, w.StateID, cycle, w.Priority,
		parent, dateOut(w.StartDate), dateOut(w.DueDate), assignees, w.CreatedBy, w.CompletedAt.Valid, est, typ, []uuid.UUID{}, 0, nil, 0, 0, 0, 0, false}
}

func itoa(n int32) string {
	if n == 0 {
		return "0"
	}
	var b [11]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func (s *Service) assigneesOf(ctx context.Context, q *workitemsdb.Queries, ws uuid.UUID, items []workitemsdb.WorkItem) (map[uuid.UUID][]uuid.UUID, error) {
	ids := make([]uuid.UUID, len(items))
	for i, w := range items {
		ids[i] = w.ID
	}
	rows, err := q.ListAssignees(ctx, workitemsdb.ListAssigneesParams{WorkspaceID: ws, Column2: ids})
	if err != nil {
		return nil, err
	}
	m := map[uuid.UUID][]uuid.UUID{}
	for _, r := range rows {
		m[r.WorkItemID] = append(m[r.WorkItemID], r.UserID)
	}
	return m, nil
}

// CreateInput is what a person supplies. Nil and zero values take defaults.
type CreateInput struct {
	Title           string
	Description     string
	StateID         *uuid.UUID
	Priority        string
	ParentSeq       *int32
	StartDate       *string
	DueDate         *string
	Assignees       []uuid.UUID
	EstimatePointID *uuid.UUID
	TypeID          *uuid.UUID
	// Criteria are acceptance criteria created with the item, in the same transaction.
	Criteria []string
}

func (s *Service) checkAssignees(ctx context.Context, q *workitemsdb.Queries, a tenant.Actor, project uuid.UUID, ids []uuid.UUID) error {
	for _, id := range ids {
		ok, err := q.CanSeeProject(ctx, workitemsdb.CanSeeProjectParams{WorkspaceID: a.WorkspaceID, ProjectID: project, UserID: id})
		if err != nil {
			return err
		}
		if !ok {
			return httpx.Validation("this person cannot be assigned here", map[string]string{"assignees": "not a member of this project"})
		}
	}
	return nil
}

// Create adds a work item to a project. It needs edit access.
func (s *Service) Create(ctx context.Context, a tenant.Actor, projectRef string, in CreateInput) (WorkItem, error) {
	var result WorkItem
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		result, err = s.CreateTx(ctx, tx, a, projectRef, in)
		return err
	})
	return result, err
}

// CreateTx is Create inside a transaction of the caller's, which commits or rolls back with the rest of what the
// caller does (a proposal applies many changes in one).
func (s *Service) CreateTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef string, in CreateInput) (WorkItem, error) {
	fields := map[string]string{}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len(in.Title) > 500 {
		fields["title"] = "required, at most 500 characters"
	}
	if in.Priority == "" {
		in.Priority = "none"
	}
	if !priorities[in.Priority] {
		fields["priority"] = "urgent, high, medium, low or none"
	}
	var start, due pgtype.Date
	var err error
	if in.StartDate != nil {
		if start, err = parseDate(*in.StartDate); err != nil {
			fields["start_date"] = "use YYYY-MM-DD"
		}
	}
	if in.DueDate != nil {
		if due, err = parseDate(*in.DueDate); err != nil {
			fields["due_date"] = "use YYYY-MM-DD"
		}
	}
	if start.Valid && due.Valid && start.Time.After(due.Time) {
		fields["due_date"] = "must not be before the start date"
	}
	if len(fields) > 0 {
		return WorkItem{}, httpx.Validation("invalid work item", fields)
	}
	criteria, err := CheckCriteria("acceptance_criteria", in.Criteria)
	if err != nil {
		return WorkItem{}, err
	}

	var result WorkItem
	err = func() error {
		ref, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Edit)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		var stateID uuid.UUID
		if in.StateID != nil {
			st, err := q.GetStateInProject(ctx, workitemsdb.GetStateInProjectParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: *in.StateID})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Validation("invalid work item", map[string]string{"state_id": "not a state of this project"})
			}
			if err != nil {
				return err
			}
			stateID = st.ID
		} else {
			st, err := q.GetDefaultState(ctx, workitemsdb.GetDefaultStateParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
			if err != nil {
				return err
			}
			stateID = st.ID
		}
		var parent uuid.NullUUID
		if in.ParentSeq != nil {
			p, err := q.GetWorkItem(ctx, workitemsdb.GetWorkItemParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Sequence: *in.ParentSeq})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Validation("invalid work item", map[string]string{"parent": "no such work item in this project"})
			}
			if err != nil {
				return err
			}
			parent = uuid.NullUUID{UUID: p.ID, Valid: true}
		}
		if err := s.checkAssignees(ctx, q, a, ref.ID, in.Assignees); err != nil {
			return err
		}
		seq, err := q.NextSequence(ctx, workitemsdb.NextSequenceParams{WorkspaceID: a.WorkspaceID, ID: ref.ID})
		if err != nil {
			return err
		}
		var itemType uuid.NullUUID
		if in.TypeID != nil {
			if err := typeCheck(ctx, q, a.WorkspaceID, ref.ID, *in.TypeID); err != nil {
				return err
			}
			itemType = uuid.NullUUID{UUID: *in.TypeID, Valid: true}
		}
		var estimate uuid.NullUUID
		if in.EstimatePointID != nil {
			if _, err := pointOf(ctx, q, a.WorkspaceID, ref.ID, *in.EstimatePointID); err != nil {
				return err
			}
			estimate = uuid.NullUUID{UUID: *in.EstimatePointID, Valid: true}
		}
		w, err := q.InsertWorkItem(ctx, workitemsdb.InsertWorkItemParams{
			ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Sequence: seq, Title: in.Title,
			Description: in.Description, StateID: stateID, Priority: in.Priority, ParentID: parent,
			StartDate: start, DueDate: due, CreatedBy: a.UserID,
		})
		if err != nil {
			return err
		}
		for _, u := range in.Assignees {
			if err := q.AddAssignee(ctx, workitemsdb.AddAssigneeParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, UserID: u}); err != nil {
				return err
			}
		}
		if itemType.Valid {
			if err := q.SetItemType(ctx, workitemsdb.SetItemTypeParams{WorkspaceID: a.WorkspaceID, ID: w.ID, TypeID: itemType}); err != nil {
				return err
			}
			w.TypeID = itemType
		}
		if estimate.Valid {
			if err := q.SetItemEstimate(ctx, workitemsdb.SetItemEstimateParams{WorkspaceID: a.WorkspaceID, ID: w.ID, EstimatePointID: estimate}); err != nil {
				return err
			}
			w.EstimatePointID = estimate
		}
		for _, u := range append([]uuid.UUID{a.UserID}, in.Assignees...) {
			if err := follow(ctx, q, a.WorkspaceID, w.ID, u); err != nil {
				return err
			}
		}
		if err := record(ctx, q, a, w.ID, []change{{"created", "", w.Title}}); err != nil {
			return err
		}
		if len(criteria) > 0 {
			if _, err := insertCriteria(ctx, q, a, w.ID, criteria); err != nil {
				return err
			}
		}
		result = out(w, ref.Identifier, in.Assignees)
		result.CriteriaTotal = int32(len(criteria)) // #nosec G115 -- insertCriteria refuses more than MaxCriteria (50)
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.created", map[string]any{"work_item_id": w.ID, "identifier": result.Identifier, "actor_id": a.UserID})
	}()
	return result, err
}

// Filter narrows a list.
type Filter struct {
	StateID  *uuid.UUID
	Priority string
	Assignee *uuid.UUID
	Cycle    *uuid.UUID
	Module   *uuid.UUID
	Search   string
	Limit    int
	Offset   int // for callers that page by position (the MCP tools); the REST API uses After
	// After is a cursor: only items with a smaller sequence than this one.
	After *int32
}

// List returns work items of a project. It needs view access.
func (s *Service) List(ctx context.Context, a tenant.Actor, projectRef string, f Filter) ([]WorkItem, error) {
	return s.list(ctx, a, projectRef, f, 0)
}

// ListPage returns one page, newest first, and the cursor of the next page ("" on the last one). A cursor
// stays valid while items are added or changed, which an offset would not.
func (s *Service) ListPage(ctx context.Context, a tenant.Actor, projectRef string, f Filter) (items []WorkItem, next string, err error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	rows, err := s.list(ctx, a, projectRef, f, 1) // one extra row says whether there is a next page
	if err != nil {
		return nil, "", err
	}
	items, more := page.Window(rows, f.Limit)
	if more {
		next = page.Encode(CursorKind, strconv.Itoa(int(items[len(items)-1].Sequence)))
	}
	return items, next, nil
}

// CursorKind names the work item list in its cursors.
const CursorKind = "work_items"

// ParseCursor reads a work item cursor into the Filter field it stands for.
func ParseCursor(cursor string) (*int32, error) {
	parts, err := page.Decode(cursor, CursorKind, 1)
	if err != nil {
		return nil, err
	}
	n, err := strconv.ParseInt(parts[0], 10, 32)
	if err != nil || n < 1 {
		return nil, page.ErrCursor
	}
	v := int32(n) // #nosec G115 -- parsed as 32-bit just above
	return &v, nil
}

// list fetches f.Limit rows plus extra, so that ListPage can tell whether another page exists.
func (s *Service) list(ctx context.Context, a tenant.Actor, projectRef string, f Filter, extra int) ([]WorkItem, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return nil, err
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 || f.Offset > math.MaxInt32 {
		f.Offset = 0
	}
	q := workitemsdb.New(s.Pool)
	p := workitemsdb.ListWorkItemsParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, PageLimit: int32(f.Limit + extra), PageOffset: int32(f.Offset)} // #nosec G115 -- Limit is clamped to 1..200, extra is 0 or 1, and Offset to 0..MaxInt32 just above
	if f.After != nil {
		p.AfterSequence = pgtype.Int4{Int32: *f.After, Valid: true}
	}
	if f.StateID != nil {
		p.StateID = uuid.NullUUID{UUID: *f.StateID, Valid: true}
	}
	if f.Priority != "" {
		p.Priority = pgtype.Text{String: f.Priority, Valid: true}
	}
	if f.Assignee != nil {
		p.Assignee = uuid.NullUUID{UUID: *f.Assignee, Valid: true}
	}
	if f.Cycle != nil {
		p.CycleID = uuid.NullUUID{UUID: *f.Cycle, Valid: true}
	}
	if f.Module != nil {
		p.ModuleID = uuid.NullUUID{UUID: *f.Module, Valid: true}
	}
	if f.Search != "" {
		p.Search = pgtype.Text{String: f.Search, Valid: true}
	}
	rows, err := q.ListWorkItems(ctx, p)
	if err != nil {
		return nil, err
	}
	as, err := s.assigneesOf(ctx, q, a.WorkspaceID, rows)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, w := range rows {
		ids = append(ids, w.ID)
	}
	links, err := q.ListItemLabels(ctx, workitemsdb.ListItemLabelsParams{WorkspaceID: a.WorkspaceID, Column2: ids})
	if err != nil {
		return nil, err
	}
	labelsOf := map[uuid.UUID][]uuid.UUID{}
	for _, l := range links {
		labelsOf[l.WorkItemID] = append(labelsOf[l.WorkItemID], l.LabelID)
	}
	visible, err := s.visibleProjects(ctx, a)
	if err != nil {
		return nil, err
	}
	pageRows, err := q.CountItemPages(ctx, workitemsdb.CountItemPagesParams{WorkspaceID: a.WorkspaceID, ItemIds: ids, Guest: a.Role == tenant.RoleGuest, ProjectIds: visible, UserID: a.UserID})
	if err != nil {
		return nil, err
	}
	pagesOf := map[uuid.UUID]int32{}
	for _, p := range pageRows {
		pagesOf[p.WorkItemID] = p.Pages
	}
	subs, err := s.subItemCounts(ctx, a.WorkspaceID, []uuid.UUID{ref.ID}, ids)
	if err != nil {
		return nil, err
	}
	crits, err := s.criteriaCounts(ctx, a.WorkspaceID, []uuid.UUID{ref.ID}, ids)
	if err != nil {
		return nil, err
	}
	blocked, err := s.blockedItems(ctx, a.WorkspaceID, visible, ids)
	if err != nil {
		return nil, err
	}
	items := make([]WorkItem, 0, len(rows))
	for _, w := range rows {
		item := out(w, ref.Identifier, as[w.ID])
		item.Blocked = blocked[w.ID]
		item.SubItemsTotal, item.SubItemsDone = subs[w.ID].total, subs[w.ID].done
		item.CriteriaTotal, item.CriteriaDone = crits[w.ID].total, crits[w.ID].done
		if labelsOf[w.ID] != nil {
			item.LabelIDs = labelsOf[w.ID]
		}
		item.PageCount = pagesOf[w.ID]
		items = append(items, item)
	}
	return items, nil
}

// Get returns one work item by project and sequence.
func (s *Service) Get(ctx context.Context, a tenant.Actor, projectRef string, seq int32) (WorkItem, error) {
	return s.get(ctx, a, projectRef, seq, false)
}

// GetActive returns one work item only while it is not archived: an archived item reads as not
// found, like a trashed one. It is the opt-in form a deep link uses so that a capped list cannot
// leak an archived item into a peek; the answer also carries the label ids and page count the
// list fills in, which the plain Get leaves empty. Authorization runs first, inside locate, so
// a caller who may not see the item learns nothing new from the archived answer.
func (s *Service) GetActive(ctx context.Context, a tenant.Actor, projectRef string, seq int32) (WorkItem, error) {
	return s.get(ctx, a, projectRef, seq, true)
}

func (s *Service) get(ctx context.Context, a tenant.Actor, projectRef string, seq int32, activeOnly bool) (WorkItem, error) {
	ref, w, err := s.locate(ctx, s.Pool, a, projectRef, seq, tenant.View, false)
	if err != nil {
		return WorkItem{}, err
	}
	if activeOnly && w.ArchivedAt.Valid {
		return WorkItem{}, httpx.NotFound()
	}
	q := workitemsdb.New(s.Pool)
	as, err := s.assigneesOf(ctx, q, a.WorkspaceID, []workitemsdb.WorkItem{w})
	if err != nil {
		return WorkItem{}, err
	}
	item := out(w, ref.Identifier, as[w.ID])
	subs, err := s.subItemCounts(ctx, a.WorkspaceID, []uuid.UUID{ref.ID}, []uuid.UUID{w.ID})
	if err != nil {
		return WorkItem{}, err
	}
	item.SubItemsTotal, item.SubItemsDone = subs[w.ID].total, subs[w.ID].done
	cp := childProgressOf(subs[w.ID])
	item.ChildProgress = &cp
	crits, err := s.criteriaCounts(ctx, a.WorkspaceID, []uuid.UUID{ref.ID}, []uuid.UUID{w.ID})
	if err != nil {
		return WorkItem{}, err
	}
	item.CriteriaTotal, item.CriteriaDone = crits[w.ID].total, crits[w.ID].done
	visible, err := s.visibleProjects(ctx, a)
	if err != nil {
		return WorkItem{}, err
	}
	blocked, err := s.blockedItems(ctx, a.WorkspaceID, visible, []uuid.UUID{w.ID})
	if err != nil {
		return WorkItem{}, err
	}
	item.Blocked = blocked[w.ID]
	if activeOnly {
		// The metadata the list fills in (see list): the labels on the item and how many pages
		// are kept on it, so a peek opened from a deep link shows the same as a listed item.
		links, err := q.ListItemLabels(ctx, workitemsdb.ListItemLabelsParams{WorkspaceID: a.WorkspaceID, Column2: []uuid.UUID{w.ID}})
		if err != nil {
			return WorkItem{}, err
		}
		ids := make([]uuid.UUID, 0, len(links))
		for _, l := range links {
			ids = append(ids, l.LabelID)
		}
		item.LabelIDs = ids
		pageRows, err := q.CountItemPages(ctx, workitemsdb.CountItemPagesParams{
			WorkspaceID: a.WorkspaceID, ItemIds: []uuid.UUID{w.ID}, Guest: a.Role == tenant.RoleGuest,
			ProjectIds: []uuid.UUID{ref.ID}, UserID: a.UserID,
		})
		if err != nil {
			return WorkItem{}, err
		}
		if len(pageRows) > 0 {
			item.PageCount = pageRows[0].Pages
		}
	}
	return item, nil
}

// UpdateInput holds the optional changes.
type UpdateInput struct {
	Title         *string
	Description   *string
	StateID       *uuid.UUID
	Priority      *string
	StartDate     httpx.Opt[string]
	DueDate       httpx.Opt[string]
	Parent        httpx.Opt[int32]
	Assignees     *[]uuid.UUID
	EstimatePoint httpx.Opt[uuid.UUID]
	Type          httpx.Opt[uuid.UUID]
}

// Update changes a work item. It needs edit access. Moving into a "completed"
// state stamps the completion time and moving out clears it.
func (s *Service) Update(ctx context.Context, a tenant.Actor, projectRef string, seq int32, in UpdateInput) (WorkItem, error) {
	var result WorkItem
	var removed []string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		result, removed, err = s.updateTx(ctx, tx, a, projectRef, seq, in)
		return err
	})
	if err == nil {
		s.deleteObjects(ctx, removed)
	}
	return result, err
}

// UpdateTx is Update inside a transaction of the caller's. The blobs a description edit detaches
// stay in storage: only the owner of the commit may delete them, and that is the caller.
func (s *Service) UpdateTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef string, seq int32, in UpdateInput) (WorkItem, error) {
	result, _, err := s.updateTx(ctx, tx, a, projectRef, seq, in)
	return result, err
}

// updateTx is the body both forms share; it also reports the storage keys no longer referenced.
func (s *Service) updateTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef string, seq int32, in UpdateInput) (WorkItem, []string, error) {
	var result WorkItem
	var removed []string
	err := func() error {
		ref, cur, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		fields := map[string]string{}
		p := workitemsdb.UpdateWorkItemParams{WorkspaceID: a.WorkspaceID, ID: cur.ID}
		if in.Title != nil {
			t := strings.TrimSpace(*in.Title)
			if t == "" || len(t) > 500 {
				fields["title"] = "required, at most 500 characters"
			}
			p.Title = pgtype.Text{String: t, Valid: true}
		}
		if in.Description != nil {
			p.Description = pgtype.Text{String: *in.Description, Valid: true}
		}
		if in.Priority != nil {
			if !priorities[*in.Priority] {
				fields["priority"] = "urgent, high, medium, low or none"
			}
			p.Priority = pgtype.Text{String: *in.Priority, Valid: true}
		}
		start, due := cur.StartDate, cur.DueDate
		if in.StartDate.Set {
			p.SetStart, start = true, pgtype.Date{}
			if in.StartDate.Value != nil {
				if start, err = parseDate(*in.StartDate.Value); err != nil {
					fields["start_date"] = "use YYYY-MM-DD"
				}
			}
			p.StartDate = start
		}
		if in.DueDate.Set {
			p.SetDue, due = true, pgtype.Date{}
			if in.DueDate.Value != nil {
				if due, err = parseDate(*in.DueDate.Value); err != nil {
					fields["due_date"] = "use YYYY-MM-DD"
				}
			}
			p.DueDate = due
		}
		if start.Valid && due.Valid && start.Time.After(due.Time) {
			fields["due_date"] = "must not be before the start date"
		}
		if in.StateID != nil {
			st, err := q.GetStateInProject(ctx, workitemsdb.GetStateInProjectParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: *in.StateID})
			if errors.Is(err, pgx.ErrNoRows) {
				fields["state_id"] = "not a state of this project"
			} else if err != nil {
				return err
			} else {
				if st.ID != cur.StateID {
					if err := s.checkTransition(ctx, tx, a, projectRef, ref.ID, cur.StateID, st.ID); err != nil {
						return err
					}
				}
				p.StateID = uuid.NullUUID{UUID: st.ID, Valid: true}
				p.SetCompleted = true
				if st.StateGroup == "completed" {
					if !cur.CompletedAt.Valid {
						p.CompletedAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
					} else {
						p.CompletedAt = cur.CompletedAt
					}
				}
			}
		}
		if in.Parent.Set {
			p.SetParent = true
			if in.Parent.Value != nil {
				if *in.Parent.Value == cur.Sequence {
					fields["parent"] = "a work item cannot be its own parent"
				} else {
					par, err := q.GetWorkItem(ctx, workitemsdb.GetWorkItemParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Sequence: *in.Parent.Value})
					if errors.Is(err, pgx.ErrNoRows) {
						fields["parent"] = "no such work item in this project"
					} else if err != nil {
						return err
					} else {
						p.ParentID = uuid.NullUUID{UUID: par.ID, Valid: true}
					}
				}
			}
		}
		if in.EstimatePoint.Set {
			p.SetEstimate = true
			if in.EstimatePoint.Value != nil {
				if _, err := pointOf(ctx, q, a.WorkspaceID, ref.ID, *in.EstimatePoint.Value); err != nil {
					fields["estimate_point_id"] = "not a size of this project"
				} else {
					p.EstimatePointID = uuid.NullUUID{UUID: *in.EstimatePoint.Value, Valid: true}
				}
			}
		}
		if in.Type.Set {
			p.SetType = true
			if in.Type.Value != nil {
				if err := typeCheck(ctx, q, a.WorkspaceID, ref.ID, *in.Type.Value); err != nil {
					fields["type_id"] = "not a type of this project"
				} else {
					p.TypeID = uuid.NullUUID{UUID: *in.Type.Value, Valid: true}
				}
			}
		}
		if in.Assignees != nil {
			if err := s.checkAssignees(ctx, q, a, ref.ID, *in.Assignees); err != nil {
				return err
			}
		}
		if len(fields) > 0 {
			return httpx.Validation("invalid work item", fields)
		}
		w, err := q.UpdateWorkItem(ctx, p)
		if err != nil {
			return err
		}
		var changes []change
		if cur.Title != w.Title {
			changes = append(changes, change{"title", cur.Title, w.Title})
		}
		if cur.Priority != w.Priority {
			changes = append(changes, change{"priority", cur.Priority, w.Priority})
		}
		if cur.StateID != w.StateID {
			from, _ := q.StateName(ctx, workitemsdb.StateNameParams{WorkspaceID: a.WorkspaceID, ID: cur.StateID})
			to, _ := q.StateName(ctx, workitemsdb.StateNameParams{WorkspaceID: a.WorkspaceID, ID: w.StateID})
			changes = append(changes, change{"state", from, to})
		}
		if dateText(cur.StartDate) != dateText(w.StartDate) {
			changes = append(changes, change{"start_date", dateText(cur.StartDate), dateText(w.StartDate)})
		}
		if dateText(cur.DueDate) != dateText(w.DueDate) {
			changes = append(changes, change{"due_date", dateText(cur.DueDate), dateText(w.DueDate)})
		}
		if cur.ParentID != w.ParentID {
			from, to := "", ""
			if cur.ParentID.Valid {
				from, _ = q.ItemKey(ctx, workitemsdb.ItemKeyParams{WorkspaceID: a.WorkspaceID, ID: cur.ParentID.UUID})
			}
			if w.ParentID.Valid {
				to, _ = q.ItemKey(ctx, workitemsdb.ItemKeyParams{WorkspaceID: a.WorkspaceID, ID: w.ParentID.UUID})
			}
			changes = append(changes, change{"parent", from, to})
		}
		if cur.EstimatePointID != w.EstimatePointID {
			changes = append(changes, change{"estimate", labelOf(ctx, q, a.WorkspaceID, ref.ID, cur.EstimatePointID), labelOf(ctx, q, a.WorkspaceID, ref.ID, w.EstimatePointID)})
		}
		if cur.TypeID != w.TypeID {
			changes = append(changes, change{"type", typeName(ctx, q, a.WorkspaceID, ref.ID, cur.TypeID), typeName(ctx, q, a.WorkspaceID, ref.ID, w.TypeID)})
		}
		var newlyAssigned []uuid.UUID
		if in.Assignees != nil {
			before, err := s.assigneesOf(ctx, q, a.WorkspaceID, []workitemsdb.WorkItem{w})
			if err != nil {
				return err
			}
			had := map[uuid.UUID]bool{}
			for _, u := range before[w.ID] {
				had[u] = true
			}
			for _, u := range *in.Assignees {
				if !had[u] {
					newlyAssigned = append(newlyAssigned, u)
				}
			}
			now := map[uuid.UUID]bool{}
			for _, u := range *in.Assignees {
				now[u] = true
			}
			for _, u := range newlyAssigned {
				changes = append(changes, change{"assignee", "", u.String()})
				if err := follow(ctx, q, a.WorkspaceID, w.ID, u); err != nil {
					return err
				}
			}
			for u := range had {
				if !now[u] {
					changes = append(changes, change{"assignee", u.String(), ""})
				}
			}
			if err := q.ClearAssignees(ctx, w.ID); err != nil {
				return err
			}
			for _, u := range *in.Assignees {
				if err := q.AddAssignee(ctx, workitemsdb.AddAssigneeParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, UserID: u}); err != nil {
					return err
				}
			}
		}
		if err := record(ctx, q, a, w.ID, changes); err != nil {
			return err
		}
		if in.Description != nil {
			texts, err := s.itemTexts(ctx, tx, a, w.ID, w.Description)
			if err != nil {
				return err
			}
			if removed, err = s.reconcileItemFiles(ctx, tx, a, w.ID, texts); err != nil {
				return err
			}
		}
		as, err := s.assigneesOf(ctx, q, a.WorkspaceID, []workitemsdb.WorkItem{w})
		if err != nil {
			return err
		}
		result = out(w, ref.Identifier, as[w.ID])
		subs, err := s.subItemCounts(ctx, a.WorkspaceID, []uuid.UUID{ref.ID}, []uuid.UUID{w.ID})
		if err != nil {
			return err
		}
		result.SubItemsTotal, result.SubItemsDone = subs[w.ID].total, subs[w.ID].done
		crits, err := s.criteriaCounts(ctx, a.WorkspaceID, []uuid.UUID{ref.ID}, []uuid.UUID{w.ID})
		if err != nil {
			return err
		}
		result.CriteriaTotal, result.CriteriaDone = crits[w.ID].total, crits[w.ID].done
		visibleIDs, err := s.visibleProjects(ctx, a)
		if err != nil {
			return err
		}
		blocked, err := s.blockedItems(ctx, a.WorkspaceID, visibleIDs, []uuid.UUID{w.ID})
		if err != nil {
			return err
		}
		result.Blocked = blocked[w.ID]
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": w.ID, "identifier": result.Identifier, "actor_id": a.UserID, "assigned": newlyAssigned})
	}()
	return result, removed, err
}

// MyWorkItem is one open work item assigned to the caller, with where it lives.
type MyWorkItem struct {
	Identifier  string    `json:"identifier"`
	Sequence    int32     `json:"sequence"`
	Title       string    `json:"title"`
	Priority    string    `json:"priority"`
	DueDate     *string   `json:"due_date"`
	State       string    `json:"state"`
	StateGroup  string    `json:"state_group"`
	Project     string    `json:"project"` // the project code, e.g. ALUR
	ProjectName string    `json:"project_name"`
	ProjectID   uuid.UUID `json:"project_id"`
}

// MyWork returns what is assigned to the actor and not finished, across the projects the actor may see: soonest
// due first, then the most urgent. At most 200.
func (s *Service) MyWork(ctx context.Context, a tenant.Actor) ([]MyWorkItem, error) {
	visible, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(visible))
	byID := make(map[uuid.UUID]projects.Project, len(visible))
	for _, p := range visible {
		ids = append(ids, p.ID)
		byID[p.ID] = p
	}
	rows, err := workitemsdb.New(s.Pool).ListMyWork(ctx, workitemsdb.ListMyWorkParams{WorkspaceID: a.WorkspaceID, ProjectIds: ids, UserID: a.UserID})
	if err != nil {
		return nil, err
	}
	out := make([]MyWorkItem, 0, len(rows))
	for _, r := range rows {
		p := byID[r.ProjectID]
		out = append(out, MyWorkItem{Identifier: p.Identifier + "-" + itoa(r.Sequence), Sequence: r.Sequence, Title: r.Title, Priority: r.Priority,
			DueDate: dateOut(r.DueDate), State: r.StateName, StateGroup: r.StateGroup, Project: p.Identifier, ProjectName: p.Name, ProjectID: r.ProjectID})
	}
	return out, nil
}
