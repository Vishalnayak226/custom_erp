-- ---------------------------------------------------------------------------
-- Item 419.8 (ask 437): full history from another system.
-- engines/import_migration_history.go.
--
--   * MigratedVoucher: one past document of the old system (a sale, purchase,
--     receipt, payment, credit or debit note, journal or stock movement),
--     posted from a start date to the cut-over with its original number and
--     date, in a series of its own per source and year. Written only by a
--     history run, as Posted; never edited (strict transitions). Read-only for
--     HR/Admin and Accountant.
--   * An index on each one's run, which a run reads to resume and search.
--
-- Additive and idempotent; every tenant schema.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('MigratedVoucher', 'Finance', 'Transaction', 'finance')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('MigratedVoucher', 'number', 'Number', 'Data', FALSE, NULL, 1),
('MigratedVoucher', 'date', 'Date', 'Date', TRUE, NULL, 2),
('MigratedVoucher', 'type', 'Type', 'Data', TRUE, NULL, 3),
('MigratedVoucher', 'series', 'Series', 'Data', FALSE, NULL, 4),
('MigratedVoucher', 'party', 'Party', 'Data', FALSE, NULL, 5),
('MigratedVoucher', 'total', 'Total', 'Currency', FALSE, NULL, 6),
('MigratedVoucher', 'status', 'Status', 'Select', TRUE, 'Posted', 7)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'MigratedVoucher', TRUE, FALSE, FALSE, FALSE),
('Accountant', 'MigratedVoucher', TRUE, FALSE, FALSE, FALSE)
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
         WHERE name = 'MigratedVoucher'
        ON CONFLICT (name) DO NOTHING
      $f$, schema_rec.schema_name);
      EXECUTE format($f$
        INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
        SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
         WHERE doctype_name = 'MigratedVoucher'
        ON CONFLICT (doctype_name, fieldname) DO NOTHING
      $f$, schema_rec.schema_name);
      IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
        EXECUTE format($f$
          INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
          SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
           WHERE doctype_name = 'MigratedVoucher'
          ON CONFLICT (role, doctype_name) DO NOTHING
        $f$, schema_rec.schema_name);
      END IF;
    END IF;

    IF EXISTS (SELECT 1 FROM information_schema.columns
               WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_meta'
                 AND column_name = 'strict_status_transitions') THEN
      EXECUTE format($f$
        UPDATE %I.doctype_meta SET strict_status_transitions = TRUE WHERE name = 'MigratedVoucher'
      $f$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        CREATE INDEX IF NOT EXISTS documents_migrated_voucher_run_idx ON %I.documents ((data->>'run'))
         WHERE doctype = 'MigratedVoucher'
      $sql$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
