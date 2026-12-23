package mcp

import (
	"alur.work/v2/internal/analytics"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/billing"
	"alur.work/v2/internal/customers"
	"alur.work/v2/internal/knowledge"
	"alur.work/v2/internal/membership"
	"alur.work/v2/internal/planning"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/proposals"
	"alur.work/v2/internal/search"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/tenant/tenantdb"
	"alur.work/v2/internal/workitems"
)

// Deps are the services the tools call. Tools never read tables themselves, so
// every rule the REST API enforces (access, tenancy, validation) holds here too.
type Deps struct {
	Pool       *pgxpool.Pool
	Projects   *projects.Service
	WorkItems  *workitems.Service
	Planning   *planning.Service
	Knowledge  *knowledge.Service
	Membership *membership.Service
	Search     *search.Service
	Billing    *billing.Service
	Customers  *customers.Service
	Analytics  *analytics.Service
	Proposals  *proposals.Service
}

type args map[string]json.RawMessage

func (a args) str(k string) string {
	var s string
	if v, ok := a[k]; ok {
		_ = json.Unmarshal(v, &s)
	}
	return strings.TrimSpace(s)
}

func (a args) bool(k string) bool {
	var b bool
	if v, ok := a[k]; ok {
		_ = json.Unmarshal(v, &b)
	}
	return b
}

func (a args) has(k string) bool {
	v, ok := a[k]
	return ok && string(v) != "null"
}

func (a args) int(k string, def int) int {
	var n int
	if v, ok := a[k]; ok && json.Unmarshal(v, &n) == nil {
		return n
	}
	return def
}

func (a args) strs(k string) []string {
	var s []string
	if v, ok := a[k]; ok {
		_ = json.Unmarshal(v, &s)
	}
	return s
}

// unsupported refuses arguments the v1 contract has but v2 does not implement yet,
// instead of ignoring them: a model that asks for labels must hear that it got none.
func unsupported(a args, names ...string) error {
	f := map[string]string{}
	for _, n := range names {
		if a.has(n) {
			f[n] = "not supported yet"
		}
	}
	if len(f) > 0 {
		return httpx.Validation("this argument is not available yet in this version", f)
	}
	return nil
}

// actor resolves the workspace argument against the token. A token is bound to
// one workspace; naming another looks like it does not exist.
func (d Deps) actor(ctx context.Context, c Call) (tenant.Actor, error) {
	a := args(c.Args)
	if ws := a.str("workspace"); ws != "" && !strings.EqualFold(ws, c.Token.WorkspaceSlug) {
		return tenant.Actor{}, httpx.NotFound()
	}
	return tenant.Load(ctx, tenantdb.New(d.Pool), c.Token.WorkspaceSlug, c.User.ID)
}

