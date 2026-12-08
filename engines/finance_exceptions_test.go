package engines

import (
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 340.14: each gap in the books becomes one exception with an owner and a
// due date; an overdue one goes to its owner's Approvals; approve accepts it
// (not raised again, a suspense balance only at a new amount), reject sends
// it back with a new due date; a closed gap resolves by itself; and the
// store-day grid shows the day's gaps. The fixtures are dated a few days back
// so they are past the gap days.
func TestAccountingExceptionsOwnersDeadlinesAndStoreDay(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	adminID := testUserID(t, schema, "admin")
	const (
		store, account, other = "TEST-STORE-34014", "T34014", "T34014X"
		till, cart, line, ble = "TEST-PSS-34014", "TEST-CART-34014", "TEST-BSL-34014", "TEST-BLE-34014"
	)
	keyTill := ExceptionTillOpen + "|POSSession|" + till
	keyBill := ExceptionBillUnposted + "|POSCart|" + cart
	keyLine := ExceptionBankLine + "|BankStatementLine|" + line
	keyFail := ExceptionApplyFailed + "|" + BankLineEntryDoctype + "|" + ble
	keySusp := ExceptionSuspense + "|" + account

	var started string
	if err := db.DB.QueryRow(`SELECT to_char(CURRENT_TIMESTAMP, 'YYYY-MM-DD HH24:MI:SS.US')`).Scan(&started); err != nil {
		t.Fatalf("clock: %v", err)
	}
	settings := map[string]string{SuspenseAccountsSetting: account, SuspenseDaysSetting: "7", ExceptionAfterDaysSetting: "2",
		ExceptionDueDaysSetting: "2", ExceptionStoreOwnerSetting: RoleStoreManager, ExceptionBooksOwnerSetting: RoleAdmin}
	saved := map[string]string{}
	for k, v := range settings {
		saved[k] = rawSettingForSchema(schema, k)
		if err := SetSetting(tenantID, k, v, "system"); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}
	cleanup := func() {
		mine := "SELECT id FROM " + schema + ".documents WHERE doctype = 'AccountingException' AND (created_at >= '" + started + "'::timestamp OR data->>'key' LIKE '%34014%')"
		db.DB.Exec("DELETE FROM " + schema + ".approval_log WHERE doctype = 'AccountingException' AND document_id IN (" + mine + ")")
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id IN (" + mine + ")")
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id IN ('" + till + "', '" + cart + "', '" + line + "', '" + ble + "')")
		db.DB.Exec("DELETE FROM " + schema + ".gl_postings WHERE document_id LIKE 'TEST-34014-%'")
		db.DB.Exec("DELETE FROM " + schema + ".gl_accounts WHERE account_code IN ('" + account + "', '" + other + "')")
	}
	cleanup()
	defer func() {
		cleanup()
		for k, v := range saved {
			_ = SetSetting(tenantID, k, v, "system")
		}
	}()

	// Fixtures: a till opened three days ago and still open, a paid bill of
	// that day with no ledger entry, an unmatched bank line five days old, a
	// bank entry that failed, and a suspense balance from ten days ago.
	for _, q := range []string{
		"INSERT INTO " + schema + ".gl_accounts (account_code, account_name, account_type) VALUES ('" + account + "', 'Test suspense 34014', 'Asset'), ('" + other + "', 'Test other 34014', 'Liability')",
		"INSERT INTO " + schema + ".documents (id, doctype, data, status, created_by, created_at) VALUES ('" + till + "', 'POSSession', '{\"location\": \"" + store + "\", \"cashier\": \"cashier1\", \"status\": \"Open\"}', 'Open', 'system', CURRENT_TIMESTAMP - INTERVAL '3 days')",
		"INSERT INTO " + schema + ".documents (id, doctype, data, status, created_by, created_at) VALUES ('" + cart + "', 'POSCart', '{\"location\": \"" + store + "\", \"amount_paid\": 500, \"bill_number\": \"B34014\", \"status\": \"Paid\"}', 'Paid', 'system', CURRENT_TIMESTAMP - INTERVAL '3 days')",
		"INSERT INTO " + schema + ".documents (id, doctype, data, status, created_by) VALUES ('" + line + "', 'BankStatementLine', '{\"txn_date\": \"" + daysBeforeToday(5) + "\", \"match_status\": \"Unmatched\", \"amount\": 1234, \"dr_cr\": \"Debit\", \"description\": \"test 34014\"}', 'Draft', 'system')",
		"INSERT INTO " + schema + ".documents (id, doctype, data, status, created_by) VALUES ('" + ble + "', '" + BankLineEntryDoctype + "', '{\"amount\": 100, \"error\": \"no account\"}', 'Failed', 'system')",
		"INSERT INTO " + schema + ".gl_postings (account_code, debit, credit, document_type, document_id, created_at) VALUES ('" + account + "', 10000, 0, 'JournalEntry', 'TEST-34014-1', CURRENT_TIMESTAMP - INTERVAL '10 days'), ('" + other + "', 0, 10000, 'JournalEntry', 'TEST-34014-1', CURRENT_TIMESTAMP - INTERVAL '10 days')",
	} {
		if _, err := db.DB.Exec(q); err != nil {
			t.Fatalf("fixture: %v\n%s", err, q)
		}
	}
	var day string
	if err := db.DB.QueryRow("SELECT public.erp_local_date(created_at)::text FROM "+schema+".documents WHERE id = $1", cart).Scan(&day); err != nil {
		t.Fatalf("day: %v", err)
	}

	type exc struct{ id, status, owner, location, value, dueAt, amount, round string }
	get := func(key string) []exc {
		t.Helper()
		rows, err := db.DB.Query("SELECT id, status, COALESCE(data->>'owner_role', ''), COALESCE(data->>'location', ''), COALESCE(data->>'value', ''), COALESCE(data->>'due_at', ''), COALESCE(data->>'amount', ''), COALESCE(data->>'round', '') FROM "+schema+".documents WHERE doctype = 'AccountingException' AND data->>'key' = $1 AND deleted_at IS NULL ORDER BY created_at", key)
		if err != nil {
			t.Fatalf("read %s: %v", key, err)
		}
		defer rows.Close()
		var out []exc
		for rows.Next() {
			var e exc
			if err := rows.Scan(&e.id, &e.status, &e.owner, &e.location, &e.value, &e.dueAt, &e.amount, &e.round); err != nil {
				t.Fatalf("scan: %v", err)
			}
			out = append(out, e)
		}
		return out
	}
	one := func(key string) exc {
		t.Helper()
		got := get(key)
		if len(got) != 1 {
			t.Fatalf("%s: want one exception, got %d: %+v", key, len(got), got)
		}
		return got[0]
	}
	scan := func() *AccountingExceptionScan {
		t.Helper()
		res, err := RunAccountingExceptionScan(tenantID)
		if err != nil {
			t.Fatalf("scan: %v", err)
		}
		for _, e := range res.Errors {
			if strings.Contains(e, "34014") {
				t.Fatalf("scan error on a fixture: %s", e)
			}
		}
		return res
	}
	overdue := func(id string) {
		t.Helper()
		if _, err := db.DB.Exec("UPDATE "+schema+".documents SET data = data || jsonb_build_object('due_at', to_char(LOCALTIMESTAMP - INTERVAL '1 hour', 'YYYY-MM-DD HH24:MI:SS')) WHERE id = $1", id); err != nil {
			t.Fatalf("overdue: %v", err)
		}
	}

	// Raised once each, with the right owner, store and a due date two days on.
	if res := scan(); res.Raised < 5 {
		t.Fatalf("first scan raised %d, want at least the 5 fixtures", res.Raised)
	}
	tl := one(keyTill)
	if tl.status != "Open" || tl.owner != RoleStoreManager || tl.location != store {
		t.Fatalf("till exception: %+v", tl)
	}
	// due_at is on the database's clock (LOCALTIMESTAMP), so measure it there:
	// the test machine's zone need not be the database's.
	var hoursOn float64
	if err := db.DB.QueryRow("SELECT EXTRACT(EPOCH FROM ($1::timestamp - LOCALTIMESTAMP)) / 3600", tl.dueAt).Scan(&hoursOn); err != nil || hoursOn < 47 || hoursOn > 49 {
		t.Fatalf("till due_at %q not two days on (%.1f hours, %v)", tl.dueAt, hoursOn, err)
	}
	if b := one(keyBill); b.owner != RoleAdmin || b.amount != "500" || b.location != store {
		t.Fatalf("bill exception: %+v", b)
	}
	if l := one(keyLine); l.owner != RoleAdmin || l.amount != "1234" {
		t.Fatalf("bank line exception: %+v", l)
	}
	if f := one(keyFail); f.owner != RoleAdmin || f.amount != "100" {
		t.Fatalf("failed entry exception: %+v", f)
	}
	if s := one(keySusp); s.value != "Dr10000" || s.amount != "100" {
		t.Fatalf("suspense exception: %+v", s)
	}

	// The store-day grid: the bill's day has the bill unposted, the till open
	// and two exceptions.
	rows, err := StoreDayBooks(tenantID, day, day, store)
	if err != nil || len(rows) != 1 {
		t.Fatalf("store-day: %v %+v", err, rows)
	}
	if r := rows[0]; r["bills"] != 1 || r["posted"] != 0 || r["tills_open"] != 1 || r["exceptions"] != 2 || r["status"] != "Gaps" {
		t.Fatalf("store-day row: %+v", r)
	}
	if r := storeDayRow("S", "2026-01-02", "2026-01-02", 3, 0, 0, 1, 0); r["status"] != "Trading" {
		t.Fatalf("today with an open till is trading: %+v", r)
	}
	if r := storeDayRow("S", "2026-01-01", "2026-01-02", 0, 0, 0, 0, 0); r["status"] != "No sales" {
		t.Fatalf("no bills: %+v", r)
	}
	if r := storeDayRow("S", "2026-01-01", "2026-01-02", 4, 0, 0, 0, 0); r["status"] != "Posted" || r["posted"] != 4 {
		t.Fatalf("all posted: %+v", r)
	}

	// A second scan raises nothing new for the fixtures.
	scan()
	for _, k := range []string{keyTill, keyBill, keyLine, keyFail, keySusp} {
		one(k)
	}

	// Overdue: to the owner's Approvals, one at a time. Approve accepts it
	// and the open till is not raised again.
	if ApprovalBatchEligible(AccountingExceptionDoctype) {
		t.Fatalf("an exception must be decided one at a time")
	}
	overdue(tl.id)
	scan()
	if tl = one(keyTill); tl.status != "Pending Approval" {
		t.Fatalf("overdue till exception: %+v", tl)
	}
	data, _, err := fetchDocData(tenantID, AccountingExceptionDoctype, tl.id)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if r, err := requiredApproverRoleFor(tenantID, AccountingExceptionDoctype, data, 0); err != nil || r != RoleStoreManager {
		t.Fatalf("approver of a store exception: %q %v", r, err)
	}
	if err := DecideApproval(tenantID, AccountingExceptionDoctype, tl.id, adminID, RoleSuperAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	scan()
	if tl = one(keyTill); tl.status != "Accepted" {
		t.Fatalf("accepted till exception: %+v", tl)
	}

	// Reject sends it back to its owner with a new due date.
	b := one(keyBill)
	overdue(b.id)
	scan()
	if err := DecideApproval(tenantID, AccountingExceptionDoctype, b.id, adminID, RoleSuperAdmin, "", "Rejected", "fix the bill"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if b = one(keyBill); b.status != "Open" || b.round != "2" {
		t.Fatalf("sent back bill exception: %+v", b)
	}
	if due, err := time.Parse("2006-01-02 15:04:05", b.dueAt); err != nil || !due.After(time.Now()) {
		t.Fatalf("sent back due_at %q (%v)", b.dueAt, err)
	}

	// An accepted suspense balance is raised again only at a new amount.
	s := one(keySusp)
	overdue(s.id)
	scan()
	if err := DecideApproval(tenantID, AccountingExceptionDoctype, s.id, adminID, RoleSuperAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve suspense: %v", err)
	}
	scan()
	one(keySusp)
	if _, err := db.DB.Exec("INSERT INTO " + schema + ".gl_postings (account_code, debit, credit, document_type, document_id, created_at) VALUES ('" + account + "', 500, 0, 'JournalEntry', 'TEST-34014-2', CURRENT_TIMESTAMP - INTERVAL '9 days'), ('" + other + "', 0, 500, 'JournalEntry', 'TEST-34014-2', CURRENT_TIMESTAMP - INTERVAL '9 days')"); err != nil {
		t.Fatalf("second suspense posting: %v", err)
	}
	scan()
	if got := get(keySusp); len(got) != 2 || got[0].status != "Accepted" || got[1].status != "Open" || got[1].value != "Dr10500" {
		t.Fatalf("suspense at a new amount: %+v", got)
	}

	// Closed gaps resolve by themselves; the accepted till stays accepted.
	for _, q := range []string{
		"UPDATE " + schema + ".documents SET status = 'Closed' WHERE id = '" + till + "'",
		"UPDATE " + schema + ".documents SET deleted_at = CURRENT_TIMESTAMP WHERE id = '" + cart + "'",
		"UPDATE " + schema + ".documents SET data = data || '{\"match_status\": \"Matched\"}' WHERE id = '" + line + "'",
		"UPDATE " + schema + ".documents SET status = 'Rejected' WHERE id = '" + ble + "'",
		"INSERT INTO " + schema + ".gl_postings (account_code, debit, credit, document_type, document_id) VALUES ('" + account + "', 0, 10500, 'JournalEntry', 'TEST-34014-3'), ('" + other + "', 10500, 0, 'JournalEntry', 'TEST-34014-3')",
	} {
		if _, err := db.DB.Exec(q); err != nil {
			t.Fatalf("clear: %v\n%s", err, q)
		}
	}
	scan()
	for _, k := range []string{keyBill, keyLine, keyFail} {
		if e := one(k); e.status != "Resolved" {
			t.Fatalf("%s not resolved: %+v", k, e)
		}
	}
	if got := get(keySusp); got[1].status != "Resolved" {
		t.Fatalf("cleared suspense: %+v", got)
	}
	if tl = one(keyTill); tl.status != "Accepted" {
		t.Fatalf("accepted till after the till closed: %+v", tl)
	}

	// Other code raises and resolves its own (340.16).
	id, raised, err := RaiseAccountingException(tenantID, AccountingExceptionInput{Kind: ExceptionMissingAccount, Key: "missing_account|test-34014", Name: "No account for test 34014"})
	if err != nil || !raised || id == "" {
		t.Fatalf("raise: %q %v %v", id, raised, err)
	}
	if again, raised, err := RaiseAccountingException(tenantID, AccountingExceptionInput{Kind: ExceptionMissingAccount, Key: "missing_account|test-34014"}); err != nil || raised || again != id {
		t.Fatalf("raise twice: %q %v %v", again, raised, err)
	}
	scan() // not a scanned kind: the scan leaves it open
	if e := one("missing_account|test-34014"); e.status != "Open" || e.owner != RoleAdmin {
		t.Fatalf("raised by code: %+v", e)
	}
	if n, err := ResolveAccountingException(tenantID, "missing_account|test-34014", "mapped"); err != nil || n != 1 {
		t.Fatalf("resolve: %d %v", n, err)
	}
}
