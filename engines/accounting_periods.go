package engines

import (
	"database/sql"
	"fmt"
	"strings"
	"wholeops_erp/db"
)

type AccountingPeriod struct {
	ID         string  `json:"id"`
	PeriodName string  `json:"period_name"`
	StartDate  string  `json:"start_date"`
	EndDate    string  `json:"end_date"`
	Status     string  `json:"status"`
	ClosedBy   *string `json:"closed_by,omitempty"`
	ClosedAt   *string `json:"closed_at,omitempty"`
	CreatedBy  string  `json:"created_by"`
	CreatedAt  string  `json:"created_at"`
	// Stage 73.1.10: the close round (1 + reopens) and how many of its close
	// tasks are still unsigned.
	CloseRound    int `json:"close_round"`
	TasksUnsigned int `json:"tasks_unsigned"`
}

// CreateAccountingPeriod registers a new Open period. Rejects a date range
// that overlaps any existing period (Open or Closed) - overlapping ranges
// would make "is today inside a closed period" ambiguous.
func CreateAccountingPeriod(tenantID, name, startDate, endDate, userID string) (string, error) {
	// Stage 25 (GLOBAL-0012): dates arrive as ISO "YYYY-MM-DD" strings (same
	// assumption the overlap query below already makes by comparing them
	// directly as SQL date literals), so a plain string compare is enough -
	// no need to parse just to catch a swapped start/end.
	if startDate != "" && endDate != "" && startDate > endDate {
		return "", &ValidationError{Code: "GLOBAL-0012", Message: "Start Date cannot be later than End Date"}
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var overlapping string
	err = tx.QueryRow(fmt.Sprintf(`
		SELECT period_name FROM %s.accounting_periods
		WHERE start_date <= $2 AND end_date >= $1
		LIMIT 1`, schema), startDate, endDate).Scan(&overlapping)
	if err == nil {
		return "", fmt.Errorf("date range overlaps existing period '%s'", overlapping)
	} else if err != sql.ErrNoRows {
		return "", err
	}

	var id string
	err = tx.QueryRow(fmt.Sprintf(`
		INSERT INTO %s.accounting_periods (period_name, start_date, end_date, status, created_by)
		VALUES ($1, $2, $3, 'Open', $4) RETURNING id`, schema), name, startDate, endDate, userID).Scan(&id)
	if err != nil {
		return "", err
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}

	LogAuditEvent(tenantID, userID, "CREATE_ACCOUNTING_PERIOD", "SUCCESS",
		fmt.Sprintf("Created period '%s' (%s to %s)", name, startDate, endDate))
	return id, nil
}

// CloseAccountingPeriod moves a period Open -> Closed. Once closed,
// PostDoubleEntry rejects new postings dated inside the period.
//
// Stage 73.1.10 (D09): the close is refused until every close task of the
// current round is signed off by its owner (engines/period_close.go), and the
// only way back to Open is an approved PeriodReopenRequest - corrections are
// still reversal entries, never edits of what was posted.
func CloseAccountingPeriod(tenantID, periodID, userID string) error {
	return closeAccountingPeriod(tenantID, periodID, userID, nil)
}

// CloseAccountingPeriodChecked is the Close button's command (162.12). A
// period whose pre-close checklist has a failing check still closes, but only
// with a typed reason (at least 10 characters, FIN-0507 otherwise). The reason
// and the failing checks go into the period's close log in the same
// transaction, and into the audit log as CLOSE_PERIOD_NOT_READY. The hard
// blockers (unsigned tasks, open tills, unsynced sales) refuse first, as
// before, so nobody is asked for a reason the close would refuse anyway.
func CloseAccountingPeriodChecked(tenantID, periodID, userID, reason string) error {
	reason = strings.TrimSpace(reason)
	return closeAccountingPeriod(tenantID, periodID, userID, func() (string, error) {
		cl, err := GetPeriodCloseChecklist(tenantID, periodID)
		if err != nil {
			return "", err
		}
		var failed []string
		for _, c := range cl.Checks {
			if !c.Passed && c.Name != "Period is Open" { // On Hold closes too (148.25)
				failed = append(failed, c.Name+": "+c.Detail)
			}
		}
		if len(failed) == 0 {
			return "", nil
		}
		if len([]rune(reason)) < 10 {
			return "", &ValidationError{Code: "FIN-0507", Message: "this period is not ready to close (" + strings.Join(failed, "; ") + "). To close it anyway, say why (at least 10 characters)"}
		}
		return "closed while not ready (" + strings.Join(failed, "; ") + "); reason: " + reason, nil
	})
}

// closeAccountingPeriod closes the period. gate, when set, runs after the hard
// checks and before the status changes; the note it returns is recorded.
func closeAccountingPeriod(tenantID, periodID, userID string, gate func() (string, error)) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var status, name string
	var round int
	err = tx.QueryRow(fmt.Sprintf(`
		SELECT status, period_name, close_round FROM %s.accounting_periods WHERE id = $1 FOR UPDATE`, schema), periodID).Scan(&status, &name, &round)
	if err != nil {
		return fmt.Errorf("period not found: %v", err)
	}
	if status != "Open" && status != "On Hold" { // 148.25: a period On Hold can be closed
		return fmt.Errorf("period is already %s", status)
	}
	if err := requireSignedCloseTasks(tx, schema, periodID, round); err != nil {
		return err
	}
	// 140.12.14: a till still open, or offline sales not yet on the server,
	// mean the period's sales and cash are not all in the books.
	var endDate string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT end_date::text FROM %s.accounting_periods WHERE id = $1`, schema), periodID).Scan(&endDate); err != nil {
		return err
	}
	openTills, unsynced, err := periodTillBlockers(schema, endDate)
	if err != nil {
		return err
	}
	if openTills > 0 || unsynced > 0 {
		return &ValidationError{Code: "FIN-0501", Message: fmt.Sprintf("cannot close: %d till(s) opened in or before this period are still open or awaiting approval, and %d offline sale(s) have not reached the server - close the tills and sync the sales first", openTills, unsynced)}
	}
	note := ""
	if gate != nil {
		if note, err = gate(); err != nil {
			return err
		}
	}
	detail := fmt.Sprintf("round %d closed with every task signed", round)
	if note != "" {
		detail += "; " + note
	}

	_, err = tx.Exec(fmt.Sprintf(`
		UPDATE %s.accounting_periods SET status = 'Closed', closed_by = $1, closed_at = CURRENT_TIMESTAMP, reopen_area = NULL
		WHERE id = $2`, schema), userID, periodID)
	if err != nil {
		return err
	}
	// 340.18: keep the trial balance at month end for this close round.
	if err := writePeriodCloseSnapshot(tx, schema, periodID, round, endDate); err != nil {
		return err
	}
	if err := writePeriodCloseLog(tx, schema, periodID, round, "CLOSED", "", usernameForUserID(schema, userID), detail); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	LogAuditEvent(tenantID, userID, "CLOSE_ACCOUNTING_PERIOD", "SUCCESS", fmt.Sprintf("Closed period '%s'", name))
	if note != "" {
		LogAuditEvent(tenantID, userID, "CLOSE_PERIOD_NOT_READY", "SUCCESS", fmt.Sprintf("Closed period '%s' %s", name, note))
	}
	return nil
}

func ListAccountingPeriods(tenantID string) ([]AccountingPeriod, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}

	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT p.id, p.period_name, p.start_date::text, p.end_date::text, p.status, COALESCE(u.username, p.closed_by), p.closed_at, p.created_by, p.created_at,
		       p.close_round, %d - (SELECT COUNT(*) FROM %[2]s.period_close_tasks t WHERE t.period_id = p.id AND t.status <> 'Open' AND t.task_key NOT LIKE 'custom\_%%')
		                  + (SELECT COUNT(*) FROM %[2]s.period_close_tasks t WHERE t.period_id = p.id AND t.status = 'Open' AND t.task_key LIKE 'custom\_%%')
		FROM %[2]s.accounting_periods p LEFT JOIN %[2]s.users u ON u.id = p.closed_by ORDER BY p.start_date DESC`, len(periodCloseTaskDefs), schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	periods := []AccountingPeriod{}
	for rows.Next() {
		var p AccountingPeriod
		var closedBy, closedAt sql.NullString
		if err := rows.Scan(&p.ID, &p.PeriodName, &p.StartDate, &p.EndDate, &p.Status, &closedBy, &closedAt, &p.CreatedBy, &p.CreatedAt, &p.CloseRound, &p.TasksUnsigned); err != nil {
			return nil, err
		}
		if closedBy.Valid {
			p.ClosedBy = &closedBy.String
		}
		if closedAt.Valid {
			p.ClosedAt = &closedAt.String
		}
		periods = append(periods, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return periods, nil
}

// PeriodCloseCheck is one pass/fail pre-close validation.
type PeriodCloseCheck struct {
	Name   string `json:"name"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

// PeriodCloseChecklist is a guided pre-close review for one accounting
// period (Stage 20.34) - purely read-only validations layered on top of the
// existing CloseAccountingPeriod control above, not new close logic itself.
// A period can still be closed even if ReadyToClose is false, but since
// 162.12 only with a typed reason that is logged (CloseAccountingPeriodChecked).
type PeriodCloseChecklist struct {
	PeriodID     string             `json:"period_id"`
	PeriodName   string             `json:"period_name"`
	Status       string             `json:"status"`
	Checks       []PeriodCloseCheck `json:"checks"`
	ReadyToClose bool               `json:"ready_to_close"`
}

// GetPeriodCloseChecklist runs a fixed set of read-only checks: the trial
// balance is balanced, nothing is stuck awaiting approval, no vendor
// invoice is sitting in a 3-way-match mismatch hold, and no bank statement
// line dated inside the period is still unmatched (Stage 20.26).
func GetPeriodCloseChecklist(tenantID, periodID string) (*PeriodCloseChecklist, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}

	var name, status, startDate, endDate string
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT period_name, status, start_date, end_date FROM %s.accounting_periods WHERE id = $1`, schema),
		periodID).Scan(&name, &status, &startDate, &endDate); err != nil {
		return nil, fmt.Errorf("period not found: %v", err)
	}

	result := &PeriodCloseChecklist{PeriodID: periodID, PeriodName: name, Status: status, ReadyToClose: true}
	addCheck := func(checkName string, passed bool, detail string) {
		result.Checks = append(result.Checks, PeriodCloseCheck{Name: checkName, Passed: passed, Detail: detail})
		if !passed {
			result.ReadyToClose = false
		}
	}

	addCheck("Period is Open", status == "Open", fmt.Sprintf("current status: %s", status))

	// Scoped to the period's own end date (Stage 29.7.4 made as-of mandatory).
	// That is also the more correct check: closing a period asks whether the
	// ledger balances *as at* that close, not whether it happens to balance
	// once later periods' postings are counted in too.
	tb, err := GetTrialBalance(tenantID, endDate)
	if err != nil {
		return nil, err
	}
	balanced, _ := tb["balanced"].(bool)
	statusMsg, _ := tb["status"].(string)
	addCheck("Trial balance is balanced", balanced, statusMsg)

	pending, err := ListPendingApprovals(tenantID, RoleSuperAdmin, "")
	if err != nil {
		return nil, err
	}
	addCheck("No documents awaiting approval", len(pending) == 0,
		fmt.Sprintf("%d document(s) still Pending Approval", len(pending)))

	var mismatchCount int
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT COUNT(*) FROM %s.documents WHERE doctype = 'VendorInvoice' AND status = 'MismatchHold'`, schema)).
		Scan(&mismatchCount); err != nil {
		return nil, err
	}
	addCheck("No vendor invoices in mismatch hold", mismatchCount == 0,
		fmt.Sprintf("%d vendor invoice(s) in MismatchHold", mismatchCount))

	var unmatchedBank int
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT COUNT(*) FROM %s.documents WHERE doctype = 'BankStatementLine'
		 AND COALESCE(data->>'match_status', 'Unmatched') != 'Matched'
		 AND data->>'txn_date' BETWEEN $1 AND $2`, schema), startDate, endDate).
		Scan(&unmatchedBank); err != nil {
		return nil, err
	}
	addCheck("No unmatched bank statement lines in this period", unmatchedBank == 0,
		fmt.Sprintf("%d bank statement line(s) dated in this period still unmatched", unmatchedBank))

	openTills, unsynced, err := periodTillBlockers(schema, endDate)
	if err != nil {
		return nil, err
	}
	addCheck("No till open or awaiting approval", openTills == 0, fmt.Sprintf("%d till(s) opened by the period end still open or awaiting approval", openTills))
	addCheck("No offline sales waiting to sync", unsynced == 0, fmt.Sprintf("%d offline sale(s) a till reported but the server has not received", unsynced))

	return result, nil
}

