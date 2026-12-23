package metrics_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/metrics"
	"alur.work/v2/internal/platform/outbox"
	"alur.work/v2/internal/platform/testdb"
)

func render(r *metrics.Registry) string {
	var b strings.Builder
	r.Write(&b)
	return b.String()
}

func TestExpositionFormat(t *testing.T) {
	r := metrics.NewRegistry()
	inc := r.Counter("x_total", "things", "kind")
	inc(2, "a")
	inc(1, `b"\`+"\n")
	obs := r.Histogram("x_seconds", "time", []float64{0.1, 1}, "route")
	obs(0.05, "/r")
	obs(0.5, "/r")
	obs(5, "/r")
	out := render(r)
	for _, want := range []string{
		"# TYPE x_total counter",
		`x_total{kind="a"} 2`,
		`x_total{kind="b\"\\\n"} 1`, // quote, backslash and newline are escaped
		"# TYPE x_seconds histogram",
		`x_seconds_bucket{route="/r",le="0.1"} 1`,
		`x_seconds_bucket{route="/r",le="1"} 2`, // buckets are cumulative
		`x_seconds_bucket{route="/r",le="+Inf"} 3`,
		`x_seconds_count{route="/r"} 3`,
		`x_seconds_sum{route="/r"} 5.55`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if render(r) != out {
		t.Error("two scrapes of the same state must be identical")
	}
	// buckets come in increasing order of le, which the text format expects
	i1, i2, i3 := strings.Index(out, `le="0.1"`), strings.Index(out, `le="1"`), strings.Index(out, `le="+Inf"`)
	if !(i1 < i2 && i2 < i3) {
		t.Errorf("histogram buckets are out of order:\n%s", out)
	}
}

func TestACollectorThatFailsIsReportedNotHidden(t *testing.T) {
	r := metrics.NewRegistry()
	r.Collect("good", func() ([]metrics.Sample, error) {
		return []metrics.Sample{{Name: "g", Help: "h", Value: 3}}, nil
	})
	r.Collect("bad", func() ([]metrics.Sample, error) { return nil, os.ErrNotExist })
	out := render(r)
	if !strings.Contains(out, `alur_collector_up{collector="good"} 1`) || !strings.Contains(out, `alur_collector_up{collector="bad"} 0`) {
		t.Errorf("collector_up:\n%s", out)
	}
	if !strings.Contains(out, "g 3") {
		t.Errorf("a working collector still reports:\n%s", out)
	}
}

func TestSlowCollectorDoesNotBlockCounting(t *testing.T) {
	r := metrics.NewRegistry()
	inc := r.Counter("c_total", "c")
	release := make(chan struct{})
	started := make(chan struct{})
	r.Collect("slow", func() ([]metrics.Sample, error) {
		close(started)
		<-release
		return nil, nil
	})
	done := make(chan struct{})
	go func() { render(r); close(done) }()
	<-started
	counted := make(chan struct{})
	go func() { inc(1); close(counted) }()
	select {
	case <-counted:
	case <-time.After(2 * time.Second):
		t.Fatal("a scrape stuck in a collector held up counting")
	}
	close(release)
	<-done
}

func TestHandlerNeedsTheTokenWhenOneIsSet(t *testing.T) {
	r := metrics.NewRegistry()
	srv := httptest.NewServer(r.Handler("s3cret"))
	defer srv.Close()
	get := func(auth string) int {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if get("") != 401 || get("Bearer wrong") != 401 || get("Bearer s3cre") != 401 || get("Bearer s3cretx") != 401 || get("s3cret") != 401 {
		t.Error("a missing or wrong token must be refused")
	}
	if get("Bearer s3cret") != 200 {
		t.Error("the right token must be accepted")
	}
	open := httptest.NewServer(r.Handler(""))
	defer open.Close()
	res, _ := http.Get(open.URL)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Error("without a token the endpoint is open (it is meant for an internal address)")
	}
}

func TestRequestsAreLabelledByRoutePatternNotPath(t *testing.T) {
	r := metrics.NewRegistry()
	mux := chi.NewRouter()
	mux.Use(r.HTTP())
	mux.Get("/api/v2/workspaces/{ws}/projects/{ref}", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.Post("/boom", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", 500) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for _, p := range []string{"/api/v2/workspaces/acme/projects/ALUR", "/api/v2/workspaces/other/projects/B-1", "/nowhere/123", "/nowhere/456"} {
		res, _ := http.Get(srv.URL + p)
		res.Body.Close()
	}
	res, _ := http.Post(srv.URL+"/boom", "text/plain", nil)
	res.Body.Close()
	out := render(r)
	for _, want := range []string{
		`alur_http_requests_total{method="GET",route="/api/v2/workspaces/{ws}/projects/{ref}",status="200"} 2`,
		`alur_http_requests_total{method="GET",route="unmatched",status="404"} 2`,
		`alur_http_requests_total{method="POST",route="/boom",status="500"} 1`,
		`alur_http_request_duration_seconds_count{route="/api/v2/workspaces/{ws}/projects/{ref}"} 2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	// Only the labels can leak a path. The values (a latency sum such as 0.000123) are numbers that may contain any digits,
	// so looking for "123" in the whole text fails now and then by chance.
	var labels strings.Builder
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		if open, end := strings.IndexByte(line, '{'), strings.LastIndexByte(line, '}'); open >= 0 && end > open {
			labels.WriteString(line[open : end+1])
			labels.WriteByte('\n')
		}
	}
	if labels.Len() == 0 {
		t.Fatal("no labels found: the check below would prove nothing")
	}
	for _, leak := range []string{"acme", "ALUR", "B-1", "123", "456", "nowhere"} {
		if strings.Contains(labels.String(), leak) {
			t.Errorf("%q from a request path became part of a label", leak)
		}
	}
}

