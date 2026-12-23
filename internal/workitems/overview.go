package workitems

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// OverviewState is how many work items sit in one state.
type OverviewState struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	StateGroup string    `json:"state_group"`
	Color      string    `json:"color"`
	Items      int       `json:"items"`
}

// OverviewPerson is how many open work items a person has.
type OverviewPerson struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
	Open   int       `json:"open"`
}

// Overview is the numbers of a project at a glance. Archived items count nowhere; "open" means not completed and not
// cancelled.
type Overview struct {
	Open       int              `json:"open"`
	Done       int              `json:"done"`
	Overdue    int              `json:"overdue"`
	DueSoon    int              `json:"due_soon"` // due today or in the next six days
	Unassigned int              `json:"unassigned"`
	States     []OverviewState  `json:"states"`
	Priorities map[string]int   `json:"priorities"` // open items per priority, every priority present
	People     []OverviewPerson `json:"people"`     // the ten with the most open items
	// Points of the work, when the project estimates; nil while estimates are off.
	Estimate *OverviewEstimate `json:"estimate"`
}

// OverviewEstimate adds up the sizes of a project's work items.
type OverviewEstimate struct {
	Kind       string `json:"kind"`
	OpenPoints int    `json:"open_points"`
	DonePoints int    `json:"done_points"`
	Unsized    int    `json:"unsized"` // open items with no size
}

// Overview returns the project's numbers. Anyone who can see the project may read them.
func (s *Service) Overview(ctx context.Context, a tenant.Actor, projectRef string) (Overview, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return Overview{}, err
	}
	q := workitemsdb.New(s.Pool)
	out := Overview{States: []OverviewState{}, People: []OverviewPerson{}, Priorities: map[string]int{}}
	for p := range priorities {
		out.Priorities[p] = 0
	}
	states, err := q.OverviewStates(ctx, workitemsdb.OverviewStatesParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return out, err
	}
	for _, r := range states {
		out.States = append(out.States, OverviewState{r.ID, r.Name, r.StateGroup, r.Color, int(r.Items)})
	}
	pr, err := q.OverviewPriorities(ctx, workitemsdb.OverviewPrioritiesParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return out, err
	}
	for _, r := range pr {
		out.Priorities[r.Priority] = int(r.Items)
	}
	d, err := q.OverviewDates(ctx, workitemsdb.OverviewDatesParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return out, err
	}
	out.Open, out.Done, out.Overdue, out.DueSoon, out.Unassigned = int(d.Open), int(d.Done), int(d.Overdue), int(d.DueSoon), int(d.Unassigned)
	people, err := q.OverviewPeople(ctx, workitemsdb.OverviewPeopleParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return out, err
	}
	for _, r := range people {
		out.People = append(out.People, OverviewPerson{r.ID, r.Label, int(r.Open)})
	}
	if kind, err := q.ProjectEstimate(ctx, workitemsdb.ProjectEstimateParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID}); err == nil {
		e, err := q.OverviewEstimate(ctx, workitemsdb.OverviewEstimateParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
		if err != nil {
			return out, err
		}
		out.Estimate = &OverviewEstimate{Kind: kind, OpenPoints: int(e.Open), DonePoints: int(e.Done), Unsized: int(e.Unsized)}
	} else if err != pgx.ErrNoRows {
		return out, err
	}
	return out, nil
}
