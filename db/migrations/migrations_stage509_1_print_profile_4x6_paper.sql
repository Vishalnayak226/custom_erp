-- Item 509.1 (user, 2026-12-10: "DO if dev required 4x6 print YT printer
-- what I set it up for sticker. Need that for the bill print in minn"): a
-- Print Profile's Paper list gains the 4x6 label roll, so a store's till bill
-- can default to it. Additive: the options change only where they are still
-- the list 213.2 shipped. Safe to run twice.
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
      UPDATE %I.doctype_fields
         SET options = ',A4,A5,Letter,80 mm roll (3 inch),58 mm roll (2 inch),4 inch roll (4x6 label)'
       WHERE doctype_name = 'PrintProfile' AND fieldname = 'paper'
         AND options = ',A4,A5,Letter,80 mm roll (3 inch),58 mm roll (2 inch)'
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
