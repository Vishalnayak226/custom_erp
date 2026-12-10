package engines

import (
	"testing"

	"wholeops_erp/db"
)

// 495.28: a box split off at pack leaves on its task's one booking (47.11.8b).
// Its label waits for its bill, and at handover it is shipped and billed with
// the task. Before the fix only the booked box was: the split box stayed
// Invoiced with its OMS bill Issued and no posted invoice, while the whole
// task's stock left.
func TestSplitBoxShipsAndBillsWithItsTask(t *testing.T) {
	schema := spFixture(t)
	const courier = "T495-SPLIT-COURIER"
	pkg, err := CreateShippingPackageFromTask("default", spTask, "tester")
	if err != nil {
		t.Fatal(err)
	}
	box2, err := SplitShippingPackage("default", pkg, []ShippingPackageLine{{SKU: spSKU, Qty: 3}}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := GenerateOMSBillForPackage("default", pkg, "tester", PackInvoiceOptions{}); err != nil {
		t.Fatal(err)
	}
	// Book does not name a box: the booking takes the task's first.
	bk, err := CreateLogisticsBooking("default", spOrder, spTask, courier, "", "560001", 40)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateShippingLabel("default", bk); err == nil {
		t.Fatal("the label printed while the split box had no bill")
	}
	if _, _, err := GenerateOMSBillForPackage("default", box2, "tester", PackInvoiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateShippingLabel("default", bk); err != nil {
		t.Fatalf("label once both boxes are billed: %v", err)
	}
	m, n, err := GenerateManifest("default", courier, spLocation)
	if err != nil || n != 1 {
		t.Fatalf("manifest: %d %v", n, err)
	}
	t.Cleanup(func() {
		db.DB.Exec(`DELETE FROM `+schema+`.gl_postings WHERE document_id IN (SELECT id FROM `+schema+`.documents WHERE doctype = 'SalesInvoice' AND data->>'sales_order_id' = $1) OR document_id = $2`, spOrder, spTask)
		db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE id = $1 OR (doctype = 'SalesInvoice' AND data->>'sales_order_id' = $2)`, m, spOrder)
	})
	if err := HandoverManifest("default", m, "tester"); err != nil {
		t.Fatal(err)
	}

	var total float64
	for _, id := range []string{pkg, box2} {
		p, err := loadShippingPackage(schema, id)
		if err != nil || p.Status != "Shipped" {
			t.Fatalf("box %s after handover: %+v %v, want Shipped", id, p, err)
		}
		var billStatus string
		db.DB.QueryRow(`SELECT status FROM `+schema+`.documents WHERE id = $1`, p.OMSBillID).Scan(&billStatus)
		if billStatus != OMSBillBilled {
			t.Errorf("box %s's OMS bill is %q, want %s", id, billStatus, OMSBillBilled)
		}
	}
	var invoices int
	db.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM((data->>'total_amount')::numeric), 0) FROM `+schema+`.documents
		WHERE doctype = 'SalesInvoice' AND data->>'sales_order_id' = $1 AND deleted_at IS NULL`, spOrder).Scan(&invoices, &total)
	// 8 x 100 + 2 x 50: both boxes, once each.
	if invoices != 2 || total != 900 {
		t.Errorf("posted bills: %d totalling %v, want 2 totalling 900", invoices, total)
	}
}
