package server

import (
	"net/http"
	"strings"

	"wholeops_erp/engines"
)

// handlePOSBoughtTogether - GET /api/v1/pos/bought-together?store=&sku=
// (item 496.10, ask 496 smarter ERP phase 4): up to three items often on the
// same paid bills as the one just scanned, in the store's group. The till
// asks after the line is on the bill and shows them as chips; it never waits
// for them. Empty when the till's suggestions are off, the counts are not
// ready yet, or the store is not one the person works at.
func handlePOSBoughtTogether(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Resolved-Purpose") == "extension" { // extension tokens skip the route check (middleware.go)
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Extension tokens cannot read till suggestions")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	store := strings.TrimSpace(r.URL.Query().Get("store"))
	sku := strings.TrimSpace(r.URL.Query().Get("sku"))
	chips := []engines.PairChip{}
	if store != "" && sku != "" {
		if access, err := engines.UserStoreAccess(tenantID, r.Header.Get("Resolved-User-ID")); err == nil && access.Allows(store) {
			chips = engines.BoughtTogether(tenantID, store, sku)
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"items": chips})
}
