package server

import (
	"encoding/json"
	"net/http"

	"wholeops_erp/engines"
)

// handleFinanceDryRun (item 340.16) answers what a document waiting for
// approval would post, or has posted, without posting it: the approval
// drawer's Dr / Cr (340.15). It follows the document's own read rule, as the
// approval history does, and a missing document answers as a hidden one.
func handleFinanceDryRun(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	doctype := r.URL.Query().Get("doctype")
	documentID := r.URL.Query().Get("document_id")
	if doctype == "" || documentID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameters 'doctype' and 'document_id' are required")
		return
	}
	rule, ok := newDocumentReadRule(w, r, tenantID, doctype)
	if !ok {
		return
	}
	docs, err := engines.LoadAttachmentParents(tenantID, doctype, []string{documentID})
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	doc, found := docs[documentID]
	if !found || !rule.visible(doc.Data) {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return
	}
	res, err := engines.DryRunEntry(tenantID, doctype, documentID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}
