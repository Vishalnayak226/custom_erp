package engines

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"wholeops_erp/db"
)

// Ask 476.2: a saved bill's payment is corrected while its till is open. The
// clearing accounts move by the difference only, every line still adds up to
// its net, the drawer's expected cash follows, a repeat changes nothing, two
// corrections at once leave the books matching the bill, and a refused
// posting leaves the bill as it was.
func TestPOSBillCorrectionPayment(t *testing.T) {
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
		exec("INSERT INTO "+schemaName+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'u-c1')", id, doctype, raw, status)
	}
	const loc, cust, session = "STORE-BC", "CUST-BC", "SESS-BC"
	insert(loc, "Location", "Active", map[string]interface{}{"code": loc, "name": "Store BC", "type": "Store", "sellable": "Yes"})
	insert("SHIRT", "Item", "Active", map[string]interface{}{"code": "SHIRT", "name": "SHIRT", "sale_price": 1000.0, "hsn_code": "6109", "tax_treatment": "Taxable", "gst_rate": 5.0})
	insert("BELT", "Item", "Active", map[string]interface{}{"code": "BELT", "name": "BELT", "sale_price": 333.0, "hsn_code": "4203", "tax_treatment": "Taxable", "gst_rate": 18.0})
	insert(session, "POSSession", "Open", map[string]interface{}{"cashier": "cashier1", "location": loc, "opening_cash": 0.0, "status": "Open"})
	if _, err := PostInventoryLedger(tenantID, loc, []interface{}{map[string]interface{}{"sku": "SHIRT", "qty": 10.0}, map[string]interface{}{"sku": "BELT", "qty": 10.0}}, false); err != nil {
		t.Fatal(err)
	}
	sell := func(cart string, qty int) {
		t.Helper()
		q, err := ResolvePOSQuote(tenantID, QuoteRequest{Location: loc, CustomerID: cust, Lines: []QuoteLineRequest{{Sku: "SHIRT", Qty: qty}, {Sku: "BELT", Qty: 1}}})
		if err != nil {
			t.Fatalf("quote %s: %v", cart, err)
		}
		insert(cart, "POSCart", "Processing", map[string]interface{}{"location": loc, "payment_mode": "Cash", "customer_id": cust,
			"pos_session": session, "cashier": "cashier1", "items": POSCartItemsFromQuote(q), "gst_breakdown": q.GSTBreakdown})
		if _, _, err := FinalizePOSCheckout(tenantID, cart, ""); err != nil {
			t.Fatalf("finalize %s: %v", cart, err)
		}
	}
	clearing := func(cart, kind string) int64 {
		var dr, cr int64
		_ = db.DB.QueryRow(`SELECT COALESCE(SUM(debit),0), COALESCE(SUM(credit),0) FROM `+schemaName+`.gl_postings WHERE document_type = 'POSCart' AND document_id = $1 AND account_code = $2`,
			cart, paymentModeClearingAccount(kind)).Scan(&dr, &cr)
		return dr - cr
	}
	bill := func(cart string) map[string]interface{} {
		t.Helper()
		data, _, err := fetchDocData(tenantID, "POSCart", cart)
		if err != nil || data == nil {
			t.Fatalf("bill %s: %v", cart, err)
		}
		return data
	}
	// Every line adds up to its net, and the money by kind is what the
	// clearing accounts moved by since the sale.
	reconcile := func(cart string, before map[string]int64, label string) map[string]int64 {
		t.Helper()
		alloc, err := billAllocation(bill(cart))
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range alloc {
			var sum int64
			for _, v := range l.Tenders {
				sum += v
			}
			if sum != l.NetPaise+l.RoundOffPaise {
				t.Fatalf("%s: line %s tenders %v add up to %d, not %d", label, l.SKU, l.Tenders, sum, l.NetPaise+l.RoundOffPaise)
			}
		}
		byKind := billMoneyByKind(alloc)
		for _, k := range posMoneyModes {
			if moved := clearing(cart, k) - before["gl:"+k]; moved != byKind[k]-before[k] {
				t.Fatalf("%s: %s clearing moved %d, the bill's %s moved %d", label, k, moved, k, byKind[k]-before[k])
			}
		}
		return byKind
	}
	snapshot := func(cart string) map[string]int64 {
		alloc, _ := billAllocation(bill(cart))
		s := billMoneyByKind(alloc)
		for _, k := range posMoneyModes {
			s["gl:"+k] = clearing(cart, k)
		}
		return s
	}
	code := func(err error) string {
		var ve *ValidationError
		if errors.As(err, &ve) {
			return ve.Code
		}
		return ""
	}

	const cart = "CART-BC-1"
	sell(cart, 2)
	start := snapshot(cart)
	due := start["Cash"]
	if due <= 0 || start["Card"] != 0 {
		t.Fatalf("the sale should be all cash: %v", start)
	}
	drawer := func() float64 {
		v, err := expectedCashForSession(tenantID, session, 0)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	drawerBefore := drawer()

	st, err := POSBillCorrectionStateFor(tenantID, RoleCashier, "cashier1", cart)
	if err != nil || !st.Can || len(st.Parts) != 1 || st.Parts[0].Mode != "Cash" || RupeesToPaise(st.MoneyDue) != due {
		t.Fatalf("state: %v %+v", err, st)
	}
	split := POSBillCorrection{Tenders: []POSTender{{Mode: "Card", Name: "Card", Amount: 100, Reference: "SLIP-1"}}, PaymentMode: "Cash", Reason: "paid 100 by card"}
	// Another cashier, and no reason, are refused.
	if _, err := CorrectPOSBill(tenantID, RoleCashier, "cashier2", cart, split); code(err) != "GLOBAL-0011" {
		t.Fatalf("another cashier corrected the bill: %v", err)
	}
	noReason := split
	noReason.Reason = " "
	if _, err := CorrectPOSBill(tenantID, RoleCashier, "cashier1", cart, noReason); code(err) != BillCorrectCode {
		t.Fatalf("a correction without a reason: %v", err)
	}
	// More than the bill is refused.
	over := split
	over.Tenders = []POSTender{{Mode: "Card", Amount: PaiseToRupees(due) + 1}}
	if _, err := CorrectPOSBill(tenantID, RoleCashier, "cashier1", cart, over); code(err) != "POSOFF-0604" {
		t.Fatalf("a split above the bill: %v", err)
	}
	if got := snapshot(cart); got["Card"] != 0 || got["gl:Card"] != start["gl:Card"] {
		t.Fatalf("a refused correction moved money: %v", got)
	}

	// Cash 100 less, Card 100 more: in the books, on the lines and in the drawer.
	out, err := CorrectPOSBill(tenantID, RoleCashier, "cashier1", cart, split)
	if err != nil || len(out.Changed) != 1 || out.Changed[0] != "payment" {
		t.Fatalf("correct: %v %+v", err, out)
	}
	got := reconcile(cart, start, "after the split")
	if got["Card"] != 10000 || got["Cash"] != due-10000 {
		t.Fatalf("after the split: %v, want Card 10000 and Cash %d", got, due-10000)
	}
	if d := drawer(); RupeesToPaise(drawerBefore-d) != 10000 {
		t.Fatalf("drawer expected %.2f, was %.2f: should be 100 less", d, drawerBefore)
	}
	data := bill(cart)
	if strField(data, "payment_mode") != "Cash" || len(billCorrections(data)) != 1 {
		t.Fatalf("stamp: %v", data["corrections"])
	}
	// A repeat changes nothing.
	again, err := CorrectPOSBill(tenantID, RoleCashier, "cashier1", cart, split)
	if err != nil || !again.Replayed || len(again.Changed) != 0 {
		t.Fatalf("repeat: %v %+v", err, again)
	}
	if n := len(billCorrections(bill(cart))); n != 1 {
		t.Fatalf("a repeat logged a correction: %d", n)
	}
	reconcile(cart, start, "after the repeat")

	// Two corrections at once: each waits for the other, and the books match
	// the bill afterwards.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, c := range []POSBillCorrection{
		{Tenders: []POSTender{{Mode: "Card", Amount: 200}}, PaymentMode: "Cash", Reason: "card 200"},
		{Tenders: []POSTender{{Mode: "UPI", Amount: 300, Reference: "UTR-1"}}, PaymentMode: "Cash", Reason: "upi 300"},
	} {
		wg.Add(1)
		go func(i int, c POSBillCorrection) {
			defer wg.Done()
			_, errs[i] = CorrectPOSBill(tenantID, RoleStoreManager, "manager1", cart, c)
		}(i, c)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("concurrent corrections: %v / %v", errs[0], errs[1])
	}
	got = reconcile(cart, start, "after two at once")
	if !(got["Card"] == 20000 && got["UPI"] == 0) && !(got["UPI"] == 30000 && got["Card"] == 0) {
		t.Fatalf("after two at once: %v", got)
	}
	if n := len(billCorrections(bill(cart))); n != 3 {
		t.Fatalf("corrections logged: %d, want 3", n)
	}

	// A refused posting (the month is closed) leaves the bill as it was.
	beforeClosed := snapshot(cart)
	exec("INSERT INTO " + schemaName + ".accounting_periods (period_name, start_date, end_date, status, created_by) VALUES ('Closed', CURRENT_DATE - 1, CURRENT_DATE + 1, 'Closed', 'tester')")
	if _, err := CorrectPOSBill(tenantID, RoleStoreManager, "manager1", cart, POSBillCorrection{PaymentMode: "Card", Reason: "all card"}); err == nil {
		t.Fatalf("a correction posted into a closed month")
	}
	exec("DELETE FROM " + schemaName + ".accounting_periods WHERE period_name = 'Closed'")
	after := snapshot(cart)
	for k, v := range beforeClosed {
		if after[k] != v {
			t.Fatalf("a refused correction changed %s: %d -> %d", k, v, after[k])
		}
	}
	if n := len(billCorrections(bill(cart))); n != 3 {
		t.Fatalf("a refused correction was logged: %d", n)
	}

	// All of it back to cash: the books are where the sale left them.
	if _, err := CorrectPOSBill(tenantID, RoleStoreManager, "manager1", cart, POSBillCorrection{PaymentMode: "Cash", Reason: "it was cash after all"}); err != nil {
		t.Fatal(err)
	}
	if got := reconcile(cart, start, "back to cash"); got["Cash"] != due {
		t.Fatalf("back to cash: %v", got)
	}

	// A return against the bill, or a closed till, ends corrections.
	sell("CART-BC-2", 1)
	insert("RET-BC-2", "ReturnRequest", "Draft", map[string]interface{}{"original_order_id": "CART-BC-2"})
	if _, err := CorrectPOSBill(tenantID, RoleStoreManager, "manager1", "CART-BC-2", split); code(err) != BillCorrectCode {
		t.Fatalf("a returned bill was corrected: %v", err)
	}
	exec("UPDATE "+schemaName+".documents SET status = 'Closed' WHERE id = $1", session)
	if _, err := CorrectPOSBill(tenantID, RoleStoreManager, "manager1", cart, split); code(err) != BillCorrectCode {
		t.Fatalf("a bill of a closed till was corrected: %v", err)
	}
	if st, err := POSBillCorrectionStateFor(tenantID, RoleStoreManager, "manager1", cart); err != nil || st.Can || st.Why == "" {
		t.Fatalf("state of a closed till's bill: %v %+v", err, st)
	}
}

