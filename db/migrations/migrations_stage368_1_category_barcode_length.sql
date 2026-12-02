-- ---------------------------------------------------------------------------
-- Item 368.1: barcode length per category.
--
-- A Category can set the digits in a new generated barcode: 6, 8 or 13.
-- Default (or blank) takes the parent category's length, then the client's
-- Barcode length setting (inventory.barcode_length, default 13). See
-- engines/pim_barcode_length.go.
--
-- Additive and idempotent, replayed into every tenant schema (tenant_default
-- included). Only the metadata row below is written; no record changes.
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
      VALUES ('Category', 'barcode_length', 'Barcode length', 'Select', FALSE, 'Default,6,8,13', 12)
      ON CONFLICT (doctype_name, fieldname) DO NOTHING
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
