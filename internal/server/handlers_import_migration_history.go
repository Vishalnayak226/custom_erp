package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"wholeops_erp/engines"
)

// 419.8 (ask 437): Settings › Migration history - the old system's past
// documents posted from a start date to the cut-over, tied out against its
// closing figures, and the periods locked (engines/import_migration_history.go).
// Every route is for whoever may use the Setup Workbook (admin.setup-workbook),
// as the masters migration is; posting, the closing figures, taking the old
// stock values and finishing also need finance.post, since they write the
// ledgers and close periods. A non-admin sees only the runs they started.
// Extension tokens are refused everywhere.

const historyUploadLimit = engines.HistoryMaxBytes + 1<<20

func historyRunOr404(w http.ResponseWriter, r *http.Request) (map[string]interface{}, bool) {
	run, err := engines.GetHistoryRun(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"))
	if err != nil || !swRunVisible(r, run) {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "No such history run.")
		return nil, false
	}
	return run, true
}

// historyMayPost is finance.post (or full access): posting history writes the
// ledgers and stock, and finishing closes periods.
func historyMayPost(w http.ResponseWriter, r *http.Request) bool {
	role := r.Header.Get("Resolved-Role")
	if engines.HasFullAccess(role) || engines.RoleHasCapability(role, "finance.post") {
		return true
	}
	writeAPIError(w, r, "GLOBAL-0011", "")
	return false
}

func writeHistoryRun(w http.ResponseWriter, r *http.Request, run map[string]interface{}, err error) {
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(run)
}

// historyFiles reads a multipart request's "file" parts.
func historyFiles(w http.ResponseWriter, r *http.Request) ([]engines.MigrationFile, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, historyUploadLimit)
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeAPIErrorGeneric(w, r, http.StatusRequestEntityTooLarge, "The files are larger than 20 MB together - zip them, or send a year at a time.")
			return nil, false
		}
		writeAPIError(w, r, "GLOBAL-0007", "")
		return nil, false
	}
	var files []engines.MigrationFile
	for _, fh := range r.MultipartForm.File["file"] {
		f, err := fh.Open()
		if err != nil {
			writeAPIError(w, r, "GLOBAL-0007", "")
			return nil, false
		}
		data, err := io.ReadAll(io.LimitReader(f, engines.HistoryMaxBytes+1))
		f.Close()
		if err != nil {
			writeAPIError(w, r, "GLOBAL-0007", "")
			return nil, false
		}
		files = append(files, engines.MigrationFile{Name: fh.Filename, Data: data})
	}
	if len(files) == 0 {
		writeAPIErrorDetail(w, r, "GLOBAL-0002", "file", "Choose the file.")
		return nil, false
	}
	return files, true
}

// GET /api/v1/admin/migration/history
func handleHistoryRuns(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	runs, err := engines.ListHistoryRuns(r.Header.Get("Resolved-Tenant-ID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	visible := make([]map[string]interface{}, 0, len(runs))
	for _, run := range runs {
		if swRunVisible(r, run) {
			visible = append(visible, run)
		}
	}
	_ = json.NewEncoder(w).Encode(visible)
}

// POST /api/v1/admin/migration/history (multipart: start_date, cutover_date,
// one or more "file" parts) - keeps the day book and checks it; nothing posts.
func handleHistoryRunCreate(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	files, ok := historyFiles(w, r)
	if !ok {
		return
	}
	defer r.MultipartForm.RemoveAll()
	run, err := engines.StartHistoryRun(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Username"),
		r.FormValue("start_date"), r.FormValue("cutover_date"), files)
	if err == nil {
		w.WriteHeader(http.StatusCreated)
	}
	writeHistoryRun(w, r, run, err)
}

// GET /api/v1/admin/migration/history/{id}
func handleHistoryRun(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if run, ok := historyRunOr404(w, r); ok {
		_ = json.NewEncoder(w).Encode(run)
	}
}

// POST /api/v1/admin/migration/history/{id}/check {choices} - check again
// with the owner's accounts, classes, items and locations.
func handleHistoryRunCheck(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := historyRunOr404(w, r); !ok {
		return
	}
	var in struct {
		Choices engines.HistoryChoices `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeAPIError(w, r, "GLOBAL-0007", "")
		return
	}
	run, err := engines.CheckHistoryRun(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), in.Choices)
	writeHistoryRun(w, r, run, err)
}

// POST /api/v1/admin/migration/history/{id}/discard - a run that posted nothing.
func handleHistoryRunDiscard(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := historyRunOr404(w, r); !ok {
		return
	}
	run, err := engines.DiscardHistoryRun(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"))
	writeHistoryRun(w, r, run, err)
}

// POST /api/v1/admin/migration/history/{id}/post - the next documents, for
// up to 20 seconds; the page calls it until the run is posted.
func handleHistoryRunPost(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := historyRunOr404(w, r); !ok || !historyMayPost(w, r) {
		return
	}
	// Idempotent per document in the engine: each past document's id is a
	// hash of its date, type and number, its GL rows carry the posting key
	// MigratedVoucher:<id>:HISTORY, and one already posted is skipped, so a
	// retry or a second poster never posts it twice.
	run, err := engines.PostHistoryRun(r.Context(), r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), r.Header.Get("Resolved-User-ID"))
	writeHistoryRun(w, r, run, err)
}

// POST /api/v1/admin/migration/history/{id}/closing (multipart: "file") -
// the old system's closing trial balance and stock summary; ties out.
func handleHistoryRunClosing(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := historyRunOr404(w, r); !ok || !historyMayPost(w, r) {
		return
	}
	files, ok := historyFiles(w, r)
	if !ok {
		return
	}
	defer r.MultipartForm.RemoveAll()
	run, err := engines.SetHistoryClosing(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), files[0].Name, files[0].Data)
	writeHistoryRun(w, r, run, err)
}

// POST /api/v1/admin/migration/history/{id}/stock-values - take the old
// books' closing value where only the value differs.
func handleHistoryRunStockValues(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := historyRunOr404(w, r); !ok || !historyMayPost(w, r) {
		return
	}
	// Idempotent: each SKU's rate is set to the old closing value over its
	// quantity, not adjusted by it, so a retry sets the same rate again.
	run, err := engines.UseSourceStockValues(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), r.Header.Get("Resolved-User-ID"))
	writeHistoryRun(w, r, run, err)
}

// POST /api/v1/admin/migration/history/{id}/finish - tie out; when every
// ledger and SKU agrees, carry the open bills and lock the periods.
func handleHistoryRunFinish(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := historyRunOr404(w, r); !ok || !historyMayPost(w, r) {
		return
	}
	run, err := engines.FinishHistoryRun(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), r.Header.Get("Resolved-User-ID"))
	writeHistoryRun(w, r, run, err)
}

// GET /api/v1/admin/migration/history/{id}/documents?q= - past documents by
// number, party or type (50 at most).
func handleHistoryRunDocuments(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := historyRunOr404(w, r); !ok {
		return
	}
	docs, err := engines.SearchHistoryVouchers(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), r.URL.Query().Get("q"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(docs)
}
