package workitems

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// item loads one work item after checking that the actor may perform act.
func (s *Service) item(ctx context.Context, tx workitemsdb.DBTX, a tenant.Actor, projectRef string, seq int32, act tenant.Action) (projects.Ref, workitemsdb.WorkItem, error) {
	return s.locate(ctx, tx, a, projectRef, seq, act, false)
}

// locate finds a work item by project and number. A number the item had before it moved to another
// project still finds it; then the actor needs the same access in the project it lives in now.
func (s *Service) locate(ctx context.Context, tx workitemsdb.DBTX, a tenant.Actor, projectRef string, seq int32, act tenant.Action, lock bool) (projects.Ref, workitemsdb.WorkItem, error) {
	ref, err := s.Projects.Authorize(ctx, tx, a, projectRef, act)
	if err != nil {
		return ref, workitemsdb.WorkItem{}, err
	}
	q := workitemsdb.New(tx)
	var w workitemsdb.WorkItem
	if lock {
		w, err = q.GetWorkItemForUpdate(ctx, workitemsdb.GetWorkItemForUpdateParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Sequence: seq})
	} else {
		w, err = q.GetWorkItem(ctx, workitemsdb.GetWorkItemParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Sequence: seq})
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ref, w, err
	}
	id, err := q.GetAliasTarget(ctx, workitemsdb.GetAliasTargetParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Sequence: seq})
	if errors.Is(err, pgx.ErrNoRows) {
		return ref, workitemsdb.WorkItem{}, httpx.NotFound()
	}
	if err != nil {
		return ref, workitemsdb.WorkItem{}, err
	}
	if lock {
		w, err = q.GetWorkItemByIDForUpdate(ctx, workitemsdb.GetWorkItemByIDForUpdateParams{WorkspaceID: a.WorkspaceID, ID: id})
	} else {
		w, err = q.GetWorkItemByID(ctx, workitemsdb.GetWorkItemByIDParams{WorkspaceID: a.WorkspaceID, ID: id})
	}
	if err != nil {
		return ref, w, err
	}
	now, err := s.Projects.Authorize(ctx, tx, a, w.ProjectID.String(), act)
	return now, w, err
}

// ---- labels ----

// Label is the API shape of a label.
type Label struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Color string    `json:"color"`
}

func toLabel(l workitemsdb.Label) Label { return Label{l.ID, l.Name, l.Color} }

func validLabel(name, color string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 60 {
		return "", httpx.Validation("invalid label", map[string]string{"name": "required, at most 60 characters"})
	}
	if len(color) > 20 {
		return "", httpx.Validation("invalid label", map[string]string{"color": "at most 20 characters"})
	}
	return name, nil
}

// CreateLabel adds a label to a project. It needs edit access.
func (s *Service) CreateLabel(ctx context.Context, a tenant.Actor, projectRef, name, color string) (Label, error) {
	return s.createLabel(ctx, s.Pool, a, projectRef, name, color)
}

// CreateLabelTx is CreateLabel inside a transaction of the caller's.
func (s *Service) CreateLabelTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef, name, color string) (Label, error) {
	return s.createLabel(ctx, tx, a, projectRef, name, color)
}

func (s *Service) createLabel(ctx context.Context, tx workitemsdb.DBTX, a tenant.Actor, projectRef, name, color string) (Label, error) {
	name, err := validLabel(name, color)
	if err != nil {
		return Label{}, err
	}
	ref, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Edit)
	if err != nil {
		return Label{}, err
	}
	l, err := workitemsdb.New(tx).InsertLabel(ctx, workitemsdb.InsertLabelParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, Name: name, Color: color})
	if isUnique(err) {
		return Label{}, httpx.Conflict("a label with this name exists", map[string]string{"name": "taken"})
	}
	return toLabel(l), err
}

// ListLabels returns a project's labels.
func (s *Service) ListLabels(ctx context.Context, a tenant.Actor, projectRef string) ([]Label, error) {
	return s.ListLabelsTx(ctx, s.Pool, a, projectRef)
}

