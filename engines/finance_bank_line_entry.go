package engines

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"wholeops_erp/db"
)

// Item 340.5: a bank line that nothing in the books matches becomes an entry
// to approve. Before this such a line waited in the workbench exception queue
// until someone posted a journal for it and matched the two by hand.
//
// A BankLineEntry names the line and the account its money came from or went
// to. The account is proposed: first from a saved rule for the line's
// narration, then from the lines with the same narration that were matched
// before (the account on the other side of the entry they matched). A person
// may name another. The entry goes to Approvals, where it may be decided in
// Approve all. Approving it posts the line against that account (money in:
// Dr bank / Cr account; money out: Dr account / Cr bank), matches the posting
// to the line, and saves the rule "this narration on this bank goes to this
// account", so the next such line is proposed the same way.
//
// A line with an open book entry of the same amount is left to be matched,
// never booked twice. Receivables and payables control accounts are refused:
// money from a customer or to a supplier is matched to its receipt or
// payment, which knows the party.

const (
	BankLineEntryDoctype   = "BankLineEntry"
	BankPostingRuleDoctype = "BankPostingRule"
)

func init() {
	RegisterApprovalDecisionHook(BankLineEntryDoctype, false, applyBankLineEntryDecision)
}

func bankEntryRefusal(format string, a ...interface{}) error {
	return &ValidationError{Code: "FIN-1742", Message: fmt.Sprintf(format, a...)}
}

type bankEntryQ interface {
	Query(string, ...interface{}) (*sql.Rows, error)
	QueryRow(string, ...interface{}) *sql.Row
}

var bankNarrationNoise = map[string]bool{
	"JAN": true, "FEB": true, "MAR": true, "APR": true, "MAY": true, "JUN": true, "JUL": true, "AUG": true, "SEP": true, "SEPT": true, "OCT": true, "NOV": true, "DEC": true,
	"JANUARY": true, "FEBRUARY": true, "MARCH": true, "APRIL": true, "JUNE": true, "JULY": true, "AUGUST": true, "SEPTEMBER": true, "OCTOBER": true, "NOVEMBER": true, "DECEMBER": true,
}

// BankNarrationKey is what stays the same between two bank lines of the same
// kind: the words of the narration, upper-cased, without numbers, dates,
// months or one-letter pieces, first six words. "UPI/41234/RENT NOV/landlord@okhdfc"
// and "UPI/49876/RENT DEC/landlord@okhdfc" both give "UPI RENT LANDLORD OKHDFC".
func BankNarrationKey(desc string) string {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToUpper(desc), func(r rune) bool { return r < 'A' || r > 'Z' }) {
		if len(w) < 2 || bankNarrationNoise[w] {
			continue
		}
		if n := len(words); n > 0 && words[n-1] == w {
			continue
		}
		words = append(words, w)
		if len(words) == 6 {
			break
		}
	}
	return strings.Join(words, " ")
}

// checkBankEntryAccount is the account a bank line may be booked to: in the
// chart, not blocked, open to manual posting, not a receivables or payables
// control account, and not the bank's own account. It returns its name.
func checkBankEntryAccount(q bankEntryQ, schema, code, bankGL string) (string, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return "", bankEntryRefusal("Choose the account this line goes to.")
	}
	if code == bankGL {
		return "", bankEntryRefusal("Account %s is this bank's own account; choose where the money came from or went to.", code)
	}
	flags, err := glAccountFlagsQ(q, schema, []string{code})
	if err != nil {
		return "", err
	}
	f := flags[code]
	switch {
	case !f.Exists:
		return "", bankEntryRefusal("Account %s is not in the chart of accounts.", code)
	case f.Blocked:
		return "", bankEntryRefusal("Account %s (%s) is blocked.", code, f.Name)
	case f.NoManual:
		return "", bankEntryRefusal("Account %s (%s) takes no manual posting.", code, f.Name)
	}
	for _, base := range []string{"1300", "2100"} {
		for _, c := range ControlAccounts(q, schema, base) {
			if c == code {
				return "", bankEntryRefusal("Account %s (%s) needs a customer or supplier; match the line to its receipt or payment instead.", code, f.Name)
			}
		}
	}
	return f.Name, nil
}

