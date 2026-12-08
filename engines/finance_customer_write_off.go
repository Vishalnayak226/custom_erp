package engines

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"wholeops_erp/db"
)

// Item 340.19: writing off what a customer will never pay. Before this an
// unpaid sales invoice stayed open for ever: the only ways out were a receipt,
// a credit note (which reverses the sale and its GST) or a hand journal.
//
// A write-off is its own document, CustomerWriteOff, raised from the sales
// invoice with a reason. It goes to Approvals and is decided one at a time
// (never in Approve all). Approving it posts Dr 5275 Bad Debts Written Off /
// Cr 1300 Accounts Receivable for what is still open, never more than was
// asked, and records the write-off in the invoice's payment history the way a
// receipt is recorded, so the invoice's outstanding, Receivables Ageing, the
// credit limit and dunning all drop it. Output GST is not reversed: in India a
// bad debt gives no GST relief, so the whole amount, tax included, is the
// loss. A foreign-currency invoice is refused, as a part-receipt of one is.

const (
	CustomerWriteOffDoctype = "CustomerWriteOff"
	AccountBadDebts         = "5275"
	settlementKindWriteOff  = "Write-off"
)

func init() {
	RegisterApprovalDecisionHook(CustomerWriteOffDoctype, false, applyCustomerWriteOffDecision)
}

func writeOffRefusal(format string, a ...interface{}) error {
	return &ValidationError{Code: "FIN-1741", Message: fmt.Sprintf(format, a...)}
}

// salesInvoiceOpenPaise is an Approved, functional-currency sales invoice's
// open balance in paise, measured as a receipt measures it.
func salesInvoiceOpenPaise(tenantID string, data map[string]interface{}) (open int64, entries []SettlementEntry, foreign bool, err error) {
	entries, err = readSettlementEntries(data, "settlements")
	if err != nil {
		return 0, nil, false, err
	}
	position := documentFXPosition(tenantID, data, "total_amount")
	if position.Foreign {
		return 0, entries, true, nil
	}
	return int64(position.CarryingAmount)*100 - sumSettledPaise(entries), entries, false, nil
}

// CustomerWriteOffResult is what asking for a write-off did: sent it to
// Approvals, or posted one that was approved but had not posted.
type CustomerWriteOffResult struct {
	ID     string `json:"id"`
	Status string `json:"status"` // Pending Approval | Written off
}

// RaiseCustomerWriteOff sends the open balance of one sales invoice to
// Approvals as a write-off. The request names the amount open now; approval
// writes off what is still open then, up to that amount. When an approved
// write-off on the invoice failed to post, asking again posts that one.
func RaiseCustomerWriteOff(tenantID, invoiceID, userID, userRole, reason string) (CustomerWriteOffResult, error) {
	var none CustomerWriteOffResult
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return none, writeOffRefusal("Give the reason for the write-off.")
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
	var dataStr, status string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'SalesInvoice' AND id = $1 AND deleted_at IS NULL FOR UPDATE`, schema),
		invoiceID).Scan(&dataStr, &status); err != nil {
		return none, writeOffRefusal("Sales invoice %s was not found.", invoiceID)
	}
	if status != "Approved" {
		return none, writeOffRefusal("Only a posted invoice with money still owed can be written off (this one is %s).", status)
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return none, err
	}
	open, _, foreign, err := salesInvoiceOpenPaise(tenantID, data)
	if err != nil {
		return none, err
	}
	if foreign {
		return none, writeOffRefusal("A foreign-currency invoice cannot be written off here; settle it in full or use a credit note.")
	}
	if open <= 0 {
		return none, writeOffRefusal("Nothing is owed on this invoice.")
	}
	var waiting, waitingStatus string
	_ = tx.QueryRow(fmt.Sprintf(`SELECT id, status FROM %s.documents WHERE doctype = $1 AND data->>'sales_invoice_id' = $2 AND deleted_at IS NULL
		  AND (status IN ('Draft', 'Pending Approval') OR (status = 'Approved' AND NOT COALESCE((data->>'applied')::boolean, false)))
		ORDER BY (status = 'Approved') DESC LIMIT 1`, schema), CustomerWriteOffDoctype, invoiceID).Scan(&waiting, &waitingStatus)
	if waitingStatus == "Approved" {
		_ = tx.Rollback() // the apply locks the invoice itself
		if err := ApplyApprovedCustomerWriteOff(tenantID, waiting, ""); err != nil {
			return none, err
		}
		return CustomerWriteOffResult{ID: waiting, Status: "Written off"}, nil
	}
	if waiting != "" {
		return none, writeOffRefusal("Write-off %s for this invoice is already waiting in Approvals.", waiting)
	}
	number, _ := data["invoice_number"].(string)
	if number == "" {
		number = invoiceID
	}
	customer, _ := data["customer"].(string)
	docID := NewDocID("CWO")
	payload, err := json.Marshal(map[string]interface{}{
		"name":             "Write off " + number, // what Home's approval list shows
		"sales_invoice_id": invoiceID, "invoice_number": number, "customer": customer,
		"amount": PaiseToRupees(open), "reason": reason, "requested_by": usernameForUserID(schema, userID), "status": "Draft",
	})
	if err != nil {
		return none, err
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Draft', $4)`, schema),
		docID, CustomerWriteOffDoctype, payload, userID); err != nil {
		return none, err
	}
	if err := tx.Commit(); err != nil {
		return none, err
	}
	if err := SubmitForApproval(tenantID, CustomerWriteOffDoctype, docID, userID, userRole); err != nil {
		_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Failed' WHERE doctype = $1 AND id = $2`, schema), CustomerWriteOffDoctype, docID)
		return none, err
	}
	LogAuditEvent(tenantID, userID, "CUSTOMER_WRITE_OFF_REQUESTED", "SUCCESS",
		fmt.Sprintf("Write-off %s of %.2f on sales invoice %s (%s) sent for approval: %s", docID, PaiseToRupees(open), number, customer, reason))
	return CustomerWriteOffResult{ID: docID, Status: "Pending Approval"}, nil
}

