package engines

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"
	"wholeops_erp/db"
)

// SalesOrderLineInput is one requested line for CreateSalesOrder - qty/price
// come from the caller (channel webhook payload, or a future manual-order
// screen), everything else (location_code, line_status) is computed by the
// engine during validate/reserve.
type SalesOrderLineInput struct {
	SKU                     string
	Qty                     int
	UnitPrice               float64
	BundleSKU               string
	BundleQuantity          int
	BundleComponentQuantity int
	BundlePricingMode       string
	// FloorReason says why a rate below the floor is accepted (148.26).
	FloorReason string
	// Discounts is what each kind of discount took off the whole line, a
	// channel order's (346.7); UnitPrice is already after them. OfferName and
	// CouponCode say which offer and which typed code.
	Discounts  map[string]float64
	OfferName  string
	CouponCode string
	// ChannelLineID is the marketplace's id for the line (402.1), sent back
	// with the shipment.
	ChannelLineID string
}

// Hold-routing exception codes (Stage 26.12.1). Deliberately distinct from
// the formal error catalog (internal/server/error_catalog_generated.go,
// generated from an external Standard Message Control Matrix xlsx this repo
// doesn't own the source of) - these are the Order Engine's own internal
// reason codes, stored on SalesOrder.hold_reason so a hold queue can filter/
// route by which check failed, per the validate chain design note in
// docs/specs/oms_master_blueprint_reference.md §12.
const (
	HoldSKUMappingFailed = "SKU_MAPPING_FAILED"
	HoldAddressInvalid   = "ADDR_INVALID"
	HoldPaymentPending   = "PAYMENT_PENDING"
	// HoldAllocationFailed (Stage 26.12.2) is a fourth hold-routing code,
	// raised after validateOrderChain passes but ResolveAllocationPlan
	// (engines/sourcing.go) can't find a usable plan under the tenant's
	// configured AllocationRule chain - the checklist's "allocation
	// exception" case. Distinct from the three validate-chain codes above
	// (those fail before sourcing is even attempted); this one fails after.
	HoldAllocationFailed = "ALLOCATION_FAILED"
)

// orderCancelBlockedStatuses is the blueprint's own hardcoded stage-gate
// fallback (§12: "forbids cancellation once Shipped/Delivered/Closed/
// Cancelled") - used only when no tenant-configured StatusTransitionRule row
// (Stage 26.12.9) overrides it, so the cancellation matrix is usable out of
// the box before any admin has populated that master.
var orderCancelBlockedStatuses = map[string]bool{
	// FA-20261005-03 blocked Released here: the warehouse would keep picking
	// for an order that no longer existed. Stage 73.2.15 lifts that - CancelOrder
	// now stops the open pick tasks first, and refuses once one is Packed.
	"Shipped":   true,
	"Delivered": true,
	"Closed":    true,
	"Cancelled": true,
}

// pincodeShapeRe is a loose "contains something pincode-shaped" check, not a
// country-specific format validator (this repo has no address-validation
// service) - matches the design note's "pincode format" validation step in
// the abstract, same spirit as the retired prototype's own check.
var pincodeShapeRe = regexp.MustCompile(`\d{4,10}`)

// validateOrderChain runs the fixed-order SKU-mapping -> address -> payment
// checks from docs/specs/oms_master_blueprint_reference.md §12 and returns
// the first failing Hold* code, or "" if the order is clean. CreateSalesOrder
// and ReleaseOrderHold both call this same function so a resumed hold can
// never diverge from the create-time checks (the design note's own "re-run
// the same validation chain rather than a bespoke resume path").
func validateOrderChain(tenantID string, shippingAddress, paymentStatus string, lines []SalesOrderLineInput) (string, error) {
	// 1. SKU-mapping: each line's SKU must resolve to an active, non-deleted Item.
	// Stage 30.1.1: resolved through the shared ResolveItemBySKU (code ->
	// barcode -> id) instead of matching only `code`, so a channel that sends
	// a barcode or the internal id isn't held as an unmapped SKU.
	for _, l := range lines {
		item, err := ResolveItemBySKU(tenantID, l.SKU)
		if errors.Is(err, ErrItemNotFound) || (err == nil && item.Status != "Active") {
			return HoldSKUMappingFailed, nil
		} else if err != nil {
			return "", err
		}
		// Stage 57.8: refused outright, not held - no hold release can make a
		// fixed asset sellable.
		if IsFixedAssetItem(tenantID, item.Data) {
			return "", RejectNonSellableItem(tenantID, l.SKU)
		}
		if _, err := lifecycleSale(tenantID, l.SKU, item.Data, BusinessToday()); err != nil { // 168.5
			return "", err
		}
	}

	// 2. Address: non-empty and contains a pincode-shaped token.
	if shippingAddress == "" || !pincodeShapeRe.MatchString(shippingAddress) {
		return HoldAddressInvalid, nil
	}

	// 3. Payment: must be confirmed before reservation (prepaid gate). Cash on
	// delivery passes: nothing is owed up front - the courier collects it - and
	// the manual-order form offers COD, so holding it was a dead end (releasing
	// the hold re-runs this same check, found with FA-20261005-03).
	if paymentStatus != "Confirmed" && paymentStatus != "COD" {
		return HoldPaymentPending, nil
	}

	return "", nil
}

