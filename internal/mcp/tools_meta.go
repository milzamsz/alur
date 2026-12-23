package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
)

// The metadata of a work item that create_work_item and update_work_item take beyond its own fields: labels,
// assignees, cycle, modules, estimate and archived. Every one of them goes through the service that owns it (the
// same ones the REST API calls); this file only turns what an agent writes (a name, an e-mail, a point value)
// into the ids those services take, and checks all of it before anything is written, so a call with one bad
// value changes nothing.

// metaArgs are the arguments handled here. A call that sets none of them takes the plain path.
var metaArgs = []string{"labels", "add_labels", "remove_labels", "assignees", "cycle", "modules", "estimate", "archived"}

func (a args) givesMeta() bool {
	for _, k := range metaArgs {
		if _, ok := a[k]; ok && (a.has(k) || k == "cycle") {
			return true
		}
	}
	return false
}

// itemMeta is the metadata of a call, resolved to ids. A nil pointer, or an unset Opt, means "left alone".
type itemMeta struct {
	labels    *[]uuid.UUID // the whole list the item ends up with, from labels or from the delta
	assignees *[]uuid.UUID
	cycle     httpx.Opt[uuid.UUID] // Set with a nil Value takes the item out of its cycle
	modules   *[]uuid.UUID
	estimate  httpx.Opt[uuid.UUID]
	archived  *bool
}

// names lists the values that matched nothing, quoted, for an error message.
func names(l []string) string {
	q := make([]string, len(l))
	for i, v := range l {
		q[i] = fmt.Sprintf("%q", v)
	}
	return strings.Join(q, ", ")
}

