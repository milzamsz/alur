package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"alur.work/v2/internal/ai"
	"alur.work/v2/internal/platform/outbox"
)

// A server that speaks the Chat Completions API and records what it was sent.
type fakeCompat struct {
	mu    sync.Mutex
	auth  string
	model string
	path  string
	reply string
	body  []byte
}

func (f *fakeCompat) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var in struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(b, &in)
		f.mu.Lock()
		f.auth, f.model, f.path, f.body = r.Header.Get("authorization"), in.Model, r.URL.Path, b
		f.mu.Unlock()
		out, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": f.reply}}}})
		_, _ = w.Write(out)
	})
}

func TestAWorkspaceBringsItsOwnModel(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login"}, nil)

	// With no model of the server and none of its own, the assistant is off.
	if _, st := ada.do("GET", base+"/ai/status", nil, nil); st["enabled"] != false {
		t.Fatalf("status: %v", st)
	}
	compat := &fakeCompat{reply: "From my own model (ALUR-1)."}
	srv := httptest.NewServer(compat.handler())
	defer srv.Close()

	// Only an owner or an admin brings a model; it is checked.
	in := map[string]any{"kind": "openai_compatible", "name": "Gateway", "base_url": srv.URL + "/v1", "model": "gpt-4o-mini", "api_key": "sk-test-1234567890"}
	if c, _ := bob.do("POST", base+"/ai/providers", in, nil); c != 403 {
		t.Errorf("a member bringing a model = %d, want 403", c)
	}
	if c, _ := ada.do("POST", base+"/ai/providers", map[string]any{"kind": "carrier-pigeon", "name": "x", "model": "m"}, nil); c != 422 {
		t.Errorf("an unknown kind = %d, want 422", c)
	}
	if c, _ := ada.do("POST", base+"/ai/providers", map[string]any{"kind": "openai_compatible", "name": "x", "model": "m", "base_url": "ftp://x.example"}, nil); c != 422 {
		t.Errorf("a bad address = %d, want 422", c)
	}
	if c, _ := ada.do("POST", base+"/ai/providers", map[string]any{"kind": "anthropic", "name": "x", "model": "m"}, nil); c != 422 {
		t.Errorf("an Anthropic model with no key = %d, want 422", c)
	}
	code, p := ada.do("POST", base+"/ai/providers", in, nil)
	if code != 201 || p["default"] != true || p["key_set"] != true {
		t.Fatalf("add = %d %v", code, p)
	}
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), "sk-test-1234567890") || p["key_hint"] != "…7890" {
		t.Errorf("the key must not be read back: %s", raw)
	}
	if _, list := ada.do("GET", base+"/ai/providers", nil, nil); strings.Contains(toJSON(list), "sk-test") {
		t.Errorf("the list leaks the key: %v", list)
	}
	if c, _ := bob.do("GET", base+"/ai/providers", nil, nil); c != 403 {
		t.Errorf("a member listing models = %d, want 403", c)
	}

	// Now it is on, and a question goes to that server with that key and model.
	if _, st := bob.do("GET", base+"/ai/status", nil, nil); st["enabled"] != true || st["source"] != "workspace" {
		t.Fatalf("status: %v", st)
	}
	code, ans := bob.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil)
	if code != 200 || ans["text"] != "From my own model (ALUR-1)." {
		t.Fatalf("ask = %d %v", code, ans)
	}
	compat.mu.Lock()
	if compat.auth != "Bearer sk-test-1234567890" || compat.model != "gpt-4o-mini" || compat.path != "/v1/chat/completions" {
		t.Errorf("request: auth %q model %q path %q", compat.auth, compat.model, compat.path)
	}
	compat.mu.Unlock()

	// A second model can take over, and removing the default hands the job to the one left.
	second := httptest.NewServer((&fakeCompat{reply: "Second."}).handler())
	defer second.Close()
	_, p2 := ada.do("POST", base+"/ai/providers", map[string]any{"kind": "openai_compatible", "name": "Local", "base_url": second.URL, "model": "llama"}, nil)
	if p2["default"] != false {
		t.Errorf("a second model must not take over by itself: %v", p2)
	}
	if c, _ := ada.do("PUT", base+"/ai/providers/"+p2["id"].(string)+"/default", nil, nil); c != 204 {
		t.Fatalf("make default = %d", c)
	}
	if _, a := bob.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil); a["text"] != "Second." {
		t.Errorf("the new default did not answer: %v", a)
	}
	if c, _ := ada.do("DELETE", base+"/ai/providers/"+p2["id"].(string), nil, nil); c != 204 {
		t.Fatalf("delete = %d", c)
	}
	if _, a := bob.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil); a["text"] != "From my own model (ALUR-1)." {
		t.Errorf("the first model should answer again: %v", a)
	}
	if c, _ := ada.do("DELETE", base+"/ai/providers/"+p["id"].(string), nil, nil); c != 204 {
		t.Fatalf("delete = %d", c)
	}
	if _, st := ada.do("GET", base+"/ai/status", nil, nil); st["enabled"] != false {
		t.Errorf("with every model removed the assistant is off: %v", st)
	}
}

