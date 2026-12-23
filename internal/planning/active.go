package planning

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/planning/planningdb"
	"alur.work/v2/internal/tenant"
)

// ActiveCycle is a cycle that is running today, with the project it belongs to.
type ActiveCycle struct {
	Cycle
	Project     string    `json:"project"` // the project code
	ProjectName string    `json:"project_name"`
	ProjectID   uuid.UUID `json:"project_id"`
}

// ActiveCycles returns the cycles that span today in every project the caller may see and that has cycles on: the one
// ending soonest first. Their progress counts the work items by state group.
func (s *Service) ActiveCycles(ctx context.Context, a tenant.Actor) ([]ActiveCycle, error) {
	ps, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]int{}
	ids := make([]uuid.UUID, 0, len(ps))
	for i, p := range ps {
		var f map[string]bool
		if json.Unmarshal(p.Features, &f) == nil && f["cycles"] {
			byID[p.ID] = i
			ids = append(ids, p.ID)
		}
	}
	out := []ActiveCycle{}
	if len(ids) == 0 {
		return out, nil
	}
	q := planningdb.New(s.Pool)
	rows, err := q.ActiveCycles(ctx, planningdb.ActiveCyclesParams{WorkspaceID: a.WorkspaceID, ProjectIds: ids, Today: pgtype.Date{Time: s.today(), Valid: true}})
	if err != nil {
		return nil, err
	}
	cycleIDs := make([]uuid.UUID, 0, len(rows))
	for _, c := range rows {
		cycleIDs = append(cycleIDs, c.ID)
	}
	pr := map[uuid.UUID]map[string]int{}
	if len(cycleIDs) > 0 {
		prog, err := q.CyclesProgress(ctx, planningdb.CyclesProgressParams{WorkspaceID: a.WorkspaceID, CycleIds: cycleIDs})
		if err != nil {
			return nil, err
		}
		for _, r := range prog {
			if pr[r.CycleID.UUID] == nil {
				pr[r.CycleID.UUID] = map[string]int{}
			}
			pr[r.CycleID.UUID][r.StateGroup] = int(r.N)
		}
	}
	for _, c := range rows {
		p := ps[byID[c.ProjectID]]
		cy := s.cycleOut(c)
		cy.Progress = pr[c.ID]
		if cy.Progress == nil {
			cy.Progress = map[string]int{}
		}
		out = append(out, ActiveCycle{cy, p.Identifier, p.Name, p.ID})
	}
	return out, nil
}
