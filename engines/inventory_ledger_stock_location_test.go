package engines

import (
	"encoding/json"
	"testing"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Ask 459.3 / 459.4: a stock ledger line says where in its store the stock
// went - by the condition it names, else by its transaction's rule where the
// store uses that location, else Main - and lines written before carry none
// until the heal gives them one by the same rule.
func TestStockLedgerLineSaysWhichLocation(t *testing.T) {
	spInitDB()
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const store, other = "TEST-4593-STORE", "TEST-4593-OTHER"
	restore := func() {
		db.DB.Exec("DELETE FROM "+schema+".store_stock_locations WHERE location_code = ANY($1)", pq.Array([]string{store, other}))
		db.DB.Exec("UPDATE " + schema + ".stock_location_defaults SET to_location = 'MAIN' WHERE txn_type = 'Goods Receipt'")
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype = 'StockLedgerEntry' AND data->>'warehouse_id' = ANY($1)", pq.Array([]string{store, other}))
	}
	restore()
	t.Cleanup(restore)
	for _, code := range []string{"MAIN", "INWARD", "QCHOLD", "DAMAGE"} {
		if _, err := db.DB.Exec("INSERT INTO "+schema+".store_stock_locations (location_code, stock_location) VALUES ($1, $2)", store, code); err != nil {
			t.Fatalf("store locations: %v", err)
		}
	}
	if _, err := db.DB.Exec("INSERT INTO "+schema+".store_stock_locations (location_code, stock_location) VALUES ($1, 'MAIN')", other); err != nil {
		t.Fatalf("other store: %v", err)
	}
	if _, err := db.DB.Exec("UPDATE " + schema + ".stock_location_defaults SET to_location = 'INWARD' WHERE txn_type = 'Goods Receipt'"); err != nil {
		t.Fatalf("default: %v", err)
	}

	for _, c := range []struct {
		name string
		e    StockLedgerEntry
		want string
	}{
		{"receipt lands where Goods Receipt says", StockLedgerEntry{WarehouseID: store, Qty: 5, VoucherType: "GRN", VoucherID: "T4593-G1"}, "INWARD"},
		{"a store without Inward keeps it in Main", StockLedgerEntry{WarehouseID: other, Qty: 5, VoucherType: "GRN", VoucherID: "T4593-G2"}, "MAIN"},
		{"a rejected line names its pool", StockLedgerEntry{WarehouseID: store, Qty: 2, VoucherType: "GRN", VoucherID: "T4593-G3", ToStatus: "QC-Hold"}, "QCHOLD"},
		{"damage on receipt", StockLedgerEntry{WarehouseID: store, Qty: 1, VoucherType: "TransferOrder", VoucherID: "T4593-T1", ToStatus: "Damaged", FromStatus: "In Transit"}, "DAMAGE"},
		{"a dispatch leaves Main", StockLedgerEntry{WarehouseID: store, Qty: -3, VoucherType: "TransferOrder", VoucherID: "T4593-T2", ToStatus: "In Transit"}, "MAIN"},
		{"an adjustment is Main", StockLedgerEntry{WarehouseID: store, Qty: 4, VoucherType: "StockAdjustment", VoucherID: "T4593-A1"}, "MAIN"},
		{"a bin move moves nothing in the store", StockLedgerEntry{WarehouseID: store, Qty: 0, VoucherType: "Putaway", VoucherID: "T4593-P1"}, ""},
		{"stock with a party is not a place", StockLedgerEntry{WarehouseID: store, Qty: -1, VoucherType: "ChallanWriteOff", VoucherID: "T4593-C1", FromStatus: "With party"}, ""},
	} {
		if got := ledgerStockLocation(db.DB, schema, c.e); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	// A new line carries it; Stock Ledger shows Store and Location apart.
	if err := WriteStockLedgerEntry(tenantID, StockLedgerEntry{ItemID: "T4593-SKU", WarehouseID: store, Qty: 5, VoucherType: "GRN", VoucherID: "T4593-G4"}); err != nil {
		t.Fatalf("write: %v", err)
	}
	rows, err := GetStockLedgerReport(tenantID, "T4593-SKU", store, "", "", "")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ledger report: %v, %d rows", err, len(rows))
	}
	if rows[0]["warehouse_id"] != store || rows[0]["stock_location"] != stockLocationName(stockLocationNames(schema), "INWARD") {
		t.Errorf("ledger row store %v location %v, want %s and Inward's name", rows[0]["warehouse_id"], rows[0]["stock_location"], store)
	}

	// Older lines: none of the key; the heal fills them in its transaction.
	old := map[string]map[string]interface{}{
		"T4593-OLD1": {"item_id": "T4593-SKU", "warehouse_id": store, "qty": 2, "voucher_type": "GRN", "voucher_id": "T4593-G5"},
		"T4593-OLD2": {"item_id": "T4593-SKU", "warehouse_id": store, "qty": 0, "voucher_type": "Putaway", "voucher_id": "T4593-P2"},
	}
	for id, d := range old {
		raw, _ := json.Marshal(d)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'StockLedgerEntry', $2, 'Active', 'system')", id, raw); err != nil {
			t.Fatalf("old line: %v", err)
		}
	}
	h := ledgerLocationHeal()
	if n, err := h.count(db.DB, schema); err != nil || n < 2 {
		t.Fatalf("heal count %d, %v: want the two old lines at least", n, err)
	}
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback() // the shared test database keeps its other old lines as they are
	if err := SetAuditActorTx(tx, "tester"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.apply(tx, schema, nil); err != nil {
		t.Fatalf("apply: %v", err)
	}
	for id, want := range map[string]string{"T4593-OLD1": "INWARD", "T4593-OLD2": ""} {
		var got *string
		var by string
		if err := tx.QueryRow("SELECT data->>'stock_location', COALESCE(updated_by, '') FROM "+schema+".documents WHERE id = $1", id).Scan(&got, &by); err != nil || got == nil || *got != want {
			t.Errorf("%s healed to %v (%v), want %q", id, got, err, want)
		}
		if by != "tester" {
			t.Errorf("%s updated_by %q, want the person who ran the heal", id, by)
		}
	}
	var left int
	if err := tx.QueryRow("SELECT COUNT(*) FROM " + schema + ".documents WHERE " + ledgerHealWhere).Scan(&left); err != nil || left != 0 {
		t.Errorf("after the heal %d lines still without a location (%v)", left, err)
	}
}
