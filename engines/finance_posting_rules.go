package engines

// Item 340.16 (ask 340, blueprint PR-01..PR-05): the posting rules are
// complete enough that nobody has to correct an entry by hand.
//
//   - A posting profile can split one side by percent ("5100:60, 5110:40"):
//     each share is rounded down to the paisa and the largest share takes the
//     remainder, so the sides always balance. Only events whose posting reads
//     the split take one (splittablePostingEvents); the receivable / payable
//     control, sales, POS, goods receipt and expense-bill events never do.
//   - Two profiles that would tie (same event, the same match, the same
//     start) are refused at save, so which one wins is never an accident of
//     the order they were saved in.
//   - A posting stopped because an account is not in the chart raises a
//     missing_account exception (340.14) while Watch the books is on; the
//     scan resolves it once the account exists.
//   - A posting replayed under a key already posted for a different amount
//     is refused (FIN-1745) and logged, instead of passing silently.
//   - The dry run shows what an entry waiting for approval would post: the
//     real posting runs in a transaction that is always rolled back.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"wholeops_erp/db"
)

// PostingShare is one account of a split side, in basis points (60% = 6000).
type PostingShare struct {
	Account string
	BP      int64
}

// splittablePostingEvents are the events whose posting builds its maps with
// PostingResolution.Dr / Cr, so a split there is honoured.
var splittablePostingEvents = []string{
	PostingEventMaterialIssue, PostingEventMaterialReturn,
	PostingEventAdjustmentGain, PostingEventAdjustmentLoss, PostingEventAdjustmentDamage, PostingEventAdjustmentExpiry,
	PostingEventJobworkCharge, PostingEventJobworkLoss, PostingEventChallanNonReturnable,
	PostingEventProductionScrap, PostingEventProductionWIPIssue, PostingEventProductionWIPFinish, PostingEventProductionVariance,
	PostingEventProjectRevAsset, PostingEventProjectRevDeferral, PostingEventProjectLabour,
}

// parsePostingSplit reads "5100:60, 5110:40" (percent, up to two decimals).
// Blank is no split. Two or more accounts, each once, adding up to 100.
func parsePostingSplit(raw string) ([]PostingShare, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var out []PostingShare
	seen := map[string]bool{}
	total := int64(0)
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		i := strings.LastIndex(part, ":")
		if i <= 0 {
			return nil, fmt.Errorf("%q is not account:percent", part)
		}
		account := strings.TrimSpace(part[:i])
		pct, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(part[i+1:]), "%"), 64)
		if err != nil || pct <= 0 || pct >= 100 {
			return nil, fmt.Errorf("%q needs a percent above 0 and below 100", part)
		}
		if seen[account] {
			return nil, fmt.Errorf("account %s is in the split twice", account)
		}
		seen[account] = true
		bp := int64(math.Round(pct * 100))
		total += bp
		out = append(out, PostingShare{Account: account, BP: bp})
	}
	if len(out) < 2 {
		return nil, fmt.Errorf("a split needs two accounts or more")
	}
	if total != 10000 {
		return nil, fmt.Errorf("the split adds up to %s%%, not 100%%", strconv.FormatFloat(float64(total)/100, 'f', -1, 64))
	}
	return out, nil
}

// splitPostingShares shares amount by the split; no split is all on primary.
func splitPostingShares(primary string, shares []PostingShare, amount int64) map[string]int64 {
	if len(shares) == 0 {
		return map[string]int64{primary: amount}
	}
	big := 0
	for i, s := range shares {
		if s.BP > shares[big].BP {
			big = i
		}
	}
	out := map[string]int64{}
	rest := amount
	for i, s := range shares {
		if i == big {
			continue
		}
		if p := amount * s.BP / 10000; p != 0 {
			out[s.Account] += p
			rest -= p
		}
	}
	if rest != 0 {
		out[shares[big].Account] += rest
	}
	return out
}

// Dr is the debit side of amount: the debit account, or its split.
func (r PostingResolution) Dr(amount int64) map[string]int64 {
	return splitPostingShares(r.Debit, r.DebitSplit, amount)
}

