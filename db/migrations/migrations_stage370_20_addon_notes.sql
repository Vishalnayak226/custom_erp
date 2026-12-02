-- ---------------------------------------------------------------------------
-- Item 370.20: an add-on's note on a record, the first one a packaging
-- inspection on a goods receipt. engines/addons_notes.go.
--
--   * addon_notes: one row per add-on per record. The add-on writes it with
--     its own key (PUT /api/public/v1/addon-notes/{doctype}/{id}); writing it
--     again changes the same row, so a replayed event never makes a second
--     note. The record's screen shows it under the add-on's placement title
--     while the add-on is active or paused. A revoked add-on's notes are kept
--     for its export and are no longer shown.
--
-- Additive and idempotent; every tenant schema.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %1$I.addon_notes (
          addon_id VARCHAR(64) NOT NULL,
          doctype VARCHAR(64) NOT NULL,
          record_id VARCHAR(64) NOT NULL,
          status VARCHAR(20) NOT NULL,
          summary VARCHAR(200) NOT NULL DEFAULT '',
          url VARCHAR(500) NOT NULL DEFAULT '',
          event_id VARCHAR(64) NOT NULL DEFAULT '',
          credential_id VARCHAR(64) NOT NULL DEFAULT '',
          created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
          updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
          PRIMARY KEY (addon_id, doctype, record_id))
    $sql$, schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS addon_notes_record_idx ON %I.addon_notes (doctype, record_id)', schema_rec.schema_name);
  END LOOP;
END
$mig$;
