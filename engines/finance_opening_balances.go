package engines

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"wholeops_erp/db"
)

// Item 340.10: opening balances from Tally. At cut-over the books of the old
// system are loaded once, from one file that holds Tally's exports in
// sections: the ledger-wise trial balance (TB), party-wise open bills of
// debtors (AR) and creditors (AP), the fixed-asset register (ASSET), the GST
// credit and cash ledger balances (GST), TDS payable for the open quarter
// (TDS) and the bank items not yet cleared (BANK).
//
// The flow is preview, then one approved opening entry. Preview reads the file
// and checks it against itself and against ERP without writing anything. Send
// keeps it as a TallyOpening draft and sends it to Approvals; approving it
// (HR/Admin, one at a time) posts:
//
//   - one TallyOpening journal for every trial-balance ledger except stock,
//     debtors and creditors, balanced to GL 3900 Opening Balance Clearing;
//   - one SalesInvoice (Approved, posted Dr 1300 / Cr 3900) per open debtor
//     bill and one VendorInvoice (Matched, posted Dr 3900 / Cr 2100) per open
//     creditor bill, so the first receipt or payment settles the real bill
//     and Receivables Ageing and the payables sub-ledger tie to the ledger.
//
// Stock is never posted: ERP stock is already in 1200, so Tally's stock value
// is only compared with it. For that reason 3900 ends at a debit balance equal
// to Tally's stock value. Fixed assets, GST, TDS and bank items sit inside the
// trial balance; their sections are checked against it, and uncleared bank
// items are listed for the first reconciliation. Debtor bills are whole
// rupees, as ERP settles a sales invoice in whole rupees.

const (
	TallyOpeningDoctype  = "TallyOpening"
	AccountOpeningClear  = "3900"
	tallyOpeningBillFrom = "TallyOpening"
)

func init() {
	RegisterApprovalDecisionHook(TallyOpeningDoctype, false, applyTallyOpeningDecision)
}

func tallyOpeningRefusal(code, format string, a ...interface{}) error {
	return &ValidationError{Code: code, Message: fmt.Sprintf(format, a...)}
}

// TallyOpeningLine is one trial-balance line to post, by ERP account.
type TallyOpeningLine struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Debit   int64  `json:"debit"`
	Credit  int64  `json:"credit"`
}

// TallyOpeningBill is one open bill of a debtor or creditor.
type TallyOpeningBill struct {
	Party  string `json:"party"`
	Ref    string `json:"ref"`
	Date   string `json:"date"`
	Due    string `json:"due"`
	Amount int64  `json:"amount"` // paise
}

// TallyOpeningCheck is one comparison shown on the preview. Status is ok,
// warn (shown, does not stop the opening) or problem (stops it).
type TallyOpeningCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// TallyOpeningPreview is what the file would post, and what is wrong with it.
type TallyOpeningPreview struct {
	AsOn       string              `json:"as_on"`
	Journal    []TallyOpeningLine  `json:"journal"`
	AR         []TallyOpeningBill  `json:"ar"`
	AP         []TallyOpeningBill  `json:"ap"`
	Bank       []TallyOpeningBill  `json:"bank_items"`
	TBDebit    int64               `json:"tb_debit"`
	TBCredit   int64               `json:"tb_credit"`
	StockTally int64               `json:"stock_tally"`
	StockERP   int64               `json:"stock_erp"`
	Checks     []TallyOpeningCheck `json:"checks"`
	Problems   []string            `json:"problems"`
}

type tallyRow struct {
	section, name, ref, date, due string
	debit, credit                 int64
	line                          int
}

func parseTallyAmount(s string) (int64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, "Dr"), "Cr"), "dr"), "cr"))
	if s == "" {
		return 0, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, fmt.Errorf("not an amount")
	}
	return RupeesToPaise(f), nil
}

func parseTallyDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", "02-Jan-2006", "2-Jan-2006", "02-Jan-06", "02/01/2006", "2/1/2006", "02-01-2006", "2-1-2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

func tallyMoney(p int64) string { return fmt.Sprintf("%.2f", PaiseToRupees(p)) }

