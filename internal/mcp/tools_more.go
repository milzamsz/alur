package mcp

import (
	"alur.work/v2/internal/analytics"
	"context"
	"fmt"

	"github.com/google/uuid"

	"alur.work/v2/internal/auditapi"
	"alur.work/v2/internal/customers"
	"alur.work/v2/internal/planning"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/page"
	"alur.work/v2/internal/tenant"
)

// RegisterMore adds update_label, rename_workspace, create_cycles, get_cycle_report, search, list_activity and get_billing.
func RegisterMore(s *Server, d Deps) {
	s.Register("list_activity", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		items, next, err := auditapi.List(ctx, d.Pool, a, page.Limit(fmt.Sprint(in.int("limit", 0)), 50, 200), in.str("cursor"), "")
		if err != nil {
			return "", nil, err
		}
		out := map[string]any{"items": items, "next_cursor": nil}
		if next != "" {
			out["next_cursor"] = next
		}
		return fmt.Sprintf("%d activity events.", len(items)), out, nil
	})
	s.Register("move_work_item", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		code, seq, err := d.workItemKey(ctx, a, in.str("work_item"))
		if err != nil {
			return "", nil, err
		}
		r, err := d.WorkItems.Move(ctx, a, code, seq, in.str("project"), in.bool("include_sub_items"))
		if err != nil {
			return "", nil, err
		}
		msg := "Moved " + r.Moved[0].From + " to " + r.WorkItem.Identifier + "."
		if len(r.Moved) > 1 {
			msg = fmt.Sprintf("Moved %d work items; %s", len(r.Moved), msg)
		}
		return msg, r, nil
	})
	s.Register("create_milestone", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		var items []string
		if in.has("work_items") {
			items = in.strs("work_items")
			if items == nil {
				items = []string{}
			}
		}
		m, err := d.Planning.CreateMilestone(ctx, a, in.str("project"), in.str("module"), in.str("name"), in.str("description"), in.str("target_date"), items)
		if err != nil {
			return "", nil, err
		}
		return "Created milestone " + m.Name + ".", m, nil
	})
	s.Register("query_insight", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		if u := in.str("unit"); u != "" && u != "items" {
			return "", nil, httpx.Validation("this argument is not available yet in this version", map[string]string{"unit": "not supported yet"})
		}
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		q := analytics.Query{Measure: in.str("measure"), Date: in.str("date"), From: in.str("from"), To: in.str("to"), Slice: in.str("slice"), Segment: in.str("segment"), Q: in.str("q"), Projects: in.strs("projects")}
		r, err := d.Analytics.Run(ctx, a, q)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%s: %.4g %s in %d slices.", r.Measure, r.Total, r.Unit, len(r.Rows)), r, nil
	})
	s.Register("list_milestones", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		g, err := d.Planning.ListMilestones(ctx, a, in.str("project"), in.str("module"))
		if err != nil {
			return "", nil, err
		}
		n := 0
		for _, x := range g {
			n += len(x.Milestones)
		}
		return fmt.Sprintf("%d milestones.", n), map[string]any{"modules": g}, nil
	})
	s.Register("post_update", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		if in.str("project") == "" || in.str("module") == "" {
			return "", nil, httpx.Validation("a module is needed", map[string]string{"module": "name the project and the module the update is about"})
		}
		u, err := d.Planning.PostModuleUpdate(ctx, a, in.str("project"), in.str("module"), in.str("health"), in.str("body"))
		if err != nil {
			return "", nil, err
		}
		return "Posted an update on " + u.Module.Name + ": " + u.Health + ".", u, nil
	})
	s.Register("list_updates", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		if tab := in.str("tab"); tab != "" && tab != "recent" {
			return "", nil, httpx.Validation("this feed is not available yet", map[string]string{"tab": "only recent is supported yet"})
		}
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		var list []planning.Update
		if in.str("module") != "" {
			if in.str("project") == "" {
				return "", nil, httpx.Validation("a project is needed", map[string]string{"project": "name the project of the module"})
			}
			list, err = d.Planning.ListModuleUpdates(ctx, a, in.str("project"), in.str("module"))
		} else {
			list, err = d.Planning.UpdatesFeed(ctx, a)
		}
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%d updates.", len(list)), map[string]any{"items": list}, nil
	})
	s.Register("add_customer_request", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		cust, perr := uuid.Parse(in.str("customer_id"))
		if perr != nil {
			return "", nil, httpx.Validation("invalid id", map[string]string{"customer_id": "a customer id is required"})
		}
		var mod uuid.NullUUID
		if v := in.str("module_id"); v != "" {
			id, perr := uuid.Parse(v)
			if perr != nil {
				return "", nil, httpx.Validation("invalid id", map[string]string{"module_id": "not a valid id"})
			}
			mod = uuid.NullUUID{UUID: id, Valid: true}
		}
		r, err := d.Customers.AddRequest(ctx, a, cust, in.str("work_item"), mod, in.str("body"), in.bool("important"), customers.SourceAPI)
		if err != nil {
			return "", nil, err
		}
		return "Recorded a request from " + r.Customer.Name + ".", r, nil
	})
	s.Register("list_customer_requests", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		var f customers.Filter
		for k, dst := range map[string]*uuid.NullUUID{"customer_id": &f.CustomerID, "module_id": &f.ModuleID} {
			if v := in.str(k); v != "" {
				id, perr := uuid.Parse(v)
				if perr != nil {
					return "", nil, httpx.Validation("invalid id", map[string]string{k: "not a valid id"})
				}
				*dst = uuid.NullUUID{UUID: id, Valid: true}
			}
		}
		f.WorkItem, f.Important = in.str("work_item"), in.bool("important")
		list, err := d.Customers.ListRequests(ctx, a, f)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%d customer requests.", len(list)), map[string]any{"items": list}, nil
	})
	s.Register("get_billing", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		if a.Role != tenant.RoleOwner {
			return "", nil, httpx.Forbidden("only workspace owners can view billing")
		}
		st, err := d.Billing.Status(ctx, a)
		if err != nil {
			return "", nil, err
		}
		return "The workspace is " + st.Status + ".", st, nil
	})
	s.Register("update_label", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := d.labelID(ctx, c, in.str("project"), in.str("label"))
		if err != nil {
			return "", nil, err
		}
		l, err := d.WorkItems.UpdateLabel(ctx, a, in.str("project"), id, in.optional("name"), in.optional("color"))
		if err != nil {
			return "", nil, err
		}
		return "Updated label " + l.Name + ".", l, nil
	})
	s.Register("rename_workspace", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		if err := d.Membership.Rename(ctx, a, in.str("name")); err != nil {
			return "", nil, err
		}
		return "Renamed the workspace to " + in.str("name") + ".", map[string]any{"slug": a.Slug, "name": in.str("name")}, nil
	})
	s.Register("create_cycles", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		cycles, err := d.Planning.CreateCycles(ctx, a, in.str("project"), in.str("name_prefix"), in.str("first_start_date"), in.int("length_days", 0), in.int("count", 0))
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Created %d cycles.", len(cycles)), map[string]any{"items": cycles}, nil
	})
	s.Register("get_cycle_report", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		r, err := d.Planning.CycleReport(ctx, a, in.str("project"), in.str("cycle"))
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%s: %.1f%% success over %d work items.", r.Cycle.Name, r.Success, r.Scope), r, nil
	})
	s.Register("search", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		hits, err := d.Search.Run(ctx, a, in.str("query"), in.str("mode"))
		if err != nil {
			return "", nil, err
		}
		if hits == nil {
			return "No results.", map[string]any{"items": []any{}}, nil
		}
		return fmt.Sprintf("%d results.", len(hits)), map[string]any{"items": hits}, nil
	})
	_ = httpx.NotFound
}
