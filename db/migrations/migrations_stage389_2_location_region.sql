-- ---------------------------------------------------------------------------
-- 389.2 (user, 2026-12-01: "multi store selection, region wise, statewise,
-- all store. it is everywhere of erp where store selection present"):
-- Location gains a Region (North, West 1, Mumbai metro - whatever the
-- business calls its groups of stores). The store picker (389.1) offers
-- "Add a region" beside "Add a state", which ticks every store of that
-- region at once. Free text, as State's neighbour Planning Cluster is: a
-- region is the business's own word, not a master.
--
-- Additive and idempotent: one new field row, replayed into every tenant
-- schema. No stored value changes; a store with no region is simply not in
-- any region's list.
-- ---------------------------------------------------------------------------
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
     WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN NOT EXISTS (
      SELECT 1 FROM information_schema.tables
      WHERE table_schema = schema_rec.schema_name AND table_name = 'doctype_fields');

    -- ON CONFLICT keeps a field a tenant already has.
    EXECUTE format($sql$
      INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
      VALUES ('Location', 'region', 'Region', 'Data', FALSE, NULL, 26)
      ON CONFLICT (doctype_name, fieldname) DO NOTHING
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
