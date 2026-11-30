-- ---------------------------------------------------------------------------
-- Item 340.14: every gap in the books has an owner and a deadline.
-- engines/finance_exceptions.go.
--
--   * AccountingException: one gap (a bank line nothing explains, a till
--     left open, a sale held offline, a bill with no ledger entry, an entry
--     that failed to post, an old suspense balance). Raised by the hourly
--     scan or by other code, never by hand; read-only to every role. Open,
--     then Pending Approval once overdue (decided by its owner role), then
--     Accepted, or Open again when sent back; Resolved when the gap closes.
--   * approval_rules: Admin decides one whose record names no owner.
--
-- Additive and idempotent; every tenant schema. No record is raised here:
-- the scan is off until finance.exceptions_auto is turned on.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('AccountingException', 'Finance', 'Transaction', 'finance')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('AccountingException', 'name', 'Exception', 'Data', TRUE, NULL, 1),
('AccountingException', 'kind', 'Kind', 'Data', TRUE, NULL, 2),
('AccountingException', 'location', 'Store', 'Data', FALSE, NULL, 3),
('AccountingException', 'business_date', 'Day', 'Date', FALSE, NULL, 4),
('AccountingException', 'amount', 'Amount', 'Currency', FALSE, NULL, 5),
('AccountingException', 'owner_role', 'Owner', 'Data', FALSE, NULL, 6),
('AccountingException', 'due_at', 'Due', 'Data', FALSE, NULL, 7),
('AccountingException', 'detail', 'Detail', 'Text', FALSE, NULL, 8),
('AccountingException', 'status', 'Status', 'Select', TRUE, 'Open,Draft,Pending Approval,Accepted,Resolved', 9)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'AccountingException', TRUE, FALSE, FALSE, FALSE),
('Accountant', 'AccountingException', TRUE, FALSE, FALSE, FALSE),
('Store Manager', 'AccountingException', TRUE, FALSE, FALSE, FALSE)
ON CONFLICT (role, doctype_name) DO NOTHING;

INSERT INTO tenant_default.approval_rules (doctype, min_amount, max_amount, required_role)
SELECT 'AccountingException', 0, NULL, 'HR/Admin'
WHERE NOT EXISTS (SELECT 1 FROM tenant_default.approval_rules WHERE doctype = 'AccountingException')
ON CONFLICT (doctype, min_amount) DO NOTHING;

DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN schema_rec.schema_name = 'tenant_default'
              OR to_regclass(format('%I.doctype_meta', schema_rec.schema_name)) IS NULL;
    EXECUTE format($f$
      INSERT INTO %I.doctype_meta (name, module, document_type, module_key)
      SELECT name, module, document_type, module_key FROM tenant_default.doctype_meta
       WHERE name = 'AccountingException'
      ON CONFLICT (name) DO NOTHING
    $f$, schema_rec.schema_name);
    EXECUTE format($f$
      INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
      SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
       WHERE doctype_name = 'AccountingException'
      ON CONFLICT (doctype_name, fieldname) DO NOTHING
    $f$, schema_rec.schema_name);
    IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($f$
        INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
        SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
         WHERE doctype_name = 'AccountingException'
        ON CONFLICT (role, doctype_name) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;
    IF to_regclass(format('%I.approval_rules', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($f$
        INSERT INTO %1$I.approval_rules (doctype, min_amount, max_amount, required_role)
        SELECT 'AccountingException', 0, NULL, 'HR/Admin'
        WHERE NOT EXISTS (SELECT 1 FROM %1$I.approval_rules WHERE doctype = 'AccountingException')
        ON CONFLICT (doctype, min_amount) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