// bankBookHistory is what one bank account has taught: its saved rules and,
// per narration, the accounts that past matched lines went to.
type bankBookHistory struct {
	rules map[string]string         // dr_cr|narration key -> account
	votes map[string]map[string]int // dr_cr|narration key -> account -> lines
}

func loadBankBookHistory(q bankEntryQ, schema, bankAccount, bankGL string) (*bankBookHistory, error) {
	h := &bankBookHistory{rules: map[string]string{}, votes: map[string]map[string]int{}}
	rows, err := q.Query(fmt.Sprintf(`SELECT COALESCE(data->>'dr_cr', ''), COALESCE(data->>'narration_key', ''), COALESCE(data->>'contra_account', '')
		FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL AND status = 'Active' AND data->>'bank_account' = $2`, schema),
		BankPostingRuleDoctype, bankAccount)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var drCr, key, acc string
		if err := rows.Scan(&drCr, &key, &acc); err != nil {
			rows.Close()
			return nil, err
		}
		h.rules[drCr+"|"+key] = acc
	}
	rows.Close()
	// A matched line's other side: the postings that share the idempotency key
	// of the bank posting it was matched to, on any account but the bank's.
	rows, err = q.Query(fmt.Sprintf(`
		SELECT l.id, COALESCE(l.data->>'dr_cr', ''), COALESCE(l.data->>'description', ''), o.account_code
		  FROM %[1]s.documents l
		  JOIN %[1]s.gl_postings p ON p.matched_statement_line_id = l.id AND p.account_code = $2
		  JOIN %[1]s.gl_postings o ON o.idempotency_key = p.idempotency_key AND o.account_code <> $2
		 WHERE l.doctype = 'BankStatementLine' AND l.deleted_at IS NULL
		   AND l.data->>'bank_account' = $1 AND l.data->>'match_status' = 'Matched'
		 ORDER BY l.updated_at DESC LIMIT 5000`, schema), bankAccount, bankGL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type seen struct {
		key  string
		accs map[string]bool
	}
	lines := map[string]*seen{}
	for rows.Next() {
		var id, drCr, desc, acc string
		if err := rows.Scan(&id, &drCr, &desc, &acc); err != nil {
			return nil, err
		}
		s := lines[id]
		if s == nil {
			s = &seen{key: drCr + "|" + BankNarrationKey(desc), accs: map[string]bool{}}
			lines[id] = s
		}
		s.accs[acc] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, s := range lines {
		if len(s.accs) != 1 || strings.HasSuffix(s.key, "|") {
			continue // split over several accounts, or no words to go by
		}
		for acc := range s.accs {
			if h.votes[s.key] == nil {
				h.votes[s.key] = map[string]int{}
			}
			h.votes[s.key][acc]++
		}
	}
	return h, nil
}

// propose is the account for a line: its rule, else the account most past
// lines with the same narration went to (a tie proposes nothing). An account
// a line may not be booked to is never proposed.
func (h *bankBookHistory) propose(q bankEntryQ, schema, drCr, key, bankGL string) (account, name, from string, seen int) {
	if key == "" {
		return "", "", "", 0
	}
	k := drCr + "|" + key
	if acc := h.rules[k]; acc != "" {
		if n, err := checkBankEntryAccount(q, schema, acc, bankGL); err == nil {
			return acc, n, "rule", 0
		}
	}
	best, bestN, tie := "", 0, false
	for acc, n := range h.votes[k] {
		if _, err := checkBankEntryAccount(q, schema, acc, bankGL); err != nil {
			continue
		}
		switch {
		case n > bestN:
			best, bestN, tie = acc, n, false
		case n == bestN:
			tie = true
		}
	}
	if best == "" || tie {
		return "", "", "", 0
	}
	n, _ := checkBankEntryAccount(q, schema, best, bankGL)
	return best, n, "history", bestN
}

// BankLineSuggestion is the account proposed for one statement line. From is
// "rule", "history" or empty when nothing like it was booked before.
type BankLineSuggestion struct {
	LineID       string `json:"line_id"`
	Account      string `json:"account_code"`
	AccountName  string `json:"account_name"`
	From         string `json:"from"`
	Seen         int    `json:"seen,omitempty"`
	NarrationKey string `json:"narration_key"`
}

// SuggestBankLineEntry proposes the account for one statement line. It
// writes nothing.
func SuggestBankLineEntry(tenantID, lineID string) (BankLineSuggestion, error) {
	out := BankLineSuggestion{LineID: lineID}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return out, err
	}
	var dataStr string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT data FROM %s.documents WHERE doctype = 'BankStatementLine' AND id = $1 AND deleted_at IS NULL`, schema), lineID).Scan(&dataStr); err != nil {
		return out, &ValidationError{Code: "FIN-0510", Message: "bank statement line not found"}
	}
	var d map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &d); err != nil {
		return out, err
	}
	bankAccount, _ := d["bank_account"].(string)
	bankGL, err := bankAccountGLAccount(schema, bankAccount)
	if err != nil {
		return out, err
	}
	drCr, _ := d["dr_cr"].(string)
	desc, _ := d["description"].(string)
	out.NarrationKey = BankNarrationKey(desc)
	h, err := loadBankBookHistory(db.DB, schema, bankAccount, bankGL)
	if err != nil {
		return out, err
	}
	out.Account, out.AccountName, out.From, out.Seen = h.propose(db.DB, schema, drCr, out.NarrationKey, bankGL)
	return out, nil
}

// BankLineEntryResult is what booking a line did: sent its entry to
// Approvals, or posted one that was approved but had not posted.
type BankLineEntryResult struct {
	ID     string `json:"id"`
	Status string `json:"status"` // Pending Approval | Posted
}

// RaiseBankLineEntry sends one unmatched statement line to Approvals as an
// entry to the account named, or, when none is named, to the proposed one.
// When an approved entry for the line failed to post, it posts that one.
func RaiseBankLineEntry(tenantID, lineID, account, userID, userRole string) (BankLineEntryResult, error) {
	var none BankLineEntryResult
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return none, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return none, err
	}
	defer tx.Rollback()
	line, err := lockBankLine(tx, schema, lineID)
	if err != nil {
		return none, err
	}
	if line.status != "Unmatched" && line.status != "Exception" {
		return none, bankEntryRefusal("This line is %s; only an unmatched line is booked.", line.status)
	}
	var waiting, waitingStatus string
	_ = tx.QueryRow(fmt.Sprintf(`SELECT id, status FROM %s.documents WHERE doctype = $1 AND data->>'statement_line_id' = $2 AND deleted_at IS NULL
		  AND (status IN ('Draft', 'Pending Approval') OR (status = 'Approved' AND NOT COALESCE((data->>'applied')::boolean, false)))
		ORDER BY (status = 'Approved') DESC LIMIT 1`, schema), BankLineEntryDoctype, lineID).Scan(&waiting, &waitingStatus)
	if waitingStatus == "Approved" {
		_ = tx.Rollback() // the apply locks the line itself
		if err := ApplyApprovedBankLineEntry(tenantID, waiting, ""); err != nil {
			return none, err
		}
		return BankLineEntryResult{ID: waiting, Status: "Posted"}, nil
	}
	if waiting != "" {
		return none, bankEntryRefusal("Entry %s for this line is already waiting in Approvals.", waiting)
	}
	desc, _ := line.data["description"].(string)
	key := BankNarrationKey(desc)
	h, err := loadBankBookHistory(tx, schema, line.bankAccount, line.glAccount)
	if err != nil {
		return none, err
	}
	proposed, _, from, _ := h.propose(tx, schema, line.drCr, key, line.glAccount)
	account = strings.TrimSpace(account)
	switch {
	case account == "" && proposed == "":
		return none, bankEntryRefusal("Nothing like this line was booked before; choose the account it goes to.")
	case account == "":
		account = proposed
	case account != proposed:
		from = "person"
	}
	accountName, err := checkBankEntryAccount(tx, schema, account, line.glAccount)
	if err != nil {
		return none, err
	}
	way := "Bank in"
	if line.drCr != "Credit" {
		way = "Bank out"
	}
	docID := NewDocID("BLE")
	payload, err := json.Marshal(map[string]interface{}{
		"name":              fmt.Sprintf("%s %s → %s", way, line.txnDate, accountName), // what Home's approval list shows
		"statement_line_id": lineID, "bank_account": line.bankAccount, "txn_date": line.txnDate, "dr_cr": line.drCr,
		"amount": PaiseToRupees(line.amountPaise), "description": desc, "narration_key": key,
		"contra_account": account, "contra_name": accountName, "proposed_from": from,
		"requested_by": usernameForUserID(schema, userID), "status": "Draft",
	})
	if err != nil {
		return none, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Draft', $4)`, schema),
		docID, BankLineEntryDoctype, payload, userID); err != nil {
		return none, err
	}
	if err := tx.Commit(); err != nil {
		return none, err
	}
	if err := SubmitForApproval(tenantID, BankLineEntryDoctype, docID, userID, userRole); err != nil {
		_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Failed' WHERE doctype = $1 AND id = $2`, schema), BankLineEntryDoctype, docID)
		return none, err
	}
	LogAuditEvent(tenantID, userID, "BANK_LINE_ENTRY_REQUESTED", "SUCCESS",
		fmt.Sprintf("Entry %s: statement line %s (%s %.2f) to %s %s sent for approval", docID, lineID, line.drCr, PaiseToRupees(line.amountPaise), account, accountName))
	return BankLineEntryResult{ID: docID, Status: "Pending Approval"}, nil
}

