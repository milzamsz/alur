package proposals

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Kinds of operation a proposal may hold. Nothing that deletes, archives, changes who can see or do something, invites,
// bills or publishes is here, and a kind that is not here is refused when the proposal is made.
const (
	KindCreateItem  = "create_work_item"
	KindUpdateItem  = "update_work_item"
	KindAddRelation = "add_relation"
	KindLinkPage    = "link_page"
	KindCreatePage  = "create_page"
	KindAddCriteria = "add_criteria"
)

// Limits of one proposal.
const (
	MaxOperations   = 100
	MaxPayloadBytes = 256 << 10
	maxAssumptions  = 50
	maxNewLabels    = 50
)

// allowed lists the keys each kind may carry; any other key is refused, so a field that does nothing is never silently
// dropped.
var allowed = map[string][]string{
	KindCreateItem:  {"ref", "kind", "title", "description", "priority", "labels", "parent", "acceptance_criteria", "type"},
	KindUpdateItem:  {"ref", "kind", "target", "title", "description", "priority", "state", "add_labels", "remove_labels"},
	KindAddRelation: {"ref", "kind", "from", "to", "relation"},
	KindLinkPage:    {"ref", "kind", "work_item", "page_id"},
	KindCreatePage:  {"ref", "kind", "title", "content", "work_item"},
	KindAddCriteria: {"ref", "kind", "work_item", "items"},
}

// Kinds lists the kinds in the order they are shown.
var Kinds = []string{KindCreateItem, KindUpdateItem, KindAddRelation, KindLinkPage, KindCreatePage, KindAddCriteria}

var refPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

// Target names a work item or a page: by its identifier (ALUR-12) or page id, or by the ref of an earlier operation of
// the same proposal that creates it ({"ref": "offer"}).
type Target struct {
	Key string // an identifier or an id
	Ref string // the ref of an earlier operation
}

// UnmarshalJSON reads "ALUR-12" or {"ref": "offer"}.
func (t *Target) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*t = Target{Key: strings.TrimSpace(s)}
		return nil
	}
	var o struct {
		Ref string `json:"ref"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&o); err != nil {
		return errors.New(`must be an identifier or {"ref": "<operation ref>"}`)
	}
	*t = Target{Ref: strings.TrimSpace(o.Ref)}
	if t.Ref == "" {
		return errors.New(`{"ref"} needs the ref of an earlier operation`)
	}
	return nil
}

// MarshalJSON writes the same two forms.
func (t Target) MarshalJSON() ([]byte, error) {
	if t.Ref != "" {
		return json.Marshal(map[string]string{"ref": t.Ref})
	}
	return json.Marshal(t.Key)
}

// String is how a target is shown in a sentence.
func (t Target) String() string {
	if t.Ref != "" {
		return "(" + t.Ref + ")"
	}
	return t.Key
}

// Op is one operation. Which fields are used depends on Kind; see allowed.
type Op struct {
	Ref  string `json:"ref"`
	Kind string `json:"kind"`

	Title        *string  `json:"title,omitempty"`
	Description  *string  `json:"description,omitempty"`
	Priority     *string  `json:"priority,omitempty"`
	State        *string  `json:"state,omitempty"`
	Type         *string  `json:"type,omitempty"`
	Labels       []string `json:"labels,omitempty"`
	AddLabels    []string `json:"add_labels,omitempty"`
	RemoveLabels []string `json:"remove_labels,omitempty"`
	Parent       *Target  `json:"parent,omitempty"`
	Criteria     []string `json:"acceptance_criteria,omitempty"`

	Target   *Target  `json:"target,omitempty"`
	From     *Target  `json:"from,omitempty"`
	To       *Target  `json:"to,omitempty"`
	Relation string   `json:"relation,omitempty"`
	WorkItem *Target  `json:"work_item,omitempty"`
	PageID   *Target  `json:"page_id,omitempty"`
	Content  *string  `json:"content,omitempty"`
	Items    []string `json:"items,omitempty"`
}

// NewLabel is a label the proposal asks to create before it uses it.
type NewLabel struct {
	Name  string `json:"name"`
	Color string `json:"color,omitempty"`
}

// Plan is what is stored: the validated operations, and the labels to make first.
type Plan struct {
	NewLabels  []NewLabel `json:"new_labels,omitempty"`
	Operations []Op       `json:"operations"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// targets lists the targets of an operation that name work items, with the role each plays.
func (o Op) itemTargets() []*Target {
	switch o.Kind {
	case KindCreateItem:
		return []*Target{o.Parent}
	case KindUpdateItem:
		return []*Target{o.Target}
	case KindAddRelation:
		return []*Target{o.From, o.To}
	case KindLinkPage, KindCreatePage, KindAddCriteria:
		return []*Target{o.WorkItem}
	}
	return nil
}

// DependsOn lists the refs of the earlier operations this one needs, without repeats, in the order they are named.
func (o Op) DependsOn() []string {
	var out []string
	seen := map[string]bool{}
	add := func(t *Target) {
		if t != nil && t.Ref != "" && !seen[t.Ref] {
			seen[t.Ref] = true
			out = append(out, t.Ref)
		}
	}
	for _, t := range o.itemTargets() {
		add(t)
	}
	add(o.PageID)
	if out == nil {
		out = []string{}
	}
	return out
}

// existingKeys lists the identifiers of the existing work items this operation touches.
func (o Op) existingKeys() []string {
	var out []string
	for _, t := range o.itemTargets() {
		if t != nil && t.Ref == "" && t.Key != "" {
			out = append(out, t.Key)
		}
	}
	return out
}

// parseOps reads the raw operations strictly: a known kind, only the keys that kind has, the right types. Problems are
// added to fields under operations[i], naming the ref.
func parseOps(raw []json.RawMessage, fields map[string]string) []Op {
	ops := make([]Op, len(raw))
	name := func(i int, ref string) string {
		if ref != "" {
			return fmt.Sprintf("operations[%d] (%s)", i, ref)
		}
		return fmt.Sprintf("operations[%d]", i)
	}
	for i, r := range raw {
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(r, &keys); err != nil {
			fields[name(i, "")] = "must be an object"
			continue
		}
		var kind, ref string
		_ = json.Unmarshal(keys["kind"], &kind)
		_ = json.Unmarshal(keys["ref"], &ref)
		ref = strings.TrimSpace(ref)
		n := name(i, ref)
		allow, ok := allowed[kind]
		if !ok {
			fields[n] = fmt.Sprintf("kind %q is not allowed; a proposal can only hold %s", kind, strings.Join(Kinds, ", "))
			continue
		}
		var extra []string
		for k := range keys {
			found := false
			for _, a := range allow {
				if a == k {
					found = true
				}
			}
			if !found {
				extra = append(extra, k)
			}
		}
		if len(extra) > 0 {
			sort.Strings(extra)
			fields[n] = fmt.Sprintf("%s does not take %s", kind, strings.Join(extra, ", "))
			continue
		}
		if err := json.Unmarshal(r, &ops[i]); err != nil {
			fields[n] = "invalid: " + err.Error()
			continue
		}
		ops[i].Ref, ops[i].Kind = ref, kind
	}
	return ops
}
