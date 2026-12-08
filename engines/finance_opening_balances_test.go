package engines

import (
	"strings"
	"testing"

	"wholeops_erp/db"
)

const tallyTestHeader = "section,name,ref,date,due_date,debit,credit\n"

// tallyTestFile is a small, balanced cut-over file: bank, stock, two debtor
// bills, a fixed asset, GST and TDS, two creditor bills (one with paise) and
// retained earnings as the balance.
func tallyTestFile() string {
	return tallyTestHeader +
		"TB,Cash/Bank Account,,,,50000,\n" +
		"TB,Stock in hand,1200,,,20000,\n" +
		"TB,Sundry Debtors,1300,,,3000,\n" +
		"TB,Plant,1400,,,10000,\n" +
		"TB,GST Input,1500,,,500,\n" +
		"TB,Sundry Creditors,2100,,,,4000\n" +
		"TB,CGST Output,2200,,,,200\n" +
		"TB,TDS Payable,2300,,,,300\n" +
		"TB,Reserves,3100,,,,79000\n" +
		"AR,T34010 Customer A,A-1,01-Jan-2027,31-Jan-2027,2000,\n" +
		"AR,T34010 Customer B,B-1,15-Jan-2027,,1000,\n" +
		"AP,T34010 Vendor X,X-1,01-Feb-2027,02-Mar-2027,,2500.50\n" +
		"AP,T34010 Vendor Y,Y-1,05-Feb-2027,,,1499.50\n" +
		"ASSET,Plant,,,,10000,\n" +
		"GST,CGST Input,,,,500,\n" +
		"GST,CGST Output,,,,,200\n" +
		"TDS,TDS 194C,,,,,300\n" +
		"BANK,Cash/Bank Account,CHQ 77,20-Mar-2027,,,1200\n"
}

func tallyHasProblem(p *TallyOpeningPreview, part string) bool {
	for _, x := range p.Problems {
		if strings.Contains(x, part) {
			return true
		}
	}
	return false
}

