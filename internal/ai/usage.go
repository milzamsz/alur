package ai

import (
	"context"
	"encoding/csv"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// UsageDay is how many times the assistant answered on one day.
type UsageDay struct {
	Day   string `json:"day"`
	Count int    `json:"count"`
}

// UsageBy is a count for a name: a person or an agent.
type UsageBy struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Usage is what the assistant did in a stretch of days, for the person or, for an owner or admin, the workspace.
type Usage struct {
	Scope  string         `json:"scope"`
	Days   []UsageDay     `json:"days"`
	Total  int            `json:"total"`
	Kinds  map[string]int `json:"kinds"`
	Users  []UsageBy      `json:"users"`  // for the workspace: who asked
	Agents []UsageBy      `json:"agents"` // which agents ran
}

// usageFor reads the use of the last days; the workspace's own needs an owner or an admin.
func (s *Service) usageFor(ctx context.Context, a tenant.Actor, scope string, days int) (Usage, error) {
	if scope == "workspace" {
		if err := staff(a); err != nil {
			return Usage{}, err
		}
	}
	since := time.Now().UTC().AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)
	rows, err := s.Pool.Query(ctx, `
		SELECT to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day, kind, count(*)
		FROM ai_usage WHERE workspace_id = $1 AND created_at >= $2 AND ($3 = 'workspace' OR user_id = $4)
		GROUP BY 1, 2 ORDER BY 1`, a.WorkspaceID, since, scope, a.UserID)
	if err != nil {
		return Usage{}, err
	}
	defer rows.Close()
	out := Usage{Scope: scope, Days: []UsageDay{}, Kinds: map[string]int{}, Users: []UsageBy{}, Agents: []UsageBy{}}
	for rows.Next() {
		var day, kind string
		var n int
		if err := rows.Scan(&day, &kind, &n); err != nil {
			return Usage{}, err
		}
		if l := len(out.Days); l > 0 && out.Days[l-1].Day == day {
			out.Days[l-1].Count += n
		} else {
			out.Days = append(out.Days, UsageDay{Day: day, Count: n})
		}
		out.Total += n
		out.Kinds[kind] += n
	}
	if err := rows.Err(); err != nil {
		return Usage{}, err
	}
	by := func(query string, into *[]UsageBy) error {
		rs, err := s.Pool.Query(ctx, query, a.WorkspaceID, since, scope, a.UserID)
		if err != nil {
			return err
		}
		defer rs.Close()
		for rs.Next() {
			var b UsageBy
			if err := rs.Scan(&b.Name, &b.Count); err != nil {
				return err
			}
			*into = append(*into, b)
		}
		return rs.Err()
	}
	if scope == "workspace" {
		if err := by(`SELECT coalesce(nullif(u.name, ''), u.email::text), count(*) FROM ai_usage x JOIN users u ON u.id = x.user_id WHERE x.workspace_id = $1 AND x.created_at >= $2 AND $3 = 'workspace' AND $4::uuid IS NOT NULL GROUP BY 1 ORDER BY 2 DESC, 1`, &out.Users); err != nil {
			return Usage{}, err
		}
	}
	if err := by(`SELECT g.name, count(*) FROM ai_usage x JOIN ai_agents g ON g.id = x.agent_id WHERE x.workspace_id = $1 AND x.created_at >= $2 AND ($3 = 'workspace' OR x.user_id = $4) GROUP BY 1 ORDER BY 2 DESC, 1`, &out.Agents); err != nil {
		return Usage{}, err
	}
	return out, nil
}

func (s *Service) usage(r chi.Router, actor func(*http.Request) tenant.Actor) {
	query := func(r *http.Request) (string, int, error) {
		scope := r.URL.Query().Get("scope")
		if scope == "" {
			scope = "me"
		}
		if scope != "me" && scope != "workspace" {
			return "", 0, httpx.NotFound()
		}
		days := 30
		if v, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && v >= 1 && v <= 365 {
			days = v
		}
		return scope, days, nil
	}
	r.Get("/ai/usage", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		scope, days, err := query(r)
		if err != nil {
			return err
		}
		out, err := s.usageFor(r.Context(), actor(r), scope, days)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, out)
		return nil
	}))
	r.Get("/ai/usage/export.csv", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		scope, days, err := query(r)
		if err != nil {
			return err
		}
		a := actor(r)
		rows, err := s.Pool.Query(r.Context(), `
			SELECT to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), kind, count(*)
			FROM ai_usage WHERE workspace_id = $1 AND created_at >= $2 AND ($3 = 'workspace' OR user_id = $4)
			GROUP BY 1, 2 ORDER BY 1, 2`, a.WorkspaceID, time.Now().UTC().AddDate(0, 0, -(days-1)).Truncate(24*time.Hour), scope, a.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		if scope == "workspace" {
			if err := staff(a); err != nil {
				return err
			}
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="assistant-usage.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"day", "kind", "count"})
		for rows.Next() {
			var day, kind string
			var n int
			if err := rows.Scan(&day, &kind, &n); err != nil {
				return err
			}
			_ = cw.Write([]string{day, kind, strconv.Itoa(n)})
		}
		cw.Flush()
		return rows.Err()
	}))
}