// Ask 476.2: a corrected salesman takes the bill's incentive with them, and
// back again (A, B, A), and none when the salesman is cleared; the expense
// account always nets to what the bill's salesman holds.
func TestPOSBillCorrectionMovesIncentive(t *testing.T) {
	f := newIncFixture(t)
	f.on()
	f.rule("INC-R1", "CAT-B", 0, 50)
	f.seed("SESS-INC-M", "POSSession", "Open", map[string]interface{}{"cashier": "cashier1", "location": "HO", "status": "Open"})
	alloc, _ := json.Marshal([]map[string]interface{}{{"sku": "ITEM-INC-B", "qty": 1, "gross_paise": 11800, "offer_paise": 1800, "net_paise": 10000, "tenders": map[string]interface{}{"Cash": 10000}}})
	costs, _ := json.Marshal([]map[string]interface{}{{"sku": "ITEM-INC-B", "qty": 1, "value_paise": 5000}})
	const cart = "CART-INC-M"
	f.seed(cart, "POSCart", "Paid", map[string]interface{}{"salesman_id": "SM-A", "location": "HO", "payment_mode": "Cash",
		"pos_session": "SESS-INC-M", "allocation": json.RawMessage(alloc), "sale_costs": json.RawMessage(costs),
		"gst_breakdown": map[string]interface{}{"taxable_amount": 100.0, "total_amount": 118.0}})
	if err := AccrueSaleIncentives(f.tenantID, "POSCart", cart); err != nil {
		t.Fatal(err)
	}
	expense, _ := incentiveAccounts(f.tenantID)
	check := func(label string, want map[string]int64) {
		t.Helper()
		got := f.entries(cart)
		var held int64
		for _, s := range []string{"SM-A", "SM-B"} {
			if got[s] != want[s] {
				t.Fatalf("%s: incentive %v, want %v", label, got, want)
			}
			held += got[s]
		}
		if dr, cr := f.journal("SalesIncentive", cart, expense); dr-cr != held {
			t.Fatalf("%s: expense nets %d, the salesmen hold %d", label, dr-cr, held)
		}
	}
	check("sold by A", map[string]int64{"SM-A": 1738})
	move := func(to, label string, want map[string]int64) {
		t.Helper()
		out, err := CorrectPOSBill(f.tenantID, RoleCashier, "cashier1", cart, POSBillCorrection{PaymentMode: "Cash", SalesmanID: to, Reason: "wrong salesman"})
		if err != nil || len(out.Changed) != 1 || out.Changed[0] != "salesman" {
			t.Fatalf("%s: %v %+v", label, err, out)
		}
		if data, _, _ := fetchDocData(f.tenantID, "POSCart", cart); strField(data, "salesman_id") != to {
			t.Fatalf("%s: bill salesman %q", label, strField(data, "salesman_id"))
		}
		check(label, want)
	}
	move("SM-B", "A to B", map[string]int64{"SM-B": 1738})
	move("SM-A", "B back to A", map[string]int64{"SM-A": 1738})
	move("", "cleared", map[string]int64{})
	if _, err := CorrectPOSBill(f.tenantID, RoleCashier, "cashier1", cart, POSBillCorrection{PaymentMode: "Cash", SalesmanID: "SM-X", Reason: "x"}); err == nil {
		t.Fatalf("a salesman not of the store was put on the bill")
	}
}
