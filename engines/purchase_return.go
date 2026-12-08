package engines

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 57.15 (user decision 2026-10-06): Purchase Return / return to vendor.
//
// A PurchaseReturn is raised against the GRN the goods arrived on, never on
// its own. What can go back is what that GRN received, per SKU, lot and stock
// bucket, less what other returns against it already hold:
//
//   - Accepted: the qty QC accepted, which went into available stock and was
//     costed into 1200 Inventory / 2100 GRN Suspense at the PO's ex-GST rate
//     (recordGRNReceiptCostingPartTx). Returning it takes it out of available and
//     is what the vendor owes us for.
//   - Rejected / Damaged: the qty QC set aside into qc_hold / damaged. It was
//     never costed or booked as owed, so returning it moves stock only.
//
// A GRN whose stock never posted (status Cancelled, which is what the GRN
// create hook sets when posting fails) cannot be returned against.
//
// Posting moves the stock out, books Dr 5150 / Cr 1200 for the accepted
// value, and raises a DebitNote for that value and posts it through the
// existing PostDebitNote (Dr 2100 / Cr 5150). Net effect: Dr 2100 / Cr 1200 -
// what we owe the vendor and what we hold both drop by the returned value,
// the exact reverse of the GRN's own booking. If the tenant has an approval
// rule for PurchaseReturn, posting needs the approval engine's Approved.

const (
	PurchaseReturnBucketAccepted = "Accepted"
	PurchaseReturnBucketRejected = "Rejected"
	PurchaseReturnBucketDamaged  = "Damaged"
)

// PurchaseReturnLine is one line of PurchaseReturn.return_items.
type PurchaseReturnLine struct {
	SKU         string  `json:"sku"`
	BatchNo     string  `json:"batch_no,omitempty"`
	StockBucket string  `json:"stock_bucket"`
	Qty         float64 `json:"qty"`
	UnitCost    float64 `json:"unit_cost"`
	LineValue   float64 `json:"line_value"`
}

// PurchaseReturnableLine is what one SKU/lot/bucket of a GRN can still return.
type PurchaseReturnableLine struct {
	SKU         string  `json:"sku"`
	BatchNo     string  `json:"batch_no,omitempty"`
	StockBucket string  `json:"stock_bucket"`
	Received    float64 `json:"received"`
	Returned    float64 `json:"returned"`
	OnOpen      float64 `json:"on_open_returns"`
	Returnable  float64 `json:"returnable"`
	UnitCost    float64 `json:"unit_cost"`
}

// PurchaseReturnable is a GRN's return context.
type PurchaseReturnable struct {
	GRNID    string                   `json:"grn_id"`
	POID     string                   `json:"po_id"`
	VendorID string                   `json:"vendor_id"`
	Location string                   `json:"location"`
	Lines    []PurchaseReturnableLine `json:"lines"`
	// Days since the receipt, and procurement.purchase_return_window_days
	// (0 = no limit) - accepted stock only; rejected / damaged always go back.
	AgeDays    int `json:"age_days"`
	WindowDays int `json:"window_days,omitempty"`
	// 49.5.5b.5: the GST rate each SKU was received at, from the GRN's lines,
	// for the return's Stock Ledger lines. Absent where the GRN gave none.
	taxRates map[string]float64
}

type purchaseReturnKey struct{ sku, batch, bucket string }

// queryRower is satisfied by both *sql.DB and *sql.Tx, so the same readers
// serve the save-time check and the locked re-check inside PostPurchaseReturn.
type queryRower interface {
	QueryRow(query string, args ...interface{}) *sql.Row
	Query(query string, args ...interface{}) (*sql.Rows, error)
}

func normalizePurchaseReturnBucket(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "accepted", "available":
		return PurchaseReturnBucketAccepted, true
	case "rejected", "qc-hold", "qc hold":
		return PurchaseReturnBucketRejected, true
	case "damaged":
		return PurchaseReturnBucketDamaged, true
	}
	return "", false
}

// GetPurchaseReturnable lists what grnID can still return. excludeReturnID is
// the return being edited/posted, so its own lines do not count against it.
func GetPurchaseReturnable(tenantID, grnID, excludeReturnID string) (*PurchaseReturnable, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	return purchaseReturnable(db.DB, tenantID, schema, grnID, excludeReturnID, false)
}

