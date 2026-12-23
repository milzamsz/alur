package metrics

import (
	"bufio"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/buildinfo"
)

// riverStates are every state River gives a job; each is always reported, so a count of zero is a
// value and not a gap.
var riverStates = []string{"available", "cancelled", "completed", "discarded", "pending", "retryable", "running", "scheduled"}

// Queue reports the job queue: how many jobs are in each state and how long the oldest runnable
// one has waited. Job age is the signal that a worker has stopped.
func Queue(pool *pgxpool.Pool) Collector {
	return func() ([]Sample, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		rows, err := pool.Query(ctx, `SELECT state::text, count(*) FROM river_job GROUP BY 1`)
		if err != nil {
			return nil, err
		}
		counts := map[string]float64{}
		for rows.Next() {
			var state string
			var n int64
			if err := rows.Scan(&state, &n); err != nil {
				rows.Close()
				return nil, err
			}
			counts[state] = float64(n)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		var age float64
		if err := pool.QueryRow(ctx, `SELECT coalesce(extract(epoch FROM now() - min(scheduled_at)), 0)::float8 FROM river_job WHERE state IN ('available', 'retryable') AND scheduled_at <= now()`).Scan(&age); err != nil {
			return nil, err
		}
		out := make([]Sample, 0, len(riverStates)+1)
		for _, s := range riverStates {
			out = append(out, Sample{Name: "alur_jobs", Help: "Jobs in the queue by state", Labels: map[string]string{"state": s}, Value: counts[s]})
		}
		out = append(out, Sample{Name: "alur_jobs_oldest_runnable_age_seconds", Help: "How long the oldest available or retryable job has been waiting", Value: age})
		return out, nil
	}
}

// Pool reports the database connection pool.
func Pool(pool *pgxpool.Pool) Collector {
	return func() ([]Sample, error) {
		s := pool.Stat()
		g := func(state string, v int32) Sample {
			return Sample{Name: "alur_db_pool_connections", Help: "Database pool connections by state", Labels: map[string]string{"state": state}, Value: float64(v)}
		}
		return []Sample{
			g("acquired", s.AcquiredConns()), g("idle", s.IdleConns()), g("total", s.TotalConns()), g("max", s.MaxConns()),
			{Name: "alur_db_pool_acquire_wait_seconds_total", Help: "Time spent waiting for a free connection", Type: "counter", Value: s.AcquireDuration().Seconds()},
			{Name: "alur_db_pool_empty_acquires_total", Help: "Acquires that had to wait because no connection was free", Type: "counter", Value: float64(s.EmptyAcquireCount())},
		}, nil
	}
}

// Backup reports when each backup destination last succeeded and was last tried, from the status file
// the backup script writes. Alert on time() - last_success, and on the file being unreadable.
func Backup(statusFile string) Collector {
	return func() ([]Sample, error) {
		f, err := os.Open(statusFile) // #nosec G304 -- the path is the operator's BACKUP_STATUS_FILE setting, not request input
		if err != nil {
			return nil, err
		}
		defer f.Close()
		var out []Sample
		seen := 0
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
			if !ok {
				continue
			}
			dest, kind, ok := strings.Cut(k, "_last_")
			if !ok || (dest != "r2" && dest != "drive") || (kind != "success" && kind != "attempt") {
				continue
			}
			ts, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return nil, errors.New("unreadable timestamp in the backup status file")
			}
			out = append(out, Sample{
				Name:   "alur_backup_last_" + kind + "_timestamp_seconds",
				Help:   "Unix time of the last backup " + kind + " per destination",
				Labels: map[string]string{"destination": dest},
				Value:  float64(ts),
			})
			seen++
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
		if seen == 0 {
			return nil, errors.New("the backup status file has no entries")
		}
		return out, nil
	}
}

// Build reports which build is running.
func Build() Collector {
	return func() ([]Sample, error) {
		i := buildinfo.Get()
		return []Sample{{Name: "alur_build_info", Help: "The running build; the value is always 1", Labels: map[string]string{"version": i.Version, "commit": i.Commit, "go": i.Go}, Value: 1}}, nil
	}
}
