package engines

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"wholeops_erp/db"
)

// Item 340.12 (ask 340): a payment run is money leaving the bank, so it waits
// for approval on Home, and nothing posts until the bank confirms each
// transfer.
//
//   - Sending a run for approval freezes it: each bill's payee, bank account,
//     IFSC, early-payment discount and amount are fixed on the run (payees),
//     and the bill is reserved for the run (data.payment_run). A reserved
//     bill cannot be paid, set off or have an advance applied by anything
//     else while its run is Pending Approval or Approved (FIN-1728).
//   - Approved, the run gives the bank file. The vendor's bank details are
//     checked against the frozen ones (FIN-1731) and the vendor holds are
//     checked again.
//   - A bill is paid when the bank confirms it: a Paid row in the bank's
//     response, a UTR entered by hand, or a debit on the bank statement that
//     names the bill, the account or the payee for the exact amount. The
//     discount and the payment post then, dated the bank's date.
//   - A rejected or returned transfer releases the bill; one already posted
//     is reversed (Dr bank / Cr payables) and the bill reopens.
//   - When every line is paid or returned the run is Executed.
//
// Runs made before this item (no payees) keep their old path.

const (
	paymentRunDoctype           = "PaymentProposal"
	settlementKindEarlyDiscount = "Early-payment discount"
	settlementKindPaymentBack   = "Payment returned"
	paymentRunLinePaid          = "Paid"
	paymentRunLineReturned      = "Returned"
)

// PaymentRunLine is one bill of a run, frozen when the run was sent for
// approval.
type PaymentRunLine struct {
	InvoiceID     string `json:"invoice_id"`
	VendorID      string `json:"vendor_id"`
	Name          string `json:"beneficiary_name"`
	Account       string `json:"account_number"`
	IFSC          string `json:"ifsc"`
	OpenPaise     int64  `json:"open_paise"`
	DiscountPaise int64  `json:"discount_paise,omitempty"`
	PayPaise      int64  `json:"pay_paise"`
	Status        string `json:"status,omitempty"` // "" waiting, Paid, Returned
	UTR           string `json:"utr,omitempty"`
	Reason        string `json:"reason,omitempty"`
	ConfirmedOn   string `json:"confirmed_on,omitempty"`
}

func init() {
	// One run at a time per tenant: the freeze reads other runs' reservations.
	RegisterApprovalSubmitLock(paymentRunDoctype, func(tenantID, docID string, data map[string]interface{}) string {
		return "payment-run"
	})
	RegisterApprovalSubmitCheck(paymentRunDoctype, freezePaymentRun)
	RegisterApprovalDecisionHook(paymentRunDoctype, false, func(tenantID, docID, decision, actorUserID string) {
		if decision == "Rejected" {
			releasePaymentRun(tenantID, docID)
		}
	})
}

func paymentRunErr(code, format string, args ...interface{}) error {
	return &ValidationError{Code: code, Message: fmt.Sprintf(format, args...)}
}

// paymentRunKey is the GL key a run's payment of a bill posts under - the key
// payVendorInvoiceAmountTx makes from the run id as the reference.
func paymentRunKey(billID, runID string) string { return "VendorInvoice:" + billID + ":PAY:" + runID }

func paymentRunDiscountKey(billID, runID string) string {
	return "VendorInvoice:" + billID + ":EPD:" + runID
}

// billSettlingKey says a posting on a bill clears some of what it owes.
func billSettlingKey(key string) bool {
	if strings.Contains(key, ":CANCEL") {
		return false
	}
	return strings.Contains(key, ":PAY") || strings.Contains(key, ":SETOFF:") || strings.Contains(key, ":ADVANCE:") || strings.Contains(key, ":EPD")
}

