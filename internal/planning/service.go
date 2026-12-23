// Package planning owns cycles and modules: how work is grouped over time and by theme.
package planning

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/planning/planningdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
	List(ctx context.Context, a tenant.Actor, includeArchived bool) ([]projects.Project, error)
}

// EventSink records a domain event in the caller's transaction.
type EventSink interface {
	Emit(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, eventType string, payload any) error
}

// Service holds the planning use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
	Events   EventSink
	Now      func() time.Time
}

func (s *Service) today() time.Time {
	n := time.Now()
	if s.Now != nil {
		n = s.Now()
	}
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) emit(ctx context.Context, tx pgx.Tx, ws uuid.UUID, typ string, payload any) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.Emit(ctx, tx, ws, typ, payload)
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func parseDate(s string) (pgtype.Date, error) {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return pgtype.Date{}, err
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

func dateOut(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	s := d.Time.Format("2006-01-02")
	return &s
}

// need checks the actor's access and that the project has the feature on.
// A feature that is off answers like a validation failure, not a missing page.
func (s *Service) need(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref, feature string, act tenant.Action) (projects.Ref, error) {
	p, err := s.Projects.Authorize(ctx, q, a, ref, act)
	if err != nil {
		return p, err
	}
	if !p.Enabled(feature) {
		return p, httpx.Validation(feature+" is turned off for this project", map[string]string{"features": feature + " is off"})
	}
	return p, nil
}

func nameOK(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || len(n) > 120 {
		return "", httpx.Validation("invalid name", map[string]string{"name": "required, at most 120 characters"})
	}
	return n, nil
}

// ---- cycles ----

// Cycle is the API shape of a cycle.
type Cycle struct {
	ID          uuid.UUID      `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	StartDate   *string        `json:"start_date"`
	EndDate     *string        `json:"end_date"`
	Status      string         `json:"status"` // draft, upcoming, active, completed
	Progress    map[string]int `json:"progress,omitempty"`
}

func (s *Service) cycleOut(c planningdb.Cycle) Cycle {
	status := "draft"
	if c.StartDate.Valid {
		t := s.today()
		switch {
		case c.EndDate.Time.Before(t):
			status = "completed"
		case c.StartDate.Time.After(t):
			status = "upcoming"
		default:
			status = "active"
		}
	}
	return Cycle{ID: c.ID, Name: c.Name, Description: c.Description, StartDate: dateOut(c.StartDate), EndDate: dateOut(c.EndDate), Status: status}
}

// CycleInput holds what a person supplies. Dates come as a pair or not at all.
type CycleInput struct {
	Name        string
	Description string
	StartDate   *string
	EndDate     *string
}

func cycleDates(start, end *string) (pgtype.Date, pgtype.Date, error) {
	var sd, ed pgtype.Date
	f := map[string]string{}
	var err error
	if start != nil && *start != "" {
		if sd, err = parseDate(*start); err != nil {
			f["start_date"] = "use YYYY-MM-DD"
		}
	}
	if end != nil && *end != "" {
		if ed, err = parseDate(*end); err != nil {
			f["end_date"] = "use YYYY-MM-DD"
		}
	}
	if len(f) == 0 && sd.Valid != ed.Valid {
		f["end_date"] = "a cycle needs both dates or neither"
	}
	if len(f) == 0 && sd.Valid && sd.Time.After(ed.Time) {
		f["end_date"] = "must not be before the start date"
	}
	if len(f) > 0 {
		return sd, ed, httpx.Validation("invalid cycle", f)
	}
	return sd, ed, nil
}

// CreateCycle adds a cycle. It needs edit access and the cycles feature on.
func (s *Service) CreateCycle(ctx context.Context, a tenant.Actor, projectRef string, in CycleInput) (Cycle, error) {
	name, err := nameOK(in.Name)
	if err != nil {
		return Cycle{}, err
	}
	sd, ed, err := cycleDates(in.StartDate, in.EndDate)
	if err != nil {
		return Cycle{}, err
	}
	var out Cycle
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "cycles", tenant.Edit)
		if err != nil {
			return err
		}
		c, err := planningdb.New(tx).InsertCycle(ctx, planningdb.InsertCycleParams{
			ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Name: name, Description: in.Description,
			StartDate: sd, EndDate: ed, CreatedBy: a.UserID,
		})
		if err != nil {
			return err
		}
		out = s.cycleOut(c)
		return s.emit(ctx, tx, a.WorkspaceID, "cycle.created", map[string]any{"cycle_id": c.ID, "project_id": p.ID, "actor_id": a.UserID})
	})
	if isUnique(err) {
		return Cycle{}, httpx.Conflict("a cycle with this name exists", map[string]string{"name": "taken"})
	}
	return out, err
}

// ListCycles returns the project's cycles, earliest first, drafts on top.
func (s *Service) ListCycles(ctx context.Context, a tenant.Actor, projectRef string) ([]Cycle, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "cycles", tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := planningdb.New(s.Pool).ListCycles(ctx, planningdb.ListCyclesParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Cycle, 0, len(rows))
	for _, c := range rows {
		out = append(out, s.cycleOut(c))
	}
	return out, nil
}

// ListCyclesWithProgress is ListCycles with each cycle's progress by state group, counted for all of them at once.
func (s *Service) ListCyclesWithProgress(ctx context.Context, a tenant.Actor, projectRef string) ([]Cycle, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "cycles", tenant.View)
	if err != nil {
		return nil, err
	}
	q := planningdb.New(s.Pool)
	rows, err := q.ListCycles(ctx, planningdb.ListCyclesParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	prog, err := q.ProjectCycleProgress(ctx, planningdb.ProjectCycleProgressParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	by := map[uuid.UUID]map[string]int{}
	for _, r := range prog {
		if by[r.CycleID] == nil {
			by[r.CycleID] = map[string]int{}
		}
		by[r.CycleID][r.StateGroup] = int(r.N)
	}
	out := make([]Cycle, 0, len(rows))
	for _, c := range rows {
		cy := s.cycleOut(c)
		cy.Progress = by[c.ID]
		if cy.Progress == nil {
			cy.Progress = map[string]int{}
		}
		out = append(out, cy)
	}
	return out, nil
}

// GetCycle returns one cycle with its progress by state group.
func (s *Service) GetCycle(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) (Cycle, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "cycles", tenant.View)
	if err != nil {
		return Cycle{}, err
	}
	q := planningdb.New(s.Pool)
	c, err := q.GetCycle(ctx, planningdb.GetCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Cycle{}, httpx.NotFound()
	}
	if err != nil {
		return Cycle{}, err
	}
	out := s.cycleOut(c)
	rows, err := q.CycleProgress(ctx, planningdb.CycleProgressParams{WorkspaceID: a.WorkspaceID, CycleID: uuid.NullUUID{UUID: id, Valid: true}})
	if err != nil {
		return Cycle{}, err
	}
	out.Progress = map[string]int{}
	for _, r := range rows {
		out.Progress[r.StateGroup] = int(r.N)
	}
	return out, nil
}

// UpdateCycle renames a cycle or moves its dates. It needs edit access.
func (s *Service) UpdateCycle(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID, name, description *string, start, end httpx.Opt[string]) (Cycle, error) {
	var out Cycle
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "cycles", tenant.Edit)
		if err != nil {
			return err
		}
		q := planningdb.New(tx)
		cur, err := q.GetCycle(ctx, planningdb.GetCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		params := planningdb.UpdateCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}
		if name != nil {
			n, err := nameOK(*name)
			if err != nil {
				return err
			}
			params.Name = pgtype.Text{String: n, Valid: true}
		}
		if description != nil {
			params.Description = pgtype.Text{String: *description, Valid: true}
		}
		if start.Set || end.Set {
			sv, ev := dateOut(cur.StartDate), dateOut(cur.EndDate)
			if start.Set {
				sv = start.Value
			}
			if end.Set {
				ev = end.Value
			}
			sd, ed, err := cycleDates(sv, ev)
			if err != nil {
				return err
			}
			params.SetDates, params.StartDate, params.EndDate = true, sd, ed
		}
		c, err := q.UpdateCycle(ctx, params)
		if err != nil {
			return err
		}
		out = s.cycleOut(c)
		return s.emit(ctx, tx, a.WorkspaceID, "cycle.updated", map[string]any{"cycle_id": id, "actor_id": a.UserID})
	})
	if isUnique(err) {
		return Cycle{}, httpx.Conflict("a cycle with this name exists", map[string]string{"name": "taken"})
	}
	return out, err
}

// ArchiveCycle hides a cycle that is over. Its items stay in it.
func (s *Service) ArchiveCycle(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) error {
	p, err := s.need(ctx, s.Pool, a, projectRef, "cycles", tenant.Admin)
	if err != nil {
		return err
	}
	q := planningdb.New(s.Pool)
	c, err := q.GetCycle(ctx, planningdb.GetCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	}
	if err != nil {
		return err
	}
	if s.cycleOut(c).Status != "completed" {
		return httpx.Validation("only a completed cycle can be archived", map[string]string{"status": "not completed"})
	}
	return q.ArchiveCycle(ctx, planningdb.ArchiveCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
}

// SetItemCycle puts a work item in a cycle, or takes it out when cycleID is nil.
func (s *Service) SetItemCycle(ctx context.Context, a tenant.Actor, projectRef string, seq int32, cycleID *uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "cycles", tenant.Edit)
		if err != nil {
			return err
		}
		q := planningdb.New(tx)
		item, err := q.GetItem(ctx, planningdb.GetItemParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Sequence: seq})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		var cid uuid.NullUUID
		var newName string
		if cycleID != nil {
			c, err := q.GetCycle(ctx, planningdb.GetCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: *cycleID})
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.Validation("invalid cycle", map[string]string{"cycle_id": "not a cycle of this project"})
			} else if err != nil {
				return err
			}
			cid = uuid.NullUUID{UUID: *cycleID, Valid: true}
			newName = c.Name
		}
		var oldName string
		var oldID uuid.NullUUID
		if err := tx.QueryRow(ctx, `SELECT w.cycle_id, COALESCE(c.name, '') FROM work_items w LEFT JOIN cycles c ON c.id = w.cycle_id WHERE w.workspace_id = $1 AND w.id = $2`, a.WorkspaceID, item.ID).Scan(&oldID, &oldName); err != nil {
			return err
		}
		if oldID != cid {
			if _, err := tx.Exec(ctx, `INSERT INTO work_item_activity (id, workspace_id, work_item_id, actor_id, field, old_value, new_value) VALUES ($1, $2, $3, $4, 'cycle', $5, $6)`, uuid.New(), a.WorkspaceID, item.ID, a.UserID, oldName, newName); err != nil {
				return err
			}
		}
		if err := q.SetItemCycle(ctx, planningdb.SetItemCycleParams{WorkspaceID: a.WorkspaceID, ID: item.ID, CycleID: cid}); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": item.ID, "actor_id": a.UserID, "cycle_id": cycleID})
	})
}

// ---- modules ----

// Module is the API shape of a module.
type Module struct {
	ID          uuid.UUID      `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Status      string         `json:"status"`
	Progress    map[string]int `json:"progress,omitempty"`
}

var moduleStatuses = map[string]bool{"backlog": true, "planned": true, "in_progress": true, "paused": true, "completed": true, "cancelled": true}

func moduleOut(m planningdb.Module) Module {
	return Module{ID: m.ID, Name: m.Name, Description: m.Description, Status: m.Status}
}

// CreateModule adds a module. It needs edit access and the modules feature on.
func (s *Service) CreateModule(ctx context.Context, a tenant.Actor, projectRef, name, description, status string) (Module, error) {
	name, err := nameOK(name)
	if err != nil {
		return Module{}, err
	}
	if status == "" {
		status = "backlog"
	}
	if !moduleStatuses[status] {
		return Module{}, httpx.Validation("invalid module", map[string]string{"status": "backlog, planned, in_progress, paused, completed or cancelled"})
	}
	var out Module
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "modules", tenant.Edit)
		if err != nil {
			return err
		}
		m, err := planningdb.New(tx).InsertModule(ctx, planningdb.InsertModuleParams{
			ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Name: name, Description: description, Status: status, CreatedBy: a.UserID,
		})
		if err != nil {
			return err
		}
		out = moduleOut(m)
		return s.emit(ctx, tx, a.WorkspaceID, "module.created", map[string]any{"module_id": m.ID, "project_id": p.ID, "actor_id": a.UserID})
	})
	if isUnique(err) {
		return Module{}, httpx.Conflict("a module with this name exists", map[string]string{"name": "taken"})
	}
	return out, err
}

