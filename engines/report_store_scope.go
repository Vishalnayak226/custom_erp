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

// reportChosenStores (389.5, user 2026-12-01: "multi store selection ... it is
// everywhere of erp where store selection present") is a store filter naming
// several stores: the filter's key and the stores. A report's own query reads
// its store filter as one store, so RunReportContext runs such a report as
// "every store this user may see" and cuts the rows to the chosen stores, here
// once for every report instead of in each one's SQL. key is "" when no store
// filter names more than one store.
func reportChosenStores(d ReportDefinition, params map[string]string) (key string, stores []string) {
	for _, p := range d.Params {
		if !isReportStoreKey(p.Key) {
			continue
		}
		if list := splitStoreList(params[p.Key]); len(list) > 1 {
			return p.Key, list
		}
	}
	return "", nil
}

// oneStoreParams hands a store filter that names one store - written twice,
// or with a trailing comma from the picker - to the report's own query as
// that one code, which the query compares as written.
func oneStoreParams(d ReportDefinition, params map[string]string) map[string]string {
	var p map[string]string
	for _, rp := range d.Params {
		if !isReportStoreKey(rp.Key) {
			continue
		}
		raw := params[rp.Key]
		list := splitStoreList(raw)
		if len(list) != 1 || list[0] == raw {
			continue
		}
		if p == nil {
			p = make(map[string]string, len(params))
			for k, v := range params {
				p[k] = v
			}
		}
		p[rp.Key] = list[0]
	}
	if p == nil {
		return params
	}
	return p
}

// reportTakesStoreList is whether a report's rows carry the store to cut by.
func reportTakesStoreList(d ReportDefinition) bool {
	return reportStoreKey(d) != ""
}

// storeParamTakesList is whether a store filter may name several stores: the
// rows carry the store to cut by, and the filter is optional. A required
// store (planning, slotting) is the one store the report works out for, so
// it stays one. The report list marks such a filter (ReportParam.Multi) so
// the screen offers the store picker there and one store elsewhere.
func storeParamTakesList(d ReportDefinition, p ReportParam) bool {
	return isReportStoreKey(p.Key) && !p.Required && reportTakesStoreList(d)
}

// applyReportChosenStores narrows a run to the stores its filter names
// (389.5). It returns the params the report's query should read - the store
// filter blank, so the query reads every store - and the access the rows are
// then cut to. A report whose rows carry no store cannot be cut, and a
// required store is the one store the report works out for, so a list is
// refused there rather than read as no store at all. The stores were
// already checked against the user's own (checkReportStoreParams), so the
// chosen stores are inside what they may see.
func applyReportChosenStores(d ReportDefinition, params map[string]string) (map[string]string, StoreAccess, bool, error) {
	key, stores := reportChosenStores(d, params)
	if key == "" {
		return oneStoreParams(d, params), StoreAccess{}, false, nil
	}
	param := ReportParam{Key: key}
	for _, p := range d.Params {
		if p.Key == key {
			param = p
		}
	}
	if !storeParamTakesList(d, param) {
		msg := d.Label + " reads one store at a time: pick one store"
		if !param.Required {
			msg += ", or leave it blank for all"
		}
		return nil, StoreAccess{}, false, &ValidationError{Code: "GLOBAL-0002", SubFor: firstNonEmpty(param.Label, param.Key), Message: msg + "."}
	}
	p := make(map[string]string, len(params))
	for k, v := range params {
		p[k] = v
	}
	p[key] = ""
	chosen := StoreAccess{Stores: make(map[string]bool, len(stores))}
	for _, s := range stores {
		chosen.Stores[s] = true
	}
	return p, chosen, true, nil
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

// splitStoreList (389.5) is a store filter's stores: one code or a comma
// list, trimmed, each once. Dashboards and reports read a filter this way.
func splitStoreList(v string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
