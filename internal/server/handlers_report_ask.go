package server

import (
	"context"
	"net/http"
	"time"

	"custom_erp/engines"
)

// handleReportAsk answers a question about the business from the user's own
// reports (items 348.1 and 348.2): GET /api/v1/reports/ask?q=... No AI model
// runs; engines.AskQuestion reads the question by rules and runs the closest
// report with this user's role, stores and field masking.
func handleReportAsk(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	userID := r.Header.Get("Resolved-User-ID")
	// A strategy question runs a few reports; none may hold the request open long.
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	answer, err := engines.AskQuestion(ctx, tenantID, role, userID, r.URL.Query().Get("q"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}
