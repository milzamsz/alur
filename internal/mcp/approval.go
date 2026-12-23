package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"

	"alur.work/v2/internal/auth"
)

// Approver decides whether a sensitive call may run now. It returns nil when a person has approved exactly
// this call, and otherwise an error for the agent (approval_required, with a link for the person).
type Approver interface {
	Gate(ctx context.Context, user auth.User, tok auth.TokenInfo, tool, summary string, args map[string]json.RawMessage) error
}

// shown makes a value from the arguments safe to put in a sentence a person reads: one line, bounded.
func shown(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120]) + "…"
	}
	return s
}

// needsApproval says whether a call needs a person's approval, and states the action in words. The words
// are written here, from the arguments, not taken from anything the agent wrote, so the person approves what
// the server will do.
//
// The tools are those that destroy something or widen who can see or do things, which a model talked into
// them by text it read cannot be allowed to do on its own: archiving a project, changing who can see it,
// inviting a person (an e-mail to a third party and a seat in the workspace), and deleting labels, modules
// and states. Reversible edits, comments and creation are not gated.
func needsApproval(name string, raw map[string]json.RawMessage) (summary string, needed bool) {
	a := args(raw)
	switch name {
	case "archive_project":
		if !a.boolean("confirm") { // the tool answers a missing confirmation itself
			return "", false
		}
		return "Archive project " + shown(a.str("project")), true
	case "update_project":
		if !a.has("visibility") || !a.boolean("confirm") {
			return "", false
		}
		return "Change who can see project " + shown(a.str("project")) + " to " + shown(a.str("visibility")), true
	case "invite_member":
		return "Invite " + shown(a.str("email")) + " to the workspace as " + shown(a.str("role")), true
	case "delete_label":
		return "Delete the label " + shown(a.str("label")) + " from project " + shown(a.str("project")) + " and take it off every work item", true
	case "delete_module":
		return "Delete the module " + shown(a.str("module")) + " from project " + shown(a.str("project")), true
	case "delete_state":
		return "Delete the state " + shown(a.str("state")) + " from project " + shown(a.str("project")), true
	}
	return "", false
}
