-- Initial migration: realm_origins mapping table for multi-realm origin resolution (read-only from the Go application).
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
