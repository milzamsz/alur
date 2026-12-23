// Package intake owns intake: requests that wait before they are work. They come from a public form or from a
// person, and are accepted into the project as a work item, declined, marked as a duplicate, or put aside.
package intake

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/governance"
	"alur.work/v2/internal/intake/intakedb"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
)

// MaxPending is how many requests wait in one project's intake; the public form stops taking more.
const MaxPending = 500

// Gate is the part of the projects module this one needs.
type Gate interface {
	Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (projects.Ref, error)
}

// Items is the part of the work items module this one needs.
type Items interface {
	Create(ctx context.Context, a tenant.Actor, projectRef string, in workitems.CreateInput) (workitems.WorkItem, error)
	AddComment(ctx context.Context, a tenant.Actor, projectRef string, seq int32, body string) (workitems.Comment, error)
}

// Service holds the intake use cases.
type Service struct {
	Pool     *pgxpool.Pool
	Projects Gate
	Items    Items
	Now      func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Request is the API shape of an intake request.
type Request struct {
	ID             uuid.UUID  `json:"id"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	RequesterName  string     `json:"requester_name"`
	RequesterEmail string     `json:"requester_email"`
	Source         string     `json:"source"`
	Status         string     `json:"status"`
	SnoozedUntil   *time.Time `json:"snoozed_until"`
	WorkItem       *string    `json:"work_item"` // the identifier it became, or the one it duplicates
	DecidedAt      *time.Time `json:"decided_at"`
	DecisionNote   string     `json:"decision_note"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Settings say whether the project takes requests from a public form, and where.
type Settings struct {
	PublicEnabled bool   `json:"public_enabled"`
	Token         string `json:"token"`
}

// NewRequest is what a person or the form supplies.
type NewRequest struct {
	Title          string `json:"title"`
	Description    string `json:"description"`
	RequesterName  string `json:"requester_name"`
	RequesterEmail string `json:"requester_email"`
}

func (n NewRequest) check() (NewRequest, error) {
	bad := map[string]string{}
	n.Title = strings.TrimSpace(n.Title)
	n.RequesterName = strings.TrimSpace(n.RequesterName)
	n.RequesterEmail = strings.TrimSpace(n.RequesterEmail)
	if n.Title == "" || len(n.Title) > 200 {
		bad["title"] = "required, at most 200 characters"
	}
	if len(n.Description) > 5000 {
		bad["description"] = "at most 5000 characters"
	}
	if len(n.RequesterName) > 120 {
		bad["requester_name"] = "at most 120 characters"
	}
	if n.RequesterEmail != "" {
		if a, err := mail.ParseAddress(n.RequesterEmail); err != nil || a.Address != n.RequesterEmail || len(n.RequesterEmail) > 254 {
			bad["requester_email"] = "an email address"
		}
	}
	if len(bad) > 0 {
		return n, httpx.Validation("invalid request", bad)
	}
	return n, nil
}

func (s *Service) need(ctx context.Context, a tenant.Actor, project string, act tenant.Action) (projects.Ref, error) {
	p, err := s.Projects.Authorize(ctx, s.Pool, a, project, act)
	if err != nil {
		return p, err
	}
	if !p.Enabled("intake") {
		return p, httpx.Validation("intake is turned off for this project", map[string]string{"features": "intake is off"})
	}
	return p, nil
}

func (s *Service) out(ctx context.Context, q *intakedb.Queries, r intakedb.IntakeRequest) (Request, error) {
	o := Request{ID: r.ID, Title: r.Title, Description: r.Description, RequesterName: r.RequesterName, RequesterEmail: r.RequesterEmail, Source: r.Source, Status: r.Status, DecisionNote: r.DecisionNote, CreatedAt: r.CreatedAt}
	if r.SnoozedUntil.Valid {
		o.SnoozedUntil = &r.SnoozedUntil.Time
	}
	if r.DecidedAt.Valid {
		o.DecidedAt = &r.DecidedAt.Time
	}
	if r.WorkItemID.Valid {
		if id, err := q.Identifier(ctx, r.WorkItemID.UUID); err == nil {
			k := fmt.Sprintf("%s-%d", id.Identifier, id.Sequence)
			o.WorkItem = &k
		}
	}
	return o, nil
}

// List returns requests by view: pending (waiting), snoozed (put aside for now) or closed (decided).
func (s *Service) List(ctx context.Context, a tenant.Actor, project, view string) ([]Request, error) {
	p, err := s.need(ctx, a, project, tenant.View)
	if err != nil {
		return nil, err
	}
	if view == "" {
		view = "pending"
	}
	if view != "pending" && view != "snoozed" && view != "closed" {
		return nil, httpx.Validation("invalid view", map[string]string{"view": "pending, snoozed or closed"})
	}
	q := intakedb.New(s.Pool)
	rows, err := q.List(ctx, intakedb.ListParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Column3: view})
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		o, err := s.out(ctx, q, r)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, nil
}

// Add records a request typed in by a person with comment access.
func (s *Service) Add(ctx context.Context, a tenant.Actor, project string, in NewRequest) (Request, error) {
	p, err := s.need(ctx, a, project, tenant.Comment)
	if err != nil {
		return Request{}, err
	}
	in, err = in.check()
	if err != nil {
		return Request{}, err
	}
	return s.insert(ctx, a.WorkspaceID, p.ID, in, "manual")
}

func (s *Service) insert(ctx context.Context, ws, project uuid.UUID, in NewRequest, source string) (Request, error) {
	q := intakedb.New(s.Pool)
	n, err := q.CountPending(ctx, project)
	if err != nil {
		return Request{}, err
	}
	if n >= MaxPending {
		return Request{}, httpx.Validation("intake is full", map[string]string{"title": "too many requests are waiting; try again later"})
	}
	r, err := q.Insert(ctx, intakedb.InsertParams{ID: uuid.New(), WorkspaceID: ws, ProjectID: project, Title: in.Title, Description: in.Description, RequesterName: in.RequesterName, RequesterEmail: in.RequesterEmail, Source: source})
	if err != nil {
		return Request{}, err
	}
	return s.out(ctx, q, r)
}

// Decision is what a person decides about a request.
type Decision struct {
	Action      string  `json:"action"` // accept, decline, duplicate, snooze or unsnooze
	Priority    string  `json:"priority"`
	Comment     string  `json:"comment"`
	DuplicateOf string  `json:"duplicate_of"`
	SnoozeUntil *string `json:"snooze_until"` // RFC 3339
}

var priorities = map[string]bool{"urgent": true, "high": true, "medium": true, "low": true, "none": true}

// Decide triages a pending request. It needs edit access.
func (s *Service) Decide(ctx context.Context, a tenant.Actor, project string, id uuid.UUID, d Decision) (Request, error) {
	p, err := s.need(ctx, a, project, tenant.Edit)
	if err != nil {
		return Request{}, err
	}
	d.Comment = strings.TrimSpace(d.Comment)
	if len(d.Comment) > 5000 {
		return Request{}, httpx.Validation("invalid decision", map[string]string{"comment": "at most 5000 characters"})
	}
	q := intakedb.New(s.Pool)
	cur, err := q.Get(ctx, intakedb.GetParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Request{}, httpx.NotFound()
	}
	if err != nil {
		return Request{}, err
	}
	if cur.Status != "pending" {
		return Request{}, httpx.Conflict("this request was already decided", map[string]string{"status": cur.Status})
	}
	decided := func(status string, item uuid.NullUUID) (Request, error) {
		r, err := q.Decide(ctx, intakedb.DecideParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id, Status: status, WorkItemID: item, DecidedBy: uuid.NullUUID{UUID: a.UserID, Valid: true}, DecisionNote: d.Comment})
		if errors.Is(err, pgx.ErrNoRows) {
			return Request{}, httpx.Conflict("this request was already decided", nil)
		}
		if err != nil {
			return Request{}, err
		}
		return s.out(ctx, q, r)
	}
	switch d.Action {
	case "decline":
		return decided("declined", uuid.NullUUID{})
	case "snooze":
		if d.SnoozeUntil == nil {
			return Request{}, httpx.Validation("invalid decision", map[string]string{"snooze_until": "required to snooze"})
		}
		t, err := time.Parse(time.RFC3339, *d.SnoozeUntil)
		if err != nil || !t.After(s.now()) {
			return Request{}, httpx.Validation("invalid decision", map[string]string{"snooze_until": "a time in the future, such as 2026-12-24T09:00:00Z"})
		}
		r, err := q.Snooze(ctx, intakedb.SnoozeParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id, SnoozedUntil: pgtype.Timestamptz{Time: t, Valid: true}})
		if err != nil {
			return Request{}, err
		}
		return s.out(ctx, q, r)
	case "unsnooze":
		r, err := q.Snooze(ctx, intakedb.SnoozeParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
		if err != nil {
			return Request{}, err
		}
		return s.out(ctx, q, r)
	case "duplicate":
		code, seq, ok := workitems.ParseKey(strings.TrimSpace(d.DuplicateOf))
		if !ok || !strings.EqualFold(code, p.Identifier) {
			return Request{}, httpx.Validation("invalid decision", map[string]string{"duplicate_of": "a work item of this project, such as " + p.Identifier + "-12"})
		}
		note := "Duplicate request: " + cur.Title
		if cur.Description != "" {
			note += "\n\n" + cur.Description
		}
		if _, err := s.Items.AddComment(ctx, a, project, seq, note); err != nil {
			var he *httpx.Error
			if errors.As(err, &he) && he.Status == http.StatusNotFound {
				return Request{}, httpx.Validation("invalid decision", map[string]string{"duplicate_of": "no such work item"})
			}
			return Request{}, err
		}
		var wid uuid.NullUUID
		if row, err := s.Pool.Query(ctx, `SELECT id FROM work_items WHERE project_id = $1 AND sequence = $2`, p.ID, seq); err == nil {
			if row.Next() {
				var u uuid.UUID
				if row.Scan(&u) == nil {
					wid = uuid.NullUUID{UUID: u, Valid: true}
				}
			}
			row.Close()
		}
		return decided("duplicate", wid)
	case "accept":
		pr := d.Priority
		if pr == "" {
			pr = "none"
		}
		if !priorities[pr] {
			return Request{}, httpx.Validation("invalid decision", map[string]string{"priority": "urgent, high, medium, low or none"})
		}
		// Claim the request first, so two people accepting it do not make two work items.
		r, err := decided("accepted", uuid.NullUUID{})
		if err != nil {
			return Request{}, err
		}
		desc := cur.Description
		if cur.RequesterName != "" || cur.RequesterEmail != "" {
			who := strings.TrimSpace(cur.RequesterName + " " + cur.RequesterEmail)
			if desc != "" {
				desc += "\n\n"
			}
			desc += "Requested by " + who
		}
		wi, err := s.Items.Create(ctx, a, project, workitems.CreateInput{Title: cur.Title, Description: desc, Priority: pr})
		if err != nil {
			_ = q.Reopen(context.WithoutCancel(ctx), intakedb.ReopenParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
			return Request{}, err
		}
		_ = q.SetWorkItem(ctx, intakedb.SetWorkItemParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id, WorkItemID: uuid.NullUUID{UUID: wi.ID, Valid: true}})
		k := wi.Identifier
		r.WorkItem = &k
		return r, nil
	}
	return Request{}, httpx.Validation("invalid decision", map[string]string{"action": "accept, decline, duplicate, snooze or unsnooze"})
}

