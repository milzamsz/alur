package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"alur.work/v2/internal/platform/config"
)

// The secrets of a test server are made fresh each run, so that no secret-looking constant is kept in the repository.
var collabTokenSecret, collabInternalSecret = randomSecret(), randomSecret()

func randomSecret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func withCollab(t *testing.T) {
	configure = func(c *config.Config) {
		c.CollabTokenSecret, c.CollabInternalSecret = collabTokenSecret, collabInternalSecret
	}
	t.Cleanup(func() { configure = nil })
}

// internal calls the collaboration server's API the way the server would.
func internal(e *env, method, path, secret string, body any) (int, map[string]any) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+"/internal/collab"+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

// flipLast changes the last character of a token to a different one, so the result is never the token itself.
func flipLast(tok string) string {
	repl := "A"
	if strings.HasSuffix(tok, "A") {
		repl = "B"
	}
	return tok[:len(tok)-1] + repl
}

func b64s(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestCollabTokensAreForOnePageAndTellWhoMayEdit(t *testing.T) {
	withCollab(t)
	e, login, _ := setup(t)
	ada, gus, eve := login("ada@example.com"), login("gus@example.com"), login("eve@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/projects", map[string]any{"identifier": "APP", "name": "App", "visibility": "private"}, nil)
	ada.do("POST", ws+"/invitations", map[string]any{"email": "gus@example.com", "role": "guest", "projects": []map[string]string{{"project": "APP", "role": "viewer"}}}, nil)
	gus.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "gus@example.com")}, nil)
	_, p1 := ada.do("POST", ws+"/projects/APP/pages", map[string]any{"title": "Spec", "content": "Seed text"}, nil)
	_, p2 := ada.do("POST", ws+"/projects/APP/pages", map[string]any{"title": "Other"}, nil)
	id1, id2 := p1["id"].(string), p2["id"].(string)

	// the owner may edit; a viewer guest may watch; a stranger does not learn the page exists
	code, tk := ada.do("POST", ws+"/pages/"+id1+"/collab-token", nil, nil)
	if code != 200 || tk["can_edit"] != true || !strings.HasPrefix(tk["token"].(string), "c1.") || tk["expires_at"] == nil {
		t.Fatalf("owner: %d %v", code, tk)
	}
	if code, g := gus.do("POST", ws+"/pages/"+id1+"/collab-token", nil, nil); code != 200 || g["can_edit"] != false {
		t.Fatalf("a viewer may watch only: %d %v", code, g)
	}
	if code, _ := eve.do("POST", ws+"/pages/"+id1+"/collab-token", nil, nil); code != 404 {
		t.Fatalf("a stranger: %d", code)
	}
	if code, _ := ada.do("POST", ws+"/pages/00000000-0000-0000-0000-000000000000/collab-token", nil, nil); code != 404 {
		t.Fatalf("no such page: %d", code)
	}

	// the collaboration server shows its secret; nobody else gets an answer
	auth := map[string]any{"token": tk["token"], "document": "page:" + id1}
	for name, secret := range map[string]string{"none": "", "wrong": "x" + collabInternalSecret, "the token secret": collabTokenSecret} {
		if code, _ := internal(e, "POST", "/authenticate", secret, auth); code != 404 {
			t.Errorf("%s secret: %d, want 404", name, code)
		}
	}
	code, who := internal(e, "POST", "/authenticate", collabInternalSecret, auth)
	if code != 200 || who["can_edit"] != true || who["page_id"] != id1 || who["name"] == "" && who["user_id"] == nil {
		t.Fatalf("authenticate: %d %v", code, who)
	}
	_, gt := gus.do("POST", ws+"/pages/"+id1+"/collab-token", nil, nil)
	if _, gw := internal(e, "POST", "/authenticate", collabInternalSecret, map[string]any{"token": gt["token"], "document": "page:" + id1}); gw["can_edit"] != false {
		t.Fatalf("the guest's connection must be read-only: %v", gw)
	}

	// a token is for the page it names, and cannot be altered
	for name, body := range map[string]map[string]any{
		"another page":     {"token": tk["token"], "document": "page:" + id2},
		"not a page":       {"token": tk["token"], "document": "something:" + id1},
		"a changed token":  {"token": strings.Replace(tk["token"].(string), "c1.", "c1.x", 1), "document": "page:" + id1},
		"a changed ending": {"token": flipLast(tk["token"].(string)), "document": "page:" + id1},
		"nothing":          {"token": "", "document": "page:" + id1},
		"another scheme":   {"token": strings.Replace(tk["token"].(string), "c1.", "c2.", 1), "document": "page:" + id1},
	} {
		if code, _ := internal(e, "POST", "/authenticate", collabInternalSecret, body); code != 403 {
			t.Errorf("%s: %d, want 403", name, code)
		}
	}
}

