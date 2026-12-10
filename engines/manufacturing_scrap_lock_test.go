package engines

// Ask 495.23 (roadmap 482.2): scrap, rework and actual-cost notes change a
// production order under its row lock. Before the fix each read the order
// without a lock and saved the whole copy back, so two scraps at once kept one,
// and a scrap written while a completion committed put back the old completed
// quantity and status.

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

func TestProductionOrderNotesKeepEveryChange(t *testing.T) {
	tenantID, schema, insert := stage135Tenant(t)
	const loc = "MFG-495"
	insert("FG-495", "Item", "Active", map[string]interface{}{"code": "FG-495", "name": "Stool"})
	insert("RM-495", "Item", "Active", map[string]interface{}{"code": "RM-495", "name": "Plank"})
	comps, _ := json.Marshal([]map[string]interface{}{{"sku": "RM-495", "qty": 1}})
	insert("BOM-495", "BOM", "Active", map[string]interface{}{"code": "BOM-495", "parent_item": "FG-495", "components": string(comps), "status": "Active"})
	insert("PRO-495", "ProductionOrder", "Draft", map[string]interface{}{"bom_id": "BOM-495", "quantity": 4, "location": loc, "status": "Draft"})
	if _, err := PostInventoryLedger(tenantID, loc, []interface{}{map[string]interface{}{"sku": "RM-495", "qty": 10.0}}, false); err != nil {
		t.Fatal(err)
	}
	if err := IssueProductionMaterial(tenantID, "PRO-495"); err != nil {
		t.Fatalf("issue: %v", err)
	}

	// Four scraps at once: all four are kept.
	const n = 4
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = PostScrap(tenantID, "PRO-495", "RM-495", 1, fmt.Sprintf("split plank %d", i+1), "tester")
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("scrap %d: %v", i+1, err)
		}
	}
	data, _, _ := fetchProductionOrder(tenantID, "PRO-495")
	var log []scrapEntry
	_ = json.Unmarshal([]byte(strField(data, "scrap_log")), &log)
	if len(log) != n {
		t.Fatalf("scrap log holds %d entries after %d scraps at once, want %d", len(log), n, n)
	}

	// A completion holds the order; a scrap arrives meanwhile. The scrap must
	// wait and keep the completion, not write back what it read before.
	hold, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback()
	if _, err := hold.Exec(`SELECT 1 FROM ` + schema + `.documents WHERE doctype = 'ProductionOrder' AND id = 'PRO-495' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(`UPDATE ` + schema + `.documents SET status = 'Completed', data = data || '{"status":"Completed","completed_qty":4}'::jsonb WHERE doctype = 'ProductionOrder' AND id = 'PRO-495'`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- PostScrap(tenantID, "PRO-495", "RM-495", 1, "late scrap", "tester") }()
	time.Sleep(300 * time.Millisecond) // the scrap reaches the order before the completion commits
	if err := hold.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("late scrap: %v", err)
	}
	data, status, _ := fetchProductionOrder(tenantID, "PRO-495")
	if status != "Completed" || numFromInterface(data["completed_qty"]) != 4 {
		t.Fatalf("after a scrap during completion: status %s, completed %v; want Completed, 4", status, data["completed_qty"])
	}
	log = nil
	_ = json.Unmarshal([]byte(strField(data, "scrap_log")), &log)
	if len(log) != n+1 {
		t.Fatalf("scrap log holds %d entries, want %d", len(log), n+1)
	}

	// Actual cost on the completed order keeps the completion too.
	if err := RecordActualProductionCost(tenantID, "PRO-495", 1234, "tester"); err != nil {
		t.Fatalf("actual cost: %v", err)
	}
	data, status, _ = fetchProductionOrder(tenantID, "PRO-495")
	if status != "Completed" || numFromInterface(data["actual_cost"]) != 1234 || numFromInterface(data["completed_qty"]) != 4 {
		t.Fatalf("after actual cost: status %s, cost %v, completed %v", status, data["actual_cost"], data["completed_qty"])
	}
}
