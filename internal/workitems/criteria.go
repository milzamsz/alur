package workitems

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// MaxCriteria is the most acceptance criteria one work item keeps.
const MaxCriteria = 50

// Criterion is one line of the acceptance criteria of a work item. They tell when the item is done; nothing about the
// item's state depends on them.
type Criterion struct {
	ID        uuid.UUID  `json:"id"`
	Text      string     `json:"text"`
	Position  int32      `json:"position"`
	Done      bool       `json:"done"`
	DoneBy    *uuid.UUID `json:"done_by"`
	DoneAt    *time.Time `json:"done_at"`
	CreatedAt time.Time  `json:"created_at"`
}

func toCriterion(c workitemsdb.WorkItemCriterium) Criterion {
	o := Criterion{ID: c.ID, Text: c.Text, Position: c.Position, Done: c.Done, CreatedAt: c.CreatedAt}
	if c.DoneBy.Valid {
		u := c.DoneBy.UUID
		o.DoneBy = &u
	}
	if c.DoneAt.Valid {
		t := c.DoneAt.Time
		o.DoneAt = &t
	}
	return o
}

func criteriaOf(rows []workitemsdb.WorkItemCriterium) []Criterion {
	out := make([]Criterion, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCriterion(r))
	}
	return out
}

// criterionText trims a criterion and checks its length.
func criterionText(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if n := utf8.RuneCountInString(v); n == 0 || n > 500 {
		return "", httpx.Validation("invalid criterion", map[string]string{field: "required, at most 500 characters"})
	}
	return v, nil
}

// critCount is the progress of the acceptance criteria of one work item.
type critCount struct{ total, done int32 }

// criteriaCounts counts, for all the given work items at once, their criteria and how many are done. Only items in the
// given projects (the ones the caller may see) are counted; an item without criteria is absent.
func (s *Service) criteriaCounts(ctx context.Context, ws uuid.UUID, projectIDs, itemIDs []uuid.UUID) (map[uuid.UUID]critCount, error) {
	out := map[uuid.UUID]critCount{}
	if len(itemIDs) == 0 || len(projectIDs) == 0 {
		return out, nil
	}
	rows, err := workitemsdb.New(s.Pool).CountCriteriaByItems(ctx, workitemsdb.CountCriteriaByItemsParams{WorkspaceID: ws, ProjectIds: projectIDs, ItemIds: itemIDs})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.WorkItemID] = critCount{r.Total, r.Done}
	}
	return out, nil
}

func (s *Service) criteriaChanged(ctx context.Context, tx pgx.Tx, a tenant.Actor, item uuid.UUID) error {
	return s.emit(ctx, tx, a.WorkspaceID, "work_item.updated", map[string]any{"work_item_id": item, "actor_id": a.UserID, "criteria": true})
}

// ListCriteria returns the acceptance criteria of a work item in order.
func (s *Service) ListCriteria(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]Criterion, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return nil, err
	}
	return s.criteriaFor(ctx, workitemsdb.New(s.Pool), a.WorkspaceID, w.ID)
}

func (s *Service) criteriaFor(ctx context.Context, q *workitemsdb.Queries, ws, item uuid.UUID) ([]Criterion, error) {
	rows, err := q.ListCriteria(ctx, workitemsdb.ListCriteriaParams{WorkspaceID: ws, WorkItemID: item})
	if err != nil {
		return nil, err
	}
	return criteriaOf(rows), nil
}

