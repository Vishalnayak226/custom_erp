package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"wholeops_erp/engines"
)

// Ask 331 (items 323.3, 323.6, 323.12, 323.13): the network planning run.
// Reading needs Supply Proposal read; running, reviewing and excluding need
// Supply Proposal update. Approving makes Draft POs and stock requests, so it
// also needs create on Purchase Order and Transfer Order. The figures pages
// (forecasts, safety check, lanes, lead times) are registered reports.

func handlePlanningRunNow(w http.ResponseWriter, r *http.Request) {
	if !rfqAllowed(w, r, "SupplyProposal", "update") {
		return
	}
	res, err := engines.RunPlanning(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), true)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

func handleListPlanningRuns(w http.ResponseWriter, r *http.Request) {
	if !rfqAllowed(w, r, "SupplyProposal", "read") {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	runs, err := engines.ListPlanningRuns(r.Header.Get("Resolved-Tenant-ID"), limit)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(runs)
}

func handleGetPlanningRun(w http.ResponseWriter, r *http.Request) {
	if !rfqAllowed(w, r, "SupplyProposal", "read") {
		return
	}
	run, err := engines.GetPlanningRun(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(run)
}

func handlePlanningReadiness(w http.ResponseWriter, r *http.Request) {
	if !rfqAllowed(w, r, "SupplyProposal", "read") {
		return
	}
	rep, err := engines.PlanningReadiness(r.Header.Get("Resolved-Tenant-ID"), r.URL.Query().Get("entity"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(rep)
}

func handlePlanningReadinessExclusion(clear bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !rfqAllowed(w, r, "SupplyProposal", "update") {
			return
		}
		var in engines.ReadinessExclusionInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
			return
		}
		tenant, user := r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID")
		var err error
		if clear {
			err = engines.ClearReadinessExclusion(tenant, user, in)
		} else {
			err = engines.ExcludeReadinessIssue(tenant, user, in)
		}
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	}
}

func handleRebuildDailyPosition(w http.ResponseWriter, r *http.Request) {
	if !rfqAllowed(w, r, "SupplyProposal", "update") {
		return
	}
	var in engines.RebuildPositionInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	job, err := engines.QueueDailyPositionRebuild(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), in)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"job_id": job})
}

func handleListPlanningLines(w http.ResponseWriter, r *http.Request) {
	if !rfqAllowed(w, r, "SupplyProposal", "read") {
		return
	}
	q := r.URL.Query()
	list, err := engines.ListPlanningProposals(r.Header.Get("Resolved-Tenant-ID"), q.Get("location"), q.Get("status"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(list)
}

func handleReviewPlanningLine(w http.ResponseWriter, r *http.Request) {
	if !rfqAllowed(w, r, "SupplyProposal", "update") {
		return
	}
	var in engines.PlanningReviewInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	p, err := engines.ReviewPlanningProposal(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), r.PathValue("id"), in)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(p)
}

func handleApprovePlanningLines(w http.ResponseWriter, r *http.Request) {
	if !rfqAllowed(w, r, "SupplyProposal", "update") || !rfqAllowed(w, r, "PurchaseOrder", "create") ||
		!rfqAllowed(w, r, "TransferOrder", "create") {
		return
	}
	var in engines.PlanningApproveInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	res, err := engines.ApprovePlanningProposals(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"),
		r.Header.Get("Resolved-Role"), in)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}
