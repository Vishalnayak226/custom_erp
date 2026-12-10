package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"wholeops_erp/engines"
)

// Item 496.6 (ask 496, smarter ERP phase 1): just before a save, the screen
// asks whether a value is far from its own history (engines/doc_unusual_values.go).
// The answer is a list of warnings the screen shows as "Save anyway?"; it
// never refuses a save, and the save itself does not call it.
//
// It answers only a role that may create or change the doctype, because the
// warnings quote ranges from earlier documents of that kind.
func handleDocUnusualCheck(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	if r.Header.Get("Resolved-Purpose") == "extension" { // extension tokens skip the route check (middleware.go)
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Extension tokens cannot ask for save warnings")
		return
	}
	var body struct {
		Doctype string                 `json:"doctype"`
		ID      string                 `json:"id"` // the document being edited, never its own history
		Doc     map[string]interface{} `json:"doc"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Doc == nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	doctype := strings.TrimSpace(body.Doctype)
	if !engines.UnusualCheckDoctype(doctype) {
		writeJSON(w, http.StatusOK, map[string]interface{}{"warnings": []engines.UnusualValue{}})
		return
	}
	// A role that may read, create or change the doctype already sees the
	// documents these ranges come from (a store manager receives GRNs on its
	// own screen without the doctype's create right).
	allowed, err := false, error(nil)
	for _, action := range []string{"create", "update", "read"} {
		if allowed, err = checkPermission(tenantID, role, doctype, action); err != nil || allowed {
			break
		}
	}
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if !allowed {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "You do not have permission to save this kind of document")
		return
	}
	warnings, err := engines.CheckUnusualValues(tenantID, r.Header.Get("Resolved-User-ID"), doctype, strings.TrimSpace(body.ID), body.Doc)
	if err != nil {
		// A hint only: a failed lookup must never stand between a user and a save.
		warnings = nil
	}
	if warnings == nil {
		warnings = []engines.UnusualValue{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"warnings": warnings})
}
