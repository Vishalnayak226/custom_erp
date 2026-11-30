-- 340.20: a Goods Received Not Invoiced account, beside 2100.
-- 2120 holds what a GRN received and no vendor bill has cleared yet; 2100 then
-- holds only what a vendor is owed on a bill. Additive and safe to run twice.
-- Old balances move through the GRNI Heal (Settings > Data Healer), never here.
INSERT INTO tenant_default.gl_accounts (account_code, account_name, account_type) VALUES
('2120', 'Goods Received Not Invoiced', 'Liability')
ON CONFLICT (account_code) DO NOTHING;

DO $$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
     WHERE schema_name LIKE 'tenant\_%' ESCAPE '\' AND schema_name <> 'tenant_default'
  LOOP
    IF to_regclass(format('%I.gl_accounts', schema_rec.schema_name)) IS NULL THEN
      CONTINUE;
    END IF;
    EXECUTE format(
      'INSERT INTO %I.gl_accounts (account_code, account_name, account_type) VALUES '
      '(''2120'', ''Goods Received Not Invoiced'', ''Liability'') '
      'ON CONFLICT (account_code) DO NOTHING',
      schema_rec.schema_name
    );
  END LOOP;
END $$;
