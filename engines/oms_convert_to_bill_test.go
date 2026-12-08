package engines

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 346.8: Convert to bill picks and packs what is left of the store's task by
// SKU, packages it and bills it on the store's till series in one action. A
// second run returns the same bill, and another store converts nothing.
func TestConvertOrderToBill(t *testing.T) {
	schema := spFixture(t)
	var ready bool
	_ = db.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM ` + schema + `.doctype_meta WHERE name = 'OMSBill')`).Scan(&ready)
	if !ready {
		t.Skip("db/migrations/migrations_stage88_3_oms_bill.sql has not been applied to this database")
	}
	t.Cleanup(func() {
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE doctype = 'OMSBill' AND data->>'sales_order_id' = $1`, spOrder)
	})

	// The order is with Pick and nothing is picked yet; 2 of SKU A were
	// short-picked earlier, so 8 are left to take.
	items, _ := json.Marshal([]map[string]interface{}{
		{"sku": spSKU, "qty": 10, "picked_qty": 0, "packed_qty": 0, "short_qty": 2},
		{"sku": spSKUB, "qty": 2, "picked_qty": 0, "packed_qty": 0, "short_qty": 0},
	})
	if _, err := db.DB.Exec(`UPDATE `+schema+`.documents SET status = 'Released', data = data || '{"order_status": "Released"}'::jsonb WHERE id = $1`, spOrder); err != nil {
		t.Fatalf("release the order: %v", err)
	}
	if _, err := db.DB.Exec(`UPDATE `+schema+`.documents SET status = 'Pending', data = data || jsonb_build_object('status', 'Pending', 'items', $2::jsonb) WHERE id = $1`, spTask, string(items)); err != nil {
		t.Fatalf("reset the task: %v", err)
	}

	// Another store has nothing of this order: refused, nothing moves.
	if _, err := ConvertOrderToBill("default", spOrder, "TEST-PKG-ELSEWHERE", "tester"); err == nil {
		t.Fatal("a store with no task of the order converted it")
	}
	if task, _ := loadPickPackTask(schema, spTask); task.status != "Pending" {
		t.Fatalf("the refused convert moved the task to %s", task.status)
	}
	if _, err := ConvertOrderToBill("default", spOrder, "", "tester"); err == nil {
		t.Error("a convert with no store was accepted")
	}

	tillCounter := func() (n int64) {
		_ = db.DB.QueryRow(`SELECT COALESCE(MAX(current_val), 0) FROM `+schema+`.sequence_counters WHERE doc_type = 'POSBILL' AND store_code = $1 AND financial_year = $2`,
			spLocation, documentFinancialYear(time.Now())).Scan(&n)
		return
	}
	before := tillCounter()
	bills, err := ConvertOrderToBill("default", spOrder, spLocation, "tester")
	if err != nil {
		t.Fatalf("ConvertOrderToBill: %v", err)
	}
	if len(bills) != 1 || bills[0].BillNumber == "" || bills[0].PackageID == "" {
		t.Fatalf("bills = %+v, want one bill with a number and a package", bills)
	}
	if after := tillCounter(); GetSettingBool("default", SettingOMSBillPOSSeries) && (after != before+1 || !strings.HasSuffix(bills[0].BillNumber, fmt.Sprintf("%d", after))) {
		t.Errorf("bill %s did not take the store's next till bill number (counter %d -> %d)", bills[0].BillNumber, before, after)
	}
	task, err := loadPickPackTask(schema, spTask)
	if err != nil {
		t.Fatalf("reload task: %v", err)
	}
	if task.status != "Packed" {
		t.Errorf("task is %s after the convert, want Packed", task.status)
	}
	want := map[string][2]int{spSKU: {8, 2}, spSKUB: {2, 0}}
	for _, it := range task.items {
		if w := want[it.SKU]; it.PickedQty != w[0] || it.PackedQty != w[0] || it.ShortQty != w[1] {
			t.Errorf("%s picked %d packed %d short %d, want %d/%d/%d", it.SKU, it.PickedQty, it.PackedQty, it.ShortQty, w[0], w[0], w[1])
		}
	}
	p, _ := loadShippingPackage(schema, bills[0].PackageID)
	if p.Status != "Invoiced" || p.OMSBillID != bills[0].BillID {
		t.Errorf("package is %s with bill %q, want Invoiced with %q", p.Status, p.OMSBillID, bills[0].BillID)
	}

	// Run again: the same bill, and the till counter does not move.
	mid := tillCounter()
	again, err := ConvertOrderToBill("default", spOrder, spLocation, "tester")
	if err != nil {
		t.Fatalf("second convert: %v", err)
	}
	if len(again) != 1 || again[0].BillID != bills[0].BillID || again[0].BillNumber != bills[0].BillNumber {
		t.Errorf("second convert = %+v, want the first bill %+v", again, bills[0])
	}
	if tillCounter() != mid {
		t.Error("the second convert drew another till bill number")
	}

	// An order past Pick cannot be converted.
	if _, err := db.DB.Exec(`UPDATE `+schema+`.documents SET data = data || '{"order_status": "Shipped"}'::jsonb WHERE id = $1`, spOrder); err != nil {
		t.Fatalf("ship the order: %v", err)
	}
	if _, err := ConvertOrderToBill("default", spOrder, spLocation, "tester"); err == nil {
		t.Error("a Shipped order was converted")
	}
}
