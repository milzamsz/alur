package workitems

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// Snapshot is a work item as a proposal sees it: what a change would be compared with, and the time it last changed,
// which tells whether it has moved on since the proposal was made.
type Snapshot struct {
	ID          uuid.UUID
	ProjectID   uuid.UUID
	Project     string // the project code
	Sequence    int32
	Identifier  string
	Title       string
	Description string
	Priority    string
	State       string
	Labels      []string // names, sorted
	UpdatedAt   time.Time
	Archived    bool
}

// SnapshotTx reads a work item by identifier (the caller's transaction or any connection), for someone who may edit it.
// lock holds the row until the transaction ends. An item that is gone looks absent.
func (s *Service) SnapshotTx(ctx context.Context, tx workitemsdb.DBTX, a tenant.Actor, key string, lock bool) (Snapshot, error) {
	code, seq, ok := ParseKey(key)
	if !ok {
		return Snapshot{}, httpx.Validation("invalid work item", map[string]string{"work_item": "use an identifier such as ALUR-12"})
	}
	ref, w, err := s.locate(ctx, tx, a, code, seq, tenant.Edit, lock)
	if err != nil {
		return Snapshot{}, err
	}
	q := workitemsdb.New(tx)
	out := Snapshot{
		ID: w.ID, ProjectID: w.ProjectID, Project: ref.Identifier, Sequence: w.Sequence, Identifier: ref.Identifier + "-" + itoa(w.Sequence),
		Title: w.Title, Description: w.Description, Priority: w.Priority, UpdatedAt: w.UpdatedAt, Archived: w.ArchivedAt.Valid,
		Labels: []string{},
	}
	out.State, _ = q.StateName(ctx, workitemsdb.StateNameParams{WorkspaceID: a.WorkspaceID, ID: w.StateID})
	rows, err := q.ListItemLabels(ctx, workitemsdb.ListItemLabelsParams{WorkspaceID: a.WorkspaceID, Column2: []uuid.UUID{w.ID}})
	if err != nil {
		return Snapshot{}, err
	}
	for _, r := range rows {
		if l, err := q.GetLabel(ctx, workitemsdb.GetLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: w.ProjectID, ID: r.LabelID}); err == nil {
			out.Labels = append(out.Labels, l.Name)
		}
	}
	sort.Strings(out.Labels)
	return out, nil
}

// ItemLabelIDsTx lists the label ids of a work item on the caller's transaction.
func (s *Service) ItemLabelIDsTx(ctx context.Context, tx workitemsdb.DBTX, a tenant.Actor, item uuid.UUID) ([]uuid.UUID, error) {
	rows, err := workitemsdb.New(tx).ListItemLabels(ctx, workitemsdb.ListItemLabelsParams{WorkspaceID: a.WorkspaceID, Column2: []uuid.UUID{item}})
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.LabelID)
	}
	return out, nil
}
