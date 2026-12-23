package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
)

const maxBatch = 100

// itemKeys is the set of argument names an item may use: the arguments of the
// single-item tool, without the ones the batch supplies.
func (s *Server) itemKeys(tool string, extra ...string) map[string]bool {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	_ = json.Unmarshal(s.tools[tool].InputSchema, &schema)
	keys := map[string]bool{}
	for k := range schema.Properties {
		if k != "workspace" && k != "project" {
			keys[k] = true
		}
	}
	for _, k := range extra {
		keys[k] = true
	}
	return keys
}

func failure(err error, identifier string) map[string]any {
	var e *httpx.Error
	if !errors.As(err, &e) {
		e = &httpx.Error{Status: 500, Code: "internal", Message: "internal error"}
	}
	f := e.Fields
	if f == nil {
		f = map[string]string{}
	}
	r := map[string]any{"ok": false, "error": map[string]any{"code": e.Code, "message": e.Message, "fields": f}}
	if identifier != "" {
		r["identifier"] = identifier
	}
	return r
}

func parseList(a args, key string) ([]map[string]json.RawMessage, error) {
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(a[key], &list); err != nil {
		return nil, httpx.Validation("invalid arguments", map[string]string{key: "must be a list of objects"})
	}
	if len(list) < 1 || len(list) > maxBatch {
		return nil, httpx.Validation("invalid arguments", map[string]string{key: fmt.Sprintf("1 to %d entries", maxBatch)})
	}
	return list, nil
}

func (s *Server) checkItemKeys(item map[string]json.RawMessage, allowed map[string]bool) error {
	f := map[string]string{}
	for k := range item {
		if !allowed[k] {
			f[k] = "unknown argument"
		}
	}
	if len(f) > 0 {
		return httpx.Validation("invalid item", f)
	}
	return nil
}