// isCancellationBlocked checks Stage 26.12.9's StatusTransitionRule master
// first (entity='Order', from_status=orderStatus, to_status='Cancelled') so
// an admin can configure the matrix without a code change; falls back to the
// blueprint's own hardcoded blocklist when no matching rule has been
// configured yet, so the gate is real and enforced from day one either way.
func isCancellationBlocked(tenantID, orderStatus string) (bool, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false, err
	}
	// Stage 29.8's lookupStatusTransitionRule (engines/status_transition.go)
	// reads the same StatusTransitionRule master this used to query inline.
	// Consolidated in 35.3.6 so the whole order-mutation surface shares one
	// reader rather than each growing a private copy of the query.
	rule, err := lookupStatusTransitionRule(schema, "Order", orderStatus, "Cancelled")
	if err != nil {
		return false, err
	}
	if rule.found {
		return !rule.allowed, nil
	}
	return orderCancelBlockedStatuses[orderStatus], nil
}

// SalesOrderInput is the order-header input to CreateSalesOrder.
//
// A struct rather than the seven consecutive string parameters this used to
// take: Stage 41 needed to add customer contact detail, and an eighth
// positional string next to "customerName, shippingAddress, paymentStatus"
// is the kind of signature where two arguments get silently transposed and
// nothing complains until a customer's phone number shows up as their name.
// ShippingAddressText (Stage 76.3) is a SalesOrder's whole delivery address on
// one line. Since 76.2 shipping_address is Address Line 1, and a manual order
// keeps line 2, city, state and PIN in fields of their own; validation,
// sourcing and re-allocation read this, so a split address still carries its
// PIN. A channel order, whose shipping_address is the whole address and has
// none of the parts, reads back unchanged.
func ShippingAddressText(order map[string]interface{}) string {
	line1 := strings.TrimSpace(strField(order, "shipping_address"))
	line2, city, pin := strings.TrimSpace(strField(order, "shipping_address_line2")), strings.TrimSpace(strField(order, "shipping_city")), strings.TrimSpace(strField(order, "shipping_pincode"))
	if line2 == "" && city == "" && pin == "" {
		return line1
	}
	tail := strings.TrimSpace(strField(order, "shipping_state") + " " + pin)
	return strings.Join(nonEmpty(line1, line2, city, tail), ", ")
}

type SalesOrderInput struct {
	Channel           string
	ChannelOrderID    string
	CustomerName      string
	CustomerRef       string // Stage 73.2.9: a B2B customer's own PO number / reference
	CustomerID        string // Stage 148.3: the Customer record, when the caller knows it; else found by exact name
	ShippingAddress   string // Address Line 1 when the parts below are given (Stage 76.3)
	ShippingState     string
	ShippingLine2     string
	ShippingCity      string
	ShippingPincode   string
	PaymentStatus     string
	PreferredLocation string
	NoSplit           bool
	// CustomerPhone is accepted in whatever shape the channel sends it -
	// "+91 98765 43210", "(0)98765-43210", "00919876543210". It is cleaned by
	// the phone engine before it is stored, and is never a reason to reject
	// an order. Optional: an empty value simply stores nothing.
	CustomerPhone string
	Lines         []SalesOrderLineInput
	// OwnerID (Stage 59.2) is the 3PL client whose stock fills the order -
	// one owner per order. Optional: blank takes the warehouse's owner at
	// release (engines.ResolveTaskOwnerQ).
	OwnerID string
	// SkipPending (Stage 88.3.1, D12): an order keyed in by staff was accepted
	// by the person creating it, so it goes straight to Pick; AcceptedBy is
	// that person. Channel imports leave it false and wait at Pending.
	SkipPending bool
	AcceptedBy  string
	// SessionStore (337.1) is the store picked at the top, or the store taking
	// the order: it numbers an order no store fulfils yet, instead of HQ.
	SessionStore string
	// PickupStore (332.16) is the store the customer collects from. Its own
	// address becomes the ship-to; the order never hops (oms_store_pickup.go).
	PickupStore string
}

