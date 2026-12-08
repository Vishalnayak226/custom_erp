package engines

import (
	"testing"

	"wholeops_erp/db"
)

// Ask 459: Stock on Hand says where in its store a row's stock sits. Each
// built-in location reads its own bucket, Main is what is left of available
// once holds and the client's own locations are taken out, a client location
// reads its balance, and a location holding none is left out.
func TestStockOnHandSaysWhichLocation(t *testing.T) {
	spInitDB()
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const (
		store = "TEST-459-STORE"
		sku   = "TEST-459-SKU"
		other = "TEST-459-NONE"
		own   = "T459OWN"
	)
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE location_code = $1", store)
		db.DB.Exec("DELETE FROM "+schema+".stock_location_balance WHERE location_code = $1", store)
		db.DB.Exec("DELETE FROM "+schema+".store_stock_locations WHERE stock_location = $1", own)
		db.DB.Exec("DELETE FROM "+schema+".stock_locations WHERE code = $1", own)
	}
	cleanup()
	t.Cleanup(cleanup)
	if err := SaveStockLocation(tenantID, StockLocation{Code: own, Name: "T459 Alteration", AppliesTo: "Both", Active: true, DisplayOrder: 95}, "tester"); err != nil {
		t.Fatalf("own location: %v", err)
	}
	// available 10 = Main 7 + On Hold 1 + own 2 (blocked); pools beside it.
	if _, err := db.DB.Exec(`INSERT INTO `+schema+`.inventory_availability (sku, location_code, on_hand, available, blocked, hold_qty, inward, in_transit, damaged)
		VALUES ($1, $2, 15, 10, 2, 1, 2, 4, 3)`, sku, store); err != nil {
		t.Fatalf("stock: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO `+schema+`.stock_location_balance (sku, location_code, stock_location, qty) VALUES ($1, $2, $3, 2)`, sku, store, own); err != nil {
		t.Fatalf("own balance: %v", err)
	}

	splits, err := stockLocationSplits(schema, []StockAt{{Store: store, SKU: sku}, {Store: store, SKU: other}})
	if err != nil {
		t.Fatalf("stockLocationSplits: %v", err)
	}
	got := map[string]int{}
	for _, l := range splits[StockAt{Store: store, SKU: sku}] {
		if l.Name == "" || l.Qty == 0 {
			t.Errorf("location %+v: want a name and a quantity", l)
		}
		got[l.Code] = l.Qty
	}
	want := map[string]int{"MAIN": 7, "ONHOLD": 1, own: 2, "INWARD": 2, "INTRANSIT": 4, "DAMAGE": 3}
	for code, qty := range want {
		if got[code] != qty {
			t.Errorf("%s = %d, want %d (all: %v)", code, got[code], qty, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("locations %v, want only %v: an empty location is left out", got, want)
	}
	if _, ok := splits[StockAt{Store: store, SKU: other}]; ok {
		t.Errorf("an item with no stock row got locations")
	}

	// The page carries them on its row, Store and Location side by side.
	rows, _, _, err := InventoryStockPage(tenantID, CurrentStockFilter{Location: store, Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Fatalf("InventoryStockPage: %v, %d rows", err, len(rows))
	}
	if rows[0]["location_code"] != store {
		t.Errorf("store %v, want %s", rows[0]["location_code"], store)
	}
	if locs, _ := rows[0]["locations"].([]LocationQty); len(locs) != len(want) {
		t.Errorf("page locations %v, want %d", rows[0]["locations"], len(want))
	}
}

// 459.2: the current-stock reports give one row per store, location and
// item - Location Code is the stock location, Store Code the store - and
// their quantities total what the one row did.
func TestCurrentStockReportsSplitByLocation(t *testing.T) {
	spInitDB()
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const store, sku = "TEST-4592-STORE", "TEST-4592-SKU"
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE location_code = $1", store)
	}
	cleanup()
	t.Cleanup(cleanup)
	// Main 7, Damage 3 (on hand 10), 2 on the road.
	if _, err := db.DB.Exec(`INSERT INTO `+schema+`.inventory_availability (sku, location_code, on_hand, available, damaged, in_transit)
		VALUES ($1, $2, 10, 7, 3, 2)`, sku, store); err != nil {
		t.Fatalf("stock: %v", err)
	}
	def, ok := reportRegistry["cat-current-stock-itemwise-detail"]
	if !ok {
		t.Fatal("cat-current-stock-itemwise-detail is not wired")
	}
	rows, err := def.Run(tenantID, map[string]string{"location": store})
	if err != nil {
		t.Fatalf("itemwise: %v", err)
	}
	got := map[string]map[string]interface{}{}
	for _, r := range rows {
		got[catStr(r["location_code"])] = r
		if catStr(r["store_code"]) != store {
			t.Errorf("store code %v, want %s", r["store_code"], store)
		}
	}
	if len(got) != 3 || got["MAIN"] == nil || got["DAMAGE"] == nil || got["INTRANSIT"] == nil {
		t.Fatalf("rows by location %v, want MAIN, DAMAGE, INTRANSIT", got)
	}
	if catNum(got["MAIN"]["available_qty"]) != 7 || catNum(got["DAMAGE"]["available_qty"]) != 0 || catNum(got["INTRANSIT"]["in_transit_qty"]) != 2 {
		t.Errorf("quantities by location: main %v, damage %v, in transit %v", got["MAIN"], got["DAMAGE"], got["INTRANSIT"])
	}
	if catStr(got["DAMAGE"]["location_name"]) == "" || catStr(got["DAMAGE"]["location_name"]) == store {
		t.Errorf("Location Name %v: want the location's name, not the store", got["DAMAGE"]["location_name"])
	}
	// The split keeps the totals: on hand 10 (in transit is outside it).
	split, err := invLocationRows(tenantID, schema, map[string]string{"location": store})
	if err != nil {
		t.Fatalf("invLocationRows: %v", err)
	}
	var onHand, transit float64
	for _, r := range split {
		onHand += r.hn("on_hand")
		transit += r.hn("in_transit")
	}
	if onHand != 10 || transit != 2 {
		t.Errorf("split totals on hand %v, in transit %v; want 10 and 2", onHand, transit)
	}
}