// periodTillBlockers (140.12.14) counts the tills opened by the period's end
// that are not Closed, and the offline sales a till's last heartbeat listed
// that are not yet a posted sale on the server.
func periodTillBlockers(schema, endDate string) (openTills, unsynced int, err error) {
	if err = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE doctype = 'POSSession' AND deleted_at IS NULL
		AND status IN ('Open', 'Draft', 'Pending Approval') AND created_at < public.erp_day_start($1::date + 1)`, schema), endDate).Scan(&openTills); err != nil {
		return 0, 0, err
	}
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.pos_offline_heartbeats h, jsonb_array_elements_text(h.cart_numbers) c(n)
		WHERE h.updated_at < public.erp_day_start($1::date + 1)
		  AND NOT EXISTS (SELECT 1 FROM %s.documents d WHERE d.doctype = 'POSCart' AND d.id = c.n)`, schema, schema), endDate).Scan(&unsynced)
	return openTills, unsynced, err
}

// rejectIfCurrentPeriodClosed is called from inside PostDoubleEntry's own
// transaction so the period check and the postings it guards are atomic.
//
// 24.6: previously always checked CURRENT_DATE, so a document posted with a
// backdated transaction date into an already-closed period sailed through
// untouched - period closure was non-binding for backdated entries.
// transactionDate (YYYY-MM-DD) now lets a caller check its own document
// date instead; empty string preserves the exact original CURRENT_DATE
// behavior. As of this pass no document type in this codebase actually
// carries an independent, user-editable transaction date that reaches this
// function (every current PostDoubleEntry call site posts at the moment of
// the action itself, so "today" and "the document's date" are the same
// thing) - this wires the mechanism through so a future backdated-entry
// flow (e.g. a dated SalesInvoice/VendorInvoice field) is covered
// automatically rather than needing another pass through this function.
// Uses the database's own date comparison (not app-server time) either way -
// the same lesson the Stage 14 lockout timezone bug taught: reckon time
// windows against Postgres's clock end-to-end, not a mix of Go and SQL
// clocks.
func rejectIfCurrentPeriodClosed(tx *sql.Tx, schema, docType, docID, transactionDate string) error {
	// 483.5: the period rows are read FOR SHARE. A close changes its row under
	// a row lock (FOR UPDATE, or the history import's UPDATE), so a posting
	// and a close of its month run one after the other: the close waits and
	// its trial-balance snapshot includes the posting, or the posting waits
	// and then reads Closed. Read without a lock, a posting that saw Open
	// could commit after the close and outside its snapshot.
	dateSQL, args := "public.erp_today()", []interface{}{}
	if transactionDate != "" {
		dateSQL, args = "$1::date", []interface{}{transactionDate}
	}
	rows, err := tx.Query(fmt.Sprintf(`
		SELECT period_name, status FROM %s.accounting_periods
		WHERE %s BETWEEN start_date AND end_date
		ORDER BY id FOR SHARE`, schema, dateSQL), args...)
	if err != nil {
		return err
	}
	var name string
	for rows.Next() {
		var period, status string
		if err := rows.Scan(&period, &status); err != nil {
			rows.Close()
			return err
		}
		if status == "Closed" && name == "" {
			name = period
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if name == "" {
		// 340.18: a month reopened for one area takes only that area's
		// postings and journals.
		return rejectIfAreaReopen(tx, schema, docType, docID, transactionDate)
	}

	// Stage 26.6.6: a signed-off BackdatedPostingRequest lets this specific
	// (docType, docID, transactionDate) posting through the closed period
	// anyway, instead of a blanket rejection - the override path this
	// function's own comment above (24.6) said a future backdated-entry
	// flow would need once one existed (Stage 26.6.4's JournalVoucher is
	// the first caller that actually passes a real, user-editable
	// transactionDate here).
	if approved, approvedErr := isBackdatedPostingApproved(tx, schema, docType, docID, transactionDate); approvedErr == nil && approved {
		return nil
	}

	// FIN-0260 (Stage 26.6.10, revisited from Stage 25.9): this is the
	// single choke point every PostDoubleEntry call site already routes
	// through, so coding the error here propagates it to all of them at
	// once - no per-call-site changes needed.
	return &ValidationError{Code: "FIN-0260", Message: fmt.Sprintf("cannot post: transaction date falls within closed accounting period '%s'", name)}
}

// isBackdatedPostingApproved checks for an Approved BackdatedPostingRequest
// matching this exact posting - docID may be "" for callers that don't yet
// have a document id at posting time, in which case there's nothing to
// match against and no override is possible (not an error, just no match).
func isBackdatedPostingApproved(tx *sql.Tx, schema, docType, docID, transactionDate string) (bool, error) {
	if docID == "" {
		return false, nil
	}
	effectiveDate := transactionDate
	if effectiveDate == "" {
		effectiveDate = BusinessToday()
	}
	var count int
	err := tx.QueryRow(fmt.Sprintf(`
		SELECT COUNT(*) FROM %s.documents
		WHERE doctype = 'BackdatedPostingRequest' AND status = 'Approved'
		  AND data->>'target_doctype' = $1 AND data->>'target_document_id' = $2 AND data->>'transaction_date' = $3`, schema),
		docType, docID, effectiveDate).Scan(&count)
	return count > 0, err
}
