-- 406.2 / 406.3 (approved by the owner 2026-12-01, "all of above approved"):
-- no change to a record without its audit row, and a change nobody named shows
-- as the system's.
--
-- Until now one trigger (47.16.4a, public.erp_log_document_edit) logged a save
-- that changed a record's fields, in the save's own transaction. It did not log
-- a new record, a status change, a delete or a restore, and it named the
-- record's last editor even when a scheduled job made the change. tenant_default
-- alone also had tenant_default.log_document_insert_delete(), which copied the
-- whole record into the log on every create and delete.
--
-- Now every client's documents table gets one set of triggers, all writing in
-- the change's own transaction (a failed change leaves no row, a change never
-- goes without one):
--   trg_doc_audit_create   AFTER INSERT, per record: CREATE_<doctype>,
--                          "Created Document ID: <id>". The record holds its
--                          own first values, so they are not copied (406.5),
--                          and a record that is itself a log line (a report
--                          run, a notification, a stock ledger line) writes
--                          no create row.
--   trg_doc_audit_1_mark / _2_editor / _3_reason / _4_log
--                          BEFORE UPDATE, per record, in this (name) order.
--                          _4_log writes one row per change:
--                            DELETE_<doctype>  "Deleted Document ID: <id>"
--                                              (soft delete: deleted_at set)
--                            RESTORE_<doctype> "Restored Document ID: <id>"
--                            UPDATE_<doctype>  "Fields changed: {...} for
--                                              Document ID: <id>", as before,
--                                              with the status column's change
--                                              under "status" when data does not
--                                              already show it.
--                          An update that changes no field, status or delete
--                          mark writes nothing, and nor does an update of a
--                          log line (a notification's delivery status).
--   trg_doc_audit_purge    AFTER DELETE, per statement: one DELETE_<doctype>
--                          row per record type the statement removed for good,
--                          naming the records (the first 20 and a count). No
--                          record data is copied: a privacy erasure must not
--                          keep what it erased, and a reset writes a few rows,
--                          not one per record.
--
-- Who (406.3). An UPDATE names its editor by setting updated_by (and its reason
-- by setting edit_reason). Only a trigger declared "UPDATE OF <column>" can tell
-- a column the statement set from one it left alone, so _1_mark puts a marker
-- in each of the two columns when it still holds the old value, _2_editor and
-- _3_reason (which fire only when the statement sets that column) take the
-- marker out again, and _4_log reads what is left: a marked editor means nobody
-- was named, and the row is logged as erp.actor when the transaction set one
-- (SET LOCAL erp.actor = 'system:<job>') or else 'system'. _4_log puts both
-- columns back to their old values, so updated_by still names the last person
-- who changed the record - the maker-checker rule (approval.go
-- madeApprovalRound) reads it, and a job's touch must not clear a maker.
--
-- The BEFORE row is in the same statement as the change: when the change fails
-- (a constraint, a conflict), the statement's row goes with it. _4_log is the
-- last BEFORE trigger on documents; a later one must not change a logged value.
--
-- Additive: erp_log_document_edit() and tenant_default.log_document_insert_delete()
-- stay defined, unattached; rows already written keep their shape and are read
-- as before. db.SyncTenantSchemaTx attaches this set to a client made later
-- (ProvisionTenantSchema runs it), puts back any trigger a client lost, and
-- takes the two old ones off again, after every -migrate.

CREATE OR REPLACE FUNCTION public.erp_document_audit_editor() RETURNS trigger
LANGUAGE plpgsql AS $fn$
BEGIN
    IF TG_ARGV[0] = 'mark' THEN
        IF NEW.updated_by IS NOT DISTINCT FROM OLD.updated_by THEN
            NEW.updated_by := '~unnamed~';
        END IF;
        IF NEW.edit_reason IS NOT DISTINCT FROM OLD.edit_reason THEN
            NEW.edit_reason := '~unnamed~';
        END IF;
    ELSIF TG_ARGV[0] = 'editor' THEN
        IF NEW.updated_by = '~unnamed~' THEN
            NEW.updated_by := OLD.updated_by;
        END IF;
    ELSIF TG_ARGV[0] = 'reason' THEN
        IF NEW.edit_reason = '~unnamed~' THEN
            NEW.edit_reason := OLD.edit_reason;
        END IF;
    END IF;
    RETURN NEW;
END
$fn$;

CREATE OR REPLACE FUNCTION public.erp_audit_document_change() RETURNS trigger
LANGUAGE plpgsql AS $fn$
DECLARE
    actor   text;
    reason  text;
    changes jsonb;
    act     text;
    msg     text;
BEGIN
    IF TG_OP = 'INSERT' THEN
        -- A record that is itself a log line (the report and Activity Log's
        -- "system bookkeeping" types) is its own evidence of being made (406.5).
        IF NEW.doctype = ANY (ARRAY['ReportRunLog', 'NotificationLog', 'TaskCompletionLog', 'StorageBalanceSnapshot',
                                    'StockLedgerEntry', 'DocumentEditHistory', 'CourierTrackingEvent', 'ContentAssistLog',
                                    'ChannelSyncRun']) THEN
            RETURN NULL;
        END IF;
        EXECUTE format('INSERT INTO %I.audit_logs (user_id, action, status, details, entity_type, entity_id) VALUES ($1, $2, $3, $4, $5, $6)', TG_TABLE_SCHEMA)
          USING COALESCE(NULLIF(NEW.created_by, ''), NULLIF(current_setting('erp.actor', true), ''), 'system'),
                'CREATE_' || NEW.doctype, 'SUCCESS', 'Created Document ID: ' || NEW.id, NEW.doctype, NEW.id;
        RETURN NULL;
    END IF;

    IF TG_OP = 'DELETE' THEN
        EXECUTE format($q$INSERT INTO %I.audit_logs (user_id, action, status, details, entity_type, entity_id)
            SELECT $1, 'DELETE_' || doctype, 'SUCCESS',
                   CASE WHEN count(*) = 1 THEN 'Removed for good Document ID: ' || min(id)
                        ELSE 'Removed for good ' || count(*) || ' records: '
                             || array_to_string((array_agg(id ORDER BY id))[1:20], ', ')
                             || CASE WHEN count(*) > 20 THEN ' and ' || (count(*) - 20) || ' more' ELSE '' END
                   END,
                   doctype, CASE WHEN count(*) = 1 THEN min(id) END
              FROM gone GROUP BY doctype$q$, TG_TABLE_SCHEMA)
          USING COALESCE(NULLIF(current_setting('erp.actor', true), ''), 'system');
        RETURN NULL;
    END IF;

    -- UPDATE (BEFORE, per record, after the three editor triggers).
    actor := NEW.updated_by;
    IF actor IS NOT DISTINCT FROM '~unnamed~' THEN
        actor := COALESCE(NULLIF(current_setting('erp.actor', true), ''), 'system');
        NEW.updated_by := OLD.updated_by;
    END IF;
    reason := NEW.edit_reason;
    IF reason IS NOT DISTINCT FROM '~unnamed~' THEN
        reason := NULL;
        NEW.edit_reason := OLD.edit_reason;
    END IF;
    actor := COALESCE(NULLIF(actor, ''), 'system');
    reason := NULLIF(btrim(COALESCE(reason, '')), '');
    -- A log line's own changes (a notification's delivery status, an export
    -- job's progress) are bookkeeping, not a change anyone made (406.5).
    IF NEW.doctype = ANY (ARRAY['ReportRunLog', 'NotificationLog', 'TaskCompletionLog', 'StorageBalanceSnapshot',
                                'StockLedgerEntry', 'DocumentEditHistory', 'CourierTrackingEvent', 'ContentAssistLog',
                                'ReportExportJob', 'ChannelSyncRun']) THEN
        RETURN NEW;
    END IF;

    IF OLD.deleted_at IS NULL AND NEW.deleted_at IS NOT NULL THEN
        act := 'DELETE_';
        msg := 'Deleted Document ID: ' || NEW.id;
    ELSIF OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL THEN
        act := 'RESTORE_';
        msg := 'Restored Document ID: ' || NEW.id;
    ELSE
        IF jsonb_typeof(OLD.data) = 'object' AND jsonb_typeof(NEW.data) = 'object' THEN
            SELECT jsonb_object_agg(k, jsonb_build_object('old', OLD.data -> k, 'new', NEW.data -> k))
              INTO changes
              FROM (SELECT jsonb_object_keys(OLD.data) UNION SELECT jsonb_object_keys(NEW.data)) AS keys(k)
             WHERE (OLD.data -> k) IS DISTINCT FROM (NEW.data -> k);
        ELSIF OLD.data IS DISTINCT FROM NEW.data THEN
            changes := jsonb_build_object('data', jsonb_build_object('old', OLD.data, 'new', NEW.data));
        END IF;
        IF OLD.status IS DISTINCT FROM NEW.status AND NOT (COALESCE(changes, '{}'::jsonb) ? 'status') THEN
            changes := COALESCE(changes, '{}'::jsonb)
                       || jsonb_build_object('status', jsonb_build_object('old', to_jsonb(OLD.status), 'new', to_jsonb(NEW.status)));
        END IF;
        IF changes IS NULL THEN
            RETURN NEW;
        END IF;
        act := 'UPDATE_';
        msg := 'Fields changed: ' || changes::text || ' for Document ID: ' || NEW.id;
    END IF;

    EXECUTE format('INSERT INTO %I.audit_logs (user_id, action, status, details, entity_type, entity_id) VALUES ($1, $2, $3, $4, $5, $6)', TG_TABLE_SCHEMA)
      USING actor, act || NEW.doctype, 'SUCCESS', msg || COALESCE(' (reason: ' || reason || ')', ''), NEW.doctype, NEW.id;
    RETURN NEW;
END
$fn$;

DO $mig$
DECLARE
  s text;
BEGIN
  FOR s IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN to_regclass(format('%I.documents', s)) IS NULL
               OR to_regclass(format('%I.audit_logs', s)) IS NULL;
    EXECUTE format('ALTER TABLE %I.documents ADD COLUMN IF NOT EXISTS updated_by TEXT, ADD COLUMN IF NOT EXISTS edit_reason TEXT, ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMP NULL', s);
    EXECUTE format('ALTER TABLE %I.audit_logs ADD COLUMN IF NOT EXISTS entity_type VARCHAR(100), ADD COLUMN IF NOT EXISTS entity_id VARCHAR(200)', s);
    EXECUTE format('DROP TRIGGER IF EXISTS trg_log_document_changes ON %I.documents', s);
    EXECUTE format('DROP TRIGGER IF EXISTS trg_log_document_insert_delete ON %I.documents', s);
    EXECUTE format('DROP TRIGGER IF EXISTS trg_doc_audit_create ON %I.documents', s);
    EXECUTE format('DROP TRIGGER IF EXISTS trg_doc_audit_1_mark ON %I.documents', s);
    EXECUTE format('DROP TRIGGER IF EXISTS trg_doc_audit_2_editor ON %I.documents', s);
    EXECUTE format('DROP TRIGGER IF EXISTS trg_doc_audit_3_reason ON %I.documents', s);
    EXECUTE format('DROP TRIGGER IF EXISTS trg_doc_audit_4_log ON %I.documents', s);
    EXECUTE format('DROP TRIGGER IF EXISTS trg_doc_audit_purge ON %I.documents', s);
    EXECUTE format('CREATE TRIGGER trg_doc_audit_create AFTER INSERT ON %I.documents FOR EACH ROW EXECUTE FUNCTION public.erp_audit_document_change()', s);
    EXECUTE format('CREATE TRIGGER trg_doc_audit_1_mark BEFORE UPDATE ON %I.documents FOR EACH ROW EXECUTE FUNCTION public.erp_document_audit_editor(''mark'')', s);
    EXECUTE format('CREATE TRIGGER trg_doc_audit_2_editor BEFORE UPDATE OF updated_by ON %I.documents FOR EACH ROW EXECUTE FUNCTION public.erp_document_audit_editor(''editor'')', s);
    EXECUTE format('CREATE TRIGGER trg_doc_audit_3_reason BEFORE UPDATE OF edit_reason ON %I.documents FOR EACH ROW EXECUTE FUNCTION public.erp_document_audit_editor(''reason'')', s);
    EXECUTE format('CREATE TRIGGER trg_doc_audit_4_log BEFORE UPDATE ON %I.documents FOR EACH ROW EXECUTE FUNCTION public.erp_audit_document_change()', s);
    EXECUTE format('CREATE TRIGGER trg_doc_audit_purge AFTER DELETE ON %I.documents REFERENCING OLD TABLE AS gone FOR EACH STATEMENT EXECUTE FUNCTION public.erp_audit_document_change()', s);
  END LOOP;
END
$mig$;
