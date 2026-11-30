-- ---------------------------------------------------------------------------
-- Item 340.18: month close - tasks by rule, a trial-balance snapshot, and a
-- reopen scoped to one area. engines/finance_close_rules.go.
--
--   * PeriodCloseTaskRule: a close task the owner adds to every month's
--     list (Finance > Close Tasks): title, hint, area, and optionally an
--     account whose balance must be nil at month end. Active or Inactive;
--     never deleted.
--   * PeriodReopenRequest.area: the area a reopen is for (all, sales,
--     purchase, stock, bank).
--   * accounting_periods.reopen_area: set while a month is reopened for one
--     area; cleared when it closes again.
--   * period_close_snapshots: the trial balance at month end, one row per
--     account per close round.
--
-- Additive and idempotent; every tenant schema. No period, task or posting
-- is changed.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('PeriodCloseTaskRule', 'Finance', 'Master', 'finance')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('PeriodCloseTaskRule', 'title', 'Task', 'Data', TRUE, NULL, 1),
('PeriodCloseTaskRule', 'hint', 'What to check', 'Text', FALSE, NULL, 2),
('PeriodCloseTaskRule', 'area', 'Area', 'Select', TRUE, 'all,sales,purchase,stock,bank', 3),
('PeriodCloseTaskRule', 'account_code', 'Account at nil', 'Data', FALSE, NULL, 4),
('PeriodCloseTaskRule', 'status', 'Status', 'Select', TRUE, 'Active,Inactive', 5),
('PeriodReopenRequest', 'area', 'Area', 'Select', FALSE, 'all,sales,purchase,stock,bank', 6)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'PeriodCloseTaskRule', TRUE, TRUE, TRUE, FALSE),
('Accountant', 'PeriodCloseTaskRule', TRUE, TRUE, TRUE, FALSE)
ON CONFLICT (role, doctype_name) DO NOTHING;

DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    IF to_regclass(format('%I.accounting_periods', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format('ALTER TABLE %I.accounting_periods ADD COLUMN IF NOT EXISTS reopen_area VARCHAR(20)', schema_rec.schema_name);
      EXECUTE format($sql$
        CREATE TABLE IF NOT EXISTS %1$I.period_close_snapshots (
            id BIGSERIAL PRIMARY KEY,
            period_id UUID NOT NULL,
            close_round INT NOT NULL,
            account_code VARCHAR(50) NOT NULL,
            debit BIGINT NOT NULL DEFAULT 0,
            credit BIGINT NOT NULL DEFAULT 0,
            created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
            UNIQUE (period_id, close_round, account_code))
      $sql$, schema_rec.schema_name);
    END IF;

    CONTINUE WHEN schema_rec.schema_name = 'tenant_default'
              OR to_regclass(format('%I.doctype_meta', schema_rec.schema_name)) IS NULL;
    EXECUTE format($f$
      INSERT INTO %I.doctype_meta (name, module, document_type, module_key)
      SELECT name, module, document_type, module_key FROM tenant_default.doctype_meta
       WHERE name = 'PeriodCloseTaskRule'
      ON CONFLICT (name) DO NOTHING
    $f$, schema_rec.schema_name);
    EXECUTE format($f$
      INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
      SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
       WHERE doctype_name = 'PeriodCloseTaskRule' OR (doctype_name = 'PeriodReopenRequest' AND fieldname = 'area')
      ON CONFLICT (doctype_name, fieldname) DO NOTHING
    $f$, schema_rec.schema_name);
    IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($f$
        INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
        SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
         WHERE doctype_name = 'PeriodCloseTaskRule'
        ON CONFLICT (role, doctype_name) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
