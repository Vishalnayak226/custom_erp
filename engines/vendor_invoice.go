package engines

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"wholeops_erp/db"
)

// defaultVendorInvoiceTolerancePercentFor resolves the tenant's configured
// 3-way-match tolerance (Stage 30.7 - was a hardcoded 2.0). Still only the
// fallback for an explicit caller-supplied tolerance, exactly as before.
func defaultVendorInvoiceTolerancePercentFor(tenantID string) float64 {
	return GetSettingFloat(tenantID, "procurement.vendor_invoice_tolerance_percent")
}

type poItemLine struct {
	Sku  string  `json:"sku"`
	Qty  int     `json:"qty"`
	Rate float64 `json:"rate"`
	// ClosedQty (Stage 148.11): the rest of the line that will not come.
	ClosedQty float64 `json:"closed_qty,omitempty"`
	// FreeQty (Stage 148.7) arrives with the paid units, at no charge.
	FreeQty int `json:"free_qty,omitempty"`
	// NetValue is the line's discounted value; nil when it was not discounted.
	NetValue *float64 `json:"net_value,omitempty"`
}

type grnItemLine struct {
	Sku string `json:"sku"`
	Qty int    `json:"qty"`
	// AcceptedQty is what passed inspection. Pointer so a GRN written before
	// accept/reject existed (qty only) is told apart from one that accepted 0.
	AcceptedQty *int `json:"accepted_qty"`
}

// billableVendorInvoiceStatuses are the invoices already standing against a
// PO/GRN: matched, approved, awaiting an override decision, or paid. Draft and
// MismatchHold are not - neither has been accepted as owed.
const billableVendorInvoiceStatuses = `'Matched', 'Approved', 'Pending Approval', 'Paid'`

// VendorInvoiceMatch is the outcome of a 3-way match, with the comparison
// behind it, so a hold can say what to correct rather than only "mismatch".
type VendorInvoiceMatch struct {
	Matched bool                   `json:"matched"`
	Status  string                 `json:"status"`
	POID    string                 `json:"po_id"`
	GRNID   string                 `json:"grn_id"`
	Details map[string]interface{} `json:"match_details"`
	Reasons []string               `json:"reasons"`
}

// inputGSTDebits is the debit side of paying a vendor invoice: the goods part
// clears 2100 GRN Suspense (credited at the taxable value when the GRN posted)
// and the GST part goes to 1500 GST Input Credit, as recorded on the invoice
// at match time. Both payment paths (plain and override-approved) use it so
// they cannot drift. A foreign-currency invoice, or one with no GST recorded,
// clears the whole carrying amount to 2100 exactly as before - an import's
// IGST is paid at customs, not on the supplier's bill.
func inputGSTDebits(data map[string]interface{}, position DocumentFXPosition) map[string]int {
	debits := map[string]int{"2100": position.CarryingAmount}
	if position.Foreign {
		return debits
	}
	invoice := numFromInterface(data["invoice_amount"])
	gst := numFromInterface(data["gst_amount"])
	if invoice <= 0 || gst <= 0 || gst >= invoice {
		return debits
	}
	gstPart := int(math.Round(float64(position.CarryingAmount) * gst / invoice))
	if gstPart <= 0 {
		return debits
	}
	debits["2100"] = position.CarryingAmount - gstPart
	debits["1500"] = gstPart
	return debits
}

// Match3Way is MatchVendorInvoice reduced to the matched flag, for callers
// that only need that.
func Match3Way(tenantID, poID, grnID, invoiceID string, tolerancePercent float64) (matched bool, err error) {
	m, err := MatchVendorInvoice(tenantID, invoiceID, poID, grnID, tolerancePercent)
	return m.Matched, err
}

