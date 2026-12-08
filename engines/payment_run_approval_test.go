package engines

import (
	"strings"
	"testing"

	"wholeops_erp/db"
)

// Item 340.12: a payment run waits for approval, nothing posts until the bank
// confirms each transfer, a rejected or returned transfer releases or
// reverses its bill, and a reserved bill is paid by its run only.

func (f *creditFixture) payee(id string) {
	f.vendor(id, map[string]interface{}{"bank_account_number": "50100099887766", "bank_ifsc": "HDFC0000456"})
}

func (f *creditFixture) runStatus(id string) string {
	var st string
	_ = db.DB.QueryRow("SELECT status FROM "+f.schema+".documents WHERE doctype = 'PaymentProposal' AND id = $1", id).Scan(&st)
	return st
}

func (f *creditFixture) approvedRun(t *testing.T, bills ...string) string {
	t.Helper()
	pid, _, err := CreatePaymentProposal(f.tenantID, bills, "u1")
	if err != nil {
		t.Fatalf("CreatePaymentProposal: %v", err)
	}
	f.paymentRunRule()
	if err := SubmitForApproval(f.tenantID, "PaymentProposal", pid, "u1", "Accountant"); err != nil {
		t.Fatalf("SubmitForApproval: %v", err)
	}
	if err := DecideApproval(f.tenantID, "PaymentProposal", pid, "u2", RoleAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve the run: %v", err)
	}
	return pid
}

func TestPaymentRunWaitsForApprovalAndPaysOnBankAnswer(t *testing.T) {
	f := newCreditFixture(t)
	f.payee("V-RUN")
	f.bill("RUNBILL-A", "V-RUN", 1000, BusinessToday())
	f.bill("RUNBILL-B", "V-RUN", 500, BusinessToday())
	f.bill("RUNBILL-C", "V-RUN", 300, BusinessToday())
	f.seed("BA-RUN", "BankAccount", "Active", map[string]interface{}{"code": "BA-RUN", "gl_account_code": "1100"})

	pid, _, err := CreatePaymentProposal(f.tenantID, []string{"RUNBILL-A", "RUNBILL-B"}, "u1")
	if err != nil {
		t.Fatalf("CreatePaymentProposal: %v", err)
	}
	if _, err := ExecutePaymentProposal(f.tenantID, pid, "u1"); codeOf(err) != "FIN-1727" {
		t.Fatalf("running a run directly: want FIN-1727, got %v", err)
	}
	f.paymentRunRule()
	if err := SubmitForApproval(f.tenantID, "PaymentProposal", pid, "u1", "Accountant"); err != nil {
		t.Fatalf("SubmitForApproval: %v", err)
	}
	if st := f.runStatus(pid); st != "Pending Approval" {
		t.Fatalf("submitted run is %s", st)
	}
	// reserved: no other payment, run or file while it waits
	if f.field("VendorInvoice", "RUNBILL-A", "payment_run") != pid {
		t.Fatal("the submitted run did not reserve its bill")
	}
	if _, err := PayVendorInvoiceAmount(f.tenantID, "RUNBILL-A", "u1", 100, "REF-SIDE"); codeOf(err) != "FIN-1728" {
		t.Fatalf("paying a reserved bill by hand: want FIN-1728, got %v", err)
	}
	if _, _, err := CreatePaymentProposal(f.tenantID, []string{"RUNBILL-A", "RUNBILL-C"}, "u1"); codeOf(err) != "FIN-1728" {
		t.Fatalf("a reserved bill in a second run: want FIN-1728, got %v", err)
	}
	if _, err := GeneratePaymentFile(f.tenantID, pid); codeOf(err) != "FIN-1732" {
		t.Fatalf("bank file before approval: want FIN-1732, got %v", err)
	}
	if n := f.glSum("RUNBILL-A", "1100", "credit"); n != 0 {
		t.Fatalf("a run waiting for approval posted %d to the bank", n)
	}

	if err := DecideApproval(f.tenantID, "PaymentProposal", pid, "u2", RoleAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve the run: %v", err)
	}
	file, err := GeneratePaymentFile(f.tenantID, pid)
	if err != nil {
		t.Fatalf("GeneratePaymentFile: %v", err)
	}
	if !strings.Contains(file, "RUNBILL-A,Vendor V-RUN,50100099887766,HDFC0000456,1000.00") || !strings.Contains(file, "RUNBILL-B,Vendor V-RUN,50100099887766,HDFC0000456,500.00") {
		t.Fatalf("bank file lines wrong:\n%s", file)
	}
	if n := f.glSum("RUNBILL-A", "1100", "credit"); n != 0 {
		t.Fatalf("an approved run posted %d before the bank answered", n)
	}

	answer := "payment_reference,status,utr,reason,value_date\nRUNBILL-A,Paid,UTRRUN0001,,\nRUNBILL-B,Rejected,,Account closed,\nNOSUCH,Paid,UTRRUN0009,,\n"
	res, err := ImportPaymentBankResponse(f.tenantID, pid, "BA-RUN", answer, "u1")
	if err != nil {
		t.Fatalf("ImportPaymentBankResponse: %v", err)
	}
	if res.Paid != 1 || res.Rejected != 1 || res.Unknown != 1 || res.Errors != 0 {
		t.Fatalf("bank answer outcome: %+v", res)
	}
	if st := f.field("VendorInvoice", "RUNBILL-A", "status"); st != "Paid" {
		t.Fatalf("confirmed bill is %s, want Paid", st)
	}
	if n := f.glSum("RUNBILL-A", "1100", "credit"); n != 100000 {
		t.Fatalf("confirmed bill: bank credited %d paise, want 100000", n)
	}
	if st := f.field("VendorInvoice", "RUNBILL-B", "status"); st != "Matched" {
		t.Fatalf("rejected bill is %s, want Matched", st)
	}
	if run := f.field("VendorInvoice", "RUNBILL-B", "payment_run"); run != "" {
		t.Fatalf("rejected bill still reserved by %s", run)
	}
	if n := f.glSum("RUNBILL-B", "1100", "credit"); n != 0 {
		t.Fatalf("rejected bill posted %d to the bank", n)
	}
	if st := f.runStatus(pid); st != "Executed" {
		t.Fatalf("every line answered, run is %s, want Executed", st)
	}
	// the same answer again changes nothing
	res, err = ImportPaymentBankResponse(f.tenantID, pid, "BA-RUN", answer, "u1")
	if err != nil {
		t.Fatalf("second ImportPaymentBankResponse: %v", err)
	}
	if res.Skipped != 2 || res.Paid != 0 || res.Rejected != 0 {
		t.Fatalf("replayed answer: %+v", res)
	}
	if n := f.glSum("RUNBILL-A", "1100", "credit"); n != 100000 {
		t.Fatalf("replay posted again: bank credit now %d", n)
	}
	// the released bill can be paid again
	if _, err := PayVendorInvoiceAmount(f.tenantID, "RUNBILL-B", "u1", 500, "REF-AGAIN"); err != nil {
		t.Fatalf("paying the released bill: %v", err)
	}
}

