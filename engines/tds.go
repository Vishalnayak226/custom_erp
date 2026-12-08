package engines

import (
	"encoding/json"
	"fmt"
	"math"
	"wholeops_erp/db"
)

// CalculateTDS looks up a TDSSection by code and, if paymentAmount meets or
// exceeds its threshold, returns the tax-deducted-at-source amount and the
// resulting net payable. Below threshold, tdsAmount is 0 and net equals the
// full payment - calc-only (Stage 20.28), matching how Stage 13.10/17.5
// scoped GST: no e-filing, just the correct arithmetic.
func CalculateTDS(tenantID, sectionCode string, paymentAmount float64) (tdsAmount float64, netPayable float64, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, 0, err
	}
	var dataStr string
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'TDSSection' AND id = $1`, schema), sectionCode).Scan(&dataStr); err != nil {
		return 0, 0, fmt.Errorf("TDS section '%s' not found: %v", sectionCode, err)
	}
	var section map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &section); err != nil {
		return 0, 0, err
	}
	threshold := numFromInterface(section["threshold_amount"])
	rate := numFromInterface(section["rate_percent"])

	if paymentAmount < threshold {
		return 0, paymentAmount, nil
	}
	tdsAmount = math.Round(paymentAmount * rate / 100)
	return tdsAmount, paymentAmount - tdsAmount, nil
}

// PayVendorInvoiceWithTDS is the TDS-aware sibling of engines.PayVendorInvoice
// (Stage 17.8) - kept as its own function rather than adding a TDS branch to
// PayVendorInvoice so the existing, already-tested no-TDS path (and its
// tests) stay completely unchanged. Requires the invoice to be Matched, same
// as the plain pay path - there is deliberately no override-reason escape
// hatch here, since a TDS-bearing payment is exactly the kind of transaction
// that should never bypass the match gate silently.
func PayVendorInvoiceWithTDS(tenantID, invoiceID, sectionCode, userID string) (netPaid int, tdsAmount int, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, 0, err
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return 0, 0, err
	}

	var dataStr, status string
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data, status FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1 FOR UPDATE`, schema),
		invoiceID).Scan(&dataStr, &status); err != nil {
		return 0, 0, fmt.Errorf("vendor invoice not found: %v", err)
	}
	if status == "Paid" {
		return 0, 0, fmt.Errorf("invoice is already Paid")
	}
	if status != "Matched" {
		return 0, 0, &ValidationError{Code: "VENDOR-0092", Message: fmt.Sprintf("invoice is not Matched (status: %s)", status)}
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return 0, 0, err
	}
	amount := numFromInterface(data["invoice_amount"])
	if amount <= 0 {
		return 0, 0, fmt.Errorf("invoice_amount must be positive to pay")
	}
	if err := retroPOBlocksBill(tenantID, data); err != nil { // Stage 148.38
		return 0, 0, err
	}
	// Stage 73.D.11: the amounts below are posted as rupees, so a bill in
	// another currency was booked at its foreign figure. TDS sections here are
	// for rupee bills (a foreign-currency bill is normally a non-resident's,
	// withheld under a different rule); Pay settles it at the payment rate with
	// its exchange gain or loss.
	if position := documentFXPosition(tenantID, data, "invoice_amount"); position.Foreign {
		return 0, 0, &ValidationError{Code: "FIN-0841", Message: fmt.Sprintf(
			"vendor invoice %s is in %s; TDS is worked out on rupee bills - pay it with Pay, which converts at the payment rate, and record any withholding on a foreign payment separately", invoiceID, position.Currency)}
	}
	// Stage 73 / 55.10: TDS is deducted on the whole bill below, so a bill
	// already part-paid would be paid (and taxed) twice over. It is finished
	// with a plain payment of what is left instead.
	if vendorInvoiceHasPayments(data) {
		return 0, 0, &ValidationError{Code: "FIN-0521", Message: fmt.Sprintf(
			"vendor invoice %s is already part-paid (%.2f outstanding); TDS is withheld on a whole bill, so pay the rest without TDS", invoiceID, numFromInterface(data["outstanding_amount"]))}
	}
	// Input Tax Credit (2026-10-07): when the bill's GST was recorded at match
	// time, TDS is deducted on the value EXCLUDING GST (CBDT Circular 23/2017,
	// GST shown separately on the invoice) and the GST goes to 1500 GST Input
	// Credit rather than clearing goods in 2100. The supplier is still paid
	// the full bill less TDS.
	gst := numFromInterface(data["gst_amount"])
	if gst <= 0 || gst >= amount {
		gst = 0
	}
	// Stage 148.19: an expense bill booked its eligible GST to 1500 when it was
	// entered, so the payment clears 2100 only; TDS is on the value without any
	// of its GST, eligible or blocked.
	expense := isExpenseBill(data)
	tdsBase := amount - gst
	if expense {
		tdsBase = amount - expenseBillGST(data, amount)
	}
	// 340.8: with a yearly threshold on the section, the vendor's earlier
	// payments of the year decide the TDS; the working stays on the bill for
	// the rest of the year and Form 140.
	tdsDate := BusinessToday()
	working, err := tdsForPaymentTx(tx, schema, tenantID, sectionCode, firstNonEmpty(strField(data, "vendor_id"), strField(data, "vendor")), invoiceID, tdsBase, tdsDate)
	if err != nil {
		return 0, 0, err
	}
	tdsF := working.TDS
	stampTDSWorking(data, working, tdsDate)
	netF := amount - tdsF
	tdsAmount = int(tdsF)
	netPaid = int(netF)

	// Held across the row lock above, same reasoning as PayVendorInvoice:
	// GL posted before the status flip commits, so a posting failure leaves
	// the invoice untouched (this tx rolls back) rather than marked Paid
	// with no posting behind it.
	debits := map[string]int64{"2100": RupeesToPaise(amount - gst)}
	if gst > 0 {
		debits["1500"] = RupeesToPaise(gst)
	}
	if expense {
		debits = map[string]int64{"2100": RupeesToPaise(amount)}
	}
	credits := map[string]int64{"1100": RupeesToPaise(netF), "2300": RupeesToPaise(tdsF)}
	if err := PostDoubleEntryTx(tx, tenantID, schema, "VendorInvoice", invoiceID, debits, credits, "", fmt.Sprintf("VendorInvoice:%s:PAY_TDS", invoiceID)); err != nil {
		return 0, 0, fmt.Errorf("GL posting failed, invoice not marked Paid: %v", err)
	}
	// Stage 73 / 55.10: the bill's payment history. The basis is this
	// posting's own legs - a TDS payment always clears the whole bill.
	data["payment_basis_paise"] = debits
	noteVendorPayment(data, nil, settlementKindPaymentTDS, "", fmt.Sprintf("VendorInvoice:%s:PAY_TDS", invoiceID), userID,
		BusinessToday(), debits, documentFXPosition(tenantID, data, "invoice_amount"), amount)

	data["status"] = "Paid"
	data["tds_section"] = sectionCode
	data["tds_amount"] = tdsAmount
	data["net_paid"] = netPaid
	updatedBytes, err := json.Marshal(data)
	if err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = 'Paid', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'VendorInvoice' AND id = $2`, schema),
		updatedBytes, invoiceID); err != nil {
		return 0, 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	LogAuditEvent(tenantID, userID, "PAY_VENDOR_INVOICE_TDS", "SUCCESS",
		fmt.Sprintf("Paid vendor invoice %s net=%d tds=%d (section %s)", invoiceID, netPaid, tdsAmount, sectionCode))
	return netPaid, tdsAmount, nil
}
