package engines

// Item 340.14 (ask 340, blueprint EX-01..EX-05, OR-03): every gap in the
// books has an owner and a deadline, and each store-day shows as posted or
// with its gaps listed.
//
// Before, a gap waited in its own place with nobody named for it: a bank line
// nothing explains, a till left open, a sale held offline, a bill with no
// ledger entry, an approved entry that failed to post, a suspense balance
// nobody clears. Now an hourly scan (finance.exceptions_auto) turns each into
// one AccountingException record:
//
//   - It names the role that owns it (Settings > Finance: the store's role
//     for tills and offline sales, the books' role for the rest) and is due
//     the set number of days after it was raised.
//   - When the gap closes, the scan marks it Resolved by itself.
//   - Still open when due, it goes to Home > Approvals for its owner's role
//     (approvals.escalate_to_role may also decide it once it has waited past
//     approvals.escalation_hours, as for any approval). Approve accepts it as
//     it is: the same gap is not raised again, and a suspense balance only at
//     a different amount. Reject sends it back with a new due date. It is
//     decided one at a time, never in a batch.
//   - Other code raises its own exceptions with RaiseAccountingException
//     (340.16: a posting with no account mapped) and clears them with
//     ResolveAccountingException.
//
// "Store-day books" (report store-day-books) is the daily grid: each store's
// day with its bills, how many are in the ledger, the sales still held
// offline, the tills left open and the open exceptions, and whether that day
// is posted or has gaps.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"
)

const (
	AccountingExceptionDoctype = "AccountingException"
	ExceptionsAutoSetting      = "finance.exceptions_auto"
	ExceptionAfterDaysSetting  = "finance.exception_after_days"
	ExceptionDueDaysSetting    = "finance.exception_due_days"
	SuspenseAccountsSetting    = "finance.suspense_accounts"
	SuspenseDaysSetting        = "finance.suspense_days"
	ExceptionStoreOwnerSetting = "finance.exception_owner_store"
	ExceptionBooksOwnerSetting = "finance.exception_owner_books"
	exceptionSystemActor       = "system"
	storeDayBooksReportID      = "store-day-books"
	// exceptionScanCap bounds what one pass raises of each kind; the rest
	// are raised on the next pass.
	exceptionScanCap = 500
)

// The kinds of exception.
const (
	ExceptionSuspense        = "suspense"
	ExceptionBankLine        = "bank_line"
	ExceptionTillOpen        = "till_open"
	ExceptionOfflineSale     = "offline_sale"
	ExceptionOfflineUnsynced = "offline_unsynced"
	ExceptionBillUnposted    = "bill_unposted"
	ExceptionApplyFailed     = "apply_failed"
	ExceptionMissingAccount  = "missing_account" // raised by 340.16
)

// exceptionStoreKinds are owned by the store's role; every other kind by the
// books' role.
var exceptionStoreKinds = map[string]bool{ExceptionTillOpen: true, ExceptionOfflineSale: true, ExceptionOfflineUnsynced: true}

// scannedExceptionKinds are the kinds the scan finds, and so also clears.
var scannedExceptionKinds = []string{ExceptionSuspense, ExceptionBankLine, ExceptionTillOpen, ExceptionOfflineSale,
	ExceptionOfflineUnsynced, ExceptionBillUnposted, ExceptionApplyFailed}

// exceptionAppliedDoctypes are the approval records whose hook posts on
// approval and records "applied"; one approved but not applied, or Failed,
// is an exception.
var exceptionAppliedDoctypes = []string{BankLineEntryDoctype, CustomerWriteOffDoctype, PeriodCloseRequestDoctype}

// exceptionOpenStatuses are the statuses of an exception still to deal with.
const exceptionOpenStatuses = `('Open', 'Draft', 'Pending Approval')`