// applyBankLineEntryDecision is the approval hook: an approval posts the
// entry; a rejection leaves the line unmatched.
func applyBankLineEntryDecision(tenantID, docID, decision, actorUserID string) {
	if decision != "Approved" {
		return
	}
	if err := ApplyApprovedBankLineEntry(tenantID, docID, actorUserID); err != nil {
		LogSystemError(tenantID, "", "ERROR", "DecideApproval",
			fmt.Sprintf("BankLineEntry %s approved but not posted: %v", docID, err), "")
		if schema, serr := db.GetTenantSchema(tenantID); serr == nil {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('error', $3::text) WHERE doctype = $1 AND id = $2`, schema),
				BankLineEntryDoctype, docID, err.Error())
		}
	}
}

// bankPostingRuleID is one rule per bank account, direction and narration.
func bankPostingRuleID(bankAccount, drCr, key string) string {
	sum := sha256.Sum256([]byte(bankAccount + "|" + drCr + "|" + key))
	return "BPR-" + strings.ToUpper(hex.EncodeToString(sum[:8]))
}

// ApplyApprovedBankLineEntry posts an approved entry and matches it to its
// line. Idempotent: an applied entry is a no-op, and the ledger key names the
// line, so a line is booked at most once. A line matched meanwhile, or an
// account no longer open to it, posts nothing and says why.
func ApplyApprovedBankLineEntry(tenantID, entryID, approverUserID string) error {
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
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = $1 AND id = $2 AND deleted_at IS NULL FOR UPDATE`, schema),
		BankLineEntryDoctype, entryID).Scan(&dataStr, &status); err != nil {
		return bankEntryRefusal("Entry %s was not found.", entryID)
	}
	if status != "Approved" {
		return bankEntryRefusal("Entry %s is %s, not approved.", entryID, status)
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return err
	}
	if applied, _ := data["applied"].(bool); applied {
		return nil
	}
	if approverUserID == "" {
		_ = tx.QueryRow(fmt.Sprintf(`SELECT actor_user_id FROM %s.approval_log WHERE doctype = $1 AND document_id = $2 AND action = 'Approved' ORDER BY id DESC LIMIT 1`, schema),
			BankLineEntryDoctype, entryID).Scan(&approverUserID)
	}
	approver := usernameForUserID(schema, approverUserID)
	if approver == "" {
		approver = approverUserID
	}
	finish := func(outcome string, extra map[string]interface{}) error {
		patch := map[string]interface{}{"applied": true, "outcome": outcome, "applied_at": time.Now().Format("2006-01-02 15:04:05"), "approved_by": approver}
		for k, v := range extra {
			patch[k] = v
		}
		b, err := json.Marshal(patch)
		if err != nil {
			return err
		}
		_, err = tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = (data - 'error') || $3::jsonb, updated_at = CURRENT_TIMESTAMP WHERE doctype = $1 AND id = $2`, schema),
			BankLineEntryDoctype, entryID, string(b))
		return err
	}
	lineID, _ := data["statement_line_id"].(string)
	line, err := lockBankLine(tx, schema, lineID)
	if err != nil {
		return err
	}
	if line.status != "Unmatched" && line.status != "Exception" {
		if err := finish("Not posted: the line was already "+line.status, nil); err != nil {
			return err
		}
		return tx.Commit()
	}
	account, _ := data["contra_account"].(string)
	if _, err := checkBankEntryAccount(tx, schema, account, line.glAccount); err != nil {
		msg := err.Error()
		if ve, ok := err.(*ValidationError); ok {
			msg = ve.Message
		}
		if err := finish("Not posted: "+msg, nil); err != nil {
			return err
		}
		return tx.Commit()
	}
	key, err := postBankLineTo(tx, tenantID, schema, lineID, line, account, "entry", approver, map[string]interface{}{"entry_id": entryID})
	if err != nil {
		return err
	}
	if narration, _ := data["narration_key"].(string); narration != "" {
		ruleName, _ := data["contra_name"].(string)
		if err := saveBankPostingRule(tx, schema, line, narration, account, ruleName, entryID, approver, approverUserID); err != nil {
			return err
		}
	}
	if err := finish("Posted", map[string]interface{}{"posting_key": key}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	LogAuditEvent(tenantID, approverUserID, "BANK_LINE_ENTRY_POSTED", "SUCCESS",
		fmt.Sprintf("Entry %s posted: statement line %s (%s %.2f) to %s, matched", entryID, lineID, line.drCr, PaiseToRupees(line.amountPaise), account))
	return nil
}

// postBankLineTo books a locked line against one account and matches it to
// the bank-side posting: money in Dr the bank / Cr the account, money out
// Dr the account / Cr the bank. The ledger key names the line, so a line is
// booked at most once, whether by an approved entry or a saved rule (340.13).
func postBankLineTo(tx *sql.Tx, tenantID, schema, lineID string, line *bankLineState, account, method, actor string, extra map[string]interface{}) (string, error) {
	key := fmt.Sprintf("BankStatementLine:%s:ENTRY", lineID)
	debits := map[string]int64{account: line.amountPaise}
	credits := map[string]int64{line.glAccount: line.amountPaise}
	bankSide := "credit"
	if line.drCr == "Credit" {
		debits, credits = credits, debits
		bankSide = "debit"
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, "BankStatementLine", lineID, debits, credits, line.txnDate, key); err != nil {
		return "", err
	}
	var postingID string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT posting_id FROM %s.gl_postings WHERE idempotency_key = $1 AND account_code = $2 AND %s > 0 LIMIT 1`, schema, bankSide),
		key, line.glAccount).Scan(&postingID); err != nil {
		return "", fmt.Errorf("line %s posted but its bank posting was not found: %v", lineID, err)
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.gl_postings SET matched_statement_line_id = $1 WHERE posting_id = $2`, schema), lineID, postingID); err != nil {
		return "", err
	}
	patch := matchedPatch(method, actor, 0)
	patch["entry_account"] = account
	for k, v := range extra {
		patch[k] = v
	}
	return key, patchBankLine(tx, schema, lineID, patch)
}

// saveBankPostingRule saves "this narration on this bank goes to this
// account" with the line's amount as the largest approved under it (340.13:
// a rule posts by itself only up to that amount). A rule saved again to the
// same account, still Active, keeps the larger of the two; to another
// account, or after it was switched off, it starts again from this amount.
func saveBankPostingRule(tx *sql.Tx, schema string, line *bankLineState, narration, account, accountName, savedFrom, savedBy, userID string) error {
	rule, err := json.Marshal(map[string]interface{}{
		"name": narration + " → " + account + " " + accountName, "bank_account": line.bankAccount, "dr_cr": line.drCr,
		"narration_key": narration, "contra_account": account, "saved_from": savedFrom, "saved_by": savedBy, "saved_at": BusinessToday(),
		"status": "Active", "max_amount": PaiseToRupees(line.amountPaise),
	})
	if err != nil {
		return err
	}
	_, err = tx.Exec(fmt.Sprintf(`INSERT INTO %[1]s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', $4)
		ON CONFLICT (id) DO UPDATE SET data = %[1]s.documents.data || EXCLUDED.data || jsonb_build_object('max_amount',
		    CASE WHEN %[1]s.documents.status = 'Active' AND %[1]s.documents.deleted_at IS NULL
		              AND %[1]s.documents.data->>'contra_account' = EXCLUDED.data->>'contra_account'
		         THEN GREATEST(COALESCE((%[1]s.documents.data->>'max_amount')::numeric, 0), (EXCLUDED.data->>'max_amount')::numeric)
		         ELSE (EXCLUDED.data->>'max_amount')::numeric END),
		    status = 'Active', deleted_at = NULL, updated_at = CURRENT_TIMESTAMP`, schema),
		bankPostingRuleID(line.bankAccount, line.drCr, narration), BankPostingRuleDoctype, string(rule), userID)
	return err
}

// openBookSides is every open book entry on a bank's GL account, as the
// side|paise of the statement line that would match it.
func openBookSides(schema, bankGL string) (map[string]bool, error) {
	book, err := unmatchedBookPostings(schema, bankGL, 2000)
	if err != nil {
		return nil, err
	}
	open := map[string]bool{}
	for _, b := range book {
		if b.Debit > 0 {
			open[fmt.Sprintf("Credit|%d", RupeesToPaise(b.Debit))] = true
		}
		if b.Credit > 0 {
			open[fmt.Sprintf("Debit|%d", RupeesToPaise(b.Credit))] = true
		}
	}
	return open, nil
}

// BankEntrySuggestResult is what one pass over a bank account did.
type BankEntrySuggestResult struct {
	Sent        int      `json:"sent"`
	LeftToMatch int      `json:"left_to_match"` // an open book entry has the line's amount
	NoHistory   int      `json:"no_history"`    // nothing like the line was booked before
	Failed      int      `json:"failed"`
	Errors      []string `json:"errors,omitempty"`
}

// SuggestBankLineEntries sends every unmatched line of one bank account that
// history or a rule can explain to Approvals, one entry each. A line with an
// open book entry of its amount is left to be matched; a line nothing like
// was booked before stays for a person; a line already waiting is skipped.
func SuggestBankLineEntries(tenantID, bankAccountID, actorUserID, actorRole string) (*BankEntrySuggestResult, error) {
	res := &BankEntrySuggestResult{}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	bankGL, err := bankAccountGLAccount(schema, bankAccountID)
	if err != nil {
		return nil, err
	}
	h, err := loadBankBookHistory(db.DB, schema, bankAccountID, bankGL)
	if err != nil {
		return nil, err
	}
	open, err := openBookSides(schema, bankGL)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT l.id, COALESCE(l.data->>'dr_cr', ''), COALESCE(l.data->>'description', ''), COALESCE(l.data->>'amount', '0')
		FROM %[1]s.documents l
		WHERE l.doctype = 'BankStatementLine' AND l.deleted_at IS NULL AND l.data->>'bank_account' = $1
		  AND COALESCE(l.data->>'match_status', 'Unmatched') IN ('Unmatched', 'Exception')
		  AND NOT EXISTS (SELECT 1 FROM %[1]s.documents e WHERE e.doctype = $2 AND e.deleted_at IS NULL AND e.data->>'statement_line_id' = l.id
		        AND (e.status IN ('Draft', 'Pending Approval') OR (e.status = 'Approved' AND NOT COALESCE((e.data->>'applied')::boolean, false))))
		ORDER BY l.data->>'txn_date', l.id LIMIT 500`, schema), bankAccountID, BankLineEntryDoctype)
	if err != nil {
		return nil, err
	}
	type cand struct{ id, account string }
	var todo []cand
	for rows.Next() {
		var id, drCr, desc, amount string
		if err := rows.Scan(&id, &drCr, &desc, &amount); err != nil {
			rows.Close()
			return nil, err
		}
		var amt float64
		fmt.Sscan(amount, &amt)
		if open[fmt.Sprintf("%s|%d", drCr, RupeesToPaise(amt))] {
			res.LeftToMatch++
			continue
		}
		acc, _, _, _ := h.propose(db.DB, schema, drCr, BankNarrationKey(desc), bankGL)
		if acc == "" {
			res.NoHistory++
			continue
		}
		todo = append(todo, cand{id, acc})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for _, c := range todo {
		if _, err := RaiseBankLineEntry(tenantID, c.id, c.account, actorUserID, actorRole); err != nil {
			res.Failed++
			if len(res.Errors) < 5 {
				res.Errors = append(res.Errors, c.id+": "+err.Error())
			}
			continue
		}
		res.Sent++
	}
	return res, nil
}