// Cr is the credit side of amount: the credit account, or its split.
func (r PostingResolution) Cr(amount int64) map[string]int64 {
	return splitPostingShares(r.Credit, r.CreditSplit, amount)
}

// addTo adds a signed amount: positive debits Dr and credits Cr, negative the
// other way round.
func (r PostingResolution) addTo(debits, credits map[string]int64, amount int64) {
	dr, cr := debits, credits
	if amount < 0 {
		dr, cr, amount = credits, debits, -amount
	}
	for k, v := range r.Dr(amount) {
		dr[k] += v
	}
	for k, v := range r.Cr(amount) {
		cr[k] += v
	}
}

// previewGL is the lines a screen shows before posting, in rupees.
func (r PostingResolution) previewGL(rupees float64) []map[string]interface{} {
	paise := RupeesToPaise(rupees)
	var gl []map[string]interface{}
	dr, cr := r.Dr(paise), r.Cr(paise)
	for _, k := range sortedPaiseKeys(dr) {
		gl = append(gl, map[string]interface{}{"account": k, "debit": PaiseToRupees(dr[k])})
	}
	for _, k := range sortedPaiseKeys(cr) {
		gl = append(gl, map[string]interface{}{"account": k, "credit": PaiseToRupees(cr[k])})
	}
	return gl
}

// postingShareLines turns split maps into row-by-row posting lines.
func postingShareLines(dr, cr map[string]int64, creditNoProject bool) []PostingLine {
	var out []PostingLine
	for _, k := range sortedPaiseKeys(dr) {
		out = append(out, PostingLine{Account: k, Debit: dr[k]})
	}
	for _, k := range sortedPaiseKeys(cr) {
		out = append(out, PostingLine{Account: k, Credit: cr[k], NoProject: creditNoProject})
	}
	return out
}

// validatePostingSplits is the save check of the two split fields.
func validatePostingSplits(schema string, payload map[string]interface{}) error {
	event := strField(payload, "event")
	for _, side := range []struct{ label, account, split string }{
		{"Debit split", "debit_account", "debit_split"}, {"Credit split", "credit_account", "credit_split"},
	} {
		raw := strings.TrimSpace(strField(payload, side.split))
		if raw == "" {
			continue
		}
		if !containsString(splittablePostingEvents, event) {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: side.label, Message: fmt.Sprintf("a %s posting cannot be split", event)}
		}
		if strings.TrimSpace(strField(payload, side.account)) != "" {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: side.label, Message: "name the account or the split, not both"}
		}
		shares, err := parsePostingSplit(raw)
		if err != nil {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: side.label, Message: err.Error()}
		}
		codes := make([]string, len(shares))
		for i, s := range shares {
			codes[i] = s.Account
		}
		flags, err := glAccountFlagsQ(db.DB, schema, codes)
		if err != nil {
			return err
		}
		for _, c := range codes {
			if _, ok := flags[c]; !ok {
				return &ValidationError{Code: "GLOBAL-0002", SubFor: side.label, Message: fmt.Sprintf("account %s is not in the chart of accounts", c)}
			}
		}
	}
	return nil
}

// postingProfileMatchFields are the match fields and weights of
// ResolvePostingAccounts.
var postingProfileMatchFields = []struct {
	field  string
	weight int
}{{"item_group", 64}, {"customer_group", 32}, {"vendor_group", 32}, {"reason_code", 8}, {"loss_class", 4}, {"cost_center", 2}, {"legal_entity", 1}}

