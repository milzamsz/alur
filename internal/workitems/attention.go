package workitems

import (
	"context"
	"time"

	"github.com/google/uuid"

	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// attentionPerGroup is how many items each attention group lists; the totals say how many there are in all.
const attentionPerGroup = 10

// AttentionItem is one work item in an attention group.
type AttentionItem struct {
	ID          uuid.UUID   `json:"id"`
	Identifier  string      `json:"identifier"`
	Sequence    int32       `json:"sequence"`
	Title       string      `json:"title"`
	State       string      `json:"state"`
	StateGroup  string      `json:"state_group"`
	Priority    string      `json:"priority"`
	DueDate     *string     `json:"due_date"`
	AssigneeIDs []uuid.UUID `json:"assignee_ids"`
	UpdatedAt   time.Time   `json:"updated_at"`
	// Blockers are the identifiers of the open items that block this one; set in the blocked group only.
	Blockers []string `json:"blockers,omitempty"`
}

// AttentionGroup is up to ten items and how many the group holds in all.
type AttentionGroup struct {
	Total int             `json:"total"`
	Items []AttentionItem `json:"items"`
}

// Attention lists what needs a look in a project. Every group is a plain rule over open items (not completed, not
// cancelled, not archived):
//   - blocked: has a blocked_by relation to an item that is still open;
//   - urgent: priority urgent or high and not blocked;
//   - overdue: due before today;
//   - stale: in a started state and not updated for 14 days;
//   - unassigned_started: in a started state with no assignee.
//
// An item can be in several groups. A blocker in a project the reader cannot see does not count.
type Attention struct {
	Blocked           AttentionGroup `json:"blocked"`
	Urgent            AttentionGroup `json:"urgent"`
	Overdue           AttentionGroup `json:"overdue"`
	Stale             AttentionGroup `json:"stale"`
	UnassignedStarted AttentionGroup `json:"unassigned_started"`
}

// Attention returns the queue of a project. Anyone who can see the project may read it.
func (s *Service) Attention(ctx context.Context, a tenant.Actor, projectRef string) (Attention, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return Attention{}, err
	}
	visible, err := s.visibleProjects(ctx, a)
	if err != nil {
		return Attention{}, err
	}
	q := workitemsdb.New(s.Pool)
	rows, err := q.AttentionItems(ctx, workitemsdb.AttentionItemsParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, VisibleProjectIds: visible, PerGroup: attentionPerGroup})
	if err != nil {
		return Attention{}, err
	}
	out := Attention{}
	groups := map[string]*AttentionGroup{"blocked": &out.Blocked, "urgent": &out.Urgent, "overdue": &out.Overdue, "stale": &out.Stale, "unassigned_started": &out.UnassignedStarted}
	for _, g := range groups {
		g.Items = []AttentionItem{}
	}
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, r := range rows {
		g := groups[r.Grp]
		g.Total = int(r.GroupTotal)
		g.Items = append(g.Items, AttentionItem{
			ID: r.ID, Identifier: ref.Identifier + "-" + itoa(r.Sequence), Sequence: r.Sequence, Title: r.Title, State: r.StateName,
			StateGroup: r.StateGroup, Priority: r.Priority, DueDate: dateOut(r.DueDate), AssigneeIDs: []uuid.UUID{}, UpdatedAt: r.UpdatedAt,
		})
		if !seen[r.ID] {
			seen[r.ID] = true
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	as, err := q.ListAssignees(ctx, workitemsdb.ListAssigneesParams{WorkspaceID: a.WorkspaceID, Column2: ids})
	if err != nil {
		return out, err
	}
	assignees := map[uuid.UUID][]uuid.UUID{}
	for _, x := range as {
		assignees[x.WorkItemID] = append(assignees[x.WorkItemID], x.UserID)
	}
	var blockedIDs []uuid.UUID
	for _, it := range out.Blocked.Items {
		blockedIDs = append(blockedIDs, it.ID)
	}
	blockers := map[uuid.UUID][]string{}
	if len(blockedIDs) > 0 {
		bs, err := q.AttentionBlockers(ctx, workitemsdb.AttentionBlockersParams{WorkspaceID: a.WorkspaceID, ItemIds: blockedIDs, VisibleProjectIds: visible})
		if err != nil {
			return out, err
		}
		for _, b := range bs {
			blockers[b.BlockedID] = append(blockers[b.BlockedID], b.Project+"-"+itoa(b.Sequence))
		}
	}
	for _, g := range groups {
		for i := range g.Items {
			if as := assignees[g.Items[i].ID]; as != nil {
				g.Items[i].AssigneeIDs = as
			}
		}
	}
	for i := range out.Blocked.Items {
		out.Blocked.Items[i].Blockers = blockers[out.Blocked.Items[i].ID]
	}
	return out, nil
}

// blockedItems says which of the items have an open blocker the reader may see, for all of them at once.
func (s *Service) blockedItems(ctx context.Context, ws uuid.UUID, visible, itemIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(itemIDs) == 0 || len(visible) == 0 {
		return out, nil
	}
	rows, err := workitemsdb.New(s.Pool).BlockedItems(ctx, workitemsdb.BlockedItemsParams{WorkspaceID: ws, ItemIds: itemIDs, VisibleProjectIds: visible})
	if err != nil {
		return nil, err
	}
	for _, id := range rows {
		out[id] = true
	}
	return out, nil
}
