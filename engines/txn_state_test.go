package engines

import (
	"fmt"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// 370.9: one set of transaction states, and one place to resolve exceptions.

func TestTxnStateOfMapsEveryModuleWordOntoFive(t *testing.T) {
	cases := map[string]string{
		"Draft": TxnSaved, "Pending Approval": TxnPending, "QUEUED": TxnPending, "SUBMITTING": TxnPending,
		"Leased": TxnPending, "Paid": TxnPosted, "Received": TxnPosted, "Succeeded": TxnPosted, "GENERATED": TxnPosted,
		"DeadLettered": TxnFailed, "REJECTED": TxnFailed, "MANUAL_REVIEW": TxnFailed, "Quarantined": TxnFailed,
		"UNKNOWN": TxnOutcomeUnknown, "CANCEL_UNKNOWN": TxnOutcomeUnknown, "RECONCILE": TxnOutcomeUnknown,
		// Ends, not transactions in flight: no shared state.
		"Cancelled": "", "Void": "", "Inactive": "", "": "",
	}
	for word, want := range cases {
		if got := TxnStateOf(word); got != want {
			t.Errorf("TxnStateOf(%q) = %q, want %q", word, got, want)
		}
	}
	if got := len(TxnStates()); got != 5 {
		t.Fatalf("TxnStates has %d states, want 5", got)
	}
	if got := exceptionRowState("E-way bills failed or unconfirmed: 3"); got != TxnFailed {
		t.Fatalf("exception row state = %q, want Failed", got)
	}
	if got := exceptionRowState("Challan goods overdue: 2"); got != "" {
		t.Fatalf("a follow-up row got state %q, want none", got)
	}
}

func recoveryRow(items []TaskInboxItem, title string) *TaskInboxItem {
	for i := range items {
		if items[i].Title == title {
			return &items[i]
		}
	}
	return nil
}

// Interrupt three workflows at a durable step - a bill cancel after its return,
// a checkout after its claim, a command after its failure - and each shows in
// the inbox under its original reference, only to viewers of its store, until
// the retry finishes it.
func TestRecoveryRowsKeepTheReferenceStayInTheirStoreAndClearOnRetry(t *testing.T) {
	spInitDB()
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	tag := strings.ToLower(NewDocID("t3709"))
	storeA, storeB := "S3709A-"+tag, "S3709B-"+tag
	bill, sale, ret := "BILL-"+tag, "SALE-"+tag, "RET-"+tag
	cleanup := func() {
		db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.documents WHERE id IN ($1, $2, $3)`, schema), bill, sale, ret)
		db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.command_idempotency WHERE idempotency_key LIKE $1`, schema), "%"+tag)
	}
	cleanup()
	defer cleanup()

	insert := func(id, doctype, status, data string) {
		t.Helper()
		if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3::jsonb, $4, 'system')`, schema),
			id, doctype, data, status); err != nil {
			t.Fatal(err)
		}
	}
	// 1. A bill at store A whose cancel stopped after its return was raised.
	insert(bill, "POSCart", "Completed", fmt.Sprintf(`{"location": %q}`, storeA))
	insert(ret, "ReturnRequest", "Pending", fmt.Sprintf(`{"original_order_id": %q, "status": "Pending", "idempotency_key": "default:bill-cancel:%s"}`, bill, bill))
	// 2. A checkout at store A that claimed its key and never answered.
	insert(sale, "POSCart", "Completed", fmt.Sprintf(`{"location": %q}`, storeA))
	checkout, err := ClaimCommand("default", "pos.checkout", "k-"+tag, CommandDigest(map[string]string{"k": tag}), "c1")
	if err != nil || checkout.Outcome != ClaimAcquired {
		t.Fatalf("checkout claim: %+v %v", checkout, err)
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.command_idempotency SET document_id = $2, lease_expires_at = CURRENT_TIMESTAMP - interval '1 hour' WHERE idempotency_key = $1`, schema),
		checkout.Key, sale); err != nil {
		t.Fatal(err)
	}
	// 3. A command with no store that failed.
	failed, err := ClaimCommand("default", "test.recover", "f-"+tag, CommandDigest(map[string]string{"f": tag}), "c2")
	if err != nil || failed.Outcome != ClaimAcquired {
		t.Fatalf("failing claim: %+v %v", failed, err)
	}
	FailCommand("default", failed.Key, "provider said no")

	cancelTitle, saleTitle, failTitle := "Bill cancel stopped: "+bill, "Till sale: "+sale, "test.recover: f-"+tag
	all, err := RecoveryExceptionItems("default", "", StoreAccess{All: true})
	if err != nil {
		t.Fatal(err)
	}
	for title, want := range map[string]string{cancelTitle: TxnFailed, saleTitle: TxnOutcomeUnknown, failTitle: TxnFailed} {
		row := recoveryRow(all, title)
		if row == nil {
			t.Fatalf("no inbox row %q in %+v", title, all)
		}
		if row.State != want || row.Source != "Exceptions" || row.View == "" {
			t.Fatalf("row %q = %+v, want state %s with a screen to open", title, row, want)
		}
	}
	if row := recoveryRow(all, cancelTitle); row.DocID != bill || row.View != "sales-history" {
		t.Fatalf("stopped cancel does not name its bill: %+v", row)
	}
	if row := recoveryRow(all, failTitle); !strings.HasPrefix(row.Reason, "provider said no") {
		t.Fatalf("failed command lost its error: %+v", row)
	}

	// Store scope: a viewer at store A sees its two bills and not the
	// storeless command; a viewer at store B sees none of them.
	atA, err := RecoveryExceptionItems("default", "", StoreAccess{Home: storeA, Stores: map[string]bool{storeA: true}})
	if err != nil {
		t.Fatal(err)
	}
	if recoveryRow(atA, cancelTitle) == nil || recoveryRow(atA, saleTitle) == nil || recoveryRow(atA, failTitle) != nil {
		t.Fatalf("store A viewer saw the wrong rows: %+v", atA)
	}
	atB, err := RecoveryExceptionItems("default", "", StoreAccess{Home: storeB, Stores: map[string]bool{storeB: true}})
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{cancelTitle, saleTitle, failTitle} {
		if recoveryRow(atB, title) != nil {
			t.Fatalf("store B viewer saw %q from store A", title)
		}
	}
	// A command that names no record yet reaches the person who started it,
	// whatever their stores, and nobody else at that store.
	mine, err := ClaimCommand("default", "test.recover", "u-"+tag+":m-"+tag, CommandDigest(map[string]string{"m": tag}), "c3")
	if err != nil || mine.Outcome != ClaimAcquired {
		t.Fatalf("starter claim: %+v %v", mine, err)
	}
	FailCommand("default", mine.Key, "card declined")
	mineTitle := "test.recover: m-" + tag
	atBOnly := StoreAccess{Home: storeB, Stores: map[string]bool{storeB: true}}
	starter, err := RecoveryExceptionItems("default", "u-"+tag, atBOnly)
	if err != nil {
		t.Fatal(err)
	}
	if recoveryRow(starter, mineTitle) == nil || recoveryRow(starter, failTitle) != nil {
		t.Fatalf("starter saw the wrong storeless rows: %+v", starter)
	}
	if other, err := RecoveryExceptionItems("default", "v-"+tag, atBOnly); err != nil || recoveryRow(other, mineTitle) != nil {
		t.Fatalf("another store B viewer saw %q (%v)", mineTitle, err)
	}

	// The retries finish each one under the same reference, and the rows go.
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || '{"bill_cancelled": true}'::jsonb WHERE id = $1`, schema), bill); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ command, key, doc string }{{"pos.checkout", "k-" + tag, sale}, {"test.recover", "f-" + tag, ""}} {
		retry, err := ClaimCommand("default", c.command, c.key, CommandDigest(map[string]string{c.key[:1]: tag}), "r")
		if err != nil || (retry.Outcome != ClaimAcquired && retry.Outcome != ClaimFailedEarlier) {
			t.Fatalf("retry of %s: %+v %v", c.command, retry, err)
		}
		tx, err := db.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if err := CompleteCommandTx(tx, schema, retry.Key, c.doc, map[string]interface{}{"ok": true}); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	after, err := RecoveryExceptionItems("default", "", StoreAccess{All: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{cancelTitle, saleTitle, failTitle} {
		if recoveryRow(after, title) != nil {
			t.Fatalf("%q still listed after its retry finished", title)
		}
	}
}
