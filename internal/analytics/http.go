package analytics

import (
	"context"
	"encoding/csv"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// FromRequest reads a query from the address.
func FromRequest(r *http.Request) Query {
	g := r.URL.Query().Get
	q := Query{Measure: g("measure"), Date: g("date"), From: g("from"), To: g("to"), Slice: g("slice"), Segment: g("segment"), Q: g("q")}
	if p := strings.TrimSpace(g("projects")); p != "" {
		q.Projects = strings.Split(p, ",")
	}
	return q
}

// MaxExportRows caps one CSV export.
const MaxExportRows = 50000

// csvCell stops a spreadsheet from running what a person typed: text that starts like a formula is quoted.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ExportCSV writes the work items of the projects the person can see (all, or the ones asked for) as CSV.
func (s *Service) ExportCSV(ctx context.Context, a tenant.Actor, refs []string, w http.ResponseWriter) error {
	ids, err := s.scope(ctx, a, refs)
	if err != nil {
		return err
	}
	rows, err := s.Pool.Query(ctx, `
SELECT p.identifier || '-' || w.sequence, w.title, s.name, s.state_group, w.priority,
  COALESCE((SELECT string_agg(COALESCE(NULLIF(u.name, ''), u.email::text), '; ' ORDER BY COALESCE(NULLIF(u.name, ''), u.email::text)) FROM work_item_assignees x JOIN users u ON u.id = x.user_id WHERE x.work_item_id = w.id), ''),
  COALESCE((SELECT string_agg(l.name, '; ' ORDER BY l.name) FROM work_item_labels x JOIN labels l ON l.id = x.label_id WHERE x.work_item_id = w.id), ''),
  COALESCE(to_char(w.start_date, 'YYYY-MM-DD'), ''), COALESCE(to_char(w.due_date, 'YYYY-MM-DD'), ''),
  to_char(w.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), COALESCE(to_char(w.completed_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), ''),
  COALESCE(ep.label, '')
FROM work_items w JOIN states s ON s.id = w.state_id JOIN projects p ON p.id = w.project_id
LEFT JOIN estimate_points ep ON ep.id = w.estimate_point_id
WHERE w.workspace_id = $1 AND w.project_id = ANY($2::uuid[]) AND w.archived_at IS NULL AND w.deleted_at IS NULL
ORDER BY p.identifier, w.sequence
LIMIT $3`, a.WorkspaceID, ids, MaxExportRows)
	if err != nil {
		return err
	}
	defer rows.Close()
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="work-items-`+time.Now().UTC().Format("2006-01-02")+`.csv"`)
	h.Set("Cache-Control", "no-store")
	out := csv.NewWriter(w)
	_ = out.Write([]string{"Identifier", "Title", "State", "State group", "Priority", "Assignees", "Labels", "Start date", "Due date", "Created", "Completed", "Estimate"})
	for rows.Next() {
		c := make([]string, 12)
		if err := rows.Scan(&c[0], &c[1], &c[2], &c[3], &c[4], &c[5], &c[6], &c[7], &c[8], &c[9], &c[10], &c[11]); err != nil {
			return err
		}
		for i := range c {
			c[i] = csvCell(c[i])
		}
		if err := out.Write(c); err != nil {
			return err
		}
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return err
	}
	return rows.Err()
}

// Mount registers the routes.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	r.Get("/analytics", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		res, err := s.Run(r.Context(), actor(r), FromRequest(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, res)
		return nil
	}))
	r.Get("/work-items/export.csv", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var refs []string
		if p := strings.TrimSpace(r.URL.Query().Get("projects")); p != "" {
			refs = strings.Split(p, ",")
		}
		return s.ExportCSV(r.Context(), actor(r), refs, w)
	}))
}
