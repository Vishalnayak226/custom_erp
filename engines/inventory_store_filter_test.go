package engines

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Item 348.4: Inventory Valuation and Stock Ageing sum the stores, so their
// Store filter, and a store-limited user's cut, is made in the query.
func TestReportSummedStores(t *testing.T) {
	if s, cut := reportSummedStores(map[string]string{"location": " A , ,B"}, ReportPage{StoreCut: true, Stores: []string{"C"}}); !cut || strings.Join(s, ",") != "A,B" {
		t.Errorf("a named filter wins over the user's stores: %v %v", s, cut)
	}
	if s, cut := reportSummedStores(nil, ReportPage{StoreCut: true, Stores: []string{"C"}}); !cut || strings.Join(s, ",") != "C" {
		t.Errorf("no filter: the user's stores: %v %v", s, cut)
	}
	if s, cut := reportSummedStores(nil, ReportPage{}); cut || s != nil {
		t.Errorf("no filter and no cut: every store, got %v %v", s, cut)
	}

	var asked []string
	page := summedStoresPage(func(_ string, p map[string]string) ([]map[string]interface{}, error) {
		asked = append(asked, p["location"])
		rows := []map[string]interface{}{}
		for i := 0; i < 5; i++ {
			rows = append(rows, map[string]interface{}{"n": i})
		}
		return rows, nil
	})
	if rows, total, err := page("t", nil, ReportPage{StoreCut: true}); err != nil || total != 0 || len(rows) != 0 || len(asked) != 0 {
		t.Fatalf("a user with no stores: want no rows and no run, got %v %d %v (runs %v)", rows, total, err, asked)
	}
	params := map[string]string{"scan": "x"}
	rows, total, err := page("t", params, ReportPage{Limit: 2, Offset: 1, StoreCut: true, Stores: []string{"A", "B"}})
	if err != nil || total != 5 || len(rows) != 2 || rows[0]["n"] != 1 || asked[0] != "A,B" {
		t.Fatalf("cut page: got %v total %d %v, run asked for %q", rows, total, err, asked)
	}
	if _, ok := params["location"]; ok {
		t.Errorf("the caller's params were changed: %v", params)
	}
	if rows, total, _ := page("t", nil, ReportPage{}); total != 5 || len(rows) != 5 || asked[1] != "" {
		t.Errorf("no cut, no limit: want all 5 rows of every store, got %d of %d (asked %q)", len(rows), total, asked[1])
	}
}

