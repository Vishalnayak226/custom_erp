package engines

import (
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

// Stage 166.1: a customer's tier spend is paid bills less processed refunds,
// and both lookups are served by migration 166_1's partial indexes instead of
// reading every paid cart and every refund the client has.
func TestStage1661TierSpendIsIndexServed(t *testing.T) {
	db.InitDB(testConnStr())

	// What it sums: two paid bills, one Processed refund on the first, a
	// Pending refund and another customer's refund that must not count.
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	cust, cartA, cartB, other := "C1661-"+sfx, "CART1661A-"+sfx, "CART1661B-"+sfx, "CART1661X-"+sfx
	defer db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id LIKE '%1661%-' || $1`, sfx)
	defer db.DB.Exec(`DELETE FROM tenant_default.customer_tier_spend WHERE customer_id = $1`, cust) // 297.4.1's stored total
	for _, row := range []struct{ id, doctype, status, data string }{
		{cartA, "POSCart", "Paid", `{"customer_id":"` + cust + `","amount_paid":1000}`},
		{cartB, "POSCart", "Paid", `{"customer_id":"` + cust + `","amount_paid":500}`},
		{other, "POSCart", "Paid", `{"customer_id":"someone-else-` + sfx + `","amount_paid":700}`},
		{"RR1661P-" + sfx, "RefundRequest", "Active", `{"original_order_id":"` + cartA + `","status":"Processed","net_amount":200}`},
		{"RR1661Q-" + sfx, "RefundRequest", "Active", `{"original_order_id":"` + cartB + `","status":"Pending","net_amount":500}`},
		{"RR1661X-" + sfx, "RefundRequest", "Active", `{"original_order_id":"` + other + `","status":"Processed","net_amount":700}`},
	} {
		if _, err := db.DB.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3::jsonb, $4, 'system')`,
			row.id, row.doctype, row.data, row.status); err != nil {
			t.Fatal(err)
		}
	}
	spend, err := customerTierSpend("default", "tenant_default", cust)
	if err != nil {
		t.Fatal(err)
	}
	if spend != 1300 {
		t.Errorf("tier spend = %v, want 1300 (1000 + 500 paid, less the one processed refund of 200)", spend)
	}

	// Which index answers: a temporary copy holding only the two indexes and
	// 20,000 carts and refunds, priced so the plan names whichever index (if
	// any) can serve each lookup, whatever one table's statistics prefer.
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, stmt := range []string{
		`CREATE TEMP TABLE documents (LIKE tenant_default.documents INCLUDING DEFAULTS) ON COMMIT DROP`,
		`CREATE INDEX idx_documents_poscart_paid_customer ON pg_temp.documents ((data->>'customer_id'), created_at) WHERE doctype = 'POSCart' AND status = 'Paid'`,
		`CREATE INDEX idx_documents_refund_original_order ON pg_temp.documents ((data->>'original_order_id')) WHERE doctype = 'RefundRequest'`,
		`INSERT INTO pg_temp.documents (id, doctype, data, status, created_by)
		 SELECT 'CART-' || g, 'POSCart', jsonb_build_object('customer_id', 'CUST-' || (g % 2000), 'amount_paid', 100), 'Paid', 'system'
		 FROM generate_series(1, 20000) g`,
		`INSERT INTO pg_temp.documents (id, doctype, data, status, created_by)
		 SELECT 'RR-' || g, 'RefundRequest', jsonb_build_object('original_order_id', 'CART-' || g, 'status', 'Processed', 'net_amount', 10), 'Active', 'system'
		 FROM generate_series(1, 20000) g`,
		`ANALYZE pg_temp.documents`,
		`SET LOCAL enable_seqscan = off`,
	} {
		if _, err := tx.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	explain := func(query string) string {
		t.Helper()
		rows, err := tx.Query("EXPLAIN "+query, "CUST-7", 30)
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
	paid := explain(fmt.Sprintf(tierSpendPaidSQL, "pg_temp"))
	if !strings.Contains(paid, "idx_documents_poscart_paid_customer") || strings.Contains(paid, "Seq Scan") {
		t.Errorf("the paid-bill sum is not served by the customer index:\n%s", paid)
	}
	refunded := explain(fmt.Sprintf(tierSpendRefundedSQL, "pg_temp", "pg_temp"))
	if !strings.Contains(refunded, "idx_documents_refund_original_order") || strings.Contains(refunded, "Seq Scan") {
		t.Errorf("the refund sum is not served by the original-order index:\n%s", refunded)
	}

	// Migration 166_1 put both indexes on the real tables.
	var n int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM pg_indexes WHERE schemaname = 'tenant_default' AND tablename = 'documents'
		AND indexname IN ('idx_documents_poscart_paid_customer', 'idx_documents_refund_original_order')`).Scan(&n)
	if n != 2 {
		t.Errorf("tenant_default.documents has %d of the two 166_1 indexes", n)
	}
}

// 297.4.1: the stored tier spend follows the bills. Each move (a bill paid, a
// refund processed, an order settled) leaves it equal to adding the bills up;
// a changed window or a day-old row is added up again; a failed move leaves
// the sale's transaction usable; and bills paid while rebuilds run are counted
// exactly once.
func TestTierSpendRunningTotalFollowsTheBills(t *testing.T) {
	db.InitDB(testConnStr())
	const schema = "tenant_default"
	window := GetSettingInt("default", "loyalty.tier_window_days")
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	cust := "C2974-" + sfx
	defer db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id LIKE '%2974%-' || $1`, sfx)
	defer db.DB.Exec(`DELETE FROM tenant_default.customer_tier_spend WHERE customer_id = $1`, cust)

	stored := func() float64 {
		t.Helper()
		var v float64
		if err := db.DB.QueryRow(`SELECT spend FROM tenant_default.customer_tier_spend WHERE customer_id = $1`, cust).Scan(&v); err != nil {
			t.Fatalf("stored tier spend: %v", err)
		}
		return v
	}
	added := func() float64 { // what the bills say, the long way
		t.Helper()
		var paid, refunded float64
		if err := db.DB.QueryRow(fmt.Sprintf(tierSpendPaidSQL, schema), cust, window).Scan(&paid); err != nil {
			t.Fatal(err)
		}
		if err := db.DB.QueryRow(fmt.Sprintf(tierSpendRefundedSQL, schema, schema), cust, window).Scan(&refunded); err != nil {
			t.Fatal(err)
		}
		return paid - refunded
	}
	inTx := func(f func(tx *sql.Tx)) {
		t.Helper()
		tx, err := db.DB.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		f(tx)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	insert := func(tx *sql.Tx, id, doctype, status, data string) {
		t.Helper()
		if _, err := tx.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3::jsonb, $4, 'system')`,
			id, doctype, data, status); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step string, want float64) {
		t.Helper()
		if got, sum := stored(), added(); got != want || sum != want {
			t.Errorf("%s: stored %v, bills add up to %v, want %v", step, got, sum, want)
		}
	}

	// First read adds it up and stores it.
	cartA, cartB := "CART2974A-"+sfx, "CART2974B-"+sfx
	inTx(func(tx *sql.Tx) {
		insert(tx, cartA, "POSCart", "Paid", `{"customer_id":"`+cust+`","amount_paid":1000}`)
	})
	if v, err := customerTierSpend("default", schema, cust); err != nil || v != 1000 {
		t.Fatalf("first read = %v, %v; want 1000", v, err)
	}
	check("first read", 1000)

	// A bill paid at the till moves it in the bill's transaction.
	inTx(func(tx *sql.Tx) {
		insert(tx, cartB, "POSCart", "Paid", `{"customer_id":"`+cust+`","amount_paid":500}`)
		moveTierSpendForCartTx(tx, schema, cust, cartB, 1)
	})
	check("bill paid", 1500)

	// A processed refund comes off; a refund on another customer's bill does not move this one.
	inTx(func(tx *sql.Tx) {
		insert(tx, "RR2974A-"+sfx, "RefundRequest", "Active", `{"original_order_id":"`+cartA+`","status":"Processed","net_amount":200}`)
		moveTierSpendForRefundTx(tx, schema, "RR2974A-"+sfx)
		insert(tx, "CART2974X-"+sfx, "POSCart", "Paid", `{"customer_id":"other-2974-`+sfx+`","amount_paid":700}`)
		insert(tx, "RR2974X-"+sfx, "RefundRequest", "Active", `{"original_order_id":"CART2974X-`+sfx+`","status":"Processed","net_amount":700}`)
		moveTierSpendForRefundTx(tx, schema, "RR2974X-"+sfx)
	})
	check("refund processed", 1300)

	// A settled marketplace order leaves Paid and leaves the total, its own refunds with it.
	inTx(func(tx *sql.Tx) {
		insert(tx, "RR2974B-"+sfx, "RefundRequest", "Active", `{"original_order_id":"`+cartB+`","status":"Processed","net_amount":100}`)
		moveTierSpendForRefundTx(tx, schema, "RR2974B-"+sfx)
	})
	check("second refund", 1200)
	inTx(func(tx *sql.Tx) {
		if _, err := tx.Exec(`UPDATE tenant_default.documents SET status = 'Settled' WHERE id = $1`, cartB); err != nil {
			t.Fatal(err)
		}
		moveTierSpendForCartTx(tx, schema, cust, cartB, -1)
	})
	check("order settled", 800)

	// A row kept for another window is added up again at once.
	if _, err := db.DB.Exec(`UPDATE tenant_default.customer_tier_spend SET window_days = $2, spend = 5 WHERE customer_id = $1`, cust, window+7); err != nil {
		t.Fatal(err)
	}
	if v, _ := customerTierSpend("default", schema, cust); v != 800 {
		t.Errorf("after a window change = %v, want 800 added up again", v)
	}

	// A day-old row answers as stored and is added up again in the background.
	if _, err := db.DB.Exec(`UPDATE tenant_default.customer_tier_spend SET spend = 5, rebuilt_at = NOW() - INTERVAL '2 days' WHERE customer_id = $1`, cust); err != nil {
		t.Fatal(err)
	}
	if v, _ := customerTierSpend("default", schema, cust); v != 5 {
		t.Errorf("a day-old row answered %v, want its stored 5", v)
	}
	for i := 0; i < 50 && stored() != 800; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	check("day-old row rebuilt", 800)

	// A move that fails (here, a schema without the table) leaves the sale's transaction usable.
	inTx(func(tx *sql.Tx) {
		moveTierSpendForCartTx(tx, "pg_temp", cust, cartA, 1)
		insert(tx, "CART2974C-"+sfx, "POSCart", "Paid", `{"customer_id":"`+cust+`","amount_paid":50}`)
		moveTierSpendForCartTx(tx, schema, cust, "CART2974C-"+sfx, 1)
	})
	check("after a failed move", 850)

	// Bills paid while rebuilds run are counted once: never both in the sum and moved, never neither.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("CART2974R%d-%s", i, sfx)
			tx, err := db.DB.Begin()
			if err != nil {
				t.Error(err)
				return
			}
			defer tx.Rollback()
			if _, err := tx.Exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, 'POSCart', $2::jsonb, 'Paid', 'system')`,
				id, `{"customer_id":"`+cust+`","amount_paid":10}`); err != nil {
				t.Error(err)
				return
			}
			moveTierSpendForCartTx(tx, schema, cust, id, 1)
			if err := tx.Commit(); err != nil {
				t.Error(err)
			}
		}(i)
		go func() {
			defer wg.Done()
			if _, err := rebuildCustomerTierSpend(schema, cust, window); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	check("bills paid during rebuilds", 930)

	// A merge or a backdated bill drops the stored total; the next read adds it up again.
	inTx(func(tx *sql.Tx) { forgetTierSpendTx(tx, schema, cust, "") })
	var left int
	db.DB.QueryRow(`SELECT COUNT(*) FROM tenant_default.customer_tier_spend WHERE customer_id = $1`, cust).Scan(&left)
	if left != 0 {
		t.Fatalf("forgotten tier spend: %d row(s) left, want 0", left)
	}
	if got, err := customerTierSpend("default", schema, cust); err != nil || got != 930 {
		t.Fatalf("read after forget = %v, %v; want 930 added up again", got, err)
	}
	check("after forget", 930)
}
