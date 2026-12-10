-- ---------------------------------------------------------------------------
-- 481.1c (owner, 2026-12-10, both recommended answers approved): a paid AI
-- photo is never lost and never paid for twice.
--
-- ai_photo_attempts: one row per call to the AI portal, written before the
-- call. status:
--   Calling  the call is out (a row left here by a stopped server is Unknown)
--   Paid     the portal answered with a photo; photo holds it until it is saved
--   Saved    the photo is a ProductMedia draft (media_id); photo is cleared
--   Failed   the portal refused; nothing was paid
--   Lost     paid, but the photo could not be used or downloaded
--   Unknown  the call was cut off; it may have been paid. Never retried by itself.
--   Retried  an Unknown one made again by hand
-- A month's AI usage counts Paid and Lost rows with the saved photos.
--
-- New and empty: nothing changes on deploy.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %I.ai_photo_attempts (
        id            BIGSERIAL    PRIMARY KEY,
        job_id        TEXT         NOT NULL DEFAULT '',
        item          TEXT         NOT NULL,
        owner_doctype TEXT         NOT NULL DEFAULT '',
        instruction   TEXT         NOT NULL,
        source_media  TEXT         NOT NULL DEFAULT '',
        model         TEXT         NOT NULL DEFAULT '',
        maker         TEXT         NOT NULL DEFAULT '',
        status        VARCHAR(20)  NOT NULL,
        photo         BYTEA,
        tokens_in     BIGINT       NOT NULL DEFAULT 0,
        tokens_out    BIGINT       NOT NULL DEFAULT 0,
        tokens        BIGINT       NOT NULL DEFAULT 0,
        cost_usd      DOUBLE PRECISION,
        month         VARCHAR(7)   NOT NULL,
        media_id      TEXT         NOT NULL DEFAULT '',
        reason        TEXT         NOT NULL DEFAULT '',
        created_by    TEXT         NOT NULL DEFAULT '',
        created_at    TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
        updated_at    TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
      )
    $sql$, schema_rec.schema_name);

    EXECUTE format($sql$
      CREATE INDEX IF NOT EXISTS ai_photo_attempts_item ON %I.ai_photo_attempts (item, instruction, status)
    $sql$, schema_rec.schema_name);

    EXECUTE format($sql$
      CREATE INDEX IF NOT EXISTS ai_photo_attempts_month ON %I.ai_photo_attempts (month, status)
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
