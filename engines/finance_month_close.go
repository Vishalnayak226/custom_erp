package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Item 340.4 (ask 340): the month closes itself; one approval closes it.
//
// Before, each close task's owner signed it on the close board (73.1.10) and
// an Accountant closed the period. With the setting below on, the system does
// the checking and a person only decides:
//
//   - From the day of the next month the setting names, the worker runs the
//     live check of every task still Open, signs the ones that pass as
//     "system" (the check is the evidence), and sends one Period Close
//     Request to Approvals that lists what did not pass.
//   - Approving it signs the remaining tasks in the approver's name (the
//     approval is their evidence) and closes the period through
//     CloseAccountingPeriodChecked, so the till, sync and checklist gates
//     still run and whatever was not ready is written into the close record.
//   - Rejecting it leaves the period Open. "Send for approval" on the close
//     board runs the checks again and sends a new request. After a reopen
//     the next close is sent from the board, never by the worker.
//   - The request is decided one at a time, never in a batch (340.3).
//
// The request is the system's (created_by "system"), also when the board's
// button asked for it: the button only asks the system to check again, so
// the person who clicked it may still decide it. Who asked is kept in the
// request, the close history and the audit trail.

const (
	PeriodCloseRequestDoctype = "PeriodCloseRequest"
	MonthCloseAutoSetting     = "finance.month_close_auto"
	MonthCloseDaySetting      = "finance.month_close_day"
	periodCloseSystemActor    = "system"
)

func init() {
	RegisterSetting(SettingDefinition{Key: MonthCloseAutoSetting, Module: "Finance", Label: "Close the month by itself",
		Type: SettingTypeBool, Default: "false",
		Description: "On: after a period ends the system checks the close tasks, signs the ones that pass and sends one close request to Approvals."})
	RegisterSetting(SettingDefinition{Key: MonthCloseDaySetting, Module: "Finance", Label: "Send the month's close on day",
		Type: SettingTypeInt, Default: "1", Min: settingBound(1), Max: settingBound(28),
		Description: "Day of the next month the close request is sent."})
	RegisterApprovalDecisionHook(PeriodCloseRequestDoctype, false, applyPeriodCloseDecision)
}

// PeriodCloseRequestSummary is the latest close request of the period's
// current round, as the close board shows it.
type PeriodCloseRequestSummary struct {
	ID          string   `json:"id"`
	Status      string   `json:"status"`
	NotPassed   []string `json:"not_passed"`
	RequestedBy string   `json:"requested_by"`
	Applied     bool     `json:"applied"`
	Error       string   `json:"error"`
	CreatedAt   string   `json:"created_at"`
}

func periodCloseRefusal(format string, a ...interface{}) error {
	return &ValidationError{Code: "FIN-1740", Message: fmt.Sprintf(format, a...)}
}

