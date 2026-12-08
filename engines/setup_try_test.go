package engines

import (
	"fmt"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// Item 370.10: Try it builds a sample purchase order, goods receipt and sale
// from the client's own masters and runs each through ValidateDocument. It
// waits, naming what to add, while a master or a PO is missing; it reports a
// real setup gap (a store with no state) as Refused; it saves nothing.
func TestTrySampleTransactions(t *testing.T) {
	tenant, schema := healTestTenant(t)
	countDocs := func() int {
		var n int
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents`, schema)).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}
	try := func() map[string]SetupTry {
		t.Helper()
		before := countDocs()
		res, err := TrySampleTransactions(tenant)
		if err != nil {
			t.Fatalf("TrySampleTransactions: %v", err)
		}
		if after := countDocs(); after != before {
			t.Fatalf("Try it saved %d document(s)", after-before)
		}
		out := map[string]SetupTry{}
		for _, r := range res {
			out[r.ID] = r
		}
		if len(out) != 3 || out["po"].Label == "" || out["grn"].Label == "" || out["sale"].Label == "" {
			t.Fatalf("want po, grn and sale, got %+v", res)
		}
		return out
	}

	// Remove whatever provisioning seeded, so the client starts blank.
	if _, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.documents WHERE doctype IN ('Location', 'Vendor', 'Item', 'Customer', 'PurchaseOrder', 'LegalEntity')`, schema)); err != nil {
		t.Fatalf("blank: %v", err)
	}
	r := try()
	if r["po"].State != SetupTryWaiting || r["po"].Doctype != "Location" || r["po"].Detail != "No store yet" {
		t.Errorf("blank client, PO: %+v, want waiting on a store", r["po"])
	}
	if r["grn"].State != SetupTryWaiting || r["grn"].View != "purchase-orders" {
		t.Errorf("blank client, receipt: %+v, want waiting on a purchase order", r["grn"])
	}

	healSeed(t, schema, "LegalEntity", "TRY-ENT", map[string]interface{}{"code": "TRY-ENT", "name": "Try Entity"})
	healSeed(t, schema, "Location", "TRY-LOC", map[string]interface{}{"code": "TRY-LOC", "name": "Try Stateless", "type": "Store", "legal_entity": "TRY-ENT"})
	r = try()
	if r["po"].State != SetupTryWaiting || r["po"].Doctype != "Vendor" || r["po"].Detail != "No vendor yet" {
		t.Errorf("no vendor: %+v", r["po"])
	}

	healSeed(t, schema, "Vendor", "TRY-V", map[string]interface{}{"code": "TRY-V", "name": "Try Vendor", "state": "Maharashtra"})
	healSeed(t, schema, "Item", "TRY-SKU", map[string]interface{}{"code": "TRY-SKU", "name": "Try Tee", "hsn_code": "6109", "gst_rate": 5.0, "tax_treatment": "Taxable"})
	r = try()
	// The only store has no state: the PO check refuses it, naming the store.
	if r["po"].State != SetupTryRefused || r["po"].Code != POStoreNoStateCode || !strings.Contains(r["po"].Detail, "Try Stateless") {
		t.Errorf("a store with no state: %+v, want refused with %s", r["po"], POStoreNoStateCode)
	}

	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || '{"state": "Karnataka"}'::jsonb WHERE id = 'TRY-LOC'`, schema)); err != nil {
		t.Fatalf("give the store a state: %v", err)
	}
	r = try()
	if r["po"].State != SetupTryOK {
		t.Errorf("store with a state, a vendor and an item: PO %+v, want ok", r["po"])
	}
	if r["sale"].State != SetupTryOK {
		t.Errorf("sale: %+v, want ok", r["sale"])
	}

	// A saved PO: the receipt is tried against it.
	healSeed(t, schema, "PurchaseOrder", "TRY-PO-1", map[string]interface{}{"code": "TRY-PO-1", "po_number": "TRY-PO-1", "vendor": "TRY-V",
		"vendor_id": "TRY-V", "location": "TRY-LOC", "target_warehouse": "TRY-LOC", "items": `[{"sku":"TRY-SKU","qty":2,"rate":100}]`,
		"total_amount": 200, "status": "Approved"})
	if r = try(); r["grn"].State != SetupTryOK {
		t.Errorf("receipt against a saved PO: %+v, want ok", r["grn"])
	}

	// The newest open PO names a vendor that is gone: the receipt is refused
	// and the message says which PO (found on the local data, ask 449).
	healSeed(t, schema, "PurchaseOrder", "TRY-PO-2", map[string]interface{}{"code": "TRY-PO-2", "po_number": "TRY-PO-2", "vendor": "TRY-GONE",
		"vendor_id": "TRY-GONE", "location": "TRY-LOC", "target_warehouse": "TRY-LOC", "items": `[{"sku":"TRY-SKU","qty":1,"rate":100}]`,
		"total_amount": 100, "status": "Approved"})
	if r = try(); r["grn"].State != SetupTryRefused || !strings.HasPrefix(r["grn"].Detail, "Against TRY-PO-2: ") || !strings.Contains(r["grn"].Detail, "TRY-GONE") {
		t.Errorf("receipt against a PO whose vendor is gone: %+v", r["grn"])
	}
}
