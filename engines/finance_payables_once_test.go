package engines

// Ask 495.5 and 495.8 (roadmap 482.2): a debit note posts once, and
// part-payments of one vendor bill never pay past its total, when they arrive
// at once.

import (
	"fmt"
	"testing"
	"wholeops_erp/db"
)

func TestDebitNotePostsOnceWhenPostsRace(t *testing.T) {
	e := fiNewEnv(t)
	id := "DN-" + e.marker
	e.doc("DebitNote", id, "Draft", fmt.Sprintf(`{"code":%q,"amount":500,"status":"Draft","vendor_id":"FIV-%s"}`, id, e.marker))
	errs := race495(4, func(int) error { _, err := PostDebitNote("default", id, "fi"); return err })
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("%d of 4 posts at once succeeded, want 1 (errors: %v)", ok, errs)
	}
	var lines int
	var payable int64
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*), COALESCE(SUM(debit) FILTER (WHERE account_code = '2100'), 0) FROM %s.gl_postings WHERE document_type = 'DebitNote' AND document_id = $1`, e.schema), id).Scan(&lines, &payable)
	if lines != 2 || payable != 50000 {
		t.Fatalf("GL after 4 posts at once: %d lines, payable debited %d paise; want 2 and 50000", lines, payable)
	}
	if s := e.docStatus("DebitNote", id); s != "Posted" {
		t.Fatalf("debit note status %q, want Posted", s)
	}
}

func TestVendorPartPaymentsNeverPayPastTheBill(t *testing.T) {
	e := fiNewEnv(t)
	id := "VI-" + e.marker
	e.doc("VendorInvoice", id, "Matched", fmt.Sprintf(`{"code":%q,"invoice_amount":1000,"status":"Matched","vendor_id":"FIV-%s"}`, id, e.marker))
	// Two payments of 600 against a bill of 1000, at once: one is refused.
	errs := race495(2, func(i int) error {
		_, err := PayVendorInvoiceAmount("default", id, "fi", 600, fmt.Sprintf("UTR-%s-%d", e.marker, i))
		return err
	})
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("%d of 2 part-payments of 600 against 1000 went through, want 1 (errors: %v)", ok, errs)
	}
	var paid int64
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(debit - credit) FILTER (WHERE account_code = '2100'), 0) FROM %s.gl_postings WHERE document_type = 'VendorInvoice' AND document_id = $1`, e.schema), id).Scan(&paid)
	if paid != 60000 {
		t.Fatalf("payable debited %d paise, want 60000 (one payment of 600)", paid)
	}
	// The 400 left can still be paid, and then nothing more.
	if _, err := PayVendorInvoiceAmount("default", id, "fi", 400, "UTR-"+e.marker+"-rest"); err != nil {
		t.Fatalf("paying the 400 left: %v", err)
	}
	if _, err := PayVendorInvoiceAmount("default", id, "fi", 1, "UTR-"+e.marker+"-over"); err == nil {
		t.Fatal("a payment past the bill was accepted")
	}
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(debit - credit) FILTER (WHERE account_code = '2100'), 0) FROM %s.gl_postings WHERE document_type = 'VendorInvoice' AND document_id = $1`, e.schema), id).Scan(&paid)
	if paid != 100000 {
		t.Fatalf("payable debited %d paise after paying in full, want 100000", paid)
	}
}
