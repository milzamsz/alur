package server_test

import (
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
)

// workspaceCalls lists every documented operation inside a workspace, with its path filled in for the workspace acme.
func workspaceCalls(t *testing.T) []struct {
	method, path, label string
	hasBody             bool
} {
	doc, _, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	var out []struct {
		method, path, label string
		hasBody             bool
	}
	paths := make([]string, 0, len(doc.Paths.Map()))
	for p := range doc.Paths.Map() {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if !strings.HasPrefix(p, "/api/v2/workspaces/{ws}/") {
			continue
		}
		item := doc.Paths.Map()[p]
		for method, op := range item.Operations() {
			path := p
			params := append(openapi3.Parameters{}, item.Parameters...)
			params = append(params, op.Parameters...)
			for _, pr := range params {
				v := pr.Value
				if v == nil || v.In != "path" {
					continue
				}
				val := "x"
				switch {
				case v.Name == "ws":
					val = "acme"
				case v.Schema != nil && v.Schema.Value != nil && v.Schema.Value.Format == "uuid":
					val = uuid.NewString()
				case v.Schema != nil && v.Schema.Value != nil && v.Schema.Value.Type.Is("integer"):
					val = "1"
				}
				path = strings.ReplaceAll(path, "{"+v.Name+"}", val)
			}
			out = append(out, struct {
				method, path, label string
				hasBody             bool
			}{method, path, method + " " + p, op.RequestBody != nil})
		}
	}
	return out
}

// Someone from another workspace, by session or by a token of their own workspace, and someone not signed in at all, get
// nothing from any workspace endpoint of the contract: not even a hint that the workspace exists.
func TestNoWorkspaceEndpointAnswersSomeoneFromAnotherWorkspace(t *testing.T) {
	e, login, _ := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	bob.do("POST", "/api/v2/workspaces", map[string]string{"slug": "bobs", "name": "Bobs"}, nil)
	_, tk := bob.do("POST", "/api/v2/tokens", map[string]any{"name": "t", "workspace": "bobs", "scope": "write"}, nil)
	bobToken := bearer(e, tk["token"].(string))

	calls := workspaceCalls(t)
	if len(calls) < 60 {
		t.Fatalf("only %d workspace operations found in the contract: the walk is broken", len(calls))
	}
	// the walk must be able to tell a workspace's own member from a stranger
	if code, _ := ada.do("GET", "/api/v2/workspaces/acme/projects", nil, nil); code != 200 {
		t.Fatalf("a member's own list = %d", code)
	}
	for _, c := range calls {
		var body any
		if c.hasBody {
			body = map[string]any{}
		}
		for who, p := range map[string]*person{"another workspace's member": bob, "a token of another workspace": bobToken} {
			if code, _ := p.do(c.method, c.path, body, nil); code != 404 {
				t.Errorf("%s: %s answered %d, want 404", c.label, who, code)
			}
		}
		req, _ := http.NewRequest(c.method, e.srv.URL+c.path, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 && res.StatusCode != 403 {
			t.Errorf("%s: someone not signed in got %d, want 401 or 403", c.label, res.StatusCode)
		}
	}
	t.Logf("%d workspace operations walked", len(calls))
}
