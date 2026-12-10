package engines

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 37.11: role dashboards with savable layouts and scheduled digests.
//
// DashboardLayout follows the OMSSavedView precedent (engines/oms_console.go)
// exactly - a plain document the engine writes directly rather than routing
// through the generic doc-create API, giving it RBAC/audit for free without
// a bespoke preferences table. The one addition beyond OMSSavedView's shape
// is an optional `role`: a layout saved with a role is a shared default for
// everyone holding that role ("role dashboards"), while an unset role keeps
// it private to its owner ("savable layouts") - both halves of 37.11.1/
// 37.11.2 live in the same doctype and the same List call.
//
// DashboardDigest (37.11.3) is the ScheduledReport precedent
// (engines/scheduled_reports.go) applied to a layout instead of a single
// report: a plain registered doctype the generic doc API already handles
// create/list/delete for, with this file's worker as the only writer back to
// it. It runs every tile in the referenced layout and delivers one combined
// CSV through the existing outbox, reusing RunReport/reportRowsToCSV rather
// than any new export mechanism.

// DashboardTileSpec is one tile in a saved layout: which registered report
// to run, and the label to show above it.
type DashboardTileSpec struct {
	ReportID string `json:"report_id"`
	Title    string `json:"title"`
}

// DefaultDashboardTiles is the fallback layout shown to anyone with no saved
// or role-default DashboardLayout of their own - the same four exception
// reports the hardcoded exec dashboard (renderExecDashboard, public/app.js)
// has shown since Stage 20, now expressed as data instead of literal code so
// a saved layout can override it without a separate code path.
func DefaultDashboardTiles() []DashboardTileSpec {
	return []DashboardTileSpec{
		{ReportID: "exception-stale-approvals", Title: "Stale Approvals"},
		{ReportID: "exception-failed-syncs", Title: "Failed Syncs"},
		{ReportID: "exception-negative-stock", Title: "Negative Stock Flags"},
		{ReportID: "sla-breach", Title: "SLA Breaches"},
		{ReportID: "crm-pulse", Title: "Customers"}, // 140.12.27
	}
}

// SaveDashboardLayout stores a named set of report tiles. role is optional -
// leave it blank for a private layout, or set it to make this layout appear
// as a shared default for everyone holding that role.
func SaveDashboardLayout(tenantID, userID, name, role string, tiles []DashboardTileSpec) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("a dashboard layout needs a name")
	}
	if strings.TrimSpace(userID) == "" {
		return "", fmt.Errorf("a dashboard layout needs an owner")
	}
	if len(tiles) == 0 {
		return "", fmt.Errorf("a dashboard layout needs at least one tile")
	}
	for _, tile := range tiles {
		if strings.TrimSpace(tile.ReportID) == "" {
			return "", fmt.Errorf("every tile needs a report_id")
		}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	tilesJSON, err := json.Marshal(tiles)
	if err != nil {
		return "", err
	}
	layoutID := NewDocID("DBL")
	doc, err := json.Marshal(map[string]interface{}{
		"code": layoutID, "name": name, "owner": userID, "role": strings.TrimSpace(role),
		"tiles_json": string(tilesJSON),
	})
	if err != nil {
		return "", err
	}
	// created_by is 'system', not userID, matching SaveOMSView's own note:
	// the owner this layout is scoped by lives in data->>'owner', and
	// created_by carries a users FK that an engine-internal caller may not
	// satisfy.
	if _, err := db.DB.Exec(fmt.Sprintf(
		`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'DashboardLayout', $2, 'Active', 'system')`, schema),
		layoutID, doc); err != nil {
		return "", err
	}
	return layoutID, nil
}

