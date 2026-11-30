package engines

import (
	"encoding/json"
	"testing"

	"custom_erp/db"
)

// 346.9: a Store Manager's bill cancel waits for approval. The asker cannot
// decide it, nor can another Store Manager; the approval cancels the bill as
// the approver, a rejection changes nothing, and with no rule at the bill's
// amount the Store Manager cancels at once. An approved cancel that did not go
// through is finished by the till's button.
func TestPOSBillCancelNeedsApproval(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schemaName := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schemaName)
	if _, err := ProvisionTenantSchema(tenantID, schemaName, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// The rule the release adds, whether or not this database has it yet.
	exec("DELETE FROM " + schemaName + ".approval_rules WHERE doctype = 'POSBillCancel'")
	exec("INSERT INTO " + schemaName + ".approval_rules (doctype, min_amount, max_amount, required_role) VALUES ('POSBillCancel', 0, NULL, 'Area Manager')")
	insert := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		exec("INSERT INTO "+schemaName+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'u-sm1')", id, doctype, raw, status)
	}
	const loc, cust = "STORE-BA", "CUST-BA"
	insert(loc, "Location", "Active", map[string]interface{}{"code": loc, "name": "Store BA", "type": "Store", "sellable": "Yes"})
	insert("SHIRT", "Item", "Active", map[string]interface{}{"code": "SHIRT", "name": "SHIRT", "sale_price": 1000.0, "hsn_code": "6109", "tax_treatment": "Taxable", "gst_rate": 5.0})
	if _, err := PostInventoryLedger(tenantID, loc, []interface{}{map[string]interface{}{"sku": "SHIRT", "qty": 10.0}}, false); err != nil {
		t.Fatal(err)
	}
	sell := func(cart string, qty int) {
		t.Helper()
		q, err := ResolvePOSQuote(tenantID, QuoteRequest{Location: loc, CustomerID: cust, Lines: []QuoteLineRequest{{Sku: "SHIRT", Qty: qty}}})
		if err != nil {
			t.Fatalf("quote %s: %v", cart, err)
		}
		insert(cart, "POSCart", "Processing", map[string]interface{}{"location": loc, "payment_mode": "Cash", "customer_id": cust,
			"items": POSCartItemsFromQuote(q), "gst_breakdown": q.GSTBreakdown})
		if _, _, err := FinalizePOSCheckout(tenantID, cart, ""); err != nil {
			t.Fatalf("finalize %s: %v", cart, err)
		}
	}
	stock := func() float64 {
		var v float64
		_ = db.DB.QueryRow(`SELECT COALESCE(SUM(on_hand), 0) FROM `+schemaName+`.inventory_availability WHERE sku = 'SHIRT' AND location_code = $1`, loc).Scan(&v)
		return v
	}
	cancelled := func(cart string) map[string]interface{} {
		data, _, _ := fetchDocData(tenantID, "POSCart", cart)
		if data == nil || !truthy(data["bill_cancelled"]) {
			return nil
		}
		return data
	}

	// Asked by a Store Manager: it waits and nothing moves.
	sell("CART-BA-1", 2)
	before := stock()
	if _, err := CancelPOSBillBy(tenantID, RoleCashier, "u-c1", "cashier1", "CART-BA-1", loc, "wrong size"); err == nil {
		t.Fatalf("a cashier asked to cancel a bill")
	}
	out, err := CancelPOSBillBy(tenantID, RoleStoreManager, "u-sm1", "manager1", "CART-BA-1", loc, "wrong size")
	if err != nil || out.Status != BillCancelStatusPending || out.RequestID == "" {
		t.Fatalf("ask: %v %+v", err, out)
	}
	if stock() != before || cancelled("CART-BA-1") != nil {
		t.Fatalf("an ask moved stock or cancelled the bill")
	}
	if st := BillCancelStateFor(tenantID, RoleStoreManager, "CART-BA-1"); st == nil || !st.Pending || st.RequestID != out.RequestID {
		t.Fatalf("state while waiting: %+v", st)
	}
	again, err := CancelPOSBillBy(tenantID, RoleStoreManager, "u-sm1", "manager1", "CART-BA-1", loc, "again")
	if err != nil || again.RequestID != out.RequestID || !again.Replayed {
		t.Fatalf("a second ask must point at the first: %v %+v", err, again)
	}
	// Neither the asker nor another Store Manager decides it.
	if err := DecideApproval(tenantID, POSBillCancelDoctype, out.RequestID, "u-sm1", RoleStoreManager, loc, "Approved", ""); err == nil {
		t.Fatalf("the asker approved their own cancel")
	}
	if err := DecideApproval(tenantID, POSBillCancelDoctype, out.RequestID, "u-sm2", RoleStoreManager, loc, "Approved", ""); err == nil {
		t.Fatalf("another Store Manager approved a cancel")
	}
	// The Area Manager approves: the bill is cancelled, the approver recorded.
	if err := DecideApproval(tenantID, POSBillCancelDoctype, out.RequestID, "u-am", "Area Manager", "", "Approved", ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	bill := cancelled("CART-BA-1")
	if bill == nil || stock() != before+2 {
		t.Fatalf("approved cancel: bill %v, stock %v want %v", bill, stock(), before+2)
	}
	if strField(bill, "cancel_request_id") != out.RequestID || strField(bill, "cancel_approved_by") != "u-am" || strField(bill, "cancel_requested_by") != "manager1" {
		t.Errorf("bill stamp: %v", bill)
	}
	req, _, _ := fetchDocData(tenantID, POSBillCancelDoctype, out.RequestID)
	if !truthy(req["applied"]) || strField(req, "return_request_id") != strField(bill, "cancel_return_id") {
		t.Errorf("request stamp: %v", req)
	}
	if st := BillCancelStateFor(tenantID, RoleStoreManager, "CART-BA-1"); st != nil {
		t.Errorf("a cancelled bill still has a cancel state: %+v", st)
	}

	// Rejected: the bill stays, and the till may ask again.
	sell("CART-BA-2", 1)
	out2, err := CancelPOSBillBy(tenantID, RoleStoreManager, "u-sm1", "manager1", "CART-BA-2", loc, "wrong size")
	if err != nil || out2.Status != BillCancelStatusPending {
		t.Fatalf("ask 2: %v %+v", err, out2)
	}
	if err := DecideApproval(tenantID, POSBillCancelDoctype, out2.RequestID, "u-admin", RoleAdmin, "", "Rejected", "customer kept it"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if cancelled("CART-BA-2") != nil {
		t.Fatalf("a rejected cancel cancelled the bill")
	}
	if st := BillCancelStateFor(tenantID, RoleStoreManager, "CART-BA-2"); st == nil || !st.NeedsApproval || st.Pending {
		t.Fatalf("state after a rejection: %+v", st)
	}

	// No rule at the bill's amount: the Store Manager cancels at once.
	exec("UPDATE " + schemaName + ".approval_rules SET min_amount = 100000 WHERE doctype = 'POSBillCancel'")
	if st := BillCancelStateFor(tenantID, RoleStoreManager, "CART-BA-2"); st != nil {
		t.Fatalf("state below every slab: %+v", st)
	}
	direct, err := CancelPOSBillBy(tenantID, RoleStoreManager, "u-sm1", "manager1", "CART-BA-2", loc, "wrong size")
	if err != nil || direct.Status != BillCancelStatusCancelled || cancelled("CART-BA-2") == nil {
		t.Fatalf("direct cancel: %v %+v", err, direct)
	}
	exec("UPDATE " + schemaName + ".approval_rules SET min_amount = 0 WHERE doctype = 'POSBillCancel'")

	// Approved but not done: the till's button finishes it, no reason needed.
	sell("CART-BA-3", 1)
	reqID := NewDocID("POSBC")
	insert(reqID, POSBillCancelDoctype, "Approved", map[string]interface{}{"bill_number": "CART-BA-3", "store": loc, "reason": "wrong size",
		"requested_by": "manager1", "approved_by": "u-am", "cancel_error": "the refund could not be posted", "status": "Approved"})
	if st := BillCancelStateFor(tenantID, RoleStoreManager, "CART-BA-3"); st == nil || !st.Approved || st.Error == "" {
		t.Fatalf("state when approved, not done: %+v", st)
	}
	fin, err := CancelPOSBillBy(tenantID, RoleStoreManager, "u-sm1", "manager1", "CART-BA-3", loc, "")
	if err != nil || fin.Status != BillCancelStatusCancelled || fin.RequestID != reqID {
		t.Fatalf("finish: %v %+v", err, fin)
	}
	if b := cancelled("CART-BA-3"); b == nil || strField(b, "cancel_approved_by") != "u-am" {
		t.Errorf("finished cancel: %v", b)
	}
	if r3, _, _ := fetchDocData(tenantID, POSBillCancelDoctype, reqID); !truthy(r3["applied"]) || strField(r3, "cancel_error") != "" {
		t.Errorf("finished request: %v", r3)
	}
}
