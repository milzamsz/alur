package planning

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/planning/planningdb"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// CycleSettings is how a project's cycles behave.
type CycleSettings struct {
	AutoRollover bool `json:"auto_rollover"`
}

// GetCycleSettings returns the settings; a project that never set them has everything off.
func (s *Service) GetCycleSettings(ctx context.Context, a tenant.Actor, projectRef string) (CycleSettings, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "cycles", tenant.View)
	if err != nil {
		return CycleSettings{}, err
	}
	on, err := planningdb.New(s.Pool).GetCycleSettings(ctx, planningdb.GetCycleSettingsParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return CycleSettings{}, nil
	}
	return CycleSettings{AutoRollover: on}, err
}

// SetCycleSettings changes the settings; it takes a project admin.
func (s *Service) SetCycleSettings(ctx context.Context, a tenant.Actor, projectRef string, in CycleSettings) (CycleSettings, error) {
	p, err := s.need(ctx, s.Pool, a, projectRef, "cycles", tenant.Admin)
	if err != nil {
		return CycleSettings{}, err
	}
	err = planningdb.New(s.Pool).SetCycleSettings(ctx, planningdb.SetCycleSettingsParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, AutoRollover: in.AutoRollover})
	return in, err
}

// move puts the unfinished work of one cycle into another and records it on each item. It returns how many moved.
func (s *Service) move(ctx context.Context, tx pgx.Tx, ws, project, from, to uuid.UUID, fromName, toName string, actor uuid.NullUUID) (int, error) {
	q := planningdb.New(tx)
	ids, err := q.MoveUnfinished(ctx, planningdb.MoveUnfinishedParams{ToCycle: uuid.NullUUID{UUID: to, Valid: true}, WorkspaceID: ws, ProjectID: project, FromCycle: uuid.NullUUID{UUID: from, Valid: true}})
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO work_item_activity (id, workspace_id, work_item_id, actor_id, field, old_value, new_value) VALUES ($1, $2, $3, $4, 'cycle', $5, $6)`, uuid.New(), ws, id, actor, fromName, toName); err != nil {
			return 0, err
		}
		if err := s.emit(ctx, tx, ws, "work_item.updated", map[string]any{"work_item_id": id, "cycle_id": to}); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// Rollover moves the work of a cycle that is neither completed nor cancelled into another cycle of the project.
func (s *Service) Rollover(ctx context.Context, a tenant.Actor, projectRef string, from, to uuid.UUID) (int, error) {
	var moved int
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		p, err := s.need(ctx, tx, a, projectRef, "cycles", tenant.Edit)
		if err != nil {
			return err
		}
		if from == to {
			return httpx.Validation("invalid cycle", map[string]string{"to_cycle_id": "choose another cycle"})
		}
		q := planningdb.New(tx)
		src, err := q.GetCycle(ctx, planningdb.GetCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: from})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		dst, err := q.GetCycle(ctx, planningdb.GetCycleParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: to})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && dst.ArchivedAt.Valid) {
			return httpx.Validation("invalid cycle", map[string]string{"to_cycle_id": "not a cycle of this project"})
		}
		if err != nil {
			return err
		}
		moved, err = s.move(ctx, tx, a.WorkspaceID, p.ID, from, to, src.Name, dst.Name, uuid.NullUUID{UUID: a.UserID, Valid: true})
		return err
	})
	return moved, err
}

// RolloverDue moves the unfinished work of every cycle that has ended, in projects that roll over, into the cycle
// that comes after it. It returns how many work items moved.
func (s *Service) RolloverDue(ctx context.Context) (int, error) {
	due, err := planningdb.New(s.Pool).DueRollovers(ctx, pgtype.Date{Time: s.today(), Valid: true})
	if err != nil {
		return 0, err
	}
	total := 0
	for _, d := range due {
		err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
			n, err := s.move(ctx, tx, d.WorkspaceID, d.ProjectID, d.FromID, d.ToID, d.FromName, d.ToName, uuid.NullUUID{})
			total += n
			return err
		})
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// RunRollover moves what is unfinished at the end of a cycle, every hour, until ctx ends.
func RunRollover(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) {
	s := &Service{Pool: pool}
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		n, err := s.RolloverDue(ctx)
		if err != nil && ctx.Err() == nil {
			log.Error("cycle rollover failed", "err", err)
		} else if n > 0 {
			log.Info("cycle rollover", "work_items", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