func TestInventoryStoreFilter(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO {s}.documents (doctype, id, data, status, created_by) VALUES
			('Location', 'KOR01', '{"name":"Koramangala","type":"Store"}', 'Active', 'test'),
			('Location', 'IND01', '{"name":"Indiranagar","type":"Store"}', 'Active', 'test'),
			('Item', 'SF-A', '{"code":"SF-A","name":"Store filter A"}', 'Active', 'test'),
			('Item', 'SF-B', '{"code":"SF-B","name":"Store filter B"}', 'Active', 'test')`,
		`INSERT INTO {s}.inventory_availability (sku, location_code, on_hand, available) VALUES
			('SF-A', 'KOR01', 8, 8), ('SF-A', 'IND01', 4, 4), ('SF-B', 'IND01', 3, 3)`,
		`INSERT INTO {s}.item_cost (item_code, avg_unit_cost_paise) VALUES ('SF-A', 1000), ('SF-B', 2500)`,
	} {
		if _, err := db.DB.Exec(strings.ReplaceAll(q, "{s}", schema)); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	type qv struct{ qty, value float64 }
	byStore := func(rows []map[string]interface{}) map[string]qv {
		out := map[string]qv{}
		for _, r := range rows {
			out[fmt.Sprint(r["sku"])] = qv{askNum(r["qty_on_hand"]), askNum(r["total_value"])}
		}
		return out
	}
	value := func(params map[string]string) map[string]qv {
		t.Helper()
		rows, err := inventoryValuationReport(tenantID, params)
		if err != nil {
			t.Fatalf("valuation %v: %v", params, err)
		}
		return byStore(rows)
	}
	want := func(what string, got, want map[string]qv) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: got %v, want %v", what, got, want)
		}
	}
	all := map[string]qv{"SF-A": {12, 120}, "SF-B": {3, 75}}
	want("every store", value(nil), all)
	want("Koramangala", value(map[string]string{"location": "KOR01"}), map[string]qv{"SF-A": {8, 80}})
	want("both stores, a comma list", value(map[string]string{"location": "KOR01, IND01"}), all)

	// A store-limited user's run: the cut comes in as the page's stores.
	def := reportRegistry["inventory-valuation"]
	rows, total, err := def.RunPage(tenantID, nil, ReportPage{Limit: 50, StoreCut: true, Stores: []string{"IND01"}})
	if err != nil || total != 2 {
		t.Fatalf("Indiranagar cut: %v total %d %v", rows, total, err)
	}
	want("Indiranagar cut", byStore(rows), map[string]qv{"SF-A": {4, 40}, "SF-B": {3, 75}})

	// A Store-filtered run has no control totals: one store does not tie to 1200.
	_, rows, _, totals, err := RunReportWithControlTotals(context.Background(), tenantID, "inventory-valuation", RoleSuperAdmin, "admin", map[string]string{"location": "KOR01"})
	if err != nil || totals != nil || len(rows) != 1 {
		t.Errorf("filtered run with totals: %d rows, totals %+v, %v; want 1 row and no totals", len(rows), totals, err)
	}

	aged := func(stores ...string) map[string]StockAgeingRow {
		t.Helper()
		rows, err := GetStockAgeing(tenantID, "", stores...)
		if err != nil {
			t.Fatalf("ageing %v: %v", stores, err)
		}
		out := map[string]StockAgeingRow{}
		for _, r := range rows {
			out[r.Sku] = r
		}
		return out
	}
	if a := aged(); len(a) != 2 || a["SF-A"].OnHand != 12 || a["SF-B"].OnHand != 3 {
		t.Errorf("ageing, every store: %+v", a)
	}
	if a := aged("KOR01"); len(a) != 1 || a["SF-A"].OnHand != 8 || a["SF-A"].BeforeBatch != 8 {
		t.Errorf("ageing at Koramangala: %+v, want SF-A 8, all before batch numbers", a)
	}
	if rows, total, err := reportRegistry["stock-ageing"].RunPage(tenantID, map[string]string{"location": "IND01"}, ReportPage{}); err != nil || total != 2 {
		t.Errorf("Stock Ageing report at Indiranagar: %v total %d %v", rows, total, err)
	}

	// Ask passes the named store and no longer says "all stores".
	ask := func(q string) *AskAnswer {
		t.Helper()
		a, err := AskQuestion(context.Background(), tenantID, RoleSuperAdmin, "ask-test-user", q)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		for _, f := range a.Facts {
			if strings.Contains(fmt.Sprint(f), "no store split") {
				t.Errorf("%q still says %v", q, f)
			}
		}
		if a.Source == nil || a.Source.Params["location"] != "KOR01" {
			t.Errorf("%q: source %+v, want the report filtered to KOR01", q, a.Source)
		}
		return a
	}
	if a := ask("Stock value at Koramangala"); !strings.Contains(a.Answer, "at Koramangala") || !strings.Contains(a.Answer, "80") {
		t.Errorf("worth at Koramangala: %q", a.Answer)
	}
	ask("What is slow-moving at Koramangala?")
}

// Item 348.4 on the dev database: a store-limited user (manager1) sees only
// their stores' stock in both reports.
func TestInventoryStoreFilterLimitedUser(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID, role, user = "default", "Store Manager", "manager1"
	access, limited := reportStoreScope(tenantID, role, user)
	if !limited {
		t.Skipf("%s is not store-limited in this database", user)
	}
	stores := reportStoreList(access)
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	q, err := db.DB.Query(fmt.Sprintf(`SELECT sku, SUM(on_hand) FROM %s.inventory_availability
		WHERE location_code = ANY($1) GROUP BY sku HAVING SUM(on_hand) <> 0`, schema), pq.Array(stores))
	if err != nil {
		t.Fatal(err)
	}
	theirs := map[string]float64{}
	for q.Next() {
		var sku string
		var n float64
		if err := q.Scan(&sku, &n); err != nil {
			t.Fatal(err)
		}
		theirs[sku] = n
	}
	q.Close()

	_, rows, _, err := RunReport(tenantID, "inventory-valuation", role, user, nil)
	if err != nil {
		t.Fatalf("valuation: %v", err)
	}
	for _, r := range rows {
		if sku := fmt.Sprint(r["sku"]); askNum(r["qty_on_hand"]) != theirs[sku] {
			t.Errorf("valuation %s: %v on hand, their stores %v hold %v", sku, r["qty_on_hand"], stores, theirs[sku])
		}
	}
	if len(rows) < len(theirs) && len(rows) < maxReportRunRows {
		t.Errorf("valuation: %d rows, their stores hold %d SKUs", len(rows), len(theirs))
	}
	_, rows, _, err = RunReport(tenantID, "stock-ageing", role, user, nil)
	if err != nil {
		t.Fatalf("ageing: %v", err)
	}
	for _, r := range rows {
		if sku := fmt.Sprint(r["sku"]); askNum(r["on_hand"]) != theirs[sku] {
			t.Errorf("ageing %s: %v on hand, their stores hold %v", sku, r["on_hand"], theirs[sku])
		}
	}
}
