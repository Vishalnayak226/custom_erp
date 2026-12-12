package engines

import (
	"strings"
	"testing"
	"time"
)

// 515.2/515.3: column filters and sort, worked on every row before the page.
func reportViewTestRows() []map[string]interface{} {
	return []map[string]interface{}{
		{"vendor": "Thofa", "sku": "I01054", "qty": 1.0, "variance": 9.71, "received": "2026-12-02T12:52:00Z", "code": "101012"},
		{"vendor": "INSPECT Vendor (Guide test)", "sku": "INSPECT-ITEM-1", "qty": 6.0, "variance": 0.0, "received": "2026-11-26T20:52:00Z", "code": "202"},
		{"vendor": "NK MYSORE", "sku": "I01012", "qty": 3.0, "variance": -2.5, "received": "2026-11-25T23:06:00Z", "code": nil},
		{"vendor": "nk mysore", "sku": "I01013", "qty": 10.0, "variance": nil, "received": "", "code": "9"},
	}
}

var reportViewTestColumns = []ReportColumn{
	{Key: "vendor", Label: "Vendor"}, {Key: "sku", Label: "SKU"}, {Key: "qty", Label: "Qty", Total: true},
	{Key: "variance", Label: "Variance", Total: true}, {Key: "received", Label: "Received"}, {Key: "code", Label: "Code"},
	{Key: "photo", Label: "Photo", Type: "image"},
}

func reportViewKeys(rows []map[string]interface{}) string {
	var out []string
	for _, r := range rows {
		out = append(out, r["sku"].(string))
	}
	return strings.Join(out, ",")
}

func TestReportColumnFilterKeysLeaveTheReport(t *testing.T) {
	params := map[string]string{"from": "2026-11-01", "col.vendor": " thofa ", "col.unknown": "x", "col.photo": "a", "col.sku": "  ", "sort": "-qty"}
	view, rest := takeReportView(params, reportViewTestColumns)
	if len(rest) != 1 || rest["from"] != "2026-11-01" {
		t.Fatalf("the report must see only its own filters, got %v", rest)
	}
	if len(view.filters) != 1 || view.filters[0].key != "vendor" || view.sortKey != "qty" || !view.desc {
		t.Fatalf("view = %+v", view)
	}
	if params["col.vendor"] == "" {
		t.Fatal("the caller's params must not change")
	}
	if v, _ := takeReportView(map[string]string{"sort": "photo"}, reportViewTestColumns); v.active() {
		t.Fatal("a picture column is not sorted")
	}
	if v, same := takeReportView(map[string]string{"from": "x"}, reportViewTestColumns); v.active() || same["from"] != "x" {
		t.Fatal("no view keys: no view")
	}
}

func TestReportColumnFilters(t *testing.T) {
	cases := []struct{ key, typed, want string }{
		{"vendor", "MYSORE", "I01012,I01013"},               // text contains, any case
		{"qty", "1", "I01054"},                              // a number finds that number, not 10
		{"sku", "1", "I01054,INSPECT-ITEM-1,I01012,I01013"}, // a number in text is contained
		{"qty", ">3", "INSPECT-ITEM-1,I01013"},
		{"qty", ">=3", "INSPECT-ITEM-1,I01012,I01013"},
		{"qty", "2..6", "INSPECT-ITEM-1,I01012"},
		{"variance", "<0", "I01012"},
		{"variance", "=", "I01013"},                        // blank
		{"variance", "!=", "I01054,INSPECT-ITEM-1,I01012"}, // filled
		{"variance", "!=0", "I01054,I01012,I01013"},
		{"code", ">100", "I01054,INSPECT-ITEM-1"}, // a code written as text compares as a number
		{"vendor", "=nk mysore", "I01012,I01013"},
		// Timestamps read in the business's zone: 20:52 UTC on the 26th is the 27th in India.
		{"received", "2026-11-27", "INSPECT-ITEM-1"},
		{"received", "<=2026-11-26", "I01012"},
		{"received", "2026-11-26..2026-12-01", "INSPECT-ITEM-1,I01012"},
		{"received", ">2026-11", "I01054"},
		{"received", "27 nov", "INSPECT-ITEM-1"}, // as the screen writes the date
		{"received", "Dec", "I01054"},
	}
	if BusinessLocation().String() != "Asia/Kolkata" && BusinessLocation().String() != "IST" {
		t.Skipf("business zone is %s; the timestamp cases assume India", BusinessLocation())
	}
	for _, c := range cases {
		view, _ := takeReportView(map[string]string{"col." + c.key: c.typed}, reportViewTestColumns)
		if got := reportViewKeys(cutReportView(reportViewTestRows(), reportViewTestColumns, false, nil, view)); got != c.want {
			t.Errorf("%s %q: got %s, want %s", c.key, c.typed, got, c.want)
		}
	}
}

