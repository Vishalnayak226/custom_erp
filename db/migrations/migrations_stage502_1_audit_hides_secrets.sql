-- Item 502.1 (ask 502, found building 370.18's New secret): the audit row of a
-- record change lists each changed field's old and new value, so renewing an
-- add-on's webhook secret would put both secrets, in plain text, into the
-- Audit trail. A field named secret or password (or ending in _secret or
-- _password) now shows "(hidden)" for both values: the row still says the
-- field changed, who changed it and when.
--
-- This is migrations_stage406_2_audit_every_record_change.sql's function with
-- that one change. The triggers already call it by name, so nothing else is
-- touched. Safe to run twice (CREATE OR REPLACE); changes no data.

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
            SELECT jsonb_object_agg(k, CASE WHEN k ~* '(^|_)(secret|password)$'
                                            THEN jsonb_build_object('old', to_jsonb('(hidden)'::text), 'new', to_jsonb('(hidden)'::text))
                                            ELSE jsonb_build_object('old', OLD.data -> k, 'new', NEW.data -> k) END)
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
