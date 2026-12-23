// Package analytics measures work items and slices the numbers: how many, how much effort, how long they took.
// The same query serves the analytics page, the widgets of a dashboard and the agent tool query_insight, and
// it only ever counts work in projects the person can see.
package analytics

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/tenant"
)

// Gate is the part of the projects module this one needs: the projects a person may see.
type Gate interface {
	List(ctx context.Context, a tenant.Actor, includeArchived bool) ([]projects.Project, error)
}

// Service holds the analytics use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
	Now      func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Query says what to measure. It is what a dashboard widget stores.
type Query struct {
	Measure  string   `json:"measure,omitempty"`  // count (default), effort, cycle_time, lead_time, issue_age
	Date     string   `json:"date,omitempty"`     // created (default) or completed: which date buckets and ranges count and effort
	From     string   `json:"from,omitempty"`     // YYYY-MM-DD, today, or an offset such as -30d or -12w
	To       string   `json:"to,omitempty"`       // the same; inclusive
	Slice    string   `json:"slice,omitempty"`    // the x axis: day, week, month or a property
	Segment  string   `json:"segment,omitempty"`  // a property that splits every slice
	Projects []string `json:"projects,omitempty"` // ids, identifiers or names; empty means every visible project
	Q        string   `json:"q,omitempty"`        // text on title
}

// Stats describe a time measure, in days.
type Stats struct {
	Mean float64 `json:"mean"`
	P25  float64 `json:"p25"`
	P50  float64 `json:"p50"`
	P75  float64 `json:"p75"`
	P95  float64 `json:"p95"`
}

// Row is one slice of the result.
type Row struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Value float64 `json:"value"` // the sum for count and effort, the median in days for a time measure
	Items int     `json:"items"`
	Stats *Stats  `json:"stats,omitempty"`
	// Cells hold the value of every segment of the slice, by the key of the series.
	Cells map[string]float64 `json:"cells,omitempty"`
}

// Series is one segment of the result.
type Series struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Result is what a query answers.
type Result struct {
	Measure string   `json:"measure"`
	Slice   string   `json:"slice"`
	Segment string   `json:"segment,omitempty"`
	Unit    string   `json:"unit"` // items, points or days
	Rows    []Row    `json:"rows"`
	Series  []Series `json:"series,omitempty"`
	Total   float64  `json:"total"`
}

var measures = map[string]string{"count": "items", "effort": "points", "cycle_time": "days", "lead_time": "days", "issue_age": "days"}
var timeSlices = map[string]string{"day": "day", "week": "week", "month": "month"}

// a dimension is a property a work item can be sliced by.
type dim struct {
	join  string // with {x} where a unique alias belongs
	key   string
	label string
}

var dims = map[string]dim{
	"state":       {"", "lower(s.name)", "s.name"},
	"state_group": {"", "s.state_group", "s.state_group"},
	"priority":    {"", "w.priority", "w.priority"},
	"project":     {"", "p.id::text", "p.identifier"},
	"created_by":  {"JOIN users cb{x} ON cb{x}.id = w.created_by", "cb{x}.id::text", "COALESCE(NULLIF(cb{x}.name, ''), cb{x}.email::text)"},
	"type":        {"LEFT JOIN work_item_types ty{x} ON ty{x}.id = w.type_id", "COALESCE(lower(ty{x}.name), '')", "COALESCE(ty{x}.name, '')"},
	"cycle":       {"LEFT JOIN cycles cy{x} ON cy{x}.id = w.cycle_id", "COALESCE(lower(cy{x}.name), '')", "COALESCE(cy{x}.name, '')"},
	"assignee": {"LEFT JOIN work_item_assignees asg{x} ON asg{x}.work_item_id = w.id LEFT JOIN users us{x} ON us{x}.id = asg{x}.user_id",
		"COALESCE(us{x}.id::text, '')", "COALESCE(NULLIF(us{x}.name, ''), us{x}.email::text, '')"},
	"label": {"LEFT JOIN work_item_labels wl{x} ON wl{x}.work_item_id = w.id LEFT JOIN labels lb{x} ON lb{x}.id = wl{x}.label_id",
		"COALESCE(lower(lb{x}.name), '')", "COALESCE(lb{x}.name, '')"},
	"module": {"LEFT JOIN module_work_items mw{x} ON mw{x}.work_item_id = w.id LEFT JOIN modules mo{x} ON mo{x}.id = mw{x}.module_id",
		"COALESCE(lower(mo{x}.name), '')", "COALESCE(mo{x}.name, '')"},
	"release": {"LEFT JOIN release_items ri{x} ON ri{x}.work_item_id = w.id LEFT JOIN releases re{x} ON re{x}.id = ri{x}.release_id",
		"COALESCE(lower(re{x}.name), '')", "COALESCE(re{x}.name, '')"},
}

