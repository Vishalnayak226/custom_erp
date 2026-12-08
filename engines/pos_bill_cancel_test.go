package engines

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"wholeops_erp/db"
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

// 370.1: a cancel that stopped part-way is finished by the next try, whoever
// makes it: the same return, one refund, one audit row, and stock and money
// as a clean cancel. A return of the cancel rejected on the Returns screen is
// replaced by a fresh one.
func TestPOSBillCancelResumes(t *testing.T) {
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
	insert := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		exec("INSERT INTO "+schemaName+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'u-a1')", id, doctype, raw, status)
	}
	const loc, cust = "STORE-RS", "CUST-RS"
	insert(loc, "Location", "Active", map[string]interface{}{"code": loc, "name": "Store RS", "type": "Store", "sellable": "Yes"})
	insert("SHIRT", "Item", "Active", map[string]interface{}{"code": "SHIRT", "name": "SHIRT", "sale_price": 1000.0, "hsn_code": "6109", "tax_treatment": "Taxable", "gst_rate": 5.0})
	if _, err := PostInventoryLedger(tenantID, loc, []interface{}{map[string]interface{}{"sku": "SHIRT", "qty": 20.0}}, false); err != nil {
		t.Fatal(err)
	}
	sell := func(cart string) {
		t.Helper()
		q, err := ResolvePOSQuote(tenantID, QuoteRequest{Location: loc, CustomerID: cust, Lines: []QuoteLineRequest{{Sku: "SHIRT", Qty: 1}}})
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
	count := func(q string, args ...interface{}) int {
		t.Helper()
		var n int
		if err := db.DB.QueryRow(fmt.Sprintf(q, schemaName), args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ledger := func(returnID, refundID string) map[string]float64 {
		t.Helper()
		rows, err := db.DB.Query(`SELECT account_code, COALESCE(SUM(debit - credit), 0) FROM `+schemaName+`.gl_postings
			WHERE document_id = $1 OR document_id = $2 GROUP BY account_code`, returnID, refundID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]float64{}
		for rows.Next() {
			var acct string
			var v float64
			if err := rows.Scan(&acct, &v); err != nil {
				t.Fatal(err)
			}
			if v = math.Round(v*100) / 100; v != 0 {
				out[acct] = v
			}
		}
		return out
	}
	cancel := func(cart string) (*BillCancelResult, error) {
		return CancelPOSBillBy(tenantID, RoleAdmin, "u-a2", "admin2", cart, loc, "wrong size")
	}

	// A clean cancel of the same bill is what every resumed one must equal.
	sell("CART-RS-REF")
	before := stock()
	if _, err := CancelPOSBillBy(tenantID, RoleAdmin, "u-a2", "admin2", "CART-RS-REF", loc, ""); err == nil {
		t.Fatalf("a cancel with nothing stopped went through without a reason")
	}
	clean, err := cancel("CART-RS-REF")
	if err != nil || clean.Status != BillCancelStatusCancelled || clean.Refund <= 0 || stock() != before+1 {
		t.Fatalf("clean cancel: %v %+v, stock %v want %v", err, clean, stock(), before+1)
	}
	if bill, _, _ := fetchDocData(tenantID, "POSCart", "CART-RS-REF"); strField(bill, "cancel_reason") != "wrong size" {
		t.Errorf("clean cancel reason %q", strField(bill, "cancel_reason"))
	}
	want := ledger(clean.ReturnRequestID, clean.RefundRequestID)
	if len(want) == 0 {
		t.Fatalf("a clean cancel posted nothing")
	}

	// Stopped after each step of the return by admin1; admin2's try finishes it.
	steps := []string{"raised", "approved", "received", "inspected", "refund approved", "refunded"}
	for n, step := range steps {
		cart := fmt.Sprintf("CART-RS-%d", n)
		sell(cart)
		before := stock()
		cmd, err := CreateReturnRequestCommand(tenantID, "Customer Return", loc, cart, "", "admin1", billCancelKey(cart, 1), "", []ReturnItemInput{{SKU: "SHIRT", Qty: 1}}, nil)
		if err != nil {
			t.Fatalf("%s: raise: %v", step, err)
		}
		rid, refundID := cmd.ReturnRequestID, ""
		do := func(k int, f func() error) {
			t.Helper()
			if n >= k {
				if err := f(); err != nil {
					t.Fatalf("%s: step %d: %v", step, k, err)
				}
			}
		}
		do(1, func() error { return approveReturnRequest(tenantID, rid, "admin1", false) })
		do(2, func() error { return ReceiveReturnRequest(tenantID, rid, "admin1") })
		do(3, func() error {
			_, id, err := ApplyReturnQC(tenantID, rid, map[string]string{"SHIRT": "Sellable"}, "admin1")
			refundID = id
			return err
		})
		do(4, func() error { return approveRefundRequest(tenantID, refundID, "admin1", false) })
		do(5, func() error { return ProcessRefundRequest(tenantID, refundID, "admin1", RefundMethodOriginalPayment) })

		// The till offers Finish, which sends no reason (370.1).
		if st := BillCancelStateFor(tenantID, RoleStoreManager, cart); st == nil || !st.Approved || st.ResumeReturnID != rid {
			t.Fatalf("%s: state: %+v", step, st)
		}
		out, err := CancelPOSBillBy(tenantID, RoleAdmin, "u-a2", "admin2", cart, loc, "")
		if err != nil || out.Status != BillCancelStatusCancelled || out.ReturnRequestID != rid {
			t.Fatalf("%s: resume: %v %+v (return %s)", step, err, out, rid)
		}
		if bill, _, _ := fetchDocData(tenantID, "POSCart", cart); strField(bill, "cancel_reason") != "finishing the cancel started with return "+rid {
			t.Errorf("%s: reason %q", step, strField(bill, "cancel_reason"))
		}
		if st := BillCancelStateFor(tenantID, RoleStoreManager, cart); st != nil {
			t.Errorf("%s: a cancelled bill still has a cancel state: %+v", step, st)
		}
		if out.Refund != clean.Refund || stock() != before+1 {
			t.Errorf("%s: refund %v want %v, stock %v want %v", step, out.Refund, clean.Refund, stock(), before+1)
		}
		if c := count(`SELECT count(*) FROM %s.documents WHERE doctype = 'ReturnRequest' AND data->>'original_order_id' = $1`, cart); c != 1 {
			t.Errorf("%s: %d returns, want 1", step, c)
		}
		if c := count(`SELECT count(*) FROM %s.documents WHERE doctype = 'RefundRequest' AND data->>'return_request_id' = $1`, rid); c != 1 {
			t.Errorf("%s: %d refunds, want 1", step, c)
		}
		if c := count(`SELECT count(*) FROM %s.documents WHERE doctype = 'RefundRequest' AND id = $1 AND data->>'status' = 'Processed'`, out.RefundRequestID); c != 1 {
			t.Errorf("%s: refund %s not processed", step, out.RefundRequestID)
		}
		if c := count(`SELECT count(*) FROM %s.audit_logs WHERE action = 'POS_BILL_CANCELLED' AND details LIKE $1`, "Bill "+cart+" cancelled%"); c != 1 {
			t.Errorf("%s: %d cancel audit rows, want 1", step, c)
		}
		if got := ledger(rid, out.RefundRequestID); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: ledger %v, want %v as a clean cancel", step, got, want)
		}
		if again, err := cancel(cart); err != nil || !again.Replayed || again.ReturnRequestID != rid {
			t.Errorf("%s: repeat: %v %+v", step, err, again)
		}
	}

	// The cancel's return was rejected on the Returns screen: a fresh one.
	sell("CART-RS-REJ")
	before = stock()
	cmd, err := CreateReturnRequestCommand(tenantID, "Customer Return", loc, "CART-RS-REJ", "", "admin1", billCancelKey("CART-RS-REJ", 1), "", []ReturnItemInput{{SKU: "SHIRT", Qty: 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE `+schemaName+`.documents SET status = 'Rejected', data = data || '{"status":"Rejected"}' WHERE id = $1`, cmd.ReturnRequestID)
	out, err := cancel("CART-RS-REJ")
	if err != nil || out.Status != BillCancelStatusCancelled || out.ReturnRequestID == cmd.ReturnRequestID || stock() != before+1 {
		t.Fatalf("after a rejected return: %v %+v, stock %v want %v", err, out, stock(), before+1)
	}
	if c := count(`SELECT count(*) FROM %s.documents WHERE doctype = 'ReturnRequest' AND id = $1 AND data->>'idempotency_key' LIKE $2`,
		out.ReturnRequestID, "%:bill-cancel:CART-RS-REJ#2"); c != 1 {
		t.Errorf("the fresh return is not the cancel's second")
	}
}

func TestBillCancelKeyMatch(t *testing.T) {
	for _, c := range []struct {
		key  string
		want bool
	}{
		{"returns.create:admin1:" + billCancelKey("CART-1", 1), true},
		{"returns.create:admin1:" + billCancelKey("CART-1", 3), true},
		{"returns.create:admin1:bill-cancel:CART-10", false},
		{"returns.create:admin1:bill-cancel:CART-1#", false},
		{"returns.create:admin1:bill-cancel:CART-1#2x", false},
		{"returns.create:admin1:refund-CART-1", false},
		{"", false},
	} {
		if got := isBillCancelKey(c.key, "CART-1"); got != c.want {
			t.Errorf("isBillCancelKey(%q) = %v, want %v", c.key, got, c.want)
		}
	}
}