// PreviewTallyOpening reads the file and works out what approval would post.
// It writes nothing.
func PreviewTallyOpening(tenantID, csvText, asOn string) (*TallyOpeningPreview, error) {
	asOn = strings.TrimSpace(asOn)
	date, ok := parseTallyDate(asOn)
	if !ok {
		return nil, tallyOpeningRefusal("FIN-1773", "Give the date the Tally balances are as on (the last day of Tally's books).")
	}
	records, err := readCSVRecords(tenantID, strings.NewReader(csvText))
	if err != nil {
		return nil, err
	}
	if len(records) < 2 {
		return nil, tallyOpeningRefusal("FIN-1773", "The file has no rows below its heading.")
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, string(rune(0xFEFF)))))] = i
	}
	for _, need := range []string{"section", "name", "debit", "credit"} {
		if _, ok := col[need]; !ok {
			return nil, tallyOpeningRefusal("FIN-1773", "The file needs a '%s' column in its heading row.", need)
		}
	}
	get := func(rec []string, name string) string {
		if i, ok := col[name]; ok && i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}

	p := &TallyOpeningPreview{AsOn: date, Journal: []TallyOpeningLine{}, AR: []TallyOpeningBill{}, AP: []TallyOpeningBill{}, Bank: []TallyOpeningBill{},
		Checks: []TallyOpeningCheck{}, Problems: []string{}}
	problem := func(line int, f string, a ...interface{}) {
		p.Problems = append(p.Problems, fmt.Sprintf("Row %d: %s", line, fmt.Sprintf(f, a...)))
	}
	var rows []tallyRow
	for i, rec := range records[1:] {
		line := i + 2
		section := strings.ToUpper(get(rec, "section"))
		name := get(rec, "name")
		if section == "" && name == "" {
			continue
		}
		r := tallyRow{section: section, name: name, ref: get(rec, "ref"), line: line}
		switch section {
		case "TB", "AR", "AP", "ASSET", "GST", "TDS", "BANK":
		default:
			problem(line, "section '%s' is not one of TB, AR, AP, ASSET, GST, TDS, BANK.", get(rec, "section"))
			continue
		}
		var derr, cerr error
		r.debit, derr = parseTallyAmount(get(rec, "debit"))
		r.credit, cerr = parseTallyAmount(get(rec, "credit"))
		if derr != nil || cerr != nil {
			problem(line, "%s has an amount that is not a number.", name)
			continue
		}
		if d := get(rec, "date"); d != "" {
			if nd, ok := parseTallyDate(d); ok {
				r.date = nd
			} else {
				problem(line, "%s has a date that is not a date (%s).", name, d)
				continue
			}
		}
		if d := get(rec, "due_date"); d != "" {
			if nd, ok := parseTallyDate(d); ok {
				r.due = nd
			} else {
				problem(line, "%s has a due date that is not a date (%s).", name, d)
				continue
			}
		}
		rows = append(rows, r)
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	byCode := map[string]string{} // code -> name
	byName := map[string]string{} // lower name -> code
	gr, err := db.DB.Query(fmt.Sprintf(`SELECT account_code, account_name FROM %s.gl_accounts`, schema))
	if err != nil {
		return nil, err
	}
	for gr.Next() {
		var code, name string
		if err := gr.Scan(&code, &name); err == nil {
			byCode[code] = name
			byName[strings.ToLower(strings.TrimSpace(name))] = code
		}
	}
	if err := gr.Err(); err != nil {
		return nil, err
	}
	gr.Close()

	// Trial balance: aggregate by ERP account.
	type agg struct{ debit, credit int64 }
	tb := map[string]*agg{}
	sections := map[string][]tallyRow{}
	for _, r := range rows {
		sections[r.section] = append(sections[r.section], r)
	}
	for _, r := range sections["TB"] {
		if r.debit == 0 && r.credit == 0 {
			continue
		}
		code := r.ref
		if code == "" {
			code = byName[strings.ToLower(r.name)]
		}
		if _, ok := byCode[code]; code == "" || !ok {
			problem(r.line, "ledger '%s' has no ERP account. Write the ERP account code in the 'ref' column, or add the account in Chart of Accounts.", r.name)
			continue
		}
		if code == AccountOpeningClear {
			problem(r.line, "ledger '%s' maps to %s Opening Balance Clearing, which the opening uses itself.", r.name, code)
			continue
		}
		a := tb[code]
		if a == nil {
			a = &agg{}
			tb[code] = a
		}
		a.debit += r.debit
		a.credit += r.credit
		p.TBDebit += r.debit
		p.TBCredit += r.credit
	}
	net := func(code string) int64 {
		if a := tb[code]; a != nil {
			return a.debit - a.credit
		}
		return 0
	}
	add := func(name string, status, detail string) {
		p.Checks = append(p.Checks, TallyOpeningCheck{Name: name, Status: status, Detail: detail})
	}

	if len(sections["TB"]) == 0 {
		p.Problems = append(p.Problems, "The file has no TB (trial balance) rows.")
	}
	if p.TBDebit != p.TBCredit {
		add("Trial balance", "problem", fmt.Sprintf("Debits %s and credits %s differ by %s.", tallyMoney(p.TBDebit), tallyMoney(p.TBCredit), tallyMoney(p.TBDebit-p.TBCredit)))
		p.Problems = append(p.Problems, fmt.Sprintf("The trial balance does not balance: debits %s, credits %s.", tallyMoney(p.TBDebit), tallyMoney(p.TBCredit)))
	} else {
		add("Trial balance", "ok", fmt.Sprintf("Debits and credits are both %s.", tallyMoney(p.TBDebit)))
	}

	// Open bills.
	bills := func(section string, sign int) []TallyOpeningBill {
		var out []TallyOpeningBill
		seen := map[string]bool{}
		for _, r := range sections[section] {
			amount := r.debit - r.credit
			if sign < 0 {
				amount = r.credit - r.debit
			}
			if r.name == "" || r.ref == "" {
				problem(r.line, "an open bill needs the party in 'name' and the bill number in 'ref'.")
				continue
			}
			if amount <= 0 {
				problem(r.line, "bill %s of %s has no amount on the %s side.", r.ref, r.name, map[int]string{1: "debit", -1: "credit"}[sign])
				continue
			}
			if r.date == "" {
				problem(r.line, "bill %s of %s needs its bill date.", r.ref, r.name)
				continue
			}
			key := strings.ToLower(r.name + "|" + r.ref)
			if seen[key] {
				problem(r.line, "bill %s of %s appears twice.", r.ref, r.name)
				continue
			}
			seen[key] = true
			if section == "AR" && amount%100 != 0 {
				problem(r.line, "bill %s of %s is %s: ERP settles a sales invoice in whole rupees. Round the bill in Tally, or use the party's on-account balance.", r.ref, r.name, tallyMoney(amount))
				continue
			}
			due := r.due
			if due == "" {
				due = r.date
			}
			out = append(out, TallyOpeningBill{Party: r.name, Ref: r.ref, Date: r.date, Due: due, Amount: amount})
		}
		return out
	}
	p.AR = bills("AR", 1)
	p.AP = bills("AP", -1)
	var arSum, apSum int64
	for _, b := range p.AR {
		arSum += b.Amount
	}
	for _, b := range p.AP {
		apSum += b.Amount
	}
	if arSum != net("1300") {
		add("Debtor bills", "problem", fmt.Sprintf("Open bills total %s; the trial balance holds %s in Accounts Receivable (1300).", tallyMoney(arSum), tallyMoney(net("1300"))))
		p.Problems = append(p.Problems, fmt.Sprintf("Debtor bills (%s) do not match the trial balance's Accounts Receivable (%s).", tallyMoney(arSum), tallyMoney(net("1300"))))
	} else {
		add("Debtor bills", "ok", fmt.Sprintf("%d bills, %s, tie to Accounts Receivable.", len(p.AR), tallyMoney(arSum)))
	}
	if apSum != -net("2100") {
		add("Creditor bills", "problem", fmt.Sprintf("Open bills total %s; the trial balance holds %s in Accounts Payable (2100).", tallyMoney(apSum), tallyMoney(-net("2100"))))
		p.Problems = append(p.Problems, fmt.Sprintf("Creditor bills (%s) do not match the trial balance's Accounts Payable (%s).", tallyMoney(apSum), tallyMoney(-net("2100"))))
	} else {
		add("Creditor bills", "ok", fmt.Sprintf("%d bills, %s, tie to Accounts Payable.", len(p.AP), tallyMoney(apSum)))
	}

	// Stock: compared, never posted.
	p.StockTally = net("1200")
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(debit), 0) - COALESCE(SUM(credit), 0) FROM %s.gl_postings WHERE account_code = '1200'`, schema)).Scan(&p.StockERP)
	if p.StockTally == p.StockERP {
		add("Stock value", "ok", fmt.Sprintf("Tally and ERP both hold %s. Stock is not posted again.", tallyMoney(p.StockERP)))
	} else {
		add("Stock value", "warn", fmt.Sprintf("Tally holds %s, ERP stock is %s (difference %s). Stock is not posted; settle the difference with a stock count.", tallyMoney(p.StockTally), tallyMoney(p.StockERP), tallyMoney(p.StockTally-p.StockERP)))
	}

	// Sections that sit inside the trial balance.
	sumNet := func(section string, sign int) int64 {
		var t int64
		for _, r := range sections[section] {
			if sign > 0 {
				t += r.debit - r.credit
			} else {
				t += r.credit - r.debit
			}
		}
		return t
	}
	compare := func(name, section string, fileAmt, tbAmt int64) {
		if len(sections[section]) == 0 {
			add(name, "warn", "No "+section+" rows in the file, so it was not checked against the trial balance.")
			return
		}
		if fileAmt == tbAmt {
			add(name, "ok", fmt.Sprintf("%s agrees with the trial balance.", tallyMoney(fileAmt)))
		} else {
			add(name, "warn", fmt.Sprintf("File shows %s, the trial balance shows %s.", tallyMoney(fileAmt), tallyMoney(tbAmt)))
		}
	}
	compare("Fixed assets", "ASSET", sumNet("ASSET", 1), net("1400"))
	compare("GST balances", "GST", sumNet("GST", 1), net("1500")-(-net("2200")-net("2201")-net("2202")))
	compare("TDS payable", "TDS", sumNet("TDS", -1), -net("2300"))
	if n := len(sections["BANK"]); n > 0 {
		var dr, cr int64
		for _, r := range sections["BANK"] {
			dr += r.debit
			cr += r.credit
			p.Bank = append(p.Bank, TallyOpeningBill{Party: r.name, Ref: r.ref, Date: r.date, Amount: r.debit - r.credit})
		}
		add("Uncleared bank items", "ok", fmt.Sprintf("%d items (%s in, %s out) are listed for the first bank reconciliation; they are not posted again.", n, tallyMoney(dr), tallyMoney(cr)))
	}

	// The journal: every trial-balance account except stock, debtors and
	// creditors, with the balance to 3900.
	var codes []string
	for code := range tb {
		if code == "1200" || code == "1300" || code == "2100" {
			continue
		}
		codes = append(codes, code)
	}
	sort.Strings(codes)
	var jd, jc int64
	for _, code := range codes {
		n := tb[code].debit - tb[code].credit
		if n == 0 {
			continue
		}
		l := TallyOpeningLine{Account: code, Name: byCode[code]}
		if n > 0 {
			l.Debit = n
			jd += n
		} else {
			l.Credit = -n
			jc += -n
		}
		p.Journal = append(p.Journal, l)
	}
	if jd != jc {
		l := TallyOpeningLine{Account: AccountOpeningClear, Name: byCode[AccountOpeningClear]}
		if l.Name == "" {
			l.Name = "Opening Balance Clearing"
		}
		if jd > jc {
			l.Credit = jd - jc
		} else {
			l.Debit = jc - jd
		}
		p.Journal = append(p.Journal, l)
	}
	return p, nil
}

// TallyOpeningStatus is the one opening a company has.
type TallyOpeningStatus struct {
	ID      string `json:"id"`
	Status  string `json:"status"` // none | Draft | Pending Approval | Approved | Rejected
	AsOn    string `json:"as_on"`
	Applied bool   `json:"applied"`
	Error   string `json:"error"`
	Outcome string `json:"outcome"`
}

// GetTallyOpening returns the company's opening and where it stands.
func GetTallyOpening(tenantID string) (TallyOpeningStatus, error) {
	st := TallyOpeningStatus{Status: "none"}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return st, err
	}
	var id, status, dataStr string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT id, status, data FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL AND status <> 'Rejected'
		ORDER BY created_at DESC LIMIT 1`, schema), TallyOpeningDoctype).Scan(&id, &status, &dataStr)
	if err != nil {
		return st, nil
	}
	var data map[string]interface{}
	_ = json.Unmarshal([]byte(dataStr), &data)
	st.ID, st.Status = id, status
	st.AsOn, _ = data["as_on"].(string)
	st.Applied, _ = data["applied"].(bool)
	st.Error, _ = data["error"].(string)
	st.Outcome, _ = data["outcome"].(string)
	return st, nil
}

