package knowledge

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/tenant"
)

// Files on a page: a file is put in the bucket straight from the browser, then confirmed. The page text points at
// it with a link that the server answers with a short-lived address of the file, once it has checked who is asking.
const (
	maxPageFileBytes = 25 << 20
	maxPageFiles     = 100
	pageUploadWindow = 15 * time.Minute
	pageDownloadTime = 5 * time.Minute
)

// ErrStorageOff says the server has no bucket for files.
var ErrStorageOff = &httpx.Error{Status: 503, Code: "storage_unavailable", Message: "files are not set up on this server"}

// File is a file attached to a page.
type File struct {
	ID          uuid.UUID `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	URL         string    `json:"url"` // where the page text points; the server redirects it to the file
	// Embedded says the upload came from the editor: removing its link from a saved text removes the file. A
	// plain file is never removed by a text edit.
	Embedded bool `json:"embedded"`
}

// FileGrant is a file that waits for its bytes, and where to send them.
type FileGrant struct {
	File   File           `json:"file"`
	Upload storage.Upload `json:"upload"`
}

func cleanName(n string) (string, bool) {
	n = path.Base(strings.ReplaceAll(strings.TrimSpace(n), "\\", "/"))
	var b strings.Builder
	for _, r := range n {
		if r >= 0x20 && r != 0x7f {
			b.WriteRune(r)
		}
	}
	n = strings.TrimSpace(b.String())
	if n == "" || n == "." || n == ".." || n == "/" || utf8.RuneCountInString(n) > 255 {
		return "", false
	}
	return n, true
}

func fileURL(ws string, page, file uuid.UUID) string {
	return fmt.Sprintf("/api/v2/workspaces/%s/pages/%s/files/%s/content", ws, page, file)
}

// RequestFile allows one file to be uploaded to a page. It needs edit access to the page.
func (s *Service) RequestFile(ctx context.Context, a tenant.Actor, slug string, page uuid.UUID, filename, contentType string, size int64, embed bool) (FileGrant, error) {
	if s.Store == nil {
		return FileGrant{}, ErrStorageOff
	}
	bad := map[string]string{}
	name, ok := cleanName(filename)
	if !ok {
		bad["filename"] = "required, at most 255 characters"
	}
	media, _, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	if t, sub, ok := strings.Cut(media, "/"); err != nil || len(media) > 100 || !ok || t == "" || sub == "" || strings.Contains(sub, "/") {
		bad["content_type"] = "a media type such as application/pdf"
	}
	if size < 1 || size > maxPageFileBytes {
		bad["size"] = fmt.Sprintf("from 1 to %d bytes", maxPageFileBytes)
	}
	if len(bad) > 0 {
		return FileGrant{}, httpx.Validation("invalid file", bad)
	}
	var out FileGrant
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, a, page, tenant.Edit, false); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM page_files WHERE page_id = $1 AND status = 'ready'`, page).Scan(&n); err != nil {
			return err
		}
		if n >= maxPageFiles {
			return httpx.Validation("too many files", map[string]string{"filename": fmt.Sprintf("a page holds at most %d files", maxPageFiles)})
		}
		id := uuid.New()
		key := fmt.Sprintf("%s/pages/%s/%s", a.WorkspaceID, page, id)
		if _, err := tx.Exec(ctx, `INSERT INTO page_files (id, workspace_id, page_id, object_key, filename, content_type, size_bytes, created_by, embedded) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			id, a.WorkspaceID, page, key, name, strings.ToLower(media), size, a.UserID, embed); err != nil {
			return err
		}
		up, err := s.Store.PresignPut(ctx, key, strings.ToLower(media), size, pageUploadWindow)
		if err != nil {
			return err
		}
		out = FileGrant{File: File{ID: id, Filename: name, ContentType: strings.ToLower(media), Size: size, URL: fileURL(slug, page, id), Embedded: embed}, Upload: up}
		return nil
	})
	return out, err
}

var errFileSize = errors.New("knowledge: uploaded size differs from the announced size")

// CompleteFile makes an upload count once the bucket holds the object at the announced size. Only whoever asked for the
// upload may complete it.
func (s *Service) CompleteFile(ctx context.Context, a tenant.Actor, slug string, page, id uuid.UUID) (File, error) {
	if s.Store == nil {
		return File{}, ErrStorageOff
	}
	var out File
	var drop string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, a, page, tenant.Edit, false); err != nil {
			return err
		}
		var key, name, ct, status string
		var size int64
		var by uuid.UUID
		var embedded bool
		err := tx.QueryRow(ctx, `SELECT object_key, filename, content_type, size_bytes, status, created_by, embedded FROM page_files WHERE workspace_id = $1 AND page_id = $2 AND id = $3`, a.WorkspaceID, page, id).Scan(&key, &name, &ct, &size, &status, &by, &embedded)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (status != "pending" || by != a.UserID)) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		got, err := s.Store.Size(ctx, key)
		if errors.Is(err, storage.ErrNotFound) {
			return httpx.Validation("nothing was uploaded", map[string]string{"upload": "the file has not reached the storage yet"})
		}
		if err != nil {
			return err
		}
		if got != size {
			drop = key
			return errFileSize
		}
		if _, err := tx.Exec(ctx, `UPDATE page_files SET status = 'ready' WHERE id = $1`, id); err != nil {
			return err
		}
		out = File{ID: id, Filename: name, ContentType: ct, Size: size, URL: fileURL(slug, page, id), Embedded: embedded}
		return nil
	})
	if errors.Is(err, errFileSize) {
		_ = s.Store.Delete(ctx, drop)
		_, _ = s.Pool.Exec(ctx, `DELETE FROM page_files WHERE id = $1`, id)
		return File{}, httpx.Validation("the file is not the size that was announced", map[string]string{"size": "upload again with the right size"})
	}
	return out, err
}

// FileAddress checks that the person may see the page and returns a short-lived address of the file, its type and
// its size. Whether the bytes are shown inline or handed over as a download is the caller's call, by the
// allow-list in httpx.IsInlineMedia.
func (s *Service) FileAddress(ctx context.Context, a tenant.Actor, page, id uuid.UUID) (string, string, int64, error) {
	if s.Store == nil {
		return "", "", 0, ErrStorageOff
	}
	var key, name, ct string
	var size int64
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, a, page, tenant.View, false); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT object_key, filename, content_type, size_bytes FROM page_files WHERE workspace_id = $1 AND page_id = $2 AND id = $3 AND status = 'ready'`, a.WorkspaceID, page, id).Scan(&key, &name, &ct, &size)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", 0, httpx.NotFound()
	}
	if err != nil {
		return "", "", 0, err
	}
	u, err := s.Store.PresignGet(ctx, key, name, pageDownloadTime)
	return u, strings.ToLower(ct), size, err
}

