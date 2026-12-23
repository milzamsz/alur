package planning

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/planning/planningdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

var healths = map[string]bool{"on_track": true, "at_risk": true, "off_track": true}

// Update is a status update on a module.
type Update struct {
	ID        uuid.UUID `json:"id"`
	Module    ModuleRef `json:"module"`
	Project   string    `json:"project"` // identifier, such as ALUR
	AuthorID  uuid.UUID `json:"author_id"`
	Health    string    `json:"health"`
	Body      string    `json:"body"`
	Progress  *int      `json:"progress"` // percent; only when it moved more than 2 points since the update before
	CreatedAt time.Time `json:"created_at"`
}

// moduleProgress is the percentage of the module's work items that are completed, among those not cancelled.
func moduleProgress(ctx context.Context, q *planningdb.Queries, ws, module uuid.UUID) (int, error) {
	rows, err := q.ModuleProgress(ctx, planningdb.ModuleProgressParams{WorkspaceID: ws, ModuleID: module})
	if err != nil {
		return 0, err
	}
	total, done := 0, 0
	for _, r := range rows {
		if r.StateGroup == "cancelled" {
			continue
		}
		total += int(r.N)
		if r.StateGroup == "completed" {
			done += int(r.N)
		}
	}
	if total == 0 {
		return 0, nil
	}
	return int(math.Round(100 * float64(done) / float64(total))), nil
}

// progressShown says whether an update shows its progress: the first one does, later ones only when the progress
// moved more than 2 points, up or down, since the update before.
func progressShown(before *int, now int) bool {
	if before == nil {
		return true
	}
	d := *before - now
	return d > 2 || d < -2
}

// PostModuleUpdate records how a module is going. It needs edit access to the project and the modules feature.
// The progress is stored with it and shown when it moved more than 2 points since the update before (always for the first).
func (s *Service) PostModuleUpdate(ctx context.Context, a tenant.Actor, projectRef, moduleRef, health, body string) (Update, error) {
	fields := map[string]string{}
	if !healths[health] {
		fields["health"] = "on_track, at_risk or off_track"
	}
	if len(body) > 20000 {
		fields["body"] = "at most 20000 characters"
	}
	if len(fields) > 0 {
		return Update{}, httpx.Validation("invalid update", fields)
	}
	var out Update
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "modules", tenant.Edit)
		if err != nil {
			return err
		}
		q := planningdb.New(tx)
		m, err := s.moduleByRef(ctx, q, a, p.ID, moduleRef)
		if err != nil {
			return err
		}
		progress, err := moduleProgress(ctx, q, a.WorkspaceID, m.ID)
		if err != nil {
			return err
		}
		var before *int
		prev, err := q.LastModuleUpdateProgress(ctx, planningdb.LastModuleUpdateProgressParams{WorkspaceID: a.WorkspaceID, ModuleID: m.ID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			v := int(prev)
			before = &v
		}
		shown := progressShown(before, progress)
		u, err := q.InsertModuleUpdate(ctx, planningdb.InsertModuleUpdateParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ModuleID: m.ID, AuthorID: a.UserID, Health: health, Body: strings.TrimSpace(body), Progress: int32(progress), ProgressShown: shown}) // #nosec G115 -- 0..100
		if err != nil {
			return err
		}
		out = shape(u.ID, *m, p.Identifier, u.AuthorID, u.Health, u.Body, u.Progress, u.ProgressShown, u.CreatedAt)
		return s.emit(ctx, tx, a.WorkspaceID, "module_update.posted", map[string]any{"update_id": u.ID, "module_id": m.ID, "project_id": p.ID, "actor_id": a.UserID})
	})
	return out, err
}

func shape(id uuid.UUID, m ModuleRef, project string, author uuid.UUID, health, body string, progress int32, shown bool, at time.Time) Update {
	u := Update{ID: id, Module: m, Project: project, AuthorID: author, Health: health, Body: body, CreatedAt: at}
	if shown {
		v := int(progress)
		u.Progress = &v
	}
	return u
}

// ListModuleUpdates returns a module's updates, newest first. It needs view access.
func (s *Service) ListModuleUpdates(ctx context.Context, a tenant.Actor, projectRef, moduleRef string) ([]Update, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "modules", tenant.View)
	if err != nil {
		return nil, err
	}
	q := planningdb.New(s.Pool)
	m, err := s.moduleByRef(ctx, q, a, p.ID, moduleRef)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListModuleUpdates(ctx, planningdb.ListModuleUpdatesParams{WorkspaceID: a.WorkspaceID, ModuleID: m.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Update, 0, len(rows))
	for _, r := range rows {
		out = append(out, shape(r.ID, ModuleRef{ID: r.ModuleID, Name: r.ModuleName}, p.Identifier, r.AuthorID, r.Health, r.Body, r.Progress, r.ProgressShown, r.CreatedAt))
	}
	return out, nil
}

// UpdatesFeed returns the newest updates of the workspace in projects the actor may see.
func (s *Service) UpdatesFeed(ctx context.Context, a tenant.Actor) ([]Update, error) {
	rows, err := planningdb.New(s.Pool).UpdatesFeed(ctx, planningdb.UpdatesFeedParams{WorkspaceID: a.WorkspaceID, UserID: a.UserID, Role: a.Role})
	if err != nil {
		return nil, err
	}
	out := make([]Update, 0, len(rows))
	for _, r := range rows {
		out = append(out, shape(r.ID, ModuleRef{ID: r.ModuleID, Name: r.ModuleName}, r.ProjectIdentifier, r.AuthorID, r.Health, r.Body, r.Progress, r.ProgressShown, r.CreatedAt))
	}
	return out, nil
}