func init() {
	owners := []SettingOption{{Value: RoleStoreManager, Label: RoleStoreManager}, {Value: RoleAdmin, Label: RoleAdmin},
		{Value: "Accountant", Label: "Accountant"}}
	RegisterSetting(SettingDefinition{Key: ExceptionsAutoSetting, Module: "Finance", Label: "Watch the books for gaps",
		Type: SettingTypeBool, Default: "false",
		Description: "On: every hour each gap in the books becomes an exception with an owner and a due date; one still open when due goes to Approvals."})
	RegisterSetting(SettingDefinition{Key: ExceptionAfterDaysSetting, Module: "Finance", Label: "Gap after",
		Type: SettingTypeInt, Default: "2", Unit: "days", Min: settingBound(1), Max: settingBound(30),
		Description: "How old an unmatched bank line or a sale held offline is before it becomes an exception."})
	RegisterSetting(SettingDefinition{Key: ExceptionDueDaysSetting, Module: "Finance", Label: "Days to fix an exception",
		Type: SettingTypeInt, Default: "2", Unit: "days", Min: settingBound(1), Max: settingBound(30),
		Description: "An exception still open after this goes to its owner's Approvals."})
	RegisterSetting(SettingDefinition{Key: SuspenseAccountsSetting, Module: "Finance", Label: "Suspense and clearing accounts",
		Type: SettingTypeString, Default: "1101,1102,2110,2620",
		Description: "Account codes, comma separated, that should come back to nil."})
	RegisterSetting(SettingDefinition{Key: SuspenseDaysSetting, Module: "Finance", Label: "Suspense older than",
		Type: SettingTypeInt, Default: "7", Unit: "days", Min: settingBound(1), Max: settingBound(90),
		Description: "A balance on those accounts not cleared after this becomes an exception."})
	RegisterSetting(SettingDefinition{Key: ExceptionStoreOwnerSetting, Module: "Finance", Label: "Owner of store gaps",
		Type: SettingTypeSelect, Default: RoleStoreManager, Options: owners,
		Description: "Tills left open and sales held offline."})
	RegisterSetting(SettingDefinition{Key: ExceptionBooksOwnerSetting, Module: "Finance", Label: "Owner of book gaps",
		Type: SettingTypeSelect, Default: RoleAdmin, Options: owners,
		Description: "Bank lines, suspense balances, bills not in the ledger and entries that failed to post."})
	RegisterApprovalDecisionHook(AccountingExceptionDoctype, false, applyAccountingExceptionDecision)
	RegisterReport(ReportDefinition{
		ID: storeDayBooksReportID, Label: "Store-day books", Category: "Finance", ModuleKey: "finance", StoreKey: "store",
		Columns: []ReportColumn{
			{Key: "store", Label: "Store"}, {Key: "day", Label: "Day"}, {Key: "bills", Label: "Bills", Total: true},
			{Key: "posted", Label: "Posted", Total: true}, {Key: "held", Label: "Held offline", Total: true},
			{Key: "tills_open", Label: "Tills open", Total: true}, {Key: "exceptions", Label: "Exceptions", Total: true},
			{Key: "status", Label: "Status"}, {Key: "gaps", Label: "Gaps"},
		},
		Params: []ReportParam{{Key: "from", Label: "From", Type: "date"}, {Key: "to", Label: "To", Type: "date"},
			{Key: "location", Label: "Store", Type: "text"}},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			return StoreDayBooks(tenantID, params["from"], params["to"], params["location"])
		},
	})
}

// AccountingExceptionInput is one gap to raise. Key names the gap: the same
// key is one exception however often it is raised. Value is its state where
// that matters (a suspense balance's amount): an accepted exception holds
// back the same key only at the same value. Blank Key is kind, source record
// type and id.
type AccountingExceptionInput struct {
	Kind          string
	Key           string
	Value         string
	SourceDoctype string
	SourceID      string
	Store         string
	BusinessDate  string
	AmountPaise   int64
	Name          string
	Detail        string
}

func (in *AccountingExceptionInput) key() string {
	if in.Key != "" {
		return in.Key
	}
	return in.Kind + "|" + in.SourceDoctype + "|" + in.SourceID
}

// exceptionOwnerRole is the role that owns a kind, from the settings.
func exceptionOwnerRole(tenantID, kind string) string {
	setting, def := ExceptionBooksOwnerSetting, RoleAdmin
	if exceptionStoreKinds[kind] {
		setting, def = ExceptionStoreOwnerSetting, RoleStoreManager
	}
	if r := strings.TrimSpace(GetSettingString(tenantID, setting)); r != "" {
		return r
	}
	return def
}

