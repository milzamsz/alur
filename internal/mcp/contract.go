package mcp

import (
	"encoding/json"
	"sort"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"alur.work/v2/internal/platform/buildinfo"
)

// This file holds the parts of the tool contract that are decisions rather than data: which advertised
// arguments the server refuses for now, and what each tool tells a client about its side effects. The catalog
// (baseline-tools.json) holds the names, descriptions and schemas; tests keep the two in step.

// ContractVersion is the version of the tool catalog this binary serves (the "version" of baseline-tools.json).
// It moves when a tool, an argument or a description changes, whatever the build.
func ContractVersion() string {
	var f struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(baselineJSON, &f)
	return f.Version
}

// BuildInfo is what a client can learn about the server it is talking to.
type BuildInfo struct {
	Name            string `json:"name"`
	Version         string `json:"version"`
	Commit          string `json:"commit"`
	ContractVersion string `json:"contract_version"`
}

// Build reports the running build and the tool contract it serves. A build without a release version (a plain
// go build, a test) reports 2.0.0-dev, as before.
func Build() BuildInfo {
	i := buildinfo.Get()
	v := i.Version
	if v == "" || v == "unknown" || v == "dev" {
		v = "2.0.0-dev"
	}
	return BuildInfo{Name: "alur", Version: v, Commit: i.Commit, ContractVersion: ContractVersion()}
}

// deferredParams are arguments the catalog advertises that a handler does not carry out yet. A call that sets
// one is refused with a validation error naming it, never accepted and ignored. The catalog marks each of
// them "Not available yet" in its description, and a test keeps the two lists equal.
var deferredParams = map[string][]string{
	"create_label":    {"group", "parent"},
	"update_label":    {"group", "parent"},
	"create_module":   {"lead", "start_date", "target_date"},
	"update_module":   {"lead", "start_date", "target_date"},
	"list_updates":    {"initiative"},
	"post_update":     {"initiative"},
	"query_insight":   {"filter", "view"},
	"update_project":  {"lead"},
	"list_work_items": {"filter", "intake"},
}

// deferred returns the advertised-but-refused arguments of a tool, sorted.
func deferred(tool string) []string {
	l := append([]string(nil), deferredParams[tool]...)
	sort.Strings(l)
	return l
}

// effect says what a write tool does to the world, in the terms of the MCP tool annotations.
//
//	destructive: it deletes or hides data, or changes who can see it. A tool that only adds, or edits what the
//	             activity history can put back (a title, a state, a page: every change is recorded), is not.
//	idempotent:  calling it again with the same arguments changes nothing more.
//	openWorld:   it reaches people or systems outside the workspace (an e-mail to a stranger).
//
// A tool with no entry here has no annotations decided, and a test fails until it has one.
type effect struct {
	destructive, idempotent, openWorld bool
}

var writeEffects = map[string]effect{
	// additions
	"add_comment":                {},
	"add_customer_request":       {},
	"add_relation":               {idempotent: true},
	"add_criteria":               {},
	"create_cycle":               {},
	"create_cycles":              {},
	"create_label":               {},
	"create_milestone":           {},
	"create_module":              {},
	"create_state":               {},
	"create_work_item":           {},
	"create_work_items":          {},
	"post_update":                {},
	"invite_member":              {openWorld: true},
	"save_page":                  {}, // a new page, or a replaced text that the page history can restore
	"move_work_item":             {}, // the old identifier keeps leading to the item
	"comment_on_pull_request":    {openWorld: true},
	"submit_pull_request_review": {openWorld: true},
	"delegate_work_item":         {},
	"decide_intake":              {},
	"decide_triage_suggestion":   {},
	"link_page":                  {idempotent: true},
	"propose_plan":               {}, // stores a proposal only; a person applies it in the app
	// edits that can be put back
	"update_cycle":      {idempotent: true},
	"update_criterion":  {idempotent: true},
	"update_label":      {idempotent: true},
	"update_module":     {idempotent: true},
	"update_state":      {idempotent: true},
	"update_work_item":  {idempotent: true},
	"update_work_items": {idempotent: true},
	"rename_workspace":  {idempotent: true},
	"restore_project":   {idempotent: true},
	// destruction, or a change of who can see
	"archive_project":  {destructive: true, idempotent: true},
	"update_project":   {destructive: true, idempotent: true},
	"delete_label":     {destructive: true, idempotent: true},
	"delete_module":    {destructive: true, idempotent: true},
	"delete_state":     {destructive: true, idempotent: true},
	"remove_relation":  {destructive: true, idempotent: true},
	"remove_criterion": {destructive: true, idempotent: true}, // a deleted line cannot be put back
	"unlink_page":      {destructive: true, idempotent: true}, // removes the link only (like remove_relation); the page and the item stay
}

// annotationsFor builds the annotations of a tool from its access level and, for a write tool, its effect. A
// read tool is read-only and touches nothing outside the workspace.
func annotationsFor(t Tool) (*sdk.ToolAnnotations, bool) {
	no, yes := false, true
	if t.Access == "read" {
		return &sdk.ToolAnnotations{Title: t.Title, ReadOnlyHint: true, DestructiveHint: &no, IdempotentHint: true, OpenWorldHint: &no}, true
	}
	e, ok := writeEffects[t.Name]
	if !ok {
		return nil, false
	}
	a := &sdk.ToolAnnotations{Title: t.Title, DestructiveHint: &no, IdempotentHint: e.idempotent, OpenWorldHint: &no}
	if e.destructive {
		a.DestructiveHint = &yes
	}
	if e.openWorld {
		a.OpenWorldHint = &yes
	}
	return a, true
}
