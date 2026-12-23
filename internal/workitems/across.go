package workitems

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// AcrossFilters narrow the work items listed across projects. Empty means no limit.
type AcrossFilters struct {
	StateGroup string // backlog, unstarted, started, completed or cancelled
	Priority   string
	Assignee   string // "me" or a person's id
	Project    string // a project code
	Q          string // part of a title
}

// AcrossItem is a work item with where it lives and who has it.
type AcrossItem struct {
	MyWorkItem
	AssigneeIDs []uuid.UUID `json:"assignee_ids"`
}

var stateGroupNames = map[string]bool{"backlog": true, "unstarted": true, "started": true, "completed": true, "cancelled": true}

// ListAcross returns work items of every project the actor can see, newest change first, at most 200.
func (s *Service) ListAcross(ctx context.Context, a tenant.Actor, f AcrossFilters) ([]AcrossItem, error) {
	bad := map[string]string{}
	if f.StateGroup != "" && !stateGroupNames[f.StateGroup] {
		bad["state_group"] = "backlog, unstarted, started, completed or cancelled"
	}
	if f.Priority != "" && !priorities[f.Priority] {
		bad["priority"] = "urgent, high, medium, low or none"
	}
	var who uuid.NullUUID
	switch {
	case f.Assignee == "":
	case f.Assignee == "me":
		who = uuid.NullUUID{UUID: a.UserID, Valid: true}
	default:
		id, err := uuid.Parse(f.Assignee)
		if err != nil {
			bad["assignee"] = "me or a person's id"
		}
		who = uuid.NullUUID{UUID: id, Valid: err == nil}
	}
	if len(f.Q) > 200 {
		bad["q"] = "at most 200 characters"
	}
	if len(bad) > 0 {
		return nil, httpx.Validation("invalid filters", bad)
	}
	visible, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(visible))
	for _, p := range visible {
		ids = append(ids, p.ID)
	}
	rows, err := workitemsdb.New(s.Pool).ListAcross(ctx, workitemsdb.ListAcrossParams{
		WorkspaceID: a.WorkspaceID, ProjectIds: ids, StateGroup: f.StateGroup, Priority: f.Priority,
		Project: strings.TrimSpace(f.Project), Assignee: who, Q: f.Q,
	})
	if err != nil {
		return nil, err
	}
	out := make([]AcrossItem, 0, len(rows))
	for _, r := range rows {
		var due *string
		if r.DueDate.Valid {
			d := r.DueDate.Time.Format("2006-01-02")
			due = &d
		}
		as := r.AssigneeIds
		if as == nil {
			as = []uuid.UUID{}
		}
		out = append(out, AcrossItem{MyWorkItem{Identifier: r.Project + "-" + itoa(r.Sequence), Sequence: r.Sequence, Title: r.Title, Priority: r.Priority, DueDate: due, State: r.State, StateGroup: r.StateGroup, Project: r.Project, ProjectName: r.ProjectName, ProjectID: r.ProjectID}, as})
	}
	return out, nil
}
