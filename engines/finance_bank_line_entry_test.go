package engines

import (
	"testing"

	"wholeops_erp/db"
)

// Item 340.5: an unmatched bank line is booked to an account only through
// Approvals. Nothing is proposed for a narration never seen; the bank's own
// account and the receivables control account are refused; approval posts
// the line against the account once, matches it and saves the rule; the next
// line with the same narration is proposed from that rule (or, without it,
// from the matched line); the pass sends only lines history explains and
// leaves a line an open book entry could match; a line matched meanwhile
// posts nothing; a rejection posts nothing.
func TestBankLineEntryProposesPostsAndLearns(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const bankGL, expense, bank = "T3405BK", "T3405EX", "T3405-BA"
	cleanup := func() {
		for _, q := range []string{
			"DELETE FROM " + schema + ".approval_log WHERE doctype = 'BankLineEntry' AND document_id IN (SELECT id FROM " + schema + ".documents WHERE doctype = 'BankLineEntry' AND data->>'statement_line_id' LIKE 'T3405-%')",
			"DELETE FROM " + schema + ".documents WHERE doctype = 'BankLineEntry' AND data->>'statement_line_id' LIKE 'T3405-%'",
			"DELETE FROM " + schema + ".documents WHERE doctype = 'BankPostingRule' AND data->>'bank_account' = 'T3405-BA'",
			"DELETE FROM " + schema + ".gl_postings WHERE account_code LIKE 'T3405%' OR document_id LIKE 'T3405-%'",
			"DELETE FROM " + schema + ".documents WHERE id LIKE 'T3405-%'",
			"DELETE FROM " + schema + ".gl_accounts WHERE account_code LIKE 'T3405%'",
		} {
			db.DB.Exec(q)
		}
	}
	cleanup()
	defer cleanup()
	if _, err := db.DB.Exec("INSERT INTO "+schema+".gl_accounts (account_code, account_name, account_type) VALUES ($1, 'T3405 Bank', 'Asset'), ($2, 'T3405 Bank Charges', 'Expense')", bankGL, expense); err != nil {
		t.Fatalf("accounts: %v", err)
	}
	t5510Doc(t, schema, bank, "BankAccount", "Active", map[string]interface{}{"code": bank, "gl_account_code": bankGL})
	adminID := testUserID(t, schema, "admin")
	today := BusinessToday()
	line := func(id, desc string, amount float64) {
		t5510Doc(t, schema, id, "BankStatementLine", "Active", map[string]interface{}{
			"bank_account": bank, "txn_date": today, "description": desc, "amount": amount, "dr_cr": "Debit", "match_status": "Unmatched"})
	}
	l1, l2, l3 := "T3405-L1", "T3405-L2", "T3405-L3"
	line(l1, "SMS ALERT CHGS 30-SEP-2026 REF 1234", 590)
	line(l2, "SMS ALERT CHGS 31-DEC-2026 REF 9876", 590)
	line(l3, "NEFT/88123/SOMEONE NEW", 1234.57)

	if k1, k2 := BankNarrationKey("SMS ALERT CHGS 30-SEP-2026 REF 1234"), BankNarrationKey("SMS ALERT CHGS 31-DEC-2026 REF 9876"); k1 != "SMS ALERT CHGS REF" || k1 != k2 {
		t.Fatalf("narration keys %q / %q", k1, k2)
	}
	if s, err := SuggestBankLineEntry(tenantID, l1); err != nil || s.Account != "" {
		t.Fatalf("first line proposed %+v %v", s, err)
	}
	for _, acc := range []string{"", bankGL, "1300"} {
		if _, err := RaiseBankLineEntry(tenantID, l1, acc, "system", RoleSuperAdmin); validationCode(err) != "FIN-1742" {
			t.Fatalf("book to %q: want FIN-1742, got %v", acc, err)
		}
	}
	raised, err := RaiseBankLineEntry(tenantID, l1, expense, "system", RoleSuperAdmin)
	if err != nil || raised.Status != "Pending Approval" {
		t.Fatalf("raise: %+v %v", raised, err)
	}
	if t5510Net(t, schema, expense, l1) != 0 {
		t.Fatalf("posted before approval")
	}
	if _, err := RaiseBankLineEntry(tenantID, l1, expense, "system", RoleSuperAdmin); validationCode(err) != "FIN-1742" {
		t.Fatalf("second entry: want FIN-1742, got %v", err)
	}
	if err := DecideApproval(tenantID, BankLineEntryDoctype, raised.ID, adminID, RoleSuperAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got, bankNet := t5510Net(t, schema, expense, l1), t5510Net(t, schema, bankGL, l1); got != 59000 || bankNet != -59000 {
		t.Fatalf("money out: expense %d, bank %d paise; want 59000 / -59000", got, bankNet)
	}
	_, ld := t5510Data(t, schema, l1)
	if ld["match_status"] != "Matched" || ld["match_method"] != "entry" || ld["entry_id"] != raised.ID {
		t.Fatalf("line after approval: %v", ld)
	}
	var matched int
	db.DB.QueryRow("SELECT count(*) FROM "+schema+".gl_postings WHERE matched_statement_line_id = $1 AND account_code = $2", l1, bankGL).Scan(&matched)
	if matched != 1 {
		t.Fatalf("%d bank postings matched to the line, want 1", matched)
	}
	if err := ApplyApprovedBankLineEntry(tenantID, raised.ID, adminID); err != nil || t5510Net(t, schema, expense, l1) != 59000 {
		t.Fatalf("re-apply: %v, expense %d", err, t5510Net(t, schema, expense, l1))
	}

	// The next line with the same narration: proposed from the saved rule,
	// and without the rule from the matched line.
	if s, err := SuggestBankLineEntry(tenantID, l2); err != nil || s.Account != expense || s.From != "rule" {
		t.Fatalf("second line from the rule: %+v %v", s, err)
	}
	db.DB.Exec("UPDATE "+schema+".documents SET status = 'Inactive' WHERE doctype = 'BankPostingRule' AND id = $1", bankPostingRuleID(bank, "Debit", "SMS ALERT CHGS REF"))
	if s, err := SuggestBankLineEntry(tenantID, l2); err != nil || s.Account != expense || s.From != "history" || s.Seen != 1 {
		t.Fatalf("second line from history: %+v %v", s, err)
	}

	// The pass: l2 goes to Approvals, l3 (never seen) stays.
	res, err := SuggestBankLineEntries(tenantID, bank, "system", RoleSuperAdmin)
	if err != nil || res.Sent != 1 || res.NoHistory != 1 || res.Failed != 0 {
		t.Fatalf("pass: %+v %v", res, err)
	}
	var e2 string
	db.DB.QueryRow("SELECT id FROM "+schema+".documents WHERE doctype = 'BankLineEntry' AND data->>'statement_line_id' = $1 AND status = 'Pending Approval'", l2).Scan(&e2)
	if again, _ := SuggestBankLineEntries(tenantID, bank, "system", RoleSuperAdmin); again == nil || again.Sent != 0 {
		t.Fatalf("a waiting line was sent again: %+v", again)
	}
	if err := DecideApproval(tenantID, BankLineEntryDoctype, e2, adminID, RoleSuperAdmin, "", "Rejected", "not ours"); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if t5510Net(t, schema, expense, l2) != 0 {
		t.Fatalf("a rejected entry posted")
	}

	// Matched meanwhile: approval posts nothing.
	e3, err := RaiseBankLineEntry(tenantID, l2, expense, "system", RoleSuperAdmin)
	if err != nil {
		t.Fatalf("raise again: %v", err)
	}
	db.DB.Exec("UPDATE "+schema+".documents SET data = data || '{\"match_status\": \"Matched\"}'::jsonb WHERE id = $1", l2)
	if err := DecideApproval(tenantID, BankLineEntryDoctype, e3.ID, adminID, RoleSuperAdmin, "", "Approved", ""); err != nil {
		t.Fatalf("approve matched: %v", err)
	}
	if _, d := t5510Data(t, schema, e3.ID); t5510Net(t, schema, expense, l2) != 0 || d["outcome"] != "Not posted: the line was already Matched" {
		t.Fatalf("matched line: posted %d, outcome %v", t5510Net(t, schema, expense, l2), d["outcome"])
	}

	// An open book entry of the line's amount: left to be matched.
	if err := PostDoubleEntry(tenantID, "JournalVoucher", "T3405-JV", map[string]int64{expense: 123457}, map[string]int64{bankGL: 123457}, today, "T3405-JV"); err != nil {
		t.Fatalf("book entry: %v", err)
	}
	if res, err := SuggestBankLineEntries(tenantID, bank, "system", RoleSuperAdmin); err != nil || res.LeftToMatch != 1 || res.Sent != 0 {
		t.Fatalf("pass with an open book entry: %+v %v", res, err)
	}
}
