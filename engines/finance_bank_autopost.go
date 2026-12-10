package engines

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"wholeops_erp/db"
)

// Item 340.13: bank movements post themselves. An hourly pass, off until the
// client turns on finance.bank_autopost, goes over every bank account:
//
//  1. exact match: a line with one open book entry of its amount within 3
//     days is matched to it (the Rule match button with no tolerance);
//  2. own-account transfers: money out of one of the client's banks and the
//     same amount into another within 3 days, each the only such line for
//     the other, posts one contra entry and matches both lines;
//  3. saved rules: a line whose narration has an Active rule posts to the
//     rule's account without approval, but only up to the largest amount a
//     person approved under that rule;
//  4. what past lines explain goes to Approvals one entry each (340.5); a
//     line nothing explains stays for a person.
//
// A line a person unmatched is left to them by steps 1-3, and a line with an
// open book entry of its amount is never posted by steps 2-4.

const (
	BankAutoPostSetting     = "finance.bank_autopost"
	SettlementFeeGSTSetting = "finance.settlement_fee_gst_percent"
	bankAutoDateWindow      = 3
)

func init() {
	RegisterSetting(SettingDefinition{Key: BankAutoPostSetting, Module: "Finance", Label: "Post bank lines by themselves",
		Type: SettingTypeBool, Default: "false",
		Description: "On: every hour bank lines are matched, own transfers paired, lines a saved rule fits posted, and the rest that past lines explain sent to Approvals."})
	RegisterSetting(SettingDefinition{Key: SettlementFeeGSTSetting, Module: "Finance", Label: "GST in card / UPI fees",
		Type: SettingTypeInt, Default: "0", Unit: "%", Min: settingBound(0), Max: settingBound(28),
		Description: "GST rate inside the acquirer's fee on a card or UPI payout. Above 0, that part posts to GST input credit (1500)."})
}

// settlementFeeSplit is a fee that includes GST at pct, as its expense part
// and its GST part (in paise).
func settlementFeeSplit(feePaise int64, pct int) (expense, gst int64) {
	if pct <= 0 || feePaise <= 0 {
		return feePaise, 0
	}
	expense = int64(math.Round(float64(feePaise) * 100 / float64(100+pct)))
	return expense, feePaise - expense
}

// bankAutoLineFilter keeps the lines steps 2 and 3 may post: Unmatched, not
// unmatched by a person, not in a closed period, with no entry waiting.
const bankAutoLineFilter = `
	  AND COALESCE(l.data->>'match_status', 'Unmatched') = 'Unmatched'
	  AND COALESCE(l.data->>'resolution_note', '') NOT LIKE 'unmatched by %%'
	  AND NOT EXISTS (SELECT 1 FROM %[1]s.accounting_periods p WHERE p.status = 'Closed'
	                  AND (l.data->>'txn_date')::date BETWEEN p.start_date AND p.end_date)
	  AND NOT EXISTS (SELECT 1 FROM %[1]s.documents e WHERE e.doctype = 'BankLineEntry' AND e.deleted_at IS NULL
	        AND e.data->>'statement_line_id' = l.id
	        AND (e.status IN ('Draft', 'Pending Approval') OR (e.status = 'Approved' AND NOT COALESCE((e.data->>'applied')::boolean, false))))`

// BankAutoPostResult is what one pass did.
type BankAutoPostResult struct {
	Matched     int      `json:"matched"`
	Transfers   int      `json:"transfers"`
	RulePosted  int      `json:"rule_posted"`
	Sent        int      `json:"sent"`
	LeftToMatch int      `json:"left_to_match"`
	NoHistory   int      `json:"no_history"`
	Failed      int      `json:"failed"`
	Errors      []string `json:"errors,omitempty"`
}

func (r *BankAutoPostResult) fail(what string, err error) {
	r.Failed++
	if len(r.Errors) < 10 {
		r.Errors = append(r.Errors, what+": "+err.Error())
	}
}

type bankRef struct{ id, gl string }

