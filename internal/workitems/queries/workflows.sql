-- name: WorkflowOn :one
SELECT EXISTS (SELECT 1 FROM project_workflows WHERE workspace_id = $1 AND project_id = $2)::boolean AS on;

-- name: ListWorkflowRules :many
SELECT from_state_id, to_state_id, admins_only FROM workflow_rules WHERE project_id = $1 ORDER BY from_state_id, to_state_id;

-- name: WorkflowRule :one
SELECT admins_only FROM workflow_rules WHERE project_id = $1 AND from_state_id = $2 AND to_state_id = $3;

-- name: DeleteWorkflow :exec
DELETE FROM project_workflows WHERE workspace_id = $1 AND project_id = $2;

-- name: InsertWorkflow :exec
INSERT INTO project_workflows (project_id, workspace_id) VALUES ($1, $2);

-- name: InsertWorkflowRule :exec
INSERT INTO workflow_rules (project_id, from_state_id, to_state_id, admins_only) VALUES ($1, $2, $3, $4);

-- name: StatesOfProject :many
SELECT id FROM states WHERE workspace_id = $1 AND project_id = $2;