// ListDashboardLayouts returns the layouts visible to a user: their own,
// plus any role-shared default for the role passed in. Not built on
// queryDocs (engines/oms_console.go) - that helper only takes one query
// argument, and this needs two (owner and role).
func ListDashboardLayouts(tenantID, userID, role string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT d.id, COALESCE(d.data->>'name', ''), COALESCE(d.data->>'tiles_json', '[]'), COALESCE(d.data->>'owner', ''), COALESCE(d.data->>'role', '')
		FROM %s.documents d
		WHERE d.doctype = 'DashboardLayout' AND d.deleted_at IS NULL AND d.status = 'Active'
		  AND COALESCE(d.data->>'kind', '') <> 'custom' -- Stage 100: custom dashboards list on their own
		  AND (COALESCE(d.data->>'owner', '') = $1 OR COALESCE(d.data->>'role', '') = $2)
		ORDER BY d.created_at DESC`, schema), userID, role)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, name, tilesJSON, owner, layoutRole string
		if err := rows.Scan(&id, &name, &tilesJSON, &owner, &layoutRole); err != nil {
			return nil, err
		}
		var tiles []DashboardTileSpec
		_ = json.Unmarshal([]byte(tilesJSON), &tiles)
		out = append(out, map[string]interface{}{"id": id, "name": name, "owner": owner, "role": layoutRole, "tiles": tiles})
	}
	return out, rows.Err()
}

// DeleteDashboardLayout soft-deletes a layout, and only the owner's own -
// a role-shared layout is still only editable by whoever saved it.
func DeleteDashboardLayout(tenantID, userID, layoutID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	res, err := db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET deleted_at = CURRENT_TIMESTAMP WHERE id = $1 AND doctype = 'DashboardLayout' AND COALESCE(data->>'owner', '') = $2 AND deleted_at IS NULL`, schema),
		layoutID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("dashboard layout %s not found", layoutID)
	}
	return nil
}

// getDashboardLayoutTiles reads a layout's tiles directly by schema (not
// tenantID), for the digest worker below which already iterates schemas the
// way every other schema-fanout worker in this codebase does.
func getDashboardLayoutTiles(schema, layoutID string) ([]DashboardTileSpec, error) {
	var tilesJSON string
	err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT COALESCE(data->>'tiles_json', '[]') FROM %s.documents WHERE id = $1 AND doctype = 'DashboardLayout' AND deleted_at IS NULL`, schema),
		layoutID).Scan(&tilesJSON)
	if err != nil {
		return nil, err
	}
	var tiles []DashboardTileSpec
	if err := json.Unmarshal([]byte(tilesJSON), &tiles); err != nil {
		return nil, err
	}
	return tiles, nil
}

// StartDashboardDigestWorker polls every tenant schema for Active
// DashboardDigest documents whose next_run_date has arrived - identical
// ticker/schema-fanout shape to StartScheduledReportWorker.
func StartDashboardDigestWorker(ctx context.Context, interval time.Duration) {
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
					log.Printf("[DASHBOARD_DIGEST] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					processDashboardDigests(ctx, schema)
				}
			}
		}
	}()
}

// BLD-046: takes the worker's ctx so a shutting-down process abandons an
// in-flight run instead of finishing one whose result nobody will collect.
// The job/schedule row is left untouched and is reclaimed on the next tick.
func processDashboardDigests(ctx context.Context, schema string) {
	// BLD-046: see report_export.go's processReportExportJobs for the
	// wrong-tenant bug (RunReport(schema,...) below used to pass schema
	// itself as tenantID) and scheduled_reports.go for why the due-date
	// filter moved into SQL alongside the new per-tick LIMIT.
	tenantID, err := tenantIDForSchema(schema)
	if err != nil {
		log.Printf("[DASHBOARD_DIGEST] could not resolve tenant for schema %s: %v", schema, err)
		return
	}
	now := scheduleNow() // 424.6: scheduleDueSQL takes the date and time
	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT id, data FROM %s.documents WHERE doctype = 'DashboardDigest' AND `+scheduleDueSQL+`
		 LIMIT $2`, schema),
		now, asyncReportWorkerBatchSize)
	if err != nil {
		LogBackgroundJobError("DASHBOARD_DIGEST", "query", schema, err)
		return
	}
	type dueDigest struct {
		id   string
		data map[string]interface{}
	}
	var due []dueDigest
	for rows.Next() {
		var id, dataStr string
		if err := rows.Scan(&id, &dataStr); err != nil {
			continue
		}
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
			log.Printf("[DASHBOARD_DIGEST] corrupt DashboardDigest %s: %v", id, err)
			continue
		}
		due = append(due, dueDigest{id: id, data: data})
	}
	if err := rows.Err(); err != nil {
		log.Printf("processDashboardDigests: rows: %v", err)
	}
	rows.Close()

	for _, d := range due {
		// 73.D.18: claimed first, as a scheduled report is.
		if data, ok := claimDueSchedule(schema, "DashboardDigest", d.id, now); ok {
			runDashboardDigest(ctx, schema, tenantID, d.id, "", data)
		}
	}
}

