package engines

import (
	"testing"
	"wholeops_erp/db"
)

// Item 340.4: the system checks an ended month's close tasks, signs the ones
// that pass and sends one close request; approving it closes the month,
// rejecting it leaves the month open; the worker picks each ended month once.
func TestMonthCloseRequestSignsChecksAndApprovalCloses(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	cleanup := func() {
		for _, q := range []string{
			"DELETE FROM " + schema + ".approval_log WHERE doctype = 'PeriodCloseRequest' AND document_id IN (SELECT id FROM " + schema + ".documents WHERE doctype = 'PeriodCloseRequest' AND data->>'period_name' LIKE 'TEST-MCLOSE-%')",
			"DELETE FROM " + schema + ".documents WHERE doctype = 'PeriodCloseRequest' AND data->>'period_name' LIKE 'TEST-MCLOSE-%'",
			"DELETE FROM " + schema + ".period_close_log WHERE period_id IN (SELECT id FROM " + schema + ".accounting_periods WHERE period_name LIKE 'TEST-MCLOSE-%')",
			"DELETE FROM " + schema + ".period_close_tasks WHERE period_id IN (SELECT id FROM " + schema + ".accounting_periods WHERE period_name LIKE 'TEST-MCLOSE-%')",
			"DELETE FROM " + schema + ".accounting_periods WHERE period_name LIKE 'TEST-MCLOSE-%'",
		} {
			db.DB.Exec(q)
		}
	}
	cleanup()
	defer cleanup()
	adminID := testUserID(t, schema, "admin")

	march, err := CreateAccountingPeriod(tenantID, "TEST-MCLOSE-MAR", "2001-03-01", "2001-03-31", "system")
	if err != nil {
		t.Fatalf("CreateAccountingPeriod: %v", err)
	}
	april, err := CreateAccountingPeriod(tenantID, "TEST-MCLOSE-APR", "2001-04-01", "2001-04-30", "system")
	if err != nil {
		t.Fatalf("CreateAccountingPeriod: %v", err)
	}
	future, err := CreateAccountingPeriod(tenantID, "TEST-MCLOSE-FUT", "2099-01-01", "2099-01-31", "system")
	if err != nil {
		t.Fatalf("CreateAccountingPeriod: %v", err)
	}

	// The worker's pick: March and April have ended; the request goes on the
	// named day of the next month, so on 2001-04-04 with day 5 March is not due.
	has := func(ids []string, id string) bool {
		for _, x := range ids {
			if x == id {
				return true
			}
		}
		return false
	}
	if due, err := monthCloseDue(schema, 5, "2001-04-04"); err != nil || has(due, march) {
		t.Fatalf("March due on 4 April with day 5: %v %v", due, err)
	}
	if due, err := monthCloseDue(schema, 5, "2001-04-05"); err != nil || !has(due, march) || has(due, april) {
		t.Fatalf("on 5 April with day 5 want March only: %v %v", due, err)
	}

	// A month that has not ended is refused.
	if _, err := RaisePeriodCloseRequest(tenantID, future, "system", "system"); validationCode(err) != "FIN-1740" {
		t.Fatalf("future period: want FIN-1740, got %v", err)
	}

	reqID, err := RaisePeriodCloseRequest(tenantID, march, "system", "system")
	if err != nil {
		t.Fatalf("RaisePeriodCloseRequest: %v", err)
	}
	var status string
	db.DB.QueryRow("SELECT status FROM "+schema+".documents WHERE doctype = 'PeriodCloseRequest' AND id = $1", reqID).Scan(&status)
	if status != "Pending Approval" {
		t.Fatalf("request status %q, want Pending Approval", status)
	}
	// Every task is either signed by the system (its check passed) or named
	// in the request as not passed.
	board, err := GetPeriodCloseBoard(tenantID, march, RoleSuperAdmin)
	if err != nil {
		t.Fatalf("board: %v", err)
	}
	if board.CloseRequest == nil || board.CloseRequest.ID != reqID {
		t.Fatalf("board close request %+v, want %s", board.CloseRequest, reqID)
	}
	bySystem := 0
	for _, task := range board.Tasks {
		if task.Status == "Done" {
			if task.SignedBy != "system" {
				t.Fatalf("task %s signed by %q, want system", task.Key, task.SignedBy)
			}
			bySystem++
		}
	}
	if bySystem+len(board.CloseRequest.NotPassed) != len(periodCloseTaskDefs) {
		t.Fatalf("%d signed + %d not passed != %d tasks", bySystem, len(board.CloseRequest.NotPassed), len(periodCloseTaskDefs))
	}
	// Only one request waits at a time; the worker skips a period that has one.
	if _, err := RaisePeriodCloseRequest(tenantID, march, "system", "system"); validationCode(err) != "FIN-1740" {
		t.Fatalf("second request: want FIN-1740, got %v", err)
	}
	if due, _ := monthCloseDue(schema, 1, "2001-06-01"); has(due, march) || !has(due, april) {
		t.Fatalf("after the request want April only: %v", due)
	}
	// Never in a batch: money and month-end decisions are one at a time.
	if !approvalIndividualOnly[PeriodCloseRequestDoctype] {
		t.Fatalf("PeriodCloseRequest must be decided one at a time")
	}

	// Approving closes the month; the remaining tasks carry the approval.
	if err := DecideApproval(tenantID, PeriodCloseRequestDoctype, reqID, adminID, RoleSuperAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	var periodStatus, closedBy string
	db.DB.QueryRow("SELECT status, COALESCE(closed_by, '') FROM "+schema+".accounting_periods WHERE id = $1", march).Scan(&periodStatus, &closedBy)
	if periodStatus != "Closed" || closedBy != adminID {
		t.Fatalf("after approval period %s closed by %q, want Closed by the approver", periodStatus, closedBy)
	}
	var open int
	db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".period_close_tasks WHERE period_id = $1 AND status = 'Open'", march).Scan(&open)
	if open != 0 {
		t.Fatalf("%d task(s) still open after the close", open)
	}
	var applied bool
	db.DB.QueryRow("SELECT COALESCE((data->>'applied')::boolean, false) FROM "+schema+".documents WHERE doctype = 'PeriodCloseRequest' AND id = $1", reqID).Scan(&applied)
	if !applied {
		t.Fatalf("request not marked applied")
	}
	// Applying again is a no-op, not a second close.
	if err := ApplyApprovedPeriodClose(tenantID, reqID, ""); err != nil {
		t.Fatalf("second apply: %v", err)
	}

	// Rejecting leaves the month open, and it can be sent again.
	aprReq, err := RaisePeriodCloseRequest(tenantID, april, adminID, "admin")
	if err != nil {
		t.Fatalf("April request: %v", err)
	}
	if err := DecideApproval(tenantID, PeriodCloseRequestDoctype, aprReq, adminID, RoleSuperAdmin, "", "Rejected", "bank not matched yet"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	db.DB.QueryRow("SELECT status FROM "+schema+".accounting_periods WHERE id = $1", april).Scan(&periodStatus)
	if periodStatus != "Open" {
		t.Fatalf("after rejection April is %s, want Open", periodStatus)
	}
	var rejectedLogged int
	db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".period_close_log WHERE period_id = $1 AND event = 'CLOSE_REJECTED'", april).Scan(&rejectedLogged)
	if rejectedLogged != 1 {
		t.Fatalf("CLOSE_REJECTED logged %d times, want 1", rejectedLogged)
	}
	if due, _ := monthCloseDue(schema, 1, "2001-06-01"); has(due, april) {
		t.Fatalf("the worker must not resend a rejected month: %v", due)
	}
	if _, err := RaisePeriodCloseRequest(tenantID, april, adminID, "admin"); err != nil {
		t.Fatalf("resend after rejection: %v", err)
	}
}
