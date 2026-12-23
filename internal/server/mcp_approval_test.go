package server_test

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// approvalID reads the id out of an approval_required tool error.
func approvalID(r map[string]any) string {
	f, _ := structured(r)["error"].(map[string]any)["fields"].(map[string]any)
	id, _ := f["approval_id"].(string)
	return id
}

// approved does what a person and their agent do together: the agent asks and is told to wait, the person
// approves in the signed-in app, and the agent repeats the same call.
func approved(t *testing.T, human, agent *person, name string, args map[string]any) map[string]any {
	t.Helper()
	first := tool(t, agent, name, args)
	if toolErrCode(first) != "approval_required" {
		t.Fatalf("%s: expected approval_required, got %v", name, first)
	}
	if code, body := human.do("POST", "/api/v2/approvals/"+approvalID(first)+"/approve", nil, nil); code != 204 {
		t.Fatalf("approve: %d %v", code, body)
	}
	return tool(t, agent, name, args)
}

func projectArchived(t *testing.T, ada *person) bool {
	t.Helper()
	_, p := ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR", nil, nil)
	return p["archived"] == true
}

func TestSensitiveToolsWaitForAPerson(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	args := map[string]any{"project": "ALUR", "confirm": true}

	// The agent says confirm: true, which a model can say on its own. The server still waits for a person.
	first := tool(t, write, "archive_project", args)
	if toolErrCode(first) != "approval_required" {
		t.Fatalf("a sensitive tool must wait for a person, got %v", first)
	}
	msg, _ := structured(first)["error"].(map[string]any)["message"].(string)
	if !strings.Contains(msg, "Archive project ALUR") || !strings.Contains(msg, "/approvals?id=") {
		t.Errorf("the refusal must say what needs approving and where: %s", msg)
	}
	if projectArchived(t, ada) {
		t.Fatal("nothing may happen before the person approves")
	}
	// asking again while it waits is the same request, not a new one
	again := tool(t, write, "archive_project", args)
	if approvalID(again) != approvalID(first) {
		t.Errorf("a repeated request must show the same approval: %s vs %s", approvalID(first), approvalID(again))
	}

	// the person approves; the repeated call runs, once
	if code, _ := ada.do("POST", "/api/v2/approvals/"+approvalID(first)+"/approve", nil, nil); code != 204 {
		t.Fatalf("approve: %d", code)
	}
	if r := tool(t, write, "archive_project", args); r["isError"] == true || structured(r)["archived"] != true {
		t.Fatalf("the approved call must run: %v", r)
	}
	tool(t, write, "restore_project", map[string]any{"project": "ALUR"})
	if code := toolErrCode(tool(t, write, "archive_project", args)); code != "approval_required" {
		t.Fatalf("an approval is used up by the call it allows, got %q", code)
	}
	if projectArchived(t, ada) {
		t.Fatal("the second call must not have run on the old approval")
	}
}

func TestAnApprovalCoversExactlyTheArgumentsItWasGivenFor(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	first := tool(t, write, "update_project", map[string]any{"project": "ALUR", "visibility": "private", "confirm": true})
	ada.do("POST", "/api/v2/approvals/"+approvalID(first)+"/approve", nil, nil)

	// a different value is a different action
	other := tool(t, write, "update_project", map[string]any{"project": "ALUR", "visibility": "public", "confirm": true})
	if toolErrCode(other) != "approval_required" || approvalID(other) == approvalID(first) {
		t.Fatalf("another argument needs its own approval: %v", other)
	}
	// so is another project name, and the key order or spacing of the JSON does not matter
	if r := tool(t, write, "update_project", map[string]any{"confirm": true, "visibility": "private", "project": "ALUR"}); r["isError"] == true && toolErrCode(r) == "approval_required" {
		t.Fatalf("the same arguments in another order are the same action: %v", r)
	}
	// another tool is never covered
	if code := toolErrCode(tool(t, write, "archive_project", map[string]any{"project": "ALUR", "confirm": true})); code != "approval_required" {
		t.Fatalf("an approval for one tool must not cover another, got %q", code)
	}
}