// MatchVendorInvoice 3-way matches a VendorInvoice against its PurchaseOrder
// and GRN and sets it to Matched or MismatchHold.
//
// FA-20261005-01 (functional audit 2026-10-05) - what was wrong before: the
// invoice had to equal the WHOLE PO, and separately equal received qty x the
// untaxed PO rate. A supplier bills tax-inclusive for what was delivered, so a
// correct bill for a partial receipt could never satisfy both, and even a full
// one failed whenever the PO carried GST. The rules now:
//
//  1. Expected bill = accepted qty (not received - rejected goods are not
//     owed) x the PO line rate x the PO's own tax ratio (grand_total /
//     total_amount; 1 for a PO saved before GST was split out). The invoice
//     must be within tolerancePercent of that.
//  2. Overbilling stays held: this invoice plus every other invoice already
//     standing against the same GRN may not exceed that GRN's expected bill,
//     and against the same PO may not exceed the PO's tax-inclusive total.
//     That is what replaces "must equal the PO" - partial bills are fine,
//     billing the same goods twice is not.
//
// poID/grnID may be empty: the invoice's own po_id/grn_id are used. If given,
// they must agree with the invoice. tolerancePercent <= 0 falls back to the
// tenant setting.
func MatchVendorInvoice(tenantID, invoiceID, poID, grnID string, tolerancePercent float64) (VendorInvoiceMatch, error) {
	return MatchVendorInvoiceAs(tenantID, "system", invoiceID, poID, grnID, tolerancePercent)
}