func autoPostBankAccounts(schema string) ([]bankRef, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, data->>'gl_account_code' FROM %s.documents
		WHERE doctype = 'BankAccount' AND deleted_at IS NULL AND COALESCE(status, '') NOT IN ('Inactive', 'Closed', 'Cancelled')
		  AND COALESCE(data->>'gl_account_code', '') <> '' ORDER BY id`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []bankRef
	for rows.Next() {
		var b bankRef
		if err := rows.Scan(&b.id, &b.gl); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// RunBankAutoPosting runs the pass over every bank account of the client.
func RunBankAutoPosting(tenantID string) (*BankAutoPostResult, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	banks, err := autoPostBankAccounts(schema)
	if err != nil {
		return nil, err
	}
	return runBankAutoPostingFor(tenantID, schema, banks), nil
}

func runBankAutoPostingFor(tenantID, schema string, banks []bankRef) *BankAutoPostResult {
	res := &BankAutoPostResult{}
	for _, b := range banks {
		m, err := RuleMatchBankStatement(tenantID, b.id, BankMatchRule{DateWindowDays: bankAutoDateWindow, skipUnmatched: true}, "system")
		if err != nil {
			res.fail(b.id, err)
			continue
		}
		res.Matched += m.Matched
	}
	pairBankTransfers(tenantID, schema, banks, res)
	for _, b := range banks {
		postBankLinesByRule(tenantID, schema, b, res)
		s, err := SuggestBankLineEntries(tenantID, b.id, "system", RoleSuperAdmin)
		if err != nil {
			res.fail(b.id, err)
			continue
		}
		res.Sent += s.Sent
		res.LeftToMatch += s.LeftToMatch
		res.NoHistory += s.NoHistory
		res.Failed += s.Failed
		for _, e := range s.Errors {
			if len(res.Errors) < 10 {
				res.Errors = append(res.Errors, e)
			}
		}
	}
	if res.Matched+res.Transfers+res.RulePosted+res.Sent+res.Failed > 0 {
		LogAuditEvent(tenantID, "system", "BANK_AUTO_POST", "SUCCESS",
			fmt.Sprintf("Bank pass: %d matched, %d transfers, %d posted by rule, %d sent to Approvals, %d failed",
				res.Matched, res.Transfers, res.RulePosted, res.Sent, res.Failed))
	}
	return res
}

// pairBankTransfers matches money moved between two of the client's own
// banks: a Debit line in one and a Credit line of the same amount in another
// on the same day or up to 3 days later, each the only such line for the
// other. One contra entry posts on the day the money left: Dr the receiving
// bank / Cr the paying bank.
func pairBankTransfers(tenantID, schema string, banks []bankRef, res *BankAutoPostResult) {
	if len(banks) < 2 {
		return
	}
	gl := map[string]string{}
	open := map[string]map[string]bool{}
	ids := make([]string, 0, len(banks))
	for _, b := range banks {
		o, err := openBookSides(schema, b.gl)
		if err != nil {
			res.fail(b.id, err)
			return
		}
		gl[b.id], open[b.id] = b.gl, o
		ids = append(ids, b.id)
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT l.id, l.data->>'bank_account', COALESCE(l.data->>'dr_cr', ''), COALESCE(l.data->>'txn_date', ''), COALESCE(l.data->>'amount', '0')
		FROM %[1]s.documents l
		WHERE l.doctype = 'BankStatementLine' AND l.deleted_at IS NULL AND l.data->>'bank_account' = ANY($1::text[])`+bankAutoLineFilter+`
		ORDER BY l.data->>'txn_date', l.id LIMIT 5000`, schema), pqStringArray(ids))
	if err != nil {
		res.fail("transfers", err)
		return
	}
	type tl struct {
		id, bank, drCr string
		day            time.Time
		paise          int64
	}
	var outs, ins []tl
	for rows.Next() {
		var l tl
		var date, amount string
		if err := rows.Scan(&l.id, &l.bank, &l.drCr, &date, &amount); err != nil {
			rows.Close()
			res.fail("transfers", err)
			return
		}
		var amt float64
		fmt.Sscan(amount, &amt)
		l.paise = RupeesToPaise(amt)
		if len(date) > 10 {
			date = date[:10]
		}
		day, err := time.Parse("2006-01-02", date)
		if err != nil || l.paise <= 0 || open[l.bank][fmt.Sprintf("%s|%d", l.drCr, l.paise)] {
			continue // no date, or a book entry may match it
		}
		l.day = day
		switch l.drCr {
		case "Debit":
			outs = append(outs, l)
		case "Credit":
			ins = append(ins, l)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("pairBankTransfers: rows: %v", err)
	}
	rows.Close()
	fits := func(o, i tl) bool {
		days := int(i.day.Sub(o.day).Hours() / 24)
		return o.paise == i.paise && o.bank != i.bank && gl[o.bank] != gl[i.bank] && days >= 0 && days <= bankAutoDateWindow
	}
	for _, o := range outs {
		var pick []tl
		for _, i := range ins {
			if fits(o, i) {
				pick = append(pick, i)
			}
		}
		if len(pick) != 1 {
			continue
		}
		n := 0
		for _, o2 := range outs {
			if fits(o2, pick[0]) {
				n++
			}
		}
		if n != 1 {
			continue
		}
		posted, err := postBankTransfer(tenantID, schema, o.id, pick[0].id)
		if err != nil {
			res.fail(o.id, err)
			continue
		}
		if posted {
			res.Transfers++
		}
	}
}

