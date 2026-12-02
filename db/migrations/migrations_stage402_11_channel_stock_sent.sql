-- 402.11, 402.12: each channel listing keeps the stock last sent to the
-- marketplace and any refusal, so a scheduled push sends only what changed and
-- a push that would empty the shop is held (blueprint IP-01, IP-02, IP-05).
-- The Channel form gains its pause and release ticks, and a held push is a
-- ChannelSyncRun of its own status. Additive and safe to run twice.

ALTER TABLE tenant_default.channel_product_mapping ADD COLUMN IF NOT EXISTS last_sent_qty INTEGER;
ALTER TABLE tenant_default.channel_product_mapping ADD COLUMN IF NOT EXISTS last_sent_at TIMESTAMPTZ;
ALTER TABLE tenant_default.channel_product_mapping ADD COLUMN IF NOT EXISTS last_send_error TEXT;

INSERT INTO tenant_default.doctype_fields (doctype_name,fieldname,label,fieldtype,mandatory,options,display_order) VALUES
('Channel','pause_order_pull','Pause Order Pull','Check',FALSE,NULL,14),
('Channel','pause_stock_push','Pause Stock Push','Check',FALSE,NULL,15),
('Channel','release_held_stock','Send Held Stock Once','Check',FALSE,NULL,16)
ON CONFLICT(doctype_name,fieldname) DO NOTHING;

UPDATE tenant_default.doctype_fields SET options='Success,Failed,Held'
 WHERE doctype_name='ChannelSyncRun' AND fieldname='status' AND options='Success,Failed';

DO $$
DECLARE
  schema_rec RECORD;
BEGIN
  FOR schema_rec IN
    SELECT schema_name FROM information_schema.schemata
     WHERE schema_name LIKE 'tenant\_%' ESCAPE '\' AND schema_name <> 'tenant_default'
  LOOP
    IF to_regclass(format('%I.doctype_fields', schema_rec.schema_name)) IS NULL
       OR to_regclass(format('%I.channel_product_mapping', schema_rec.schema_name)) IS NULL THEN
      CONTINUE;
    END IF;

    EXECUTE format('ALTER TABLE %I.channel_product_mapping ADD COLUMN IF NOT EXISTS last_sent_qty INTEGER', schema_rec.schema_name);
    EXECUTE format('ALTER TABLE %I.channel_product_mapping ADD COLUMN IF NOT EXISTS last_sent_at TIMESTAMPTZ', schema_rec.schema_name);
    EXECUTE format('ALTER TABLE %I.channel_product_mapping ADD COLUMN IF NOT EXISTS last_send_error TEXT', schema_rec.schema_name);

    EXECUTE format($f$
      INSERT INTO %I.doctype_fields (doctype_name,fieldname,label,fieldtype,mandatory,options,display_order)
      SELECT doctype_name,fieldname,label,fieldtype,mandatory,options,display_order FROM tenant_default.doctype_fields
       WHERE doctype_name='Channel' AND fieldname IN ('pause_order_pull','pause_stock_push','release_held_stock')
      ON CONFLICT(doctype_name,fieldname) DO NOTHING
    $f$, schema_rec.schema_name);

    EXECUTE format($f$
      UPDATE %I.doctype_fields SET options='Success,Failed,Held'
       WHERE doctype_name='ChannelSyncRun' AND fieldname='status' AND options='Success,Failed'
    $f$, schema_rec.schema_name);
  END LOOP;
END $$;
