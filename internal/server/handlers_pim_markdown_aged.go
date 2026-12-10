package server

import (
	"errors"
	"net/http"

	"wholeops_erp/engines"
)

// Item 496.8 (ask 496, smarter ERP phase 3a): Markdowns › From aged stock.
// One press drafts a markdown plan per store from its aged, weak-selling
// stock (engines/pim_markdown_aged_stock.go). It only drafts: a person edits
// and schedules each plan. It answers a role that may create a MarkdownPlan,
// for the stores that person may work at.
func handleMarkdownAgedStockDrafts(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Header.Get("Resolved-Purpose") == "extension" { // extension tokens skip the route check (middleware.go)
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Extension tokens cannot draft markdown plans")
		return
	}
	allowed, err := checkPermission(tenantID, r.Header.Get("Resolved-Role"), "MarkdownPlan", "create")
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if !allowed {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "You do not have permission to create markdown plans")
		return
	}
	access, err := engines.UserStoreAccess(tenantID, userID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to read your stores")
		return
	}
	res, err := engines.DraftAgedStockMarkdowns(tenantID, userID, access)
	if errors.Is(err, engines.ErrAgedMarkdownOff) {
		writeAPIErrorGeneric(w, r, http.StatusConflict, "Drafts from aged stock are switched off in Settings › Inventory")
		return
	}
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "The plans were not drafted")
		return
	}
	writeJSON(w, http.StatusOK, res)
}
