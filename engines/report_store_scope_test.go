package engines

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"wholeops_erp/db"
)

// Stage 75.3.3: a store-limited user's report shows only their stores' rows,
// and a run or an export asking for another store is refused; a role with
// company-wide store scope, and an internal run, see every store.
func TestStage7533ReportStoreScope(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID, user, reportID = "default", "manager1", "test-store-scope-7533"
	before, err := GetUserStoreAccess(tenantID, user)
	if err != nil {
		t.Skipf("no %s user in this database: %v", user, err)
	}
	if err := SetUserStoreAccess(tenantID, user, StoreAccessHome, nil, "test"); err != nil {
		t.Fatalf("pin %s to the home store: %v", user, err)
	}
	defer SetUserStoreAccess(tenantID, user, before.Access, before.Stores, "test")
	access, limited := reportStoreScope(tenantID, "Store Manager", user)
	if !limited || access.Home == "" {
		t.Fatalf("a Store Manager on their home store must be store-limited, got %+v limited=%v", access, limited)
	}
	home := access.Home

	if _, ok := reportRegistry[reportID]; !ok {
		RegisterReport(ReportDefinition{ID: reportID, Label: "Store scope test", Category: "Inventory",
			Columns: []ReportColumn{{Key: "location", Label: "Store"}, {Key: "qty", Label: "Qty"}},
			Params:  []ReportParam{{Key: "location", Label: "Store", Type: "text"}},
			Run: func(string, map[string]string) ([]map[string]interface{}, error) {
				return []map[string]interface{}{{"location": home, "qty": 1}, {"location": "OTHER-7533", "qty": 2}, {"location": "", "qty": 3}}, nil
			}})
	}
	code := func(err error) string {
		var v *ValidationError
		if errors.As(err, &v) {
			return v.Code
		}
		return ""
	}

	_, rows, _, err := RunReport(tenantID, reportID, "Store Manager", user, nil)
	if err != nil || len(rows) != 1 || rows[0]["location"] != home {
		t.Fatalf("store-limited run: want only %s's row, got %v (%v)", home, rows, err)
	}
	if _, _, _, err := RunReport(tenantID, reportID, "Store Manager", user, map[string]string{"location": "OTHER-7533"}); code(err) != "REPORT-0987" {
		t.Fatalf("asking for another store: want REPORT-0987, got %v", err)
	}
	if _, err := CreateReportExportJob(tenantID, reportID, "Store Manager", map[string]string{"location": "OTHER-7533"}, user); code(err) != "REPORT-0987" {
		t.Fatalf("exporting another store: want REPORT-0987, got %v", err)
	}
	if _, rows, _, err := RunReport(tenantID, reportID, "Accountant", "acc-7533", nil); err != nil || len(rows) != 3 {
		t.Fatalf("a role with company-wide store scope sees every store: %v (%v)", rows, err)
	}
	if _, rows, _, err := RunReport(tenantID, reportID, "Store Manager", "", nil); err != nil || len(rows) != 3 {
		t.Fatalf("an internal run (no user) is not cut: %v (%v)", rows, err)
	}
}