// paymentRunAllowsTx is the reservation check PostDoubleEntryTx runs (through
// checkVendorPaymentAllowedTx) on every posting that clears a bill. settled
// is true for the run's own payment once the run is Approved: the bank has
// moved the money, so a hold put on the vendor since does not stop the books
// recording it.
func paymentRunAllowsTx(q docQuerier, schema, billID, postingKey string) (settled bool, err error) {
	var run string
	if err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'payment_run', '') FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1`, schema), billID).Scan(&run); err != nil || run == "" {
		return false, nil
	}
	var status string
	if err := q.QueryRow(fmt.Sprintf(`SELECT status FROM %s.documents WHERE doctype = $1 AND id = $2`, schema), paymentRunDoctype, run).Scan(&status); err != nil {
		return false, nil
	}
	if postingKey == paymentRunKey(billID, run) || postingKey == paymentRunDiscountKey(billID, run) {
		return status == "Approved", nil
	}
	if status == "Pending Approval" || status == "Approved" {
		return false, paymentRunErr("FIN-1728", "bill %s is in payment run %s (%s) - it is paid by that run, or released when the run is rejected or the bank returns it", billID, run, status)
	}
	return false, nil
}

// paymentRunHolds says a bill is reserved by a run still waiting or approved.
func paymentRunHolds(q docQuerier, schema string, bill map[string]interface{}) (string, bool) {
	run := strField(bill, "payment_run")
	if run == "" {
		return "", false
	}
	var status string
	if err := q.QueryRow(fmt.Sprintf(`SELECT status FROM %s.documents WHERE doctype = $1 AND id = $2`, schema), paymentRunDoctype, run).Scan(&status); err != nil {
		return "", false
	}
	return run, status == "Pending Approval" || status == "Approved"
}

// vendorBankFor is the payee a bill pays: the vendor it names (by id or code)
// and that vendor's bank account and IFSC.
func vendorBankFor(q docQuerier, schema string, bill map[string]interface{}) (vendorID, name, account, ifsc string) {
	ref := firstNonEmpty(strField(bill, "vendor_id"), strField(bill, "vendor"))
	vid, v, ok := findVendorRow(q, schema, ref)
	if !ok {
		return ref, "", "", ""
	}
	return vid, firstNonEmpty(strField(v, "name"), ref), strings.TrimSpace(strField(v, "bank_account_number")), strings.ToUpper(strings.TrimSpace(strField(v, "bank_ifsc")))
}

func paymentRunInvoiceIDs(data map[string]interface{}) []string {
	var ids []string
	switch v := data["invoice_ids"].(type) {
	case string:
		_ = json.Unmarshal([]byte(v), &ids)
	case []interface{}:
		for _, x := range v {
			if s, ok := x.(string); ok {
				ids = append(ids, s)
			}
		}
	}
	return ids
}

// paymentRunLinesOf reads a run's frozen lines; has is false for a run made
// before 340.12 or not yet sent for approval.
func paymentRunLinesOf(data map[string]interface{}) (lines []PaymentRunLine, has bool) {
	raw, ok := data["payees"]
	if !ok || raw == nil {
		return nil, false
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, false
	}
	if err := json.Unmarshal(b, &lines); err != nil {
		return nil, false
	}
	return lines, true
}

// earlyDiscountTerms is a bill's discount window and percent when today is
// still inside it.
func earlyDiscountTerms(tenantID string, bill map[string]interface{}, today string) (days int, pct float64, ok bool) {
	days, pct = paymentTermDiscount(tenantID, billPaymentTerm(tenantID, bill))
	if days <= 0 || pct <= 0 {
		return 0, 0, false
	}
	inv, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(strField(bill, "invoice_date")), time.Local)
	if err != nil || today > inv.AddDate(0, 0, days).Format("2006-01-02") {
		return 0, 0, false
	}
	return days, pct, true
}

// earlyDiscountTaken says the bill already had its early-payment discount: by
// hand (EPD:<bill>) or by a run whose payment the bank did not return.
func earlyDiscountTaken(entries []SettlementEntry, billID string) bool {
	returned := map[string]bool{}
	for _, e := range entries {
		if e.Kind == settlementKindPaymentBack {
			returned[e.Reference] = true
		}
	}
	for _, e := range entries {
		if e.Kind != settlementKindEarlyDiscount {
			continue
		}
		run := strings.TrimPrefix(e.Reference, "EPD:"+billID+":")
		if run == e.Reference || !returned[run] {
			return true
		}
	}
	return false
}

// earlyPaymentDiscountDue is the discount a bill earns if paid today, in
// paise, on what is still open on its goods leg.
func earlyPaymentDiscountDue(tenantID, billID string, bill map[string]interface{}, open map[string]int64, today string) int64 {
	_, pct, ok := earlyDiscountTerms(tenantID, bill, today)
	if !ok {
		return 0
	}
	entries, err := readSettlementEntries(bill, "payments")
	if err != nil || earlyDiscountTaken(entries, billID) {
		return 0
	}
	return int64(math.Round(float64(open["2100"]) * pct / 100))
}

// takeEarlyPaymentDiscountTx posts a discount of disc paise on a bill (Dr 2100
// / Cr 5150) and records it on the bill, inside the caller's transaction. A
// discount already recorded under ref is not taken twice.
func takeEarlyPaymentDiscountTx(tx *sql.Tx, schema, tenantID, userID, billID string, disc int64, date, ref, key string) error {
	if disc <= 0 {
		return nil
	}
	var raw []byte
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1 FOR UPDATE`, schema), billID).Scan(&raw); err != nil {
		return err
	}
	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	entries, err := readSettlementEntries(data, "payments")
	if err != nil {
		return err
	}
	if _, done := findSettlementByReference(entries, ref); done {
		return nil
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, "VendorInvoice", billID, map[string]int64{"2100": disc}, map[string]int64{earlyDiscountAccount: disc}, date, key); err != nil {
		return err
	}
	position := documentFXPosition(tenantID, data, "invoice_amount")
	noteVendorPayment(data, entries, settlementKindEarlyDiscount, ref, key, userID, date, map[string]int64{"2100": disc}, position, 0)
	b, _ := json.Marshal(data)
	_, err = tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'VendorInvoice' AND id = $2`, schema), b, billID)
	return err
}

// freezePaymentRun is the run's submit check: every bill must be payable now,
// and the run records what it will pay each payee. data is saved with the
// run as it moves to Pending Approval.
func freezePaymentRun(tenantID, runID string, data map[string]interface{}) error {
	ids := paymentRunInvoiceIDs(data)
	if len(ids) == 0 {
		return paymentRunErr("FIN-1733", "payment run %s has no bills", runID)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return paymentRunErr("FIN-1733", "bill %s is in the run twice", id)
		}
		seen[id] = true
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	today := BusinessToday()
	lines := make([]PaymentRunLine, 0, len(ids))
	var total int64
	for _, id := range ids {
		var raw []byte
		var status string
		err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1 AND deleted_at IS NULL FOR UPDATE`, schema), id).Scan(&raw, &status)
		if err == sql.ErrNoRows {
			return paymentRunErr("FIN-1733", "bill %s was not found", id)
		}
		if err != nil {
			return err
		}
		if status != "Matched" {
			return paymentRunErr("FIN-1733", "bill %s is %s - only Matched bills can be paid", id, status)
		}
		var bill map[string]interface{}
		if err := json.Unmarshal(raw, &bill); err != nil {
			return fmt.Errorf("vendor invoice %s has corrupt stored data: %v", id, err)
		}
		// Holds, a waiting vendor change, and another run's reservation.
		if err := checkVendorPaymentAllowedTx(tx, schema, "VendorInvoice", id, paymentRunKey(id, runID)); err != nil {
			return err
		}
		position := documentFXPosition(tenantID, bill, "invoice_amount")
		if position.Foreign {
			return paymentRunErr("FIN-1729", "bill %s is in %s - pay a foreign-currency bill on its own with Pay", id, position.Currency)
		}
		if err := retroPOBlocksBill(tenantID, bill); err != nil {
			return err
		}
		vid, name, account, ifsc := vendorBankFor(tx, schema, bill)
		if account == "" || ifsc == "" {
			return paymentRunErr("FIN-1730", "vendor %s (bill %s) has no bank account number or IFSC", firstNonEmpty(name, vid), id)
		}
		open, openTotal := vendorOpenLegs(bill, position)
		if openTotal <= 0 {
			return paymentRunErr("FIN-1733", "bill %s has nothing left to pay", id)
		}
		disc := earlyPaymentDiscountDue(tenantID, id, bill, open, today)
		lines = append(lines, PaymentRunLine{InvoiceID: id, VendorID: vid, Name: name, Account: account, IFSC: ifsc,
			OpenPaise: openTotal, DiscountPaise: disc, PayPaise: openTotal - disc})
		total += openTotal - disc
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = jsonb_set(data, '{payment_run}', to_jsonb($1::text)) WHERE doctype = 'VendorInvoice' AND id = $2`, schema), runID, id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	data["payees"] = lines
	data["total_amount"] = PaiseToRupees(total)
	if _, ok := data["base_total_amount"]; ok {
		data["base_total_amount"] = PaiseToRupees(total)
	}
	data["frozen_on"] = today
	return nil
}

// releasePaymentRun frees a rejected run's bills.
func releasePaymentRun(tenantID, runID string) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data - 'payment_run' WHERE doctype = 'VendorInvoice' AND data->>'payment_run' = $1`, schema), runID); err != nil {
		LogAuditEvent(tenantID, "", "PAYMENT_RUN_RELEASE", "FAILURE", fmt.Sprintf("payment run %s: bills not released: %v", runID, err))
	}
}

