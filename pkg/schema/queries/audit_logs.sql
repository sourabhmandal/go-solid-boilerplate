-- name: CreateAuditLog :one
INSERT INTO audit_logs (
    actor_id,
    actor_email,
    action,
    resource_type,
    resource_id,
    metadata
) VALUES (
    $1, $2, $3, $4, $5, $6
)
RETURNING id, actor_id, actor_email, action, resource_type, resource_id, metadata, created_at;

-- name: ListAuditLogs :many
SELECT id, actor_id, actor_email, action, resource_type, resource_id, metadata, created_at
FROM audit_logs
WHERE ($1::text = '' OR actor_id = $1)
  AND ($2::text = '' OR resource_type = $2)
ORDER BY created_at DESC
LIMIT $3 OFFSET $4;

-- name: CountAuditLogs :one
SELECT count(*)
FROM audit_logs
WHERE ($1::text = '' OR actor_id = $1)
  AND ($2::text = '' OR resource_type = $2);
