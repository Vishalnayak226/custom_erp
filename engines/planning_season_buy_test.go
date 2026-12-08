package engines

import (
	"encoding/json"
	"math"
	"testing"
	"wholeops_erp/db"
)

// TestSeasonBuyReadsForecast runs the report on a client: the stored forecast
// over the season, the stock already there, and the category filter.
func TestSeasonBuyReadsForecast(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	doc := func(id, doctype string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw)
	}
	doc("LOC-SB1", "Location", map[string]interface{}{"code": "SB-L1", "name": "L1", "type": "Store"})
	doc("ITEM-SB1", "Item", map[string]interface{}{"code": "SB1", "category": "Coats", "sale_price": 2000, "standard_cost": 1000})
	doc("ITEM-SB2", "Item", map[string]interface{}{"code": "SB2", "category": "Coats", "mrp": 900, "standard_cost": 1000})
	doc("ITEM-SB3", "Item", map[string]interface{}{"code": "SB3", "category": "Hats", "sale_price": 50, "standard_cost": 10})
	for _, sku := range []string{"SB1", "SB2", "SB3"} {
		exec("INSERT INTO "+schema+".planning_forecast (sku, location_code, method, daily_rate, sigma_daily) VALUES ($1, 'SB-L1', 'test', 1, 0.5)", sku)
	}
	exec("INSERT INTO " + schema + ".inventory_availability (sku, location_code, on_hand, available) VALUES ('SB1', 'SB-L1', 30, 30)")

	rows, err := SeasonBuy(tenantID, "LOC-SB1", "coats", 100)
	if err != nil {
		t.Fatalf("SeasonBuy: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("the two coats at L1, got %+v", rows)
	}
	// 100 days of 1 +- 0.5 a day: 100 +- 5; ratio 1000/1700 -> 102; 30 held -> 72.
	if r := rows[0]; r.Sku != "SB1" || r.Demand != 100 || r.Spread != 5 || r.UpTo != 102 || r.Available != 30 || r.Buy != 72 || r.Value != 72000 || r.Over != 700 {
		t.Fatalf("SB1: %+v", r)
	}
	if r := rows[1]; r.Sku != "SB2" || r.Price != 900 || r.Buy != 0 {
		t.Fatalf("SB2 sells below cost: %+v", r)
	}
}

// TestServiceFromCostAndSeasonBuy is item 323.28: the service target an (R,S)
// policy earns from its holding and shortage costs, and the critical-ratio
// season buy.
func TestServiceFromCostAndSeasonBuy(t *testing.T) {
	// 1000 cost, 20%/year: 0.548 a day to hold; 7 review days against 500
	// short: 1 - 3.84/500 = 99.2%.
	if s, ok := serviceFromCost(1000, 20, 500, 7); !ok || s != 99.2 {
		t.Fatalf("service from cost: got %v %v, want 99.2", s, ok)
	}
	if s, _ := serviceFromCost(1000, 20, 1, 7); s != 50 {
		t.Fatalf("a shortage cheaper than holding is kept at 50%%, got %v", s)
	}
	for _, c := range [][4]float64{{0, 20, 500, 7}, {1000, 0, 500, 7}, {1000, 20, 0, 7}} {
		if _, ok := serviceFromCost(c[0], c[1], c[2], c[3]); ok {
			t.Fatalf("%v: a missing cost must leave the setting in charge", c)
		}
	}

	base := ResolvedPolicy{Type: PolicyReorderPoint, Level: "Default", ReviewDays: 7, SafetyMode: SafetyComputed,
		HoldingCostPct: 20, ShortageCost: 500}
	in := seriesIn{Policy: base, Rate: 2, Sigma: 1, Lead: planLead{Days: 7}, ServicePct: 95, UnitCost: 1000}
	if out := planSeries(in); out.ServiceFrom != "cost" || out.ServiceUsed != 99.2 {
		t.Fatalf("no target on the policy, both costs: got %s %v", out.ServiceFrom, out.ServiceUsed)
	}
	in.Policy.ServiceTarget = 90
	if out := planSeries(in); out.ServiceFrom != "policy" || out.ServiceUsed != 90 {
		t.Fatalf("the policy's own target wins: got %s %v", out.ServiceFrom, out.ServiceUsed)
	}
	in.Policy.ServiceTarget, in.UnitCost = 0, 0
	if out := planSeries(in); out.ServiceFrom != "setting" || out.ServiceUsed != 95 {
		t.Fatalf("no cost: the setting: got %s %v", out.ServiceFrom, out.ServiceUsed)
	}

	// Price 2000, cost 1000, 30% back after the season: short 1000, over 700,
	// ratio 0.588, z 0.223. Demand 100 +- 20 -> 104.5 -> 105; 30 held -> 75.
	ratio, upTo, buy := seasonBuy(2000, 1000, 30, 100, 20, 30)
	if math.Abs(ratio-1000.0/1700) > 1e-9 || upTo != 105 || buy != 75 {
		t.Fatalf("season buy: ratio %v up to %v buy %v", ratio, upTo, buy)
	}
	if _, _, buy := seasonBuy(900, 1000, 30, 100, 20, 0); buy != 0 {
		t.Fatalf("no margin: nothing to buy, got %v", buy)
	}
	if _, upTo, _ := seasonBuy(2000, 1000, 100, 100, 20, 0); upTo <= 140 {
		t.Fatalf("full value back after the season: buy deep, got %v", upTo)
	}
}
