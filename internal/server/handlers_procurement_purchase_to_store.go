package server

import (
	"encoding/json"
	"net/http"

	"wholeops_erp/engines"
)

// Ask 474 (474.8): Procurement › Purchase to Store. A file becomes one Draft
// purchase order; the job then shows each next step and who does it
// (engines/procurement_purchase_to_store.go). Each route checks the role's
// own permission on the document it reads or makes.

func purchaseJobAllowed(w http.ResponseWriter, r *http.Request, doctype, action string) bool {
	ok, err := checkPermission(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Role"), doctype, action)
	if err != nil || !ok {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return false
	}
	return true
}

// handleListPurchaseJobs is the list page: GET /api/v1/procurement/purchase-jobs.
func handleListPurchaseJobs(w http.ResponseWriter, r *http.Request) {
	if !purchaseJobAllowed(w, r, "PurchaseOrder", "read") {
		return
	}
	jobs, err := engines.ListPurchaseJobs(r.Header.Get("Resolved-Tenant-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"jobs": jobs})
}

// handlePurchaseJobUpload checks the file (dry_run=true) or starts the job:
// multipart form with file, vendor, warehouse and store.
func handlePurchaseJobUpload(w http.ResponseWriter, r *http.Request) {
	if !purchaseJobAllowed(w, r, "PurchaseOrder", "create") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 9<<20)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Send the file as multipart form data, up to 8 MB")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Choose the file")
		return
	}
	defer file.Close()
	in := engines.PurchaseJobInput{Vendor: r.FormValue("vendor"), Warehouse: r.FormValue("warehouse"), Store: r.FormValue("store"), FileName: hdr.Filename}
	dry := r.FormValue("dry_run") == "true"
	res, err := engines.PurchaseJobFromFile(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), in, file, dry)
	if err != nil {
		if res != nil && len(res.Problems) > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(res)
			return
		}
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	status := http.StatusOK
	if !dry && !res.Existing {
		status = http.StatusCreated
	}
	writeJSON(w, status, res)
}

// handleGetPurchaseJob is one job with its steps.
func handleGetPurchaseJob(w http.ResponseWriter, r *http.Request) {
	if !purchaseJobAllowed(w, r, "PurchaseOrder", "read") {
		return
	}
	job, err := engines.GetPurchaseJob(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

// handlePurchaseJobTransfer makes the job's Draft transfer to the store.
func handlePurchaseJobTransfer(w http.ResponseWriter, r *http.Request) {
	if !purchaseJobAllowed(w, r, "TransferOrder", "create") {
		return
	}
	job, err := engines.MakePurchaseJobTransfer(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, http.StatusOK, job)
}