func TestACollabTokenDoesNotOutliveAccess(t *testing.T) {
	withCollab(t)
	e, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	ada.do("POST", ws+"/invitations", map[string]any{"email": "bob@example.com", "role": "member"}, nil)
	bob.do("POST", "/api/v2/invitations/accept", map[string]any{"token": inviteToken(e, "bob@example.com")}, nil)
	_, pg := ada.do("POST", ws+"/wiki/pages", map[string]any{"title": "Handbook"}, nil)
	id := pg["id"].(string)
	_, tk := bob.do("POST", ws+"/pages/"+id+"/collab-token", nil, nil)
	auth := map[string]any{"token": tk["token"], "document": "page:" + id}
	if code, _ := internal(e, "POST", "/authenticate", collabInternalSecret, auth); code != 200 {
		t.Fatalf("before: %d", code)
	}
	var wsID string
	if err := e.pool.QueryRow(t.Context(), `SELECT id FROM workspaces WHERE slug = 'acme'`).Scan(&wsID); err != nil {
		t.Fatal(err)
	}
	re := map[string]any{"user_id": bob.id(), "workspace_id": wsID, "page_id": id}
	if _, r := internal(e, "POST", "/recheck", collabInternalSecret, re); r["can_view"] != true || r["can_edit"] != true {
		t.Fatalf("recheck while a member: %v", r)
	}

	// removed a moment after the token was issued: the token still verifies, and still opens nothing
	sql(`DELETE FROM workspace_members WHERE user_id = $1`, bob.id())
	if code, _ := internal(e, "POST", "/authenticate", collabInternalSecret, auth); code != 403 {
		t.Fatalf("a removed member connecting with a fresh token: %d", code)
	}
	if _, r := internal(e, "POST", "/recheck", collabInternalSecret, re); r["can_view"] != false || r["can_edit"] != false {
		t.Fatalf("recheck after removal: %v", r)
	}
	// an archived page opens for no one
	ada.do("DELETE", ws+"/pages/"+id, nil, nil)
	_, at := ada.do("POST", ws+"/pages/"+id+"/collab-token", nil, nil)
	if at != nil && at["token"] != nil {
		t.Fatalf("a token for an archived page: %v", at)
	}
}

