package engines

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"wholeops_erp/db"
)

// 419.8: a Tally day book reads into vouchers with Tally's signs turned the
// ERP's way, bill allocations kept on their party line, an invoice-mode sale's
// sales ledger taken from its stock line, opening stock from the stock items,
// and cancelled vouchers left out.
func TestMigrationHistoryReadsTallyXML(t *testing.T) {
	xmlText := `<ENVELOPE><BODY><IMPORTDATA><REQUESTDATA>
<TALLYMESSAGE><STOCKITEM NAME="Widget"><OPENINGBALANCE> 10 Nos</OPENINGBALANCE><OPENINGVALUE>-1000.00</OPENINGVALUE></STOCKITEM></TALLYMESSAGE>
<TALLYMESSAGE><VOUCHER VCHTYPE="Sales" ACTION="Create"><DATE>19910403</DATE><VOUCHERTYPENAME>Sales</VOUCHERTYPENAME><VOUCHERNUMBER>S-1</VOUCHERNUMBER><PARTYLEDGERNAME>Acme</PARTYLEDGERNAME>
<ALLLEDGERENTRIES.LIST><LEDGERNAME>Acme</LEDGERNAME><ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE><AMOUNT>-1180.00</AMOUNT>
<BILLALLOCATIONS.LIST><NAME>S-1</NAME><BILLTYPE>New Ref</BILLTYPE><AMOUNT>-1180.00</AMOUNT></BILLALLOCATIONS.LIST></ALLLEDGERENTRIES.LIST>
<ALLLEDGERENTRIES.LIST><LEDGERNAME>Output GST</LEDGERNAME><AMOUNT>180.00</AMOUNT></ALLLEDGERENTRIES.LIST>
<ALLINVENTORYENTRIES.LIST><STOCKITEMNAME>Widget</STOCKITEMNAME><ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE><ACTUALQTY> 4 Nos</ACTUALQTY><AMOUNT>1000.00</AMOUNT>
<BATCHALLOCATIONS.LIST><GODOWNNAME>Main Location</GODOWNNAME><ACTUALQTY> 4 Nos</ACTUALQTY><AMOUNT>1000.00</AMOUNT></BATCHALLOCATIONS.LIST>
<ACCOUNTINGALLOCATIONS.LIST><LEDGERNAME>Sales Account</LEDGERNAME><AMOUNT>1000.00</AMOUNT></ACCOUNTINGALLOCATIONS.LIST></ALLINVENTORYENTRIES.LIST>
</VOUCHER></TALLYMESSAGE>
<TALLYMESSAGE><VOUCHER VCHTYPE="Receipt"><DATE>19910405</DATE><VOUCHERTYPENAME>Receipt</VOUCHERTYPENAME><VOUCHERNUMBER>1</VOUCHERNUMBER>
<ALLLEDGERENTRIES.LIST><LEDGERNAME>Acme</LEDGERNAME><AMOUNT>1000.00</AMOUNT><BILLALLOCATIONS.LIST><NAME>S-1</NAME><BILLTYPE>Agst Ref</BILLTYPE><AMOUNT>1000.00</AMOUNT></BILLALLOCATIONS.LIST></ALLLEDGERENTRIES.LIST>
<ALLLEDGERENTRIES.LIST><LEDGERNAME>Cash</LEDGERNAME><AMOUNT>-1000.00</AMOUNT></ALLLEDGERENTRIES.LIST></VOUCHER></TALLYMESSAGE>
<TALLYMESSAGE><VOUCHER VCHTYPE="Payment"><DATE>19910406</DATE><VOUCHERTYPENAME>Payment</VOUCHERTYPENAME><ISCANCELLED>Yes</ISCANCELLED></VOUCHER></TALLYMESSAGE>
</REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>`
	vs, notes, err := readHistoryUpload("daybook.xml", []byte(xmlText))
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 3 {
		t.Fatalf("want opening stock, sale and receipt, got %d: %+v", len(vs), vs)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "1 cancelled") {
		t.Errorf("the cancelled voucher is not noted: %v", notes)
	}
	open := vs[0]
	if open.Type != vcOpeningStock || len(open.Stock) != 1 || open.Stock[0].Qty != 10 || open.Stock[0].Value != 100000 || open.Stock[0].Dir != 1 {
		t.Errorf("opening stock: %+v", open)
	}
	sale := vs[1]
	amounts := map[string]int64{}
	for _, l := range sale.Ledgers {
		amounts[l.Ledger] = l.Amount
	}
	if sale.Date != "1991-04-03" || sale.Number != "S-1" || amounts["Acme"] != 118000 || amounts["Output GST"] != -18000 || amounts["Sales Account"] != -100000 {
		t.Errorf("sale read wrong: %s %s %v", sale.Date, sale.Number, amounts)
	}
	if sale.Ledgers[0].Bills == nil || sale.Ledgers[0].Bills[0].Kind != "new" || sale.Ledgers[0].Bills[0].Amount != 118000 {
		t.Errorf("sale's bill: %+v", sale.Ledgers[0].Bills)
	}
	if len(sale.Stock) != 1 || sale.Stock[0].Godown != "Main Location" || sale.Stock[0].Qty != 4 || sale.Stock[0].Dir != -1 || sale.Stock[0].Value != 100000 {
		t.Errorf("sale's stock: %+v", sale.Stock)
	}
	rc := vs[2]
	if rc.Ledgers[0].Amount != -100000 || rc.Ledgers[0].Bills[0].Kind != "against" || rc.Ledgers[0].Bills[0].Amount != -100000 || rc.Ledgers[1].Amount != 100000 {
		t.Errorf("receipt read wrong: %+v", rc.Ledgers)
	}
	for typ, want := range map[string]string{"Sales": vcSales, "GST Sales": vcSales, "Credit Note": vcCreditNote, "Purchase Order": vcSkip,
		"Stock Journal": vcStock, "Receipt Note": vcStock, "Bank Receipt": vcReceipt, "Payment": vcPayment, "Reversing Journal": vcSkip,
		"Purchase Invoice": vcPurchase, "Debit Note": vcDebitNote, "Contra": vcContra, "Payroll": ""} {
		if got := historyClassGuess(typ); got != want {
			t.Errorf("%s is %q, want %q", typ, got, want)
		}
	}
	for s, want := range map[string]int64{"1,180.00": 118000, "500 Cr": -50000, "1180.00 Dr": 118000, "(25.50)": -2550, "-3": -300} {
		if got, ok := historyAmount(s); !ok || got != want {
			t.Errorf("amount %q = %d, want %d", s, got, want)
		}
	}
}

