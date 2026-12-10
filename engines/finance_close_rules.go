package engines

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"strings"

	"wholeops_erp/db"
)

// Item 340.18: month close - tasks by rule, a trial-balance snapshot at each
// close, and a reopen scoped to one area. Builds on 73.1.10 (period_close.go)
// and 340.4 (finance_month_close.go).
//
//   - A PeriodCloseTaskRule (Finance > Close Tasks) adds a task to the close
//     list of every month not yet closed: a title, what to check, its area
//     and, optionally, an account whose balance must be nil at month end.
//     That balance is the task's system check; a task without an account has
//     no check and is signed by its owner, or by whoever approves the month's
//     close request (340.4). An Inactive rule leaves the lists it is not yet
//     signed in. Task key: "custom_" + the first 12 hex of md5(rule id), so it
//     fits period_close_tasks.task_key whatever the rule's id is.
//   - Every close writes the trial balance at month end (the Trial Balance
//     report's own cut-off: postings made before the day after the month
//     ends) into period_close_snapshots, one row per account per close round.
//     The close board shows it and the accounts that moved since the round
//     before.
//   - A reopen names an area: all (as before), sales, purchase, stock or
//     bank. Approving it
//     resets only that area's tasks and sets accounting_periods.reopen_area;
//     while it is set, postings dated in that month are refused unless their
//     document belongs to the area or is a journal (the way a correction is
//     posted), and bank lines of the month cannot be worked unless the area
//     is bank. The next close clears it.

const PeriodCloseTaskRuleDoctype = "PeriodCloseTaskRule"

// closeAreas are the areas a task belongs to and a reopen names. "all" is a
// full reopen, as before 340.18.
var closeAreas = []string{"sales", "purchase", "stock", "bank"}

func validCloseArea(area string) bool {
	if area == "all" {
		return true
	}
	for _, a := range closeAreas {
		if a == area {
			return true
		}
	}
	return false
}

// periodCloseTaskAreas: the areas each fixed task re-checks after a reopen.
var periodCloseTaskAreas = map[string][]string{
	"bank":            {"bank"},
	"settlement":      {"bank", "sales"},
	"stock_valuation": {"stock"},
	"ap_tieout":       {"purchase"},
	"ar_tieout":       {"sales"},
}

// closeAreaDocTypes: the documents whose postings an area reopen lets
// through. A document type in no list is refused during any area reopen.
var closeAreaDocTypes = map[string][]string{
	"sales": {"SalesInvoice", "POSCart", "POSSession", "POSCashMovement", "CreditNote", "ReturnRequest", "RefundRequest",
		"CustomerReceipt", "CustomerAdvance", "CustomerAdvanceRefund", "CustomerWriteOff", "ExchangeCredit", "StoredValue",
		"MarketplaceSettlement", "MarketplaceSettlementLine", "FulfillmentTask", "SalesIncentive", "AR", DeliveryChallanDoctype, ChallanWriteOffDoctype},
	"purchase": {"VendorInvoice", "VendorCreditNote", "DebitNote", "PurchaseReturn", "GRN", "AP", "TDSDeposit",
		VendorAdvanceDoctype, VendorRebateClaimDoctype, ServiceEntrySheetDoctype},
	"stock": {"GRN", "TransferOrder", "CycleCountLine", "ConsumptionEntry", "ProductionOrder", "SubcontractOrder", "INV",
		InventoryAdjustmentDoctype, MaterialIssueDoctype, MaterialReturnDoctype, TreatmentCorrectionDoctype, "ItemMerge", "BatchConsume", "OwnerStockConsume"},
	"bank": {"BankStatementLine"},
}

// closeAreaJournalDocTypes post in any area reopen: a correction is a journal.
var closeAreaJournalDocTypes = map[string]bool{"JournalVoucher": true, "JournalEntry": true, "REVERSAL": true}

func docTypeInCloseArea(docType, area string) bool {
	if closeAreaJournalDocTypes[docType] {
		return true
	}
	for _, d := range closeAreaDocTypes[area] {
		if d == docType {
			return true
		}
	}
	return false
}