// applyCustomerWriteOffDecision is the approval hook: an approval posts the
// write-off; a rejection leaves the invoice as it is.
func applyCustomerWriteOffDecision(tenantID, docID, decision, actorUserID string) {
	if decision != "Approved" {
		return
	}
	if err := ApplyApprovedCustomerWriteOff(tenantID, docID, actorUserID); err != nil {
		LogSystemError(tenantID, "", "ERROR", "DecideApproval",
			fmt.Sprintf("CustomerWriteOff %s approved but not posted: %v", docID, err), "")
		if schema, serr := db.GetTenantSchema(tenantID); serr == nil {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('error', $3::text) WHERE doctype = $1 AND id = $2`, schema),
				CustomerWriteOffDoctype, docID, err.Error())
		}
	}
}

// ApplyApprovedCustomerWriteOff posts an approved write-off. Idempotent: an
// applied write-off is a no-op, and the ledger key names the write-off.
func ApplyApprovedCustomerWriteOff(tenantID, writeOffID, approverUserID string) error {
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
	var woStr, woStatus string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = $1 AND id = $2 FOR UPDATE`, schema),
		CustomerWriteOffDoctype, writeOffID).Scan(&woStr, &woStatus); err != nil {
		return writeOffRefusal("Write-off %s was not found.", writeOffID)
	}
	if woStatus != "Approved" {
		return writeOffRefusal("Write-off %s is %s, not Approved.", writeOffID, woStatus)
	}
	var wo map[string]interface{}
	if err := json.Unmarshal([]byte(woStr), &wo); err != nil {
		return err
	}
	if applied, _ := wo["applied"].(bool); applied {
		return nil
	}
	if approverUserID == "" {
		_ = tx.QueryRow(fmt.Sprintf(`SELECT actor_user_id FROM %s.approval_log WHERE doctype = $1 AND document_id = $2 AND action = 'Approved' ORDER BY id DESC LIMIT 1`, schema),
			CustomerWriteOffDoctype, writeOffID).Scan(&approverUserID)
	}
	invoiceID, _ := wo["sales_invoice_id"].(string)
	asked, _ := wo["amount"].(float64)
	var dataStr, status string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'SalesInvoice' AND id = $1 FOR UPDATE`, schema),
		invoiceID).Scan(&dataStr, &status); err != nil {
		return writeOffRefusal("Sales invoice %s was not found.", invoiceID)
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return err
	}
	open, entries, foreign, err := salesInvoiceOpenPaise(tenantID, data)
	if err != nil {
		return err
	}
	finish := func(outcome string, pay int64, key string) error {
		wo["applied"] = true
		wo["outcome"] = outcome
		wo["written_off"] = PaiseToRupees(pay)
		if key != "" {
			wo["posting_key"] = key
		}
		delete(wo, "error")
		b, err := json.Marshal(wo)
		if err != nil {
			return err
		}
		_, err = tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = $2 AND id = $3`, schema), b, CustomerWriteOffDoctype, writeOffID)
		return err
	}
	// Paid in the meantime, cancelled, or foreign: nothing to post.
	if status != "Approved" || foreign || open <= 0 {
		if err := finish(fmt.Sprintf("Nothing written off: the invoice is %s with nothing open.", status), 0, ""); err != nil {
			return err
		}
		return tx.Commit()
	}
	pay := open
	if limit := RupeesToPaise(asked); limit > 0 && limit < pay {
		pay = limit
	}
	key := fmt.Sprintf("SalesInvoice:%s:WRITEOFF:%s", invoiceID, writeOffID)
	today := BusinessToday()
	if err := PostDoubleEntryTx(tx, tenantID, schema, "SalesInvoice", invoiceID,
		map[string]int64{AccountBadDebts: pay}, map[string]int64{"1300": pay}, today, key); err != nil {
		return postingError(err, "write-off not posted")
	}
	entries = append(entries, SettlementEntry{
		Reference: writeOffID, Kind: settlementKindWriteOff, Amount: PaiseToRupees(pay), Date: today,
		By: approverUserID, PostingKey: key, RecordedAt: time.Now().UTC().Format(time.RFC3339),
	})
	remaining := open - pay
	writtenOff, _ := data["written_off_amount"].(float64)
	data["settlements"] = entries
	data["settled_amount"] = PaiseToRupees(sumSettledPaise(entries))
	data["outstanding_amount"] = PaiseToRupees(remaining)
	data["written_off_amount"] = PaiseToRupees(RupeesToPaise(writtenOff) + pay)
	newStatus := "Approved"
	if remaining == 0 {
		newStatus = "Paid"
	}
	data["status"] = newStatus
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesInvoice' AND id = $3`, schema),
		b, newStatus, invoiceID); err != nil {
		return err
	}
	if err := finish(fmt.Sprintf("Written off %.2f; %.2f still open.", PaiseToRupees(pay), PaiseToRupees(remaining)), pay, key); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	LogAuditEvent(tenantID, approverUserID, "CUSTOMER_WRITE_OFF", "SUCCESS",
		fmt.Sprintf("Wrote off %.2f on sales invoice %s to %s (%s)", PaiseToRupees(pay), invoiceID, AccountBadDebts, writeOffID))
	return nil
}