// RaisePeriodCloseRequest checks the period's open tasks, signs the ones that
// pass and sends one Period Close Request to Approvals.
func RaisePeriodCloseRequest(tenantID, periodID, actorUserID, actorName string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var name, status, startDate, endDate string
	var round int
	if err := tx.QueryRow(fmt.Sprintf(`SELECT period_name, status, close_round, start_date::text, end_date::text
		FROM %s.accounting_periods WHERE id = $1 FOR UPDATE`, schema), periodID).Scan(&name, &status, &round, &startDate, &endDate); err != nil {
		return "", &ValidationError{Code: "FIN-0502", Message: "accounting period not found"}
	}
	if status != "Open" {
		return "", periodCloseRefusal("period '%s' is %s - only an open period is sent for closing", name, status)
	}
	if endDate >= BusinessToday() {
		return "", periodCloseRefusal("period '%s' ends on %s - it is sent for closing after it ends", name, endDate)
	}
	var waiting string
	_ = tx.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL AND data->>'period_id' = $2
		AND (status = 'Pending Approval' OR (status = 'Approved' AND COALESCE((data->>'applied')::boolean, false) = false)) LIMIT 1`, schema),
		PeriodCloseRequestDoctype, periodID).Scan(&waiting)
	if waiting != "" {
		return "", periodCloseRefusal("close request %s for '%s' is already waiting in Approvals", waiting, name)
	}
	openTills, unsynced, err := periodTillBlockers(schema, endDate)
	if err != nil {
		return "", err
	}
	if openTills > 0 || unsynced > 0 {
		return "", &ValidationError{Code: "FIN-0501", Message: fmt.Sprintf("cannot send '%s' for closing: %d till(s) are still open or awaiting approval, and %d offline sale(s) have not reached the server", name, openTills, unsynced)}
	}
	if err := ensurePeriodCloseTasks(tx, schema, periodID, round); err != nil {
		return "", err
	}
	rows, err := tx.Query(fmt.Sprintf(`SELECT task_key, title FROM %s.period_close_tasks WHERE period_id = $1 AND status = 'Open' ORDER BY id FOR UPDATE`, schema), periodID)
	if err != nil {
		return "", err
	}
	type openTask struct{ key, title string }
	var open []openTask
	for rows.Next() {
		var t openTask
		if err := rows.Scan(&t.key, &t.title); err != nil {
			rows.Close()
			return "", err
		}
		open = append(open, t)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	rows.Close()
	notPassed := []string{}
	signed := 0
	for _, t := range open {
		passed, detail := periodCloseTaskCheck(tenantID, schema, t.key, startDate, endDate)
		if !passed {
			notPassed = append(notPassed, t.title+": "+detail)
			continue
		}
		if _, err := tx.Exec(fmt.Sprintf(`
			UPDATE %s.period_close_tasks SET status = 'Done', evidence = $1, evidence_ref = NULL, check_snapshot = $2,
			       signed_by = $3, signed_at = CURRENT_TIMESTAMP, close_round = $4
			WHERE period_id = $5 AND task_key = $6`, schema),
			"Checked automatically: "+detail, "check passed: "+detail, periodCloseSystemActor, round, periodID, t.key); err != nil {
			return "", err
		}
		if err := writePeriodCloseLog(tx, schema, periodID, round, "TASK_SIGNED", t.key, periodCloseSystemActor, "Done - checked automatically: "+detail); err != nil {
			return "", err
		}
		signed++
	}
	docID := NewDocID("PCR")
	summary := fmt.Sprintf("%d task(s) passed their check and are signed.", signed)
	if len(notPassed) > 0 {
		summary += " Not passed: " + strings.Join(notPassed, "; ")
	}
	payload, err := json.Marshal(map[string]interface{}{
		"name":      "Close " + name, // what Home's approval list shows
		"period_id": periodID, "period_name": name, "close_round": round, "not_passed": notPassed,
		"summary": summary, "requested_by": actorName, "status": "Draft",
	})
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Draft', $4)`, schema),
		docID, PeriodCloseRequestDoctype, payload, periodCloseSystemActor); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	if err := SubmitForApproval(tenantID, PeriodCloseRequestDoctype, docID, periodCloseSystemActor, ""); err != nil {
		_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Failed' WHERE doctype = $1 AND id = $2`, schema), PeriodCloseRequestDoctype, docID)
		return "", err
	}
	_ = writePeriodCloseLog(db.DB, schema, periodID, round, "CLOSE_REQUESTED", "", actorName, docID+": "+summary)
	LogAuditEvent(tenantID, actorUserID, "PERIOD_CLOSE_REQUESTED", "SUCCESS", fmt.Sprintf("Close of period '%s' sent for approval (%s): %s", name, docID, summary))
	return docID, nil
}

// applyPeriodCloseDecision is the approval hook: an approval closes the
// period, a rejection is written into the close history.
func applyPeriodCloseDecision(tenantID, docID, decision, actorUserID string) {
	switch decision {
	case "Approved":
		if err := ApplyApprovedPeriodClose(tenantID, docID, actorUserID); err != nil {
			LogSystemError(tenantID, "", "ERROR", "DecideApproval",
				fmt.Sprintf("PeriodCloseRequest %s approved but the period did not close: %v", docID, err), "")
		}
	case "Rejected":
		schema, err := db.GetTenantSchema(tenantID)
		if err != nil {
			return
		}
		var periodID, comment string
		var round int
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'period_id', ''), COALESCE((data->>'close_round')::int, 1) FROM %s.documents WHERE doctype = $1 AND id = $2`, schema),
			PeriodCloseRequestDoctype, docID).Scan(&periodID, &round)
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(comment, '') FROM %s.approval_log WHERE doctype = $1 AND document_id = $2 AND action = 'Rejected' ORDER BY id DESC LIMIT 1`, schema),
			PeriodCloseRequestDoctype, docID).Scan(&comment)
		if periodID != "" {
			_ = writePeriodCloseLog(db.DB, schema, periodID, round, "CLOSE_REJECTED", "", usernameForUserID(schema, actorUserID), docID+": "+comment)
		}
	}
}

