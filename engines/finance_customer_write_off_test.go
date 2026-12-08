package engines

import (
	"testing"

	"wholeops_erp/db"
)

// Item 340.19: a write-off is refused without a reason, twice, or on an
// invoice with nothing open; it waits for HR/Admin one at a time; approval
// posts Dr 5275 / Cr 1300 for what is open then, never more than was asked,
// once, and records it in the invoice's payment history; rejection posts
// nothing.
func TestCustomerWriteOffNeedsApprovalAndPostsBadDebt(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const pfx = "T34019-"
	cleanup := func() {
		for _, q := range []string{
			"DELETE FROM " + schema + ".approval_log WHERE doctype = 'CustomerWriteOff' AND document_id IN (SELECT id FROM " + schema + ".documents WHERE doctype = 'CustomerWriteOff' AND data->>'sales_invoice_id' LIKE 'T34019-%')",
			"DELETE FROM " + schema + ".documents WHERE doctype = 'CustomerWriteOff' AND data->>'sales_invoice_id' LIKE 'T34019-%'",
			"DELETE FROM " + schema + ".gl_postings WHERE document_id LIKE 'T34019-%'",
			"DELETE FROM " + schema + ".documents WHERE id LIKE 'T34019-%'",
		} {
			db.DB.Exec(q)
		}
	}
	cleanup()
	defer cleanup()
	adminID := testUserID(t, schema, "admin")

	newPostedInvoice := func(id string, total float64) {
		t.Helper()
		t5510Doc(t, schema, id, "SalesInvoice", "Draft", map[string]interface{}{"code": id, "invoice_number": id, "customer": "T34019 Customer", "total_amount": total})
		if _, err := PostSalesInvoice(tenantID, id, "system"); err != nil {
			t.Fatalf("post %s: %v", id, err)
		}
	}

	inv := pfx + "SI1"
	newPostedInvoice(inv, 1000)
	if _, err := SettleSalesInvoiceAmount(tenantID, inv, "system", 400, "R1"); err != nil {
		t.Fatalf("part-receipt: %v", err)
	}

	if _, err := RaiseCustomerWriteOff(tenantID, inv, "system", "system", "  "); validationCode(err) != "FIN-1741" {
		t.Fatalf("no reason: want FIN-1741, got %v", err)
	}
	raised, err := RaiseCustomerWriteOff(tenantID, inv, "system", "system", "Customer closed shop")
	if err != nil || raised.Status != "Pending Approval" {
		t.Fatalf("raise: %+v %v", raised, err)
	}
	woID := raised.ID
	var woStatus string
	db.DB.QueryRow("SELECT status FROM "+schema+".documents WHERE doctype = 'CustomerWriteOff' AND id = $1", woID).Scan(&woStatus)
	if woStatus != "Pending Approval" {
		t.Fatalf("write-off is %q, want Pending Approval", woStatus)
	}
	if t5510Net(t, schema, AccountBadDebts, inv) != 0 {
		t.Fatalf("posted before approval")
	}
	if _, err := RaiseCustomerWriteOff(tenantID, inv, "system", "system", "again"); validationCode(err) != "FIN-1741" {
		t.Fatalf("second request: want FIN-1741, got %v", err)
	}
	if !approvalIndividualOnly[CustomerWriteOffDoctype] {
		t.Fatalf("CustomerWriteOff must be decided one at a time")
	}

	// Another 100 arrives while the write-off waits: approval writes off the
	// 500 still open, not the 600 that was asked.
	if _, err := SettleSalesInvoiceAmount(tenantID, inv, "system", 100, "R2"); err != nil {
		t.Fatalf("second receipt: %v", err)
	}
	if err := DecideApproval(tenantID, CustomerWriteOffDoctype, woID, adminID, RoleSuperAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got := t5510Net(t, schema, AccountBadDebts, inv); got != 50000 {
		t.Fatalf("5275 debit %d paise, want 50000", got)
	}
	if got := t5510Net(t, schema, "1300", inv); got != 0 {
		t.Fatalf("1300 on the invoice nets %d paise, want 0", got)
	}
	status, data := t5510Data(t, schema, inv)
	if status != "Paid" || !near(data["outstanding_amount"].(float64), 0) || !near(data["written_off_amount"].(float64), 500) || !near(data["settled_amount"].(float64), 1000) {
		t.Fatalf("invoice after the write-off: %s %v", status, data)
	}
	entries, _ := readSettlementEntries(data, "settlements")
	if len(entries) != 3 || entries[2].Kind != settlementKindWriteOff || entries[2].Reference != woID || entries[2].By != adminID {
		t.Fatalf("payment history: %+v", entries)
	}
	// Applying again posts nothing.
	if err := ApplyApprovedCustomerWriteOff(tenantID, woID, adminID); err != nil {
		t.Fatalf("re-apply: %v", err)
	}
	if got := t5510Net(t, schema, AccountBadDebts, inv); got != 50000 {
		t.Fatalf("re-apply posted again: %d", got)
	}
	if _, err := RaiseCustomerWriteOff(tenantID, inv, "system", "system", "nothing left"); validationCode(err) != "FIN-1741" {
		t.Fatalf("paid invoice: want FIN-1741, got %v", err)
	}

	// A rejected write-off posts nothing and leaves the invoice open.
	inv2 := pfx + "SI2"
	newPostedInvoice(inv2, 250)
	wo2, err := RaiseCustomerWriteOff(tenantID, inv2, "system", "system", "disputed")
	if err != nil {
		t.Fatalf("raise 2: %v", err)
	}
	if err := DecideApproval(tenantID, CustomerWriteOffDoctype, wo2.ID, adminID, RoleSuperAdmin, "", "Rejected", "chase them"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	status, data = t5510Data(t, schema, inv2)
	if status != "Approved" || t5510Net(t, schema, AccountBadDebts, inv2) != 0 || data["written_off_amount"] != nil {
		t.Fatalf("after rejection: %s %v", status, data)
	}
	// An approved write-off that did not post (the hook failed) does not block
	// the invoice: asking again posts that one instead of raising another.
	stuck := pfx + "CWO3"
	t5510Doc(t, schema, stuck, CustomerWriteOffDoctype, "Approved", map[string]interface{}{"sales_invoice_id": inv2, "amount": 250, "reason": "gone"})
	again, err := RaiseCustomerWriteOff(tenantID, inv2, "system", "system", "really gone")
	if err != nil || again.ID != stuck || again.Status != "Written off" {
		t.Fatalf("retry of a stuck approval: %+v %v", again, err)
	}
	if got := t5510Net(t, schema, AccountBadDebts, inv2); got != 25000 {
		t.Fatalf("stuck approval posted %d paise, want 25000", got)
	}
}
