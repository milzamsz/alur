package workitems

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/platform/storage"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

const (
	defaultAttachmentBytes = 25 << 20
	maxAttachmentsPerItem  = 50
	uploadWindow           = 15 * time.Minute
	downloadWindow         = 5 * time.Minute
)

// ErrStorageOff says the server has no bucket for attachments.
var ErrStorageOff = &httpx.Error{Status: 503, Code: "storage_unavailable", Message: "attachments are not set up on this server"}

// Attachment is the API shape of a file attached to a work item.
type Attachment struct {
	ID          uuid.UUID `json:"id"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"content_type"`
	Size        int64     `json:"size"`
	CreatedBy   uuid.UUID `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
	// Embedded says the upload came from an editor: the file is linked from the description or a comment, and
	// removing that link from a saved text removes the file. A plain file is never removed by a text edit.
	Embedded bool `json:"embedded"`
}

// UploadGrant is what a client gets to put a file: the attachment (pending until completed) and where to send the bytes.
type UploadGrant struct {
	Attachment Attachment     `json:"attachment"`
	Upload     storage.Upload `json:"upload"`
}

// DownloadLink is a short-lived address to fetch a file from.
type DownloadLink struct {
	URL       string `json:"url"`
	ExpiresIn int    `json:"expires_in"` // seconds
}

func attachmentOut(a workitemsdb.Attachment) Attachment {
	return Attachment{ID: a.ID, Filename: a.Filename, ContentType: a.ContentType, Size: a.SizeBytes, CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt, Embedded: a.Embedded}
}

func (s *Service) maxAttachment() int64 {
	if s.MaxAttachmentBytes > 0 {
		return s.MaxAttachmentBytes
	}
	return defaultAttachmentBytes
}

// cleanFilename keeps the last part of a path, drops control characters, and refuses what is left empty or too long.
func cleanFilename(n string) (string, bool) {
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

// RequestUpload allows one file to be uploaded to a work item: it records the attachment as pending and returns a
// presigned URL for exactly that size. The actor needs edit access. The bytes are not trusted until CompleteUpload has
// seen them in the bucket.
func (s *Service) RequestUpload(ctx context.Context, a tenant.Actor, projectRef string, seq int32, filename, contentType string, size int64, embed bool) (UploadGrant, error) {
	if s.Store == nil {
		return UploadGrant{}, ErrStorageOff
	}
	fields := map[string]string{}
	name, ok := cleanFilename(filename)
	if !ok {
		fields["filename"] = "required, at most 255 characters"
	}
	media, _, err := mime.ParseMediaType(strings.TrimSpace(contentType))
	if t, sub, ok := strings.Cut(media, "/"); err != nil || len(media) > 100 || !ok || t == "" || sub == "" || strings.Contains(sub, "/") {
		fields["content_type"] = "a media type such as application/pdf"
	}
	if size < 1 || size > s.maxAttachment() {
		fields["size"] = fmt.Sprintf("from 1 to %d bytes", s.maxAttachment())
	}
	if len(fields) > 0 {
		return UploadGrant{}, httpx.Validation("invalid attachment", fields)
	}
	var out UploadGrant
	var stale []string
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, item, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, false)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		old, err := q.StaleAttachments(ctx, workitemsdb.StaleAttachmentsParams{WorkspaceID: a.WorkspaceID, WorkItemID: item.ID})
		if err != nil {
			return err
		}
		for _, o := range old {
			if err := q.DeleteAttachment(ctx, workitemsdb.DeleteAttachmentParams{WorkspaceID: a.WorkspaceID, ID: o.ID}); err != nil {
				return err
			}
			stale = append(stale, o.ObjectKey)
		}
		n, err := q.CountAttachments(ctx, workitemsdb.CountAttachmentsParams{WorkspaceID: a.WorkspaceID, WorkItemID: item.ID})
		if err != nil {
			return err
		}
		if n >= maxAttachmentsPerItem {
			return httpx.Validation("too many attachments", map[string]string{"filename": fmt.Sprintf("a work item holds at most %d attachments", maxAttachmentsPerItem)})
		}
		id := uuid.New()
		key := fmt.Sprintf("%s/%s/%s", a.WorkspaceID, item.ID, id)
		row, err := q.InsertAttachment(ctx, workitemsdb.InsertAttachmentParams{ID: id, WorkspaceID: a.WorkspaceID, WorkItemID: item.ID, ObjectKey: key, Filename: name, ContentType: strings.ToLower(media), SizeBytes: size, CreatedBy: a.UserID, Embedded: embed})
		if err != nil {
			return err
		}
		up, err := s.Store.PresignPut(ctx, key, strings.ToLower(media), size, uploadWindow)
		if err != nil {
			return err
		}
		out = UploadGrant{Attachment: attachmentOut(row), Upload: up}
		return nil
	})
	for _, k := range stale { // objects of abandoned uploads; a failure here only leaves bytes nobody can reach
		_ = s.Store.Delete(ctx, k)
	}
	return out, err
}

// CompleteUpload makes an upload count once the bucket holds the object at the announced size. Only the person who asked
// for the upload may complete it. A wrong size removes the object and the row.
func (s *Service) CompleteUpload(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) (Attachment, error) {
	if s.Store == nil {
		return Attachment{}, ErrStorageOff
	}
	var out Attachment
	var drop string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, item, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, false)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		row, err := q.GetAttachment(ctx, workitemsdb.GetAttachmentParams{WorkspaceID: a.WorkspaceID, WorkItemID: item.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (row.Status != "pending" || row.CreatedBy != a.UserID)) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		size, err := s.Store.Size(ctx, row.ObjectKey)
		if errors.Is(err, storage.ErrNotFound) {
			return httpx.Validation("nothing was uploaded", map[string]string{"upload": "the file has not reached the storage yet"})
		}
		if err != nil {
			return err
		}
		if size != row.SizeBytes {
			if err := q.DeleteAttachment(ctx, workitemsdb.DeleteAttachmentParams{WorkspaceID: a.WorkspaceID, ID: row.ID}); err != nil {
				return err
			}
			drop = row.ObjectKey
			return errSizeMismatch
		}
		ready, err := q.MarkAttachmentReady(ctx, workitemsdb.MarkAttachmentReadyParams{WorkspaceID: a.WorkspaceID, ID: row.ID})
		if err != nil {
			return err
		}
		out = attachmentOut(ready)
		return s.emit(ctx, tx, a.WorkspaceID, "attachment.added", map[string]any{"attachment_id": row.ID, "work_item_id": item.ID, "actor_id": a.UserID})
	})
	if drop != "" {
		_ = s.Store.Delete(ctx, drop)
	}
	if errors.Is(err, errSizeMismatch) {
		// the transaction rolled back the delete above; remove the row in a new one so the pending record is not left behind
		_ = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
			return workitemsdb.New(tx).DeleteAttachment(ctx, workitemsdb.DeleteAttachmentParams{WorkspaceID: a.WorkspaceID, ID: id})
		})
		return Attachment{}, httpx.Validation("the file is not the size that was announced", map[string]string{"size": "upload again with the right size"})
	}
	return out, err
}

var errSizeMismatch = errors.New("workitems: uploaded size differs from the announced size")

// ListAttachments returns the files of a work item that are ready, oldest first. It needs view access.
func (s *Service) ListAttachments(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]Attachment, error) {
	_, item, err := s.locate(ctx, s.Pool, a, projectRef, seq, tenant.View, false)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ListReadyAttachments(ctx, workitemsdb.ListReadyAttachmentsParams{WorkspaceID: a.WorkspaceID, WorkItemID: item.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Attachment, 0, len(rows))
	for _, r := range rows {
		out = append(out, attachmentOut(r))
	}
	return out, nil
}

// DownloadLink checks that the actor may see the work item and returns a link that works for a few minutes. A file still
// pending has no link.
func (s *Service) DownloadLink(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) (DownloadLink, error) {
	row, err := s.readyAttachment(ctx, a, projectRef, seq, id)
	if err != nil {
		return DownloadLink{}, err
	}
	url, err := s.Store.PresignGet(ctx, row.ObjectKey, row.Filename, downloadWindow)
	if err != nil {
		return DownloadLink{}, err
	}
	return DownloadLink{URL: url, ExpiresIn: int(downloadWindow.Seconds())}, nil
}

func (s *Service) readyAttachment(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) (workitemsdb.Attachment, error) {
	if s.Store == nil {
		return workitemsdb.Attachment{}, ErrStorageOff
	}
	_, item, err := s.locate(ctx, s.Pool, a, projectRef, seq, tenant.View, false)
	if err != nil {
		return workitemsdb.Attachment{}, err
	}
	row, err := workitemsdb.New(s.Pool).GetAttachment(ctx, workitemsdb.GetAttachmentParams{WorkspaceID: a.WorkspaceID, WorkItemID: item.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && row.Status != "ready") {
		return workitemsdb.Attachment{}, httpx.NotFound()
	}
	if err != nil {
		return workitemsdb.Attachment{}, err
	}
	return row, nil
}

// attachmentContent says what the content route may do with a ready file: a short-lived address of its bytes, its
// stored type and its size. Whether the bytes are shown inline or handed over as a download is the caller's call,
// by the allow-list in httpx.IsInlineMedia.
func (s *Service) attachmentContent(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) (string, string, int64, error) {
	row, err := s.readyAttachment(ctx, a, projectRef, seq, id)
	if err != nil {
		return "", "", 0, err
	}
	contentType, _, _ := mime.ParseMediaType(row.ContentType)
	address, err := s.Store.PresignGet(ctx, row.ObjectKey, row.Filename, downloadWindow)
	return address, strings.ToLower(contentType), row.SizeBytes, err
}

// referencedInText says whether any of the texts links to the file whose content path ends in prefix+id. The match
// is anchored at the end of the id, so a longer path segment that merely starts with the id does not count.
func referencedInText(texts []string, prefix string, id uuid.UUID) bool {
	needle := prefix + id.String()
	for _, text := range texts {
		hay := strings.ToLower(text)
		for from := 0; ; {
			i := strings.Index(hay[from:], needle)
			if i < 0 {
				break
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
	return false
}

// reconcileItemFiles brings the embedded files of a work item in line with its saved texts (the description and the
// comments): a file the texts link to is marked seen the first time, and a seen file none of them links to any more
// is removed. A file that was never seen (an abandoned draft) and a plain file are left alone. It runs inside the
// save's transaction and returns the object keys whose rows it removed, for the caller to delete after the commit.
func (s *Service) reconcileItemFiles(ctx context.Context, tx pgx.Tx, a tenant.Actor, item uuid.UUID, texts []string) ([]string, error) {
	q := workitemsdb.New(tx)
	rows, err := q.ListEmbeddedAttachments(ctx, workitemsdb.ListEmbeddedAttachmentsParams{WorkspaceID: a.WorkspaceID, WorkItemID: item})
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, row := range rows {
		if referencedInText(texts, "/attachments/", row.ID) {
			if !row.SeenInTextAt.Valid {
				if err := q.MarkAttachmentSeen(ctx, workitemsdb.MarkAttachmentSeenParams{WorkspaceID: a.WorkspaceID, ID: row.ID}); err != nil {
					return nil, err
				}
			}
			continue
		}
		if !row.SeenInTextAt.Valid {
			continue
		}
		if err := q.DeleteAttachment(ctx, workitemsdb.DeleteAttachmentParams{WorkspaceID: a.WorkspaceID, ID: row.ID}); err != nil {
			return nil, err
		}
		keys = append(keys, row.ObjectKey)
		if err := s.emit(ctx, tx, a.WorkspaceID, "attachment.removed", map[string]any{"attachment_id": row.ID, "work_item_id": item, "actor_id": a.UserID}); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// itemTexts is the work item's description plus the bodies of its comments, as they stand inside tx.
func (s *Service) itemTexts(ctx context.Context, tx pgx.Tx, a tenant.Actor, item uuid.UUID, description string) ([]string, error) {
	rows, err := workitemsdb.New(tx).ListComments(ctx, workitemsdb.ListCommentsParams{WorkspaceID: a.WorkspaceID, WorkItemID: item})
	if err != nil {
		return nil, err
	}
	texts := make([]string, 0, len(rows)+1)
	texts = append(texts, description)
	for _, c := range rows {
		texts = append(texts, c.Body)
	}
	return texts, nil
}

// deleteObjects removes objects whose rows are already gone; a failure only leaves bytes nobody can reach.
func (s *Service) deleteObjects(ctx context.Context, keys []string) {
	if s.Store == nil {
		return
	}
	for _, k := range keys {
		_ = s.Store.Delete(ctx, k)
	}
}

// DeleteAttachment removes a file. The actor needs edit access, and only the person who attached it or an owner or admin
// may remove it.
func (s *Service) DeleteAttachment(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) error {
	if s.Store == nil {
		return ErrStorageOff
	}
	var key string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, item, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, false)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		row, err := q.GetAttachment(ctx, workitemsdb.GetAttachmentParams{WorkspaceID: a.WorkspaceID, WorkItemID: item.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		if row.CreatedBy != a.UserID && !a.Staff() {
			return httpx.Forbidden("only the person who attached a file, or an owner or admin, can remove it")
		}
		if err := q.DeleteAttachment(ctx, workitemsdb.DeleteAttachmentParams{WorkspaceID: a.WorkspaceID, ID: row.ID}); err != nil {
			return err
		}
		key = row.ObjectKey
		return s.emit(ctx, tx, a.WorkspaceID, "attachment.removed", map[string]any{"attachment_id": row.ID, "work_item_id": item.ID, "actor_id": a.UserID})
	})
	if err != nil {
		return err
	}
	_ = s.Store.Delete(ctx, key) // the row is gone, so nobody can reach the bytes even if this fails
	return nil
}