// GetSettings says whether the project takes requests from a public form, and its token.
func (s *Service) GetSettings(ctx context.Context, a tenant.Actor, project string) (Settings, error) {
	p, err := s.need(ctx, a, project, tenant.Admin)
	if err != nil {
		return Settings{}, err
	}
	st, err := intakedb.New(s.Pool).GetSettings(ctx, intakedb.GetSettingsParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Settings{}, nil
	}
	return Settings{PublicEnabled: st.PublicEnabled, Token: st.Token}, err
}

// SetSettings turns the public form on or off; rotate makes a new address, and the old one stops working.
func (s *Service) SetSettings(ctx context.Context, a tenant.Actor, project string, enabled, rotate bool) (Settings, error) {
	p, err := s.need(ctx, a, project, tenant.Admin)
	if err != nil {
		return Settings{}, err
	}
	if enabled {
		pol, err := governance.Load(ctx, s.Pool, a.WorkspaceID)
		if err != nil {
			return Settings{}, err
		}
		if !pol.PublicIntake {
			return Settings{}, httpx.Forbidden("this workspace does not allow public forms")
		}
	}
	raw := make([]byte, 18)
	if _, err := rand.Read(raw); err != nil {
		return Settings{}, err
	}
	st, err := intakedb.New(s.Pool).SetSettings(ctx, intakedb.SetSettingsParams{ProjectID: p.ID, WorkspaceID: a.WorkspaceID, Token: hex.EncodeToString(raw), PublicEnabled: enabled, Column5: rotate})
	return Settings{PublicEnabled: st.PublicEnabled, Token: st.Token}, err
}