// RaiseAccountingException records one gap. An exception already open for
// the key keeps its due date (an Open one takes the new amount and detail);
// one accepted at the same value is not raised again. It reports the
// exception's id and whether a new one was raised.
func RaiseAccountingException(tenantID string, in AccountingExceptionInput) (string, bool, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", false, err
	}
	if strings.TrimSpace(in.Kind) == "" {
		return "", false, fmt.Errorf("an exception needs a kind")
	}
	key := in.key()
	tx, err := db.DB.Begin()
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext($1))`, schema+"|accounting-exception|"+key); err != nil {
		return "", false, err
	}
	var id, status, value string
	err = tx.QueryRow(fmt.Sprintf(`SELECT id, status, COALESCE(data->>'value', '') FROM %s.documents
		WHERE doctype = $1 AND data->>'key' = $2 AND deleted_at IS NULL
		  AND status IN ('Open', 'Draft', 'Pending Approval', 'Approved', 'Accepted')
		ORDER BY (status IN ('Approved', 'Accepted')), created_at DESC LIMIT 1`, schema), AccountingExceptionDoctype, key).Scan(&id, &status, &value)
	if err != nil && err != sql.ErrNoRows {
		return "", false, err
	}
	switch {
	case err == nil && status == "Open":
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('amount', $3::numeric, 'detail', $4::text, 'value', $5::text, 'name', $6::text),
			updated_at = CURRENT_TIMESTAMP WHERE doctype = $1 AND id = $2
			  AND (data->>'amount' IS DISTINCT FROM ($3::numeric)::text OR data->>'detail' IS DISTINCT FROM $4 OR data->>'value' IS DISTINCT FROM $5)`, schema),
			AccountingExceptionDoctype, id, PaiseToRupees(in.AmountPaise), in.Detail, in.Value, exceptionName(in)); err != nil {
			return "", false, err
		}
		return id, false, tx.Commit()
	case err == nil && (status == "Draft" || status == "Pending Approval"):
		return id, false, nil // waiting in Approvals: its version stays as the approver saw it
	case err == nil && value == in.Value:
		return id, false, nil // accepted as it is
	}
	owner := exceptionOwnerRole(tenantID, in.Kind)
	days := GetSettingInt(tenantID, ExceptionDueDaysSetting)
	if days < 1 {
		days = 2
	}
	id = NewDocID("AEX")
	payload, err := json.Marshal(map[string]interface{}{
		"name": exceptionName(in), "kind": in.Kind, "key": key, "value": in.Value,
		"source_doctype": in.SourceDoctype, "source_id": in.SourceID, "location": in.Store,
		"business_date": in.BusinessDate, "amount": PaiseToRupees(in.AmountPaise), "detail": in.Detail,
		"owner_role": owner, "round": 1, "status": "Open",
	})
	if err != nil {
		return "", false, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, $2, $3::jsonb || jsonb_build_object('raised_at', to_char(LOCALTIMESTAMP, 'YYYY-MM-DD HH24:MI:SS'),
		        'due_at', to_char(LOCALTIMESTAMP + make_interval(days => $4), 'YYYY-MM-DD HH24:MI:SS')), 'Open', $5)`, schema),
		id, AccountingExceptionDoctype, string(payload), days, exceptionSystemActor); err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	LogAuditEvent(tenantID, exceptionSystemActor, "ACCOUNTING_EXCEPTION_RAISED", "SUCCESS",
		fmt.Sprintf("Exception %s (%s): %s, owner %s", id, in.Kind, exceptionName(in), owner))
	return id, true, nil
}

// exceptionName is what Home's approval list shows.
func exceptionName(in AccountingExceptionInput) string {
	if in.Name != "" {
		return in.Name
	}
	return in.Kind + " " + in.SourceID
}

// ResolveAccountingException marks the open exceptions of a key Resolved (one
// waiting in Approvals leaves them). It reports how many it resolved.
func ResolveAccountingException(tenantID, key, note string) (int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	return resolveExceptions(schema, tenantID, []string{key}, note)
}

func resolveExceptions(schema, tenantID string, keys []string, note string) (int, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(`UPDATE %s.documents SET status = 'Resolved',
		data = data || jsonb_build_object('status', 'Resolved', 'resolution', $3::text, 'resolved_at', to_char(LOCALTIMESTAMP, 'YYYY-MM-DD HH24:MI:SS')),
		updated_at = CURRENT_TIMESTAMP
		WHERE doctype = $1 AND deleted_at IS NULL AND status IN %s AND data->>'key' = ANY(string_to_array($2, chr(31)))
		RETURNING id`, schema, exceptionOpenStatuses), AccountingExceptionDoctype, strings.Join(keys, "\x1f"), note)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return n, err
		}
		n++
		LogAuditEvent(tenantID, exceptionSystemActor, "ACCOUNTING_EXCEPTION_RESOLVED", "SUCCESS", fmt.Sprintf("Exception %s: %s", id, note))
	}
	return n, rows.Err()
}

// AccountingExceptionScan is what one pass did.
type AccountingExceptionScan struct {
	Found     int      `json:"found"`
	Raised    int      `json:"raised"`
	Resolved  int      `json:"resolved"`
	Escalated int      `json:"escalated"`
	Errors    []string `json:"errors,omitempty"`
}

// RunAccountingExceptionScan finds every gap of the scanned kinds, raises the
// new ones, resolves the ones that closed and sends the overdue ones to
// Approvals.
func RunAccountingExceptionScan(tenantID string) (*AccountingExceptionScan, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	res := &AccountingExceptionScan{}
	found, err := findAccountingGaps(schema, tenantID)
	if err != nil {
		return nil, err
	}
	res.Found = len(found)
	live := map[string]bool{}
	for _, in := range found {
		live[in.key()] = true
		if _, raised, err := RaiseAccountingException(tenantID, in); err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", in.key(), err))
		} else if raised {
			res.Raised++
		}
	}
	// A gap no longer found has closed.
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT DISTINCT data->>'key' FROM %s.documents
		WHERE doctype = $1 AND deleted_at IS NULL AND status IN %s AND data->>'kind' = ANY(string_to_array($2, ','))`, schema, exceptionOpenStatuses),
		AccountingExceptionDoctype, strings.Join(scannedExceptionKinds, ","))
	if err != nil {
		return nil, err
	}
	var closed []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return nil, err
		}
		if !live[key] {
			closed = append(closed, key)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if res.Resolved, err = resolveExceptions(schema, tenantID, closed, "cleared"); err != nil {
		return nil, err
	}
	// 340.16: a posting stopped by a missing account is clear once the
	// account is in the chart (the next posting of the document goes through).
	if n, err := resolveAddedAccountExceptions(schema, tenantID); err != nil {
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", ExceptionMissingAccount, err))
	} else {
		res.Resolved += n
	}
	res.Escalated, err = escalateOverdueExceptions(schema, tenantID, &res.Errors)
	return res, err
}

