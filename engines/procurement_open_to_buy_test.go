package engines

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// TestOpenToBuyRanksAndGates is item 323.27: the open-to-buy walk ranks the
// planning run's buys by service, counts what POs already hold, cuts strictly
// once a line does not fit, and approval refuses a cut line to anyone but the
// buyer.
func TestOpenToBuyRanksAndGates(t *testing.T) {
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
	doc := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, raw, status)
	}
	exec("DELETE FROM " + schema + ".approval_rules") // the value slab is not under test here
	day, _ := time.Parse("2006-01-02", BusinessToday())
	from, to := day.AddDate(0, 0, -10).Format("2006-01-02"), day.AddDate(0, 0, 20).Format("2006-01-02")

	doc("OTB-L1", "Location", "Active", map[string]interface{}{"code": "OTB-L1", "name": "L1", "type": "Store", "legal_entity": "E1"})
	doc("OTB-L2", "Location", "Active", map[string]interface{}{"code": "OTB-L2", "name": "L2", "type": "Store", "legal_entity": "E2"})
	for _, s := range []string{"OA", "OB", "OC", "OD"} {
		doc("ITEM-"+s, "Item", "Active", map[string]interface{}{"code": s, "name": s, "category": "Shirts"})
	}
	doc("ITEM-OZ", "Item", "Active", map[string]interface{}{"code": "OZ", "name": "OZ", "category": "Pants"})
	budget := func(id, entity string, amount float64) {
		doc(id, "Budget", "Approved", map[string]interface{}{"code": id, "account_code": "5000", "period_start": from,
			"period_end": to, "planned_amount": amount, "item_category": "Shirts", "legal_entity": entity})
	}
	budget("BUD-OTB-ALL", "", 1000) // every entity
	budget("BUD-OTB-E2", "E2", 50)  // E2's own, taken before the shared one
	po := func(id, status, at, items string) {
		doc(id, "PurchaseOrder", status, map[string]interface{}{"target_warehouse": at, "items": items})
	}
	po("PO-OTB-1", "Draft", "OTB-L1", `[{"sku":"OA","qty":10,"rate":20,"closed_qty":5}]`) // 100 still coming
	po("PO-OTB-2", "Draft", "OTB-L2", `[{"sku":"OA","qty":2,"rate":10}]`)                 // 20, E2's budget
	po("PO-OTB-3", "Cancelled", "OTB-L1", `[{"sku":"OA","qty":100,"rate":100}]`)          // not counted
	po("PO-OTB-4", "Draft", "OTB-L1", `[{"sku":"OZ","qty":5,"rate":10}]`)                 // Pants: no budget
	buy := func(id, sku, reason string, urgent bool, avail, velocity, qty, cost float64) {
		doc(id, "SupplyProposal", ProposalOpen, map[string]interface{}{"source": PlanningProposalSource, "action": ProposalPurchase,
			"location": "OTB-L1", "sku": sku, "reason_code": reason + "/" + planFromBuy, "urgent": urgent, "available": avail,
			"daily_velocity": velocity, "suggested_qty": qty, "unit_cost": cost})
	}
	buy("SP-OTB-1", "OB", planReasonTarget, false, 10, 1, 10, 30) // forecast, 300
	buy("SP-OTB-2", "OC", planReasonFloor, false, 50, 1, 10, 40)  // display floor, 400
	buy("SP-OTB-3", "OD", planReasonOrders, false, 0, 0, 10, 50)  // customer order, 500
	buy("SP-OTB-4", "OA", planReasonTarget, true, 0, 1, 10, 10)   // urgent, 100
	buy("SP-OTB-5", "OZ", planReasonTarget, false, 0, 1, 100, 10) // Pants: not gated

	rows, err := OpenToBuy(tenantID)
	if err != nil {
		t.Fatalf("OpenToBuy: %v", err)
	}
	if len(rows) != 6 {
		t.Fatalf("want 2 budgets and 4 lines, got %d rows: %+v", len(rows), rows)
	}
	head := rows[0]
	if head.Level != "Budget" || head.Sku != "BUD-OTB-ALL" || head.Committed != 100 || head.Left != 300 || head.Outcome != "4 lines, 2 cut (700.00)" {
		t.Fatalf("shared budget: %+v", head)
	}
	want := []struct {
		sku     string
		left    float64
		outcome string
	}{{"OA", 800, otbWithin}, {"OD", 300, otbWithin}, {"OC", 300, otbCut}, {"OB", 300, otbCut}}
	for i, w := range want {
		r := rows[1+i]
		if r.Rank != i+1 || r.Sku != w.sku || r.Left != w.left || r.Outcome != w.outcome {
			t.Fatalf("line %d: want %s left %.0f %s, got %+v", i+1, w.sku, w.left, w.outcome, r)
		}
	}
	// OB (300) would fit the 300 left, but OC above it did not: strict.
	if e2 := rows[5]; e2.Sku != "BUD-OTB-E2" || e2.Committed != 20 || e2.Left != 30 || e2.Outcome != "0 lines, 0 cut (0.00)" {
		t.Fatalf("E2 budget: %+v", e2)
	}

	otbRefused := func(role, id string) string {
		t.Helper()
		res, err := ApprovePlanningProposals(tenantID, "otb-test", role, PlanningApproveInput{IDs: []string{id}})
		if err != nil {
			t.Fatalf("ApprovePlanningProposals(%s, %s): %v", role, id, err)
		}
		for _, f := range res.Failed {
			if strings.Contains(f.Message, "open-to-buy") {
				return f.Message
			}
		}
		return ""
	}
	if msg := otbRefused("Store Supervisor", "SP-OTB-1"); !strings.Contains(msg, "an administrator approves") {
		t.Fatalf("a cut line with no buyer role set: want an administrator, got %q", msg)
	}
	if err := SetSetting(tenantID, PlanningOTBApproverSetting, "Merchandiser", "admin"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if msg := otbRefused("Store Supervisor", "SP-OTB-1"); !strings.Contains(msg, "Merchandiser approves") {
		t.Fatalf("a cut line: want the buyer named, got %q", msg)
	}
	for _, c := range []struct{ role, id, why string }{
		{"Merchandiser", "SP-OTB-1", "the buyer approves a cut line"},
		{"Admin", "SP-OTB-2", "an administrator approves a cut line"},
		{"Store Supervisor", "SP-OTB-4", "a line within budget needs no buyer"},
		{"Store Supervisor", "SP-OTB-5", "a line with no budget is not gated"},
	} {
		if msg := otbRefused(c.role, c.id); msg != "" {
			t.Fatalf("%s: refused %q", c.why, msg)
		}
	}
}