// PublicForm is what a person sees before filling in the form.
type PublicForm struct {
	Project   string `json:"project"`
	Workspace string `json:"workspace"`
}

func (s *Service) byToken(ctx context.Context, token string) (intakedb.ByTokenRow, error) {
	r, err := intakedb.New(s.Pool).ByToken(ctx, token)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, httpx.NotFound()
	}
	if err != nil {
		return r, err
	}
	feats := map[string]bool{}
	_ = json.Unmarshal(r.Features, &feats)
	if !r.PublicEnabled || !feats["intake"] {
		return r, httpx.NotFound()
	}
	pol, err := governance.Load(ctx, s.Pool, r.WorkspaceID)
	if err != nil {
		return r, err
	}
	if !pol.PublicIntake {
		return r, httpx.NotFound()
	}
	return r, nil
}

// Form says what the public form is for.
func (s *Service) Form(ctx context.Context, token string) (PublicForm, error) {
	r, err := s.byToken(ctx, token)
	return PublicForm{Project: r.ProjectName, Workspace: r.WorkspaceName}, err
}

// Submit takes a request from the public form. A filled-in trap field means a program, which is thanked and ignored.
func (s *Service) Submit(ctx context.Context, token string, in NewRequest, trap string) error {
	r, err := s.byToken(ctx, token)
	if err != nil {
		return err
	}
	if strings.TrimSpace(trap) != "" {
		return nil
	}
	in, err = in.check()
	if err != nil {
		return err
	}
	_, err = s.insert(ctx, r.WorkspaceID, r.ProjectID, in, "form")
	return err
}

