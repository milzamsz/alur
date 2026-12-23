package server_test

import "testing"

// Starter templates: added by name, never over an existing one.

func TestStarterTemplatesAreIdempotentAndKeepExistingOnes(t *testing.T) {
	x := pageLinkSetup(t)
	url := x.base + "/projects/ALUR/templates"

	// A template people already made, with a starter's name in another case, stays as it is.
	if code, r := x.ada.do("POST", url, map[string]any{"name": "bug", "description": "our own bug text", "priority": "urgent"}, nil); code != 201 {
		t.Fatalf("own template = %d %v", code, r)
	}
	// Not for a member who is no project admin; nothing is created.
	if code, _ := x.bob.do("POST", url+"/starter", nil, nil); code != 403 {
		t.Fatalf("member = %d, want 403", code)
	}
	if code, _ := x.gus.do("POST", url+"/starter", nil, nil); code != 404 && code != 403 {
		t.Fatalf("guest = %d, want 403 or 404", code)
	}
	if _, l := x.ada.do("GET", url, nil, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("refused calls created templates: %v", l)
	}

	code, r := x.ada.do("POST", url+"/starter", nil, nil)
	if code != 200 || len(r["created"].([]any)) != 7 || len(r["skipped"].([]any)) != 1 || r["skipped"].([]any)[0] != "Bug" {
		t.Fatalf("first call = %d %v", code, r)
	}
	code, r = x.ada.do("POST", url+"/starter", nil, nil)
	if code != 200 || len(r["created"].([]any)) != 0 || len(r["skipped"].([]any)) != 8 {
		t.Fatalf("second call = %d %v", code, r)
	}
	_, l := x.ada.do("GET", url, nil, nil)
	byName := map[string]map[string]any{}
	for _, it := range l["items"].([]any) {
		m := it.(map[string]any)
		byName[m["name"].(string)] = m
	}
	if len(byName) != 8 {
		t.Fatalf("%d templates, want 8", len(byName))
	}
	if b := byName["bug"]; b == nil || b["description"] != "our own bug text" || b["priority"] != "urgent" {
		t.Fatalf("existing template changed: %v", byName["bug"])
	}
	for _, n := range []string{"Task", "Feature", "Idea", "Content", "Campaign", "Research", "Decision"} {
		if byName[n] == nil || byName[n]["description"] == "" {
			t.Fatalf("template %s missing or empty: %v", n, byName[n])
		}
	}

	// Other project: independent.
	if code, r := x.ada.do("POST", x.base+"/projects/WEB/templates/starter", nil, nil); code != 200 || len(r["created"].([]any)) != 8 {
		t.Fatalf("other project = %d %v", code, r)
	}
}

func TestStarterTemplatesRespectTheTemplateLimit(t *testing.T) {
	x := pageLinkSetup(t)
	x.sql(`INSERT INTO work_item_templates (id, workspace_id, project_id, name, created_by)
	       SELECT gen_random_uuid(), p.workspace_id, p.id, 'T' || n, $1 FROM projects p, generate_series(1, 45) n WHERE p.identifier = 'ALUR'`, x.ada.id())
	// 45 + 8 missing > 50: refused whole, nothing added.
	if code, r := x.ada.do("POST", x.base+"/projects/ALUR/templates/starter", nil, nil); code != 422 {
		t.Fatalf("over the limit = %d %v", code, r)
	}
	_, l := x.ada.do("GET", x.base+"/projects/ALUR/templates", nil, nil)
	if len(l["items"].([]any)) != 45 {
		t.Fatalf("%d templates, want 45", len(l["items"].([]any)))
	}
}
