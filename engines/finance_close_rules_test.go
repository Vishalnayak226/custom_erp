package engines

import (
	"strings"
	"testing"
	"wholeops_erp/db"
)

// signEveryBoardTaskForTest signs every open task on the board, rule tasks
// included, as manager1.
func signEveryBoardTaskForTest(t *testing.T, tenantID, periodID string) {
	t.Helper()
	board, err := GetPeriodCloseBoard(tenantID, periodID, RoleSuperAdmin)
	if err != nil {
		t.Fatalf("board: %v", err)
	}
	for _, task := range board.Tasks {
		if task.Status != "Open" {
			continue
		}
		if err := AssignPeriodCloseTask(tenantID, periodID, task.Key, "manager1", "admin", RoleSuperAdmin); err != nil {
			t.Fatalf("assign %s: %v", task.Key, err)
		}
		if err := SignOffPeriodCloseTask(tenantID, periodID, task.Key, "Done", "checked for the test fixture", "", "manager1"); err != nil {
			t.Fatalf("sign %s: %v", task.Key, err)
		}
	}
}

func closeBoardTask(b *PeriodCloseBoard, key string) *PeriodCloseTask {
	for i := range b.Tasks {
		if b.Tasks[i].Key == key {
			return &b.Tasks[i]
		}
	}
	return nil
}

