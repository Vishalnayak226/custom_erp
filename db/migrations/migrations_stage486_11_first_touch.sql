-- ---------------------------------------------------------------------------
-- Item 486.11: each customer keeps where they first came from.
-- engines/crm_first_touch.go.
--
--   * crm_first_touch: one row per customer, written once when the customer
--     is made - by a converted lead (its source; a Meta lead form's campaign),
--     by the first web-shop order (its UTM tags, and the Meta campaign they
--     name) or at the till (the store). A merge keeps the earlier one.
--     Customers made before this have no row.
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
      CREATE TABLE IF NOT EXISTS %1$I.crm_first_touch (
          customer_id VARCHAR(64) PRIMARY KEY,
          source VARCHAR(40) NOT NULL,
          detail VARCHAR(400) NOT NULL DEFAULT '',
          campaign_id VARCHAR(40) NOT NULL DEFAULT '',
          campaign_name VARCHAR(400) NOT NULL DEFAULT '',
          utm_source VARCHAR(200) NOT NULL DEFAULT '',
          utm_medium VARCHAR(200) NOT NULL DEFAULT '',
          utm_campaign VARCHAR(400) NOT NULL DEFAULT '',
          store VARCHAR(64) NOT NULL DEFAULT '',
          ref_id VARCHAR(64) NOT NULL DEFAULT '',
          touched_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
          created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)
    $sql$, schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS crm_first_touch_campaign_idx ON %I.crm_first_touch (campaign_id)', schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS crm_first_touch_source_idx ON %I.crm_first_touch (source)', schema_rec.schema_name);
  END LOOP;
END
$mig$;
