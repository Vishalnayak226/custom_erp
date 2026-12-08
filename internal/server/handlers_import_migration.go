package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"wholeops_erp/engines"
)

// 419.4-419.7: a migration (engines/import_migration.go) - another system's
// export read as a whole, recognised, then loaded through staged import
// batches. The page is Settings › Migration, for whoever may use the Setup
// Workbook (admin.setup-workbook). Loading also needs, on every record type
// the run would write, what a direct import needs there (create or update),
// so a migration cannot write what its user could not import by hand. A
// non-admin sees only the runs they started, as on the Setup Workbook.
// Extension tokens are refused everywhere.

// migrationUploadLimit is the request body a migration upload may send: the
// engine's 10 MB of files plus their multipart framing.
const migrationUploadLimit = engines.MigrationMaxBytes + 1<<20

func migrationRunOr404(w http.ResponseWriter, r *http.Request) (map[string]interface{}, bool) {
	run, err := engines.GetMigrationRun(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"))
	if err != nil || !swRunVisible(r, run) {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "No such migration.")
		return nil, false
	}
	return run, true
}

// migrationMayWrite checks the caller may import every record type the run
// would write.
func migrationMayWrite(w http.ResponseWriter, r *http.Request) bool {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	doctypes, err := engines.MigrationRunDoctypes(tenantID, r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return false
	}
	for _, dt := range doctypes {
		if !requireImportPermission(w, r, tenantID, r.Header.Get("Resolved-Role"), dt) {
			return false
		}
	}
	return true
}

func writeMigrationRun(w http.ResponseWriter, r *http.Request, run map[string]interface{}, err error) {
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(run)
}

// GET /api/v1/admin/migration/runs
func handleMigrationRuns(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	runs, err := engines.ListMigrationRuns(r.Header.Get("Resolved-Tenant-ID"))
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

// POST /api/v1/admin/migration/runs (multipart: one or more "file" parts) -
// keeps the upload and recognises it; nothing is written to the masters yet.
func handleMigrationRunCreate(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, migrationUploadLimit)
	if err := r.ParseMultipartForm(5 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeAPIErrorGeneric(w, r, http.StatusRequestEntityTooLarge, "The files are larger than 10 MB together - send the masters in smaller files.")
			return
		}
		writeAPIError(w, r, "GLOBAL-0007", "")
		return
	}
	defer r.MultipartForm.RemoveAll()
	var files []engines.MigrationFile
	for _, fh := range r.MultipartForm.File["file"] {
		f, err := fh.Open()
		if err != nil {
			writeAPIError(w, r, "GLOBAL-0007", "")
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, engines.MigrationMaxBytes+1))
		f.Close()
		if err != nil {
			writeAPIError(w, r, "GLOBAL-0007", "")
			return
		}
		files = append(files, engines.MigrationFile{Name: fh.Filename, Data: data})
	}
	if len(files) == 0 {
		writeAPIErrorDetail(w, r, "GLOBAL-0002", "file", "Choose the files to migrate.")
		return
	}
	run, err := engines.StartMigrationRun(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Username"), files)
	if err == nil {
		w.WriteHeader(http.StatusCreated)
	}
	writeMigrationRun(w, r, run, err)
}

// GET /api/v1/admin/migration/runs/{id}
func handleMigrationRun(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if run, ok := migrationRunOr404(w, r); ok {
		_ = json.NewEncoder(w).Encode(run)
	}
}

// POST /api/v1/admin/migration/runs/{id}/detect {choices} - recognise the
// upload again with what the owner changed: a part's record type, a column,
// a value for every row.
func handleMigrationRunDetect(w http.ResponseWriter, r *http.Request) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := migrationRunOr404(w, r); !ok {
		return
	}
	var in struct {
		Choices map[string]engines.MigrationChoice `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeAPIError(w, r, "GLOBAL-0007", "")
		return
	}
	run, err := engines.DetectMigrationRun(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), in.Choices)
	writeMigrationRun(w, r, run, err)
}

// POST /api/v1/admin/migration/runs/{id}/confirm - make the missing masters
// that can be made and start loading.
func handleMigrationRunConfirm(w http.ResponseWriter, r *http.Request) {
	migrationStep(w, r, engines.ConfirmMigrationRun)
}

// POST /api/v1/admin/migration/runs/{id}/continue - the next step of a
// loading run; the page calls it until the run is done.
func handleMigrationRunContinue(w http.ResponseWriter, r *http.Request) {
	migrationStep(w, r, engines.ContinueMigrationRun)
}

func migrationStep(w http.ResponseWriter, r *http.Request, step func(ctx context.Context, tenantID, id, userID, role string) (map[string]interface{}, error)) {
	if refuseExtensionToken(w, r) {
		return
	}
	if _, ok := migrationRunOr404(w, r); !ok || !migrationMayWrite(w, r) {
		return
	}
	run, err := step(r.Context(), r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), r.Header.Get("Resolved-User-ID"), r.Header.Get("Resolved-Role"))
	writeMigrationRun(w, r, run, err)
}
