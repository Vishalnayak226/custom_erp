package engines

import (
	"sync"
	"testing"
	"wholeops_erp/db"
)

// 483.6: a publish job sends the content it was queued with, once. The worker
// built the send from whatever was approved when it ran, did not claim the
// job before sending (two workers could both send it), and wrote the result
// in separate statements, so a failed write left a sent job Queued.
func TestPIMPublishBoundToQueuedRevisionAndSentOnce(t *testing.T) {
	tenantID, schema, insert := stage135Tenant(t)
	f, cred := withFakeShopify(t)
	const ch, store, design, sku = "T4836-SHOP", "T4836-STORE", "T4836-DES", "T4836-RED-M"
	insert(store, "Location", "Active", map[string]interface{}{"code": store, "name": "T4836 Web Store", "type": "Store", "status": "Active"})
	insert(ch, "Channel", "Active", map[string]interface{}{"code": ch, "name": "Web shop", "platform": "Shopify", "location_code": store})
	insert(design, "ProductFamily", "Active", map[string]interface{}{"code": design, "name": "T4836 Kurta", "hsn_code": "6109", "brand": "Acme"})
	insert(sku, "Item", "Active", map[string]interface{}{"code": sku, "name": "T4836 Kurta Red M", "family": design,
		"variant_option_values": "Colour:Red;Size:M", "sale_price": 999, "mrp": 1299, "hsn_code": "6109", "gst_rate": 5, "status": "Active"})
	insert("T4836-PC", "ProductContent", "Approved", map[string]interface{}{"product_id": sku, "language": "en", "title": "Kurta A", "short_desc": "A", "long_desc": "A"})
	if err := SetSetting(tenantID, SettingRequireRehearsal, "false", "system"); err != nil {
		t.Fatal(err)
	}
	if err := SaveChannelCredential(tenantID, ch, map[string]string{"shop_domain": cred["shop_domain"], "access_token": cred["access_token"]}); err != nil {
		t.Fatal(err)
	}
	sends := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.seen["productSet"])
	}
	queue := func(status, age string) (id int) {
		t.Helper()
		if err := db.DB.QueryRow("INSERT INTO "+schema+".pim_publish_queue (item_code, channel_code, payload_hash, status, updated_at) VALUES ($1, $2, $3, $4, CURRENT_TIMESTAMP - $5::interval) RETURNING job_id",
			sku, ch, computePublishPayloadHash(tenantID, sku, ch), status, age).Scan(&id); err != nil {
			t.Fatalf("queue: %v", err)
		}
		return
	}
	state := func(id int) (status string, logs int) {
		_ = db.DB.QueryRow("SELECT status FROM "+schema+".pim_publish_queue WHERE job_id = $1", id).Scan(&status)
		_ = db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".pim_publish_log WHERE job_id = $1", id).Scan(&logs)
		return
	}

	// Queued as A, approved again as B before the worker ran: A's job does not
	// send B, and says it must be queued again.
	a := queue("Queued", "0 seconds")
	if _, err := db.DB.Exec("UPDATE " + schema + `.documents SET data = data || '{"title":"Kurta B"}', updated_at = CURRENT_TIMESTAMP WHERE id = 'T4836-PC'`); err != nil {
		t.Fatal(err)
	}
	processPublishQueue(schema)
	if st, logs := state(a); st != "Superseded" || logs != 1 || sends() != 0 {
		t.Fatalf("job queued as A after B was approved: %s, %d log rows, %d sends - want Superseded, 1, 0", st, logs, sends())
	}

	// B queued; two workers at once send it once.
	b := queue("Queued", "0 seconds")
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); processPublishQueue(schema) }()
	}
	wg.Wait()
	if st, logs := state(b); st != "Published" || logs != 1 || sends() != 1 {
		t.Fatalf("one job, two workers: %s, %d log rows, %d sends - want Published, 1, 1", st, logs, sends())
	}

	// A job left Processing by an interrupted send is handed to a person,
	// not sent again.
	c := queue("Processing", "31 minutes")
	processPublishQueue(schema)
	if st, logs := state(c); st != "Unconfirmed" || logs != 1 || sends() != 1 {
		t.Fatalf("an interrupted send: %s, %d log rows, %d sends - want Unconfirmed, 1, 1", st, logs, sends())
	}
}
