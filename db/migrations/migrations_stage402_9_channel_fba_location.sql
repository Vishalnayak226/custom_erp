-- 402.9: an Amazon channel names its FBA location - the stock location that
-- stands for Amazon's warehouse. Stock sent to FBA is a transfer to it; an
-- order Amazon ships itself is booked as shipped from it. The Channel form
-- gains FBA Location. Additive and safe to run twice.

INSERT INTO tenant_default.doctype_fields (doctype_name,fieldname,label,fieldtype,mandatory,options,display_order) VALUES
('Channel','fba_location','FBA Location','Link',FALSE,'Location',18)
ON CONFLICT(doctype_name,fieldname) DO NOTHING;

DO $$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
     WHERE schema_name LIKE 'tenant\_%' ESCAPE '\' AND schema_name <> 'tenant_default'
  LOOP
    IF to_regclass(format('%I.doctype_fields', schema_rec.schema_name)) IS NULL THEN
      CONTINUE;
    END IF;

    EXECUTE format($f$
      INSERT INTO %I.doctype_fields (doctype_name,fieldname,label,fieldtype,mandatory,options,display_order)
      SELECT doctype_name,fieldname,label,fieldtype,mandatory,options,display_order FROM tenant_default.doctype_fields
       WHERE doctype_name='Channel' AND fieldname='fba_location'
      ON CONFLICT(doctype_name,fieldname) DO NOTHING
    $f$, schema_rec.schema_name);
  END LOOP;
END $$;