// MatchVendorInvoiceAs is MatchVendorInvoice with the user who asked, kept on
// the item-rate history a matched bill writes (Stage 148.12).
func MatchVendorInvoiceAs(tenantID, userID, invoiceID, poID, grnID string, tolerancePercent float64) (VendorInvoiceMatch, error) {
	var out VendorInvoiceMatch
	if tolerancePercent <= 0 {
		tolerancePercent = defaultVendorInvoiceTolerancePercentFor(tenantID)
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return out, err
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return out, err
	}

	var invDataStr, invStatus string
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data, status FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1 FOR UPDATE`, schema),
		invoiceID).Scan(&invDataStr, &invStatus); err != nil {
		return out, fmt.Errorf("vendor invoice not found: %v", err)
	}
	var invData map[string]interface{}
	if err := json.Unmarshal([]byte(invDataStr), &invData); err != nil {
		return out, err
	}
	// 148.16: a bill keyed against a memo receipt would be owed on top of the ones
	// its sales raise.
	if g := firstNonEmpty(grnID, strField(invData, "grn_id")); g != "" {
		if grn, _, gerr := fetchDocData(tenantID, "GRN", g); gerr == nil && isMemoReceipt(tenantID, g, grn) {
			return out, memoNoBillOnReceipt()
		}
	}
	// Stage 73.D.13: matching sets the status, so a bill that is paid, part-
	// paid or waiting on an approval must not be matched again - it could
	// flip a Paid bill back to Matched or MismatchHold (the ledger was safe,
	// the status was not).
	if paid := vendorInvoiceHasPayments(invData); paid || (invStatus != "Draft" && invStatus != "Matched" && invStatus != "MismatchHold") {
		state := invStatus
		if paid {
			state += " with payments recorded"
		}
		return out, &ValidationError{Code: "FIN-0842", Message: fmt.Sprintf(
			"vendor invoice %s is %s; only an unpaid bill (Draft, Matched or MismatchHold) can be matched", invoiceID, state)}
	}
	invoiceAmount := numFromInterface(invData["invoice_amount"])

	resolveRef := func(given, field, label string) (string, error) {
		own, _ := invData[field].(string)
		switch {
		case given == "" && own == "":
			return "", fmt.Errorf("invoice %s has no %s to match against", invoiceID, label)
		case given == "":
			return own, nil
		case own != "" && own != given:
			return "", fmt.Errorf("invoice %s is for %s %s, not %s", invoiceID, label, own, given)
		}
		return given, nil
	}
	if poID, err = resolveRef(poID, "po_id", "PO"); err != nil {
		return out, err
	}
	// Stage 168.2: a service PO has no GRN; the accepted service entry sheet stands in.
	if svc, _, _ := fetchDocData(tenantID, "PurchaseOrder", poID); POIsService(svc) {
		return matchServiceVendorInvoice(tx, tenantID, schema, invoiceID, poID, invData, tolerancePercent)
	}
	if grnID, err = resolveRef(grnID, "grn_id", "GRN"); err != nil {
		return out, err
	}

	billing, err := readGRNBilling(tx, schema, poID, grnID)
	if err != nil {
		return out, err
	}
	poData, taxRatio, poGross, rateDataMissing := billing.POData, billing.TaxRatio, billing.POGross, billing.RateDataMissing
	expected := billing.AcceptedNet * taxRatio
	// Stage 148.8: a charge the vendor is paid comes on the vendor's bill, on top
	// of the goods, with its own GST.
	charge, err := vendorChargeForBillTx(tx, schema, grnID, invoiceID)
	if err != nil {
		return out, err
	}
	chargeHere, chargeOtherBills := PaiseToRupees(charge.Gross), PaiseToRupees(charge.AllGross-charge.Gross)
	if charge.Gross > 0 {
		expected = math.Round((expected+chargeHere)*100) / 100
	}

	// Invoices already standing against the same GRN / PO (this one excluded).
	billedAgainst := func(field, ref string) (float64, error) {
		var total float64
		err := tx.QueryRow(fmt.Sprintf(`
			SELECT COALESCE(SUM(NULLIF(data->>'invoice_amount', '')::numeric), 0)::float8
			FROM %s.documents
			WHERE doctype = 'VendorInvoice' AND id <> $1 AND deleted_at IS NULL
			  AND status IN (%s) AND data->>'%s' = $2`, schema, billableVendorInvoiceStatuses, field),
			invoiceID, ref).Scan(&total)
		return total, err
	}
	priorOnGRN, err := billedAgainst("grn_id", grnID)
	if err != nil {
		return out, err
	}
	priorOnPO, err := billedAgainst("po_id", poID)
	if err != nil {
		return out, err
	}

	round2 := func(v float64) float64 { return math.Round(v*100) / 100 }
	var reasons []string
	if rateDataMissing {
		// No PO rate to value the receipt with, so the receipt cannot be
		// priced: the invoice must equal the PO total, as before this change.
		// Fails closed - a partial bill holds for review rather than matching.
		if math.Abs(invoiceAmount-chargeHere-poGross) > poGross*tolerancePercent/100 {
			reasons = append(reasons, fmt.Sprintf(
				"The PO has no rate for every received item, so the receipt cannot be valued; the invoice %.2f must equal the PO total %.2f.",
				invoiceAmount, round2(poGross)))
		}
	} else {
		expectedTol := expected * tolerancePercent / 100
		// Stage 148.1: a bill that lists its lines is checked line by line instead.
		if lines := vendorBillLines(invData); len(lines) > 0 && grnID != "" {
			reasons = append(reasons, billLineReasons(tx, tenantID, schema, invoiceID, invData, grnID, lines, (invoiceAmount-chargeHere)/max(taxRatio, 1), tolerancePercent)...)
		} else if math.Abs(invoiceAmount-expected) > expectedTol {
			reasons = append(reasons, fmt.Sprintf(
				"Invoice amount %.2f differs from the accepted goods' value %.2f (accepted qty x PO rate, incl. tax) by more than %.2f%%.",
				invoiceAmount, round2(expected), tolerancePercent))
		}
		if priorOnGRN > 0 && priorOnGRN+invoiceAmount > expected+chargeOtherBills+expectedTol {
			reasons = append(reasons, fmt.Sprintf(
				"GRN %s is already billed %.2f; with this invoice that exceeds its value %.2f.",
				grnID, round2(priorOnGRN), round2(expected)))
		}
	}
	poTol := poGross * tolerancePercent / 100
	if !billing.Priced && priorOnPO+invoiceAmount > poGross+poTol+chargeHere+chargeOtherBills {
		reasons = append(reasons, fmt.Sprintf(
			"PO %s total is %.2f incl. tax; already billed %.2f, so this invoice would overbill it.",
			poID, round2(poGross), round2(priorOnPO)))
	}
	// Stage 148.12: what the bill would set the items' purchase rates to; a jump
	// above the limit holds it until the bill carries a reason.
	var billRates map[string]float64
	if len(reasons) == 0 && !rateDataMissing && !documentFXPosition(tenantID, invData, "invoice_amount").Foreign {
		billRates = matchedBillRates(tenantID, invData, billing, grnID)
		reasons = append(reasons, billRateJumpReasons(tx, tenantID, schema, invData, billRates)...)
	}
	matched := len(reasons) == 0

	newStatus := "MismatchHold"
	if matched {
		newStatus = "Matched"
	}
	details := map[string]interface{}{
		"po_amount":          round2(poGross),
		"po_tax_ratio":       math.Round(taxRatio*10000) / 10000,
		"grn_value":          round2(expected),
		"invoice_amount":     invoiceAmount,
		"already_billed_po":  round2(priorOnPO),
		"already_billed_grn": round2(priorOnGRN),
		"grn_delta":          round2(math.Abs(invoiceAmount - expected)),
		"tolerance_percent":  tolerancePercent,
		"rate_data_missing":  rateDataMissing,
		"reasons":            reasons,
	}
	// Input Tax Credit (user decision 2026-10-07): the GST inside the bill,
	// at the PO's own tax ratio, recorded here so every payment path posts it
	// to 1500 GST Input Credit instead of clearing it against goods in 2100
	// (GRN receipt credited 2100 at the TAXABLE value, so paying the gross
	// left the GST as a stray debit there). Split CGST/SGST/IGST in the PO's
	// proportions for the GST return. A PO without GST records nothing.
	gstPart := 0.0
	if goods := invoiceAmount - chargeHere; taxRatio > 1 && goods > 0 {
		gstPart = round2(goods - goods/taxRatio)
	}
	// Stage 148.42: the blocked share of the goods GST is not input credit.
	if blocked := blockedGSTShare(tenantID, poData, gstPart); blocked > 0 {
		gstPart = round2(gstPart - blocked)
		invData["itc_blocked_amount"] = blocked
	} else {
		delete(invData, "itc_blocked_amount")
	}
	delete(invData, "charge_net")
	delete(invData, "charge_gst")
	delete(invData, "charge_gross")
	if charge.Gross > 0 {
		gstPart = round2(gstPart + PaiseToRupees(charge.GST))
		invData["charge_net"], invData["charge_gst"], invData["charge_gross"] = PaiseToRupees(charge.Net), PaiseToRupees(charge.GST), chargeHere
	}
	invData["taxable_amount"] = round2(invoiceAmount - gstPart)
	invData["gst_amount"] = gstPart
	if bd, ok := poData["gst_breakdown"].(map[string]interface{}); ok && gstPart > 0 {
		if total := numFromInterface(bd["total_tax"]); total > 0 {
			invData["gst_split"] = map[string]interface{}{
				"cgst": round2(gstPart * numFromInterface(bd["cgst"]) / total),
				"sgst": round2(gstPart * numFromInterface(bd["sgst"]) / total),
				"igst": round2(gstPart * numFromInterface(bd["igst"]) / total),
			}
		}
	}
	details["taxable_amount"] = invData["taxable_amount"]
	details["gst_amount"] = gstPart
	if err := settleBillCostDifferenceTx(tx, tenantID, schema, invoiceID, invData, details, grnID, matched, rateDataMissing); err != nil {
		return out, err
	}
	if matched && len(billRates) > 0 {
		if err := applyBillPurchaseRatesTx(tx, schema, invoiceID, userID, invData, billRates); err != nil {
			return out, fmt.Errorf("purchase rate: %w", err)
		}
	}
	invData["status"] = newStatus
	invData["match_details"] = details
	updatedBytes, _ := json.Marshal(invData)
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'VendorInvoice' AND id = $3`, schema),
		updatedBytes, newStatus, invoiceID); err != nil {
		return out, err
	}

	if err := tx.Commit(); err != nil {
		return out, err
	}
	LogAuditEvent(tenantID, "system", "MATCH_3WAY_VENDOR_INVOICE", "SUCCESS",
		fmt.Sprintf("3-way match for invoice %s (PO %s, GRN %s): %s (expected=%.2f invoice=%.2f billed_po=%.2f tolerance=%.2f%%)",
			invoiceID, poID, grnID, newStatus, expected, invoiceAmount, priorOnPO, tolerancePercent))
	return VendorInvoiceMatch{Matched: matched, Status: newStatus, POID: poID, GRNID: grnID, Details: details, Reasons: reasons}, nil
}