// ListLabelsTx is ListLabels on the caller's transaction (or any connection), so labels it has just made are seen.
func (s *Service) ListLabelsTx(ctx context.Context, tx workitemsdb.DBTX, a tenant.Actor, projectRef string) ([]Label, error) {
	ref, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(tx).ListLabels(ctx, workitemsdb.ListLabelsParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
	if err != nil {
		return nil, err
	}
	out := make([]Label, 0, len(rows))
	for _, l := range rows {
		out = append(out, toLabel(l))
	}
	return out, nil
}

// DeleteLabel removes a label from a project and from every item. It needs project admin and never deletes work items.
func (s *Service) DeleteLabel(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID) error {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Admin)
	if err != nil {
		return err
	}
	q := workitemsdb.New(s.Pool)
	if _, err := q.GetLabel(ctx, workitemsdb.GetLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound()
	} else if err != nil {
		return err
	}
	return q.DeleteLabel(ctx, workitemsdb.DeleteLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id})
}

// SetItemLabels replaces the labels of a work item. Every label must belong to the item's project.
func (s *Service) SetItemLabels(ctx context.Context, a tenant.Actor, projectRef string, seq int32, labels []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		out, err = s.SetItemLabelsTx(ctx, tx, a, projectRef, seq, labels)
		return err
	})
	return out, err
}

// SetItemLabelsTx is SetItemLabels inside a transaction of the caller's.
func (s *Service) SetItemLabelsTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef string, seq int32, labels []uuid.UUID) ([]uuid.UUID, error) {
	err := func() error {
		ref, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.Edit)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		for _, id := range labels {
			if _, err := q.GetLabel(ctx, workitemsdb.GetLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id}); errors.Is(err, pgx.ErrNoRows) {
				return httpx.Validation("invalid labels", map[string]string{"label_ids": "not a label of this project"})
			} else if err != nil {
				return err
			}
		}
		before, err := q.ListItemLabels(ctx, workitemsdb.ListItemLabelsParams{WorkspaceID: a.WorkspaceID, Column2: []uuid.UUID{w.ID}})
		if err != nil {
			return err
		}
		had, now := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
		for _, r := range before {
			had[r.LabelID] = true
		}
		var changes []change
		name := func(id uuid.UUID) string {
			l, err := q.GetLabel(ctx, workitemsdb.GetLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id})
			if err != nil {
				return ""
			}
			return l.Name
		}
		for _, id := range labels {
			now[id] = true
			if !had[id] {
				changes = append(changes, change{"label", "", name(id)})
			}
		}
		for id := range had {
			if !now[id] {
				changes = append(changes, change{"label", name(id), ""})
			}
		}
		if err := record(ctx, q, a, w.ID, changes); err != nil {
			return err
		}
		if err := q.ClearItemLabels(ctx, w.ID); err != nil {
			return err
		}
		for _, id := range labels {
			if err := q.AddItemLabel(ctx, workitemsdb.AddItemLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, WorkItemID: w.ID, LabelID: id}); err != nil {
				return err
			}
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": w.ID, "actor_id": a.UserID, "labels": labels})
	}()
	if err != nil {
		return nil, err
	}
	if labels == nil {
		labels = []uuid.UUID{}
	}
	return labels, nil
}

// maxLabelDelta bounds one side of a label delta, so a client cannot replay a whole
// project worth of labels in one call.
const maxLabelDelta = 50