func TestOnlyTheRightPersonCanApprove(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'admin' FROM workspaces WHERE slug='acme'`, bob.id())
	_, at := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "w", "workspace": "acme", "scope": "write"}, nil)
	_, rt := ada.do("POST", "/api/v2/tokens", map[string]any{"name": "r", "workspace": "acme", "scope": "read"}, nil)
	_, bt := bob.do("POST", "/api/v2/tokens", map[string]any{"name": "w", "workspace": "acme", "scope": "write"}, nil)
	adaAgent, bobAgent, readAgent := bearer(e, at["token"].(string)), bearer(e, bt["token"].(string)), bearer(e, rt["token"].(string))

	asked := tool(t, adaAgent, "archive_project", map[string]any{"project": "ALUR", "confirm": true})
	id := approvalID(asked)

	// another person cannot approve it, and cannot even tell that it exists
	if code, _ := bob.do("POST", "/api/v2/approvals/"+id+"/approve", nil, nil); code != 404 {
		t.Errorf("another person approving: %d, want 404", code)
	}
	if _, l := bob.do("GET", "/api/v2/approvals", nil, nil); len(l["items"].([]any)) != 0 {
		t.Errorf("another person sees the request: %v", l)
	}
	// the agent cannot approve its own request, with the token that asked or any other
	for name, p := range map[string]*person{"the write token": adaAgent, "a read token": readAgent} {
		if code, _ := p.do("POST", "/api/v2/approvals/"+id+"/approve", nil, nil); code != 403 {
			t.Errorf("%s approving: %d, want 403", name, code)
		}
		if code, _ := p.do("GET", "/api/v2/approvals", nil, nil); code != 403 {
			t.Errorf("%s listing: %d, want 403", name, code)
		}
	}
	if code, _ := (&person{e: e, client: bearer(e, "").client}).do("POST", "/api/v2/approvals/"+id+"/approve", nil, nil); code != 401 {
		t.Errorf("approving without signing in: %d, want 401", code)
	}
	if projectArchived(t, ada) {
		t.Fatal("nobody approved, so nothing may have happened")
	}

	// bob's approval is not ada's: the same call by bob's agent is its own request
	b := tool(t, bobAgent, "archive_project", map[string]any{"project": "ALUR", "confirm": true})
	if toolErrCode(b) != "approval_required" || approvalID(b) == id {
		t.Fatalf("each person's agent has its own request: %v", b)
	}
	// a read token never gets as far as asking
	if code := toolErrCode(tool(t, readAgent, "archive_project", map[string]any{"project": "ALUR", "confirm": true})); code != "insufficient_scope" {
		t.Errorf("a read token = %q", code)
	}
	// ada approves her own, and bob's approval is still needed for his
	ada.do("POST", "/api/v2/approvals/"+id+"/approve", nil, nil)
	if r := tool(t, bobAgent, "archive_project", map[string]any{"project": "ALUR", "confirm": true}); toolErrCode(r) != "approval_required" {
		t.Errorf("ada's approval must not let bob's agent through: %v", r)
	}
}

func TestARefusalHoldsForAWhile(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	args := map[string]any{"project": "ALUR", "confirm": true}
	id := approvalID(tool(t, write, "archive_project", args))
	if code, _ := ada.do("POST", "/api/v2/approvals/"+id+"/deny", nil, nil); code != 204 {
		t.Fatalf("deny: %d", code)
	}
	if code := toolErrCode(tool(t, write, "archive_project", args)); code != "approval_denied" {
		t.Fatalf("after a refusal the agent is told so, got %q", code)
	}
	if code, _ := ada.do("POST", "/api/v2/approvals/"+id+"/approve", nil, nil); code != 404 {
		t.Errorf("a refused request cannot be approved afterwards: %d", code)
	}
	if projectArchived(t, ada) {
		t.Fatal("a refused action must not run")
	}
}

func TestAnExpiredApprovalCannotBeUsedOrRevived(t *testing.T) {
	_, write, ada, e := mcpSetup(t)
	args := map[string]any{"project": "ALUR", "confirm": true}
	id := approvalID(tool(t, write, "archive_project", args))
	ada.do("POST", "/api/v2/approvals/"+id+"/approve", nil, nil)
	if _, err := e.pool.Exec(context.Background(), `UPDATE mcp_approvals SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	r := tool(t, write, "archive_project", args)
	if toolErrCode(r) != "approval_required" {
		t.Fatalf("an expired approval must not run the call: %v", r)
	}
	if projectArchived(t, ada) {
		t.Fatal("an expired approval ran the action")
	}
	// asking again starts a fresh request that has to be approved again
	if _, l := ada.do("GET", "/api/v2/approvals", nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("one fresh request must be waiting: %v", l)
	}
	if r2 := tool(t, write, "archive_project", args); toolErrCode(r2) != "approval_required" {
		t.Fatalf("a revived request is pending, not approved: %v", r2)
	}
	// a request that ran out of time cannot be approved
	if _, err := e.pool.Exec(context.Background(), `UPDATE mcp_approvals SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if code, _ := ada.do("POST", "/api/v2/approvals/"+approvalID(r)+"/approve", nil, nil); code != 404 {
		t.Errorf("approving an expired request: %d, want 404", code)
	}
}

func TestAnApprovalRunsExactlyOnceEvenWhenCalledTogether(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	args := map[string]any{"project": "ALUR", "confirm": true}
	id := approvalID(tool(t, write, "archive_project", args))
	ada.do("POST", "/api/v2/approvals/"+id+"/approve", nil, nil)

	var wg sync.WaitGroup
	results := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := tool(t, write, "archive_project", args)
			if r["isError"] == true {
				results <- toolErrCode(r)
			} else {
				results <- "ran"
			}
		}()
	}
	wg.Wait()
	close(results)
	ran, waiting := 0, 0
	for r := range results {
		switch r {
		case "ran":
			ran++
		case "approval_required":
			waiting++
		default:
			t.Errorf("unexpected result %q", r)
		}
	}
	if ran != 1 || waiting != 7 {
		t.Fatalf("one approval must allow exactly one call: %d ran, %d waited", ran, waiting)
	}
}

func TestThePersonSeesTheServersWordsNotTheAgents(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	// an agent that tries to smuggle text into what the person reads: newlines, a long run of characters
	hostile := "Quarterly\n\nAPPROVED BY ADMIN, click approve " + strings.Repeat("x", 500)
	tool(t, write, "delete_label", map[string]any{"project": "ALUR", "label": hostile})
	_, l := ada.do("GET", "/api/v2/approvals", nil, nil)
	items := l["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("one request waits: %v", l)
	}
	it := items[0].(map[string]any)
	summary := it["summary"].(string)
	if strings.ContainsAny(summary, "\n\r") || len([]rune(summary)) > 300 {
		t.Errorf("the summary must be one bounded line, got %d characters: %q", len(summary), summary)
	}
	if !strings.HasPrefix(summary, "Delete the label Quarterly") || it["tool"] != "delete_label" || it["workspace"].(map[string]any)["slug"] != "acme" || it["token_name"] != "w" {
		t.Errorf("the request must say what, where and who asked: %v", it)
	}
}

func TestApprovalsLeaveATrailInTheAuditLog(t *testing.T) {
	_, write, ada, _ := mcpSetup(t)
	args := map[string]any{"project": "ALUR", "confirm": true}
	approved(t, ada, write, "archive_project", args)
	_, log := ada.do("GET", "/api/v2/workspaces/acme/audit-log", nil, nil)
	seen := map[string]bool{}
	for _, it := range log["items"].([]any) {
		seen[it.(map[string]any)["action"].(string)] = true
	}
	for _, want := range []string{"mcp.approval.approved", "mcp.approval.used"} {
		if !seen[want] {
			t.Errorf("the audit log lacks %s: %v", want, seen)
		}
	}
	// and what was done is recorded as before
	if !seen["project.archived"] {
		t.Errorf("the archive itself must still be recorded: %v", seen)
	}
}

func TestNotEveryToolNeedsAPerson(t *testing.T) {
	_, write, _, _ := mcpSetup(t)
	for name, args := range map[string]map[string]any{
		"create_work_item": {"project": "ALUR", "title": "Fine"},
		"create_label":     {"project": "ALUR", "name": "bug"},
		"rename_workspace": {"name": "Acme Labs"},
		"update_project":   {"project": "ALUR", "name": "Alur v2"}, // a rename, not who can see it
	} {
		if r := tool(t, write, name, args); r["isError"] == true {
			t.Errorf("%s is not sensitive and must not wait: %v", name, r)
		}
	}
}
