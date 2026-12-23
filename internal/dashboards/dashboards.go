// Package dashboards owns dashboards: pages of widgets, each a chart of one analytics query.
package dashboards

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/analytics"
	"alur.work/v2/internal/dashboards/dashboardsdb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// MaxWidgets is how many widgets one dashboard holds.
const MaxWidgets = 20

// Insights is the part of the analytics module this one needs.
type Insights interface {
	Validate(q analytics.Query) error
	Run(ctx context.Context, a tenant.Actor, q analytics.Query) (analytics.Result, error)
}

// Service holds the dashboard use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Insights Insights
}

var charts = map[string]bool{"bar": true, "line": true, "donut": true, "number": true}

// Summary is a dashboard in a list.
type Summary struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Visibility string    `json:"visibility"`
	OwnerID    uuid.UUID `json:"owner_id"`
	Mine       bool      `json:"mine"`
	Widgets    int       `json:"widgets"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Widget is a chart on a dashboard. Result is worked out for the person looking; Error says why it could not be.
type Widget struct {
	ID       uuid.UUID         `json:"id"`
	Title    string            `json:"title"`
	Chart    string            `json:"chart"`
	Query    analytics.Query   `json:"query"`
	Position int               `json:"position"`
	Result   *analytics.Result `json:"result"`
	Error    string            `json:"error"`
}

// Dashboard is a dashboard with its widgets.
type Dashboard struct {
	Summary
	WidgetList []Widget `json:"widget_list"`
}

// Input is what a person supplies for a dashboard.
type Input struct {
	Name       *string `json:"name"`
	Visibility *string `json:"visibility"`
}

// WidgetInput is what a person supplies for a widget.
type WidgetInput struct {
	Title    *string          `json:"title"`
	Chart    *string          `json:"chart"`
	Query    *analytics.Query `json:"query"`
	Position *int             `json:"position"`
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func name(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || len(n) > 80 {
		return "", httpx.Validation("invalid dashboard", map[string]string{"name": "required, at most 80 characters"})
	}
	return n, nil
}

func visibility(v string) error {
	if v != "shared" && v != "private" {
		return httpx.Validation("invalid dashboard", map[string]string{"visibility": "shared or private"})
	}
	return nil
}

func sharer(a tenant.Actor) bool { return a.Role != tenant.RoleGuest }

func canChange(a tenant.Actor, d dashboardsdb.Dashboard) error {
	if d.OwnerID == a.UserID {
		return nil
	}
	if d.Visibility == "shared" && (a.Role == tenant.RoleOwner || a.Role == tenant.RoleAdmin) {
		return nil
	}
	return httpx.Forbidden("only the owner or a workspace admin can change this dashboard")
}

func summary(d dashboardsdb.Dashboard, widgets int, me uuid.UUID) Summary {
	return Summary{ID: d.ID, Name: d.Name, Visibility: d.Visibility, OwnerID: d.OwnerID, Mine: d.OwnerID == me, Widgets: widgets, UpdatedAt: d.UpdatedAt}
}

// List returns the shared dashboards and the person's own private ones.
func (s *Service) List(ctx context.Context, a tenant.Actor) ([]Summary, error) {
	rows, err := dashboardsdb.New(s.Pool).List(ctx, dashboardsdb.ListParams{WorkspaceID: a.WorkspaceID, OwnerID: a.UserID})
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(rows))
	for _, r := range rows {
		out = append(out, summary(dashboardsdb.Dashboard{ID: r.ID, Name: r.Name, Visibility: r.Visibility, OwnerID: r.OwnerID, UpdatedAt: r.UpdatedAt}, int(r.Widgets), a.UserID))
	}
	return out, nil
}

// Create makes a dashboard.
func (s *Service) Create(ctx context.Context, a tenant.Actor, in Input) (Summary, error) {
	if in.Name == nil {
		return Summary{}, httpx.Validation("invalid dashboard", map[string]string{"name": "required"})
	}
	n, err := name(*in.Name)
	if err != nil {
		return Summary{}, err
	}
	vis := "shared"
	if in.Visibility != nil {
		vis = *in.Visibility
	}
	if err := visibility(vis); err != nil {
		return Summary{}, err
	}
	if vis == "shared" && !sharer(a) {
		return Summary{}, httpx.Forbidden("a guest keeps private dashboards")
	}
	d, err := dashboardsdb.New(s.Pool).Insert(ctx, dashboardsdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, Name: n, Visibility: vis, OwnerID: a.UserID})
	if isUnique(err) {
		return Summary{}, httpx.Conflict("a dashboard with this name exists", map[string]string{"name": "taken"})
	}
	return summary(d, 0, a.UserID), err
}

func (s *Service) load(ctx context.Context, a tenant.Actor, id uuid.UUID) (dashboardsdb.Dashboard, error) {
	d, err := dashboardsdb.New(s.Pool).Get(ctx, dashboardsdb.GetParams{WorkspaceID: a.WorkspaceID, ID: id, OwnerID: a.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return d, httpx.NotFound()
	}
	return d, err
}

func (s *Service) widget(ctx context.Context, a tenant.Actor, w dashboardsdb.DashboardWidget) Widget {
	out := Widget{ID: w.ID, Title: w.Title, Chart: w.Chart, Position: int(w.Position)}
	_ = json.Unmarshal(w.Query, &out.Query)
	r, err := s.Insights.Run(ctx, a, out.Query)
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			out.Error = he.Message
		} else {
			out.Error = "could not be measured"
		}
		return out
	}
	out.Result = &r
	return out
}

// Get returns a dashboard with its widgets measured for the person.
func (s *Service) Get(ctx context.Context, a tenant.Actor, id uuid.UUID) (Dashboard, error) {
	d, err := s.load(ctx, a, id)
	if err != nil {
		return Dashboard{}, err
	}
	ws, err := dashboardsdb.New(s.Pool).Widgets(ctx, dashboardsdb.WidgetsParams{WorkspaceID: a.WorkspaceID, DashboardID: id})
	if err != nil {
		return Dashboard{}, err
	}
	out := Dashboard{Summary: summary(d, len(ws), a.UserID), WidgetList: make([]Widget, 0, len(ws))}
	for _, w := range ws {
		out.WidgetList = append(out.WidgetList, s.widget(ctx, a, w))
	}
	return out, nil
}

// Change renames a dashboard or changes who sees it.
func (s *Service) Change(ctx context.Context, a tenant.Actor, id uuid.UUID, in Input) (Summary, error) {
	d, err := s.load(ctx, a, id)
	if err != nil {
		return Summary{}, err
	}
	if err := canChange(a, d); err != nil {
		return Summary{}, err
	}
	p := dashboardsdb.UpdateParams{WorkspaceID: a.WorkspaceID, ID: id}
	if in.Name != nil {
		n, err := name(*in.Name)
		if err != nil {
			return Summary{}, err
		}
		p.Name = pgtype.Text{String: n, Valid: true}
	}
	if in.Visibility != nil {
		if err := visibility(*in.Visibility); err != nil {
			return Summary{}, err
		}
		if *in.Visibility == "shared" && !sharer(a) {
			return Summary{}, httpx.Forbidden("a guest keeps private dashboards")
		}
		p.Visibility = pgtype.Text{String: *in.Visibility, Valid: true}
	}
	u, err := dashboardsdb.New(s.Pool).Update(ctx, p)
	if isUnique(err) {
		return Summary{}, httpx.Conflict("a dashboard with this name exists", map[string]string{"name": "taken"})
	}
	if err != nil {
		return Summary{}, err
	}
	n, err := dashboardsdb.New(s.Pool).CountWidgets(ctx, dashboardsdb.CountWidgetsParams{WorkspaceID: a.WorkspaceID, DashboardID: id})
	return summary(u, int(n), a.UserID), err
}

// Delete removes a dashboard and its widgets.
func (s *Service) Delete(ctx context.Context, a tenant.Actor, id uuid.UUID) error {
	d, err := s.load(ctx, a, id)
	if err != nil {
		return err
	}
	if err := canChange(a, d); err != nil {
		return err
	}
	return dashboardsdb.New(s.Pool).Delete(ctx, dashboardsdb.DeleteParams{WorkspaceID: a.WorkspaceID, ID: id})
}

func (in WidgetInput) check(s *Service) (title, chart pgtype.Text, query []byte, err error) {
	bad := map[string]string{}
	if in.Title != nil {
		t := strings.TrimSpace(*in.Title)
		if t == "" || len(t) > 80 {
			bad["title"] = "required, at most 80 characters"
		}
		title = pgtype.Text{String: t, Valid: true}
	}
	if in.Chart != nil {
		if !charts[*in.Chart] {
			bad["chart"] = "bar, line, donut or number"
		}
		chart = pgtype.Text{String: *in.Chart, Valid: true}
	}
	if in.Query != nil {
		if e := s.Insights.Validate(*in.Query); e != nil {
			var he *httpx.Error
			if errors.As(e, &he) {
				for k, v := range he.Fields {
					bad["query."+k] = v
				}
			} else {
				return title, chart, nil, e
			}
		}
		query, _ = json.Marshal(in.Query)
	}
	if len(bad) > 0 {
		err = httpx.Validation("invalid widget", bad)
	}
	return
}

// AddWidget puts a chart on a dashboard.
func (s *Service) AddWidget(ctx context.Context, a tenant.Actor, id uuid.UUID, in WidgetInput) (Widget, error) {
	d, err := s.load(ctx, a, id)
	if err != nil {
		return Widget{}, err
	}
	if err := canChange(a, d); err != nil {
		return Widget{}, err
	}
	if in.Title == nil || in.Chart == nil || in.Query == nil {
		return Widget{}, httpx.Validation("invalid widget", map[string]string{"title": "title, chart and query are required"})
	}
	title, chart, query, err := in.check(s)
	if err != nil {
		return Widget{}, err
	}
	q := dashboardsdb.New(s.Pool)
	n, err := q.CountWidgets(ctx, dashboardsdb.CountWidgetsParams{WorkspaceID: a.WorkspaceID, DashboardID: id})
	if err != nil {
		return Widget{}, err
	}
	if n >= MaxWidgets {
		return Widget{}, httpx.Validation("too many widgets", map[string]string{"widgets": "a dashboard holds at most 20"})
	}
	w, err := q.InsertWidget(ctx, dashboardsdb.InsertWidgetParams{ID: uuid.New(), DashboardID: id, WorkspaceID: a.WorkspaceID, Title: title.String, Chart: chart.String, Query: query})
	if err != nil {
		return Widget{}, err
	}
	return s.widget(ctx, a, w), nil
}

// ChangeWidget edits a widget.
func (s *Service) ChangeWidget(ctx context.Context, a tenant.Actor, id, wid uuid.UUID, in WidgetInput) (Widget, error) {
	d, err := s.load(ctx, a, id)
	if err != nil {
		return Widget{}, err
	}
	if err := canChange(a, d); err != nil {
		return Widget{}, err
	}
	title, chart, query, err := in.check(s)
	if err != nil {
		return Widget{}, err
	}
	p := dashboardsdb.UpdateWidgetParams{WorkspaceID: a.WorkspaceID, DashboardID: id, ID: wid, Title: title, Chart: chart, Query: query}
	if in.Position != nil {
		if *in.Position < 0 || *in.Position > 1000 {
			return Widget{}, httpx.Validation("invalid widget", map[string]string{"position": "0 to 1000"})
		}
		p.Position = pgtype.Int4{Int32: int32(*in.Position), Valid: true} // #nosec G115 -- bounded above
	}
	w, err := dashboardsdb.New(s.Pool).UpdateWidget(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return Widget{}, httpx.NotFound()
	}
	if err != nil {
		return Widget{}, err
	}
	return s.widget(ctx, a, w), nil
}

// DeleteWidget takes a chart off a dashboard.
func (s *Service) DeleteWidget(ctx context.Context, a tenant.Actor, id, wid uuid.UUID) error {
	d, err := s.load(ctx, a, id)
	if err != nil {
		return err
	}
	if err := canChange(a, d); err != nil {
		return err
	}
	q := dashboardsdb.New(s.Pool)
	if _, err := q.GetWidget(ctx, dashboardsdb.GetWidgetParams{WorkspaceID: a.WorkspaceID, DashboardID: id, ID: wid}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	} else if err != nil {
		return err
	}
	return q.DeleteWidget(ctx, dashboardsdb.DeleteWidgetParams{WorkspaceID: a.WorkspaceID, DashboardID: id, ID: wid})
}

// Mount registers the routes.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	uid := func(r *http.Request, n string) (uuid.UUID, error) {
		v, err := uuid.Parse(chi.URLParam(r, n))
		if err != nil {
			return v, httpx.NotFound()
		}
		return v, nil
	}
	r.Get("/dashboards", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/dashboards", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Create(r.Context(), actor(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Get("/dashboards/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		v, err := s.Get(r.Context(), actor(r), i)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Patch("/dashboards/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		var in Input
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Change(r.Context(), actor(r), i, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/dashboards/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		if err := s.Delete(r.Context(), actor(r), i); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Post("/dashboards/{id}/widgets", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		var in WidgetInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.AddWidget(r.Context(), actor(r), i, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Patch("/dashboards/{id}/widgets/{widget}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		wid, err := uid(r, "widget")
		if err != nil {
			return err
		}
		var in WidgetInput
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.ChangeWidget(r.Context(), actor(r), i, wid, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Delete("/dashboards/{id}/widgets/{widget}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		i, err := uid(r, "id")
		if err != nil {
			return err
		}
		wid, err := uid(r, "widget")
		if err != nil {
			return err
		}
		if err := s.DeleteWidget(r.Context(), actor(r), i, wid); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
