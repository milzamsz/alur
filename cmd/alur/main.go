// Command alur runs Alur v2.
//
//	alur server       the HTTP API; it enqueues events but never delivers them
//	alur worker       delivers events (River); no HTTP port
//	alur dev          both in one process, development and test only
//	alur migrate      applies the schema with MIGRATION_DATABASE_URL
//	alur etl run|verify   the v1 to v2 data migration
//	alur healthcheck  for the Docker HEALTHCHECK
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"alur.work/v2/db"
	"alur.work/v2/etl"
	"alur.work/v2/internal/ai"
	"alur.work/v2/internal/auth"
	"alur.work/v2/internal/filecleanup"
	"alur.work/v2/internal/membership"
	"alur.work/v2/internal/notify"
	"alur.work/v2/internal/planning"
	"alur.work/v2/internal/platform/config"
	platdb "alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/mail"
	"alur.work/v2/internal/platform/metrics"
	"alur.work/v2/internal/platform/outbox"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/server"
	"alur.work/v2/internal/webhooks"
	"alur.work/v2/internal/webui"
	"alur.work/v2/internal/workitems"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: alur server|worker|dev|migrate|etl|healthcheck")
		os.Exit(2)
	}
	if os.Args[1] == "healthcheck" { // for Docker HEALTHCHECK: no configuration, no database
		os.Exit(healthcheck())
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(os.Args[1], log); err != nil {
		log.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run(cmd string, log *slog.Logger) error {
	cfg, err := config.Load(nil)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "migrate", "etl":
		// Schema changes use the owner role, never the runtime role.
		url, err := cfg.MigrationURL()
		if err != nil {
			return err
		}
		pool, err := platdb.Open(ctx, url)
		if err != nil {
			return err
		}
		defer pool.Close()
		if cmd == "etl" {
			return runETL(ctx, pool, os.Args[2:])
		}
		if err := platdb.Migrate(ctx, pool, db.Migrations, "migrations"); err != nil {
			return err
		}
		return outbox.Migrate(ctx, pool)
	case "server", "worker", "dev":
		if cmd == "dev" && cfg.IsProduction() {
			return errors.New(`"alur dev" runs the API and the worker in one process and is not allowed in production: run "alur server" and "alur worker"`)
		}
		pool, err := platdb.Open(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := platdb.RequireVersion(ctx, pool); err != nil {
			return err
		}
		// A merge that carries a migration deploys this binary before "alur migrate" has
		// run when auto-deploy is on. Refuse to serve a schema this build does not match.
		if err := platdb.RequireSchema(ctx, pool, db.Migrations, "migrations"); err != nil {
			return err
		}
		agents := ai.NewRunner(pool, ai.ServerProvider(cfg.AnthropicAPIKey, cfg.AIModel, cfg.AIBaseURL), !cfg.IsProduction())
		bus, err := outbox.New(pool, webhooks.Merge(notify.Handlers(pool), webhooks.Handlers(pool, webhooks.Options{AllowPrivate: !cfg.IsProduction()}), agents.Handlers()), log)
		if err != nil {
			return err
		}
		reg := metrics.NewRegistry()
		reg.Collect("build", metrics.Build())
		reg.Collect("db_pool", metrics.Pool(pool))
		reg.Collect("queue", metrics.Queue(pool))
		if cfg.BackupStatusFile != "" {
			reg.Collect("backup", metrics.Backup(cfg.BackupStatusFile))
		}
		if cfg.MetricsAddr != "" {
			go serveMetrics(ctx, cfg, reg, log)
		}
		if cmd != "server" {
			// Deliver events: without a worker the outbox fills up and nobody is ever notified.
			if err := bus.Start(ctx); err != nil {
				return err
			}
			defer func() {
				stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
				defer cancel()
				_ = bus.Stop(stopCtx)
			}()
			go workitems.RunPurge(ctx, pool, log)   // what has been in the trash for 30 days goes for good
			go planning.RunRollover(ctx, pool, log) // what is unfinished when a cycle ends moves on, where the project asks for it
			go agents.RunSchedules(ctx, log)        // agents with a schedule run when it is due
			if cfg.Storage.Configured() {
				store, err := storage.NewS3(cfg.Storage)
				if err != nil {
					return err
				}
				go filecleanup.Run(ctx, pool, store, log) // files whose row is gone leave the bucket after 7 days
			} else {
				log.Info("no bucket is configured: files of deleted work are not removed")
			}
			log.Info("worker started")
		}
		if cmd == "worker" {
			<-ctx.Done()
			return nil
		}
		return serve(ctx, cfg, pool, bus, reg, log)
	}
	return fmt.Errorf("unknown command %q", cmd)
}

// serve runs the HTTP API until ctx ends. It only enqueues events; a worker delivers them.
func serve(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, bus *outbox.Bus, reg *metrics.Registry, log *slog.Logger) error {
	// The dev mailer writes sign-in links to the log. Config.Load already refuses
	// APP_ENV=production without an SMTP relay, so a production server never uses it.
	var mailer interface {
		auth.Mailer
		membership.Mailer
	} = auth.LogMailer{Log: log}
	if cfg.SMTPHost != "" {
		mailer = mail.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Password: cfg.SMTPPassword, From: cfg.SMTPFrom}
	}
	providers := map[string]auth.Provider{
		"google": auth.Google(cfg.GoogleClientID, cfg.GoogleClientSecret),
		"github": auth.GitHub(cfg.GitHubClientID, cfg.GitHubClientSecret),
	}
	if cfg.OIDCIssuer != "" {
		p := auth.OIDC(cfg.OIDCName, cfg.OIDCIssuer, cfg.OIDCClientID, cfg.OIDCClientSecret)
		p.AllowUnverifiedEmail = cfg.OIDCAllowUnverifiedEmail
		p.MFAClaim = cfg.OIDCMFAClaim
		providers[cfg.OIDCName] = p
	}
	authSvc := &auth.Service{Pool: pool, Mailer: mailer, BaseURL: cfg.BaseURL, SessionTTL: cfg.SessionTTL, Providers: providers, InviteOnly: cfg.InviteOnly, OperatorEmails: cfg.OperatorEmails}
	srv := &http.Server{Addr: cfg.Addr, Handler: server.New(cfg, pool, authSvc, mailer, bus, webFS(), log, reg, server.WithContext(ctx)), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		// ctx is already cancelled: keep its values but give shutdown its own deadline.
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("listening", "addr", cfg.Addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// serveMetrics exposes the metrics on their own address, apart from the public listener, until ctx ends.
func serveMetrics(ctx context.Context, cfg config.Config, reg *metrics.Registry, log *slog.Logger) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", reg.Handler(cfg.MetricsToken))
	srv := &http.Server{Addr: cfg.MetricsAddr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("metrics listening", "addr", cfg.MetricsAddr, "token", cfg.MetricsToken != "")
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Error("metrics listener stopped", "error", err)
	}
}

// webFS is the web app to serve: WEB_DIR when it is set (development, tests), otherwise
// the copy embedded in the binary. nil means the API runs without pages.
func webFS() fs.FS {
	if dir := os.Getenv("WEB_DIR"); dir != "" {
		return os.DirFS(dir)
	}
	return webui.FS()
}

// healthcheck asks the local server whether it is ready: database up and PostgreSQL 19. It exits 0 when they are.
func healthcheck() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8090"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	c := http.Client{Timeout: 3 * time.Second}
	res, err := c.Get("http://" + addr + "/readyz") // #nosec G704 -- loopback address built from the server's own HTTP_ADDR setting
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", res.StatusCode)
		return 1
	}
	return 0
}

// runETL runs "alur etl run" (migrate v1 into v2) or "alur etl verify". Output is counts only.
func runETL(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	if len(args) != 1 || (args[0] != "run" && args[0] != "verify") {
		return errors.New("usage: alur etl run|verify")
	}
	if args[0] == "run" {
		res, err := etl.Run(ctx, pool)
		if err != nil {
			return err
		}
		fmt.Printf("%-24s %8s %9s %8s %9s\n", "step", "source", "migrated", "skipped", "repaired")
		for _, r := range res {
			fmt.Printf("%-24s %8d %9d %8d %9d\n", r.Step, r.Source, r.Migrated, r.Skipped, r.Repaired)
		}
	}
	checks, err := etl.Verify(ctx, pool)
	if err != nil {
		return err
	}
	bad := 0
	for _, c := range checks {
		status := "ok"
		if c.Violations != 0 {
			status, bad = "FAIL", bad+1
		}
		fmt.Printf("%-4s %s (%d)\n", status, c.Name, c.Violations)
	}
	if bad > 0 {
		return fmt.Errorf("%d verification checks failed", bad)
	}
	return nil
}