// resolveAddedAccountExceptions resolves the open missing-account exceptions
// (key "missing_account|<code>") whose account is now in the chart.
func resolveAddedAccountExceptions(schema, tenantID string) (int, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT DISTINCT e.data->>'key' FROM %[1]s.documents e
		WHERE e.doctype = $1 AND e.deleted_at IS NULL AND e.status IN %[2]s AND e.data->>'kind' = $2
		  AND EXISTS (SELECT 1 FROM %[1]s.gl_accounts g WHERE g.account_code = split_part(e.data->>'key', '|', 2))`, schema, exceptionOpenStatuses),
		AccountingExceptionDoctype, ExceptionMissingAccount)
	if err != nil {
		return 0, err
	}
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return 0, err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	rows.Close()
	return resolveExceptions(schema, tenantID, keys, "account added")
}

// findAccountingGaps lists every gap of the scanned kinds as it is now.
func findAccountingGaps(schema, tenantID string) ([]AccountingExceptionInput, error) {
	var out []AccountingExceptionInput
	for _, find := range []func(schema, tenantID string) ([]AccountingExceptionInput, error){
		suspenseGaps, bankLineGaps, tillGaps, offlineGaps, billGaps, appliedGaps,
	} {
		got, err := find(schema, tenantID)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

// daysBeforeToday is the business date n days before today.
func daysBeforeToday(n int) string {
	today, _ := time.Parse("2006-01-02", BusinessToday())
	return today.AddDate(0, 0, -n).Format("2006-01-02")
}

func suspenseAccountCodes(tenantID string) []string {
	var codes []string
	for _, c := range strings.Split(GetSettingString(tenantID, SuspenseAccountsSetting), ",") {
		if c = strings.TrimSpace(c); c != "" {
			codes = append(codes, c)
		}
	}
	return codes
}

// suspenseGaps: the part of a suspense account's balance at the cut-off day
// that nothing has cleared since.
func suspenseGaps(schema, tenantID string) ([]AccountingExceptionInput, error) {
	codes := suspenseAccountCodes(tenantID)
	if len(codes) == 0 {
		return nil, nil
	}
	days := GetSettingInt(tenantID, SuspenseDaysSetting)
	if days < 1 {
		days = 7
	}
	cutoff := daysBeforeToday(days)
	rows, err := db.DB.Query(fmt.Sprintf(`
		WITH acc AS (SELECT DISTINCT unnest(string_to_array($1, ',')) AS code)
		SELECT a.code, COALESCE(MAX(g.account_name), ''),
		       COALESCE(SUM(p.debit - p.credit) FILTER (WHERE p.created_at < public.erp_day_start($2::date)), 0)::bigint,
		       COALESCE(SUM(p.debit) FILTER (WHERE p.created_at >= public.erp_day_start($2::date)), 0)::bigint,
		       COALESCE(SUM(p.credit) FILTER (WHERE p.created_at >= public.erp_day_start($2::date)), 0)::bigint
		  FROM acc a
		  LEFT JOIN %[1]s.gl_accounts g ON g.account_code = a.code
		  LEFT JOIN %[1]s.gl_postings p ON p.account_code = a.code
		 GROUP BY a.code ORDER BY a.code`, schema), strings.Join(codes, ","), cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountingExceptionInput
	for rows.Next() {
		var code, name string
		var old, drAfter, crAfter int64
		if err := rows.Scan(&code, &name, &old, &drAfter, &crAfter); err != nil {
			return nil, err
		}
		aged, side := int64(0), "Dr"
		switch {
		case old > 0:
			aged = old - crAfter
		case old < 0:
			aged, side = -old-drAfter, "Cr"
		}
		if aged <= 0 {
			continue
		}
		out = append(out, AccountingExceptionInput{
			Kind: ExceptionSuspense, Key: ExceptionSuspense + "|" + code, Value: side + strconv.FormatInt(aged, 10),
			SourceDoctype: "GLAccount", SourceID: code, BusinessDate: cutoff, AmountPaise: aged,
			Name:   fmt.Sprintf("%s %s: %s %.2f before %s", code, name, side, PaiseToRupees(aged), cutoff),
			Detail: fmt.Sprintf("Balance on %s at %s not cleared since", code, cutoff),
		})
	}
	return out, rows.Err()
}

// bankLineGaps: statement lines nothing matched, older than the gap days,
// with no entry waiting in Approvals.
func bankLineGaps(schema, tenantID string) ([]AccountingExceptionInput, error) {
	cutoff := daysBeforeToday(exceptionAfterDays(tenantID))
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT l.id, COALESCE(l.data->>'txn_date', ''), COALESCE(l.data->>'dr_cr', ''),
		       COALESCE(NULLIF(l.data->>'amount', '')::numeric, 0), COALESCE(l.data->>'description', '')
		  FROM %[1]s.documents l
		 WHERE l.doctype = 'BankStatementLine' AND l.deleted_at IS NULL
		   AND COALESCE(l.data->>'match_status', 'Unmatched') IN ('Unmatched', 'Exception')
		   AND COALESCE(l.data->>'txn_date', '') <> '' AND (l.data->>'txn_date')::date <= $1::date
		   AND NOT EXISTS (SELECT 1 FROM %[1]s.documents e WHERE e.doctype = $2 AND e.deleted_at IS NULL
		                    AND e.data->>'statement_line_id' = l.id AND e.status IN ('Draft', 'Pending Approval'))
		 ORDER BY 2, 1 LIMIT %[2]d`, schema, exceptionScanCap), cutoff, BankLineEntryDoctype)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountingExceptionInput
	for rows.Next() {
		var id, day, drCr, desc string
		var amount float64
		if err := rows.Scan(&id, &day, &drCr, &amount, &desc); err != nil {
			return nil, err
		}
		way := "in"
		if drCr != "Credit" {
			way = "out"
		}
		out = append(out, AccountingExceptionInput{
			Kind: ExceptionBankLine, SourceDoctype: "BankStatementLine", SourceID: id, BusinessDate: day,
			AmountPaise: RupeesToPaise(amount), Detail: desc,
			Name: fmt.Sprintf("Bank %s %s %.2f not matched", way, day, amount),
		})
	}
	return out, rows.Err()
}

