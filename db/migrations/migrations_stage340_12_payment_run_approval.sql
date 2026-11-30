-- ---------------------------------------------------------------------------
-- Item 340.12: a payment run waits for approval, and each bill is paid when
-- the bank confirms it. engines/payment_run_approval.go.
--
-- A run goes Draft -> Pending Approval -> Approved -> Executed (every line
-- paid or returned), or Pending Approval -> Rejected. The rule sends every
-- amount to Admin; a client may change the role or add slabs in Approval
-- Rules. A client's own rule for PaymentProposal is kept.
--
-- Additive and idempotent; every tenant schema. Runs already Executed are not
-- touched.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN NOT EXISTS (
      SELECT 1 FROM information_schema.tables
      WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_fields');
    EXECUTE format($sql$
      UPDATE %1$I.doctype_fields SET options = 'Draft,Pending Approval,Approved,Rejected,Executed'
      WHERE doctype_name = 'PaymentProposal' AND fieldname = 'status' AND options = 'Draft,Executed'$sql$, schema_rec.schema_name);

    IF EXISTS (SELECT 1 FROM information_schema.tables
               WHERE table_schema = schema_rec.schema_name AND table_name = 'documents') THEN
      EXECUTE format($sql$
        INSERT INTO %1$I.documents (id, doctype, data, status, created_by)
        SELECT 'STR-PaymentProposal-' || v.from_status || '-' || v.to_status, 'StatusTransitionRule',
          jsonb_build_object('code', 'STR-PaymentProposal-' || v.from_status || '-' || v.to_status,
            'entity', 'PaymentProposal', 'from_status', v.from_status, 'to_status', v.to_status,
            'allowed', 'Yes', 'requires_reason_code', v.needs_reason, 'status', 'Active'),
          'Active', 'system'
        FROM (VALUES
          ('Draft', 'Pending Approval', 'No'),
          ('Pending Approval', 'Approved', 'No'),
          ('Pending Approval', 'Rejected', 'Yes'),
          ('Approved', 'Executed', 'No')
        ) AS v(from_status, to_status, needs_reason)
        ON CONFLICT (id) DO NOTHING$sql$, schema_rec.schema_name);
    END IF;

    IF EXISTS (SELECT 1 FROM information_schema.tables
               WHERE table_schema = schema_rec.schema_name AND table_name = 'approval_rules') THEN
      EXECUTE format($sql$
        INSERT INTO %1$I.approval_rules (doctype, min_amount, max_amount, required_role)
        SELECT 'PaymentProposal', 0, NULL, 'Admin'
        WHERE NOT EXISTS (SELECT 1 FROM %1$I.approval_rules WHERE doctype = 'PaymentProposal')
        ON CONFLICT (doctype, min_amount) DO NOTHING$sql$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
