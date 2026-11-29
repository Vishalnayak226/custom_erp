-- ---------------------------------------------------------------------------
-- Items 323.3-323.29 (asks 323 and 331, 2026-11-28): inventory planning.
-- Named for 323.4, the first item that needs a table.
--
-- Tables (each starts empty; nothing in client data changes):
--   inventory_daily_position  323.4  closing stock per day, item and location;
--                                    a stockout day is unknown demand, not zero
--   planning_runs             323.11 one row per planning run (idempotent per
--                                    tenant + day + scope)
--   planning_exclusions       323.3  readiness exceptions a planner excluded
--                                    by name, with a reason
--   planning_demand_daily     323.16 cleaned daily demand per item x location
--   planning_forecast         323.18 the latest forecast per item x location
--   planning_backtest         323.19 back-test scores per group and method
--   pos_lost_sales            323.17 "Asked, not in stock" at the till
--   planning_override_days    323.22 an override next to the model, per day
--
-- Record types: PlanningPolicy (323.10), PlanningEvent (323.20) and
-- ForecastOverride (323.22). New fields: Location store_cluster (323.10) and
-- lost_sales_capture (323.17, off unless switched on), Item analogue_item
-- (323.21), Budget legal_entity and item_category (323.27, open-to-buy).
--
-- Additive and idempotent, replayed into every tenant schema; an existing
-- field or permission a client changed is left as it is (DO NOTHING).
-- ---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS tenant_default.inventory_daily_position (
  day            DATE         NOT NULL,
  sku            VARCHAR(100) NOT NULL,
  location_code  VARCHAR(100) NOT NULL,
  on_hand        NUMERIC      NOT NULL DEFAULT 0,
  available      NUMERIC      NOT NULL DEFAULT 0,
  stockout       BOOLEAN      NOT NULL DEFAULT FALSE,
  source         VARCHAR(20)  NOT NULL DEFAULT 'snapshot', -- snapshot | rebuild
  PRIMARY KEY (day, sku, location_code)
);
CREATE INDEX IF NOT EXISTS idx_inventory_daily_position_item ON tenant_default.inventory_daily_position (sku, location_code, day);