// SendTallyOpening keeps the checked file as the company's one opening and
// sends it to Approvals. A draft is replaced by the new file; one already
// waiting or approved is not.
func SendTallyOpening(tenantID, userID, userRole, csvText, asOn, fileName string) (TallyOpeningStatus, error) {
	var none TallyOpeningStatus
	p, err := PreviewTallyOpening(tenantID, csvText, asOn)
	if err != nil {
		return none, err
	}
	if len(p.Problems) > 0 {
		return none, tallyOpeningRefusal("FIN-1774", "The file has %d problem(s); fix them and preview again. First: %s", len(p.Problems), p.Problems[0])
	}
	if len(p.Journal) == 0 && len(p.AR) == 0 && len(p.AP) == 0 {
		return none, tallyOpeningRefusal("FIN-1774", "There is nothing to post: every balance is stock or zero.")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return none, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return none, err
	}
	defer tx.Rollback()
	// One opening per company: serialise the check and the insert.
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext($1))`, schema+":TallyOpening"); err != nil {
		return none, err
	}
	// 419.8: with history loaded, only the opening at its start.
	if err := historyOpeningRefusal(tx, schema, p.AsOn); err != nil {
		return none, err
	}
	var curID, curStatus string
	_ = tx.QueryRow(fmt.Sprintf(`SELECT id, status FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL AND status IN ('Draft', 'Pending Approval', 'Approved')
		ORDER BY created_at DESC LIMIT 1`, schema), TallyOpeningDoctype).Scan(&curID, &curStatus)
	if curStatus == "Pending Approval" || curStatus == "Approved" {
		return none, tallyOpeningRefusal("FIN-1772", "This company already has an opening (%s, %s). It is loaded once.", curID, curStatus)
	}
	if curStatus == "Draft" {
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET deleted_at = CURRENT_TIMESTAMP WHERE doctype = $1 AND id = $2`, schema), TallyOpeningDoctype, curID); err != nil {
			return none, err
		}
	}
	docID := NewDocID("TOB")
	payload, err := json.Marshal(map[string]interface{}{
		"name":  "Opening balances from Tally as on " + p.AsOn, // what Home's approval list shows
		"as_on": p.AsOn, "file_name": strings.TrimSpace(fileName), "amount": PaiseToRupees(p.TBDebit),
		"requested_by": usernameForUserID(schema, userID), "status": "Draft",
		"plan": map[string]interface{}{"journal": p.Journal, "ar": p.AR, "ap": p.AP},
		"summary": map[string]interface{}{"ledgers": len(p.Journal), "debtor_bills": len(p.AR), "creditor_bills": len(p.AP),
			"stock_tally": PaiseToRupees(p.StockTally), "stock_erp": PaiseToRupees(p.StockERP), "bank_items": len(p.Bank)},
	})
	if err != nil {
		return none, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Draft', $4)`, schema),
		docID, TallyOpeningDoctype, payload, userID); err != nil {
		return none, err
	}
	if err := tx.Commit(); err != nil {
		return none, err
	}
	if err := SubmitForApproval(tenantID, TallyOpeningDoctype, docID, userID, userRole); err != nil {
		_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Failed' WHERE doctype = $1 AND id = $2`, schema), TallyOpeningDoctype, docID)
		return none, err
	}
	LogAuditEvent(tenantID, userID, "TALLY_OPENING_REQUESTED", "SUCCESS",
		fmt.Sprintf("Opening %s as on %s sent for approval: %d ledgers, %d debtor bills, %d creditor bills", docID, p.AsOn, len(p.Journal), len(p.AR), len(p.AP)))
	return GetTallyOpening(tenantID)
}

