-- Starter schema for sqlc code generation.
-- Keep this file in sync with pkg/schema/migrations/*.up.sql.

CREATE TABLE IF NOT EXISTS realm_origins (
    origin VARCHAR(255) PRIMARY KEY,
    realm VARCHAR(255) NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ck_realm_origins_origin_format CHECK (
        origin = lower(btrim(origin))
        AND origin ~ '^https?://[^/?#@[:space:]]+$'
        AND origin !~ '^http://.+:80$'
        AND origin !~ '^https://.+:443$'
    ),
    CONSTRAINT ck_realm_origins_realm_nonempty CHECK (btrim(realm) <> '')
);

CREATE INDEX IF NOT EXISTS ix_realm_origins_active_realm
    ON realm_origins (realm)
    WHERE is_active = TRUE;

CREATE TABLE IF NOT EXISTS aws_workspaces (
    realm VARCHAR(255) PRIMARY KEY,
    external_id VARCHAR(64) NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ck_aws_workspaces_realm_nonempty CHECK (btrim(realm) <> '')
);

CREATE TABLE IF NOT EXISTS aws_connections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    realm VARCHAR(255) NOT NULL REFERENCES aws_workspaces (realm) ON DELETE CASCADE,
    kind VARCHAR(16) NOT NULL,
    root_account_id VARCHAR(12) NOT NULL,
    coverage JSONB,
    check_started_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ck_aws_connections_kind CHECK (kind IN ('single', 'organization')),
    CONSTRAINT ck_aws_connections_root_account_id CHECK (root_account_id ~ '^[0-9]{12}$'),
    CONSTRAINT uq_aws_connections_realm_root_account_id UNIQUE (realm, root_account_id)
);

CREATE TABLE IF NOT EXISTS aws_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    realm VARCHAR(255) NOT NULL,
    connection_id UUID NOT NULL REFERENCES aws_connections (id) ON DELETE CASCADE,
    account_id VARCHAR(12) NOT NULL,
    account_name VARCHAR(255),
    org_status VARCHAR(32),
    check_status VARCHAR(16) NOT NULL DEFAULT 'pending',
    coverage JSONB,
    last_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ck_aws_accounts_account_id CHECK (account_id ~ '^[0-9]{12}$'),
    CONSTRAINT ck_aws_accounts_check_status CHECK (check_status IN ('pending', 'checking', 'done', 'failed')),
    CONSTRAINT uq_aws_accounts_realm_account_id UNIQUE (realm, account_id)
);

CREATE INDEX IF NOT EXISTS ix_aws_accounts_connection_id
    ON aws_accounts (connection_id);
