package engines

import (
	"sync"
	"testing"
)

// 483.11: an approved customer merge finishes once. The customers used to
// move in one commit and the request turn Merged in a second; a failure
// between them left a request that every retry refused as "already merged".
// Now a stuck request is finished without moving anything again, a request
// whose customer went to a different survivor waits for review, and two
// runs of one approval at once make one merge.
func TestCRMMergeRequestResumesWithoutMovingTwice(t *testing.T) {
	e := newCRMTestEnv(t)
	if err := e.approvalRule(crmMergeDoctype); err != nil {
		t.Fatal(err)
	}
	keep, _ := e.customer("Resume Keep", nil)
	dup, _ := e.customer("Resume Keep", nil)
	other, _ := e.customer("Resume Other", nil)
	e.grant(dup, CRMChannelSMS)
	e.exec(`INSERT INTO {s}.loyalty_point_ledger (customer_id, transaction_type, points, reference_doctype, reference_id) VALUES ($1, 'Earn', 70, 'POSCart', 'T48311')`, dup)
	audits := func() int {
		return e.count(`SELECT COUNT(*) FROM {s}.audit_logs WHERE action = 'CUSTOMER_MERGE' AND details = $1`, "merged "+dup+" into "+keep)
	}

	stuck, err := RequestCRMMerge(e.tenantID, keep, dup, "same person, two phones", "test", "Admin")
	if err != nil || stuck.Status != "Pending Approval" {
		t.Fatalf("request: %+v %v", stuck, err)
	}
	elsewhere, err := RequestCRMMerge(e.tenantID, other, dup, "same person, maybe", "test", "Admin")
	if err != nil || elsewhere.Status != "Pending Approval" {
		t.Fatalf("competing request: %+v %v", elsewhere, err)
	}

	// The old gap: the customers moved and committed, the request did not.
	if err := MergeCustomers(e.tenantID, keep, dup, "test"); err != nil {
		t.Fatal(err)
	}
	if n := audits(); n != 1 {
		t.Fatalf("%d merge audit rows after the merge, want 1", n)
	}

	// Both approval runs at once finish the stuck request.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) { defer wg.Done(); errs[i] = crmExecuteMerge(e.tenantID, stuck.ID, "approver") }(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("approval run %d on the stuck request: %v", i+1, err)
		}
	}
	if st := e.str(`SELECT status FROM {s}.documents WHERE id = $1`, stuck.ID); st != "Merged" {
		t.Fatalf("the stuck request is %s, want Merged", st)
	}
	if n := audits(); n != 1 {
		t.Fatalf("%d merge audit rows after finishing the request, want 1", n)
	}
	if n := e.count(`SELECT COALESCE(SUM(points), 0) FROM {s}.loyalty_point_ledger WHERE reference_id = 'T48311' AND customer_id = $1`, keep); n != 70 {
		t.Fatalf("the kept customer holds %d of the duplicate's 70 points", n)
	}
	if v := e.str(`SELECT data->>'consent_sms' FROM {s}.documents WHERE id = $1`, keep); v != "true" {
		t.Fatalf("the duplicate's consent did not reach the kept customer: %q", v)
	}

	// The competing request named another survivor: it is not applied.
	if err := crmExecuteMerge(e.tenantID, elsewhere.ID, "approver"); validationCode(err) != CRMCodeMerge {
		t.Fatalf("the request for another survivor: %v, want %s for review", err, CRMCodeMerge)
	}
	if st := e.str(`SELECT status FROM {s}.documents WHERE id = $1`, elsewhere.ID); st == "Merged" {
		t.Fatal("the request for another survivor was marked Merged")
	}
	if into := e.str(`SELECT data->>'merged_into' FROM {s}.documents WHERE id = $1`, dup); into != keep {
		t.Fatalf("the duplicate now points at %q, want %s", into, keep)
	}
}
