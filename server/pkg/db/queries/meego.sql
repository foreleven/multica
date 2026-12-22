-- name: ListMeegoSpaceBindings :many
SELECT * FROM meego_space_binding
WHERE workspace_id = $1
ORDER BY created_at DESC;

-- name: ListEnabledMeegoSpaceBindings :many
SELECT * FROM meego_space_binding
WHERE enabled = true AND sync_mode <> 'manual'
ORDER BY last_synced_at ASC NULLS FIRST, created_at ASC;

-- name: GetMeegoSpaceBinding :one
SELECT * FROM meego_space_binding
WHERE id = $1 AND workspace_id = $2;

-- name: GetMeegoSpaceBindingByID :one
SELECT * FROM meego_space_binding
WHERE id = $1;

-- name: FindMeegoSpaceBindingBySpaceAndType :one
SELECT * FROM meego_space_binding
WHERE workspace_id = $1
  AND (meego_project_key = $2 OR LOWER(meego_simple_name) = LOWER($2))
  AND work_item_type_key = $3
LIMIT 1;

-- name: CreateMeegoSpaceBinding :one
INSERT INTO meego_space_binding (
    workspace_id,
    project_id,
    meego_project_key,
    meego_simple_name,
    meego_space_name,
    meego_web_url,
    work_item_type_key,
    work_item_type_name,
    mql_filter,
    sync_limit,
    poll_interval_seconds,
    enabled,
    sync_mode,
    project_mapping_mode,
    sync_comments_inbound,
    sync_comments_outbound,
    sync_status_outbound,
    status_mapping,
    field_mapping,
    created_by
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20
)
RETURNING *;

-- name: UpdateMeegoSpaceBinding :one
UPDATE meego_space_binding
SET
    project_id = $3,
    meego_simple_name = $4,
    meego_space_name = $5,
    meego_web_url = $6,
    work_item_type_name = $7,
    mql_filter = $8,
    sync_limit = $9,
    poll_interval_seconds = $10,
    enabled = $11,
    sync_mode = $12,
    project_mapping_mode = $13,
    sync_comments_inbound = $14,
    sync_comments_outbound = $15,
    sync_status_outbound = $16,
    status_mapping = $17,
    field_mapping = $18,
    updated_at = now()
WHERE id = $1 AND workspace_id = $2
RETURNING *;

-- name: UpdateMeegoSpaceBindingSyncState :one
UPDATE meego_space_binding
SET
    last_synced_at = now(),
    last_sync_status = $3,
    last_sync_error = $4,
    updated_at = now()
WHERE id = $1 AND workspace_id = $2
RETURNING *;

-- name: DeleteMeegoSpaceBinding :exec
DELETE FROM meego_space_binding
WHERE id = $1 AND workspace_id = $2;

-- name: GetMeegoIssueLinkByWorkItem :one
SELECT * FROM meego_issue_link
WHERE workspace_id = $1 AND meego_project_key = $2 AND meego_work_item_id = $3;

-- name: GetMeegoIssueLinkByIssue :one
SELECT * FROM meego_issue_link
WHERE workspace_id = $1 AND issue_id = $2;

-- name: ListActiveMeegoIssueLinksByBinding :many
SELECT l.*
FROM meego_issue_link l
JOIN issue i ON i.id = l.issue_id AND i.workspace_id = l.workspace_id
WHERE l.workspace_id = $1
  AND l.binding_id = $2
  AND i.status NOT IN ('done', 'cancelled')
ORDER BY l.last_synced_at ASC NULLS FIRST
LIMIT $3;

-- name: UpsertMeegoIssueLink :one
INSERT INTO meego_issue_link (
    workspace_id,
    binding_id,
    issue_id,
    meego_project_key,
    meego_work_item_type,
    meego_work_item_id,
    meego_web_url,
    meego_flow_mode,
    meego_status_key,
    meego_status_name,
    last_meego_updated_at,
    last_sync_hash,
    last_synced_at,
    last_sync_error
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, now(), $13
)
ON CONFLICT (workspace_id, meego_project_key, meego_work_item_id)
DO UPDATE SET
    binding_id = EXCLUDED.binding_id,
    meego_web_url = EXCLUDED.meego_web_url,
    meego_flow_mode = EXCLUDED.meego_flow_mode,
    meego_status_key = EXCLUDED.meego_status_key,
    meego_status_name = EXCLUDED.meego_status_name,
    last_meego_updated_at = EXCLUDED.last_meego_updated_at,
    last_sync_hash = EXCLUDED.last_sync_hash,
    last_synced_at = now(),
    last_sync_error = EXCLUDED.last_sync_error,
    updated_at = now()
RETURNING *;

-- name: UpdateMeegoIssueLinkSyncError :exec
UPDATE meego_issue_link
SET
    last_sync_error = $3,
    meego_status_name = COALESCE(NULLIF($4::text, ''), meego_status_name),
    last_synced_at = now(),
    updated_at = now()
WHERE workspace_id = $1 AND issue_id = $2;

-- name: DeleteMeegoIssueLinksByBinding :exec
DELETE FROM meego_issue_link
WHERE workspace_id = $1 AND binding_id = $2;

-- name: GetMeegoCommentLinkByMeegoID :one
SELECT * FROM meego_comment_link
WHERE workspace_id = $1 AND meego_work_item_id = $2 AND meego_comment_id = $3;

-- name: GetMeegoCommentLinkByCommentID :one
SELECT * FROM meego_comment_link
WHERE workspace_id = $1 AND comment_id = $2;

-- name: CreateMeegoCommentLink :one
INSERT INTO meego_comment_link (
    workspace_id,
    issue_id,
    comment_id,
    meego_work_item_id,
    meego_comment_id,
    direction
)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (workspace_id, meego_work_item_id, meego_comment_id) DO NOTHING
RETURNING *;

-- name: ListMeegoMemberMappings :many
SELECT * FROM meego_member_mapping
WHERE workspace_id = $1
ORDER BY updated_at DESC;

-- name: GetMeegoMemberMapping :one
SELECT * FROM meego_member_mapping
WHERE workspace_id = $1 AND user_id = $2;

-- name: UpsertMeegoMemberMapping :one
INSERT INTO meego_member_mapping (
    workspace_id,
    user_id,
    meego_user_key,
    meego_email,
    meego_name,
    source
)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (workspace_id, user_id)
DO UPDATE SET
    meego_user_key = EXCLUDED.meego_user_key,
    meego_email = EXCLUDED.meego_email,
    meego_name = EXCLUDED.meego_name,
    source = EXCLUDED.source,
    updated_at = now()
RETURNING *;

-- name: DeleteMeegoMemberMapping :exec
DELETE FROM meego_member_mapping
WHERE workspace_id = $1 AND user_id = $2;