func lockPaymentRunTx(tx *sql.Tx, schema, runID string) (map[string]interface{}, string, error) {
	var raw []byte
	var status string
	err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = $1 AND id = $2 FOR UPDATE`, schema), paymentRunDoctype, runID).Scan(&raw, &status)
	if err == sql.ErrNoRows {
		return nil, "", paymentRunErr("FIN-1733", "payment run %s was not found", runID)
	}
	if err != nil {
		return nil, "", err
	}
	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, "", fmt.Errorf("payment run %s has corrupt stored data: %v", runID, err)
	}
	return data, status, nil
}

// savePaymentRunTx writes the run's lines back, with execution_results and
// total_paid for the readers made before 340.12, and moves the run to
// Executed once no line is waiting.
func savePaymentRunTx(tx *sql.Tx, schema, runID string, data map[string]interface{}, status string, lines []PaymentRunLine) (string, error) {
	results := []PaymentProposalResultLine{}
	var paid int64
	waiting := 0
	for _, l := range lines {
		switch l.Status {
		case paymentRunLinePaid:
			paid += l.PayPaise
			results = append(results, PaymentProposalResultLine{InvoiceID: l.InvoiceID, Paid: true, Amount: roundToRupees(PaiseToRupees(l.PayPaise)), AmountPaise: l.PayPaise})
		case paymentRunLineReturned:
			results = append(results, PaymentProposalResultLine{InvoiceID: l.InvoiceID, Error: "returned by the bank: " + l.Reason})
		default:
			waiting++
		}
	}
	if waiting == 0 && status == "Approved" {
		status = "Executed"
	}
	data["payees"] = lines
	data["execution_results"] = results
	data["total_paid"] = PaiseToRupees(paid)
	data["status"] = status
	b, err := json.Marshal(data)
	if err != nil {
		return status, err
	}
	_, err = tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = $3 AND id = $4`, schema), b, status, paymentRunDoctype, runID)
	return status, err
}

