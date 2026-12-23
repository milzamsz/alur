package mcp

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"alur.work/v2/internal/knowledge"
	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/tenant"
	"alur.work/v2/internal/workitems"
)

func pageID(a args) (uuid.UUID, error) {
	id, err := uuid.Parse(a.str("page_id"))
	if err != nil {
		return id, httpx.Validation("invalid page", map[string]string{"page_id": "not a page id; use list_pages"})
	}
	return id, nil
}

// RegisterPages adds the page tools.
func RegisterPages(s *Server, d Deps) {
	s.Register("list_pages", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		items, err := d.Knowledge.List(ctx, a, args(c.Args).str("project"))
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%d pages.", len(items)), map[string]any{"items": items}, nil
	})
	s.Register("get_page", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := pageID(args(c.Args))
		if err != nil {
			return "", nil, err
		}
		p, err := d.Knowledge.Get(ctx, a, id)
		if err != nil {
			return "", nil, err
		}
		return "Page " + p.Title + ".", p, nil
	})
	// save_page has no base version in the v1 contract, so a save replaces the text
	// as v1 did. The previous text stays in the page history and can be restored.
	// With work_item the page is also linked to that work item, checked before anything is written.
	s.Register("save_page", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		var item workitems.Located
		linking := in.str("work_item") != ""
		if linking {
			if item, err = d.WorkItems.Locate(ctx, a, in.str("work_item"), tenant.Edit); err != nil {
				return "", nil, err
			}
		}
		if in.str("page_id") == "" {
			if linking && in.str("project") != "" {
				pr, err := d.Projects.Authorize(ctx, d.Pool, a, in.str("project"), tenant.View)
				if err != nil {
					return "", nil, err
				}
				if pr.ID != item.ProjectID {
					return "", nil, httpx.Validation("invalid page", map[string]string{"project": "a page linked to a work item belongs to the item's project or to the wiki (leave project empty)"})
				}
			}
			p, err := d.Knowledge.Create(ctx, a, in.str("project"), in.str("title"), in.str("content"), nil)
			if err != nil {
				return "", nil, err
			}
			if !linking {
				return "Created page " + p.Title + ".", p, nil
			}
			if _, err := d.WorkItems.LinkPage(ctx, a, item.Project, item.Sequence, p.ID); err != nil {
				return "", nil, err
			}
			return "Created page " + p.Title + " and linked it to " + fmt.Sprintf("%s-%d", item.Project, item.Sequence) + ".", linkedPage{p, fmt.Sprintf("%s-%d", item.Project, item.Sequence)}, nil
		}
		if in.str("project") != "" {
			return "", nil, httpx.Validation("invalid page", map[string]string{"project": "only for a new page; a page cannot change project"})
		}
		id, err := pageID(in)
		if err != nil {
			return "", nil, err
		}
		cur, err := d.Knowledge.Get(ctx, a, id)
		if err != nil {
			return "", nil, err
		}
		if linking { // link first: it refuses a page of another project before the text is touched
			if _, err := d.WorkItems.LinkPage(ctx, a, item.Project, item.Sequence, id); err != nil {
				return "", nil, err
			}
		}
		ch := knowledge.Change{BaseVersion: cur.Version, Title: in.optional("title"), Content: in.optional("content")}
		p, err := d.Knowledge.Update(ctx, a, id, ch)
		if err != nil {
			return "", nil, err
		}
		if linking {
			return "Saved page " + p.Title + " and linked it to " + fmt.Sprintf("%s-%d", item.Project, item.Sequence) + ".", linkedPage{p, fmt.Sprintf("%s-%d", item.Project, item.Sequence)}, nil
		}
		return "Saved page " + p.Title + ".", p, nil
	})

	s.Register("link_page", func(ctx context.Context, c Call) (string, any, error) {
		a, id, item, err := d.pageAndItem(ctx, c, tenant.Edit)
		if err != nil {
			return "", nil, err
		}
		l, err := d.WorkItems.LinkPage(ctx, a, item.Project, item.Sequence, id)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Linked page %s to %s-%d.", l.Title, item.Project, item.Sequence), l, nil
	})
	s.Register("unlink_page", func(ctx context.Context, c Call) (string, any, error) {
		a, id, item, err := d.pageAndItem(ctx, c, tenant.Edit)
		if err != nil {
			return "", nil, err
		}
		if err := d.WorkItems.UnlinkPage(ctx, a, item.Project, item.Sequence, id); err != nil {
			return "", nil, err
		}
		key := fmt.Sprintf("%s-%d", item.Project, item.Sequence)
		return "Unlinked the page from " + key + "; the page itself is untouched.", map[string]any{"unlinked": true, "work_item": key, "page_id": id}, nil
	})
	s.Register("list_work_item_pages", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		item, err := d.WorkItems.Locate(ctx, a, args(c.Args).str("work_item"), tenant.View)
		if err != nil {
			return "", nil, err
		}
		l, err := d.WorkItems.ListPages(ctx, a, item.Project, item.Sequence)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%d pages linked to %s-%d.", len(l), item.Project, item.Sequence), map[string]any{"items": l}, nil
	})
	s.Register("list_page_backlinks", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, err := pageID(args(c.Args))
		if err != nil {
			return "", nil, err
		}
		l, err := d.WorkItems.PageBacklinks(ctx, a, id)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("%d work items link to this page.", len(l)), map[string]any{"items": l}, nil
	})
}

// linkedPage is the result of save_page when it also linked the page to a work item.
type linkedPage struct {
	knowledge.Page
	WorkItem string `json:"work_item"`
}

// pageAndItem reads page_id and work_item of link_page and unlink_page.
func (d Deps) pageAndItem(ctx context.Context, c Call, act tenant.Action) (tenant.Actor, uuid.UUID, workitems.Located, error) {
	a, err := d.actor(ctx, c)
	if err != nil {
		return a, uuid.Nil, workitems.Located{}, err
	}
	in := args(c.Args)
	id, err := pageID(in)
	if err != nil {
		return a, id, workitems.Located{}, err
	}
	item, err := d.WorkItems.Locate(ctx, a, in.str("work_item"), act)
	return a, id, item, err
}