func purchaseReturnable(q queryRower, tenantID, schema, grnID, excludeReturnID string, lock bool) (*PurchaseReturnable, error) {
	grnID = strings.TrimSpace(grnID)
	if grnID == "" {
		return nil, &ValidationError{Code: "PURCHA-0118", SubFor: "Goods Receipt (GRN)", Message: "a purchase return must be raised against a goods receipt (GRN)"}
	}
	lockClause := ""
	if lock {
		// Serializes two returns posting against the same GRN, so the
		// re-check below cannot be passed by both at once.
		lockClause = " FOR UPDATE"
	}
	var dataStr, status string
	var ageDays int
	err := q.QueryRow(fmt.Sprintf(
		`SELECT data, status, public.erp_today() - public.erp_local_date(created_at) FROM %s.documents WHERE doctype = 'GRN' AND id = $1 AND deleted_at IS NULL`+lockClause, schema),
		grnID).Scan(&dataStr, &status, &ageDays)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &ValidationError{Code: "PURCHA-0118", SubFor: "Goods Receipt (GRN)", Message: fmt.Sprintf("goods receipt %s does not exist", grnID)}
	}
	if err != nil {
		return nil, err
	}
	var grn map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &grn); err != nil {
		return nil, fmt.Errorf("GRN %s has corrupt data: %v", grnID, err)
	}
	if status == "Cancelled" {
		return nil, &ValidationError{Code: "PURCHA-0118", SubFor: "Goods Receipt (GRN)", Message: fmt.Sprintf(
			"goods receipt %s is cancelled - its stock was never posted, so there is nothing to return against it", grnID)}
	}

	out := &PurchaseReturnable{GRNID: grnID, POID: strField(grn, "po_id"), VendorID: strField(grn, "vendor"), Location: strField(grn, "location"),
		AgeDays: ageDays, WindowDays: GetSettingInt(tenantID, "procurement.purchase_return_window_days")}
	if out.VendorID == "" && out.POID != "" {
		if po, _, poErr := fetchDocData(tenantID, "PurchaseOrder", out.POID); poErr == nil {
			out.VendorID = strField(po, "vendor")
		}
	}

	var received []grnReceivedLine
	if s, _ := grn["received_items"].(string); s != "" {
		if err := json.Unmarshal([]byte(s), &received); err != nil {
			return nil, fmt.Errorf("GRN %s has malformed received_items: %v", grnID, err)
		}
		out.taxRates = grnLineTaxRates(s)
	}
	got := map[purchaseReturnKey]float64{}
	var order []purchaseReturnKey
	add := func(sku, batch, bucket string, qty float64) {
		if qty <= 0 || sku == "" {
			return
		}
		k := purchaseReturnKey{sku, strings.TrimSpace(batch), bucket}
		if _, seen := got[k]; !seen {
			order = append(order, k)
		}
		got[k] += qty
	}
	for _, l := range received {
		add(l.Sku, l.BatchNo, PurchaseReturnBucketAccepted, l.derivedAcceptedQty())
		if l.RejectedQty != nil {
			add(l.Sku, l.BatchNo, PurchaseReturnBucketRejected, *l.RejectedQty)
		}
		if l.DamagedQty != nil {
			add(l.Sku, l.BatchNo, PurchaseReturnBucketDamaged, *l.DamagedQty)
		}
	}

	posted, open, err := purchaseReturnedQuantities(q, schema, grnID, excludeReturnID)
	if err != nil {
		return nil, err
	}
	costs := map[string]float64{}
	for _, k := range order {
		line := PurchaseReturnableLine{SKU: k.sku, BatchNo: k.batch, StockBucket: k.bucket,
			Received: got[k], Returned: posted[k], OnOpen: open[k]}
		line.Returnable = math.Max(0, line.Received-line.Returned-line.OnOpen)
		if k.bucket == PurchaseReturnBucketAccepted {
			if c, ok := costs[k.sku]; ok {
				line.UnitCost = c
			} else if paise, ok := resolvePOBaseUnitCostPaise(tenantID, out.POID, k.sku); ok {
				costs[k.sku] = PaiseToRupees(paise)
				line.UnitCost = costs[k.sku]
			}
		}
		out.Lines = append(out.Lines, line)
	}
	return out, nil
}

// purchaseReturnedQuantities sums the lines of every other return against
// grnID: posted ones (stock already gone) and open ones (Draft, awaiting or
// granted approval - not yet gone, but already claimed).
func purchaseReturnedQuantities(q queryRower, schema, grnID, excludeReturnID string) (posted, open map[purchaseReturnKey]float64, err error) {
	posted, open = map[purchaseReturnKey]float64{}, map[purchaseReturnKey]float64{}
	rows, err := q.Query(fmt.Sprintf(`
		SELECT status, COALESCE(data->>'return_items', '') FROM %s.documents
		WHERE doctype = 'PurchaseReturn' AND data->>'grn_id' = $1 AND id <> $2
		  AND deleted_at IS NULL AND status NOT IN ('Cancelled', 'Rejected')`, schema), grnID, excludeReturnID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status, itemsStr string
		if err := rows.Scan(&status, &itemsStr); err != nil {
			return nil, nil, err
		}
		var lines []PurchaseReturnLine
		if itemsStr == "" || json.Unmarshal([]byte(itemsStr), &lines) != nil {
			continue
		}
		target := open
		if status == "Posted" {
			target = posted
		}
		for _, l := range lines {
			bucket, ok := normalizePurchaseReturnBucket(l.StockBucket)
			if !ok {
				continue
			}
			target[purchaseReturnKey{l.SKU, strings.TrimSpace(l.BatchNo), bucket}] += l.Qty
		}
	}
	return posted, open, rows.Err()
}

