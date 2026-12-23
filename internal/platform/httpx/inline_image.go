package httpx

import (
	"bytes"
	"io"
	"net/http"
	"time"
)

// IsInlineImage says which files are shown on the page itself: pictures that a browser draws as pictures and never as a document.
// SVG is left out on purpose (it can carry script), and so is anything the browser might guess a type for.
func IsInlineImage(contentType string) bool {
	switch contentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

// IsInlineMedia says which files are played on the page itself: the inline images, plus the video and audio types a
// browser plays without ever running the file as a document. Everything else (SVG, HTML, XML, JavaScript, PDF,
// Office documents, anything unlisted) is handed over as a download instead.
func IsInlineMedia(contentType string) bool {
	if IsInlineImage(contentType) {
		return true
	}
	switch contentType {
	case "video/mp4", "video/webm",
		"audio/mpeg", "audio/mp4", "audio/ogg", "audio/wav", "audio/webm":
		return true
	default:
		return false
	}
}

// ServeInlineImage sends a picture from the app's own address. The page's policy lets pictures load only from there, and the bucket
// is another address, so a person who may see the page gets the bytes through the server; the size is bounded by the upload limit.
func ServeInlineImage(w http.ResponseWriter, r *http.Request, address, contentType string, limit int64) error {
	return ServeInlineMedia(w, r, address, contentType, limit)
}

// ServeInlineMedia sends an allow-listed file from the app's own address, with the same hardening as a picture. The
// bytes are read in full (bounded by the upload limit) so that a Range request is answered here with a partial
// content, whatever the bucket would do with the header on a presigned address.
func ServeInlineMedia(w http.ResponseWriter, r *http.Request, address, contentType string, limit int64) error {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return NotFound()
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return NotFound()
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, max-age=300")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	return nil
}