// Item 340.10: the preview finds what is wrong without writing anything; a
// clean file is sent once, waits for HR/Admin (never in Approve all), and its
// approval posts the opening entry and every open bill exactly once, ties
// receivables and payables to the ledger, leaves stock alone, and lets a
// first receipt and payment settle the opening bills.
func TestTallyOpeningPreviewSendAndPost(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	cleanup := func() {
		for _, q := range []string{
			"DELETE FROM " + schema + ".approval_log WHERE doctype = 'TallyOpening'",
			"DELETE FROM " + schema + ".gl_postings WHERE document_id IN (SELECT id FROM " + schema + ".documents WHERE doctype = 'TallyOpening') OR document_id IN (SELECT id FROM " + schema + ".documents WHERE data->>'source' = 'TallyOpening')",
			"DELETE FROM " + schema + ".documents WHERE data->>'source' = 'TallyOpening'",
			"DELETE FROM " + schema + ".documents WHERE doctype = 'TallyOpening'",
		} {
			db.DB.Exec(q)
		}
	}
	cleanup()
	defer cleanup()
	adminID := testUserID(t, schema, "admin")
	net := func(a string) int64 {
		var v int64
		db.DB.QueryRow("SELECT COALESCE(SUM(debit),0) - COALESCE(SUM(credit),0) FROM "+schema+".gl_postings WHERE account_code = $1", a).Scan(&v)
		return v
	}
	glBefore := map[string]int64{}
	for _, a := range []string{"1100", "1200", "1300", "2100", AccountOpeningClear} {
		glBefore[a] = net(a)
	}
	moved := func(a string) int64 { return net(a) - glBefore[a] }

	// The preview of a good file.
	p, err := PreviewTallyOpening(tenantID, tallyTestFile(), "2027-03-31")
	if err != nil || len(p.Problems) != 0 {
		t.Fatalf("good file: %v %v", err, p)
	}
	if len(p.AR) != 2 || len(p.AP) != 2 || len(p.Bank) != 1 || p.TBDebit != p.TBCredit {
		t.Fatalf("preview shape: ar %d ap %d bank %d dr %d cr %d", len(p.AR), len(p.AP), len(p.Bank), p.TBDebit, p.TBCredit)
	}
	var jd, jc int64
	for _, l := range p.Journal {
		jd += l.Debit
		jc += l.Credit
		if l.Account == "1200" || l.Account == "1300" || l.Account == "2100" {
			t.Fatalf("control account %s in the journal", l.Account)
		}
	}
	if jd != jc {
		t.Fatalf("journal not balanced: %d vs %d", jd, jc)
	}
	if got := moved("1100"); got != 0 {
		t.Fatalf("preview posted: %d", got)
	}

	// Problems the preview must find.
	bad := strings.Replace(tallyTestFile(), "TB,Reserves,3100,,,,79000", "TB,Reserves,3100,,,,78000", 1)
	if p, err := PreviewTallyOpening(tenantID, bad, "2027-03-31"); err != nil || !tallyHasProblem(p, "does not balance") {
		t.Fatalf("unbalanced: %v %v", err, p)
	}
	bad = strings.Replace(tallyTestFile(), "AR,T34010 Customer B,B-1,15-Jan-2027,,1000,", "AR,T34010 Customer B,B-1,15-Jan-2027,,900,", 1)
	if p, _ := PreviewTallyOpening(tenantID, bad, "2027-03-31"); !tallyHasProblem(p, "Debtor bills") {
		t.Fatalf("debtor mismatch not found: %v", p.Problems)
	}
	bad = strings.Replace(tallyTestFile(), "AP,T34010 Vendor Y,Y-1,05-Feb-2027,,,1499.50", "AP,T34010 Vendor Y,Y-1,05-Feb-2027,,,1000", 1)
	if p, _ := PreviewTallyOpening(tenantID, bad, "2027-03-31"); !tallyHasProblem(p, "Creditor bills") {
		t.Fatalf("creditor mismatch not found: %v", p.Problems)
	}
	bad = strings.Replace(tallyTestFile(), "AR,T34010 Customer B,B-1,15-Jan-2027,,1000,", "AR,T34010 Customer B,B-1,15-Jan-2027,,1000.50,", 1)
	bad = strings.Replace(bad, "TB,Sundry Debtors,1300,,,3000,", "TB,Sundry Debtors,1300,,,3000.50,", 1)
	if p, _ := PreviewTallyOpening(tenantID, bad, "2027-03-31"); !tallyHasProblem(p, "whole rupees") {
		t.Fatalf("paise on a debtor bill not found: %v", p.Problems)
	}
	bad = strings.Replace(tallyTestFile(), "TB,Plant,1400,,,10000,", "TB,Nonexistent ledger zzz,,,,10000,", 1)
	if p, _ := PreviewTallyOpening(tenantID, bad, "2027-03-31"); !tallyHasProblem(p, "no ERP account") {
		t.Fatalf("unknown ledger not found: %v", p.Problems)
	}
	bad = tallyTestFile() + "AP,T34010 Vendor Y,Y-1,05-Feb-2027,,,1\n"
	if p, _ := PreviewTallyOpening(tenantID, bad, "2027-03-31"); !tallyHasProblem(p, "twice") {
		t.Fatalf("duplicate bill not found: %v", p.Problems)
	}
	bad = tallyTestFile() + "ZZZ,whatever,,,,1,\n"
	if p, _ := PreviewTallyOpening(tenantID, bad, "2027-03-31"); !tallyHasProblem(p, "section") {
		t.Fatalf("bad section not found: %v", p.Problems)
	}
	if _, err := PreviewTallyOpening(tenantID, tallyTestFile(), ""); validationCode(err) != "FIN-1773" {
		t.Fatalf("no date: want FIN-1773, got %v", err)
	}
	if _, err := PreviewTallyOpening(tenantID, "a,b\n1,2\n", "2027-03-31"); validationCode(err) != "FIN-1773" {
		t.Fatalf("no columns: want FIN-1773, got %v", err)
	}
	// A file with problems is not sent.
	if _, err := SendTallyOpening(tenantID, adminID, RoleSuperAdmin, bad, "2027-03-31", "bad.csv"); validationCode(err) != "FIN-1774" {
		t.Fatalf("send with problems: want FIN-1774, got %v", err)
	}

	// Send once; a second send is refused while it waits.
	sent, err := SendTallyOpening(tenantID, adminID, RoleSuperAdmin, tallyTestFile(), "2027-03-31", "tally.csv")
	if err != nil || sent.Status != "Pending Approval" || sent.AsOn != "2027-03-31" {
		t.Fatalf("send: %+v %v", sent, err)
	}
	if _, err := SendTallyOpening(tenantID, adminID, RoleSuperAdmin, tallyTestFile(), "2027-03-31", "tally.csv"); validationCode(err) != "FIN-1772" {
		t.Fatalf("second send: want FIN-1772, got %v", err)
	}
	if ApprovalBatchEligible(TallyOpeningDoctype) || !approvalIndividualOnly[TallyOpeningDoctype] {
		t.Fatalf("TallyOpening must be decided one at a time")
	}
	if moved("1100") != 0 || moved("1300") != 0 {
		t.Fatalf("posted before approval")
	}

	if err := DecideApproval(tenantID, TallyOpeningDoctype, sent.ID, adminID, RoleSuperAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	st, _ := GetTallyOpening(tenantID)
	if st.Status != "Approved" || !st.Applied || st.Error != "" {
		t.Fatalf("after approval: %+v", st)
	}
	// Bank, assets, GST, TDS and reserves come from the journal; AR and AP
	// from the bills; stock is untouched; 3900 ends at a debit of Tally's stock.
	want := map[string]int64{"1100": 5000000, "1200": 0, "1300": 300000, "2100": -400000}
	for a, w := range want {
		if got := moved(a); got != w {
			t.Fatalf("account %s moved %d paise, want %d", a, got, w)
		}
	}
	if got := moved(AccountOpeningClear); got != 2000000 {
		t.Fatalf("3900 moved %d paise, want 2000000 (Tally stock)", got)
	}
	var arDocs, apDocs int
	db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".documents WHERE doctype = 'SalesInvoice' AND data->>'tally_opening_id' = $1 AND status = 'Approved'", sent.ID).Scan(&arDocs)
	db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".documents WHERE doctype = 'VendorInvoice' AND data->>'tally_opening_id' = $1 AND status = 'Matched'", sent.ID).Scan(&apDocs)
	if arDocs != 2 || apDocs != 2 {
		t.Fatalf("bills created: %d debtor, %d creditor", arDocs, apDocs)
	}

	// Applying again posts nothing.
	if err := ApplyApprovedTallyOpening(tenantID, sent.ID, adminID); err != nil {
		t.Fatalf("re-apply: %v", err)
	}
	if moved("1300") != 300000 || moved(AccountOpeningClear) != 2000000 {
		t.Fatalf("re-apply posted again")
	}
	if _, err := SendTallyOpening(tenantID, adminID, RoleSuperAdmin, tallyTestFile(), "2027-03-31", "tally.csv"); validationCode(err) != "FIN-1772" {
		t.Fatalf("send after posting: want FIN-1772, got %v", err)
	}

	// The opening bills are real: a receipt and a payment settle them.
	arID, apID := sent.ID+"-AR-1", sent.ID+"-AP-1"
	if res, err := SettleSalesInvoiceAmount(tenantID, arID, adminID, 500, "T34010-R1"); err != nil {
		t.Fatalf("receipt on an opening bill: %v %v", res, err)
	}
	if _, data := t5510Data(t, schema, arID); !near(data["outstanding_amount"].(float64), 1500) {
		t.Fatalf("debtor bill outstanding: %v", data["outstanding_amount"])
	}
	if res, err := PayVendorInvoiceAmount(tenantID, apID, adminID, 1000.25, "T34010-P1"); err != nil {
		t.Fatalf("payment on an opening bill: %v %v", res, err)
	}
	if got := t5510Net(t, schema, "2100", apID); got != -150025 {
		t.Fatalf("creditor bill 2100 nets %d paise after a part-payment, want -150025", got)
	}

	// A rejected opening posts nothing and a new file can be sent.
	cleanup()
	glBefore = map[string]int64{}
	for _, a := range []string{"1100", "1200", "1300", "2100", AccountOpeningClear} {
		glBefore[a] = net(a)
	}
	again, err := SendTallyOpening(tenantID, adminID, RoleSuperAdmin, tallyTestFile(), "2027-03-31", "tally.csv")
	if err != nil {
		t.Fatalf("send after cleanup: %v", err)
	}
	if err := DecideApproval(tenantID, TallyOpeningDoctype, again.ID, adminID, RoleSuperAdmin, "", "Rejected", "wrong file"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if got := moved("1100"); got != 0 {
		t.Fatalf("rejected opening posted %d paise to 1100", got)
	}
	if st, _ := GetTallyOpening(tenantID); st.Status != "none" {
		t.Fatalf("rejected opening still the company's opening: %+v", st)
	}
	if _, err := SendTallyOpening(tenantID, adminID, RoleSuperAdmin, tallyTestFile(), "2027-03-31", "tally2.csv"); err != nil {
		t.Fatalf("send after a rejection: %v", err)
	}
}
