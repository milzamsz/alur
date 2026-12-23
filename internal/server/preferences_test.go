package server_test

import (
	"reflect"
	"strings"
	"testing"
)

func TestPreferencesAreEachPersonsOwnPerWorkspace(t *testing.T) {
	_, login, sql := setup(t)
	ada, bob := login("ada@example.com"), login("bob@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "beta", "name": "Beta"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	base := "/api/v2/workspaces/acme/preferences"

	// nothing chosen yet: empty lists, not null
	code, p := ada.do("GET", base, nil, nil)
	if code != 200 || len(p["nav"].(map[string]any)["order"].([]any)) != 0 || p["home"] == nil {
		t.Fatalf("fresh preferences = %d %v", code, p)
	}
	want := map[string]any{"nav": map[string]any{"order": []any{"my-work", "home", "inbox"}, "hidden": []any{"updates"}}, "home": map[string]any{"order": []any{"recents"}, "hidden": []any{}}}
	if code, r := ada.do("PUT", base, want, nil); code != 200 {
		t.Fatalf("put = %d %v", code, r)
	}
	if _, got := ada.do("GET", base, nil, nil); !reflect.DeepEqual(got, want) {
		t.Fatalf("read back %v, want %v", got, want)
	}
	// Bob has his own, untouched by Ada's
	if _, b := bob.do("GET", base, nil, nil); len(b["nav"].(map[string]any)["order"].([]any)) != 0 {
		t.Fatalf("Bob sees Ada's arrangement: %v", b)
	}
	// and Ada's other workspace is separate
	if _, o := ada.do("GET", "/api/v2/workspaces/beta/preferences", nil, nil); len(o["nav"].(map[string]any)["hidden"].([]any)) != 0 {
		t.Fatalf("another workspace shares the arrangement: %v", o)
	}
	// keys are checked
	for name, bad := range map[string]any{
		"a made-up shape": map[string]any{"nav": map[string]any{"order": []any{"Home!"}, "hidden": []any{}}, "home": map[string]any{"order": []any{}, "hidden": []any{}}},
		"a repeat":        map[string]any{"nav": map[string]any{"order": []any{"home", "home"}, "hidden": []any{}}, "home": map[string]any{"order": []any{}, "hidden": []any{}}},
		"too many": map[string]any{"nav": map[string]any{"order": func() []any {
			out := []any{}
			for i := 0; i < 51; i++ {
				out = append(out, "k"+strings.Repeat("a", i%30)+string(rune('a'+i%26)))
			}
			return out
		}(), "hidden": []any{}}, "home": map[string]any{"order": []any{}, "hidden": []any{}}},
	} {
		if code, _ := ada.do("PUT", base, bad, nil); code != 422 {
			t.Errorf("%s = %d, want 422", name, code)
		}
	}
	// a stranger to the workspace learns nothing
	eve := login("eve@example.com")
	if code, _ := eve.do("GET", base, nil, nil); code != 404 {
		t.Fatalf("a stranger = %d, want 404", code)
	}
	// a read-only workspace still lets a person arrange their own sidebar
	sql(`UPDATE workspaces SET created_at = now() - interval '400 days' WHERE slug='acme'`)
	if code, _ := ada.do("PUT", base, want, nil); code != 200 {
		t.Fatalf("put in an old workspace = %d", code)
	}
}
