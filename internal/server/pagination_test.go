package server_test

import (
	"fmt"
	"net/url"
	"testing"
)

type pageResult struct {
	seqs []int
	next string
}

// workItemPage fetches one page of a project's work items and returns their sequence numbers.
func workItemPage(t *testing.T, p *person, query string) pageResult {
	t.Helper()
	code, body := p.do("GET", "/api/v2/workspaces/acme/projects/ALUR/work-items?"+query, nil, nil)
	if code != 200 {
		t.Fatalf("list %q: %d %v", query, code, body)
	}
	var out pageResult
	for _, it := range body["items"].([]any) {
		out.seqs = append(out.seqs, int(it.(map[string]any)["sequence"].(float64)))
	}
	out.next, _ = body["next_cursor"].(string)
	return out
}

func pagingSetup(t *testing.T, items int) *person {
	t.Helper()
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	for i := 1; i <= items; i++ {
		ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": fmt.Sprintf("Item %d", i)}, nil)
	}
	return ada
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestWorkItemsPageByCursorNewestFirst(t *testing.T) {
	ada := pagingSetup(t, 7)
	p1 := workItemPage(t, ada, "limit=3")
	if !equalInts(p1.seqs, []int{7, 6, 5}) || p1.next == "" {
		t.Fatalf("first page: %+v", p1)
	}
	p2 := workItemPage(t, ada, "limit=3&cursor="+url.QueryEscape(p1.next))
	if !equalInts(p2.seqs, []int{4, 3, 2}) || p2.next == "" {
		t.Fatalf("second page: %+v", p2)
	}
	p3 := workItemPage(t, ada, "limit=3&cursor="+url.QueryEscape(p2.next))
	if !equalInts(p3.seqs, []int{1}) || p3.next != "" {
		t.Fatalf("the last page is short and has no cursor: %+v", p3)
	}
	// exactly one full page is not "more"
	if all := workItemPage(t, ada, "limit=7"); len(all.seqs) != 7 || all.next != "" {
		t.Errorf("seven items in a page of seven: %+v", all)
	}
	// the default and the ceiling hold
	if all := workItemPage(t, ada, "limit=0"); len(all.seqs) != 7 {
		t.Errorf("limit=0 means the default: %+v", all)
	}
	if all := workItemPage(t, ada, "limit=100000"); len(all.seqs) != 7 {
		t.Errorf("an enormous limit is capped, not an error: %+v", all)
	}
}

func TestACursorWalkIsNotDisturbedByNewItems(t *testing.T) {
	ada := pagingSetup(t, 7)
	p1 := workItemPage(t, ada, "limit=3")
	// while someone is paging through, two more items arrive
	for i := 8; i <= 9; i++ {
		ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": fmt.Sprintf("Late %d", i)}, nil)
	}
	var walked []int
	walked = append(walked, p1.seqs...)
	next := p1.next
	for next != "" {
		p := workItemPage(t, ada, "limit=3&cursor="+url.QueryEscape(next))
		walked = append(walked, p.seqs...)
		next = p.next
	}
	if !equalInts(walked, []int{7, 6, 5, 4, 3, 2, 1}) {
		t.Fatalf("every item exactly once, none repeated or skipped, however many arrived meanwhile: %v", walked)
	}
	// an offset would have shown 6, 5 and 4 again on the second page
}

func TestCursorsKeepTheFilter(t *testing.T) {
	ada := pagingSetup(t, 9)
	for _, n := range []int{2, 3, 5, 6, 8} {
		ada.do("PATCH", fmt.Sprintf("/api/v2/workspaces/acme/projects/ALUR/work-items/%d", n), map[string]any{"priority": "high"}, nil)
	}
	var walked []int
	next := ""
	for i := 0; i < 10; i++ {
		q := "priority=high&limit=2"
		if next != "" {
			q += "&cursor=" + url.QueryEscape(next)
		}
		p := workItemPage(t, ada, q)
		walked = append(walked, p.seqs...)
		if next = p.next; next == "" {
			break
		}
	}
	if !equalInts(walked, []int{8, 6, 5, 3, 2}) {
		t.Fatalf("the filter must apply on every page: %v", walked)
	}
}

func TestACursorThatIsNotOursIsRefused(t *testing.T) {
	ada := pagingSetup(t, 5)
	p1 := workItemPage(t, ada, "limit=2")
	// a cursor from the audit log is not valid for work items, and the reverse
	_, audit := ada.do("GET", "/api/v2/workspaces/acme/audit-log?limit=1", nil, nil)
	_ = audit
	for name, bad := range map[string]string{
		"garbage":       "x",
		"not base64":    "%25%25",
		"tampered":      p1.next[:len(p1.next)-3] + "AAA",
		"another list":  "",
		"a number":      "3",
		"empty-looking": "%20",
	} {
		if name == "another list" {
			// make a real audit cursor: it needs more than one entry
			for i := 0; i < 3; i++ {
				ada.do("POST", "/api/v2/tokens", map[string]any{"name": "t", "workspace": "acme", "scope": "read"}, nil)
			}
			_, al := ada.do("GET", "/api/v2/workspaces/acme/audit-log?limit=1", nil, nil)
			bad, _ = al["next_cursor"].(string)
			if bad == "" {
				t.Fatal("expected an audit cursor")
			}
			bad = url.QueryEscape(bad)
		}
		code, body := ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/work-items?cursor="+bad, nil, nil)
		if code != 422 {
			t.Errorf("%s: want 422, got %d %v", name, code, body)
			continue
		}
		if f, _ := body["error"].(map[string]any)["fields"].(map[string]any); f["cursor"] == nil {
			t.Errorf("%s: the error must name the cursor field: %v", name, body)
		}
	}
	// and the other way round
	code, _ := ada.do("GET", "/api/v2/workspaces/acme/audit-log?cursor="+url.QueryEscape(p1.next), nil, nil)
	if code != 422 {
		t.Errorf("a work item cursor on the audit log: %d, want 422", code)
	}
}

func TestOffsetIsGoneFromTheRESTAPI(t *testing.T) {
	ada := pagingSetup(t, 6)
	// offset is no longer read: it neither shifts the page nor is an error
	p := workItemPage(t, ada, "limit=3&offset=3")
	if !equalInts(p.seqs, []int{6, 5, 4}) {
		t.Fatalf("offset must be ignored, got %v", p.seqs)
	}
}

func TestMCPKeepsItsOffsetBecauseTheV1ContractHasIt(t *testing.T) {
	_, write, _, _ := mcpSetup(t)
	for i := 1; i <= 5; i++ {
		tool(t, write, "create_work_item", map[string]any{"project": "ALUR", "title": fmt.Sprintf("Item %d", i)})
	}
	r := tool(t, write, "list_work_items", map[string]any{"project": "ALUR", "limit": 2, "offset": 2})
	items, _ := structured(r)["items"].([]any)
	if r["isError"] == true || len(items) != 2 {
		t.Fatalf("list_work_items with offset: %v", r)
	}
	first := items[0].(map[string]any)["identifier"]
	if first != "ALUR-3" {
		t.Errorf("offset 2 of a newest-first list starts at ALUR-3, got %v", first)
	}
}

func TestAuditLogPagesByCursorAndKeepsTheFilter(t *testing.T) {
	_, login, _ := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	for i := 0; i < 7; i++ {
		ada.do("POST", "/api/v2/tokens", map[string]any{"name": fmt.Sprintf("t%d", i), "workspace": "acme", "scope": "read"}, nil)
	}
	ids := func(q string) ([]string, string) {
		code, body := ada.do("GET", "/api/v2/workspaces/acme/audit-log?"+q, nil, nil)
		if code != 200 {
			t.Fatalf("%s: %d %v", q, code, body)
		}
		var out []string
		for _, it := range body["items"].([]any) {
			out = append(out, it.(map[string]any)["id"].(string))
		}
		next, _ := body["next_cursor"].(string)
		return out, next
	}
	all, _ := ids("action=token.created&limit=200")
	if len(all) != 7 {
		t.Fatalf("seven token entries expected, got %d", len(all))
	}
	var walked []string
	next := ""
	for i := 0; i < 10; i++ {
		q := "action=token.created&limit=3"
		if next != "" {
			q += "&cursor=" + url.QueryEscape(next)
		}
		page, n := ids(q)
		walked = append(walked, page...)
		if next = n; next == "" {
			break
		}
		// a new entry arrives while the walk is going on
		ada.do("POST", "/api/v2/tokens", map[string]any{"name": "late", "workspace": "acme", "scope": "read"}, nil)
	}
	if len(walked) != 7 {
		t.Fatalf("the walk must see the seven that existed when it began, once each: %d", len(walked))
	}
	for i := range walked {
		if walked[i] != all[i] {
			t.Fatalf("the walk is in the same order as the full list: position %d", i)
		}
	}
}

func TestNotificationsWithTheSameTimeDoNotRepeatOrGoMissing(t *testing.T) {
	_, login, sql := setup(t)
	ada := login("ada@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects", map[string]any{"identifier": "ALUR", "name": "Alur"}, nil)
	ada.do("POST", "/api/v2/workspaces/acme/projects/ALUR/work-items", map[string]any{"title": "Thing"}, nil)
	// seven notifications that all happened in the same instant: only the id can tell them apart
	for i := 0; i < 7; i++ {
		sql(`INSERT INTO notifications (id, workspace_id, user_id, event_id, kind, project_id, work_item_id, identifier, title, created_at)
		     SELECT gen_random_uuid(), w.id, $1, gen_random_uuid(), 'comment', i.project_id, i.id, 'ALUR-1', 'Thing', '2026-11-28 10:00:00.123456+00'
		     FROM workspaces w JOIN work_items i ON i.workspace_id = w.id WHERE w.slug = 'acme'`, ada.id())
	}
	ids := func(q string) ([]string, string) {
		code, body := ada.do("GET", "/api/v2/workspaces/acme/notifications?"+q, nil, nil)
		if code != 200 {
			t.Fatalf("%s: %d %v", q, code, body)
		}
		var out []string
		for _, it := range body["items"].([]any) {
			out = append(out, it.(map[string]any)["id"].(string))
		}
		next, _ := body["next_cursor"].(string)
		return out, next
	}
	all, _ := ids("limit=100")
	if len(all) != 7 {
		t.Fatalf("seven notifications expected, got %d", len(all))
	}
	seen := map[string]bool{}
	var walked []string
	next := ""
	for i := 0; i < 10; i++ {
		q := "limit=2"
		if next != "" {
			q += "&cursor=" + url.QueryEscape(next)
		}
		page, n := ids(q)
		for _, id := range page {
			if seen[id] {
				t.Fatalf("notification %s was shown twice", id)
			}
			seen[id] = true
			walked = append(walked, id)
		}
		if next = n; next == "" {
			break
		}
	}
	if len(walked) != 7 {
		t.Fatalf("all seven must be reached when they share one timestamp: %d", len(walked))
	}
	for i := range walked {
		if walked[i] != all[i] {
			t.Fatalf("same order as the full list, position %d", i)
		}
	}
}

// Go drops a malformed query pair without a word, which would turn a broken cursor into "no cursor" and
// answer with the first page again. The API refuses such a request instead.
func TestAMalformedQueryStringIsRefusedNotIgnored(t *testing.T) {
	ada := pagingSetup(t, 3)
	for _, q := range []string{"cursor=%%%", "limit=3&cursor=%zz", "limit=%", "cursor=a%2"} {
		code, body := ada.do("GET", "/api/v2/workspaces/acme/projects/ALUR/work-items?"+q, nil, nil)
		if code != 422 {
			t.Errorf("?%s: want 422, got %d %v", q, code, body)
		}
	}
	// the health checks have no query to get wrong, and a good query is unaffected
	if p := workItemPage(t, ada, "limit=2&cursor="); len(p.seqs) != 2 {
		t.Errorf("an empty cursor is no cursor: %+v", p)
	}
}