func TestTheDocumentIsStoredAsUpdatesAndFoldedIntoASnapshot(t *testing.T) {
	withCollab(t)
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "other", "name": "Other"}, nil)
	ws := "/api/v2/workspaces/acme"
	_, pg := ada.do("POST", ws+"/wiki/pages", map[string]any{"title": "Handbook", "content": "Seed text"}, nil)
	id := pg["id"].(string)
	var wsID, otherID string
	_ = e.pool.QueryRow(t.Context(), `SELECT id FROM workspaces WHERE slug = 'acme'`).Scan(&wsID)
	_ = e.pool.QueryRow(t.Context(), `SELECT id FROM workspaces WHERE slug = 'other'`).Scan(&otherID)
	base := "/workspaces/" + wsID + "/pages/" + id

	// never edited live: the editor starts from the page's text
	code, st := internal(e, "GET", base+"/state", collabInternalSecret, nil)
	if code != 200 || st["seed"] != "Seed text" || st["snapshot"] != nil || len(st["updates"].([]any)) != 0 {
		t.Fatalf("empty state: %d %v", code, st)
	}
	seqs := []float64{}
	for i, u := range []string{"one", "two", "three"} {
		code, r := internal(e, "POST", base+"/updates", collabInternalSecret, map[string]any{"update": b64s(u)})
		if code != 200 || r["waiting"] != float64(i+1) {
			t.Fatalf("append %s: %d %v", u, code, r)
		}
		seqs = append(seqs, r["seq"].(float64))
	}
	if !(seqs[0] < seqs[1] && seqs[1] < seqs[2]) {
		t.Fatalf("updates are numbered in order: %v", seqs)
	}
	_, st = internal(e, "GET", base+"/state", collabInternalSecret, nil)
	ups := st["updates"].([]any)
	if len(ups) != 3 || st["seed"] != "" || ups[0].(map[string]any)["update"] != b64s("one") || ups[2].(map[string]any)["update"] != b64s("three") {
		t.Fatalf("three updates in order, no seed once edited: %v", st)
	}

	// fold the first two into a snapshot: they are gone, the third stays
	if code, _ := internal(e, "POST", base+"/snapshot", collabInternalSecret, map[string]any{"state": b64s("one+two"), "upto_seq": seqs[1]}); code != 204 {
		t.Fatalf("snapshot: %d", code)
	}
	_, st = internal(e, "GET", base+"/state", collabInternalSecret, nil)
	if st["snapshot"] != b64s("one+two") || len(st["updates"].([]any)) != 1 || st["updates"].([]any)[0].(map[string]any)["seq"] != seqs[2] || st["upto_seq"] != seqs[1] {
		t.Fatalf("after compaction: %v", st)
	}
	// a snapshot that is older than the stored one changes nothing, however late it arrives
	internal(e, "POST", base+"/snapshot", collabInternalSecret, map[string]any{"state": b64s("stale"), "upto_seq": seqs[0]})
	if _, st = internal(e, "GET", base+"/state", collabInternalSecret, nil); st["snapshot"] != b64s("one+two") {
		t.Fatalf("an older snapshot replaced a newer one: %v", st)
	}
	if n := rows(t, e, `SELECT count(*) FROM page_collab_updates WHERE page_id = $1`, id); n != 1 {
		t.Fatalf("%d updates left", n)
	}

	// limits and the wrong place
	big := strings.Repeat("x", 1<<20+1)
	if code, _ := internal(e, "POST", base+"/updates", collabInternalSecret, map[string]any{"update": base64.StdEncoding.EncodeToString([]byte(big))}); code != 422 {
		t.Errorf("an update over 1 MiB: %d", code)
	}
	if code, _ := internal(e, "POST", base+"/updates", collabInternalSecret, map[string]any{"update": ""}); code != 422 {
		t.Errorf("an empty update: %d", code)
	}
	if code, _ := internal(e, "POST", base+"/updates", collabInternalSecret, map[string]any{"update": "not base64!"}); code != 422 {
		t.Errorf("not base64: %d", code)
	}
	bigSnap := strings.Repeat("y", 3<<20) // far over the 1 MiB of ordinary requests, within what a long page needs
	if code, _ := internal(e, "POST", base+"/snapshot", collabInternalSecret, map[string]any{"state": base64.StdEncoding.EncodeToString([]byte(bigSnap)), "upto_seq": seqs[2]}); code != 204 {
		t.Errorf("a 3 MiB snapshot: %d", code)
	}
	if code, _ := internal(e, "GET", "/workspaces/"+otherID+"/pages/"+id+"/state", collabInternalSecret, nil); code != 404 {
		t.Errorf("a page of another workspace: %d", code)
	}
	if code, _ := internal(e, "POST", "/workspaces/"+otherID+"/pages/"+id+"/updates", collabInternalSecret, map[string]any{"update": b64s("x")}); code != 404 {
		t.Errorf("appending to another workspace's page: %d", code)
	}
	if code, _ := internal(e, "GET", "/workspaces/"+wsID+"/pages/00000000-0000-0000-0000-000000000000/state", collabInternalSecret, nil); code != 404 {
		t.Errorf("no such page: %d", code)
	}
	if code, _ := internal(e, "GET", base+"/state", "", nil); code != 404 {
		t.Errorf("no secret: %d", code)
	}
	// an archived page has no document to load
	ada.do("DELETE", ws+"/pages/"+id, nil, nil)
	if code, _ := internal(e, "GET", base+"/state", collabInternalSecret, nil); code != 404 {
		t.Errorf("an archived page: %d", code)
	}
}

func TestWithoutSecretsCollaborationDoesNotExist(t *testing.T) {
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	_, pg := ada.do("POST", "/api/v2/workspaces/acme/wiki/pages", map[string]any{"title": "Handbook"}, nil)
	if code, _ := ada.do("POST", "/api/v2/workspaces/acme/pages/"+pg["id"].(string)+"/collab-token", nil, nil); code != 404 {
		t.Fatalf("token with collaboration off: %d", code)
	}
	if code, _ := internal(e, "POST", "/authenticate", collabInternalSecret, map[string]any{"token": "c1.x.y", "document": "page:" + pg["id"].(string)}); code != 404 {
		t.Fatalf("internal API with collaboration off: %d", code)
	}
}

