package workitems

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

const maxTemplates = 50

// Template is the API shape of a work item template.
type Template struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Priority    string    `json:"priority"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toTemplate(t workitemsdb.WorkItemTemplate) Template {
	return Template{t.ID, t.Name, t.Title, t.Description, t.Priority, t.UpdatedAt}
}

// TemplateInput is what a template is made or changed with; a missing field keeps its value on a change.
type TemplateInput struct {
	Name        *string `json:"name"`
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Priority    *string `json:"priority"`
}

func checkTemplate(in TemplateInput, creating bool) error {
	fields := map[string]string{}
	if in.Name != nil {
		n := strings.TrimSpace(*in.Name)
		if n == "" || utf8.RuneCountInString(n) > 100 {
			fields["name"] = "required, at most 100 characters"
		}
		*in.Name = n
	} else if creating {
		fields["name"] = "required, at most 100 characters"
	}
	if in.Title != nil && utf8.RuneCountInString(*in.Title) > 500 {
		fields["title"] = "at most 500 characters"
	}
	if in.Description != nil && len(*in.Description) > 100000 {
		fields["description"] = "too long"
	}
	if in.Priority != nil && !priorities[*in.Priority] {
		fields["priority"] = "urgent, high, medium, low or none"
	}
	if len(fields) > 0 {
		return httpx.Validation("invalid template", fields)
	}
	return nil
}

// ListTemplates returns a project's templates by name. Anyone who can see the project may read them.
func (s *Service) ListTemplates(ctx context.Context, a tenant.Actor, projectRef string) ([]Template, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ListTemplates(ctx, workitemsdb.ListTemplatesParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Template, 0, len(rows))
	for _, t := range rows {
		out = append(out, toTemplate(t))
	}
	return out, nil
}

// CreateTemplate adds a template. Only a project admin may.
func (s *Service) CreateTemplate(ctx context.Context, a tenant.Actor, projectRef string, in TemplateInput) (Template, error) {
	if err := checkTemplate(in, true); err != nil {
		return Template{}, err
	}
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin)
	if err != nil {
		return Template{}, err
	}
	q := workitemsdb.New(s.Pool)
	n, err := q.CountTemplates(ctx, workitemsdb.CountTemplatesParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return Template{}, err
	}
	if n >= maxTemplates {
		return Template{}, httpx.Validation("too many templates", map[string]string{"name": "at most 50 templates in a project"})
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	pr := "none"
	if in.Priority != nil {
		pr = *in.Priority
	}
	t, err := q.InsertTemplate(ctx, workitemsdb.InsertTemplateParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Name: *in.Name, Title: str(in.Title), Description: str(in.Description), Priority: pr, CreatedBy: a.UserID})
	if isUnique(err) {
		return Template{}, httpx.Validation("invalid template", map[string]string{"name": "a template with this name exists"})
	}
	return toTemplate(t), err
}

// UpdateTemplate changes a template. Only a project admin may.
func (s *Service) UpdateTemplate(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID, in TemplateInput) (Template, error) {
	if err := checkTemplate(in, false); err != nil {
		return Template{}, err
	}
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin)
	if err != nil {
		return Template{}, err
	}
	opt := func(p *string) pgtype.Text {
		if p == nil {
			return pgtype.Text{}
		}
		return pgtype.Text{String: *p, Valid: true}
	}
	t, err := workitemsdb.New(s.Pool).UpdateTemplate(ctx, workitemsdb.UpdateTemplateParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id, Name: opt(in.Name), Title: opt(in.Title), Description: opt(in.Description), Priority: opt(in.Priority)})
	if isNoRows(err) {
		return Template{}, httpx.NotFound()
	}
	if isUnique(err) {
		return Template{}, httpx.Validation("invalid template", map[string]string{"name": "a template with this name exists"})
	}
	return toTemplate(t), err
}

// DeleteTemplate removes a template. Only a project admin may.
func (s *Service) DeleteTemplate(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) error {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin)
	if err != nil {
		return err
	}
	n, err := workitemsdb.New(s.Pool).DeleteTemplate(ctx, workitemsdb.DeleteTemplateParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound()
	}
	return nil
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// starterTemplate is a ready-made template a project can add with one click.
type starterTemplate struct{ Name, Description string }

var starterTemplates = []starterTemplate{
	{"Task", "## Objective\n\n\n## Deliverable\n\n\n## Acceptance\n\n- [ ] \n"},
	{"Bug", "## Steps to reproduce\n\n1. \n\n## Expected\n\n\n## Actual\n\n\n## Environment\n\n- \n"},
	{"Feature", "## Problem\n\n\n## Scope\n\n- \n\n## Out of scope\n\n- \n\n## Acceptance\n\n- [ ] \n"},
	{"Idea", "## Problem\n\n\n## Hypothesis\n\n\n## Next step\n\n"},
	{"Content", "## Audience\n\n\n## Hook\n\n\n## Key message\n\n\n## CTA\n\n"},
	{"Campaign", "## Audience\n\n\n## Offer\n\n\n## Channels\n\n- \n\n## KPI\n\n- \n\n## Constraints\n\n- \n"},
	{"Research", "## Question\n\n\n## Evidence\n\n- \n\n## Recommendation\n\n"},
	{"Decision", "Status: Proposed | Approved | Rejected | Superseded\n\n## Context\n\n\n## Options\n\n- \n\n## Decision\n\n\n## Owner\n\n\n## Consequences\n\n- \n"},
}

// StarterResult says which starter templates were added and which the project already had.
type StarterResult struct {
	Created []string `json:"created"`
	Skipped []string `json:"skipped"`
}

// AddStarterTemplates adds the starter templates (Task, Bug, Feature, Idea, Content, Campaign, Research, Decision) that
// the project does not have yet. A template with the same name (any case) is left as it is. Only a project admin may.
// If the missing ones would not fit under the limit, nothing is added.
func (s *Service) AddStarterTemplates(ctx context.Context, a tenant.Actor, projectRef string) (StarterResult, error) {
	res := StarterResult{Created: []string{}, Skipped: []string{}}
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin)
	if err != nil {
		return res, err
	}
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		res = StarterResult{Created: []string{}, Skipped: []string{}}
		q := workitemsdb.New(tx)
		have, err := q.ListTemplates(ctx, workitemsdb.ListTemplatesParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
		if err != nil {
			return err
		}
		names := map[string]bool{}
		for _, t := range have {
			names[strings.ToLower(t.Name)] = true
		}
		var missing []starterTemplate
		for _, st := range starterTemplates {
			if names[strings.ToLower(st.Name)] {
				res.Skipped = append(res.Skipped, st.Name)
			} else {
				missing = append(missing, st)
			}
		}
		if len(have)+len(missing) > maxTemplates {
			return httpx.Validation("too many templates", map[string]string{"name": "at most 50 templates in a project"})
		}
		for _, st := range missing {
			if _, err := q.InsertTemplate(ctx, workitemsdb.InsertTemplateParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Name: st.Name, Title: "", Description: st.Description, Priority: "none", CreatedBy: a.UserID}); err != nil {
				return err
			}
			res.Created = append(res.Created, st.Name)
		}
		return nil
	})
	return res, err
}

// FindTemplate returns a template of a project by id or by name (any case). Anyone who can see the project may.
func (s *Service) FindTemplate(ctx context.Context, a tenant.Actor, projectRef, ref string) (Template, error) {
	list, err := s.ListTemplates(ctx, a, projectRef)
	if err != nil {
		return Template{}, err
	}
	for _, t := range list {
		if t.ID.String() == ref {
			return t, nil
		}
	}
	for _, t := range list {
		if strings.EqualFold(t.Name, strings.TrimSpace(ref)) {
			return t, nil
		}
	}
	return Template{}, httpx.Validation("invalid template", map[string]string{"template": "no template with this name or id in the project; use list_templates"})
}
