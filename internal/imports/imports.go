// Package imports brings work items into a project from a CSV file: a plain one, or an export of Jira or Plane.
// A person sees a preview first, and an import can be undone: what it made goes to the trash.
package imports

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/imports/importsdb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
)

// Limits of one import.
const (
	MaxBytes = 5 << 20
	MaxRows  = 1000
)

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
	ListStates(ctx context.Context, a tenant.Actor, ref string) ([]projects.State, error)
}

// Items is the part of the work items module this one needs.
type Items interface {
	Create(ctx context.Context, a tenant.Actor, projectRef string, in workitems.CreateInput) (workitems.WorkItem, error)
	ListLabels(ctx context.Context, a tenant.Actor, projectRef string) ([]workitems.Label, error)
	CreateLabel(ctx context.Context, a tenant.Actor, projectRef, name, color string) (workitems.Label, error)
	SetItemLabels(ctx context.Context, a tenant.Actor, projectRef string, seq int32, labels []uuid.UUID) ([]uuid.UUID, error)
	DeleteItem(ctx context.Context, a tenant.Actor, projectRef string, seq int32) error
}

// Service holds the import use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
	Items    Items
}

// Row is one row of the file as it would be imported.
type Row struct {
	Line        int      `json:"line"` // the line in the file, the header being line 1
	Title       string   `json:"title"`
	State       string   `json:"state"`
	Priority    string   `json:"priority"`
	Labels      []string `json:"labels"`
	Assignees   []string `json:"assignees"`
	StartDate   string   `json:"start_date"`
	DueDate     string   `json:"due_date"`
	Problems    []string `json:"problems"` // what stops this row from being imported
	Warnings    []string `json:"warnings"` // what is dropped or changed, the row still comes in
	Description string   `json:"-"`
	stateID     *uuid.UUID
	assigneeIDs []uuid.UUID
}

// Preview is what an import would do.
type Preview struct {
	Format  string `json:"format"`
	Total   int    `json:"total"`
	Valid   int    `json:"valid"`
	Invalid int    `json:"invalid"`
	Rows    []Row  `json:"rows"` // the first 100
}

// Record is a finished import.
type Record struct {
	ID        uuid.UUID `json:"id"`
	Format    string    `json:"format"`
	Status    string    `json:"status"`
	Created   int       `json:"created"`
	Skipped   int       `json:"skipped"`
	CreatedAt time.Time `json:"created_at"`
}

// Outcome is the answer to running an import.
type Outcome struct {
	Record
	Problems []string `json:"problems"` // what happened to the rows that were skipped
}

// aliases are the column names each format uses for a field, lower case.
var aliases = map[string]map[string][]string{
	"csv": {
		"title": {"title", "name", "summary"}, "description": {"description"}, "state": {"state", "status"}, "priority": {"priority"},
		"labels": {"labels", "label"}, "assignees": {"assignees", "assignee"}, "start": {"start_date", "start date"}, "due": {"due_date", "due date", "target date"},
	},
	"jira": {
		"title": {"summary"}, "description": {"description"}, "state": {"status"}, "priority": {"priority"},
		"labels": {"labels"}, "assignees": {"assignee"}, "start": {"start date", "start_date"}, "due": {"due date", "due_date"},
	},
	"plane": {
		"title": {"name"}, "description": {"description"}, "state": {"state"}, "priority": {"priority"},
		"labels": {"labels"}, "assignees": {"assignee", "assignees"}, "start": {"start date"}, "due": {"target date"},
	},
}

var jiraPriority = map[string]string{"highest": "urgent", "blocker": "urgent", "critical": "urgent", "high": "high", "major": "high", "medium": "medium", "normal": "medium", "low": "low", "minor": "low", "lowest": "low", "trivial": "low"}
var priorities = map[string]bool{"urgent": true, "high": true, "medium": true, "low": true, "none": true}

var dateLayouts = []string{"2006-01-02", "2006-01-02 15:04:05", time.RFC3339, "02/Jan/06 3:04 PM", "02/Jan/2006", "1/2/2006", "01/02/2006", "2 Jan 2006"}

func parseDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	for _, l := range dateLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

