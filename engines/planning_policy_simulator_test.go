package engines

import (
	"encoding/json"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// TestPolicySimulatorReplay is item 323.29: the day-by-day replay, by hand.
func TestPolicySimulatorReplay(t *testing.T) {
	// Min-max 5/10, daily review, 2 days' lead, 3 a day: never out.
	mm := simulatePolicy(ResolvedPolicy{Type: PolicyMinMax, Min: 5, Max: 10, ReviewDays: 1}, 5, 10, 2, []float64{3, 3, 3, 3, 3, 3})
	if mm.Demand != 18 || mm.Sold != 18 || mm.Fill != 100 || mm.OutDays != 0 || mm.Orders != 3 || mm.Units != 18 || mm.AvgStock != 3.5 {
		t.Fatalf("min-max: %+v", mm)
	}
	// Reorder at 2, up to 4, 3 days' lead: out on days 1 and 2.
	rp := simulatePolicy(ResolvedPolicy{Type: PolicyReorderPoint, ReviewDays: 1}, 2, 4, 3, []float64{3, 3, 3, 3})
	if rp.Demand != 12 || rp.Sold != 7 || rp.Fill != 58.3 || rp.OutDays != 2 || rp.InStock != 50 || rp.Orders != 2 || rp.Units != 7 {
		t.Fatalf("reorder point: %+v", rp)
	}
	// A minimum order of 5 in multiples of 4 turns a need of 2 into 8.
	moq := simulatePolicy(ResolvedPolicy{Type: PolicyReorderPoint, ReviewDays: 1, MOQ: 5, Multiple: 4}, 3, 4, 1, []float64{2})
	if moq.Units != 8 {
		t.Fatalf("minimum and multiple: %+v", moq)
	}
}

// TestPolicySimulatorReadsHistory runs the report end to end on a client.
func TestPolicySimulatorReadsHistory(t *testing.T) {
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
	doc("SIM-L1", "Location", map[string]interface{}{"code": "SIM-L1", "name": "L1", "type": "Store", "legal_entity": "E1"})
	doc("ITEM-SIM", "Item", map[string]interface{}{"code": "SIM", "name": "Sim", "standard_cost": 100})
	exec("INSERT INTO " + schema + ".planning_demand_daily (day, sku, location_code, sales, returns, cancels, lost) " +
		"SELECT public.erp_today() - g, 'SIM', 'SIM-L1', 2, 0, 0, 0 FROM generate_series(1, 30) g")

	rows, err := SimulatePolicy(tenantID, "SIM", "SIM-L1", 30, SimPolicyInput{Type: "min-max", Min: 20, Max: 40})
	if err != nil {
		t.Fatalf("SimulatePolicy: %v", err)
	}
	if len(rows) != 2 || rows[0].Scenario != "Current" || rows[1].Scenario != "Candidate" {
		t.Fatalf("want Current and Candidate, got %+v", rows)
	}
	cur, next := rows[0], rows[1]
	if cur.Demand != 60 || next.Demand != 60 {
		t.Fatalf("both replay the same 30 days of 2: %v / %v", cur.Demand, next.Demand)
	}
	if !strings.HasPrefix(next.Policy, PolicyMinMax) || next.ReorderAt != 20 || next.UpTo != 40 {
		t.Fatalf("candidate: %+v", next)
	}
	if next.AvgValue != round2(next.AvgStock*100) {
		t.Fatalf("stock value at cost: %+v", next)
	}
	for _, c := range []struct {
		sku, loc, typ string
	}{{"", "SIM-L1", ""}, {"SIM", "NOWHERE", ""}, {"NOPE", "SIM-L1", ""}, {"SIM", "SIM-L1", "Weekly"}} {
		if _, err := SimulatePolicy(tenantID, c.sku, c.loc, 30, SimPolicyInput{Type: c.typ}); err == nil {
			t.Fatalf("%+v: want a refusal", c)
		}
	}
}
