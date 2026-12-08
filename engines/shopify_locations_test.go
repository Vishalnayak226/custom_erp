package engines

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// Item 407.2: the ERP makes the Shopify locations a channel needs and links
// them. Nothing is made without the write_locations access or past the
// plan's location limit; a location already named like the store is linked,
// not made again; a store Shopify cannot take is named with the reason; a
// failure part-way keeps what was made linked; and a full stock send
// stocks the items at the new locations.
func TestShopifyMakeLocations(t *testing.T) {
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
	const ch, sku, item = "SHOP-T4072", "S4072-RED", "gid://shopify/InventoryItem/40721"
	const a, b, c, d, e, fs, g, h, ho = "S4072-A", "S4072-B", "S4072-C", "S4072-D", "S4072-E", "S4072-F", "S4072-G", "S4072-H", "S4072-HO"
	ids := []string{ch, sku, a, b, c, d, e, fs, g, h, ho}
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".shopify_links WHERE channel = $1", ch)
		db.DB.Exec("DELETE FROM "+schema+".channel_credentials WHERE channel_code = $1", ch)
		db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE sku = $1", sku)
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
	store := func(id, name, state string, extra map[string]interface{}) {
		data := map[string]interface{}{"code": id, "name": name, "type": "Store", "status": "Active", "state": state,
			"address": "12, 1st Main\nIndiranagar", "city": "Bengaluru", "pincode": "560038"}
		for k, v := range extra {
			data[k] = v
		}
		doc(id, "Location", data)
	}
	store(a, "Koramangala 4072", "Karnataka", nil)
	store(b, "Bengaluru", "Karnataka", nil)                                            // Shopify already has an active one of this name
	store(c, "Old shop", "Karnataka", nil)                                             // Shopify has a deactivated one of this name
	store(d, "No state 4072", "", nil)                                                 // Shopify needs the state
	store(e, "Offline 4072", "Karnataka", map[string]interface{}{"ship_online": "No"}) // ships no online orders
	store(fs, "Bhubaneswar 4072", "Odisha", map[string]interface{}{"type": "Warehouse"})
	store(g, "Indiranagar 4072", "KA", nil)
	store(h, "Refuse me", "Karnataka", nil) // the fake refuses this name
	store(ho, "Head office 4072", "Karnataka", map[string]interface{}{"type": "HO"})
	doc(ch, "Channel", map[string]interface{}{"code": ch, "name": "Web shop 4072", "platform": "Shopify", "location_code": a, "inventory_buffer": 0})
	doc(sku, "Item", map[string]interface{}{"code": sku, "name": "S4072 item", "status": "Active"})
	if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, 5, 5)", sku, a); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec("INSERT INTO "+schema+".shopify_links (channel, sku, product_gid, variant_gid, inventory_item_id) VALUES ($1, $2, 'gid://shopify/Product/4072', 'gid://shopify/ProductVariant/40721', $3)", ch, sku, item); err != nil {
		t.Fatal(err)
	}
	if err := SaveChannelCredential(tenantID, ch, map[string]string{"shop_domain": cred["shop_domain"], "access_token": cred["access_token"], "webhook_secret": "whsec"}); err != nil {
		t.Fatal(err)
	}
	rowFor := func(p ShopifyLocationPlan, store string) *ShopifyLocationRow {
		for i := range p.Rows {
			if strings.Join(p.Rows[i].Stores, ",") == store {
				return &p.Rows[i]
			}
		}
		return nil
	}

	// The plan: what each store gets, before anything is made. (Stores are
	// ticked: the shared test database holds other tests' stores too.)
	f.locationLimit = 3
	plan, err := PlanShopifyLocations(ctx, tenantID, ch, "", []string{a, b, c, d, fs}, false, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Layout != ShopifyLayoutStores || plan.Limit != 3 || plan.Active != 1 || plan.Room != 2 || plan.CanWrite {
		t.Errorf("limit 3, one active (the deactivated one does not count), room 2, no write access: %+v", plan)
	}
	if r := rowFor(plan, a); r == nil || r.Problem != "" || r.Reuse != "" || r.address["provinceCode"] != "KA" || r.address["zip"] != "560038" ||
		r.address["city"] != "Bengaluru" || r.address["address1"] != "12, 1st Main, Indiranagar" || r.address["countryCode"] != "IN" {
		t.Errorf("store A is made with its own address: %+v", r)
	}
	if r := rowFor(plan, b); r == nil || r.Reuse != "gid://shopify/Location/1" {
		t.Errorf("store B links Shopify's Bengaluru, not a second one: %+v", r)
	}
	if r := rowFor(plan, c); r == nil || !strings.Contains(r.Problem, "reactivate") {
		t.Errorf("store C names Shopify's deactivated location: %+v", r)
	}
	if r := rowFor(plan, d); r == nil || !strings.Contains(r.Problem, "no state") {
		t.Errorf("store D names its missing state: %+v", r)
	}
	if r := rowFor(plan, fs); r == nil || r.address["provinceCode"] != "OR" {
		t.Errorf("a warehouse ships too, and Odisha is Shopify's OR: %+v", r)
	}
	all, err := PlanShopifyLocations(ctx, tenantID, ch, "", nil, false, "tester")
	if err != nil || rowFor(all, a) == nil {
		t.Fatalf("nothing ticked: every store that needs one is planned: %v", err)
	}
	for _, st := range []string{e, ho} {
		if rowFor(all, st) != nil {
			t.Errorf("%s does not ship online orders and gets no location", st)
		}
	}
	if p := shopifyProvince("IN", Region{Short: "DH"}); p != "DN" {
		t.Errorf("Dadra and Nagar Haveli and Daman and Diu is Shopify's DN, got %s", p)
	}

	// Refused whole: no write access, past the limit, nothing ticked, a store
	// that ships no online orders.
	made := func() int { return len(f.seen["locationAdd"]) }
	if _, err := PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutStores, []string{a, fs}, true, "tester"); err == nil || !strings.Contains(err.Error(), "write_locations") {
		t.Errorf("no write_locations: refused, naming it: %v", err)
	}
	f.writeLocations, f.locationLimit = true, 2
	if _, err := PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutStores, []string{a, fs}, true, "tester"); err == nil || !strings.Contains(err.Error(), "allows 2 locations") {
		t.Errorf("past the plan's limit: refused, naming the numbers: %v", err)
	}
	if _, err := PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutStores, nil, true, "tester"); err == nil {
		t.Errorf("nothing ticked: refused")
	}
	if _, err := PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutStores, []string{e}, true, "tester"); err == nil {
		t.Errorf("a store that ships no online orders: refused")
	}
	if made() != 0 {
		t.Fatalf("a refused run makes nothing: %v", f.seen["locationAdd"])
	}

	// Made: A and F made, B linked, D skipped with its reason; then a full
	// stock send stocks the item at A's new location.
	f.locationLimit = 10
	f.notStocked = map[string]bool{item: true}
	plan, err = PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutStores, []string{a, b, d, fs}, true, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if made() != 2 || plan.ToMake != 2 {
		t.Fatalf("two locations made: %d calls, plan %+v", made(), plan)
	}
	in := f.seen["locationAdd"][0]["input"].(map[string]interface{})
	if in["name"] != "Koramangala 4072" || in["fulfillsOnlineOrders"] != true || in["address"].(map[string]interface{})["provinceCode"] != "KA" {
		t.Errorf("made with the store's name and address, fulfilling online orders: %v", in)
	}
	_, s, err := LoadShopifyChannel(tenantID, ch)
	if err != nil {
		t.Fatal(err)
	}
	ra, rf := rowFor(plan, a), rowFor(plan, fs)
	if ra == nil || rf == nil || !ra.Made || s.Locations[ra.Location] != a || s.Locations[rf.Location] != fs || s.Locations["gid://shopify/Location/1"] != b || len(s.Locations) != 3 || s.StockLayout != ShopifyLayoutStores {
		t.Errorf("linked: A, F to their new locations, B to Bengaluru, nothing else: %v (layout %q)", s.Locations, s.StockLayout)
	}
	if len(f.seen["activate"]) == 0 || plan.StockError != "" || plan.Sent == 0 {
		t.Errorf("the stock send stocked the item there: activated %v, sent %d, error %q", f.seen["activate"], plan.Sent, plan.StockError)
	}
	got := false
	for _, call := range f.seen["stock"] {
		for _, raw := range call["input"].(map[string]interface{})["quantities"].([]interface{}) {
			q := raw.(map[string]interface{})
			got = got || (q["locationId"] == ra.Location && q["inventoryItemId"] == item && q["quantity"] == float64(5))
		}
	}
	if !got {
		t.Errorf("store A's 5 went to its new location: %v", f.seen["stock"])
	}
	var audited int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM `+schema+`.audit_logs WHERE status = 'SHOPIFY_LOCATIONS_MADE' AND details LIKE '%'||$1||'%'`, ch).Scan(&audited)
	if audited == 0 {
		t.Errorf("the run is in the audit trail")
	}

	// Again: a linked store is not made twice.
	if _, err := PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutStores, []string{a}, true, "tester"); err == nil || !strings.Contains(err.Error(), "already has") {
		t.Errorf("store A already has its location: %v", err)
	}
	if plan, _ = PlanShopifyLocations(ctx, tenantID, ch, "", nil, false, "tester"); rowFor(plan, a) != nil || rowFor(plan, b) != nil || rowFor(plan, fs) != nil {
		t.Errorf("the linked stores leave the plan: %+v", plan.Rows)
	}

	// A failure part-way: G is made and linked, H is refused and named.
	before := made()
	if _, err := PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutStores, []string{g, h}, true, "tester"); err == nil || !strings.Contains(err.Error(), "1 location(s) made and linked") || !strings.Contains(err.Error(), "Address is invalid") {
		t.Errorf("part-way: what was made is said, and Shopify's reason: %v", err)
	}
	if _, s, _ = LoadShopifyChannel(tenantID, ch); made() != before+2 || len(s.Locations) != 4 {
		t.Errorf("G linked, H not: %v", s.Locations)
	}

	// One location: made once for the stores ticked, then left alone.
	before = made()
	plan, err = PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutOne, []string{fs, a}, true, "tester")
	if err != nil {
		t.Fatal(err)
	}
	_, s, _ = LoadShopifyChannel(tenantID, ch)
	if made() != before+1 || len(plan.Rows) != 1 || plan.Rows[0].Name != "Web shop 4072" || s.StockLayout != ShopifyLayoutOne ||
		s.OneLocation != plan.Rows[0].Location || strings.Join(s.OneStores, ",") != a+","+fs || len(s.Locations) != 4 {
		t.Errorf("one location named after the channel, the stores ticked, the store map kept: %+v / %+v", plan, s)
	}
	if addr := f.seen["locationAdd"][before]["input"].(map[string]interface{})["address"].(map[string]interface{}); addr["provinceCode"] != "KA" {
		t.Errorf("the one location takes the channel's own store's address (A, Karnataka), not F's: %v", addr)
	}
	if plan, err = PlanShopifyLocations(ctx, tenantID, ch, ShopifyLayoutOne, nil, true, "tester"); err != nil || len(plan.Rows) != 0 || made() != before+1 {
		t.Errorf("its one location is live: nothing more made: %+v %v", plan, err)
	}
}