var unsupported = map[string]bool{"milestone": true, "sla_status": true, "customer": true, "delegate": true, "label_group": true}
var offset = regexp.MustCompile(`^-(\d{1,4})([dwm])$`)

// day turns "2026-11-30", "today" or "-30d" into a day.
func (s *Service) day(v, field string) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	n := s.now().UTC()
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	if v == "today" {
		return &today, nil
	}
	if m := offset.FindStringSubmatch(v); m != nil {
		k, _ := strconv.Atoi(m[1])
		var d time.Time
		switch m[2] {
		case "d":
			d = today.AddDate(0, 0, -k)
		case "w":
			d = today.AddDate(0, 0, -7*k)
		default:
			d = today.AddDate(0, -k, 0)
		}
		return &d, nil
	}
	d, err := time.Parse("2006-01-02", v)
	if err != nil {
		return nil, httpx.Validation("invalid insight", map[string]string{field: "use YYYY-MM-DD, today, or an offset such as -30d, -12w or -6m"})
	}
	return &d, nil
}

func bad(field, why string) error {
	return httpx.Validation("invalid insight", map[string]string{field: why})
}

// Validate checks a query without running it.
func (s *Service) Validate(q Query) error {
	m := q.Measure
	if m == "" {
		m = "count"
	}
	if _, ok := measures[m]; !ok {
		if m == "triage_time" || m == "time_in_state" || m == "cumulative_flow" || m == "burn_up" {
			return bad("measure", m+" is not available yet")
		}
		return bad("measure", "count, effort, cycle_time, lead_time or issue_age")
	}
	if q.Date != "" && q.Date != "created" && q.Date != "completed" {
		return bad("date", "created or completed")
	}
	for _, p := range []struct{ field, v string }{{"slice", q.Slice}, {"segment", q.Segment}} {
		if p.v == "" {
			continue
		}
		_, prop := dims[p.v]
		_, tm := timeSlices[p.v]
		switch {
		case unsupported[p.v]:
			return bad(p.field, p.v+" is not available yet")
		case !prop && !(tm && p.field == "slice"):
			return bad(p.field, "day, week, month, state, state_group, priority, project, assignee, label, type, module, cycle, release or created_by")
		}
	}
	if q.Segment != "" && q.Slice == "" {
		return bad("segment", "needs a slice")
	}
	if _, err := s.day(q.From, "from"); err != nil {
		return err
	}
	if _, err := s.day(q.To, "to"); err != nil {
		return err
	}
	if len(q.Q) > 200 {
		return bad("q", "at most 200 characters")
	}
	if len(q.Projects) > 50 {
		return bad("projects", "at most 50")
	}
	return nil
}

func (s *Service) scope(ctx context.Context, a tenant.Actor, refs []string) ([]uuid.UUID, error) {
	ps, err := s.Projects.List(ctx, a, false)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	if len(refs) == 0 {
		for _, p := range ps {
			out = append(out, p.ID)
		}
		return out, nil
	}
	for _, r := range refs {
		r = strings.TrimSpace(r)
		found := false
		for _, p := range ps {
			if p.ID.String() == r || strings.EqualFold(p.Identifier, r) || strings.EqualFold(p.Name, r) {
				out = append(out, p.ID)
				found = true
				break
			}
		}
		if !found {
			return nil, bad("projects", r+" is not a project you can see")
		}
	}
	return out, nil
}

