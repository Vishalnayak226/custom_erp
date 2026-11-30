-- ---------------------------------------------------------------------------
-- Item 332.12 (ask 343, "All recommended approved, build phase 2"): the Best
-- Score allocation strategy (engines/oms_best_score.go).
--
-- AllocationRule.strategy gains Best Score, before Manual. Only a field still
-- at its shipped options is changed - a client that edited the list keeps its
-- own. Every strategy already in the list stays, so no stored rule loses its
-- option.
--
-- Additive and idempotent, replayed into every tenant schema (tenant_default
-- included, so a new client gets it). No stored value changes.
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
      UPDATE %I.doctype_fields SET options = 'Highest ATS,Nearest Pincode,Lowest Workload,Oldest Stock,Split Shipment,Best Score,Manual'
       WHERE doctype_name = 'AllocationRule' AND fieldname = 'strategy'
         AND options = 'Highest ATS,Nearest Pincode,Lowest Workload,Oldest Stock,Split Shipment,Manual'
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