// parsePurchaseReturnLines reads return_items, which the form sends as a JSON
// string (JSONTable) and an API caller may send as an array.
func parsePurchaseReturnLines(raw interface{}) ([]PurchaseReturnLine, error) {
	var b []byte
	switch v := raw.(type) {
	case nil:
		return nil, nil
	case string:
		if strings.TrimSpace(v) == "" {
			return nil, nil
		}
		b = []byte(v)
	default:
		var err error
		if b, err = json.Marshal(v); err != nil {
			return nil, err
		}
	}
	// qty arrives as a number from the API and as a string from the form's
	// line editor, so read it loosely and convert.
	var rows []map[string]interface{}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, fmt.Errorf("return lines must be a JSON array of line items")
	}
	lines := make([]PurchaseReturnLine, 0, len(rows))
	for _, r := range rows {
		lines = append(lines, PurchaseReturnLine{
			SKU: strings.TrimSpace(strField(r, "sku")), BatchNo: strings.TrimSpace(strField(r, "batch_no")),
			StockBucket: strField(r, "stock_bucket"), Qty: numFromInterface(r["qty"]),
		})
	}
	return lines, nil
}

// resolvePurchaseReturnLines checks lines against what the GRN can still
// return and prices them. The returned lines are normalized (bucket spelled
// out, lot filled in when the GRN has exactly one for that SKU and bucket,
// unit cost and line value set) and are what gets stored.
func resolvePurchaseReturnLines(ctx *PurchaseReturnable, lines []PurchaseReturnLine) ([]PurchaseReturnLine, float64, error) {
	if len(lines) == 0 {
		return nil, 0, &ValidationError{Code: "GLOBAL-0001", SubFor: "Return Lines", Message: "add at least one line to return"}
	}
	avail := map[purchaseReturnKey]PurchaseReturnableLine{}
	lotsBySKUBucket := map[[2]string][]string{}
	for _, l := range ctx.Lines {
		k := purchaseReturnKey{l.SKU, l.BatchNo, l.StockBucket}
		avail[k] = l
		sb := [2]string{l.SKU, l.StockBucket}
		lotsBySKUBucket[sb] = append(lotsBySKUBucket[sb], l.BatchNo)
	}

	asked := map[purchaseReturnKey]float64{}
	out := make([]PurchaseReturnLine, 0, len(lines))
	var total float64
	for i, l := range lines {
		bucket, ok := normalizePurchaseReturnBucket(l.StockBucket)
		if !ok {
			return nil, 0, &ValidationError{Code: "GLOBAL-0002", SubFor: "Return Lines", Message: fmt.Sprintf(
				"line %d: stock must be Accepted, Rejected or Damaged, not %q", i+1, l.StockBucket)}
		}
		l.StockBucket = bucket
		if bucket == PurchaseReturnBucketAccepted && ctx.WindowDays > 0 && ctx.AgeDays > ctx.WindowDays {
			return nil, 0, &ValidationError{Code: "PURCHA-0620", SubFor: "Return Lines", Message: fmt.Sprintf(
				"line %d: accepted goods on %s can be returned for %d days after receipt - it was received %d days ago", i+1, ctx.GRNID, ctx.WindowDays, ctx.AgeDays)}
		}
		if l.SKU == "" {
			return nil, 0, &ValidationError{Code: "GLOBAL-0001", SubFor: "Return Lines", Message: fmt.Sprintf("line %d is missing its SKU", i+1)}
		}
		if l.Qty <= 0 {
			return nil, 0, &ValidationError{Code: "GLOBAL-0002", SubFor: "Return Lines", Message: fmt.Sprintf("line %d: quantity must be more than zero", i+1)}
		}
		lots := lotsBySKUBucket[[2]string{l.SKU, bucket}]
		if len(lots) == 0 {
			return nil, 0, &ValidationError{Code: "PURCHA-0117", SubFor: "Return Lines", Message: fmt.Sprintf(
				"line %d: goods receipt %s received no %s stock of %s", i+1, ctx.GRNID, strings.ToLower(bucket), l.SKU)}
		}
		if l.BatchNo == "" && len(lots) == 1 {
			l.BatchNo = lots[0]
		}
		k := purchaseReturnKey{l.SKU, l.BatchNo, bucket}
		a, ok := avail[k]
		if !ok {
			if l.BatchNo == "" {
				return nil, 0, &ValidationError{Code: "GLOBAL-0001", SubFor: "Return Lines", Message: fmt.Sprintf(
					"line %d: %s arrived on more than one lot on %s - say which lot (%s)", i+1, l.SKU, ctx.GRNID, strings.Join(lots, ", "))}
			}
			return nil, 0, &ValidationError{Code: "PURCHA-0117", SubFor: "Return Lines", Message: fmt.Sprintf(
				"line %d: lot %s of %s was not received as %s on %s", i+1, l.BatchNo, l.SKU, strings.ToLower(bucket), ctx.GRNID)}
		}
		asked[k] += l.Qty
		if a.Returnable <= 0 {
			return nil, 0, &ValidationError{Code: "PURCHA-0119", SubFor: "Return Lines", Message: fmt.Sprintf(
				"line %d: all %v of %s%s (%s) on %s is already on a purchase return", i+1, a.Received, l.SKU, lotSuffix(l.BatchNo), strings.ToLower(bucket), ctx.GRNID)}
		}
		if asked[k] > a.Returnable+1e-9 {
			return nil, 0, &ValidationError{Code: "PURCHA-0117", SubFor: "Return Lines", Message: fmt.Sprintf(
				"line %d: only %v of %s%s (%s) can still be returned on %s - received %v, already returned %v, on other open returns %v",
				i+1, a.Returnable, l.SKU, lotSuffix(l.BatchNo), strings.ToLower(bucket), ctx.GRNID, a.Received, a.Returned, a.OnOpen)}
		}
		if bucket == PurchaseReturnBucketAccepted {
			l.UnitCost = a.UnitCost
			l.LineValue = round2(a.UnitCost * l.Qty)
		} else {
			l.UnitCost, l.LineValue = 0, 0
		}
		total += l.LineValue
		out = append(out, l)
	}
	return out, round2(total), nil
}

