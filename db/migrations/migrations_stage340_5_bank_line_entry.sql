-- ---------------------------------------------------------------------------
-- Item 340.5: a bank line nothing matches becomes an entry to approve.
-- engines/finance_bank_line_entry.go.
--
--   * BankLineEntry: one unmatched bank statement line booked to an account
--     (proposed from a saved rule or from past lines with the same
--     narration). Draft -> Pending Approval -> Approved or Rejected, moved
--     only by the approval engine (strict transitions). Decided by HR/Admin;
--     Approve all may include it.
--   * BankPostingRule: "this narration on this bank goes to this account",
--     saved when an entry is approved. Read-only here.
--
-- Additive and idempotent; every tenant schema. No statement line or
-- posting is touched.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('BankLineEntry', 'Finance', 'Transaction', 'finance'),
('BankPostingRule', 'Finance', 'Master', 'finance')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('BankLineEntry', 'statement_line_id', 'Statement Line', 'Data', TRUE, NULL, 1),
('BankLineEntry', 'txn_date', 'Date', 'Date', FALSE, NULL, 2),
('BankLineEntry', 'description', 'Narration', 'Data', FALSE, NULL, 3),
('BankLineEntry', 'amount', 'Amount', 'Currency', TRUE, NULL, 4),
('BankLineEntry', 'dr_cr', 'In / Out', 'Data', FALSE, NULL, 5),
('BankLineEntry', 'contra_account', 'Account', 'Data', TRUE, NULL, 6),
('BankLineEntry', 'contra_name', 'Account Name', 'Data', FALSE, NULL, 7),
('BankLineEntry', 'proposed_from', 'Proposed From', 'Data', FALSE, NULL, 8),
('BankLineEntry', 'requested_by', 'Requested By', 'Data', FALSE, NULL, 9),
('BankLineEntry', 'status', 'Status', 'Select', TRUE, 'Draft,Pending Approval,Approved,Rejected', 10),
('BankPostingRule', 'bank_account', 'Bank Account', 'Data', TRUE, NULL, 1),
('BankPostingRule', 'dr_cr', 'In / Out', 'Data', TRUE, NULL, 2),
('BankPostingRule', 'narration_key', 'Narration', 'Data', TRUE, NULL, 3),
('BankPostingRule', 'contra_account', 'Account', 'Data', TRUE, NULL, 4),
('BankPostingRule', 'saved_by', 'Saved By', 'Data', FALSE, NULL, 5),
('BankPostingRule', 'status', 'Status', 'Select', TRUE, 'Active,Inactive', 6)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'BankLineEntry', TRUE, FALSE, FALSE, FALSE),
('Accountant', 'BankLineEntry', TRUE, FALSE, FALSE, FALSE),
('HR/Admin', 'BankPostingRule', TRUE, FALSE, FALSE, FALSE),
('Accountant', 'BankPostingRule', TRUE, FALSE, FALSE, FALSE)
ON CONFLICT (role, doctype_name) DO NOTHING;

INSERT INTO tenant_default.approval_rules (doctype, min_amount, max_amount, required_role)
SELECT 'BankLineEntry', 0, NULL, 'HR/Admin'
WHERE NOT EXISTS (SELECT 1 FROM tenant_default.approval_rules WHERE doctype = 'BankLineEntry')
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
         WHERE name IN ('BankLineEntry', 'BankPostingRule')
        ON CONFLICT (name) DO NOTHING
      $f$, schema_rec.schema_name);
      EXECUTE format($f$
        INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
        SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
         WHERE doctype_name IN ('BankLineEntry', 'BankPostingRule')
        ON CONFLICT (doctype_name, fieldname) DO NOTHING
      $f$, schema_rec.schema_name);
      IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
        EXECUTE format($f$
          INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
          SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
           WHERE doctype_name IN ('BankLineEntry', 'BankPostingRule')
          ON CONFLICT (role, doctype_name) DO NOTHING
        $f$, schema_rec.schema_name);
      END IF;
    END IF;

    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_meta'
                 AND column_name = 'strict_status_transitions') THEN
      EXECUTE format($f$
        UPDATE %I.doctype_meta SET strict_status_transitions = TRUE WHERE name = 'BankLineEntry'
      $f$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        INSERT INTO %1$I.documents (id, doctype, data, status, created_by)
        SELECT 'STR-BankLineEntry-' || v.from_status || '-' || v.to_status, 'StatusTransitionRule',
          jsonb_build_object('code', 'STR-BankLineEntry-' || v.from_status || '-' || v.to_status,
            'entity', 'BankLineEntry', 'from_status', v.from_status, 'to_status', v.to_status,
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
        SELECT 'BankLineEntry', 0, NULL, 'HR/Admin'
        WHERE NOT EXISTS (SELECT 1 FROM %1$I.approval_rules WHERE doctype = 'BankLineEntry')
        ON CONFLICT (doctype, min_amount) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