func TestQueueReportsStatesAndJobAge(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	if err := outbox.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	bus, err := outbox.New(pool, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// An event whose delivery has been waiting for a while: nothing is running workers here.
	ws, user := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email) VALUES ($1, 'q@example.com')`, user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspaces (id, slug, name, created_by) VALUES ($1, 'qq', 'QQ', $2)`, ws, user); err != nil {
		t.Fatal(err)
	}
	if err := db.Tx(ctx, pool, func(tx pgx.Tx) error { return bus.Emit(ctx, tx, ws, "test.event", map[string]string{"a": "b"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE river_job SET scheduled_at = now() - interval '90 seconds'`); err != nil {
		t.Fatal(err)
	}
	r := metrics.NewRegistry()
	r.Collect("queue", metrics.Queue(pool))
	out := render(r)
	if !strings.Contains(out, `alur_jobs{state="available"} 1`) {
		t.Errorf("one job is waiting:\n%s", out)
	}
	// every state is reported, so zero is a value and not a gap
	for _, s := range []string{"running", "discarded", "retryable", "completed"} {
		if !strings.Contains(out, `alur_jobs{state="`+s+`"} 0`) {
			t.Errorf("state %s must be reported as 0:\n%s", s, out)
		}
	}
	var age float64
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "alur_jobs_oldest_runnable_age_seconds ") {
			age = parse(t, strings.TrimPrefix(l, "alur_jobs_oldest_runnable_age_seconds "))
		}
	}
	if age < 85 || age > 120 {
		t.Errorf("the oldest job has waited about 90 seconds, got %v", age)
	}
	// without the table the collector reports itself down
	pool.Exec(ctx, `ALTER TABLE river_job RENAME TO river_job_gone`)
	if out := render(r); !strings.Contains(out, `alur_collector_up{collector="queue"} 0`) {
		t.Errorf("an unreadable queue must show as down:\n%s", out)
	}
}

func parse(t *testing.T, s string) float64 {
	t.Helper()
	var f float64
	if _, err := fmtSscan(s, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestBackupAgeComesFromTheStatusFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "status")
	os.WriteFile(file, []byte("drive_last_attempt=1700000100\ndrive_last_success=1700000000\nr2_last_attempt=1700000100\nr2_last_success=1700000100\nnoise\nother_last_success=5\n"), 0o600)
	r := metrics.NewRegistry()
	r.Collect("backup", metrics.Backup(file))
	out := render(r)
	for _, want := range []string{
		`alur_backup_last_success_timestamp_seconds{destination="drive"} 1.7e+09`,
		`alur_backup_last_success_timestamp_seconds{destination="r2"} 1.7000001e+09`,
		`alur_backup_last_attempt_timestamp_seconds{destination="drive"} 1.7000001e+09`,
		`alur_collector_up{collector="backup"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, `destination="other"`) {
		t.Error("an unknown destination must be ignored")
	}
	// a missing or empty file is a down collector, never a healthy zero
	for name, setup := range map[string]func(string){
		"missing": func(f string) { os.Remove(f) },
		"empty":   func(f string) { os.WriteFile(f, nil, 0o600) },
		"garbage": func(f string) { os.WriteFile(f, []byte("r2_last_success=yesterday\n"), 0o600) },
	} {
		setup(file)
		if out := render(r); !strings.Contains(out, `alur_collector_up{collector="backup"} 0`) {
			t.Errorf("%s status file must show the collector as down:\n%s", name, out)
		}
	}
}

// An alert on a metric that does not exist never fires. Every alur_ name in the rules must be one the
// app really exposes, with all collectors and the HTTP middleware installed.
func TestAlertRulesOnlyUseMetricsTheAppProduces(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	if err := outbox.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	status := filepath.Join(t.TempDir(), "status")
	os.WriteFile(status, []byte("r2_last_attempt=1\nr2_last_success=1\ndrive_last_attempt=1\ndrive_last_success=1\n"), 0o600)

	r := metrics.NewRegistry()
	r.Collect("build", metrics.Build())
	r.Collect("db_pool", metrics.Pool(pool))
	r.Collect("queue", metrics.Queue(pool))
	r.Collect("backup", metrics.Backup(status))
	mux := chi.NewRouter()
	mux.Use(r.HTTP())
	mux.Get("/x", func(w http.ResponseWriter, _ *http.Request) {})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	out := render(r)

	rules, err := os.ReadFile("../../../deploy/alerts.yml")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, name := range regexp.MustCompile(`alur_[a-z0-9_]+`).FindAllString(string(rules), -1) {
		seen++
		if !strings.Contains(out, "\n"+name+"{") && !strings.Contains(out, "\n"+name+" ") {
			t.Errorf("the alert rules use %s, which the app does not expose", name)
		}
	}
	if seen < 8 {
		t.Errorf("expected the rules to use several metrics, found %d", seen)
	}
}
