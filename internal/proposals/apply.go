package proposals

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/knowledge"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/projects"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
)

// executor runs the selected operations in the transaction it is given. It never commits or rolls back: that is the
// caller's, so every operation, and the proposal's own row, stand or fall together.
type executor struct {
	s       *Service
	ctx     context.Context
	tx      pgx.Tx
	a       tenant.Actor
	proj    projects.Ref
	refItem map[string]string    // ref of a create_work_item -> its identifier
	refPage map[string]uuid.UUID // ref of a create_page -> its id
	res     *Result
}

func (e *executor) run(plan Plan, selected map[string]bool) error {
	if err := e.makeLabels(plan, selected); err != nil {
		return err
	}
	for _, op := range plan.Operations {
		if !selected[op.Ref] {
			continue
		}
		var ap Applied
		var err error
		switch op.Kind {
		case KindCreateItem:
			ap, err = e.createItem(op)
		case KindUpdateItem:
			ap, err = e.updateItem(op)
		case KindAddRelation:
			ap, err = e.addRelation(op)
		case KindLinkPage:
			ap, err = e.linkPage(op)
		case KindCreatePage:
			ap, err = e.createPage(op)
		case KindAddCriteria:
			ap, err = e.addCriteria(op)
		default:
			err = httpx.Validation("invalid proposal", map[string]string{"kind": op.Kind})
		}
		if err != nil {
			return opErr(op.Ref, err)
		}
		ap.Ref, ap.Kind = op.Ref, op.Kind
		e.res.Applied = append(e.res.Applied, ap)
	}
	return nil
}

// makeLabels creates the labels of new_labels that a selected operation adds and the project does not have yet.
func (e *executor) makeLabels(plan Plan, selected map[string]bool) error {
	if len(plan.NewLabels) == 0 {
		return nil
	}
	used := map[string]bool{}
	for _, op := range plan.Operations {
		if !selected[op.Ref] {
			continue
		}
		for _, l := range append(append([]string{}, op.Labels...), op.AddLabels...) {
			used[strings.ToLower(strings.TrimSpace(l))] = true
		}
	}
	known, err := e.s.Items.ListLabelsTx(e.ctx, e.tx, e.a, e.proj.Identifier)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, l := range known {
		have[strings.ToLower(l.Name)] = true
	}
	for _, nl := range plan.NewLabels {
		k := strings.ToLower(nl.Name)
		if !used[k] || have[k] {
			continue
		}
		if _, err := e.s.Items.CreateLabelTx(e.ctx, e.tx, e.a, e.proj.Identifier, nl.Name, nl.Color); err != nil {
			return opErr("new_labels", err)
		}
		e.res.LabelsCreated = append(e.res.LabelsCreated, nl.Name)
	}
	return nil
}

// target gives the identifier of an item target: the identifier itself, or the one a create operation just made.
func (e *executor) key(t *Target) string {
	if t.Ref != "" {
		return e.refItem[t.Ref]
	}
	return t.Key
}

// live checks that an existing work item is still there and not archived; an item created by this proposal is.
func (e *executor) live(t *Target) error {
	if t.Ref != "" {
		return nil
	}
	snap, err := e.s.Items.SnapshotTx(e.ctx, e.tx, e.a, t.Key, false)
	if err != nil {
		if isRefusal(err) {
			return staleErr(nil, t.Key+" is gone, or you can no longer change it")
		}
		return err
	}
	if snap.Archived {
		return staleErr(nil, t.Key+" was archived after the proposal was made")
	}
	return nil
}

func seqOf(key string) (int32, error) {
	_, seq, ok := workitems.ParseKey(key)
	if !ok {
		return 0, httpx.Validation("invalid work item", map[string]string{"work_item": key})
	}
	return seq, nil
}