// 389.5 (user, 2026-12-01: "multi store selection, region wise, statewise,
// all store. it is everywhere of erp where store selection present"): a
// report's store filter takes several stores. The run reads every store and
// keeps the chosen stores' rows; one store still goes to the report's own
// query; a report whose rows carry no store refuses a list; the report list
// marks the filters that take one; the drill-down and a dashboard dataset
// read several stores too.
func TestReportStoreList389(t *testing.T) {
	if got := splitStoreList(" A, B ,A,, "); len(got) != 2 || got[0] != "A" || got[1] != "B" {
		t.Fatalf("splitStoreList: want [A B], got %v", got)
	}
	db.InitDB(testConnStr())
	const tenantID, role, user = "default", "Accountant", "acc-389"
	const listID, flatID, reqID = "test-store-list-389", "test-store-list-389-flat", "test-store-list-389-req"
	saw := map[string]string{}
	if _, ok := reportRegistry[listID]; !ok {
		RegisterReport(ReportDefinition{ID: listID, Label: "Store list test", Category: "Inventory",
			Columns: []ReportColumn{{Key: "location", Label: "Store"}, {Key: "qty", Label: "Qty"}},
			Params:  []ReportParam{{Key: "location", Label: "Store", Type: "link", Options: "Location"}},
			Run: func(_ string, p map[string]string) ([]map[string]interface{}, error) {
				saw["run"] = p["location"]
				return []map[string]interface{}{{"location": "S1-389", "qty": 1}, {"location": "S2-389", "qty": 2}, {"location": "S3-389", "qty": 3}}, nil
			},
			DrillDown: func(_ string, rowKey string, p map[string]string) ([]map[string]interface{}, error) {
				if rowKey == "total" {
					return []map[string]interface{}{{"qty": 6}}, nil
				}
				return []map[string]interface{}{{"location": "S1-389", "qty": 1}, {"location": "S2-389", "qty": 2}}, nil
			}})
	}
	if _, ok := reportRegistry[flatID]; !ok {
		RegisterReport(ReportDefinition{ID: flatID, Label: "Company total test", Category: "Finance", StoreKey: "-",
			Columns: []ReportColumn{{Key: "total", Label: "Total"}},
			Params:  []ReportParam{{Key: "location", Label: "Store", Type: "text"}},
			Run: func(string, map[string]string) ([]map[string]interface{}, error) {
				return []map[string]interface{}{{"total": 6}}, nil
			}})
	}
	if _, ok := reportRegistry[reqID]; !ok {
		RegisterReport(ReportDefinition{ID: reqID, Label: "One store test", Category: "Inventory",
			Columns: []ReportColumn{{Key: "location_code", Label: "Store"}},
			Params:  []ReportParam{{Key: "location_code", Label: "Location", Type: "text", Required: true}},
			Run: func(_ string, p map[string]string) ([]map[string]interface{}, error) {
				return []map[string]interface{}{{"location_code": p["location_code"]}}, nil
			}})
	}
	code := func(err error) string {
		var v *ValidationError
		if errors.As(err, &v) {
			return v.Code
		}
		return ""
	}

	_, rows, _, err := RunReport(tenantID, listID, role, user, map[string]string{"location": "S1-389, S3-389"})
	if err != nil || len(rows) != 2 || rows[0]["location"] != "S1-389" || rows[1]["location"] != "S3-389" || saw["run"] != "" {
		t.Fatalf("two stores: want S1 and S3 rows from a run over every store, got %v (query saw %q, %v)", rows, saw["run"], err)
	}
	for _, one := range []string{"S2-389", "S2-389, S2-389"} {
		if _, _, _, err := RunReport(tenantID, listID, role, user, map[string]string{"location": one}); err != nil || saw["run"] != "S2-389" {
			t.Fatalf("one store (%q) goes to the report's own query: it saw %q (%v)", one, saw["run"], err)
		}
	}
	if _, _, _, err := RunReport(tenantID, flatID, role, user, map[string]string{"location": "S1-389,S2-389"}); code(err) != "GLOBAL-0002" {
		t.Fatalf("a report with no store column must refuse a list of stores: got %v", err)
	}
	if _, _, _, err := RunReport(tenantID, reqID, role, user, map[string]string{"location_code": "S1-389,S2-389"}); code(err) != "GLOBAL-0002" {
		t.Fatalf("a required store (the one store a report works out for) must refuse a list: got %v", err)
	}

	rows, err = RunReportDrillDownContext(context.Background(), tenantID, listID, role, "row", map[string]string{"location": "S2-389,S3-389"}, user)
	if err != nil || len(rows) != 1 || rows[0]["location"] != "S2-389" {
		t.Fatalf("drill-down over two stores: want the S2 row, got %v (%v)", rows, err)
	}
	if _, err := RunReportDrillDownContext(context.Background(), tenantID, listID, role, "total", map[string]string{"location": "S2-389,S3-389"}, user); code(err) != "REPORT-0987" {
		t.Fatalf("a detail with no store column cannot be cut to two stores: got %v", err)
	}

	multi := map[string]bool{}
	for _, d := range ListReportDefinitions() {
		if d.ID == listID || d.ID == flatID || d.ID == reqID {
			multi[d.ID] = d.Params[0].Multi
		}
	}
	if !multi[listID] || multi[flatID] || multi[reqID] || reportRegistry[listID].Params[0].Multi {
		t.Fatalf("the report list marks a store filter that takes a list (and leaves the registry alone): %v, registry %v", multi, reportRegistry[listID].Params[0].Multi)
	}

	// A dashboard dataset: a store that has no stock adds nothing.
	admin := DatasetViewer{Role: "Admin", UserID: "admin"}
	one, err := RunDatasetQuery(tenantID, admin, DatasetQuery{Dataset: "stock_on_hand", Measures: []DatasetMeasure{countRows}, Store: "HO"})
	if err != nil {
		t.Fatalf("one store: %v", err)
	}
	two, err := RunDatasetQuery(tenantID, admin, DatasetQuery{Dataset: "stock_on_hand", Measures: []DatasetMeasure{countRows}, Store: "HO, ZZ-389"})
	if err != nil || fmt.Sprint(two.Rows) != fmt.Sprint(one.Rows) || two.Contract.Scope != "2 stores" {
		t.Fatalf("two stores: want %v and scope \"2 stores\", got %v %q (%v)", one.Rows, two.Rows, two.Contract.Scope, err)
	}
}
