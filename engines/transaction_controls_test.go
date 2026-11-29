package engines

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"custom_erp/db"
)

// 250.2: the daily reconciliation run flags stock that drifts from its ledger
// and bins that claim more than their store holds; stock not yet in a bin is
// not flagged.
func TestReconciliationFlagsStockDrift(t *testing.T) {
	tenantID, schema, _ := stage140Tenant(t)
	const loc, sku = "WH2502", "TEE2502"
	registered := map[string]bool{}
	for _, c := range reconciliationChecks {
		registered[c.id] = true
	}
	if !registered["stock-ledger"] || !registered["bin-stock"] {
		t.Fatalf("the daily run does not include both stock checks: %v", registered)
	}
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(strings.ReplaceAll(q, "{s}", schema), args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	tied := func(name string, check func(string) (bool, float64, string, error)) (bool, string) {
		t.Helper()
		ok, _, detail, err := check(schema)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return ok, detail
	}

	// Stock posted with its ledger line, part of it in a bin: both checks tie.
	if _, err := PostInventoryLedgerWithVoucher(tenantID, loc, []interface{}{map[string]interface{}{"sku": sku, "qty": 5.0}}, false, "Test", "T250-2", "tester"); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO {s}.bin_stock (bin_code, sku, location_code, qty) VALUES ('BIN-2502', $1, $2, 3)`, sku, loc)
	if ok, detail := tied("stock-ledger", checkStockLedger); !ok {
		t.Fatalf("stock posted with its ledger line is flagged: %s", detail)
	}
	if ok, detail := tied("bin-stock", checkBinStock); !ok {
		t.Fatalf("2 units not yet in a bin are flagged: %s", detail)
	}

	// On-hand changed with no ledger line.
	exec(`UPDATE {s}.inventory_availability SET on_hand = on_hand + 3, available = available + 3 WHERE sku = $1 AND location_code = $2`, sku, loc)
	if ok, detail := tied("stock-ledger", checkStockLedger); ok || !strings.Contains(detail, sku+"@"+loc) {
		t.Fatalf("on-hand off its ledger: tied=%v detail=%q, want flagged naming %s@%s", ok, detail, sku, loc)
	}

	// Bins claiming more than the store holds (8 on hand, 9 in bins).
	exec(`UPDATE {s}.bin_stock SET qty = 9 WHERE bin_code = 'BIN-2502' AND sku = $1`, sku)
	if ok, detail := tied("bin-stock", checkBinStock); ok || !strings.Contains(detail, sku+"@"+loc) {
		t.Fatalf("bins over their store: tied=%v detail=%q, want flagged naming %s@%s", ok, detail, sku, loc)
	}
}

// 329.7: the nightly reconciliation reads a report the way an export does, so
// a sales register past the on-screen row limit is still checked instead of
// "could not run". The register has no dates: it counts every sale ever made.
func TestReconciliationReadsPastTheScreenLimit(t *testing.T) {
	tenantID, schema := cancellationTestTenant(t)
	if err := SetSetting(tenantID, "platform.max_sync_report_rows", "100", "test"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by)
		SELECT 'CART-3297-'||g, 'POSCart', jsonb_build_object('location','WH3297','payment_mode','Cash','total',0), 'Paid', 'test'
		FROM generate_series(1,150) g`, schema)); err != nil {
		t.Fatalf("seed: %v", err)
	}
	// The screen's limit still holds for an unpaged run of the register.
	if _, _, _, err := RunReportContext(context.Background(), tenantID, "sales-register", RoleSuperAdmin, "u1", nil); err == nil {
		t.Fatal("an unpaged run over the on-screen limit must still be refused")
	}
	results, err := RunReconciliationChecks(tenantID, true)
	if err != nil {
		t.Fatalf("RunReconciliationChecks: %v", err)
	}
	found := false
	for _, r := range results {
		if r.CheckID != "sales-register" {
			continue
		}
		found = true
		if strings.HasPrefix(r.Detail, "could not run") {
			t.Fatalf("a register over the screen limit was not checked: %s", r.Detail)
		}
	}
	if !found {
		t.Fatal("no sales-register result")
	}
}