// ListPageFiles returns the ready files of a page, oldest first. It needs view access to the page.
func (s *Service) ListPageFiles(ctx context.Context, a tenant.Actor, slug string, page uuid.UUID) ([]File, error) {
	var out []File
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, a, page, tenant.View, false); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id, filename, content_type, size_bytes, embedded FROM page_files WHERE workspace_id = $1 AND page_id = $2 AND status = 'ready' ORDER BY created_at, id`, a.WorkspaceID, page)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = []File{}
		for rows.Next() {
			var f File
			if err := rows.Scan(&f.ID, &f.Filename, &f.ContentType, &f.Size, &f.Embedded); err != nil {
				return err
			}
			f.URL = fileURL(slug, page, f.ID)
			out = append(out, f)
		}
		return rows.Err()
	})
	return out, err
}

// DeletePageFile removes a file of a page. The actor needs edit access to the page, and only the person who
// attached the file or an owner or admin may remove it.
func (s *Service) DeletePageFile(ctx context.Context, a tenant.Actor, page, id uuid.UUID) error {
	if s.Store == nil {
		return ErrStorageOff
	}
	var key string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := s.load(ctx, tx, a, page, tenant.Edit, false); err != nil {
			return err
		}
		var by uuid.UUID
		err := tx.QueryRow(ctx, `SELECT object_key, created_by FROM page_files WHERE workspace_id = $1 AND page_id = $2 AND id = $3`, a.WorkspaceID, page, id).Scan(&key, &by)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		if by != a.UserID && !a.Staff() {
			return httpx.Forbidden("only the person who attached a file, or an owner or admin, can remove it")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM page_files WHERE workspace_id = $1 AND id = $2`, a.WorkspaceID, id); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "page_file.removed", map[string]any{"file_id": id, "page_id": page, "actor_id": a.UserID})
	})
	if err != nil {
		return err
	}
	_ = s.Store.Delete(ctx, key) // the row is gone, so nobody can reach the bytes even if this fails
	return nil
}

// referencedInText says whether the text links to the file whose content path ends in prefix+id. The match is
// anchored at the end of the id, so a longer path segment that merely starts with the id does not count.
func referencedInText(text string, prefix string, id uuid.UUID) bool {
	needle := prefix + id.String()
	hay := strings.ToLower(text)
	for from := 0; ; {
		i := strings.Index(hay[from:], needle)
		if i < 0 {
			return false
		}
		end := from + i + len(needle)
		if end == len(hay) {
			return true
		}
		if c := hay[end]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return true
		}
		from = end
	}
}

