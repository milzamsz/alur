-- name: InsertCustomer :one
INSERT INTO customers (id, workspace_id, name, domain, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING *;

-- name: ListCustomers :many
SELECT * FROM customers WHERE workspace_id = $1 ORDER BY lower(name);

-- name: GetCustomer :one
SELECT * FROM customers WHERE workspace_id = $1 AND id = $2;

-- name: ModuleProject :one
SELECT project_id, name FROM modules WHERE workspace_id = $1 AND id = $2;

-- name: InsertRequest :one
INSERT INTO customer_requests (id, workspace_id, customer_id, work_item_id, module_id, body, source, important, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING *;

-- name: ListRequests :many
-- Requests on what the person may see: owners and admins see all, a project role grants access, members see public
-- projects, guests only what they were given. The optional filters narrow further.
SELECT r.id, r.customer_id, c.name AS customer_name, r.work_item_id, p.identifier AS project_identifier, w.sequence,
       r.module_id, mo.name AS module_name, r.body, r.source, r.important, r.created_at
FROM customer_requests r
JOIN customers c ON c.workspace_id = r.workspace_id AND c.id = r.customer_id
LEFT JOIN work_items w ON w.workspace_id = r.workspace_id AND w.id = r.work_item_id
LEFT JOIN modules mo ON mo.workspace_id = r.workspace_id AND mo.id = r.module_id
JOIN projects p ON p.workspace_id = r.workspace_id AND p.id = coalesce(w.project_id, mo.project_id)
LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = @user_id
WHERE r.workspace_id = @workspace_id AND p.archived_at IS NULL
  AND (@role::text IN ('owner', 'admin') OR pm.user_id IS NOT NULL OR (@role::text = 'member' AND p.visibility = 'public'))
  AND (sqlc.narg('customer')::uuid IS NULL OR r.customer_id = sqlc.narg('customer')::uuid)
  AND (sqlc.narg('work_item')::uuid IS NULL OR r.work_item_id = sqlc.narg('work_item')::uuid)
  AND (sqlc.narg('module')::uuid IS NULL OR r.module_id = sqlc.narg('module')::uuid)
  AND (NOT @only_important::boolean OR r.important)
ORDER BY r.created_at DESC, r.id DESC
LIMIT 200;