// 340.18: close tasks from rules the owner adds, a trial balance kept at each
// close, and a reopen for one area that takes only that area's postings and
// re-signs only that area's tasks. The month is in June 2026: the shared test
// database keeps an open till from 30 July 2026, and an open till blocks the
// close of any month that ends after it opened.
func TestPeriodCloseRulesSnapshotAndScopedReopen(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const ruleID, account, periodName, day = "TEST-CTR-34018", "T34018", "TEST-PERIOD-34018", "2026-06-03"
	post := func(docType, docID string, debits, credits map[string]int64) error {
		return PostDoubleEntry(tenantID, docType, docID, debits, credits, day, "", PostingOptions{PostedAt: day})
	}
	var periodID string
	cleanup := func() {
		if periodID != "" {
			db.DB.Exec("DELETE FROM "+schema+".period_close_log WHERE period_id = $1", periodID)
			db.DB.Exec("DELETE FROM "+schema+".period_close_snapshots WHERE period_id = $1", periodID)
		}
		db.DB.Exec("DELETE FROM " + schema + ".approval_log WHERE doctype = 'PeriodReopenRequest' AND document_id IN (SELECT id FROM " + schema + ".documents WHERE doctype = 'PeriodReopenRequest' AND data->>'period_name' = '" + periodName + "')")
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'PeriodReopenRequest' AND data->>'period_name' = '" + periodName + "'")
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'PeriodCloseRequest' AND data->>'period_name' = '" + periodName + "'")
		db.DB.Exec("DELETE FROM " + schema + ".accounting_periods WHERE period_name = '" + periodName + "'")
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'PeriodCloseTaskRule' AND id = '" + ruleID + "'")
		db.DB.Exec("DELETE FROM " + schema + ".gl_postings WHERE document_id LIKE 'TEST-34018-%'")
		db.DB.Exec("DELETE FROM " + schema + ".gl_accounts WHERE account_code = '" + account + "'")
	}
	cleanup()
	defer cleanup()

	if _, err := db.DB.Exec("INSERT INTO "+schema+".gl_accounts (account_code, account_name, account_type) VALUES ($1, 'Test suspense 34018', 'Liability')", account); err != nil {
		t.Fatalf("test account: %v", err)
	}
	insertTestDoc(t, schema, ruleID, PeriodCloseTaskRuleDoctype, map[string]interface{}{
		"title": "Test suspense at nil 34018", "area": "sales", "account_code": account, "status": "Active",
	})
	var ruleKey string
	if err := db.DB.QueryRow("SELECT " + customCloseTaskKeySQL + " FROM " + schema + ".documents WHERE id = '" + ruleID + "'").Scan(&ruleKey); err != nil {
		t.Fatalf("rule key: %v", err)
	}

	periodID, err = CreateAccountingPeriod(tenantID, periodName, "2026-06-01", "2026-06-05", "system")
	if err != nil {
		t.Fatalf("CreateAccountingPeriod: %v", err)
	}

	// An Active rule adds its task, with the account-at-nil check.
	board, err := GetPeriodCloseBoard(tenantID, periodID, RoleSuperAdmin)
	if err != nil {
		t.Fatalf("board: %v", err)
	}
	task := closeBoardTask(board, ruleKey)
	if task == nil || len(board.Tasks) != len(periodCloseTaskDefs)+1 {
		t.Fatalf("rule task missing: %d tasks", len(board.Tasks))
	}
	if !task.CheckPassed || !strings.Contains(task.CheckDetail, account) {
		t.Fatalf("empty account should pass its check: %v %q", task.CheckPassed, task.CheckDetail)
	}
	if err := post("JournalEntry", "TEST-34018-JE1", map[string]int64{"1100": 500}, map[string]int64{account: 500}); err != nil {
		t.Fatalf("post to the test account: %v", err)
	}
	board, _ = GetPeriodCloseBoard(tenantID, periodID, RoleSuperAdmin)
	if task = closeBoardTask(board, ruleKey); task == nil || task.CheckPassed {
		t.Fatalf("an account with a balance should fail its check: %+v", task)
	}

	// An Inactive rule takes its open task off the month; Active brings it back.
	if _, err := db.DB.Exec("UPDATE "+schema+".documents SET data = jsonb_set(data, '{status}', '\"Inactive\"') WHERE id = $1", ruleID); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	board, _ = GetPeriodCloseBoard(tenantID, periodID, RoleSuperAdmin)
	if closeBoardTask(board, ruleKey) != nil || len(board.Tasks) != len(periodCloseTaskDefs) {
		t.Fatalf("inactive rule still on the board: %d tasks", len(board.Tasks))
	}
	if _, err := db.DB.Exec("UPDATE "+schema+".documents SET data = jsonb_set(data, '{status}', '\"Active\"') WHERE id = $1", ruleID); err != nil {
		t.Fatalf("reactivate: %v", err)
	}

	// The fixed tasks alone do not close the month: the rule task is open.
	signAllCloseTasksForTest(t, tenantID, periodID)
	adminID, systemID := testUserID(t, schema, "admin"), testUserID(t, schema, "system")
	if code := validationCode(CloseAccountingPeriod(tenantID, periodID, adminID)); code != "FIN-0501" {
		t.Fatalf("close with the rule task open: %q, want FIN-0501", code)
	}
	signEveryBoardTaskForTest(t, tenantID, periodID)
	if err := CloseAccountingPeriod(tenantID, periodID, adminID); err != nil {
		t.Fatalf("close: %v", err)
	}

	// The close keeps the trial balance.
	board, _ = GetPeriodCloseBoard(tenantID, periodID, RoleSuperAdmin)
	if board.Snapshot == nil || board.Snapshot.Round != 1 || board.Snapshot.PrevRound != 0 || len(board.Snapshot.Rows) == 0 {
		t.Fatalf("snapshot after the first close: %+v", board.Snapshot)
	}
	found := false
	for _, r := range board.Snapshot.Rows {
		if r.Account == account && r.Credit == 5 {
			found = true
		}
	}
	if !found {
		t.Fatalf("snapshot lacks %s credit 5.00", account)
	}

	// A reopen names a valid area.
	if _, err := RequestPeriodReopenArea(tenantID, periodID, "a stock count correction came in late", "payroll", adminID, "admin", RoleSuperAdmin); validationCode(err) != "FIN-0507" {
		t.Fatalf("reopen for an unknown area: %v", err)
	}
	reqID, err := RequestPeriodReopenArea(tenantID, periodID, "a stock count correction came in late", "stock", adminID, "admin", RoleSuperAdmin)
	if err != nil {
		t.Fatalf("RequestPeriodReopenArea: %v", err)
	}
	withSelfApproval(t, tenantID, SelfApprovalNobody)
	if err := DecideApproval(tenantID, "PeriodReopenRequest", reqID, systemID, RoleSuperAdmin, "", "Approved", "count sheet seen"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	board, _ = GetPeriodCloseBoard(tenantID, periodID, RoleSuperAdmin)
	if board.Status != "Open" || board.ReopenArea != "stock" || board.CloseRound != 2 {
		t.Fatalf("after a stock reopen: status %s area %q round %d", board.Status, board.ReopenArea, board.CloseRound)
	}
	// Only the stock task is open again; the rest keep their sign-off.
	for _, tk := range board.Tasks {
		want := "Done"
		if tk.Key == "stock_valuation" {
			want = "Open"
		}
		if tk.Status != want {
			t.Fatalf("task %s after a stock reopen: %s, want %s", tk.Key, tk.Status, want)
		}
	}

	// Stock postings and journals go in; a sale is refused.
	if code := validationCode(post("SalesInvoice", "TEST-34018-SI", map[string]int64{"1100": 100}, map[string]int64{"4100": 100})); code != "FIN-1744" {
		t.Fatalf("sale in a month open for stock: %q, want FIN-1744", code)
	}
	if err := post("TransferOrder", "TEST-34018-TO", map[string]int64{"1100": 200}, map[string]int64{account: 200}); err != nil {
		t.Fatalf("stock posting in a month open for stock: %v", err)
	}
	if err := post("JournalEntry", "TEST-34018-JE2", map[string]int64{account: 700}, map[string]int64{"1100": 700}); err != nil {
		t.Fatalf("journal in a month open for stock: %v", err)
	}

	// Re-close: sign the stock task again; the area clears and the second
	// snapshot shows what moved.
	if code := validationCode(CloseAccountingPeriod(tenantID, periodID, adminID)); code != "FIN-0501" {
		t.Fatalf("re-close with the stock task open: %q, want FIN-0501", code)
	}
	signEveryBoardTaskForTest(t, tenantID, periodID)
	if err := CloseAccountingPeriod(tenantID, periodID, adminID); err != nil {
		t.Fatalf("re-close: %v", err)
	}
	board, _ = GetPeriodCloseBoard(tenantID, periodID, RoleSuperAdmin)
	if board.ReopenArea != "" || board.Snapshot == nil || board.Snapshot.Round != 2 || board.Snapshot.PrevRound != 1 {
		t.Fatalf("after the re-close: area %q snapshot %+v", board.ReopenArea, board.Snapshot)
	}
	moved := map[string]bool{}
	for _, r := range board.Snapshot.Changed {
		moved[r.Account] = true
		if r.Account == account && (r.Before == nil || *r.Before != -5) {
			t.Fatalf("%s before: %v, want -5", account, r.Before)
		}
	}
	if !moved[account] || !moved["1100"] {
		t.Fatalf("changed accounts %v, want %s and 1100", moved, account)
	}

	// A reopen for all areas opens every task, the rule task included, and
	// takes any posting.
	reqID, err = RequestPeriodReopenArea(tenantID, periodID, "the whole month needs another look", "", adminID, "admin", RoleSuperAdmin)
	if err != nil {
		t.Fatalf("full reopen request: %v", err)
	}
	if err := DecideApproval(tenantID, "PeriodReopenRequest", reqID, systemID, RoleSuperAdmin, "", "Approved", "agreed"); err != nil {
		t.Fatalf("approve full reopen: %v", err)
	}
	board, _ = GetPeriodCloseBoard(tenantID, periodID, RoleSuperAdmin)
	if board.Status != "Open" || board.ReopenArea != "" || board.AllSigned {
		t.Fatalf("after a full reopen: status %s area %q allSigned %v", board.Status, board.ReopenArea, board.AllSigned)
	}
	if task = closeBoardTask(board, ruleKey); task == nil || task.Status != "Open" {
		t.Fatalf("rule task after a full reopen: %+v", task)
	}
	if err := post("SalesInvoice", "TEST-34018-SI2", map[string]int64{"1100": 100}, map[string]int64{"4100": 100}); err != nil {
		t.Fatalf("sale after a full reopen: %v", err)
	}
}