func findRunLine(lines []PaymentRunLine, invoiceID string) int {
	for i := range lines {
		if lines[i].InvoiceID == invoiceID {
			return i
		}
	}
	return -1
}

// bankDate is a date the bank gave, or today when it gave none we can read.
func bankDate(s string) string {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02", "02-01-2006", "02/01/2006", "02-Jan-2006", "02 Jan 2006"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			if d := t.Format("2006-01-02"); d <= BusinessToday() {
				return d
			}
		}
	}
	return BusinessToday()
}

// settlePaymentRunLine pays one bill of an approved run because the bank
// confirmed the transfer: the frozen discount, then the payment, dated the
// bank's date, under the run's reference. also runs inside the same
// transaction (the statement match). replayed is true when the line was
// already paid under the same UTR.
func settlePaymentRunLine(tenantID, runID, invoiceID, utr, date, actor string, also func(tx *sql.Tx, schema string) error) (replayed bool, err error) {
	utr = strings.TrimSpace(utr)
	if utr == "" {
		return false, paymentRunErr("FIN-1733", "a UTR is needed to confirm the payment of bill %s", invoiceID)
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	data, status, err := lockPaymentRunTx(tx, schema, runID)
	if err != nil {
		return false, err
	}
	lines, has := paymentRunLinesOf(data)
	if !has || (status != "Approved" && status != "Executed") {
		return false, paymentRunErr("FIN-1732", "payment run %s is %s - a payment is confirmed only on an approved run", runID, status)
	}
	i := findRunLine(lines, invoiceID)
	if i < 0 {
		return false, paymentRunErr("FIN-1733", "bill %s is not in payment run %s", invoiceID, runID)
	}
	l := &lines[i]
	switch l.Status {
	case paymentRunLinePaid:
		if l.UTR == utr {
			return true, nil
		}
		return false, paymentRunErr("FIN-1733", "bill %s was already paid under UTR %s", invoiceID, l.UTR)
	case paymentRunLineReturned:
		return false, paymentRunErr("FIN-1733", "the bank returned the payment of bill %s - put the bill in a new run", invoiceID)
	}
	var utrUsed bool
	if err := tx.QueryRow(fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s.payment_utr_log WHERE utr = $1)`, schema), utr).Scan(&utrUsed); err != nil {
		return false, err
	}
	if utrUsed {
		return false, paymentRunErr("FIN-1733", "UTR %s was already recorded against another payment", utr)
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.payment_utr_log (proposal_id, invoice_id, utr) VALUES ($1, $2, $3)`, schema), runID, invoiceID, utr); err != nil {
		return false, err
	}
	if err := takeEarlyPaymentDiscountTx(tx, schema, tenantID, actor, invoiceID, l.DiscountPaise, date, "EPD:"+invoiceID+":"+runID, paymentRunDiscountKey(invoiceID, runID)); err != nil {
		return false, err
	}
	_, after, err := payVendorInvoiceAmountTx(tx, schema, tenantID, invoiceID, actor, PaiseToRupees(l.PayPaise), runID, SettlementOptions{SettlementDate: date})
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data - 'payment_run' WHERE doctype = 'VendorInvoice' AND id = $1`, schema), invoiceID); err != nil {
		return false, err
	}
	l.Status, l.UTR, l.ConfirmedOn = paymentRunLinePaid, utr, date
	newStatus, err := savePaymentRunTx(tx, schema, runID, data, status, lines)
	if err != nil {
		return false, err
	}
	if also != nil {
		if err := also(tx, schema); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if after != nil {
		after()
	}
	LogAuditEvent(tenantID, actor, "PAYMENT_RUN_PAID", "SUCCESS", fmt.Sprintf("Payment run %s: bill %s paid %.2f (UTR %s, %s)", runID, invoiceID, PaiseToRupees(l.PayPaise), utr, date))
	if newStatus == "Executed" && status != "Executed" {
		LogAuditEvent(tenantID, actor, "EXECUTE_PAYMENT_PROPOSAL", "SUCCESS", fmt.Sprintf("Payment run %s: every bill confirmed by the bank", runID))
	}
	return false, nil
}

// returnPaymentRunLine takes one bill out of an approved run because the bank
// rejected or returned the transfer. A bill not yet paid is released; one
// already paid is reversed (Dr 1100, Dr 5150 for the discount / Cr 2100, Cr
// 1500) and reopens Matched. replayed is true when it was already returned.
func returnPaymentRunLine(tenantID, runID, invoiceID, reason, date, actor string, also func(tx *sql.Tx, schema string) error) (replayed bool, err error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "rejected by the bank"
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	data, status, err := lockPaymentRunTx(tx, schema, runID)
	if err != nil {
		return false, err
	}
	lines, has := paymentRunLinesOf(data)
	if !has || (status != "Approved" && status != "Executed") {
		return false, paymentRunErr("FIN-1732", "payment run %s is %s - a return is recorded only on an approved run", runID, status)
	}
	i := findRunLine(lines, invoiceID)
	if i < 0 {
		return false, paymentRunErr("FIN-1733", "bill %s is not in payment run %s", invoiceID, runID)
	}
	l := &lines[i]
	if l.Status == paymentRunLineReturned {
		return true, nil
	}
	if l.Status == paymentRunLinePaid {
		if err := reversePaymentRunLineTx(tx, schema, tenantID, runID, invoiceID, actor, date); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data - 'payment_run' WHERE doctype = 'VendorInvoice' AND id = $1 AND data->>'payment_run' = $2`, schema), invoiceID, runID); err != nil {
		return false, err
	}
	l.Status, l.Reason, l.ConfirmedOn = paymentRunLineReturned, reason, date
	if _, err := savePaymentRunTx(tx, schema, runID, data, status, lines); err != nil {
		return false, err
	}
	if also != nil {
		if err := also(tx, schema); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	LogAuditEvent(tenantID, actor, "PAYMENT_RUN_RETURNED", "SUCCESS", fmt.Sprintf("Payment run %s: bill %s returned by the bank (%s): %s", runID, invoiceID, date, reason))
	return false, nil
}

