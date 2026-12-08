package engines

import (
	"fmt"
	"testing"
	"wholeops_erp/db"
)

// 340.1: one batch decides the frozen list the approver saw. Each row is
// rechecked and answered: decided, changed since the list loaded (stale),
// already decided, or not the approver's to decide in a batch (another role's,
// their own, a one-at-a-time record type). The batch id goes on every
// approval-log row, and a retried click decides nothing twice.
func TestApprovalBatchDecidesTheFrozenList(t *testing.T) {
	tenantID, schema, insert := approvalCoverTenant(t)
	submitRequisition(t, tenantID, schema, "PR-AB1", "pr_maker", 0, insert)
	submitRequisition(t, tenantID, schema, "PR-AB2", "pr_maker", 30, insert)
	submitRequisition(t, tenantID, schema, "PR-AB3", "pr_maker", 50, insert)
	submitRequisition(t, tenantID, schema, "PR-AB4", "pr_mgr", 0, insert)

	// 340.1/340.2: the list carries each row's version, its wait and whether a
	// batch may decide it.
	list, err := ListPendingApprovals(tenantID, RoleStoreManager, "HO")
	if err != nil {
		t.Fatal(err)
	}
	meta := map[string]map[string]interface{}{}
	for _, row := range list {
		m, _ := row["_approval"].(map[string]interface{})
		meta[fmt.Sprint(row["id"])] = m
	}
	for id, wantDue := range map[string]string{"PR-AB1": "", "PR-AB2": "soon", "PR-AB3": "overdue", "PR-AB4": ""} {
		m := meta[id]
		if m == nil {
			t.Fatalf("%s: the approvals list row has no _approval", id)
		}
		if m["due"] != wantDue {
			t.Errorf("%s: due %v, want %q (waited %v hours)", id, m["due"], wantDue, m["waited_hours"])
		}
		if m["batch_ok"] != true {
			t.Errorf("%s: a requisition should be batchable", id)
		}
		if v, _ := m["version"].(string); v == "" {
			t.Errorf("%s: no version", id)
		}
	}
	if ApprovalBatchEligible("JournalVoucher") || ApprovalBatchEligible("PasswordResetRequest") {
		t.Errorf("a manual journal or a password reset may be decided in a batch")
	}
	ver := func(id string) string { return meta[id]["version"].(string) }

	// PR-AB3 changes after the approver loaded the list.
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET updated_at = updated_at + interval '1 second' WHERE id = 'PR-AB3'`, schema)); err != nil {
		t.Fatal(err)
	}
	items := []ApprovalBatchItem{
		{Doctype: "PurchaseRequisition", DocumentID: "PR-AB1", Version: ver("PR-AB1")},
		{Doctype: "PurchaseRequisition", DocumentID: "PR-AB2", Version: ver("PR-AB2")},
		{Doctype: "PurchaseRequisition", DocumentID: "PR-AB3", Version: ver("PR-AB3")},
		{Doctype: "PurchaseRequisition", DocumentID: "PR-AB4", Version: ver("PR-AB4")},
		{Doctype: "PurchaseRequisition", DocumentID: "PR-AB1", Version: ver("PR-AB1")},
		{Doctype: "JournalVoucher", DocumentID: "JV-AB1", Version: "x"},
	}

	if _, err := DecideApprovalBatch(tenantID, items, "pr_mgr", RoleStoreManager, "HO", "Rejected", "  ", ""); err == nil {
		t.Fatalf("a batch rejection with no reason was accepted")
	}
	other, err := DecideApprovalBatch(tenantID, items[:1], "pr_acct", "Accountant", "HO", "Approved", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := other.Results[0].Outcome; got != ApprovalBatchIneligible {
		t.Fatalf("another role's batch: %s, want ineligible", got)
	}

	batch, err := DecideApprovalBatch(tenantID, items, "pr_mgr", RoleStoreManager, "HO", "Approved", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{ApprovalBatchApproved, ApprovalBatchApproved, ApprovalBatchStale, ApprovalBatchIneligible, ApprovalBatchAlreadyActioned, ApprovalBatchIneligible}
	if len(batch.Results) != len(want) {
		t.Fatalf("%d results, want %d", len(batch.Results), len(want))
	}
	for i, w := range want {
		if r := batch.Results[i]; r.Outcome != w {
			t.Errorf("row %d (%s): %s (%s), want %s", i, r.DocumentID, r.Outcome, r.Reason, w)
		}
	}
	if batch.Counts[ApprovalBatchApproved] != 2 || batch.Amount != 1000 {
		t.Errorf("counts %v, approved total %.2f; want 2 approved for 1000", batch.Counts, batch.Amount)
	}
	if s := DocumentStatusOf(tenantID, "PurchaseRequisition", "PR-AB3"); s != "Pending Approval" {
		t.Errorf("the stale row is %q, want still Pending Approval", s)
	}
	if s := DocumentStatusOf(tenantID, "PurchaseRequisition", "PR-AB4"); s != "Pending Approval" {
		t.Errorf("the approver's own requisition is %q, want still Pending Approval", s)
	}
	var tagged int
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.approval_log
		WHERE action = 'Approved' AND document_id IN ('PR-AB1', 'PR-AB2') AND comment LIKE '%%[batch ' || $1 || ']%%'`, schema), batch.BatchID).Scan(&tagged); err != nil {
		t.Fatal(err)
	}
	if tagged != 2 {
		t.Errorf("%d approval-log rows carry batch %s, want 2", tagged, batch.BatchID)
	}

	// The same click again decides nothing twice.
	again, err := DecideApprovalBatch(tenantID, items[:2], "pr_mgr", RoleStoreManager, "HO", "Approved", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range again.Results {
		if r.Outcome != ApprovalBatchAlreadyActioned || r.DocumentStatus != "Approved" {
			t.Errorf("%s again: %s (status %q), want already_actioned (Approved)", r.DocumentID, r.Outcome, r.DocumentStatus)
		}
	}

	// A batch rejection with a reason rejects; the stale row, reloaded, can be.
	reject, err := DecideApprovalBatch(tenantID, []ApprovalBatchItem{{Doctype: "PurchaseRequisition", DocumentID: "PR-AB3"}}, "pr_mgr", RoleStoreManager, "HO", "Rejected", "not needed", "")
	if err != nil {
		t.Fatal(err)
	}
	if r := reject.Results[0]; r.Outcome != ApprovalBatchRejected {
		t.Errorf("rejecting PR-AB3: %s (%s), want rejected", r.Outcome, r.Reason)
	}
}
