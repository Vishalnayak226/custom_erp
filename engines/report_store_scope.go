package engines

import (
	"fmt"
	"strings"
)

// Stage 75.3.3: store scope on reports, at the choke point every run goes
// through (RunReportContext - the report screen, exports, scheduled reports,
// dashboard tiles - and the drill-down). A user whose store access is not
// "All stores" (Stage 85), in a role with no company-wide store scope, sees
// only the rows of the stores they may work at, and a run or an export whose
// filter names another store is refused. Before this, a Store Manager's
// report showed every store's figures.
//
// A report's store sits under ReportDefinition.StoreKey; left empty, the first
// column named like a store is used; "-" marks a report with no store
// dimension (masters, company figures behind finance.statements), which is
// not cut.

// reportStoreKeys are the row / filter keys a store is carried under, in the
// order they are looked for.
var reportStoreKeys = []string{"location", "location_code", "store", "store_code", "warehouse", "warehouse_id", "warehouse_code", "from_warehouse", "from_store"}

func isReportStoreKey(key string) bool {
	for _, k := range reportStoreKeys {
		if k == key {
			return true
		}
	}
	return false
}

// reportStoreKey is the row field a report's store is in, or "".
func reportStoreKey(d ReportDefinition) string {
	if d.StoreKey == "-" {
		return ""
	}
	if d.StoreKey != "" {
		return d.StoreKey
	}
	for _, k := range reportStoreKeys {
		for _, c := range d.Columns {
			if c.Key == k {
				return k
			}
		}
	}
	return ""
}

// reportStoreScope reports whether this user's report rows are cut to their
// stores, and which. An empty userID is an internal run (a tile's count, a
// control total) and is not cut; a lookup failure cuts everything (fail
// closed).
func reportStoreScope(tenantID, role, userID string) (StoreAccess, bool) {
	if strings.TrimSpace(userID) == "" || HasFullAccess(role) || roleTemplateGrantsGlobalScope(role, ScopeLocation) {
		return StoreAccess{}, false
	}
	access, err := UserStoreAccess(tenantID, userID)
	if err != nil {
		return StoreAccess{Stores: map[string]bool{}}, true
	}
	if access.All {
		return access, false
	}
	return access, true
}

// checkReportStoreParams refuses filters naming a store the user may not see.
func checkReportStoreParams(d ReportDefinition, params map[string]string, access StoreAccess) error {
	for _, p := range d.Params {
		if !isReportStoreKey(p.Key) {
			continue
		}
		for _, v := range strings.Split(params[p.Key], ",") {
			if v = strings.TrimSpace(v); v != "" && !access.Allows(v) {
				return &ValidationError{Code: "REPORT-0987", SubFor: firstNonEmpty(p.Label, p.Key), Message: fmt.Sprintf("store %s is not one of the stores you may see", v)}
			}
		}
	}
	return nil
}

// filterReportRowsByStore keeps the rows of stores the user may see. A row
// with no store is dropped too: it cannot be shown to belong to theirs.
func filterReportRowsByStore(rows []map[string]interface{}, key string, access StoreAccess) []map[string]interface{} {
	out := rows[:0:0]
	for _, r := range rows {
		if v, ok := r[key]; ok && access.Allows(strings.TrimSpace(fmt.Sprint(v))) {
			out = append(out, r)
		}
	}
	return out
}

// reportStoreList is every store the user may see, for a query to cut by: the
// same stores filterReportRowsByStore keeps. Never nil, so a user with none
// matches no rows.
func reportStoreList(a StoreAccess) []string {
	out := a.List()
	if a.Home != "" && !a.Stores[a.Home] {
		out = append(out, a.Home)
	}
	return out
}

// ReportStoreCut is the store cut a store-limited user's report rows take, for
// the callers outside the report framework (157.4c: the old current-stock and
// sales-register endpoints). cut is false for a user who sees every store.
func ReportStoreCut(tenantID, role, userID string) (stores []string, cut bool) {
	if access, limited := reportStoreScope(tenantID, role, userID); limited {
		return reportStoreList(access), true
	}
	return nil, false
}

// reportSummedStores is what a report whose rows add up every store (348.4:
// Inventory Valuation, Stock Ageing) sums: its Store filter (one store or a
// comma list), else a store-limited user's stores. cut is false for every
// store; cut with no stores means no rows.
func reportSummedStores(params map[string]string, page ReportPage) (stores []string, cut bool) {
	for _, v := range strings.Split(params["location"], ",") {
		if v = strings.TrimSpace(v); v != "" {
			stores = append(stores, v)
		}
	}
	if len(stores) > 0 {
		return stores, true
	}
	if page.StoreCut {
		return page.Stores, true
	}
	return nil, false
}

// summedStoresPage is the RunPage of such a report (StoreKey "location"): run
// reads the rows of the stores in params["location"], so a store-limited user
// gets their stores' sums, not every store's rows cut away.
func summedStoresPage(run func(tenantID string, params map[string]string) ([]map[string]interface{}, error)) ReportRunPageFunc {
	return func(tenantID string, params map[string]string, page ReportPage) ([]map[string]interface{}, int, error) {
		stores, cut := reportSummedStores(params, page)
		if cut && len(stores) == 0 {
			return []map[string]interface{}{}, 0, nil
		}
		p := params
		if cut {
			p = map[string]string{}
			for k, v := range params {
				p[k] = v
			}
			p["location"] = strings.Join(stores, ",")
		}
		rows, err := run(tenantID, p)
		if err != nil {
			return nil, 0, err
		}
		if page.Limit <= 0 {
			page.Limit = len(rows)
		}
		return slicePage(rows, nil, false, &page), len(rows), nil
	}
}

// CheckReportStoreAccess is the up-front check an export makes before
// queueing (the run applies the same rule again).
func CheckReportStoreAccess(tenantID, reportID, role, userID string, params map[string]string) error {
	d, ok := reportRegistry[reportID]
	if !ok {
		return fmt.Errorf("unknown report %q", reportID)
	}
	if access, limited := reportStoreScope(tenantID, role, userID); limited {
		return checkReportStoreParams(d, params, access)
	}
	return nil
}