// labelIDs turns names (or ids) into the ids of the project's labels, on the transaction, so labels it just made count.
func (e *executor) labelIDs(names []string) ([]uuid.UUID, error) {
	known, err := e.s.Items.ListLabelsTx(e.ctx, e.tx, e.a, e.proj.Identifier)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, 0, len(names))
	seen := map[uuid.UUID]bool{}
	for _, n := range names {
		n = strings.TrimSpace(n)
		found := false
		for _, l := range known {
			if strings.EqualFold(l.Name, n) || l.ID.String() == strings.ToLower(n) {
				found = true
				if !seen[l.ID] {
					seen[l.ID] = true
					out = append(out, l.ID)
				}
				break
			}
		}
		if !found {
			return nil, httpx.Validation("invalid labels", map[string]string{"labels": fmt.Sprintf("no such label in this project: %q", n)})
		}
	}
	return out, nil
}

func (e *executor) createItem(op Op) (Applied, error) {
	if op.Parent != nil {
		if err := e.live(op.Parent); err != nil {
			return Applied{}, err
		}
	}
	ci := workitems.CreateInput{Title: str(op.Title), Description: str(op.Description), Priority: str(op.Priority), Criteria: op.Criteria}
	if op.Parent != nil {
		seq, err := seqOf(e.key(op.Parent))
		if err != nil {
			return Applied{}, err
		}
		ci.ParentSeq = &seq
	}
	if op.Type != nil {
		types, err := e.s.Items.ListTypes(e.ctx, e.a, e.proj.Identifier)
		if err != nil {
			return Applied{}, err
		}
		for _, t := range types {
			if strings.EqualFold(t.Name, strings.TrimSpace(*op.Type)) || t.ID.String() == strings.ToLower(strings.TrimSpace(*op.Type)) {
				id := t.ID
				ci.TypeID = &id
			}
		}
		if ci.TypeID == nil {
			return Applied{}, httpx.Validation("invalid work item", map[string]string{"type": "no such work item type in this project"})
		}
	}
	w, err := e.s.Items.CreateTx(e.ctx, e.tx, e.a, e.proj.Identifier, ci)
	if err != nil {
		return Applied{}, err
	}
	if len(op.Labels) > 0 {
		ids, err := e.labelIDs(op.Labels)
		if err != nil {
			return Applied{}, err
		}
		if _, err := e.s.Items.SetItemLabelsTx(e.ctx, e.tx, e.a, e.proj.Identifier, w.Sequence, ids); err != nil {
			return Applied{}, err
		}
	}
	e.refItem[op.Ref] = w.Identifier
	return Applied{Identifier: w.Identifier}, nil
}

func (e *executor) updateItem(op Op) (Applied, error) {
	snap, err := e.s.Items.SnapshotTx(e.ctx, e.tx, e.a, op.Target.Key, true)
	if err != nil {
		return Applied{}, err
	}
	var in workitems.UpdateInput
	in.Title, in.Description, in.Priority = op.Title, op.Description, op.Priority
	if op.State != nil {
		states, err := e.s.Projects.ListStates(e.ctx, e.a, e.proj.Identifier)
		if err != nil {
			return Applied{}, err
		}
		for _, st := range states {
			if strings.EqualFold(st.Name, strings.TrimSpace(*op.State)) || st.ID.String() == strings.ToLower(strings.TrimSpace(*op.State)) {
				id := st.ID
				in.StateID = &id
			}
		}
		if in.StateID == nil {
			return Applied{}, httpx.Validation("invalid work item", map[string]string{"state": "no such state in this project"})
		}
	}
	if in.Title != nil || in.Description != nil || in.Priority != nil || in.StateID != nil {
		if _, err := e.s.Items.UpdateTx(e.ctx, e.tx, e.a, e.proj.Identifier, snap.Sequence, in); err != nil {
			return Applied{}, err
		}
	}
	if len(op.AddLabels) > 0 || len(op.RemoveLabels) > 0 {
		cur, err := e.s.Items.ItemLabelIDsTx(e.ctx, e.tx, e.a, snap.ID)
		if err != nil {
			return Applied{}, err
		}
		add, err := e.labelIDs(op.AddLabels)
		if err != nil {
			return Applied{}, err
		}
		drop, err := e.labelIDs(op.RemoveLabels)
		if err != nil {
			return Applied{}, err
		}
		gone := map[uuid.UUID]bool{}
		for _, id := range drop {
			gone[id] = true
		}
		final, seen := []uuid.UUID{}, map[uuid.UUID]bool{}
		for _, id := range append(cur, add...) {
			if !gone[id] && !seen[id] {
				seen[id] = true
				final = append(final, id)
			}
		}
		if _, err := e.s.Items.SetItemLabelsTx(e.ctx, e.tx, e.a, e.proj.Identifier, snap.Sequence, final); err != nil {
			return Applied{}, err
		}
	}
	return Applied{Identifier: snap.Identifier}, nil
}

