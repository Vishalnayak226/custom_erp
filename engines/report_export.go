package engines

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 20.37: async/scheduled export for heavy reports, reusing the
// existing outbox-style ticker/worker pattern (engines/outbox.go,
// patchintake.go) rather than a new job-queue dependency. A ReportExportJob
// is created Pending and returned immediately; the worker below runs the
// actual report and stores the generated CSV directly in the job's own
// JSONB document - the same "no new file-storage mechanism" trick
// Stage 15.2's ImportJob.error_csv already uses.

// asyncReportWorkerBatchSize (BLD-046) bounds how many due items one
// schema's tick of a bespoke report-shaped worker (this file,
// scheduled_reports.go, dashboard.go, pim_export_schedule.go) processes at
// once. Without it, one tenant with a large backlog can make its own single
// tick take arbitrarily long before the loop moves on to the next schema -
// this doesn't add real concurrency (each of these workers still runs
// strictly sequentially, one goroutine, matching every existing ticker in
// this codebase - see StartOutboxWorker et al.), it bounds worst-case work
// per tick so no schema can starve the others for more than one batch's
// worth of processing time. Matches jobrunner.go's jobClaimBatchSize
// precedent; the rest still accumulates and gets picked up next tick.
const asyncReportWorkerBatchSize = 25

// CreateReportExportJob queues a report to run in the background and
// returns the job id immediately - the point of "async" for a report heavy
// enough that running it inline would block the request.
func CreateReportExportJob(tenantID, reportID, role string, params map[string]string, userID string) (string, error) {
	def, ok := reportRegistry[reportID]
	if !ok {
		return "", fmt.Errorf("unknown report %q", reportID)
	}
	if err := RequireModules(tenantID, "reports", def.ModuleKey); err != nil {
		return "", err
	}
	// Stage 75.3.3: refused now, not when the job runs, if it asks for a
	// store the requester may not see.
	if err := CheckReportStoreAccess(tenantID, reportID, role, userID, params); err != nil {
		return "", err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return "", err
	}
	jobID := NewDocID("RPTEXP")
	data := map[string]interface{}{
		"id": jobID, "code": jobID, "report_id": reportID, "requested_role": role, "requested_by": userID, // requested_by: Stage 75.3.3 store scope
		"params": string(paramsJSON), "status": "Pending",
	}
	marshaled, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	if _, err := db.DB.Exec(fmt.Sprintf(
		`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'ReportExportJob', $2, 'Pending', $3)`, schema),
		jobID, marshaled, userID); err != nil {
		return "", err
	}
	return jobID, nil
}