func exceptionAfterDays(tenantID string) int {
	if n := GetSettingInt(tenantID, ExceptionAfterDaysSetting); n > 0 {
		return n
	}
	return 2
}

// tillGaps: tills opened on an earlier business day and not closed.
func tillGaps(schema, tenantID string) ([]AccountingExceptionInput, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'location', ''), public.erp_local_date(created_at)::text,
		       COALESCE(data->>'cashier', '')
		  FROM %s.documents
		 WHERE doctype = 'POSSession' AND deleted_at IS NULL AND status IN ('Open', 'Draft', 'Pending Approval')
		   AND created_at < public.erp_day_start(public.erp_today())
		 ORDER BY created_at LIMIT %d`, schema, exceptionScanCap))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountingExceptionInput
	for rows.Next() {
		var id, store, day, cashier string
		if err := rows.Scan(&id, &store, &day, &cashier); err != nil {
			return nil, err
		}
		out = append(out, AccountingExceptionInput{
			Kind: ExceptionTillOpen, SourceDoctype: "POSSession", SourceID: id, Store: store, BusinessDate: day,
			Name: fmt.Sprintf("Till open since %s · %s", day, store), Detail: "Cashier " + cashier,
		})
	}
	return out, rows.Err()
}

// offlineGaps: sales a till held offline and nobody validated after the gap
// days, and sales a till's last heartbeat (from an earlier day) listed that
// never reached the server.
func offlineGaps(schema, tenantID string) ([]AccountingExceptionInput, error) {
	var out []AccountingExceptionInput
	var held, beats sql.NullString
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT to_regclass('%[1]s.pos_offline_sales')::text, to_regclass('%[1]s.pos_offline_heartbeats')::text`, schema)).Scan(&held, &beats); err != nil {
		return nil, err
	}
	if held.Valid {
		rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(location, ''), COALESCE(cart_number, ''), COALESCE(total, 0)::float8,
			       (COALESCE(sold_at, received_at) AT TIME ZONE public.erp_business_tz())::date::text
			  FROM %s.pos_offline_sales
			 WHERE status = $1 AND (received_at AT TIME ZONE public.erp_business_tz())::date <= $2::date
			 ORDER BY received_at LIMIT %d`, schema, exceptionScanCap), OfflineSalePending, daysBeforeToday(exceptionAfterDays(tenantID)))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, store, cart, day string
			var total float64
			if err := rows.Scan(&id, &store, &cart, &total, &day); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, AccountingExceptionInput{
				Kind: ExceptionOfflineSale, SourceDoctype: "OfflineSale", SourceID: id, Store: store, BusinessDate: day,
				AmountPaise: RupeesToPaise(total), Detail: "Bill " + cart,
				Name: fmt.Sprintf("Offline sale %s held · %s", day, store),
			})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	if beats.Valid {
		rows, err := db.DB.Query(fmt.Sprintf(`SELECT h.session_id, COALESCE(MAX(h.location), ''), public.erp_local_date(MAX(h.updated_at))::text, COUNT(*)
			  FROM %[1]s.pos_offline_heartbeats h, jsonb_array_elements_text(h.cart_numbers) c(n)
			 WHERE h.updated_at < public.erp_day_start(public.erp_today())
			   AND NOT EXISTS (SELECT 1 FROM %[1]s.documents d WHERE d.doctype = 'POSCart' AND d.id = c.n)
			 GROUP BY h.session_id ORDER BY h.session_id LIMIT %[2]d`, schema, exceptionScanCap))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var session, store, day string
			var n int
			if err := rows.Scan(&session, &store, &day, &n); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, AccountingExceptionInput{
				Kind: ExceptionOfflineUnsynced, SourceDoctype: "POSSession", SourceID: session, Store: store, BusinessDate: day,
				Value: strconv.Itoa(n), Detail: fmt.Sprintf("%d sales on the till not on the server", n),
				Name: fmt.Sprintf("%d offline sales not synced · %s", n, store),
			})
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// billGaps: paid bills of the last 31 days before today with no ledger entry.
func billGaps(schema, tenantID string) ([]AccountingExceptionInput, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT d.id, COALESCE(d.data->>'location', ''), public.erp_local_date(d.created_at)::text,
		       COALESCE(d.data->>'bill_number', ''), COALESCE(NULLIF(d.data->>'amount_paid', '')::numeric, 0)::float8
		  FROM %[1]s.documents d
		 WHERE d.doctype = 'POSCart' AND d.status IN ('Paid', 'Settled') AND d.deleted_at IS NULL
		   AND d.created_at >= public.erp_day_start(public.erp_today() - 31) AND d.created_at < public.erp_day_start(public.erp_today())
		   AND COALESCE(NULLIF(d.data->>'amount_paid', '')::numeric, 0) <> 0
		   AND NOT EXISTS (SELECT 1 FROM %[1]s.gl_postings g WHERE g.document_type = 'POSCart' AND g.document_id = d.id)
		 ORDER BY d.created_at LIMIT %[2]d`, schema, exceptionScanCap))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountingExceptionInput
	for rows.Next() {
		var id, store, day, bill string
		var amount float64
		if err := rows.Scan(&id, &store, &day, &bill, &amount); err != nil {
			return nil, err
		}
		if bill == "" {
			bill = id
		}
		out = append(out, AccountingExceptionInput{
			Kind: ExceptionBillUnposted, SourceDoctype: "POSCart", SourceID: id, Store: store, BusinessDate: day,
			AmountPaise: RupeesToPaise(amount), Name: fmt.Sprintf("Bill %s %s not in the ledger · %s", bill, day, store),
		})
	}
	return out, rows.Err()
}

