package server

import (
	"net/http"
	"strconv"

	"wholeops_erp/engines"
)

// handleAuditorPack (item 340.7) sends the CA's zip for a financial year:
// GET /api/v1/finance/auditor-pack?year=2025-26 (empty = the current year).
func handleAuditorPack(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	data, name, err := engines.BuildAuditorPack(r.Context(), tenantID, r.Header.Get("Resolved-Role"),
		r.Header.Get("Resolved-User-ID"), r.URL.Query().Get("year"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", attachmentDisposition(name))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}
