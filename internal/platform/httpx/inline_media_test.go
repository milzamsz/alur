package httpx

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInlineMediaAllowList(t *testing.T) {
	for _, ct := range []string{
		"image/png", "image/jpeg", "image/gif", "image/webp",
		"video/mp4", "video/webm",
		"audio/mpeg", "audio/mp4", "audio/ogg", "audio/wav", "audio/webm",
	} {
		if !IsInlineMedia(ct) {
			t.Errorf("%s should be served inline", ct)
		}
	}
	for _, ct := range []string{
		"image/svg+xml", "text/html", "application/xml", "text/xml",
		"application/javascript", "text/javascript", "application/pdf",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"application/octet-stream", "text/plain", "video/quicktime", "audio/aac", "",
	} {
		if IsInlineMedia(ct) {
			t.Errorf("%s must never be served inline", ct)
		}
	}
	if !IsInlineImage("image/png") || IsInlineImage("image/svg+xml") {
		t.Error("the image list changed")
	}
}

func TestServeInlineMediaRangeAndHeaders(t *testing.T) {
	data := []byte("0123456789ABCDEF")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer upstream.Close()

	serve := func(rangeHeader string, limit int64) (*httptest.ResponseRecorder, error) {
		req := httptest.NewRequest(http.MethodGet, "/file/content", nil)
		if rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		rec := httptest.NewRecorder()
		err := ServeInlineMedia(rec, req, upstream.URL, "video/mp4", limit)
		return rec, err
	}

	// A plain request gets the whole file with the hardening headers.
	rec, err := serve("", 25<<20)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || rec.Body.String() != string(data) {
		t.Fatalf("full = %d %q", rec.Code, rec.Body.String())
	}
	for k, want := range map[string]string{
		"Content-Type":            "video/mp4",
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "default-src 'none'; sandbox",
		"Cache-Control":           "private, max-age=300",
		"Accept-Ranges":           "bytes",
		"Content-Length":          "16",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}

	// A Range request gets exactly that part.
	rec, err = serve("bytes=0-9", 25<<20)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusPartialContent || rec.Body.String() != "0123456789" || rec.Header().Get("Content-Range") != "bytes 0-9/16" {
		t.Fatalf("range = %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Range"))
	}

	// Suffix and open-ended ranges come from the standard library.
	rec, err = serve("bytes=-4", 25<<20)
	if err != nil || rec.Code != http.StatusPartialContent || rec.Body.String() != "CDEF" {
		t.Fatalf("suffix range = %d %q err=%v", rec.Code, rec.Body.String(), err)
	}

	// An unsatisfiable range is refused by the standard library helper, not served whole.
	rec, err = serve("bytes=99-100", 25<<20)
	if err != nil || rec.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("bad range = %d err=%v", rec.Code, err)
	}

	// Bytes past the announced limit are not served at all.
	_, err = serve("", 4)
	var he *Error
	if !errors.As(err, &he) || he.Status != http.StatusNotFound {
		t.Fatalf("over the limit = %v, want a 404 error", err)
	}

	// An upstream failure is a 404, as it was for pictures.
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer dead.Close()
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	if err := ServeInlineImage(rec, req, dead.URL, "image/png", 100); !errors.As(err, &he) || he.Status != http.StatusNotFound {
		t.Fatalf("upstream failure = %v, want a 404 error", err)
	}
}
