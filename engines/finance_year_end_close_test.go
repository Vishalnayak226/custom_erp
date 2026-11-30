package engines

import (
	"custom_erp/db"
	"encoding/json"
	"testing"
	"time"
)

// Item 340.6: the balance sheet balances once there is income and expense,
// because the profit sits in equity - "this year" until 31 March, "earlier
// years" from 1 April, with no closing entry.
func TestFinanceBalanceSheetCarriesProfitIntoEquity(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const entity = "TEST3406-ENTITY"
	var vouchers []string
	cleanup := func() {
		for _, id := range vouchers {
			db.DB.Exec("DELETE FROM "+schema+".gl_postings WHERE document_type='JournalVoucher' AND document_id = $1", id)
			db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = $1", id)
		}
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = $1", entity)
	}
	cleanup()
	defer cleanup()
	raw, _ := json.Marshal(map[string]interface{}{"code": entity, "name": "Entity 340.6", "status": "Active"})
	if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'LegalEntity', $2, 'Active', 'system') "+
		"ON CONFLICT (id) DO UPDATE SET data = $2", entity, raw); err != nil {
		t.Fatalf("entity: %v", err)
	}

	today := time.Now().Format("2006-01-02")
	post := func(narration string, lines []JournalVoucherLine) {
		id, err := CreateJournalVoucher(tenantID, today, narration, lines, "manager1", JournalVoucherOptions{Entity: entity})
		if err != nil {
			t.Fatalf("CreateJournalVoucher: %v", err)
		}
		vouchers = append(vouchers, id)
		if err := SubmitForApproval(tenantID, "JournalVoucher", id, "manager1", "Store Manager"); err != nil {
			t.Fatalf("SubmitForApproval: %v", err)
		}
		if err := DecideApproval(tenantID, "JournalVoucher", id, "admin", "HR/Admin", "HO", "Approved", "ok"); err != nil {
			t.Fatalf("DecideApproval: %v", err)
		}
	}
	post("TEST3406 income", []JournalVoucherLine{{AccountCode: "1100", Debit: 1000}, {AccountCode: "4310", Credit: 1000}})
	post("TEST3406 expense", []JournalVoucherLine{{AccountCode: "5100", Debit: 400}, {AccountCode: "1100", Credit: 400}})

	check := func(asOf string, wantEarlier, wantThisYear float64) {
		t.Helper()
		rows, err := GetBalanceSheet(tenantID, asOf, FinancialReportFilter{Entity: entity})
		if err != nil {
			t.Fatalf("GetBalanceSheet %s: %v", asOf, err)
		}
		got := map[string]float64{}
		for _, r := range rows {
			if r["account_code"] == "" {
				got[r["account_name"].(string)], _ = r["amount"].(float64)
			}
		}
		if got[plEarlierYearsLabel] != wantEarlier || got[plThisYearLabel] != wantThisYear {
			t.Fatalf("as of %s: earlier %v this year %v, want %v and %v", asOf, got[plEarlierYearsLabel], got[plThisYearLabel], wantEarlier, wantThisYear)
		}
		if a, le := got["Total Asset"], got["Total Liability"]+got["Total Equity"]; a != 600 || le != 600 {
			t.Fatalf("as of %s: assets %v, liabilities + equity %v, want both 600", asOf, a, le)
		}
	}

	// Tomorrow: the profit is this year's (or, on 31 March, last year's).
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	fyNow, _, _ := FinYearOf(today)
	fyTomorrow, _, _ := FinYearOf(tomorrow)
	if fyNow == fyTomorrow {
		check(tomorrow, 0, 600)
	} else {
		check(tomorrow, 600, 0)
	}
	// A year on: the same profit is earlier years', carried with no entry.
	check(time.Now().AddDate(1, 0, 1).Format("2006-01-02"), 600, 0)

	// The catalog Balance Sheet (R5013) shows the same row.
	cat, err := catBalanceSheet.Rows(tenantID, schema, map[string]string{"to": time.Now().AddDate(1, 0, 1).Format("2006-01-02")})
	if err != nil {
		t.Fatalf("catalog balance sheet: %v", err)
	}
	var earlierRow bool
	for _, r := range cat {
		if r.H["account_name"] == plEarlierYearsLabel {
			earlierRow = true
		}
	}
	if !earlierRow {
		t.Fatalf("catalog balance sheet has no %q row", plEarlierYearsLabel)
	}
}
