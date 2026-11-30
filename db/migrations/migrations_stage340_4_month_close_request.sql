-- ---------------------------------------------------------------------------
-- Item 340.4: the month closes itself. engines/finance_month_close.go.
--
--   * PeriodCloseRequest: the system's request to close one accounting period.
--     The system checks the close tasks, signs the ones that pass and sends
--     the request to Approvals; approving it signs the rest and closes the
--     period. Draft -> Pending Approval -> Approved or Rejected, moved only
--     by the approval engine (strict transitions); nobody creates one by hand.
--   * Decided like a reopen request: an Accountant, or HR/Admin.
--
-- Additive and idempotent; every tenant schema. No period is closed by this
-- migration: the worker stays off until the client turns on
-- finance.month_close_auto.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('PeriodCloseRequest', 'Finance', 'Transaction', 'finance')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('PeriodCloseRequest', 'period_id', 'Accounting Period', 'Data', TRUE, NULL, 1),
('PeriodCloseRequest', 'period_name', 'Period Name', 'Data', TRUE, NULL, 2),
('PeriodCloseRequest', 'close_round', 'Close round', 'Number', FALSE, NULL, 3),
('PeriodCloseRequest', 'summary', 'Checks', 'Text', FALSE, NULL, 4),
('PeriodCloseRequest', 'requested_by', 'Requested By', 'Data', FALSE, NULL, 5),
('PeriodCloseRequest', 'status', 'Status', 'Select', TRUE, 'Draft,Pending Approval,Approved,Rejected', 6)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'PeriodCloseRequest', TRUE, FALSE, FALSE, FALSE),
('Accountant', 'PeriodCloseRequest', TRUE, FALSE, FALSE, FALSE)
ON CONFLICT (role, doctype_name) DO NOTHING;

INSERT INTO tenant_default.approval_rules (doctype, min_amount, max_amount, required_role)
SELECT 'PeriodCloseRequest', 0, NULL, 'Accountant'
WHERE NOT EXISTS (SELECT 1 FROM tenant_default.approval_rules WHERE doctype = 'PeriodCloseRequest')
ON CONFLICT (doctype, min_amount) DO NOTHING;

DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN to_regclass(format('%I.doctype_meta', schema_rec.schema_name)) IS NULL;

    IF schema_rec.schema_name <> 'tenant_default' THEN
      EXECUTE format($f$
        INSERT INTO %I.doctype_meta (name, module, document_type, module_key)
        SELECT name, module, document_type, module_key FROM tenant_default.doctype_meta
         WHERE name = 'PeriodCloseRequest'
        ON CONFLICT (name) DO NOTHING
      $f$, schema_rec.schema_name);
      EXECUTE format($f$
        INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
        SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
         WHERE doctype_name = 'PeriodCloseRequest'
        ON CONFLICT (doctype_name, fieldname) DO NOTHING
      $f$, schema_rec.schema_name);
      IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
        EXECUTE format($f$
          INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
          SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
           WHERE doctype_name = 'PeriodCloseRequest'
          ON CONFLICT (role, doctype_name) DO NOTHING
        $f$, schema_rec.schema_name);
      END IF;
    END IF;

    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_meta'
                 AND column_name = 'strict_status_transitions') THEN
      EXECUTE format($f$
        UPDATE %I.doctype_meta SET strict_status_transitions = TRUE WHERE name = 'PeriodCloseRequest'
      $f$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        INSERT INTO %1$I.documents (id, doctype, data, status, created_by)
        SELECT 'STR-PeriodCloseRequest-' || v.from_status || '-' || v.to_status, 'StatusTransitionRule',
          jsonb_build_object('code', 'STR-PeriodCloseRequest-' || v.from_status || '-' || v.to_status,
            'entity', 'PeriodCloseRequest', 'from_status', v.from_status, 'to_status', v.to_status,
            'allowed', 'Yes', 'requires_reason_code', v.needs_reason, 'status', 'Active'),
          'Active', 'system'
        FROM (VALUES
          ('Draft', 'Pending Approval', 'No'),
          ('Pending Approval', 'Approved', 'No'),
          ('Pending Approval', 'Rejected', 'Yes')
        ) AS v(from_status, to_status, needs_reason)
        ON CONFLICT (id) DO NOTHING$sql$, schema_rec.schema_name);
    END IF;

    IF schema_rec.schema_name <> 'tenant_default'
       AND to_regclass(format('%I.approval_rules', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($f$
        INSERT INTO %1$I.approval_rules (doctype, min_amount, max_amount, required_role)
        SELECT 'PeriodCloseRequest', 0, NULL, 'Accountant'
        WHERE NOT EXISTS (SELECT 1 FROM %1$I.approval_rules WHERE doctype = 'PeriodCloseRequest')
        ON CONFLICT (doctype, min_amount) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
