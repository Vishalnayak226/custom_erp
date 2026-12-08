package engines

import (
	"testing"

	"wholeops_erp/db"
)

// Item 340.13: the bank pass matches a line to its one open book entry,
// pairs money moved between two of the client's banks into one contra entry
// (but not when a line has two partners), posts a line a saved rule fits up
// to the rule's largest approved amount, sends a larger one to Approvals,
// leaves a line a person unmatched, posts nothing twice, and stops posting by
// a rule once it is switched off. A card / UPI fee splits out its GST.
func TestBankAutoPostMatchesPairsAndPostsByRule(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const glA, glB, expense, bankA, bankB = "T34013A", "T34013B", "T34013EX", "T34013-BA", "T34013-BB"
	cleanup := func() {
		for _, q := range []string{
			"DELETE FROM " + schema + ".approval_log WHERE doctype = 'BankLineEntry' AND document_id IN (SELECT id FROM " + schema + ".documents WHERE doctype = 'BankLineEntry' AND data->>'statement_line_id' LIKE 'T34013-%')",
			"DELETE FROM " + schema + ".documents WHERE doctype = 'BankLineEntry' AND data->>'statement_line_id' LIKE 'T34013-%'",
			"DELETE FROM " + schema + ".documents WHERE doctype = 'BankPostingRule' AND data->>'bank_account' LIKE 'T34013-%'",
			"DELETE FROM " + schema + ".gl_postings WHERE account_code LIKE 'T34013%' OR document_id LIKE 'T34013-%'",
			"DELETE FROM " + schema + ".documents WHERE id LIKE 'T34013-%'",
			"DELETE FROM " + schema + ".gl_accounts WHERE account_code LIKE 'T34013%'",
		} {
			db.DB.Exec(q)
		}
	}
	cleanup()
	defer cleanup()
	if _, err := db.DB.Exec("INSERT INTO "+schema+".gl_accounts (account_code, account_name, account_type) VALUES ($1, 'T34013 Bank A', 'Asset'), ($2, 'T34013 Bank B', 'Asset'), ($3, 'T34013 Charges', 'Expense')", glA, glB, expense); err != nil {
		t.Fatalf("accounts: %v", err)
	}
	t5510Doc(t, schema, bankA, "BankAccount", "Active", map[string]interface{}{"code": bankA, "gl_account_code": glA})
	t5510Doc(t, schema, bankB, "BankAccount", "Active", map[string]interface{}{"code": bankB, "gl_account_code": glB})
	today := BusinessToday()
	line := func(id, bank, drCr, desc string, amount float64, extra ...string) {
		d := map[string]interface{}{"bank_account": bank, "txn_date": today, "description": desc, "amount": amount, "dr_cr": drCr, "match_status": "Unmatched"}
		if len(extra) == 2 {
			d[extra[0]] = extra[1]
		}
		t5510Doc(t, schema, id, "BankStatementLine", "Active", d)
	}
	// 1. exact match: a receipt already in the books.
	if err := PostDoubleEntry(tenantID, "JournalEntry", "T34013-J1", map[string]int64{glA: 100000}, map[string]int64{expense: 100000}, today, "T34013-J1"); err != nil {
		t.Fatalf("book entry: %v", err)
	}
	line("T34013-L1", bankA, "Credit", "NEFT IN CUSTOMER", 1000)
	// 2. a transfer A -> B, and an amount with two possible partners.
	line("T34013-L2", bankA, "Debit", "TRF TO OWN AC", 5000)
	line("T34013-L3", bankB, "Credit", "TRF FROM OWN AC", 5000)
	line("T34013-L4", bankA, "Debit", "TRF TO OWN AC", 700)
	line("T34013-L5", bankB, "Credit", "TRF FROM OWN AC", 700)
	line("T34013-L6", bankB, "Credit", "CASH DEP", 700)
	// 3. a rule approved up to 590: within, above, and a line a person unmatched.
	sms := "SMS ALERT CHGS REF"
	ruleID := bankPostingRuleID(bankA, "Debit", sms)
	t5510Doc(t, schema, ruleID, BankPostingRuleDoctype, "Active", map[string]interface{}{
		"bank_account": bankA, "dr_cr": "Debit", "narration_key": sms, "contra_account": expense, "max_amount": 590})
	line("T34013-L7", bankA, "Debit", "SMS ALERT CHGS 30-SEP-2026 REF 1234", 590)
	line("T34013-L8", bankA, "Debit", "SMS ALERT CHGS 31-DEC-2026 REF 9876", 600)
	line("T34013-L9", bankA, "Debit", "SMS ALERT CHGS 31-OCT-2026 REF 5555", 590, "resolution_note", "unmatched by tester: wrong account")

	banks := []bankRef{{bankA, glA}, {bankB, glB}}
	res := runBankAutoPostingFor(tenantID, schema, banks)
	if res.Failed != 0 || res.Matched != 1 || res.Transfers != 1 || res.RulePosted != 1 {
		t.Fatalf("first pass: %+v", res)
	}
	status := func(id string) (string, map[string]interface{}) {
		_, d := t5510Data(t, schema, id)
		s, _ := d["match_status"].(string)
		return s, d
	}
	if s, _ := status("T34013-L1"); s != "Matched" {
		t.Fatalf("exact match: L1 is %s", s)
	}
	for _, id := range []string{"T34013-L2", "T34013-L3"} {
		if s, d := status(id); s != "Matched" || d["match_method"] != "transfer" {
			t.Fatalf("transfer: %s is %s / %v", id, s, d["match_method"])
		}
	}
	if b, a := t5510Net(t, schema, glB, "T34013-L2"), t5510Net(t, schema, glA, "T34013-L2"); b != 500000 || a != -500000 {
		t.Fatalf("transfer entry: B %d, A %d paise; want 500000 / -500000", b, a)
	}
	var legs int
	db.DB.QueryRow("SELECT count(*) FROM " + schema + ".gl_postings WHERE matched_statement_line_id IN ('T34013-L2', 'T34013-L3')").Scan(&legs)
	if legs != 2 {
		t.Fatalf("%d transfer legs matched to the lines, want 2", legs)
	}
	for _, id := range []string{"T34013-L4", "T34013-L5", "T34013-L6", "T34013-L8", "T34013-L9"} {
		if s, _ := status(id); s != "Unmatched" {
			t.Fatalf("%s is %s, want Unmatched", id, s)
		}
	}
	if s, d := status("T34013-L7"); s != "Matched" || d["match_method"] != "posting-rule" || d["rule_id"] != ruleID {
		t.Fatalf("rule posting: L7 is %s / %v / %v", s, d["match_method"], d["rule_id"])
	}
	if got := t5510Net(t, schema, expense, "T34013-L7"); got != 59000 {
		t.Fatalf("rule posting: expense %d paise, want 59000", got)
	}
	for _, id := range []string{"T34013-L8", "T34013-L9"} {
		if got := t5510Net(t, schema, expense, id); got != 0 {
			t.Fatalf("%s posted %d paise without approval", id, got)
		}
	}
	var waiting int
	db.DB.QueryRow("SELECT count(*) FROM " + schema + ".documents WHERE doctype = 'BankLineEntry' AND status = 'Pending Approval' AND data->>'statement_line_id' = 'T34013-L8'").Scan(&waiting)
	if waiting != 1 {
		t.Fatalf("L8 above the rule's amount: %d entries in Approvals, want 1", waiting)
	}

	// Nothing posts twice.
	if again := runBankAutoPostingFor(tenantID, schema, banks); again.Matched+again.Transfers+again.RulePosted != 0 || again.Failed != 0 {
		t.Fatalf("second pass: %+v", again)
	}
	if b := t5510Net(t, schema, glB, "T34013-L2"); b != 500000 {
		t.Fatalf("transfer posted twice: B %d paise", b)
	}

	// Rule off: the next such line waits for a person.
	if code := validationCode(SwitchOffBankPostingRule(tenantID, "T34013-L1", "tester")); code != "FIN-1743" {
		t.Fatalf("rule off on a line no rule posted: want FIN-1743, got %q", code)
	}
	if err := SwitchOffBankPostingRule(tenantID, "T34013-L7", "tester"); err != nil {
		t.Fatalf("rule off: %v", err)
	}
	if st, d := t5510Data(t, schema, ruleID); st != "Inactive" || d["switched_off_by"] != "tester" {
		t.Fatalf("rule after switch off: %s %v", st, d)
	}
	line("T34013-L10", bankA, "Debit", "SMS ALERT CHGS 30-NOV-2026 REF 4321", 590)
	if r := runBankAutoPostingFor(tenantID, schema, banks); r.RulePosted != 0 || r.Failed != 0 {
		t.Fatalf("pass after rule off: %+v", r)
	}
	if s, _ := status("T34013-L10"); s != "Unmatched" || t5510Net(t, schema, expense, "T34013-L10") != 0 {
		t.Fatalf("L10 posted by a switched-off rule: %s", s)
	}

	// A fee of 236 with 18% GST inside is 200 expense and 36 input credit.
	if e, g := settlementFeeSplit(23600, 18); e != 20000 || g != 3600 {
		t.Fatalf("fee split: %d / %d", e, g)
	}
	if e, g := settlementFeeSplit(23600, 0); e != 23600 || g != 0 {
		t.Fatalf("fee split with no rate: %d / %d", e, g)
	}
}