func lotSuffix(batch string) string {
	if batch == "" {
		return ""
	}
	return " lot " + batch
}

// validatePurchaseReturnRules runs at ValidateTransactionalRules, the generic
// doc API's choke point, on every create and edit.
func validatePurchaseReturnRules(tenantID, docID, priorStatus string, priorData, payload map[string]interface{}) error {
	if priorData != nil && priorStatus == "Posted" {
		return &ValidationError{Code: "GLOBAL-0019", Message: "a posted purchase return cannot be changed - its stock and debit note are already booked"}
	}
	status := strings.TrimSpace(strField(payload, "status"))
	if status == "" {
		status = "Draft"
		if priorStatus != "" {
			status = priorStatus
		}
		payload["status"] = status
	}
	// Posted is reached only through PostPurchaseReturn, which moves the
	// stock; the approval states only through the approval engine.
	if status != priorStatus && status != "Draft" && status != "Cancelled" {
		return &ValidationError{Code: "GLOBAL-0019", Message: fmt.Sprintf(
			"a purchase return cannot be set to %s here - use Post (or Submit for approval) on the Purchase Return screen", status)}
	}
	if status == "Cancelled" {
		return nil
	}
	// Stage 74.1.1: the reason code beside the typed reason.
	code, text, err := ReasonForException(tenantID, ReasonPurchaseReturn, strField(payload, "reason_code"), strField(payload, "reason"))
	if err != nil {
		return err
	}
	payload["reason"] = text
	if code != "" {
		payload["reason_code"] = code
	}
	// 74.1.1: the code's severity as it is now; High sends the return for
	// approval before it can post (PostPurchaseReturn).
	if sev := reasonSeverityOf(tenantID, code, ReasonPurchaseReturn); sev != "" {
		payload["reason_severity"] = sev
	} else {
		delete(payload, "reason_severity")
	}
	if strings.TrimSpace(strField(payload, "reason")) == "" {
		return &ValidationError{Code: "PURCHA-0116", SubFor: "Reason for Return", Message: "a reason for returning the goods to the vendor is required"}
	}

	ctx, err := GetPurchaseReturnable(tenantID, strField(payload, "grn_id"), docID)
	if err != nil {
		return err
	}
	lines, err := parsePurchaseReturnLines(payload["return_items"])
	if err != nil {
		return &ValidationError{Code: "GLOBAL-0002", SubFor: "Return Lines", Message: err.Error()}
	}
	resolved, total, err := resolvePurchaseReturnLines(ctx, lines)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(resolved)
	if err != nil {
		return err
	}
	payload["return_items"] = string(encoded)
	payload["total_amount"] = total
	payload["vendor_id"] = ctx.VendorID
	payload["po_id"] = ctx.POID
	payload["location"] = ctx.Location
	return nil
}