func postBankTransfer(tenantID, schema, outID, inID string) (bool, error) {
	tx, err := db.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	first, second := outID, inID
	if second < first {
		first, second = second, first
	}
	a, err := lockBankLine(tx, schema, first)
	if err != nil {
		return false, err
	}
	b, err := lockBankLine(tx, schema, second)
	if err != nil {
		return false, err
	}
	out, in := a, b
	if first != outID {
		out, in = b, a
	}
	if out.status != "Unmatched" || in.status != "Unmatched" || out.drCr != "Debit" || in.drCr != "Credit" ||
		out.amountPaise != in.amountPaise || out.glAccount == in.glAccount {
		return false, nil // changed meanwhile
	}
	p := out.amountPaise
	key := fmt.Sprintf("BankTransfer:%s:%s", outID, inID)
	if err := PostDoubleEntryTx(tx, tenantID, schema, "BankStatementLine", outID,
		map[string]int64{in.glAccount: p}, map[string]int64{out.glAccount: p}, out.txnDate, key); err != nil {
		return false, err
	}
	for _, m := range []struct{ line, gl, side string }{{outID, out.glAccount, "credit"}, {inID, in.glAccount, "debit"}} {
		r, err := tx.Exec(fmt.Sprintf(`UPDATE %s.gl_postings SET matched_statement_line_id = $1
			WHERE idempotency_key = $2 AND account_code = $3 AND %s > 0 AND matched_statement_line_id IS NULL`, schema, m.side), m.line, key, m.gl)
		if err != nil {
			return false, err
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return false, fmt.Errorf("transfer %s: %d %s posting(s) on %s to match", key, n, m.side, m.gl)
		}
	}
	for _, m := range [][2]string{{outID, inID}, {inID, outID}} {
		patch := matchedPatch("transfer", "system", 0)
		patch["transfer_line"] = m[1]
		if err := patchBankLine(tx, schema, m[0], patch); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	LogAuditEvent(tenantID, "system", "BANK_TRANSFER_MATCHED", "SUCCESS",
		fmt.Sprintf("%.2f from %s (line %s) to %s (line %s), posted on %s", PaiseToRupees(p), out.bankAccount, outID, in.bankAccount, inID, out.txnDate))
	return true, nil
}

type bankAutoRule struct {
	id, account string
	maxPaise    int64
}

func activeBankRules(schema, bankAccount string) (map[string]bankAutoRule, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'dr_cr', ''), COALESCE(data->>'narration_key', ''),
		COALESCE(data->>'contra_account', ''), COALESCE(data->>'max_amount', '0')
		FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL AND status = 'Active' AND data->>'bank_account' = $2`, schema),
		BankPostingRuleDoctype, bankAccount)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := map[string]bankAutoRule{}
	for rows.Next() {
		var id, drCr, key, acc, max string
		if err := rows.Scan(&id, &drCr, &key, &acc, &max); err != nil {
			return nil, err
		}
		var m float64
		fmt.Sscan(max, &m)
		if key != "" && acc != "" && m > 0 {
			rules[drCr+"|"+key] = bankAutoRule{id: id, account: acc, maxPaise: RupeesToPaise(m)}
		}
	}
	return rules, rows.Err()
}

// postBankLinesByRule posts the lines of one bank whose narration has an
// Active rule, up to the rule's largest approved amount.
func postBankLinesByRule(tenantID, schema string, b bankRef, res *BankAutoPostResult) {
	rules, err := activeBankRules(schema, b.id)
	if err != nil {
		res.fail(b.id, err)
		return
	}
	if len(rules) == 0 {
		return
	}
	open, err := openBookSides(schema, b.gl)
	if err != nil {
		res.fail(b.id, err)
		return
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT l.id, COALESCE(l.data->>'dr_cr', ''), COALESCE(l.data->>'description', ''), COALESCE(l.data->>'amount', '0')
		FROM %[1]s.documents l
		WHERE l.doctype = 'BankStatementLine' AND l.deleted_at IS NULL AND l.data->>'bank_account' = $1`+bankAutoLineFilter+`
		ORDER BY l.data->>'txn_date', l.id LIMIT 500`, schema), b.id)
	if err != nil {
		res.fail(b.id, err)
		return
	}
	type todo struct {
		id   string
		rule bankAutoRule
	}
	var list []todo
	for rows.Next() {
		var id, drCr, desc, amount string
		if err := rows.Scan(&id, &drCr, &desc, &amount); err != nil {
			rows.Close()
			res.fail(b.id, err)
			return
		}
		var amt float64
		fmt.Sscan(amount, &amt)
		paise := RupeesToPaise(amt)
		r, ok := rules[drCr+"|"+BankNarrationKey(desc)]
		if !ok || paise <= 0 || paise > r.maxPaise || open[fmt.Sprintf("%s|%d", drCr, paise)] {
			continue
		}
		list = append(list, todo{id, r})
	}
	if err := rows.Err(); err != nil {
		log.Printf("postBankLinesByRule: rows: %v", err)
	}
	rows.Close()
	for _, t := range list {
		posted, err := postBankLineByRule(tenantID, schema, t.id, t.rule)
		if err != nil {
			res.fail(t.id, err)
			continue
		}
		if posted {
			res.RulePosted++
		}
	}
}

