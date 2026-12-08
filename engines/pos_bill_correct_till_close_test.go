package engines

import (
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 481.1a: a bill's tender correction and its till's close agree in both
// commit orders. The correction checked the till was Open without a lock and
// the close counted the expected cash before taking the till, so a
// correction could change the cash after the count, or land on a till that
// had just closed. Each side is held at a known point by holding today's
// accounting period, which both of their ledger postings read.
func TestPOSBillCorrectionAndTillCloseAgree(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	insert := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'u-c1')", id, doctype, raw, status); err != nil {
			t.Fatal(err)
		}
	}
	const loc, cust = "STORE-TC", "CUST-TC"
	insert(loc, "Location", "Active", map[string]interface{}{"code": loc, "name": "Store TC", "type": "Store", "sellable": "Yes"})
	insert("SHIRT", "Item", "Active", map[string]interface{}{"code": "SHIRT", "name": "SHIRT", "sale_price": 1000.0, "hsn_code": "6109", "tax_treatment": "Taxable", "gst_rate": 5.0})
	if _, err := PostInventoryLedger(tenantID, loc, []interface{}{map[string]interface{}{"sku": "SHIRT", "qty": 10.0}}, false); err != nil {
		t.Fatal(err)
	}
	sale := func(session, cart string) {
		t.Helper()
		insert(session, "POSSession", "Open", map[string]interface{}{"cashier": "cashier1", "location": loc, "opening_cash": 0.0, "status": "Open"})
		q, err := ResolvePOSQuote(tenantID, QuoteRequest{Location: loc, CustomerID: cust, Lines: []QuoteLineRequest{{Sku: "SHIRT", Qty: 1}}})
		if err != nil {
			t.Fatal(err)
		}
		insert(cart, "POSCart", "Processing", map[string]interface{}{"location": loc, "payment_mode": "Cash", "customer_id": cust,
			"pos_session": session, "cashier": "cashier1", "items": POSCartItemsFromQuote(q), "gst_breakdown": q.GSTBreakdown})
		if _, _, err := FinalizePOSCheckout(tenantID, cart, ""); err != nil {
			t.Fatal(err)
		}
	}
	drawer := func(session string) float64 {
		v, err := expectedCashForSession(tenantID, session, 0)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	now := time.Now()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	period, err := CreateAccountingPeriod(tenantID, "T481A "+first.Format("2006-01"), first.Format("2006-01-02"), first.AddDate(0, 1, -1).Format("2006-01-02"), "system")
	if err != nil {
		t.Fatal(err)
	}
	// holdPeriod stands in for anything slow inside a posting: while held,
	// a ledger posting for today waits at the period guard.
	holdPeriod := func() *sql.Tx {
		tx, err := db.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec("SELECT 1 FROM "+schema+".accounting_periods WHERE id = $1 FOR UPDATE", period); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	waitingOn := func(like string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			var n int
			_ = db.DB.QueryRow(`SELECT COUNT(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE $1`, like).Scan(&n)
			if n > 0 {
				return
			}
		}
		t.Fatalf("nothing waited on %s", like)
	}
	cardFor100 := POSBillCorrection{Tenders: []POSTender{{Mode: "Card", Name: "Card", Amount: 100, Reference: "SLIP-T481"}}, PaymentMode: "Cash", Reason: "paid 100 by card"}
	refusal := func(err error) string {
		var ve *ValidationError
		if errors.As(err, &ve) {
			return ve.Code
		}
		return ""
	}

	// Correction first: it is mid-posting when the close starts. The close
	// waits for it, then counts the corrected cash.
	sale("SESS-TC-1", "CART-TC-1")
	before := drawer("SESS-TC-1")
	held := holdPeriod()
	corrected := make(chan error, 1)
	go func() {
		_, err := CorrectPOSBill(tenantID, RoleCashier, "cashier1", "CART-TC-1", cardFor100)
		corrected <- err
	}()
	waitingOn("%" + schema + ".accounting_periods%FOR SHARE%")
	closed := make(chan error, 1)
	go func() {
		_, err := ClosePOSSession(tenantID, "SESS-TC-1", "cashier1", before-100, "counted after the correction")
		closed <- err
	}()
	waitingOn("%" + schema + ".documents WHERE doctype = 'POSSession' AND id = $1 FOR UPDATE%")
	held.Rollback()
	if err := <-corrected; err != nil {
		t.Fatalf("the correction: %v", err)
	}
	if err := <-closed; err != nil {
		t.Fatalf("the close after the correction: %v", err)
	}
	var expected float64
	if err := db.DB.QueryRow("SELECT (data->>'expected_cash')::float8 FROM " + schema + ".documents WHERE id = 'SESS-TC-1'").Scan(&expected); err != nil {
		t.Fatal(err)
	}
	if after := drawer("SESS-TC-1"); expected != after || after != before-100 {
		t.Fatalf("the close counted %.2f expected cash; after the correction the drawer holds %.2f (was %.2f)", expected, after, before)
	}

	// Close first: it is mid-posting its variance when the correction starts.
	// The correction waits, then finds the till closed.
	sale("SESS-TC-2", "CART-TC-2")
	counted := drawer("SESS-TC-2") - 1 // a variance, so the close posts and waits on the period
	held = holdPeriod()
	go func() {
		_, err := ClosePOSSession(tenantID, "SESS-TC-2", "cashier1", counted, "one rupee short")
		closed <- err
	}()
	waitingOn("%" + schema + ".accounting_periods%FOR SHARE%")
	go func() {
		_, err := CorrectPOSBill(tenantID, RoleCashier, "cashier1", "CART-TC-2", cardFor100)
		corrected <- err
	}()
	waitingOn("%" + schema + ".documents WHERE doctype = 'POSSession' AND id = $1 FOR SHARE%")
	held.Rollback()
	if err := <-closed; err != nil {
		t.Fatalf("the close: %v", err)
	}
	if err := <-corrected; refusal(err) != BillCorrectCode {
		t.Fatalf("a correction after the till closed: %v, want %s", err, BillCorrectCode)
	}
}
