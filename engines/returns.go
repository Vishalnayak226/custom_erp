package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 26.12.5 (Returns/RTO/QC/Refund): a request/approval-gated workflow
// distinct from the pre-existing ProcessReturnAnywhere (engines/fulfillment.go,
// deliberately left untouched) - that stays the POS in-store walk-in-return
// path (a customer with the item and receipt in hand, instant receive+
// restock+refund is the right shape there). This file is the OMS/e-commerce
// path: a customer-initiated return request OR a courier RTO
// (request_type distinguishes them) goes through Requested -> Approved ->
// Received -> QC Complete, with QC assigning a disposition per line that
// drives which Stage 26.12.6 inventory bucket the qty lands in, and a
// refund computed from the *original order line's* price (never the
// return-time input) that only becomes a GL post once its own RefundRequest
// is separately approved and processed - the checklist's own "distinct from
// the immediate GL post" requirement.

// ReturnItemInput is one requested return line - qty is the caller's ask;
// original_unit_price/original_cost_price are always re-resolved from the
// origin document (POSCart for a Customer Return, SalesOrderLine for an
// RTO), never trusted from the caller, per the design note (§12 of
// docs/specs/oms_master_blueprint_reference.md): "compute refund amount
// from the original order line's price, not the return-time price".
type ReturnItemInput struct {
	SKU string
	Qty int
	// Stage 148.1: the one sold piece this line brings back, when it names it.
	SerialNo string
}

// returnItemRecord is the persisted shape of one ReturnRequest line -
// Disposition starts blank and is filled in by ApplyReturnQC.
type returnItemRecord struct {
	SKU               string  `json:"sku"`
	Qty               int     `json:"qty"`
	OriginalUnitPrice float64 `json:"original_unit_price"`
	OriginalCostPrice float64 `json:"original_cost_price"`
	Disposition       string  `json:"disposition"`
	// Stage 148.1: the sold pieces or lot these units are, so they go back as that.
	SerialNos []string `json:"serial_nos,omitempty"`
	BatchNo   string   `json:"batch_no,omitempty"`
	// ExchangeSKU (Stage 35.9.2) is set only when this line was resolved as
	// an exchange rather than a refund - see ApplyReturnQC's own comment.
	ExchangeSKU string `json:"exchange_sku,omitempty"`
	// PutawayBin (140.12.21) is where a Sellable unit goes next at a
	// location with bins - it came back to the store, not to a rack.
	PutawayBin string `json:"putaway_bin,omitempty"`
	// Stage 73.1.1: these units' share of what the customer actually paid,
	// from the sale's allocation (engines/sale_allocation.go), fixed under the
	// original sale's lock when the return is raised. NetPaise is after the
	// offer; Tenders splits it by how it was paid; Points is the points that
	// share was paid with. Not set for an RTO, a No Receipt return or a
	// SalesInvoice reference - those keep OriginalUnitPrice x Qty.
	Allocated bool             `json:"allocated,omitempty"`
	NetPaise  int64            `json:"net_paise,omitempty"`
	Points    int              `json:"points,omitempty"`
	Tenders   map[string]int64 `json:"tenders,omitempty"`
	// RoundOffPaise (Stage 94.15) is the part of NetPaise that was these
	// units' share of the bill's round-off to the rupee, reversed from 5280.
	RoundOffPaise int64 `json:"round_off_paise,omitempty"`
	// NextAction (Stage 148.28) is what the disposition rule drafts for this line.
	NextAction string `json:"next_action,omitempty"`
	// Parts (Stage 148.1d): a bundle line comes back as its components, each at the
	// cost the sale booked for it, this return's share by quantity.
	Parts []returnPart `json:"parts,omitempty"`
}

// returnPart is one component of a returned bundle line.
type returnPart struct {
	SKU        string `json:"sku"`
	Qty        int    `json:"qty"`
	ValuePaise int64  `json:"value_paise"`
}

// originalLinePrice is what resolveOriginalSaleLinePrices/
// resolveSalesOrderLinePrices resolve per SKU - never provided by the
// return-time caller.
type originalLinePrice struct {
	SalePrice float64
	CostPrice float64
	// Stage 148.1: what the sale itself booked (engines/moving_cost.go).
	Pieces  []soldPiece
	BatchNo string
	SoldQty int
	// Parts is a bundle line's components as the sale booked them (148.1d).
	Parts []saleCostLine
}

// returnDispositionRule maps each of the checklist's six QC disposition
// buckets (Sellable/Damaged/Repairable/Missing/Wrong-Item/Rejected) to
// whether stock is physically received at all, which Stage 26.12.6
// inventory_availability bucket it lands in, and whether that line is
// refund-eligible. Explicit, documented decision (per the design note's own
// "decide explicitly... don't inherit silently" caution): Sellable/Damaged/
// Repairable all mean the customer genuinely returned the ordered item (the
// loss on a damaged/repairable unit is absorbed as non-sellable stock, not
// pushed onto the customer), so all three refund in full; Missing/
// Wrong-Item/Rejected mean the correct item was never actually received
// back, so none of those refund - the retired prototype's "one QC-failed
// line holds the whole refund" behavior is deliberately NOT inherited here,
// this decides per-line instead, matching the blueprint's own line-level-
// refund principle.
var returnDispositionRule = map[string]struct {
	ReceivesStock  bool
	Bucket         string // "available" | "damaged" | "qc_hold" | "" (none)
	RefundEligible bool
}{
	"Sellable":   {true, "available", true},
	"Damaged":    {true, "damaged", true},
	"Repairable": {true, "qc_hold", true},
	"Missing":    {false, "", false},
	"Wrong-Item": {true, "qc_hold", false},
	"Rejected":   {false, "", false},
}

// onlineOrderShippingPincode is the pincode an online order (or the invoice
// its shipment made) was delivered to, "" for a till bill.
func onlineOrderShippingPincode(schema, id string) string {
	var pin string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(o.data->>'shipping_pincode', '') FROM %s.documents o
		WHERE o.doctype = 'SalesOrder' AND (o.id = $1 OR o.id = (SELECT data->>'sales_order_id' FROM %s.documents WHERE id = $1 AND doctype = 'SalesInvoice'))
		LIMIT 1`, schema, schema), id).Scan(&pin)
	return strings.TrimSpace(pin)
}

// resolveOriginalSaleLinePrices reads a POSCart's own stored sale_price per
// SKU - resolveOriginalSale (engines/fulfillment.go) only captures sku/qty via
// transferLine, which is enough for the SALESR-0129/0130/0131 window/qty
// checks this function's caller reuses but not enough to price a refund
// correctly. A SalesInvoice-only reference (no per-line data at all, see
// resolveOriginalSale's own comment) resolves to an empty map - those lines
// simply have no resolvable original price.
//
// Stage 47.4.2: COST no longer comes from the cart at all. Stage 47.2.2
// removed cost_price from what a cart stores - it was the browser's own
// figure - so reading it here would resolve every returned line to a zero cost
// basis and silently post no COGS reversal, which is exactly what the 47.4.7
// inspection test caught. Cost is resolved the same server-authoritative way
// the sale itself resolved it (ResolveQuoteUnitCostPaise: moving-average cost,
// then Item.standard_cost, then zero), so a sale and its return agree on what
// the goods cost by construction rather than by both trusting the same
// client-supplied number.
// salesInvoiceLineItems reads a SalesInvoice's sold lines. An online order's shipment
// turns its OMS bill into a SalesInvoice whose "items" (a JSON string or a list) carry
// sku, qty and the GST-inclusive unit_price (oms_bill.go) - Stage 132.13 (t).
type salesInvoiceLine struct {
	Sku       string  `json:"sku"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
	// The Sales Invoice screen saves rate (before tax), gst_rate and amount
	// (taxable + tax) instead of unit_price - 140.12.3.
	Rate    float64 `json:"rate"`
	GSTRate float64 `json:"gst_rate"`
	Amount  float64 `json:"amount"`
	// Stage 148.1: the pieces or lot this line sells, at their own cost.
	SerialNos pieceList `json:"serial_nos,omitempty"`
	BatchNo   string    `json:"batch_no,omitempty"`
	// Stage 148.22: a line with no item credits this revenue account (blank: the invoice's own).
	IncomeAccount string  `json:"income_account,omitempty"`
	Taxable       float64 `json:"taxable,omitempty"`
}

// paidUnitPrice is what the customer was charged for one unit, tax included.
func (l salesInvoiceLine) paidUnitPrice() float64 {
	switch {
	case l.UnitPrice > 0:
		return l.UnitPrice
	case l.Amount > 0 && l.Qty > 0:
		return round2(l.Amount / float64(l.Qty))
	default:
		return round2(l.Rate * (1 + l.GSTRate/100))
	}
}

func salesInvoiceLineItems(dataStr string) []salesInvoiceLine {
	var d map[string]json.RawMessage
	if json.Unmarshal([]byte(dataStr), &d) != nil {
		return nil
	}
	raw := d["items"]
	var s string
	if json.Unmarshal(raw, &s) == nil {
		raw = json.RawMessage(s)
	}
	var lines []salesInvoiceLine
	_ = json.Unmarshal(raw, &lines)
	return lines
}

