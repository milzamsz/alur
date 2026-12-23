-- name: AttentionItems :many
-- The open work items of one project that need a person's eye, in five groups, at most @per_group of each, with how many
-- items each group holds in all. Open means neither completed nor cancelled, not archived and not deleted. A blocker
-- counts only while it is open itself and lives in one of the projects the caller may see (@visible_project_ids). Every
-- statement is scoped by workspace and project; the groups are plain rules, not scores. Overdue lists the longest overdue first, stale the longest untouched first, the rest by
-- priority, then due date, then number.
WITH open_items AS (
  SELECT w.id, w.sequence, w.title, w.priority, w.due_date, w.updated_at, w.state_id, s.name AS state_name, s.state_group
  FROM work_items w
  JOIN states s ON s.workspace_id = w.workspace_id AND s.id = w.state_id
  WHERE w.workspace_id = @workspace_id AND w.project_id = @project_id
    AND w.deleted_at IS NULL AND w.archived_at IS NULL
    AND s.state_group IN ('backlog', 'unstarted', 'started')
), flagged AS (
  SELECT o.*,
    EXISTS (
      SELECT 1 FROM work_item_relations r
      JOIN work_items b ON b.workspace_id = r.workspace_id AND b.id = r.work_item_id
      JOIN states bs ON bs.workspace_id = b.workspace_id AND bs.id = b.state_id
      WHERE r.workspace_id = @workspace_id AND r.relation = 'blocks' AND r.related_id = o.id
        AND b.deleted_at IS NULL AND b.archived_at IS NULL AND bs.state_group IN ('backlog', 'unstarted', 'started')
        AND b.project_id = ANY(@visible_project_ids::uuid[])
    ) AS is_blocked,
    NOT EXISTS (SELECT 1 FROM work_item_assignees a WHERE a.work_item_id = o.id) AS no_assignee
  FROM open_items o
), grouped AS (
  SELECT 'blocked'::text AS grp, f.* FROM flagged f WHERE f.is_blocked
  UNION ALL
  SELECT 'urgent', f.* FROM flagged f WHERE f.priority IN ('urgent', 'high') AND NOT f.is_blocked
  UNION ALL
  SELECT 'overdue', f.* FROM flagged f WHERE f.due_date < CURRENT_DATE
  UNION ALL
  SELECT 'stale', f.* FROM flagged f WHERE f.state_group = 'started' AND f.updated_at < now() - interval '14 days'
  UNION ALL
  SELECT 'unassigned_started', f.* FROM flagged f WHERE f.state_group = 'started' AND f.no_assignee
), ranked AS (
  SELECT g.*,
    row_number() OVER (PARTITION BY g.grp ORDER BY
      (CASE WHEN g.grp = 'overdue' THEN g.due_date END),
      (CASE WHEN g.grp = 'stale' THEN g.updated_at END),
      (CASE g.priority WHEN 'urgent' THEN 0 WHEN 'high' THEN 1 WHEN 'medium' THEN 2 WHEN 'low' THEN 3 ELSE 4 END),
      g.due_date NULLS LAST, g.sequence) AS rn,
    count(*) OVER (PARTITION BY g.grp) AS group_total
  FROM grouped g
)
SELECT r.grp AS grp, r.group_total::int AS group_total, r.id, r.sequence, r.title, r.priority, r.due_date, r.updated_at,
       r.state_name, r.state_group
FROM ranked r
WHERE r.rn <= @per_group::int
ORDER BY r.grp, r.rn;

-- name: AttentionBlockers :many
-- The open blockers of the given work items (the ones with a "blocks" relation to them), only in projects the caller
-- may see. One row per pair, for all items at once.
SELECT r.related_id AS blocked_id, p.identifier AS project, b.sequence AS sequence
FROM work_item_relations r
JOIN work_items b ON b.workspace_id = r.workspace_id AND b.id = r.work_item_id
JOIN states bs ON bs.workspace_id = b.workspace_id AND bs.id = b.state_id
JOIN projects p ON p.id = b.project_id
WHERE r.workspace_id = @workspace_id AND r.relation = 'blocks' AND r.related_id = ANY(@item_ids::uuid[])
  AND b.deleted_at IS NULL AND b.archived_at IS NULL AND bs.state_group IN ('backlog', 'unstarted', 'started')
  AND b.project_id = ANY(@visible_project_ids::uuid[])
ORDER BY r.related_id, p.identifier, b.sequence;

-- name: BlockedItems :many
-- Which of the given work items have an open blocker, counting only blockers in projects the caller may see.
SELECT DISTINCT r.related_id AS work_item_id
FROM work_item_relations r
JOIN work_items b ON b.workspace_id = r.workspace_id AND b.id = r.work_item_id
JOIN states bs ON bs.workspace_id = b.workspace_id AND bs.id = b.state_id
WHERE r.workspace_id = @workspace_id AND r.relation = 'blocks' AND r.related_id = ANY(@item_ids::uuid[])
  AND b.deleted_at IS NULL AND b.archived_at IS NULL AND bs.state_group IN ('backlog', 'unstarted', 'started')
  AND b.project_id = ANY(@visible_project_ids::uuid[]);
