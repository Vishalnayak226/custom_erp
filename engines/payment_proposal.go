package engines

import (
	"encoding/json"
	"fmt"
	"wholeops_erp/db"
)

// PaymentProposalResultLine reports what happened to one invoice inside a
// proposal's execution.
type PaymentProposalResultLine struct {
	InvoiceID string `json:"invoice_id"`
	Paid      bool   `json:"paid"`
	Amount    int    `json:"amount,omitempty"`
	// AmountPaise (73.D.23) is what was paid, exactly; Amount stays as the
	// rupee figure older readers expect. The payment file uses this one.
	AmountPaise int64  `json:"amount_paise,omitempty"`
	Error       string `json:"error,omitempty"`
}

// CreatePaymentProposal groups multiple Matched VendorInvoices into one
// Draft payment run (Stage 20.27), extending Stage 17.8's one-at-a-time
// PayVendorInvoice rather than replacing it - execution below still calls
// PayVendorInvoice per invoice, just batched. total_amount is always
// server-computed from the invoices' own invoice_amount, never client-supplied.
func CreatePaymentProposal(tenantID string, invoiceIDs []string, userID string) (proposalID string, totalAmount int, err error) {
	if len(invoiceIDs) == 0 {
		return "", 0, fmt.Errorf("at least one invoice_id is required")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", 0, err
	}

	total := 0
	for _, invID := range invoiceIDs {
		var dataStr, status string
		if err := db.DB.QueryRow(fmt.Sprintf(
			`SELECT data, status FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1`, schema), invID).
			Scan(&dataStr, &status); err != nil {
			return "", 0, fmt.Errorf("vendor invoice %s not found: %v", invID, err)
		}
		if status != "Matched" {
			return "", 0, paymentRunErr("FIN-1733", "vendor invoice %s is not Matched (status: %s) - only Matched invoices can join a payment proposal", invID, status)
		}
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
			// 24.18: a corrupt invoice's amount would otherwise silently
			// read as 0 (nil map read, not a panic) and understate
			// total_amount for the whole proposal - a real financial
			// correctness risk, not just a display glitch. Reject instead.
			return "", 0, fmt.Errorf("vendor invoice %s has corrupt stored data: %v", invID, err)
		}
		// 340.12: a bill another run holds, or a foreign bill, cannot join.
		if run, held := paymentRunHolds(db.DB, schema, data); held {
			return "", 0, paymentRunErr("FIN-1728", "vendor invoice %s is already in payment run %s", invID, run)
		}
		if pos := documentFXPosition(tenantID, data, "invoice_amount"); pos.Foreign {
			return "", 0, paymentRunErr("FIN-1729", "vendor invoice %s is in %s - pay a foreign-currency bill on its own with Pay", invID, pos.Currency)
		}
		// Stage 73 / 55.10: what is still owed - a part-paid bill pays only its
		// outstanding balance when the proposal executes.
		total += int(vendorInvoiceOpenAmount(data))
	}

	idsJSON, err := json.Marshal(invoiceIDs)
	if err != nil {
		return "", 0, err
	}
	proposalID = NewDocID("PROP")
	docData := map[string]interface{}{
		"id":              proposalID,
		"code":            proposalID,
		"proposal_number": proposalID,
		"invoice_ids":     string(idsJSON),
		"total_amount":    total,
		"status":          "Draft",
	}
	marshaled, err := json.Marshal(docData)
	if err != nil {
		return "", 0, err
	}
	_, err = db.DB.Exec(fmt.Sprintf(
		`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'PaymentProposal', $2, 'Draft', $3)`, schema),
		proposalID, marshaled, userID)
	if err != nil {
		return "", 0, err
	}
	LogAuditEvent(tenantID, userID, "CREATE_PAYMENT_PROPOSAL", "SUCCESS",
		fmt.Sprintf("Created payment proposal %s for %d invoices, total %d", proposalID, len(invoiceIDs), total))
	return proposalID, total, nil
}

// ExecutePaymentProposal used to pay every bill of a Draft run at once.
// Since 340.12 a run is money leaving the bank, so it is sent for approval
// (POST /api/v1/approval/submit) and each bill is paid when the bank
// confirms it (payment_run_approval.go). This now only says so.
func ExecutePaymentProposal(tenantID, proposalID, userID string) ([]PaymentProposalResultLine, error) {
	if _, status, err := fetchDocData(tenantID, paymentRunDoctype, proposalID); err != nil || status == "" {
		return nil, paymentRunErr("FIN-1733", "payment run %s was not found", proposalID)
	}
	return nil, paymentRunErr("FIN-1727", "payment run %s is paid through approval: send it for approval, then give the bank the bank file", proposalID)
}
