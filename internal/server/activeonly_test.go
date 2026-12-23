package server_test

import "testing"

// TestActiveOnlyRead pins the opt-in active_only read on GET one work item: without it the
// answer is exactly what it has always been (an archived item still reads 200, and the list
// metadata stays empty); with it an archived item reads as not found like a trashed one, and
// the item carries its label_ids and page_count as a list answer does.
func TestActiveOnlyRead(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "A", "name": "A"}, nil)
	p := "/api/v2/workspaces/acme/projects/A"

	if code, r := ada.do("POST", p+"/work-items", map[string]any{"title": "Ship it"}, nil); code != 201 {
		t.Fatalf("create item 1: %d %v", code, r)
	}
	_, bug := ada.do("POST", p+"/labels", map[string]string{"name": "bug", "color": "#ef4444"}, nil)
	labelID := bug["id"].(string)
	if code, _ := ada.do("PUT", p+"/work-items/1/labels", map[string]any{"label_ids": []string{labelID}}, nil); code != 200 {
		t.Fatalf("set labels: %d", code)
	}
	_, note := ada.do("POST", p+"/pages", map[string]any{"title": "Notes"}, nil)
	if code, r := ada.do("POST", p+"/work-items/1/pages", map[string]any{"page_id": note["id"]}, nil); code != 200 {
		t.Fatalf("keep a page on the item: %d %v", code, r)
	}
	ada.do("POST", p+"/work-items", map[string]any{"title": "Trash me"}, nil) // 2
	ada.do("POST", p+"/work-items", map[string]any{"title": "Stay"}, nil)     // 3

	labelsOf := func(body map[string]any) []any {
		v, _ := body["label_ids"].([]any)
		return v
	}
	// Without active_only the answer is unchanged: the labels and page count stay empty,
	// even though the item carries a label and a kept page.
	if code, def := ada.do("GET", p+"/work-items/1", nil, nil); code != 200 || len(labelsOf(def)) != 0 || def["page_count"] != float64(0) {
		t.Fatalf("default read changed: %d %v", code, def)
	}
	if code, no := ada.do("GET", p+"/work-items/1?active_only=false", nil, nil); code != 200 || len(labelsOf(no)) != 0 || no["page_count"] != float64(0) {
		t.Fatalf("active_only=false must be the default read: %d %v", code, no)
	}
	// With active_only an active item reads 200 with accurate list metadata.
	if code, act := ada.do("GET", p+"/work-items/1?active_only=true", nil, nil); code != 200 || len(labelsOf(act)) != 1 || labelsOf(act)[0] != labelID || act["page_count"] != float64(1) || act["identifier"] != "A-1" {
		t.Fatalf("active_only read: %d %v", code, act)
	}

	// Archive item 1: the default read still returns it (unchanged), the opt-in read 404s.
	if code, _ := ada.do("POST", p+"/work-items/1/archive", nil, nil); code != 204 {
		t.Fatalf("archive: %d", code)
	}
	if code, def := ada.do("GET", p+"/work-items/1", nil, nil); code != 200 || def["identifier"] != "A-1" {
		t.Fatalf("default read of an archived item changed: %d %v", code, def)
	}
	if code, _ := ada.do("GET", p+"/work-items/1?active_only=true", nil, nil); code != 404 {
		t.Fatalf("archived item with active_only = %d, want 404", code)
	}

	// A trashed item 404s either way; an unknown sequence 404s with active_only too.
	if code, _ := ada.do("DELETE", p+"/work-items/2", nil, nil); code != 204 {
		t.Fatalf("trash: %d", code)
	}
	if code, _ := ada.do("GET", p+"/work-items/2", nil, nil); code != 404 {
		t.Fatalf("trashed item, default read = %d, want 404", code)
	}
	if code, _ := ada.do("GET", p+"/work-items/2?active_only=true", nil, nil); code != 404 {
		t.Fatalf("trashed item with active_only = %d, want 404", code)
	}
	if code, _ := ada.do("GET", p+"/work-items/999999?active_only=true", nil, nil); code != 404 {
		t.Fatalf("unknown sequence with active_only = %d, want 404", code)
	}

	// Authorization runs before the archived check: someone who may not see the project gets
	// the same answer for an active item, an archived one and the default read, so the opt-in
	// leaks nothing about whether the item is archived.
	mallory := login("mallory@example.com")
	activeStatus, _ := mallory.do("GET", p+"/work-items/3?active_only=true", nil, nil)
	archivedStatus, _ := mallory.do("GET", p+"/work-items/1?active_only=true", nil, nil)
	defaultStatus, _ := mallory.do("GET", p+"/work-items/3", nil, nil)
	if activeStatus == 200 || archivedStatus != activeStatus || defaultStatus != activeStatus {
		t.Fatalf("outsider answers differ: active_only active=%d archived=%d default=%d", activeStatus, archivedStatus, defaultStatus)
	}
}