// PayVendorInvoice settles a VendorInvoice's GRN Suspense liability. Allowed
// from status Matched directly.
//
// 24.11: an override (paying a non-Matched invoice) no longer pays
// immediately just because a non-empty overrideReason string was supplied -
// that was an audited bypass (the reason gets logged), but still a
// unilateral one: any caller who typed any reason string could skip the
// match requirement on their own say-so. It now routes through the same
// maker-checker approval engine PurchaseOrder (Stage 13.8), the POS
// discount gate (Stage 20.10), and cycle-count variance (Stage 20.22)
// already reuse - a third reuse of the established pattern, no new approval
// mechanism. actorRole is the caller's own role (for the approval_log
// entry), separate from whatever role ends up required to decide it.
//
// This claims the invoice as Pending Approval with direct SQL inside this
// function's own transaction (see the inline comment at that call site for
// why), rather than calling SubmitForApproval - that function requires the
// document to already be status "Draft", but a VendorInvoice needing an
// override arrives here from Match3Way's MismatchHold, never Draft.
//
// paidAmount is 0 and pendingApproval is true when an override was claimed
// for approval instead of paid; handleDecideApproval finalizes the actual
// payment (FinalizeVendorInvoiceOverridePayment) only once a checker
// Approves it.
// Stage 37.1.3 adds the realised FX leg. opts is variadic so all three existing
// callers needed no change.
func PayVendorInvoice(tenantID, invoiceID, userID, actorRole, overrideReason string, opts ...SettlementOptions) (paidAmount int, pendingApproval bool, err error) {
	paise, pending, err := payVendorInvoice(tenantID, invoiceID, userID, actorRole, overrideReason, opts...)
	return roundToRupees(PaiseToRupees(paise)), pending, err
}