// GetReportExportJob returns a job's current status, (once Completed) its
// generated CSV, and (once Failed) the REPORT-0285 code processReportExportJobs
// tagged on it.
func GetReportExportJob(tenantID, jobID string) (status string, csvBytes []byte, code string, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", nil, "", err
	}
	var dataStr string
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'ReportExportJob' AND id = $1`, schema), jobID).Scan(&dataStr); err != nil {
		return "", nil, "", fmt.Errorf("export job not found: %v", err)
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return "", nil, "", err
	}
	reportID, _ := data["report_id"].(string)
	def, ok := reportRegistry[reportID]
	if !ok {
		return "", nil, "", fmt.Errorf("unknown report %q", reportID)
	}
	if err := RequireModules(tenantID, "reports", def.ModuleKey); err != nil {
		return "", nil, "", err
	}
	status, _ = data["status"].(string)
	code, _ = data["code"].(string)
	// Stage 49.8.2: a revoked export, or one past its expiry, is gone for
	// its link's purposes even before the hourly sweep removes the row.
	if status == "Revoked" || reportExportExpired(data) {
		return "", nil, "", fmt.Errorf("export job not found: the export has expired or was revoked")
	}
	if csvStr, ok := data["csv"].(string); ok {
		csvBytes = []byte(csvStr)
	}
	return status, csvBytes, code, nil
}

// StartReportExportWorker polls every tenant schema for Pending
// ReportExportJob documents and runs them, same ticker shape as
// StartOutboxWorker/StartPatchIntakeWorker.
func StartReportExportWorker(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !IsSchedulerLeader() { // 134.7: one server runs each sweep
					continue
				}
				if db.DB == nil {
					continue
				}
				schemas, err := sweepTenantSchemas("reports")
				if err != nil {
					log.Printf("[REPORT_EXPORT] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range dueSchemas(schemas, "documents", reportExportDueWhere) {
					processReportExportJobs(ctx, schema)
				}
			}
		}
	}()
}

// reportExportDueWhere is the export jobs a tick runs; dueSchemas asks every
// client the same question first (283.2).
const reportExportDueWhere = `doctype = 'ReportExportJob' AND status = 'Pending'`

// BLD-046: takes the worker's ctx so a shutting-down process abandons an
// in-flight run instead of finishing one whose result nobody will collect.
// The job/schedule row is left untouched and is reclaimed on the next tick.
func processReportExportJobs(ctx context.Context, schema string) {
	// BLD-046: resolved once per tick, before touching any job, so a
	// resolution failure skips this schema's whole tick rather than running
	// every job against the wrong (tenant_default) settings/entitlements -
	// see the same fix in scheduled_reports.go/dashboard.go, all three of
	// which previously passed schema itself as tenantID into RunReport.
	// GetTenantSchema(schema) would find zero rows (schema is never a valid
	// tenant_id) and silently fall back to tenant_default, so every async
	// report export/scheduled report/dashboard digest was checking
	// tenant_default's row cap and module entitlements regardless of which
	// tenant actually queued the job.
	tenantID, err := tenantIDForSchema(schema)
	if err != nil {
		log.Printf("[REPORT_EXPORT] could not resolve tenant for schema %s: %v", schema, err)
		return
	}
	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT id, data FROM %s.documents WHERE `+reportExportDueWhere+` ORDER BY created_at LIMIT $1`, schema),
		asyncReportWorkerBatchSize)
	if err != nil {
		LogBackgroundJobError("REPORT_EXPORT", "query", schema, err)
		return
	}
	type pendingJob struct {
		id   string
		data map[string]interface{}
	}
	var jobs []pendingJob
	for rows.Next() {
		var id, dataStr string
		if err := rows.Scan(&id, &dataStr); err != nil {
			continue
		}
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
			// 24.18: a nil data map would otherwise panic later in this
			// same function ("assignment to entry in nil map" on
			// job.data["status"] = newStatus) - an unrecovered panic inside
			// this background worker's goroutine would crash the whole
			// process, not just fail one job. Substitute an empty map so
			// the job still runs (and gets marked Failed via RunReport's
			// own error path) instead.
			log.Printf("[REPORT_EXPORT] corrupt ReportExportJob %s: %v", id, err)
			data = map[string]interface{}{}
		}
		jobs = append(jobs, pendingJob{id: id, data: data})
	}
	if err := rows.Err(); err != nil {
		log.Printf("processReportExportJobs: rows: %v", err)
	}
	rows.Close()

	for _, job := range jobs {
		reportID, _ := job.data["report_id"].(string)
		role, _ := job.data["requested_role"].(string)
		paramsStr, _ := job.data["params"].(string)
		var params map[string]string
		if err := json.Unmarshal([]byte(paramsStr), &params); err != nil {
			log.Printf("[REPORT_EXPORT] corrupt params for job %s: %v", job.id, err)
		}

		newStatus := "Completed"
		csvText := ""
		requestedBy, _ := job.data["requested_by"].(string) // Stage 75.3.3: cut to the requester's stores
		def, resultRows, _, err := RunReportContext(withReportExport(ctx), tenantID, reportID, role, requestedBy, params)
		if err != nil {
			// REPORT-0285 ("Export job failed") is this async path's own
			// distinct catalog code, deliberately separate from REPORT-0162
			// ("Report generation failed") which RunReport itself attaches
			// for the *synchronous* handleRunReport caller - same
			// underlying def.Run() error, different surfaced scenario
			// depending on which path hit it.
			newStatus = "Failed"
			job.data["error"] = err.Error()
			job.data["code"] = "REPORT-0285"
		} else {
			csvText, err = reportRowsToCSV(*def, resultRows)
			if err != nil {
				newStatus = "Failed"
				job.data["error"] = err.Error()
				job.data["code"] = "REPORT-0285"
			} else {
				job.data["csv"] = csvText
			}
		}
		job.data["status"] = newStatus
		// Stage 49.8.2: the download link is short-lived - it stops working
		// at the export retention (the sweep deletes the row on the same
		// clock) and can be revoked earlier (CancelReportExportJob).
		job.data["expires_at"] = time.Now().Add(time.Duration(reportExportRetentionDays(tenantID)) * 24 * time.Hour).UTC().Format(time.RFC3339)
		marshaled, err := json.Marshal(job.data)
		if err != nil {
			log.Printf("[REPORT_EXPORT] marshal failed for job %s: %v", job.id, err)
			continue
		}
		if _, err := db.DB.Exec(fmt.Sprintf(
			`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'ReportExportJob' AND id = $3`, schema),
			marshaled, newStatus, job.id); err != nil {
			log.Printf("[REPORT_EXPORT] update failed for job %s: %v", job.id, err)
		} else if newStatus == "Completed" {
			NotifyLongJobDone(tenantID, requestedBy, "Export", reportID, len(resultRows)) // Stage 146.4.6(f)
		}
	}
}

