package engines

import (
	"fmt"
	"testing"

	"wholeops_erp/db"
)

// 340.15: an approver sends a document back to the person who sent it, with
// a note. It returns to Draft and the history says "Sent back"; the maker
// corrects it and sends it again, which starts a new round. A send back
// needs a note, is one document at a time, and is refused for a document
// the system raised or sent.
func TestApprovalSendBackReturnsToTheMaker(t *testing.T) {
	tenantID, schema, insert := approvalCoverTenant(t)
	submitRequisition(t, tenantID, schema, "PR-SB1", "pr_maker", 0, insert)
	// Raised by the system straight into Pending Approval: no submit row.
	insert("PR-SB2", "PurchaseRequisition", "Pending Approval", map[string]interface{}{"code": "PR-SB2", "total_amount": 500.0, "base_total_amount": 500.0})
	// Sent by the system user.
	insert("PR-SB3", "PurchaseRequisition", "Draft", map[string]interface{}{"code": "PR-SB3", "total_amount": 500.0, "base_total_amount": 500.0})
	if err := SubmitForApproval(tenantID, "PurchaseRequisition", "PR-SB3", "system", RoleAdmin); err != nil {
		t.Fatalf("system submit: %v", err)
	}

	sendBackOK := func() map[string]bool {
		t.Helper()
		list, err := ListPendingApprovals(tenantID, RoleStoreManager, "HO")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, row := range list {
			m, _ := row["_approval"].(map[string]interface{})
			ok, _ := m["send_back_ok"].(bool)
			out[fmt.Sprint(row["id"])] = ok
		}
		return out
	}
	ok := sendBackOK()
	if !ok["PR-SB1"] || ok["PR-SB2"] || ok["PR-SB3"] {
		t.Fatalf("send_back_ok: %v, want only PR-SB1", ok)
	}

	decide := func(id, comment string) error {
		return DecideApproval(tenantID, "PurchaseRequisition", id, "pr_mgr", RoleStoreManager, "HO", ApprovalSentBack, comment)
	}
	if err := decide("PR-SB1", "  "); codeOf(err) != "APPROV-0844" {
		t.Fatalf("no note: want APPROV-0844, got %v", err)
	}
	for _, id := range []string{"PR-SB2", "PR-SB3"} {
		if err := decide(id, "fix it"); codeOf(err) != "APPROV-0843" {
			t.Fatalf("%s: want APPROV-0843, got %v", id, err)
		}
	}
	if _, _, err := BulkDecideApproval(tenantID, "PurchaseRequisition", []string{"PR-SB1"}, "pr_mgr", RoleStoreManager, "HO", ApprovalSentBack, "fix it"); codeOf(err) != "APPROV-0843" {
		t.Fatalf("bulk send back: want APPROV-0843, got %v", err)
	}
	if _, err := DecideApprovalBatch(tenantID, []ApprovalBatchItem{{Doctype: "PurchaseRequisition", DocumentID: "PR-SB1", Version: "x"}},
		"pr_mgr", RoleStoreManager, "HO", ApprovalSentBack, "fix it", ""); err == nil {
		t.Fatalf("a batch sent a document back")
	}

	if err := decide("PR-SB1", "fix the quantity"); err != nil {
		t.Fatalf("send back: %v", err)
	}
	var status, action, comment string
	db.DB.QueryRow(fmt.Sprintf(`SELECT status FROM %s.documents WHERE id = 'PR-SB1'`, schema)).Scan(&status)
	db.DB.QueryRow(fmt.Sprintf(`SELECT action, comment FROM %s.approval_log WHERE document_id = 'PR-SB1' ORDER BY id DESC LIMIT 1`, schema)).Scan(&action, &comment)
	if status != "Draft" || action != ApprovalSentBack || comment != "fix the quantity" {
		t.Fatalf("after send back: status %q, last history %q %q", status, action, comment)
	}
	if _, listed := sendBackOK()["PR-SB1"]; listed {
		t.Fatalf("a sent-back document is still waiting")
	}
	if err := decide("PR-SB1", "again"); err == nil {
		t.Fatalf("a Draft was sent back")
	}

	// Sent again by someone else: a new round. The first sender did not make
	// it, the new one did, and it can be sent back again.
	if err := SubmitForApproval(tenantID, "PurchaseRequisition", "PR-SB1", "pr_cover", RoleCashier); err != nil {
		t.Fatalf("send again: %v", err)
	}
	for user, want := range map[string]bool{"pr_maker": false, "pr_cover": true} {
		if made, err := madeApprovalRound(db.DB, schema, "PurchaseRequisition", "PR-SB1", user); err != nil || made != want {
			t.Errorf("%s made the new round: %v (%v), want %v", user, made, err, want)
		}
	}
	if !sendBackOK()["PR-SB1"] {
		t.Fatalf("the new round cannot be sent back")
	}
	if err := DecideApproval(tenantID, "PurchaseRequisition", "PR-SB1", "pr_mgr", RoleStoreManager, "HO", "Approved", ""); err != nil {
		t.Fatalf("approve the new round: %v", err)
	}
}

// 340.15: a payment run sent back frees its bills, as a rejection does, and
// holds them again when it is sent again.
func TestApprovalSendBackFreesAPaymentRun(t *testing.T) {
	f := newCreditFixture(t)
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.users (id, username, password_hash, role, status, location_code) VALUES ('u1', 'u1', 'x', 'Accountant', 'Active', 'HO')`, f.schema)); err != nil {
		t.Fatalf("user: %v", err)
	}
	f.payee("V-SB")
	f.bill("SBBILL-1", "V-SB", 800, BusinessToday())
	pid, _, err := CreatePaymentProposal(f.tenantID, []string{"SBBILL-1"}, "u1")
	if err != nil {
		t.Fatal(err)
	}
	f.paymentRunRule()
	if err := SubmitForApproval(f.tenantID, "PaymentProposal", pid, "u1", "Accountant"); err != nil {
		t.Fatalf("submit: %v", err)
	}
	if run := f.field("VendorInvoice", "SBBILL-1", "payment_run"); run != pid {
		t.Fatalf("the run did not hold its bill (%q)", run)
	}
	if err := DecideApproval(f.tenantID, "PaymentProposal", pid, "u2", RoleAdmin, "", ApprovalSentBack, "next week"); err != nil {
		t.Fatalf("send back: %v", err)
	}
	if run := f.field("VendorInvoice", "SBBILL-1", "payment_run"); run != "" {
		t.Fatalf("a sent-back run kept its bill (%s)", run)
	}
	if err := SubmitForApproval(f.tenantID, "PaymentProposal", pid, "u1", "Accountant"); err != nil {
		t.Fatalf("send again: %v", err)
	}
	if run := f.field("VendorInvoice", "SBBILL-1", "payment_run"); run != pid {
		t.Fatalf("sent again, the run did not hold its bill (%q)", run)
	}
}