// CreateSalesOrder validates then reserves stock for a new order, in the
// fixed SKU-mapping -> address -> payment order the design note calls out.
// A failing check doesn't reject the order outright - it places the order
// On Hold with a routable hold_reason instead, the same "never hard-reject,
// let a human/queue decide" precedent FindBestFulfillmentNode's OMNI-0247
// fallback already uses at the sourcing layer, just applied one layer
// earlier at order validation. Returns the new SalesOrder's id.
//
// This is the Order Engine's own creation path, and as of Stage 35.1 it is
// the only one: ImportChannelOrder (the legacy signature in
// engines/sourcing.go) and ImportUnicommerceSalesOrder are thin adapters
// onto ImportChannelSalesOrder, which calls this. Every channel webhook,
// poller and manual entry point therefore lands here.
func CreateSalesOrder(tenantID string, in SalesOrderInput) (string, error) {
	if err := applyPickupStore(tenantID, &in); err != nil {
		return "", err
	}
	channel, channelOrderID := in.Channel, in.ChannelOrderID
	customerName, shippingAddress, paymentStatus := in.CustomerName, in.ShippingAddress, in.PaymentStatus
	lines := in.Lines
	// Stage 76.3: a split address is stored as its parts; the checks and
	// sourcing below read it whole.
	addressParts := map[string]interface{}{}
	for k, v := range map[string]string{"shipping_address_line2": in.ShippingLine2, "shipping_city": in.ShippingCity, "shipping_pincode": in.ShippingPincode} {
		if v = strings.TrimSpace(v); v != "" {
			addressParts[k] = v
		}
	}
	if len(addressParts) > 0 {
		whole := map[string]interface{}{"shipping_address": in.ShippingAddress, "shipping_state": in.ShippingState}
		for k, v := range addressParts {
			whole[k] = v
		}
		shippingAddress = ShippingAddressText(whole)
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	if len(lines) == 0 {
		return "", errors.New("order must have at least one line")
	}

	// Idempotency: replaying the same channel+channel_order_id returns the
	// existing order instead of erroring, so a retried webhook/API call is
	// safe (mirrors ImportChannelOrder's own channel_order_mapping check).
	if channel != "" && channelOrderID != "" {
		var existingID string
		err = db.DB.QueryRow(fmt.Sprintf(
			`SELECT id FROM %s.documents WHERE doctype = 'SalesOrder' AND data->>'channel' = $1 AND data->>'channel_order_id' = $2 AND deleted_at IS NULL`, schema),
			channel, channelOrderID).Scan(&existingID)
		if err == nil {
			return existingID, nil
		} else if err != sql.ErrNoRows {
			return "", err
		}
	}

	// Stage 148.43: a brand-restricted dealer is refused (or warned) here, before
	// the bundles expand into their parts. Setting off: nothing happens.
	brandSKUs := make([]string, 0, len(lines))
	for _, l := range lines {
		brandSKUs = append(brandSKUs, l.SKU)
	}
	brandWarning, err := brandRestrictionCheck(tenantID, in.CustomerID, customerName, brandSKUs)
	if err != nil {
		return "", err
	}
	if err := assortmentChannelGate(tenantID, channel, brandSKUs); err != nil {
		return "", err
	}

	// Stage 35.7: a virtual commercial SKU never becomes a stock source of its
	// own. Expand it once, before validation/sourcing/reservation, so every
	// downstream warehouse action sees the real component Items. Stocked kits
	// deliberately remain one line and consume their assembled inventory.
	lines, bundleLines, err := ExpandSalesOrderBundles(tenantID, lines)
	if err != nil {
		return "", err
	}

	// Stage 148.26: a blank rate comes from the customer's price list; a rate
	// below the floor needs a reason or holds the order (both settings, off).
	priceCustomerID := strings.TrimSpace(in.CustomerID)
	if priceCustomerID == "" {
		priceCustomerID = ResolveCustomerLink(tenantID, customerName)
	}
	priceNotes, marginHold, err := applyB2BOrderPricing(tenantID, channel, priceCustomerID, lines)
	if err != nil {
		return "", err
	}
	fillMarkdownRates(tenantID, lines)

	holdReason, err := validateOrderChain(tenantID, shippingAddress, paymentStatus, lines)
	if err != nil {
		return "", err
	}
	if holdReason == "" && marginHold {
		holdReason = HoldMargin
	}
	// 73.4.2.4: the risk check (orders.risk_hold, off). Its reasons are kept
	// even when another hold came first, so releasing that one stops here.
	riskWhy, err := orderRiskReasons(tenantID, schema, in, shippingAddress, lines)
	if err != nil {
		return "", err
	}
	if holdReason == "" && len(riskWhy) > 0 {
		holdReason = HoldFraudRisk
	}

	// Allocation runs only once the validate chain is clean - a failing
	// SKU-mapping/address/payment check takes priority over sourcing, same
	// fixed check order the design note calls out (§12).
	ds, err := planDropShip(tenantID, lines) // Stage 148.32: all drop-ship lines, or none
	if err != nil {
		return "", err
	}
	var plan *AllocationPlan
	if holdReason == "" && ds == nil {
		if in.PreferredLocation != "" || in.PickupStore != "" {
			want, strategy := in.PreferredLocation, "Channel Location"
			if in.PickupStore != "" {
				want, strategy = in.PickupStore, "Store Pickup" // 332.16: the pickup store first
			}
			items := make([]map[string]interface{}, 0, len(lines))
			for _, line := range lines {
				items = append(items, map[string]interface{}{"sku": line.SKU, "qty": line.Qty})
			}
			candidates, errQ := qualifyingLocations(schema, items)
			if errQ != nil {
				return "", errQ
			}
			for _, candidate := range candidates {
				if candidate.code == want {
					plan = &AllocationPlan{LineLocations: make([]string, len(lines)), Strategy: strategy}
					for i := range plan.LineLocations {
						plan.LineLocations[i] = candidate.code
					}
					break
				}
			}
			// 332.16: the store lacks it, so another store ships it to the store.
			if plan == nil && in.PickupStore != "" {
				plan, err = resolveAllocationPlanFor(tenantID, channel, shippingAddress, lines, nil, in.NoSplit)
			}
		} else {
			plan, err = resolveAllocationPlanFor(tenantID, channel, shippingAddress, lines, nil, in.NoSplit)
		}
		if err != nil {
			return "", err
		}
		// Stage 59.3: an owner's order is sourced only where that owner's own
		// stock covers it (engines/wms_owner_isolation.go).
		if plan != nil && strings.TrimSpace(in.OwnerID) != "" {
			if plan, err = OwnerCheckedPlan(tenantID, in.OwnerID, lines, plan); err != nil {
				return "", err
			}
		}
		if plan == nil || (in.NoSplit && plan.Split) {
			holdReason = HoldAllocationFailed
		}
	}

	orderStatus := "Reserved"
	lineStatus := "Reserved"
	if holdReason != "" {
		orderStatus = "On Hold"
		lineStatus = "Pending"
	}

	orderID := NewDocID("SO")
	var totalAmount float64
	for _, l := range lines {
		totalAmount += l.UnitPrice * float64(l.Qty)
	}

	orderDoc := map[string]interface{}{
		"code":             orderID,
		"channel":          channel,
		"channel_order_id": channelOrderID,
		"customer_name":    customerName,
		"shipping_address": in.ShippingAddress,
		"shipping_state":   in.ShippingState,
		"payment_status":   paymentStatus,
		"order_status":     orderStatus,
		"hold_reason":      holdReason,
		"hold_owner":       "",
		"total_amount":     totalAmount,
		"contains_bundles": len(bundleLines) > 0,
		"bundle_lines":     bundleLines,
		// Stage 88.3.1: Pending until someone accepts or rejects it.
		"acceptance_status": AcceptancePending,
	}
	if owner := strings.TrimSpace(in.OwnerID); owner != "" {
		orderDoc["owner_id"] = owner // Stage 59.2
	}
	if in.PickupStore != "" {
		orderDoc["pickup_store"] = in.PickupStore // 332.16
	}
	for k, v := range addressParts {
		orderDoc[k] = v // Stage 76.3
	}
	// Stage 76.11: the order's number comes from the SO series at the store
	// that fulfils it (the first allocated line's), else the store picked at
	// the top (337.1), else HQ.
	shipFrom := ""
	if plan != nil && len(plan.LineLocations) > 0 {
		shipFrom = plan.LineLocations[0]
	}
	issueNumberInto(orderDoc, tenantID, "SalesOrder", orderID, in.SessionStore, shipFrom)

	// Stage 41: clean the channel-supplied phone number and record which
	// country it belongs to.
	//
	// This path writes the document with a direct INSERT rather than going
	// through ValidateDocument, so it does not inherit the automatic phone
	// cleaning that every form-driven save gets - hence the explicit call.
	//
	// Note what is deliberately NOT here: any branch that rejects or holds the
	// order over the phone number. An unparseable or wrong-length number is
	// stored as cleaned as it can be, with whatever country could be resolved,
	// and the order proceeds. The three hold codes above are about whether the
	// order can be *fulfilled* (can we map the SKU, can we ship to the address,
	// has it been paid for); a contact number cannot answer any of those, so
	// making it a fourth gate would only ever block real revenue.
	if in.CustomerPhone != "" {
		p := NormalizeTenantPhone(tenantID, in.CustomerPhone)
		orderDoc["customer_phone"] = p.National
		// 215.15: and the number exactly as the channel sent it ("+91 98765
		// 43210", "0044 7700 900123"), so what the customer typed is never lost.
		// The bill takes BillPhone of the cleaned one.
		orderDoc["customer_phone_as_received"] = strings.TrimSpace(in.CustomerPhone)
		if p.CountryISO2 != "" {
			// customer_country is the targeting signal: an order placed from
			// outside the home market is identifiable here without re-parsing
			// the number, and stays identifiable if the tenant later changes
			// its own home country.
			orderDoc["customer_country"] = p.CountryISO2
		}
	}
	if ref := strings.TrimSpace(in.CustomerRef); ref != "" {
		orderDoc["customer_reference"] = ref // Stage 73.2.9, printed on its invoice
	}
	// Stage 148.3: the link to the Customer record (a name matching one
	// customer exactly, never a guess) and the terms that customer buys on.
	customerID := strings.TrimSpace(in.CustomerID)
	if customerID == "" {
		customerID = ResolveCustomerLink(tenantID, customerName)
	}
	if customerID != "" {
		orderDoc["customer_id"] = customerID
		if term := customerPaymentTerm(schema, customerID); term != "" {
			orderDoc["payment_term"] = term
		}
	}
	if brandWarning != "" {
		orderDoc["brand_warning"] = brandWarning
	}
	if ds != nil {
		orderDoc["dropship"] = "Yes" // Stage 148.32
	}
	if len(riskWhy) > 0 {
		orderDoc["risk_reasons"] = strings.Join(riskWhy, "; ") // 73.4.2.4
	}
	if holdReason != "" {
		orderDoc["hold_since"] = time.Now().UTC().Format(time.RFC3339)
		if holdReason == HoldMargin {
			orderDoc["hold_owner"] = marginApproverRole
		}
	}
	// 73.4.2.1: each line's promise (148.27), worked out before the order is
	// written so the order keeps its own promise date too.
	promises := make([]PromiseResult, len(lines))
	promiseSKUs := make([]string, len(lines))
	for i, l := range lines {
		loc := ""
		if plan != nil {
			loc = plan.LineLocations[i]
		}
		promiseSKUs[i] = l.SKU
		if p, perr := PromiseForLine(tenantID, l.SKU, float64(l.Qty), loc, channel); perr == nil {
			promises[i] = p
		}
	}
	if op := OrderPromise(promiseSKUs, promises); op.Date != "" || op.Reason != "" {
		orderDoc["promise_date"], orderDoc["promise_reason"] = op.Date, op.Reason
	}
	orderMarshaled, err := json.Marshal(orderDoc)
	if err != nil {
		return "", err
	}
	if _, err := db.DB.Exec(fmt.Sprintf(
		`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'SalesOrder', $2, $3, 'system')`, schema),
		orderID, orderMarshaled, orderStatus); err != nil {
		return "", err
	}

	if holdReason != "" {
		LogSystemError(tenantID, "", "Medium", "Order Engine / OMS", fmt.Sprintf("[ORDER-HOLD] order %s placed On Hold: %s", orderID, holdReason), "")
	}

	for i, l := range lines {
		lineID := fmt.Sprintf("%s-L%d", orderID, i+1)
		lineLocation := ""
		if plan != nil {
			lineLocation = plan.LineLocations[i]
		}
		lineDoc := map[string]interface{}{
			"code":                 lineID,
			"order_id":             orderID,
			"sku":                  l.SKU,
			"qty":                  l.Qty,
			"unit_price":           l.UnitPrice,
			"location_code":        lineLocation,
			"line_status":          lineStatus,
			"bundle_sku":           l.BundleSKU,
			"bundle_quantity":      l.BundleQuantity,
			"bundle_component_qty": l.BundleComponentQuantity,
			"bundle_pricing_mode":  l.BundlePricingMode,
		}
		stampB2BLine(lineDoc, priceNotes, i, l)
		stampLineDiscounts(lineDoc, l) // 346.7
		if l.ChannelLineID != "" {
			lineDoc["channel_line_id"] = l.ChannelLineID // 402.1
		}
		// Stage 148.27: the promise, when the setting is on (reads only; nothing reserved).
		if p := promises[i]; p.Date != "" || p.Reason != "" {
			lineDoc["promise_date"], lineDoc["promise_reason"] = p.Date, p.Reason
		}
		ds.markLine(lineDoc, l.SKU) // Stage 148.32
		lineMarshaled, err := json.Marshal(lineDoc)
		if err != nil {
			return "", err
		}
		if _, err := db.DB.Exec(fmt.Sprintf(
			`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'SalesOrderLine', $2, $3, 'system')`, schema),
			lineID, lineMarshaled, lineStatus); err != nil {
			return "", err
		}

		if holdReason == "" && ds == nil { // Stage 148.32: the vendor ships a drop-ship line
			// Stage 35.3.7: the reservation names the line it backs, so releasing
			// this line later releases exactly this row rather than the oldest
			// row that happens to match on (sku, location, quantity).
			if _, err := CreateReservation(tenantID, l.SKU, lineLocation, l.Qty, "Online", 0,
				ReservationAttribution{OrderID: orderID, LineID: lineID}); err != nil {
				return "", fmt.Errorf("failed to reserve stock for SKU %s: %v", l.SKU, err)
			}
		}
	}

	// Stage 26.12.10: fire the order-placed notification either way, plus a
	// distinct on-hold one when validation/allocation didn't clear.
	DispatchNotification(tenantID, "Order Placed", orderID, map[string]string{"order_status": orderStatus})
	if holdReason != "" {
		DispatchNotification(tenantID, "Order On Hold", orderID, map[string]string{"hold_reason": holdReason})
	}
	if ds != nil && holdReason == "" { // Stage 148.32: the Draft PO to the vendor, to the customer's address
		if _, perr := raiseDropShipPOs(tenantID, orderID, "system"); perr != nil {
			LogSystemError(tenantID, "", "Medium", "Drop-ship", fmt.Sprintf("order %s: the PO could not be raised: %v", orderID, perr), "")
		}
	}

	// Stage 88.3.1 (D12): staff-keyed orders skip Pending. A failure here
	// leaves the order at Pending rather than failing a create that succeeded.
	if in.SkipPending && orderStatus == "Reserved" {
		if _, err := AcceptPendingOrder(tenantID, orderID, in.AcceptedBy); err != nil {
			log.Printf("[OMS] order %s created but not released to Pick: %v", orderID, err)
		}
	}
	return orderID, nil
}

// GetOrderStatus returns a SalesOrder's current order_status/hold_reason -
// exported so callers like the release-hold HTTP handler can report what
// actually happened (ReleaseOrderHold itself doesn't error just because the
// order stayed On Hold; the caller needs the resulting state to tell those
// two outcomes apart).
func GetOrderStatus(tenantID, orderID string) (orderStatus, holdReason string, err error) {
	_, orderData, err := fetchSalesOrder(tenantID, orderID)
	if err != nil {
		return "", "", err
	}
	orderStatus, _ = orderData["order_status"].(string)
	holdReason, _ = orderData["hold_reason"].(string)
	return orderStatus, holdReason, nil
}

// fetchSalesOrder loads a SalesOrder's raw fields needed by the hold/cancel
// engine functions below - a small local read helper, not a generic getter,
// since callers each need a different subset and none of this needs to be
// public.
func fetchSalesOrder(tenantID, orderID string) (schema string, orderData map[string]interface{}, err error) {
	schema, err = db.GetTenantSchema(tenantID)
	if err != nil {
		return "", nil, err
	}
	var dataBytes []byte
	err = db.DB.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'SalesOrder' AND id = $1 AND deleted_at IS NULL`, schema),
		orderID).Scan(&dataBytes)
	if err != nil {
		return "", nil, fmt.Errorf("order %s not found: %v", orderID, err)
	}
	if err := json.Unmarshal(dataBytes, &orderData); err != nil {
		return "", nil, err
	}
	return schema, orderData, nil
}

// PlaceOrderHold is the Hold engine's manual entry point (a CS agent placing
// an order on hold, as opposed to CreateSalesOrder's automatic validation-
// failure hold) - requires an Active ReasonCode (Stage 26.12.9) in the
// 'Hold' category, per the blueprint's "mandatory reason codes" requirement.
func PlaceOrderHold(tenantID, orderID, reasonCode, owner string) error {
	schema, orderData, err := fetchSalesOrder(tenantID, orderID)
	if err != nil {
		return err
	}
	if err := requireActiveReasonCode(tenantID, reasonCode, "Hold"); err != nil {
		return err
	}
	// The same gate every other order mutation uses: a terminal order, or a
	// released one whose pick tasks are already out, cannot be put on hold.
	if current, _ := orderData["order_status"].(string); current != "" {
		if err := orderMutationAllowed(tenantID, current, "Hold"); err != nil {
			return err
		}
	}

	if strField(orderData, "hold_reason") == HoldCredit && strField(orderData, "order_status") == "On Hold" {
		return &ValidationError{Code: "ORDERM-0980", SubFor: "SalesOrder", Message: "this order is on Credit hold - it is released by approving its release request"}
	}
	if strField(orderData, "hold_reason") == HoldMargin && strField(orderData, "order_status") == "On Hold" {
		return errMarginHold
	}
	orderData["order_status"] = "On Hold"
	orderData["hold_reason"] = reasonCode
	orderData["hold_owner"] = owner
	orderData["hold_since"] = time.Now().UTC().Format(time.RFC3339)
	marshaled, err := json.Marshal(orderData)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = 'On Hold', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $2`, schema),
		marshaled, orderID)
	return err
}

