package engines

import (
	"strings"
	"sync"
	"testing"

	"wholeops_erp/db"
)

// Item 340.8: TDS under the Income-tax Act 2025 - yearly thresholds, the
// monthly deposit with its approval and challan, Form 140 and Form 131.

func (f *creditFixture) tdsSection(code string, rate, threshold, annual float64, basis string) {
	f.seed(code, "TDSSection", "Active", map[string]interface{}{"code": code, "section_code": code, "rate_percent": rate,
		"threshold_amount": threshold, "annual_threshold": annual, "annual_basis": basis, "payment_code": "1023"})
}

func (f *creditFixture) payTDS(t *testing.T, bill, vendor string, amount float64, section string) int {
	t.Helper()
	f.bill(bill, vendor, amount, BusinessToday())
	_, tds, err := PayVendorInvoiceWithTDS(f.tenantID, bill, section, "u1")
	if err != nil {
		t.Fatalf("pay %s: %v", bill, err)
	}
	return tds
}

func tdsQuarterOf(date string) string {
	switch date[5:7] {
	case "04", "05", "06":
		return "Q1"
	case "07", "08", "09":
		return "Q2"
	case "10", "11", "12":
		return "Q3"
	}
	return "Q4"
}

func TestTDSYearlyThresholdTaxesTheWholeYear(t *testing.T) {
	f := newCreditFixture(t)
	f.tdsSection("S-C", 1, 30000, 100000, "")
	f.vendor("V1", map[string]interface{}{"pan": "ABCDE1234F"})
	if got := f.payTDS(t, "B1", "V1", 25000, "S-C"); got != 0 {
		t.Fatalf("first payment, year 25,000: TDS %d, want 0", got)
	}
	if got := f.payTDS(t, "B2", "V1", 25000, "S-C"); got != 0 {
		t.Fatalf("second payment, year 50,000: TDS %d, want 0", got)
	}
	// The third crosses 1,00,000 for the year: it is taxed, and the first
	// two (50,000) are caught up from it.
	if got := f.payTDS(t, "B3", "V1", 60000, "S-C"); got != 1100 {
		t.Fatalf("payment crossing the year: TDS %d, want 600 + 500 caught up", got)
	}
	if got := f.field("VendorInvoice", "B3", "tds_catch_up_base"); got != "50000" {
		t.Fatalf("catch-up base on the bill = %q, want 50000", got)
	}
	// Caught up: later payments are taxed on themselves only.
	if got := f.payTDS(t, "B4", "V1", 10000, "S-C"); got != 100 {
		t.Fatalf("payment after the catch-up: TDS %d, want 100", got)
	}
	// One payment over the per-payment threshold is taxed while the year is
	// still under, and is not taxed again when the year crosses.
	f.vendor("V2", nil)
	if got := f.payTDS(t, "B5", "V2", 35000, "S-C"); got != 350 {
		t.Fatalf("single payment over 30,000: TDS %d, want 350", got)
	}
	if got := f.payTDS(t, "B6", "V2", 70000, "S-C"); got != 700 {
		t.Fatalf("year crosses with nothing untaxed: TDS %d, want 700", got)
	}
	// 2300 holds every rupee withheld.
	if n := f.accountNet("2300"); n != -RupeesToPaise(1100+100+350+700) {
		t.Fatalf("2300 net = %d paise, want %d", n, -RupeesToPaise(2250))
	}
}

func TestTDSYearlyThresholdTaxesOnlyTheExcess(t *testing.T) {
	f := newCreditFixture(t)
	f.tdsSection("S-Q", 1, 0, 100000, tdsBasisExcess)
	f.vendor("V3", nil)
	for _, c := range []struct {
		bill   string
		amount float64
		want   int
	}{{"BQ1", 80000, 0}, {"BQ2", 50000, 300}, {"BQ3", 20000, 200}} {
		if got := f.payTDS(t, c.bill, "V3", c.amount, "S-Q"); got != c.want {
			t.Fatalf("%s: TDS %d, want %d", c.bill, got, c.want)
		}
	}
	// No yearly threshold keeps the per-payment rule.
	f.tdsSection("S-OLD", 2, 30000, 0, "")
	if got := f.payTDS(t, "BO1", "V3", 20000, "S-OLD"); got != 0 {
		t.Fatalf("under the per-payment threshold: TDS %d, want 0", got)
	}
	if got := f.payTDS(t, "BO2", "V3", 40000, "S-OLD"); got != 800 {
		t.Fatalf("over the per-payment threshold: TDS %d, want 800", got)
	}
}

