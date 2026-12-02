-- ---------------------------------------------------------------------------
-- Item 397.5 (ask 416): referral coupons. engines/crm_coupon_rewards.go.
--
--   * crm_referrals gains welcome_coupon_id (the friend's welcome coupon)
--     and reward_coupon_id (the referrer's reward, when it is a coupon).
--     Both stay blank unless the client turns the coupons on in Settings
--     (CRM): the welcome coupon is Rs 0 and the reward stays points by default.
--
-- Additive and idempotent; every tenant schema that has the table.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN to_regclass(format('%I.crm_referrals', schema_rec.schema_name)) IS NULL;
    EXECUTE format('ALTER TABLE %I.crm_referrals ADD COLUMN IF NOT EXISTS welcome_coupon_id VARCHAR(100)', schema_rec.schema_name);
    EXECUTE format('ALTER TABLE %I.crm_referrals ADD COLUMN IF NOT EXISTS reward_coupon_id VARCHAR(100)', schema_rec.schema_name);
  END LOOP;
END
$mig$;