func TestTheLiveTextBecomesThePageTextAndMovesItsVersionOn(t *testing.T) {
	withCollab(t)
	e, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "other", "name": "Other"}, nil)
	ws := "/api/v2/workspaces/acme"
	_, pg := ada.do("POST", ws+"/wiki/pages", map[string]any{"title": "Handbook", "content": "old text"}, nil)
	id := pg["id"].(string)
	var wsID, otherID string
	_ = e.pool.QueryRow(t.Context(), `SELECT id FROM workspaces WHERE slug = 'acme'`).Scan(&wsID)
	_ = e.pool.QueryRow(t.Context(), `SELECT id FROM workspaces WHERE slug = 'other'`).Scan(&otherID)
	text := "/workspaces/" + wsID + "/pages/" + id + "/text"
	put := func(txt string) int {
		code, _ := internal(e, "POST", text, collabInternalSecret, map[string]any{"text": txt, "user_id": ada.id()})
		return code
	}

	if code := put("new text\nsecond line"); code != 204 {
		t.Fatalf("apply: %d", code)
	}
	_, got := ada.do("GET", ws+"/pages/"+id, nil, nil)
	if got["content"] != "new text\nsecond line" || got["version"] != float64(2) {
		t.Fatalf("the page after the live text: %v", got)
	}
	// someone who saves from the version they opened is told: the page moved on
	if code, _ := ada.do("PATCH", ws+"/pages/"+id, map[string]any{"base_version": 1, "content": "stale save"}, nil); code != 409 {
		t.Fatalf("a save from before the live edit: %d", code)
	}
	// history keeps one entry per few minutes of live typing, not one per change
	put("third")
	put("fourth")
	if n := rows(t, e, `SELECT count(*) FROM page_versions WHERE page_id = $1`, id); n != 1 {
		t.Fatalf("%d history entries after live typing right after the page was created", n)
	}
	if _, got = ada.do("GET", ws+"/pages/"+id, nil, nil); got["version"] != float64(4) {
		t.Fatalf("every change moves the version on: %v", got["version"])
	}
	sql(`UPDATE page_versions SET created_at = now() - interval '10 minutes' WHERE page_id = $1`, id)
	put("fifth")
	if n := rows(t, e, `SELECT count(*) FROM page_versions WHERE page_id = $1`, id); n != 2 {
		t.Fatalf("%d history entries after ten quiet minutes", n)
	}
	// the first text after a conversion to nodes keeps the old text in the history, and gets an entry of its own, at once
	put("sixth")
	before := rows(t, e, `SELECT count(*) FROM page_versions WHERE page_id = $1`, id)
	if code, _ := internal(e, "POST", text, collabInternalSecret, map[string]any{"text": "seventh", "user_id": ada.id(), "converted": true}); code != 204 {
		t.Fatalf("converted text: %d", code)
	}
	if n := rows(t, e, `SELECT count(*) FROM page_versions WHERE page_id = $1`, id); n != before+2 {
		t.Fatalf("%d history entries after a conversion, want %d", n, before+2)
	}
	if n := rows(t, e, `SELECT count(*) FROM page_versions WHERE page_id = $1 AND content = 'sixth'`, id); n != 1 {
		t.Fatal("the text from before the conversion is not in the history")
	}
	// the same text again changes nothing
	if put("seventh"); func() float64 { _, g := ada.do("GET", ws+"/pages/"+id, nil, nil); return g["version"].(float64) }() != 7 {
		t.Fatal("the same text moved the version on")
	}

	// where it may not go
	if code, _ := internal(e, "POST", text, collabInternalSecret, map[string]any{"text": strings.Repeat("x", 1<<20+1), "user_id": ada.id()}); code != 422 {
		t.Errorf("text over 1 MiB: %d", code)
	}
	if code, _ := internal(e, "POST", text, collabInternalSecret, map[string]any{"text": "x", "user_id": "00000000-0000-0000-0000-000000000000"}); code != 422 {
		t.Errorf("a person who does not exist: %d", code)
	}
	if code, _ := internal(e, "POST", text, "", map[string]any{"text": "x", "user_id": ada.id()}); code != 404 {
		t.Errorf("no secret: %d", code)
	}
	if code, _ := internal(e, "POST", "/workspaces/"+otherID+"/pages/"+id+"/text", collabInternalSecret, map[string]any{"text": "x", "user_id": ada.id()}); code != 404 {
		t.Errorf("a page of another workspace: %d", code)
	}
	ada.do("DELETE", ws+"/pages/"+id, nil, nil)
	if put("after archive") != 404 {
		t.Error("text for an archived page was accepted")
	}
}