// ReleaseOrderHold re-runs the exact same validateOrderChain CreateSalesOrder
// used, per the design note's "hold-release re-runs the same validation
// chain rather than a bespoke resume path". If the order is now clean, it
// runs the Allocation/Sourcing Engine (ResolveAllocationPlan, Stage 26.12.2)
// and reserves stock for every line still Pending (a line already Reserved/
// Dispatched/Cancelled/Returned is left untouched - this only ever fires for
// a hold placed before reservation). If validation is still failing,
// hold_reason is updated to whatever check now fails (which may differ from
// the original reason). If validation passes but no allocation plan can be
// found either, hold_reason becomes HoldAllocationFailed instead. Either way
// the order stays On Hold.
func ReleaseOrderHold(tenantID, orderID string) error {
	return releaseOrderHoldBy(tenantID, orderID, false, "")
}

// ReleaseOrderHoldAs is ReleaseOrderHold by a named person, who is recorded
// when the release clears a risk hold (73.4.2.4).
func ReleaseOrderHoldAs(tenantID, orderID, userID string) error {
	return releaseOrderHoldBy(tenantID, orderID, false, userID)
}

// releaseOrderHold is the release; viaMargin is true only for ReleaseMarginHold.
func releaseOrderHold(tenantID, orderID string, viaMargin bool) error {
	return releaseOrderHoldBy(tenantID, orderID, viaMargin, "")
}

