-- ---------------------------------------------------------------------------
-- 500.3 (owner, 2026-12-10: "Once grn done it should come to pims"; 500.1 D1,
-- decided 2026-12-11): a posted GRN puts each design it received on PIM's
-- Products list, once per design. Its stage (To fill, Photos, AI photos,
-- Ready, Published) is worked out when the list is read, so only the entry
-- is kept here.
--
-- pim_products: one row per design (ProductFamily code).
--   source  GRN (a posted receipt) or Heal (Settings > Data Healer, for
--           designs received before this change)
--   grn     the receipt that first brought the design in
--
-- New and empty: nothing changes on deploy. Safe to run twice.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %I.pim_products (
        design      TEXT         PRIMARY KEY,
        source      VARCHAR(10)  NOT NULL DEFAULT 'GRN',
        grn         TEXT         NOT NULL DEFAULT '',
        entered_by  TEXT         NOT NULL DEFAULT '',
        entered_at  TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
      )
    $sql$, schema_rec.schema_name);

    EXECUTE format($sql$
      CREATE INDEX IF NOT EXISTS pim_products_entered ON %I.pim_products (entered_at DESC)
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
