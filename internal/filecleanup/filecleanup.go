// Package filecleanup deletes files from the bucket after their row is gone, whichever way the row went. Triggers write
// the keys to deleted_files (migration 085); the worker deletes the objects 7 days later, so that a database backup of
// that age can still be restored together with its files.
package filecleanup

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/filecleanup/filecleanupdb"
	"alur.work/v2/internal/platform/storage"
)

// DeleteDue deletes every file that has waited long enough and returns how many went. A file the bucket fails to delete
// keeps its entry, so the next run tries it again. The first failure is logged at once, the number of them at the end.
func DeleteDue(ctx context.Context, pool *pgxpool.Pool, store storage.Store, log *slog.Logger) (int, error) {
	q := filecleanupdb.New(pool)
	deleted, failed := 0, 0
	defer func() {
		if failed > 1 {
			log.Error("files could not be deleted from the bucket, trying again later", "files", failed)
		}
	}()
	for after := ""; ; {
		due, err := q.DueFiles(ctx, after)
		if err != nil || len(due) == 0 {
			return deleted, err
		}
		for _, f := range due {
			after = f.ObjectKey
			if f.InUse {
				log.Warn("a file marked as deleted is still in use, keeping it", "object_key", f.ObjectKey)
			} else if err := remove(ctx, store, f.ObjectKey); err != nil {
				if ctx.Err() != nil { // stopped in the middle, which is not the bucket's fault
					return deleted, ctx.Err()
				}
				if failed++; failed == 1 {
					log.Error("a file could not be deleted from the bucket, trying again later", "object_key", f.ObjectKey, "err", err)
				}
				continue
			} else {
				deleted++
			}
			if err := q.ForgetFile(ctx, f.ObjectKey); err != nil {
				return deleted, err
			}
		}
	}
}

func remove(ctx context.Context, store storage.Store, key string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return store.Delete(ctx, key)
}

// Run deletes what is due, once an hour, until ctx ends. Several workers may run it: deleting a file twice is harmless. A
// run is cut off after an hour, because a bucket that hangs can take 30 seconds for each file.
func Run(ctx context.Context, pool *pgxpool.Pool, store storage.Store, log *slog.Logger) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		hour, cancel := context.WithTimeout(ctx, time.Hour)
		n, err := DeleteDue(hour, pool, store, log)
		if err != nil && hour.Err() == nil {
			log.Error("file cleanup failed", "err", err)
		}
		cancel()
		if n > 0 {
			log.Info("deleted files removed from the bucket", "files", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
