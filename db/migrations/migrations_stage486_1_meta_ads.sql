-- ---------------------------------------------------------------------------
-- Items 486.1 / 486.2: Meta ad accounts and their daily results.
-- engines/crm_meta_ads.go.
--
--   * meta_ad_accounts: one row per connected Meta ad account. The client
--     pastes a system-user access token from its own Business Manager; the
--     token (and the optional app secret) are encrypted with the channel
--     credential keyring and never returned by the API. Test fills name,
--     currency, time zone, token expiry and the granted permissions; the
--     nightly pull fills the last_pull_* columns.
--   * meta_ad_insights: Meta's own results per ad per day (spend,
--     impressions, reach, clicks, leads, Meta-reported purchases). A pull
--     replaces the rows of the days it read, so figures Meta revises later
--     are corrected by the next pull.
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
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %1$I.meta_ad_accounts (
          id VARCHAR(64) PRIMARY KEY,
          ad_account_id VARCHAR(40) NOT NULL UNIQUE,
          page_id VARCHAR(40) NOT NULL DEFAULT '',
          name VARCHAR(200) NOT NULL DEFAULT '',
          currency VARCHAR(8) NOT NULL DEFAULT '',
          time_zone VARCHAR(64) NOT NULL DEFAULT '',
          graph_version VARCHAR(10) NOT NULL DEFAULT '',
          secret BYTEA,
          status VARCHAR(20) NOT NULL DEFAULT 'Active',
          token_expires_at TIMESTAMP,
          scopes TEXT NOT NULL DEFAULT '',
          last_test_at TIMESTAMP,
          last_test_ok BOOLEAN NOT NULL DEFAULT FALSE,
          last_test_detail TEXT NOT NULL DEFAULT '',
          last_pull_at TIMESTAMP,
          last_pull_day DATE,
          last_pull_ok BOOLEAN NOT NULL DEFAULT FALSE,
          last_pull_detail TEXT NOT NULL DEFAULT '',
          next_pull_at TIMESTAMP,
          backfilled BOOLEAN NOT NULL DEFAULT FALSE,
          created_by VARCHAR(100) NOT NULL DEFAULT '',
          created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
          updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)
    $sql$, schema_rec.schema_name);
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %1$I.meta_ad_insights (
          ad_account_id VARCHAR(40) NOT NULL,
          day DATE NOT NULL,
          ad_id VARCHAR(40) NOT NULL,
          ad_name VARCHAR(400) NOT NULL DEFAULT '',
          adset_id VARCHAR(40) NOT NULL DEFAULT '',
          adset_name VARCHAR(400) NOT NULL DEFAULT '',
          campaign_id VARCHAR(40) NOT NULL DEFAULT '',
          campaign_name VARCHAR(400) NOT NULL DEFAULT '',
          currency VARCHAR(8) NOT NULL DEFAULT '',
          spend NUMERIC(14,2) NOT NULL DEFAULT 0,
          impressions BIGINT NOT NULL DEFAULT 0,
          reach BIGINT NOT NULL DEFAULT 0,
          clicks BIGINT NOT NULL DEFAULT 0,
          link_clicks BIGINT NOT NULL DEFAULT 0,
          leads INTEGER NOT NULL DEFAULT 0,
          purchases INTEGER NOT NULL DEFAULT 0,
          purchase_value NUMERIC(14,2) NOT NULL DEFAULT 0,
          pulled_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
          PRIMARY KEY (ad_account_id, day, ad_id))
    $sql$, schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS meta_ad_insights_day_idx ON %I.meta_ad_insights (day)', schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS meta_ad_insights_campaign_idx ON %I.meta_ad_insights (campaign_id, day)', schema_rec.schema_name);
  END LOOP;
END
$mig$;