// runDashboardDigest runs every tile of one DashboardDigest's layout, delivers
// the combined CSV and advances the digest - the worker's per-digest step,
// and what "Run now" calls (report_schedule_view.go). runBy is who asked, ""
// for the worker.
func runDashboardDigest(ctx context.Context, schema, tenantID, id, runBy string, data map[string]interface{}) {
	layoutID, _ := data["dashboard_layout_id"].(string)
	role, _ := data["requested_role"].(string)
	runStatus := "Delivered"
	totalRows := -1

	tiles, terr := getDashboardLayoutTiles(schema, layoutID)
	if scheduledExportFrozen(tenantID, runBy, "DashboardDigest "+id) {
		// 146.5.6c: the export freeze stops a digest like any other export.
		runStatus = exportsPausedRunStatus
	} else if cd, cerr := getCustomDashboard(schema, layoutID); cerr == nil {
		// Stage 100.3.4: a custom dashboard's digest carries its charts.
		runStatus, totalRows = deliverCustomDashboardDigest(schema, tenantID, id, role, cd, data)
	} else if terr != nil {
		runStatus = "Failed: " + terr.Error()
	} else if len(tiles) == 0 {
		runStatus = "Failed: dashboard layout has no tiles"
	} else {
		var combinedCSV strings.Builder
		totalRows = 0
		for _, tile := range tiles {
			def, resultRows, _, rerr := RunReportContext(ctx, tenantID, tile.ReportID, role, runBy, nil)
			combinedCSV.WriteString("## " + tile.Title + "\n")
			if rerr != nil {
				combinedCSV.WriteString("(failed: " + rerr.Error() + ")\n\n")
				continue
			}
			csvText, cerr := reportRowsToCSV(*def, resultRows)
			if cerr != nil {
				combinedCSV.WriteString("(failed: " + cerr.Error() + ")\n\n")
				continue
			}
			combinedCSV.WriteString(csvText)
			combinedCSV.WriteString("\n\n")
			totalRows += len(resultRows)
		}

		recipientEmail, _ := data["recipient_email"].(string)
		webhookURL, _ := data["webhook_url"].(string)
		tx, txErr := db.DB.Begin()
		if txErr == nil {
			_ = db.SetSearchPath(tx, schema)
			if perr := PublishEvent(tx, schema, "dashboard.digest_delivery", map[string]interface{}{
				"digest_id": id, "dashboard_layout_id": layoutID, "tile_count": len(tiles), "row_count": totalRows,
				"recipient_email": recipientEmail, "webhook_url": webhookURL, "csv": combinedCSV.String(),
			}); perr == nil {
				_ = tx.Commit()
			} else {
				_ = tx.Rollback()
				runStatus = "Failed: " + perr.Error()
			}
		} else {
			runStatus = "Failed: " + txErr.Error()
		}
	}

	// Stage 55.20: see runScheduledReport for last_run_rows and the blank
	// next_run_date guard.
	delete(data, "last_run_rows")
	if totalRows >= 0 {
		data["last_run_rows"] = totalRows
	}
	if nextRun, _ := data["next_run_date"].(string); nextRun != "" {
		frequency, _ := data["frequency"].(string)
		data["next_run_date"] = advanceScheduleDate(nextRun, frequency)
	}
	data["last_run_at"] = time.Now().Format(time.RFC3339)
	data["last_run_status"] = runStatus
	marshaled, merr := json.Marshal(data)
	if merr != nil {
		log.Printf("[DASHBOARD_DIGEST] marshal failed for %s: %v", id, merr)
		return
	}
	if _, err := db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'DashboardDigest' AND id = $2`, schema),
		marshaled, id); err != nil {
		log.Printf("[DASHBOARD_DIGEST] update failed for %s: %v", id, err)
	}
}