// appliedGaps: entries sent for approval that failed, and entries approved
// an hour ago or more that never posted.
func appliedGaps(schema, tenantID string) ([]AccountingExceptionInput, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT doctype, id, status, public.erp_local_date(created_at)::text,
		       COALESCE(data->>'error', ''), COALESCE(NULLIF(data->>'amount', '')::numeric, 0)::float8
		  FROM %s.documents
		 WHERE doctype = ANY(string_to_array($1, ',')) AND deleted_at IS NULL
		   AND (status = 'Failed' OR (status = 'Approved' AND NOT COALESCE((data->>'applied')::boolean, false)
		                              AND updated_at < CURRENT_TIMESTAMP - INTERVAL '1 hour'))
		 ORDER BY created_at LIMIT %d`, schema, exceptionScanCap), strings.Join(exceptionAppliedDoctypes, ","))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountingExceptionInput
	for rows.Next() {
		var doctype, id, status, day, why string
		var amount float64
		if err := rows.Scan(&doctype, &id, &status, &day, &why, &amount); err != nil {
			return nil, err
		}
		what := "not sent for approval"
		if status == "Approved" {
			what = "approved, not posted"
		}
		out = append(out, AccountingExceptionInput{
			Kind: ExceptionApplyFailed, SourceDoctype: doctype, SourceID: id, BusinessDate: day,
			AmountPaise: RupeesToPaise(amount), Detail: why, Name: fmt.Sprintf("%s %s %s", id, doctype, what),
		})
	}
	return out, rows.Err()
}

// escalateOverdueExceptions sends every Open exception past its due time to
// Approvals, for its owner's role.
func escalateOverdueExceptions(schema, tenantID string, errs *[]string) (int, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents
		WHERE doctype = $1 AND deleted_at IS NULL AND status = 'Open'
		  AND COALESCE(data->>'due_at', '') <> '' AND (data->>'due_at')::timestamp <= LOCALTIMESTAMP
		ORDER BY created_at LIMIT %d`, schema, exceptionScanCap), AccountingExceptionDoctype)
	if err != nil {
		return 0, err
	}
	var due []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		due = append(due, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	rows.Close()
	n := 0
	for _, id := range due {
		r, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Draft', data = data || '{"status": "Draft"}'::jsonb
			WHERE doctype = $1 AND id = $2 AND status = 'Open'`, schema), AccountingExceptionDoctype, id)
		if err != nil {
			return n, err
		}
		if k, _ := r.RowsAffected(); k == 0 {
			continue
		}
		if err := SubmitForApproval(tenantID, AccountingExceptionDoctype, id, exceptionSystemActor, ""); err != nil {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Open', data = data || '{"status": "Open"}'::jsonb
				WHERE doctype = $1 AND id = $2 AND status = 'Draft'`, schema), AccountingExceptionDoctype, id)
			*errs = append(*errs, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		n++
	}
	return n, nil
}