// resolveMeta reads the metadata arguments of a call about a work item of the project and checks them all.
// seq is the item's number for an update, 0 for a create (which has no labels to keep). Nothing is written.
func (d Deps) resolveMeta(ctx context.Context, a tenant.Actor, in args, project string, seq int32, update bool) (itemMeta, error) {
	var m itemMeta
	fields := map[string]string{}

	// labels: replace with labels, or change with add_labels and remove_labels
	if in.has("labels") && (in.has("add_labels") || in.has("remove_labels")) {
		fields["labels"] = "give labels to replace the list, or add_labels and remove_labels to change it, not both"
	} else if in.has("labels") || in.has("add_labels") || in.has("remove_labels") {
		known, err := d.WorkItems.ListLabels(ctx, a, project)
		if err != nil {
			return m, err
		}
		find := func(ref string) (uuid.UUID, bool) {
			ref = strings.TrimSpace(ref)
			for _, l := range known {
				if l.ID.String() == strings.ToLower(ref) {
					return l.ID, true
				}
			}
			for _, l := range known {
				if strings.EqualFold(l.Name, ref) {
					return l.ID, true
				}
			}
			return uuid.Nil, false
		}
		resolve := func(field string) []uuid.UUID {
			var ids []uuid.UUID
			var unknown []string
			seen := map[uuid.UUID]bool{}
			for _, ref := range in.strs(field) {
				id, ok := find(ref)
				switch {
				case !ok:
					unknown = append(unknown, ref)
				case !seen[id]:
					seen[id] = true
					ids = append(ids, id)
				}
			}
			if len(unknown) > 0 {
				fields[field] = "no such label in this project: " + names(unknown)
			}
			return ids
		}
		if in.has("labels") {
			ids := resolve("labels")
			if ids == nil {
				ids = []uuid.UUID{}
			}
			m.labels = &ids
		} else {
			add, remove := resolve("add_labels"), resolve("remove_labels")
			var cur []uuid.UUID
			if update {
				var err error
				if cur, err = d.WorkItems.ItemLabels(ctx, a, project, seq); err != nil {
					return m, err
				}
			}
			drop := map[uuid.UUID]bool{}
			for _, id := range remove {
				drop[id] = true
			}
			final, seen := []uuid.UUID{}, map[uuid.UUID]bool{}
			for _, id := range append(cur, add...) {
				if !drop[id] && !seen[id] {
					seen[id] = true
					final = append(final, id)
				}
			}
			m.labels = &final
		}
	}

	// assignees: ids, e-mails or me, of people who can be given work in the project
	if in.has("assignees") {
		people, err := d.WorkItems.AssignableMembers(ctx, a, project)
		if err != nil {
			return m, err
		}
		ids, unknown, seen := []uuid.UUID{}, []string{}, map[uuid.UUID]bool{}
		for _, ref := range in.strs("assignees") {
			ref = strings.TrimSpace(ref)
			var id uuid.UUID
			found := false
			if strings.EqualFold(ref, "me") {
				id, found = a.UserID, true
			}
			for _, p := range people {
				if !found && (strings.EqualFold(p.Email, ref) || p.UserID.String() == strings.ToLower(ref)) {
					id, found = p.UserID, true
				}
			}
			switch {
			case !found:
				unknown = append(unknown, ref)
			case !seen[id]:
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if len(unknown) > 0 {
			fields["assignees"] = "not a member who can be assigned in this project: " + names(unknown)
		}
		m.assignees = &ids
	}

	// cycle: an id or a name; none, an empty text or null takes the item out of its cycle
	if raw, ok := in["cycle"]; ok {
		ref := in.str("cycle")
		clear := string(raw) == "null" || ref == "" || strings.EqualFold(ref, "none")
		if !(clear && !update) { // there is nothing to clear on a new item
			cycles, err := d.Planning.ListCycles(ctx, a, project)
			switch {
			case featureOff(err):
				fields["cycle"] = "cycles are turned off for this project"
			case err != nil:
				return m, err
			case clear:
				m.cycle.Set = true
			default:
				found := false
				for _, c := range cycles {
					if c.ID.String() == strings.ToLower(ref) || strings.EqualFold(c.Name, ref) {
						id := c.ID
						m.cycle.Set, m.cycle.Value, found = true, &id, true
						break
					}
				}
				if !found {
					fields["cycle"] = "no such cycle in this project: " + names([]string{ref})
				}
			}
		}
	}

	// modules: ids or names; the list replaces the item's modules
	if in.has("modules") && (update || len(in.strs("modules")) > 0) {
		mods, err := d.Planning.ListModules(ctx, a, project)
		switch {
		case featureOff(err):
			fields["modules"] = "modules are turned off for this project"
		case err != nil:
			return m, err
		default:
			ids, unknown, seen := []uuid.UUID{}, []string{}, map[uuid.UUID]bool{}
			for _, ref := range in.strs("modules") {
				ref = strings.TrimSpace(ref)
				var id uuid.UUID
				found := false
				for _, mo := range mods {
					if mo.ID.String() == strings.ToLower(ref) || strings.EqualFold(mo.Name, ref) {
						id, found = mo.ID, true
						break
					}
				}
				switch {
				case !found:
					unknown = append(unknown, ref)
				case !seen[id]:
					seen[id] = true
					ids = append(ids, id)
				}
			}
			if len(unknown) > 0 {
				fields["modules"] = "no such module in this project: " + names(unknown)
			}
			m.modules = &ids
		}
	}

	// estimate: the id of a point of the project's scale, its label (M, 5) or its value (3)
	if in.has("estimate") {
		var v any
		_ = json.Unmarshal(in["estimate"], &v)
		text := strings.TrimSpace(fmt.Sprint(v))
		if s, isText := v.(string); isText {
			text = strings.TrimSpace(s)
		}
		if text == "" || strings.EqualFold(text, "none") {
			if update {
				m.estimate.Set = true
			}
		} else {
			scale, err := d.WorkItems.GetEstimate(ctx, a, project)
			if err != nil {
				return m, err
			}
			if scale.Kind == "" {
				fields["estimate"] = "estimates are turned off for this project"
			} else {
				var hit *uuid.UUID
				num, isNum := v.(float64)
				for _, p := range scale.Points {
					p := p
					byID := p.ID.String() == strings.ToLower(text)
					byLabel := strings.EqualFold(p.Label, text)
					byValue := isNum && num == float64(p.Value)
					if byID || byValue || (!isNum && byLabel) {
						hit = &p.ID
						break
					}
				}
				if hit == nil && !isNum { // a number given as text, "3", is a value when no label is "3"
					for _, p := range scale.Points {
						p := p
						if fmt.Sprint(p.Value) == text {
							hit = &p.ID
							break
						}
					}
				}
				if hit == nil {
					labels := make([]string, len(scale.Points))
					for i, p := range scale.Points {
						labels[i] = p.Label
					}
					fields["estimate"] = fmt.Sprintf("%v is not a size of this project; use one of %s", text, strings.Join(labels, ", "))
				} else {
					m.estimate.Set, m.estimate.Value = true, hit
				}
			}
		}
	}

	if in.has("archived") {
		if !update {
			fields["archived"] = "a new work item is not archived"
		} else {
			v := in.bool("archived")
			m.archived = &v
		}
	}

	if len(fields) > 0 {
		return m, httpx.Validation("invalid work item", fields)
	}
	return m, nil
}