func postBankLineByRule(tenantID, schema, lineID string, r bankAutoRule) (bool, error) {
	tx, err := db.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	line, err := lockBankLine(tx, schema, lineID)
	if err != nil {
		return false, err
	}
	if line.status != "Unmatched" || line.amountPaise <= 0 || line.amountPaise > r.maxPaise {
		return false, nil
	}
	var waiting bool
	if err := tx.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s.documents e WHERE e.doctype = $1 AND e.deleted_at IS NULL AND e.data->>'statement_line_id' = $2
		AND (e.status IN ('Draft', 'Pending Approval') OR (e.status = 'Approved' AND NOT COALESCE((e.data->>'applied')::boolean, false))))`, schema),
		BankLineEntryDoctype, lineID).Scan(&waiting); err != nil || waiting {
		return false, err
	}
	if _, err := checkBankEntryAccount(tx, schema, r.account, line.glAccount); err != nil {
		return false, nil // the account was closed to it since: Approvals decides (step 4)
	}
	key, err := postBankLineTo(tx, tenantID, schema, lineID, line, r.account, "posting-rule", "system", map[string]interface{}{"rule_id": r.id})
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	LogAuditEvent(tenantID, "system", "BANK_LINE_RULE_POSTED", "SUCCESS",
		fmt.Sprintf("Statement line %s (%s %.2f) posted to %s by rule %s (%s)", lineID, line.drCr, PaiseToRupees(line.amountPaise), r.account, r.id, key))
	return true, nil
}

// SwitchOffBankPostingRule switches off the rule that posted a line, so the
// next lines with that narration go to Approvals again. The line and its
// posting stay as they are: a wrong posting is corrected with a journal.
func SwitchOffBankPostingRule(tenantID, lineID, actor string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	var ruleID string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'rule_id', '') FROM %s.documents WHERE doctype = 'BankStatementLine' AND id = $1 AND deleted_at IS NULL`, schema),
		lineID).Scan(&ruleID); err != nil || ruleID == "" {
		return &ValidationError{Code: "FIN-1743", Message: fmt.Sprintf("line %s was not posted by a saved rule", lineID)}
	}
	b, err := json.Marshal(map[string]interface{}{"status": "Inactive", "switched_off_by": actor, "switched_off_at": time.Now().Format("2006-01-02 15:04:05")})
	if err != nil {
		return err
	}
	r, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Inactive', data = data || $3::jsonb, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = $1 AND id = $2 AND deleted_at IS NULL`, schema), BankPostingRuleDoctype, ruleID, string(b))
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return &ValidationError{Code: "FIN-1743", Message: fmt.Sprintf("rule %s was not found", ruleID)}
	}
	LogAuditEvent(tenantID, actor, "BANK_POSTING_RULE_OFF", "SUCCESS", fmt.Sprintf("Rule %s switched off from line %s", ruleID, lineID))
	return nil
}

// StartBankAutoPostWorker runs the pass hourly for the clients that turned
// BankAutoPostSetting on.
func StartBankAutoPostWorker(ctx context.Context, interval time.Duration) {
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
					log.Printf("[BANK-AUTO] could not list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					tenantID, err := tenantIDForSchema(schema)
					if err != nil || !GetSettingBool(tenantID, BankAutoPostSetting) {
						continue
					}
					res, err := RunBankAutoPosting(tenantID)
					if err != nil {
						log.Printf("[BANK-AUTO] %s: %v", schema, err)
						continue
					}
					if res.Failed > 0 {
						log.Printf("[BANK-AUTO] %s: %d failed: %s", schema, res.Failed, strings.Join(res.Errors, "; "))
					}
				}
			}
		}
	}()
}