// ListModules returns the project's modules by name.
func (s *Service) ListModules(ctx context.Context, a tenant.Actor, projectRef string) ([]Module, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "modules", tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := planningdb.New(s.Pool).ListModules(ctx, planningdb.ListModulesParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Module, 0, len(rows))
	for _, m := range rows {
		out = append(out, moduleOut(m))
	}
	return out, nil
}

// ListModulesWithProgress is ListModules with each module's progress by state group, counted for all of them at once.
func (s *Service) ListModulesWithProgress(ctx context.Context, a tenant.Actor, projectRef string) ([]Module, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "modules", tenant.View)
	if err != nil {
		return nil, err
	}
	q := planningdb.New(s.Pool)
	rows, err := q.ListModules(ctx, planningdb.ListModulesParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	prog, err := q.ProjectModuleProgress(ctx, planningdb.ProjectModuleProgressParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	by := map[uuid.UUID]map[string]int{}
	for _, r := range prog {
		if by[r.ModuleID] == nil {
			by[r.ModuleID] = map[string]int{}
		}
		by[r.ModuleID][r.StateGroup] = int(r.N)
	}
	out := make([]Module, 0, len(rows))
	for _, m := range rows {
		mo := moduleOut(m)
		mo.Progress = by[m.ID]
		if mo.Progress == nil {
			mo.Progress = map[string]int{}
		}
		out = append(out, mo)
	}
	return out, nil
}

// GetModule returns one module with its progress by state group.
func (s *Service) GetModule(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) (Module, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "modules", tenant.View)
	if err != nil {
		return Module{}, err
	}
	q := planningdb.New(s.Pool)
	m, err := q.GetModule(ctx, planningdb.GetModuleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Module{}, httpx.NotFound()
	}
	if err != nil {
		return Module{}, err
	}
	out := moduleOut(m)
	rows, err := q.ModuleProgress(ctx, planningdb.ModuleProgressParams{WorkspaceID: a.WorkspaceID, ModuleID: id})
	if err != nil {
		return Module{}, err
	}
	out.Progress = map[string]int{}
	for _, r := range rows {
		out.Progress[r.StateGroup] = int(r.N)
	}
	return out, nil
}

