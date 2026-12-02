-- ---------------------------------------------------------------------------
-- Ask 403 (item 403.11) - a code before store credit pays a bill.
--
-- With pos.store_credit_requires_otp on (off as shipped), the till sends the
-- customer a one-time code through an Active NotificationTemplate for the event
-- 'Store Credit OTP'. This makes that event selectable on the template, the
-- same way 'Competitor Undercut' was added (migrations_stage34_3_undercut_alert.sql).
-- The code itself is kept in loyalty_redemption_otp_challenges (points 0).
--
-- Appended to the existing option list, guarded so a re-run adds nothing.
-- ---------------------------------------------------------------------------

DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    IF to_regclass(format('%I.doctype_fields', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        UPDATE %I.doctype_fields
           SET options = options || ',Store Credit OTP'
         WHERE doctype_name = 'NotificationTemplate'
           AND fieldname = 'event'
           AND options NOT LIKE '%%Store Credit OTP%%'
      $sql$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