// validatePostingProfileTie refuses a profile that another live profile of
// the same event would tie with: both can match one posting, they score the
// same and start on the same day, so neither is the more specific or newer.
func validatePostingProfileTie(tenantID, docID string, payload map[string]interface{}) error {
	if st := strField(payload, "status"); st == "Rejected" || st == "Inactive" {
		return nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, data FROM %s.documents
		 WHERE doctype = 'PostingProfile' AND data->>'event' = $1 AND id <> $2 AND deleted_at IS NULL
		   AND COALESCE(data->>'status', status) NOT IN ('Rejected', 'Inactive')`, schema), strField(payload, "event"), docID)
	if err != nil {
		return err
	}
	defer rows.Close()
	score := func(d map[string]interface{}) int {
		s := 0
		for _, m := range postingProfileMatchFields {
			if strings.TrimSpace(strField(d, m.field)) != "" {
				s += m.weight
			}
		}
		return s
	}
	mine, from := score(payload), strings.TrimSpace(strField(payload, "effective_from"))
	for rows.Next() {
		var id, raw string
		if rows.Scan(&id, &raw) != nil {
			continue
		}
		var other map[string]interface{}
		if json.Unmarshal([]byte(raw), &other) != nil {
			continue
		}
		if score(other) != mine || strings.TrimSpace(strField(other, "effective_from")) != from {
			continue
		}
		compatible := true
		for _, m := range postingProfileMatchFields {
			a, b := strings.TrimSpace(strField(payload, m.field)), strings.TrimSpace(strField(other, m.field))
			if a != "" && b != "" && !strings.EqualFold(a, b) {
				compatible = false
				break
			}
		}
		if compatible {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: "Effective from", Message: fmt.Sprintf(
				"profile %s already applies to the same postings from the same day - make one more specific or start it on another day",
				firstNonEmpty(strField(other, "code"), id))}
		}
	}
	return rows.Err()
}

// noteMissingPostingAccount raises a missing_account exception (340.14) for
// each account of a posting stopped by FIN-0871. It runs after the caller's
// transaction is done with, so the raise never waits on the caller's locks.
func noteMissingPostingAccount(tx *sql.Tx, tenantID, schema, docType, docID string, debits, credits map[string]int64, err error) {
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Code != "FIN-0871" || isDryRunTx(tx) || !GetSettingBool(tenantID, ExceptionsAutoSetting) {
		return
	}
	var codes []string
	for _, m := range []map[string]int64{debits, credits} {
		for c, v := range m {
			if v > 0 {
				codes = append(codes, c)
			}
		}
	}
	flags, ferr := glAccountFlagsQ(tx, schema, codes)
	if ferr != nil {
		return
	}
	raised := map[string]bool{}
	for _, c := range codes {
		if _, ok := flags[c]; ok || raised[c] {
			continue
		}
		raised[c] = true
		in := AccountingExceptionInput{Kind: ExceptionMissingAccount, Key: ExceptionMissingAccount + "|" + c,
			SourceDoctype: docType, SourceID: docID, BusinessDate: BusinessToday(),
			Name:   "Account " + c + " missing",
			Detail: fmt.Sprintf("%s %s was not posted: account %s is not in the chart of accounts.", docType, docID, c)}
		go func() {
			if _, _, err := RaiseAccountingException(tenantID, in); err != nil {
				LogSystemError(tenantID, "", "WARN", "noteMissingPostingAccount", err.Error(), "")
			}
		}()
	}
}

// checkPostingReplayTx is the already-posted branch of PostDoubleEntryTx: the
// same amount again is a harmless replay; a different amount is refused.
func checkPostingReplayTx(tx *sql.Tx, tenantID, schema, docType, docID, postingKey string, debits map[string]int64) error {
	var posted int64
	if err := tx.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(debit), 0) FROM %s.gl_postings WHERE idempotency_key = $1`, schema), postingKey).Scan(&posted); err != nil {
		return err
	}
	asked := int64(0)
	for _, v := range debits {
		if v > 0 {
			asked += v
		}
	}
	if posted == asked {
		return nil
	}
	msg := fmt.Sprintf("%s %s: %s was posted for %.2f; a replay for %.2f was refused", docType, docID, postingKey, PaiseToRupees(posted), PaiseToRupees(asked))
	if !isDryRunTx(tx) {
		LogSystemError(tenantID, "", "WARN", "PostDoubleEntryTx", msg, "")
		LogAuditEvent(tenantID, "", "POSTING_REPLAY_REFUSED", "FAILURE", msg)
	}
	return &ValidationError{Code: "FIN-1745", SubFor: "Amount", Message: msg}
}

// ---------------------------------------------------------------------------
// Dry run
// ---------------------------------------------------------------------------

// EntryDryRunFunc posts one document in tx, which the caller always rolls
// back. A document already posted returns its posting key instead.
type EntryDryRunFunc func(tx *sql.Tx, tenantID, schema, docID string) (postedKey string, err error)

