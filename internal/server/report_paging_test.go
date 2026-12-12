package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Stage 157.4b: the page params ask for the page and never reach the report as
// filters; a page past the end is not "no data"; totals cover every page.
func TestStage1574bRunReportPages(t *testing.T) {
	db.InitDB(testConnStr())
	var seen map[string]string
	engines.RegisterReport(engines.ReportDefinition{ID: "test-1574b-handler", Label: "Paging", Category: "Inventory", StoreKey: "-",
		Columns: []engines.ReportColumn{{Key: "n", Label: "N"}, {Key: "amount", Label: "Amount", Total: true}},
		Run: func(_ string, params map[string]string) ([]map[string]interface{}, error) {
			seen = params
			rows := make([]map[string]interface{}, 120)
			for i := range rows {
				rows[i] = map[string]interface{}{"n": i, "amount": 2.5}
			}
			return rows, nil
		}})
	type answer struct {
		Rows   []map[string]interface{} `json:"rows"`
		Code   string                   `json:"code"`
		Paging struct {
			Total  int                `json:"total"`
			Limit  int                `json:"limit"`
			Offset int                `json:"offset"`
			Totals map[string]float64 `json:"totals"`
		} `json:"paging"`
	}
	run := func(query string) answer {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/run/test-1574b-handler"+query, nil)
		req.SetPathValue("id", "test-1574b-handler")
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-Role", "Super Admin")
		req.Header.Set("Resolved-User-ID", "admin")
		rec := httptest.NewRecorder()
		handleRunReport(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("run = %d: %s", rec.Code, rec.Body.String())
		}
		var out answer
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out
	}

	got := run("?keep=1&page_size=50&page_offset=100")
	if len(got.Rows) != 20 || got.Paging.Total != 120 || got.Paging.Limit != 50 || got.Paging.Offset != 100 {
		t.Fatalf("last page: %d rows, paging %+v", len(got.Rows), got.Paging)
	}
	if got.Paging.Totals["amount"] != 300 {
		t.Fatalf("totals must cover every page: %+v", got.Paging.Totals)
	}
	if seen["keep"] != "1" || seen["page_size"] != "" || seen["page_offset"] != "" || seen["page_order"] != "" {
		t.Fatalf("the report saw %v", seen)
	}

	if got := run("?page_size=50&page_offset=500"); len(got.Rows) != 0 || got.Code == "REPORT-0160" || got.Paging.Total != 120 {
		t.Fatalf("past the end: code %q, %d rows, paging %+v", got.Code, len(got.Rows), got.Paging)
	}
}

// 515.2/515.3: column filters and sort reach no report as filters, cover
// every row before the page is cut, and a report that pages in its own query
// reads every row when the screen filters or sorts it.
func TestReportColumnFiltersAndSortRun(t *testing.T) {
	db.InitDB(testConnStr())
	var seen map[string]string
	var asked engines.ReportPage
	rowsOf := func() []map[string]interface{} {
		rows := make([]map[string]interface{}, 120)
		for i := range rows {
			rows[i] = map[string]interface{}{"n": i, "name": map[bool]string{true: "even", false: "odd"}[i%2 == 0], "amount": 2.5}
		}
		return rows
	}
	cols := []engines.ReportColumn{{Key: "n", Label: "N"}, {Key: "name", Label: "Name"}, {Key: "amount", Label: "Amount", Total: true}}
	engines.RegisterReport(engines.ReportDefinition{ID: "test-515-view", Label: "View", Category: "Inventory", StoreKey: "-", Columns: cols,
		Run: func(_ string, params map[string]string) ([]map[string]interface{}, error) {
			seen = params
			return rowsOf(), nil
		}})
	engines.RegisterReport(engines.ReportDefinition{ID: "test-515-view-paged", Label: "View paged", Category: "Inventory", StoreKey: "-", Columns: cols,
		Run: func(string, map[string]string) ([]map[string]interface{}, error) { return rowsOf(), nil },
		RunPage: func(_ string, _ map[string]string, page engines.ReportPage) ([]map[string]interface{}, int, error) {
			asked = page
			rows := rowsOf()
			if page.Limit > 0 && page.Limit < len(rows) {
				end := min(page.Offset+page.Limit, len(rows))
				return rows[page.Offset:end], len(rows), nil
			}
			return rows, len(rows), nil
		}})
	type answer struct {
		Rows   []map[string]interface{} `json:"rows"`
		Paging struct {
			Total  int                `json:"total"`
			Totals map[string]float64 `json:"totals"`
		} `json:"paging"`
	}
	run := func(id, query string) answer {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/reports/run/"+id+query, nil)
		req.SetPathValue("id", id)
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-Role", "Super Admin")
		req.Header.Set("Resolved-User-ID", "admin")
		rec := httptest.NewRecorder()
		handleRunReport(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("run %s%s = %d: %s", id, query, rec.Code, rec.Body.String())
		}
		var out answer
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out
	}

	got := run("test-515-view", "?keep=1&col.name=EVEN&col.n=%3E=10&sort=-n&page_size=20&page_offset=20")
	if seen["keep"] != "1" || seen["col.name"] != "" || seen["sort"] != "" {
		t.Fatalf("the report saw %v", seen)
	}
	// even n from 10 to 118 is 55 rows; down from 118, the second page starts at 78.
	if got.Paging.Total != 55 || len(got.Rows) != 20 || got.Rows[0]["n"] != float64(78) || got.Paging.Totals["amount"] != 137.5 {
		t.Fatalf("filtered page: total %d, %d rows, first %v, totals %v", got.Paging.Total, len(got.Rows), got.Rows[0]["n"], got.Paging.Totals)
	}

	got = run("test-515-view-paged", "?col.n=100..119&page_size=5")
	if asked.Limit == 5 || got.Paging.Total != 20 || len(got.Rows) != 5 || got.Rows[0]["n"] != float64(100) {
		t.Fatalf("own-query report: asked %+v, total %d, %d rows", asked, got.Paging.Total, len(got.Rows))
	}
	if run("test-515-view-paged", "?page_size=5"); asked.Limit != 5 {
		t.Fatalf("without a filter the report pages in its own query: asked %+v", asked)
	}
}
