-- ---------------------------------------------------------------------------
-- Ask 403 (item 403.7) - gift card breakage.
--
-- With pos.gift_card_breakage on (off as shipped), the balance left on an
-- expired gift card moves from its liability account (2610) to this income
-- account (engines/stored_value_breakage.go). Reinstating the card moves it
-- back.
--
-- Adds one chart account (ON CONFLICT DO NOTHING, so a client's own row of the
-- same code is kept). Additive and safe to run twice. The release counts the
-- new gl_accounts row as a data change.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
     WHERE schema_name = 'tenant_default' OR schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    IF EXISTS (SELECT 1 FROM information_schema.tables
               WHERE table_schema = schema_rec.schema_name AND table_name = 'gl_accounts') THEN
      EXECUTE format($sql$
        INSERT INTO %I.gl_accounts (account_code, account_name, account_type) VALUES
          ('4320', 'Gift Card Breakage Income', 'Revenue')
        ON CONFLICT DO NOTHING
      $sql$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
