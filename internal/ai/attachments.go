package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/tenant"
)

// Files a person attaches to a question: images and PDFs, so the assistant can read a screenshot or a document. A file
// goes from the browser to the bucket, is confirmed, then is read by the server when the question is asked.
const (
	maxAttachmentBytes = 10 << 20
	maxFilesPerAsk     = 4
	attachWindow       = 15 * time.Minute
)

// AttachmentTypes are what may be attached.
var attachmentTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "application/pdf": true}

// File is a file handed to a model.
type File struct {
	Name        string
	ContentType string
	Data        []byte
}

// Seer is a model that can read files. A provider that does not implement it is refused a question with files.
type Seer interface {
	CompleteWithFiles(ctx context.Context, system, user string, files []File) (string, error)
}

// Attachment is a file as the API shows it.
type Attachment struct {
	ID          uuid.UUID `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
}

// AttachmentGrant is a file that waits for its bytes, and where to send them.
type AttachmentGrant struct {
	Attachment Attachment     `json:"attachment"`
	Upload     storage.Upload `json:"upload"`
}

var errStorageOff = &httpx.Error{Status: 503, Code: "storage_unavailable", Message: "files are not set up on this server"}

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

// RequestAttachment allows one file to be uploaded for the person's next question.
func (s *Service) RequestAttachment(ctx context.Context, a tenant.Actor, filename, contentType string, size int64) (AttachmentGrant, error) {
	if s.Store == nil {
		return AttachmentGrant{}, errStorageOff
	}
	if err := s.on(ctx, a.WorkspaceID); err != nil {
		return AttachmentGrant{}, err
	}
	bad := map[string]string{}
	name, ok := cleanName(filename)
	if !ok {
		bad["filename"] = "required, at most 255 characters"
	}
	media, _, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	media = strings.ToLower(media)
	if err != nil || !attachmentTypes[media] {
		bad["content_type"] = "an image (png, jpeg, gif, webp) or a PDF"
	}
	if size < 1 || size > maxAttachmentBytes {
		bad["size"] = fmt.Sprintf("from 1 to %d bytes", maxAttachmentBytes)
	}
	if len(bad) > 0 {
		return AttachmentGrant{}, httpx.Validation("invalid file", bad)
	}
	// Files that were never used pile up if nothing stops them: a person holds a few at a time.
	var open int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM ai_attachments WHERE workspace_id = $1 AND user_id = $2 AND message_id IS NULL AND created_at > now() - interval '1 day'`, a.WorkspaceID, a.UserID).Scan(&open); err != nil {
		return AttachmentGrant{}, err
	}
	if open >= 20 {
		return AttachmentGrant{}, httpx.Validation("too many files", map[string]string{"filename": "ask your questions before attaching more files"})
	}
	id := uuid.New()
	key := fmt.Sprintf("%s/ai/%s/%s", a.WorkspaceID, a.UserID, id)
	if _, err := s.Pool.Exec(ctx, `INSERT INTO ai_attachments (id, workspace_id, user_id, object_key, filename, content_type, size_bytes) VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, a.WorkspaceID, a.UserID, key, name, media, size); err != nil {
		return AttachmentGrant{}, err
	}
	up, err := s.Store.PresignPut(ctx, key, media, size, attachWindow)
	if err != nil {
		return AttachmentGrant{}, err
	}
	return AttachmentGrant{Attachment: Attachment{ID: id, Filename: name, ContentType: media, Size: size}, Upload: up}, nil
}

var errAttachmentSize = errors.New("ai: uploaded size differs from the announced size")

// CompleteAttachment makes an upload count once the bucket holds it at the announced size. Only whoever asked may.
func (s *Service) CompleteAttachment(ctx context.Context, a tenant.Actor, id uuid.UUID) (Attachment, error) {
	if s.Store == nil {
		return Attachment{}, errStorageOff
	}
	var out Attachment
	var key, status string
	err := s.Pool.QueryRow(ctx, `SELECT object_key, filename, content_type, size_bytes, status FROM ai_attachments WHERE id = $1 AND workspace_id = $2 AND user_id = $3`, id, a.WorkspaceID, a.UserID).Scan(&key, &out.Filename, &out.ContentType, &out.Size, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "pending") {
		return Attachment{}, httpx.NotFound()
	}
	if err != nil {
		return Attachment{}, err
	}
	got, err := s.Store.Size(ctx, key)
	if errors.Is(err, storage.ErrNotFound) {
		return Attachment{}, httpx.Validation("nothing was uploaded", map[string]string{"upload": "the file has not reached the storage yet"})
	}
	if err != nil {
		return Attachment{}, err
	}
	if got != out.Size {
		_ = s.Store.Delete(ctx, key)
		_, _ = s.Pool.Exec(ctx, `DELETE FROM ai_attachments WHERE id = $1`, id)
		return Attachment{}, httpx.Validation("the file is not the size that was announced", map[string]string{"size": "upload again with the right size"})
	}
	if _, err := s.Pool.Exec(ctx, `UPDATE ai_attachments SET status = 'ready' WHERE id = $1`, id); err != nil {
		return Attachment{}, err
	}
	out.ID = id
	return out, nil
}

// AttachmentAddress is a short-lived address of a file, for its owner only.
func (s *Service) AttachmentAddress(ctx context.Context, a tenant.Actor, id uuid.UUID) (string, error) {
	if s.Store == nil {
		return "", errStorageOff
	}
	var key, name string
	err := s.Pool.QueryRow(ctx, `SELECT object_key, filename FROM ai_attachments WHERE id = $1 AND workspace_id = $2 AND user_id = $3 AND status = 'ready'`, id, a.WorkspaceID, a.UserID).Scan(&key, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", httpx.NotFound()
	}
	if err != nil {
		return "", err
	}
	return s.Store.PresignGet(ctx, key, name, 5*time.Minute)
}

// filesFor reads the files a question carries: the person's own, confirmed, and not yet used. What the bytes are is
// checked here, not taken from what the browser said.
func (s *Service) filesFor(ctx context.Context, a tenant.Actor, ids []uuid.UUID) ([]File, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if s.Store == nil {
		return nil, errStorageOff
	}
	if len(ids) > maxFilesPerAsk {
		return nil, httpx.Validation("too many files", map[string]string{"attachments": fmt.Sprintf("at most %d files with a question", maxFilesPerAsk)})
	}
	seen := map[uuid.UUID]bool{}
	out := make([]File, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		var key, name, ct string
		err := s.Pool.QueryRow(ctx, `SELECT object_key, filename, content_type FROM ai_attachments WHERE id = $1 AND workspace_id = $2 AND user_id = $3 AND status = 'ready' AND message_id IS NULL`, id, a.WorkspaceID, a.UserID).Scan(&key, &name, &ct)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.Validation("invalid file", map[string]string{"attachments": "a file is missing, not yours, or already used"})
		}
		if err != nil {
			return nil, err
		}
		u, err := s.Store.PresignGet(ctx, key, name, time.Minute)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		res, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			return nil, errors.New("a file could not be read")
		}
		data, err := io.ReadAll(io.LimitReader(res.Body, maxAttachmentBytes+1))
		_ = res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || len(data) == 0 || len(data) > maxAttachmentBytes {
			return nil, errors.New("a file could not be read")
		}
		if sniff := http.DetectContentType(data); strings.Split(sniff, ";")[0] != ct {
			return nil, httpx.Validation("invalid file", map[string]string{"attachments": name + " is not what it says it is"})
		}
		out = append(out, File{Name: name, ContentType: ct, Data: data})
	}
	return out, nil
}

// bindFiles ties the files to the question they were asked with, so the conversation shows them.
func (s *Service) bindFiles(ctx context.Context, a tenant.Actor, thread uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.Pool.Exec(ctx, `
		UPDATE ai_attachments SET message_id = (SELECT id FROM ai_messages WHERE thread_id = $1 AND role = 'user' ORDER BY created_at DESC, id LIMIT 1)
		WHERE id = ANY($2) AND workspace_id = $3 AND user_id = $4 AND message_id IS NULL`, thread, ids, a.WorkspaceID, a.UserID)
	return err
}

func (s *Service) mountAttachments(r chi.Router, actor func(*http.Request) tenant.Actor) {
	r.Post("/ai/attachments", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		var in struct {
			Filename    string `json:"filename"`
			ContentType string `json:"content_type"`
			Size        int64  `json:"size"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		g, err := s.RequestAttachment(r.Context(), actor(r), in.Filename, in.ContentType, in.Size)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, g)
		return nil
	}))
	r.Post("/ai/attachments/{id}/complete", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		f, err := s.CompleteAttachment(r.Context(), actor(r), id)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, f)
		return nil
	}))
	r.Get("/ai/attachments/{id}/content", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return httpx.NotFound()
		}
		u, err := s.AttachmentAddress(r.Context(), actor(r), id)
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, r, u, http.StatusFound)
		return nil
	}))
}

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
