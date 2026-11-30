-- ---------------------------------------------------------------------------
-- Item 340.8: TDS under the Income-tax Act 2025. engines/tds_vendor_returns.go.
--
--   * TDSSection gains the payment code (1001-1067, filled by the client's CA),
--     a yearly threshold and how the year is taxed once it is crossed.
--   * Vendor gains PAN (Form 140 needs it; a GSTIN's PAN is used when blank).
--   * TDSDeposit: one month's TDS of one section paid to the government. It
--     goes Draft -> Pending Approval -> Approved (money leaving the bank,
--     340.3), then Deposited when the challan is recorded (engine only, it
--     posts Dr 2300 Cr bank). Rejected ends it.
--   * TDSCertificate: a vendor's Form 131 for one quarter, downloaded from
--     TRACES; the PDF is an attachment on it.
--
-- Additive and idempotent; every tenant schema. No existing section, vendor
-- or payment is changed: the new fields stay empty until the CA fills them.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('TDSDeposit', 'Finance', 'Transaction', 'finance'),
('TDSCertificate', 'Finance', 'Transaction', 'finance')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('TDSSection', 'payment_code', 'Payment code', 'Data', FALSE, NULL, 6),
('TDSSection', 'annual_threshold', 'Yearly threshold', 'Number', FALSE, NULL, 7),
('TDSSection', 'annual_basis', 'Once the year crosses it', 'Select', FALSE, ',Tax the whole year,Tax only the excess', 8),
('Vendor', 'pan', 'PAN', 'Data', FALSE, NULL, 93),
('TDSDeposit', 'month', 'Month', 'Data', TRUE, NULL, 1),
('TDSDeposit', 'section', 'TDS section', 'Link', TRUE, 'TDSSection', 2),
('TDSDeposit', 'amount', 'Amount', 'Number', TRUE, NULL, 3),
('TDSDeposit', 'bank_account', 'Bank account', 'Link', TRUE, 'BankAccount', 4),
('TDSDeposit', 'challan_no', 'Challan no', 'Data', FALSE, NULL, 5),
('TDSDeposit', 'bsr_code', 'BSR code', 'Data', FALSE, NULL, 6),
('TDSDeposit', 'deposit_date', 'Deposit date', 'Date', FALSE, NULL, 7),
('TDSDeposit', 'status', 'Status', 'Select', TRUE, 'Draft,Pending Approval,Approved,Rejected,Deposited', 8),
('TDSCertificate', 'vendor', 'Vendor', 'Link', TRUE, 'Vendor', 1),
('TDSCertificate', 'fin_year', 'Financial year', 'Data', TRUE, NULL, 2),
('TDSCertificate', 'quarter', 'Quarter', 'Select', TRUE, 'Q1,Q2,Q3,Q4', 3),
('TDSCertificate', 'tds_amount', 'TDS', 'Number', FALSE, NULL, 4),
('TDSCertificate', 'status', 'Status', 'Select', TRUE, 'Waiting,Received', 5)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'TDSDeposit', TRUE, FALSE, FALSE, FALSE),
('HR/Admin', 'TDSCertificate', TRUE, FALSE, FALSE, FALSE),
('Store Manager', 'TDSDeposit', TRUE, FALSE, FALSE, FALSE),
('Store Manager', 'TDSCertificate', TRUE, FALSE, FALSE, FALSE)
ON CONFLICT (role, doctype_name) DO NOTHING;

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
         WHERE name IN ('TDSDeposit', 'TDSCertificate')
        ON CONFLICT (name) DO NOTHING
      $f$, schema_rec.schema_name);
      EXECUTE format($f$
        INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
        SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
         WHERE doctype_name IN ('TDSDeposit', 'TDSCertificate')
            OR (doctype_name = 'TDSSection' AND fieldname IN ('payment_code', 'annual_threshold', 'annual_basis'))
            OR (doctype_name = 'Vendor' AND fieldname = 'pan')
        ON CONFLICT (doctype_name, fieldname) DO NOTHING
      $f$, schema_rec.schema_name);
      IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
        EXECUTE format($f$
          INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
          SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
           WHERE doctype_name IN ('TDSDeposit', 'TDSCertificate')
          ON CONFLICT (role, doctype_name) DO NOTHING
        $f$, schema_rec.schema_name);
      END IF;
    END IF;

    -- A deposit's status moves only by the approval engine and the challan
    -- step; Deposited has no rule, so only the engine sets it.
    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_meta'
                 AND column_name = 'strict_status_transitions') THEN
      EXECUTE format($f$
        UPDATE %I.doctype_meta SET strict_status_transitions = TRUE WHERE name = 'TDSDeposit'
      $f$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        INSERT INTO %1$I.documents (id, doctype, data, status, created_by)
        SELECT 'STR-TDSDeposit-' || v.from_status || '-' || v.to_status, 'StatusTransitionRule',
          jsonb_build_object('code', 'STR-TDSDeposit-' || v.from_status || '-' || v.to_status,
            'entity', 'TDSDeposit', 'from_status', v.from_status, 'to_status', v.to_status,
            'allowed', 'Yes', 'requires_reason_code', v.needs_reason, 'status', 'Active'),
          'Active', 'system'
        FROM (VALUES
          ('Draft', 'Pending Approval', 'No'),
          ('Pending Approval', 'Approved', 'No'),
          ('Pending Approval', 'Rejected', 'Yes')
        ) AS v(from_status, to_status, needs_reason)
        ON CONFLICT (id) DO NOTHING$sql$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.approval_rules', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($f$
        INSERT INTO %1$I.approval_rules (doctype, min_amount, max_amount, required_role)
        SELECT 'TDSDeposit', 0, NULL, 'Admin'
        WHERE NOT EXISTS (SELECT 1 FROM %1$I.approval_rules WHERE doctype = 'TDSDeposit')
        ON CONFLICT (doctype, min_amount) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