// RegisterBatch adds create_work_items and update_work_items. Neither is atomic:
// every item has its own result and a failed item does not stop the rest. Each
// item goes through the single-item tool, so every rule of that tool holds here.
func RegisterBatch(s *Server, d Deps) {
	createKeys := s.itemKeys("create_work_item", "ref", "parent_ref")
	updateKeys := s.itemKeys("update_work_item")
	updateKeys["work_item"] = true

	s.Register("create_work_items", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		items, err := parseList(in, "items")
		if err != nil {
			return "", nil, err
		}
		project := in.str("project")
		single := s.handlers["create_work_item"]
		created := map[string]string{} // ref -> identifier of an item made earlier in this call
		results := make([]map[string]any, 0, len(items))
		okCount := 0
		for _, item := range items {
			res, id := func() (map[string]any, string) {
				if err := s.checkItemKeys(item, createKeys); err != nil {
					return failure(err, ""), ""
				}
				a := args(item)
				ref := a.str("ref")
				if ref != "" {
					if _, dup := created[ref]; dup {
						return failure(httpx.Validation("invalid item", map[string]string{"ref": "used twice in this call"}), ""), ""
					}
				}
				call := map[string]json.RawMessage{"project": json.RawMessage(mustJSON(project))}
				if w := in.str("workspace"); w != "" {
					call["workspace"] = json.RawMessage(mustJSON(w))
				}
				for k, v := range item {
					if k != "ref" && k != "parent_ref" {
						call[k] = v
					}
				}
				if pr := a.str("parent_ref"); pr != "" {
					if a.has("parent") {
						return failure(httpx.Validation("invalid item", map[string]string{"parent_ref": "give parent or parent_ref, not both"}), ""), ""
					}
					parent, ok := created[pr]
					if !ok {
						return failure(httpx.Validation("invalid item", map[string]string{"parent_ref": "must name the ref of an item created earlier in this call"}), ""), ""
					}
					call["parent"] = json.RawMessage(mustJSON(parent))
				}
				// Each item is held to the schema of create_work_item, types and enums included.
				if err := checkCompiled(s.inputs["create_work_item"], call); err != nil {
					return failure(err, ""), ""
				}
				_, data, err := single(ctx, Call{User: c.User, Token: c.Token, Args: call})
				if err != nil {
					return failure(err, ""), ""
				}
				w := data.(workitems.View)
				return map[string]any{"ok": true, "identifier": w.Identifier}, w.Identifier
			}()
			if id != "" {
				okCount++
				if ref := args(item).str("ref"); ref != "" {
					created[ref] = id
				}
			}
			results = append(results, res)
		}
		return fmt.Sprintf("%d of %d work items created.", okCount, len(items)), map[string]any{"items": results}, nil
	})

	s.Register("update_work_items", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		updates, err := parseList(in, "updates")
		if err != nil {
			return "", nil, err
		}
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		proj, err := d.Projects.Get(ctx, a, in.str("project"))
		if err != nil {
			return "", nil, err
		}
		single := s.handlers["update_work_item"]
		results := make([]map[string]any, 0, len(updates))
		okCount := 0
		for _, u := range updates {
			ident := args(u).str("work_item")
			res := func() map[string]any {
				if err := s.checkItemKeys(u, updateKeys); err != nil {
					return failure(err, ident)
				}
				// An item of another project is refused, whatever name it goes by; an id is as good as an identifier.
				l, err := d.WorkItems.Locate(ctx, a, ident, tenant.View)
				if err != nil {
					var e *httpx.Error
					if errors.As(err, &e) && e.Code == "validation_failed" {
						return failure(httpx.Validation("invalid update", map[string]string{"work_item": "use an identifier such as ALUR-12, or a work item id"}), ident)
					}
					return failure(err, ident)
				}
				if l.ProjectID != proj.ID {
					return failure(httpx.Validation("invalid update", map[string]string{"work_item": "not a work item of project " + proj.Identifier}), ident)
				}
				call := map[string]json.RawMessage{}
				for k, v := range u {
					call[k] = v
				}
				if w := in.str("workspace"); w != "" {
					call["workspace"] = json.RawMessage(mustJSON(w))
				}
				if err := checkCompiled(s.inputs["update_work_item"], call); err != nil {
					return failure(err, ident)
				}
				_, data, err := single(ctx, Call{User: c.User, Token: c.Token, Args: call})
				if err != nil {
					return failure(err, ident)
				}
				return map[string]any{"ok": true, "identifier": data.(workitems.View).Identifier}
			}()
			if res["ok"] == true {
				okCount++
			}
			results = append(results, res)
		}
		return fmt.Sprintf("%d of %d work items updated.", okCount, len(updates)), map[string]any{"items": results}, nil
	})
}

// RegisterStates adds create_state, update_state and delete_state.
func RegisterStates(s *Server, d Deps) {
	stateInput := func(in args) projects.StateInput {
		si := projects.StateInput{Name: in.optional("name"), Color: in.optional("color"), Group: in.optional("group")}
		if in.has("default") {
			v := in.boolean("default")
			si.Default = &v
		}
		return si
	}
	s.Register("create_state", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		st, err := d.Projects.CreateState(ctx, a, in.str("project"), stateInput(in))
		if err != nil {
			return "", nil, err
		}
		return "Created state " + st.Name + ".", st, nil
	})
	s.Register("update_state", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := d.stateID(ctx, a, in.str("project"), in.str("state"))
		if err != nil {
			return "", nil, err
		}
		st, err := d.Projects.UpdateState(ctx, a, in.str("project"), id, stateInput(in))
		if err != nil {
			return "", nil, err
		}
		return "Updated state " + st.Name + ".", st, nil
	})
	s.Register("delete_state", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := d.stateID(ctx, a, in.str("project"), in.str("state"))
		if err != nil {
			return "", nil, err
		}
		if err := d.Projects.DeleteState(ctx, a, in.str("project"), id); err != nil {
			return "", nil, err
		}
		return "Deleted the state. Work items were kept.", map[string]any{"deleted": true}, nil
	})
}

var _ = strings.TrimSpace
var _ = uuid.Nil
