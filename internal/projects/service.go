// Package projects owns projects, their states and per-project access.
package projects

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/audit"
	"alur.work/v2/internal/governance"
	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects/projectsdb"
	"alur.work/v2/internal/tenant"
)

var identifierRE = regexp.MustCompile(`^[A-Z0-9]{1,10}$`)

// Project is the API shape of a project.
type Project struct {
	ID            uuid.UUID       `json:"id"`
	Identifier    string          `json:"identifier"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Icon          string          `json:"icon"`
	Visibility    string          `json:"visibility"`
	LeadID        *uuid.UUID      `json:"lead_id"`
	Features      json.RawMessage `json:"features"`
	FeatureLabels json.RawMessage `json:"feature_labels"`
	Archived      bool            `json:"archived"`
	Role          string          `json:"role,omitempty"`
	Cover         string          `json:"cover"`
	Timezone      string          `json:"timezone"`
	DefaultLayout string          `json:"default_layout"` // list, board, table, calendar or timeline: how work items open
	CreatedAt     time.Time       `json:"created_at"`
	LeadName      string          `json:"lead_name"` // the lead's name, or their address when they gave none; empty with no lead
}

// Covers are the pictures a project card can wear; the app draws them. Empty means it picks one from the code.
var covers = map[string]bool{"": true, "leaf": true, "stones": true, "dusk": true, "ocean": true, "sand": true, "rose": true, "slate": true, "forest": true}

func toProject(p projectsdb.Project, role string) Project {
	var lead *uuid.UUID
	if p.LeadID.Valid {
		l := uuid.UUID(p.LeadID.UUID)
		lead = &l
	}
	return Project{ID: p.ID, Identifier: p.Identifier, Name: p.Name, Description: p.Description, Icon: p.Icon, Visibility: p.Visibility, LeadID: lead,
		Features: p.Features, FeatureLabels: p.FeatureLabels, Archived: p.ArchivedAt.Valid, Role: role, Cover: p.Cover, Timezone: p.Timezone, DefaultLayout: p.DefaultLayout, CreatedAt: p.CreatedAt}
}

// Service holds the project use cases. Every method takes the Actor and asks
// the tenant policy; nothing here compares roles.
type Service struct {
	Pool *pgxpool.Pool
	// Events receives project.created, project.updated and project.deleted-style
	// events inside the transaction that changed the project. Nil disables them.
	Events EventSink
}

// EventSink records a domain event in the caller's transaction.
type EventSink interface {
	Emit(ctx context.Context, tx pgx.Tx, workspaceID uuid.UUID, eventType string, payload any) error
}

func (s *Service) emit(ctx context.Context, tx pgx.Tx, ws uuid.UUID, typ string, payload any) error {
	if s.Events == nil {
		return nil
	}
	return s.Events.Emit(ctx, tx, ws, typ, payload)
}

// CreateInput is what a person supplies to make a project.
type CreateInput struct {
	Identifier  string
	Name        string
	Description string
	Icon        string
	Visibility  string
	Cover       string
	Lead        string // the user id of the lead, or empty for none
}

var defaultStates = []struct {
	Name, Group, Color string
	Default            bool
}{
	{"Backlog", "backlog", "#a1a1aa", true},
	{"Todo", "unstarted", "#71717a", false},
	{"In Progress", "started", "#f59e0b", false},
	{"Done", "completed", "#22c55e", false},
	{"Cancelled", "cancelled", "#ef4444", false},
}

func validateIdentifier(id string) (string, error) {
	id = strings.ToUpper(strings.TrimSpace(id))
	if !identifierRE.MatchString(id) {
		return "", httpx.Validation("invalid project code", map[string]string{"identifier": "1 to 10 letters or digits"})
	}
	return id, nil
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// Create makes a project, makes the creator its admin and seeds the default states.
func (s *Service) Create(ctx context.Context, a tenant.Actor, in CreateInput) (Project, error) {
	if !a.CanCreateProject() {
		return Project{}, httpx.Forbidden("guests cannot create projects")
	}
	pol, err := governance.Load(ctx, s.Pool, a.WorkspaceID)
	if err != nil {
		return Project{}, err
	}
	if !pol.MayCreateProject(a) {
		return Project{}, httpx.Forbidden("this workspace lets only owners and admins create projects")
	}
	fields := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		fields["name"] = "required, at most 120 characters"
	}
	if in.Visibility == "" {
		in.Visibility = "public"
	}
	if in.Visibility != "public" && in.Visibility != "private" {
		fields["visibility"] = "public or private"
	}
	if !covers[in.Cover] {
		fields["cover"] = "one of the covers offered"
	}
	if len([]rune(in.Icon)) > 8 {
		fields["icon"] = "an emoji"
	}
	var lead uuid.NullUUID
	if in.Lead != "" {
		l, perr := uuid.Parse(in.Lead)
		if perr != nil {
			fields["lead"] = "a member of the workspace"
		} else {
			lead = uuid.NullUUID{UUID: l, Valid: true}
		}
	}
	id, err := validateIdentifier(in.Identifier)
	if err != nil {
		fields["identifier"] = "1 to 10 letters or digits"
	}
	if len(fields) > 0 {
		return Project{}, httpx.Validation("invalid project", fields)
	}
	var out Project
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		taken, err := q.IdentifierTaken(ctx, projectsdb.IdentifierTakenParams{WorkspaceID: a.WorkspaceID, Identifier: id})
		if err != nil {
			return err
		}
		if taken {
			return httpx.Conflict("this project code is taken", map[string]string{"identifier": "taken"})
		}
		if lead.Valid {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, a.WorkspaceID, lead.UUID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				return httpx.Validation("invalid project", map[string]string{"lead": "a member of the workspace"})
			}
		}
		p, err := q.InsertProject(ctx, projectsdb.InsertProjectParams{
			ID: uuid.New(), WorkspaceID: a.WorkspaceID, Identifier: id, Name: in.Name,
			Description: in.Description, Icon: in.Icon, Visibility: in.Visibility, CreatedBy: a.UserID,
			LeadID: lead, Cover: in.Cover,
		})
		if err != nil {
			return err
		}
		if err := q.UpsertProjectMember(ctx, projectsdb.UpsertProjectMemberParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, UserID: a.UserID, Role: "admin"}); err != nil {
			return err
		}
		for i, st := range defaultStates {
			if _, err := q.InsertState(ctx, projectsdb.InsertStateParams{
				ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Name: st.Name,
				StateGroup: st.Group, Color: st.Color, Sequence: int32(i), IsDefault: st.Default,
			}); err != nil {
				return err
			}
		}
		out = toProject(p, "admin")
		return s.emit(ctx, tx, a.WorkspaceID, "project.created", map[string]any{"project_id": p.ID, "identifier": p.Identifier, "actor_id": a.UserID})
	})
	if isUnique(err) {
		return Project{}, httpx.Conflict("this project code is taken", map[string]string{"identifier": "taken"})
	}
	if err == nil {
		one := []Project{out}
		s.nameLeads(ctx, one)
		out = one[0]
	}
	return out, err
}

// List returns the projects the actor may see.
func (s *Service) List(ctx context.Context, a tenant.Actor, includeArchived bool) ([]Project, error) {
	rows, err := projectsdb.New(s.Pool).ListProjects(ctx, projectsdb.ListProjectsParams{
		UserID: a.UserID, WorkspaceID: a.WorkspaceID, IncludeArchived: includeArchived, WorkspaceRole: a.Role,
	})
	if err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(rows))
	for _, r := range rows {
		p := projectsdb.Project{ID: r.ID, WorkspaceID: r.WorkspaceID, Identifier: r.Identifier, Name: r.Name,
			Description: r.Description, Icon: r.Icon, Visibility: r.Visibility, LeadID: r.LeadID,
			Features: r.Features, FeatureLabels: r.FeatureLabels, ArchivedAt: r.ArchivedAt, Cover: r.Cover, Timezone: r.Timezone, DefaultLayout: r.DefaultLayout, CreatedAt: r.CreatedAt}
		out = append(out, toProject(p, r.ProjectRole.String))
	}
	s.nameLeads(ctx, out)
	return out, nil
}

// nameLeads fills in the name of each project's lead, in one query. A lead who cannot be read is left unnamed.
func (s *Service) nameLeads(ctx context.Context, ps []Project) {
	var ids []uuid.UUID
	for _, p := range ps {
		if p.LeadID != nil {
			ids = append(ids, *p.LeadID)
		}
	}
	if len(ids) == 0 {
		return
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, coalesce(nullif(name, ''), email::text) FROM users WHERE id = ANY($1)`, ids)
	if err != nil {
		return
	}
	defer rows.Close()
	names := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var n string
		if rows.Scan(&id, &n) == nil {
			names[id] = n
		}
	}
	for i := range ps {
		if ps[i].LeadID != nil {
			ps[i].LeadName = names[*ps[i].LeadID]
		}
	}
}