// ApplyApprovedPeriodClose signs the tasks still open in the approver's name
// and closes the period. Called by the approval hook, again by the worker and
// from the close board when that failed. Idempotent: an applied request is a
// no-op.
func ApplyApprovedPeriodClose(tenantID, requestID, approverUserID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var dataStr, status string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = $1 AND id = $2 FOR UPDATE`, schema),
		PeriodCloseRequestDoctype, requestID).Scan(&dataStr, &status); err != nil {
		return &ValidationError{Code: "FIN-0502", Message: "close request not found"}
	}
	if status != "Approved" {
		return periodCloseRefusal("close request %s is %s, not Approved", requestID, status)
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return err
	}
	if applied, _ := data["applied"].(bool); applied {
		return nil
	}
	periodID, _ := data["period_id"].(string)
	reqRound, _ := data["close_round"].(float64)
	var name, periodStatus, startDate, endDate string
	var round int
	if err := tx.QueryRow(fmt.Sprintf(`SELECT period_name, status, close_round, start_date::text, end_date::text
		FROM %s.accounting_periods WHERE id = $1 FOR UPDATE`, schema), periodID).Scan(&name, &periodStatus, &round, &startDate, &endDate); err != nil {
		return &ValidationError{Code: "FIN-0502", Message: "the period this request names no longer exists"}
	}
	approver := approverUserID
	if approver == "" {
		_ = tx.QueryRow(fmt.Sprintf(`SELECT actor_user_id FROM %s.approval_log WHERE doctype = $1 AND document_id = $2 AND action = 'Approved' ORDER BY id DESC LIMIT 1`, schema),
			PeriodCloseRequestDoctype, requestID).Scan(&approver)
	}
	approverName := usernameForUserID(schema, approver)
	saveRequest := func(q interface {
		Exec(string, ...interface{}) (sql.Result, error)
	}) error {
		marshaled, err := json.Marshal(data)
		if err != nil {
			return err
		}
		_, err = q.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = $2 AND id = $3`, schema),
			marshaled, PeriodCloseRequestDoctype, requestID)
		return err
	}
	// The period moved on without this request (closed by hand, or reopened
	// into a new round): nothing is left for it to do.
	if (periodStatus != "Open" && periodStatus != "On Hold") || int(reqRound) != round {
		data["applied"] = true
		data["outcome"] = fmt.Sprintf("nothing to do: the period is %s, round %d", periodStatus, round)
		delete(data, "error")
		if err := saveRequest(tx); err != nil {
			return err
		}
		return tx.Commit()
	}
	rows, err := tx.Query(fmt.Sprintf(`SELECT task_key FROM %s.period_close_tasks WHERE period_id = $1 AND status = 'Open' ORDER BY id FOR UPDATE`, schema), periodID)
	if err != nil {
		return err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, k)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	evidence := fmt.Sprintf("Approved in %s by %s", requestID, approverName)
	for _, k := range keys {
		passed, detail := periodCloseTaskCheck(tenantID, schema, k, startDate, endDate)
		snapshot := "check passed: " + detail
		if !passed {
			snapshot = "check NOT passed at sign-off: " + detail
		}
		if _, err := tx.Exec(fmt.Sprintf(`
			UPDATE %s.period_close_tasks SET status = 'Done', evidence = $1, evidence_ref = $2, check_snapshot = $3,
			       signed_by = $4, signed_at = CURRENT_TIMESTAMP, close_round = $5
			WHERE period_id = $6 AND task_key = $7`, schema), evidence, requestID, snapshot, approverName, round, periodID, k); err != nil {
			return err
		}
		if err := writePeriodCloseLog(tx, schema, periodID, round, "TASK_SIGNED", k, approverName, "Done - "+evidence+" | "+snapshot); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if errClose := CloseAccountingPeriodChecked(tenantID, periodID, approver, evidence); errClose != nil {
		data["error"] = errClose.Error()
		_ = saveRequest(db.DB)
		return errClose
	}
	data["applied"] = true
	delete(data, "error")
	return saveRequest(db.DB)
}

