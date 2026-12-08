package engines

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// Item 407.1: a Shopify channel sends stock one of two ways. Store to store
// sends each store's stock to its own location; One location adds up the
// stores ticked (a store short of stock counts as 0), takes the buffer once,
// sends it to one location, and only those stores ship the channel's orders.
func TestShopifyOneLocationLayout(t *testing.T) {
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
	const ch, s1, s2, s3, loc = "SHOP-T4071", "S4071-A", "S4071-B", "S4071-C", "gid://shopify/Location/1"
	skus := []string{"S4071-RED", "S4071-BLUE"}
	ids := []string{ch, s1, s2, s3, skus[0], skus[1]}
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".shopify_links WHERE channel = $1", ch)
		db.DB.Exec("DELETE FROM "+schema+".channel_credentials WHERE channel_code = $1", ch)
		db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE sku = ANY($1)", "{"+strings.Join(skus, ",")+"}")
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE (doctype = 'ChannelSyncRun' AND data->>'channel' = $1) OR id = ANY($2)", ch, "{"+strings.Join(ids, ",")+"}")
	}
	cleanup()
	defer cleanup()
	doc := func(id, doctype string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw); err != nil {
			t.Fatal(err)
		}
	}
	for _, st := range []string{s1, s2, s3} {
		doc(st, "Location", map[string]interface{}{"code": st, "name": "Store " + st, "type": "Store", "status": "Active", "state": "Karnataka"})
	}
	doc(ch, "Channel", map[string]interface{}{"code": ch, "name": "Web shop", "platform": "Shopify", "location_code": s1, "inventory_buffer": 1})
	stock := map[string]map[string]int{
		skus[0]: {s1: 3, s2: 4, s3: 100},
		skus[1]: {s1: -2, s2: 5}, // s1 oversold: counts as 0, never against s2
	}
	for i, sku := range skus {
		doc(sku, "Item", map[string]interface{}{"code": sku, "name": "S4071 item " + sku, "status": "Active"})
		for st, q := range stock[sku] {
			if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, $3, $3)", sku, st, q); err != nil {
				t.Fatal(err)
			}
		}
		n := string(rune('1' + i))
		if _, err := db.DB.Exec("INSERT INTO "+schema+".shopify_links (channel, sku, product_gid, variant_gid, inventory_item_id) VALUES ($1, $2, $3, $4, $5)",
			ch, sku, "gid://shopify/Product/4071", "gid://shopify/ProductVariant/4071"+n, "gid://shopify/InventoryItem/4071"+n); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveChannelCredential(tenantID, ch, map[string]string{"shop_domain": cred["shop_domain"], "access_token": cred["access_token"], "webhook_secret": "whsec"}); err != nil {
		t.Fatal(err)
	}

	// Refused: an unknown layout, One location without its location or a
	// store, and a store that does not exist.
	base := func() ShopifySettings {
		return ShopifySettings{Locations: map[string]string{loc: s3}, SyncStock: true}
	}
	for name, in := range map[string]func(*ShopifySettings){
		"unknown layout": func(s *ShopifySettings) { s.StockLayout = "warehouse" },
		"no location":    func(s *ShopifySettings) { s.StockLayout, s.OneStores = ShopifyLayoutOne, []string{s1} },
		"no store":       func(s *ShopifySettings) { s.StockLayout, s.OneLocation = ShopifyLayoutOne, loc },
		"unknown store": func(s *ShopifySettings) {
			s.StockLayout, s.OneLocation, s.OneStores = ShopifyLayoutOne, loc, []string{s1, "S4071-NONE"}
		},
	} {
		s := base()
		in(&s)
		if err := SaveShopifySettings(tenantID, ch, s, "tester"); err == nil {
			t.Errorf("%s: saved, want refused", name)
		}
	}

	one := base()
	one.StockLayout, one.OneLocation, one.OneStores = ShopifyLayoutOne, loc, []string{s2, s1, " " + s1}
	if err := SaveShopifySettings(tenantID, ch, one, "tester"); err != nil {
		t.Fatal(err)
	}
	_, got, err := LoadShopifyChannel(tenantID, ch)
	if err != nil {
		t.Fatal(err)
	}
	if got.StockLayout != ShopifyLayoutOne || got.OneLocation != loc || strings.Join(got.OneStores, ",") != s1+","+s2 || got.Locations[loc] != s3 {
		t.Errorf("saved: layout %q, location %q, stores %v (once each, sorted), store map %v (kept for switching back)", got.StockLayout, got.OneLocation, got.OneStores, got.Locations)
	}
	if w := got.stockLocations(); len(w) != 1 || w[loc] != s1+" + "+s2 {
		t.Errorf("stock goes to the one location, named by its stores: %v", w)
	}

	sent := func(want map[string]int) {
		t.Helper()
		before := len(f.seen["stock"])
		if _, err := PushShopifyStock(ctx, tenantID, ch, true, nil); err != nil {
			t.Fatal(err)
		}
		have := map[string]int{}
		for _, call := range f.seen["stock"][before:] {
			for _, raw := range call["input"].(map[string]interface{})["quantities"].([]interface{}) {
				q := raw.(map[string]interface{})
				if q["locationId"] != loc {
					t.Errorf("stock sent to %v, want only %s", q["locationId"], loc)
				}
				have[q["inventoryItemId"].(string)] = int(q["quantity"].(float64))
			}
		}
		for item, q := range want {
			if have[item] != q {
				t.Errorf("%s: sent %d, want %d (all sent: %v)", item, have[item], q, have)
			}
		}
	}
	// 3 + 4 less the buffer once = 6 (store C's 100 is not ticked);
	// 0 + 5 less the buffer = 4.
	sent(map[string]int{"gid://shopify/InventoryItem/40711": 6, "gid://shopify/InventoryItem/40712": 4})

	// Only the ticked stores ship the channel's orders, on every routing.
	keep := map[string]bool{"OTHER": true}
	ex, err := channelShipOnly(schema, ch, keep)
	if err != nil {
		t.Fatal(err)
	}
	if !ex[s3] || ex[s1] || ex[s2] || !ex["OTHER"] || len(keep) != 1 {
		t.Errorf("store C left out, A and B kept, the caller's own exclusions kept and its map untouched: %v (caller %v)", ex, keep)
	}
	items := []map[string]interface{}{{"sku": skus[0], "qty": 2}}
	if node, err := coveringFulfillmentNodeExcept(tenantID, items, ex); err != nil || node != s2 {
		t.Errorf("the ticked store with the most stock ships it, not store C: %q %v", node, err)
	}
	if plan, err := ResolveAllocationPlan(tenantID, ch, "", []SalesOrderLineInput{{SKU: skus[0], Qty: 2}}); err != nil {
		t.Fatal(err)
	} else if plan != nil {
		for _, l := range plan.LineLocations {
			if l != s1 && l != s2 {
				t.Errorf("the order is routed to %s, which Shopify's figure does not include", l)
			}
		}
	}

	// Back to store to store: the kept map sends store C's own stock.
	back := base()
	back.StockLayout = ShopifyLayoutStores
	if err := SaveShopifySettings(tenantID, ch, back, "tester"); err != nil {
		t.Fatal(err)
	}
	sent(map[string]int{"gid://shopify/InventoryItem/40711": 99})
	if ex, err := channelShipOnly(schema, ch, nil); err != nil || len(ex) != 0 {
		t.Errorf("store to store routes as before: %v %v", ex, err)
	}
}