// insertCriteria appends criteria to an item, at most MaxCriteria in all. texts are already checked.
func insertCriteria(ctx context.Context, q *workitemsdb.Queries, a tenant.Actor, item uuid.UUID, texts []string) ([]Criterion, error) {
	n, err := q.CountCriteriaOf(ctx, workitemsdb.CountCriteriaOfParams{WorkspaceID: a.WorkspaceID, WorkItemID: item})
	if err != nil {
		return nil, err
	}
	if int(n)+len(texts) > MaxCriteria {
		return nil, httpx.Validation("too many criteria", map[string]string{"text": "at most 50 acceptance criteria on one work item"})
	}
	out := make([]Criterion, 0, len(texts))
	for _, t := range texts {
		c, err := q.InsertCriterion(ctx, workitemsdb.InsertCriterionParams{ID: uuid.New(), WorkspaceID: a.WorkspaceID, WorkItemID: item, Text: t, CreatedBy: a.UserID})
		if err != nil {
			return nil, err
		}
		out = append(out, toCriterion(c))
	}
	return out, nil
}

// CheckCriteria trims and validates a list of criteria texts.
func CheckCriteria(field string, texts []string) ([]string, error) {
	if len(texts) > MaxCriteria {
		return nil, httpx.Validation("too many criteria", map[string]string{field: "at most 50 acceptance criteria on one work item"})
	}
	out := make([]string, 0, len(texts))
	for _, t := range texts {
		v, err := criterionText(field, t)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// AddCriteria appends criteria to a work item. It needs edit access to the item.
func (s *Service) AddCriteria(ctx context.Context, a tenant.Actor, projectRef string, seq int32, texts []string) ([]Criterion, error) {
	texts, err := CheckCriteria("text", texts)
	if err != nil {
		return nil, err
	}
	var out []Criterion
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) (err error) {
		out, err = s.AddCriteriaTx(ctx, tx, a, projectRef, seq, texts)
		return err
	})
	return out, err
}

// AddCriteriaTx is AddCriteria inside a transaction of the caller's; texts are already checked with CheckCriteria.
func (s *Service) AddCriteriaTx(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef string, seq int32, texts []string) ([]Criterion, error) {
	var out []Criterion
	err := func() error {
		_, w, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		if out, err = insertCriteria(ctx, workitemsdb.New(tx), a, w.ID, texts); err != nil {
			return err
		}
		if len(out) == 0 {
			return nil
		}
		return s.criteriaChanged(ctx, tx, a, w.ID)
	}()
	return out, err
}

// CriterionChange is what a criterion is changed with; a nil field stays.
type CriterionChange struct {
	Text *string `json:"text"`
	Done *bool   `json:"done"`
}

// UpdateCriterion changes the text of a criterion or checks and unchecks it. Checking records who and when; unchecking
// clears both. Checking a criterion that is checked already changes nothing. It needs edit access to the item.
func (s *Service) UpdateCriterion(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID, in CriterionChange) (Criterion, error) {
	p := workitemsdb.UpdateCriterionParams{WorkspaceID: a.WorkspaceID, ID: id, Actor: a.UserID}
	if in.Text != nil {
		t, err := criterionText("text", *in.Text)
		if err != nil {
			return Criterion{}, err
		}
		p.Text = pgtype.Text{String: t, Valid: true}
	}
	var out Criterion
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		cur, err := q.GetCriterionForUpdate(ctx, workitemsdb.GetCriterionForUpdateParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id})
		if isNoRows(err) {
			return httpx.NotFound()
		}
		if err != nil {
			return err
		}
		p.WorkItemID = w.ID
		toggled := in.Done != nil && *in.Done != cur.Done
		if toggled {
			p.Done = pgtype.Bool{Bool: *in.Done, Valid: true}
		}
		if !toggled && !p.Text.Valid {
			out = toCriterion(cur)
			return nil
		}
		c, err := q.UpdateCriterion(ctx, p)
		if err != nil {
			return err
		}
		out = toCriterion(c)
		if toggled {
			old, nw := "", c.Text
			if !c.Done {
				old, nw = c.Text, ""
			}
			if err := record(ctx, q, a, w.ID, []change{{"criterion", old, nw}}); err != nil {
				return err
			}
		}
		return s.criteriaChanged(ctx, tx, a, w.ID)
	})
	return out, err
}