// applyAccountingExceptionDecision is the approval hook: Approve accepts the
// exception as it is; Reject sends it back to its owner with a new due date.
func applyAccountingExceptionDecision(tenantID, docID, decision, actorUserID string) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	who := usernameForUserID(schema, actorUserID)
	switch decision {
	case "Approved":
		_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Accepted',
			data = data || jsonb_build_object('status', 'Accepted', 'accepted_by', $3::text, 'accepted_at', to_char(LOCALTIMESTAMP, 'YYYY-MM-DD HH24:MI:SS')),
			updated_at = CURRENT_TIMESTAMP WHERE doctype = $1 AND id = $2 AND status = 'Approved'`, schema), AccountingExceptionDoctype, docID, who)
	case "Rejected":
		days := GetSettingInt(tenantID, ExceptionDueDaysSetting)
		if days < 1 {
			days = 2
		}
		_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Open',
			data = data || jsonb_build_object('status', 'Open', 'sent_back_by', $3::text, 'round', COALESCE((data->>'round')::int, 1) + 1,
			                                 'due_at', to_char(LOCALTIMESTAMP + make_interval(days => $4), 'YYYY-MM-DD HH24:MI:SS')),
			updated_at = CURRENT_TIMESTAMP WHERE doctype = $1 AND id = $2 AND status = 'Rejected'`, schema), AccountingExceptionDoctype, docID, who, days)
	}
	if err != nil {
		LogSystemError(tenantID, "", "ERROR", "DecideApproval", fmt.Sprintf("AccountingException %s %s: %v", docID, decision, err), "")
	}
}

// accountingExceptionApprover is the role that decides an exception sent to
// Approvals: its owner (340.14). "" when the record names none.
func accountingExceptionApprover(data map[string]interface{}) string {
	r, _ := data["owner_role"].(string)
	return strings.TrimSpace(r)
}

// StartAccountingExceptionWorker runs the scan hourly for the clients that
// turned ExceptionsAutoSetting on.
func StartAccountingExceptionWorker(ctx context.Context, interval time.Duration) {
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
					log.Printf("[BOOK-GAPS] could not list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					tenantID, err := tenantIDForSchema(schema)
					if err != nil || !GetSettingBool(tenantID, ExceptionsAutoSetting) {
						continue
					}
					res, err := RunAccountingExceptionScan(tenantID)
					if err != nil {
						log.Printf("[BOOK-GAPS] %s: %v", schema, err)
						continue
					}
					if len(res.Errors) > 0 {
						log.Printf("[BOOK-GAPS] %s: %d failed: %s", schema, len(res.Errors), strings.Join(res.Errors, "; "))
					}
				}
			}
		}
	}()
}

