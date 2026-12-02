-- ---------------------------------------------------------------------------
-- Item 397.4 (ask 416): coupon on purchase. engines/crm_coupon_rewards.go.
--
--   * CouponOnPurchase: a rule that gives a paid bill of Rs X or more one
--     coupon for the customer's next visit. Optionally only lines of chosen
--     brands or categories count, and only at chosen stores. The coupon has a
--     value, starts after N days and is valid for M days; it is sent on
--     WhatsApp (or SMS, Email, or not at all) when the customer agreed.
--   * Set up by HR/Admin (CRM > Coupon on purchase); Store Manager reads.
--
-- Additive and idempotent; every tenant schema. No rule ships, so nothing
-- changes until a client adds one. No existing record is touched.
-- ---------------------------------------------------------------------------
INSERT INTO tenant_default.doctype_meta (name, module, document_type, module_key) VALUES
('CouponOnPurchase', 'CRM', 'Master', 'crm_loyalty')
ON CONFLICT (name) DO NOTHING;

INSERT INTO tenant_default.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order) VALUES
('CouponOnPurchase', 'name',              'Name',                        'Data',   TRUE,  NULL, 1),
('CouponOnPurchase', 'min_bill',          'Bill of Rs or more',          'Number', TRUE,  NULL, 2),
('CouponOnPurchase', 'brands',            'Brands (optional)',           'Data',   FALSE, NULL, 3),
('CouponOnPurchase', 'categories',        'Categories (optional)',       'Data',   FALSE, NULL, 4),
('CouponOnPurchase', 'stores',            'Stores (optional)',           'Data',   FALSE, NULL, 5),
('CouponOnPurchase', 'discount_type',     'Coupon type',                 'Select', TRUE,  'Flat,Percentage', 6),
('CouponOnPurchase', 'discount_value',    'Coupon value',                'Number', TRUE,  NULL, 7),
('CouponOnPurchase', 'max_discount',      'Max discount Rs (optional)',  'Number', FALSE, NULL, 8),
('CouponOnPurchase', 'next_min_bill',     'Next bill min Rs (optional)', 'Number', FALSE, NULL, 9),
('CouponOnPurchase', 'starts_after_days', 'Starts after days',           'Number', FALSE, NULL, 10),
('CouponOnPurchase', 'valid_days',        'Valid for days',              'Number', TRUE,  NULL, 11),
('CouponOnPurchase', 'send_on',           'Send on',                     'Select', FALSE, 'WhatsApp,SMS,Email,None', 12),
('CouponOnPurchase', 'template_id',       'Message template (optional)', 'Data',   FALSE, NULL, 13),
('CouponOnPurchase', 'status',            'Status',                      'Select', TRUE,  'Active,Paused', 14)
ON CONFLICT (doctype_name, fieldname) DO NOTHING;

INSERT INTO tenant_default.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete) VALUES
('HR/Admin', 'CouponOnPurchase', TRUE, TRUE, TRUE, TRUE),
('Super Admin', 'CouponOnPurchase', TRUE, TRUE, TRUE, TRUE),
('Store Manager', 'CouponOnPurchase', TRUE, FALSE, FALSE, FALSE)
ON CONFLICT (role, doctype_name) DO NOTHING;

DO $mig$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata WHERE schema_name LIKE 'tenant\_%' ESCAPE '\'
  LOOP
    CONTINUE WHEN schema_rec.schema_name = 'tenant_default';
    CONTINUE WHEN to_regclass(format('%I.doctype_meta', schema_rec.schema_name)) IS NULL;

    EXECUTE format($f$
      INSERT INTO %I.doctype_meta (name, module, document_type, module_key)
      SELECT name, module, document_type, module_key FROM tenant_default.doctype_meta
       WHERE name = 'CouponOnPurchase'
      ON CONFLICT (name) DO NOTHING
    $f$, schema_rec.schema_name);
    EXECUTE format($f$
      INSERT INTO %I.doctype_fields (doctype_name, fieldname, label, fieldtype, mandatory, options, display_order)
      SELECT doctype_name, fieldname, label, fieldtype, mandatory, options, display_order FROM tenant_default.doctype_fields
       WHERE doctype_name = 'CouponOnPurchase'
      ON CONFLICT (doctype_name, fieldname) DO NOTHING
    $f$, schema_rec.schema_name);
    IF to_regclass(format('%I.role_permissions', schema_rec.schema_name)) IS NOT NULL THEN
      EXECUTE format($f$
        INSERT INTO %I.role_permissions (role, doctype_name, allow_read, allow_create, allow_update, allow_delete)
        SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM tenant_default.role_permissions
         WHERE doctype_name = 'CouponOnPurchase'
        ON CONFLICT (role, doctype_name) DO NOTHING
      $f$, schema_rec.schema_name);
    END IF;
  END LOOP;
END
$mig$;
