package engines

import (
	"fmt"
	"testing"
)

// 424.8 (owner, 2026-12-02: "424.8 approved, build R1029 and R1030 store
// column"): Tender-wise Sales and Salesman-wise Sales show one row per store,
// so their store filter takes several stores (389.5): a chosen list keeps
// those stores' rows, one store still goes to the report's own query, and the
// till's tender totals (one session) add up as before.
func TestSalesReportsStoreColumn(t *testing.T) {
	tenantID, _, insert := stage140Tenant(t)
	insert("SM-426", "Salesman", "Active", "admin", map[string]interface{}{"name": "Ravi 426"})
	cart := func(id, store, session string, cash, card float64) {
		tenders := map[string]interface{}{"Cash": cash * 100}
		if card > 0 {
			tenders["Card"] = card * 100
		}
		insert(id, "POSCart", "Paid", "cashier1", map[string]interface{}{
			"location": store, "pos_session": session, "salesman_id": "SM-426", "amount_paid": cash + card,
			"allocation": []interface{}{map[string]interface{}{"tenders": tenders}},
		})
	}
	cart("CART-426-1", "S1-426", "SESS-426-A", 100, 50)
	cart("CART-426-2", "S1-426", "SESS-426-A", 20, 0)
	cart("CART-426-3", "S2-426", "SESS-426-B", 70, 0)
	cart("CART-426-4", "S3-426", "SESS-426-C", 5, 0)

	for _, d := range ListReportDefinitions() {
		if d.ID != "tender-sales" && d.ID != "salesman-sales" {
			continue
		}
		if d.Columns[0].Key != "store" || !d.Params[0].Multi {
			t.Errorf("%s: want a Store column first and a store filter that takes several stores; columns %v, multi %v", d.ID, d.Columns, d.Params[0].Multi)
		}
	}

	rowsOf := func(reportID string, params map[string]string) map[string]float64 {
		t.Helper()
		_, rows, _, err := RunReport(tenantID, reportID, "Admin", "admin-426", params)
		if err != nil {
			t.Fatalf("%s %v: %v", reportID, params, err)
		}
		got := map[string]float64{}
		for _, r := range rows {
			key := fmt.Sprint(r["store"], "/", r["tender"])
			if reportID == "salesman-sales" {
				key = fmt.Sprint(r["store"], "/", r["salesman"], "/", r["bills"])
			}
			got[key] = r["amount"].(float64)
		}
		return got
	}
	want := func(label string, got, exp map[string]float64) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(exp) {
			t.Errorf("%s: got %v, want %v", label, got, exp)
		}
	}

	want("tender, all stores", rowsOf("tender-sales", nil), map[string]float64{
		"S1-426/Cash": 120, "S1-426/Card": 50, "S2-426/Cash": 70, "S3-426/Cash": 5})
	want("tender, two stores", rowsOf("tender-sales", map[string]string{"store": "S1-426,S2-426"}), map[string]float64{
		"S1-426/Cash": 120, "S1-426/Card": 50, "S2-426/Cash": 70})
	want("tender, one store", rowsOf("tender-sales", map[string]string{"store": "S2-426"}), map[string]float64{"S2-426/Cash": 70})

	want("salesman, all stores", rowsOf("salesman-sales", nil), map[string]float64{
		"S1-426/Ravi 426/2": 170, "S2-426/Ravi 426/1": 70, "S3-426/Ravi 426/1": 5})
	want("salesman, two stores", rowsOf("salesman-sales", map[string]string{"store": "S2-426, S3-426"}), map[string]float64{
		"S2-426/Ravi 426/1": 70, "S3-426/Ravi 426/1": 5})

	// The till's X-report and close read one session's totals, all stores merged.
	got, err := TenderTotals(tenantID, "SESS-426-A", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	want("till session totals", got, map[string]float64{"Cash": 120, "Card": 50})
}