// reconcilePageFiles brings the embedded files of a page in line with its saved text: a file the text links to is
// marked seen the first time, and a seen file it no longer links to is removed. A file that was never seen (an
// abandoned draft) and a plain file are left alone. It runs inside the save's transaction and returns the object
// keys whose rows it removed, for the caller to delete after the commit.
func (s *Service) reconcilePageFiles(ctx context.Context, tx pgx.Tx, a tenant.Actor, page uuid.UUID, text string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT id, object_key, seen_in_text_at FROM page_files WHERE workspace_id = $1 AND page_id = $2 AND embedded ORDER BY created_at, id`, a.WorkspaceID, page)
	if err != nil {
		return nil, err
	}
	type embeddedFile struct {
		id   uuid.UUID
		key  string
		seen bool
	}
	var files []embeddedFile
	for rows.Next() {
		var f embeddedFile
		var seenAt *time.Time
		if err := rows.Scan(&f.id, &f.key, &seenAt); err != nil {
			rows.Close()
			return nil, err
		}
		f.seen = seenAt != nil
		files = append(files, f)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	var keys []string
	for _, f := range files {
		if referencedInText(text, "/files/", f.id) {
			if !f.seen {
				if _, err := tx.Exec(ctx, `UPDATE page_files SET seen_in_text_at = now() WHERE workspace_id = $1 AND id = $2 AND seen_in_text_at IS NULL`, a.WorkspaceID, f.id); err != nil {
					return nil, err
				}
			}
			continue
		}
		if !f.seen {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM page_files WHERE workspace_id = $1 AND id = $2`, a.WorkspaceID, f.id); err != nil {
			return nil, err
		}
		keys = append(keys, f.key)
		if err := s.emit(ctx, tx, a.WorkspaceID, "page_file.removed", map[string]any{"file_id": f.id, "page_id": page, "actor_id": a.UserID}); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// deletePageObjects removes objects whose rows are already gone; a failure only leaves bytes nobody can reach.
func (s *Service) deletePageObjects(ctx context.Context, keys []string) {
	if s.Store == nil {
		return
	}
	for _, k := range keys {
		_ = s.Store.Delete(ctx, k)
	}
}

func (s *Service) mountFiles(r chi.Router, actor func(*http.Request) tenant.Actor) {
	ids := func(r *http.Request) (page, file uuid.UUID, err error) {
		if page, err = uuid.Parse(chi.URLParam(r, "id")); err != nil {
			return page, file, httpx.NotFound()
		}
		if v := chi.URLParam(r, "file"); v != "" {
			if file, err = uuid.Parse(v); err != nil {
				return page, file, httpx.NotFound()
			}
		}
		return page, file, nil
	}
	r.Get("/pages/{id}/files", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		page, _, err := ids(r)
		if err != nil {
			return err
		}
		list, err := s.ListPageFiles(r.Context(), actor(r), chi.URLParam(r, "ws"), page)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": list})
		return nil
	}))
	r.Post("/pages/{id}/files", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		page, _, err := ids(r)
		if err != nil {
			return err
		}
		var in struct {
			Filename    string `json:"filename"`
			ContentType string `json:"content_type"`
			Size        int64  `json:"size"`
			Embed       bool   `json:"embed"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		g, err := s.RequestFile(r.Context(), actor(r), chi.URLParam(r, "ws"), page, in.Filename, in.ContentType, in.Size, in.Embed)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, g)
		return nil
	}))
	r.Delete("/pages/{id}/files/{file}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		page, file, err := ids(r)
		if err != nil {
			return err
		}
		if err := s.DeletePageFile(r.Context(), actor(r), page, file); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
	r.Post("/pages/{id}/files/{file}/complete", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		page, file, err := ids(r)
		if err != nil {
			return err
		}
		f, err := s.CompleteFile(r.Context(), actor(r), chi.URLParam(r, "ws"), page, file)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, f)
		return nil
	}))
	r.Get("/pages/{id}/files/{file}/content", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		page, file, err := ids(r)
		if err != nil {
			return err
		}
		u, ct, size, err := s.FileAddress(r.Context(), actor(r), page, file)
		if err != nil {
			return err
		}
		if httpx.IsInlineMedia(ct) {
			return httpx.ServeInlineMedia(w, r, u, ct, size)
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, u, http.StatusFound)
		return nil
	}))
}
