package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Stage 25.8: DEPLOY-0204..0210 / DR-0211..0214 (Production Mandatory tier,
// outside the 187-code Mature-ERP recount) had nothing to attach to -
// manage.ps1/promote.ps1 already do real build/release/backup/restore/
// restore-drill work, but never reported outcomes back through the HTTP
// API. Both handlers are HR/Admin-only, matching every other ops-visibility
// endpoint (handleVerifyAuditLogChain, handleRolePermissions). Both read
// from control-plane tables (public.deployments, public.ops_run_log) that
// live in dev's own database regardless of which environment a row is
// about - same reasoning promote.ps1's own header comment gives for
// public.deployments/public.schema_migrations.

type deploymentStatusRow struct {
	Environment string  `json:"environment"`
	GitCommit   string  `json:"git_commit"`
	AppVersion  string  `json:"app_version"`
	PromotedBy  string  `json:"promoted_by"`
	PromotedAt  string  `json:"promoted_at"`
	BuildStatus string  `json:"build_status"`
	Notes       string  `json:"notes"`
	Code        *string `json:"code,omitempty"`
	Message     *string `json:"message,omitempty"`
}

// deployBuildStatusCode maps public.deployments.build_status/notes to the
// nearest DEPLOY-02xx catalog scenario. "passed" and "rolled_back" are
// resolved/informational states, not failures, so they get no code - same
// "don't force-fit a code onto a non-error state" discipline as Stage 25
// Batch 3/4's deferred-code notes. promote.ps1 writes "failed" for two
// distinct reasons distinguished only by notes text: "go test failed -
// promotion refused" (DEPLOY-0205, build/test gate) and "Health check
// failed: ..." (DEPLOY-0208, the target came up on the wrong binary/didn't
// come up at all after Start-Environment's port-poll).
func deployBuildStatusCode(buildStatus, notes string) string {
	if buildStatus != "failed" {
		return ""
	}
	if strings.HasPrefix(notes, "Health check failed") {
		return "DEPLOY-0208"
	}
	return "DEPLOY-0205"
}

func handleDeploymentStatus(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireSuperAdmin(w, r, role) {
		return
	}

	rows, err := db.DB.Query(`
		SELECT environment, git_commit, COALESCE(app_version, ''), COALESCE(promoted_by, ''),
			promoted_at::text, build_status, COALESCE(notes, '')
		FROM public.deployments ORDER BY promoted_at DESC LIMIT 50`)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	history := []deploymentStatusRow{}
	latestByEnv := map[string]deploymentStatusRow{}
	for rows.Next() {
		var d deploymentStatusRow
		if err := rows.Scan(&d.Environment, &d.GitCommit, &d.AppVersion, &d.PromotedBy, &d.PromotedAt, &d.BuildStatus, &d.Notes); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if code := deployBuildStatusCode(d.BuildStatus, d.Notes); code != "" {
			entry := errorCatalog[code]
			d.Code = &code
			d.Message = &entry.UserMessage
		}
		history = append(history, d)
		if _, seen := latestByEnv[d.Environment]; !seen {
			latestByEnv[d.Environment] = d
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("handleDeploymentStatus: rows: %v", err)
	}

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"latest_by_environment": latestByEnv,
		"history":               history,
	})
}

type opsRunRow struct {
	RunType     string  `json:"run_type"`
	Environment string  `json:"environment"`
	Status      string  `json:"status"`
	Detail      string  `json:"detail"`
	StartedAt   string  `json:"started_at"`
	FinishedAt  string  `json:"finished_at"`
	Code        *string `json:"code,omitempty"`
	Message     *string `json:"message,omitempty"`
}