// latestPeriodCloseRequest is the newest close request of the period's
// current round, or nil.
func latestPeriodCloseRequest(schema, periodID string, round int) *PeriodCloseRequestSummary {
	var s PeriodCloseRequestSummary
	var notPassed string
	err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT id, status, COALESCE(data->'not_passed', '[]'::jsonb)::text, COALESCE(data->>'requested_by', ''),
		       COALESCE((data->>'applied')::boolean, false), COALESCE(data->>'error', ''), to_char(created_at, 'YYYY-MM-DD HH24:MI')
		FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL AND data->>'period_id' = $2
		  AND COALESCE((data->>'close_round')::int, 1) = $3 AND status <> 'Failed'
		ORDER BY created_at DESC, id DESC LIMIT 1`, schema), PeriodCloseRequestDoctype, periodID, round).Scan(
		&s.ID, &s.Status, &notPassed, &s.RequestedBy, &s.Applied, &s.Error, &s.CreatedAt)
	if err != nil {
		return nil
	}
	_ = json.Unmarshal([]byte(notPassed), &s.NotPassed)
	if s.NotPassed == nil {
		s.NotPassed = []string{}
	}
	return &s
}

// runMonthClose is one worker pass for one client: finish approved requests
// whose close failed, then send each ended period that has had no request.
func runMonthClose(tenantID, schema string) {
	retry, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL AND status = 'Approved'
		AND COALESCE((data->>'applied')::boolean, false) = false`, schema), PeriodCloseRequestDoctype)
	if err == nil {
		var ids []string
		for retry.Next() {
			var id string
			if retry.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		if err := retry.Err(); err != nil {
			log.Printf("runMonthClose: rows: %v", err)
		}
		retry.Close()
		for _, id := range ids {
			_ = ApplyApprovedPeriodClose(tenantID, id, "") // a failure stays on the request; the board shows it
		}
	}
	periods, err := monthCloseDue(schema, GetSettingInt(tenantID, MonthCloseDaySetting), BusinessToday())
	if err != nil {
		log.Printf("[MONTH-CLOSE] %s: %v", schema, err)
		return
	}
	for _, id := range periods {
		docID, err := RaisePeriodCloseRequest(tenantID, id, periodCloseSystemActor, periodCloseSystemActor)
		var ve *ValidationError
		if errors.As(err, &ve) && ve.Code == "FIN-0501" {
			continue // a till is open or sales are unsynced; the next pass tries again
		}
		if err != nil {
			log.Printf("[MONTH-CLOSE] %s period %s: %v", schema, id, err)
			continue
		}
		log.Printf("[MONTH-CLOSE] %s: sent %s for approval", schema, docID)
	}
}

// monthCloseDue lists the Open periods that ended at least `day` days before
// today (the request goes out on that day of the next month) and have had no
// close request in their round. Only round 1: after a reopen the next close
// is sent from the board.
func monthCloseDue(schema string, day int, today string) ([]string, error) {
	if day < 1 {
		day = 1
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT p.id::text FROM %s.accounting_periods p
		WHERE p.status = 'Open' AND p.close_round = 1 AND p.end_date + $1::int <= $2::date
		  AND NOT EXISTS (SELECT 1 FROM %s.documents d WHERE d.doctype = $3 AND d.deleted_at IS NULL
		                  AND d.data->>'period_id' = p.id::text AND COALESCE((d.data->>'close_round')::int, 1) = p.close_round)
		ORDER BY p.start_date`, schema, schema), day, today, PeriodCloseRequestDoctype)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var periods []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		periods = append(periods, id)
	}
	return periods, rows.Err()
}

// StartMonthCloseWorker sends each ended month for closing, hourly, for the
// clients that turned MonthCloseAutoSetting on.
func StartMonthCloseWorker(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !IsSchedulerLeader() || db.DB == nil {
					continue
				}
				schemas, err := sweepTenantSchemas("finance")
				if err != nil {
					log.Printf("[MONTH-CLOSE] could not list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					tenantID, err := tenantIDForSchema(schema)
					if err != nil || !GetSettingBool(tenantID, MonthCloseAutoSetting) {
						continue
					}
					runMonthClose(tenantID, schema)
				}
			}
		}
	}()
}