// Mount registers the routes of a workspace.
func (s *Service) Mount(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	ref := func(r *http.Request) string { return chi.URLParam(r, "ref") }
	r.Get("/projects/{ref}/intake", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		l, err := s.List(r.Context(), actor(r), ref(r), r.URL.Query().Get("view"))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post("/projects/{ref}/intake", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in NewRequest
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Add(r.Context(), actor(r), ref(r), in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, v)
		return nil
	}))
	r.Post("/projects/{ref}/intake/{id}/decide", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		var in Decision
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.Decide(r.Context(), actor(r), ref(r), id, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Get("/projects/{ref}/intake-settings", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		v, err := s.GetSettings(r.Context(), actor(r), ref(r))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
	r.Put("/projects/{ref}/intake-settings", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			PublicEnabled bool `json:"public_enabled"`
			Rotate        bool `json:"rotate"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		v, err := s.SetSettings(r.Context(), actor(r), ref(r), in.PublicEnabled, in.Rotate)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, v)
		return nil
	}))
}

// MountPublic registers the routes anyone may call, found by the token in the address.
func (s *Service) MountPublic(r chi.Router) {
	r.Get("/public/intake/{token}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		f, err := s.Form(r.Context(), chi.URLParam(r, "token"))
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, f)
		return nil
	}))
	r.Post("/public/intake/{token}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			NewRequest
			Website string `json:"website"` // a trap: people never see this field
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		if err := s.Submit(r.Context(), chi.URLParam(r, "token"), in.NewRequest, in.Website); err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, map[string]bool{"received": true})
		return nil
	}))
}
