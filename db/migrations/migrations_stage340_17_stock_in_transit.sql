-- ---------------------------------------------------------------------------
-- Item 340.17: stock in transit in the ledger, and GST on a transfer between
-- two registrations. engines/inventory_transit_posting.go.
--
--   * GL 1260 Stock in Transit (Asset): a dispatch posts Dr 1260 / Cr 1200 at
--     cost; the receipt, a shortage or a return clears it.
--   * TransferInvoice: the tax invoice a receipt issues when the transfer
--     crosses two GSTINs. Written by the system only; read-only for users.
--
-- Additive and idempotent; every tenant schema. No existing record is touched.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('TransferInvoice', 'Finance', 'Transaction', 'finance')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('TransferInvoice', 'invoice_number', 'Invoice Number', 'Data', FALSE, NULL, 1),
('TransferInvoice', 'invoice_date', 'Invoice Date', 'Date', FALSE, NULL, 2),
('TransferInvoice', 'transfer_order_id', 'Transfer Order', 'Data', FALSE, NULL, 3),
('TransferInvoice', 'from_gstin', 'Sender GSTIN', 'Data', FALSE, NULL, 4),
('TransferInvoice', 'to_gstin', 'Receiver GSTIN', 'Data', FALSE, NULL, 5),
('TransferInvoice', 'supply_type', 'Supply', 'Data', FALSE, NULL, 6),
('TransferInvoice', 'taxable_value', 'Taxable Value', 'Currency', FALSE, NULL, 7),
('TransferInvoice', 'total_tax', 'Total Tax', 'Currency', FALSE, NULL, 8),
('TransferInvoice', 'invoice_value', 'Invoice Value', 'Currency', FALSE, NULL, 9),
('TransferInvoice', 'status', 'Status', 'Data', FALSE, NULL, 10)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'TransferInvoice', TRUE, FALSE, FALSE, FALSE),
('Accountant', 'TransferInvoice', TRUE, FALSE, FALSE, FALSE)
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
         WHERE name = 'TransferInvoice'
        ON CONFLICT (name) DO NOTHING
      $f$, schema_rec.schema_name);
      EXECUTE format($f$
        INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
        SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
         WHERE doctype_name = 'TransferInvoice'
        ON CONFLICT (doctype_name, fieldname) DO NOTHING
      $f$, schema_rec.schema_name);
      IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
        EXECUTE format($f$
          INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
          SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
           WHERE doctype_name = 'TransferInvoice'
          ON CONFLICT (role, doctype_name) DO NOTHING
        $f$, schema_rec.schema_name);
      END IF;
    END IF;

    IF to_regclass(format('%I.gl_accounts', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        INSERT INTO %I.gl_accounts (account_code, account_name, account_type)
        VALUES ('1260', 'Stock in Transit', 'Asset')
        ON CONFLICT (account_code) DO NOTHING
      $sql$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
