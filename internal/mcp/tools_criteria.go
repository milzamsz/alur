package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
)

// RegisterCriteria adds the acceptance criteria tools and list_templates.
func RegisterCriteria(s *Server, d Deps) {
	s.Register("add_criteria", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		item, err := d.WorkItems.Locate(ctx, a, in.str("work_item"), tenant.Edit)
		if err != nil {
			return "", nil, err
		}
		if len(in.strs("items")) == 0 {
			return "", nil, httpx.Validation("invalid criteria", map[string]string{"items": "give at least one text"})
		}
		added, err := d.WorkItems.AddCriteria(ctx, a, item.Project, item.Sequence, in.strs("items"))
		if err != nil {
			return "", nil, err
		}
		all, err := d.WorkItems.ListCriteria(ctx, a, item.Project, item.Sequence)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Added %d criteria to %s-%d (%d in all).", len(added), item.Project, item.Sequence, len(all)), map[string]any{"added": added, "items": all}, nil
	})
	s.Register("update_criterion", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, id, item, err := d.criterionOf(ctx, c, tenant.Edit)
		if err != nil {
			return "", nil, err
		}
		var ch workitems.CriterionChange
		if in.has("text") {
			v := in.str("text")
			ch.Text = &v
		}
		if in.has("done") {
			v := in.bool("done")
			ch.Done = &v
		}
		if ch.Text == nil && ch.Done == nil {
			return "", nil, httpx.Validation("invalid criterion", map[string]string{"text": "give text or done"})
		}
		cr, err := d.WorkItems.UpdateCriterion(ctx, a, item.Project, item.Sequence, id, ch)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Updated a criterion of %s-%d.", item.Project, item.Sequence), cr, nil
	})
	s.Register("remove_criterion", func(ctx context.Context, c Call) (string, any, error) {
		a, id, item, err := d.criterionOf(ctx, c, tenant.Edit)
		if err != nil {
			return "", nil, err
		}
		if err := d.WorkItems.DeleteCriterion(ctx, a, item.Project, item.Sequence, id); err != nil {
			return "", nil, err
		}
		key := fmt.Sprintf("%s-%d", item.Project, item.Sequence)
		return "Removed a criterion of " + key + ".", map[string]any{"removed": true, "work_item": key, "criterion_id": id}, nil
	})
	s.Register("list_templates", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		p, err := d.Projects.Authorize(ctx, d.Pool, a, args(c.Args).str("project"), tenant.View)
		if err != nil {
			return "", nil, err
		}
		l, err := d.WorkItems.ListTemplates(ctx, a, p.ID.String())
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%d templates.", len(l)), map[string]any{"items": l}, nil
	})
}

// criterionOf reads work_item and criterion_id.
func (d Deps) criterionOf(ctx context.Context, c Call, act tenant.Action) (tenant.Actor, uuid.UUID, workitems.Located, error) {
	a, err := d.actor(ctx, c)
	if err != nil {
		return a, uuid.Nil, workitems.Located{}, err
	}
	in := args(c.Args)
	id, perr := uuid.Parse(in.str("criterion_id"))
	if perr != nil {
		return a, id, workitems.Located{}, httpx.Validation("invalid criterion", map[string]string{"criterion_id": "not a criterion id; use get_work_item"})
	}
	item, err := d.WorkItems.Locate(ctx, a, in.str("work_item"), act)
	return a, id, item, err
}

// applyTemplate fills a new work item from a template given by name or id: the title when none is given, the template's
// text before any given description (a blank line between), the priority when none is given.
func (d Deps) applyTemplate(ctx context.Context, a tenant.Actor, project, ref string, ci *workitems.CreateInput) error {
	t, err := d.WorkItems.FindTemplate(ctx, a, project, ref)
	if err != nil {
		return err
	}
	if strings.TrimSpace(ci.Title) == "" {
		ci.Title = t.Title
	}
	switch {
	case t.Description == "":
	case strings.TrimSpace(ci.Description) == "":
		ci.Description = t.Description
	default:
		ci.Description = strings.TrimRight(t.Description, "\n") + "\n\n" + ci.Description
	}
	if ci.Priority == "" {
		ci.Priority = t.Priority
	}
	return nil
}

// RegisterAttention adds get_attention: what needs a look in a project.
func RegisterAttention(s *Server, d Deps) {
	s.Register("get_attention", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		r, err := d.WorkItems.Attention(ctx, a, args(c.Args).str("project"))
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%d blocked, %d urgent, %d overdue, %d stale, %d started without an assignee.",
			r.Blocked.Total, r.Urgent.Total, r.Overdue.Total, r.Stale.Total, r.UnassignedStarted.Total), r, nil
	})
}
