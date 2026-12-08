package engines

import (
	"encoding/json"
	"testing"

	"wholeops_erp/db"
)

// 405.1: a channel's safety buffer comes off only what that channel is sent.
// A marketplace with a buffer of 2 and Shopify with 5, a store holding 10:
// the marketplace is sent 8, Shopify 5, and the store still sells 10. Until
// 405.1 the largest buffer (5) was written into every store's channel_buffer,
// so the marketplace got 5, Shopify 0 (10 - 5 - 5) and the store 5.
func TestChannelBufferTakenOnceByItsOwnChannel(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID = "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	const market, shop, store, sku = "BUF405-MKT", "BUF405-SHOP", "BUF405-STORE", "BUF405-SKU"
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".channel_product_mapping WHERE channel = $1", market)
		db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE sku = $1", sku)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE id IN ($1, $2)", market, shop)
	}
	cleanup()
	defer cleanup()
	for id, data := range map[string]map[string]interface{}{
		market: {"code": market, "name": "Marketplace", "platform": "Generic", "location_code": store, "inventory_buffer": 2},
		shop:   {"code": shop, "name": "Web shop", "platform": "Shopify", "location_code": store, "inventory_buffer": 5},
	} {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'Channel', $2, 'Active', 'system')", id, raw); err != nil {
			t.Fatal(err)
		}
	}
	// channel_buffer 5 is what an earlier build left behind.
	if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available, channel_buffer) VALUES ($1, $2, 10, 10, 5)", sku, store); err != nil {
		t.Fatal(err)
	}
	if err := UpsertChannelSKUMapping(tenantID, ChannelSKUMapping{SKU: sku, Channel: market, ChannelSKU: "MKT-" + sku, LocationCode: store}); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadChannelRuntimeConfig(tenantID, market)
	if err != nil {
		t.Fatal(err)
	}
	updates, err := channelStockUpdates(tenantID, market, cfg)
	if err != nil || len(updates) != 1 || updates[0].Quantity != 8 {
		t.Fatalf("marketplace: %+v %v, want 10 less its own buffer of 2 = 8", updates, err)
	}
	var left int
	if err := db.DB.QueryRow("SELECT channel_buffer FROM "+schema+".inventory_availability WHERE sku = $1", sku).Scan(&left); err != nil || left != 0 {
		t.Fatalf("the old shared buffer is cleared at the send: %d %v", left, err)
	}
	if ats, err := ComputeSellableSKUATS(tenantID, sku, store); err != nil || ats != 10 {
		t.Fatalf("the store sells all 10, no channel's buffer: %d %v", ats, err)
	}
	got := shopifyStockFor(tenantID, sku, ShopifySettings{Locations: map[string]string{"gid://shopify/Location/1": store}}, 5)
	if got["gid://shopify/Location/1"] != 5 {
		t.Fatalf("Shopify: %v, want 10 less its own buffer of 5 = 5", got)
	}
	// A buffer larger than the stock sends 0, never a negative number.
	cfg.InventoryBuffer = 12
	if updates, err := channelStockUpdates(tenantID, market, cfg); err != nil || updates[0].Quantity != 0 {
		t.Fatalf("buffer above stock: %+v %v, want 0", updates, err)
	}
}