// UpdateModule renames a module or changes its status. It needs edit access.
func (s *Service) UpdateModule(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID, name, description, status *string) (Module, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "modules", tenant.Edit)
	if err != nil {
		return Module{}, err
	}
	params := planningdb.UpdateModuleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}
	if name != nil {
		n, err := nameOK(*name)
		if err != nil {
			return Module{}, err
		}
		params.Name = pgtype.Text{String: n, Valid: true}
	}
	if description != nil {
		params.Description = pgtype.Text{String: *description, Valid: true}
	}
	if status != nil {
		if !moduleStatuses[*status] {
			return Module{}, httpx.Validation("invalid module", map[string]string{"status": "backlog, planned, in_progress, paused, completed or cancelled"})
		}
		params.Status = pgtype.Text{String: *status, Valid: true}
	}
	m, err := planningdb.New(s.Pool).UpdateModule(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return Module{}, httpx.NotFound()
	}
	if isUnique(err) {
		return Module{}, httpx.Conflict("a module with this name exists", map[string]string{"name": "taken"})
	}
	return moduleOut(m), err
}

// DeleteModule removes a module. Its work items are never deleted. It needs project admin.
func (s *Service) DeleteModule(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) error {
	p, err := s.need(ctx, s.Pool, a, projectRef, "modules", tenant.Admin)
	if err != nil {
		return err
	}
	q := planningdb.New(s.Pool)
	if _, err := q.GetModule(ctx, planningdb.GetModuleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	} else if err != nil {
		return err
	}
	return q.DeleteModule(ctx, planningdb.DeleteModuleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
}

// SetModuleItem adds a work item to a module or removes it.
func (s *Service) SetModuleItem(ctx context.Context, a tenant.Actor, projectRef string, moduleID uuid.UUID, seq int32, add bool) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "modules", tenant.Edit)
		if err != nil {
			return err
		}
		q := planningdb.New(tx)
		if _, err := q.GetModule(ctx, planningdb.GetModuleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: moduleID}); errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		} else if err != nil {
			return err
		}
		item, err := q.GetItem(ctx, planningdb.GetItemParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Sequence: seq})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		if add {
			return q.AddModuleItem(ctx, planningdb.AddModuleItemParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ModuleID: moduleID, WorkItemID: item.ID})
		}
		n, err := q.RemoveModuleItem(ctx, planningdb.RemoveModuleItemParams{ModuleID: moduleID, WorkItemID: item.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		return nil
	})
}

