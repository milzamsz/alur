// Package db opens the pgx pool, runs migrations and provides the one
// transaction helper every module uses.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// Open creates a pool and checks the connection.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// MinServerVersion is the oldest PostgreSQL the v2 schema supports: 19.0.
const MinServerVersion = 190000

// RequireVersion fails unless the server is PostgreSQL 19 or newer, so v2 never
// runs on a database it was not built and tested for.
func RequireVersion(ctx context.Context, pool *pgxpool.Pool) error {
	var num int
	var full string
	if err := pool.QueryRow(ctx, `SELECT current_setting('server_version_num')::int, version()`).Scan(&num, &full); err != nil {
		return err
	}
	if num < MinServerVersion {
		return fmt.Errorf("alur v2 needs PostgreSQL 19 or newer, this server is %s", full)
	}
	return nil
}

// RequireSchema fails unless the database carries every migration this binary was
// built with. "alur server" calls it before it listens, so a deploy that merged a
// migration but skipped "alur migrate" fails at start-up instead of answering queries
// against columns the database does not have.
func RequireSchema(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, dir string) error {
	goose.SetBaseFS(fsys)
	defer goose.SetBaseFS(nil)
	migrations, err := goose.CollectMigrations(dir, 0, goose.MaxVersion)
	if err != nil {
		return err
	}
	if len(migrations) == 0 {
		return errors.New("this build carries no migrations")
	}
	want := migrations[len(migrations)-1].Version
	var have int64
	err = pool.QueryRow(ctx, `SELECT coalesce(max(version_id), 0) FROM goose_db_version`).Scan(&have)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			return fmt.Errorf("the database has no schema yet, this build needs version %d: run \"alur migrate\"", want)
		}
		return err
	}
	if have < want {
		return fmt.Errorf("database schema is at version %d, this build needs %d: run \"alur migrate\" before starting", have, want)
	}
	return nil
}

// Migrate applies every pending migration from fsys (a directory of goose files).
// It refuses to run on a server older than PostgreSQL 19.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, dir string) error {
	if err := RequireVersion(ctx, pool); err != nil {
		return err
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	return migrate(ctx, sqlDB, fsys, dir)
}

func migrate(ctx context.Context, sqlDB *sql.DB, fsys fs.FS, dir string) error {
	goose.SetBaseFS(fsys)
	defer goose.SetBaseFS(nil)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return goose.UpContext(ctx, sqlDB, dir)
}

// Beginner is satisfied by *pgxpool.Pool and pgx.Tx.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Tx runs fn in a transaction. It commits when fn returns nil and rolls back
// otherwise, including on panic. Domain events go through the outbox inside fn
// so they commit or vanish with the data.
func Tx(ctx context.Context, b Beginner, fn func(tx pgx.Tx) error) (err error) {
	tx, err := b.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		if err != nil {
			if rbErr := tx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
				err = errors.Join(err, rbErr)
			}
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
