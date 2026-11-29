-- ---------------------------------------------------------------------------
-- 337.2-337.3 (ask 337): OMS manifests and shipping packages number from
-- their store's series instead of MAN-<random> and PKG-<random>:
--
--   MAN  Manifest           MAN/<store>/26/00001
--   PK   Shipping package   PK/<store>/26/000001
--
-- The year prints as 26 (START_YY), not 2627, so a 3-letter store still fits
-- the 16-character rule with room for a busy warehouse's packages: digits are
-- as many as fit in 16 at the org's longest store segment (Short Code, else
-- code), at least 3, at most 5 for MAN and 6 for PK (the 130.6 sizing).
-- A series the client already has (same doc_type, or one already using the
-- prefix) is never touched. Additive and idempotent, replayed into every
-- tenant schema; the 178.2 pattern. New clients copy tenant_default.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
  store_len INT;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN NOT EXISTS (
      SELECT 1 FROM information_schema.tables
      WHERE table_schema = schema_rec.schema_name AND table_name = 'prefix_configs');

    EXECUTE format('ALTER TABLE %I.prefix_configs ADD COLUMN IF NOT EXISTS year_format VARCHAR(12) NOT NULL DEFAULT ''''', schema_rec.schema_name);

    store_len := 2;
    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($q$
        SELECT COALESCE(MAX(length(COALESCE(NULLIF(TRIM(data->>'short_code'), ''), NULLIF(data->>'code', ''), id))), 2)
          FROM %I.documents WHERE doctype = 'Location' AND deleted_at IS NULL
      $q$, schema_rec.schema_name) INTO store_len;
    END IF;

    -- PREFIX / STORE / 26 / digits: three joiners and two year digits.
    EXECUTE format($sql$
      INSERT INTO %1$I.prefix_configs (doc_type, prefix, separator, padding_width, reset_frequency, active_status, include_store, year_format)
      SELECT 'MAN', 'MAN', '/', $1, 'ANNUAL', TRUE, TRUE, 'START_YY'
      WHERE NOT EXISTS (SELECT 1 FROM %1$I.prefix_configs WHERE doc_type = 'MAN' OR UPPER(prefix) = 'MAN')
    $sql$, schema_rec.schema_name) USING LEAST(5, GREATEST(3, 16 - 3 - store_len - 5));

    EXECUTE format($sql$
      INSERT INTO %1$I.prefix_configs (doc_type, prefix, separator, padding_width, reset_frequency, active_status, include_store, year_format)
      SELECT 'PK', 'PK', '/', $1, 'ANNUAL', TRUE, TRUE, 'START_YY'
      WHERE NOT EXISTS (SELECT 1 FROM %1$I.prefix_configs WHERE doc_type = 'PK' OR UPPER(prefix) = 'PK')
    $sql$, schema_rec.schema_name) USING LEAST(6, GREATEST(3, 16 - 2 - store_len - 5));
  END LOOP;
END
$mig$;
