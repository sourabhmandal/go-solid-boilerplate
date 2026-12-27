-- Starter schema for sqlc code generation.
-- Keep this file in sync with pkg/schema/migrations/*.up.sql.

CREATE TABLE IF NOT EXISTS audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_id VARCHAR(255) NOT NULL,
    actor_email VARCHAR(320),
    action VARCHAR(100) NOT NULL,
    resource_type VARCHAR(100) NOT NULL,
    resource_id VARCHAR(255),
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS ix_audit_logs_actor_created ON audit_logs (actor_id, created_at DESC);
CREATE INDEX IF NOT EXISTS ix_audit_logs_resource ON audit_logs (resource_type, resource_id, created_at DESC);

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

CREATE OR REPLACE FUNCTION prevent_realm_origins_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF coalesce(current_setting('app.allow_realm_origins_write', TRUE), '') <> 'on' THEN
        RAISE EXCEPTION 'realm_origins is read-only; set LOCAL app.allow_realm_origins_write = ''on'' in an admin transaction to modify rows'
            USING ERRCODE = '25006';
    END IF;
    IF TG_OP = 'TRUNCATE' THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_realm_origins_readonly ON realm_origins;
CREATE TRIGGER trg_realm_origins_readonly
    BEFORE INSERT OR UPDATE OR DELETE ON realm_origins
    FOR EACH ROW
    EXECUTE FUNCTION prevent_realm_origins_mutation();

DROP TRIGGER IF EXISTS trg_realm_origins_readonly_truncate ON realm_origins;
CREATE TRIGGER trg_realm_origins_readonly_truncate
    BEFORE TRUNCATE ON realm_origins
    FOR EACH STATEMENT
    EXECUTE FUNCTION prevent_realm_origins_mutation();
