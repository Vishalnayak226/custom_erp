package engines

import (
	"context"
	"fmt"
	"testing"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Ask 467: the Stock Ledger (R3078) opens on one product - a barcode (the
// item's own or one in the barcode register), a combination, or a design with
// every combination of it - and names each line's transaction, with the
// item's barcode and design beside it.
func TestStockLedgerFollowsOneProductByBarcodeCombinationOrDesign(t *testing.T) {
	spInitDB()
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	ids := []string{"T467-FAM", "T467-A", "T467-B", "T467-OTHER", "T467-REG",
		"T467-L1", "T467-L2", "T467-L3", "T467-L4", "T467-L5"}
	clean := func() { db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = ANY($1)", pq.Array(ids)) }
	clean()
	t.Cleanup(clean)
	ins := func(id, doctype, data string) {
		t.Helper()
		if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3::jsonb, 'Active', 'system')`, schema), id, doctype, data); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	// The design is named on the items by its record id; people know it by its code.
	ins("T467-FAM", "ProductFamily", `{"code": "D467", "name": "Test design 467"}`)
	ins("T467-A", "Item", `{"code": "T467-A", "barcode": "46700001", "family": "T467-FAM"}`)
	ins("T467-B", "Item", `{"code": "T467-B", "barcode": "46700002", "family": "T467-FAM"}`)
	ins("T467-OTHER", "Item", `{"code": "T467-OTHER", "barcode": "46700009"}`)
	ins("T467-REG", "ItemBarcode", `{"code": "2467000000017", "item": "T467-B", "kind": "Additional", "status": "Active"}`)
	line := func(id, sku string, qty int, voucher string, at string) {
		ins(id, "StockLedgerEntry", fmt.Sprintf(`{"item_id": %q, "warehouse_id": "T467-STORE", "qty": %d, "voucher_type": %q, "voucher_id": "V-%s"}`, sku, qty, voucher, id))
		db.DB.Exec("UPDATE "+schema+".documents SET created_at = $2::timestamptz WHERE id = $1", id, at)
	}
	line("T467-L1", "T467-A", 5, "GRN", "2026-01-02T10:00:00Z")
	line("T467-L2", "T467-A", -2, "TransferOrder", "2026-02-02T10:00:00Z")
	line("T467-L3", "T467-B", 3, "GRN", "2026-03-02T10:00:00Z")
	line("T467-L4", "T467-B", -1, "StockAdjustment", "2026-04-02T10:00:00Z")
	line("T467-L5", "T467-OTHER", 7, "GRN", "2026-05-02T10:00:00Z")

	run := func(product string) []map[string]interface{} {
		t.Helper()
		_, rows, _, err := RunReportContext(context.Background(), tenantID, "stock-ledger", RoleSuperAdmin, "u1", map[string]string{"sku": product, "location_code": "T467-STORE"})
		if err != nil {
			t.Fatalf("%s: %v", product, err)
		}
		return rows
	}
	vouchers := func(rows []map[string]interface{}) string {
		out := ""
		for _, r := range rows {
			out += fmt.Sprintf("%v ", r["voucher_id"])
		}
		return out
	}
	for _, c := range []struct{ product, want string }{
		{"46700001", "V-T467-L1 V-T467-L2 "},                     // the item's own barcode
		{"2467000000017", "V-T467-L3 V-T467-L4 "},                // a barcode in the register
		{"T467-A", "V-T467-L1 V-T467-L2 "},                       // a combination
		{"D467", "V-T467-L1 V-T467-L2 V-T467-L3 V-T467-L4 "},     // a design by its code
		{"T467-FAM", "V-T467-L1 V-T467-L2 V-T467-L3 V-T467-L4 "}, // a design by its record id
		{"T467-OTHER", "V-T467-L5 "},                             // nothing of the design
		{"NO-SUCH-467", ""},                                      // no product: no lines
	} {
		if got := vouchers(run(c.product)); got != c.want {
			t.Errorf("product %s: lines %q, want %q (oldest first)", c.product, got, c.want)
		}
	}

	rows := run("D467")
	if len(rows) != 4 {
		t.Fatalf("design D467: %d lines, want 4", len(rows))
	}
	want := []struct{ txn, barcode string }{{"Goods Receipt", "46700001"}, {"Transfer Out", "46700001"}, {"Goods Receipt", "46700002"}, {"Stock Adjustment", "46700002"}}
	for i, w := range want {
		r := rows[i]
		if r["txn_name"] != w.txn || r["barcode"] != w.barcode || r["design"] != "D467" {
			t.Errorf("line %d: transaction %v, barcode %v, design %v; want %s, %s, D467", i+1, r["txn_name"], r["barcode"], r["design"], w.txn, w.barcode)
		}
	}
	// Each combination keeps its own balance at the store.
	if b := numFromInterface(rows[1]["running_balance"]); b != 3 {
		t.Errorf("T467-A after the transfer: balance %v, want 3", b)
	}
	if b := numFromInterface(rows[3]["running_balance"]); b != 2 {
		t.Errorf("T467-B after the adjustment: balance %v, want 2", b)
	}
}