// dedupeLabels collapses repeated ids, keeping the first occurrence of each.
func dedupeLabels(ids []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// DeltaItemLabels adds and removes labels of a work item without replaying the labels
// that stay. Every id, on both sides, must be a label of the item's project, checked
// before any write, so a bad id rejects the whole call. Adding a label already present
// and removing one that is not are no-ops. The item row is locked for the transaction
// (the same GetWorkItemForUpdate as Update), serializing concurrent deltas. It returns
// the resulting labels.
func (s *Service) DeltaItemLabels(ctx context.Context, a tenant.Actor, projectRef string, seq int32, add, remove []uuid.UUID) ([]uuid.UUID, error) {
	if len(add) > maxLabelDelta || len(remove) > maxLabelDelta {
		f := map[string]string{}
		if len(add) > maxLabelDelta {
			f["add_label_ids"] = "at most 50 labels"
		}
		if len(remove) > maxLabelDelta {
			f["remove_label_ids"] = "at most 50 labels"
		}
		return nil, httpx.Validation("invalid labels", f)
	}
	add, remove = dedupeLabels(add), dedupeLabels(remove)
	if len(add) == 0 && len(remove) == 0 {
		return nil, httpx.Validation("invalid labels", map[string]string{
			"add_label_ids":    "at least one label to add or remove",
			"remove_label_ids": "at least one label to add or remove",
		})
	}
	inAdd := make(map[uuid.UUID]bool, len(add))
	for _, id := range add {
		inAdd[id] = true
	}
	for _, id := range remove {
		if inAdd[id] {
			return nil, httpx.Validation("invalid labels", map[string]string{
				"add_label_ids":    "a label cannot be both added and removed",
				"remove_label_ids": "a label cannot be both added and removed",
			})
		}
	}
	var result []uuid.UUID
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		ref, w, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		names := map[uuid.UUID]string{}
		check := func(ids []uuid.UUID, field string) error {
			for _, id := range ids {
				l, err := q.GetLabel(ctx, workitemsdb.GetLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id})
				if errors.Is(err, pgx.ErrNoRows) {
					return httpx.Validation("invalid labels", map[string]string{field: "not a label of this project"})
				} else if err != nil {
					return err
				}
				names[id] = l.Name
			}
			return nil
		}
		if err := check(add, "add_label_ids"); err != nil {
			return err
		}
		if err := check(remove, "remove_label_ids"); err != nil {
			return err
		}
		before, err := q.ListItemLabels(ctx, workitemsdb.ListItemLabelsParams{WorkspaceID: a.WorkspaceID, Column2: []uuid.UUID{w.ID}})
		if err != nil {
			return err
		}
		had := map[uuid.UUID]bool{}
		var beforeIDs []uuid.UUID
		for _, r := range before {
			had[r.LabelID] = true
			beforeIDs = append(beforeIDs, r.LabelID)
		}
		var changes []change
		var toAdd, toRemove []uuid.UUID
		for _, id := range add {
			if !had[id] {
				toAdd = append(toAdd, id)
				changes = append(changes, change{"label", "", names[id]})
			}
		}
		removeSet := map[uuid.UUID]bool{}
		for _, id := range remove {
			removeSet[id] = true
			if had[id] {
				toRemove = append(toRemove, id)
				changes = append(changes, change{"label", names[id], ""})
			}
		}
		result = []uuid.UUID{}
		for _, id := range beforeIDs {
			if !removeSet[id] {
				result = append(result, id)
			}
		}
		result = append(result, toAdd...)
		if len(changes) == 0 {
			return nil // a no-op delta writes and records nothing
		}
		if err := record(ctx, q, a, w.ID, changes); err != nil {
			return err
		}
		for _, id := range toAdd {
			if err := q.AddItemLabel(ctx, workitemsdb.AddItemLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, WorkItemID: w.ID, LabelID: id}); err != nil {
				return err
			}
		}
		for _, id := range toRemove {
			if err := q.RemoveItemLabel(ctx, workitemsdb.RemoveItemLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, WorkItemID: w.ID, LabelID: id}); err != nil {
				return err
			}
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": w.ID, "actor_id": a.UserID, "labels": result})
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		result = []uuid.UUID{}
	}
	return result, nil
}

// ItemLabels lists the label ids of a work item.
func (s *Service) ItemLabels(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]uuid.UUID, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ListItemLabels(ctx, workitemsdb.ListItemLabelsParams{WorkspaceID: a.WorkspaceID, Column2: []uuid.UUID{w.ID}})
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.LabelID)
	}
	return out, nil
}

// ---- comments ----

// Comment is the API shape of a comment.
type Comment struct {
	ID        uuid.UUID  `json:"id"`
	AuthorID  uuid.UUID  `json:"author_id"`
	Body      string     `json:"body"`
	CreatedAt time.Time  `json:"created_at"`
	EditedAt  *time.Time `json:"edited_at"`
	Reactions []Reaction `json:"reactions"`
}