func releaseOrderHoldBy(tenantID, orderID string, viaMargin bool, by string) error {
	return releaseOrderHoldWith(tenantID, orderID, viaMargin, by, false)
}

// releaseOrderHoldWith is the release. auto is true only for the automatic
// retry of orders waiting for stock (332.3): it never places the order at a
// store that rejected it. A person's release may choose any store and clears
// the "waiting for a person" mark a hop left.
func releaseOrderHoldWith(tenantID, orderID string, viaMargin bool, by string, auto bool) error {
	schema, orderData, err := fetchSalesOrder(tenantID, orderID)
	if err != nil {
		return err
	}
	if orderData["order_status"] != "On Hold" {
		return fmt.Errorf("order %s is not On Hold", orderID)
	}
	if strField(orderData, "hold_reason") == HoldCredit {
		return &ValidationError{Code: "ORDERM-0980", SubFor: "SalesOrder", Message: "this order is on Credit hold - it is released by approving its release request"}
	}
	if !viaMargin && strField(orderData, "hold_reason") == HoldMargin {
		return errMarginHold // 148.26: a Store Manager releases it, with a reason
	}
	// Only an order a store's reject put on hold goes back to Pick by itself;
	// any other hold (an edit's payment hold, say) waits for its release.
	hopHeld := orderData["hop_held"] == true
	var exclude map[string]bool
	if auto {
		if exclude, err = rejectedStores(db.DB, schema, orderID); err != nil {
			return err
		}
	} else {
		delete(orderData, "route_by_person")
		delete(orderData, "route_note")
	}

	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT id, data FROM %s.documents WHERE doctype = 'SalesOrderLine' AND data->>'order_id' = $1 AND deleted_at IS NULL`, schema),
		orderID)
	if err != nil {
		return err
	}
	type lineRow struct {
		id   string
		data map[string]interface{}
	}
	var lineRows []lineRow
	for rows.Next() {
		var id string
		var dataBytes []byte
		if err := rows.Scan(&id, &dataBytes); err != nil {
			rows.Close()
			return err
		}
		var d map[string]interface{}
		if err := json.Unmarshal(dataBytes, &d); err != nil {
			rows.Close()
			return err
		}
		lineRows = append(lineRows, lineRow{id: id, data: d})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	lines := make([]SalesOrderLineInput, len(lineRows))
	for i, lr := range lineRows {
		sku, _ := lr.data["sku"].(string)
		unitPrice, _ := lr.data["unit_price"].(float64)
		qty := 0
		switch v := lr.data["qty"].(type) {
		case float64:
			qty = int(v)
		case int:
			qty = v
		}
		lines[i] = SalesOrderLineInput{SKU: sku, Qty: qty, UnitPrice: unitPrice}
	}

	shippingAddress := ShippingAddressText(orderData) // Stage 76.3: line 1 plus its parts
	paymentStatus, _ := orderData["payment_status"].(string)
	holdReason, err := validateOrderChain(tenantID, shippingAddress, paymentStatus, lines)
	if err != nil {
		return err
	}

	if holdReason != "" {
		orderData["hold_reason"] = holdReason
		marshaled, err := json.Marshal(orderData)
		if err != nil {
			return err
		}
		_, err = db.DB.Exec(fmt.Sprintf(
			`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $2`, schema),
			marshaled, orderID)
		return err
	}

	// 73.4.2.4: a risk-flagged order is looked at by a person before it
	// reserves. Releasing another hold first moves it to the risk hold;
	// releasing the risk hold clears it, once.
	if strField(orderData, "risk_reasons") != "" && strField(orderData, "risk_cleared_at") == "" {
		if strField(orderData, "hold_reason") != HoldFraudRisk {
			orderData["hold_reason"] = HoldFraudRisk
			marshaled, err := json.Marshal(orderData)
			if err != nil {
				return err
			}
			_, err = db.DB.Exec(fmt.Sprintf(
				`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $2`, schema),
				marshaled, orderID)
			return err
		}
		orderData["risk_cleared_at"] = time.Now().UTC().Format(time.RFC3339)
		orderData["risk_cleared_by"] = by
		LogAuditEvent(tenantID, by, "ORDER_RISK_RELEASED", "SUCCESS", orderID+": "+strField(orderData, "risk_reasons"))
	}

	// Only lines still Pending need (re-)allocation - a line already
	// Reserved/Dispatched/Cancelled/Returned is untouched, same scope the
	// original single-location version of this loop already had.
	var pendingIdx []int
	var pendingLines []SalesOrderLineInput
	for i, lr := range lineRows {
		if lr.data["line_status"] != "Pending" {
			continue
		}
		pendingIdx = append(pendingIdx, i)
		pendingLines = append(pendingLines, lines[i])
	}

	if len(pendingLines) > 0 {
		channel, _ := orderData["channel"].(string)
		var plan *AllocationPlan
		if fba := strField(orderData, "fba_location"); fba != "" {
			plan, err = fbaLocationPlan(schema, fba, pendingLines) // 402.9: Amazon's stock only
		} else {
			plan, err = resolveAllocationPlanScoped(tenantID, channel, shippingAddress, pendingLines, exclude)
		}
		if err != nil {
			return err
		}
		// 73.B.6: a held order re-allocates on its owner's stock only, as at
		// first allocation (59.3).
		if plan, err = OwnerCheckedPlan(tenantID, strField(orderData, "owner_id"), pendingLines, plan); err != nil {
			return err
		}
		if plan == nil {
			orderData["hold_reason"] = HoldAllocationFailed
			marshaled, err := json.Marshal(orderData)
			if err != nil {
				return err
			}
			_, err = db.DB.Exec(fmt.Sprintf(
				`UPDATE %s.documents SET data = $1, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $2`, schema),
				marshaled, orderID)
			return err
		}

		for j, idx := range pendingIdx {
			lr := lineRows[idx]
			lineLocation := plan.LineLocations[j]
			if _, err := CreateReservation(tenantID, pendingLines[j].SKU, lineLocation, pendingLines[j].Qty, "Online", 0,
				ReservationAttribution{OrderID: orderID, LineID: lr.id}); err != nil {
				return fmt.Errorf("failed to reserve stock for SKU %s: %v", pendingLines[j].SKU, err)
			}
			lr.data["line_status"] = "Reserved"
			lr.data["location_code"] = lineLocation
			lineMarshaled, err := json.Marshal(lr.data)
			if err != nil {
				return err
			}
			if _, err := db.DB.Exec(fmt.Sprintf(
				`UPDATE %s.documents SET data = $1, status = 'Reserved', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrderLine' AND id = $2`, schema),
				lineMarshaled, lr.id); err != nil {
				return err
			}
		}
	}

	orderData["order_status"] = "Reserved"
	orderData["hold_reason"] = ""
	orderData["hold_owner"] = ""
	orderData["hold_since"] = ""
	delete(orderData, "hop_held")
	marshaled, err := json.Marshal(orderData)
	if err != nil {
		return err
	}
	if _, err = db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = 'Reserved', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $2`, schema),
		marshaled, orderID); err != nil {
		return err
	}
	// 332.9: an order that was already with Pick (a store rejected it and it
	// waited for stock) goes straight back to Pick.
	if hopHeld {
		if _, _, err := ReleaseOrderToFulfillment(tenantID, orderID, firstNonEmpty(by, "system")); err != nil {
			LogSystemError(tenantID, "", "Medium", "Omnichannel / OMS", fmt.Sprintf("[332.9] order %s placed again but not sent back to pick: %v", orderID, err), "")
		}
	}
	if strField(orderData, "fba_location") != "" { // 402.9: Amazon shipped it; book it shipped
		return shipFBAOrder(tenantID, schema, orderID)
	}
	return nil
}

// CancelOrder is the stage-gated cancellation matrix's enforcement point
// (§12: "forbids cancellation once Shipped/Delivered/Closed/Cancelled") -
// isCancellationBlocked checks the configurable StatusTransitionRule master
// first, falling back to that same hardcoded blocklist. Requires a mandatory
// Active ReasonCode in the 'Cancellation' category. Releases reservations
// only for lines still Pending/Reserved (§12: "releases reservations only
// for lines still Reserved/Allocated") - a Dispatched/Cancelled/Returned
// line is left alone.
// Stage 35.4.5 added the optional trailing userID and the two cascades at the
// end. Variadic so the four existing call sites needed no change; the actor
// only reaches the audit log, which previously recorded a cancellation with no
// attribution at all.
func CancelOrder(tenantID, orderID, reasonCode string, actor ...string) error {
	userID := "system"
	if len(actor) > 0 && strings.TrimSpace(actor[0]) != "" {
		userID = actor[0]
	}
	schema, orderData, err := fetchSalesOrder(tenantID, orderID)
	if err != nil {
		return err
	}
	orderStatus, _ := orderData["order_status"].(string)

	blocked, err := isCancellationBlocked(tenantID, orderStatus)
	if err != nil {
		return err
	}
	if blocked {
		return fmt.Errorf("order %s cannot be cancelled from status %q", orderID, orderStatus)
	}
	if err := requireActiveReasonCode(tenantID, reasonCode, "Cancellation"); err != nil {
		return err
	}
	if err := cancelDropShipOrder(tenantID, schema, orderID, orderData); err != nil { // Stage 148.32
		return err
	}
	if orderStatus == OrderStatusReleased {
		if err := cancelReleasedOrderTasks(tenantID, schema, orderID, reasonCode, userID); err != nil {
			return err
		}
	}

	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT id, data FROM %s.documents WHERE doctype = 'SalesOrderLine' AND data->>'order_id' = $1 AND deleted_at IS NULL`, schema),
		orderID)
	if err != nil {
		return err
	}
	type lineRow struct {
		id   string
		data map[string]interface{}
	}
	var lineRows []lineRow
	for rows.Next() {
		var id string
		var dataBytes []byte
		if err := rows.Scan(&id, &dataBytes); err != nil {
			rows.Close()
			return err
		}
		var d map[string]interface{}
		if err := json.Unmarshal(dataBytes, &d); err != nil {
			rows.Close()
			return err
		}
		lineRows = append(lineRows, lineRow{id: id, data: d})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, lr := range lineRows {
		lineStatus, _ := lr.data["line_status"].(string)
		if lineStatus == "Pending" || lineStatus == "Reserved" {
			if lineStatus == "Reserved" {
				sku, _ := lr.data["sku"].(string)
				locationCode, _ := lr.data["location_code"].(string)
				qty := 0
				switch v := lr.data["qty"].(type) {
				case float64:
					qty = int(v)
				case int:
					qty = v
				}
				// Stage 135.6: release the line's reservation row and its
				// reserved count together. Lowering the count alone left the
				// row behind; once the line read Cancelled the sweeper took
				// it as orphaned and lowered reserved a second time, eating
				// other orders' reservations.
				if err := releaseLineReservationAtLocation(schema, sku, locationCode, qty, lr.id); err != nil {
					return err
				}
			}
			lr.data["line_status"] = "Cancelled"
			lineMarshaled, err := json.Marshal(lr.data)
			if err != nil {
				return err
			}
			if _, err := db.DB.Exec(fmt.Sprintf(
				`UPDATE %s.documents SET data = $1, status = 'Cancelled', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrderLine' AND id = $2`, schema),
				lineMarshaled, lr.id); err != nil {
				return err
			}
		}
	}

	orderData["order_status"] = "Cancelled"
	orderData["hold_reason"] = ""
	orderData["hold_owner"] = ""
	orderData["hold_since"] = ""
	orderData["cancel_reason"] = reasonCode
	marshaled, err := json.Marshal(orderData)
	if err != nil {
		return err
	}
	if _, err := db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = 'Cancelled', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $2`, schema),
		marshaled, orderID); err != nil {
		return err
	}

	// Stage 35.4.5. Both cascades run only after the order is durably
	// Cancelled, so a failure here leaves a cancelled order with its financial
	// reversal outstanding - visible and fixable - rather than a live order
	// that has already been credited.
	//
	// Packages first: a Draft package left behind still looks bookable, and a
	// booking against it would ship goods for an order nobody will pay for.
	if err := cancelShippingPackagesForOrder(tenantID, schema, orderID, reasonCode, userID); err != nil {
		return err
	}
	// Then the credit. A no-op for the ordinary case of an order cancelled
	// before it was ever invoiced, which is why it is safe on every path.
	if _, err := IssueCancellationCreditNotes(tenantID, orderID, reasonCode, userID); err != nil {
		return fmt.Errorf("order %s was cancelled but its credit note could not be raised: %v", orderID, err)
	}

	DispatchNotification(tenantID, "Order Cancelled", orderID, map[string]string{"reason_code": reasonCode})
	// Stage 99.6.2: a cancellation made here reaches Shopify (one Shopify made
	// is not sent back).
	if userID != shopifyActor {
		queueShopifyStatus(tenantID, schema, orderID, "Cancelled", "", "", nil, "cancel")
	}
	return nil
}

// requireActiveReasonCode validates a mandatory reason code against Stage
// 26.12.9's ReasonCode master - must exist, be Active, and match the
// expected category (Hold/Cancellation), per the blueprint's "mandatory
// reason codes" requirement for both hold and cancel actions.
func requireActiveReasonCode(tenantID, reasonCode, expectedCategory string) error {
	if reasonCode == "" {
		return fmt.Errorf("a reason code is required")
	}
	// Stage 74.1.1: the one check - status, category and effective dates.
	if _, err := ResolveReasonCode(tenantID, reasonCode, expectedCategory); err != nil {
		var verr *ValidationError
		if errors.As(err, &verr) {
			return fmt.Errorf("%s", verr.Message)
		}
		return err
	}
	return nil
}