// Run answers a query for the person.
func (s *Service) Run(ctx context.Context, a tenant.Actor, q Query) (Result, error) {
	if err := s.Validate(q); err != nil {
		return Result{}, err
	}
	if q.Measure == "" {
		q.Measure = "count"
	}
	ids, err := s.scope(ctx, a, q.Projects)
	if err != nil {
		return Result{}, err
	}
	res := Result{Measure: q.Measure, Slice: q.Slice, Segment: q.Segment, Unit: measures[q.Measure], Rows: []Row{}}
	if len(ids) == 0 {
		return res, nil
	}
	from, _ := s.day(q.From, "from")
	to, _ := s.day(q.To, "to")

	// The date that buckets and ranges the work: when it was made, or when it was finished.
	date := "w.created_at"
	switch {
	case q.Measure == "lead_time" || q.Measure == "cycle_time":
		date = "w.completed_at"
	case q.Measure == "count" || q.Measure == "effort":
		if q.Date == "completed" {
			date = "w.completed_at"
		}
	}
	// Each dimension gets its own alias, so a slice and a segment by the same property do not clash.
	var joins []string
	expr := func(name, x string) (key, label string) {
		if u, ok := timeSlices[name]; ok {
			k := fmt.Sprintf("to_char(date_trunc('%s', %s), 'YYYY-MM-DD')", u, date)
			return k, k
		}
		d := dims[name]
		if d.join != "" {
			joins = append(joins, strings.ReplaceAll(d.join, "{x}", x))
		}
		return strings.ReplaceAll(d.key, "{x}", x), strings.ReplaceAll(d.label, "{x}", x)
	}
	sk, sl, gk, gl := "''", "''", "''", "''"
	if q.Slice != "" {
		sk, sl = expr(q.Slice, "1")
	}
	if q.Segment != "" {
		gk, gl = expr(q.Segment, "2")
	}
	value, extra := "1.0", ""
	switch q.Measure {
	case "effort":
		value = "COALESCE(ep.value, 0)::float8"
	case "lead_time":
		value = "EXTRACT(EPOCH FROM (w.completed_at - w.created_at)) / 86400.0"
		extra = " AND w.completed_at IS NOT NULL"
	case "cycle_time":
		// From the first time it moved into a state that is being worked on, to when it was completed.
		joins = append(joins, `JOIN LATERAL (SELECT min(a.created_at) AS at FROM work_item_activity a JOIN states ss ON ss.project_id = w.project_id AND ss.name = a.new_value AND ss.state_group = 'started'
			WHERE a.workspace_id = w.workspace_id AND a.work_item_id = w.id AND a.field = 'state') st ON st.at IS NOT NULL`)
		value = "EXTRACT(EPOCH FROM (w.completed_at - st.at)) / 86400.0"
		extra = " AND w.completed_at IS NOT NULL"
	case "issue_age":
		value = "EXTRACT(EPOCH FROM ($NOW::timestamptz - w.created_at)) / 86400.0"
		extra = " AND s.state_group IN ('backlog', 'unstarted', 'started')"
	}
	args := []any{a.WorkspaceID, ids, s.now()}
	value = strings.ReplaceAll(value, "$NOW", "$3")
	where := "w.workspace_id = $1 AND w.project_id = ANY($2) AND w.archived_at IS NULL AND w.deleted_at IS NULL AND $3::timestamptz IS NOT NULL" + extra
	if date == "w.completed_at" {
		where += " AND w.completed_at IS NOT NULL"
	}
	if from != nil {
		args = append(args, *from)
		where += fmt.Sprintf(" AND %s >= $%d", date, len(args))
	}
	if to != nil {
		args = append(args, to.AddDate(0, 0, 1))
		where += fmt.Sprintf(" AND %s < $%d", date, len(args))
	}
	if t := strings.TrimSpace(q.Q); t != "" {
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(t)+"%")
		where += fmt.Sprintf(" AND w.title ILIKE $%d", len(args))
	}
	sql := fmt.Sprintf(`SELECT %s::text, %s::text, %s::text, %s::text, (%s)::float8
FROM work_items w
JOIN states s ON s.id = w.state_id
JOIN projects p ON p.id = w.project_id
LEFT JOIN estimate_points ep ON ep.id = w.estimate_point_id
%s
WHERE %s
LIMIT 200000`, sk, sl, gk, gl, value, strings.Join(joins, "\n"), where)

	rows, err := s.Pool.Query(ctx, sql, args...)
	if err != nil {
		return res, err
	}
	defer rows.Close()
	type slice struct {
		label string
		all   []float64
		seg   map[string][]float64
	}
	slices := map[string]*slice{}
	series := map[string]string{}
	for rows.Next() {
		var k, l, g, gl2 string
		var v float64
		if err := rows.Scan(&k, &l, &g, &gl2, &v); err != nil {
			return res, err
		}
		sx := slices[k]
		if sx == nil {
			sx = &slice{label: l, seg: map[string][]float64{}}
			slices[k] = sx
		}
		sx.all = append(sx.all, v)
		if q.Segment != "" {
			sx.seg[g] = append(sx.seg[g], v)
			series[g] = gl2
		}
	}
	if err := rows.Err(); err != nil {
		return res, err
	}
	timeBased := timeSlices[q.Slice] != ""
	agg := func(vals []float64) (float64, *Stats) {
		if res.Unit == "days" {
			st := stats(vals)
			return round(st.P50), &st
		}
		var sum float64
		for _, v := range vals {
			sum += v
		}
		return sum, nil
	}
	for k, sx := range slices {
		v, st := agg(sx.all)
		row := Row{Key: k, Label: sx.label, Value: v, Items: len(sx.all), Stats: st}
		if row.Label == "" {
			row.Label = none(q.Slice)
		}
		if q.Segment != "" {
			row.Cells = map[string]float64{}
			for g, vals := range sx.seg {
				cv, _ := agg(vals)
				row.Cells[g] = cv
			}
		}
		res.Rows = append(res.Rows, row)
	}
	sort.Slice(res.Rows, func(i, j int) bool {
		x, y := res.Rows[i], res.Rows[j]
		if timeBased || q.Slice == "" {
			return x.Key < y.Key
		}
		if x.Value != y.Value {
			return x.Value > y.Value
		}
		return strings.ToLower(x.Label) < strings.ToLower(y.Label)
	})
	if !timeBased && len(res.Rows) > 50 {
		res.Rows = res.Rows[:50]
	}
	for g, l := range series {
		if l == "" {
			l = none(q.Segment)
		}
		res.Series = append(res.Series, Series{Key: g, Label: l})
	}
	sort.Slice(res.Series, func(i, j int) bool {
		return strings.ToLower(res.Series[i].Label) < strings.ToLower(res.Series[j].Label)
	})
	var all []float64
	for _, sx := range slices {
		all = append(all, sx.all...)
	}
	res.Total, _ = agg(all)
	return res, nil
}

func none(dim string) string {
	switch dim {
	case "assignee":
		return "Unassigned"
	case "":
		return ""
	}
	return "None"
}

func round(f float64) float64 { return math.Round(f*100) / 100 }

// stats gives the mean and the percentiles of values, in days, rounded to 2 places.
func stats(v []float64) Stats {
	if len(v) == 0 {
		return Stats{}
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	var sum float64
	for _, x := range s {
		sum += x
	}
	pct := func(p float64) float64 {
		// linear between the closest ranks
		r := p * float64(len(s)-1)
		lo := int(math.Floor(r))
		hi := int(math.Ceil(r))
		return round(s[lo] + (s[hi]-s[lo])*(r-float64(lo)))
	}
	return Stats{Mean: round(sum / float64(len(s))), P25: pct(.25), P50: pct(.5), P75: pct(.75), P95: pct(.95)}
}