// salesInvoiceForOrder (Stage 132.13 t): a Customer Return that quotes an online order
// (its SalesOrder) is taken against the SalesInvoice that order's shipment produced - the
// bill holding what was sold. Any other reference is returned unchanged. A shipped online
// order could not be returned at all (SALESR-0131 "no original bill found").
func salesInvoiceForOrder(tenantID, id string) string {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil || id == "" {
		return id
	}
	var inv string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = 'SalesInvoice' AND deleted_at IS NULL
		AND status <> 'Cancelled' AND data->>'sales_order_id' = $1 ORDER BY created_at LIMIT 1`, schema), id).Scan(&inv)
	if inv != "" {
		return inv
	}
	return id
}

// salesInvoiceForOrderItems (215.17) is salesInvoiceForOrder for a return of
// these items. An order shipped in several parcels has a bill per parcel, so
// the return goes against the first bill that still has every item left to
// return; with one bill, or none that fits, it is salesInvoiceForOrder's.
func salesInvoiceForOrderItems(tenantID, id string, items []ReturnItemInput) string {
	first := salesInvoiceForOrder(tenantID, id)
	schema, err := db.GetTenantSchema(tenantID)
	if first == id || len(items) == 0 || err != nil {
		return first
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = 'SalesInvoice' AND deleted_at IS NULL
		AND status <> 'Cancelled' AND data->>'sales_order_id' = $1 ORDER BY created_at`, schema), id)
	if err != nil {
		return first
	}
	var bills []string
	for rows.Next() {
		var b string
		if rows.Scan(&b) == nil {
			bills = append(bills, b)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("salesInvoiceForOrderItems: rows: %v", err)
	}
	rows.Close()
	if len(bills) < 2 {
		return first
	}
	for _, bill := range bills {
		elig, err := ResolveReturnEligibility(tenantID, bill)
		if err != nil || !elig.Found {
			continue
		}
		left := map[string]int{}
		for _, l := range elig.Lines {
			left[l.SKU] += l.RemainingQty
		}
		fits := true
		for _, it := range items {
			if left[it.SKU] < it.Qty {
				fits = false
				break
			}
			left[it.SKU] -= it.Qty
		}
		if fits {
			return bill
		}
	}
	return first
}

func resolveOriginalSaleLinePrices(tenantID, orderID string) (map[string]originalLinePrice, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var dataStr string
	err = db.DB.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'POSCart' AND id = $1 AND status = 'Paid'`, schema),
		orderID).Scan(&dataStr)
	if err == sql.ErrNoRows {
		// Not a till bill: an online order's SalesInvoice prices each unit at what the
		// customer paid for it (the GST-inclusive unit price on the invoice line).
		prices := map[string]originalLinePrice{}
		var invStr string
		if db.DB.QueryRow(fmt.Sprintf(`SELECT data FROM %s.documents WHERE doctype = 'SalesInvoice' AND id = $1`, schema), orderID).Scan(&invStr) == nil {
			for _, l := range salesInvoiceLineItems(invStr) {
				costPaise, _ := ResolveQuoteUnitCostPaise(tenantID, l.Sku)
				prices[l.Sku] = originalLinePrice{SalePrice: l.paidUnitPrice(), CostPrice: PaiseToRupees(costPaise)}
			}
			useBookedSaleCosts(prices, invStr)
			if err := useDispatchedSaleCosts(prices, schema, saleOrderOf(invStr)); err != nil {
				return nil, err
			}
		}
		return prices, nil
	} else if err != nil {
		return nil, err
	}
	var cart struct {
		Items []struct {
			Sku       string  `json:"sku"`
			SalePrice float64 `json:"sale_price"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(dataStr), &cart); err != nil {
		return nil, err
	}
	// Stage 73.1.1: the price a unit comes back at is what the customer was
	// charged for it - after the bill's offer - not its list price. The exact
	// per-unit money and points shares are fixed later, under the sale's lock
	// (applySaleAllocationToRecords); this is the figure a screen shows.
	alloc, _, _, err := loadSaleAllocation(db.DB, tenantID, schema, orderID)
	if err != nil {
		return nil, err
	}
	prices := map[string]originalLinePrice{}
	for _, l := range cart.Items {
		costPaise, _ := ResolveQuoteUnitCostPaise(tenantID, l.Sku)
		price := l.SalePrice
		if s := alloc[l.Sku]; s != nil && s.Qty > 0 {
			price = round2(PaiseToRupees(s.NetPaise) / float64(s.Qty))
		}
		prices[l.Sku] = originalLinePrice{SalePrice: price, CostPrice: PaiseToRupees(costPaise)}
	}
	useBookedSaleCosts(prices, dataStr)
	return prices, nil
}