CREATE TABLE IF NOT EXISTS tenant_default.planning_runs (
  id              VARCHAR(64)  PRIMARY KEY,
  idem_key        VARCHAR(160) NOT NULL UNIQUE,
  run_date        DATE         NOT NULL,
  scope           VARCHAR(100) NOT NULL DEFAULT '',
  status          VARCHAR(20)  NOT NULL DEFAULT 'Running', -- Running | Done | Failed
  as_of           TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
  finished_at     TIMESTAMPTZ,
  policy_version  VARCHAR(64)  NOT NULL DEFAULT '',
  model_version   VARCHAR(64)  NOT NULL DEFAULT '',
  counts          JSONB        NOT NULL DEFAULT '{}'::jsonb,
  exceptions      JSONB        NOT NULL DEFAULT '[]'::jsonb,
  error           TEXT         NOT NULL DEFAULT '',
  started_by      VARCHAR(100) NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_planning_runs_date ON tenant_default.planning_runs (run_date DESC, as_of DESC);

CREATE TABLE IF NOT EXISTS tenant_default.planning_exclusions (
  kind           VARCHAR(40)  NOT NULL,
  location_code  VARCHAR(100) NOT NULL DEFAULT '',
  sku            VARCHAR(100) NOT NULL DEFAULT '',
  reason         TEXT         NOT NULL,
  excluded_by    VARCHAR(100) NOT NULL,
  excluded_at    TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (kind, location_code, sku)
);

CREATE TABLE IF NOT EXISTS tenant_default.planning_demand_daily (
  day            DATE         NOT NULL,
  sku            VARCHAR(100) NOT NULL,
  location_code  VARCHAR(100) NOT NULL,
  sales          NUMERIC      NOT NULL DEFAULT 0,
  returns        NUMERIC      NOT NULL DEFAULT 0,
  cancels        NUMERIC      NOT NULL DEFAULT 0,
  lost           NUMERIC      NOT NULL DEFAULT 0,
  flag           VARCHAR(20)  NOT NULL DEFAULT '', -- '' | stockout | event | outlier
  PRIMARY KEY (day, sku, location_code)
);
CREATE INDEX IF NOT EXISTS idx_planning_demand_daily_loc ON tenant_default.planning_demand_daily (location_code, sku, day);

CREATE TABLE IF NOT EXISTS tenant_default.planning_forecast (
  sku            VARCHAR(100) NOT NULL,
  location_code  VARCHAR(100) NOT NULL,
  method         VARCHAR(40)  NOT NULL,
  level          VARCHAR(40)  NOT NULL DEFAULT 'item',
  daily_rate     NUMERIC      NOT NULL DEFAULT 0,  -- mean of path: what planning uses
  model_rate     NUMERIC      NOT NULL DEFAULT 0,  -- before an override
  override_code  VARCHAR(64)  NOT NULL DEFAULT '',
  path           JSONB        NOT NULL DEFAULT '[]'::jsonb, -- one value a day from today, events applied
  sigma_daily    NUMERIC      NOT NULL DEFAULT 0,
  confidence     VARCHAR(10)  NOT NULL DEFAULT 'normal',
  model_version  VARCHAR(64)  NOT NULL DEFAULT '',
  computed_at    TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (sku, location_code)
);
CREATE INDEX IF NOT EXISTS idx_planning_forecast_loc ON tenant_default.planning_forecast (location_code);

CREATE TABLE IF NOT EXISTS tenant_default.planning_backtest (
  id             BIGSERIAL    PRIMARY KEY,
  model_version  VARCHAR(64)  NOT NULL,
  grp            VARCHAR(200) NOT NULL,
  method         VARCHAR(40)  NOT NULL,
  series         INT          NOT NULL DEFAULT 0,
  origins        INT          NOT NULL DEFAULT 0,
  mae            NUMERIC      NOT NULL DEFAULT 0,
  bias           NUMERIC      NOT NULL DEFAULT 0,
  wape           NUMERIC      NOT NULL DEFAULT 0,
  mase           NUMERIC      NOT NULL DEFAULT 0,
  chosen         BOOLEAN      NOT NULL DEFAULT FALSE,
  computed_at    TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_planning_backtest_version ON tenant_default.planning_backtest (model_version, grp);

CREATE TABLE IF NOT EXISTS tenant_default.pos_lost_sales (
  id              BIGSERIAL    PRIMARY KEY,
  sku             VARCHAR(100) NOT NULL,
  location_code   VARCHAR(100) NOT NULL,
  qty             NUMERIC      NOT NULL DEFAULT 1,
  substitute_sku  VARCHAR(100) NOT NULL DEFAULT '',
  recorded_by     VARCHAR(100) NOT NULL DEFAULT '',
  created_at      TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_pos_lost_sales_item ON tenant_default.pos_lost_sales (sku, location_code, created_at);

-- 323.22: what an approved override said each day next to what the model
-- said, and later what sold, so the override can be scored against the model.
CREATE TABLE IF NOT EXISTS tenant_default.planning_override_days (
  day            DATE         NOT NULL,
  override_code  VARCHAR(64)  NOT NULL,
  series         INT          NOT NULL DEFAULT 0,
  model_qty      NUMERIC      NOT NULL DEFAULT 0,
  override_qty   NUMERIC      NOT NULL DEFAULT 0,
  actual_qty     NUMERIC,
  PRIMARY KEY (day, override_code)
);

-- 323.11 and 323.23: what the latest run planned for each item x location -
-- the policy, lead time, safety stock (typed and computed), target, position
-- and need. The safety stock check, simulator and KPIs read it.
CREATE TABLE IF NOT EXISTS tenant_default.planning_targets (
  sku              VARCHAR(100) NOT NULL,
  location_code    VARCHAR(100) NOT NULL,
  run_id           VARCHAR(64)  NOT NULL,
  policy_level     VARCHAR(40)  NOT NULL DEFAULT '',
  policy_code      VARCHAR(100) NOT NULL DEFAULT '',
  policy_type      VARCHAR(40)  NOT NULL DEFAULT '',
  lead_days        NUMERIC      NOT NULL DEFAULT 0,
  lead_sd          NUMERIC      NOT NULL DEFAULT 0,
  lead_source      VARCHAR(100) NOT NULL DEFAULT '',
  review_days      INT          NOT NULL DEFAULT 0,
  rate             NUMERIC      NOT NULL DEFAULT 0,
  sigma            NUMERIC      NOT NULL DEFAULT 0,
  safety_mode      VARCHAR(20)  NOT NULL DEFAULT '',
  safety_typed     INT          NOT NULL DEFAULT 0,
  safety_computed  INT          NOT NULL DEFAULT 0,
  safety_used      INT          NOT NULL DEFAULT 0,
  safety_basis     VARCHAR(60)  NOT NULL DEFAULT '',
  service_typed    NUMERIC      NOT NULL DEFAULT 0,
  display_floor    INT          NOT NULL DEFAULT 0,
  reorder_at       NUMERIC      NOT NULL DEFAULT 0,
  target           NUMERIC      NOT NULL DEFAULT 0,
  position         NUMERIC      NOT NULL DEFAULT 0,
  need             NUMERIC      NOT NULL DEFAULT 0,
  unit_cost        NUMERIC      NOT NULL DEFAULT 0,
  computed_at      TIMESTAMPTZ  NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (sku, location_code)
);
CREATE INDEX IF NOT EXISTS idx_planning_targets_loc ON tenant_default.planning_targets (location_code);

INSERT INTO tenant_default.doctype_meta (name, module, module_key, document_type) VALUES
('PlanningPolicy', 'Inventory', 'inventory', 'Master'),
('PlanningEvent', 'Inventory', 'inventory', 'Master'),
('ForecastOverride', 'Inventory', 'inventory', 'Master')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields
    (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('PlanningPolicy', 'code', 'Policy Code', 'Data', TRUE, NULL, 1),
('PlanningPolicy', 'scope_type', 'Applies To', 'Select', TRUE, 'All,Legal entity,Category,Product family,Cluster,Location', 2),
('PlanningPolicy', 'scope_value', 'Scope Value', 'Data', FALSE, NULL, 3),
('PlanningPolicy', 'policy_type', 'Policy Type', 'Select', TRUE, 'Min-max,Reorder point,One-for-one,Order only,Launch,Manual/exit', 4),
('PlanningPolicy', 'min_qty', 'Minimum', 'Number', FALSE, NULL, 5),
('PlanningPolicy', 'max_qty', 'Maximum', 'Number', FALSE, NULL, 6),
('PlanningPolicy', 'display_floor', 'Display Floor', 'Number', FALSE, NULL, 7),
('PlanningPolicy', 'review_days', 'Review Days', 'Number', FALSE, NULL, 8),
('PlanningPolicy', 'service_target', 'Service Target %', 'Number', FALSE, NULL, 9),
('PlanningPolicy', 'lead_time_days', 'Lead Time Override (days)', 'Number', FALSE, NULL, 10),
('PlanningPolicy', 'moq', 'Minimum Order Qty', 'Number', FALSE, NULL, 11),
('PlanningPolicy', 'order_multiple', 'Order Multiple', 'Number', FALSE, NULL, 12),
('PlanningPolicy', 'safety_mode', 'Safety Stock', 'Select', FALSE, 'Typed,Computed', 13),
('PlanningPolicy', 'safety_stock_qty', 'Safety Stock Qty', 'Number', FALSE, NULL, 14),
('PlanningPolicy', 'slow_days', 'Slow After (days)', 'Number', FALSE, NULL, 15),
('PlanningPolicy', 'dead_days', 'Dead After (days)', 'Number', FALSE, NULL, 16),
('PlanningPolicy', 'holding_cost_pct', 'Holding Cost % a Year', 'Number', FALSE, NULL, 17),
('PlanningPolicy', 'shortage_cost', 'Shortage Cost per Unit', 'Number', FALSE, NULL, 18),
('PlanningPolicy', 'min_order_value', 'Minimum Order Value', 'Number', FALSE, NULL, 19),
('PlanningPolicy', 'reject_allowance_pct', 'Reject Allowance %', 'Number', FALSE, NULL, 20),
('PlanningPolicy', 'valid_from', 'From', 'Date', FALSE, NULL, 21),
('PlanningPolicy', 'valid_to', 'To', 'Date', FALSE, NULL, 22),
('PlanningPolicy', 'status', 'Status', 'Select', TRUE, 'Active,Inactive', 23),
('PlanningPolicy', 'fill_rate_target', 'Fill Rate Target %', 'Number', FALSE, NULL, 24),
('PlanningEvent', 'code', 'Event Code', 'Data', TRUE, NULL, 1),
('PlanningEvent', 'name', 'Name', 'Data', TRUE, NULL, 2),
('PlanningEvent', 'source', 'Source', 'Select', TRUE, 'Manual,Campaign,POS offer', 3),
('PlanningEvent', 'scope_type', 'Applies To', 'Select', TRUE, 'All,Legal entity,Category,Product family,Cluster,Location,Item', 4),
('PlanningEvent', 'scope_value', 'Scope Value', 'Data', FALSE, NULL, 5),
('PlanningEvent', 'start_date', 'From', 'Date', TRUE, NULL, 6),
('PlanningEvent', 'end_date', 'To', 'Date', TRUE, NULL, 7),
('PlanningEvent', 'uplift_pct', 'Uplift %', 'Number', TRUE, NULL, 8),
('PlanningEvent', 'status', 'Status', 'Select', TRUE, 'Active,Inactive', 9),
('ForecastOverride', 'code', 'Override Code', 'Data', TRUE, NULL, 1),
('ForecastOverride', 'scope_type', 'Applies To', 'Select', TRUE, 'Item,Product family,Category', 2),
('ForecastOverride', 'scope_value', 'Scope Value', 'Data', TRUE, NULL, 3),
('ForecastOverride', 'location_code', 'Location (blank = all)', 'Data', FALSE, NULL, 4),
('ForecastOverride', 'daily_rate', 'Daily Demand (blank = keep)', 'Number', FALSE, NULL, 5),
('ForecastOverride', 'change_pct', 'Change %', 'Number', FALSE, NULL, 6),
('ForecastOverride', 'reason', 'Reason', 'Data', TRUE, NULL, 7),
('ForecastOverride', 'expires_on', 'Expires', 'Date', TRUE, NULL, 8),
('ForecastOverride', 'approved_by', 'Approved By', 'Data', FALSE, NULL, 9),
('ForecastOverride', 'status', 'Status', 'Select', TRUE, 'Draft,Pending Approval,Approved,Rejected,Inactive', 10),
('ForecastOverride', 'approved_on', 'Approved On', 'Date', FALSE, NULL, 11),
('Location', 'store_cluster', 'Planning Cluster', 'Data', FALSE, NULL, 47),
('Location', 'lost_sales_capture', 'Asked, Not in Stock', 'Select', FALSE, 'No,Yes', 48),
('Item', 'analogue_item', 'Forecast Like', 'Link', FALSE, 'Item', 153),
('Budget', 'legal_entity', 'Legal Entity (open-to-buy)', 'Link', FALSE, 'LegalEntity', 8),
('Budget', 'item_category', 'Item Category (open-to-buy)', 'Data', FALSE, NULL, 9)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_planning_policy_code
    ON tenant_default.documents (UPPER(data->>'code'))
    WHERE doctype = 'PlanningPolicy' AND deleted_at IS NULL;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'PlanningPolicy', TRUE, TRUE, TRUE, TRUE),
('Store Manager', 'PlanningPolicy', TRUE, FALSE, FALSE, FALSE),
('HR/Admin', 'PlanningEvent', TRUE, TRUE, TRUE, TRUE),
('Store Manager', 'PlanningEvent', TRUE, FALSE, FALSE, FALSE),
('HR/Admin', 'ForecastOverride', TRUE, TRUE, TRUE, TRUE),
('Store Manager', 'ForecastOverride', TRUE, TRUE, TRUE, FALSE)
ON CONFLICT (role, doctype_name) DO NOTHING;

-- 323.22: an override is approved through the maker-checker engine.
DO $seed$
BEGIN
  IF to_regclass('tenant_default.approval_rules') IS NOT NULL THEN
    INSERT INTO tenant_default.approval_rules (doctype, min_amount, max_amount, required_role)
    VALUES ('ForecastOverride', 0, NULL, 'Store Manager')
    ON CONFLICT (doctype, min_amount) DO NOTHING;
  END IF;
END
$seed$;

DO $mig$
DECLARE
  schema_rec RECORD;
  t TEXT;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
     WHERE schema_name LIKE 'tenant\_%' ESCAPE '\' AND schema_name <> 'tenant_default'
  LOOP
    CONTINUE WHEN to_regclass(format('%I.doctype_meta', schema_rec.schema_name)) IS NULL;

    FOREACH t IN ARRAY ARRAY['inventory_daily_position', 'planning_runs', 'planning_exclusions',
                             'planning_demand_daily', 'planning_forecast', 'planning_backtest', 'pos_lost_sales',
                             'planning_override_days', 'planning_targets']
    LOOP
      EXECUTE format('CREATE TABLE IF NOT EXISTS %I.%I (LIKE tenant_default.%I INCLUDING ALL)', schema_rec.schema_name, t, t);
    END LOOP;

    EXECUTE format($f$
      INSERT INTO %I.doctype_meta (name, module, module_key, document_type)
      SELECT name, module, module_key, document_type FROM tenant_default.doctype_meta
       WHERE name IN ('PlanningPolicy', 'PlanningEvent', 'ForecastOverride')
      ON CONFLICT (name) DO NOTHING
    $f$, schema_rec.schema_name);

    EXECUTE format($f$
      INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
      SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
       WHERE doctype_name IN ('PlanningPolicy', 'PlanningEvent', 'ForecastOverride')
          OR (doctype_name = 'Location' AND fieldname IN ('store_cluster', 'lost_sales_capture'))
          OR (doctype_name = 'Item' AND fieldname = 'analogue_item')
          OR (doctype_name = 'Budget' AND fieldname IN ('legal_entity', 'item_category'))
      ON CONFLICT (doctype_name, fieldname) DO NOTHING
    $f$, schema_rec.schema_name);

    EXECUTE format($f$
      INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
      SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
       WHERE doctype_name IN ('PlanningPolicy', 'PlanningEvent', 'ForecastOverride')
      ON CONFLICT (role, doctype_name) DO NOTHING
    $f$, schema_rec.schema_name);

    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($f$
        CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_planning_policy_code
            ON %I.documents (UPPER(data->>'code'))
         WHERE doctype = 'PlanningPolicy' AND deleted_at IS NULL
      $f$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.approval_rules', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($f$
        INSERT INTO %I.approval_rules (doctype, min_amount, max_amount, required_role)
        VALUES ('ForecastOverride', 0, NULL, 'Store Manager')
        ON CONFLICT (doctype, min_amount) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
