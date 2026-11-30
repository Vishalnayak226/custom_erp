-- ---------------------------------------------------------------------------
-- Item 340.16 (ask 340): a posting profile can split one side by percent.
--
-- Two optional fields on PostingProfile, debit_split and credit_split
-- ("5100:60, 5110:40"). A profile without them posts exactly as before, and
-- no existing profile, account or posting is changed.
--
-- Additive and idempotent, replayed into every tenant schema.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN NOT EXISTS (
      SELECT 1 FROM information_schema.tables
      WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_fields');

    EXECUTE format($sql$
      INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
      VALUES
        ('PostingProfile', 'debit_split', 'Debit split (a:%%, b:%%)', 'Data', FALSE, NULL, 23),
        ('PostingProfile', 'credit_split', 'Credit split (a:%%, b:%%)', 'Data', FALSE, NULL, 24)
      ON CONFLICT (doctype_name, fieldname) DO NOTHING
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