// paymentRunReturnKey is the GL key of a returned transfer's reversal. It has
// no ":PAY", so the payment holds do not stop money coming back.
func paymentRunReturnKey(billID, runID string) string {
	return "VendorInvoice:" + billID + ":RETURNED:" + runID
}

// reversePaymentRunLineTx posts the mirror of a run's discount and payment of
// one bill and reopens the bill.
func reversePaymentRunLineTx(tx *sql.Tx, schema, tenantID, runID, billID, actor, date string) error {
	var raw []byte
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1 FOR UPDATE`, schema), billID).Scan(&raw); err != nil {
		return err
	}
	var bill map[string]interface{}
	if err := json.Unmarshal(raw, &bill); err != nil {
		return err
	}
	entries, err := readSettlementEntries(bill, "payments")
	if err != nil {
		return err
	}
	credits := map[string]int64{}
	var cash, disc int64
	for _, e := range entries {
		switch {
		case e.Kind == settlementKindPayment && e.Reference == runID:
			for acct, r := range e.Legs {
				p := RupeesToPaise(r)
				credits[acct] += p
				cash += p
			}
		case e.Kind == settlementKindEarlyDiscount && e.Reference == "EPD:"+billID+":"+runID:
			disc += RupeesToPaise(e.Amount)
		}
	}
	if cash <= 0 {
		return paymentRunErr("FIN-1733", "bill %s has no payment from run %s to reverse", billID, runID)
	}
	debits := map[string]int64{"1100": cash}
	if disc > 0 {
		debits[earlyDiscountAccount] = disc
		credits["2100"] += disc
	}
	key := paymentRunReturnKey(billID, runID)
	if err := PostDoubleEntryTx(tx, tenantID, schema, "VendorInvoice", billID, debits, credits, date, key); err != nil {
		return err
	}
	return reopenVendorBillKindTx(tx, schema, billID, runID, actor, key, date, credits, settlementKindPaymentBack)
}

// RecordPaymentUTRBy records a UTR typed in by hand. On a run sent for
// approval after 340.12 it confirms the payment: the bill is paid, dated
// today. Older runs only log the UTR, as before.
func RecordPaymentUTRBy(tenantID, proposalID, invoiceID, utr, actor string) error {
	data, _, err := fetchDocData(tenantID, paymentRunDoctype, proposalID)
	if err != nil || data == nil {
		return RecordPaymentUTR(tenantID, proposalID, invoiceID, utr)
	}
	if _, has := paymentRunLinesOf(data); !has {
		return RecordPaymentUTR(tenantID, proposalID, invoiceID, utr)
	}
	_, err = settlePaymentRunLine(tenantID, proposalID, invoiceID, utr, BusinessToday(), actor, nil)
	return err
}

// paymentRunFile is the bank file of an approved run: the lines still
// waiting, at their frozen amounts. The vendor's bank details must still be
// the frozen ones, and the vendor must not be on hold.
func paymentRunFile(tenantID, schema, runID string, lines []PaymentRunLine) ([][]string, error) {
	var rows [][]string
	for _, l := range lines {
		if l.Status != "" {
			continue
		}
		bill, _, err := fetchDocData(tenantID, "VendorInvoice", l.InvoiceID)
		if err != nil || bill == nil {
			return nil, paymentRunErr("FIN-1733", "bill %s was not found", l.InvoiceID)
		}
		_, _, account, ifsc := vendorBankFor(db.DB, schema, bill)
		if account != l.Account || ifsc != l.IFSC {
			return nil, paymentRunErr("FIN-1731", "the bank details of %s changed after run %s was approved - reject the run and send a new one", l.Name, runID)
		}
		if err := vendorPaymentBlocked(db.DB, schema, firstNonEmpty(strField(bill, "vendor_id"), strField(bill, "vendor"))); err != nil {
			return nil, err
		}
		rows = append(rows, []string{l.InvoiceID, l.Name, l.Account, l.IFSC, fmt.Sprintf("%.2f", PaiseToRupees(l.PayPaise))})
	}
	if len(rows) == 0 {
		return nil, paymentRunErr("FIN-1732", "every bill of run %s is already confirmed by the bank", runID)
	}
	return rows, nil
}

// ---- bank statement -------------------------------------------------------

func normaliseMatchText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func statementNames(text string, l PaymentRunLine) bool {
	for _, s := range []string{l.InvoiceID, l.Account, l.Name} {
		if n := normaliseMatchText(s); len(n) >= 4 && strings.Contains(text, n) {
			return true
		}
	}
	return false
}

type runLineRef struct {
	run  string
	line PaymentRunLine
}

// settlePaymentRunsFromStatement runs before the exact-amount match. A debit
// on the bank statement for a waiting line's exact amount that names its
// bill, account or payee - and only that one line - confirms the payment; a
// credit naming a paid line's UTR for its amount returns it. The statement
// line and the posting are matched in the same transaction. Runs pay from
// 1100, so only a bank account on 1100 is read.
func settlePaymentRunsFromStatement(tenantID, schema, bankAccountID, glAccount, userID string) int {
	if glAccount != "1100" {
		return 0
	}
	runRows, err := db.DB.Query(fmt.Sprintf(`SELECT id, data, status FROM %s.documents WHERE doctype = $1 AND data->'payees' IS NOT NULL
		AND (status = 'Approved' OR (status = 'Executed' AND updated_at > CURRENT_TIMESTAMP - INTERVAL '120 days'))`, schema), paymentRunDoctype)
	if err != nil {
		return 0
	}
	var waiting, paid []runLineRef
	for runRows.Next() {
		var id, raw, status string
		if runRows.Scan(&id, &raw, &status) != nil {
			continue
		}
		var data map[string]interface{}
		if json.Unmarshal([]byte(raw), &data) != nil {
			continue
		}
		lines, _ := paymentRunLinesOf(data)
		for _, l := range lines {
			switch {
			case l.Status == "" && status == "Approved":
				waiting = append(waiting, runLineRef{id, l})
			case l.Status == paymentRunLinePaid && l.UTR != "":
				paid = append(paid, runLineRef{id, l})
			}
		}
	}
	if err := runRows.Err(); err != nil {
		log.Printf("settlePaymentRunsFromStatement: rows: %v", err)
	}
	runRows.Close()
	if len(waiting) == 0 && len(paid) == 0 {
		return 0
	}
	lineRows, err := db.DB.Query(fmt.Sprintf(`
		SELECT d.id, d.data FROM %s.documents d
		WHERE d.doctype = 'BankStatementLine' AND d.data->>'bank_account' = $1
		  AND COALESCE(d.data->>'match_status', 'Unmatched') IN ('Unmatched', 'Exception')
		  AND NOT EXISTS (SELECT 1 FROM %s.accounting_periods p WHERE p.status = 'Closed'
		                  AND (d.data->>'txn_date')::date BETWEEN p.start_date AND p.end_date)`, schema, schema), bankAccountID)
	if err != nil {
		return 0
	}
	type stmt struct {
		id   string
		data map[string]interface{}
	}
	var stmts []stmt
	for lineRows.Next() {
		var id, raw string
		if lineRows.Scan(&id, &raw) != nil {
			continue
		}
		var d map[string]interface{}
		if json.Unmarshal([]byte(raw), &d) != nil {
			continue
		}
		stmts = append(stmts, stmt{id, d})
	}
	if err := lineRows.Err(); err != nil {
		log.Printf("settlePaymentRunsFromStatement: rows: %v", err)
	}
	lineRows.Close()

	actor := usernameForUserID(schema, userID)
	used := map[string]bool{}
	done := 0
	for _, s := range stmts {
		amount := RupeesToPaise(numFromInterface(s.data["amount"]))
		ref := strings.TrimSpace(strField(s.data, "reference_number"))
		text := normaliseMatchText(strField(s.data, "description") + " " + ref)
		date := bankDate(strField(s.data, "txn_date"))
		pool, debit := waiting, true
		if strField(s.data, "dr_cr") == "Credit" {
			pool, debit = paid, false
		}
		hit := -1
		for i, c := range pool {
			k := c.run + "|" + c.line.InvoiceID
			if used[k] || c.line.PayPaise != amount {
				continue
			}
			if debit && !statementNames(text, c.line) {
				continue
			}
			if !debit && !strings.Contains(text, normaliseMatchText(c.line.UTR)) {
				continue
			}
			if hit >= 0 {
				hit = -2 // more than one line fits: leave it to a person
				break
			}
			hit = i
		}
		if hit < 0 {
			continue
		}
		c := pool[hit]
		lineID := s.id
		matchTx := func(key string, bookDebit bool) func(tx *sql.Tx, schema string) error {
			return func(tx *sql.Tx, schema string) error {
				side := "credit"
				if bookDebit {
					side = "debit"
				}
				if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.gl_postings SET matched_statement_line_id = $1
					WHERE idempotency_key = $2 AND account_code = '1100' AND %s > 0 AND matched_statement_line_id IS NULL`, schema, side), lineID, key); err != nil {
					return err
				}
				return patchBankLine(tx, schema, lineID, matchedPatch("auto:payment-run", actor, 0))
			}
		}
		var err error
		if debit {
			utr := ref
			if utr == "" {
				utr = "BSL:" + lineID
			}
			_, err = settlePaymentRunLine(tenantID, c.run, c.line.InvoiceID, utr, date, userID, matchTx(paymentRunKey(c.line.InvoiceID, c.run), false))
		} else {
			_, err = returnPaymentRunLine(tenantID, c.run, c.line.InvoiceID, "returned by the bank (statement line "+lineID+")", date, userID, matchTx(paymentRunReturnKey(c.line.InvoiceID, c.run), true))
		}
		if err != nil {
			LogAuditEvent(tenantID, userID, "PAYMENT_RUN_STATEMENT", "FAILURE", fmt.Sprintf("statement line %s, run %s, bill %s: %v", lineID, c.run, c.line.InvoiceID, err))
			continue
		}
		used[c.run+"|"+c.line.InvoiceID] = true
		done++
	}
	return done
}
