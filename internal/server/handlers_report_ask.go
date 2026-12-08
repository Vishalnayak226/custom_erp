package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"wholeops_erp/engines"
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
	// ?hints=1 is the fill-in questions for what is typed so far (470.1): the
	// question is read, no report runs.
	if r.URL.Query().Get("hints") == "1" {
		hints, err := engines.AskSuggest(ctx, tenantID, role, userID, r.URL.Query().Get("q"))
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"hints": hints})
		return
	}
	answer, err := engines.AskQuestion(ctx, tenantID, role, userID, r.URL.Query().Get("q"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// handleListAskWords is Reports › Ask words (474.7): the client's own words
// and the questions Ask could not read. Admin only (route_capabilities.go).
func handleListAskWords(w http.ResponseWriter, r *http.Request) {
	words, unread, err := engines.ListAskWords(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Role"), r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"words": words, "unread": unread})
}

// handleSaveAskWord teaches Ask a word: {"word": "topp", "meaning": "top selling product"}.
func handleSaveAskWord(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Word    string `json:"word"`
		Meaning string `json:"meaning"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIError(w, r, "GLOBAL-0002", "")
		return
	}
	word, err := engines.SaveAskWord(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Role"), r.Header.Get("Resolved-User-ID"), req.Word, req.Meaning)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, http.StatusCreated, word)
}

// handleDeleteAskWord stops Ask reading a taught word.
func handleDeleteAskWord(w http.ResponseWriter, r *http.Request) {
	if err := engines.DeleteAskWord(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), r.PathValue("word")); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
