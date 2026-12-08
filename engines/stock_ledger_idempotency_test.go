package engines

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// Stage 47.9.3 regression: the stock-ledger replay check is served by an
// index (it read every ledger entry before), and still makes a replayed
// write a no-op.
func TestStockLedgerKeyProbeUsesAnIndex(t *testing.T) {
	db.InitDB(testConnStr())
	key := fmt.Sprintf("probe-47-9-3-%d", time.Now().UnixNano())
	defer db.DB.Exec(`DELETE FROM tenant_default.documents WHERE doctype = 'StockLedgerEntry' AND data->>'idempotency_key' = $1`, key)
	for i := 0; i < 2; i++ {
		if err := WriteStockLedgerEntry("default", StockLedgerEntry{ItemID: "PROBE-SKU", WarehouseID: "HO", Qty: 1,
			VoucherType: "Probe", VoucherID: "PROBE", IdempotencyKey: key}); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM tenant_default.documents WHERE doctype = 'StockLedgerEntry' AND data->>'idempotency_key' = $1`, key).Scan(&n)
	if n != 1 {
		t.Errorf("a replayed keyed write left %d entries, want 1", n)
	}

	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Can the partial index of migration 164.1 (the only index on the copy)
	// answer the check? A temporary copy holding only that index and 20,000
	// keyed entries says, without depending on which index the planner would
	// prefer for one particular table's statistics.
	for _, stmt := range []string{
		`CREATE TEMP TABLE documents (LIKE tenant_default.documents INCLUDING DEFAULTS) ON COMMIT DROP`,
		`CREATE INDEX idx_documents_stock_ledger_key ON pg_temp.documents ((data->>'idempotency_key')) WHERE doctype = 'StockLedgerEntry'`,
		`INSERT INTO pg_temp.documents (id, doctype, data, status, created_by)
		 SELECT 'SLE-' || g, 'StockLedgerEntry', jsonb_build_object('idempotency_key', 'k-' || g, 'item_id', 'SKU-' || (g % 500), 'qty', 1), 'Active', 'system'
		 FROM generate_series(1, 20000) g`,
		`ANALYZE pg_temp.documents`,
		// Below the size where a full read stops being cheapest; price it out
		// so the plan shows which index, if any, can answer the key.
		`SET LOCAL enable_seqscan = off`,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	explain := func(query string) string {
		t.Helper()
		rows, err := tx.Query("EXPLAIN "+fmt.Sprintf(query, "pg_temp"), "k-12345")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var plan strings.Builder
		for rows.Next() {
			var line string
			_ = rows.Scan(&line)
			plan.WriteString(line + "\n")
		}
		return plan.String()
	}
	if plan := explain(stockLedgerKeyProbe); !strings.Contains(plan, "idx_documents_stock_ledger_key") || strings.Contains(plan, "Seq Scan") {
		t.Errorf("the replay check is not served by the key index:\n%s", plan)
	}
	// Migration 164.1 put the index on the real tables too.
	var n164 int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM pg_indexes WHERE schemaname = 'tenant_default' AND tablename = 'documents' AND indexname = 'idx_documents_stock_ledger_key'`).Scan(&n164)
	if n164 != 1 {
		t.Errorf("tenant_default.documents lacks idx_documents_stock_ledger_key")
	}
}
