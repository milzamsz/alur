package server_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport struct{ token string }

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// A client built from the official SDK, which is what a real agent runs, must be able to talk to the
// endpoint: initialize, list the tools, call one, and receive a tool failure as a failure.
func TestTheOfficialClientCanUseTheEndpoint(t *testing.T) {
	_, write, _, e := mcpSetup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	client := sdk.NewClient(&sdk.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint:   e.srv.URL + "/mcp",
		HTTPClient: &http.Client{Transport: bearerTransport{token: write.token}},
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer session.Close()
	if info := session.InitializeResult(); info == nil || info.ServerInfo.Name != "alur" || info.Capabilities.Tools == nil {
		t.Fatalf("initialize result: %+v", info)
	}

	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) < 30 {
		t.Fatalf("list tools: %d tools, %v", len(list.Tools), err)
	}
	var whoami *sdk.Tool
	for _, tl := range list.Tools {
		if tl.Name == "whoami" {
			whoami = tl
		}
		// Every hint is stated, never left to the spec's defaults (destructive is true by default), and true
		// only for the tools that delete, hide or change who can see, or that write to people outside.
		a := tl.Annotations
		if a == nil || a.OpenWorldHint == nil || a.DestructiveHint == nil {
			t.Errorf("%s: the openWorld and destructive hints must be stated: %+v", tl.Name, a)
			continue
		}
		wantDestructive := map[string]bool{"archive_project": true, "update_project": true, "delete_label": true, "delete_module": true, "delete_state": true, "remove_relation": true, "remove_criterion": true, "unlink_page": true}
		if *a.DestructiveHint != wantDestructive[tl.Name] || *a.OpenWorldHint != (tl.Name == "invite_member") {
			t.Errorf("%s: destructive %v, openWorld %v", tl.Name, *a.DestructiveHint, *a.OpenWorldHint)
		}
	}
	if whoami == nil || !whoami.Annotations.ReadOnlyHint {
		t.Fatalf("whoami must be listed as read-only: %+v", whoami)
	}

	res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "whoami"})
	if err != nil || res.IsError {
		t.Fatalf("whoami: %v %+v", err, res)
	}
	sc, _ := res.StructuredContent.(map[string]any)
	if sc["workspace"] != "acme" || sc["access"] != "write" {
		t.Fatalf("whoami says %v", sc)
	}

	// a failure is a result the model can read, not a transport error
	bad, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "create_work_item", Arguments: map[string]any{"project": "NOPE", "title": "x"}})
	if err != nil || !bad.IsError {
		t.Fatalf("a missing project must come back as a tool error: %v %+v", err, bad)
	}
	body, _ := bad.StructuredContent.(map[string]any)
	if errCode(body) != "not_found" {
		t.Fatalf("error body: %v", body)
	}
	// an argument the schema does not know is refused, not ignored
	odd, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "whoami", Arguments: map[string]any{"surprise": 1}})
	if err != nil || !odd.IsError {
		t.Fatalf("unknown argument: %v %+v", err, odd)
	}
	// and a tool that does not exist is a protocol error
	if _, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "no_such_tool"}); err == nil {
		t.Fatal("an unknown tool must be refused")
	}
}

// The wire details that hand-written clients and the existing connectors rely on.
func TestMCPWireBehaviour(t *testing.T) {
	read, _, _, e := mcpSetup(t)
	post := func(token, accept, body string) (int, string, http.Header) {
		req, _ := http.NewRequest("POST", e.srv.URL+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	list := `{"jsonrpc":"2.0","id":7,"method":"tools/list"}`

	// a client that sends no Accept header is still answered, in JSON
	code, body, hdr := post(read.token, "", list)
	if code != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "application/json") || !strings.Contains(body, `"id":7`) {
		t.Fatalf("no Accept: %d %s %s", code, hdr.Get("Content-Type"), body)
	}
	// stateless: no session id is handed out
	if hdr.Get("Mcp-Session-Id") != "" {
		t.Errorf("the endpoint must be stateless, got session %q", hdr.Get("Mcp-Session-Id"))
	}
	// a notification gets no answer body
	if code, body, _ := post(read.token, "", `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != 202 || strings.TrimSpace(body) != "" {
		t.Errorf("notification: %d %q", code, body)
	}
	// ping and an unknown method
	if code, body, _ := post(read.token, "", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); code != 200 || !strings.Contains(body, `"result"`) {
		t.Errorf("ping: %d %s", code, body)
	}
	// Two answers changed with the move to the official SDK: a method the server does not offer, and a body
	// that is not JSON-RPC, now get HTTP 400 with a short text instead of a JSON-RPC error with status 200.
	// No client calls a method the server did not advertise, so this is a deliberate difference.
	if code, _, _ := post(read.token, "", `{"jsonrpc":"2.0","id":1,"method":"nope/nope"}`); code != 400 {
		t.Errorf("an unknown method: want 400, got %d", code)
	}
	// authentication keeps the API's own answers and the discovery hint
	code, body, hdr = post("", "", list)
	if code != 401 || !strings.Contains(hdr.Get("WWW-Authenticate"), "resource_metadata") || !strings.Contains(body, "unauthorized") {
		t.Errorf("no token: %d %q %s", code, hdr.Get("WWW-Authenticate"), body)
	}
	code, _, hdr = post("alur_made_up", "", list)
	if code != 401 || !strings.Contains(hdr.Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Errorf("bad token: %d %q", code, hdr.Get("WWW-Authenticate"))
	}
	// only POST
	req, _ := http.NewRequest("GET", e.srv.URL+"/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+read.token)
	res, _ := http.DefaultClient.Do(req)
	res.Body.Close()
	if res.StatusCode != 405 || res.Header.Get("Allow") != "POST" {
		t.Errorf("GET: %d allow=%q", res.StatusCode, res.Header.Get("Allow"))
	}
	if code, body, _ := post(read.token, "", `not json`); code != 400 || strings.TrimSpace(body) == "" {
		t.Errorf("a body that is not JSON-RPC: want 400 with a reason, got %d %q", code, body)
	}
	// the body size is bounded
	big := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"whoami","arguments":{"x":"` + strings.Repeat("a", 2<<20) + `"}}}`
	if code, _, _ := post(read.token, "", big); code == 200 {
		t.Error("a body over 1 MiB must not be accepted")
	}
}
