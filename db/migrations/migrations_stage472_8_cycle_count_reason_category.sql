-- ---------------------------------------------------------------------------
-- Item 472.8 (found recording the stock count video, ask 472, 2026-12-05).
--
-- A cycle count difference posts only with a reason of category "Cycle Count
-- Variance" (SetCycleCountVarianceReason, PostCycleCountAdjustment). The
-- category was added by migrations_stage26_5_wms_enterprise.sql, but
-- migrations_stage26_12_3_pick_pack.sql runs after it and sets the whole
-- category list again without it. So the Reason Code form never offered the
-- category, no count reason could be made, and no count difference could post.
--
-- "Cycle Count Variance" joins the Reason Code categories again. Metadata
-- only: nothing in client data changes. Additive and idempotent, replayed into
-- every tenant schema.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN NOT EXISTS (
      SELECT 1 FROM information_schema.tables
       WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_fields');

    EXECUTE format($sql$
      UPDATE %1$I.doctype_fields
         SET options = COALESCE(NULLIF(options, '') || ',', '') || 'Cycle Count Variance'
       WHERE doctype_name = 'ReasonCode' AND fieldname = 'category'
         AND position('Cycle Count Variance' in COALESCE(options, '')) = 0$sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
