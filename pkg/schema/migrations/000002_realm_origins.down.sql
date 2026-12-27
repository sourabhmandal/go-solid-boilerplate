DROP TRIGGER IF EXISTS trg_realm_origins_readonly_truncate ON realm_origins;
DROP TRIGGER IF EXISTS trg_realm_origins_readonly ON realm_origins;
DROP FUNCTION IF EXISTS prevent_realm_origins_mutation();
DROP INDEX IF EXISTS ix_realm_origins_active_realm;
DROP TABLE IF EXISTS realm_origins;