func toComment(c workitemsdb.Comment) Comment {
	var edited *time.Time
	if c.EditedAt.Valid {
		t := c.EditedAt.Time
		edited = &t
	}
	return Comment{c.ID, c.AuthorID, c.Body, c.CreatedAt, edited, []Reaction{}}
}

func validBody(b string) (string, error) {
	b = strings.TrimSpace(b)
	if b == "" || len(b) > 20000 {
		return "", httpx.Validation("invalid comment", map[string]string{"body": "required, at most 20000 characters"})
	}
	return b, nil
}

// AddComment posts a comment. It needs comment access, so a commenter guest may comment but not edit.
func (s *Service) AddComment(ctx context.Context, a tenant.Actor, projectRef string, seq int32, body string) (Comment, error) {
	body, err := validBody(body)
	if err != nil {
		return Comment{}, err
	}
	var out Comment
	var removed []string
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.Comment)
		if err != nil {
			return err
		}
		c, err := workitemsdb.New(tx).InsertComment(ctx, workitemsdb.InsertCommentParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, AuthorID: a.UserID, Body: body})
		if err != nil {
			return err
		}
		out = toComment(c)
		if err := follow(ctx, workitemsdb.New(tx), a.WorkspaceID, w.ID, a.UserID); err != nil {
			return err
		}
		texts, err := s.itemTexts(ctx, tx, a, w.ID, w.Description)
		if err != nil {
			return err
		}
		if removed, err = s.reconcileItemFiles(ctx, tx, a, w.ID, texts); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "comment.created", map[string]any{"comment_id": c.ID, "work_item_id": w.ID, "actor_id": a.UserID})
	})
	if err == nil {
		s.deleteObjects(ctx, removed)
	}
	return out, err
}

// ListComments returns the comments of a work item, oldest first.
func (s *Service) ListComments(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]Comment, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ListComments(ctx, workitemsdb.ListCommentsParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, c := range rows {
		ids = append(ids, c.ID)
	}
	rs, err := commentReactions(ctx, workitemsdb.New(s.Pool), a, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Comment, 0, len(rows))
	for _, c := range rows {
		k := toComment(c)
		if r := rs[c.ID]; r != nil {
			k.Reactions = r
		}
		out = append(out, k)
	}
	return out, nil
}

// changeComment edits or deletes a comment. Only its author may edit it; its
// author or a project admin may delete it.
func (s *Service) changeComment(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID, body *string) (Comment, error) {
	var out Comment
	var removed []string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.Comment)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		c, err := q.GetComment(ctx, workitemsdb.GetCommentParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		if body != nil {
			if c.AuthorID != a.UserID {
				return httpx.Forbidden("only the author can edit a comment")
			}
			ec, err := q.EditComment(ctx, workitemsdb.EditCommentParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id, Body: *body})
			if err != nil {
				return err
			}
			out = toComment(ec)
			texts, err := s.itemTexts(ctx, tx, a, w.ID, w.Description)
			if err != nil {
				return err
			}
			if removed, err = s.reconcileItemFiles(ctx, tx, a, w.ID, texts); err != nil {
				return err
			}
			return s.emit(ctx, tx, a.WorkspaceID, "comment.updated", map[string]any{"comment_id": id, "work_item_id": w.ID, "actor_id": a.UserID})
		}
		if c.AuthorID != a.UserID {
			if _, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Admin); err != nil {
				return httpx.Forbidden("only the author or a project admin can delete a comment")
			}
		}
		if err := q.DeleteComment(ctx, workitemsdb.DeleteCommentParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id}); err != nil {
			return err
		}
		texts, err := s.itemTexts(ctx, tx, a, w.ID, w.Description)
		if err != nil {
			return err
		}
		if removed, err = s.reconcileItemFiles(ctx, tx, a, w.ID, texts); err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "comment.deleted", map[string]any{"comment_id": id, "work_item_id": w.ID, "actor_id": a.UserID})
	})
	if err == nil {
		s.deleteObjects(ctx, removed)
	}
	return out, err
}