func TestPaymentRunRejectedOrChangedPayee(t *testing.T) {
	f := newCreditFixture(t)
	f.payee("V-REJ")
	f.vendor("V-NOBANK", nil)
	f.bill("REJBILL-1", "V-REJ", 800, BusinessToday())
	f.bill("REJBILL-2", "V-NOBANK", 800, BusinessToday())
	f.bill("REJBILL-3", "V-REJ", 400, BusinessToday())

	// no bank details: refused at submit
	pid, _, err := CreatePaymentProposal(f.tenantID, []string{"REJBILL-2"}, "u1")
	if err != nil {
		t.Fatal(err)
	}
	f.paymentRunRule()
	if err := SubmitForApproval(f.tenantID, "PaymentProposal", pid, "u1", "Accountant"); codeOf(err) != "FIN-1730" {
		t.Fatalf("vendor without bank details: want FIN-1730, got %v", err)
	}

	// rejected on Home: the bill is released
	pid, _, err = CreatePaymentProposal(f.tenantID, []string{"REJBILL-1"}, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if err := SubmitForApproval(f.tenantID, "PaymentProposal", pid, "u1", "Accountant"); err != nil {
		t.Fatalf("SubmitForApproval: %v", err)
	}
	if err := DecideApproval(f.tenantID, "PaymentProposal", pid, "u2", RoleAdmin, "", "Rejected", "wrong week"); err != nil {
		t.Fatalf("reject the run: %v", err)
	}
	if run := f.field("VendorInvoice", "REJBILL-1", "payment_run"); run != "" {
		t.Fatalf("a rejected run kept its bill reserved (%s)", run)
	}
	if _, err := PayVendorInvoiceAmount(f.tenantID, "REJBILL-1", "u1", 100, "REF-AFTER-REJECT"); err != nil {
		t.Fatalf("paying a released bill: %v", err)
	}

	// bank details changed after approval: no bank file
	pid = f.approvedRun(t, "REJBILL-3")
	if _, err := db.DB.Exec("UPDATE " + f.schema + ".documents SET data = jsonb_set(data, '{bank_account_number}', '\"99990000111122\"') WHERE doctype = 'Vendor' AND id = 'V-REJ'"); err != nil {
		t.Fatal(err)
	}
	if _, err := GeneratePaymentFile(f.tenantID, pid); codeOf(err) != "FIN-1731" {
		t.Fatalf("payee changed after approval: want FIN-1731, got %v", err)
	}
}

func TestPaymentRunPaidAndReturnedFromStatement(t *testing.T) {
	f := newCreditFixture(t)
	f.payee("V-STMT")
	f.bill("STMTBILL-1", "V-STMT", 1200, BusinessToday())
	f.seed("BA-STMT", "BankAccount", "Active", map[string]interface{}{"code": "BA-STMT", "gl_account_code": "1100"})
	pid := f.approvedRun(t, "STMTBILL-1")

	today := BusinessToday()
	f.seed("BSL-RUN-DR", "BankStatementLine", "Active", map[string]interface{}{"bank_account": "BA-STMT", "txn_date": today,
		"description": "NEFT DR STMTBILL-1 VENDOR V-STMT", "reference_number": "UTRSTMT001", "amount": 1200.0, "dr_cr": "Debit", "match_status": "Unmatched"})
	res, err := ReconcileBankStatement(f.tenantID, "BA-STMT", "u1")
	if err != nil {
		t.Fatalf("ReconcileBankStatement: %v", err)
	}
	if res.PaymentRunsSettled != 1 {
		t.Fatalf("statement debit should pay the run's bill: %+v", res)
	}
	if st := f.field("VendorInvoice", "STMTBILL-1", "status"); st != "Paid" {
		t.Fatalf("bill is %s after the statement debit, want Paid", st)
	}
	if st := f.field("BankStatementLine", "BSL-RUN-DR", "match_status"); st != "Matched" {
		t.Fatalf("statement debit is %s, want Matched", st)
	}
	var matched int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM " + f.schema + ".gl_postings WHERE matched_statement_line_id = 'BSL-RUN-DR' AND account_code = '1100' AND credit = 120000").Scan(&matched)
	if matched != 1 {
		t.Fatalf("the run's bank posting is not matched to the statement line (%d)", matched)
	}

	// the bank sends it back
	f.seed("BSL-RUN-CR", "BankStatementLine", "Active", map[string]interface{}{"bank_account": "BA-STMT", "txn_date": today,
		"description": "NEFT RETURN UTRSTMT001 A/C CLOSED", "reference_number": "RET001", "amount": 1200.0, "dr_cr": "Credit", "match_status": "Unmatched"})
	res, err = ReconcileBankStatement(f.tenantID, "BA-STMT", "u1")
	if err != nil {
		t.Fatalf("ReconcileBankStatement (return): %v", err)
	}
	if res.PaymentRunsSettled != 1 {
		t.Fatalf("statement credit should return the run's payment: %+v", res)
	}
	if st := f.field("VendorInvoice", "STMTBILL-1", "status"); st != "Matched" {
		t.Fatalf("returned bill is %s, want Matched", st)
	}
	if n := f.glSum("STMTBILL-1", "1100", "debit"); n != 120000 {
		t.Fatalf("the return put %d paise back in the bank, want 120000", n)
	}
	if st := f.field("BankStatementLine", "BSL-RUN-CR", "match_status"); st != "Matched" {
		t.Fatalf("statement credit is %s, want Matched", st)
	}
	run, _, err := fetchDocData(f.tenantID, "PaymentProposal", pid)
	if err != nil {
		t.Fatal(err)
	}
	lines, _ := paymentRunLinesOf(run)
	if len(lines) != 1 || lines[0].Status != paymentRunLineReturned {
		t.Fatalf("run line after the return: %+v", lines)
	}
	// reopened in full, and payable again
	if _, err := PayVendorInvoiceAmount(f.tenantID, "STMTBILL-1", "u1", 1200, "REF-REPAY"); err != nil {
		t.Fatalf("paying the returned bill again: %v", err)
	}
}