// payVendorInvoice is PayVendorInvoice with the amount paid in paise - exact
// for a part-paid bill's remainder, which a payment file must carry to the
// paisa (73.D.23).
func payVendorInvoice(tenantID, invoiceID, userID, actorRole, overrideReason string, opts ...SettlementOptions) (paidPaise int64, pendingApproval bool, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, false, err
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return 0, false, err
	}

	var dataStr, status string
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data, status FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1 FOR UPDATE`, schema),
		invoiceID).Scan(&dataStr, &status); err != nil {
		return 0, false, fmt.Errorf("vendor invoice not found: %v", err)
	}
	if status == "Paid" {
		return 0, false, fmt.Errorf("invoice is already Paid")
	}
	if status == "Pending Approval" {
		return 0, false, fmt.Errorf("invoice is already pending an override approval decision")
	}
	if status != "Matched" && overrideReason == "" {
		return 0, false, &ValidationError{Code: "VENDOR-0092", Message: fmt.Sprintf("invoice is not Matched (status: %s) - pay requires an explicit override_reason", status)}
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return 0, false, err
	}
	amount, _ := data["invoice_amount"].(float64)
	if amount <= 0 {
		return 0, false, fmt.Errorf("invoice_amount must be positive to pay")
	}
	if err := retroPOBlocksBill(tenantID, data); err != nil { // Stage 148.38
		return 0, false, err
	}

	if status != "Matched" {
		requiredRole, rerr := RequiredApproverRoleForAmount(tenantID, "VendorInvoice", amount)
		if rerr != nil {
			return 0, false, rerr
		}
		if requiredRole == "" {
			return 0, false, fmt.Errorf("override requires an approval_rules entry for VendorInvoice - none configured")
		}
		data["payment_override_reason"] = overrideReason
		data["override_from_status"] = status
		data["status"] = "Pending Approval"
		updatedBytes, err := json.Marshal(data)
		if err != nil {
			return 0, false, err
		}
		// Written directly via tx (not setDocumentStatus/logApprovalAction,
		// which run on a separate pooled connection via db.DB) - this
		// function is still holding the FOR UPDATE row lock taken above in
		// this same tx, and a second connection trying to update that same
		// locked row would block waiting for a commit this code is itself
		// waiting to reach, deadlocking. created_by is also reassigned to
		// the override requester (userID): this document already existed
		// before this call (unlike POSCart's Stage 20.10 gate, which claims
		// a brand-new row), so the maker-checker check in DecideApproval
		// (which compares against documents.created_by) must bind to
		// whoever is actually requesting *this* override, not whoever
		// originally created the invoice record - otherwise the override
		// requester could approve their own override as long as they
		// weren't the original invoice creator.
		if _, err := tx.Exec(fmt.Sprintf(`
			UPDATE %s.documents SET data = $1, status = $2, created_by = $3, updated_at = CURRENT_TIMESTAMP
			WHERE doctype = 'VendorInvoice' AND id = $4`, schema), updatedBytes, "Pending Approval", userID, invoiceID); err != nil {
			return 0, false, err
		}
		if _, err := tx.Exec(fmt.Sprintf(`
			INSERT INTO %s.approval_log (doctype, document_id, action, actor_user_id, actor_role, amount, comment)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, schema), "VendorInvoice", invoiceID, "Submitted", userID, actorRole, amount, overrideReason); err != nil {
			return 0, false, err
		}
		if err := tx.Commit(); err != nil {
			return 0, false, err
		}
		LogAuditEvent(tenantID, userID, "PAY_VENDOR_INVOICE_OVERRIDE_SUBMITTED", "SUCCESS",
			fmt.Sprintf("Vendor invoice %s override routed for %s approval (was %s): %s", invoiceID, requiredRole, status, overrideReason))
		return 0, true, nil
	}

	// Stage 49.5.2: the GL rows post in THIS transaction (PostDoubleEntryTx), so
	// the payment and the status flip commit together or not at all; the row
	// lock above stops a concurrent second pay of the same invoice.
	// Stage 37.1.3. The liability is cleared at what the ledger carries for it;
	// the cash leaving the bank is the invoice amount at the payment-date rate.
	// A payable settled after the foreign currency strengthened costs more
	// rupees than it was booked at, and that excess is a realised LOSS - the
	// opposite sign to the receivable side, which is why resolveSettlementFX is
	// told which side it is on rather than inferring it.
	position := documentFXPosition(tenantID, data, "invoice_amount")
	settlement, ferr := resolveSettlementFX(tenantID, position, false, settlementOption(opts))
	if ferr != nil {
		return 0, false, ferr
	}
	debits := inputGSTDebits(data, position)                       // clear GRN Suspense (goods) + input GST
	credits := map[string]int{"1100": settlement.SettlementAmount} // Cash/Bank paid out
	applyRealisedFXLine(debits, credits, settlement.RealisedGainLoss)
	// Stage 73 / 55.10: a part-paid bill clears only what is still open.
	final, perr := vendorFinalPaymentFor(invoiceID, data, position, debits, credits)
	if perr != nil {
		return 0, false, perr
	}
	payKey := fmt.Sprintf("VendorInvoice:%s:PAY", invoiceID)
	if err := PostDoubleEntryTx(tx, tenantID, schema, "VendorInvoice", invoiceID, final.Debits, final.Credits, settlement.PostingDate(), payKey,
		postingOptionsFor(position, settlement.SettlementRate, debits, credits, map[string]float64{
			"2100": position.TransactionAmount,
			"1100": position.TransactionAmount,
		})); err != nil {
		if ve, ok := err.(*ValidationError); ok && isVendorHoldCode(ve.Code) {
			return 0, false, ve // 148.9 / 148.10: keep the code for the caller
		}
		return 0, false, fmt.Errorf("GL posting failed, invoice not marked Paid: %v", err)
	}
	recordSettlementFX(data, settlement)
	noteVendorPayment(data, final.Entries, settlementKindPayment, "", payKey, userID, settlement.SettlementDate, final.Legs, position, float64(settlement.SettlementAmount))

	data["status"] = "Paid"
	updatedBytes, _ := json.Marshal(data)
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = 'Paid', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'VendorInvoice' AND id = $2`, schema),
		updatedBytes, invoiceID); err != nil {
		return 0, false, err
	}

	if err := tx.Commit(); err != nil {
		return 0, false, err
	}

	LogAuditEvent(tenantID, userID, "PAY_VENDOR_INVOICE", "SUCCESS", settlementAuditDetail("vendor invoice", invoiceID, settlement))
	return final.Total, false, nil // paise: the open amount of a part-paid bill, else the full payment
}

// FinalizeVendorInvoiceOverridePayment (24.11) is called from
// handleDecideApproval once a checker Approves a VendorInvoice override
// claimed as Pending Approval by PayVendorInvoice above - the actual GL
// posting and Paid transition never happened at submit time, same
// finalize-on-approve shape as FinalizePOSCheckout (Stage 20.10) and
// PostCycleCountAdjustment (Stage 20.22).
func FinalizeVendorInvoiceOverridePayment(tenantID, invoiceID, userID string, opts ...SettlementOptions) (paidAmount int, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return 0, err
	}

	var dataStr, status string
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data, status FROM %s.documents WHERE doctype = 'VendorInvoice' AND id = $1 FOR UPDATE`, schema),
		invoiceID).Scan(&dataStr, &status); err != nil {
		return 0, fmt.Errorf("vendor invoice not found: %v", err)
	}
	if status != "Approved" {
		return 0, fmt.Errorf("invoice override was not Approved (current status: %s)", status)
	}

	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return 0, err
	}
	// Stage 148.19: a bill without a PO waiting on approval books now; no money moves.
	if isExpenseBill(data) && data["expense_pending"] == true {
		if err := finalizeExpenseBillApproval(tx, tenantID, schema, invoiceID, data); err != nil {
			return 0, err
		}
		return 0, tx.Commit()
	}
	// Stage 148.1: the held bill's difference books as the money goes.
	if err := settleOverriddenBillTx(tx, tenantID, schema, invoiceID, data); err != nil {
		return 0, err
	}
	// Stage 37.1.3, identical treatment to PayVendorInvoice's own leg. The
	// override path posts on approval rather than on submission, so the rate
	// that applies is the one on the day the money actually leaves - which is
	// today, here, not the day the override was requested.
	if err := retroPOBlocksBill(tenantID, data); err != nil { // Stage 148.38
		return 0, err
	}
	position := documentFXPosition(tenantID, data, "invoice_amount")
	settlement, ferr := resolveSettlementFX(tenantID, position, false, settlementOption(opts))
	if ferr != nil {
		return 0, ferr
	}
	amountInt := settlement.SettlementAmount

	debits := inputGSTDebits(data, position)
	credits := map[string]int{"1100": settlement.SettlementAmount}
	applyRealisedFXLine(debits, credits, settlement.RealisedGainLoss)
	// Stage 73 / 55.10: a part-paid bill clears only what is still open.
	final, perr := vendorFinalPaymentFor(invoiceID, data, position, debits, credits)
	if perr != nil {
		return 0, perr
	}
	if final.PartPaid {
		amountInt = roundToRupees(PaiseToRupees(final.Total))
	}
	payKey := fmt.Sprintf("VendorInvoice:%s:PAY_OVERRIDE", invoiceID)
	if err := PostDoubleEntryTx(tx, tenantID, schema, "VendorInvoice", invoiceID, final.Debits, final.Credits, settlement.PostingDate(), payKey,
		postingOptionsFor(position, settlement.SettlementRate, debits, credits, map[string]float64{
			"2100": position.TransactionAmount,
			"1100": position.TransactionAmount,
		})); err != nil {
		return 0, fmt.Errorf("GL posting failed, invoice not marked Paid: %v", err)
	}
	recordSettlementFX(data, settlement)
	noteVendorPayment(data, final.Entries, settlementKindPayment, "", payKey, userID, settlement.SettlementDate, final.Legs, position, float64(settlement.SettlementAmount))

	data["status"] = "Paid"
	updatedBytes, _ := json.Marshal(data)
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = 'Paid', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'VendorInvoice' AND id = $2`, schema),
		updatedBytes, invoiceID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	LogAuditEvent(tenantID, userID, "PAY_VENDOR_INVOICE_OVERRIDE_FINALIZED", "SUCCESS",
		"Override-approved "+settlementAuditDetail("vendor invoice", invoiceID, settlement))
	return amountInt, nil
}

// grnBilling is what a GRN can be billed for, on the one basis both
// MatchVendorInvoice and a purchase return's input-credit reversal use:
// accepted qty (less accepted stock already sent back on posted returns) x
// the PO line rate, with the PO's own tax ratio to gross it up.
type grnBilling struct {
	POData          map[string]interface{}
	TaxRatio        float64
	POGross         float64
	AcceptedNet     float64
	RateBySku       map[string]float64
	RateDataMissing bool
	// Priced (Stage 62): valued at the GRN's own invoice rates. Billing above
	// the PO total is then expected - the GRN's debit note settles it - so
	// the PO over-billing check does not apply.
	Priced bool
}

func readGRNBilling(tx queryRower, schema, poID, grnID string) (grnBilling, error) {
	var b grnBilling
	var poDataStr string
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'PurchaseOrder' AND id = $1`, schema), poID).Scan(&poDataStr); err != nil {
		return b, fmt.Errorf("purchase order not found: %v", err)
	}
	var poData map[string]interface{}
	if err := json.Unmarshal([]byte(poDataStr), &poData); err != nil {
		return b, err
	}
	poNet := numFromInterface(poData["total_amount"])
	// Stage 94.15: grand_total is rounded to the rupee; the tax ratio is the
	// lines' own gross, before the round-off.
	poGross := numFromInterface(poData["grand_total"]) - numFromInterface(poData["round_off"])
	taxRatio := 1.0
	if poGross > 0 && poNet > 0 {
		taxRatio = poGross / poNet
	} else {
		poGross = poNet
	}
	poItemsStr, _ := poData["items"].(string)
	var poItems []poItemLine
	rateBySku := map[string]float64{}
	if poItemsStr != "" {
		// 24.18: a malformed poItemsStr leaves rateBySku empty, which
		// rateDataMissing (below) treats as a real, handled case - logged so
		// that degrade path is traceable instead of silent.
		if err := json.Unmarshal([]byte(poItemsStr), &poItems); err != nil {
			log.Printf("[VENDOR-INVOICE] corrupt PO items for %s: %v", poID, err)
		}
		for _, it := range poItems {
			rateBySku[it.Sku] = poLineBilledRate(it)
		}
	}

	var grnDataStr string
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'GRN' AND id = $1`, schema), grnID).Scan(&grnDataStr); err != nil {
		return b, fmt.Errorf("GRN not found: %v", err)
	}
	var grnData map[string]interface{}
	if err := json.Unmarshal([]byte(grnDataStr), &grnData); err != nil {
		return b, err
	}
	onGRN := false
	for _, id := range GRNPOIDs(grnData) {
		onGRN = onGRN || id == poID
	}
	if !onGRN {
		return b, fmt.Errorf("GRN %s does not reference PO %s", grnID, poID)
	}
	// Stage 62: a priced GRN is billed at its own invoice rates (ex-GST, the
	// GST at each line's rate), across every PO it received against - the
	// vendor's bill then matches its GRN instead of holding on a price the
	// GRN already recorded and settled with a debit/credit note.
	if priced := readPricedGRNBilling(tx, schema, grnID, grnData); priced != nil {
		priced.POData = poData
		priced.POGross = poGross
		return *priced, nil
	}
	receivedStr, _ := grnData["received_items"].(string)
	var receivedItems []grnItemLine
	rateDataMissing := len(rateBySku) == 0
	acceptedNet := 0.0
	if receivedStr != "" {
		// 24.18: a malformed receivedStr leaves the expected bill at 0, which
		// holds the invoice rather than matching it - fails closed, logged.
		if err := json.Unmarshal([]byte(receivedStr), &receivedItems); err != nil {
			log.Printf("[VENDOR-INVOICE] corrupt GRN received_items for %s: %v", grnID, err)
		}
		for _, line := range receivedItems {
			rate, ok := rateBySku[line.Sku]
			if !ok {
				rateDataMissing = true
				continue
			}
			qty := line.Qty
			if line.AcceptedQty != nil {
				qty = *line.AcceptedQty
			}
			acceptedNet += rate * float64(qty)
		}
		// Stage 57.15: accepted stock already sent back on a posted Purchase
		// Return is not billable - the vendor's net invoice should match, and
		// one still billing the returned units should hold.
		returned, rerr := postedPurchaseReturnAcceptedQty(tx, schema, grnID)
		if rerr != nil {
			return b, rerr
		}
		for sku, qty := range returned {
			if rate, ok := rateBySku[sku]; ok {
				acceptedNet -= rate * qty
			}
		}
		if acceptedNet < 0 {
			acceptedNet = 0
		}
	}
	b.POData, b.TaxRatio, b.POGross, b.AcceptedNet = poData, taxRatio, poGross, acceptedNet
	b.RateBySku, b.RateDataMissing = rateBySku, rateDataMissing
	return b, nil
}
