-- ---------------------------------------------------------------------------
-- Item 370.18: add-ons installed from a versioned manifest.
-- engines/addons.go.
--
--   * AddonInstall: the request to install, upgrade or roll back an add-on.
--     One admin sends it, another approves it in Approvals (dual control);
--     only then is the add-on's API key and webhook made or changed. The
--     approval rule (any value -> Admin) is put in place by the first
--     request.
--   * addons: one row per installed add-on - its manifest, state (Pending,
--     Active, Paused, Revoked, Rejected) and the key and webhook it runs on.
--   * addon_versions: every version that was applied, for the history,
--     rollback and export.
--   * api_credentials.paused_at: a paused add-on's key is refused until it
--     is resumed. NULL for every existing key, so nothing changes for them.
--
-- Additive and idempotent; every tenant schema.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, module_key, document_type) VALUES
('AddonInstall', 'Core', 'core', 'Transaction')
ON CONFLICT (name) DO NOTHING;

DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    IF to_regclass(format('%I.api_credentials', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format('ALTER TABLE %I.api_credentials ADD COLUMN IF NOT EXISTS paused_at TIMESTAMP', schema_rec.schema_name);
    END IF;
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %1$I.addons (
          id VARCHAR(64) PRIMARY KEY,
          name VARCHAR(120) NOT NULL,
          publisher VARCHAR(120) NOT NULL DEFAULT '',
          version VARCHAR(32) NOT NULL DEFAULT '',
          status VARCHAR(20) NOT NULL DEFAULT 'Pending',
          manifest JSONB NOT NULL DEFAULT '{}'::jsonb,
          credential_id VARCHAR(64),
          webhook_id VARCHAR(64),
          pending_request VARCHAR(64),
          installed_by VARCHAR(100) NOT NULL DEFAULT '',
          last_error TEXT NOT NULL DEFAULT '',
          created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
          updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)
    $sql$, schema_rec.schema_name);
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %1$I.addon_versions (
          id BIGSERIAL PRIMARY KEY,
          addon_id VARCHAR(64) NOT NULL,
          version VARCHAR(32) NOT NULL,
          manifest JSONB NOT NULL,
          request_id VARCHAR(64) NOT NULL DEFAULT '',
          requested_by VARCHAR(100) NOT NULL DEFAULT '',
          approved_by VARCHAR(100) NOT NULL DEFAULT '',
          applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)
    $sql$, schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS addon_versions_addon_idx ON %I.addon_versions (addon_id, id)', schema_rec.schema_name);
  END LOOP;
END
$mig$;