// SetItemModules makes the given modules the modules of a work item: it joins the ones it was not in and leaves
// the ones that are not listed. Every module must belong to the project, and nothing changes if one does not.
func (s *Service) SetItemModules(ctx context.Context, a tenant.Actor, projectRef string, seq int32, moduleIDs []uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "modules", tenant.Edit)
		if err != nil {
			return err
		}
		q := planningdb.New(tx)
		item, err := q.GetItem(ctx, planningdb.GetItemParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Sequence: seq})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		want := map[uuid.UUID]bool{}
		for _, id := range moduleIDs {
			if _, err := q.GetModule(ctx, planningdb.GetModuleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
				return httpx.Validation("invalid modules", map[string]string{"modules": "not a module of this project"})
			} else if err != nil {
				return err
			}
			want[id] = true
		}
		have, err := q.ListItemModuleIDs(ctx, item.ID)
		if err != nil {
			return err
		}
		for _, id := range have {
			if want[id] {
				delete(want, id)
				continue
			}
			if _, err := q.RemoveModuleItem(ctx, planningdb.RemoveModuleItemParams{ModuleID: id, WorkItemID: item.ID}); err != nil {
				return err
			}
		}
		for id := range want {
			if err := q.AddModuleItem(ctx, planningdb.AddModuleItemParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ModuleID: id, WorkItemID: item.ID}); err != nil {
				return err
			}
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": item.ID, "actor_id": a.UserID, "modules": moduleIDs})
	})
}

