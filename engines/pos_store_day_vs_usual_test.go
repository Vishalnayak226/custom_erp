package engines

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"wholeops_erp/db"
)

// Item 496.11: a store's sales on a day against the same weekday of the four
// weeks before - the usual is the average of the weeks that sold, a day 30%
// off it is flagged, a store with a usual and no sales is flagged, a
// cancelled bill does not count - and a dashboard's email now draws a report
// widget (Owner's day) instead of "Open the dashboard to see this report".
func TestStoreSalesAgainstTheUsualWeekday(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	defer forgetTodayFacts(tenantID)
	day, _ := time.Parse("2006-01-02", "2026-11-30")
	bill := func(store string, weeksBack int, amount float64, extra map[string]interface{}) {
		t.Helper()
		data := map[string]interface{}{"location": store, "total_sale_price": amount, "items": []interface{}{}}
		for k, v := range extra {
			data[k] = v
		}
		raw, _ := json.Marshal(data)
		at := day.AddDate(0, 0, -7*weeksBack).Format("2006-01-02") + " 12:00:00"
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ($1, 'POSCart', $2, 'Paid', 'system', $3::timestamp)",
			NewDocID("SVU"), raw, at); err != nil {
			t.Fatalf("bill: %v", err)
		}
	}
	for w := 1; w <= 4; w++ {
		bill("SV1", w, 1000, nil)
		bill("SV3", w, 800, nil)
	}
	bill("SV1", 0, 500, nil) // half the usual
	bill("SV2", 1, 1000, nil)
	bill("SV2", 2, 1000, nil) // open two weeks
	bill("SV2", 0, 1100, nil)
	bill("SV2", 0, 5000, map[string]interface{}{"bill_cancelled": "true"})
	bill("SV4", 0, 700, nil) // a new store: nothing to compare with
	bill("", 0, 50, nil)     // a bill saved without its store

	rows, err := StoreSalesVsUsual(tenantID, "2026-11-30", "")
	if err != nil {
		t.Fatalf("StoreSalesVsUsual: %v", err)
	}
	got := map[string]map[string]interface{}{}
	var order []string
	for _, r := range rows {
		got[r["store"].(string)] = r
		order = append(order, r["store"].(string))
	}
	if len(rows) != 5 || got["SV1"]["check"] != "Far below usual" || got["SV1"]["usual"] != 1000.0 || got["SV1"]["change_pct"] != "-50%" {
		t.Fatalf("SV1 sold half its usual: %+v", rows)
	}
	if got["SV2"]["check"] != "" || got["SV2"]["usual"] != 1000.0 || got["SV2"]["change_pct"] != "+10%" || got["SV2"]["sales"] != 1100.0 || got["SV2"]["bills"] != 1 {
		t.Fatalf("SV2 is near its two-week usual and the cancelled bill is out: %+v", got["SV2"])
	}
	if got["SV3"]["check"] != "No sales" {
		t.Fatalf("SV3 sold nothing: %+v", got["SV3"])
	}
	if got["SV4"]["check"] != "No earlier weeks" || got["No store"]["check"] != "No earlier weeks" {
		t.Fatalf("a store with no earlier weeks, and a bill with no store: %+v", rows)
	}
	if order[0] != "SV1" || order[1] != "SV3" {
		t.Fatalf("flagged stores first: %v", order)
	}
	if _, err := StoreSalesVsUsual(tenantID, "30/11/2026", ""); err == nil {
		t.Fatal("a day not written YYYY-MM-DD was taken")
	}

	// The email draws the report as a table, run as the viewer.
	w := DashboardWidget{Title: "Store sales vs the usual weekday", Kind: "table", Source: "report", ReportID: "store-sales-vs-usual",
		ReportParams: map[string]string{"date": "2026-11-30"}}
	admin := DatasetViewer{Role: "Admin", UserID: "admin"}
	res, csvText, err := digestReportResult(tenantID, w, admin)
	if err != nil || len(res.Rows) != 5 || !strings.Contains(csvText, "SV1") {
		t.Fatalf("digestReportResult: %v %+v %q", err, res, csvText)
	}
	types := map[string]string{}
	for _, c := range res.Columns {
		types[c.Key] = c.Type
	}
	if types["sales"] != "number" || types["store"] != "category" || types["check"] != "category" {
		t.Fatalf("measures are the all-number columns: %+v", res.Columns)
	}
	cd := CustomDashboard{Name: "Owner's day", Widgets: []DashboardWidget{w}}
	body, _, _ := CustomDashboardDigestContent(tenantID, cd, admin, time.Now())
	if strings.Contains(body, "Open the dashboard") || strings.Contains(body, "Not shown") || !strings.Contains(body, "SV1") {
		t.Fatalf("the email does not draw the report: %s", body)
	}
	var owners *CustomDashboard
	for _, rm := range ReadyMadeDashboards() {
		if rm.ReadyMade == "owners-day" {
			rm := rm
			owners = &rm
		}
	}
	if owners == nil || len(owners.Widgets) != 2 {
		t.Fatalf("the Owner's day ready-made: %+v", owners)
	}
	if body, _, _ := CustomDashboardDigestContent(tenantID, *owners, admin, time.Now()); strings.Contains(body, "Not shown") {
		t.Fatalf("Owner's day email: %s", body)
	}
}
