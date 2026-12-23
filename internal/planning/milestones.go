package planning

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/planning/planningdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// MaxMilestoneItems is how many work items one create call may put into a milestone.
const MaxMilestoneItems = 200

// Progress is how far a milestone is: shares of the work items that were not cancelled.
type Progress struct {
	Items     int     `json:"items"`
	Completed float64 `json:"completed"`
	Started   float64 `json:"started"`
}

// Milestone is the API shape of a milestone.
type Milestone struct {
	ID          uuid.UUID   `json:"id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	TargetDate  *string     `json:"target_date"`
	Position    int32       `json:"position"`
	Progress    Progress    `json:"progress"`
	WorkItemIDs []uuid.UUID `json:"work_item_ids"`
	WorkItems   []string    `json:"work_items"` // identifiers such as ALUR-12
	// Next marks the first milestone of its list that is not finished. A milestone with no work item is not finished.
	Next bool `json:"next"`
}

// MilestoneGroup is the milestones of the project itself (Module nil) or of one module.
type MilestoneGroup struct {
	Module     *ModuleRef  `json:"module"`
	Milestones []Milestone `json:"milestones"`
}

// ModuleRef names a module.
type ModuleRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func (s *Service) moduleByRef(ctx context.Context, q *planningdb.Queries, a tenant.Actor, project uuid.UUID, ref string) (*ModuleRef, error) {
	m, err := q.FindModuleByNameOrID(ctx, planningdb.FindModuleByNameOrIDParams{WorkspaceID: a.WorkspaceID, ProjectID: project, Ref: strings.TrimSpace(ref)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.Validation("no such module", map[string]string{"module": "not a module of this project"})
	}
	if err != nil {
		return nil, err
	}
	return &ModuleRef{ID: m.ID, Name: m.Name}, nil
}

// CreateMilestone adds a milestone at the end of the project's own milestones, or of a module's when module is
// set, and puts the given work items (identifiers of this project) into it; for a module milestone they join
// the module too. A bad item, or more than MaxMilestoneItems, fails and creates nothing.
func (s *Service) CreateMilestone(ctx context.Context, a tenant.Actor, projectRef, moduleRef, name, description, target string, items []string) (Milestone, error) {
	name, err := nameOK(name)
	if err != nil {
		return Milestone{}, err
	}
	fields := map[string]string{}
	td, tdOK := parseOptionalDate(target)
	if !tdOK {
		fields["target_date"] = "use YYYY-MM-DD"
	}
	if items != nil && (len(items) < 1 || len(items) > MaxMilestoneItems) {
		fields["work_items"] = fmt.Sprintf("1 to %d work items", MaxMilestoneItems)
	}
	if len(fields) > 0 {
		return Milestone{}, httpx.Validation("invalid milestone", fields)
	}
	var out Milestone
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "milestones", tenant.Edit)
		if err != nil {
			return err
		}
		q := planningdb.New(tx)
		var module uuid.NullUUID
		if strings.TrimSpace(moduleRef) != "" {
			if !p.Enabled("modules") {
				return httpx.Validation("modules is turned off for this project", map[string]string{"features": "modules is off"})
			}
			m, err := s.moduleByRef(ctx, q, a, p.ID, moduleRef)
			if err != nil {
				return err
			}
			module = uuid.NullUUID{UUID: m.ID, Valid: true}
		}
		// Every identifier must be an item of this project, or nothing is created.
		var seqs []int32
		for _, key := range items {
			i := strings.LastIndexByte(key, '-')
			n, perr := strconv.ParseInt(strings.TrimSpace(key[i+1:]), 10, 32)
			if i < 1 || perr != nil || n < 1 || !strings.EqualFold(key[:i], p.Identifier) {
				return httpx.Validation("invalid work item", map[string]string{"work_items": key + " is not a work item of this project"})
			}
			seqs = append(seqs, int32(n)) // #nosec G115 -- parsed with bitSize 32
		}
		found := map[int32]uuid.UUID{}
		if len(seqs) > 0 {
			rows, err := q.ItemsBySequence(ctx, planningdb.ItemsBySequenceParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Sequences: seqs})
			if err != nil {
				return err
			}
			for _, r := range rows {
				found[r.Sequence] = r.ID
			}
			for i, n := range seqs {
				if _, ok := found[n]; !ok {
					return httpx.Validation("invalid work item", map[string]string{"work_items": items[i] + " does not exist"})
				}
			}
		}
		pos, err := q.NextMilestonePosition(ctx, planningdb.NextMilestonePositionParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Module: module})
		if err != nil {
			return err
		}
		m, err := q.InsertMilestone(ctx, planningdb.InsertMilestoneParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ModuleID: module, Name: name, Description: description, TargetDate: td, Position: pos, CreatedBy: a.UserID})
		if err != nil {
			return err
		}
		out = Milestone{ID: m.ID, Name: m.Name, Description: m.Description, TargetDate: dateText(m.TargetDate), Position: m.Position, WorkItemIDs: []uuid.UUID{}, WorkItems: []string{}}
		for _, n := range seqs {
			id := found[n]
			if err := q.InsertMilestoneItem(ctx, planningdb.InsertMilestoneItemParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, MilestoneID: m.ID, ModuleID: module, WorkItemID: id}); err != nil {
				return err
			}
			if module.Valid {
				if err := q.AddModuleItem(ctx, planningdb.AddModuleItemParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ModuleID: module.UUID, WorkItemID: id}); err != nil {
					return err
				}
			}
			out.WorkItemIDs = append(out.WorkItemIDs, id)
			out.WorkItems = append(out.WorkItems, p.Identifier+"-"+strconv.Itoa(int(n)))
		}
		out.Progress = Progress{Items: 0}
		return s.emit(ctx, tx, a.WorkspaceID, "milestone.created", map[string]any{"milestone_id": m.ID, "project_id": p.ID, "actor_id": a.UserID})
	})
	if isUnique(err) {
		// the name, or a work item that already has a milestone in this scope
		return Milestone{}, httpx.Conflict("a milestone with this name exists, or a work item already has a milestone here", map[string]string{"name": "taken"})
	}
	return out, err
}

// ListMilestones returns the milestones of one module in order, or, without a module, of the project itself and then of
// every module, grouped. It needs view access.
func (s *Service) ListMilestones(ctx context.Context, a tenant.Actor, projectRef, moduleRef string) ([]MilestoneGroup, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "milestones", tenant.View)
	if err != nil {
		return nil, err
	}
	q := planningdb.New(s.Pool)
	var only uuid.NullUUID
	if strings.TrimSpace(moduleRef) != "" {
		m, err := s.moduleByRef(ctx, q, a, p.ID, moduleRef)
		if err != nil {
			return nil, err
		}
		only = uuid.NullUUID{UUID: m.ID, Valid: true}
	}
	rows, err := q.ListMilestoneRows(ctx, planningdb.ListMilestoneRowsParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Module: only})
	if err != nil {
		return nil, err
	}
	items, err := q.MilestoneItemRows(ctx, planningdb.MilestoneItemRowsParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	type tally struct {
		ids                                []uuid.UUID
		keys                               []string
		total, completed, started, dropped int
	}
	by := map[uuid.UUID]*tally{}
	for _, it := range items {
		t := by[it.MilestoneID]
		if t == nil {
			t = &tally{}
			by[it.MilestoneID] = t
		}
		t.ids = append(t.ids, it.WorkItemID)
		t.keys = append(t.keys, p.Identifier+"-"+strconv.Itoa(int(it.Sequence)))
		switch it.StateGroup {
		case "cancelled":
			t.dropped++
		case "completed":
			t.total++
			t.completed++
		case "started":
			t.total++
			t.started++
		default:
			t.total++
		}
	}
	var out []MilestoneGroup
	idx := map[uuid.UUID]int{}
	nextSeen := map[uuid.UUID]bool{}
	for _, r := range rows {
		gk := r.ModuleID.UUID // the zero value stands for the project itself
		gi, ok := idx[gk]
		if !ok {
			g := MilestoneGroup{Milestones: []Milestone{}}
			if r.ModuleID.Valid {
				g.Module = &ModuleRef{ID: r.ModuleID.UUID, Name: r.ModuleName.String}
			}
			out = append(out, g)
			gi = len(out) - 1
			idx[gk] = gi
		}
		t := by[r.ID]
		if t == nil {
			t = &tally{}
		}
		m := Milestone{ID: r.ID, Name: r.Name, Description: r.Description, TargetDate: dateText(r.TargetDate), Position: r.Position, WorkItemIDs: t.ids, WorkItems: t.keys}
		if m.WorkItemIDs == nil {
			m.WorkItemIDs, m.WorkItems = []uuid.UUID{}, []string{}
		}
		m.Progress.Items = t.total
		if t.total > 0 {
			m.Progress.Completed = float64(t.completed) / float64(t.total)
			m.Progress.Started = float64(t.started) / float64(t.total)
		}
		if !nextSeen[gk] && !(t.total > 0 && t.completed == t.total) {
			m.Next, nextSeen[gk] = true, true
		}
		out[gi].Milestones = append(out[gi].Milestones, m)
	}
	if out == nil {
		out = []MilestoneGroup{}
	}
	return out, nil
}