// CreateCycles makes count back-to-back cycles named "<prefix> 1", "<prefix> 2" and so on, all or
// nothing: one taken name or one bad value and none is created.
func (s *Service) CreateCycles(ctx context.Context, a tenant.Actor, projectRef, prefix, firstStart string, lengthDays, count int) ([]Cycle, error) {
	f := map[string]string{}
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || len(prefix) > 100 {
		f["name_prefix"] = "required, at most 100 characters"
	}
	start, err := time.Parse("2006-01-02", firstStart)
	if err != nil {
		f["first_start_date"] = "use YYYY-MM-DD"
	}
	if lengthDays < 1 || lengthDays > 90 {
		f["length_days"] = "1 to 90"
	}
	if count < 1 || count > 52 {
		f["count"] = "1 to 52"
	}
	if len(f) > 0 {
		return nil, httpx.Validation("invalid cycles", f)
	}
	var out []Cycle
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "cycles", tenant.Edit)
		if err != nil {
			return err
		}
		q := planningdb.New(tx)
		for i := 0; i < count; i++ {
			from := start.AddDate(0, 0, i*lengthDays)
			to := from.AddDate(0, 0, lengthDays-1)
			c, err := q.InsertCycle(ctx, planningdb.InsertCycleParams{
				ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Name: fmt.Sprintf("%s %d", prefix, i+1),
				StartDate: pgtype.Date{Time: from, Valid: true}, EndDate: pgtype.Date{Time: to, Valid: true}, CreatedBy: a.UserID,
			})
			if err != nil {
				return err
			}
			out = append(out, s.cycleOut(c))
		}
		return s.emit(ctx, tx, a.WorkspaceID, "cycle.created", map[string]any{"project_id": p.ID, "actor_id": a.UserID, "count": count})
	})
	if isUnique(err) {
		return nil, httpx.Conflict("a cycle with one of these names exists", map[string]string{"name_prefix": "a name is taken"})
	}
	return out, err
}