func TestReportColumnSort(t *testing.T) {
	cases := []struct{ sort, want string }{
		{"qty", "I01054,I01012,INSPECT-ITEM-1,I01013"},
		{"-qty", "I01013,INSPECT-ITEM-1,I01012,I01054"},
		{"variance", "I01012,INSPECT-ITEM-1,I01054,I01013"},  // blank last
		{"-variance", "I01054,INSPECT-ITEM-1,I01012,I01013"}, // blank last going down too
		{"vendor", "INSPECT-ITEM-1,I01012,I01013,I01054"},    // any case; equal names keep the report's order
		{"code", "I01013,INSPECT-ITEM-1,I01054,I01012"},      // all numbers: by value, 9 before 202
	}
	for _, c := range cases {
		view, _ := takeReportView(map[string]string{"sort": c.sort}, reportViewTestColumns)
		if got := reportViewKeys(cutReportView(reportViewTestRows(), reportViewTestColumns, false, nil, view)); got != c.want {
			t.Errorf("sort %s: got %s, want %s", c.sort, got, c.want)
		}
	}
	// Within one minute, timestamps sort by their full time; as text, 22.30086Z would come before 22.3Z.
	timed := []map[string]interface{}{
		{"sku": "A", "received": "2026-11-28T11:24:22.3Z"}, {"sku": "B", "received": "2026-11-28T11:24:23.913572Z"},
		{"sku": "C", "received": "2026-11-28T11:24:22.30086Z"}, {"sku": "D", "received": ""},
	}
	view, _ := takeReportView(map[string]string{"sort": "-received"}, reportViewTestColumns)
	if got := reportViewKeys(cutReportView(timed, reportViewTestColumns, false, nil, view)); got != "B,C,A,D" {
		t.Errorf("timestamps down: %s", got)
	}
	rows := reportViewTestRows()
	rows[3]["code"] = "X9"
	view, _ = takeReportView(map[string]string{"sort": "code"}, reportViewTestColumns)
	if got := reportViewKeys(cutReportView(rows, reportViewTestColumns, false, nil, view)); got != "I01054,INSPECT-ITEM-1,I01013,I01012" {
		t.Errorf("a column with any text sorts as text: %s", got)
	}
}

// The page is cut after the filter and sort: the count and the Total line
// describe the filtered rows, and a sort replaces "newest first".
func TestReportColumnViewPage(t *testing.T) {
	view, _ := takeReportView(map[string]string{"col.qty": ">1", "sort": "qty"}, reportViewTestColumns)
	page := &ReportPage{Limit: 2, Offset: 0, Desc: true}
	got := cutReportView(reportViewTestRows(), reportViewTestColumns, false, page, view)
	if reportViewKeys(got) != "I01012,INSPECT-ITEM-1" || page.Total != 3 || page.Totals["qty"] != 19 || page.Totals["variance"] != -2.5 {
		t.Fatalf("page %s, total %d, totals %v", reportViewKeys(got), page.Total, page.Totals)
	}
	page = &ReportPage{Limit: 2, Offset: 2}
	if got := cutReportView(reportViewTestRows(), reportViewTestColumns, false, page, view); reportViewKeys(got) != "I01013" {
		t.Fatalf("second page %s", reportViewKeys(got))
	}
}

// A hidden value can be neither found nor ranked: the view runs on the rows
// as the caller is shown them.
func TestReportColumnViewAfterMasking(t *testing.T) {
	cols := []ReportColumn{{Key: "sku", Label: "SKU"}, {Key: "cost", Label: "Cost", Sensitive: true}}
	rows := []map[string]interface{}{{"sku": "B", "cost": 50.0}, {"sku": "A", "cost": 900.0}, {"sku": "C", "cost": 10.0}}
	shown := maskSensitiveColumns(cols, rows, RoleCashier)
	if find, _ := takeReportView(map[string]string{"col.cost": "900"}, cols); len(cutReportView(shown, cols, true, nil, find)) != 0 {
		t.Fatal("a masked cost was found by its value")
	}
	if find, _ := takeReportView(map[string]string{"col.cost": ">100"}, cols); len(cutReportView(shown, cols, true, nil, find)) != 0 {
		t.Fatal("a masked cost was found by comparing it")
	}
	rank, _ := takeReportView(map[string]string{"sort": "-cost"}, cols)
	if got := reportViewKeys(cutReportView(shown, cols, true, nil, rank)); got != "B,A,C" {
		t.Fatalf("a masked cost ranked the rows: %s", got)
	}
}

func TestReportViewTextTimestamp(t *testing.T) {
	at := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)
	want := at.In(BusinessLocation()).Format("2006-01-02 15:04")
	if got := reportViewText(at); got != want {
		t.Fatalf("time.Time: %s, want %s", got, want)
	}
	if got := reportViewText("2026-12-01T20:00:00Z"); got != want {
		t.Fatalf("timestamp text: %s, want %s", got, want)
	}
	if got := reportViewText("2026-12-01"); got != "2026-12-01" {
		t.Fatalf("a plain date stays: %s", got)
	}
}
