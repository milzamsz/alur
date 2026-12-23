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

const maxRules = 400

// WorkflowRule allows moving from one state to another.
type WorkflowRule struct {
	From       uuid.UUID `json:"from_state_id"`
	To         uuid.UUID `json:"to_state_id"`
	AdminsOnly bool      `json:"admins_only"`
}

// Workflow is a project's limits on moving work items between states.
type Workflow struct {
	Enabled bool           `json:"enabled"`
	Rules   []WorkflowRule `json:"rules"`
}

// GetWorkflow returns the project's workflow. Anyone who can see the project may read it.
func (s *Service) GetWorkflow(ctx context.Context, a tenant.Actor, projectRef string) (Workflow, error) {
	ref, err := s.Projects.Authorize(ctx, s.Pool, a, projectRef, tenant.View)
	if err != nil {
		return Workflow{}, err
	}
	return readWorkflow(ctx, workitemsdb.New(s.Pool), a.WorkspaceID, ref.ID)
}

func readWorkflow(ctx context.Context, q *workitemsdb.Queries, ws, project uuid.UUID) (Workflow, error) {
	out := Workflow{Rules: []WorkflowRule{}}
	on, err := q.WorkflowOn(ctx, workitemsdb.WorkflowOnParams{WorkspaceID: ws, ProjectID: project})
	if err != nil || !on {
		return out, err
	}
	out.Enabled = true
	rows, err := q.ListWorkflowRules(ctx, project)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Rules = append(out.Rules, WorkflowRule{r.FromStateID, r.ToStateID, r.AdminsOnly})
	}
	return out, nil
}

// SetWorkflow replaces the project's workflow. Only a project admin may. Turning it off leaves states free again.
func (s *Service) SetWorkflow(ctx context.Context, a tenant.Actor, projectRef string, in Workflow) (Workflow, error) {
	if len(in.Rules) > maxRules {
		return Workflow{}, httpx.Validation("invalid workflow", map[string]string{"rules": "at most 400 rules"})
	}
	var out Workflow
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		ref, err := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Admin)
		if err != nil {
			return err
		}
		q := workitemsdb.New(tx)
		ids, err := q.StatesOfProject(ctx, workitemsdb.StatesOfProjectParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID})
		if err != nil {
			return err
		}
		mine := map[uuid.UUID]bool{}
		for _, id := range ids {
			mine[id] = true
		}
		seen := map[[2]uuid.UUID]bool{}
		for _, r := range in.Rules {
			if !mine[r.From] || !mine[r.To] || r.From == r.To || seen[[2]uuid.UUID{r.From, r.To}] {
				return httpx.Validation("invalid workflow", map[string]string{"rules": "each rule goes from one state of the project to another, once"})
			}
			seen[[2]uuid.UUID{r.From, r.To}] = true
		}
		if err := q.DeleteWorkflow(ctx, workitemsdb.DeleteWorkflowParams{WorkspaceID: a.WorkspaceID, ProjectID: ref.ID}); err != nil {
			return err
		}
		if in.Enabled {
			if err := q.InsertWorkflow(ctx, workitemsdb.InsertWorkflowParams{ProjectID: ref.ID, WorkspaceID: a.WorkspaceID}); err != nil {
				return err
			}
			for _, r := range in.Rules {
				if err := q.InsertWorkflowRule(ctx, workitemsdb.InsertWorkflowRuleParams{ProjectID: ref.ID, FromStateID: r.From, ToStateID: r.To, AdminsOnly: r.AdminsOnly}); err != nil {
					return err
				}
			}
		}
		out, err = readWorkflow(ctx, q, a.WorkspaceID, ref.ID)
		if err != nil {
			return err
		}
		return s.emit(ctx, tx, a.WorkspaceID, "project.updated", map[string]any{"project_id": ref.ID, "actor_id": a.UserID})
	})
	return out, err
}

// checkTransition refuses a change of state the project's workflow does not allow. A project admin may always move.
func (s *Service) checkTransition(ctx context.Context, tx pgx.Tx, a tenant.Actor, projectRef string, project, from, to uuid.UUID) error {
	q := workitemsdb.New(tx)
	on, err := q.WorkflowOn(ctx, workitemsdb.WorkflowOnParams{WorkspaceID: a.WorkspaceID, ProjectID: project})
	if err != nil || !on {
		return err
	}
	_, adminErr := s.Projects.Authorize(ctx, tx, a, projectRef, tenant.Admin)
	isAdmin := adminErr == nil
	if isAdmin {
		return nil
	}
	adminsOnly, err := q.WorkflowRule(ctx, workitemsdb.WorkflowRuleParams{ProjectID: project, FromStateID: from, ToStateID: to})
	if err == pgx.ErrNoRows {
		return httpx.Forbidden("the project's workflow does not allow this change of state")
	}
	if err != nil {
		return err
	}
	if adminsOnly {
		return httpx.Forbidden("only a project admin may make this change of state")
	}
	return nil
}