func TestTDSTwoPaymentsAtOnceSeeEachOthersYear(t *testing.T) {
	f := newCreditFixture(t)
	f.tdsSection("S-R", 1, 0, 100000, "")
	f.vendor("V4", nil)
	f.bill("BR1", "V4", 60000, BusinessToday())
	f.bill("BR2", "V4", 60000, BusinessToday())
	var wg sync.WaitGroup
	tds := make([]int, 2)
	errs := make([]error, 2)
	for i, b := range []string{"BR1", "BR2"} {
		wg.Add(1)
		go func(i int, b string) {
			defer wg.Done()
			_, tds[i], errs[i] = PayVendorInvoiceWithTDS(f.tenantID, b, "S-R", "u1")
		}(i, b)
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("pay: %v / %v", errs[0], errs[1])
	}
	// The later one sees the earlier: the year crosses once and the 60,000
	// left untaxed is caught up. Without the lock both would be 0.
	if tds[0]+tds[1] != 1200 {
		t.Fatalf("TDS %d + %d, want 1,200 in all", tds[0], tds[1])
	}
}

func TestTDSDepositIsApprovedThenPaidByChallan(t *testing.T) {
	f := newCreditFixture(t)
	today := BusinessToday()
	month, fy := today[:7], financialYear(today)
	f.tdsSection("S-D", 1, 0, 0, "")
	f.vendor("V5", map[string]interface{}{"gstin": "29ABCDE1234F1Z5"})
	f.payTDS(t, "BD1", "V5", 50000, "S-D")
	f.payTDS(t, "BD2", "V5", 30000, "S-D")
	f.seed("BA-TDS", "BankAccount", "Active", map[string]interface{}{"code": "BA-TDS", "gl_account_code": "1100"})
	row := func() TDSDueRow {
		t.Helper()
		rows, err := TDSDueList(f.tenantID, "")
		if err != nil {
			t.Fatalf("TDSDueList: %v", err)
		}
		for _, r := range rows {
			if r.Month == month && r.Section == "S-D" {
				return r
			}
		}
		t.Fatalf("no due row for %s S-D in %+v", month, rows)
		return TDSDueRow{}
	}
	if r := row(); r.Deducted != 800 || r.Open != 800 || r.DueDate != tdsDueDate(month) || r.PaymentCode != "1023" {
		t.Fatalf("due row before the deposit: %+v", r)
	}

	id, amount, err := CreateTDSDeposit(f.tenantID, month, "S-D", "BA-TDS", "u1")
	if err != nil || amount != 800 {
		t.Fatalf("CreateTDSDeposit: %v %v", amount, err)
	}
	if err := RecordTDSChallan(f.tenantID, id, "00123", "0510002", today, "u1"); codeOf(err) != "FIN-1736" {
		t.Fatalf("challan on a draft: %v, want FIN-1736", err)
	}
	if _, err := db.DB.Exec("INSERT INTO " + f.schema + ".approval_rules (doctype, min_amount, required_role) SELECT 'TDSDeposit', 0, 'Admin' WHERE NOT EXISTS (SELECT 1 FROM " + f.schema + ".approval_rules WHERE doctype = 'TDSDeposit')"); err != nil {
		t.Fatalf("approval rule: %v", err)
	}
	if err := SubmitForApproval(f.tenantID, "TDSDeposit", id, "u1", "Accountant"); err != nil {
		t.Fatalf("SubmitForApproval: %v", err)
	}
	if r := row(); r.InApproval != 800 || r.Open != 0 {
		t.Fatalf("due row while waiting: %+v", r)
	}
	// Nothing is left to draft a second deposit for.
	if _, _, err := CreateTDSDeposit(f.tenantID, month, "S-D", "BA-TDS", "u1"); codeOf(err) != "FIN-1735" {
		t.Fatalf("second deposit: %v, want FIN-1735", err)
	}
	if err := DecideApproval(f.tenantID, "TDSDeposit", id, "u2", RoleAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if f.net(id, "2300") != 0 {
		t.Fatalf("approval alone posted the deposit")
	}
	for _, bad := range [][3]string{{"", "0510002", today}, {"00123", "51", today}, {"00123", "0510002", "2999-01-01"}} {
		if err := RecordTDSChallan(f.tenantID, id, bad[0], bad[1], bad[2], "u1"); codeOf(err) != "FIN-1737" {
			t.Fatalf("challan %v: %v, want FIN-1737", bad, err)
		}
	}
	if err := RecordTDSChallan(f.tenantID, id, "00123", "0510002", today, "u1"); err != nil {
		t.Fatalf("RecordTDSChallan: %v", err)
	}
	if f.net(id, "2300") != 80000 || f.net(id, "1100") != -80000 {
		t.Fatalf("deposit posting: 2300 %d, 1100 %d", f.net(id, "2300"), f.net(id, "1100"))
	}
	// The same challan again changes nothing; another challan is refused.
	if err := RecordTDSChallan(f.tenantID, id, "00123", "0510002", today, "u1"); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if f.net(id, "2300") != 80000 {
		t.Fatalf("replay posted again: %d", f.net(id, "2300"))
	}
	if err := RecordTDSChallan(f.tenantID, id, "00999", "0510002", today, "u1"); codeOf(err) != "FIN-1736" {
		t.Fatalf("second challan: %v, want FIN-1736", err)
	}
	if r := row(); r.Deposited != 800 || r.Open != 0 || r.InApproval != 0 || len(r.Deposits) != 1 || r.Overdue {
		t.Fatalf("due row after the challan: %+v", r)
	}
	// A deposit for more than is open cannot go for approval.
	f.seed("TDSD-OVER", "TDSDeposit", "Draft", map[string]interface{}{"month": month, "section": "S-D", "amount": 500, "bank_account": "BA-TDS"})
	if err := SubmitForApproval(f.tenantID, "TDSDeposit", "TDSD-OVER", "u1", "Accountant"); codeOf(err) != "FIN-1735" {
		t.Fatalf("over-amount submit: %v, want FIN-1735", err)
	}

	// Form 140: both bills, the PAN from the GSTIN, the challan that paid them.
	rows, err := Form140Rows(f.tenantID, fy, tdsQuarterOf(today))
	if err != nil {
		t.Fatalf("Form140Rows: %v", err)
	}
	seen := 0
	for _, r := range rows {
		if r["bill_id"] != "BD1" && r["bill_id"] != "BD2" {
			continue
		}
		seen++
		if r["pan"] != "ABCDE1234F" || r["pan_note"] != "From GSTIN" || r["challan_no"] != "00123" || r["bsr_code"] != "0510002" || r["payment_code"] != "1023" {
			t.Fatalf("Form 140 row: %+v", r)
		}
	}
	if seen != 2 {
		t.Fatalf("Form 140 has %d of the 2 bills", seen)
	}
	if _, err := Form140Rows(f.tenantID, fy, "Q5"); codeOf(err) != "FIN-1738" {
		t.Fatalf("bad quarter: %v, want FIN-1738", err)
	}
}

func TestTDSSalaryAndCertificates(t *testing.T) {
	f := newCreditFixture(t)
	today := BusinessToday()
	fy, q := financialYear(today), tdsQuarterOf(today)
	// Salary TDS from a posted payslip is due with the vendors'.
	f.seed("EMP-T", "Employee", "Active", map[string]interface{}{"code": "EMP-T", "name": "Asha", "pan": "PQRSX1234Z"})
	f.seed("PS-T", "Payslip", "Posted", map[string]interface{}{"employee_id": "EMP-T", "period_to": today, "gross_pay": 90000, "tds_deduction": 4500})
	rows, err := TDSDueList(f.tenantID, fy)
	if err != nil {
		t.Fatalf("TDSDueList: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.Section == tdsSalarySection && r.Month == today[:7] {
			found = r.Deducted == 4500
		}
	}
	if !found {
		t.Fatalf("salary TDS missing from the due list: %+v", rows)
	}

	f.tdsSection("S-F", 1, 0, 0, "")
	f.vendor("V6", nil)
	f.vendor("V7", nil)
	f.payTDS(t, "BF1", "V6", 10000, "S-F")
	certs, err := TDSCertificates(f.tenantID, fy, q)
	if err != nil || len(certs) != 1 || certs[0].VendorID != "V6" || certs[0].TDS != 100 || certs[0].Status != "Not started" {
		t.Fatalf("certificates: %+v %v", certs, err)
	}
	id, err := OpenTDSCertificate(f.tenantID, "V6", fy, q, "u1")
	if err != nil {
		t.Fatalf("OpenTDSCertificate: %v", err)
	}
	if again, _ := OpenTDSCertificate(f.tenantID, "V6", fy, q, "u1"); again != id {
		t.Fatalf("second open made %s, want %s", again, id)
	}
	if _, err := OpenTDSCertificate(f.tenantID, "V7", fy, q, "u1"); codeOf(err) != "FIN-1739" {
		t.Fatalf("certificate for a vendor with no TDS: %v, want FIN-1739", err)
	}
	if err := MarkTDSCertificateReceived(f.tenantID, id, "u1"); codeOf(err) != "FIN-1739" {
		t.Fatalf("received with no file: %v, want FIN-1739", err)
	}
	if _, err := db.DB.Exec("INSERT INTO "+f.schema+".document_attachments (doctype, document_id, file_name, content_type, size_bytes, sha256, storage_key, uploaded_by) VALUES ('TDSCertificate', $1, 'f131.pdf', 'application/pdf', 10, $2, 'k', 'u1')",
		id, strings.Repeat("a", 64)); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if err := MarkTDSCertificateReceived(f.tenantID, id, "u1"); err != nil {
		t.Fatalf("MarkTDSCertificateReceived: %v", err)
	}
	if certs, _ := TDSCertificates(f.tenantID, fy, q); len(certs) != 1 || certs[0].Status != "Received" || certs[0].CertificateID != id {
		t.Fatalf("after receipt: %+v", certs)
	}
}

func TestTDSDueDatesPANAndFormNames(t *testing.T) {
	for month, want := range map[string]string{"2026-04": "2026-05-07", "2026-12": "2027-01-07", "2027-03": "2027-04-30", "bad": ""} {
		if got := tdsDueDate(month); got != want {
			t.Fatalf("due date of %s = %q, want %q", month, got, want)
		}
	}
	if pan, src := vendorPAN(map[string]interface{}{"pan": "abcde1234f", "gstin": "29PQRSX1234Z1Z5"}); pan != "ABCDE1234F" || src != "Vendor" {
		t.Fatalf("entered PAN: %s %s", pan, src)
	}
	if pan, src := vendorPAN(map[string]interface{}{"gstin": "29PQRSX1234Z1Z5"}); pan != "PQRSX1234Z" || src != "GSTIN" {
		t.Fatalf("PAN from GSTIN: %s %s", pan, src)
	}
	if pan, src := vendorPAN(map[string]interface{}{"gstin": "bad"}); pan != "" || src != "" {
		t.Fatalf("no PAN: %s %s", pan, src)
	}
	if SalaryTDSFormName("2025-26") != "Form 24Q" || SalaryTDSFormName("2026-27") != "Form 138" {
		t.Fatalf("salary return names: %s / %s", SalaryTDSFormName("2025-26"), SalaryTDSFormName("2026-27"))
	}
}
