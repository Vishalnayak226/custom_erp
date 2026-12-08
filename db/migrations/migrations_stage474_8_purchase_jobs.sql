-- ---------------------------------------------------------------------------
-- 474.8 (owner, 2026-12-06, "Approved"): Procurement › Purchase to Store.
--
-- purchase_jobs: one job per file started. A file of SKU / Qty / Price /
-- Store qty became one Draft purchase order (po_id) to a receiving warehouse,
-- and later one Draft transfer to the store (tagged with the job id as its
-- allocation run). request_key is the file's rows and the choices made, on
-- that day: the same file started twice opens the first job. lines is the
-- file as read, so the transfer can send the store its share.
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
      CREATE TABLE IF NOT EXISTS %I.purchase_jobs (
        id          VARCHAR(40)  PRIMARY KEY,
        request_key VARCHAR(64)  NOT NULL UNIQUE,
        vendor      VARCHAR(100) NOT NULL,
        warehouse   VARCHAR(100) NOT NULL,
        store       VARCHAR(100) NOT NULL DEFAULT '',
        po_id       VARCHAR(100) NOT NULL,
        file_name   VARCHAR(200) NOT NULL DEFAULT '',
        lines       JSONB        NOT NULL DEFAULT '[]'::jsonb,
        created_by  VARCHAR(100) NOT NULL DEFAULT '',
        created_at  TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
      )
    $sql$, schema_rec.schema_name);

    EXECUTE format($sql$
      CREATE INDEX IF NOT EXISTS purchase_jobs_created_at ON %I.purchase_jobs (created_at DESC)
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
