-- ---------------------------------------------------------------------------
-- Ask 403 (items 403.1-403.4, 403.9, 397.2) - coupon rules.
--
--   * Voucher gains limits and a bill scope, all optional; blank keeps
--     today's behaviour: max_discount (caps a % coupon, Rs), uses_per_customer,
--     min_bill (Rs), stores / cities / brands / categories (comma lists) and
--     not_with_offers (the coupon or the bill's offers, whichever is lower).
--   * Status gains Paused, Ended, Draft and Pending Approval. Pending Approval
--     and Exhausted are set by the engine only (approval, redemption).
--     The options are changed only where they are still the shipped list.
--   * New strict moves: pause and resume, end from any live state, and a draft
--     goes live or is ended. A coupon waiting for approval moves only by the
--     approval decision.
--   * voucher_redemptions: one row per use (code, bill), the discount given and
--     the campaign it came from. Uses per customer and a campaign's discount
--     budget are counted from it, going forward from this release.
--   * 403.9: the code field reads "Coupon code" (only where it still has the
--     shipped label). The record type stays Voucher.
--
-- Additive and idempotent, replayed into every tenant schema.
-- ---------------------------------------------------------------------------

-- 1. Transition rules in tenant_default (copied to every client below).
INSERT INTO tenant_default.documents (id, doctype, data, status, created_by)
SELECT
  'STR-Voucher-' || v.from_status || '-' || v.to_status,
  'StatusTransitionRule',
  jsonb_build_object(
    'code',                 'STR-Voucher-' || v.from_status || '-' || v.to_status,
    'entity',               'Voucher',
    'from_status',          v.from_status,
    'to_status',            v.to_status,
    'allowed',              'Yes',
    'requires_reason_code', 'No',
    'status',               'Active'
  ),
  'Active',
  'system'
FROM (VALUES
  ('Active',   'Paused'),
  ('Paused',   'Active'),
  ('Active',   'Ended'),
  ('Paused',   'Ended'),
  ('Inactive', 'Ended'),
  ('Expired',  'Ended'),
  ('Draft',    'Active'),
  ('Draft',    'Ended')
) AS v(from_status, to_status)
ON CONFLICT (id) DO NOTHING;

-- 2. Every tenant schema: fields, status options, rules, redemption log.
DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    IF to_regclass(format('%I.doctype_fields', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($sql$
        INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
        VALUES
          ('Voucher', 'max_discount',      'Max discount Rs (optional)',     'Number', FALSE, NULL, 10),
          ('Voucher', 'min_bill',          'Min bill Rs (optional)',         'Number', FALSE, NULL, 11),
          ('Voucher', 'uses_per_customer', 'Uses per customer (optional)',   'Number', FALSE, NULL, 12),
          ('Voucher', 'stores',            'Stores (optional)',              'Data',   FALSE, NULL, 13),
          ('Voucher', 'cities',            'Cities (optional)',              'Data',   FALSE, NULL, 14),
          ('Voucher', 'brands',            'Brands (optional)',              'Data',   FALSE, NULL, 15),
          ('Voucher', 'categories',        'Categories (optional)',          'Data',   FALSE, NULL, 16),
          ('Voucher', 'not_with_offers',   'Not with offers',                'Check',  FALSE, NULL, 17)
        ON CONFLICT (doctype_name, fieldname) DO NOTHING
      $sql$, schema_rec.schema_name);

      EXECUTE format($sql$
        UPDATE %I.doctype_fields
           SET options = 'Active,Paused,Ended,Draft,Pending Approval,Inactive,Expired,Exhausted'
         WHERE doctype_name = 'Voucher' AND fieldname = 'status'
           AND options = 'Active,Inactive,Expired,Exhausted'
      $sql$, schema_rec.schema_name);

      EXECUTE format($sql$
        UPDATE %I.doctype_fields SET label = 'Coupon code'
         WHERE doctype_name = 'Voucher' AND fieldname = 'code' AND label = 'Voucher Code'
      $sql$, schema_rec.schema_name);
    END IF;

    IF to_regclass(format('%I.documents', schema_rec.schema_name)) IS NULL THEN
      CONTINUE;
    END IF;

    IF schema_rec.schema_name <> 'tenant_default' THEN
      EXECUTE format($sql$
        INSERT INTO %I.documents (id, doctype, data, status, created_by)
        SELECT id, doctype, data, status, created_by
          FROM tenant_default.documents
         WHERE doctype = 'StatusTransitionRule' AND created_by = 'system'
           AND data->>'entity' = 'Voucher'
        ON CONFLICT (id) DO NOTHING
      $sql$, schema_rec.schema_name);
    END IF;

    EXECUTE format($sql$
      CREATE TABLE IF NOT EXISTS %I.voucher_redemptions (
        id             BIGSERIAL    PRIMARY KEY,
        code           VARCHAR(100) NOT NULL,
        customer_id    VARCHAR(100),
        ref_id         VARCHAR(120) NOT NULL,
        channel        VARCHAR(20)  NOT NULL DEFAULT '',
        discount_paise BIGINT       NOT NULL DEFAULT 0,
        campaign_id    VARCHAR(100),
        created_at     TIMESTAMP    NOT NULL DEFAULT NOW(),
        UNIQUE (code, ref_id)
      )
    $sql$, schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS voucher_redemptions_customer_idx ON %I.voucher_redemptions (code, customer_id)', schema_rec.schema_name);
    EXECUTE format('CREATE INDEX IF NOT EXISTS voucher_redemptions_campaign_idx ON %I.voucher_redemptions (campaign_id) WHERE campaign_id IS NOT NULL', schema_rec.schema_name);
  END LOOP;
END
$mig$;
