-- ---------------------------------------------------------------------------
-- Item 332.16 (ask 355, "Build phase 3 and redraw what is required"): store
-- pickup and ship-to-store (engines/oms_store_pickup.go).
--
-- Declares the pickup fields so the list API can filter on them: the Pickup
-- page lists orders by pickup_status, and a task shows the store it is for.
-- The values are written by the engine; nothing here changes a stored record.
--
-- Additive and idempotent, replayed into every tenant schema (tenant_default
-- included, so a new client gets it).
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
      INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
        ('SalesOrder',      'pickup_store',  'Pickup at store', 'Link', FALSE, 'Location', 102),
        ('SalesOrder',      'pickup_status', 'Pickup',          'Data', FALSE, NULL,       103),
        ('FulfillmentTask', 'pickup_store',  'Pickup at store', 'Link', FALSE, 'Location', 91),
        ('FulfillmentTask', 'pickup_leg',    'Pickup leg',      'Data', FALSE, NULL,       92)
      ON CONFLICT (doctype_name, fieldname) DO NOTHING
    $sql$, schema_rec.schema_name);
  END LOOP;
END
$mig$;