// historyTestFixture makes the masters a test history names, and removes all
// a run left behind when the test ends.
type historyTestFixture struct {
	t                              *testing.T
	tenantID, schema, adminID      string
	customer, vendor, sku, loc     string
	customerName, vendorName, item string
}

func newHistoryTestFixture(t *testing.T) *historyTestFixture {
	db.InitDB(testConnStr())
	f := &historyTestFixture{t: t, tenantID: "default", customer: "T4198-C", vendor: "T4198-V", sku: "T4198-SKU", loc: "T4198-LOC",
		customerName: "T4198 Customer", vendorName: "T4198 Vendor", item: "T4198 Widget"}
	schema, err := db.GetTenantSchema(f.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	f.schema = schema
	f.adminID = testUserID(t, schema, "admin")
	f.cleanup()
	t.Cleanup(f.cleanup)
	for _, m := range []struct{ id, doctype, data string }{
		{"T4198-C", "Customer", `{"code":"T4198-C","name":"T4198 Customer"}`},
		{"T4198-V", "Vendor", `{"code":"T4198-V","name":"T4198 Vendor"}`},
		{"T4198-SKU", "Item", `{"code":"T4198-SKU","name":"T4198 Widget","item_name":"T4198 Widget"}`},
		{"T4198-LOC", "Location", `{"code":"T4198-LOC","name":"T4198 Store","type":"Store"}`},
	} {
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', $4)", m.id, m.doctype, m.data, f.adminID); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *historyTestFixture) cleanup() {
	s := f.schema
	runs := "SELECT id FROM " + s + ".documents WHERE doctype = 'ImportJob' AND data->>'doctype_name' IN ('MigrationHistory', 'MigrationHistoryFile') AND data->>'file_name' LIKE 't4198%'"
	vouchers := "SELECT id FROM " + s + ".documents WHERE doctype = 'MigratedVoucher' AND data->>'run' IN (" + runs + ")"
	periods := "SELECT id FROM " + s + ".accounting_periods WHERE start_date < '1995-01-01'"
	for _, q := range []string{
		"DELETE FROM " + s + ".gl_postings WHERE document_type = 'MigratedVoucher' AND document_id IN (" + vouchers + ")",
		"DELETE FROM " + s + ".documents WHERE doctype = 'StockLedgerEntry' AND data->>'voucher_type' = 'MigratedVoucher' AND data->>'voucher_id' IN (" + vouchers + ")",
		"DELETE FROM " + s + ".documents WHERE doctype IN ('SalesInvoice', 'VendorInvoice') AND data->>'migration_run' IN (" + runs + ")",
		"DELETE FROM " + s + ".documents WHERE doctype = 'MigratedVoucher' AND data->>'run' IN (" + runs + ")",
		"DELETE FROM " + s + ".documents WHERE doctype = 'ImportJob' AND data->>'doctype_name' IN ('MigrationHistory', 'MigrationHistoryFile') AND data->>'file_name' LIKE 't4198%'",
		"DELETE FROM " + s + ".period_close_log WHERE period_id IN (" + periods + ")",
		"DELETE FROM " + s + ".period_close_snapshots WHERE period_id IN (" + periods + ")",
		"DELETE FROM " + s + ".period_close_tasks WHERE period_id IN (" + periods + ")",
		"DELETE FROM " + s + ".accounting_periods WHERE start_date < '1995-01-01'",
		"DELETE FROM " + s + ".inventory_availability WHERE sku = 'T4198-SKU'",
		"DELETE FROM " + s + ".item_cost WHERE item_code = 'T4198-SKU'",
		"DELETE FROM " + s + ".documents WHERE id IN ('T4198-C', 'T4198-V', 'T4198-SKU', 'T4198-LOC', 'T4198-OPEN')",
	} {
		if _, err := db.DB.Exec(q); err != nil {
			f.t.Logf("cleanup: %v", err)
		}
	}
}

// historyTestBook is a quarter of books: opening stock 10 @ 100, a purchase of
// 5 @ 100, a sale of 4, its part receipt, the purchase paid, a two-line
// journal with no number, and a sales return of 1 against the sale.
func historyTestBook() string {
	return "Date,Voucher Type,Voucher No,Ledger,Debit,Credit,Against,Item,Qty,Value\n" +
		",Opening stock,,,,,,T4198 Widget,10,1000\n" +
		"02-04-1991,Purchase,P-1,Purchase Account,500,,,T4198 Widget,5,500\n" +
		",,,T4198 Vendor,,500,,,,\n" +
		"03-04-1991,Sales,S-1,T4198 Customer,1180,,,,,\n" +
		"03-04-1991,Sales,S-1,Sales Account,,1000,,T4198 Widget,4,1000\n" +
		"03-04-1991,Sales,S-1,Output GST,,180,,,,\n" +
		"05-04-1991,Receipt,R-1,Cash,1000,,,,,\n" +
		",,,T4198 Customer,,1000,S-1,,,\n" +
		"10-05-1991,Payment,PAY-1,T4198 Vendor,500,,P-1,,,\n" +
		",,,Cash,,500,,,,\n" +
		"11-05-1991,Journal,,Rent,100,,,,,\n" +
		"11-05-1991,Journal,,Cash,,100,,,,\n" +
		"02-06-1991,Credit Note,CN-1,Sales Account,100,,,T4198 Widget,1,100\n" +
		",,,T4198 Customer,,100,S-1,,,\n"
}

func historyTestChoices(loc string) HistoryChoices {
	return HistoryChoices{Ledgers: map[string]string{"Cash": "1100", "Sales Account": "4100", "Output GST": "2200", "Purchase Account": "5100", "Rent": "5100"},
		Location: loc}
}

// historyTestClosing is the old books' closing at 30 June 1991.
func historyTestClosing(qty, value string) string {
	return "section,name,debit,credit,qty,value\n" +
		"TB,Cash,400,,,\nTB,T4198 Customer,80,,,\nTB,Sales Account,,900,,\nTB,Output GST,,180,,\n" +
		"TB,Purchase Account,500,,,\nTB,Rent,100,,,\n" +
		"STOCK,T4198 Widget,,," + qty + "," + value + "\n"
}

func (f *historyTestFixture) count(q string, args ...interface{}) int {
	var n int
	if err := db.DB.QueryRow(q, args...).Scan(&n); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
	return n
}

// 419.8 (Article 6: replay, concurrency, partial failure, reconciliation).
// Unknown names stop the run before anything posts; the opening at cut-over is
// refused while history is loaded, and so is a second history; a closed day
// stops the run at its document with nothing of it written and the rest
// intact; two posters at once and a replay post each document once, on its
// own date; the tie-out refuses a quantity off by one and locks nothing, takes
// the old books' stock values on the owner's word, then finishes: the bill
// still open is carried and every period to the cut-over is closed.
func TestMigrationHistoryPostsTiesOutAndLocks(t *testing.T) {
	f := newHistoryTestFixture(t)
	s := f.schema
	run, err := StartHistoryRun(f.tenantID, f.adminID, "01-04-1991", "30-06-1991", []MigrationFile{{Name: "t4198-book.csv", Data: []byte(historyTestBook())}})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := run["id"].(string)
	rep := run["report"].(map[string]interface{})
	unknown := map[string]bool{}
	for _, u := range rep["unknown"].([]interface{}) {
		m := u.(map[string]interface{})
		unknown[m["kind"].(string)+":"+m["name"].(string)] = true
	}
	for _, want := range []string{"ledger:Cash", "ledger:Sales Account", "ledger:Rent", "location:(no godown)"} {
		if !unknown[want] {
			t.Errorf("%s is not listed as unknown: %v", want, unknown)
		}
	}
	if unknown["ledger:T4198 Customer"] || unknown["ledger:T4198 Vendor"] {
		t.Errorf("a party ledger is unknown: %v", unknown)
	}
	if _, err := PostHistoryRun(context.Background(), f.tenantID, id, f.adminID); validationCode(err) != "DATAIM-0494" {
		t.Fatalf("posting with unknown names: %v", err)
	}
	if n := f.count("SELECT COUNT(*) FROM "+s+".documents WHERE doctype = 'MigratedVoucher' AND data->>'run' = $1", id); n != 0 {
		t.Fatalf("%d documents posted before the names were known", n)
	}
	run, err = CheckHistoryRun(f.tenantID, id, historyTestChoices(f.loc))
	if err != nil {
		t.Fatal(err)
	}
	rep = run["report"].(map[string]interface{})
	if len(rep["unknown"].([]interface{})) != 0 || rep["problem_count"].(float64) != 0 || rep["vouchers"].(float64) != 7 {
		t.Fatalf("after the choices: %v", rep)
	}
	cut := &goLiveCtx{tenantID: f.tenantID, schema: f.schema}
	if l := checkCutHistoryTieOut(cut); l.State != LineFail || !strings.Contains(l.Detail, "is Checked") {
		t.Fatalf("cutover line while the run is checked: %+v", l)
	}

	// Mode: no opening at cut-over, no second history.
	if _, err := SendTallyOpening(f.tenantID, f.adminID, RoleSuperAdmin, tallyTestFile(), "2027-03-31", "t4198.csv"); validationCode(err) != "FIN-1772" || !strings.Contains(err.Error(), "History from 1991-04-01") {
		t.Errorf("an opening at cut-over beside history: %v", err)
	}
	tx, _ := db.DB.Begin()
	if err := historyOpeningRefusal(tx, s, "1991-03-31"); err != nil {
		t.Errorf("the opening at the day before the start is refused: %v", err)
	}
	tx.Rollback()
	if _, err := StartHistoryRun(f.tenantID, f.adminID, "01-04-1991", "30-06-1991", []MigrationFile{{Name: "t4198-again.csv", Data: []byte(historyTestBook())}}); validationCode(err) != "DATAIM-0494" {
		t.Errorf("a second history: %v", err)
	}

	// Partial failure: 11 May is closed, so the run stops at the journal.
	var holdID string
	if err := db.DB.QueryRow("INSERT INTO "+s+".accounting_periods (period_name, start_date, end_date, status, created_by) VALUES ('T4198 hold', '1991-05-11', '1991-05-11', 'Closed', $1) RETURNING id::text", f.adminID).Scan(&holdID); err != nil {
		t.Fatal(err)
	}
	run, err = PostHistoryRun(context.Background(), f.tenantID, id, f.adminID)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := run["stopped"].(string); !strings.Contains(st, "Journal") || !strings.Contains(st, "1991-05-11") || run["status"] != HistoryPosting {
		t.Fatalf("the run did not stop at the journal: %v %v", run["status"], run["stopped"])
	}
	docs := "SELECT COUNT(*) FROM " + s + ".documents WHERE doctype = 'MigratedVoucher' AND data->>'run' = $1"
	if n := f.count(docs, id); n != 5 {
		t.Fatalf("%d documents before the stop, want 5", n)
	}
	if n := f.count("SELECT COUNT(*) FROM " + s + ".gl_postings WHERE document_type = 'MigratedVoucher' AND created_at::date = '1991-05-11'"); n != 0 {
		t.Fatalf("the stopped journal left %d ledger rows", n)
	}
	if _, err := db.DB.Exec("DELETE FROM "+s+".accounting_periods WHERE id::text = $1", holdID); err != nil {
		t.Fatal(err)
	}

	// Concurrency: two posters at once.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = postHistoryRun(context.Background(), f.tenantID, id, f.adminID, time.Minute)
		}(i)
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil && validationCode(e) != "DATAIM-0494" { // the slower one may find nothing left
			t.Fatal(e)
		}
	}
	h, err := loadHistoryRun(f.tenantID, id)
	if err != nil {
		t.Fatal(err)
	}
	if h.status != HistoryPosted {
		t.Fatalf("after both posters the run is %s", h.status)
	}
	glRows := "SELECT COUNT(*) FROM " + s + ".gl_postings WHERE document_type = 'MigratedVoucher' AND document_id IN (SELECT id FROM " + s + ".documents WHERE doctype = 'MigratedVoucher' AND data->>'run' = $1)"
	sleRows := "SELECT COUNT(*) FROM " + s + ".documents WHERE doctype = 'StockLedgerEntry' AND data->>'item_id' = 'T4198-SKU'"
	if n := f.count(docs, id); n != 7 {
		t.Fatalf("%d documents, want 7", n)
	}
	gl, sle := f.count(glRows, id), f.count(sleRows)
	if sle != 4 {
		t.Errorf("%d stock ledger rows, want 4 (opening, purchase, sale, return)", sle)
	}
	// Each document balances, and stands on its own date.
	var unbalanced, misdated int
	db.DB.QueryRow("SELECT COUNT(*) FROM (SELECT document_id FROM "+s+".gl_postings WHERE document_type = 'MigratedVoucher' AND document_id IN (SELECT id FROM "+s+".documents WHERE doctype = 'MigratedVoucher' AND data->>'run' = $1) GROUP BY document_id HAVING SUM(debit) <> SUM(credit)) x", id).Scan(&unbalanced)
	db.DB.QueryRow("SELECT COUNT(*) FROM "+s+".gl_postings g JOIN "+s+".documents d ON d.id = g.document_id AND d.doctype = 'MigratedVoucher' WHERE d.data->>'run' = $1 AND g.created_at::date::text <> d.data->>'date'", id).Scan(&misdated)
	if unbalanced != 0 || misdated != 0 {
		t.Errorf("%d unbalanced and %d misdated documents", unbalanced, misdated)
	}
	if n := f.count("SELECT COUNT(*) FROM " + s + ".documents WHERE doctype = 'StockLedgerEntry' AND data->>'item_id' = 'T4198-SKU' AND created_at >= '1991-07-01'"); n != 0 {
		t.Errorf("%d stock ledger rows are not on their document's date", n)
	}
	// Replay: posting every document again writes nothing.
	placed, _, _, err := h.placed(f.tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range placed {
		if err := postHistoryVoucher(f.tenantID, s, id, f.adminID, "Imported", p); err != nil {
			t.Fatalf("replay of %s: %v", p.key, err)
		}
	}
	if f.count(docs, id) != 7 || f.count(glRows, id) != gl || f.count(sleRows) != sle {
		t.Fatalf("a replay wrote again")
	}
	if _, err := PostHistoryRun(context.Background(), f.tenantID, id, f.adminID); validationCode(err) != "DATAIM-0494" {
		t.Errorf("posting a posted run: %v", err)
	}
	var onHand int
	db.DB.QueryRow("SELECT COALESCE(SUM(on_hand), 0) FROM " + s + ".inventory_availability WHERE sku = 'T4198-SKU'").Scan(&onHand)
	var rate int64
	db.DB.QueryRow("SELECT avg_unit_cost_paise FROM " + s + ".item_cost WHERE item_code = 'T4198-SKU'").Scan(&rate)
	if onHand != 12 || rate != 10000 {
		t.Errorf("stock %d at %d paise, want 12 at 10000", onHand, rate)
	}

	// Reconciliation: a quantity off by one stops the finish and locks nothing.
	if _, err := SetHistoryClosing(f.tenantID, id, "t4198-closing.csv", []byte(historyTestClosing("13", "1300"))); err != nil {
		t.Fatal(err)
	}
	if _, err := FinishHistoryRun(f.tenantID, id, f.adminID); validationCode(err) != "DATAIM-0495" || !strings.Contains(err.Error(), "T4198-SKU") {
		t.Fatalf("finish with a quantity off: %v", err)
	}
	if n := f.count("SELECT COUNT(*) FROM " + s + ".accounting_periods WHERE start_date < '1995-01-01'"); n != 0 {
		t.Fatalf("a failed tie-out made %d periods", n)
	}
	// The quantity agrees, the value does not: the owner takes the old values.
	run, err = SetHistoryClosing(f.tenantID, id, "t4198-closing.csv", []byte(historyTestClosing("12", "1250")))
	if err != nil {
		t.Fatal(err)
	}
	to := run["tieout"].(map[string]interface{})
	if to["matched"] != false || to["value_only"].(float64) != 1 || len(to["diffs"].([]interface{})) != 1 {
		t.Fatalf("value-only tie-out: %v", to)
	}
	run, err = UseSourceStockValues(f.tenantID, id, f.adminID)
	if err != nil {
		t.Fatal(err)
	}
	if to := run["tieout"].(map[string]interface{}); to["matched"] != true {
		t.Fatalf("after taking the old values: %v", to)
	}
	// Two finishes at once: one carries the bills and locks; the other is refused.
	finished := make([]error, 2)
	var fwg sync.WaitGroup
	for i := range finished {
		fwg.Add(1)
		go func(i int) {
			defer fwg.Done()
			_, finished[i] = FinishHistoryRun(f.tenantID, id, f.adminID)
		}(i)
	}
	fwg.Wait()
	if (finished[0] == nil) == (finished[1] == nil) || validationCode(finished[0])+validationCode(finished[1]) != "DATAIM-0494" {
		t.Fatalf("two finishes: %v / %v", finished[0], finished[1])
	}
	if h, _ := loadHistoryRun(f.tenantID, id); h.status != HistoryDone {
		t.Fatalf("finished run is %v", h.status)
	}
	if l := checkCutHistoryTieOut(cut); l.State != LinePass || !strings.Contains(l.Detail, "period(s) locked") {
		t.Fatalf("cutover line once done: %+v", l)
	}
	if n := f.count("SELECT COUNT(*) FROM "+s+".documents WHERE doctype = 'SalesInvoice' AND data->>'migration_run' = $1", id); n != 1 {
		t.Errorf("%d customer bills carried, want 1", n)
	}
	if n := f.count("SELECT COUNT(*) FROM " + s + ".accounting_periods WHERE start_date >= '1991-04-01' AND end_date <= '1991-06-30' AND status = 'Closed'"); n != 3 {
		t.Errorf("%d periods closed, want April to June", n)
	}
	var outstanding float64
	var customer string
	if err := db.DB.QueryRow("SELECT (data->>'outstanding_amount')::float8, data->>'customer' FROM "+s+".documents WHERE doctype = 'SalesInvoice' AND data->>'migration_run' = $1", id).Scan(&outstanding, &customer); err != nil || outstanding != 80 || customer != f.customer {
		t.Errorf("open bill carried: %v %v %v", outstanding, customer, err)
	}
	if n := f.count("SELECT COUNT(*) FROM "+s+".documents WHERE doctype = 'VendorInvoice' AND data->>'migration_run' = $1", id); n != 0 {
		t.Errorf("%d vendor bills carried for a paid purchase", n)
	}
	if err := PostDoubleEntry(f.tenantID, "JournalVoucher", "T4198-LATE", map[string]int64{"1100": 100}, map[string]int64{"5100": 100}, "1991-05-15", ""); validationCode(err) != "FIN-0260" {
		t.Errorf("a posting into a locked month: %v", err)
	}
	if found, err := SearchHistoryVouchers(f.tenantID, id, "s-1"); err != nil || len(found) != 1 || found[0]["series"] != "Imported 1991-92 Sales" {
		t.Errorf("search by number: %v %v", found, err)
	}
	// The book has no party column: the party is its ledger line's name, and
	// a search by it finds the sale, the receipt and the credit note.
	if found, err := SearchHistoryVouchers(f.tenantID, id, "t4198 customer"); err != nil || len(found) != 3 || found[0]["party"] != "T4198 Customer" {
		t.Errorf("search by party: %v %v", found, err)
	}
	if _, err := DiscardHistoryRun(f.tenantID, id); validationCode(err) != "DATAIM-0494" {
		t.Errorf("discarding a finished run: %v", err)
	}
}

// 419.8: a run that posted nothing is discarded, and frees the company for
// another history; an opening at another date blocks a history from starting.
func TestMigrationHistoryDiscardAndOpeningRule(t *testing.T) {
	f := newHistoryTestFixture(t)
	run, err := StartHistoryRun(f.tenantID, f.adminID, "1991-04-01", "1991-06-30", []MigrationFile{{Name: "t4198-one.csv", Data: []byte(historyTestBook())}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DiscardHistoryRun(f.tenantID, run["id"].(string)); err != nil {
		t.Fatal(err)
	}
	if _, err := StartHistoryRun(f.tenantID, f.adminID, "1991-04-01", "1991-06-30", []MigrationFile{{Name: "t4198-two.csv", Data: []byte(historyTestBook())}}); err != nil {
		t.Fatalf("a history after a discarded one: %v", err)
	}
	if _, err := StartHistoryRun(f.tenantID, f.adminID, "1991-07-01", "1991-04-01", nil); validationCode(err) != "DATAIM-0494" {
		t.Errorf("a start after the cut-over: %v", err)
	}
	if err := historyRefusalForStart(f.schema, "1991-04-01", "x"); err == nil {
		t.Errorf("a second history is not refused")
	}
	// An opening at another date (here, at cut-over) keeps history out.
	if _, err := DiscardHistoryRun(f.tenantID, func() string {
		runs, _ := ListHistoryRuns(f.tenantID)
		for _, r := range runs {
			if r["file_name"] == "t4198-two.csv" {
				return r["id"].(string)
			}
		}
		return ""
	}()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec("INSERT INTO "+f.schema+".documents (id, doctype, data, status, created_by) VALUES ('T4198-OPEN', $1, '{\"as_on\":\"2027-03-31\"}', 'Approved', $2)", TallyOpeningDoctype, f.adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := StartHistoryRun(f.tenantID, f.adminID, "1991-04-01", "1991-06-30", []MigrationFile{{Name: "t4198-three.csv", Data: []byte(historyTestBook())}}); validationCode(err) != "DATAIM-0494" || !strings.Contains(err.Error(), "2027-03-31") {
		t.Errorf("history beside an opening at cut-over: %v", err)
	}
}