func split(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == ',' || r == '|' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// read parses the file into rows, before anything is looked up in the project.
func read(format, content string) ([]Row, error) {
	al, ok := aliases[format]
	if !ok {
		return nil, httpx.Validation("invalid import", map[string]string{"format": "csv, jira or plane"})
	}
	if len(content) > MaxBytes {
		return nil, httpx.Validation("the file is too big", map[string]string{"content": "at most 5 MB"})
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(content, "\ufeff")))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil {
		return nil, httpx.Validation("this is not a CSV file with a header row", map[string]string{"content": "the first line must name the columns"})
	}
	col := map[string][]int{} // field -> columns (Jira repeats Labels)
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(h))
		for field, names := range al {
			for _, n := range names {
				if h == n {
					col[field] = append(col[field], i)
				}
			}
		}
	}
	if len(col["title"]) == 0 {
		return nil, httpx.Validation("no column for the title", map[string]string{"content": "the header needs a " + strings.Join(al["title"], ", or ") + " column"})
	}
	get := func(rec []string, field string) []string {
		var out []string
		for _, i := range col[field] {
			if i < len(rec) && strings.TrimSpace(rec[i]) != "" {
				out = append(out, strings.TrimSpace(rec[i]))
			}
		}
		return out
	}
	first := func(rec []string, field string) string {
		if v := get(rec, field); len(v) > 0 {
			return v[0]
		}
		return ""
	}
	var rows []Row
	line := 1
	for {
		rec, err := r.Read()
		line++
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			rows = append(rows, Row{Line: line, Problems: []string{"this line could not be read"}})
			continue
		}
		if len(strings.TrimSpace(strings.Join(rec, ""))) == 0 {
			continue
		}
		if len(rows) >= MaxRows {
			return nil, httpx.Validation("too many rows", map[string]string{"content": fmt.Sprintf("at most %d rows an import", MaxRows)})
		}
		row := Row{Line: line, Title: first(rec, "title"), Description: first(rec, "description"), State: first(rec, "state"), Priority: strings.ToLower(first(rec, "priority")),
			StartDate: first(rec, "start"), DueDate: first(rec, "due"), Labels: []string{}, Assignees: []string{}, Problems: []string{}, Warnings: []string{}}
		for _, l := range get(rec, "labels") {
			row.Labels = append(row.Labels, split(l)...)
		}
		for _, a := range get(rec, "assignees") {
			row.Assignees = append(row.Assignees, split(a)...)
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (s *Service) plan(ctx context.Context, a tenant.Actor, project, format, content string) (projects.Ref, []Row, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.Admin)
	if err != nil {
		return p, nil, err
	}
	rows, err := read(format, content)
	if err != nil {
		return p, nil, err
	}
	states, err := s.Projects.ListStates(ctx, a, project)
	if err != nil {
		return p, nil, err
	}
	byName := map[string]uuid.UUID{}
	var def uuid.UUID
	for _, st := range states {
		byName[strings.ToLower(st.Name)] = st.ID
		if st.IsDefault {
			def = st.ID
		}
	}
	q := importsdb.New(s.Pool)
	for i := range rows {
		r := &rows[i]
		if len(r.Problems) > 0 {
			continue
		}
		if r.Title == "" {
			r.Problems = append(r.Problems, "the title is empty")
		} else if len(r.Title) > 500 {
			r.Problems = append(r.Problems, "the title is longer than 500 characters")
		}
		if format == "jira" {
			if v, ok := jiraPriority[r.Priority]; ok {
				r.Priority = v
			}
		}
		switch {
		case r.Priority == "":
			r.Priority = "none"
		case !priorities[r.Priority]:
			r.Warnings = append(r.Warnings, "the priority "+r.Priority+" is not known; it becomes none")
			r.Priority = "none"
		}
		if id, ok := byName[strings.ToLower(r.State)]; ok {
			r.stateID = &id
		} else {
			if r.State != "" {
				r.Warnings = append(r.Warnings, "no state named "+r.State+"; it goes to the default state")
			}
			if def != uuid.Nil {
				d := def
				r.stateID = &d
			}
		}
		for _, f := range []struct {
			v     *string
			label string
		}{{&r.StartDate, "start date"}, {&r.DueDate, "due date"}} {
			d, ok := parseDate(*f.v)
			if !ok {
				r.Warnings = append(r.Warnings, "the "+f.label+" "+*f.v+" is not a date; it is left out")
			}
			*f.v = d
		}
		if r.StartDate != "" && r.DueDate != "" && r.StartDate > r.DueDate {
			r.Warnings = append(r.Warnings, "the start date is after the due date; the start date is left out")
			r.StartDate = ""
		}
		for _, who := range r.Assignees {
			id, err := q.MemberByEmail(ctx, importsdb.MemberByEmailParams{WorkspaceID: a.WorkspaceID, Lower: who})
			if err != nil {
				r.Warnings = append(r.Warnings, who+" is not a member (assignees are found by email); left out")
				continue
			}
			r.assigneeIDs = append(r.assigneeIDs, id)
		}
	}
	return p, rows, nil
}

// Preview says what an import of the file would do, without doing it.
func (s *Service) Preview(ctx context.Context, a tenant.Actor, project, format, content string) (Preview, error) {
	_, rows, err := s.plan(ctx, a, project, format, content)
	if err != nil {
		return Preview{}, err
	}
	out := Preview{Format: format, Total: len(rows), Rows: []Row{}}
	for _, r := range rows {
		if len(r.Problems) > 0 {
			out.Invalid++
		} else {
			out.Valid++
		}
	}
	for i, r := range rows {
		if i >= 100 {
			break
		}
		out.Rows = append(out.Rows, r)
	}
	return out, nil
}

