-- Item 329.4: index a document's ledger lines.
--
-- Every taxed till sale reads back what it credited to revenue
-- (engines/posting_groups_returns.go cartRevenueAccounts) with
-- `WHERE document_type = 'POSCart' AND document_id = $1`, inside the posting
-- transaction. No index covered those columns, so each sale scanned the
-- tenant's whole gl_postings table and got slower as the ledger grew; the
-- 8-tenant load run on 2026-11-28 (ask 329) showed it. Bill, asset, GRN, POS
-- reconciliation and receipt checks read the ledger the same way.
--
-- Additive and safe to run twice. A plain CREATE INDEX (not CONCURRENTLY, which
-- cannot run inside a DO block) briefly blocks writes to each tenant's
-- gl_postings while it builds, like the other gl_postings index migrations.
CREATE INDEX IF NOT EXISTS idx_gl_postings_document
    ON tenant_default.gl_postings (document_type, document_id);

-- Every tenant schema already provisioned. New tenants get it from
-- tenant_default (engines/saas.go clones with LIKE ... INCLUDING ALL, which
-- copies indexes under generated names), so the guard matches the index by its
-- columns, not its name, as migrations_stage29_gl_postings_reporting_index.sql
-- explains.
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    IF to_regclass(format('%I.gl_postings', schema_rec.schema_name)) IS NOT NULL
       AND NOT EXISTS (
         SELECT 1 FROM pg_indexes
         WHERE schemaname = schema_rec.schema_name
           AND tablename  = 'gl_postings'
           AND indexdef LIKE '%(document_type, document_id)%'
       )
    THEN
      EXECUTE format(
        'CREATE INDEX idx_gl_postings_document ON %I.gl_postings (document_type, document_id)',
        schema_rec.schema_name
      );
    END IF;
  END LOOP;
END $mig$;
