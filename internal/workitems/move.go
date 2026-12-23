package workitems

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// Moved is one work item that changed projects.
type Moved struct {
	From     string   `json:"from"` // the identifier it had; it keeps working
	WorkItem WorkItem `json:"work_item"`
}

// MoveResult is what Move returns: the item asked for first, then any sub-items that went with it.
type MoveResult struct {
	WorkItem WorkItem `json:"work_item"`
	Moved    []Moved  `json:"moved"`
}

// Move puts a work item, and with includeSub every sub-item below it, into another project. The actor needs
// edit access to both projects. Each item gets the next number in the target; its old number keeps finding
// it. The state becomes the closest one of the same group, labels follow by name (the rest are dropped),
// the cycle, the modules and the milestones are cleared, and people who cannot see the target project are unassigned.
// Without includeSub the sub-items stay behind and lose their parent.
func (s *Service) Move(ctx context.Context, a tenant.Actor, projectRef string, seq int32, targetRef string, includeSub bool) (MoveResult, error) {
	var result MoveResult
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		src, root, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		dst, err := s.Projects.Authorize(ctx, tx, a, targetRef, tenant.Edit)
		if err != nil {
			return err
		}
		if dst.ID == src.ID {
			return httpx.Validation("already there", map[string]string{"project": "the work item is already in this project"})
		}
		q := workitemsdb.New(tx)

		items := []workitemsdb.WorkItem{root}
		if includeSub {
			ids, err := q.ListDescendants(ctx, workitemsdb.ListDescendantsParams{WorkspaceID: a.WorkspaceID, ParentID: uuid.NullUUID{UUID: root.ID, Valid: true}})
			if err != nil {
				return err
			}
			for _, id := range ids {
				w, err := q.GetWorkItemByIDForUpdate(ctx, workitemsdb.GetWorkItemByIDForUpdateParams{WorkspaceID: a.WorkspaceID, ID: id})
				if err != nil {
					return err
				}
				items = append(items, w)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Sequence < items[j].Sequence })
		ids := make([]uuid.UUID, len(items))
		inSet := map[uuid.UUID]bool{}
		for i, w := range items {
			ids[i], inSet[w.ID] = w.ID, true
		}

		// What has to be remembered before the links are cut.
		labelNames := map[uuid.UUID][]string{}
		names, err := q.ListLabelNamesOfItems(ctx, workitemsdb.ListLabelNamesOfItemsParams{WorkspaceID: a.WorkspaceID, Column2: ids})
		if err != nil {
			return err
		}
		for _, n := range names {
			labelNames[n.WorkItemID] = append(labelNames[n.WorkItemID], n.Name)
		}
		parents := map[uuid.UUID]uuid.UUID{}
		for _, w := range items {
			if w.ParentID.Valid && inSet[w.ParentID.UUID] {
				parents[w.ID] = w.ParentID.UUID
			}
		}

		// A parent and its child must share a project, so the links are cut first and restored after.
		if err := q.DetachChildrenOutside(ctx, workitemsdb.DetachChildrenOutsideParams{WorkspaceID: a.WorkspaceID, Column2: ids}); err != nil {
			return err
		}
		if err := q.DetachParents(ctx, workitemsdb.DetachParentsParams{WorkspaceID: a.WorkspaceID, Column2: ids}); err != nil {
			return err
		}
		if err := q.DeleteLabelsOfItems(ctx, workitemsdb.DeleteLabelsOfItemsParams{WorkspaceID: a.WorkspaceID, Column2: ids}); err != nil {
			return err
		}
		if err := q.DeleteMilestoneLinksOfItems(ctx, workitemsdb.DeleteMilestoneLinksOfItemsParams{WorkspaceID: a.WorkspaceID, Column2: ids}); err != nil {
			return err
		}
		if err := q.DeleteModuleLinksOfItems(ctx, workitemsdb.DeleteModuleLinksOfItemsParams{WorkspaceID: a.WorkspaceID, Column2: ids}); err != nil {
			return err
		}

		targetStates, err := q.ListProjectStates(ctx, workitemsdb.ListProjectStatesParams{WorkspaceID: a.WorkspaceID, ProjectID: dst.ID})
		if err != nil {
			return err
		}
		pick := func(group string) (uuid.UUID, string) {
			var first, def *workitemsdb.ListProjectStatesRow
			for i := range targetStates {
				st := &targetStates[i]
				if st.StateGroup == group {
					if first == nil {
						first = st
					}
					if st.IsDefault {
						def = st
					}
				}
			}
			switch {
			case def != nil:
				return def.ID, def.StateGroup
			case first != nil:
				return first.ID, first.StateGroup
			}
			for _, st := range targetStates {
				if st.IsDefault {
					return st.ID, st.StateGroup
				}
			}
			return uuid.Nil, ""
		}

		for _, w := range items {
			old, err := q.GetStateInProject(ctx, workitemsdb.GetStateInProjectParams{WorkspaceID: a.WorkspaceID, ProjectID: src.ID, ID: w.StateID})
			if err != nil {
				return err
			}
			state, group := pick(old.StateGroup)
			if state == uuid.Nil {
				return httpx.Validation("cannot move", map[string]string{"project": "the target project has no state to put the work item in"})
			}
			var completed pgtype.Timestamptz
			if group == "completed" {
				completed = w.CompletedAt
				if !completed.Valid {
					completed = pgtype.Timestamptz{Time: time.Now(), Valid: true}
				}
			}
			next, err := q.NextSequence(ctx, workitemsdb.NextSequenceParams{WorkspaceID: a.WorkspaceID, ID: dst.ID})
			if err != nil {
				return err
			}
			if err := q.MoveWorkItem(ctx, workitemsdb.MoveWorkItemParams{WorkspaceID: a.WorkspaceID, ID: w.ID, ProjectID: dst.ID, Sequence: next, StateID: state, CompletedAt: completed}); err != nil {
				return err
			}
			if err := q.InsertAlias(ctx, workitemsdb.InsertAliasParams{WorkspaceID: a.WorkspaceID, ProjectID: src.ID, Sequence: w.Sequence, WorkItemID: w.ID}); err != nil {
				return err
			}
		}

		for child, parent := range parents {
			if err := q.SetItemParent(ctx, workitemsdb.SetItemParentParams{WorkspaceID: a.WorkspaceID, ID: child, ParentID: uuid.NullUUID{UUID: parent, Valid: true}}); err != nil {
				return err
			}
		}
		for id, ns := range labelNames {
			for _, n := range ns {
				l, err := q.FindLabelByName(ctx, workitemsdb.FindLabelByNameParams{WorkspaceID: a.WorkspaceID, ProjectID: dst.ID, Lower: strings.TrimSpace(n)})
				if err == pgx.ErrNoRows {
					continue // a label the target does not have is dropped
				}
				if err != nil {
					return err
				}
				if err := q.AddLabelLink(ctx, workitemsdb.AddLabelLinkParams{WorkspaceID: a.WorkspaceID, ProjectID: dst.ID, WorkItemID: id, LabelID: l}); err != nil {
					return err
				}
			}
		}
		for _, w := range items {
			people, err := q.ListAssigneeIDs(ctx, workitemsdb.ListAssigneeIDsParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID})
			if err != nil {
				return err
			}
			for _, u := range people {
				ok, err := q.CanSeeProject(ctx, workitemsdb.CanSeeProjectParams{WorkspaceID: a.WorkspaceID, ProjectID: dst.ID, UserID: u})
				if err != nil {
					return err
				}
				if !ok {
					if err := q.RemoveAssignee(ctx, workitemsdb.RemoveAssigneeParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, UserID: u}); err != nil {
						return err
					}
				}
			}
		}

		moved := make([]Moved, 0, len(items))
		for _, w := range items {
			now, err := q.GetWorkItemByID(ctx, workitemsdb.GetWorkItemByIDParams{WorkspaceID: a.WorkspaceID, ID: w.ID})
			if err != nil {
				return err
			}
			as, err := s.assigneesOf(ctx, q, a.WorkspaceID, []workitemsdb.WorkItem{now})
			if err != nil {
				return err
			}
			v := out(now, dst.Identifier, as[now.ID])
			moved = append(moved, Moved{From: src.Identifier + "-" + itoa(w.Sequence), WorkItem: v})
			if w.ID == root.ID {
				result.WorkItem = v
			}
		}
		sort.SliceStable(moved, func(i, j int) bool { return moved[i].WorkItem.ID == root.ID && moved[j].WorkItem.ID != root.ID }) // the item asked for comes first
		result.Moved = moved
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.moved", map[string]any{"work_item_id": root.ID, "identifier": result.WorkItem.Identifier, "from": moved[0].From, "count": len(moved), "actor_id": a.UserID})
	})
	return result, err
}
