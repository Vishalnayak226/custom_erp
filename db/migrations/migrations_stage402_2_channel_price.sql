-- 402.2: a marketplace channel sends each listing's price with its stock,
-- from the price list named on the channel, and a large catalogue goes as one
-- feed. Each channel listing keeps the price last sent, and the feed and place
-- it last went in, so the marketplace's refusals in the feed's report land on
-- the right listing. The Channel form gains its Price List. Additive and safe
-- to run twice.

ALTER TABLE tenant_default.channel_product_mapping ADD COLUMN IF NOT EXISTS last_sent_price NUMERIC(14,2);
ALTER TABLE tenant_default.channel_product_mapping ADD COLUMN IF NOT EXISTS last_feed_id TEXT;
ALTER TABLE tenant_default.channel_product_mapping ADD COLUMN IF NOT EXISTS last_feed_message INTEGER;

INSERT INTO tenant_default.doctype_fields (doctype_name,fieldname,label,fieldtype,mandatory,options,display_order) VALUES
('Channel','price_list_code','Price List','Data',FALSE,NULL,17)
ON CONFLICT(doctype_name,fieldname) DO NOTHING;

DO $$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
     WHERE schema_name LIKE 'tenant\_%' ESCAPE '\' AND schema_name <> 'tenant_default'
  LOOP
    IF to_regclass(format('%I.doctype_fields', schema_rec.schema_name)) IS NULL
       OR to_regclass(format('%I.channel_product_mapping', schema_rec.schema_name)) IS NULL THEN
      CONTINUE;
    END IF;

    EXECUTE format('ALTER TABLE %I.channel_product_mapping ADD COLUMN IF NOT EXISTS last_sent_price NUMERIC(14,2)', schema_rec.schema_name);
    EXECUTE format('ALTER TABLE %I.channel_product_mapping ADD COLUMN IF NOT EXISTS last_feed_id TEXT', schema_rec.schema_name);
    EXECUTE format('ALTER TABLE %I.channel_product_mapping ADD COLUMN IF NOT EXISTS last_feed_message INTEGER', schema_rec.schema_name);

    EXECUTE format($f$
      INSERT INTO %I.doctype_fields (doctype_name,fieldname,label,fieldtype,mandatory,options,display_order)
      SELECT doctype_name,fieldname,label,fieldtype,mandatory,options,display_order FROM tenant_default.doctype_fields
       WHERE doctype_name='Channel' AND fieldname='price_list_code'
      ON CONFLICT(doctype_name,fieldname) DO NOTHING
    $f$, schema_rec.schema_name);
  END LOOP;
END $$;
