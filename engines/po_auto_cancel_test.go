package engines

import (
	"testing"
	"wholeops_erp/db"
)

// 484.3: a user cancels a PO nothing has been received against, from any open
// status, with a reason; a PO with a live receipt is refused (short-close is
// its way out), and so are a closed or already cancelled one.
func TestCancelPurchaseOrder(t *testing.T) {
	f := newPOLCFixture(t)
	f.base()
	line := map[string]interface{}{"sku": "LC-A", "qty": 10, "rate": 100.0}
	state := func(po string) (string, map[string]interface{}) {
		t.Helper()
		data, status, err := fetchDocData(f.tenantID, "PurchaseOrder", po)
		if err != nil {
			t.Fatalf("read %s: %v", po, err)
		}
		return status, data
	}
	var last *POCancelResult
	cancel := func(po, code, note string) string {
		t.Helper()
		res, err := CancelPurchaseOrder(f.tenantID, po, "buyer1", code, note, "")
		last = res
		return lcCode(err)
	}

	// A reason is required: neither a code nor a note is refused.
	f.insert("CX-DRAFT", "PurchaseOrder", "Draft", map[string]interface{}{"code": "CX-DRAFT", "vendor": "LC-V", "items": `[{"sku":"LC-A","qty":2,"rate":100}]`})
	if got := cancel("CX-DRAFT", "", ""); got != "PURCHA-9365" {
		t.Fatalf("no reason: want PURCHA-9365, got %q", got)
	}
	// A code of another category, or one that does not exist, is refused.
	if got := cancel("CX-DRAFT", "NO-SUCH", ""); got == "" {
		t.Fatal("an unknown reason code was accepted")
	}
	if st, _ := state("CX-DRAFT"); st != "Draft" {
		t.Fatalf("refused cancels left the PO %s", st)
	}

	// Draft, with a reason code: cancelled, and the reason and who are kept.
	var v0 int
	_ = db.DB.QueryRow("SELECT version FROM " + f.schema + ".documents WHERE id = 'CX-DRAFT'").Scan(&v0)
	if got := cancel("CX-DRAFT", "RC-LC", ""); got != "" {
		t.Fatalf("draft: %q", got)
	}
	st, data := state("CX-DRAFT")
	if st != "Cancelled" || str(data, "cancel_reason_code") != "RC-LC" || str(data, "cancel_reason") == "" ||
		str(data, "cancelled_by") != "buyer1" || str(data, "cancelled_from") != "Draft" || str(data, "status") != "Cancelled" {
		t.Fatalf("draft after cancel: %s %v", st, data)
	}
	var v1 int
	_ = db.DB.QueryRow("SELECT version FROM " + f.schema + ".documents WHERE id = 'CX-DRAFT'").Scan(&v1)
	if v1 != v0+1 {
		t.Fatalf("version %d -> %d: an open composer must see the cancel", v0, v1)
	}
	// Twice is refused, and so is a closed PO.
	if got := cancel("CX-DRAFT", "RC-LC", ""); got != "PURCHA-9365" {
		t.Fatalf("cancelled again: want PURCHA-9365, got %q", got)
	}
	f.insert("CX-CLOSED", "PurchaseOrder", "Closed", map[string]interface{}{"code": "CX-CLOSED", "vendor": "LC-V"})
	if got := cancel("CX-CLOSED", "RC-LC", ""); got != "PURCHA-9365" {
		t.Fatalf("closed: want PURCHA-9365, got %q", got)
	}

	// Pending Approval with a typed reason only (codes are optional by
	// default): cancelled, so it leaves the approvals queue.
	f.insert("CX-PEND", "PurchaseOrder", "Pending Approval", map[string]interface{}{"code": "CX-PEND", "vendor": "LC-V"})
	if got := cancel("CX-PEND", "", "vendor shut for the season"); got != "" {
		t.Fatalf("pending: %q", got)
	}
	if st, data := state("CX-PEND"); st != "Cancelled" || str(data, "cancel_reason") != "vendor shut for the season" {
		t.Fatalf("pending after cancel: %s %v", st, data)
	}

	// Part received, the receipt still in its steps: refused - a closed PO
	// would refuse the receipt's last save - and the PO is kept.
	f.po("CX-APP", line)
	f.insert("CX-GRN", "GRN", "Pending", f.grn("CX-GRN", "CX-APP", "LC-A", 4, 4))
	if got := cancel("CX-APP", "RC-LC", ""); got != "PURCHA-9365" {
		t.Fatalf("unfinished receipt: want PURCHA-9365, got %q", got)
	}
	if st, _ := state("CX-APP"); st != "Approved" {
		t.Fatalf("refused cancel left the PO %s", st)
	}
	// A multi-PO receipt that lists it holds it too.
	f.po("CX-MULTI", line)
	multi := f.grn("CX-GRN-M", "CX-OTHER", "LC-A", 1, 1)
	multi["po_ids"] = "CX-OTHER,CX-MULTI"
	f.insert("CX-GRN-M", "GRN", "Draft", multi)
	if got := cancel("CX-MULTI", "RC-LC", ""); got != "PURCHA-9365" {
		t.Fatalf("unfinished multi-PO receipt: want PURCHA-9365, got %q", got)
	}
	// The receipt posted: Cancel closes the 6 still open (the short-close),
	// which takes a listed reason code - a typed reason alone is refused.
	if _, err := db.DB.Exec("UPDATE " + f.schema + ".documents SET status = 'Approved' WHERE id = 'CX-GRN'"); err != nil {
		t.Fatal(err)
	}
	if got := cancel("CX-APP", "", "vendor stopped the design"); got == "" {
		t.Fatal("closing the open rest with a typed reason only was accepted")
	}
	if got := cancel("CX-APP", "RC-LC", "vendor stopped the design"); got != "" {
		t.Fatalf("part received: %q", got)
	}
	if last == nil || last.Status != "Closed" || last.ClosedUnits != 6 {
		t.Fatalf("part received: want Closed with 6 units closed, got %+v", last)
	}
	if st, data := state("CX-APP"); st != "Closed" || data["short_closed"] != true || str(data, "short_close_reason_code") != "RC-LC" {
		t.Fatalf("part received after cancel: %s %v", st, data)
	}
	// Fully received: nothing left to cancel.
	f.po("CX-FULL", map[string]interface{}{"sku": "LC-A", "qty": 5, "rate": 100.0})
	f.post("CX-GRN-F", "CX-FULL", "LC-A", 5)
	if got := cancel("CX-FULL", "RC-LC", ""); got != "PURCHA-9365" {
		t.Fatalf("fully received: want PURCHA-9365, got %q", got)
	}
	if st, _ := state("CX-FULL"); st != "Approved" {
		t.Fatalf("fully received PO became %s", st)
	}
	// Its only receipt cancelled, an Approved PO is cancelled outright.
	f.po("CX-APP2", line)
	f.insert("CX-GRN-2", "GRN", "Cancelled", f.grn("CX-GRN-2", "CX-APP2", "LC-A", 4, 4))
	if got := cancel("CX-APP2", "RC-LC", "ordered twice"); got != "" {
		t.Fatalf("receipt cancelled: %q", got)
	}
	if st, data := state("CX-APP2"); st != "Cancelled" || last.Status != "Cancelled" || str(data, "cancel_reason") != "ordered twice" || str(data, "cancelled_from") != "Approved" {
		t.Fatalf("approved after cancel: %s %v", st, data)
	}

	if got := cancel("CX-NONE", "RC-LC", ""); got != "GLOBAL-0004" {
		t.Fatalf("no such PO: want GLOBAL-0004, got %q", got)
	}
}
