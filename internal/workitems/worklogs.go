package workitems

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// Worklog is time a person logged against a work item.
type Worklog struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	Person    string    `json:"person"`
	Minutes   int       `json:"minutes"`
	WorkedOn  string    `json:"worked_on"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
	Mine      bool      `json:"mine"`
}

// Worklogs is the time logged on a work item and its sum.
type Worklogs struct {
	Items        []Worklog `json:"items"`
	TotalMinutes int       `json:"total_minutes"`
}

func (s *Service) timeProject(ctx context.Context, a tenant.Actor, projectRef string, act tenant.Action) (uuid.UUID, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, act)
	if err != nil {
		return uuid.Nil, err
	}
	if !ref.Enabled("time") {
		return uuid.Nil, httpx.Validation("time tracking is turned off for this project", map[string]string{"features": "time is off"})
	}
	return ref.ID, nil
}

// ListWorklogs returns the time logged on a work item, the newest day first (at most 200), and its sum.
func (s *Service) ListWorklogs(ctx context.Context, a tenant.Actor, projectRef string, seq int32) (Worklogs, error) {
	if _, err := s.timeProject(ctx, a, projectRef, tenant.View); err != nil {
		return Worklogs{}, err
	}
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return Worklogs{}, err
	}
	rows, err := workitemsdb.New(s.Pool).ListWorklogs(ctx, workitemsdb.ListWorklogsParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID})
	if err != nil {
		return Worklogs{}, err
	}
	out := Worklogs{Items: make([]Worklog, 0, len(rows))}
	for _, r := range rows {
		out.TotalMinutes += int(r.Minutes)
		out.Items = append(out.Items, Worklog{r.ID, r.UserID, r.Person, int(r.Minutes), r.WorkedOn.Time.Format("2006-01-02"), r.Note, r.CreatedAt, r.UserID == a.UserID})
	}
	return out, nil
}

// WorklogInput is what is logged. WorkedOn defaults to today.
type WorklogInput struct {
	Minutes  int    `json:"minutes"`
	WorkedOn string `json:"worked_on"`
	Note     string `json:"note"`
}

// AddWorklog logs time on a work item. It needs edit access, and the project must have time tracking on.
func (s *Service) AddWorklog(ctx context.Context, a tenant.Actor, projectRef string, seq int32, in WorklogInput) (Worklog, error) {
	fields := map[string]string{}
	if in.Minutes < 1 || in.Minutes > 1440 {
		fields["minutes"] = "between 1 and 1440 (a day)"
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	day := today
	if in.WorkedOn != "" {
		d, err := time.Parse("2006-01-02", in.WorkedOn)
		switch {
		case err != nil:
			fields["worked_on"] = "use YYYY-MM-DD"
		case d.After(today.AddDate(0, 0, 1)):
			fields["worked_on"] = "not in the future"
		default:
			day = d
		}
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > 200 {
		fields["note"] = "at most 200 characters"
	}
	if len(fields) > 0 {
		return Worklog{}, httpx.Validation("invalid worklog", fields)
	}
	if _, err := s.timeProject(ctx, a, projectRef, tenant.Edit); err != nil {
		return Worklog{}, err
	}
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.Edit)
	if err != nil {
		return Worklog{}, err
	}
	r, err := workitemsdb.New(s.Pool).InsertWorklog(ctx, workitemsdb.InsertWorklogParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, UserID: a.UserID, Minutes: int32(in.Minutes), WorkedOn: pgtype.Date{Time: day, Valid: true}, Note: note}) // #nosec G115 -- in.Minutes was checked above to be 1 to 1440
	if err != nil {
		return Worklog{}, err
	}
	return Worklog{ID: r.ID, UserID: r.UserID, Minutes: int(r.Minutes), WorkedOn: r.WorkedOn.Time.Format("2006-01-02"), Note: r.Note, CreatedAt: r.CreatedAt, Mine: true}, nil
}

// DeleteWorklog removes a log. Its author may, and so may a project admin.
func (s *Service) DeleteWorklog(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) error {
	if _, err := s.timeProject(ctx, a, projectRef, tenant.Edit); err != nil {
		return err
	}
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.Edit)
	if err != nil {
		return err
	}
	q := workitemsdb.New(s.Pool)
	l, err := q.GetWorklog(ctx, workitemsdb.GetWorklogParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id})
	if isNoRows(err) {
		return httpx.NotFound()
	}
	if err != nil {
		return err
	}
	if l.UserID != a.UserID {
		if _, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin); err != nil {
			return err
		}
	}
	return q.DeleteWorklog(ctx, workitemsdb.DeleteWorklogParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id})
}

// TimePerson is the minutes one person logged.
type TimePerson struct {
	UserID  uuid.UUID `json:"user_id"`
	Name    string    `json:"name"`
	Minutes int       `json:"minutes"`
}

// TimeReport is the time logged on a project's work items in a period.
type TimeReport struct {
	From         string       `json:"from"`
	To           string       `json:"to"`
	TotalMinutes int          `json:"total_minutes"`
	People       []TimePerson `json:"people"`
}

// TimeSummary adds up the time logged on a project between two days (inclusive; the last 30 days when left out).
func (s *Service) TimeSummary(ctx context.Context, a tenant.Actor, projectRef, from, to string) (TimeReport, error) {
	pid, err := s.timeProject(ctx, a, projectRef, tenant.View)
	if err != nil {
		return TimeReport{}, err
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	end, start := today, today.AddDate(0, 0, -29)
	fields := map[string]string{}
	if to != "" {
		if d, err := time.Parse("2006-01-02", to); err != nil {
			fields["to"] = "use YYYY-MM-DD"
		} else {
			end = d
		}
	}
	if from != "" {
		if d, err := time.Parse("2006-01-02", from); err != nil {
			fields["from"] = "use YYYY-MM-DD"
		} else {
			start = d
		}
	}
	if len(fields) == 0 && start.After(end) {
		fields["from"] = "not after the end"
	}
	if len(fields) == 0 && end.Sub(start) > 366*24*time.Hour {
		fields["from"] = "at most a year"
	}
	if len(fields) > 0 {
		return TimeReport{}, httpx.Validation("invalid period", fields)
	}
	rows, err := workitemsdb.New(s.Pool).TimeByPerson(ctx, workitemsdb.TimeByPersonParams{WorkspaceID: a.WorkspaceID, ProjectID: pid, FromDay: pgtype.Date{Time: start, Valid: true}, ToDay: pgtype.Date{Time: end, Valid: true}})
	if err != nil {
		return TimeReport{}, err
	}
	out := TimeReport{From: start.Format("2006-01-02"), To: end.Format("2006-01-02"), People: []TimePerson{}}
	for _, r := range rows {
		out.TotalMinutes += int(r.Minutes)
		out.People = append(out.People, TimePerson{r.UserID, r.Person, int(r.Minutes)})
	}
	return out, nil
}