// closeTaskInArea says whether a reopen for area resets the task.
func closeTaskInArea(schema, taskKey, area string) bool {
	if area == "" || area == "all" {
		return true
	}
	if areas, ok := periodCloseTaskAreas[taskKey]; ok {
		for _, a := range areas {
			if a == area {
				return true
			}
		}
		return false
	}
	r, ok := customCloseTaskRule(schema, taskKey)
	return !ok || r.area == "all" || r.area == area
}

const customCloseTaskKeySQL = `'custom_' || left(md5(id), 12)`

type closeTaskRule struct {
	key, title, hint, area, account, status string
}

// customCloseTaskRules reads every rule (any status), keyed by task key.
func customCloseTaskRules(schema string) map[string]closeTaskRule {
	out := map[string]closeTaskRule{}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT `+customCloseTaskKeySQL+`, COALESCE(data->>'title', ''), COALESCE(data->>'hint', ''), COALESCE(NULLIF(data->>'area', ''), 'all'),
		       COALESCE(data->>'account_code', ''), COALESCE(NULLIF(data->>'status', ''), status)
		FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL`, schema), PeriodCloseTaskRuleDoctype)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var r closeTaskRule
		if rows.Scan(&r.key, &r.title, &r.hint, &r.area, &r.account, &r.status) == nil {
			out[r.key] = r
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("customCloseTaskRules: rows: %v", err)
	}
	return out
}

func customCloseTaskRule(schema, key string) (closeTaskRule, bool) {
	if !strings.HasPrefix(key, "custom_") {
		return closeTaskRule{}, false
	}
	r, ok := customCloseTaskRules(schema)[key]
	return r, ok
}

// ensureCustomCloseTasks keeps a month's list in step with the rules while
// the month is not closed: an active rule adds its task, and the open task of
// a rule no longer active leaves. Signed tasks stay.
func ensureCustomCloseTasks(q interface {
	Exec(string, ...interface{}) (sql.Result, error)
}, schema, periodID string, round int) error {
	if _, err := q.Exec(fmt.Sprintf(`
		INSERT INTO %[1]s.period_close_tasks (period_id, task_key, title, close_round)
		SELECT $1::uuid, `+customCloseTaskKeySQL+`, left(data->>'title', 120), $2::int
		FROM %[1]s.documents
		WHERE doctype = $3 AND deleted_at IS NULL AND COALESCE(NULLIF(data->>'status', ''), status) = 'Active'
		  AND COALESCE(data->>'title', '') <> ''
		  AND EXISTS (SELECT 1 FROM %[1]s.accounting_periods WHERE id = $1::uuid AND status <> 'Closed')
		ON CONFLICT (period_id, task_key) DO NOTHING`, schema), periodID, round, PeriodCloseTaskRuleDoctype); err != nil {
		return err
	}
	_, err := q.Exec(fmt.Sprintf(`
		DELETE FROM %[1]s.period_close_tasks
		WHERE period_id = $1 AND task_key LIKE 'custom\_%%' AND status = 'Open'
		  AND EXISTS (SELECT 1 FROM %[1]s.accounting_periods WHERE id = $1::uuid AND status <> 'Closed')
		  AND task_key NOT IN (SELECT `+customCloseTaskKeySQL+` FROM %[1]s.documents
		                       WHERE doctype = $2 AND deleted_at IS NULL AND COALESCE(NULLIF(data->>'status', ''), status) = 'Active')`, schema),
		periodID, PeriodCloseTaskRuleDoctype)
	return err
}

// customCloseTaskCheck: with an account, its balance at month end must be
// nil; without one there is no system check.
func customCloseTaskCheck(schema, key, endDate string) (bool, string) {
	r, ok := customCloseTaskRule(schema, key)
	if !ok {
		return false, "the rule for this task is gone - sign it with evidence"
	}
	account := strings.TrimSpace(r.account)
	if account == "" {
		return false, "no system check - the owner signs it"
	}
	var name string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT account_name FROM %s.gl_accounts WHERE account_code = $1`, schema), account).Scan(&name); err != nil {
		return false, fmt.Sprintf("account %s is not in the chart of accounts", account)
	}
	var balance int64
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(debit), 0) - COALESCE(SUM(credit), 0) FROM %s.gl_postings
		WHERE account_code = $1 AND created_at < public.erp_day_start($2::date + 1)`, schema), account, endDate).Scan(&balance); err != nil {
		return false, "could not read the account: " + err.Error()
	}
	return balance == 0, fmt.Sprintf("%s %s at month end: %.2f", account, name, PaiseToRupees(balance))
}

// periodCloseTaskList is the board's list: the fixed tasks, then the
// period's rule tasks by title.
func periodCloseTaskList(schema string, present map[string]PeriodCloseTask) []periodCloseTaskDef {
	list := append([]periodCloseTaskDef{}, periodCloseTaskDefs...)
	rules := customCloseTaskRules(schema)
	var custom []periodCloseTaskDef
	for key, t := range present {
		if !strings.HasPrefix(key, "custom_") {
			continue
		}
		d := periodCloseTaskDef{Key: key, Title: t.Title, Hint: "Added in Close Tasks."}
		if r, ok := rules[key]; ok {
			d.Title, d.Hint = r.title, r.hint
			if r.account != "" {
				d.Hint = strings.TrimSpace(d.Hint + fmt.Sprintf(" Account %s must be nil at month end.", r.account))
			}
		}
		custom = append(custom, d)
	}
	sort.Slice(custom, func(i, j int) bool { return custom[i].Title < custom[j].Title })
	return append(list, custom...)
}

// writePeriodCloseSnapshot keeps the trial balance at month end for this
// close round, inside the close's own transaction.
func writePeriodCloseSnapshot(tx *sql.Tx, schema, periodID string, round int, endDate string) error {
	_, err := tx.Exec(fmt.Sprintf(`
		INSERT INTO %[1]s.period_close_snapshots (period_id, close_round, account_code, debit, credit)
		SELECT $1::uuid, $2::int, account_code, COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0)
		FROM %[1]s.gl_postings WHERE created_at < public.erp_day_start($3::date + 1)
		GROUP BY account_code
		ON CONFLICT (period_id, close_round, account_code) DO NOTHING`, schema), periodID, round, endDate)
	return err
}

type PeriodCloseSnapshotRow struct {
	Account string  `json:"account"`
	Name    string  `json:"name"`
	Debit   float64 `json:"debit"`
	Credit  float64 `json:"credit"`
	// Before is the account's net (debit - credit) at the previous round's
	// close; only on Changed rows.
	Before *float64 `json:"before,omitempty"`
}

type PeriodCloseSnapshot struct {
	Round     int                      `json:"round"`
	TakenAt   string                   `json:"taken_at"`
	Debit     float64                  `json:"debit"`
	Credit    float64                  `json:"credit"`
	Rows      []PeriodCloseSnapshotRow `json:"rows"`
	PrevRound int                      `json:"prev_round,omitempty"`
	Changed   []PeriodCloseSnapshotRow `json:"changed"`
}

// latestPeriodCloseSnapshot is the newest round's snapshot, with the
// accounts whose net moved since the round before it. nil when the month
// has never closed since 340.18.
func latestPeriodCloseSnapshot(schema, periodID string) *PeriodCloseSnapshot {
	var rounds []int
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT DISTINCT close_round FROM %s.period_close_snapshots WHERE period_id = $1 ORDER BY close_round DESC LIMIT 2`, schema), periodID)
	if err != nil {
		return nil
	}
	for rows.Next() {
		var r int
		if rows.Scan(&r) == nil {
			rounds = append(rounds, r)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("latestPeriodCloseSnapshot: rows: %v", err)
	}
	rows.Close()
	if len(rounds) == 0 {
		return nil
	}
	read := func(round int) (map[string]PeriodCloseSnapshotRow, []string, string) {
		out := map[string]PeriodCloseSnapshotRow{}
		var order []string
		var taken string
		rs, err := db.DB.Query(fmt.Sprintf(`
			SELECT s.account_code, COALESCE(a.account_name, ''), s.debit, s.credit, to_char(s.created_at, 'YYYY-MM-DD HH24:MI')
			FROM %[1]s.period_close_snapshots s LEFT JOIN %[1]s.gl_accounts a ON a.account_code = s.account_code
			WHERE s.period_id = $1 AND s.close_round = $2 ORDER BY s.account_code`, schema), periodID, round)
		if err != nil {
			return out, order, taken
		}
		defer rs.Close()
		for rs.Next() {
			var r PeriodCloseSnapshotRow
			var d, c int64
			if rs.Scan(&r.Account, &r.Name, &d, &c, &taken) == nil {
				r.Debit, r.Credit = PaiseToRupees(d), PaiseToRupees(c)
				out[r.Account] = r
				order = append(order, r.Account)
			}
		}
		if err := rs.Err(); err != nil {
			log.Printf("latestPeriodCloseSnapshot.func: rows: %v", err)
		}
		return out, order, taken
	}
	cur, order, taken := read(rounds[0])
	s := &PeriodCloseSnapshot{Round: rounds[0], TakenAt: taken, Rows: []PeriodCloseSnapshotRow{}, Changed: []PeriodCloseSnapshotRow{}}
	var dPaise, cPaise int64
	for _, k := range order {
		r := cur[k]
		dPaise += RupeesToPaise(r.Debit)
		cPaise += RupeesToPaise(r.Credit)
		s.Rows = append(s.Rows, r)
	}
	s.Debit, s.Credit = PaiseToRupees(dPaise), PaiseToRupees(cPaise)
	if len(rounds) < 2 {
		return s
	}
	s.PrevRound = rounds[1]
	prev, prevOrder, _ := read(rounds[1])
	net := func(r PeriodCloseSnapshotRow) int64 { return RupeesToPaise(r.Debit) - RupeesToPaise(r.Credit) }
	seen := map[string]bool{}
	for _, k := range append(order, prevOrder...) {
		if seen[k] {
			continue
		}
		seen[k] = true
		c, p := cur[k], prev[k]
		if net(c) == net(p) {
			continue
		}
		before := PaiseToRupees(net(p))
		row := c
		if row.Account == "" {
			row = PeriodCloseSnapshotRow{Account: k, Name: p.Name}
		}
		row.Before = &before
		s.Changed = append(s.Changed, row)
	}
	sort.Slice(s.Changed, func(i, j int) bool { return s.Changed[i].Account < s.Changed[j].Account })
	return s
}