// resolveSalesOrderLinePrices reads a SalesOrder's own SalesOrderLine rows
// for RTO pricing - SalesOrderLine has no cost_price field (only
// unit_price), so CostPrice stays 0 for every RTO-sourced line; the
// inventory-side GL reversal in ApplyReturnQC simply posts 0 for those, a
// documented limitation matching this repo's other RTO scope notes (no
// per-batch cost capture exists yet - engines/marketplace.go's own header).
func resolveSalesOrderLinePrices(tenantID, orderID string) (map[string]originalLinePrice, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT data->>'sku', COALESCE((data->>'unit_price')::numeric, 0) FROM %s.documents
		 WHERE doctype = 'SalesOrderLine' AND data->>'order_id' = $1 AND deleted_at IS NULL`, schema), orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prices := map[string]originalLinePrice{}
	for rows.Next() {
		var sku string
		var price float64
		if err := rows.Scan(&sku, &price); err != nil {
			return nil, err
		}
		prices[sku] = originalLinePrice{SalePrice: price}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Stage 148.1: a piece the dispatch named comes back at what it booked.
	if err := useDispatchedSaleCosts(prices, schema, orderID); err != nil {
		return nil, err
	}
	return prices, nil
}

// The per-original-order return pool used to be summed by a pair of helpers
// here and in engines/fulfillment.go, read outside any transaction and then
// acted on. Stage 47.4.3 replaced both with assertReturnEligibleTx
// (engines/returns_atomic.go), which sums the same two document families
// INSIDE the transaction that holds the original sale locked - the read and
// the insert were the race, not the arithmetic.

// preparedReturnRequest is everything CreateReturnRequest resolves BEFORE it
// needs a lock: the request type, the resolved original order, the priced
// line records and the routed return location.
//
// Stage 47.4.3 split this out of CreateReturnRequest so the cumulative-quantity
// check - the only part that genuinely races - can run inside a transaction
// holding a lock on the original sale, while everything above it (which reads
// immutable or slow-moving data) stays outside and keeps the lock short.
type preparedReturnRequest struct {
	requestType     string
	originalOrderID string
	returnLocation  string
	autoRouted      bool
	records         []returnItemRecord
	soldBySku       map[string]int
	interstate      bool
	// skipEligibility is set only by a No Receipt exception (47.4.5): there is
	// no original sale to check cumulative quantity against, which is the
	// whole nature of that case. It is never set by ordinary validation.
	skipEligibility bool
}

// prepareReturnRequest runs every validation that does not need serialization:
// request type, original-bill existence, return window, RTO booking state,
// return routing, and the server-side price resolution. It deliberately does
// NOT check cumulative returned quantity - that is assertReturnEligibleTx's
// job, under the lock (engines/returns_atomic.go).
func prepareReturnRequest(tenantID, schema, requestType, returnLocation, originalOrderID, bookingID string, items []ReturnItemInput, exception *ReturnException) (*preparedReturnRequest, error) {
	if requestType != "Customer Return" && requestType != "RTO" {
		return nil, fmt.Errorf("request_type must be 'Customer Return' or 'RTO', got %q", requestType)
	}
	if len(items) == 0 {
		return nil, errors.New("at least one item is required")
	}

	out := &preparedReturnRequest{requestType: requestType, originalOrderID: originalOrderID, soldBySku: map[string]int{}}
	priceBySku := map[string]originalLinePrice{}
	// Stage 35.9.3 (return routing): populated only for an RTO, whose
	// LogisticsBooking already carries the pincode the parcel was being
	// delivered to - the one pincode source this workflow has. A Customer
	// Return's original order is a POSCart/SalesInvoice (resolveOriginalSale,
	// engines/fulfillment.go), neither of which carries a shipping address, so
	// auto-routing below simply has nothing to route from there and that path
	// keeps requiring an explicit return_location, same as today.
	rtoDestinationPincode := ""
	var err error

	switch requestType {
	case "Customer Return":
		// 47.4.5 No Receipt: there is deliberately no bill to resolve. The
		// line is priced from the item master instead, which is the honest
		// basis when nobody can say what was actually paid - and the
		// difference from a receipted return is recorded on the document, not
		// hidden by making an unpriced return look like a priced one.
		if exception != nil && exception.Type == ReturnExceptionNoReceipt {
			out.skipEligibility = true
			for _, it := range items {
				salePrice, mrp := itemMasterPrices(tenantID, it.SKU)
				if salePrice <= 0 {
					salePrice = mrp
				}
				priceBySku[it.SKU] = originalLinePrice{SalePrice: salePrice}
			}
			break
		}
		if originalOrderID == "" {
			return nil, errors.New("original_order_id is required for a Customer Return")
		}
		originalOrderID = salesInvoiceForOrderItems(tenantID, originalOrderID, items) // an online order -> the invoice holding these items (215.17)
		out.originalOrderID = originalOrderID
		soldLines, saleDate, found, errResolve := resolveOriginalSale(tenantID, originalOrderID)
		if errResolve != nil {
			return nil, errResolve
		}
		if !found {
			return nil, &ValidationError{Code: "SALESR-0131", Message: fmt.Sprintf("no original bill found for %q - a return requires a valid original bill reference. A supervisor may still take it back as a No Receipt exception.", originalOrderID)}
		}
		returnWindowDays := salesReturnWindowDaysFor(tenantID)
		// 47.4.5 Goodwill: a supervisor may accept a return past the window.
		// The window check is the ONLY thing it waives - cumulative eligibility
		// still holds, because "we will take this back as a gesture" is not the
		// same as "you may return more than you bought".
		goodwill := exception != nil && exception.Type == ReturnExceptionGoodwill
		if !goodwill && !saleDate.IsZero() && time.Since(saleDate) > time.Duration(returnWindowDays)*24*time.Hour {
			return nil, &ValidationError{Code: "SALESR-0129", Message: fmt.Sprintf("return is not allowed more than %d days after the original sale (%s). A supervisor may still accept it as a Goodwill exception.", returnWindowDays, saleDate.Format("2006-01-02"))}
		}
		for _, l := range soldLines {
			out.soldBySku[l.Sku] += l.Qty
		}
		priceBySku, err = resolveOriginalSaleLinePrices(tenantID, originalOrderID)
		if err != nil {
			return nil, err
		}
		out.interstate = originalSaleWasInterstate(tenantID, originalOrderID)

	case "RTO":
		if bookingID == "" {
			return nil, errors.New("booking_id is required for an RTO return request")
		}
		_, bookingData, bookingStatus, errB := fetchLogisticsBooking(tenantID, bookingID)
		if errB != nil {
			return nil, errB
		}
		if bookingStatus != "RTO" {
			return nil, fmt.Errorf("booking %s is not marked RTO (currently %s) - call RecordRTO first", bookingID, bookingStatus)
		}
		var existing string
		errDup := db.DB.QueryRow(fmt.Sprintf(
			`SELECT id FROM %s.documents WHERE doctype = 'ReturnRequest' AND data->>'booking_id' = $1 AND data->>'status' != 'Rejected' AND deleted_at IS NULL LIMIT 1`, schema),
			bookingID).Scan(&existing)
		if errDup == nil {
			return nil, &duplicateRTOError{existingID: existing}
		} else if errDup != sql.ErrNoRows {
			return nil, errDup
		}
		out.originalOrderID, _ = bookingData["order_id"].(string)
		if out.originalOrderID != "" {
			priceBySku, err = resolveSalesOrderLinePrices(tenantID, out.originalOrderID)
			if err != nil {
				return nil, err
			}
		}
		rtoDestinationPincode, _ = bookingData["destination_pincode"].(string)
	}
	// Stage 146.4.6(e): a return with no store takes its sales channel's default store.
	if returnLocation == "" && out.originalOrderID != "" {
		returnLocation = channelDefaultReturnStore(schema, out.originalOrderID)
	}
	// 140.12.18: an online order's return routes from the pincode it was
	// shipped to, like an RTO.
	if requestType == "Customer Return" && returnLocation == "" && rtoDestinationPincode == "" {
		rtoDestinationPincode = onlineOrderShippingPincode(schema, out.originalOrderID)
	}

	// Stage 35.9.3: return routing. An explicit return_location always wins
	// (unchanged from before this stage); only when the caller leaves it blank
	// does this resolve one automatically, reusing engines/sourcing.go's own
	// Nearest-Pincode strategy - the same distance-proxy logic
	// ResolveAllocationPlan already uses to source an order, run in reverse to
	// decide where a return should land.
	out.returnLocation = returnLocation
	// 140.14.6: no stock condition (the last unit sold has none), then the
	// store that shipped it; the error names the cause.
	routeCause := ""
	if out.returnLocation == "" {
		if loc, cause := routeReturnLocation(schema, rtoDestinationPincode, out.originalOrderID); loc != "" {
			out.returnLocation = loc
			out.autoRouted = true
		} else {
			routeCause = cause
		}
	}
	if out.returnLocation == "" {
		return nil, fmt.Errorf("return_location is required (no return location could be auto-routed for this request: %s)", routeCause)
	}

	out.records = make([]returnItemRecord, len(items))
	for i, it := range items {
		if it.SKU == "" || it.Qty <= 0 {
			return nil, fmt.Errorf("each item requires a non-empty sku and a positive qty")
		}
		// 47.4.2: price and cost basis come from the immutable original sale
		// lines, never from the caller. A SKU that was not on the original
		// bill resolves to a zero-price record, which the eligibility check
		// under the lock then rejects outright.
		p := priceBySku[it.SKU]
		cost, serials := p.returnedPieces(it)
		out.records[i] = returnItemRecord{SKU: it.SKU, Qty: it.Qty, OriginalUnitPrice: p.SalePrice, OriginalCostPrice: cost, SerialNos: serials, BatchNo: p.BatchNo}
		out.records[i].Parts = p.returnedParts(it.Qty)
	}
	return out, nil
}

// duplicateRTOError signals that an RTO return already exists for a booking -
// not an error condition, but not a fresh creation either. CreateReturnRequest
// unwraps it back into its historical "return the existing id" behaviour.
type duplicateRTOError struct{ existingID string }

func (e *duplicateRTOError) Error() string {
	return fmt.Sprintf("an RTO return request (%s) already exists for this booking", e.existingID)
}

// originalSaleWasInterstate reads the tax basis the original sale was booked
// under, so a return reverses the tax the way it was actually charged rather
// than the way it would be charged today. A sale with no stored breakdown (a
// SalesInvoice, or a cart from before Stage 17.5) reads as intrastate, which
// is this codebase's own default.
func originalSaleWasInterstate(tenantID, originalOrderID string) bool {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false
	}
	var interstate sql.NullBool
	// A till bill says so in gst_breakdown; an online order's SalesInvoice by charging IGST.
	_ = db.DB.QueryRow(fmt.Sprintf(
		`SELECT COALESCE((data->'gst_breakdown'->>'interstate')::boolean,
			CASE WHEN jsonb_typeof(data->'igst') = 'number' THEN (data->>'igst')::numeric > 0 END) FROM %s.documents WHERE id = $1`, schema),
		originalOrderID).Scan(&interstate)
	return interstate.Valid && interstate.Bool
}

// CreateReturnRequest is the workflow's entry point for both request types.
// For a Customer Return it reuses resolveOriginalSale's window/qty checks
// (SALESR-0129/0130/0131), plus this file's own sumPriorReturnRequests pool.
// For an RTO it requires the LogisticsBooking (Stage 26.12.4) to already be in
// the 'RTO' status RecordRTO sets, and is idempotent on booking_id (replaying
// an RTO webhook/call returns the existing non-Rejected request rather than
// duplicating it). Returns the new ReturnRequest's id.
//
// Stage 47.4.3: this now delegates to the same locked, transactional path
// CreateReturnRequestCommand uses (engines/returns_atomic.go), so the
// cumulative-quantity check can no longer be defeated by two concurrent
// callers - previously it read the prior returns and then inserted with
// nothing in between. It keeps its original signature and its RTO
// deduplication for the internal/webhook callers that already have their own
// idempotency; a caller that can retry (the POS, the API) should use
// CreateReturnRequestCommand and pass a key.
func CreateReturnRequest(tenantID, requestType, returnLocation, originalOrderID, bookingID, requestedBy string, items []ReturnItemInput) (string, error) {
	returnID, err := createReturnRequestLocked(tenantID, requestType, returnLocation, originalOrderID, bookingID, requestedBy, "", items, nil)
	if err != nil {
		var dup *duplicateRTOError
		if errors.As(err, &dup) {
			return dup.existingID, nil
		}
		return "", err
	}
	return returnID, nil
}

func fetchReturnRequest(tenantID, returnRequestID string) (schema string, data map[string]interface{}, err error) {
	schema, err = db.GetTenantSchema(tenantID)
	if err != nil {
		return "", nil, err
	}
	var dataBytes []byte
	err = db.DB.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'ReturnRequest' AND id = $1 AND deleted_at IS NULL`, schema),
		returnRequestID).Scan(&dataBytes)
	if err != nil {
		return "", nil, fmt.Errorf("return request %s not found: %v", returnRequestID, err)
	}
	if err := json.Unmarshal(dataBytes, &data); err != nil {
		return "", nil, err
	}
	return schema, data, nil
}

