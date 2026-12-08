package engines

import (
	"encoding/json"
	"testing"
	"time"

	"wholeops_erp/db"
)

// Item 340.16: a split shares every paisa and balances; a bad split, a split
// on an event that ignores it, and a tie are refused at save; a resolved
// split reaches the posting; a replay for another amount is refused; a
// missing account raises an exception that resolves once the account is
// added; and the dry run shows a journal's lines without posting it.
func TestPostingRulesSplitTieReplayMissingAccountAndDryRun(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const missing = "T34016X"
	saved := rawSettingForSchema(schema, ExceptionsAutoSetting)
	cleanup := func() {
		db.DB.Exec("DELETE FROM " + schema + ".approval_log WHERE document_id LIKE 'T34016-%'")
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id LIKE 'T34016-%'")
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'AccountingException' AND data->>'key' = 'missing_account|" + missing + "'")
		db.DB.Exec("DELETE FROM " + schema + ".gl_postings WHERE document_id LIKE 'T34016-%'")
		db.DB.Exec("DELETE FROM " + schema + ".gl_accounts WHERE account_code = '" + missing + "'")
	}
	cleanup()
	defer func() {
		cleanup()
		_ = SetSetting(tenantID, ExceptionsAutoSetting, saved, "system")
	}()

	// Splits: the largest share takes the remainder, so 10.01 balances.
	shares, err := parsePostingSplit("5320:60, 5330:40")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	r := PostingResolution{Debit: "5320", Credit: "1200", DebitSplit: shares}
	dr, cr := r.Dr(1001), r.Cr(1001)
	if dr["5330"] != 400 || dr["5320"] != 601 || cr["1200"] != 1001 {
		t.Fatalf("split of 1001: Dr %v Cr %v", dr, cr)
	}
	for _, bad := range []string{"5320:60, 5330:30", "5320:100", "5320:50, 5320:50", "5320-50, 5330:50", "5320:0, 5330:100"} {
		if _, err := parsePostingSplit(bad); err == nil {
			t.Errorf("split %q accepted", bad)
		}
	}
	debits, credits := map[string]int64{}, map[string]int64{}
	r.addTo(debits, credits, -1001)
	if credits["5320"] != 601 || credits["5330"] != 400 || debits["1200"] != 1001 {
		t.Fatalf("negative amount goes the other way: Dr %v Cr %v", debits, credits)
	}

	// Save checks.
	for _, c := range []struct {
		name string
		data map[string]interface{}
	}{
		{"split on a control event", map[string]interface{}{"event": PostingEventReceivableControl, "debit_split": "5320:50, 5330:50"}},
		{"account and split on one side", map[string]interface{}{"event": PostingEventAdjustmentDamage, "debit_account": "5320", "debit_split": "5320:50, 5330:50"}},
		{"unknown account in a split", map[string]interface{}{"event": PostingEventAdjustmentDamage, "debit_split": "5320:50, " + missing + ":50"}},
		{"split not adding up", map[string]interface{}{"event": PostingEventAdjustmentDamage, "debit_split": "5320:50, 5330:40"}},
	} {
		if err := validatePostingProfileRules(tenantID, c.data); validationCode(err) != "GLOBAL-0002" {
			t.Errorf("%s: want GLOBAL-0002, got %v", c.name, err)
		}
	}
	good := map[string]interface{}{"event": PostingEventAdjustmentDamage, "debit_split": "5320:70, 5330:30", "legal_entity": "T34016-LE", "effective_from": "2026-01-01"}
	if err := validatePostingProfileRules(tenantID, good); err != nil {
		t.Fatalf("a good split: %v", err)
	}

	// An Approved profile with the split is what the posting resolves to.
	profile := map[string]interface{}{"code": "T34016-P1"}
	for k, v := range good {
		profile[k] = v
	}
	t5510Doc(t, schema, "T34016-P1", "PostingProfile", "Approved", profile)
	acc := ResolvePostingAccounts(tenantID, PostingEventAdjustmentDamage, PostingContext{LegalEntity: "T34016-LE"}, "5190", "1200")
	if got := acc.Dr(1000); acc.Profile != "T34016-P1" || got["5320"] != 700 || got["5330"] != 300 {
		t.Fatalf("resolved split: %+v -> %v", acc, got)
	}

	// Tie: the same match from the same day is refused; another day or
	// another legal entity is not.
	tie := map[string]interface{}{"event": PostingEventAdjustmentDamage, "debit_account": "5330", "legal_entity": "T34016-LE", "effective_from": "2026-01-01", "status": "Draft"}
	if err := validatePostingProfileTie(tenantID, "", tie); validationCode(err) != "GLOBAL-0002" {
		t.Fatalf("tie: want GLOBAL-0002, got %v", err)
	}
	if err := validatePostingProfileTie(tenantID, "T34016-P1", tie); err != nil {
		t.Fatalf("the profile itself is no tie: %v", err)
	}
	tie["effective_from"] = "2026-02-01"
	if err := validatePostingProfileTie(tenantID, "", tie); err != nil {
		t.Fatalf("another start day: %v", err)
	}
	tie["effective_from"], tie["legal_entity"] = "2026-01-01", "T34016-OTHER"
	if err := validatePostingProfileTie(tenantID, "", tie); err != nil {
		t.Fatalf("another legal entity: %v", err)
	}

	// Replay: the same amount is a harmless replay; another amount is refused.
	key := "T34016-REPLAY"
	if err := PostDoubleEntry(tenantID, "Test", "T34016-R", map[string]int64{"5320": 500}, map[string]int64{"1200": 500}, "", key); err != nil {
		t.Fatalf("post: %v", err)
	}
	if err := PostDoubleEntry(tenantID, "Test", "T34016-R", map[string]int64{"5320": 500}, map[string]int64{"1200": 500}, "", key); err != nil {
		t.Fatalf("same replay: %v", err)
	}
	if err := PostDoubleEntry(tenantID, "Test", "T34016-R", map[string]int64{"5320": 700}, map[string]int64{"1200": 700}, "", key); validationCode(err) != "FIN-1745" {
		t.Fatalf("replay for another amount: want FIN-1745, got %v", err)
	}

	// Missing account: an exception while Watch the books is on.
	if err := SetSetting(tenantID, ExceptionsAutoSetting, "true", "system"); err != nil {
		t.Fatalf("setting: %v", err)
	}
	if err := PostDoubleEntry(tenantID, "Test", "T34016-M", map[string]int64{missing: 100}, map[string]int64{"1200": 100}, "", "T34016-MISSING"); validationCode(err) != "FIN-0871" {
		t.Fatalf("missing account: want FIN-0871, got %v", err)
	}
	var excID, excStatus string
	for i := 0; i < 50 && excID == ""; i++ {
		db.DB.QueryRow("SELECT id, status FROM "+schema+".documents WHERE doctype = 'AccountingException' AND data->>'key' = $1",
			"missing_account|"+missing).Scan(&excID, &excStatus)
		if excID == "" {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if excID == "" || excStatus != "Open" {
		t.Fatalf("missing account exception: %q %q", excID, excStatus)
	}
	if _, err := db.DB.Exec("INSERT INTO "+schema+".gl_accounts (account_code, account_name, account_type) VALUES ($1, 'T34016 added', 'Expense')", missing); err != nil {
		t.Fatalf("add account: %v", err)
	}
	if n, err := resolveAddedAccountExceptions(schema, tenantID); err != nil || n < 1 {
		t.Fatalf("resolve: %d %v", n, err)
	}
	db.DB.QueryRow("SELECT status FROM "+schema+".documents WHERE id = $1", excID).Scan(&excStatus)
	if excStatus != "Resolved" {
		t.Fatalf("after the account was added: %s", excStatus)
	}

	// Dry run: a journal waiting for approval shows its lines and stays as it
	// was; one naming an unknown account says why it would not post.
	lines := func(ls ...JournalVoucherLine) string {
		b, _ := json.Marshal(ls)
		return string(b)
	}
	t5510Doc(t, schema, "T34016-JV1", "JournalVoucher", "Pending Approval", map[string]interface{}{"voucher_date": BusinessToday(),
		"lines": lines(JournalVoucherLine{AccountCode: "5320", Debit: 250.5}, JournalVoucherLine{AccountCode: "1200", Credit: 250.5})})
	res, err := DryRunEntry(tenantID, "JournalVoucher", "T34016-JV1")
	if err != nil || res.Source != "preview" || res.Refused != "" || len(res.Lines) != 2 ||
		res.Lines[0].Account != "5320" || res.Lines[0].Debit != 250.5 || res.Lines[1].Account != "1200" || res.Lines[1].Credit != 250.5 {
		t.Fatalf("dry run: %+v %v", res, err)
	}
	var status string
	var rows int
	db.DB.QueryRow("SELECT status FROM " + schema + ".documents WHERE id = 'T34016-JV1'").Scan(&status)
	db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".gl_postings WHERE document_id = 'T34016-JV1'").Scan(&rows)
	if status != "Pending Approval" || rows != 0 {
		t.Fatalf("the dry run changed the voucher: %s, %d ledger rows", status, rows)
	}
	t5510Doc(t, schema, "T34016-JV2", "JournalVoucher", "Pending Approval", map[string]interface{}{"voucher_date": BusinessToday(),
		"lines": lines(JournalVoucherLine{AccountCode: "T34016Y", Debit: 10}, JournalVoucherLine{AccountCode: "1200", Credit: 10})})
	if res, err := DryRunEntry(tenantID, "JournalVoucher", "T34016-JV2"); err != nil || res.Refused == "" || len(res.Lines) != 0 {
		t.Fatalf("dry run of an unknown account: %+v %v", res, err)
	}
	var excs int
	time.Sleep(300 * time.Millisecond)
	db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".documents WHERE doctype = 'AccountingException' AND data->>'key' = 'missing_account|T34016Y'").Scan(&excs)
	if excs != 0 {
		t.Fatalf("a dry run raised an exception")
	}
	if res, err := DryRunEntry(tenantID, "PurchaseOrder", "T34016-NONE"); err != nil || res.Source != "none" {
		t.Fatalf("a doctype with no dry run: %+v %v", res, err)
	}
}
