package engines

import (
	"testing"
	"time"
	"wholeops_erp/db"
)

// 483.5: a posting and the close of its month agree on the cutoff in both
// orders. The posting guard used to read the period's status without a lock,
// so a posting that saw Open could commit after the close had taken its
// trial-balance snapshot, leaving a posting inside a Closed month that the
// snapshot does not hold.
func TestPostingAndPeriodCloseAgreeOnCutoff(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID, docType = "default", "Test4835Cutoff"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.gl_postings WHERE document_type = $1`, docType)
		_, _ = db.DB.Exec(`DELETE FROM ` + schema + `.period_close_snapshots WHERE period_id IN (SELECT id FROM ` + schema + `.accounting_periods WHERE period_name LIKE 'TEST-4835-%')`)
		_, _ = db.DB.Exec(`DELETE FROM ` + schema + `.period_close_log WHERE period_id IN (SELECT id FROM ` + schema + `.accounting_periods WHERE period_name LIKE 'TEST-4835-%')`)
		_, _ = db.DB.Exec(`DELETE FROM ` + schema + `.period_close_tasks WHERE period_id IN (SELECT id FROM ` + schema + `.accounting_periods WHERE period_name LIKE 'TEST-4835-%')`)
		_, _ = db.DB.Exec(`DELETE FROM ` + schema + `.accounting_periods WHERE period_name LIKE 'TEST-4835-%'`)
	}
	cleanup()
	defer cleanup()

	debit, credit := map[string]int64{"1100": 4835}, map[string]int64{"4100": 4835}
	waitFor := func(done <-chan error, what string) error {
		t.Helper()
		select {
		case err := <-done:
			return err
		case <-time.After(15 * time.Second):
			t.Fatalf("%s did not finish after the other transaction ended", what)
			return nil
		}
	}
	mustWait := func(done <-chan error, what string) {
		t.Helper()
		select {
		case err := <-done:
			t.Fatalf("%s did not wait for the transaction in flight (returned %v)", what, err)
		case <-time.After(400 * time.Millisecond):
		}
	}

	// Posting first: its transaction is still open when the close starts.
	// The close waits, and its snapshot then holds the posting.
	first, err := CreateAccountingPeriod(tenantID, "TEST-4835-POST-FIRST", "1991-03-01", "1991-03-31", "system")
	if err != nil {
		t.Fatal(err)
	}
	signAllCloseTasksForTest(t, tenantID, first)
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, docType, "POST-FIRST", debit, credit, "1991-03-15", docType+":POST-FIRST", PostingOptions{PostedAt: "1991-03-15"}); err != nil {
		tx.Rollback()
		t.Fatalf("posting into the open month: %v", err)
	}
	closed := make(chan error, 1)
	go func() { closed <- CloseAccountingPeriod(tenantID, first, "system") }()
	mustWait(closed, "the close")
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := waitFor(closed, "the close"); err != nil {
		t.Fatalf("close after the posting: %v", err)
	}
	var inSnapshot, inLedger int64
	if err := db.DB.QueryRow(`SELECT COALESCE(SUM(debit), 0) FROM `+schema+`.period_close_snapshots WHERE period_id = $1 AND account_code = '1100'`, first).Scan(&inSnapshot); err != nil {
		t.Fatal(err)
	}
	if err := db.DB.QueryRow(`SELECT COALESCE(SUM(debit), 0) FROM ` + schema + `.gl_postings WHERE account_code = '1100' AND created_at < public.erp_day_start('1991-04-01'::date)`).Scan(&inLedger); err != nil {
		t.Fatal(err)
	}
	if inSnapshot != inLedger {
		t.Fatalf("the close snapshot holds %d on 1100 but the ledger to month end holds %d: a posting crossed the cutoff", inSnapshot, inLedger)
	}

	// Close first: its transaction holds the period when the posting starts.
	// The posting waits, then reads Closed and is refused.
	second, err := CreateAccountingPeriod(tenantID, "TEST-4835-CLOSE-FIRST", "1991-05-01", "1991-05-31", "system")
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer ctx.Rollback()
	if _, err := ctx.Exec(`SELECT 1 FROM `+schema+`.accounting_periods WHERE id = $1 FOR UPDATE`, second); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.Exec(`UPDATE `+schema+`.accounting_periods SET status = 'Closed', closed_at = CURRENT_TIMESTAMP WHERE id = $1`, second); err != nil {
		t.Fatal(err)
	}
	posted := make(chan error, 1)
	go func() {
		posted <- PostDoubleEntry(tenantID, docType, "CLOSE-FIRST", debit, credit, "1991-05-15", docType+":CLOSE-FIRST", PostingOptions{PostedAt: "1991-05-15"})
	}()
	mustWait(posted, "the posting")
	if err := ctx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := waitFor(posted, "the posting"); validationCode(err) != "FIN-0260" {
		t.Fatalf("posting after the close committed: %v, want FIN-0260", err)
	}
	var n int
	if err := db.DB.QueryRow(`SELECT COUNT(*) FROM `+schema+`.gl_postings WHERE idempotency_key = $1`, docType+":CLOSE-FIRST").Scan(&n); err != nil || n != 0 {
		t.Fatalf("the refused posting left %d rows (%v)", n, err)
	}
}
