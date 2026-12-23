package server_test

import (
	"net/url"
	"strings"
	"testing"
)

func order(h []map[string]any) []string {
	var out []string
	for _, x := range h {
		out = append(out, x["title"].(string))
	}
	return out
}

func TestSearchMatchesWordPrefixesAndPartsOfTitles(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "PUB", "name": "Launch"}, nil)
	ada.do("POST", base+"/projects/PUB/work-items", map[string]any{"title": "Refactoring the importer", "description": "Moves the deployment pipeline to the new runner"}, nil)
	ada.do("POST", base+"/projects/PUB/work-items", map[string]any{"title": "Deploy checklist", "description": "short"}, nil)
	ada.do("POST", base+"/projects/PUB/work-items", map[string]any{"title": "Release notes", "description": "deploy deploy deploy"}, nil)

	for q, want := range map[string]string{
		"depl":                "Refactoring the importer", // an unfinished word, found in the description
		"deployment pipeline": "Refactoring the importer", // every word must be there, in any order
		"pipeline deployment": "Refactoring the importer",
		"factor":              "Refactoring the importer", // the middle of a title word
		"IMPORT":              "Refactoring the importer", // case does not matter
		"runner":              "Refactoring the importer", // a word only the description has
	} {
		if got := titles(hits(t, ada, q)); !got[want] {
			t.Errorf("%q should find %q, got %v", q, want, got)
		}
	}
	for _, q := range []string{"deployment banana", "zzzz", "pipelinex"} {
		if got := hits(t, ada, q); len(got) != 0 {
			t.Errorf("%q must find nothing, got %v", q, order(got))
		}
	}

	// A title hit comes before a hit that only has the word in the body, however often.
	got := order(hits(t, ada, "deploy"))
	if len(got) < 3 || got[0] != "Deploy checklist" {
		t.Errorf("the title hit must come first: %v", got)
	}

	// A key finds its item exactly, in any case, and ranks first.
	if h := hits(t, ada, "pub-2"); len(h) == 0 || h[0]["identifier"] != "PUB-2" || h[0]["score"].(float64) != 1 {
		t.Errorf("key search: %v", h)
	}
	if h := hits(t, ada, "PUB-99"); len(h) != 0 {
		t.Errorf("a key that does not exist found %v", h)
	}
	// Characters that mean something to a query are only text.
	for _, q := range []string{"a & b | !c", "deploy:*", "'; DROP TABLE work_items; --", "(((", "ab\\"} {
		if code, body := ada.do("GET", base+"/search?q="+url.QueryEscape(q), nil, nil); code != 200 {
			t.Errorf("%q = %d %v", q, code, body)
		}
	}
}

func TestSearchFollowsEditsToTheText(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	base := "/api/v2/workspaces/acme"
	ada.do("POST", base+"/projects", map[string]any{"identifier": "PUB", "name": "Launch"}, nil)

	ada.do("POST", base+"/projects/PUB/work-items", map[string]any{"title": "Alpha", "description": "walrus"}, nil)
	if len(hits(t, ada, "walrus")) != 1 {
		t.Fatal("a new item must be searchable")
	}
	ada.do("PATCH", base+"/projects/PUB/work-items/1", map[string]any{"description": "narwhal"}, nil)
	if len(hits(t, ada, "walrus")) != 0 || len(hits(t, ada, "narwhal")) != 1 {
		t.Fatal("an edit must replace what the item is found by")
	}
	// a change to something that is not text leaves it findable
	ada.do("PATCH", base+"/projects/PUB/work-items/1", map[string]any{"priority": "high"}, nil)
	if len(hits(t, ada, "narwhal")) != 1 {
		t.Fatal("a priority change must not lose the item")
	}

	_, pg := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Handbook", "content": "pelican"}, nil)
	id := pg["id"].(string)
	if len(hits(t, ada, "pelican")) != 1 {
		t.Fatal("a new page must be searchable")
	}
	ada.do("PATCH", base+"/pages/"+id, map[string]any{"base_version": 1, "content": "heron"}, nil)
	if len(hits(t, ada, "pelican")) != 0 || len(hits(t, ada, "heron")) != 1 {
		t.Fatal("a page edit must replace what it is found by")
	}
	ada.do("DELETE", base+"/pages/"+id, nil, nil)
	if len(hits(t, ada, "heron")) != 0 {
		t.Fatal("an archived page must not be found")
	}

	// A page can hold a megabyte of text: indexing must not stop it from being saved.
	var b strings.Builder
	for i := 0; b.Len() < 900_000; i++ {
		b.WriteString("w")
		b.WriteString(strings.Repeat("x", i%7))
		b.WriteString(strings.TrimSpace(strings.Repeat("q", i%5)))
		b.WriteString(itoa(i))
		b.WriteString(" ")
	}
	b.WriteString("platypus")
	code, body := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Huge", "content": b.String()}, nil)
	if code != 201 {
		t.Fatalf("a page of %d bytes must be saved: %d %v", b.Len(), code, body)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var d []byte
	for ; i > 0; i /= 10 {
		d = append([]byte{byte('0' + i%10)}, d...)
	}
	return string(d)
}