// failedRunCode is the catalog code and message of a failed run in the
// history. Item 380.2: DR-0212 (checksum mismatch) only when the run's detail
// says the checksum did not match - restore_drill.sh and manage.ps1 both write
// "checksum" then; any other failed restore or drill (stopped before a
// result, an integrity check, pg_restore) is DR-0215 and shows its own detail.
func failedRunCode(runType, detail string) (string, string) {
	d := strings.TrimSpace(detail)
	var code string
	switch runType {
	case "backup":
		code = "DR-0211"
	case "restore", "restore_drill":
		code = "DR-0215"
		if strings.Contains(strings.ToLower(d), "checksum") {
			code = "DR-0212"
		}
	default:
		return "", ""
	}
	msg := errorCatalog[code].UserMessage
	if code == "DR-0215" && d != "" {
		msg = "Restore drill failed: " + d
	}
	return code, msg
}

func handleBackupStatus(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireSuperAdmin(w, r, role) {
		return
	}

	// 330.1: the host's run log is both tables (engines.HostRunLogSQL) - the
	// Linux host's nightly writes public.backup_runs, not ops_run_log.
	rows, err := db.DB.Query(`
		SELECT run_type, environment, status, detail, started_at::text, finished_at::text
		FROM ` + engines.HostRunLogSQL + ` r
		WHERE run_type IN ('backup', 'restore', 'restore_drill', 'tenant_export')
		ORDER BY finished_at DESC LIMIT 100`)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	history := []opsRunRow{}
	for rows.Next() {
		var o opsRunRow
		if err := rows.Scan(&o.RunType, &o.Environment, &o.Status, &o.Detail, &o.StartedAt, &o.FinishedAt); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if o.Status == "failed" {
			code, msg := failedRunCode(o.RunType, o.Detail)
			if code != "" {
				o.Code = &code
				o.Message = &msg
			}
		}
		history = append(history, o)
	}
	if err := rows.Err(); err != nil {
		log.Printf("handleBackupStatus: rows: %v", err)
	}

	// DR-0213 (restore drill overdue, Warning/non-blocking) and DR-0214 (RPO
	// breach, Error/blocking) are computed status conditions, not failures
	// of any single logged run - they describe the *absence* of a recent
	// enough success. Computed in SQL (not by parsing the ::text timestamps
	// above in Go) so timezone/format handling stays Postgres's problem.
	// Thresholds match manage.ps1's own registered schedule
	// (Register-BackupSchedule: daily backup, monthly drill).
	var lastBackupAt, lastDrillAt *string
	var backupOverdue, drillOverdue bool
	err = db.DB.QueryRow(`
		SELECT MAX(finished_at) FILTER (WHERE run_type = 'backup' AND status = 'success')::text,
			MAX(finished_at) FILTER (WHERE run_type = 'backup' AND status = 'success') < now() - interval '2 days'
			OR MAX(finished_at) FILTER (WHERE run_type = 'backup' AND status = 'success') IS NULL,
			MAX(finished_at) FILTER (WHERE run_type = 'restore_drill' AND status = 'success')::text,
			MAX(finished_at) FILTER (WHERE run_type = 'restore_drill' AND status = 'success') < now() - interval '35 days'
			OR MAX(finished_at) FILTER (WHERE run_type = 'restore_drill' AND status = 'success') IS NULL
		FROM `+engines.HostRunLogSQL+` r`).Scan(&lastBackupAt, &backupOverdue, &lastDrillAt, &drillOverdue)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	warnings := []map[string]string{}
	if drillOverdue {
		entry := errorCatalog["DR-0213"]
		warnings = append(warnings, map[string]string{"code": "DR-0213", "message": entry.UserMessage})
	}
	if backupOverdue {
		entry := errorCatalog["DR-0214"]
		warnings = append(warnings, map[string]string{"code": "DR-0214", "message": entry.UserMessage})
	}

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"last_backup_at":        lastBackupAt,
		"last_restore_drill_at": lastDrillAt,
		"warnings":              warnings,
		"history":               history,
	})
}

// handleAlertingStatus is Stage 55.21: GET /api/v1/ops/alerting-status - can
// an incident alert actually reach someone? Whether the webhook and the
// responder are set and whether this environment sends anything at all;
// never the webhook URL itself (it is a bearer credential).
func handleAlertingStatus(w http.ResponseWriter, r *http.Request) {
	if !requireSuperAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	_ = json.NewEncoder(w).Encode(engines.OpsAlertDeliveryStatus())
}