var entryDryRuns = map[string]EntryDryRunFunc{}

// RegisterEntryDryRun names how a doctype's posting is previewed.
func RegisterEntryDryRun(doctype string, fn EntryDryRunFunc) { entryDryRuns[doctype] = fn }

type dryRunCapture struct {
	mu              sync.Mutex
	debits, credits map[string]int64
}

var dryRunCaptures sync.Map // *sql.Tx -> *dryRunCapture

func isDryRunTx(tx *sql.Tx) bool {
	_, ok := dryRunCaptures.Load(tx)
	return ok
}

// captureDryRunPosting records what PostDoubleEntryTx is about to insert,
// when tx is a dry run.
func captureDryRunPosting(tx *sql.Tx, debits, credits map[string]int64) {
	v, ok := dryRunCaptures.Load(tx)
	if !ok {
		return
	}
	c := v.(*dryRunCapture)
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, x := range debits {
		c.debits[k] += x
	}
	for k, x := range credits {
		c.credits[k] += x
	}
}

// DryRunLine is one account of a dry run, in rupees.
type DryRunLine struct {
	Account string  `json:"account"`
	Name    string  `json:"name,omitempty"`
	Debit   float64 `json:"debit,omitempty"`
	Credit  float64 `json:"credit,omitempty"`
}

// DryRunResult: source "preview" (would post), "posted" (has posted) or
// "none" (this kind of document posts nothing here). Refused says why it
// would not post now.
type DryRunResult struct {
	Source  string       `json:"source"`
	Lines   []DryRunLine `json:"lines"`
	Refused string       `json:"refused,omitempty"`
}