// Register adds the tools implemented so far.
func Register(s *Server, d Deps) {
	s.Register("whoami", func(ctx context.Context, c Call) (string, any, error) {
		return "You are " + c.User.Email + ".", map[string]any{
			"user": map[string]any{"id": c.User.ID, "email": c.User.Email, "name": c.User.Name}, "workspace": c.Token.WorkspaceSlug, "access": c.Token.Scope,
			"server": Build(),
		}, nil
	})
	wsInfo := func(ctx context.Context, c Call) (map[string]any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return nil, err
		}
		var name string
		_ = d.Pool.QueryRow(ctx, `SELECT name FROM workspaces WHERE id = $1`, a.WorkspaceID).Scan(&name)
		return map[string]any{"id": a.WorkspaceID, "slug": a.Slug, "name": name, "role": a.Role}, nil
	}
	s.Register("list_workspaces", func(ctx context.Context, c Call) (string, any, error) {
		w, err := wsInfo(ctx, c)
		if err != nil {
			return "", nil, err
		}
		return "1 workspace.", map[string]any{"items": []any{w}}, nil
	})
	s.Register("get_workspace", func(ctx context.Context, c Call) (string, any, error) {
		w, err := wsInfo(ctx, c)
		if err != nil {
			return "", nil, err
		}
		return "Workspace " + w["name"].(string) + ".", w, nil
	})
	s.Register("list_projects", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		items, err := d.Projects.List(ctx, a, false)
		if err != nil {
			return "", nil, err
		}
		ids := make([]uuid.UUID, len(items))
		for i, p := range items {
			ids[i] = p.ID
		}
		counts, err := d.WorkItems.ProjectCounts(ctx, a, ids)
		if err != nil {
			return "", nil, err
		}
		out := make([]projectView, len(items))
		for i, p := range items {
			out[i] = projectView{Project: p, WorkItemCounts: counts[p.ID]}
		}
		return fmt.Sprintf("%d projects.", len(out)), map[string]any{"items": out}, nil
	})
	s.Register("get_project", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		p, err := d.Projects.Get(ctx, a, args(c.Args).str("project"))
		if err != nil {
			return "", nil, err
		}
		counts, err := d.WorkItems.ProjectCounts(ctx, a, []uuid.UUID{p.ID})
		if err != nil {
			return "", nil, err
		}
		wf, err := d.workflow(ctx, a, p)
		if err != nil {
			return "", nil, err
		}
		return "Project " + p.Name + ".", projectDetail{projectView: projectView{Project: p, WorkItemCounts: counts[p.ID]}, Workflow: wf}, nil
	})
	s.Register("get_work_item", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		w, err := d.WorkItems.GetView(ctx, a, args(c.Args).str("work_item"))
		if err != nil {
			return "", nil, err
		}
		return w.Identifier + ": " + w.Title, w, nil
	})
	s.Register("list_work_items", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		f := workitems.ViewFilter{
			Project: in.str("project"), States: in.strs("state_groups"), Priorities: in.strs("priorities"),
			Cycle: in.str("cycle"), Module: in.str("module"), Parent: in.str("parent"), Items: in.strs("items"),
			Search: in.str("query"), Limit: in.int("limit", workitems.DefaultViewPage), Offset: in.int("offset", 0),
		}
		if f.Assignee, err = d.assignee(ctx, a, in.str("assigned_to")); err != nil {
			return "", nil, err
		}
		p, err := d.WorkItems.ListViews(ctx, a, f)
		if err != nil {
			return "", nil, err
		}
		out := map[string]any{"items": p.Items, "total": p.Total, "limit": p.Limit, "offset": p.Offset, "has_more": false, "next_offset": nil}
		if next := p.Offset + len(p.Items); len(f.Items) == 0 && next < p.Total {
			out["has_more"], out["next_offset"] = true, next
		}
		if len(f.Items) > 0 {
			out["missing"] = append([]string{}, p.Missing...)
		}
		return fmt.Sprintf("%d of %d work items.", len(p.Items), p.Total), out, nil
	})
	s.Register("create_work_item", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		project := in.str("project")
		ci := workitems.CreateInput{Title: in.str("title"), Description: in.str("description"), Priority: in.str("priority")}
		if v := in.str("start_date"); v != "" && v != "none" {
			ci.StartDate = &v
		}
		if v := in.str("due_date"); v != "" && v != "none" {
			ci.DueDate = &v
		}
		if v := in.str("parent"); v != "" && v != "none" {
			code, seq, ok := workitems.ParseKey(v)
			if !ok || !strings.EqualFold(code, project) {
				return "", nil, httpx.Validation("invalid work item", map[string]string{"parent": "use an identifier of this project, such as ALUR-12"})
			}
			ci.ParentSeq = &seq
		}
		if st := in.str("state"); st != "" {
			id, err := d.stateID(ctx, a, project, st)
			if err != nil {
				return "", nil, err
			}
			ci.StateID = &id
		}
		ci.Criteria = in.strs("acceptance_criteria")
		if tpl := in.str("template"); tpl != "" {
			if err := d.applyTemplate(ctx, a, project, tpl, &ci); err != nil {
				return "", nil, err
			}
		}
		var meta itemMeta
		if in.givesMeta() {
			if meta, err = d.resolveMeta(ctx, a, in, project, 0, false); err != nil {
				return "", nil, err
			}
			if meta.assignees != nil {
				ci.Assignees = *meta.assignees
			}
			ci.EstimatePointID = meta.estimate.Value
		}
		w, err := d.WorkItems.Create(ctx, a, project, ci)
		if err != nil {
			return "", nil, err
		}
		// What belongs to other services is set once the item exists; it was all checked above.
		if meta.labels != nil && len(*meta.labels) > 0 {
			if _, err := d.WorkItems.SetItemLabels(ctx, a, project, w.Sequence, *meta.labels); err != nil {
				return "", nil, err
			}
		}
		if meta.cycle.Value != nil {
			if err := d.Planning.SetItemCycle(ctx, a, project, w.Sequence, meta.cycle.Value); err != nil {
				return "", nil, err
			}
		}
		if meta.modules != nil && len(*meta.modules) > 0 {
			if err := d.Planning.SetItemModules(ctx, a, project, w.Sequence, *meta.modules); err != nil {
				return "", nil, err
			}
		}
		v, err := d.WorkItems.ViewOf(ctx, a, w)
		if err != nil {
			return "", nil, err
		}
		return "Created " + w.Identifier + ".", v, nil
	})
	s.Register("update_work_item", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		code, seq, err := d.workItemKey(ctx, a, in.str("work_item"))
		if err != nil {
			return "", nil, err
		}
		var u workitems.UpdateInput
		if in.has("title") {
			v := in.str("title")
			u.Title = &v
		}
		if in.has("description") {
			v := in.str("description")
			u.Description = &v
		}
		if in.has("priority") {
			v := in.str("priority")
			u.Priority = &v
		}
		setDate := func(k string, o *httpx.Opt[string]) {
			if !in.has(k) {
				return
			}
			o.Set = true
			if v := in.str(k); v != "none" && v != "" {
				o.Value = &v
			}
		}
		setDate("start_date", &u.StartDate)
		setDate("due_date", &u.DueDate)
		if in.has("parent") {
			u.Parent.Set = true
			if v := in.str("parent"); v != "none" && v != "" {
				pc, pseq, ok := workitems.ParseKey(v)
				if !ok || !strings.EqualFold(pc, code) {
					return "", nil, httpx.Validation("invalid work item", map[string]string{"parent": "use an identifier of this project, such as ALUR-12"})
				}
				u.Parent.Value = &pseq
			}
		}
		if st := in.str("state"); st != "" {
			id, err := d.stateID(ctx, a, code, st)
			if err != nil {
				return "", nil, err
			}
			u.StateID = &id
		}
		var meta itemMeta
		if in.givesMeta() {
			if meta, err = d.resolveMeta(ctx, a, in, code, seq, true); err != nil {
				return "", nil, err
			}
			u.Assignees, u.EstimatePoint = meta.assignees, meta.estimate
		}
		// The item's own fields go first: they are the ones that can still be refused (a state the workflow does
		// not allow). The rest was checked above and is set after them, and archiving or restoring comes last.
		w, err := d.WorkItems.Update(ctx, a, code, seq, u)
		if err != nil {
			return "", nil, err
		}
		if meta.labels != nil {
			if _, err := d.WorkItems.SetItemLabels(ctx, a, code, seq, *meta.labels); err != nil {
				return "", nil, err
			}
		}
		if meta.cycle.Set {
			if err := d.Planning.SetItemCycle(ctx, a, code, seq, meta.cycle.Value); err != nil {
				return "", nil, err
			}
		}
		if meta.modules != nil {
			if err := d.Planning.SetItemModules(ctx, a, code, seq, *meta.modules); err != nil {
				return "", nil, err
			}
		}
		if meta.archived != nil {
			archive := d.WorkItems.RestoreArchived
			if *meta.archived {
				archive = d.WorkItems.ArchiveItem
			}
			if err := archive(ctx, a, code, seq); err != nil {
				return "", nil, err
			}
		}
		v, err := d.WorkItems.ViewOf(ctx, a, w)
		if err != nil {
			return "", nil, err
		}
		return "Updated " + w.Identifier + ".", v, nil
	})
	s.Register("add_comment", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		in := args(c.Args)
		code, seq, err := d.workItemKey(ctx, a, in.str("work_item"))
		if err != nil {
			return "", nil, err
		}
		cm, err := d.WorkItems.AddComment(ctx, a, code, seq, in.str("body"))
		if err != nil {
			return "", nil, err
		}
		return "Commented on " + code + "-" + fmt.Sprint(seq) + ".", cm, nil
	})
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// stateID finds a state of the project by id or by name, ignoring case.
func (d Deps) stateID(ctx context.Context, a tenant.Actor, project, state string) (uuid.UUID, error) {
	states, err := d.Projects.ListStates(ctx, a, project)
	if err != nil {
		return uuid.Nil, err
	}
	for _, s := range states {
		if s.ID.String() == state || strings.EqualFold(s.Name, state) {
			return s.ID, nil
		}
	}
	return uuid.Nil, httpx.Validation("invalid state", map[string]string{"state": "no such state in this project"})
}

