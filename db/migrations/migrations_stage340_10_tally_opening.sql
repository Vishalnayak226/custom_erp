-- ---------------------------------------------------------------------------
-- Item 340.10: opening balances from Tally.
-- engines/finance_opening_balances.go.
--
--   * TallyOpening: one upload of Tally's exports at cut-over (trial balance,
--     open bills, fixed assets, GST, TDS, uncleared bank items), kept as a
--     Draft, sent to Approvals once and posted on approval as one opening
--     entry plus one posting per open bill. Draft -> Pending Approval ->
--     Approved or Rejected, moved only by the approval engine (strict
--     transitions). Decided by HR/Admin, one at a time.
--   * GL 3900 Opening Balance Clearing (Equity): the other side of every
--     opening posting. Its balance after the opening equals Tally's stock
--     value, because stock is already in ERP and is not posted twice.
--
-- Additive and idempotent; every tenant schema.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('TallyOpening', 'Finance', 'Transaction', 'finance')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('TallyOpening', 'as_on', 'As On', 'Date', TRUE, NULL, 1),
('TallyOpening', 'file_name', 'File', 'Data', FALSE, NULL, 2),
('TallyOpening', 'amount', 'Total', 'Currency', FALSE, NULL, 3),
('TallyOpening', 'requested_by', 'Requested By', 'Data', FALSE, NULL, 4),
('TallyOpening', 'status', 'Status', 'Select', TRUE, 'Draft,Pending Approval,Approved,Rejected', 5)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'TallyOpening', TRUE, FALSE, FALSE, FALSE),
('Accountant', 'TallyOpening', TRUE, FALSE, FALSE, FALSE)
ON CONFLICT (role, doctype_name) DO NOTHING;

INSERT INTO tenant_default.approval_rules (doctype, min_amount, max_amount, required_role)
SELECT 'TallyOpening', 0, NULL, 'HR/Admin'
WHERE NOT EXISTS (SELECT 1 FROM tenant_default.approval_rules WHERE doctype = 'TallyOpening')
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
         WHERE name = 'TallyOpening'
        ON CONFLICT (name) DO NOTHING
      $f$, schema_rec.schema_name);
      EXECUTE format($f$
        INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
        SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
         WHERE doctype_name = 'TallyOpening'
        ON CONFLICT (doctype_name, fieldname) DO NOTHING
      $f$, schema_rec.schema_name);
      IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
        EXECUTE format($f$
          INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
          SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
           WHERE doctype_name = 'TallyOpening'
          ON CONFLICT (role, doctype_name) DO NOTHING
        $f$, schema_rec.schema_name);
      END IF;
    END IF;

    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_meta'
                 AND column_name = 'strict_status_transitions') THEN
      EXECUTE format($f$
        UPDATE %I.doctype_meta SET strict_status_transitions = TRUE WHERE name = 'TallyOpening'
      $f$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        INSERT INTO %1$I.documents (id, doctype, data, status, created_by)
        SELECT 'STR-TallyOpening-' || v.from_status || '-' || v.to_status, 'StatusTransitionRule',
          jsonb_build_object('code', 'STR-TallyOpening-' || v.from_status || '-' || v.to_status,
            'entity', 'TallyOpening', 'from_status', v.from_status, 'to_status', v.to_status,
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
        SELECT 'TallyOpening', 0, NULL, 'HR/Admin'
        WHERE NOT EXISTS (SELECT 1 FROM %1$I.approval_rules WHERE doctype = 'TallyOpening')
        ON CONFLICT (doctype, min_amount) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.gl_accounts', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        INSERT INTO %I.gl_accounts (account_code, account_name, account_type)
        VALUES ('3900', 'Opening Balance Clearing', 'Equity')
        ON CONFLICT (account_code) DO NOTHING
      $sql$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
