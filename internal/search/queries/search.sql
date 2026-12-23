-- Visibility used by all three: owners and admins see everything, a project role grants access,
-- members see public projects, guests see only what they were given. The text match is applied
-- together with it, never instead of it.
--
-- @tsq is a prefix tsquery built by the app from letters and digits only ("depl:* & plan:*"), so
-- it cannot carry operators. @pattern is an escaped ILIKE pattern.
--
-- Each query finds candidates in branches that can each use an index (the GIN document index, the
-- trigram index on the title, an exact key) and joins the visibility rules afterwards: an OR across
-- two tables would stop the planner from using either index. Ordering: title hits first, then
-- text-search rank, then recency.

-- name: Projects :many
WITH hit AS (
    SELECT d.id FROM search_documents d
    WHERE d.kind = 'project' AND d.workspace_id = @workspace_id AND d.doc @@ to_tsquery('simple', @tsq::text)
    UNION
    SELECT x.id FROM projects x
    WHERE x.workspace_id = @workspace_id AND (x.name ILIKE @pattern::text ESCAPE '\' OR x.identifier ILIKE @pattern::text ESCAPE '\')
)
SELECT p.id, p.identifier, p.name
FROM hit JOIN projects p ON p.id = hit.id
LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = @user_id
LEFT JOIN search_documents d ON d.kind = 'project' AND d.id = p.id
WHERE p.workspace_id = @workspace_id AND p.archived_at IS NULL
  AND (@role::text IN ('owner', 'admin') OR pm.user_id IS NOT NULL OR (@role::text = 'member' AND p.visibility = 'public'))
ORDER BY (p.name ILIKE @pattern::text ESCAPE '\') DESC, ts_rank_cd(d.doc, to_tsquery('simple', @tsq::text)) DESC NULLS LAST, p.name
LIMIT 10;

-- name: WorkItems :many
WITH hit AS (
    SELECT d.id FROM search_documents d
    WHERE d.kind = 'work_item' AND d.workspace_id = @workspace_id AND d.doc @@ to_tsquery('simple', @tsq::text)
    UNION
    SELECT x.id FROM work_items x
    WHERE x.workspace_id = @workspace_id AND x.title ILIKE @pattern::text ESCAPE '\'
    UNION
    -- a key such as ALUR-12 finds that item exactly
    SELECT k.id FROM work_items k JOIN projects kp ON kp.id = k.project_id
    WHERE @key_seq::int > 0 AND k.workspace_id = @workspace_id AND upper(kp.identifier) = upper(@key_project::text) AND k.sequence = @key_seq::int
)
SELECT w.id, p.id AS project_id, p.identifier, w.sequence, w.title
FROM hit JOIN work_items w ON w.id = hit.id
JOIN projects p ON p.id = w.project_id
LEFT JOIN project_members pm ON pm.project_id = p.id AND pm.user_id = @user_id
LEFT JOIN search_documents d ON d.kind = 'work_item' AND d.id = w.id
WHERE w.workspace_id = @workspace_id AND w.archived_at IS NULL AND p.archived_at IS NULL
  AND (@role::text IN ('owner', 'admin') OR pm.user_id IS NOT NULL OR (@role::text = 'member' AND p.visibility = 'public'))
ORDER BY (@key_seq::int > 0 AND upper(p.identifier) = upper(@key_project::text) AND w.sequence = @key_seq::int) DESC,
         (w.title ILIKE @pattern::text ESCAPE '\') DESC,
         ts_rank_cd(d.doc, to_tsquery('simple', @tsq::text)) DESC NULLS LAST,
         w.updated_at DESC
LIMIT 20;

-- name: Pages :many
WITH hit AS (
    SELECT d.id FROM search_documents d
    WHERE d.kind = 'page' AND d.workspace_id = @workspace_id AND d.doc @@ to_tsquery('simple', @tsq::text)
    UNION
    SELECT x.id FROM pages x
    WHERE x.workspace_id = @workspace_id AND x.title ILIKE @pattern::text ESCAPE '\'
)
SELECT g.id, g.project_id, g.title, p.identifier
FROM hit JOIN pages g ON g.id = hit.id
LEFT JOIN projects p ON p.id = g.project_id
LEFT JOIN project_members pm ON pm.project_id = g.project_id AND pm.user_id = @user_id
LEFT JOIN search_documents d ON d.kind = 'page' AND d.id = g.id
WHERE g.workspace_id = @workspace_id AND g.archived_at IS NULL AND page_allows(g.id, @user_id, false)
  AND (
        (g.project_id IS NULL AND @role::text <> 'guest')
     OR (g.project_id IS NOT NULL AND p.archived_at IS NULL
         AND (@role::text IN ('owner', 'admin') OR pm.user_id IS NOT NULL OR (@role::text = 'member' AND p.visibility = 'public')))
      )
ORDER BY (g.title ILIKE @pattern::text ESCAPE '\') DESC, ts_rank_cd(d.doc, to_tsquery('simple', @tsq::text)) DESC NULLS LAST, g.updated_at DESC
LIMIT 20;