func rec(r importsdb.Import) Record {
	return Record{ID: r.ID, Format: r.Format, Status: r.Status, Created: int(r.Created), Skipped: int(r.Skipped), CreatedAt: r.CreatedAt}
}

// Run imports the rows that have no problem. A row that fails is skipped and reported, and the rest go on.
func (s *Service) Run(ctx context.Context, a tenant.Actor, project, format, content string) (Outcome, error) {
	p, rows, err := s.plan(ctx, a, project, format, content)
	if err != nil {
		return Outcome{}, err
	}
	labels := map[string]uuid.UUID{}
	existing, err := s.Items.ListLabels(ctx, a, project)
	if err != nil {
		return Outcome{}, err
	}
	for _, l := range existing {
		labels[strings.ToLower(l.Name)] = l.ID
	}
	var made []int32
	var problems []string
	skipped := 0
	for _, r := range rows {
		if len(r.Problems) > 0 {
			skipped++
			problems = append(problems, fmt.Sprintf("line %d: %s", r.Line, strings.Join(r.Problems, "; ")))
			continue
		}
		in := workitems.CreateInput{Title: r.Title, Description: r.Description, StateID: r.stateID, Priority: r.Priority, Assignees: r.assigneeIDs}
		if r.StartDate != "" {
			d := r.StartDate
			in.StartDate = &d
		}
		if r.DueDate != "" {
			d := r.DueDate
			in.DueDate = &d
		}
		wi, err := s.Items.Create(ctx, a, project, in)
		if err != nil {
			skipped++
			msg := "could not be created"
			var he *httpx.Error
			if errors.As(err, &he) {
				msg = he.Message
			}
			problems = append(problems, fmt.Sprintf("line %d: %s", r.Line, msg))
			continue
		}
		made = append(made, wi.Sequence)
		var ids []uuid.UUID
		for _, name := range r.Labels {
			id, ok := labels[strings.ToLower(name)]
			if !ok {
				l, err := s.Items.CreateLabel(ctx, a, project, name, "")
				if err != nil {
					continue
				}
				id = l.ID
				labels[strings.ToLower(name)] = id
			}
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			_, _ = s.Items.SetItemLabels(ctx, a, project, wi.Sequence, ids)
		}
	}
	q := importsdb.New(s.Pool)
	row, err := q.Insert(ctx, importsdb.InsertParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Format: format, Created: int32(len(made)), Skipped: int32(skipped), CreatedBy: a.UserID}) // #nosec G115 -- at most MaxRows
	if err != nil {
		return Outcome{}, err
	}
	for _, seq := range made {
		if err := q.AddItem(ctx, importsdb.AddItemParams{ImportID: row.ID, Sequence: seq}); err != nil {
			return Outcome{}, err
		}
	}
	if problems == nil {
		problems = []string{}
	}
	return Outcome{Record: rec(row), Problems: problems}, nil
}

// List returns the imports of a project, newest first.
func (s *Service) List(ctx context.Context, a tenant.Actor, project string) ([]Record, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.Admin)
	if err != nil {
		return nil, err
	}
	rows, err := importsdb.New(s.Pool).List(ctx, importsdb.ListParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	out := make([]Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, rec(r))
	}
	return out, err
}

// Undo moves the work items an import made to the trash.
func (s *Service) Undo(ctx context.Context, a tenant.Actor, project string, id uuid.UUID) (Record, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, tenant.Admin)
	if err != nil {
		return Record{}, err
	}
	q := importsdb.New(s.Pool)
	r, err := q.Get(ctx, importsdb.GetParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, httpx.NotFound()
	}
	if err != nil {
		return Record{}, err
	}
	if r.Status == "undone" {
		return Record{}, httpx.Conflict("this import was undone already", nil)
	}
	seqs, err := q.Items(ctx, id)
	if err != nil {
		return Record{}, err
	}
	for _, seq := range seqs {
		if err := s.Items.DeleteItem(ctx, a, project, seq); err != nil {
			var he *httpx.Error
			if errors.As(err, &he) && he.Status == http.StatusNotFound {
				continue // gone already
			}
			return Record{}, err
		}
	}
	if err := q.MarkUndone(ctx, importsdb.MarkUndoneParams{WorkspaceID: a.WorkspaceID, ID: id}); err != nil {
		return Record{}, err
	}
	r.Status = "undone"
	return rec(r), nil
}

// Mount registers the routes.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	ref := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	type body struct {
		Format  string `json:"format"`
		Content string `json:"content"`
	}
	r.Post("/projects/{ref}/imports/preview", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in body
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Preview(r.Context(), actor(r), ref(r), in.Format, in.Content)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Post("/projects/{ref}/imports", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in body
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Run(r.Context(), actor(r), ref(r), in.Format, in.Content)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Get("/projects/{ref}/imports", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/projects/{ref}/imports/{id}/undo", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		v, err := s.Undo(r.Context(), actor(r), ref(r), id)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
}