// load resolves ref (a UUID, a code or an old code) and checks the action.
// Without View access the project looks like it does not exist.
func (s *Service) load(ctx context.Context, q *projectsdb.Queries, a tenant.Actor, ref string, act tenant.Action) (projectsdb.Project, string, error) {
	var p projectsdb.Project
	var err error
	if id, perr := uuid.Parse(ref); perr == nil {
		p, err = q.GetProjectByID(ctx, projectsdb.GetProjectByIDParams{WorkspaceID: a.WorkspaceID, ID: id})
	} else {
		p, err = q.ResolveProject(ctx, projectsdb.ResolveProjectParams{WorkspaceID: a.WorkspaceID, Upper: ref})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return p, "", httpx.NotFound()
	}
	if err != nil {
		return p, "", err
	}
	role, err := q.GetProjectRole(ctx, projectsdb.GetProjectRoleParams{ProjectID: p.ID, UserID: a.UserID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return p, "", err
	}
	acc := tenant.ProjectAccess{Visibility: p.Visibility, ProjectRole: role}
	if !a.Can(tenant.View, acc) {
		return p, "", httpx.NotFound()
	}
	if !a.Can(act, acc) {
		return p, "", httpx.Forbidden("you do not have permission to do this")
	}
	return p, role, nil
}

// Get returns one project.
func (s *Service) Get(ctx context.Context, a tenant.Actor, ref string) (Project, error) {
	p, role, err := s.load(ctx, projectsdb.New(s.Pool), a, ref, tenant.View)
	if err != nil {
		return Project{}, err
	}
	one := []Project{toProject(p, role)}
	s.nameLeads(ctx, one)
	return one[0], nil
}

// UpdateInput holds the optional changes. A nil pointer leaves the field alone.
type UpdateInput struct {
	Name          *string
	Description   *string
	Icon          *string
	Visibility    *string
	Features      map[string]bool
	FeatureLabels map[string]string
	Cover         *string
	Timezone      *string
	DefaultLayout *string
	Lead          *string // a member's user id; empty takes the lead away; nil leaves it
}

// Update changes project settings. It needs project admin.
func (s *Service) Update(ctx context.Context, a tenant.Actor, ref string, in UpdateInput) (Project, error) {
	var out Project
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, role, err := s.load(ctx, q, a, ref, tenant.Admin)
		if err != nil {
			return err
		}
		fields := map[string]string{}
		params := projectsdb.UpdateProjectParams{WorkspaceID: a.WorkspaceID, ID: p.ID}
		if in.Name != nil {
			n := strings.TrimSpace(*in.Name)
			if n == "" || len(n) > 120 {
				fields["name"] = "required, at most 120 characters"
			}
			params.Name = pgtype.Text{String: n, Valid: true}
		}
		if in.Description != nil {
			params.Description = pgtype.Text{String: *in.Description, Valid: true}
		}
		if in.Icon != nil {
			params.Icon = pgtype.Text{String: *in.Icon, Valid: true}
		}
		if in.Visibility != nil {
			if *in.Visibility != "public" && *in.Visibility != "private" {
				fields["visibility"] = "public or private"
			}
			params.Visibility = pgtype.Text{String: *in.Visibility, Valid: true}
		}
		if in.Cover != nil {
			if !covers[*in.Cover] {
				fields["cover"] = "one of the covers offered"
			}
			params.Cover = pgtype.Text{String: *in.Cover, Valid: true}
		}
		if in.Timezone != nil {
			if _, err := time.LoadLocation(*in.Timezone); err != nil || *in.Timezone == "" || *in.Timezone == "Local" || len(*in.Timezone) > 64 {
				fields["timezone"] = "a time zone such as UTC or Asia/Jakarta"
			}
			params.Timezone = pgtype.Text{String: *in.Timezone, Valid: true}
		}
		if in.DefaultLayout != nil {
			switch *in.DefaultLayout {
			case "list", "board", "table", "calendar", "timeline":
			default:
				fields["default_layout"] = "list, board, table, calendar or timeline"
			}
			params.DefaultLayout = pgtype.Text{String: *in.DefaultLayout, Valid: true}
		}
		if in.Lead != nil {
			params.SetLead = true
			if *in.Lead != "" {
				l, perr := uuid.Parse(*in.Lead)
				var n int
				if perr == nil {
					_ = tx.QueryRow(ctx, `SELECT count(*) FROM workspace_members WHERE workspace_id = $1 AND user_id = $2`, a.WorkspaceID, l).Scan(&n)
				}
				if perr != nil || n == 0 {
					fields["lead"] = "a member of the workspace"
				}
				params.LeadID = uuid.NullUUID{UUID: l, Valid: true}
			}
		}
		if in.Features != nil {
			merged := map[string]bool{}
			_ = json.Unmarshal(p.Features, &merged)
			for k, v := range in.Features {
				if !knownFeature(k) {
					fields["features"] = "unknown feature " + k
				}
				merged[k] = v
			}
			params.Features, _ = json.Marshal(merged)
		}
		if in.FeatureLabels != nil {
			merged := map[string]string{}
			_ = json.Unmarshal(p.FeatureLabels, &merged)
			for k, v := range in.FeatureLabels {
				if !knownFeature(k) || len(v) > 40 {
					fields["feature_labels"] = "unknown feature or label longer than 40 characters"
				}
				if v == "" {
					delete(merged, k)
				} else {
					merged[k] = v
				}
			}
			params.FeatureLabels, _ = json.Marshal(merged)
		}
		if len(fields) > 0 {
			return httpx.Validation("invalid project", fields)
		}
		up, err := q.UpdateProject(ctx, params)
		if err != nil {
			return err
		}
		if in.Visibility != nil && *in.Visibility != p.Visibility {
			if err := audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "project.visibility_changed", "project", p.ID.String(),
				map[string]any{"identifier": p.Identifier, "from": p.Visibility, "to": *in.Visibility}); err != nil {
				return err
			}
		}
		out = toProject(up, role)
		return s.emit(ctx, tx, a.WorkspaceID, "project.updated", map[string]any{"project_id": up.ID, "actor_id": a.UserID})
	})
	return out, err
}