// DeleteCriterion removes a criterion. It needs edit access to the item.
func (s *Service) DeleteCriterion(ctx context.Context, a tenant.Actor, projectRef string, seq int32, id uuid.UUID) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		n, err := workitemsdb.New(tx).DeleteCriterion(ctx, workitemsdb.DeleteCriterionParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound()
		}
		return s.criteriaChanged(ctx, tx, a, w.ID)
	})
}

// ReorderCriteria sets the order of the criteria. ids has to be exactly the current set, each once.
func (s *Service) ReorderCriteria(ctx context.Context, a tenant.Actor, projectRef string, seq int32, ids []uuid.UUID) ([]Criterion, error) {
	var out []Criterion
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.locate(ctx, tx, a, projectRef, seq, tenant.Edit, true)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		cur, err := s.criteriaFor(ctx, q, a.WorkspaceID, w.ID)
		if err != nil {
			return err
		}
		have := make(map[uuid.UUID]bool, len(cur))
		for _, c := range cur {
			have[c.ID] = true
		}
		seen := make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			if !have[id] || seen[id] {
				return httpx.Validation("invalid order", map[string]string{"ids": "must list every criterion of the item exactly once"})
			}
			seen[id] = true
		}
		if len(ids) != len(cur) {
			return httpx.Validation("invalid order", map[string]string{"ids": "must list every criterion of the item exactly once"})
		}
		for i, id := range ids {
			if err := q.SetCriterionPosition(ctx, workitemsdb.SetCriterionPositionParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: id, Position: int32(i)}); err != nil {
				return err
			}
		}
		if out, err = s.criteriaFor(ctx, q, a.WorkspaceID, w.ID); err != nil {
			return err
		}
		return s.criteriaChanged(ctx, tx, a, w.ID)
	})
	return out, err
}

// MountCriteria registers the acceptance criteria routes of work items.
func (s *Service) MountCriteria(r chi.Router) {
	actor := func(r *http.Request) tenant.Actor { return tenant.ActorFrom(r.Context()) }
	base := "/projects/{ref}/work-items/{seq}/criteria"
	crit := func(r *http.Request) (uuid.UUID, error) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			return id, httpx.NotFound()
		}
		return id, nil
	}
	r.Get(base, httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		l, err := s.ListCriteria(r.Context(), actor(r), chi.URLParam(r, "ref"), seq)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Post(base, httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			Text string `json:"text"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		l, err := s.AddCriteria(r.Context(), actor(r), chi.URLParam(r, "ref"), seq, []string{in.Text})
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusCreated, l[0])
		return nil
	}))
	// Registered before /{id} so that "order" is not read as an id.
	r.Put(base+"/order", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		var in struct {
			IDs []string `json:"ids"`
		}
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		ids := make([]uuid.UUID, 0, len(in.IDs))
		for _, v := range in.IDs {
			id, perr := uuid.Parse(v)
			if perr != nil {
				return httpx.Validation("invalid order", map[string]string{"ids": "must list every criterion of the item exactly once"})
			}
			ids = append(ids, id)
		}
		l, err := s.ReorderCriteria(r.Context(), actor(r), chi.URLParam(r, "ref"), seq, ids)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": l})
		return nil
	}))
	r.Patch(base+"/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		id, err := crit(r)
		if err != nil {
			return err
		}
		var in CriterionChange
		if err := httpx.Decode(r, &in); err != nil {
			return err
		}
		c, err := s.UpdateCriterion(r.Context(), actor(r), chi.URLParam(r, "ref"), seq, id, in)
		if err != nil {
			return err
		}
		httpx.WriteJSON(w, http.StatusOK, c)
		return nil
	}))
	r.Delete(base+"/{id}", httpx.Wrap(func(w http.ResponseWriter, r *http.Request) error {
		seq, err := seqParam(r)
		if err != nil {
			return err
		}
		id, err := crit(r)
		if err != nil {
			return err
		}
		if err := s.DeleteCriterion(r.Context(), actor(r), chi.URLParam(r, "ref"), seq, id); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))
}