// workItemKey resolves a work_item argument, an identifier (ALUR-12, also one the item had before it moved) or
// the id of the work item, to the project and sequence the services take. The actor must be able to see the
// item; what they may do with it is decided by the service that does it.
func (d Deps) workItemKey(ctx context.Context, a tenant.Actor, ref string) (string, int32, error) {
	l, err := d.WorkItems.Locate(ctx, a, ref, tenant.View)
	if err != nil {
		return "", 0, err
	}
	return l.Project, l.Sequence, nil
}

// assignee reads assigned_to: me, or the email of a member of the workspace. Guests do not see the people of a
// workspace, and so may only ask for themselves.
func (d Deps) assignee(ctx context.Context, a tenant.Actor, who string) (*uuid.UUID, error) {
	switch {
	case who == "":
		return nil, nil
	case strings.EqualFold(who, "me"):
		return &a.UserID, nil
	}
	members, err := d.Membership.Members(ctx, a)
	if err != nil {
		return nil, httpx.Validation("invalid filter", map[string]string{"assigned_to": "only me is available to you"})
	}
	for _, m := range members {
		if strings.EqualFold(m.Email, who) {
			id := m.UserID
			return &id, nil
		}
	}
	return nil, httpx.Validation("invalid filter", map[string]string{"assigned_to": "no member of this workspace has this email"})
}