func TestAnotherWorkspacesModelIsNotUsedOrSeen(t *testing.T) {
	_, login, _ := setup(t)
	ada, eve := login("ada@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	eve.do("POST", "/api/v2/workspaces", map[string]string{"slug": "evil", "name": "Evil"}, nil)
	srv := httptest.NewServer((&fakeCompat{reply: "x"}).handler())
	defer srv.Close()
	_, p := ada.do("POST", "/api/v2/workspaces/acme/ai/providers", map[string]any{"kind": "openai_compatible", "name": "G", "base_url": srv.URL, "model": "m"}, nil)
	if _, st := eve.do("GET", "/api/v2/workspaces/evil/ai/status", nil, nil); st["enabled"] != false {
		t.Errorf("another workspace's model answers here: %v", st)
	}
	if c, _ := eve.do("DELETE", "/api/v2/workspaces/evil/ai/providers/"+p["id"].(string), nil, nil); c != 404 {
		t.Errorf("deleting another workspace's model = %d, want 404", c)
	}
	if c, _ := eve.do("PUT", "/api/v2/workspaces/evil/ai/providers/"+p["id"].(string)+"/default", nil, nil); c != 404 {
		t.Errorf("choosing another workspace's model = %d, want 404", c)
	}
}

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestTheAssistantsUseIsCountedPerPersonAndForTheWorkspace(t *testing.T) {
	testAI = &fakeModel{reply: "ok"}
	t.Cleanup(func() { testAI = nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login"}, nil)
	for i := 0; i < 2; i++ {
		ada.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil)
	}
	bob.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items/1/ai/summary", nil, nil)

	_, mine := ada.do("GET", base+"/ai/usage", nil, nil)
	if mine["total"] != float64(3) || mine["scope"] != "me" || mine["kinds"].(map[string]any)["ask"] != float64(2) || mine["kinds"].(map[string]any)["summary"] != float64(1) {
		t.Errorf("ada's own use: %v", mine)
	}
	_, his := bob.do("GET", base+"/ai/usage", nil, nil)
	if his["total"] != float64(1) {
		t.Errorf("bob must only see his own: %v", his)
	}
	if c, _ := bob.do("GET", base+"/ai/usage?scope=workspace", nil, nil); c != 403 {
		t.Errorf("a member reading the workspace's use = %d, want 403", c)
	}
	_, all := ada.do("GET", base+"/ai/usage?scope=workspace", nil, nil)
	if all["total"] != float64(4) {
		t.Errorf("the workspace's use: %v", all)
	}
	if days, _ := all["days"].([]any); len(days) != 1 {
		t.Errorf("days: %v", all["days"])
	}
}

func TestAPageIsSummarizedOnlyForSomeoneWhoCanSeeIt(t *testing.T) {
	model := &fakeModel{reply: "A short summary."}
	testAI = model
	t.Cleanup(func() { testAI = nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	_, open := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Handbook", "content": "How we work: ship on Fridays"}, nil)
	_, secret := ada.do("POST", base+"/projects/SEC/pages", map[string]any{"title": "Plan", "content": "TOPSECRET details"}, nil)

	code, got := bob.do("POST", base+"/pages/"+open["id"].(string)+"/ai/summary", nil, nil)
	if code != 200 || got["text"] != "A short summary." {
		t.Fatalf("summary = %d %v", code, got)
	}
	if _, user := model.last(); !strings.Contains(user, "ship on Fridays") {
		t.Errorf("the page text did not reach the model: %s", user)
	}
	n := len(model.user)
	if c, _ := bob.do("POST", base+"/pages/"+secret["id"].(string)+"/ai/summary", nil, nil); c != 404 {
		t.Errorf("summarizing a page of a private project = %d, want 404", c)
	}
	if len(model.user) != n {
		t.Error("the model was asked about a page the person cannot see")
	}
	if c, _ := ada.do("POST", base+"/pages/"+secret["id"].(string)+"/ai/summary", nil, nil); c != 200 {
		t.Errorf("the owner's summary of the private page = %d", c)
	}
}

func TestAConversationIsKeptAndOnlyItsOwnerReadsIt(t *testing.T) {
	model := &fakeModel{reply: "Passkeys are in progress (ALUR-1)."}
	testAI = model
	t.Cleanup(func() { testAI = nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login", "description": "WebAuthn"}, nil)

	code, first := ada.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil)
	tid, _ := first["thread_id"].(string)
	if code != 200 || tid == "" {
		t.Fatalf("first answer = %d %v", code, first)
	}
	// A follow-up in the same conversation sees what was said before, even when nothing new matches.
	model.reply = "Yes, the second answer."
	code, second := ada.do("POST", base+"/ai/ask", map[string]any{"question": "and what else", "thread_id": tid}, nil)
	if code != 200 || second["thread_id"] != tid || second["text"] != "Yes, the second answer." {
		t.Fatalf("follow-up = %d %v", code, second)
	}
	if _, user := model.last(); !strings.Contains(user, "what about passkeys") || !strings.Contains(user, "Passkeys are in progress") {
		t.Errorf("the earlier turns did not reach the model: %s", user)
	}

	_, list := ada.do("GET", base+"/ai/threads", nil, nil)
	items, _ := list["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["title"] != "what about passkeys" {
		t.Fatalf("the list: %v", list)
	}
	_, got := ada.do("GET", base+"/ai/threads/"+tid, nil, nil)
	msgs, _ := got["messages"].([]any)
	if len(msgs) != 4 || msgs[0].(map[string]any)["role"] != "user" || msgs[1].(map[string]any)["role"] != "assistant" || msgs[2].(map[string]any)["body"] != "and what else" {
		t.Fatalf("the messages: %v", got)
	}
	if src, _ := msgs[1].(map[string]any)["sources"].([]any); len(src) != 1 {
		t.Errorf("the answer lost its sources: %v", msgs[1])
	}

	// Someone else cannot read it, continue it, list it or delete it.
	if c, _ := bob.do("GET", base+"/ai/threads/"+tid, nil, nil); c != 404 {
		t.Errorf("reading another's conversation = %d, want 404", c)
	}
	if c, _ := bob.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys", "thread_id": tid}, nil); c != 404 {
		t.Errorf("continuing another's conversation = %d, want 404", c)
	}
	if _, l := bob.do("GET", base+"/ai/threads", nil, nil); len(l["items"].([]any)) != 0 {
		t.Errorf("another's conversation is listed: %v", l)
	}
	if c, _ := bob.do("DELETE", base+"/ai/threads/"+tid, nil, nil); c != 404 {
		t.Errorf("deleting another's conversation = %d, want 404", c)
	}
	if c, _ := ada.do("DELETE", base+"/ai/threads/"+tid, nil, nil); c != 204 {
		t.Errorf("deleting one's own = %d", c)
	}
	if c, _ := ada.do("GET", base+"/ai/threads/"+tid, nil, nil); c != 404 {
		t.Errorf("after delete = %d, want 404", c)
	}
}

func TestTheAssistantReadsThePageThePersonIsOn(t *testing.T) {
	model := &fakeModel{reply: "It says to ship on Fridays."}
	testAI = model
	t.Cleanup(func() { testAI = nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	_, open := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Handbook", "content": "We ship on Fridays"}, nil)
	_, secret := ada.do("POST", base+"/projects/SEC/pages", map[string]any{"title": "Plan", "content": "TOPSECRET"}, nil)

	// Nothing in the question matches a word, yet the page the person is on is enough to answer from.
	code, ans := bob.do("POST", base+"/ai/ask", map[string]any{"question": "when do we release?", "page_id": open["id"]}, nil)
	if code != 200 || ans["text"] != "It says to ship on Fridays." {
		t.Fatalf("ask on a page = %d %v", code, ans)
	}
	if _, user := model.last(); !strings.Contains(user, "We ship on Fridays") {
		t.Errorf("the page did not reach the model: %s", user)
	}
	// A page the person may not see is left out of what the model gets, never read to them.
	bob.do("POST", base+"/ai/ask", map[string]any{"question": "when do we release?", "page_id": secret["id"]}, nil)
	if _, user := model.last(); strings.Contains(user, "TOPSECRET") {
		t.Errorf("a private page reached the model: %s", user)
	}
}

func TestTheAssistantWritesTextForAPageAndChangesNothing(t *testing.T) {
	model := &fakeModel{reply: "## Release notes\n- shipped"}
	testAI = model
	t.Cleanup(func() { testAI = nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	_, open := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Handbook", "content": "We ship on Fridays"}, nil)
	_, secret := ada.do("POST", base+"/projects/SEC/pages", map[string]any{"title": "Plan", "content": "TOPSECRET"}, nil)

	if c, _ := bob.do("POST", base+"/ai/write", map[string]any{"prompt": "x"}, nil); c != 422 {
		t.Errorf("a short prompt = %d, want 422", c)
	}
	code, got := bob.do("POST", base+"/ai/write", map[string]any{"prompt": "write release notes", "page_id": open["id"]}, nil)
	if code != 200 || got["text"] != "## Release notes\n- shipped" {
		t.Fatalf("write = %d %v", code, got)
	}
	if _, user := model.last(); !strings.Contains(user, "We ship on Fridays") || !strings.Contains(user, "write release notes") {
		t.Errorf("the request or the page did not reach the model: %s", user)
	}
	// Nothing was changed: the page is as it was.
	if _, pg := ada.do("GET", base+"/pages/"+open["id"].(string), nil, nil); pg["content"] != "We ship on Fridays" || pg["version"] != float64(1) {
		t.Errorf("the page was changed: %v", pg)
	}
	// A page the person may not see is not read into the request.
	bob.do("POST", base+"/ai/write", map[string]any{"prompt": "write something", "page_id": secret["id"]}, nil)
	if _, user := model.last(); strings.Contains(user, "TOPSECRET") {
		t.Errorf("a private page was read: %s", user)
	}
	if _, mine := bob.do("GET", base+"/ai/usage", nil, nil); mine["kinds"].(map[string]any)["write"] != float64(2) {
		t.Errorf("the writing is counted: %v", mine)
	}
	// A tone reaches the model's instructions; one that is not offered is refused.
	if c, _ := bob.do("POST", base+"/ai/write", map[string]any{"prompt": "write a short note", "tone": "concise"}, nil); c != 200 {
		t.Errorf("a tone = %d, want 200", c)
	}
	if system, _ := model.last(); !strings.Contains(system, "Be concise") {
		t.Errorf("the tone did not reach the instructions: %s", system)
	}
	if c, _ := bob.do("POST", base+"/ai/write", map[string]any{"prompt": "write a short note", "tone": "angry"}, nil); c != 422 {
		t.Errorf("an unknown tone = %d, want 422", c)
	}
}

func TestAnAgentHasTriggersAndItsRunsAreKeptForAdmins(t *testing.T) {
	model := &fakeModel{reply: "Triage: high priority."}
	testAI = model
	var runner *ai.Runner
	busHandlers = func(p *pgxpool.Pool) map[string][]outbox.Handler {
		runner = ai.NewRunner(p, testAI, true)
		return runner.Handlers()
	}
	t.Cleanup(func() { testAI, busHandlers = nil, nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)

	// What a person may write for an agent is checked.
	for _, bad := range []map[string]any{
		{"name": "x", "instructions": "y", "triggers": []any{map[string]any{"kind": "carrier-pigeon"}}},
		{"name": "x", "instructions": "y", "triggers": []any{map[string]any{"kind": "schedule"}}},
		{"name": "x", "instructions": "y", "triggers": []any{map[string]any{"kind": "schedule", "every": "hourly"}}},
		{"name": "x", "instructions": "y", "triggers": []any{map[string]any{"kind": "mention"}, map[string]any{"kind": "mention"}}},
		{"name": "x", "instructions": "y", "description": strings.Repeat("d", 301)},
	} {
		if c, _ := ada.do("POST", base+"/ai/agents", bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	code, ag := ada.do("POST", base+"/ai/agents", map[string]any{
		"name": "Triage Bot", "description": "Triages new work", "instructions": "Say how urgent a new item is.",
		"triggers": []any{map[string]any{"kind": "mention"}, map[string]any{"kind": "item_created"}, map[string]any{"kind": "schedule", "every": "daily"}},
	}, nil)
	if code != 201 || len(ag["triggers"].([]any)) != 3 {
		t.Fatalf("agent = %d %v", code, ag)
	}
	id := ag["id"].(string)
	runs := func() []any {
		_, l := ada.do("GET", base+"/ai/agents/"+id+"/runs", nil, nil)
		items, _ := l["items"].([]any)
		return items
	}
	if c, _ := bob.do("GET", base+"/ai/agents/"+id+"/runs", nil, nil); c != 403 {
		t.Errorf("a member reading the runs = %d, want 403", c)
	}
	if c, _ := bob.do("POST", base+"/ai/agents/"+id+"/run", nil, nil); c != 403 {
		t.Errorf("a member running an agent = %d, want 403", c)
	}

	// A new work item sets it off, and the run says which item it was about.
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login", "description": "Use WebAuthn"}, nil)
	eventually(t, "a run for the new work item", func() bool { return len(runs()) == 1 })
	r0 := runs()[0].(map[string]any)
	if r0["trigger"] != "item_created" || r0["subject_label"] != "ALUR-1" || r0["output"] != "Triage: high priority." {
		t.Errorf("the run: %v", r0)
	}
	if _, user := model.last(); !strings.Contains(user, "Passkeys login") || !strings.Contains(user, "Use WebAuthn") {
		t.Errorf("the item did not reach the model: %s", user)
	}

	// A comment that does not name it changes nothing; one that does sets it off.
	ada.do("POST", base+"/projects/ALUR/work-items/1/comments", map[string]any{"body": "Looks fine to me"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items/1/comments", map[string]any{"body": "thanks @triage-botany, a longer name is not the agent"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items/1/comments", map[string]any{"body": "@Triage-Bot what do you think?"}, nil)
	eventually(t, "a run for the mention", func() bool { return len(runs()) == 2 })
	time.Sleep(300 * time.Millisecond)
	if n := len(runs()); n != 2 {
		t.Errorf("runs = %d, want 2: only the comment that names the agent sets it off", n)
	}
	if runs()[0].(map[string]any)["trigger"] != "mention" {
		t.Errorf("newest first: %v", runs())
	}

	// Run by hand: over the open work.
	code, manual := ada.do("POST", base+"/ai/agents/"+id+"/run", nil, nil)
	if code != 200 || manual["trigger"] != "manual" || manual["output"] != "Triage: high priority." {
		t.Fatalf("run now = %d %v", code, manual)
	}
	if _, user := model.last(); !strings.Contains(user, "ALUR-1 Passkeys login") {
		t.Errorf("the open work did not reach the model: %s", user)
	}

	// The schedule: due when it never ran, not again within the day, due again after it.
	n := len(runs())
	if err := runner.RunDue(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(runs()) != n+1 {
		t.Fatalf("a schedule never run is due: %d runs, was %d", len(runs()), n)
	}
	if err := runner.RunDue(context.Background(), time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(runs()) != n+1 {
		t.Errorf("a schedule that ran two hours ago is not due: %d runs", len(runs()))
	}
	if err := runner.RunDue(context.Background(), time.Now().Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if len(runs()) != n+2 {
		t.Errorf("a daily schedule is due after a day: %d runs", len(runs()))
	}

	// An agent can be changed and removed; its runs go with it.
	if c, _ := bob.do("PUT", base+"/ai/agents/"+id, map[string]any{"name": "x", "instructions": "y"}, nil); c != 403 {
		t.Errorf("a member changing an agent = %d, want 403", c)
	}
	if c, got := ada.do("PUT", base+"/ai/agents/"+id, map[string]any{"name": "Triage Bot", "instructions": "New instructions.", "triggers": []any{}}, nil); c != 200 || len(got["triggers"].([]any)) != 0 {
		t.Errorf("update = %d %v", c, got)
	}
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Second item"}, nil)
	time.Sleep(500 * time.Millisecond)
	if len(runs()) != n+2 {
		t.Errorf("an agent with no triggers must not run on events")
	}
	if c, _ := ada.do("DELETE", base+"/ai/agents/"+id, nil, nil); c != 204 {
		t.Errorf("delete = %d", c)
	}
	if c, _ := ada.do("GET", base+"/ai/agents/"+id+"/runs", nil, nil); c != 200 || len(runs()) != 0 {
		t.Errorf("the runs of a removed agent: %d %v", c, runs())
	}
}

func TestAWorkspaceTurnsPartsOfTheAssistantOffAndKeepsSkills(t *testing.T) {
	model := &fakeModel{reply: "ok"}
	testAI = model
	t.Cleanup(func() { testAI = nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login"}, nil)
	ask := func(who *person) int {
		c, _ := who.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil)
		return c
	}

	// Everything is on until the workspace chooses.
	if _, st := bob.do("GET", base+"/ai/settings", nil, nil); st["enabled"] != true || st["agents_enabled"] != true || st["memory_enabled"] != true {
		t.Fatalf("defaults: %v", st)
	}
	if c, _ := bob.do("PUT", base+"/ai/settings", map[string]any{"enabled": false, "agents_enabled": false, "memory_enabled": false}, nil); c != 403 {
		t.Errorf("a member turning it off = %d, want 403", c)
	}
	// Memory off: the facts stay, but the model is not shown them.
	ada.do("POST", base+"/ai/memories", map[string]any{"body": "Sprint reviews are on Fridays"}, nil)
	_, ag := ada.do("POST", base+"/ai/agents", map[string]any{"name": "Release manager", "instructions": "Answer as release notes."}, nil)
	ada.do("PUT", base+"/ai/settings", map[string]any{"enabled": true, "agents_enabled": false, "memory_enabled": false}, nil)
	_, st := bob.do("GET", base+"/ai/status", nil, nil)
	if st["agents"] != false || st["memory"] != false || st["enabled"] != true {
		t.Errorf("status: %v", st)
	}
	c, _ := bob.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys", "agent_id": ag["id"]}, nil)
	if sys, _ := model.last(); c != 200 || strings.Contains(sys, "Sprint reviews") || strings.Contains(sys, "release notes") {
		t.Errorf("memory or an agent reached the model although both are off: %d %s", c, sys)
	}
	if _, l := bob.do("GET", base+"/ai/agents", nil, nil); len(l["items"].([]any)) != 0 {
		t.Errorf("agents are listed although they are off: %v", l)
	}
	// The assistant off: it answers nothing, and an admin can turn it back on.
	ada.do("PUT", base+"/ai/settings", map[string]any{"enabled": false, "agents_enabled": true, "memory_enabled": true}, nil)
	if ask(bob) != 404 {
		t.Error("the assistant answered although the workspace turned it off")
	}
	if _, st := bob.do("GET", base+"/ai/status", nil, nil); st["enabled"] != false {
		t.Errorf("status when off: %v", st)
	}
	if c, _ := ada.do("PUT", base+"/ai/settings", map[string]any{"enabled": true, "agents_enabled": true, "memory_enabled": true}, nil); c != 200 || ask(bob) != 200 {
		t.Error("turning it back on")
	}

	// Skills: the workspace's are for owners and admins, a person's own are theirs alone.
	code, ws := ada.do("POST", base+"/ai/skills", map[string]any{"scope": "workspace", "name": "/Weekly-Report", "description": "d", "prompt": "Summarize the week"}, nil)
	if code != 201 || ws["name"] != "weekly-report" {
		t.Fatalf("workspace skill = %d %v", code, ws)
	}
	if c, _ := bob.do("POST", base+"/ai/skills", map[string]any{"scope": "workspace", "name": "mine", "prompt": "Summarize it"}, nil); c != 403 {
		t.Errorf("a member making a workspace skill = %d, want 403", c)
	}
	code, mine := bob.do("POST", base+"/ai/skills", map[string]any{"scope": "personal", "name": "my-day", "prompt": "What is on my plate"}, nil)
	if code != 201 {
		t.Fatalf("personal skill = %d %v", code, mine)
	}
	for _, bad := range []map[string]any{{"scope": "workspace", "name": "Bad Name!", "prompt": "abc"}, {"scope": "personal", "name": "ok", "prompt": "x"}, {"scope": "nope", "name": "ok", "prompt": "abc"}} {
		if c, _ := ada.do("POST", base+"/ai/skills", bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	if c, _ := ada.do("POST", base+"/ai/skills", map[string]any{"scope": "workspace", "name": "weekly-report", "prompt": "again"}, nil); c != 409 {
		t.Errorf("the same name = %d, want 409", c)
	}
	names := func(who *person) string {
		_, l := who.do("GET", base+"/ai/skills", nil, nil)
		var out []string
		for _, x := range l["items"].([]any) {
			out = append(out, x.(map[string]any)["name"].(string))
		}
		return strings.Join(out, ",")
	}
	if n := names(bob); !strings.Contains(n, "weekly-report") || !strings.Contains(n, "my-day") {
		t.Errorf("bob sees %q", n)
	}
	if n := names(ada); !strings.Contains(n, "weekly-report") || strings.Contains(n, "my-day") {
		t.Errorf("ada sees %q: another person's skill must not show", n)
	}
	if c, _ := ada.do("DELETE", base+"/ai/skills/"+mine["id"].(string), nil, nil); c != 404 {
		t.Errorf("an admin deleting someone's personal skill = %d, want 404", c)
	}
	if c, _ := bob.do("DELETE", base+"/ai/skills/"+ws["id"].(string), nil, nil); c != 404 {
		t.Errorf("a member deleting a workspace skill = %d, want 404", c)
	}
	if c, _ := bob.do("DELETE", base+"/ai/skills/"+mine["id"].(string), nil, nil); c != 204 {
		t.Errorf("deleting one's own = %d", c)
	}
	if c, _ := ada.do("DELETE", base+"/ai/skills/"+ws["id"].(string), nil, nil); c != 204 {
		t.Errorf("an admin deleting a workspace skill = %d", c)
	}
}

func TestUsageIsBrokenDownByPersonAndAgentAndExported(t *testing.T) {
	testAI = &fakeModel{reply: "ok"}
	var runner *ai.Runner
	busHandlers = func(p *pgxpool.Pool) map[string][]outbox.Handler {
		runner = ai.NewRunner(p, testAI, true)
		return runner.Handlers()
	}
	t.Cleanup(func() { testAI, busHandlers = nil, nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login"}, nil)
	_, ag := ada.do("POST", base+"/ai/agents", map[string]any{"name": "Standup", "instructions": "Write a standup."}, nil)
	ada.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil)
	bob.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil)
	bob.do("POST", base+"/ai/ask", map[string]any{"question": "what about passkeys"}, nil)
	ada.do("POST", base+"/ai/agents/"+ag["id"].(string)+"/run", nil, nil)

	_, all := ada.do("GET", base+"/ai/usage?scope=workspace", nil, nil)
	users, _ := all["users"].([]any)
	if len(users) != 2 || users[0].(map[string]any)["count"] != float64(2) {
		t.Errorf("by person: %v", all["users"])
	}
	agents, _ := all["agents"].([]any)
	if len(agents) != 1 || agents[0].(map[string]any)["name"] != "Standup" || all["kinds"].(map[string]any)["agent"] != float64(1) {
		t.Errorf("by agent: %v %v", all["agents"], all["kinds"])
	}
	_, mine := bob.do("GET", base+"/ai/usage", nil, nil)
	if u, _ := mine["users"].([]any); len(u) != 0 || mine["total"] != float64(2) {
		t.Errorf("a person's own use names no one: %v", mine)
	}
	if c, _ := bob.do("GET", base+"/ai/usage?scope=workspace", nil, nil); c != 403 {
		t.Errorf("a member reading the workspace's use = %d, want 403", c)
	}
	if c, _ := bob.do("GET", base+"/ai/usage/export.csv?scope=workspace", nil, nil); c != 403 {
		t.Errorf("a member exporting the workspace's use = %d, want 403", c)
	}
	if c, _ := ada.do("GET", base+"/ai/usage/export.csv?scope=workspace", nil, nil); c != 200 {
		t.Errorf("an admin exporting = %d", c)
	}
}

func TestWikiLabelsAreManagedByAdminsAcrossWikiPages(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "APP", "name": "App"}, nil)
	_, p1 := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "One"}, nil)
	_, p2 := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Two"}, nil)
	_, pp := ada.do("POST", base+"/projects/APP/pages", map[string]any{"title": "Of a project"}, nil)
	ada.do("PUT", base+"/pages/"+p1["id"].(string)+"/labels", map[string]any{"labels": []string{"Docs", "howto"}}, nil)
	ada.do("PUT", base+"/pages/"+p2["id"].(string)+"/labels", map[string]any{"labels": []string{"docs", "Guide"}}, nil)
	ada.do("PUT", base+"/pages/"+pp["id"].(string)+"/labels", map[string]any{"labels": []string{"docs"}}, nil)

	counts := func() map[string]float64 {
		_, l := ada.do("GET", base+"/wiki/labels", nil, nil)
		out := map[string]float64{}
		for _, x := range l["items"].([]any) {
			m := x.(map[string]any)
			out[strings.ToLower(m["label"].(string))] = m["count"].(float64)
		}
		return out
	}
	// A label is counted without telling case apart, and only on wiki pages.
	if c := counts(); c["docs"] != 2 || c["howto"] != 1 || c["guide"] != 1 || len(c) != 3 {
		t.Fatalf("counts: %v", c)
	}
	if c, _ := bob.do("GET", base+"/wiki/labels", nil, nil); c != 403 {
		t.Errorf("a member listing = %d, want 403", c)
	}
	if c, _ := bob.do("PUT", base+"/wiki/labels/docs", map[string]any{"name": "x"}, nil); c != 403 {
		t.Errorf("a member renaming = %d, want 403", c)
	}
	if c, _ := ada.do("PUT", base+"/wiki/labels/nothing", map[string]any{"name": "x"}, nil); c != 404 {
		t.Errorf("renaming a label no page has = %d, want 404", c)
	}
	if c, _ := ada.do("PUT", base+"/wiki/labels/docs", map[string]any{"name": strings.Repeat("x", 31)}, nil); c != 422 {
		t.Errorf("a long name = %d, want 422", c)
	}
	// Renaming onto a name a page already has leaves it one label; the project page is left alone.
	if c, _ := ada.do("PUT", base+"/wiki/labels/howto", map[string]any{"name": "Guide"}, nil); c != 204 {
		t.Fatalf("rename = %d", c)
	}
	if c := counts(); c["guide"] != 2 || c["howto"] != 0 {
		t.Errorf("after rename: %v", c)
	}
	if c, _ := ada.do("PUT", base+"/wiki/labels/docs", map[string]any{"name": "Docs"}, nil); c != 204 {
		t.Fatalf("a change of case = %d", c)
	}
	if c := counts(); c["docs"] != 2 {
		t.Errorf("a change of case must not lose labels: %v", c)
	}
	if _, got := ada.do("GET", base+"/pages/"+pp["id"].(string), nil, nil); got["id"] == nil {
		t.Errorf("project page: %v", got)
	}
	if c, _ := ada.do("DELETE", base+"/wiki/labels/GUIDE", nil, nil); c != 204 {
		t.Errorf("delete = %d", c)
	}
	if c := counts(); c["guide"] != 0 || c["docs"] != 2 {
		t.Errorf("after delete: %v", c)
	}
}

func TestAQuestionCanPickOneOfTheWorkspacesModels(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, eve := login("ada@example.com"), login("bob@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	eve.do("POST", "/api/v2/workspaces", map[string]string{"slug": "evil", "name": "Evil"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login"}, nil)
	first := httptest.NewServer((&fakeCompat{reply: "From the first."}).handler())
	second := httptest.NewServer((&fakeCompat{reply: "From the second."}).handler())
	other := httptest.NewServer((&fakeCompat{reply: "From another workspace."}).handler())
	defer first.Close()
	defer second.Close()
	defer other.Close()
	_, p1 := ada.do("POST", base+"/ai/providers", map[string]any{"kind": "openai_compatible", "name": "First", "base_url": first.URL, "model": "m1", "api_key": "sk-secret-first-1234"}, nil)
	_, p2 := ada.do("POST", base+"/ai/providers", map[string]any{"kind": "openai_compatible", "name": "Second", "base_url": second.URL, "model": "m2"}, nil)
	_, po := eve.do("POST", "/api/v2/workspaces/evil/ai/providers", map[string]any{"kind": "openai_compatible", "name": "Theirs", "base_url": other.URL, "model": "m3"}, nil)

	// A member sees names, never addresses or keys.
	code, list := bob.do("GET", base+"/ai/models", nil, nil)
	items, _ := list["items"].([]any)
	if code != 200 || len(items) != 2 || strings.Contains(toJSON(list), "sk-secret") || strings.Contains(toJSON(list), first.URL) {
		t.Fatalf("models = %d %v", code, list)
	}
	ask := func(model any) (int, string) {
		body := map[string]any{"question": "what about passkeys"}
		if model != nil {
			body["model_id"] = model
		}
		c, a := bob.do("POST", base+"/ai/ask", body, nil)
		txt, _ := a["text"].(string)
		return c, txt
	}
	if c, txt := ask(nil); c != 200 || txt != "From the first." {
		t.Errorf("the default answers: %d %q", c, txt)
	}
	if c, txt := ask(p2["id"]); c != 200 || txt != "From the second." {
		t.Errorf("the model picked answers: %d %q", c, txt)
	}
	if c, _ := ask(po["id"]); c != 404 {
		t.Errorf("another workspace's model = %d, want 404", c)
	}
	_ = p1
}

func TestBuildProposesAPlanAndMakesNothing(t *testing.T) {
	model := &fakeModel{reply: `{"summary":"One work item.","actions":[{"type":"create_work_item","project":"ALUR","title":"Fix passkeys","description":"d"},{"type":"drop_tables"}]}`}
	testAI = model
	t.Cleanup(func() { testAI = nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login"}, nil)

	if c, _ := bob.do("POST", base+"/ai/build", map[string]any{"question": "x"}, nil); c != 422 {
		t.Errorf("a short request = %d, want 422", c)
	}
	code, plan := bob.do("POST", base+"/ai/build", map[string]any{"question": "plan work for passkeys"}, nil)
	actions, _ := plan["actions"].([]any)
	if code != 200 || plan["summary"] != "One work item." || len(actions) != 1 || actions[0].(map[string]any)["type"] != "create_work_item" || plan["thread_id"] == nil {
		t.Fatalf("plan = %d %v", code, plan)
	}
	if sys, user := model.last(); !strings.Contains(sys, "propose at most 5 actions") || !strings.Contains(user, "Passkeys login") {
		t.Errorf("the request did not reach the model with the work: %s | %s", sys, user)
	}
	// Nothing was made: the project still has its one work item.
	if _, l := ada.do("GET", base+"/projects/ALUR/work-items", nil, nil); len(l["items"].([]any)) != 1 {
		t.Errorf("a plan made something: %v", l)
	}
	// The exchange is kept in a conversation of the person's own.
	tid := plan["thread_id"].(string)
	if c, _ := ada.do("POST", base+"/ai/build", map[string]any{"question": "plan work for passkeys", "thread_id": tid}, nil); c != 404 {
		t.Errorf("building in another's conversation = %d, want 404", c)
	}
	if _, mine := bob.do("GET", base+"/ai/usage", nil, nil); mine["kinds"].(map[string]any)["build"] != float64(1) {
		t.Errorf("the plan is counted: %v", mine)
	}
}

func TestAWorkspaceHasATimeZoneAndASize(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme/profile"
	if _, p := bob.do("GET", base, nil, nil); p["timezone"] != "UTC" || p["company_size"] != "" {
		t.Fatalf("defaults: %v", p)
	}
	if c, _ := bob.do("PUT", base, map[string]any{"timezone": "Asia/Jakarta", "company_size": "2-10"}, nil); c != 403 {
		t.Errorf("a member changing it = %d, want 403", c)
	}
	for _, bad := range []map[string]any{{"timezone": "Mars/Base", "company_size": ""}, {"timezone": "", "company_size": ""}, {"timezone": "UTC", "company_size": "huge"}} {
		if c, _ := ada.do("PUT", base, bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	if c, got := ada.do("PUT", base, map[string]any{"timezone": "Asia/Jakarta", "company_size": "11-50"}, nil); c != 200 || got["timezone"] != "Asia/Jakarta" {
		t.Fatalf("change = %d %v", c, got)
	}
	if _, p := bob.do("GET", base, nil, nil); p["timezone"] != "Asia/Jakarta" || p["company_size"] != "11-50" {
		t.Errorf("a member reads what the admin set: %v", p)
	}
}

func TestAWorkspaceWearsAnEmojiOnAColor(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme/profile"
	if _, p := bob.do("GET", base, nil, nil); p["logo_emoji"] != "" || p["logo_color"] != "" {
		t.Fatalf("no logo at first: %v", p)
	}
	for _, bad := range []map[string]any{
		{"timezone": "UTC", "company_size": "", "logo_emoji": "", "logo_color": "neon"},
		{"timezone": "UTC", "company_size": "", "logo_emoji": "<b>hi</b>", "logo_color": ""},
		{"timezone": "UTC", "company_size": "", "logo_emoji": "abcdefghijk", "logo_color": ""},
	} {
		if c, _ := ada.do("PUT", base, bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	if c, _ := bob.do("PUT", base, map[string]any{"timezone": "UTC", "company_size": "", "logo_emoji": "🚀", "logo_color": "blue"}, nil); c != 403 {
		t.Errorf("a member setting the logo = %d, want 403", c)
	}
	if c, got := ada.do("PUT", base, map[string]any{"timezone": "UTC", "company_size": "", "logo_emoji": "🚀", "logo_color": "blue"}, nil); c != 200 || got["logo_emoji"] != "🚀" {
		t.Fatalf("set = %d %v", c, got)
	}
	// Every member sees it in the workspace list, which the switcher draws.
	_, l := bob.do("GET", "/api/v2/workspaces", nil, nil)
	items, _ := l["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["logo_emoji"] != "🚀" || items[0].(map[string]any)["logo_color"] != "blue" {
		t.Errorf("list: %v", l)
	}
}

func TestAProjectHasACoverAnEmojiALeadAndCanBeJoined(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme/projects"
	for _, bad := range []map[string]any{{"identifier": "A", "name": "A", "cover": "nope"}, {"identifier": "A", "name": "A", "lead_id": "not-an-id"}, {"identifier": "A", "name": "A", "lead_id": "00000000-0000-0000-0000-000000000001"}, {"identifier": "A", "name": "A", "icon": "toolongtoolong"}} {
		if c, _ := ada.do("POST", base, bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	code, p := ada.do("POST", base, map[string]any{"identifier": "TEST", "name": "Test", "icon": "💻", "cover": "stones", "lead_id": bob.id(), "description": "d"}, nil)
	if code != 201 || p["cover"] != "stones" || p["icon"] != "💻" || p["lead_id"] != bob.id() || p["role"] != "admin" {
		t.Fatalf("create = %d %v", code, p)
	}
	// The list says who leads, and what the caller's place is: bob leads without being a member, ada is admin.
	_, l := bob.do("GET", base, nil, nil)
	got := l["items"].([]any)[0].(map[string]any)
	if got["lead_name"] == "" || got["role"] != nil && got["role"] != "" {
		t.Errorf("bob sees %v", got)
	}
	// Join: a member of the workspace joins a public project; a guest cannot; a private project cannot be joined.
	if c, _ := bob.do("POST", base+"/TEST/join", nil, nil); c != 204 {
		t.Fatalf("join = %d", c)
	}
	if c, _ := bob.do("POST", base+"/TEST/join", nil, nil); c != 204 {
		t.Errorf("joining twice = %d, want 204", c)
	}
	_, l = bob.do("GET", base, nil, nil)
	if l["items"].([]any)[0].(map[string]any)["role"] != "member" {
		t.Errorf("after joining: %v", l)
	}
	if c, _ := gus.do("POST", base+"/TEST/join", nil, nil); c != 403 {
		t.Errorf("a guest joining = %d, want 403", c)
	}
	ada.do("POST", base, map[string]any{"identifier": "SEC", "name": "Secret", "visibility": "private"}, nil)
	if c, _ := bob.do("POST", base+"/SEC/join", nil, nil); c != 404 {
		t.Errorf("joining a private project = %d, want 404", c)
	}
	// The cover and the lead can be changed, and the lead taken away.
	if c, got := ada.do("PATCH", base+"/TEST", map[string]any{"cover": "ocean", "lead_id": ""}, nil); c != 200 || got["cover"] != "ocean" || got["lead_id"] != nil {
		t.Errorf("update = %d %v", c, got)
	}
	if c, _ := ada.do("PATCH", base+"/TEST", map[string]any{"lead_id": gus.id()}, nil); c != 200 {
		t.Errorf("a lead who is a guest of the workspace is still a member of it: %d", c)
	}
	if c, _ := ada.do("PATCH", base+"/TEST", map[string]any{"cover": "nope"}, nil); c != 422 {
		t.Errorf("a bad cover = %d, want 422", c)
	}
}

func TestTemplatesAreKeptByAdminsAndReadByEveryone(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme/templates"
	proj := map[string]any{"kind": "project", "name": "Software", "description": "A software project", "data": map[string]any{
		"description": "Ship it", "icon": "💻", "visibility": "private", "cover": "ocean", "features": map[string]any{"cycles": true, "modules": false}, "labels": []any{"bug", "feature"}, "extra": "dropped"}}
	if c, _ := bob.do("POST", base, proj, nil); c != 403 {
		t.Errorf("a member keeping a template = %d, want 403", c)
	}
	code, p := ada.do("POST", base, proj, nil)
	if code != 201 {
		t.Fatalf("project template = %d %v", code, p)
	}
	data := p["data"].(map[string]any)
	if _, kept := data["extra"]; kept || data["visibility"] != "private" || len(data["labels"].([]any)) != 2 || data["features"].(map[string]any)["cycles"] != true {
		t.Errorf("a template keeps only what its kind holds: %v", data)
	}
	if c, _ := ada.do("POST", base, proj, nil); c != 409 {
		t.Errorf("the same name = %d, want 409", c)
	}
	code, wi := ada.do("POST", base, map[string]any{"kind": "work_item", "name": "Bug report", "data": map[string]any{"title": "Bug: ", "description": "Steps:\n", "priority": "high"}}, nil)
	if code != 201 {
		t.Fatalf("work item template = %d %v", code, wi)
	}
	if c, _ := ada.do("POST", base, map[string]any{"kind": "page", "name": "Meeting notes", "data": map[string]any{"title": "Meeting", "content": "## Agenda\n"}}, nil); c != 201 {
		t.Errorf("page template = %d", c)
	}
	for _, bad := range []map[string]any{
		{"kind": "folder", "name": "x"},
		{"kind": "page", "name": ""},
		{"kind": "work_item", "name": "x", "data": map[string]any{"priority": "huge"}},
		{"kind": "work_item", "name": "x", "data": map[string]any{"title": strings.Repeat("t", 201)}},
		{"kind": "project", "name": "x", "data": map[string]any{"visibility": "secret"}},
		{"kind": "project", "name": "x", "data": map[string]any{"features": map[string]any{"teleport": true}}},
		{"kind": "project", "name": "x", "data": map[string]any{"labels": []any{""}}},
	} {
		if c, _ := ada.do("POST", base, bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	// Everyone reads them, by kind.
	_, all := bob.do("GET", base, nil, nil)
	_, only := bob.do("GET", base+"?kind=work_item", nil, nil)
	if len(all["items"].([]any)) != 3 || len(only["items"].([]any)) != 1 {
		t.Errorf("list: %d, work items: %d", len(all["items"].([]any)), len(only["items"].([]any)))
	}
	// A template is changed in place and keeps its kind; only admins change or remove one.
	id := wi["id"].(string)
	if c, _ := bob.do("PUT", base+"/"+id, map[string]any{"kind": "work_item", "name": "x"}, nil); c != 403 {
		t.Errorf("a member changing = %d, want 403", c)
	}
	if c, got := ada.do("PUT", base+"/"+id, map[string]any{"kind": "work_item", "name": "Bug report v2", "data": map[string]any{"title": "Bug: "}}, nil); c != 200 || got["name"] != "Bug report v2" {
		t.Errorf("update = %d %v", c, got)
	}
	if c, _ := ada.do("PUT", base+"/"+id, map[string]any{"kind": "page", "name": "Bug report v2"}, nil); c != 404 {
		t.Errorf("changing the kind = %d, want 404", c)
	}
	if c, _ := bob.do("DELETE", base+"/"+id, nil, nil); c != 403 {
		t.Errorf("a member removing = %d, want 403", c)
	}
	if c, _ := ada.do("DELETE", base+"/"+id, nil, nil); c != 204 {
		t.Errorf("remove = %d", c)
	}
	if c, _ := ada.do("DELETE", base+"/"+id, nil, nil); c != 404 {
		t.Errorf("removing twice = %d, want 404", c)
	}
}

func TestAProjectHasATimeZoneADateAndCanBeLeft(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme/projects"
	_, p := ada.do("POST", base, map[string]any{"identifier": "APP", "name": "App"}, nil)
	if p["timezone"] != "UTC" || p["created_at"] == nil || p["created_at"] == "" {
		t.Errorf("defaults: %v", p)
	}
	if c, got := ada.do("PATCH", base+"/APP", map[string]any{"timezone": "Asia/Jakarta"}, nil); c != 200 || got["timezone"] != "Asia/Jakarta" {
		t.Errorf("time zone = %d %v", c, got)
	}
	if c, _ := ada.do("PATCH", base+"/APP", map[string]any{"timezone": "Mars/Base"}, nil); c != 422 {
		t.Errorf("a bad time zone = %d, want 422", c)
	}
	// Leaving: the only admin cannot; a member who joined can; someone who is not in it has nothing to leave.
	if c, _ := ada.do("POST", base+"/APP/leave", nil, nil); c != 409 {
		t.Errorf("the only admin leaving = %d, want 409", c)
	}
	if c, _ := bob.do("POST", base+"/APP/leave", nil, nil); c != 404 {
		t.Errorf("leaving a project one is not in = %d, want 404", c)
	}
	bob.do("POST", base+"/APP/join", nil, nil)
	if c, _ := bob.do("POST", base+"/APP/leave", nil, nil); c != 204 {
		t.Fatalf("a member leaving = %d", c)
	}
	_, l := bob.do("GET", base, nil, nil)
	if r := l["items"].([]any)[0].(map[string]any)["role"]; r != nil && r != "" {
		t.Errorf("after leaving bob still has a place: %v", r)
	}
}

func TestAPlanIsKeptWithItsConversationAndWhatWasMadeFromIt(t *testing.T) {
	testAI = &fakeModel{reply: `{"summary":"Two things.","actions":[{"type":"create_sticky","body":"One"},{"type":"create_page","title":"Two","content":"x"}]}`}
	t.Cleanup(func() { testAI = nil })
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	_, plan := ada.do("POST", base+"/ai/build", map[string]any{"question": "plan two things"}, nil)
	tid, mid := plan["thread_id"].(string), plan["message_id"].(string)
	if tid == "" || mid == "" {
		t.Fatalf("plan: %v", plan)
	}
	read := func() map[string]any {
		_, got := ada.do("GET", base+"/ai/threads/"+tid, nil, nil)
		msgs := got["messages"].([]any)
		return msgs[len(msgs)-1].(map[string]any)["plan"].(map[string]any)
	}
	if p := read(); len(p["actions"].([]any)) != 2 || len(p["applied"].(map[string]any)) != 0 {
		t.Fatalf("the plan comes back with its conversation: %v", p)
	}
	put := func(who *person, body map[string]any) int {
		c, _ := who.do("PUT", base+"/ai/threads/"+tid+"/messages/"+mid+"/applied", body, nil)
		return c
	}
	if c := put(ada, map[string]any{"index": 1, "label": "Two", "href": "/app/acme/wiki?page=x"}); c != 204 {
		t.Fatalf("mark = %d", c)
	}
	if got := read()["applied"].(map[string]any)["1"].(map[string]any); got["label"] != "Two" || got["href"] != "/app/acme/wiki?page=x" {
		t.Errorf("what was made: %v", got)
	}
	// taking it back makes the plan offer it again; only its owner may
	del := func(who *person, i string) int {
		c, _ := who.do("DELETE", base+"/ai/threads/"+tid+"/messages/"+mid+"/applied/"+i, nil, nil)
		return c
	}
	if c := del(bob, "1"); c != 404 {
		t.Errorf("someone else taking it back = %d, want 404", c)
	}
	if got := read()["applied"].(map[string]any); got["1"] == nil {
		t.Errorf("someone else took it back: %v", got)
	}
	if c := del(ada, "1"); c != 204 {
		t.Errorf("taking it back = %d, want 204", c)
	}
	if got := read()["applied"].(map[string]any); len(got) != 0 {
		t.Errorf("it is still marked: %v", got)
	}
	if c := del(ada, "9"); c != 404 {
		t.Errorf("an action the plan cannot have = %d, want 404", c)
	}
	if c := put(ada, map[string]any{"index": 1, "label": "Two", "href": "/app/acme/wiki?page=x"}); c != 204 {
		t.Fatalf("mark again = %d", c)
	}
	if c := put(ada, map[string]any{"index": 2, "label": "x", "href": "/app/acme"}); c != 404 {
		t.Errorf("an action the plan does not have = %d, want 404", c)
	}
	if c := put(ada, map[string]any{"index": 0, "label": "x", "href": "https://evil.example"}); c != 422 {
		t.Errorf("a place outside the app = %d, want 422", c)
	}
	if c := put(bob, map[string]any{"index": 0, "label": "x", "href": "/app/acme"}); c != 404 {
		t.Errorf("someone else marking it = %d, want 404", c)
	}
}

func TestAPageCanBeLockedAndSharedWithChosenPeople(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob, cat, gus := login("ada@example.com"), login("bob@example.com"), login("cat@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for _, u := range []struct {
		c    *person
		role string
	}{{bob, "member"}, {cat, "member"}, {gus, "guest"}} {
		sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, $2 FROM workspaces WHERE slug='acme'`, u.c.id(), u.role)
	}
	base := "/api/v2/workspaces/acme"
	// bob writes a page; ada is an admin and so manages it as well; cat is only a member
	_, pg := bob.do("POST", base+"/wiki/pages", map[string]any{"title": "Salaries", "content": "secret banding"}, nil)
	id := pg["id"].(string)
	share := base + "/pages/" + id + "/sharing"
	listed := func(c *person) bool {
		_, l := c.do("GET", base+"/wiki/pages", nil, nil)
		for _, it := range l["items"].([]any) {
			if it.(map[string]any)["id"] == id {
				return true
			}
		}
		return false
	}
	if !listed(cat) {
		t.Fatalf("an open page is listed for a member")
	}
	// only managers change the sharing
	if c, _ := cat.do("PUT", share, map[string]any{"locked": true, "restricted": false, "members": []any{}}, nil); c != 403 {
		t.Errorf("a member changing the sharing = %d, want 403", c)
	}
	// locked: cat reads, cannot change; bob (author) still can
	if c, got := bob.do("PUT", share, map[string]any{"locked": true, "restricted": false, "members": []any{}}, nil); c != 200 || got["locked"] != true {
		t.Fatalf("lock = %d %v", c, got)
	}
	if c, _ := cat.do("GET", base+"/pages/"+id, nil, nil); c != 200 {
		t.Errorf("a locked page is still read = %d", c)
	}
	if c, _ := cat.do("PATCH", base+"/pages/"+id, map[string]any{"content": "edited", "base_version": 1}, nil); c != 403 {
		t.Errorf("editing a locked page as a member = %d, want 403", c)
	}
	if _, s := cat.do("GET", share, nil, nil); s["can_edit"] != false || s["can_manage"] != false || len(s["members"].([]any)) != 0 {
		t.Errorf("a member sees the lock but not the people: %v", s)
	}
	if c, _ := ada.do("PATCH", base+"/pages/"+id, map[string]any{"content": "by admin", "base_version": 1}, nil); c != 200 {
		t.Errorf("an admin edits a locked page = %d, want 200", c)
	}
	// restricted to bob (author) and cat as a viewer: gus and others do not see it anywhere
	body := map[string]any{"locked": false, "restricted": true, "members": []map[string]any{{"user_id": cat.id(), "role": "view"}}}
	if c, _ := bob.do("PUT", share, body, nil); c != 200 {
		t.Fatalf("restrict = %d", c)
	}
	if c, _ := gus.do("PUT", share, map[string]any{"locked": false, "restricted": false, "members": []any{}}, nil); c != 404 {
		t.Errorf("a guest reaching the sharing of a page = %d, want 404", c)
	}
	if !listed(cat) || !listed(bob) || !listed(ada) {
		t.Errorf("the viewer, the author and the admin still see it")
	}
	if c, _ := cat.do("PATCH", base+"/pages/"+id, map[string]any{"content": "x", "base_version": 99}, nil); c != 403 {
		t.Errorf("a viewer editing = %d, want 403", c)
	}
	// someone it is not shared with: nowhere to be found
	dan := login("dan@example.com")
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, dan.id())
	if listed(dan) {
		t.Errorf("a restricted page is listed for someone it is not shared with")
	}
	if c, _ := dan.do("GET", base+"/pages/"+id, nil, nil); c != 404 {
		t.Errorf("reading it = %d, want 404", c)
	}
	if c, _ := dan.do("GET", share, nil, nil); c != 404 {
		t.Errorf("its sharing = %d, want 404", c)
	}
	if c, r := dan.do("GET", base+"/search?q=Salaries", nil, nil); c != 200 || strings.Contains(fmt.Sprint(r), "Salaries") {
		t.Errorf("search shows a page it should not: %d %v", c, r)
	}
	if c, r := cat.do("GET", base+"/search?q=Salaries", nil, nil); c != 200 || !strings.Contains(fmt.Sprint(r), "Salaries") {
		t.Errorf("search hides the page from a person it is shared with: %d %v", c, r)
	}
	if c, _ := dan.do("POST", base+"/ai/ask", map[string]any{"question": "what is the secret banding?", "page": id}, nil); c == 200 {
		// the answer may succeed but must not have used the page: it is not among the sources
		_, r := dan.do("POST", base+"/ai/ask", map[string]any{"question": "what is the secret banding?", "page": id}, nil)
		if strings.Contains(fmt.Sprint(r), id) {
			t.Errorf("the assistant used a page the person cannot see: %v", r)
		}
	}
	// an editor may change it
	body["members"] = []map[string]any{{"user_id": cat.id(), "role": "edit"}}
	bob.do("PUT", share, body, nil)
	_, cur := bob.do("GET", base+"/pages/"+id, nil, nil)
	if c, _ := cat.do("PATCH", base+"/pages/"+id, map[string]any{"content": "edited by cat", "base_version": cur["version"]}, nil); c != 200 {
		t.Errorf("an editor editing = %d, want 200", c)
	}
	// bad sharing
	for _, bad := range []map[string]any{
		{"locked": false, "restricted": true, "members": []map[string]any{{"user_id": gus.id(), "role": "view"}}},
		{"locked": false, "restricted": true, "members": []map[string]any{{"user_id": cat.id(), "role": "owner"}}},
		{"locked": false, "restricted": true, "members": []map[string]any{{"user_id": cat.id(), "role": "view"}, {"user_id": cat.id(), "role": "edit"}}},
		{"locked": false, "restricted": true, "members": []map[string]any{{"user_id": "00000000-0000-0000-0000-000000000001", "role": "view"}}},
	} {
		if c, _ := bob.do("PUT", share, bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
}

func TestAQuestionCanCarryAnImageAndNothingElseLeaks(t *testing.T) {
	fake := withStorage(t, 1024)
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	compat := &fakeCompat{reply: "I see a tiny picture."}
	srv := httptest.NewServer(compat.handler())
	defer srv.Close()
	ada.do("POST", base+"/ai/providers", map[string]any{"kind": "openai_compatible", "name": "Gateway", "base_url": srv.URL + "/v1", "model": "vision", "api_key": "sk-test-1234567890"}, nil)
	_ = fake
	// a 1x1 PNG
	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 0x49, 0x48, 0x44, 0x52, 0, 0, 0, 1, 0, 0, 0, 1, 8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89, 0, 0, 0, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0xf8, 0xff, 0xff, 0x3f, 0, 5, 0xfe, 2, 0xfe, 0xa7, 0x35, 0x81, 0x84, 0, 0, 0, 0, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}
	upload := func(p *person, name, ct string, data []byte) string {
		t.Helper()
		c, g := p.do("POST", base+"/ai/attachments", map[string]any{"filename": name, "content_type": ct, "size": len(data)}, nil)
		if c != 201 {
			t.Fatalf("request = %d %v", c, g)
		}
		id := g["attachment"].(map[string]any)["id"].(string)
		if put(t, g, data) != 200 {
			t.Fatal("the upload was refused")
		}
		if c, r := p.do("POST", base+"/ai/attachments/"+id+"/complete", nil, nil); c != 200 {
			t.Fatalf("complete = %d %v", c, r)
		}
		return id
	}
	for _, bad := range []map[string]any{
		{"filename": "a.exe", "content_type": "application/x-msdownload", "size": 5},
		{"filename": "a.png", "content_type": "image/png", "size": 0},
		{"filename": "a.png", "content_type": "image/png", "size": 11 << 20},
		{"filename": "", "content_type": "image/png", "size": 5},
	} {
		if c, _ := ada.do("POST", base+"/ai/attachments", bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	id := upload(ada, "pixel.png", "image/png", png)
	// only its owner opens or uses it
	if c, _ := bob.do("GET", base+"/ai/attachments/"+id+"/content", nil, nil); c != 404 {
		t.Errorf("someone else opening it = %d, want 404", c)
	}
	if c, _ := bob.do("POST", base+"/ai/ask", map[string]any{"question": "what is in this picture?", "attachment_ids": []string{id}}, nil); c != 422 {
		t.Errorf("someone else using it = %d, want 422", c)
	}
	code, ans := ada.do("POST", base+"/ai/ask", map[string]any{"question": "what is in this picture?", "attachment_ids": []string{id}}, nil)
	if code != 200 || ans["text"] != "I see a tiny picture." {
		t.Fatalf("ask with a file = %d %v", code, ans)
	}
	compat.mu.Lock()
	sent := string(compat.body)
	compat.mu.Unlock()
	if !strings.Contains(sent, "data:image/png;base64,iVBORw0KGgo") {
		t.Errorf("the model was not sent the image: %.300s", sent)
	}
	// the conversation shows the file with the question, and the file is used once
	thread := ans["thread_id"]
	_, th := ada.do("GET", base+"/ai/threads/"+fmt.Sprint(thread), nil, nil)
	first := th["messages"].([]any)[0].(map[string]any)
	if at, _ := first["attachments"].([]any); len(at) != 1 || at[0].(map[string]any)["filename"] != "pixel.png" {
		t.Errorf("the question does not show its file: %v", first)
	}
	if c, _ := ada.do("POST", base+"/ai/ask", map[string]any{"question": "and again?", "thread_id": thread, "attachment_ids": []string{id}}, nil); c != 422 {
		t.Errorf("using a file twice = %d, want 422", c)
	}
	if c, _ := ada.do("GET", base+"/ai/attachments/"+id+"/content", nil, nil); c != 200 && c != 302 {
		t.Errorf("the owner opening it = %d", c)
	}
	// what the bytes are is checked, not what the browser said
	fake1 := upload(ada, "notes.png", "image/png", []byte("this is not a picture at all"))
	if c, _ := ada.do("POST", base+"/ai/ask", map[string]any{"question": "what is in this picture?", "attachment_ids": []string{fake1}}, nil); c != 422 {
		t.Errorf("a file that is not an image = %d, want 422", c)
	}
	// a model of this kind takes no PDF
	pdf := upload(ada, "doc.pdf", "application/pdf", []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n"))
	if c, r := ada.do("POST", base+"/ai/ask", map[string]any{"question": "summarize this document", "attachment_ids": []string{pdf}}, nil); c != 422 {
		t.Errorf("a PDF for a model that cannot read it = %d %v, want 422", c, r)
	}
	// at most four with a question
	var many []string
	for i := 0; i < 5; i++ {
		many = append(many, upload(ada, fmt.Sprintf("p%d.png", i), "image/png", png))
	}
	if c, _ := ada.do("POST", base+"/ai/ask", map[string]any{"question": "what is in these?", "attachment_ids": many}, nil); c != 422 {
		t.Errorf("five files = %d, want 422", c)
	}
}

func TestAFileGoesWithAConversationDeletedAsSoonAsItExists(t *testing.T) {
	withStorage(t, 1024)
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme"
	compat := &fakeCompat{reply: "I see a tiny picture."}
	srv := httptest.NewServer(compat.handler())
	defer srv.Close()
	ada.do("POST", base+"/ai/providers", map[string]any{"kind": "openai_compatible", "name": "Gateway", "base_url": srv.URL + "/v1", "model": "vision", "api_key": "sk-test-1234567890"}, nil)
	png := []byte("\x89PNG\r\n\x1a\n")
	_, g := ada.do("POST", base+"/ai/attachments", map[string]any{"filename": "pixel.png", "content_type": "image/png", "size": len(png)}, nil)
	id := g["attachment"].(map[string]any)["id"].(string)
	put(t, g, png)
	if c, r := ada.do("POST", base+"/ai/attachments/"+id+"/complete", nil, nil); c != 200 {
		t.Fatalf("complete = %d %v", c, r)
	}

	deleteAll := func() (n int) {
		_, l := ada.do("GET", base+"/ai/threads", nil, nil)
		for _, th := range l["items"].([]any) {
			if c, _ := ada.do("DELETE", base+"/ai/threads/"+th.(map[string]any)["id"].(string), nil, nil); c != 204 {
				t.Fatalf("delete the conversation = %d", c)
			}
			n++
		}
		return n
	}
	// Holding the file stops the question right where its files are bound to it.
	ctx := context.Background()
	hold, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM ai_attachments WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	asked := make(chan int, 1)
	go func() {
		c, _ := ada.do("POST", base+"/ai/ask", map[string]any{"question": "what is in this picture?", "attachment_ids": []string{id}}, nil)
		asked <- c
	}()
	waitForLock(t, e, "UPDATE ai_attachments")
	n := deleteAll()
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	code := <-asked
	n += deleteAll()
	var left int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM ai_attachments`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if code != 200 || n != 1 || left != 0 {
		t.Fatalf("ask = %d, conversations deleted = %d, files left = %d, want 200, 1 and 0", code, n, left)
	}
}

func TestAProjectCanBePublishedAsAReadOnlyPage(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "ALUR", "name": "Alur", "description": "The app"}, nil)
	_, it := ada.do("POST", base+"/projects/ALUR/work-items", map[string]any{"title": "Passkeys login", "description": "private text of the item"}, nil)
	ada.do("POST", base+"/projects/ALUR/work-items/1/comments", map[string]any{"body": "a private comment"}, nil)
	_ = it
	pub := base + "/projects/ALUR/publication"

	// off until the workspace allows it
	if _, s := ada.do("GET", pub, nil, nil); s["allowed"] != false || s["published"] != false {
		t.Fatalf("status: %v", s)
	}
	if c, _ := ada.do("PUT", pub, map[string]any{"rotate": false}, nil); c != 403 {
		t.Errorf("publishing where it is not allowed = %d, want 403", c)
	}
	if c, _ := bob.do("PUT", base+"/policies", map[string]any{"project_creation": "members", "member_invites": "admins", "public_intake": true, "public_projects": true}, nil); c != 403 {
		t.Errorf("a member changing the rules = %d, want 403", c)
	}
	if c, _ := ada.do("PUT", base+"/policies", map[string]any{"project_creation": "members", "member_invites": "admins", "public_intake": true, "public_projects": true}, nil); c != 200 {
		t.Fatalf("allow = %d", c)
	}
	// only a project admin publishes
	if c, _ := bob.do("PUT", pub, map[string]any{"rotate": false}, nil); c != 403 && c != 404 {
		t.Errorf("a member publishing = %d, want 403 or 404", c)
	}
	c, st := ada.do("PUT", pub, map[string]any{"rotate": false}, nil)
	tok, _ := st["token"].(string)
	if c != 200 || st["published"] != true || len(tok) != 48 {
		t.Fatalf("publish = %d %v", c, st)
	}
	// anyone reads it with no sign-in, and sees only the small shape
	anon := func(token string) (int, map[string]any) {
		res, err := http.Get(ada.e.srv.URL + "/api/v2/public/projects/" + token)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	code, page := anon(tok)
	if code != 200 || page["name"] != "Alur" || page["workspace"] != "Acme" {
		t.Fatalf("public read = %d %v", code, page)
	}
	raw := toJSON(page)
	for _, leak := range []string{"private text of the item", "a private comment", "ada@example.com", "assignee", "created_by"} {
		if strings.Contains(raw, leak) {
			t.Errorf("the public page leaks %q: %s", leak, raw)
		}
	}
	items := page["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["identifier"] != "ALUR-1" || items[0].(map[string]any)["title"] != "Passkeys login" {
		t.Errorf("items: %v", items)
	}
	// a wrong token, a replaced token, a taken-down page and a workspace that stops allowing it all look absent
	if c, _ := anon(strings.Repeat("a", 48)); c != 404 {
		t.Errorf("a wrong token = %d, want 404", c)
	}
	_, st2 := ada.do("PUT", pub, map[string]any{"rotate": true}, nil)
	if st2["token"] == tok {
		t.Fatalf("rotate kept the token")
	}
	if c, _ := anon(tok); c != 404 {
		t.Errorf("the old address = %d, want 404", c)
	}
	tok2 := st2["token"].(string)
	if c, _ := anon(tok2); c != 200 {
		t.Errorf("the new address = %d, want 200", c)
	}
	ada.do("PUT", base+"/policies", map[string]any{"project_creation": "members", "member_invites": "admins", "public_intake": true, "public_projects": false}, nil)
	if c, _ := anon(tok2); c != 404 {
		t.Errorf("after the workspace turned publishing off = %d, want 404", c)
	}
	ada.do("PUT", base+"/policies", map[string]any{"project_creation": "members", "member_invites": "admins", "public_intake": true, "public_projects": true}, nil)
	if c, _ := anon(tok2); c != 200 {
		t.Errorf("turned back on = %d, want 200", c)
	}
	if c, s := ada.do("DELETE", pub, nil, nil); c != 200 || s["published"] != false {
		t.Errorf("unpublish = %d %v", c, s)
	}
	if c, _ := anon(tok2); c != 404 {
		t.Errorf("after unpublishing = %d, want 404", c)
	}
	// archiving the project takes the page down as well
	ada.do("PUT", pub, map[string]any{"rotate": false}, nil)
	_, st3 := ada.do("GET", pub, nil, nil)
	sql(`UPDATE projects SET archived_at = now() WHERE identifier = 'ALUR'`)
	if c, _ := anon(st3["token"].(string)); c != 404 {
		t.Errorf("an archived project = %d, want 404", c)
	}
}