// EditComment changes a comment's text.
func (s *Service) EditComment(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID, body string) (Comment, error) {
	body, err := validBody(body)
	if err != nil {
		return Comment{}, err
	}
	return s.changeComment(ctx, a, projectRef, seq, id, &body)
}

// DeleteComment removes a comment.
func (s *Service) DeleteComment(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) error {
	_, err := s.changeComment(ctx, a, projectRef, seq, id, nil)
	return err
}

// ---- relations ----

// Relation is a link from one work item to another, seen from the first item.
type Relation struct {
	Type       string `json:"type"` // blocks, blocked_by, relates_to, duplicates, duplicated_by
	Identifier string `json:"identifier"`
	Title      string `json:"title"`
}

// ParseKey splits "ALUR-12" into the project code and the sequence.
func ParseKey(key string) (string, int32, bool) {
	i := strings.LastIndexByte(key, '-')
	if i < 1 {
		return "", 0, false
	}
	n, err := strconv.ParseInt(key[i+1:], 10, 32)
	if err != nil || n < 1 {
		return "", 0, false
	}
	return key[:i], int32(n), true
}

// AddRelation links an item to another one. blocked_by is stored as the
// inverse "blocks". There is one relation per pair, a self link is refused, and
// the target must be visible to the actor.
func (s *Service) AddRelation(ctx context.Context, a tenant.Actor, projectRef string, seq int32, targetKey, kind string) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		return s.AddRelationTx(ctx, tx, a, projectRef, seq, targetKey, kind)
	})
}

// AddRelationTx is AddRelation inside a transaction of the caller's. A pair that is related already is a conflict, and
// poisons the caller's transaction unless it is run in a savepoint.
func (s *Service) AddRelationTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef string, seq int32, targetKey, kind string) error {
	switch kind {
	case "blocks", "blocked_by", "relates_to", "duplicates":
	default:
		return httpx.Validation("invalid relation", map[string]string{"type": "blocks, blocked_by, relates_to or duplicates"})
	}
	code, tseq, ok := ParseKey(targetKey)
	if !ok {
		return httpx.Validation("invalid relation", map[string]string{"target": "use an identifier such as ALUR-12"})
	}
	return func() error {
		_, src, err := s.item(ctx, tx, a, projectRef, seq, tenant.Edit)
		if err != nil {
			return err
		}
		_, dst, err := s.item(ctx, tx, a, code, tseq, tenant.View)
		if err != nil {
			if e, isErr := err.(*httpx.Error); isErr && e.Status == 404 {
				return httpx.Validation("invalid relation", map[string]string{"target": "no such work item"})
			}
			return err
		}
		if src.ID == dst.ID {
			return httpx.Validation("invalid relation", map[string]string{"target": "an item cannot relate to itself"})
		}
		from, to, rel := src.ID, dst.ID, kind
		if kind == "blocked_by" {
			from, to, rel = dst.ID, src.ID, "blocks"
		}
		err = workitemsdb.New(tx).InsertRelation(ctx, workitemsdb.InsertRelationParams{WorkspaceID: a.WorkspaceID, WorkItemID: from, RelatedID: to, Relation: rel, CreatedBy: a.UserID})
		if isUnique(err) {
			return httpx.Conflict("these items are already related", map[string]string{"target": "already related"})
		}
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": src.ID, "actor_id": a.UserID, "relation": kind})
	}()
}

// RemoveRelation deletes the relation between two items, whichever direction it was stored in.
func (s *Service) RemoveRelation(ctx context.Context, a tenant.Actor, projectRef string, seq int32, targetKey string) error {
	code, tseq, ok := ParseKey(targetKey)
	if !ok {
		return httpx.NotFound()
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, src, err := s.item(ctx, tx, a, projectRef, seq, tenant.Edit)
		if err != nil {
			return err
		}
		_, dst, err := s.item(ctx, tx, a, code, tseq, tenant.View)
		if err != nil {
			return err
		}
		n, err := workitemsdb.New(tx).DeleteRelation(ctx, workitemsdb.DeleteRelationParams{WorkspaceID: a.WorkspaceID, WorkItemID: src.ID, RelatedID: dst.ID})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		return nil
	})
}

