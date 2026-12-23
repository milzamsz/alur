package workitems

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"alur.work/v2/internal/platform/db"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems/workitemsdb"
)

// ReactionNames are the reactions a person can leave; the screen shows them as emoji.
var ReactionNames = map[string]bool{"thumbs_up": true, "thumbs_down": true, "smile": true, "tada": true, "confused": true, "heart": true, "rocket": true, "eyes": true}

// Reaction is how many people left one reaction, and whether the caller is one of them.
type Reaction struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
	Mine  bool   `json:"mine"`
}

func validReaction(name string) error {
	if !ReactionNames[name] {
		return httpx.Validation("invalid reaction", map[string]string{"emoji": "thumbs_up, thumbs_down, smile, tada, confused, heart, rocket or eyes"})
	}
	return nil
}

// ItemReactions lists the reactions on a work item, in the order they first appeared.
func (s *Service) ItemReactions(ctx context.Context, a tenant.Actor, projectRef string, seq int32) ([]Reaction, error) {
	_, w, err := s.item(ctx, s.Pool, a, projectRef, seq, tenant.View)
	if err != nil {
		return nil, err
	}
	rows, err := workitemsdb.New(s.Pool).ItemReactions(ctx, workitemsdb.ItemReactionsParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, UserID: a.UserID})
	if err != nil {
		return nil, err
	}
	out := make([]Reaction, 0, len(rows))
	for _, r := range rows {
		out = append(out, Reaction{r.Emoji, int(r.N), r.Mine})
	}
	return out, nil
}

// React adds or removes the caller's reaction on a work item, or on one of its comments when commentID is set.
// Anyone who may comment may react. Doing it twice is the same as doing it once.
func (s *Service) React(ctx context.Context, a tenant.Actor, projectRef string, seq int32, commentID *uuid.UUID, name string, on bool) error {
	if err := validReaction(name); err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, w, err := s.item(ctx, tx, a, projectRef, seq, tenant.Comment)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		if commentID == nil {
			if on {
				return q.AddItemReaction(ctx, workitemsdb.AddItemReactionParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, UserID: a.UserID, Emoji: name})
			}
			return q.RemoveItemReaction(ctx, workitemsdb.RemoveItemReactionParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, UserID: a.UserID, Emoji: name})
		}
		if _, err := q.GetComment(ctx, workitemsdb.GetCommentParams{WorkspaceID: a.WorkspaceID, WorkItemID: w.ID, ID: *commentID}); err != nil {
			if err == pgx.ErrNoRows {
				return httpx.NotFound()
			}
			return err
		}
		if on {
			return q.AddCommentReaction(ctx, workitemsdb.AddCommentReactionParams{WorkspaceID: a.WorkspaceID, CommentID: *commentID, UserID: a.UserID, Emoji: name})
		}
		return q.RemoveCommentReaction(ctx, workitemsdb.RemoveCommentReactionParams{WorkspaceID: a.WorkspaceID, CommentID: *commentID, UserID: a.UserID, Emoji: name})
	})
}

// commentReactions groups the reactions of several comments by comment.
func commentReactions(ctx context.Context, q *workitemsdb.Queries, a tenant.Actor, ids []uuid.UUID) (map[uuid.UUID][]Reaction, error) {
	out := map[uuid.UUID][]Reaction{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.CommentReactions(ctx, workitemsdb.CommentReactionsParams{WorkspaceID: a.WorkspaceID, CommentIds: ids, UserID: a.UserID})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.CommentID] = append(out[r.CommentID], Reaction{r.Emoji, int(r.N), r.Mine})
	}
	return out, nil
}
