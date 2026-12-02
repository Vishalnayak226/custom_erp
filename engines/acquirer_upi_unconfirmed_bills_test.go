package engines

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// 384.1: a till UPI payment that no statement row confirms is listed - no UTR
// keyed, a UTR no statement has, a different statement amount, one UTR on two
// bills - but only for a store and days a loaded statement covers.
func TestUPIBillsNotConfirmed(t *testing.T) {
	tenantID, _, insert := stage140Tenant(t)
	today := BusinessToday()
	day, _ := time.Parse("2006-01-02", today)
	upi := func(paise float64) []interface{} {
		return []interface{}{map[string]interface{}{"tenders": map[string]interface{}{"UPI": paise}}}
	}
	bill := func(id, store, ref string, paise float64) {
		insert(id, "POSCart", "Paid", "cashier1", map[string]interface{}{"location": store, "bill_number": "B-" + id, "payment_mode": "UPI",
			"payment_reference": ref, "allocation": upi(paise)})
	}
	bill("U384-A", "S1", "631800000001", 50000) // the statement agrees
	bill("U384-B", "S1", "631800000002", 30000) // no statement row
	bill("U384-C", "S1", "", 20000)             // no UTR keyed
	bill("U384-D", "S1", "631800000003", 50000) // the statement says 450
	insert("U384-E", "POSCart", "Paid", "cashier2", map[string]interface{}{"location": "S1", "bill_number": "B-U384-E", "payment_mode": "Cash",
		"tenders":    []interface{}{map[string]interface{}{"mode": "UPI", "name": "BharatPe", "amount": 100.0, "reference": "631800000004"}},
		"allocation": []interface{}{map[string]interface{}{"tenders": map[string]interface{}{"Cash": 10000.0, "UPI": 10000.0}}}})
	bill("U384-F", "S1", "631800000004", 10000) // the same UTR as U384-E
	insert("U384-G", "POSCart", "Paid", "cashier1", map[string]interface{}{"location": "S1", "payment_mode": "Cash",
		"allocation": []interface{}{map[string]interface{}{"tenders": map[string]interface{}{"Cash": 10000.0}}}})
	bill("U384-H", "S2", "631800000009", 10000) // S2's statements are not loaded

	got, err := UPIBillsNotConfirmed(tenantID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("before any statement: %v; want nothing listed", got)
	}

	stmt := "Txn Date,RRN,Amount (Rs),Fee,Status,Settlement Date,Settlement UTR\n"
	for _, r := range []struct {
		ref    string
		amount string
	}{{"631800000001", "500"}, {"631800000003", "450"}, {"631800000004", "100"}} {
		stmt += fmt.Sprintf("%s 10:00:00,%s,%s,0,SUCCESS,%s,AXISN384\n", day.Format("02/01/2006"), r.ref, r.amount, day.Format("02-01-2006"))
	}
	res, err := BulkImportCSV(tenantID, AcquirerSettlementDoctype, strings.NewReader(stmt), "acct1", RoleSuperAdmin, false)
	if err != nil || len(res.Errors) != 0 || len(res.CreatedIDs) != 3 {
		t.Fatalf("import: %+v, %v; want 3 rows", res, err)
	}
	// The matcher links each statement row to its bill: that link is what
	// tells the report S1's days are covered.
	if _, err := MatchAcquirerSettlements(tenantID, "acct1"); err != nil {
		t.Fatal(err)
	}

	got, err = UPIBillsNotConfirmed(tenantID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{}
	for _, r := range got {
		if r["date"] != today || r["store"] != "S1" || r["bill_doctype"] != "POSCart" {
			t.Errorf("row %v: want today's S1 till bill", r)
		}
		reasons[fmt.Sprint(r["bill_id"])] = fmt.Sprintf("%s %.2f %s", r["upi_ref"], r["amount"], r["reason"])
	}
	want := map[string]string{
		"U384-B": "631800000002 300.00 no statement has this UPI ref",
		"U384-C": " 200.00 no UPI ref keyed",
		"U384-D": "631800000003 500.00 the statement says 450.00",
		"U384-E": "631800000004 100.00 the same UPI ref is on bill B-U384-F",
		"U384-F": "631800000004 100.00 the same UPI ref is on bill B-U384-E",
	}
	if fmt.Sprint(reasons) != fmt.Sprint(want) {
		t.Fatalf("listed:\n  %v\nwant:\n  %v", reasons, want)
	}

	yesterday := day.AddDate(0, 0, -1).Format("2006-01-02")
	if got, err = UPIBillsNotConfirmed(tenantID, "", yesterday); err != nil || len(got) != 0 {
		t.Fatalf("to %s: %v, %v; want nothing - no statement covers that day", yesterday, got, err)
	}
	if got, err = UPIBillsNotConfirmed(tenantID, today, today); err != nil || len(got) != 5 {
		t.Fatalf("today only: %d rows, %v; want 5", len(got), err)
	}
	// Through the catalog, as the Reports screen runs it.
	def, rows, _, err := RunReport(tenantID, "upi-bills-not-confirmed", RoleSuperAdmin, "acct1", map[string]string{"from": today, "to": today})
	if err != nil || def.ModuleKey != "finance" || len(rows) != 5 || reportNumbers[def.ID] != "R5180" {
		t.Fatalf("catalog run: module %q, number %q, %d rows, %v; want finance, R5180, 5 rows", def.ModuleKey, reportNumbers[def.ID], len(rows), err)
	}
}
