package workitems

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// TrashDays is how long a deleted work item can still be restored.
const TrashDays = 30

// Kept is a work item that has been archived or deleted.
type Kept struct {
	WorkItem
	ArchivedAt *time.Time `json:"archived_at"`
	DeletedAt  *time.Time `json:"deleted_at"`
}

func keptOut(w workitemsdb.WorkItem, code string, assignees []uuid.UUID) Kept {
	k := Kept{WorkItem: out(w, code, assignees)}
	if w.ArchivedAt.Valid {
		t := w.ArchivedAt.Time
		k.ArchivedAt = &t
	}
	if w.DeletedAt.Valid {
		t := w.DeletedAt.Time
		k.DeletedAt = &t
	}
	return k
}

// ArchiveItem takes a work item out of the lists without deleting it. Anyone who can edit it may.
func (s *Service) ArchiveItem(ctx context.Context, a tenant.Actor, projectRef string, seq int32) error {
	return s.setArchived(ctx, a, projectRef, seq, true)
}

// RestoreArchived puts an archived work item back.
func (s *Service) RestoreArchived(ctx context.Context, a tenant.Actor, projectRef string, seq int32) error {
	return s.setArchived(ctx, a, projectRef, seq, false)
}

func (s *Service) setArchived(ctx context.Context, a tenant.Actor, projectRef string, seq int32, archive bool) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		ref, w, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		typ := "work_item.restored"
		if archive {
			err, typ = q.ArchiveItem(ctx, workitemsdb.ArchiveItemParams{WorkspaceID: a.WorkspaceID, ID: w.ID}), "work_item.archived"
		} else {
			err = q.RestoreArchivedItem(ctx, workitemsdb.RestoreArchivedItemParams{WorkspaceID: a.WorkspaceID, ID: w.ID})
		}
		if err != nil {
			return err
		}
		if err := record(ctx, q, a, w.ID, []change{{typ[len("work_item."):], "", ""}}); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, typ, map[string]any{"work_item_id": w.ID, "identifier": ref.Identifier + "-" + itoa(w.Sequence), "actor_id": a.UserID})
	})
}

// DeleteItem moves a work item to the trash, where it stays for 30 days. Its creator or a project admin may.
func (s *Service) DeleteItem(ctx context.Context, a tenant.Actor, projectRef string, seq int32) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		ref, w, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		if w.CreatedBy != a.UserID {
			if _, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Admin); err != nil {
				return err
			}
		}
		if err := workitemsdb.New(tx).TrashItem(ctx, workitemsdb.TrashItemParams{WorkspaceID: a.WorkspaceID, ID: w.ID}); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.deleted", map[string]any{"work_item_id": w.ID, "identifier": ref.Identifier + "-" + itoa(w.Sequence), "actor_id": a.UserID})
	})
}

func (s *Service) kept(ctx context.Context, a tenant.Actor, projectRef string, trash bool) ([]Kept, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return nil, err
	}
	q := workitemsdb.New(s.Pool)
	var rows []workitemsdb.WorkItem
	if trash {
		rows, err = q.ListTrashedItems(ctx, workitemsdb.ListTrashedItemsParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	} else {
		rows, err = q.ListArchivedItems(ctx, workitemsdb.ListArchivedItemsParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	}
	if err != nil {
		return nil, err
	}
	as, err := s.assigneesOf(ctx, q, a.WorkspaceID, rows)
	if err != nil {
		return nil, err
	}
	res := make([]Kept, 0, len(rows))
	for _, w := range rows {
		res = append(res, keptOut(w, ref.Identifier, as[w.ID]))
	}
	return res, nil
}

// ListArchived returns the archived work items of a project, the most recently archived first.
func (s *Service) ListArchived(ctx context.Context, a tenant.Actor, projectRef string) ([]Kept, error) {
	return s.kept(ctx, a, projectRef, false)
}

// ListTrash returns the deleted work items of a project that can still be restored, the most recently deleted first.
func (s *Service) ListTrash(ctx context.Context, a tenant.Actor, projectRef string) ([]Kept, error) {
	return s.kept(ctx, a, projectRef, true)
}

// RestoreTrashed brings a deleted work item back, to the lists.
func (s *Service) RestoreTrashed(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		ref, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Edit)
		if err != nil {
			return err
		}
		n, err := workitemsdb.New(tx).RestoreTrashedItem(ctx, workitemsdb.RestoreTrashedItemParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.restored", map[string]any{"work_item_id": id, "actor_id": a.UserID})
	})
}

// PurgeTrashed deletes a trashed work item for good. Only a project admin may.
func (s *Service) PurgeTrashed(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		ref, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Admin)
		if err != nil {
			return err
		}
		n, err := workitemsdb.New(tx).PurgeItem(ctx, workitemsdb.PurgeItemParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		return nil
	})
}

// RunPurge deletes, once an hour, what has been in the trash for more than 30 days. Several servers may run it: the
// delete is the same for all of them.
func RunPurge(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		n, err := workitemsdb.New(pool).PurgeExpired(ctx)
		if err != nil && ctx.Err() == nil {
			log.Error("trash purge failed", "err", err)
		} else if n > 0 {
			log.Info("trash purged", "work_items", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
