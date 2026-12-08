package server

import (
	"encoding/json"
	"net/http"
	"wholeops_erp/engines"
)

// handleDecideApprovalBatch (item 340.1) decides the frozen list of waiting
// approvals the approver ticked, as one batch - see engines.DecideApprovalBatch.
// Registered command-keyed, so a retried click answers the first result.
func handleDecideApprovalBatch(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	userID := r.Header.Get("Resolved-User-ID")
	location := r.Header.Get("Resolved-Location")
	var req struct {
		Decision string                      `json:"decision"`
		Comment  string                      `json:"comment"`
		Items    []engines.ApprovalBatchItem `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Decision == "" || len(req.Items) == 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'decision' and 'items' are required")
		return
	}
	batch, err := engines.DecideApprovalBatch(tenantID, req.Items, userID, role, location, req.Decision, req.Comment, r.Header.Get("Resolved-Correlation-ID"))
	if err != nil {
		if verr, ok := err.(*engines.ValidationError); ok && verr.Code != "" {
			writeAPIErrorDetail(w, r, verr.Code, verr.SubFor, verr.Message)
			return
		}
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(batch)
}
