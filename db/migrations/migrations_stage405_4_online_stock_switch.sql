-- 405.4: Online selling switches a SKU's stock push on or off per channel,
-- whether or not its listings were pulled. A marketplace SKU's switch is on
-- its SKU mapping and a Shopify SKU's on its link; the listing's own switch
-- (146.4.5) stays, and either one off keeps the stock back. Both default to
-- on, so nothing sent today changes. Additive and safe to run twice.

ALTER TABLE tenant_default.channel_product_mapping ADD COLUMN IF NOT EXISTS stock_sync BOOLEAN NOT NULL DEFAULT TRUE;

DO $$
BEGIN
  IF to_regclass('tenant_default.shopify_links') IS NOT NULL THEN
    ALTER TABLE tenant_default.shopify_links ADD COLUMN IF NOT EXISTS stock_sync BOOLEAN NOT NULL DEFAULT TRUE;
  END IF;
END $$;

DO $$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
     WHERE schema_name LIKE 'tenant\_%' ESCAPE '\' AND schema_name <> 'tenant_default'
  LOOP
    IF to_regclass(format('%I.channel_product_mapping', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format('ALTER TABLE %I.channel_product_mapping ADD COLUMN IF NOT EXISTS stock_sync BOOLEAN NOT NULL DEFAULT TRUE', schema_rec.schema_name);
    END IF;
    IF to_regclass(format('%I.shopify_links', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format('ALTER TABLE %I.shopify_links ADD COLUMN IF NOT EXISTS stock_sync BOOLEAN NOT NULL DEFAULT TRUE', schema_rec.schema_name);
    END IF;
  END LOOP;
END $$;