func TestChangingTheTextAnotherWayThrowsTheLiveDocumentAway(t *testing.T) {
	// a stand-in for the collaboration server, to see what Go tells it
	var told []string
	var toldAuth []string
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		told = append(told, r.URL.Path+" "+string(b))
		toldAuth = append(toldAuth, r.Header.Get("Authorization"))
	}))
	defer sidecar.Close()
	configure = func(c *config.Config) {
		c.CollabTokenSecret, c.CollabInternalSecret, c.CollabURL = collabTokenSecret, collabInternalSecret, sidecar.URL
	}
	t.Cleanup(func() { configure = nil })
	e, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ws := "/api/v2/workspaces/acme"
	_, pg := ada.do("POST", ws+"/wiki/pages", map[string]any{"title": "Handbook", "content": "first"}, nil)
	id := pg["id"].(string)
	var wsID string
	_ = e.pool.QueryRow(t.Context(), `SELECT id FROM workspaces WHERE slug = 'acme'`).Scan(&wsID)
	base := "/workspaces/" + wsID + "/pages/" + id
	live := func() int {
		_, st := internal(e, "GET", base+"/state", collabInternalSecret, nil)
		n := len(st["updates"].([]any))
		if st["snapshot"] != nil {
			n++
		}
		return n
	}
	storeLive := func() {
		internal(e, "POST", base+"/updates", collabInternalSecret, map[string]any{"update": b64s("live")})
		internal(e, "POST", base+"/snapshot", collabInternalSecret, map[string]any{"state": b64s("live state"), "upto_seq": 0})
		internal(e, "POST", base+"/updates", collabInternalSecret, map[string]any{"update": b64s("more")})
	}

	// the title alone, or the same text again, leaves the live document alone
	storeLive()
	ada.do("PATCH", ws+"/pages/"+id, map[string]any{"base_version": 1, "title": "Renamed"}, nil)
	ada.do("PATCH", ws+"/pages/"+id, map[string]any{"base_version": 2, "content": "first"}, nil)
	if live() == 0 || len(told) != 0 {
		t.Fatalf("a rename or an identical text threw the live document away: live=%d told=%v", live(), told)
	}
	// a different text through the API does, and the collaboration server is told to drop it
	if code, _ := ada.do("PATCH", ws+"/pages/"+id, map[string]any{"base_version": 3, "content": "from the API"}, nil); code != 200 {
		t.Fatalf("patch: %d", code)
	}
	if live() != 0 {
		t.Fatal("the stored live document survived an API edit of the text")
	}
	if len(told) != 1 || told[0] != `/internal/reset {"document":"page:`+id+`"}` || toldAuth[0] != "Bearer "+collabInternalSecret {
		t.Fatalf("the collaboration server was told %v with %v", told, toldAuth)
	}
	_, st := internal(e, "GET", base+"/state", collabInternalSecret, nil)
	if st["seed"] != "from the API" {
		t.Fatalf("the editor starts again from the new text: %v", st["seed"])
	}
	// a restore that changes the text does too
	storeLive()
	_, vs := ada.do("GET", ws+"/pages/"+id+"/versions", nil, nil)
	oldest := vs["items"].([]any)[len(vs["items"].([]any))-1].(map[string]any)["version"]
	if code, _ := ada.do("POST", ws+"/pages/"+id+"/versions/"+fmt.Sprint(int(oldest.(float64)))+"/restore", nil, nil); code != 200 {
		t.Fatalf("restore: %d", code)
	}
	if live() != 0 || len(told) != 2 {
		t.Fatalf("a restore: live=%d told=%d", live(), len(told))
	}

	// a collaboration server that cannot be reached does not stop the edit
	sidecar.Close()
	storeLive()
	_, cur := ada.do("GET", ws+"/pages/"+id, nil, nil)
	if code, _ := ada.do("PATCH", ws+"/pages/"+id, map[string]any{"base_version": cur["version"], "content": "while the server is down"}, nil); code != 200 {
		t.Fatalf("an edit while the collaboration server is down: %d", code)
	}
	if live() != 0 {
		t.Fatal("the stored document survived although the server was down")
	}
}