func saveReturnRequest(schema, returnRequestID string, data map[string]interface{}, status string) error {
	marshaled, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'ReturnRequest' AND id = $3`, schema),
		marshaled, status, returnRequestID)
	return err
}

// ApproveReturnRequest is the workflow's approval-before-receipt gate -
// nothing is received or QC'd until a request has moved past Requested.
func ApproveReturnRequest(tenantID, returnRequestID, approvedBy string) error {
	return approveReturnRequest(tenantID, returnRequestID, approvedBy, true)
}

// approveReturnRequest is ApproveReturnRequest with the second-person rule
// optional: the till's exchange (pos_exchange.go) raises, approves, receives
// and inspects its return in one counter transaction, so it passes false.
func approveReturnRequest(tenantID, returnRequestID, approvedBy string, secondPerson bool) error {
	schema, data, err := fetchReturnRequest(tenantID, returnRequestID)
	if err != nil {
		return err
	}
	if data["status"] != "Requested" {
		return fmt.Errorf("return request %s is not Requested (currently %v)", returnRequestID, data["status"])
	}
	if secondPerson {
		if err := requireSecondPersonApproval(tenantID, strField(data, "requested_by"), approvedBy, "Return "+returnRequestID); err != nil {
			return err
		}
	}
	data["status"] = "Approved"
	data["approved_by"] = approvedBy
	if err := saveReturnRequest(schema, returnRequestID, data, "Approved"); err != nil {
		return err
	}
	originalOrderID, _ := data["original_order_id"].(string)
	DispatchNotification(tenantID, "Return Approved", originalOrderID, map[string]string{"return_request_id": returnRequestID})
	return nil
}

// RejectReturnRequest requires a mandatory, category-matched ReasonCode
// (Stage 26.12.9's 'Return' category, already present in the foundation
// migration), the same convention 26.12.1's Hold/Cancel and 26.12.3's
// short-pick actions already use.
func RejectReturnRequest(tenantID, returnRequestID, reasonCode, rejectedBy string) error {
	schema, data, err := fetchReturnRequest(tenantID, returnRequestID)
	if err != nil {
		return err
	}
	status, _ := data["status"].(string)
	if status != "Requested" && status != "Approved" {
		return fmt.Errorf("return request %s cannot be rejected from status %q", returnRequestID, status)
	}
	if err := requireActiveReasonCode(tenantID, reasonCode, "Return"); err != nil {
		return err
	}
	data["status"] = "Rejected"
	data["rejection_reason"] = reasonCode
	data["approved_by"] = rejectedBy
	if err := saveReturnRequest(schema, returnRequestID, data, "Rejected"); err != nil {
		return err
	}
	originalOrderID, _ := data["original_order_id"].(string)
	DispatchNotification(tenantID, "Return Rejected", originalOrderID, map[string]string{"return_request_id": returnRequestID, "reason_code": reasonCode})
	return nil
}

// ReceiveReturnRequest marks the goods as physically arrived - a distinct
// step from QC (ApplyReturnQC below), per the checklist's own "request/
// approval step before receipt" wording implying receipt and disposition
// are separate moments, not simultaneous.
func ReceiveReturnRequest(tenantID, returnRequestID, receivedBy string) error {
	schema, data, err := fetchReturnRequest(tenantID, returnRequestID)
	if err != nil {
		return err
	}
	// "Pickup Scheduled" (Stage 35.9.1) is the courier-reverse-pickup path's
	// own extra step between Approved and Received - a manual receipt is
	// still allowed from it (the operator physically has the parcel before
	// the tracking webhook catches up), same as receiving straight from
	// Approved always has been for a walk-in/self-shipped return.
	status, _ := data["status"].(string)
	if status != "Approved" && status != "Pickup Scheduled" {
		return fmt.Errorf("return request %s is not Approved (currently %v)", returnRequestID, data["status"])
	}
	data["status"] = "Received"
	if receivedBy != "" {
		data["received_by"] = receivedBy // 370.24: who took the goods in, as every other step records
	}
	return saveReturnRequest(schema, returnRequestID, data, "Received")
}

// receiveBundleParts puts a returned bundle line back as its components (148.1d):
// each into the bucket the QC chose, on the stock ledger under its own key, and
// - for a Sellable return - to where Sales Return says. It returns the components'
// booked value, the figure the COGS reversal gives back to inventory.
func receiveBundleParts(tx *sql.Tx, schema, tenantID, returnRequestID, location, userID string, line int, it returnItemRecord, bucket, stockTo string, rates returnLedgerRates) (int64, error) {
	var total int64
	for _, part := range it.Parts {
		if err := applyReturnedStockToBucket(tx, schema, part.SKU, location, part.Qty, bucket); err != nil {
			return 0, err
		}
		if err := insertStockLedgerEntry(tx, schema, StockLedgerEntry{
			ItemID: part.SKU, WarehouseID: location, Qty: float64(part.Qty),
			VoucherType: "SalesReturn", VoucherID: returnRequestID,
			IdempotencyKey: fmt.Sprintf("ReturnRequest:%s:L%d:%s:PART:QC", returnRequestID, line, part.SKU),
			ToStatus:       bucket, UserID: userID,
			stockLineSnapshot: rates.part(part), // 49.5.5b.6
		}); err != nil {
			return 0, err
		}
		if bucket == "available" {
			if err := applyReceiptDefaultTx(tx, schema, "Sales Return", location, []PostedStockLine{{SKU: part.SKU, Qty: part.Qty}}, stockTo); err != nil {
				return 0, err
			}
		}
		total += part.ValuePaise
	}
	return total, nil
}

// applyReturnedStockToBucket increments on_hand plus exactly one of
// available/damaged/qc_hold, per returnDispositionRule - the same
// ON CONFLICT upsert shape ProcessReturnAnywhere already uses, extended to
// the Stage 26.12.6 buckets so a Damaged/Repairable/Wrong-Item receipt
// raises on_hand without raising available (computeATS, engines/inventory.go,
// stays correct: on_hand moves, but ATS itself nets to zero for a bucket
// addition since available/damaged/qc_hold are all separately subtracted).
func applyReturnedStockToBucket(tx *sql.Tx, schema, sku, locationCode string, qty int, bucket string) error {
	available, damaged, qcHold := 0, 0, 0
	switch bucket {
	case "available":
		available = qty
	case "damaged":
		damaged = qty
	case "qc_hold":
		qcHold = qty
	}
	_, err := tx.Exec(fmt.Sprintf(`
		INSERT INTO %s.inventory_availability (sku, location_code, on_hand, available, damaged, qc_hold)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (sku, location_code) DO UPDATE SET
			on_hand = %s.inventory_availability.on_hand + EXCLUDED.on_hand,
			available = %s.inventory_availability.available + EXCLUDED.available,
			damaged = %s.inventory_availability.damaged + EXCLUDED.damaged,
			qc_hold = %s.inventory_availability.qc_hold + EXCLUDED.qc_hold,
			updated_at = CURRENT_TIMESTAMP`, schema, schema, schema, schema, schema),
		sku, locationCode, qty, available, damaged, qcHold)
	return err
}

// ApplyReturnQC assigns a disposition per SKU line (dispositions keyed by
// SKU - one disposition per line, not sub-split within a line, a documented
// simplification for this effort tier), places physically-received stock
// into the matching inventory bucket, and creates a RefundRequest (Stage
// 26.12.5's own doctype, distinct from any GL post - ProcessRefundRequest
// below is where the refund itself posts) for the sum of refund-eligible
// lines. The inventory-side GL reversal (debit Inventory Control / credit
// COGS) posts here, at the point stock is actually received back into a
// bucket, independent of whether the customer's refund is later approved -
// see ProcessRefundRequest's own comment for why the revenue-side post is
// deliberately kept separate. A return with nothing refund-eligible closes
// immediately (no RefundRequest is created for a zero amount).
//
// exchangeFor (Stage 35.9.2, variadic so every existing call site is
// untouched) is an optional originalSKU -> desiredExchangeSKU map. A line
// named there is resolved as a same-value swap instead of a refund: the
// exchange SKU is picked from the same return_location stock the returned
// item just landed in, in the SAME transaction, so a shortage on the
// exchange side rolls back the whole QC call - nothing is received without
// its replacement actually being available, and nothing is issued without
// the original actually coming back. Only an equal-value exchange is made
// here, since it moves no money and no tax: 267.10 prices the exchange item
// as the till would sell it and refuses a different-value swap, pointing at
// the till's Exchange, which settles the difference.
func ApplyReturnQC(tenantID, returnRequestID string, dispositions map[string]string, qcBy string, exchangeFor ...map[string]string) (totalRefund float64, refundRequestID string, err error) {
	schema, data, err := fetchReturnRequest(tenantID, returnRequestID)
	if err != nil {
		return 0, "", err
	}
	if data["status"] != "Received" {
		return 0, "", fmt.Errorf("return request %s is not Received (currently %v)", returnRequestID, data["status"])
	}
	if err := refuseCentralisedExchange(data, exchangeFor); err != nil { // 77.8
		return 0, "", err
	}
	returnLocation, _ := data["return_location"].(string)

	itemsRaw, err := json.Marshal(data["items"])
	if err != nil {
		return 0, "", err
	}
	var items []returnItemRecord
	if err := json.Unmarshal(itemsRaw, &items); err != nil {
		return 0, "", err
	}
	if len(items) == 0 {
		return 0, "", fmt.Errorf("return request %s has no items", returnRequestID)
	}

	exchanges := map[string]string{}
	if len(exchangeFor) > 0 {
		exchanges = exchangeFor[0]
	}
	for original, exchangeSKU := range exchanges {
		if exchangeSKU == "" || exchangeSKU == original {
			return 0, "", fmt.Errorf("exchange sku for %q must be a non-empty, different sku", original)
		}
		found := false
		for _, it := range items {
			if it.SKU == original {
				found = true
				break
			}
		}
		if !found {
			return 0, "", fmt.Errorf("exchange requested for sku %q, which is not on return request %s", original, returnRequestID)
		}
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return 0, "", err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return 0, "", err
	}
	// Stage 135.20: the status again, under the request's row lock. Checked
	// only outside the transaction, two QC submissions at once both passed,
	// and each restocked the units and raised its own refund request.
	var lockedStatus string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'status', '') FROM %s.documents WHERE doctype = 'ReturnRequest' AND id = $1 FOR UPDATE`, schema),
		returnRequestID).Scan(&lockedStatus); err != nil {
		return 0, "", err
	}
	if lockedStatus != "Received" {
		return 0, "", fmt.Errorf("return request %s is not Received (currently %s)", returnRequestID, lockedStatus)
	}

	var refundTotal, costReceivedTotal, exchangeCostTotal float64
	giftCostByAccount := map[string]float64{}
	originalOrderID, _ := data["original_order_id"].(string)
	// Stage 73.1.1: what goes back, split the way the sale was paid. money is
	// every tender except points; points go back as points (73.1.3).
	var moneyPaise, pointsPaise, netPaise, roundOffPaise int64
	refundPoints := 0
	refundTenders := map[string]int64{}
	// Stage 135.16: the disposition is per SKU, so the ledger line is too - of
	// every line of that SKU. Written per line, a SKU on two lines shared one
	// key and the second was swallowed as a replay: on hand took both.
	returnedBySKU := map[string]int{}
	for _, it := range items {
		returnedBySKU[it.SKU] += it.Qty
	}
	ledgered := map[string]bool{}
	// 49.5.5b.6: what each SKU's stock comes back in at, for its ledger line.
	ledgerRates, err := customerReturnLedgerRates(tx, schema, originalOrderID, items)
	if err != nil {
		return 0, "", err
	}
	// Stage 148.28: what each disposition drafts and charges; no rule = as before.
	dispRules := loadReturnDispositionRules(tx, schema)
	var creditLines []returnItemRecord
	var creditPaise, feeTotal, feeGST int64
	feeByGL := map[string]int64{}
	for i := range items {
		disposition := dispositions[items[i].SKU]
		rule, ok := returnDispositionRule[disposition]
		if !ok {
			return 0, "", fmt.Errorf("a valid disposition is required for sku %q (must be one of Sellable/Damaged/Repairable/Missing/Wrong-Item/Rejected)", items[i].SKU)
		}
		items[i].Disposition = disposition
		items[i].NextAction = dispRules.action(disposition)
		if items[i].NextAction == returnActionScrap && rule.ReceivesStock {
			rule.Bucket = "qc_hold"
		}
		if rule.ReceivesStock {
			if len(items[i].Parts) > 0 {
				// 148.1d: a bundle comes back as its components, at what the sale booked.
				partsValue, err := receiveBundleParts(tx, schema, tenantID, returnRequestID, returnLocation, qcBy, i, items[i], rule.Bucket, docStockField(tx, schema, returnRequestID, "stock_to"), ledgerRates)
				if err != nil {
					return 0, "", err
				}
				costReceivedTotal += PaiseToRupees(partsValue)
			} else {
				if err := applyReturnedStockToBucket(tx, schema, items[i].SKU, returnLocation, items[i].Qty, rule.Bucket); err != nil {
					return 0, "", err
				}
				// Stage 132.13 (p): the unit is back on hand, so the stock ledger records it -
				// without this the Stock Ledger report's running balance fell one behind on hand
				// with every customer return (found by Guide on app). Same transaction, keyed so
				// a retried QC cannot count it twice.
				if !ledgered[items[i].SKU] {
					ledgered[items[i].SKU] = true
					if err := insertStockLedgerEntry(tx, schema, StockLedgerEntry{
						ItemID: items[i].SKU, WarehouseID: returnLocation, Qty: float64(returnedBySKU[items[i].SKU]),
						VoucherType: "SalesReturn", VoucherID: returnRequestID,
						IdempotencyKey: fmt.Sprintf("ReturnRequest:%s:%s:QC", returnRequestID, items[i].SKU),
						ToStatus:       rule.Bucket, UserID: qcBy, BatchNo: items[i].BatchNo,
						stockLineSnapshot: ledgerRates.bySKU[items[i].SKU], // 49.5.5b.6
					}); err != nil {
						return 0, "", err
					}
				}
				// Stage 106.4: a Good (Sellable) return lands where Sales Return's
				// "To" says; Main means it stays where it just went.
				if rule.Bucket == "available" {
					if err := applyReceiptDefaultTx(tx, schema, "Sales Return", returnLocation, []PostedStockLine{{SKU: items[i].SKU, Qty: items[i].Qty}}, docStockField(tx, schema, returnRequestID, "stock_to")); err != nil {
						return 0, "", err
					}
					if bin, _, errS := SuggestPutawayBin(tenantID, items[i].SKU, returnLocation, items[i].Qty, ""); errS == nil && bin != "" {
						items[i].PutawayBin = bin
					}
				}
				// Stage 148.45: a gift's cost goes back where the sale charged it.
				if acct := giftReturnAccount(tx, schema, tenantID, originalOrderID, items[i].SKU); acct != "" {
					giftCostByAccount[acct] += items[i].OriginalCostPrice * float64(items[i].Qty)
				} else {
					costReceivedTotal += items[i].OriginalCostPrice * float64(items[i].Qty)
				}
			}
		}

		if exchangeSKU, wantsExchange := exchanges[items[i].SKU]; wantsExchange {
			if !rule.ReceivesStock {
				return 0, "", fmt.Errorf("sku %q was dispositioned %q (the original item was not actually received back) and cannot be exchanged", items[i].SKU, disposition)
			}
			var exists bool
			if err := tx.QueryRow(fmt.Sprintf(
				`SELECT EXISTS(SELECT 1 FROM %s.documents WHERE doctype = 'Item' AND data->>'code' = $1 AND status != 'Cancelled' AND deleted_at IS NULL)`, schema),
				exchangeSKU).Scan(&exists); err != nil {
				return 0, "", err
			}
			if !exists {
				return 0, "", fmt.Errorf("%s cannot be given in exchange: it is not an active item", exchangeSKU)
			}
			if err := deductExchangeStock(tx, schema, exchangeSKU, returnLocation, items[i].Qty, returnRequestID, qcBy); err != nil {
				return 0, "", fmt.Errorf("exchange for %s: %v", items[i].SKU, err)
			}
			// 267.10: after the stock check, so an out-of-stock swap still says so
			// plainly; a refusal here rolls the deduction back with the rest.
			if err := refuseDifferentPriceExchange(tenantID, schema, returnRequestID, originalOrderID, returnLocation, items[i], exchangeSKU); err != nil {
				return 0, "", err
			}
			items[i].ExchangeSKU = exchangeSKU
			// Same documented cost-basis simplification as OriginalCostPrice
			// itself: no Item-master cost field exists to look up the exchange
			// SKU's own cost, so this build uses the returned line's own cost as
			// the exchange leg's COGS basis too, correct for the common
			// same-family swap (size/colour) this feature targets.
			exchangeCostTotal += items[i].OriginalCostPrice * float64(items[i].Qty)
			continue
		}

		if rule.RefundEligible && items[i].NextAction == returnActionCredit {
			// 148.28: credited by a draft credit note instead of a refund, less any restocking fee.
			fee, _ := dispRules.fee(disposition, items[i].moneyPaise())
			creditPaise += items[i].moneyPaise() - fee
			creditLines = append(creditLines, items[i])
			continue
		}
		if rule.RefundEligible {
			if fee, gl := dispRules.fee(disposition, items[i].moneyPaise()); fee > 0 {
				feeByGL[gl] += fee
				feeTotal += fee
				feeGST += dispRules.feeGST(disposition, fee) // 148.28a
			}
			moneyPaise += items[i].moneyPaise()
			if items[i].Allocated {
				netPaise += items[i].NetPaise
				roundOffPaise += items[i].RoundOffPaise
				pointsPaise += items[i].Tenders[TenderLoyaltyPoints]
				refundPoints += items[i].Points
				for k, v := range items[i].Tenders {
					refundTenders[k] += v
				}
			} else {
				netPaise += items[i].moneyPaise()
			}
		}
	}
	if feeTotal > 0 {
		// 148.28: the restocking fee stays with us; the customer gets the rest.
		moneyPaise -= feeTotal
		netPaise -= feeTotal
		takeFeeOffTenders(refundTenders, feeTotal)
	}
	refundTotal = PaiseToRupees(moneyPaise)

	finalStatus := "QC Complete"
	if moneyPaise <= 0 && refundPoints <= 0 {
		finalStatus = "Closed"
	}
	data["items"] = items
	data["status"] = finalStatus
	data["total_refund_eligible"] = refundTotal
	if len(creditLines) > 0 {
		noteID, derr := draftCreditNoteTx(tx, tenantID, schema, returnRequestID, data, creditLines, creditPaise)
		if derr != nil {
			return 0, "", derr
		}
		data["drafts"] = append(readReturnDrafts(data["drafts"]), returnDraft{Line: -1, SKU: creditLines[0].SKU, Action: returnActionCredit, Doctype: "CreditNote", ID: noteID})
	}
	marshaled, err := json.Marshal(data)
	if err != nil {
		return 0, "", err
	}
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'ReturnRequest' AND id = $3`, schema),
		marshaled, finalStatus, returnRequestID); err != nil {
		return 0, "", err
	}

	if moneyPaise > 0 || refundPoints > 0 {
		refundRequestID = NewDocID("RF")
		// amount stays the money paid back (what every screen and report has
		// always read); 73.1.1 adds the points share beside it, the net value
		// whose revenue the refund reverses, and the per-tender split.
		originalOrderID, _ := data["original_order_id"].(string)
		refundDoc := map[string]interface{}{
			"code": refundRequestID, "return_request_id": returnRequestID, "amount": refundTotal,
			"status": "Pending", "refund_method": "", "approved_by": "", "processed_by": "", "rejection_reason": "",
			"points": refundPoints, "points_value": PaiseToRupees(pointsPaise), "net_amount": PaiseToRupees(netPaise),
			"original_order_id": originalOrderID,
		}
		if len(refundTenders) > 0 {
			refundDoc["tenders"] = refundTenders
		}
		if roundOffPaise != 0 {
			refundDoc["round_off_paise"] = roundOffPaise
		}
		if feeTotal > 0 {
			refundDoc["restocking_fee"] = PaiseToRupees(feeTotal)
			refundDoc["restocking_fee_paise"] = feeTotal
			refundDoc["restocking_fee_gl"] = feeByGL
			if feeGST > 0 {
				refundDoc["restocking_fee_gst_paise"] = feeGST
			}
		}
		returnLocation, _ := data["return_location"].(string)
		issueNumberInto(refundDoc, tenantID, "RefundRequest", refundRequestID, "", returnLocation) // Stage 76.11
		refundMarshaled, err := json.Marshal(refundDoc)
		if err != nil {
			return 0, "", err
		}
		if _, err := tx.Exec(fmt.Sprintf(
			`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'RefundRequest', $2, 'Pending', 'system')`, schema),
			refundRequestID, refundMarshaled); err != nil {
			return 0, "", err
		}
	}

	// Stage 47.4.4: both GL legs post INSIDE this transaction, not after it.
	// Before this they ran after tx.Commit(), so a failure between the two
	// left stock physically received with no COGS reversal against it - the
	// same split-commit shape audit finding A-03 named for checkout, applied
	// to returns. Both now also carry a real posting key, so a retried QC
	// cannot double-post (the COGS leg had no key at all).
	if err := returnCostsToAverageTx(tx, schema, returnLocation, items); err != nil {
		return 0, "", err
	}
	if costReceivedTotal > 0 || len(giftCostByAccount) > 0 {
		inventoryDebits, inventoryCredits := returnCostLegs(costReceivedTotal, giftCostByAccount)
		if err := PostDoubleEntryTx(tx, tenantID, schema, "ReturnRequest", returnRequestID, inventoryDebits, inventoryCredits, "",
			fmt.Sprintf("ReturnRequest:%s:COGS_REVERSAL", returnRequestID)); err != nil {
			return 0, "", err
		}
	}
	if exchangeCostTotal > 0 {
		// Mirror image of the block above: stock physically left in the
		// exchange, so Inventory Control is credited and COGS debited this
		// time, for the same reused cost basis.
		exchangeDebits := map[string]int64{"5100": RupeesToPaise(exchangeCostTotal)}
		exchangeCredits := map[string]int64{"1200": RupeesToPaise(exchangeCostTotal)}
		if err := PostDoubleEntryTx(tx, tenantID, schema, "ReturnRequest", returnRequestID, exchangeDebits, exchangeCredits, "",
			fmt.Sprintf("ReturnRequest:%s:EXCHANGE", returnRequestID)); err != nil {
			return 0, "", err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, "", err
	}
	if _, derr := DraftReturnNextDocuments(tenantID, returnRequestID, qcBy); derr != nil {
		log.Printf("return %s: next documents not drafted: %v", returnRequestID, derr)
	}
	// 77.8: a return booked at the store that sold it sends its goods on to
	// the store that took them; a failure stays on the return and its transfer.
	_, _ = TransferCentralisedReturn(tenantID, returnRequestID, qcBy)

	return refundTotal, refundRequestID, nil
}

// refuseDifferentPriceExchange (267.10) prices one unit of the exchange item
// the way the till would sell it - ResolvePOSQuote at the return's store, for
// the original bill's customer, so price lists, shelf MRP and markdowns all
// count - and refuses the swap unless that is what the customer paid for the
// returned unit. An exchange at inspection moves no money and no tax, so only
// a like-for-like swap keeps the books right; any other goes through the
// till's Exchange, which settles the difference.
func refuseDifferentPriceExchange(tenantID, schema, returnRequestID, originalOrderID, location string, line returnItemRecord, exchangeSKU string) error {
	customer := ""
	if originalOrderID != "" {
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(NULLIF(data->>'customer_id', ''), data->>'customer', '') FROM %s.documents WHERE id = $1`, schema),
			originalOrderID).Scan(&customer)
	}
	q, err := ResolvePOSQuote(tenantID, QuoteRequest{CartNumber: returnRequestID, Location: location, CustomerID: customer,
		Lines: []QuoteLineRequest{{Sku: exchangeSKU, Qty: 1}}})
	if err != nil {
		return fmt.Errorf("%s cannot be given in exchange here: %v", exchangeSKU, err)
	}
	price := 0.0
	if len(q.Lines) > 0 {
		price = q.Lines[0].UnitPrice
	}
	if RupeesToPaise(price) != RupeesToPaise(line.OriginalUnitPrice) {
		return fmt.Errorf("%s sells at %.2f but the customer paid %.2f for %s: only a same-price swap is made at inspection. Use the till's More… → Exchange, which settles the difference",
			exchangeSKU, price, line.OriginalUnitPrice, line.SKU)
	}
	return nil
}

