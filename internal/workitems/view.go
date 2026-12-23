package workitems

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// This file is the enriched, read-only shape of a work item that the MCP tools answer with: WorkItem plus the
// names an agent needs (state, state group, project) and the timestamps. WorkItem itself, and so the REST API,
// is left alone. Every query here is scoped to the actor's workspace and to projects the actor may see.

// View is a work item with the state and project it belongs to and its timestamps. All the fields of WorkItem
// keep their names, so a reader of the older shape still finds what it read.
type View struct {
	ID         uuid.UUID `json:"id"`
	Identifier string    `json:"identifier"`
	Sequence   int32     `json:"sequence"`
	// Project is the project code (the prefix of Identifier); ProjectName is what people call it.
	Project     string    `json:"project"`
	ProjectID   uuid.UUID `json:"project_id"`
	ProjectName string    `json:"project_name"`
	Title       string    `json:"title"`
	// Description is left out of lists, which keeps them small; a single work item carries it.
	Description *string     `json:"description,omitempty"`
	StateID     uuid.UUID   `json:"state_id"`
	State       string      `json:"state"`
	StateGroup  string      `json:"state_group"` // backlog, unstarted, started, completed or cancelled
	Priority    string      `json:"priority"`
	CycleID     *uuid.UUID  `json:"cycle_id"`
	ParentID    *uuid.UUID  `json:"parent_id"`
	StartDate   *string     `json:"start_date"`
	DueDate     *string     `json:"due_date"`
	AssigneeIDs []uuid.UUID `json:"assignee_ids"`
	LabelIDs    []uuid.UUID `json:"label_ids"`
	CreatedBy   uuid.UUID   `json:"created_by"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
	CompletedAt *time.Time  `json:"completed_at"`
	// ArchivedAt is set only for an archived item; lists leave archived items out.
	ArchivedAt      *time.Time `json:"archived_at"`
	Completed       bool       `json:"completed"`
	EstimatePointID *uuid.UUID `json:"estimate_point_id"`
	TypeID          *uuid.UUID `json:"type_id"`
	PageCount       int32      `json:"page_count"`
	// SubItemsTotal and SubItemsDone are the progress of the direct children: how many are neither cancelled nor
	// archived, and how many of those are completed. The item's own state is not part of it.
	SubItemsTotal int32 `json:"sub_items_total"`
	SubItemsDone  int32 `json:"sub_items_done"`
	// CriteriaTotal and CriteriaDone count the acceptance criteria and the ones that are checked.
	CriteriaTotal int32 `json:"criteria_total"`
	CriteriaDone  int32 `json:"criteria_done"`
	// Blocked is true while an open item blocks this one (a blocker in a project the caller cannot see does not count).
	Blocked bool `json:"blocked"`
}

// ChildProgress is the completed/total count of an item's eligible direct children: cancelled-state,
// archived and trashed children do not count, grandchildren never count, and the parent's own state is
// untouched. Ratio is completed/total and is absent when there are no eligible children.
type ChildProgress struct {
	Total     int      `json:"total"`
	Completed int      `json:"completed"`
	Ratio     *float64 `json:"ratio,omitempty"`
}

// Detail is one work item with what hangs off it.
type Detail struct {
	View
	SubItems []View `json:"sub_items"`
	// ChildProgress is the direct-child progress of the item, with a ratio when there are eligible children.
	ChildProgress ChildProgress `json:"child_progress"`
	// AcceptanceCriteria are the item's criteria in order.
	AcceptanceCriteria []Criterion `json:"acceptance_criteria"`
	Relations          []Relation  `json:"relations"`
	Comments           []Comment   `json:"comments"`
	CommentsTotal      int         `json:"comments_total"`
}

// Most sub-items and comments a Detail carries; the totals say whether more exist.
const (
	maxDetailSubItems = 100
	maxDetailComments = 50
	// MaxViewPage is the most work items one list call returns.
	MaxViewPage = 200
	// DefaultViewPage is what a list returns when it is not told how many.
	DefaultViewPage = 50
)

// ViewFilter narrows ListViews. Empty means no limit. List fields match any of their values; the fields combine
// with AND.
type ViewFilter struct {
	// Project is a project id, code or name; empty means every project the actor can see.
	Project    string
	States     []string // state groups
	Priorities []string
	Assignee   *uuid.UUID
	// Cycle and Module are an id or a name, and need Project.
	Cycle, Module string
	// Parent is the identifier or id of a work item whose sub-items are wanted.
	Parent string
	// Items lists exactly these work items (identifiers or ids) in this order; every other filter is ignored.
	Items         []string
	Search        string
	Limit, Offset int
}

// ViewPage is one page of a list, with how many items matched in all.
type ViewPage struct {
	Items  []View
	Total  int
	Limit  int
	Offset int
	// Missing is, when Items was asked for, the references that name nothing the actor can see.
	Missing []string
}

func viewOf(r workitemsdb.ListWorkItemsViewRow, assignees, labels []uuid.UUID, pages int32, sub subCount, crit critCount, withDescription bool) View {
	v := View{
		ID: r.ID, Identifier: r.ProjectIdentifier + "-" + itoa(r.Sequence), Sequence: r.Sequence,
		Project: r.ProjectIdentifier, ProjectID: r.ProjectID, ProjectName: r.ProjectName, Title: r.Title,
		StateID: r.StateID, State: r.StateName, StateGroup: r.StateGroup, Priority: r.Priority,
		StartDate: dateOut(r.StartDate), DueDate: dateOut(r.DueDate), AssigneeIDs: assignees, LabelIDs: labels,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Completed: r.CompletedAt.Valid,
		PageCount: pages, SubItemsTotal: sub.total, SubItemsDone: sub.done, CriteriaTotal: crit.total, CriteriaDone: crit.done,
	}
	if withDescription {
		d := r.Description
		v.Description = &d
	}
	if r.CycleID.Valid {
		c := r.CycleID.UUID
		v.CycleID = &c
	}
	if r.ParentID.Valid {
		p := r.ParentID.UUID
		v.ParentID = &p
	}
	if r.CompletedAt.Valid {
		t := r.CompletedAt.Time
		v.CompletedAt = &t
	}
	if r.ArchivedAt.Valid {
		t := r.ArchivedAt.Time
		v.ArchivedAt = &t
	}
	if r.EstimatePointID.Valid {
		e := r.EstimatePointID.UUID
		v.EstimatePointID = &e
	}
	if r.TypeID.Valid {
		t := r.TypeID.UUID
		v.TypeID = &t
	}
	return v
}

// fill turns rows into views, with assignees, labels and page counts loaded for all of them at once.
func (s *Service) fill(ctx context.Context, a tenant.Actor, rows []workitemsdb.ListWorkItemsViewRow, withDescription bool) ([]View, error) {
	ws := a.WorkspaceID
	q := workitemsdb.New(s.Pool)
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	as, err := q.ListAssignees(ctx, workitemsdb.ListAssigneesParams{WorkspaceID: ws, Column2: ids})
	if err != nil {
		return nil, err
	}
	assignees := map[uuid.UUID][]uuid.UUID{}
	for _, a := range as {
		assignees[a.WorkItemID] = append(assignees[a.WorkItemID], a.UserID)
	}
	ls, err := q.ListItemLabels(ctx, workitemsdb.ListItemLabelsParams{WorkspaceID: ws, Column2: ids})
	if err != nil {
		return nil, err
	}
	labels := map[uuid.UUID][]uuid.UUID{}
	for _, l := range ls {
		labels[l.WorkItemID] = append(labels[l.WorkItemID], l.LabelID)
	}
	visible, err := s.visibleProjects(ctx, a)
	if err != nil {
		return nil, err
	}
	ps, err := q.CountItemPages(ctx, workitemsdb.CountItemPagesParams{WorkspaceID: ws, ItemIds: ids, Guest: a.Role == tenant.RoleGuest, ProjectIds: visible, UserID: a.UserID})
	if err != nil {
		return nil, err
	}
	pages := map[uuid.UUID]int32{}
	for _, p := range ps {
		pages[p.WorkItemID] = p.Pages
	}
	projects := make([]uuid.UUID, 0, 1)
	seenProject := map[uuid.UUID]bool{}
	for _, r := range rows {
		if !seenProject[r.ProjectID] {
			seenProject[r.ProjectID] = true
			projects = append(projects, r.ProjectID)
		}
	}
	subs, err := s.subItemCounts(ctx, ws, projects, ids)
	if err != nil {
		return nil, err
	}
	crits, err := s.criteriaCounts(ctx, ws, projects, ids)
	if err != nil {
		return nil, err
	}
	blocked, err := s.blockedItems(ctx, ws, visible, ids)
	if err != nil {
		return nil, err
	}
	out := make([]View, len(rows))
	for i, r := range rows {
		a, l := assignees[r.ID], labels[r.ID]
		if a == nil {
			a = []uuid.UUID{}
		}
		if l == nil {
			l = []uuid.UUID{}
		}
		out[i] = viewOf(r, a, l, pages[r.ID], subs[r.ID], crits[r.ID], withDescription)
		out[i].Blocked = blocked[r.ID]
	}
	return out, nil
}

// subCount is the progress of the direct children of one work item.
type subCount struct{ total, done int32 }

// subItemCounts counts, for all the given parents at once, their direct children that are neither cancelled nor
// archived and how many of those are completed. The children are looked for in the given projects only: the
// ones the caller may see (a child lives in the project of its parent). A parent without such children is absent.
func (s *Service) subItemCounts(ctx context.Context, ws uuid.UUID, projectIDs, parentIDs []uuid.UUID) (map[uuid.UUID]subCount, error) {
	out := map[uuid.UUID]subCount{}
	if len(parentIDs) == 0 || len(projectIDs) == 0 {
		return out, nil
	}
	rows, err := workitemsdb.New(s.Pool).CountSubItems(ctx, workitemsdb.CountSubItemsParams{WorkspaceID: ws, ProjectIds: projectIDs, ParentIds: parentIDs})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.ParentID.Valid {
			out[r.ParentID.UUID] = subCount{r.Total, r.Done}
		}
	}
	return out, nil
}

// Located says where a work item is, once the actor has been checked to see it.
type Located struct {
	ID        uuid.UUID
	ProjectID uuid.UUID
	Project   string // the project's current code
	Sequence  int32
}

// Locate finds a work item by its id or by its identifier (such as ALUR-12, also an old one that has since been
// moved or renamed) and checks that the actor may take the given action in its project. An item the actor may
// not see looks like one that does not exist, as everywhere else.
func (s *Service) Locate(ctx context.Context, a tenant.Actor, ref string, act tenant.Action) (Located, error) {
	p, w, err := s.resolve(ctx, a, ref, act)
	if err != nil {
		return Located{}, err
	}
	return Located{ID: w.ID, ProjectID: p.ID, Project: p.Identifier, Sequence: w.Sequence}, nil
}

// ListViews returns one page of work items in one deterministic order across every project the actor can see
// (or the one named): project name, project id, then newest sequence first. Offset and limit apply once, to the
// whole result, never per project.
func (s *Service) ListViews(ctx context.Context, a tenant.Actor, f ViewFilter) (ViewPage, error) {
	bad := map[string]string{}
	for i, g := range f.States {
		if !stateGroupNames[g] {
			bad[fmt.Sprintf("state_groups[%d]", i)] = "backlog, unstarted, started, completed or cancelled"
		}
	}
	for i, p := range f.Priorities {
		if !priorities[p] {
			bad[fmt.Sprintf("priorities[%d]", i)] = "urgent, high, medium, low or none"
		}
	}
	if len(f.Items) > MaxViewPage {
		bad["items"] = fmt.Sprintf("at most %d work items", MaxViewPage)
	}
	if (f.Cycle != "" || f.Module != "") && f.Project == "" {
		for k, v := range map[string]string{"cycle": f.Cycle, "module": f.Module} {
			if v != "" {
				bad[k] = "needs project"
			}
		}
	}
	if len(bad) > 0 {
		return ViewPage{}, httpx.Validation("invalid filters", bad)
	}
	if f.Limit <= 0 {
		f.Limit = DefaultViewPage
	}
	if f.Limit > MaxViewPage {
		f.Limit = MaxViewPage
	}
	if f.Offset < 0 || f.Offset > math.MaxInt32-MaxViewPage {
		f.Offset = 0
	}
	if len(f.Items) > 0 {
		return s.listItems(ctx, a, f.Items)
	}

	// The projects to look in. List is the one place that knows which projects the actor may see.
	var projectIDs []uuid.UUID
	var one string
	if f.Project != "" {
		ref, err := s.Projects.Authorize(ctx, s.Pool, a, f.Project, tenant.View)
		if err != nil {
			return ViewPage{}, err
		}
		projectIDs, one = []uuid.UUID{ref.ID}, ref.ID.String()
	} else {
		visible, err := s.Projects.List(ctx, a, false)
		if err != nil {
			return ViewPage{}, err
		}
		for _, p := range visible {
			projectIDs = append(projectIDs, p.ID)
		}
	}
	p := workitemsdb.ListWorkItemsViewParams{
		WorkspaceID: a.WorkspaceID, ProjectIds: projectIDs, StateGroups: nilToEmpty(f.States), Priorities: nilToEmpty(f.Priorities),
		Ids: []uuid.UUID{}, Search: f.Search, PageLimit: int32(f.Limit), PageOffset: int32(f.Offset), // #nosec G115 -- Limit is 1..200 and Offset is bounded just above
	}
	if f.Assignee != nil {
		p.Assignee = uuid.NullUUID{UUID: *f.Assignee, Valid: true}
	}
	q := workitemsdb.New(s.Pool)
	if f.Cycle != "" {
		id, err := q.ResolveCycleRef(ctx, workitemsdb.ResolveCycleRefParams{WorkspaceID: a.WorkspaceID, ProjectID: projectIDs[0], Ref: f.Cycle})
		if errors.Is(err, pgx.ErrNoRows) {
			return ViewPage{}, httpx.Validation("invalid filters", map[string]string{"cycle": "no such cycle in this project"})
		}
		if err != nil {
			return ViewPage{}, err
		}
		p.CycleID = uuid.NullUUID{UUID: id, Valid: true}
	}
	if f.Module != "" {
		id, err := q.ResolveModuleRef(ctx, workitemsdb.ResolveModuleRefParams{WorkspaceID: a.WorkspaceID, ProjectID: projectIDs[0], Ref: f.Module})
		if errors.Is(err, pgx.ErrNoRows) {
			return ViewPage{}, httpx.Validation("invalid filters", map[string]string{"module": "no such module in this project"})
		}
		if err != nil {
			return ViewPage{}, err
		}
		p.ModuleID = uuid.NullUUID{UUID: id, Valid: true}
	}
	if f.Parent != "" {
		par, err := s.Locate(ctx, a, f.Parent, tenant.View)
		if err != nil {
			var e *httpx.Error
			if errors.As(err, &e) && e.Code == "not_found" {
				return ViewPage{}, httpx.Validation("invalid filters", map[string]string{"parent": "no such work item"})
			}
			return ViewPage{}, err
		}
		if one != "" && par.ProjectID.String() != one {
			// The parent is in another project than the one asked for: no work item there is its sub-item.
			return ViewPage{Items: []View{}, Limit: f.Limit, Offset: f.Offset}, nil
		}
		p.ParentID = uuid.NullUUID{UUID: par.ID, Valid: true}
		p.ProjectIds = []uuid.UUID{par.ProjectID}
	}
	rows, err := q.ListWorkItemsView(ctx, p)
	if err != nil {
		return ViewPage{}, err
	}
	total := 0
	if len(rows) > 0 {
		total = int(rows[0].Total)
	} else if f.Offset > 0 {
		// An offset past the end has no row to carry the total; ask for the first row of the same filter.
		p.PageOffset, p.PageLimit = 0, 1
		first, err := q.ListWorkItemsView(ctx, p)
		if err != nil {
			return ViewPage{}, err
		}
		if len(first) > 0 {
			total = int(first[0].Total)
		}
	}
	items, err := s.fill(ctx, a, rows, false)
	if err != nil {
		return ViewPage{}, err
	}
	return ViewPage{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset}, nil
}

func nilToEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// listItems is ListViews for an explicit list of references, answered in the order given. A reference that
// names nothing the actor can see is reported in Missing, not as a failure of the whole call.
func (s *Service) listItems(ctx context.Context, a tenant.Actor, refs []string) (ViewPage, error) {
	var ids, projects []uuid.UUID
	seen := map[uuid.UUID]bool{}
	var missing []string
	for _, ref := range refs {
		l, err := s.Locate(ctx, a, ref, tenant.View)
		if err != nil {
			var e *httpx.Error
			if errors.As(err, &e) && (e.Code == "not_found" || e.Code == "validation_failed") {
				missing = append(missing, ref)
				continue
			}
			return ViewPage{}, err
		}
		if !seen[l.ID] {
			seen[l.ID] = true
			ids = append(ids, l.ID)
			projects = append(projects, l.ProjectID)
		}
	}
	page := ViewPage{Items: []View{}, Limit: len(refs), Missing: missing}
	if len(ids) == 0 {
		return page, nil
	}
	rows, err := workitemsdb.New(s.Pool).ListWorkItemsView(ctx, workitemsdb.ListWorkItemsViewParams{
		WorkspaceID: a.WorkspaceID, ProjectIds: projects, IncludeArchived: true, Ids: ids,
		StateGroups: []string{}, Priorities: []string{}, PageLimit: MaxViewPage,
	})
	if err != nil {
		return ViewPage{}, err
	}
	items, err := s.fill(ctx, a, rows, false)
	if err != nil {
		return ViewPage{}, err
	}
	byID := make(map[uuid.UUID]View, len(items))
	for _, v := range items {
		byID[v.ID] = v
	}
	for _, id := range ids {
		if v, ok := byID[id]; ok {
			page.Items = append(page.Items, v)
		}
	}
	page.Total = len(page.Items)
	return page, nil
}

// viewByID loads one work item as a View, with its description. The caller has already located it.
func (s *Service) viewByID(ctx context.Context, a tenant.Actor, l Located) (View, error) {
	rows, err := workitemsdb.New(s.Pool).ListWorkItemsView(ctx, workitemsdb.ListWorkItemsViewParams{
		WorkspaceID: a.WorkspaceID, ProjectIds: []uuid.UUID{l.ProjectID}, IncludeArchived: true, Ids: []uuid.UUID{l.ID},
		StateGroups: []string{}, Priorities: []string{}, PageLimit: 1,
	})
	if err != nil {
		return View{}, err
	}
	if len(rows) == 0 {
		return View{}, httpx.NotFound()
	}
	vs, err := s.fill(ctx, a, rows, true)
	if err != nil {
		return View{}, err
	}
	return vs[0], nil
}

// ViewOf is a work item the actor has just created or changed, in the enriched shape.
func (s *Service) ViewOf(ctx context.Context, a tenant.Actor, w WorkItem) (View, error) {
	l, err := s.Locate(ctx, a, w.ID.String(), tenant.View)
	if err != nil {
		return View{}, err
	}
	return s.viewByID(ctx, a, l)
}

// GetView returns one work item by id or identifier, with its description, sub-items, relations and comments.
func (s *Service) GetView(ctx context.Context, a tenant.Actor, ref string) (Detail, error) {
	l, err := s.Locate(ctx, a, ref, tenant.View)
	if err != nil {
		return Detail{}, err
	}
	v, err := s.viewByID(ctx, a, l)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{View: v, SubItems: []View{}, AcceptanceCriteria: []Criterion{}, Relations: []Relation{}, Comments: []Comment{}}
	sub, err := s.ListViews(ctx, a, ViewFilter{Project: l.Project, Parent: l.ID.String(), Limit: maxDetailSubItems})
	if err != nil {
		return Detail{}, err
	}
	d.SubItems = sub.Items
	d.ChildProgress = childProgressOf(subCount{v.SubItemsTotal, v.SubItemsDone})
	if d.AcceptanceCriteria, err = s.criteriaFor(ctx, workitemsdb.New(s.Pool), a.WorkspaceID, l.ID); err != nil {
		return Detail{}, err
	}
	if d.Relations, err = s.ListRelations(ctx, a, l.Project, l.Sequence); err != nil {
		return Detail{}, err
	}
	if d.Relations == nil {
		d.Relations = []Relation{}
	}
	cs, err := s.ListComments(ctx, a, l.Project, l.Sequence)
	if err != nil {
		return Detail{}, err
	}
	d.CommentsTotal = len(cs)
	if len(cs) > maxDetailComments {
		cs = cs[len(cs)-maxDetailComments:] // the newest
	}
	if cs != nil {
		d.Comments = cs
	}
	return d, nil
}

// childProgressOf is the one-read shape of a direct-child count: the same eligible children CountSubItems
// counts, with a ratio when there are any. Callers already hold the count, so nothing is queried twice.
func childProgressOf(c subCount) ChildProgress {
	p := ChildProgress{Total: int(c.total), Completed: int(c.done)}
	if p.Total > 0 {
		ratio := float64(p.Completed) / float64(p.Total)
		p.Ratio = &ratio
	}
	return p
}

// Counts is how many work items a project has, by the group of their state.
type Counts struct {
	Total int `json:"total"`
	// Open is what is neither completed nor cancelled.
	Open         int            `json:"open"`
	ByStateGroup map[string]int `json:"by_state_group"` // every group is present
}

// ProjectCounts counts the work items of the given projects, archived and deleted ones excluded. Projects the
// actor cannot see are left out of the answer, whatever ids are passed.
func (s *Service) ProjectCounts(ctx context.Context, a tenant.Actor, projectIDs []uuid.UUID) (map[uuid.UUID]Counts, error) {
	visible, err := s.Projects.List(ctx, a, true)
	if err != nil {
		return nil, err
	}
	can := map[uuid.UUID]bool{}
	for _, p := range visible {
		can[p.ID] = true
	}
	ids := make([]uuid.UUID, 0, len(projectIDs))
	out := make(map[uuid.UUID]Counts, len(projectIDs))
	for _, id := range projectIDs {
		if can[id] {
			ids = append(ids, id)
			by := map[string]int{}
			for g := range stateGroupNames {
				by[g] = 0
			}
			out[id] = Counts{ByStateGroup: by}
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := workitemsdb.New(s.Pool).CountWorkItemsByState(ctx, workitemsdb.CountWorkItemsByStateParams{WorkspaceID: a.WorkspaceID, ProjectIds: ids})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		c := out[r.ProjectID]
		c.ByStateGroup[r.StateGroup] = int(r.N)
		c.Total += int(r.N)
		if r.StateGroup != "completed" && r.StateGroup != "cancelled" {
			c.Open += int(r.N)
		}
		out[r.ProjectID] = c
	}
	return out, nil
}

// Assignee is a person who can be given work in a project.
type Assignee struct {
	UserID uuid.UUID `json:"user_id"`
	Email  string    `json:"email"`
	Name   string    `json:"name"`
	Role   string    `json:"role"`
}

// AssignableMembers lists the people who could be given work in a project. Guests do not see the people of a
// workspace, here as in the members list, and get none.
func (s *Service) AssignableMembers(ctx context.Context, a tenant.Actor, projectRef string) ([]Assignee, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return nil, err
	}
	if a.Role == tenant.RoleGuest {
		return []Assignee{}, nil
	}
	rows, err := workitemsdb.New(s.Pool).ListAssignableMembers(ctx, workitemsdb.ListAssignableMembersParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Assignee, 0, len(rows))
	for _, r := range rows {
		out = append(out, Assignee{r.UserID, r.Email, r.Name, r.Role})
	}
	return out, nil
}