// rejectIfAreaReopen is rejectIfCurrentPeriodClosed's second half: a month
// open for one area refuses other areas' postings. date "" is today.
func rejectIfAreaReopen(tx *sql.Tx, schema, docType, docID, transactionDate string) error {
	var name, area string
	err := tx.QueryRow(fmt.Sprintf(`
		SELECT period_name, reopen_area FROM %s.accounting_periods
		WHERE status <> 'Closed' AND COALESCE(reopen_area, '') NOT IN ('', 'all')
		  AND COALESCE(NULLIF($1, '')::date, public.erp_today()) BETWEEN start_date AND end_date
		LIMIT 1`, schema), transactionDate).Scan(&name, &area)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if docTypeInCloseArea(docType, area) {
		return nil
	}
	if approved, aerr := isBackdatedPostingApproved(tx, schema, docType, docID, transactionDate); aerr == nil && approved {
		return nil
	}
	return &ValidationError{Code: "FIN-1744", Message: fmt.Sprintf("cannot post: '%s' is open for %s only - post a journal, or reopen it for all areas", name, area)}
}

// periodReopenAreaFor is the area a month's bank lines may be worked in:
// "" when the line's month is not an area reopen.
func periodReopenAreaFor(tx *sql.Tx, schema, date string) string {
	var area string
	_ = tx.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(reopen_area, '') FROM %s.accounting_periods
		WHERE status <> 'Closed' AND COALESCE(reopen_area, '') NOT IN ('', 'all') AND $1::date BETWEEN start_date AND end_date
		LIMIT 1`, schema), date).Scan(&area)
	return area
}

// closeAreaLabel names an area in messages and the history.
func closeAreaLabel(area string) string {
	if area == "" || area == "all" {
		return "all areas"
	}
	return area
}
