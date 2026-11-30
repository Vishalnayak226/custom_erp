-- ---------------------------------------------------------------------------
-- Ask 297.4.1: a customer's tier spend is a running total.
--
-- Every paid bill of a named customer added up all that customer's paid bills
-- in the tier window, twice (before and after the loyalty earn): 1 s a
-- checkout at 50,000 bills, 11.8 s at 6 lakh. The total now sits here, one
-- row per customer, and moves in the transaction that changes it (a bill paid
-- at the till, a refund processed, a marketplace order settled). The engine
-- (engines/loyalty_tier_spend.go) adds it up from the bills the first time it
-- is read, when the tier window setting changes, in the nightly tier pass and
-- once a row is a day old, so an empty table is correct: rows fill as
-- customers buy. No Heal is needed.
--
-- A table beside the Customer rather than a field on it, so saving a
-- customer's form can never write an old total back.
--
-- Additive and safe to run twice. Creates an empty table per tenant; writes
-- no rows. New tenants get it from tenant_default (db/tenant_schema_sync.go).
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
    WHERE schema_name = 'tenant_default'
       OR (schema_name LIKE 'tenant\_%' ESCAPE '\')
    ORDER BY (schema_name <> 'tenant_default'), schema_name
  LOOP
    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NULL THEN
      CONTINUE;
    END IF;
    EXECUTE format($f$CREATE TABLE IF NOT EXISTS %I.customer_tier_spend (
        customer_id TEXT PRIMARY KEY,
        window_days INT NOT NULL,
        spend NUMERIC NOT NULL DEFAULT 0,
        rebuilt_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
      )$f$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
