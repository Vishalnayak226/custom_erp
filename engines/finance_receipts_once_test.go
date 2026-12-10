package engines

// Ask 495.2 and 495.18 (roadmap 482.2): a sales invoice posts once, and a
// customer receipt settles it once, when the same command arrives several
// times at once.

import (
	"fmt"
	"sync"
	"testing"
	"wholeops_erp/db"
)

// race runs f n times at once and returns each call's error.
func race495(n int, f func(i int) error) []error {
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errs[i] = f(i)
		}(i)
	}
	close(start)
	wg.Wait()
	return errs
}

func TestSalesInvoicePostsOnceWhenPostsRace(t *testing.T) {
	tenantID, schema, insert := stage140Tenant(t)
	insert("C495SI", "Customer", "Active", "system", map[string]interface{}{"code": "C495SI", "name": "Race Customer"})
	insert("SI-495A", "SalesInvoice", "Draft", "system", map[string]interface{}{"customer": "C495SI", "location": "S140", "total_amount": 1000.0, "invoice_number": "INV-SI-495A"})

	errs := race495(4, func(int) error { _, err := PostSalesInvoice(tenantID, "SI-495A", "acct1"); return err })
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok == 0 {
		t.Fatalf("no concurrent post succeeded: %v", errs)
	}
	var keys, receivable int64
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(DISTINCT idempotency_key), COALESCE(SUM(debit - credit) FILTER (WHERE account_code = '1300'), 0) FROM %s.gl_postings WHERE document_type = 'SalesInvoice' AND document_id = 'SI-495A'`, schema)).Scan(&keys, &receivable)
	if keys != 1 || receivable != 100000 {
		t.Fatalf("after %d posts at once: %d posting keys, receivable %d paise; want 1 and 100000", len(errs), keys, receivable)
	}
	// A later post moves nothing.
	_, _ = PostSalesInvoice(tenantID, "SI-495A", "acct1")
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(debit - credit) FILTER (WHERE account_code = '1300'), 0) FROM %s.gl_postings WHERE document_type = 'SalesInvoice' AND document_id = 'SI-495A'`, schema)).Scan(&receivable)
	if receivable != 100000 {
		t.Fatalf("a later post moved receivable to %d paise", receivable)
	}
}

func TestCustomerReceiptSettlesOnceWhenSentAtOnce(t *testing.T) {
	tenantID, schema, insert := stage140Tenant(t)
	insert("C495R", "Customer", "Active", "system", map[string]interface{}{"code": "C495R", "name": "Receipt Customer"})
	for _, id := range []string{"SI-495R1", "SI-495R2"} {
		insert(id, "SalesInvoice", "Draft", "system", map[string]interface{}{"customer": "C495R", "location": "S140", "total_amount": 1000.0, "invoice_number": "INV-" + id})
		if _, err := PostSalesInvoice(tenantID, id, "acct1"); err != nil {
			t.Fatalf("post %s: %v", id, err)
		}
	}
	settled := func(id string) (paid, outstanding float64) {
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE((data->>'settled_amount')::numeric, 0), COALESCE((data->>'outstanding_amount')::numeric, 0) FROM %s.documents WHERE doctype = 'SalesInvoice' AND id = $1`, schema), id).Scan(&paid, &outstanding)
		return
	}
	receipts := func(where string, args ...interface{}) int {
		var n int
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE doctype = 'CustomerReceipt' AND %s`, schema, where), args...).Scan(&n)
		return n
	}

	// One part-payment of 400, sent four times at once with one key: one
	// receipt, the invoice settled 400 once.
	numbers := make([]string, 4)
	errs := race495(4, func(i int) error {
		r, err := RecordCustomerReceipt(tenantID, "acct1", CustomerReceiptInput{Customer: "C495R", Location: "S140", Mode: "Cash", Amount: 400,
			Invoices: []ReceiptLine{{Ref: "SI-495R1", Amount: 400}}, IdempotencyKey: "T495-RCPT-1"})
		if r != nil {
			numbers[i] = r.Number
		}
		return err
	})
	for i, err := range errs {
		if err != nil {
			t.Fatalf("send %d: %v", i+1, err)
		}
		if numbers[i] != numbers[0] {
			t.Fatalf("sends returned receipts %s and %s, want one", numbers[0], numbers[i])
		}
	}
	if n := receipts(`data->>'idempotency_key' = $1`, "T495-RCPT-1"); n != 1 {
		t.Fatalf("%d receipts for one key sent four times at once, want 1", n)
	}
	if paid, out := settled("SI-495R1"); paid != 400 || out != 600 {
		t.Fatalf("SI-495R1 settled %v, outstanding %v; want 400 and 600", paid, out)
	}

	// Two different full payments of the second invoice at once: it is
	// never settled past its total.
	errs = race495(2, func(i int) error {
		_, err := RecordCustomerReceipt(tenantID, "acct1", CustomerReceiptInput{Customer: "C495R", Location: "S140", Mode: "Cash", Amount: 1000,
			Invoices: []ReceiptLine{{Ref: "SI-495R2", Amount: 1000}}, IdempotencyKey: fmt.Sprintf("T495-RCPT-2-%d", i)})
		return err
	})
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok == 0 {
		t.Fatalf("neither full payment went through: %v", errs)
	}
	if paid, out := settled("SI-495R2"); paid != 1000 || out != 0 {
		t.Fatalf("SI-495R2 settled %v, outstanding %v after two full payments at once; want 1000 and 0", paid, out)
	}
}
