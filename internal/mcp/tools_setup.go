package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"

	"alur.work/v2/internal/membership"
	"alur.work/v2/internal/planning"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
)

// boolArg reads a JSON boolean; absent or null is false, so "never assume it" holds.
func (a args) boolean(k string) bool {
	var b bool
	if v, ok := a[k]; ok {
		_ = json.Unmarshal(v, &b)
	}
	return b
}

// optional turns an optional text argument into a pointer: absent leaves a field alone, "" clears it.
func (a args) optional(k string) *string {
	if !a.has(k) {
		return nil
	}
	v := a.str(k)
	return &v
}

// date turns a date argument into an Opt: "none" and "" clear the date.
func (a args) date(k string) httpx.Opt[string] {
	var o httpx.Opt[string]
	if !a.has(k) {
		return o
	}
	o.Set = true
	if v := a.str(k); v != "" && v != "none" {
		o.Value = &v
	}
	return o
}

func (d Deps) cycleID(ctx context.Context, c Call, project, ref string) (uuid.UUID, error) {
	a, err := d.actor(ctx, c)
	if err != nil {
		return uuid.Nil, err
	}
	items, err := d.Planning.ListCycles(ctx, a, project)
	if err != nil {
		return uuid.Nil, err
	}
	for _, it := range items {
		if it.ID.String() == ref || strings.EqualFold(it.Name, ref) {
			return it.ID, nil
		}
	}
	return uuid.Nil, httpx.NotFound()
}

func (d Deps) moduleID(ctx context.Context, c Call, project, ref string) (uuid.UUID, error) {
	a, err := d.actor(ctx, c)
	if err != nil {
		return uuid.Nil, err
	}
	items, err := d.Planning.ListModules(ctx, a, project)
	if err != nil {
		return uuid.Nil, err
	}
	for _, it := range items {
		if it.ID.String() == ref || strings.EqualFold(it.Name, ref) {
			return it.ID, nil
		}
	}
	return uuid.Nil, httpx.NotFound()
}

func (d Deps) labelID(ctx context.Context, c Call, project, ref string) (uuid.UUID, error) {
	a, err := d.actor(ctx, c)
	if err != nil {
		return uuid.Nil, err
	}
	items, err := d.WorkItems.ListLabels(ctx, a, project)
	if err != nil {
		return uuid.Nil, err
	}
	for _, it := range items {
		if it.ID.String() == ref || strings.EqualFold(it.Name, ref) {
			return it.ID, nil
		}
	}
	return uuid.Nil, httpx.NotFound()
}

// relationType maps the v1 names to the stored ones ("relates" is "relates_to").
func relationType(t string) (string, error) {
	switch t {
	case "blocks", "blocked_by", "duplicates":
		return t, nil
	case "relates":
		return "relates_to", nil
	}
	return "", httpx.Validation("invalid relation", map[string]string{"type": "blocks, blocked_by, relates or duplicates"})
}