func applyTallyOpeningDecision(tenantID, docID, decision, actorUserID string) {
	if decision != "Approved" {
		return
	}
	if err := ApplyApprovedTallyOpening(tenantID, docID, actorUserID); err != nil {
		LogSystemError(tenantID, "", "ERROR", "DecideApproval",
			fmt.Sprintf("TallyOpening %s approved but not posted: %v", docID, err), "")
		if schema, serr := db.GetTenantSchema(tenantID); serr == nil {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('error', $3::text) WHERE doctype = $1 AND id = $2`, schema),
				TallyOpeningDoctype, docID, err.Error())
		}
	}
}

// ApplyApprovedTallyOpening posts an approved opening, all or nothing.
// Idempotent: an applied opening is a no-op, and every ledger key names it.
func ApplyApprovedTallyOpening(tenantID, openingID, approverUserID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return err
	}
	var dataStr, status, createdBy string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status, created_by FROM %s.documents WHERE doctype = $1 AND id = $2 FOR UPDATE`, schema),
		TallyOpeningDoctype, openingID).Scan(&dataStr, &status, &createdBy); err != nil {
		return tallyOpeningRefusal("FIN-1774", "Opening %s was not found.", openingID)
	}
	if status != "Approved" {
		return tallyOpeningRefusal("FIN-1774", "Opening %s is %s, not Approved.", openingID, status)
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
			TallyOpeningDoctype, openingID).Scan(&approverUserID)
	}
	var plan struct {
		Journal []TallyOpeningLine `json:"journal"`
		AR      []TallyOpeningBill `json:"ar"`
		AP      []TallyOpeningBill `json:"ap"`
	}
	planBytes, _ := json.Marshal(data["plan"])
	if err := json.Unmarshal(planBytes, &plan); err != nil {
		return err
	}
	asOn, _ := data["as_on"].(string)

	if len(plan.Journal) > 0 {
		debits, credits := map[string]int64{}, map[string]int64{}
		for _, l := range plan.Journal {
			if l.Debit > 0 {
				debits[l.Account] += l.Debit
			}
			if l.Credit > 0 {
				credits[l.Account] += l.Credit
			}
		}
		if err := PostDoubleEntryTx(tx, tenantID, schema, TallyOpeningDoctype, openingID, debits, credits, asOn,
			fmt.Sprintf("TallyOpening:%s:JOURNAL", openingID)); err != nil {
			return postingError(err, "opening entry not posted")
		}
	}
	insertBill := func(doctype, id string, payload map[string]interface{}, status string) error {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		_, err = tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, $5)`, schema),
			id, doctype, b, status, createdBy)
		return err
	}
	for i, b := range plan.AR {
		id := fmt.Sprintf("%s-AR-%d", openingID, i+1)
		if err := PostDoubleEntryTx(tx, tenantID, schema, "SalesInvoice", id,
			map[string]int64{"1300": b.Amount}, map[string]int64{AccountOpeningClear: b.Amount}, asOn,
			fmt.Sprintf("SalesInvoice:%s:OPENING", id)); err != nil {
			return postingError(err, "debtor bill "+b.Ref+" not posted")
		}
		rupees := PaiseToRupees(b.Amount)
		if err := insertBill("SalesInvoice", id, map[string]interface{}{
			"customer": b.Party, "invoice_number": b.Ref, "invoice_date": b.Date, "due_date": b.Due,
			"total_amount": rupees, "outstanding_amount": rupees, "status": "Approved",
			"opening_balance": true, "source": tallyOpeningBillFrom, "tally_opening_id": openingID,
		}, "Approved"); err != nil {
			return err
		}
	}
	for i, b := range plan.AP {
		id := fmt.Sprintf("%s-AP-%d", openingID, i+1)
		if err := PostDoubleEntryTx(tx, tenantID, schema, "VendorInvoice", id,
			map[string]int64{AccountOpeningClear: b.Amount}, map[string]int64{"2100": b.Amount}, asOn,
			fmt.Sprintf("VendorInvoice:%s:OPENING", id)); err != nil {
			return postingError(err, "creditor bill "+b.Ref+" not posted")
		}
		rupees := PaiseToRupees(b.Amount)
		if err := insertBill("VendorInvoice", id, map[string]interface{}{
			"vendor": b.Party, "invoice_number": b.Ref, "invoice_date": b.Date, "due_date": b.Due,
			"invoice_amount": rupees, "gst_amount": 0.0, "status": "Matched",
			"payment_basis_paise": map[string]interface{}{"2100": float64(b.Amount)}, "payment_basis_exact": true,
			"opening_balance": true, "source": tallyOpeningBillFrom, "tally_opening_id": openingID,
		}, "Matched"); err != nil {
			return err
		}
	}
	data["applied"] = true
	data["outcome"] = fmt.Sprintf("Posted %d ledger lines, %d debtor bills and %d creditor bills as on %s.", len(plan.Journal), len(plan.AR), len(plan.AP), asOn)
	delete(data, "error")
	out, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = $2 AND id = $3`, schema), out, TallyOpeningDoctype, openingID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	LogAuditEvent(tenantID, approverUserID, "TALLY_OPENING", "SUCCESS",
		fmt.Sprintf("Posted opening %s as on %s: %d ledger lines, %d debtor bills, %d creditor bills", openingID, asOn, len(plan.Journal), len(plan.AR), len(plan.AP)))
	return nil
}
