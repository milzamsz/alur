package server_test

import (
	"io"
	"net/http"
	"testing"
)

func TestFilesOnPages(t *testing.T) {
	fake := withStorage(t, 1024)
	_, login, sql := setup(t)
	ada, bob, gus := login("ada@example.com"), login("bob@example.com"), login("gus@example.com")
	ada.do("POST", "/api/v2/workspaces", map[string]string{"slug": "acme", "name": "Acme"}, nil)
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'member' FROM workspaces WHERE slug='acme'`, bob.id())
	sql(`INSERT INTO workspace_members (workspace_id, user_id, role) SELECT id, $1, 'guest' FROM workspaces WHERE slug='acme'`, gus.id())
	base := "/api/v2/workspaces/acme"
	_, pg := ada.do("POST", base+"/wiki/pages", map[string]any{"title": "Handbook"}, nil)
	files := base + "/pages/" + pg["id"].(string) + "/files"

	for _, bad := range []map[string]any{{"filename": "", "content_type": "text/plain", "size": 5}, {"filename": "a.txt", "content_type": "nonsense", "size": 5}, {"filename": "a.txt", "content_type": "text/plain", "size": 0}, {"filename": "a.txt", "content_type": "text/plain", "size": 26 << 20}} {
		if c, _ := ada.do("POST", files, bad, nil); c != 422 {
			t.Errorf("%v = %d, want 422", bad, c)
		}
	}
	if c, _ := gus.do("POST", files, map[string]any{"filename": "a.txt", "content_type": "text/plain", "size": 5}, nil); c != 404 {
		t.Errorf("a guest uploads to the wiki = %d, want 404", c)
	}
	c, g := ada.do("POST", files, map[string]any{"filename": "../notes.txt", "content_type": "text/plain", "size": 5}, nil)
	if c != 201 {
		t.Fatalf("request = %d %v", c, g)
	}
	f := g["file"].(map[string]any)
	if f["filename"] != "notes.txt" {
		t.Errorf("the file name keeps a path: %v", f["filename"])
	}
	// Nothing is there before it is confirmed, and nothing counts before its bytes arrive.
	id := f["id"].(string)
	if c, _ := ada.do("GET", files+"/"+id+"/content", nil, nil); c != 404 {
		t.Errorf("a pending file = %d, want 404", c)
	}
	if c, _ := ada.do("POST", files+"/"+id+"/complete", nil, nil); c != 422 {
		t.Errorf("complete without bytes = %d, want 422", c)
	}
	if put(t, g, []byte("hello")) != 200 {
		t.Fatal("the upload was refused")
	}
	if c, _ := bob.do("POST", files+"/"+id+"/complete", nil, nil); c != 404 {
		t.Errorf("someone else completes it = %d, want 404", c)
	}
	c, done := ada.do("POST", files+"/"+id+"/complete", nil, nil)
	if c != 200 || done["url"] != files+"/"+id+"/content" || done["size"] != float64(5) {
		t.Fatalf("complete = %d %v", c, done)
	}
	// The page text points at the url; whoever may see the page is sent to the file.
	noFollow := func(p *person) int {
		cl := *p.client
		cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		req, _ := http.NewRequest("GET", p.e.srv.URL+files+"/"+id+"/content", nil)
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode == 302 && res.Header.Get("Location") == "" {
			t.Error("a redirect without a place")
		}
		return res.StatusCode
	}
	if noFollow(bob) != 302 {
		t.Error("a member is not sent to the file")
	}
	if noFollow(gus) != 404 {
		t.Error("a guest who may not see the page is sent to the file")
	}
	// A picture is shown from the app's own address (the page's policy allows no other), to whoever may see the page; a
	// file of any other kind is still handed over by redirect.
	_, pg4 := ada.do("POST", files, map[string]any{"filename": "shot.png", "content_type": "image/png", "size": 4}, nil)
	put(t, pg4, []byte("\x89PNG"))
	picID := pg4["file"].(map[string]any)["id"].(string)
	ada.do("POST", files+"/"+picID+"/complete", nil, nil)
	picture := func(p *person) (int, string, string, string) {
		req, _ := http.NewRequest("GET", p.e.srv.URL+files+"/"+picID+"/content", nil)
		cl := *p.client
		cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		res, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("X-Content-Type-Options"), string(b)
	}
	if code, ct, nosniff, body := picture(bob); code != 200 || ct != "image/png" || nosniff != "nosniff" || body != "\x89PNG" {
		t.Errorf("a member opens a picture = %d %q %q %q", code, ct, nosniff, body)
	}
	if code, _, _, _ := picture(gus); code != 404 {
		t.Errorf("a guest who may not see the page opens a picture = %d, want 404", code)
	}
	// Someone who may only read cannot add files: a viewer of a project page.
	ada.do("POST", base+"/projects", map[string]any{"identifier": "A", "name": "Alpha"}, nil)
	sql(`INSERT INTO project_members (workspace_id, project_id, user_id, role) SELECT workspace_id, id, $1, 'viewer' FROM projects WHERE identifier = 'A'`, gus.id())
	_, pp := ada.do("POST", base+"/projects/A/pages", map[string]any{"title": "Runbook"}, nil)
	if c, _ := gus.do("POST", base+"/pages/"+pp["id"].(string)+"/files", map[string]any{"filename": "a.txt", "content_type": "text/plain", "size": 5}, nil); c != 403 {
		t.Errorf("a viewer uploads = %d, want 403", c)
	}
	if c, _ := ada.do("POST", files+"/"+id+"/complete", nil, nil); c != 404 {
		t.Errorf("completing a file twice = %d, want 404", c)
	}
	// A viewer of the project may open its files.
	pfiles := base + "/pages/" + pp["id"].(string) + "/files"
	_, pg3 := ada.do("POST", pfiles, map[string]any{"filename": "c.txt", "content_type": "text/plain", "size": 3}, nil)
	put(t, pg3, []byte("abc"))
	pid := pg3["file"].(map[string]any)["id"].(string)
	ada.do("POST", pfiles+"/"+pid+"/complete", nil, nil)
	req, _ := http.NewRequest("GET", gus.e.srv.URL+pfiles+"/"+pid+"/content", nil)
	cl := *gus.client
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if res, err := cl.Do(req); err != nil || res.StatusCode != 302 {
		t.Errorf("a viewer opens a file of the project = %v %v", res, err)
	}
	// A wrong size removes the object.
	_, g2 := ada.do("POST", files, map[string]any{"filename": "b.txt", "content_type": "text/plain", "size": 9}, nil)
	put(t, g2, []byte("short"))
	if c, _ := ada.do("POST", files+"/"+g2["file"].(map[string]any)["id"].(string)+"/complete", nil, nil); c != 422 {
		t.Errorf("a wrong size = %d, want 422", c)
	}
	_ = fake
}