func (e *executor) addRelation(op Op) (Applied, error) {
	for _, t := range []*Target{op.From, op.To} {
		if err := e.live(t); err != nil {
			return Applied{}, err
		}
	}
	from := e.key(op.From)
	seq, err := seqOf(from)
	if err != nil {
		return Applied{}, err
	}
	// A pair that is related already is not an error here, but the insert that finds it would poison the
	// transaction: run it in a savepoint, and roll that back alone.
	sp, err := e.tx.Begin(e.ctx)
	if err != nil {
		return Applied{}, err
	}
	err = e.s.Items.AddRelationTx(e.ctx, sp, e.a, e.proj.Identifier, seq, e.key(op.To), op.Relation)
	var he *httpx.Error
	if errors.As(err, &he) && he.Status == 409 {
		_ = sp.Rollback(e.ctx)
		return Applied{Identifier: from, Note: "already related"}, nil
	}
	if err != nil {
		_ = sp.Rollback(e.ctx)
		return Applied{}, err
	}
	if err := sp.Commit(e.ctx); err != nil {
		return Applied{}, err
	}
	return Applied{Identifier: from}, nil
}

func (e *executor) pageOf(t *Target) (uuid.UUID, error) {
	if t.Ref != "" {
		return e.refPage[t.Ref], nil
	}
	return uuid.Parse(t.Key)
}

func (e *executor) linkPage(op Op) (Applied, error) {
	if err := e.live(op.WorkItem); err != nil {
		return Applied{}, err
	}
	page, err := e.pageOf(op.PageID)
	if err != nil {
		return Applied{}, httpx.Validation("invalid page", map[string]string{"page_id": "not a page id"})
	}
	seq, err := seqOf(e.key(op.WorkItem))
	if err != nil {
		return Applied{}, err
	}
	if _, err := e.s.Items.LinkPageTx(e.ctx, e.tx, e.a, e.proj.Identifier, seq, page); err != nil {
		return Applied{}, err
	}
	return Applied{Identifier: e.key(op.WorkItem), PageID: page.String()}, nil
}

func (e *executor) createPage(op Op) (Applied, error) {
	if op.WorkItem != nil {
		if err := e.live(op.WorkItem); err != nil {
			return Applied{}, err
		}
	}
	var pg knowledge.Page
	pg, err := e.s.Pages.CreateTx(e.ctx, e.tx, e.a, e.proj.Identifier, str(op.Title), str(op.Content), nil)
	if err != nil {
		return Applied{}, err
	}
	e.refPage[op.Ref] = pg.ID
	ap := Applied{PageID: pg.ID.String()}
	if op.WorkItem != nil {
		seq, err := seqOf(e.key(op.WorkItem))
		if err != nil {
			return Applied{}, err
		}
		if _, err := e.s.Items.LinkPageTx(e.ctx, e.tx, e.a, e.proj.Identifier, seq, pg.ID); err != nil {
			return Applied{}, err
		}
		ap.Identifier = e.key(op.WorkItem)
	}
	return ap, nil
}

func (e *executor) addCriteria(op Op) (Applied, error) {
	if err := e.live(op.WorkItem); err != nil {
		return Applied{}, err
	}
	seq, err := seqOf(e.key(op.WorkItem))
	if err != nil {
		return Applied{}, err
	}
	texts, err := workitems.CheckCriteria("items", op.Items)
	if err != nil {
		return Applied{}, err
	}
	if _, err := e.s.Items.AddCriteriaTx(e.ctx, e.tx, e.a, e.proj.Identifier, seq, texts); err != nil {
		return Applied{}, err
	}
	return Applied{Identifier: e.key(op.WorkItem)}, nil
}
