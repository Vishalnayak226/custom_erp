package engines

import (
	"encoding/json"
	"testing"
	"wholeops_erp/db"
)

// 346.1: the Cancelled / Void Bill Register lists a bill cancelled after
// payment (it keeps status Paid, marked bill_cancelled) with who cancelled it,
// besides voided carts, and leaves an ordinary paid bill out.
func TestVoidBillRegisterListsCancelledPaidBills(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	doc := func(id, status string, data map[string]interface{}) {
		t.Helper()
		b, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1,'POSCart',$2,$3,'cashier1')", id, b, status); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	doc("BILL-OK", "Paid", map[string]interface{}{"location": "S1", "bill_number": "S1/1", "amount_paid": 500})
	doc("BILL-CX", "Paid", map[string]interface{}{"location": "S1", "bill_number": "S1/2", "amount_paid": 800,
		"bill_cancelled": true, "cancelled_by": "manager1", "cancelled_at": "2026-11-29T10:00:00+05:30", "cancel_reason": "Wrong item billed"})
	doc("CART-VOID", "Voided", map[string]interface{}{"location": "S1", "void_reason": "Customer left"})

	rows, err := reportRegistry["cat-cancelled-void-bill-register"].Run(tenantID, map[string]string{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (the cancelled bill and the voided cart): %v", len(rows), rows)
	}
	var cx map[string]interface{}
	for _, r := range rows {
		if catStr(r["sales_invoice_no"]) == "S1/1" {
			t.Errorf("an ordinary paid bill is listed: %v", r)
		}
		if catStr(r["sales_invoice_no"]) == "S1/2" {
			cx = r
		}
	}
	if cx == nil {
		t.Fatalf("the bill cancelled after payment is missing: %v", rows)
	}
	for col, want := range map[string]string{"status": "Cancelled", "reason": "Wrong item billed", "approved_by": "manager1", "approved_at": "2026-11-29T10:00:00+05:30"} {
		if got := catStr(cx[col]); got != want {
			t.Errorf("%s = %q, want %q", col, got, want)
		}
	}
}