func knownFeature(k string) bool {
	switch k {
	case "views", "pages", "cycles", "modules", "intake", "milestones", "releases", "time":
		return true
	}
	return false
}

// SetArchived archives or restores a project. It needs project admin.
func (s *Service) SetArchived(ctx context.Context, a tenant.Actor, ref string, archived bool) (Project, error) {
	var out Project
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, role, err := s.load(ctx, q, a, ref, tenant.Admin)
		if err != nil {
			return err
		}
		up, err := q.SetProjectArchived(ctx, projectsdb.SetProjectArchivedParams{WorkspaceID: a.WorkspaceID, ID: p.ID, Archived: archived})
		if err != nil {
			return err
		}
		action := "project.restored"
		if archived {
			action = "project.archived"
		}
		if err := audit.Record(ctx, tx, a.WorkspaceID, a.UserID, action, "project", p.ID.String(), map[string]any{"identifier": p.Identifier}); err != nil {
			return err
		}
		out = toProject(up, role)
		return s.emit(ctx, tx, a.WorkspaceID, "project.updated", map[string]any{"project_id": up.ID, "actor_id": a.UserID, "archived": archived})
	})
	return out, err
}

// ChangeIdentifier renames the project code. The old code keeps resolving to
// the project, and no code, old or new, can be reused by another project.
func (s *Service) ChangeIdentifier(ctx context.Context, a tenant.Actor, ref, newID string) (Project, error) {
	id, err := validateIdentifier(newID)
	if err != nil {
		return Project{}, err
	}
	var out Project
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, role, err := s.load(ctx, q, a, ref, tenant.Admin)
		if err != nil {
			return err
		}
		if p.Identifier == id {
			out = toProject(p, role)
			return nil
		}
		taken, err := q.IdentifierTaken(ctx, projectsdb.IdentifierTakenParams{WorkspaceID: a.WorkspaceID, Identifier: id})
		if err != nil {
			return err
		}
		if taken {
			return httpx.Conflict("this project code is taken", map[string]string{"identifier": "taken"})
		}
		if err := q.InsertIdentifierAlias(ctx, projectsdb.InsertIdentifierAliasParams{WorkspaceID: a.WorkspaceID, Identifier: p.Identifier, ProjectID: p.ID}); err != nil {
			return err
		}
		up, err := q.ChangeProjectIdentifier(ctx, projectsdb.ChangeProjectIdentifierParams{WorkspaceID: a.WorkspaceID, ID: p.ID, Identifier: id})
		if err != nil {
			return err
		}
		if err := audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "project.identifier_changed", "project", p.ID.String(), map[string]any{"from": p.Identifier, "to": id}); err != nil {
			return err
		}
		out = toProject(up, role)
		return s.emit(ctx, tx, a.WorkspaceID, "project.updated", map[string]any{"project_id": up.ID, "actor_id": a.UserID, "old_identifier": p.Identifier, "identifier": id})
	})
	if isUnique(err) {
		return Project{}, httpx.Conflict("this project code is taken", map[string]string{"identifier": "taken"})
	}
	return out, err
}