// StoreDayBooks is the daily grid: one row per store and day from `from` to
// `to` (blank: the 7 days to today), for the stores that traded or have a
// gap in that range.
func StoreDayBooks(tenantID, from, to, store string) ([]map[string]interface{}, error) {
	if to == "" {
		to = BusinessToday()
	}
	toDay, err := time.Parse("2006-01-02", to)
	if err != nil {
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "To", Message: "to must be YYYY-MM-DD"}
	}
	if from == "" {
		from = toDay.AddDate(0, 0, -6).Format("2006-01-02")
	}
	fromDay, err := time.Parse("2006-01-02", from)
	if err != nil {
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "From", Message: "from must be YYYY-MM-DD"}
	}
	if fromDay.After(toDay) || toDay.Sub(fromDay) > 92*24*time.Hour {
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "From", Message: "from must be on or before to, at most 93 days"}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var held sql.NullString
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT to_regclass('%s.pos_offline_sales')::text`, schema)).Scan(&held); err != nil {
		return nil, err
	}
	heldCTE := `SELECT ''::text AS store, NULL::date AS day, 0::bigint AS n WHERE false`
	if held.Valid {
		heldCTE = fmt.Sprintf(`SELECT COALESCE(location, '') AS store, (COALESCE(sold_at, received_at) AT TIME ZONE public.erp_business_tz())::date AS day, COUNT(*) AS n
			FROM %s.pos_offline_sales WHERE status = '%s' GROUP BY 1, 2`, schema, OfflineSalePending)
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		WITH days AS (SELECT d::date AS day FROM generate_series($1::date, $2::date, INTERVAL '1 day') d),
		bills AS (
		  SELECT COALESCE(c.data->>'location', '') AS store, public.erp_local_date(c.created_at) AS day, COUNT(*) AS n,
		         COUNT(*) FILTER (WHERE COALESCE(NULLIF(c.data->>'amount_paid', '')::numeric, 0) <> 0
		                            AND NOT EXISTS (SELECT 1 FROM %[1]s.gl_postings g WHERE g.document_type = 'POSCart' AND g.document_id = c.id)) AS unposted
		    FROM %[1]s.documents c
		   WHERE c.doctype = 'POSCart' AND c.status IN ('Paid', 'Settled') AND c.deleted_at IS NULL
		     AND c.created_at >= public.erp_day_start($1::date) AND c.created_at < public.erp_day_start($2::date + 1)
		   GROUP BY 1, 2),
		tills AS (
		  SELECT COALESCE(data->>'location', '') AS store, public.erp_local_date(created_at) AS day, COUNT(*) AS n
		    FROM %[1]s.documents
		   WHERE doctype = 'POSSession' AND deleted_at IS NULL AND status IN ('Open', 'Draft', 'Pending Approval')
		     AND created_at < public.erp_day_start($2::date + 1)
		   GROUP BY 1, 2),
		held AS (%[2]s),
		exc AS (
		  SELECT COALESCE(data->>'location', '') AS store, (data->>'business_date')::date AS day, COUNT(*) AS n
		    FROM %[1]s.documents
		   WHERE doctype = '%[3]s' AND deleted_at IS NULL AND status IN %[4]s
		     AND COALESCE(data->>'location', '') <> '' AND COALESCE(data->>'business_date', '') <> ''
		   GROUP BY 1, 2),
		stores AS (
		  SELECT store FROM bills UNION SELECT store FROM tills WHERE day >= $1::date
		  UNION SELECT store FROM held WHERE day BETWEEN $1::date AND $2::date
		  UNION SELECT store FROM exc WHERE day BETWEEN $1::date AND $2::date)
		SELECT s.store, d.day::text, COALESCE(b.n, 0), COALESCE(b.unposted, 0), COALESCE(h.n, 0), COALESCE(t.n, 0), COALESCE(e.n, 0)
		  FROM stores s CROSS JOIN days d
		  LEFT JOIN bills b ON b.store = s.store AND b.day = d.day
		  LEFT JOIN tills t ON t.store = s.store AND t.day = d.day
		  LEFT JOIN held h ON h.store = s.store AND h.day = d.day
		  LEFT JOIN exc e ON e.store = s.store AND e.day = d.day
		 WHERE s.store <> '' AND ($3 = '' OR s.store = $3)
		 ORDER BY d.day DESC, s.store`, schema, heldCTE, AccountingExceptionDoctype, exceptionOpenStatuses), from, to, strings.TrimSpace(store))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	today := BusinessToday()
	out := []map[string]interface{}{}
	for rows.Next() {
		var st, day string
		var bills, unposted, heldN, tills, exc int
		if err := rows.Scan(&st, &day, &bills, &unposted, &heldN, &tills, &exc); err != nil {
			return nil, err
		}
		out = append(out, storeDayRow(st, day, today, bills, unposted, heldN, tills, exc))
	}
	return out, rows.Err()
}

// storeDayRow says whether a store's day is posted and lists its gaps. A till
// still open today is the day trading, not a gap.
func storeDayRow(store, day, today string, bills, unposted, held, tills, exc int) map[string]interface{} {
	var gaps []string
	if unposted > 0 {
		gaps = append(gaps, plural(unposted, "bill")+" not in the ledger")
	}
	if held > 0 {
		gaps = append(gaps, plural(held, "sale")+" held offline")
	}
	if tills > 0 && day != today {
		gaps = append(gaps, plural(tills, "till")+" open")
	}
	if exc > 0 {
		gaps = append(gaps, plural(exc, "exception")+" open")
	}
	status := "Posted"
	switch {
	case len(gaps) > 0:
		status = "Gaps"
	case day == today:
		status = "Trading"
	case bills == 0:
		status = "No sales"
	}
	return map[string]interface{}{"store": store, "day": day, "bills": bills, "posted": bills - unposted, "held": held,
		"tills_open": tills, "exceptions": exc, "status": status, "gaps": strings.Join(gaps, " · ")}
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}
