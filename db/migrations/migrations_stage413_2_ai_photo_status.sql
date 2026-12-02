-- ---------------------------------------------------------------------------
-- Item 413.2 (owner, 2026-12-01: AI product photos): a photo the AI portal
-- makes is saved as a Draft ProductMedia and waits for approval; Approve
-- makes it Active, Reject deletes its file and keeps the record as Rejected
-- (so the month's spend stays counted). engines/pim_ai_photos.go.
--
-- ProductMedia."Status" gains Draft and Rejected. Appended only where each
-- is missing. Additive and idempotent, replayed into every tenant schema
-- (tenant_default included).
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
  status_value TEXT;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN NOT EXISTS (
      SELECT 1 FROM information_schema.tables
       WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_fields');

    FOREACH status_value IN ARRAY ARRAY['Draft', 'Rejected'] LOOP
      EXECUTE format($sql$
        UPDATE %I.doctype_fields
           SET options = options || ',' || $1
         WHERE doctype_name = 'ProductMedia' AND fieldname = 'status'
           AND COALESCE(options, '') <> ''
           AND (',' || options || ',') NOT LIKE ('%%,' || $1 || ',%%')
      $sql$, schema_rec.schema_name) USING status_value;
    END LOOP;
  END LOOP;
END
$mig$;