// GrantMember gives a person a role on a project (guests use viewer, commenter or editor).
// Only project admins may grant, and a grant never goes to someone outside the workspace.
func (s *Service) GrantMember(ctx context.Context, a tenant.Actor, ref string, userID uuid.UUID, role string) error {
	switch role {
	case "admin", "member", "editor", "commenter", "viewer":
	default:
		return httpx.Validation("invalid role", map[string]string{"role": "admin, member, editor, commenter or viewer"})
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, _, err := s.load(ctx, q, a, ref, tenant.Admin)
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM workspace_members WHERE workspace_id=$1 AND user_id=$2`, a.WorkspaceID, userID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return httpx.Validation("this person is not in the workspace", map[string]string{"user_id": "not a workspace member"})
		}
		if err := q.UpsertProjectMember(ctx, projectsdb.UpsertProjectMemberParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, UserID: userID, Role: role}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "project.member_granted", "project", p.ID.String(), map[string]any{"user_id": userID, "role": role})
	})
}

// Ref is what other modules need to know about a project they were let into.
type Ref struct {
	ID         uuid.UUID
	Identifier string
	Role       string
	Features   map[string]bool
}

// Enabled reports whether an optional project feature (cycles, modules, ...) is on.
func (r Ref) Enabled(feature string) bool { return r.Features[feature] }

// Authorize resolves ref (a UUID, a code or an old code) and checks that the
// actor may perform act. Other modules call it instead of reading project tables.
// Without View access the project looks like it does not exist.
func (s *Service) Authorize(ctx context.Context, q projectsdb.DBTX, a tenant.Actor, ref string, act tenant.Action) (Ref, error) {
	p, role, err := s.load(ctx, projectsdb.New(q), a, ref, act)
	if err != nil {
		return Ref{}, err
	}
	feats := map[string]bool{}
	_ = json.Unmarshal(p.Features, &feats)
	return Ref{ID: p.ID, Identifier: p.Identifier, Role: role, Features: feats}, nil
}

// State is the API shape of a workflow state.
type State struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Group     string    `json:"state_group"`
	Color     string    `json:"color"`
	IsDefault bool      `json:"is_default"`
}

// ListStates returns a project's states in order. It needs view access.
func (s *Service) ListStates(ctx context.Context, a tenant.Actor, ref string) ([]State, error) {
	p, _, err := s.load(ctx, projectsdb.New(s.Pool), a, ref, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := projectsdb.New(s.Pool).ListStates(ctx, projectsdb.ListStatesParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
	if err != nil {
		return nil, err
	}
	out := make([]State, 0, len(rows))
	for _, r := range rows {
		out = append(out, State{r.ID, r.Name, r.StateGroup, r.Color, r.IsDefault})
	}
	return out, nil
}

// ReorderStates replaces the order of the project's complete state set.
func (s *Service) ReorderStates(ctx context.Context, a tenant.Actor, ref string, ids []uuid.UUID) ([]State, error) {
	var out []State
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, _, err := s.load(ctx, q, a, ref, tenant.Admin)
		if err != nil {
			return err
		}
		// Serialize reorders and wait for inserts through the project foreign key.
		if _, err := q.LockProjectForStateOrder(ctx, projectsdb.LockProjectForStateOrderParams{WorkspaceID: a.WorkspaceID, ID: p.ID}); errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		} else if err != nil {
			return err
		}
		rows, err := q.LockStatesForStateOrder(ctx, projectsdb.LockStatesForStateOrderParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
		if err != nil {
			return err
		}
		mismatch := httpx.Conflict("ids must contain every current project state exactly once", nil)
		if ids == nil || len(ids) != len(rows) {
			return mismatch
		}
		byID := make(map[uuid.UUID]State, len(rows))
		for _, r := range rows {
			byID[r.ID] = State{r.ID, r.Name, r.StateGroup, r.Color, r.IsDefault}
		}
		out = make([]State, 0, len(ids))
		for _, id := range ids {
			st, ok := byID[id]
			if !ok {
				return mismatch
			}
			out = append(out, st)
			delete(byID, id)
		}
		for i, id := range ids {
			if err := q.SetStateSequence(ctx, projectsdb.SetStateSequenceParams{
				Sequence: int32(i), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id,
			}); err != nil {
				return err
			}
		}
		return s.emit(ctx, tx, a.WorkspaceID, "state.changed", map[string]any{"project_id": p.ID, "actor_id": a.UserID})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

var stateGroups = map[string]bool{"backlog": true, "unstarted": true, "started": true, "completed": true, "cancelled": true}

var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func stateInUse(msg string) error {
	return &httpx.Error{Status: 409, Code: "state_in_use", Message: msg}
}

// StateInput holds the optional fields of a state. Default true makes it the
// state new work items start in; the previous default stops being one.
type StateInput struct {
	Name    *string
	Color   *string
	Group   *string
	Default *bool
}

func checkState(in StateInput, creating bool) (map[string]string, error) {
	f := map[string]string{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || len(n) > 40 {
			f["name"] = "required, at most 40 characters"
		}
		*in.Name = n
	}
	if in.Color != nil && *in.Color != "" && !colorRE.MatchString(*in.Color) {
		f["color"] = "a hex color such as #3b82f6"
	}
	if in.Group != nil && !stateGroups[*in.Group] {
		f["group"] = "backlog, unstarted, started, completed or cancelled"
	}
	if creating && (in.Name == nil || in.Group == nil) {
		f["name"], f["group"] = "required", "required"
	}
	if len(f) > 0 {
		return f, httpx.Validation("invalid state", f)
	}
	return f, nil
}

// CreateState adds a state at the end of the project's list. It needs project admin.
func (s *Service) CreateState(ctx context.Context, a tenant.Actor, ref string, in StateInput) (State, error) {
	if _, err := checkState(in, true); err != nil {
		return State{}, err
	}
	var out State
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, _, err := s.load(ctx, q, a, ref, tenant.Admin)
		if err != nil {
			return err
		}
		seq, err := q.NextStateSequence(ctx, projectsdb.NextStateSequenceParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID})
		if err != nil {
			return err
		}
		color := "#a1a1aa"
		if in.Color != nil && *in.Color != "" {
			color = strings.ToLower(*in.Color)
		}
		st, err := q.InsertState(ctx, projectsdb.InsertStateParams{
			ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: p.ID, Name: *in.Name, StateGroup: *in.Group, Color: color, Sequence: seq,
		})
		if err != nil {
			return err
		}
		if in.Default != nil && *in.Default {
			if err := q.ClearDefaultState(ctx, projectsdb.ClearDefaultStateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID}); err != nil {
				return err
			}
			if err := q.MakeDefaultState(ctx, projectsdb.MakeDefaultStateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: st.ID}); err != nil {
				return err
			}
			st.IsDefault = true
		}
		out = State{st.ID, st.Name, st.StateGroup, st.Color, st.IsDefault}
		return s.emit(ctx, tx, a.WorkspaceID, "state.changed", map[string]any{"project_id": p.ID, "state_id": st.ID, "actor_id": a.UserID})
	})
	if isUnique(err) {
		return State{}, httpx.Conflict("a state with this name exists", map[string]string{"name": "taken"})
	}
	return out, err
}

// UpdateState changes a state's name, color or group, or makes it the default.
// Making a state the default is the only way to move the default: "default false" changes nothing.
func (s *Service) UpdateState(ctx context.Context, a tenant.Actor, ref string, id uuid.UUID, in StateInput) (State, error) {
	if _, err := checkState(in, false); err != nil {
		return State{}, err
	}
	var out State
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, _, err := s.load(ctx, q, a, ref, tenant.Admin)
		if err != nil {
			return err
		}
		if _, err := q.GetState(ctx, projectsdb.GetStateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		} else if err != nil {
			return err
		}
		params := projectsdb.UpdateStateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}
		if in.Name != nil {
			params.Name = pgtype.Text{String: *in.Name, Valid: true}
		}
		if in.Color != nil && *in.Color != "" {
			params.Color = pgtype.Text{String: strings.ToLower(*in.Color), Valid: true}
		}
		if in.Group != nil {
			params.StateGroup = pgtype.Text{String: *in.Group, Valid: true}
		}
		st, err := q.UpdateState(ctx, params)
		if err != nil {
			return err
		}
		if in.Default != nil && *in.Default && !st.IsDefault {
			if err := q.ClearDefaultState(ctx, projectsdb.ClearDefaultStateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID}); err != nil {
				return err
			}
			if err := q.MakeDefaultState(ctx, projectsdb.MakeDefaultStateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}); err != nil {
				return err
			}
			st.IsDefault = true
		}
		out = State{st.ID, st.Name, st.StateGroup, st.Color, st.IsDefault}
		return s.emit(ctx, tx, a.WorkspaceID, "state.changed", map[string]any{"project_id": p.ID, "state_id": id, "actor_id": a.UserID})
	})
	if isUnique(err) {
		return State{}, httpx.Conflict("a state with this name exists", map[string]string{"name": "taken"})
	}
	return out, err
}

// DeleteState removes an unused state. The default state and a state that work
// items are in cannot be deleted, and work items are never deleted with it.
func (s *Service) DeleteState(ctx context.Context, a tenant.Actor, ref string, id uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, _, err := s.load(ctx, q, a, ref, tenant.Admin)
		if err != nil {
			return err
		}
		st, err := q.GetState(ctx, projectsdb.GetStateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		if st.IsDefault {
			return stateInUse("this is the project's default state; make another state the default first")
		}
		if err := q.DeleteState(ctx, projectsdb.DeleteStateParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, ID: id}); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23503" { // work items still reference it
				return stateInUse("work items are in this state; move them first")
			}
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "state.changed", map[string]any{"project_id": p.ID, "state_id": id, "actor_id": a.UserID, "deleted": true})
	})
}

// Join makes the caller a member of a public project. It is for members of the workspace; a guest is added by an admin.
func (s *Service) Join(ctx context.Context, a tenant.Actor, ref string) error {
	if a.Role == "guest" {
		return httpx.Forbidden("a guest is added to a project by an admin")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, role, err := s.load(ctx, q, a, ref, tenant.View)
		if err != nil {
			return err
		}
		if p.Visibility != "public" || p.ArchivedAt.Valid {
			return httpx.NotFound() // a private project is joined by invitation only
		}
		if role != "" {
			return nil // already in
		}
		if err := q.UpsertProjectMember(ctx, projectsdb.UpsertProjectMemberParams{WorkspaceID: a.WorkspaceID, ProjectID: p.ID, UserID: a.UserID, Role: "member"}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "project.joined", "project", p.ID.String(), map[string]any{"identifier": p.Identifier})
	})
}

// Leave drops the caller's own place in a project. The last admin cannot leave, and a person who is not in the project
// has nothing to leave.
func (s *Service) Leave(ctx context.Context, a tenant.Actor, ref string) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := projectsdb.New(tx)
		p, role, err := s.load(ctx, q, a, ref, tenant.View)
		if err != nil {
			return err
		}
		if role == "" {
			return httpx.NotFound()
		}
		n, err := q.LeaveProject(ctx, projectsdb.LeaveProjectParams{ProjectID: p.ID, UserID: a.UserID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.Conflict("you are the only admin of this project; make someone else an admin first", nil)
		}
		return audit.Record(ctx, tx, a.WorkspaceID, a.UserID, "project.left", "project", p.ID.String(), map[string]any{"identifier": p.Identifier})
	})
}
