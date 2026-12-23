package server_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"testing"

	"alur.work/v2/internal/github"
)

func TestGithubPullRequests(t *testing.T) {
	e, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects", map[string]any{"identifier": "DOC", "name": "Docs"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Icons"}, nil)
	ada.do("POST", base+"/projects/DOC/work-items", map[string]any{"title": "Guide"}, nil)
	anon := &person{e: e, client: &http.Client{}}

	// Only owners and admins set it up.
	if c, _ := bob.do("GET", base+"/integrations/github", nil, nil); c != 403 {
		t.Errorf("a member reads the settings = %d, want 403", c)
	}
	if c, _ := bob.do("PUT", base+"/integrations/github", map[string]any{"enabled": true}, nil); c != 403 {
		t.Errorf("a member sets it up = %d, want 403", c)
	}
	_, st := ada.do("GET", base+"/integrations/github", nil, nil)
	if st["enabled"] != false || st["webhook_path"] != "" && st["webhook_path"] != nil {
		t.Errorf("before: %v", st)
	}
	c, st := ada.do("PUT", base+"/integrations/github", map[string]any{"enabled": true}, nil)
	secret, _ := st["secret"].(string)
	path, _ := st["webhook_path"].(string)
	if c != 200 || secret == "" || path == "" {
		t.Fatalf("set up = %d %v", c, st)
	}
	if _, again := ada.do("GET", base+"/integrations/github", nil, nil); again["secret"] != "" && again["secret"] != nil {
		t.Errorf("the secret is shown again: %v", again)
	}

	send := func(path, event, secret string, payload map[string]any) (int, map[string]any) {
		body, _ := json.Marshal(payload)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		headers := map[string]string{"X-GitHub-Event": event, "X-Hub-Signature-256": "sha256=" + hex.EncodeToString(mac.Sum(nil))}
		code, text := anon.raw("POST", path, string(body), headers)
		var out map[string]any
		_ = json.Unmarshal([]byte(text), &out)
		return code, out
	}
	pr := func(action, title, branch, state string, merged bool) map[string]any {
		return map[string]any{"action": action, "repository": map[string]any{"full_name": "acme/alur"}, "pull_request": map[string]any{
			"number": 7, "title": title, "body": "closes DOC-1", "html_url": "https://github.com/acme/alur/pull/7", "state": state, "merged": merged,
			"head": map[string]any{"ref": branch}, "user": map[string]any{"login": "grace"}}}
	}

	// Signed pull requests are kept against every work item they name.
	c, r := send(path, "pull_request", secret, pr("opened", "Passkey login (ALUR-1)", "alur-2-icons", "open", false))
	if c != 200 || r["linked"] != float64(3) {
		t.Fatalf("opened = %d %v", c, r)
	}
	list := func(project, seq string) []any {
		_, l := ada.do("GET", base+"/projects/"+project+"/work-items/"+seq+"/pull-requests", nil, nil)
		return l["items"].([]any)
	}
	one := list("ALUR", "1")
	if len(one) != 1 || one[0].(map[string]any)["state"] != "open" || one[0].(map[string]any)["number"] != float64(7) || one[0].(map[string]any)["repository"] != "acme/alur" || one[0].(map[string]any)["author"] != "grace" {
		t.Errorf("ALUR-1: %v", one)
	}
	if len(list("ALUR", "2")) != 1 || len(list("DOC", "1")) != 1 {
		t.Error("the branch name and the text should link too")
	}
	// The same pull request again updates it; merged is a state of its own.
	if c, _ := send(path, "pull_request", secret, pr("closed", "Passkey login (ALUR-1)", "alur-2-icons", "closed", true)); c != 200 {
		t.Fatalf("merged = %d", c)
	}
	one = list("ALUR", "1")
	if len(one) != 1 || one[0].(map[string]any)["state"] != "merged" {
		t.Errorf("after merge: %v", one)
	}
	send(path, "pull_request", secret, pr("closed", "Passkey login (ALUR-1)", "x", "closed", false))
	if got := list("ALUR", "1")[0].(map[string]any)["state"]; got != "closed" {
		t.Errorf("closed without merge: %v", got)
	}
	// A pull request that names nothing, a name that is not a work item, and other events change nothing.
	if c, r := send(path, "pull_request", secret, map[string]any{"action": "opened", "repository": map[string]any{"full_name": "a/b"}, "pull_request": map[string]any{"number": 9, "title": "Tidy up", "state": "open", "head": map[string]any{"ref": "tidy"}}}); c != 200 || r["linked"] != float64(0) {
		t.Errorf("nothing named = %d %v", c, r)
	}
	if c, r := send(path, "pull_request", secret, map[string]any{"action": "opened", "repository": map[string]any{"full_name": "a/b"}, "pull_request": map[string]any{"number": 9, "title": "ALUR-99 and ZZ-1", "state": "open", "head": map[string]any{"ref": "x"}}}); c != 200 || r["linked"] != float64(0) {
		t.Errorf("not work items = %d %v", c, r)
	}
	if c, _ := send(path, "ping", secret, map[string]any{"zen": "keep it logically awesome"}); c != 200 {
		t.Errorf("ping = %d", c)
	}

	if c, r := send(path, "issues", secret, pr("opened", "ALUR-2 as an issue", "x", "open", false)); c != 200 || r["linked"] != float64(0) {
		t.Errorf("an event that is not a pull request = %d %v", c, r)
	}
	if _, again := ada.do("PUT", base+"/integrations/github", map[string]any{"enabled": true}, nil); again["secret"] != "" && again["secret"] != nil {
		t.Errorf("turning it on again shows the secret: %v", again)
	}
	ada.do("DELETE", base+"/projects/DOC/work-items/1", nil, nil)
	if c, r := send(path, "pull_request", secret, map[string]any{"action": "opened", "repository": map[string]any{"full_name": "a/b"}, "pull_request": map[string]any{"number": 11, "title": "DOC-1", "state": "open", "head": map[string]any{"ref": "x"}}}); c != 200 || r["linked"] != float64(0) {
		t.Errorf("a deleted work item = %d %v", c, r)
	}

	// Refused: a wrong secret, a wrong address, and an integration that is off.
	if c, _ := send(path, "pull_request", "wrong", pr("opened", "ALUR-1", "x", "open", false)); c != 401 {
		t.Errorf("a wrong secret = %d, want 401", c)
	}
	if c, _ := send("/api/v2/public/github/nonsense", "pull_request", secret, pr("opened", "ALUR-1", "x", "open", false)); c != 404 {
		t.Errorf("a wrong address = %d, want 404", c)
	}
	ada.do("PUT", base+"/integrations/github", map[string]any{"enabled": false}, nil)
	if c, _ := send(path, "pull_request", secret, pr("opened", "ALUR-2", "x", "open", false)); c != 404 {
		t.Errorf("an integration that is off = %d, want 404", c)
	}
	// A new address and secret replace the old ones.
	_, st2 := ada.do("PUT", base+"/integrations/github", map[string]any{"enabled": true, "rotate": true}, nil)
	if st2["secret"] == secret || st2["webhook_path"] == path {
		t.Errorf("rotate kept them: %v", st2)
	}
	if c, _ := send(path, "pull_request", secret, pr("opened", "ALUR-2", "x", "open", false)); c != 404 {
		t.Errorf("the old address after rotating = %d, want 404", c)
	}
	// Who may see the pull requests: anyone who may see the work item.
	if c, _ := bob.do("GET", base+"/projects/ALUR/work-items/1/pull-requests", nil, nil); c != 200 {
		t.Errorf("a member reads them = %d", c)
	}
	if c, _ := ada.do("GET", base+"/projects/ALUR/work-items/99/pull-requests", nil, nil); c != 404 {
		t.Errorf("a work item that is not there = %d, want 404", c)
	}
}

func TestGithubKeys(t *testing.T) {
	got := github.Keys("Fix ALUR-12 and alur-12, see docs-3", "feature/ab-7-thing", "x-0000001 toolongcode12-1")
	want := []string{"ALUR-12", "DOCS-3", "AB-7", "X-0000001"}
	if len(got) != len(want) {
		t.Fatalf("keys %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("keys %v, want %v", got, want)
		}
	}
}
