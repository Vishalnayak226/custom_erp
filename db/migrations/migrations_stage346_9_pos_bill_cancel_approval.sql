-- ---------------------------------------------------------------------------
-- Item 346.9: a bill cancellation needs approval; a Store Manager cannot
-- cancel alone. engines/pos_bill_cancel.go.
--
-- POSBillCancel is a Store Manager's request to cancel a bill, written by the
-- till's Cancel and approved in Approvals by someone else; the approval runs
-- the cancel. The rule sends every amount to the Area Manager role. No role
-- is seeded: a client makes Area Manager in Roles, or Admin approves.
-- Deleting the rule, or raising its slab, lets a Store Manager cancel alone.
--
-- Additive and idempotent; every tenant schema. A client's own rule for
-- POSBillCancel is kept.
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
      WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_meta');
    EXECUTE format($sql$
      INSERT INTO %1$I.doctype_meta (name, module, document_type, module_key) VALUES
        ('POSBillCancel', 'OMS', 'Transaction', 'oms')
      ON CONFLICT (name) DO NOTHING$sql$, schema_rec.schema_name);
    EXECUTE format($sql$
      INSERT INTO %1$I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
        ('POSBillCancel', 'bill_number', 'Bill', 'Data', TRUE, NULL, 1),
        ('POSBillCancel', 'store', 'Store', 'Data', FALSE, NULL, 2),
        ('POSBillCancel', 'amount', 'Bill amount', 'Currency', FALSE, NULL, 3),
        ('POSBillCancel', 'reason', 'Reason', 'Text', TRUE, NULL, 4),
        ('POSBillCancel', 'requested_by', 'Asked by', 'Data', FALSE, NULL, 5),
        ('POSBillCancel', 'status', 'Status', 'Select', TRUE, 'Draft,Pending Approval,Approved,Rejected', 6)
      ON CONFLICT (doctype_name, fieldname) DO NOTHING$sql$, schema_rec.schema_name);

    IF EXISTS (SELECT 1 FROM information_schema.tables
               WHERE table_schema = schema_rec.schema_name AND table_name = 'role_permissions') THEN
      EXECUTE format($sql$
        INSERT INTO %1$I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
          ('Store Manager', 'POSBillCancel', TRUE, FALSE, FALSE, FALSE),
          ('Super Admin', 'POSBillCancel', TRUE, FALSE, FALSE, FALSE)
        ON CONFLICT (role, doctype_name) DO NOTHING$sql$, schema_rec.schema_name);
    END IF;
    IF EXISTS (SELECT 1 FROM information_schema.tables
               WHERE table_schema = schema_rec.schema_name AND table_name = 'approval_rules') THEN
      EXECUTE format($sql$
        INSERT INTO %1$I.approval_rules (doctype, min_amount, max_amount, required_role)
        SELECT 'POSBillCancel', 0, NULL, 'Area Manager'
        WHERE NOT EXISTS (SELECT 1 FROM %1$I.approval_rules WHERE doctype = 'POSBillCancel')
        ON CONFLICT (doctype, min_amount) DO NOTHING$sql$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