// DryRunEntry shows what doctype docID posts, without posting it.
func DryRunEntry(tenantID, doctype, docID string) (*DryRunResult, error) {
	res := &DryRunResult{Source: "none", Lines: []DryRunLine{}}
	fn, ok := entryDryRuns[doctype]
	if !ok {
		return res, nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	capture := &dryRunCapture{debits: map[string]int64{}, credits: map[string]int64{}}
	dryRunCaptures.Store(tx, capture)
	postedKey, runErr := fn(tx, tenantID, schema, docID)
	dryRunCaptures.Delete(tx)
	_ = tx.Rollback()
	debits, credits := capture.debits, capture.credits
	switch {
	case runErr != nil:
		res.Source = "preview"
		var ve *ValidationError
		if errors.As(runErr, &ve) {
			res.Refused = ve.Message
		} else {
			res.Refused = runErr.Error()
		}
		return res, nil
	case postedKey != "":
		res.Source = "posted"
		debits, credits = map[string]int64{}, map[string]int64{}
		rows, err := db.DB.Query(fmt.Sprintf(`SELECT account_code, COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0)
			FROM %s.gl_postings WHERE idempotency_key = $1 GROUP BY account_code`, schema), postedKey)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var code string
			var d, c int64
			if err := rows.Scan(&code, &d, &c); err != nil {
				return nil, err
			}
			debits[code] += d
			credits[code] += c
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	default:
		res.Source = "preview"
	}
	var codes []string
	for _, m := range []map[string]int64{debits, credits} {
		for k, v := range m {
			if v > 0 {
				codes = append(codes, k)
			}
		}
	}
	flags, err := glAccountFlagsQ(db.DB, schema, codes)
	if err != nil {
		return nil, err
	}
	for _, side := range []struct {
		m     map[string]int64
		debit bool
	}{{debits, true}, {credits, false}} {
		for _, k := range sortedPaiseKeys(side.m) {
			v := side.m[k]
			if v <= 0 {
				continue
			}
			line := DryRunLine{Account: k, Name: flags[k].Name}
			if side.debit {
				line.Debit = PaiseToRupees(v)
			} else {
				line.Credit = PaiseToRupees(v)
			}
			res.Lines = append(res.Lines, line)
		}
	}
	return res, nil
}

func init() {
	// A manual journal: its own posting, voucher row locked as when approved.
	RegisterEntryDryRun("JournalVoucher", func(tx *sql.Tx, tenantID, schema, id string) (string, error) {
		data, status, err := lockJournalVoucherTx(tx, schema, id)
		if err != nil {
			return "", err
		}
		switch status {
		case "Posted", "Reversed":
			return "JournalVoucher:" + id + ":POST", nil
		case "Rejected", "Cancelled":
			return "", &ValidationError{Code: "GLOBAL-0002", Message: "the voucher is " + status + " and posts nothing"}
		}
		return "", postJournalVoucherTx(tx, tenantID, schema, id, data)
	})
	// An entry for a bank line (340.13): the line booked to the account named.
	RegisterEntryDryRun(BankLineEntryDoctype, func(tx *sql.Tx, tenantID, schema, id string) (string, error) {
		var raw, status string
		if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = $1 AND id = $2 AND deleted_at IS NULL`, schema),
			BankLineEntryDoctype, id).Scan(&raw, &status); err != nil {
			return "", bankEntryRefusal("Entry %s was not found.", id)
		}
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			return "", err
		}
		if applied, _ := data["applied"].(bool); applied {
			if key, _ := data["posting_key"].(string); key != "" {
				return key, nil
			}
			return "", bankEntryRefusal("%s", strField(data, "outcome"))
		}
		if status == "Rejected" {
			return "", bankEntryRefusal("Entry %s was rejected.", id)
		}
		lineID := strField(data, "statement_line_id")
		line, err := lockBankLine(tx, schema, lineID)
		if err != nil {
			return "", err
		}
		if line.status != "Unmatched" && line.status != "Exception" {
			return "", bankEntryRefusal("The line is already %s.", line.status)
		}
		account := strField(data, "contra_account")
		if _, err := checkBankEntryAccount(tx, schema, account, line.glAccount); err != nil {
			return "", err
		}
		_, err = postBankLineTo(tx, tenantID, schema, lineID, line, account, "entry", "", map[string]interface{}{"entry_id": id})
		return "", err
	})
	// A customer write-off (340.19): Dr bad debts / Cr receivable for what is
	// open now, never more than was asked.
	RegisterEntryDryRun(CustomerWriteOffDoctype, func(tx *sql.Tx, tenantID, schema, id string) (string, error) {
		var raw, status string
		if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = $1 AND id = $2`, schema),
			CustomerWriteOffDoctype, id).Scan(&raw, &status); err != nil {
			return "", writeOffRefusal("Write-off %s was not found.", id)
		}
		var wo map[string]interface{}
		if err := json.Unmarshal([]byte(raw), &wo); err != nil {
			return "", err
		}
		if applied, _ := wo["applied"].(bool); applied {
			if key, _ := wo["posting_key"].(string); key != "" {
				return key, nil
			}
			return "", writeOffRefusal("%s", strField(wo, "outcome"))
		}
		if status == "Rejected" {
			return "", writeOffRefusal("Write-off %s was rejected.", id)
		}
		invoiceID := strField(wo, "sales_invoice_id")
		var invRaw, invStatus string
		if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'SalesInvoice' AND id = $1`, schema),
			invoiceID).Scan(&invRaw, &invStatus); err != nil {
			return "", writeOffRefusal("Sales invoice %s was not found.", invoiceID)
		}
		var inv map[string]interface{}
		if err := json.Unmarshal([]byte(invRaw), &inv); err != nil {
			return "", err
		}
		open, _, foreign, err := salesInvoiceOpenPaise(tenantID, inv)
		if err != nil {
			return "", err
		}
		if invStatus != "Approved" || foreign || open <= 0 {
			return "", writeOffRefusal("Nothing to write off: the invoice is %s with nothing open.", invStatus)
		}
		pay := open
		if asked, _ := wo["amount"].(float64); RupeesToPaise(asked) > 0 && RupeesToPaise(asked) < pay {
			pay = RupeesToPaise(asked)
		}
		return "", PostDoubleEntryTx(tx, tenantID, schema, "SalesInvoice", invoiceID,
			map[string]int64{AccountBadDebts: pay}, map[string]int64{"1300": pay}, BusinessToday(),
			fmt.Sprintf("SalesInvoice:%s:WRITEOFF:%s", invoiceID, id))
	})
}
