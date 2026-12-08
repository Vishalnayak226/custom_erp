package engines

import (
	"encoding/json"
	"testing"
	"wholeops_erp/db"
)

// 483.10: the order-to-cash list finds a mismatch past its old bounds, does
// not call a real order missing, and never looks clean when it stopped early.
// It used to read at most 5000 documents of each type and an unordered 10000
// orders, and say nothing about what it left out.
func TestOrderToCashReadsPastOldBounds(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	// 10001 orders written before the real one, and 5001 matched invoices on
	// them whose ids sort before the real invoice. Nothing about them differs.
	exec(`INSERT INTO ` + schema + `.documents (id, doctype, data, status, created_by)
		SELECT 'SO-FILL-' || lpad(g::text, 6, '0'), 'SalesOrder', '{"customer":"FILL"}'::jsonb, 'Confirmed', 'system' FROM generate_series(1, 10001) g`)
	exec(`INSERT INTO ` + schema + `.documents (id, doctype, data, status, created_by)
		SELECT 'SI-A-' || lpad(g::text, 6, '0'), 'SalesInvoice',
		       jsonb_build_object('sales_order_id', 'SO-FILL-' || lpad(g::text, 6, '0'), 'items', '[]', 'total_amount', 0, 'customer', 'FILL'), 'Approved', 'system'
		FROM generate_series(1, 5001) g`)
	insert := func(id, doctype, status string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		exec(`INSERT INTO `+schema+`.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')`, id, doctype, raw, status)
	}
	lines := `[{"sku":"SKU-1","qty":2}]`
	insert("SO-REAL", "SalesOrder", "Confirmed", map[string]interface{}{"customer": "C9"})
	insert("SP-REAL", "ShippingPackage", "Shipped", map[string]interface{}{"order_id": "SO-REAL", "items": `[{"sku":"SKU-1","qty":5}]`})
	insert("SI-Z-REAL", "SalesInvoice", "Approved", map[string]interface{}{"sales_order_id": "SO-REAL", "items": lines, "total_amount": 200.0, "customer": "C9"})

	rows, err := OrderToCashMismatches(tenantID, false)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, r := range rows {
		switch {
		case r.Kind == "Shipped not invoiced" && r.Ref == "SO-REAL":
			found = true
			if r.ShippedQty != 5 || r.InvoicedQty != 2 {
				t.Fatalf("SO-REAL: shipped %v invoiced %v, want 5 and 2", r.ShippedQty, r.InvoicedQty)
			}
		case r.Kind == "Invoice without order":
			t.Fatalf("invoice %s reported without an order; its order %s exists", r.Ref, r.Order)
		case r.Kind == "Reconciliation incomplete":
			t.Fatalf("the list says %s was not read to the end", r.Ref)
		}
	}
	if !found {
		t.Fatalf("the shipped-not-invoiced mismatch past the old 5000 bound is missing (%d rows)", len(rows))
	}

	// A ceiling below the invoices: the list says so, and stays not clean
	// even after someone dismisses that row.
	defer func(old int) { reconcileCeiling = old }(reconcileCeiling)
	reconcileCeiling = 1500
	rows, err = OrderToCashMismatches(tenantID, false)
	if err != nil {
		t.Fatal(err)
	}
	incomplete := ""
	for _, r := range rows {
		if r.Kind == "Reconciliation incomplete" {
			incomplete = r.Ref
		}
	}
	if incomplete != "SalesInvoice" {
		t.Fatalf("a scan stopped at the ceiling: incomplete row %q, want SalesInvoice", incomplete)
	}
	if err := SetReconciliationException(tenantID, "Reconciliation incomplete", "SalesInvoice", "Dismissed", "looked at it", "", "tester"); err != nil {
		t.Fatalf("dismiss: %v", err)
	}
	rows, _ = OrderToCashMismatches(tenantID, false)
	still := false
	for _, r := range rows {
		still = still || r.Kind == "Reconciliation incomplete"
	}
	if !still {
		t.Fatal("dismissing the incomplete row made an unfinished list look clean")
	}
}