// Report is how a cycle is going: its scope by state group and the success in percent
// (completed work plus a quarter of the started work, over the scope).
type Report struct {
	Cycle   Cycle          `json:"cycle"`
	Scope   int            `json:"scope"`
	Groups  map[string]int `json:"groups"`
	Success float64        `json:"success_percent"`
}

// CycleReport reports on a cycle by id or name, or on the current one (the one that spans today,
// else the next to start) when ref is empty.
func (s *Service) CycleReport(ctx context.Context, a tenant.Actor, projectRef, ref string) (Report, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "cycles", tenant.View)
	if err != nil {
		return Report{}, err
	}
	q := planningdb.New(s.Pool)
	var c planningdb.Cycle
	if ref == "" {
		c, err = q.CurrentCycle(ctx, planningdb.CurrentCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	} else {
		var all []planningdb.Cycle
		all, err = q.ListCycles(ctx, planningdb.ListCyclesParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
		err2 := pgx.ErrNoRows
		for _, x := range all {
			if x.ID.String() == ref || strings.EqualFold(x.Name, ref) {
				c, err2 = x, nil
			}
		}
		if err == nil {
			err = err2
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, httpx.NotFound()
	}
	if err != nil {
		return Report{}, err
	}
	rows, err := q.CycleScope(ctx, planningdb.CycleScopeParams{WorkspaceID: a.WorkspaceID, CycleID: uuid.NullUUID{UUID: c.ID, Valid: true}})
	if err != nil {
		return Report{}, err
	}
	r := Report{Cycle: s.cycleOut(c), Groups: map[string]int{}}
	for _, x := range rows {
		r.Groups[x.StateGroup] = int(x.N)
		r.Scope += int(x.N)
	}
	if r.Scope > 0 {
		r.Success = float64(int((float64(r.Groups["completed"])+0.25*float64(r.Groups["started"]))/float64(r.Scope)*1000+0.5)) / 10
	}
	return r, nil
}

// parseOptionalDate reads a date that may be left out; ok is false only for a value that is not a date.
func parseOptionalDate(s string) (pgtype.Date, bool) {
	if strings.TrimSpace(s) == "" {
		return pgtype.Date{}, true
	}
	d, err := parseDate(strings.TrimSpace(s))
	return d, err == nil
}

func dateText(d pgtype.Date) *string {
	if !d.Valid {
		return nil
	}
	t := d.Time.Format("2006-01-02")
	return &t
}
