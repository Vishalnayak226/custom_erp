package engines

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// Item 405.3: above shopifyBulkPriceMin changed prices they go to Shopify as
// one bulk job. A price counts as sent only when Shopify's answer shows it;
// a refused product goes again; a job still running is picked up by the
// next send, which sends nothing else meanwhile; a settings save keeps it;
// a job Shopify lost sends its prices again; a failed job keeps what it did.
func TestShopifyBulkPriceJob(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID = "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	var ready bool
	_ = db.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema = $1 AND table_name = 'shopify_links')`, schema).Scan(&ready)
	if !ready {
		t.Skip("needs migrations_stage99_shopify_links.sql - run erp-server -migrate on this database")
	}
	f, cred := withFakeShopify(t)
	ctx := context.Background()
	const ch = "SHOP-T4053"
	skus := []string{"S4053-1", "S4053-2", "S4053-3", "S4053-4", "S4053-5", "S4053-6"}
	product := func(i int) string { return fmt.Sprintf("gid://shopify/Product/4053%d", i/2+1) } // two variants a product
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".shopify_links WHERE channel = $1", ch)
		db.DB.Exec("DELETE FROM "+schema+".channel_credentials WHERE channel_code = $1", ch)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE (doctype = 'ChannelSyncRun' AND data->>'channel' = $1) OR id = ANY($2)", ch, "{"+strings.Join(append([]string{ch}, skus...), ",")+"}")
	}
	cleanup()
	defer cleanup()
	oldMin, oldWait, oldPoll := shopifyBulkPriceMin, shopifyBulkWait, shopifyBulkPollEvery
	shopifyBulkPriceMin, shopifyBulkWait, shopifyBulkPollEvery = 3, 2*time.Second, 10*time.Millisecond
	defer func() { shopifyBulkPriceMin, shopifyBulkWait, shopifyBulkPollEvery = oldMin, oldWait, oldPoll }()

	doc := func(id, doctype string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw); err != nil {
			t.Fatal(err)
		}
	}
	doc(ch, "Channel", map[string]interface{}{"code": ch, "name": "Web shop 4053", "platform": "Shopify", "inventory_buffer": 0})
	for i, sku := range skus {
		doc(sku, "Item", map[string]interface{}{"code": sku, "name": sku, "status": "Active", "mrp": 1000, "sale_price": 500 + i})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".shopify_links (channel, sku, product_gid, variant_gid) VALUES ($1, $2, $3, $4)",
			ch, sku, product(i), fmt.Sprintf("gid://shopify/ProductVariant/4053%d", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveChannelCredential(tenantID, ch, map[string]string{"shop_domain": cred["shop_domain"], "access_token": cred["access_token"], "webhook_secret": "whsec"}); err != nil {
		t.Fatal(err)
	}
	sentAt := func() map[string]float64 {
		out := map[string]float64{}
		rows, err := db.DB.Query("SELECT sku, COALESCE(last_price, 0) FROM "+schema+".shopify_links WHERE channel = $1", ch)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var sku string
			var p float64
			_ = rows.Scan(&sku, &p)
			out[sku] = p
		}
		return out
	}
	reprice := func(add int) {
		for i, sku := range skus {
			db.DB.Exec("UPDATE "+schema+".documents SET data = jsonb_set(data, '{sale_price}', to_jsonb($2::int)) WHERE id = $1", sku, 500+i+add)
		}
	}
	lastRun := func() (status, note string) {
		_ = db.DB.QueryRow("SELECT status, COALESCE(data->>'error', '') FROM "+schema+".documents WHERE doctype = 'ChannelSyncRun' AND data->>'channel' = $1 AND data->>'operation' = 'Price Push' ORDER BY created_at DESC LIMIT 1", ch).Scan(&status, &note)
		return
	}
	audits := func(event, like string) int { // the audit trail is never cleaned, so tests count what they add
		var n int
		_ = db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".audit_logs WHERE status = $1 AND details LIKE '%'||$2||'%' AND details LIKE '%'||$3||'%'", event, ch, like).Scan(&n)
		return n
	}
	sentBefore := audits("SHOPIFY_PRICES_SENT", "S4053-4 503.00 (MRP 1000.00)")
	lostBefore := audits("SHOPIFY_PRICE_JOB_LOST", "")
	count := func(op string) int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.seen[op])
	}

	// Six changed prices, more than the floor: one job of three lines, one a
	// product. Shopify answers RUNNING once, then refuses the third product.
	f.bulkPolls, f.bulkRefuse = 1, map[string]bool{product(4): true}
	n, err := PushShopifyPrices(ctx, tenantID, ch, false)
	if err == nil || !strings.Contains(err.Error(), "refused 1 product(s)") || !strings.Contains(err.Error(), "Price must be greater than 0") || n != 4 {
		t.Fatalf("four prices taken, one product refused and named: %d %v", n, err)
	}
	if count("bulkRun") != 1 || count("prices") != 0 {
		t.Fatalf("one job, no call a product: %d jobs, %d product calls", count("bulkRun"), count("prices"))
	}
	lines := strings.Split(strings.TrimSpace(string(f.bulkFile)), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], product(0)) || !strings.Contains(lines[0], `"price":"500.00"`) || !strings.Contains(lines[0], `"compareAtPrice":"1000.00"`) {
		t.Fatalf("the file has a line a product with its prices and MRP: %q", lines)
	}
	got := sentAt()
	if got["S4053-1"] != 500 || got["S4053-4"] != 503 || got["S4053-5"] != 0 || got["S4053-6"] != 0 {
		t.Errorf("only what Shopify took counts as sent: %v", got)
	}
	if ShopifyRunningPriceJob(tenantID, ch) != nil {
		t.Errorf("a finished job is cleared")
	}
	if st, _ := lastRun(); st != "Failed" {
		t.Errorf("a refused product shows on the run: %s", st)
	}
	if audits("SHOPIFY_PRICES_SENT", "S4053-4 503.00 (MRP 1000.00)") != sentBefore+1 || audits("SHOPIFY_PRICES_SENT", "price job gid://shopify/BulkOperation/1") == 0 {
		t.Errorf("the prices the job sent are in the audit trail, with the job")
	}

	// The refused two are below the floor: they go one call a product.
	f.bulkRefuse = nil
	if n, err := PushShopifyPrices(ctx, tenantID, ch, false); err != nil || n != 2 || count("bulkRun") != 1 || count("prices") != 1 {
		t.Fatalf("the refused product goes again, by itself: %d %v (%d jobs, %d product calls)", n, err, count("bulkRun"), count("prices"))
	}

	// A job still running when the wait ends is kept; the next send sends
	// nothing else, and a settings save keeps the job.
	reprice(10)
	shopifyBulkWait, f.bulkPolls = 50*time.Millisecond, 1000
	if n, err := PushShopifyPrices(ctx, tenantID, ch, false); err != nil || n != 0 {
		t.Fatalf("a running job sends nothing yet: %d %v", n, err)
	}
	job := ShopifyRunningPriceJob(tenantID, ch)
	if job == nil || job.Variants != 6 || job.Products != 3 {
		t.Fatalf("the running job is kept on the channel: %+v", job)
	}
	if st, note := lastRun(); st != "Running" || !strings.Contains(note, "6 prices") {
		t.Errorf("the run shows the job: %s %q", st, note)
	}
	_, s, _ := LoadShopifyChannel(tenantID, ch)
	if err := SaveShopifySettings(tenantID, ch, s, "tester"); err != nil {
		t.Fatal(err)
	}
	if n, err := PushShopifyPrices(ctx, tenantID, ch, true); err != nil || n != 0 || count("bulkRun") != 2 || count("prices") != 1 {
		t.Fatalf("while it runs nothing else goes, even a full send: %d %v (%d jobs, %d product calls)", n, err, count("bulkRun"), count("prices"))
	}
	if ShopifyRunningPriceJob(tenantID, ch) == nil {
		t.Fatalf("a settings save keeps the job")
	}
	f.bulkPolls = 0
	if n, err := PushShopifyPrices(ctx, tenantID, ch, false); err != nil || n != 6 || ShopifyRunningPriceJob(tenantID, ch) != nil {
		t.Fatalf("the next send takes the finished job's prices: %d %v", n, err)
	}
	if got := sentAt(); got["S4053-6"] != 515 {
		t.Errorf("the job's prices count as sent: %v", got)
	}

	// A job Shopify no longer has: its prices go again in the same send.
	reprice(20)
	f.bulkPolls = 1000
	if _, err := PushShopifyPrices(ctx, tenantID, ch, false); err != nil || ShopifyRunningPriceJob(tenantID, ch) == nil {
		t.Fatalf("a job left running: %v", err)
	}
	f.bulkPolls, f.bulkGone = 0, 1
	if n, err := PushShopifyPrices(ctx, tenantID, ch, false); err != nil || n != 6 || count("bulkRun") != 4 {
		t.Fatalf("a lost job's prices go again in a new job: %d %v (%d jobs)", n, err, count("bulkRun"))
	}
	if lost := audits("SHOPIFY_PRICE_JOB_LOST", ""); lost != lostBefore+1 {
		t.Errorf("the lost job is in the audit trail: %d, was %d", lost, lostBefore)
	}

	// A job that fails keeps what Shopify finished and says so.
	reprice(30)
	f.bulkStatus = "FAILED"
	n, err = PushShopifyPrices(ctx, tenantID, ch, false)
	if err == nil || !strings.Contains(err.Error(), "ended failed") || n != 6 {
		t.Fatalf("a failed job keeps its finished prices and says so: %d %v", n, err)
	}
	if got := sentAt(); got["S4053-1"] != 530 {
		t.Errorf("what the failed job finished counts as sent: %v", got)
	}
}
