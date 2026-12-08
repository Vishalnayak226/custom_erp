package engines

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"wholeops_erp/db"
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

// 329.8: past maxReportRunRows a report with an EachRow is still totalled for
// the nightly check, in one pass, and ties its summary; an export of the same
// report is still refused.
func TestReconciliationTotalsPastTheRunLimit(t *testing.T) {
	tenantID, schema := cancellationTestTenant(t)
	n := maxReportRunRows + 5
	exec := func(q string) {
		t.Helper()
		if _, err := db.DB.Exec(strings.ReplaceAll(q, "{s}", schema)); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	gs := fmt.Sprintf("generate_series(1,%d) g", n)
	exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by)
		SELECT 'CART-3298-'||g, 'POSCart', jsonb_build_object('location','WH3298','payment_mode','Cash',
			'items', jsonb_build_array(jsonb_build_object('qty',1,'sale_price',(g%7)+1))), 'Paid', 'test' FROM ` + gs)
	exec(`INSERT INTO {s}.inventory_availability (sku, location_code, on_hand, available) SELECT 'SKU-3298-'||g, 'WH3298', 1, 1 FROM ` + gs)
	exec(`INSERT INTO {s}.item_cost (item_code, avg_unit_cost_paise) SELECT 'SKU-3298-'||g, 100 FROM ` + gs)
	wantSales := 0.0
	for g := 1; g <= n; g++ {
		wantSales += float64(g%7 + 1)
	}
	totals := withReportTotals(withReportExport(context.Background()))
	for id, want := range map[string]float64{"sales-register": wantSales, "inventory-valuation": float64(n)} {
		if _, _, _, err := RunReportContext(withReportExport(context.Background()), tenantID, id, RoleSuperAdmin, "u1", nil); err == nil {
			t.Fatalf("%s: an export past %d rows must still be refused", id, maxReportRunRows)
		}
		_, rows, _, c, err := RunReportWithControlTotals(totals, tenantID, id, RoleSuperAdmin, "system", nil)
		if err != nil {
			t.Fatalf("%s: the totals run was refused: %v", id, err)
		}
		if len(rows) != 1 || c == nil {
			t.Fatalf("%s: want one summed row and control totals, got %d rows, totals %v", id, len(rows), c)
		}
		if c.DetailTotal != want || c.DetailVsSummary != 0 {
			t.Fatalf("%s: detail %.2f (want %.2f), detail vs summary %.2f", id, c.DetailTotal, want, c.DetailVsSummary)
		}
	}
	results, err := RunReconciliationChecks(tenantID, true)
	if err != nil {
		t.Fatalf("RunReconciliationChecks: %v", err)
	}
	seen := map[string]bool{}
	for _, r := range results {
		seen[r.CheckID] = true
		if strings.HasPrefix(r.Detail, "could not run") && reportRegistry[r.CheckID].EachRow != nil {
			t.Errorf("%s past %d rows: %s", r.CheckID, maxReportRunRows, r.Detail)
		}
	}
	for _, id := range []string{"sales-register", "inventory-valuation", "store-credit-liability", "advance-outstanding-ageing"} {
		if !seen[id] {
			t.Errorf("no %s result", id)
		}
	}
}