// ListRelations returns the relations of an item as seen from it. Related items
// in projects the actor cannot see are left out.
func (s *Service) ListRelations(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]Relation, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ListRelations(ctx, workitemsdb.ListRelationsParams{Item: w.ID, WorkspaceID: a.WorkspaceID})
	if err != nil {
		return nil, err
	}
	out := []Relation{}
	for _, r := range rows {
		if _, err := s.Projects.Authorize(ctx, s.Pool, a, r.RelatedProjectID.String(), tenant.View); err != nil {
			continue
		}
		typ := r.Relation
		if r.WorkItemID != w.ID { // stored from the other item's side
			switch r.Relation {
			case "blocks":
				typ = "blocked_by"
			case "duplicates":
				typ = "duplicated_by"
			}
		}
		out = append(out, Relation{typ, r.RelatedProject + "-" + itoa(r.RelatedSequence), r.RelatedTitle})
	}
	return out, nil
}

// UpdateLabel renames or recolours a label. It needs edit access.
func (s *Service) UpdateLabel(ctx context.Context, a tenant.Actor, projectRef string, id uuid.UUID, name, color *string) (Label, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.Edit)
	if err != nil {
		return Label{}, err
	}
	p := workitemsdb.UpdateLabelParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID, ID: id}
	nm, cl := "", ""
	if name != nil {
		nm = *name
	}
	if color != nil {
		cl = *color
	}
	if name != nil || color != nil {
		checkName := nm
		if name == nil {
			checkName = "x"
		}
		if _, err := validLabel(checkName, cl); err != nil {
			return Label{}, err
		}
	}
	if name != nil {
		t := strings.TrimSpace(nm)
		p.Name = pgtype.Text{String: t, Valid: true}
	}
	if color != nil {
		p.Color = pgtype.Text{String: cl, Valid: true}
	}
	l, err := workitemsdb.New(s.Pool).UpdateLabel(ctx, p)
	if errors.Is(err, pgx.ErrNoRows) {
		return Label{}, httpx.NotFound()
	}
	if isUnique(err) {
		return Label{}, httpx.Conflict("a label with this name exists", map[string]string{"name": "taken"})
	}
	return toLabel(l), err
}

// Resolve finds a work item by its identifier, such as ALUR-12 (an old identifier after a move works too), or by
// its id, after checking that the actor may perform act on the project it lives in now. An item the actor may
// not see looks like one that does not exist, whichever way it was named.
func (s *Service) Resolve(ctx context.Context, a tenant.Actor, key string, act tenant.Action) (WorkItem, error) {
	ref, w, err := s.resolve(ctx, a, key, act)
	if err != nil {
		return WorkItem{}, err
	}
	return out(w, ref.Identifier, nil), nil
}

// resolve is Resolve down to the project and the row.
func (s *Service) resolve(ctx context.Context, a tenant.Actor, key string, act tenant.Action) (projects.Ref, workitemsdb.WorkItem, error) {
	key = strings.TrimSpace(key)
	if id, err := uuid.Parse(key); err == nil {
		w, err := workitemsdb.New(s.Pool).GetWorkItemByID(ctx, workitemsdb.GetWorkItemByIDParams{WorkspaceID: a.WorkspaceID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return projects.Ref{}, w, httpx.NotFound()
		}
		if err != nil {
			return projects.Ref{}, w, err
		}
		ref, err := s.Projects.Authorize(ctx, s.Pool, a, w.ProjectID.String(), act)
		return ref, w, err
	}
	code, seq, ok := ParseKey(key)
	if !ok {
		return projects.Ref{}, workitemsdb.WorkItem{}, httpx.Validation("invalid work item", map[string]string{"work_item": "use an identifier such as ALUR-12, or a work item id"})
	}
	return s.locate(ctx, s.Pool, a, code, seq, act, false)
}
