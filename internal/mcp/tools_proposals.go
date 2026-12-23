package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"alur.work/v2/internal/platform/httpx"
	"alur.work/v2/internal/proposals"
)

// RegisterProposals adds propose_plan and get_proposal. An agent proposes; a person applies in the app. Neither tool
// changes a work item, a page or anything else but the proposal itself.
func RegisterProposals(s *Server, d Deps) {
	s.Register("propose_plan", func(ctx context.Context, c Call) (string, any, error) {
		in := args(c.Args)
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		pi := proposals.ProposeInput{
			Project: in.str("project"), Title: in.str("title"), SourceIdea: in.str("source_idea"), Summary: in.str("summary"),
			Assumptions: in.strs("assumptions"), TokenID: c.Token.ID,
		}
		if raw, ok := c.Args["operations"]; ok {
			if err := json.Unmarshal(raw, &pi.Operations); err != nil {
				return "", nil, httpx.Validation("invalid proposal", map[string]string{"operations": "must be a list of objects"})
			}
		}
		if raw, ok := c.Args["new_labels"]; ok && in.has("new_labels") {
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&pi.NewLabels); err != nil {
				return "", nil, httpx.Validation("invalid proposal", map[string]string{"new_labels": "a list of {name, color?}"})
			}
		}
		p, err := d.Proposals.Propose(ctx, a, pi)
		if err != nil {
			return "", nil, err
		}
		url := d.Proposals.URL(a.Slug, p.ID)
		return fmt.Sprintf("Proposal %q stored with %d operations. Nothing has been changed. Ask the person to open %s to review and apply it.", p.Title, len(p.Operations), url),
			map[string]any{"proposal_id": p.ID, "url": url, "status": p.Status, "project": p.Project.Identifier, "title": p.Title, "preview": p.Operations}, nil
	})
	s.Register("get_proposal", func(ctx context.Context, c Call) (string, any, error) {
		a, err := d.actor(ctx, c)
		if err != nil {
			return "", nil, err
		}
		id, perr := uuid.Parse(args(c.Args).str("proposal_id"))
		if perr != nil {
			return "", nil, httpx.Validation("invalid proposal", map[string]string{"proposal_id": "not a proposal id"})
		}
		p, err := d.Proposals.Get(ctx, a, id)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("Proposal %q is %s.", p.Title, p.Status),
			map[string]any{"proposal_id": p.ID, "url": d.Proposals.URL(a.Slug, p.ID), "status": p.Status, "project": p.Project.Identifier, "title": p.Title,
				"decided_by": p.DecidedBy, "decided_at": p.DecidedAt, "preview": p.Operations, "result": p.Result}, nil
	})
}
