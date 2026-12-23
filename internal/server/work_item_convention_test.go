package server_test

// The acceptance-criteria / decision writing convention in
// docs/work-items-acceptance-and-decisions.md, proved against REST and MCP.
// The two strings below are byte-identical to the fenced blocks in that
// document, and (in web/src/lib/editor/work-item-convention.test.ts) to what
// the editor round-trips. Helpers come from work_item_markdown_test.go.

import (
	"strings"
	"testing"
)

const conventionTemplate = `## Acceptance criteria

- [ ] First observable criterion
  - Evidence: where the proof will be recorded
- [x] Second observable criterion, already verified
  - Evidence: link or note recorded when it was checked

## Decision

Status: Proposed

Owner: Human owner name or role

Rationale: Why this decision, and what was rejected

Supersedes: none`

const conventionExample = `## Acceptance criteria

- [ ] Beta terms are published
  - Evidence: Beta Playbook linked from this item
- [ ] No more than ten workspaces are admitted to the beta
- [x] Four launch children exist (terms, landing page, announcement, onboarding), and terms and landing page block the announcement
  - Evidence: relations recorded on APP-2

## Decision

Status: Proposed

Owner: Ada

Rationale: A small beta gives feedback we can act on. The terms are recorded in [Beta Playbook](/app/acme/wiki/beta-playbook). The limit of ten workspaces is still a proposal, so this stays Proposed until the human owner approves it.

Supersedes: none`

func conventionChangedLines(t *testing.T, before, after string) []string {
	t.Helper()
	b := strings.Split(before, "\n")
	a := strings.Split(after, "\n")
	if len(b) != len(a) {
		t.Fatalf("line count changed: %d -> %d\nbefore:\n%s\nafter:\n%s", len(b), len(a), before, after)
	}
	var changed []string
	for i := range b {
		if b[i] != a[i] {
			changed = append(changed, b[i])
		}
	}
	return changed
}

func TestWorkItemConventionStoredAndToggled(t *testing.T) {
	read, write, ada, _ := mcpSetup(t)
	base := "/api/v2/workspaces/acme/projects/ALUR/work-items"

	// REST create stores the template byte for byte; REST read and MCP
	// get_work_item return the same string.
	code, created := ada.do("POST", base, map[string]any{"title": "Convention REST", "description": conventionTemplate}, nil)
	if code != 201 {
		t.Fatalf("REST create template: %d %v", code, created)
	}
	mdDesc(t, "REST create template", created, conventionTemplate)
	restIdent := created["identifier"].(string)
	restSeq := mdSeq(t, created)

	code, got := ada.do("GET", base+"/"+restSeq, nil, nil)
	if code != 200 {
		t.Fatalf("REST get template: %d %v", code, got)
	}
	mdDesc(t, "REST get template", got, conventionTemplate)
	mdDesc(t, "MCP get template", mdToolItem(t, read, "get_work_item", map[string]any{"work_item": restIdent}), conventionTemplate)

	// MCP create stores the same string (the template has no edge
	// whitespace for the MCP trim to remove); REST read agrees.
	mcpCreated := mdToolItem(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": "Convention MCP", "description": conventionTemplate})
	mdDesc(t, "MCP create template", mcpCreated, conventionTemplate)
	mcpIdent := mcpCreated["identifier"].(string)
	mcpSeq := mdSeq(t, mcpCreated)
	code, cross := ada.do("GET", base+"/"+mcpSeq, nil, nil)
	if code != 200 {
		t.Fatalf("REST get of MCP-created template: %d %v", code, cross)
	}
	mdDesc(t, "REST get of MCP-created template", cross, conventionTemplate)

	// A toggled checkbox written back through REST update changes only
	// that line; MCP get then returns the toggled text.
	toggled := strings.Replace(conventionTemplate, "- [ ] First observable criterion", "- [x] First observable criterion", 1)
	if got := conventionChangedLines(t, conventionTemplate, toggled); len(got) != 1 || got[0] != "- [ ] First observable criterion" {
		t.Fatalf("toggle changed lines: %v", got)
	}
	code, patched := ada.do("PATCH", base+"/"+restSeq, map[string]any{"description": toggled}, nil)
	if code != 200 {
		t.Fatalf("REST update toggled: %d %v", code, patched)
	}
	mdDesc(t, "REST update toggled", patched, toggled)
	mdDesc(t, "MCP get after REST toggle", mdToolItem(t, read, "get_work_item", map[string]any{"work_item": restIdent}), toggled)

	// The same through MCP update, toggling the second criterion back:
	toggledBack := strings.Replace(toggled, "- [x] Second observable criterion", "- [ ] Second observable criterion", 1)
	if got := conventionChangedLines(t, toggled, toggledBack); len(got) != 1 || got[0] != "- [x] Second observable criterion, already verified" {
		t.Fatalf("toggle-back changed lines: %v", got)
	}
	upd := mdToolItem(t, write, "update_work_item", map[string]any{"work_item": restIdent, "description": toggledBack})
	mdDesc(t, "MCP update toggled back", upd, toggledBack)
	code, afterMCP := ada.do("GET", base+"/"+restSeq, nil, nil)
	if code != 200 {
		t.Fatalf("REST get after MCP toggle-back: %d %v", code, afterMCP)
	}
	mdDesc(t, "REST get after MCP toggle-back", afterMCP, toggledBack)

	// The worked synthetic example is stored byte for byte by REST and
	// returned equally by MCP get_work_item.
	code, exCreated := ada.do("POST", base, map[string]any{"title": "Convention example", "description": conventionExample}, nil)
	if code != 201 {
		t.Fatalf("REST create example: %d %v", code, exCreated)
	}
	mdDesc(t, "REST create example", exCreated, conventionExample)
	exIdent := exCreated["identifier"].(string)
	mdDesc(t, "MCP get example", mdToolItem(t, read, "get_work_item", map[string]any{"work_item": exIdent}), conventionExample)

	// mcpIdent is read back once more to prove the MCP-created item kept
	// the template untouched while the REST-created one was toggled.
	mdDesc(t, "MCP get of MCP-created template", mdToolItem(t, read, "get_work_item", map[string]any{"work_item": mcpIdent}), conventionTemplate)
}
