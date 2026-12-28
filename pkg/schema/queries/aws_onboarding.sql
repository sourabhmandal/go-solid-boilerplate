-- name: EnsureAWSWorkspace :one
INSERT INTO aws_workspaces (realm, external_id)
VALUES ($1, $2)
ON CONFLICT (realm) DO UPDATE
    SET updated_at = aws_workspaces.updated_at
RETURNING
    realm,
    external_id;

-- name: GetAWSWorkspace :one
SELECT
    aw.realm,
    aw.external_id,
    aw.created_at,
    aw.updated_at
FROM aws_workspaces AS aw
WHERE aw.realm = $1;

-- name: IsAWSAccountIDTaken :one
SELECT (
    EXISTS (
        SELECT 1
        FROM aws_accounts AS aa
        WHERE aa.realm = $1
          AND aa.account_id = $2
    )
    OR EXISTS (
        SELECT 1
        FROM aws_connections AS ac
        WHERE ac.realm = $1
          AND ac.root_account_id = $2
    )
) AS taken;

-- name: CreateAWSConnection :one
INSERT INTO aws_connections (realm, kind, root_account_id)
VALUES ($1, $2, $3)
RETURNING
    id,
    realm,
    kind,
    root_account_id,
    coverage,
    check_started_at,
    created_at,
    updated_at;

-- name: GetAWSConnection :one
SELECT
    ac.id,
    ac.realm,
    ac.kind,
    ac.root_account_id,
    ac.coverage,
    ac.check_started_at,
    ac.created_at,
    ac.updated_at
FROM aws_connections AS ac
WHERE ac.realm = $1
  AND ac.id = $2;

-- name: ListAWSConnections :many
SELECT
    ac.id,
    ac.realm,
    ac.kind,
    ac.root_account_id,
    ac.coverage,
    ac.check_started_at,
    ac.created_at,
    ac.updated_at
FROM aws_connections AS ac
WHERE ac.realm = $1
ORDER BY ac.created_at ASC;

-- name: ListAWSAccounts :many
SELECT
    aa.id,
    aa.realm,
    aa.connection_id,
    aa.account_id,
    aa.account_name,
    aa.org_status,
    aa.check_status,
    aa.coverage,
    aa.last_checked_at,
    aa.created_at,
    aa.updated_at
FROM aws_accounts AS aa
WHERE aa.realm = $1
ORDER BY aa.account_name ASC NULLS LAST, aa.account_id ASC;

-- name: ListAWSAccountsByConnection :many
SELECT
    aa.id,
    aa.realm,
    aa.connection_id,
    aa.account_id,
    aa.account_name,
    aa.org_status,
    aa.check_status,
    aa.coverage,
    aa.last_checked_at,
    aa.created_at,
    aa.updated_at
FROM aws_accounts AS aa
WHERE aa.connection_id = $1
ORDER BY aa.account_name ASC NULLS LAST, aa.account_id ASC;

-- name: GetAWSAccountByAccountID :one
SELECT
    aa.id,
    aa.realm,
    aa.connection_id,
    aa.account_id,
    aa.account_name,
    aa.org_status,
    aa.check_status,
    aa.coverage,
    aa.last_checked_at,
    aa.created_at,
    aa.updated_at
FROM aws_accounts AS aa
WHERE aa.realm = $1
  AND aa.account_id = $2;

-- name: UpsertAWSAccount :exec
INSERT INTO aws_accounts (
    realm,
    connection_id,
    account_id,
    account_name,
    org_status
)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (realm, account_id) DO UPDATE
    SET account_name = EXCLUDED.account_name,
        org_status = EXCLUDED.org_status,
        updated_at = now()
    WHERE aws_accounts.connection_id = EXCLUDED.connection_id;

-- name: DeleteAWSAccountsNotListed :exec
DELETE FROM aws_accounts AS aa
WHERE aa.connection_id = $1
  AND NOT (aa.account_id = ANY(sqlc.arg(account_ids)::text[]));

-- name: ClaimAWSConnections :many
UPDATE aws_connections AS ac
SET check_started_at = now(),
    updated_at = now()
WHERE ac.realm = $1
  AND ac.id = ANY(sqlc.arg(connection_ids)::uuid[])
  AND (
      ac.check_started_at IS NULL
      OR ac.check_started_at < now() - INTERVAL '15 minutes'
  )
RETURNING ac.id, ac.check_started_at;

-- name: ReleaseAWSConnection :exec
UPDATE aws_connections AS ac
SET check_started_at = NULL,
    updated_at = now()
WHERE ac.id = $1
  AND ac.check_started_at = $2;

-- name: MarkAWSAccountsChecking :exec
UPDATE aws_accounts AS aa
SET check_status = 'checking',
    updated_at = now()
WHERE aa.connection_id = $1
  AND (
      sqlc.arg(account_id)::text = ''
      OR aa.account_id = sqlc.arg(account_id)::text
  );

-- name: SaveAWSAccountResult :exec
UPDATE aws_accounts AS aa
SET check_status = $2,
    coverage = $3,
    last_checked_at = now(),
    updated_at = now()
WHERE aa.id = $1;

-- name: SaveAWSConnectionCoverage :exec
UPDATE aws_connections AS ac
SET coverage = $2,
    updated_at = now()
WHERE ac.id = $1;

-- name: DeleteAWSConnection :one
DELETE FROM aws_connections AS ac
WHERE ac.realm = $1
  AND ac.id = $2
RETURNING ac.id;
