-- ---------------------------------------------------------------------------
-- 474.7 (owner, 2026-12-06, "Approved"): the client's own words for
-- Reports › Ask, and the questions Ask could not read.
--
-- ask_words: a word or short phrase and what Ask reads instead ("topp" ->
-- "top selling product"), taught by an admin on Reports › Ask words.
--
-- ask_unread: a question Ask could not read, kept so an admin can teach a
-- word for it. The question only (long numbers hidden by the engine), no user,
-- one row per question with how often and when last; rows older than 30 days
-- are removed as new ones arrive.
--
-- Both are new and empty: nothing changes on deploy.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %I.ask_words (
        word       VARCHAR(60)  PRIMARY KEY,
        meaning    VARCHAR(200) NOT NULL,
        created_by VARCHAR(100) NOT NULL DEFAULT '',
        created_at TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
      )
    $sql$, schema_rec.schema_name);

    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %I.ask_unread (
        question   VARCHAR(300) PRIMARY KEY,
        times      INT          NOT NULL DEFAULT 1,
        last_asked TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
      )
    $sql$, schema_rec.schema_name);

    EXECUTE format($sql$
      CREATE INDEX IF NOT EXISTS ask_unread_last_asked ON %I.ask_unread (last_asked)
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