// reportRowsToCSV renders a report's rows as CSV using its own column
// metadata for header labels and a stable column order (map iteration
// order is undefined in Go, so a report's declared Columns order is what
// keeps the exported CSV's columns consistent run to run).
func reportRowsToCSV(def ReportDefinition, rows []map[string]interface{}) (string, error) {
	var buf bytes.Buffer
	w := newSafeCSVWriter(&buf)
	headers := make([]string, len(def.Columns))
	keys := make([]string, len(def.Columns))
	for i, c := range def.Columns {
		headers[i] = c.Label
		keys[i] = c.Key
	}
	if err := w.Write(headers); err != nil {
		return "", err
	}
	for _, row := range rows {
		record := make([]string, len(keys))
		for i, k := range keys {
			record[i] = reportCellText(row[k])
		}
		if err := w.Write(record); err != nil {
			return "", err
		}
	}
	w.Flush()
	return buf.String(), nil
}

// reportCellText is how one report cell reads in a CSV or Excel file
// (424.1): an empty value is a blank cell, never "<nil>", and a number keeps
// its plain digits (1500000, not 1.5e+06).
func reportCellText(v interface{}) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(t), 'f', -1, 32)
	}
	return fmt.Sprintf("%v", v)
}

// reportCodeColumnWords mark a column whose digits are a code, not an
// amount: Excel would drop a barcode's leading zero or show a phone number
// as 9.88E+09, so such a column stays text in the Excel download.
var reportCodeColumnWords = []string{"code", "barcode", "ean", "sku", "phone", "mobile", "pin", "gstin", "pan", "hsn", "no", "no.", "number", "id", "account", "ifsc", "ref", "reference", "upc", "imei", "serial"}

func reportCodeColumn(label string) bool {
	for _, w := range strings.Fields(strings.ToLower(strings.NewReplacer("_", " ", "/", " ", "#", " no ").Replace(label))) {
		for _, c := range reportCodeColumnWords {
			if w == c {
				return true
			}
		}
	}
	return false
}

