-- ---------------------------------------------------------------------------
-- Item 486.4: Meta lead forms become CRM leads. engines/crm_meta_leads.go.
--
--   * meta_ad_accounts gains the lead-form switch, the key of its webhook
--     address (also the verify token Meta is given) and the last lead check.
--   * crm_lead_ads: one row per lead that came from a Meta lead form - which
--     form, campaign, ad set and ad, the answers, and whether the form's
--     consent box was ticked. meta_lead_id is unique, so a lead delivered by
--     the webhook and found again by the backstop poll is one lead.
--
-- Additive and idempotent; every tenant schema.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    IF to_regclass(schema_rec.schema_name || '.meta_ad_accounts') IS NOT NULL THEN
      EXECUTE format($sql$
        ALTER TABLE %1$I.meta_ad_accounts
          ADD COLUMN IF NOT EXISTS lead_forms BOOLEAN NOT NULL DEFAULT FALSE,
          ADD COLUMN IF NOT EXISTS hook_key VARCHAR(64) NOT NULL DEFAULT '',
          ADD COLUMN IF NOT EXISTS leads_polled_at TIMESTAMP,
          ADD COLUMN IF NOT EXISTS leads_ok BOOLEAN NOT NULL DEFAULT FALSE,
          ADD COLUMN IF NOT EXISTS leads_detail TEXT NOT NULL DEFAULT ''
      $sql$, schema_rec.schema_name);
    END IF;
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %1$I.crm_lead_ads (
          lead_id VARCHAR(64) PRIMARY KEY,
          meta_lead_id VARCHAR(40) NOT NULL UNIQUE,
          ad_account_id VARCHAR(40) NOT NULL DEFAULT '',
          page_id VARCHAR(40) NOT NULL DEFAULT '',
          form_id VARCHAR(40) NOT NULL DEFAULT '',
          form_name VARCHAR(400) NOT NULL DEFAULT '',
          campaign_id VARCHAR(40) NOT NULL DEFAULT '',
          campaign_name VARCHAR(400) NOT NULL DEFAULT '',
          adset_id VARCHAR(40) NOT NULL DEFAULT '',
          adset_name VARCHAR(400) NOT NULL DEFAULT '',
          ad_id VARCHAR(40) NOT NULL DEFAULT '',
          ad_name VARCHAR(400) NOT NULL DEFAULT '',
          platform VARCHAR(20) NOT NULL DEFAULT '',
          organic BOOLEAN NOT NULL DEFAULT FALSE,
          consent BOOLEAN NOT NULL DEFAULT FALSE,
          consent_recorded BOOLEAN NOT NULL DEFAULT FALSE,
          answers JSONB NOT NULL DEFAULT '{}'::jsonb,
          meta_created_at TIMESTAMP,
          created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)
    $sql$, schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS crm_lead_ads_campaign_idx ON %I.crm_lead_ads (campaign_id)', schema_rec.schema_name);
  END LOOP;
END
$mig$;