// projectView is a project with how many work items it holds.
type projectView struct {
	projects.Project
	WorkItemCounts workitems.Counts `json:"work_item_counts"`
}

// projectDetail is one project with the workflow metadata needed to file and plan work in it.
type projectDetail struct {
	projectView
	Workflow projectWorkflow `json:"workflow"`
}

type projectWorkflow struct {
	States         []projects.State     `json:"states"`
	Labels         []workitems.Label    `json:"labels"`
	Cycles         []planning.Cycle     `json:"cycles"`
	Modules        []planning.Module    `json:"modules"`
	Members        []workitems.Assignee `json:"members"` // the people who can be given work in the project
	CyclesEnabled  bool                 `json:"cycles_enabled"`
	ModulesEnabled bool                 `json:"modules_enabled"`
}

// featureOff says whether an error is a planning feature (cycles, modules) being turned off for the project.
func featureOff(err error) bool {
	var e *httpx.Error
	return errors.As(err, &e) && e.Code == "validation_failed" && e.Fields["features"] != ""
}

// workflow gathers the metadata of a project that the actor may see. Each part goes through the service that
// owns it, so each asks the same access questions as the REST API.
func (d Deps) workflow(ctx context.Context, a tenant.Actor, p projects.Project) (projectWorkflow, error) {
	ref := p.ID.String()
	w := projectWorkflow{Cycles: []planning.Cycle{}, Modules: []planning.Module{}, CyclesEnabled: true, ModulesEnabled: true}
	var err error
	if w.States, err = d.Projects.ListStates(ctx, a, ref); err != nil {
		return w, err
	}
	if w.Labels, err = d.WorkItems.ListLabels(ctx, a, ref); err != nil {
		return w, err
	}
	if w.Cycles, err = d.Planning.ListCyclesWithProgress(ctx, a, ref); featureOff(err) {
		w.Cycles, w.CyclesEnabled, err = []planning.Cycle{}, false, nil
	} else if err != nil {
		return w, err
	}
	if w.Modules, err = d.Planning.ListModulesWithProgress(ctx, a, ref); featureOff(err) {
		w.Modules, w.ModulesEnabled, err = []planning.Module{}, false, nil
	} else if err != nil {
		return w, err
	}
	if w.Members, err = d.WorkItems.AssignableMembers(ctx, a, ref); err != nil {
		return w, err
	}
	return w, nil
}