// deductExchangeStock issues the exchange SKU out of return_location's own
// stock, inside the caller's transaction - the same ATS-check-then-ledger-
// entry shape engines/bundles.go's applyBundleAssemblyMovements already uses
// for a stocked kit's own outbound leg, reused here rather than reinvented.
func deductExchangeStock(tx *sql.Tx, schema, sku, locationCode string, qty int, returnRequestID, userID string) error {
	var available, reserved, safety, blocked, qc, damaged, buffer, held int
	err := tx.QueryRow(fmt.Sprintf(
		`SELECT available,reserved,safety_stock,blocked,qc_hold,damaged,channel_buffer,hold_qty
		 FROM %s.inventory_availability WHERE sku = $1 AND location_code = $2 FOR UPDATE`, schema),
		sku, locationCode).Scan(&available, &reserved, &safety, &blocked, &qc, &damaged, &buffer, &held)
	if err == sql.ErrNoRows {
		return fmt.Errorf("%s is not stocked at %s, so it cannot be given in exchange", sku, locationCode)
	}
	if err != nil {
		return err
	}
	ats := computeATS(atsPolicyFor(schema), available, reserved, safety, blocked, qc, damaged, buffer, held)
	if ats < qty {
		return fmt.Errorf("%s has only %d free to sell at %s; the exchange needs %d", sku, ats, locationCode, qty)
	}
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.inventory_availability SET on_hand = on_hand - $3, available = available - $3, updated_at = CURRENT_TIMESTAMP
		 WHERE sku = $1 AND location_code = $2`, schema),
		sku, locationCode, qty); err != nil {
		return err
	}
	ledgerID := NewDocIDCompact("SLE")
	ledgerData, err := json.Marshal(map[string]interface{}{
		"id": ledgerID, "code": ledgerID, "item_id": sku, "warehouse_id": locationCode, "qty": -qty,
		"voucher_type": "ReturnExchange", "voucher_id": returnRequestID,
		"idempotency_key": fmt.Sprintf("ReturnExchange:%s:%s:%s", returnRequestID, locationCode, sku),
		"user_id":         userID, "status": "Active",
	})
	if err != nil {
		return err
	}
	// created_by is 'system' like every other insert in this file
	// (CreateReturnRequest's own ReturnRequest insert included) - it has a
	// foreign key onto the users table, whereas the actor name passed in here
	// (qcBy) is free text recorded in the JSON payload's user_id, not
	// guaranteed to be a real login.
	_, err = tx.Exec(fmt.Sprintf(
		`INSERT INTO %s.documents(id,doctype,data,status,created_by) VALUES($1,'StockLedgerEntry',$2,'Active','system')`, schema),
		ledgerID, ledgerData)
	return err
}

func fetchRefundRequest(tenantID, refundRequestID string) (schema string, data map[string]interface{}, err error) {
	schema, err = db.GetTenantSchema(tenantID)
	if err != nil {
		return "", nil, err
	}
	var dataBytes []byte
	err = db.DB.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'RefundRequest' AND id = $1 AND deleted_at IS NULL`, schema),
		refundRequestID).Scan(&dataBytes)
	if err != nil {
		return "", nil, fmt.Errorf("refund request %s not found: %v", refundRequestID, err)
	}
	if err := json.Unmarshal(dataBytes, &data); err != nil {
		return "", nil, err
	}
	return schema, data, nil
}