// PurchaseReturnPostResult is what PostPurchaseReturn did.
type PurchaseReturnPostResult struct {
	ReturnID         string  `json:"id"`
	ReturnValue      float64 `json:"return_value"`
	GSTReversed      float64 `json:"gst_reversed,omitempty"`
	DebitNoteID      string  `json:"debit_note_id,omitempty"`
	DebitNotePosted  bool    `json:"debit_note_posted"`
	DebitNoteWarning string  `json:"debit_note_warning,omitempty"`
	// PendingApproval (74.1.1): a High-severity reason held the return; nothing posted.
	PendingApproval bool `json:"pending_approval,omitempty"`
}

// PostPurchaseReturn moves a return's stock out, books its value, and raises
// and posts its debit note. Stock, the 1200 credit, the debit note document
// and the return's own Posted status commit together; the debit note's GL
// posting runs straight after through the unchanged PostDebitNote, and if
// that alone fails the return stays posted and says so (PURCHA-0120) rather
// than undoing stock that has been handed back to the vendor.
func PostPurchaseReturn(tenantID, returnID, userID, storeCode string) (*PurchaseReturnPostResult, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	gated, err := IsApprovalGated(tenantID, "PurchaseReturn")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(storeCode) == "" {
		storeCode = "HQ"
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return nil, err
	}

	var dataStr, status string
	err = tx.QueryRow(fmt.Sprintf(
		`SELECT data, status FROM %s.documents WHERE doctype = 'PurchaseReturn' AND id = $1 AND deleted_at IS NULL FOR UPDATE`, schema),
		returnID).Scan(&dataStr, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &ValidationError{Code: "GLOBAL-0002", Message: fmt.Sprintf("purchase return %s does not exist", returnID)}
	}
	if err != nil {
		return nil, err
	}
	switch {
	case status == "Posted":
		return nil, &ValidationError{Code: "PURCHA-0119", Message: fmt.Sprintf("purchase return %s is already posted", returnID)}
	case gated && status != "Approved":
		return nil, &ValidationError{Code: "GLOBAL-0019", Message: fmt.Sprintf(
			"purchase return %s needs approval before it can be posted (status: %s) - submit it for approval first", returnID, status)}
	case !gated && status != "Draft" && status != "Approved":
		return nil, &ValidationError{Code: "GLOBAL-0019", Message: fmt.Sprintf("purchase return %s cannot be posted from status %s", returnID, status)}
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return nil, err
	}
	if strings.TrimSpace(strField(data, "reason")) == "" {
		return nil, &ValidationError{Code: "PURCHA-0116", Message: "a reason for returning the goods to the vendor is required"}
	}
	// Stage 74.1.1: a High-severity reason code sends a Draft return for
	// approval instead of posting; once Approved it posts as any return does.
	if status == "Draft" && !gated && strField(data, "reason_severity") == ReasonSeverityHigh {
		tx.Rollback() // release the row lock; the submit takes its own
		if err := SubmitForApproval(tenantID, "PurchaseReturn", returnID, userID, ""); err != nil {
			return nil, err
		}
		return &PurchaseReturnPostResult{ReturnID: returnID, PendingApproval: true}, nil
	}

	// Re-check against the GRN under its row lock: another return may have
	// posted since this one was saved.
	ctx, err := purchaseReturnable(tx, tenantID, schema, strField(data, "grn_id"), returnID, true)
	if err != nil {
		return nil, err
	}
	stored, err := parsePurchaseReturnLines(data["return_items"])
	if err != nil {
		return nil, err
	}
	lines, total, err := resolvePurchaseReturnLines(ctx, stored)
	if err != nil {
		return nil, err
	}
	// Stage 94: a GRN received in steps left its rejected and damaged units
	// off what we pay - its invoice-vs-GRN debit note already claimed them -
	// so sending them back moves the stock but raises no second note.
	valued := lines
	if stepGRNSettlesSetAside(tenantID, ctx.GRNID) {
		valued, total = nil, 0
		for _, l := range lines {
			if l.StockBucket == PurchaseReturnBucketAccepted {
				valued = append(valued, l)
				total += l.LineValue
			}
		}
		total = round2(total)
	}
	// Stage 148.16: units of a memo receipt are the vendor's: no debit note, no cost.
	if memo, err := memoReturnTx(tx, schema, ctx.GRNID, lines); err != nil {
		return nil, err
	} else if memo {
		valued, total = nil, 0
	}
	if ctx.Location == "" {
		return nil, &ValidationError{Code: "PURCHA-0118", Message: fmt.Sprintf("goods receipt %s has no receiving location to return stock from", ctx.GRNID)}
	}

	// Stock out. Accepted stock leaves available through the same floor-
	// checked posting every outbound movement uses; set-aside stock leaves
	// its own bucket, refused if that bucket no longer holds it.
	var accepted []interface{}
	var ledger []StockLedgerEntry
	for _, l := range lines {
		qty := int(math.Round(l.Qty))
		switch l.StockBucket {
		case PurchaseReturnBucketAccepted:
			line := map[string]interface{}{"sku": l.SKU, "qty": float64(-qty)}
			if l.BatchNo != "" {
				line["batch_no"] = l.BatchNo
			}
			ctx.markLedgerRates(line, l) // 49.5.5b.5
			accepted = append(accepted, line)
		default:
			column, from := "qc_hold", "QC-Hold"
			if l.StockBucket == PurchaseReturnBucketDamaged {
				column, from = "damaged", "Damaged"
			}
			res, err := tx.Exec(fmt.Sprintf(`
				UPDATE %s.inventory_availability SET on_hand = on_hand - $3, %s = %s - $3, updated_at = CURRENT_TIMESTAMP
				WHERE sku = $1 AND location_code = $2 AND %s >= $3`, schema, column, column, column),
				l.SKU, ctx.Location, qty)
			if err != nil {
				return nil, err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return nil, &ValidationError{Code: "PURCHA-0117", Message: fmt.Sprintf(
					"%s at %s no longer holds %d %s unit(s) to return", l.SKU, ctx.Location, qty, strings.ToLower(l.StockBucket))}
			}
			ledger = append(ledger, StockLedgerEntry{
				ItemID: l.SKU, WarehouseID: ctx.Location, Qty: float64(-qty), VoucherType: "PurchaseReturn", VoucherID: returnID,
				FromStatus: from, UserID: userID, BatchNo: l.BatchNo,
				IdempotencyKey:    fmt.Sprintf("PurchaseReturn:%s:%s:%s:%s:%s", returnID, ctx.Location, l.SKU, l.StockBucket, l.BatchNo),
				stockLineSnapshot: ctx.ledgerSnapshot(l), // 49.5.5b.5
			})
		}
	}
	var postedLines []PostedStockLine
	if len(accepted) > 0 {
		// Stage 106.4: accepted stock leaves the chosen "From" location first.
		if err = drawFromDefaultFromTx(tx, schema, "Purchase Return", ctx.Location, accepted, docStockField(tx, schema, returnID, "stock_from")); err != nil {
			return nil, err
		}
		if _, postedLines, err = PostInventoryLedgerWithVoucherTx(tx, schema, ctx.Location, accepted, false); err != nil {
			return nil, err
		}
	}

	// Stage 148.8: the receipt's charges on these units come back pro rata.
	chargeBack, vendorBack, vendorBackGST, err := reverseReceiptChargesTx(tx, tenantID, schema, returnID, ctx.GRNID, lines)
	if err != nil {
		return nil, err
	}
	noteAmount := round2(total + PaiseToRupees(vendorBack))

	valuePaise := RupeesToPaise(total)
	if valuePaise == 0 && vendorBack > 0 {
		if err := PostDoubleEntryTx(tx, tenantID, schema, "PurchaseReturn", returnID,
			map[string]int64{"2100": vendorBack}, map[string]int64{"5150": vendorBack},
			"", fmt.Sprintf("PurchaseReturn:%s:CHARGE_BACK", returnID)); err != nil {
			return nil, fmt.Errorf("GL posting failed, return not posted: %v", err)
		}
	}
	var dnID string
	var itcReversed float64
	if valuePaise > 0 {
		// GenerateSequence commits on its own connection, like every generated
		// number: a rolled-back post leaves a gap in the DN series, never a
		// duplicate. Only drawn when there is a value to raise a note for.
		// Stage 76.8: the note is numbered at the return's own store.
		if dnID, err = GenerateSequence(tenantID, "DN", numberingStore(tenantID, storeCode, ctx.Location), documentFinancialYear(time.Now())); err != nil {
			return nil, fmt.Errorf("could not number the debit note: %w", err)
		}
		if err := PostDoubleEntryTx(tx, tenantID, schema, "PurchaseReturn", returnID,
			map[string]int64{"5150": valuePaise}, map[string]int64{"1200": valuePaise},
			"", fmt.Sprintf("PurchaseReturn:%s:STOCK_OUT", returnID)); err != nil {
			return nil, fmt.Errorf("GL posting failed, return not posted: %v", err)
		}
		// 340.20: goods returned before the bill leave GRNI (Dr 2120 / Cr 2100),
		// so the debit note that follows leaves 2100 square.
		if _, err := grniReclassTx(tx, tenantID, schema, ctx.GRNID, valuePaise, fmt.Sprintf("PurchaseReturn:%s:GRNI", returnID)); err != nil {
			return nil, fmt.Errorf("GL posting failed, return not posted: %v", err)
		}
		// Input GST already claimed on these goods is reversed in the same
		// transaction (follow-up to 57.15; model approved 2026-10-10).
		itcPaise, err := purchaseReturnITCReversal(tx, tenantID, schema, ctx.POID, ctx.GRNID, valued)
		if err != nil {
			return nil, err
		}
		if vendorBackGST > 0 {
			claimed, err := billedChargeGSTPaiseQ(tx, schema, ctx.GRNID)
			if err != nil {
				return nil, err
			}
			itcPaise += minPaise(vendorBackGST, claimed)
		}
		if itcPaise > 0 {
			if err := PostDoubleEntryTx(tx, tenantID, schema, "PurchaseReturn", returnID,
				map[string]int64{"2100": itcPaise}, map[string]int64{"1500": itcPaise},
				"", fmt.Sprintf("PurchaseReturn:%s:ITC_REVERSAL", returnID)); err != nil {
				return nil, fmt.Errorf("GL posting failed, return not posted: %v", err)
			}
			itcReversed = PaiseToRupees(itcPaise)
			data["gst_reversed"] = itcReversed
		}
		dn := map[string]interface{}{
			"code": dnID, "note_number": dnID, "vendor_id": ctx.VendorID, "reference_po": ctx.POID,
			"amount": noteAmount, "reason": fmt.Sprintf("Purchase return %s (GRN %s): %s", returnID, ctx.GRNID, strField(data, "reason")),
			"status": "Draft", "source_doctype": "PurchaseReturn", "source_doc_id": returnID,
		}
		if itcReversed > 0 {
			// The note's GL stays at taxable value (Dr 2100 / Cr 5150); these
			// two fields are what the vendor-facing note shows they refund.
			dn["gst_amount"] = itcReversed
			dn["total_with_gst"] = round2(noteAmount + itcReversed)
			// The notes list shows Amount and Reason, so the refund the vendor
			// owes including GST is stated where it is read.
			dn["reason"] = fmt.Sprintf("%s | GST %.2f reversed; total with GST %.2f", dn["reason"], itcReversed, round2(noteAmount+itcReversed))
		}
		dnBytes, err := json.Marshal(dn)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(fmt.Sprintf(
			`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'DebitNote', $2, 'Draft', $3)`, schema),
			dnID, dnBytes, userID); err != nil {
			return nil, fmt.Errorf("could not raise the debit note: %v", err)
		}
		data["debit_note_id"] = dnID
	}

	encoded, err := json.Marshal(lines)
	if err != nil {
		return nil, err
	}
	data["return_items"] = string(encoded)
	data["total_amount"] = total
	data["status"] = "Posted"
	data["posted_by"] = userID
	data["posted_at"] = time.Now().UTC().Format(time.RFC3339)
	updated, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = 'Posted', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'PurchaseReturn' AND id = $2`, schema),
		updated, returnID); err != nil {
		return nil, err
	}
	// Stage 132.20 (user decision 2026-10-26): the ledger lines and the item
	// cost taken back commit with the return - they were written after it,
	// best-effort, and a failure left the Stock Ledger and the cost short.
	if err := writeStockLedgerLinesInTx(tx, schema, ctx.Location, "PurchaseReturn", returnID, userID, postedLines); err != nil {
		return nil, err
	}
	for _, e := range ledger {
		if err := insertStockLedgerEntry(tx, schema, e); err != nil {
			return nil, fmt.Errorf("stock ledger for %s: %w", e.ItemID, err)
		}
	}
	for _, l := range lines {
		if l.StockBucket == PurchaseReturnBucketAccepted {
			value := RupeesToPaise(l.LineValue) + chargeBack[l.SKU]
			delete(chargeBack, l.SKU)
			if value <= 0 {
				continue
			}
			if err := takeOutOfCostTx(tx, schema, l.SKU, l.Qty, value); err != nil {
				return nil, fmt.Errorf("item cost for %s: %w", l.SKU, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	result := &PurchaseReturnPostResult{ReturnID: returnID, ReturnValue: total, GSTReversed: itcReversed}
	if valuePaise > 0 {
		result.DebitNoteID = dnID
		if _, derr := PostDebitNote(tenantID, dnID, userID); derr != nil {
			result.DebitNoteWarning = fmt.Sprintf("PURCHA-0120: debit note %s was raised but could not be posted (%v) - post it from Debit / Credit Notes", dnID, derr)
			LogSystemError(tenantID, "", "ERROR", "PostPurchaseReturn", result.DebitNoteWarning, "")
		} else {
			result.DebitNotePosted = true
		}
	}
	LogAuditEvent(tenantID, userID, "POST_PURCHASE_RETURN", "SUCCESS", fmt.Sprintf(
		"Posted purchase return %s against GRN %s value=%.2f debit_note=%s", returnID, ctx.GRNID, total, result.DebitNoteID))
	return result, nil
}

// purchaseReturnITCReversal is how much input GST (1500) a purchase return
// must give back, in paise.
//
// Input credit is claimed when a vendor invoice is paid (inputGSTDebits), on
// the GST share the invoice recorded. Goods returned BEFORE they were billed
// were never claimed - MatchVendorInvoice already nets posted returns out of
// what the vendor may bill - so nothing is reversed. Goods returned AFTER
// billing show up as the GRN's standing invoices exceeding what it is still
// owed once this return leaves: that excess, capped at the returned goods'
// tax-inclusive value, carries the GST to reverse, at the billed invoices'
// own GST share. An invoice billed but not yet paid is reversed now too; its
// later payment claims the full credit and the two net to the right figure.
//
// Not reversed: set-aside (rejected/damaged) stock, which was never billable,
// and a GRN billed in foreign currency, whose import IGST was paid at customs
// rather than claimed through inputGSTDebits.
func purchaseReturnITCReversal(tx queryRower, tenantID, schema, poID, grnID string, lines []PurchaseReturnLine) (int64, error) {
	billing, err := readGRNBilling(tx, schema, poID, grnID)
	if err != nil {
		return 0, err
	}
	returnedNet := 0.0
	for _, l := range lines {
		if l.StockBucket != PurchaseReturnBucketAccepted {
			continue
		}
		if rate, ok := billing.RateBySku[l.SKU]; ok {
			returnedNet += rate * l.Qty
		} else {
			returnedNet += l.LineValue
		}
	}
	if returnedNet <= 0 {
		return 0, nil
	}

	rows, err := tx.Query(fmt.Sprintf(`
		SELECT data FROM %s.documents
		WHERE doctype = 'VendorInvoice' AND deleted_at IS NULL
		  AND status IN (%s) AND data->>'grn_id' = $1`, schema, billableVendorInvoiceStatuses), grnID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var billed, billedGST float64
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return 0, err
		}
		var inv map[string]interface{}
		if err := json.Unmarshal([]byte(raw), &inv); err != nil {
			return 0, err
		}
		if documentFXPosition(tenantID, inv, "invoice_amount").Foreign {
			return 0, nil
		}
		// Stage 148.8: the GST on a charge goes back with the charge, not the goods.
		amount, gst := numFromInterface(inv["invoice_amount"])-numFromInterface(inv["charge_gross"]), numFromInterface(inv["gst_amount"])-numFromInterface(inv["charge_gst"])
		billed += amount
		if gst > 0 && gst < amount {
			billedGST += gst
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if billed <= 0 || billedGST <= 0 {
		return 0, nil
	}

	stillOwedNet := billing.AcceptedNet - returnedNet
	if stillOwedNet < 0 {
		stillOwedNet = 0
	}
	excess := billed - stillOwedNet*billing.TaxRatio
	if excess <= 0 {
		return 0, nil
	}
	reversibleGross := math.Min(excess, returnedNet*billing.TaxRatio)
	return RupeesToPaise(reversibleGross * billedGST / billed), nil
}

// GetPurchaseReturn reads one return, for the post handler's scope check.
func GetPurchaseReturn(tenantID, returnID string) (map[string]interface{}, error) {
	data, _, err := fetchDocData(tenantID, "PurchaseReturn", returnID)
	return data, err
}

// postedPurchaseReturnAcceptedQty is the accepted qty per SKU that posted
// returns have taken back off grnID - what the vendor can no longer bill for
// (MatchVendorInvoice).
func postedPurchaseReturnAcceptedQty(q queryRower, schema, grnID string) (map[string]float64, error) {
	posted, _, err := purchaseReturnedQuantities(q, schema, grnID, "")
	if err != nil {
		return nil, err
	}
	out := map[string]float64{}
	for k, qty := range posted {
		if k.bucket == PurchaseReturnBucketAccepted {
			out[k.sku] += qty
		}
	}
	return out, nil
}