// reportExportNumber reads an exported cell as a number Excel can add up:
// plain digits only, no leading zero (a code) and at most 15 significant
// digits (beyond that Excel rounds).
func reportExportNumber(cell string) (float64, bool) {
	t := strings.TrimSpace(cell)
	if t == "" || t != cell {
		return 0, false
	}
	digits := strings.TrimPrefix(t, "-")
	whole, frac, _ := strings.Cut(digits, ".")
	if whole == "" || len(whole)+len(frac) > 15 || (len(whole) > 1 && whole[0] == '0') {
		return 0, false
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(t, 64)
	return f, err == nil
}

// ReportExportCSVToXLSX turns a finished export's stored CSV into an Excel
// workbook at download time (424.2), so one stored file serves both formats.
// The header row is bold and stays in view, amounts become numbers, and the
// apostrophe the CSV puts before a cell that starts like a formula is dropped
// (an Excel text cell is never run as a formula).
func ReportExportCSVToXLSX(csvBytes []byte, sheetName string) ([]byte, error) {
	r := csv.NewReader(bytes.NewReader(csvBytes))
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	sheet := XLSXSheet{Name: sheetName, FreezeRows: 1}
	var codeCol []bool
	for i, rec := range records {
		row := make([]XLSXCell, len(rec))
		for j, cell := range rec {
			if strings.HasPrefix(cell, "'") && sanitizeCSVCell(cell[1:]) == cell {
				cell = cell[1:]
			}
			if j >= len(sheet.ColWidths) {
				sheet.ColWidths = append(sheet.ColWidths, 8)
			}
			if w := float64(len([]rune(cell))) + 2; w > sheet.ColWidths[j] {
				sheet.ColWidths[j] = w
				if w > 50 {
					sheet.ColWidths[j] = 50
				}
			}
			if i == 0 {
				row[j] = XLSXCell{Text: cell, Header: true}
				codeCol = append(codeCol, reportCodeColumn(cell))
				continue
			}
			if j >= len(codeCol) || !codeCol[j] {
				if f, ok := reportExportNumber(cell); ok {
					row[j] = XLSXCell{Num: f, IsNum: true, Plain: !strings.Contains(cell, ".")}
					continue
				}
			}
			row[j] = XLSXCell{Text: cell}
		}
		sheet.Rows = append(sheet.Rows, row)
	}
	return WriteXLSX(sheet)
}

// SweepReportExportJobRetention (BLD-046) deletes terminal (Completed/
// Failed) ReportExportJob documents older than the retention window -
// mirrors SweepJobRunnerRetention (jobrunner.go). A ReportExportJob's
// generated CSV lives inside its own JSONB document (this file's own top
// comment: "no new file-storage mechanism"), and nothing previously swept
// it - an export a tenant never downloads sat there forever, growing the
// documents table without bound.
func SweepReportExportJobRetention(tenantID string) (int64, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	// 49.18.2: batched, and nothing while the tenant is under legal hold.
	return retentionDelete(tenantID, schema, "documents",
		`doctype = 'ReportExportJob' AND status IN ('Completed', 'Failed', 'Revoked')
		  AND updated_at < CURRENT_TIMESTAMP - ($1 || ' days')::interval`, reportExportRetentionDays(tenantID))
}

// reportExportRetentionDays is platform.report_export_retention_days with
// its 7-day default - the one clock the sweep and the link expiry share.
func reportExportRetentionDays(tenantID string) int {
	if days := GetSettingInt(tenantID, "platform.report_export_retention_days"); days > 0 {
		return days
	}
	return 7
}

// reportExportExpired reads the expiry an export was stamped with at
// completion; a job from before expiries were stamped never expires here
// (the sweep still removes it).
func reportExportExpired(data map[string]interface{}) bool {
	raw, _ := data["expires_at"].(string)
	if raw == "" {
		return false
	}
	at, err := time.Parse(time.RFC3339, raw)
	return err == nil && time.Now().After(at)
}

// StartReportExportRetentionSweeper keeps ReportExportJob documents bounded
// - same hourly cadence as StartJobRunnerRetentionSweeper. Does not attempt
// lease-based crash recovery for a job stuck mid-run (unlike jobrunner.go) -
// processReportExportJobs always transitions a claimed job to Completed or
// Failed in the same tick, so the only way one stays Pending indefinitely is
// a process crash between claim and write-back, a narrow window this
// bespoke ticker accepts rather than rebuilding jobrunner.go's lease
// machinery for it; migrating this worker onto jobrunner.go (47.11.4) is
// the real fix for that, not a surgical addition here.
func StartReportExportRetentionSweeper(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !IsSchedulerLeader() { // 134.7: one server runs each sweep
					continue
				}
				if db.DB == nil {
					continue
				}
				schemas, err := listRegisteredTenantSchemas("reports")
				if err != nil {
					log.Printf("[REPORT_EXPORT-SWEEP] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					tenantID, idErr := tenantIDForSchema(schema)
					if idErr != nil {
						continue
					}
					if _, err := SweepReportExportJobRetention(tenantID); err != nil {
						LogBackgroundJobError("REPORT_EXPORT-SWEEP", "sweep", schema, err)
					}
				}
			}
		}
	}()
}