// RegisterSetup adds the project, planning, label and relation tools.
func RegisterSetup(s *Server, d Deps) {
	confirmNeeded := func(what string) error {
		return httpx.Validation("this needs confirmation from the user", map[string]string{"confirm": "must be true to " + what + "; ask the user first, never assume it"})
	}
	s.Register("update_project", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		u := projects.UpdateInput{Name: in.optional("name"), Description: in.optional("description"), Icon: in.optional("icon")}
		if in.has("visibility") {
			if !in.boolean("confirm") {
				return "", nil, confirmNeeded("change the visibility")
			}
			v := in.str("visibility")
			u.Visibility = &v
		}
		p, err := d.Projects.Update(ctx, a, in.str("project"), u)
		if err != nil {
			return "", nil, err
		}
		return "Updated project " + p.Name + ".", p, nil
	})
	archive := func(on bool) Handler {
		return func(ctx context.Context, c Call) (string, any, error) {
			in := args(c.Args)
			if on && !in.boolean("confirm") {
				return "", nil, confirmNeeded("archive the project")
			}
			a, err := d.actor(ctx, c)
			if err != nil {
				return "", nil, err
			}
			p, err := d.Projects.SetArchived(ctx, a, in.str("project"), on)
			if err != nil {
				return "", nil, err
			}
			if on {
				return "Archived project " + p.Name + ".", p, nil
			}
			return "Restored project " + p.Name + ".", p, nil
		}
	}
	s.Register("archive_project", archive(true))
	s.Register("restore_project", archive(false))

	s.Register("create_module", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		m, err := d.Planning.CreateModule(ctx, a, in.str("project"), in.str("name"), in.str("description"), "")
		if err != nil {
			return "", nil, err
		}
		return "Created module " + m.Name + ".", m, nil
	})
	s.Register("update_module", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := d.moduleID(ctx, c, in.str("project"), in.str("module"))
		if err != nil {
			return "", nil, err
		}
		m, err := d.Planning.UpdateModule(ctx, a, in.str("project"), id, in.optional("name"), in.optional("description"), in.optional("status"))
		if err != nil {
			return "", nil, err
		}
		return "Updated module " + m.Name + ".", m, nil
	})
	s.Register("delete_module", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := d.moduleID(ctx, c, in.str("project"), in.str("module"))
		if err != nil {
			return "", nil, err
		}
		if err := d.Planning.DeleteModule(ctx, a, in.str("project"), id); err != nil {
			return "", nil, err
		}
		return "Deleted the module. Its work items were kept.", map[string]any{"deleted": true}, nil
	})
	s.Register("create_cycle", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		start, end := in.str("start_date"), in.str("end_date")
		cy, err := d.Planning.CreateCycle(ctx, a, in.str("project"), planning.CycleInput{Name: in.str("name"), Description: in.str("description"), StartDate: &start, EndDate: &end})
		if err != nil {
			return "", nil, err
		}
		return "Created cycle " + cy.Name + ".", cy, nil
	})
	s.Register("update_cycle", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := d.cycleID(ctx, c, in.str("project"), in.str("cycle"))
		if err != nil {
			return "", nil, err
		}
		cy, err := d.Planning.UpdateCycle(ctx, a, in.str("project"), id, in.optional("name"), in.optional("description"), in.date("start_date"), in.date("end_date"))
		if err != nil {
			return "", nil, err
		}
		return "Updated cycle " + cy.Name + ".", cy, nil
	})

	s.Register("create_label", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		l, err := d.WorkItems.CreateLabel(ctx, a, in.str("project"), in.str("name"), in.str("color"))
		if err != nil {
			return "", nil, err
		}
		return "Created label " + l.Name + ".", l, nil
	})
	s.Register("delete_label", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := d.labelID(ctx, c, in.str("project"), in.str("label"))
		if err != nil {
			return "", nil, err
		}
		if err := d.WorkItems.DeleteLabel(ctx, a, in.str("project"), id); err != nil {
			return "", nil, err
		}
		return "Deleted the label. Work items were kept.", map[string]any{"deleted": true}, nil
	})

	relation := func(add bool) Handler {
		return func(ctx context.Context, c Call) (string, any, error) {
			in := args(c.Args)
			a, err := d.actor(ctx, c)
			if err != nil {
				return "", nil, err
			}
			code, seq, err := d.workItemKey(ctx, a, in.str("work_item"))
			if err != nil {
				return "", nil, err
			}
			kind, err := relationType(in.str("type"))
			if err != nil {
				return "", nil, err
			}
			if add {
				err = d.WorkItems.AddRelation(ctx, a, code, seq, in.str("other"), kind)
			} else {
				err = d.WorkItems.RemoveRelation(ctx, a, code, seq, in.str("other"))
			}
			if err != nil {
				return "", nil, err
			}
			if add {
				return "Linked " + in.str("work_item") + " and " + in.str("other") + ".", map[string]any{"ok": true}, nil
			}
			return "Removed the link.", map[string]any{"ok": true}, nil
		}
	}
	s.Register("add_relation", relation(true))
	s.Register("remove_relation", relation(false))
}

// RegisterMembers adds invite_member.
func RegisterMembers(s *Server, d Deps) {
	s.Register("invite_member", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		inv, err := d.Membership.Invite(ctx, a, membership.InviteInput{Email: in.str("email"), Role: in.str("role")})
		var he *httpx.Error
		if errors.As(err, &he) && he.Status == 409 { // v1 names this code already_member
			return "", nil, &httpx.Error{Status: 409, Code: "already_member", Message: he.Message, Fields: he.Fields}
		}
		if err != nil {
			return "", nil, err
		}
		return "Invited " + inv.Email + ".", inv, nil
	})
}