func saveRefundRequest(schema, refundRequestID string, data map[string]interface{}, status string) error {
	marshaled, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'RefundRequest' AND id = $3`, schema),
		marshaled, status, refundRequestID)
	return err
}

// ApproveRefundRequest is the refund's own approval step - distinct from
// ApplyReturnQC's inventory-side GL post, this is the money-movement side
// that stays gated until a human signs off.
func ApproveRefundRequest(tenantID, refundRequestID, approvedBy string) error {
	return approveRefundRequest(tenantID, refundRequestID, approvedBy, true)
}

// approveRefundRequest - see approveReturnRequest for secondPerson.
func approveRefundRequest(tenantID, refundRequestID, approvedBy string, secondPerson bool) error {
	schema, data, err := fetchRefundRequest(tenantID, refundRequestID)
	if err != nil {
		return err
	}
	if data["status"] != "Pending" {
		return fmt.Errorf("refund request %s is not Pending (currently %v)", refundRequestID, data["status"])
	}
	if secondPerson {
		raisedBy := ""
		if returnID := strField(data, "return_request_id"); returnID != "" {
			if _, ret, err := fetchReturnRequest(tenantID, returnID); err == nil {
				raisedBy = strField(ret, "requested_by")
			}
		}
		if err := requireSecondPersonApproval(tenantID, raisedBy, approvedBy, "The refund for return "+strField(data, "return_request_id")); err != nil {
			return err
		}
	}
	data["status"] = "Approved"
	data["approved_by"] = approvedBy
	return saveRefundRequest(schema, refundRequestID, data, "Approved")
}

// requireSecondPersonApproval (Stage 55.5a): with returns.second_person_approval
// on, a return and its refund are approved by someone other than the person
// who raised the return. Off (the default) it changes nothing. An approver
// that cannot be identified is refused while it is on - "someone else" cannot
// be checked against no one.
func requireSecondPersonApproval(tenantID, raisedBy, approver, what string) error {
	if !GetSettingBool(tenantID, "returns.second_person_approval") {
		return nil
	}
	approver, raisedBy = strings.TrimSpace(approver), strings.TrimSpace(raisedBy)
	if approver == "" || (raisedBy != "" && strings.EqualFold(approver, raisedBy)) {
		return &ValidationError{Code: "SALESR-0617", Message: fmt.Sprintf(
			"%s was raised by %s - another person must approve it", what, firstNonEmpty(raisedBy, "you"))}
	}
	return nil
}

// RejectRefundRequest requires the same mandatory 'Return'-category
// ReasonCode as RejectReturnRequest.
func RejectRefundRequest(tenantID, refundRequestID, reasonCode, rejectedBy string) error {
	schema, data, err := fetchRefundRequest(tenantID, refundRequestID)
	if err != nil {
		return err
	}
	status, _ := data["status"].(string)
	if status != "Pending" && status != "Approved" {
		return fmt.Errorf("refund request %s cannot be rejected from status %q", refundRequestID, status)
	}
	if err := requireActiveReasonCode(tenantID, reasonCode, "Return"); err != nil {
		return err
	}
	data["status"] = "Rejected"
	data["rejection_reason"] = reasonCode
	data["processed_by"] = rejectedBy
	return saveRefundRequest(schema, refundRequestID, data, "Rejected")
}

// ProcessRefundRequest posts the revenue-side GL reversal (debit Sales
// Revenue, credit Cash/Bank - the same accounts ProcessReturnAnywhere uses
// for its own instant path) once a refund is Approved, and closes the
// parent ReturnRequest. This is the "refund-request record distinct from
// the immediate GL post" the checklist calls for: the inventory/COGS side
// already posted back in ApplyReturnQC when stock was actually received;
// this call is only the customer-facing money movement, held behind its own
// approval gate rather than firing the moment stock arrives.
func ProcessRefundRequest(tenantID, refundRequestID, processedBy, refundMethod string) error {
	schema, data, err := fetchRefundRequest(tenantID, refundRequestID)
	if err != nil {
		return err
	}
	if data["status"] != "Approved" {
		return fmt.Errorf("refund request %s is not Approved (currently %v)", refundRequestID, data["status"])
	}
	amountF := 0.0
	switch v := data["amount"].(type) {
	case float64:
		amountF = v
	case int:
		amountF = float64(v)
	}
	returnRequestID, _ := data["return_request_id"].(string)

	// Stage 47.4.4: the money leg, the refund status and the return closure
	// are ONE transaction. Before this the GL posted first and the status was
	// saved afterwards, so a failure in between left cash credited against a
	// refund still marked Approved - i.e. immediately processable again, for
	// the same money. The posting also had no idempotency key, so that second
	// processing would have posted a second time rather than no-opping.
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return err
	}

	// The status is re-read and re-checked under a row lock, not trusted from
	// the read above: two approvers clicking Process at once both saw
	// "Approved" there.
	var lockedStatus string
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data->>'status' FROM %s.documents WHERE doctype = 'RefundRequest' AND id = $1 FOR UPDATE`, schema),
		refundRequestID).Scan(&lockedStatus); err != nil {
		return err
	}
	if lockedStatus != "Approved" {
		return fmt.Errorf("refund request %s is not Approved (currently %s)", refundRequestID, lockedStatus)
	}

	// Stage 73.1.1/73.1.3: revenue is reversed for the whole net value that
	// came back; money goes back for the money-paid part and the points-paid
	// part goes back to the loyalty-redemption account it was tendered from
	// (5250), mirroring how the sale booked it. A refund raised before 73.1.1
	// has no points share and posts exactly as before.
	moneyPaise := RupeesToPaise(amountF)
	pointsPaise := RupeesToPaise(numFromInterface(data["points_value"]))
	refundPoints := int(numFromInterface(data["points"]))
	// Stage 148.28: a restocking fee was kept out of the refund; revenue still goes
	// back whole and the fee is credited to its charge code's account.
	feePaise := int64(numFromInterface(data["restocking_fee_paise"]))
	revenueDebits := map[string]int64{"4100": moneyPaise + pointsPaise + feePaise}
	revenueCredits := map[string]int64{}
	if feePaise > 0 {
		byGL := feeByGLFromDoc(data["restocking_fee_gl"])
		// 148.28a: the fee includes GST at its charge code's rate. That share is
		// output tax - CGST + SGST, or IGST when the sale was interstate - and only
		// the rest is income. The split is spread over the fee accounts by size.
		if tax := int64(numFromInterface(data["restocking_fee_gst_paise"])); tax > 0 && tax < feePaise {
			takeFeeOffTenders(byGL, tax)
			if originalSaleWasInterstate(tenantID, strField(data, "original_order_id")) {
				revenueCredits["2202"] += tax
			} else {
				revenueCredits["2200"] += tax / 2
				revenueCredits["2201"] += tax - tax/2
			}
		}
		for gl, v := range byGL {
			revenueCredits[gl] += v
		}
	}
	// Stage 94.15: the units' share of the bill's round-off came in through
	// 5280, not revenue, so it goes back out the same way.
	if ro := int64(numFromInterface(data["round_off_paise"])); ro != 0 && ro < moneyPaise+pointsPaise {
		revenueDebits["4100"] -= ro
		if ro > 0 {
			revenueDebits[accountRoundOff] = ro
		} else {
			revenueCredits[accountRoundOff] = -ro
		}
	}
	// Stage 148.4: revenue goes back through the account the sale's posting rule used (4100 when it had none).
	if split := returnRevenueSplitForRequest(tx, schema, tenantID, returnRequestID, revenueDebits["4100"]); split != nil {
		delete(revenueDebits, "4100")
		for a, v := range split {
			revenueDebits[a] += v
		}
	}
	// Stage 73.1.6: money goes back the way the returned units were paid -
	// each mode to its own clearing account, the gift-card share back onto the
	// card. A refund with no tender split (an RTO, a No Receipt return, one
	// raised before 73.1.1) goes to the clearing account of the refund method
	// chosen - before this stage it always went to cash, whatever was chosen.
	exchange := refundMethod == RefundMethodExchangeCredit
	// Stage 130.12 (74.2.2): store credit, by the customer's choice - the
	// money part (not a gift card's or store credit's own share, which go
	// back onto their instrument, nor points) becomes the customer's store
	// credit (2650). Never cash later (DEC-12).
	storeCredit := refundMethod == RefundMethodStoreCredit
	toStoreCredit := int64(0)
	if exchange {
		// Stage 73.2.6: an exchange - the money stays with the store as a
		// credit for the new sale (2620), whatever it was first paid with.
		if moneyPaise > 0 {
			revenueCredits["2620"] = moneyPaise
		}
	} else if tenders := paiseMapFrom(data["tenders"]); len(tenders) > 0 {
		if gift := tenders[TenderGiftCard]; gift > 0 {
			saleGift, errG := saleGiftCardTenders(tx, schema, strField(data, "original_order_id"))
			if errG != nil {
				return errG
			}
			byAccount, errG := refundGiftCardShareTx(tx, tenantID, schema, strField(data, "original_order_id"), refundRequestID, processedBy, gift, saleGift)
			if errG != nil {
				return errG
			}
			placed := int64(0)
			for acct, v := range byAccount {
				revenueCredits[acct] += v
				placed += v
			}
			if placed < gift {
				revenueCredits["2610"] += gift - placed
			}
		}
		rest := map[string]int64{}
		for k, v := range tenders {
			if k != TenderGiftCard {
				rest[k] = v
			}
		}
		if storeCredit {
			for k, v := range rest {
				if k != TenderLoyaltyPoints && v > 0 {
					toStoreCredit += v
				}
			}
		} else {
			for k, v := range refundCreditsByTender(rest, "") {
				revenueCredits[k] += v
			}
		}
	} else {
		// 140.12.3: units returned against a credit invoice first reduce
		// what the customer still owes on it (Cr 1300); only the rest is
		// paid back.
		invoiceID := salesInvoiceForOrder(tenantID, strField(data, "original_order_id"))
		owed, errA := applyReturnToSalesInvoiceTx(tx, tenantID, schema, invoiceID, refundRequestID, processedBy, moneyPaise)
		if errA != nil {
			return errA
		}
		if owed > 0 {
			// 148.4b: the receivable account the invoice went to.
			ar, errR := ControlAccountForDocsTx(tx, schema, "1300", invoiceID)
			if errR != nil {
				return errR
			}
			revenueCredits[ar] += owed
			data["applied_to_invoice"] = PaiseToRupees(owed)
		}
		if storeCredit {
			toStoreCredit = moneyPaise - owed
		} else if moneyPaise > owed {
			revenueCredits[paymentModeClearingAccount(refundMethod)] = moneyPaise - owed
		}
	}
	if toStoreCredit > 0 {
		customerID, errC := storeCreditRefundCustomer(tx, tenantID, schema, strField(data, "original_order_id"))
		if errC != nil {
			return errC
		}
		src := svSource{Doctype: "RefundRequest", ID: refundRequestID, User: processedBy, Reason: "store credit for return " + returnRequestID}
		scID, errC := issueStoreCreditTx(tx, tenantID, schema, customerID, toStoreCredit, src, "storecredit|"+refundRequestID)
		if errC != nil {
			return errC
		}
		revenueCredits[AccountStoreCreditLia] += toStoreCredit
		data["store_credit_id"] = scID
		data["store_credit_amount"] = PaiseToRupees(toStoreCredit)
	}
	if pointsPaise > 0 {
		revenueCredits["5250"] += pointsPaise
	}
	if moneyPaise+pointsPaise > 0 {
		if err := PostDoubleEntryTx(tx, tenantID, schema, "RefundRequest", refundRequestID, revenueDebits, revenueCredits, "",
			fmt.Sprintf("RefundRequest:%s:REFUND", refundRequestID), PostingOptions{ControlChosen: true}); err != nil {
			return err
		}
	}

	data["status"] = "Processed"
	data["processed_by"] = processedBy
	if refundMethod != "" {
		data["refund_method"] = refundMethod
	}
	// Stage 73.2.7: cash paid back comes out of the till open at the store
	// the goods came back to, so that session's expected cash allows for it -
	// for a centralised return (77.8), the store that took it.
	if revenueCredits["1100"] > 0 && returnRequestID != "" {
		var sessionID string
		_ = tx.QueryRow(fmt.Sprintf(`
			SELECT s.id FROM %s.documents s, %s.documents rr
			WHERE rr.doctype = 'ReturnRequest' AND rr.id = $1 AND s.doctype = 'POSSession' AND s.status = 'Open'
			  AND s.data->>'location' = COALESCE(NULLIF(rr.data->>'collected_at', ''), rr.data->>'return_location') LIMIT 1`, schema, schema), returnRequestID).Scan(&sessionID)
		if sessionID != "" {
			data["pos_session"] = sessionID
		}
	}
	refundMarshaled, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'RefundRequest' AND id = $3`, schema),
		refundMarshaled, "Processed", refundRequestID); err != nil {
		return err
	}
	if exchange {
		if err := createExchangeCreditTx(tx, schema, refundRequestID, returnRequestID, strField(data, "original_order_id"), moneyPaise, refundPoints); err != nil {
			return err
		}
	}

	originalOrderID := ""
	if returnRequestID != "" {
		_, rrData, errRR := fetchReturnRequest(tenantID, returnRequestID)
		if errRR != nil {
			return errRR
		}
		originalOrderID, _ = rrData["original_order_id"].(string)

		// Stage 73.1.2 / 73.1.3: the points side of the return, in this same
		// transaction - the redeemed share back as points, and the points the
		// returned money had earned taken back (see engines/loyalty_returns.go).
		if originalOrderID != "" {
			alloc, customerID, found, errAlloc := loadSaleAllocation(tx, tenantID, schema, originalOrderID)
			if errAlloc != nil {
				return errAlloc
			}
			if found && customerID != "" {
				if err := restoreRedeemedPointsTx(tx, tenantID, schema, customerID, originalOrderID, refundRequestID, refundPoints); err != nil {
					return err
				}
				// Stage 73.2.12: when accruing, points given back are a liability again.
				if err := postLoyaltyValueTx(tx, tenantID, schema, "RefundRequest", refundRequestID, "RefundRequest:"+refundRequestID+":LOYALTY_RESTORE", pointsPaise, true, accountLoyaltyRedeemedExp); err != nil {
					return err
				}
				var saleMoney int64
				for _, s := range alloc {
					saleMoney += s.NetPaise - s.Tenders[TenderLoyaltyPoints]
				}
				reversed, err := reverseEarnedPointsTx(tx, schema, customerID, originalOrderID, refundRequestID, saleMoney)
				if err != nil {
					return err
				}
				if err := postLoyaltyValueTx(tx, tenantID, schema, "RefundRequest", refundRequestID, "RefundRequest:"+refundRequestID+":LOYALTY_REVERSE",
					int64(reversed)*loyaltyPointValuePaise(tenantID), false, ""); err != nil {
					return err
				}
			} else if !found {
				// Stage 146.2.10: an online order is not a till bill; the points it earned on delivery come back here.
				if _, err := reverseOnlineOrderPointsTx(tx, schema, refundRequestID, originalOrderID); err != nil {
					return err
				}
			}
		}

		// 47.4.4 tax reversal. Reversed from the RETURNED lines at their
		// original prices, using the same ComputeGSTForLines the sale used, so
		// the sale and its return cannot disagree about how much tax was on
		// the goods. Keyed on the return request, so this is posted once no
		// matter how many refunds a return produces.
		if err := PostReturnGSTReversalTx(tx, schema, tenantID, returnRequestID,
			refundedGSTLines(rrData), originalSaleWasInterstate(tenantID, originalOrderID)); err != nil {
			return err
		}

		// Stage 130.12 (74.0.2 g): the return's GST credit note - its own
		// number from the CN series, naming the original bill - kept apart
		// from any store credit, which is a liability voucher, not a tax
		// document. Numbered inside this transaction, so a failed refund
		// leaves no gap.
		if strField(rrData, "credit_note_no") == "" && originalOrderID != "" {
			cn, errCN := issueCompactNumberTx(tx, schema, "CN", "CN", strField(rrData, "return_location"), time.Now())
			if errCN != nil {
				return errCN
			}
			rrData["credit_note_no"] = cn
			rrData["credit_note_against"] = originalOrderID
		}

		rrData["status"] = "Closed"
		rrMarshaled, errM := json.Marshal(rrData)
		if errM != nil {
			return errM
		}
		if _, err := tx.Exec(fmt.Sprintf(
			`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'ReturnRequest' AND id = $3`, schema),
			rrMarshaled, "Closed", returnRequestID); err != nil {
			return err
		}
	}

	// 297.4.1: the refund comes off the customer's tier spend with it. Last
	// before the commit, so the tier lock is the last lock this takes.
	moveTierSpendForRefundTx(tx, schema, refundRequestID)

	if err := tx.Commit(); err != nil {
		return err
	}

	// Stage 101.11: a returned bill's single-use code and referral reward.
	RecordCRMBillReturned(tenantID, originalOrderID, refundRequestID)
	ClawbackReturnIncentives(tenantID, originalOrderID, refundRequestID, returnRequestID) // 148.30
	if returnRequestID != "" {
		DispatchNotification(tenantID, "Refund Processed", originalOrderID, map[string]string{
			"return_request_id": returnRequestID, "refund_request_id": refundRequestID,
			"amount": fmt.Sprintf("%d", int(amountF)),
		})
	}
	return nil
}

// refundedGSTLines turns a ReturnRequest's refund-eligible lines back into GST
// inputs at their ORIGINAL sale prices - which is the only correct basis for a
// tax reversal, since that is the price the tax was charged on. A line that was
// dispositioned as not refundable (Missing, Rejected) contributes nothing,
// because no money is going back for it and therefore no tax should.
func refundedGSTLines(returnData map[string]interface{}) []GSTLineInput {
	itemsRaw, err := json.Marshal(returnData["items"])
	if err != nil {
		return nil
	}
	var items []returnItemRecord
	if err := json.Unmarshal(itemsRaw, &items); err != nil {
		return nil
	}
	var lines []GSTLineInput
	for _, it := range items {
		rule, ok := returnDispositionRule[it.Disposition]
		if !ok || !rule.RefundEligible || it.ExchangeSKU != "" || it.OriginalUnitPrice <= 0 {
			continue
		}
		rate := it.OriginalUnitPrice
		if it.Allocated && it.Qty > 0 {
			// 73.1.1: tax comes off the units' exact net share, the value the
			// sale's own GST was backed out of.
			rate = PaiseToRupees(it.NetPaise) / float64(it.Qty)
		}
		lines = append(lines, GSTLineInput{Sku: it.SKU, Qty: it.Qty, UnitRate: rate})
	}
	return lines
}

// ScheduleReturnReversePickup (Stage 35.9.1) books a courier reverse-pickup
// for an Approved Customer Return - RTO never needs this (that parcel is
// already inbound the moment RecordRTO fires; it only needs QC once it
// arrives). Rather than a parallel booking mechanism, this creates an
// ordinary LogisticsBooking through the exact same CreateLogisticsBooking
// serviceability/carrier-selection logic Stage 26.12.4 built, tags it
// shipment_direction=Reverse plus the return_request_id, and then drives it
// through the unmodified Stage 35.5 AllocateCourierAWB/ScheduleCourierPickup
// pair - so a provider's real pickup API is called exactly the way a forward
// shipment already calls it, and RecordDeliveryEvent's own Reverse-direction
// branch (engines/marketplace.go) auto-receives the return once the same
// tracking webhook that already ingests forward deliveries reports this
// parcel Delivered (i.e. arrived back at the warehouse).
//
// pickupPincode doubles as CreateLogisticsBooking's destination_pincode for
// the serviceability check - a repurposing of a forward-shipment field for a
// pickup-direction lookup, not a new one, since a courier's CourierServiceArea
// coverage is the same table either direction.
func ScheduleReturnReversePickup(ctx context.Context, tenantID, returnRequestID, provider, pickupPincode, pickupAddress, pickupName string, pickupAt time.Time) (bookingID string, awb string, err error) {
	schema, data, err := fetchReturnRequest(tenantID, returnRequestID)
	if err != nil {
		return "", "", err
	}
	ctx = withOutsideCallsSchema(ctx, schema) // 49.8.7a: the courier call is this client's
	if data["status"] != "Approved" {
		return "", "", fmt.Errorf("return request %s is not Approved (currently %v)", returnRequestID, data["status"])
	}
	if data["request_type"] != "Customer Return" {
		return "", "", fmt.Errorf("reverse pickup only applies to a Customer Return (return request %s is %v)", returnRequestID, data["request_type"])
	}

	originalOrderID, _ := data["original_order_id"].(string)
	var existing string
	errDup := db.DB.QueryRow(fmt.Sprintf(
		`SELECT id FROM %s.documents WHERE doctype = 'LogisticsBooking' AND data->>'return_request_id' = $1 AND deleted_at IS NULL LIMIT 1`, schema),
		returnRequestID).Scan(&existing)
	if errDup == nil {
		// Stage 135.11: the return is still Approved, so an earlier attempt
		// booked the courier and stopped before the pickup (credentials
		// missing, the courier down). Finish that booking rather than
		// answering success for a pickup that never happened.
		bookingID = existing
	} else if errDup != sql.ErrNoRows {
		return "", "", errDup
	} else {
		bookingID, err = CreateLogisticsBooking(tenantID, originalOrderID, "", provider, "", pickupPincode, 0)
		if err != nil {
			return "", "", err
		}
		if _, err := db.DB.Exec(fmt.Sprintf(
			`UPDATE %s.documents SET data = data || jsonb_build_object('return_request_id', $1::text, 'shipment_direction', 'Reverse'), updated_at = CURRENT_TIMESTAMP
			 WHERE id = $2 AND doctype = 'LogisticsBooking'`, schema),
			returnRequestID, bookingID); err != nil {
			return bookingID, "", err
		}
	}
	// The booking's carrier is the courier: the one asked for, or, when none
	// was, the one the courier service areas picked for the PIN code.
	_, booking, _, err := fetchLogisticsBooking(tenantID, bookingID)
	if err != nil {
		return bookingID, "", err
	}
	provider = courierDataString(booking, "carrier")

	awbResult, err := AllocateCourierAWB(ctx, tenantID, provider, bookingID, CourierShipmentRequest{
		OriginPincode: pickupPincode, DestinationPincode: pickupPincode,
		RecipientName: pickupName, RecipientAddress: pickupAddress,
	})
	if err != nil {
		return bookingID, "", err
	}
	if _, err := ScheduleCourierPickup(ctx, tenantID, provider, bookingID, pickupName, pickupAt); err != nil {
		return bookingID, awbResult.AWB, err
	}

	data["status"] = "Pickup Scheduled"
	data["pickup_booking_id"] = bookingID
	if err := saveReturnRequest(schema, returnRequestID, data, "Pickup Scheduled"); err != nil {
		return bookingID, awbResult.AWB, err
	}
	DispatchNotification(tenantID, "Return Pickup Scheduled", originalOrderID, map[string]string{"return_request_id": returnRequestID, "booking_id": bookingID})
	return bookingID, awbResult.AWB, nil
}
