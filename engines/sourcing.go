package engines

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"
)

// FindBestFulfillmentNode resolves the location node with the highest ATS stock for all requested items
func FindBestFulfillmentNode(tenantID string, items []map[string]interface{}) (string, error) {
	loc, err := coveringFulfillmentNode(tenantID, items)
	if err != nil || loc != "" {
		return loc, err
	}
	// OMNI-0247 (Stage 25.6): "No fulfillment node available" - the
	// catalog marks this Blocking:true, but this function's own
	// existing design deliberately never rejects an order for lack of
	// stock (same "don't reverse an already-deliberate workflow
	// decision" reasoning as SALESP-0123/MOBILE-0176) - it always
	// returns a usable node (HO) for the caller to route to and let a
	// human decide backorder/split/cancel. Log-only, not a rejection.
	LogSystemError(tenantID, "", "Medium", "Omnichannel / OMS", "[OMNI-0247] no store/warehouse had sufficient ATS for the requested items - falling back to HO", "")
	return "HO", nil
}

// coveringFulfillmentNode is the store with the highest ATS that covers
// every item, or "" when none does.
func coveringFulfillmentNode(tenantID string, items []map[string]interface{}) (string, error) {
	return coveringFulfillmentNodeExcept(tenantID, items, nil)
}

// coveringFulfillmentNodeExcept is coveringFulfillmentNode without the stores
// in exclude (332.1: a hop never returns to a store that rejected the order).
// Ties go to the lower location code.
func coveringFulfillmentNodeExcept(tenantID string, items []map[string]interface{}, exclude map[string]bool) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}

	// 1. Fetch all availability records for these SKUs
	if len(items) == 0 {
		return "", errors.New("no items specified for sourcing")
	}

	// Query unique locations
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT DISTINCT location_code 
		FROM %s.inventory_availability ORDER BY location_code`, schema))
	if err != nil {
		return "", err
	}
	defer rows.Close()

	var locations []string
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err == nil {
			locations = append(locations, loc)
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	rows.Close()

	bestLocation := ""
	maxTotalATS := -1

	// 2. Evaluate each location node
	for _, loc := range locations {
		if exclude[loc] {
			continue
		}
		hasAllItems := true
		totalATS := 0

		for _, item := range items {
			sku, _ := item["sku"].(string)
			reqQty, _ := item["qty"].(int)

			var available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held int
			err = db.DB.QueryRow(fmt.Sprintf(`
				SELECT available, reserved, safety_stock, blocked, qc_hold, damaged, channel_buffer, hold_qty
				FROM %s.inventory_availability
				WHERE sku = $1 AND location_code = $2`, schema), sku, loc).Scan(&available, &reserved, &safetyStock, &blocked, &qcHold, &damaged, &channelBuffer, &held)
			if err == sql.ErrNoRows {
				hasAllItems = false
				break
			} else if err != nil {
				return "", err
			}

			ats := computeATS(atsPolicyFor(schema), available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held)
			// Stage 59.3: an item naming its owner counts only that owner's stock.
			if owner, _ := item["owner_id"].(string); owner != "" {
				ats = OwnerCappedATS(tenantID, sku, loc, owner, ats)
			}
			if ats < reqQty {
				hasAllItems = false
				break
			}
			totalATS += ats
		}

		if hasAllItems && totalATS > maxTotalATS {
			maxTotalATS = totalATS
			bestLocation = loc
		}
	}

	return bestLocation, nil
}

// AllocationPlan is the outcome of running Stage 26.12.9's configured
// AllocationRule chain against a set of order lines (Stage 26.12.2). LineLocations
// is index-aligned with the input lines - every entry is the same location
// code unless Split is true (only the "Split Shipment" strategy can produce
// more than one distinct location; every other strategy requires a single
// location to cover every line or it doesn't produce a plan at all).
type AllocationPlan struct {
	LineLocations []string
	Strategy      string // which AllocationRule.strategy produced this plan, or "Default" for the no-rules-configured fallback
	Split         bool
}

// candidateLocation is one location node with enough ATS to cover every
// requested line by itself, plus the per-strategy signals (total ATS,
// oldest stock-touch time) needed to rank candidates without re-scanning
// inventory_availability once per strategy.
type candidateLocation struct {
	code          string
	totalATS      int
	oldestUpdated time.Time
	lineATS       []int // 332.12: each item's ATS here, in items order
}

// qualifyingLocations is FindBestFulfillmentNode's own per-location ATS scan
// (engines/sourcing.go:11), factored out so every single-location allocation
// strategy below shares one implementation instead of repeating it. Unlike
// FindBestFulfillmentNode, it does not fall back to "HO" - it simply returns
// every location that can cover all of items by itself (possibly none).
func qualifyingLocations(schema string, items []map[string]interface{}) ([]candidateLocation, error) {
	return qualifyingLocationsFor(schema, items, nil)
}

// qualifyingLocationsFor is qualifyingLocations plus the Stage 146.4.4 ship-from
// limits for the order in sc (nil: none, today's behaviour).
func qualifyingLocationsFor(schema string, items []map[string]interface{}, sc *sourceScope) ([]candidateLocation, error) {
	// 332.1: ordered, so equal candidates always resolve to the lower code.
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT DISTINCT location_code FROM %s.inventory_availability ORDER BY location_code`, schema))
	if err != nil {
		return nil, err
	}
	var locs []string
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err == nil && (sc == nil || !sc.exclude[loc]) {
			locs = append(locs, loc)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var candidates []candidateLocation
	for _, loc := range locs {
		hasAll := true
		totalATS := 0
		var lineATS []int
		var oldest time.Time
		for _, item := range items {
			sku, _ := item["sku"].(string)
			reqQty, _ := item["qty"].(int)

			var available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held int
			var updatedAt time.Time
			err := db.DB.QueryRow(fmt.Sprintf(`
				SELECT available, reserved, safety_stock, blocked, qc_hold, damaged, channel_buffer, hold_qty, updated_at
				FROM %s.inventory_availability
				WHERE sku = $1 AND location_code = $2`, schema), sku, loc,
			).Scan(&available, &reserved, &safetyStock, &blocked, &qcHold, &damaged, &channelBuffer, &held, &updatedAt)
			if err == sql.ErrNoRows {
				hasAll = false
				break
			} else if err != nil {
				return nil, err
			}

			ats := computeATS(atsPolicyFor(schema), available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held)
			if ats < reqQty {
				hasAll = false
				break
			}
			totalATS += ats
			lineATS = append(lineATS, ats)
			if oldest.IsZero() || updatedAt.Before(oldest) {
				oldest = updatedAt
			}
		}
		if hasAll {
			candidates = append(candidates, candidateLocation{code: loc, totalATS: totalATS, oldestUpdated: oldest, lineATS: lineATS})
		}
	}
	return applyShipLimits(schema, candidates, sc)
}

// singleLocationHighestATS is the pre-26.12.2 default strategy, re-expressed
// over qualifyingLocations so it composes with the other strategies below.
func singleLocationHighestATS(schema string, items []map[string]interface{}, sc *sourceScope) (string, bool, error) {
	cands, err := qualifyingLocationsFor(schema, items, sc)
	if err != nil {
		return "", false, err
	}
	best := ""
	bestATS := -1
	for _, c := range cands {
		if c.totalATS > bestATS {
			bestATS = c.totalATS
			best = c.code
		}
	}
	return best, best != "", nil
}

// singleLocationOldestStock picks the qualifying location whose relevant
// stock rows were least recently touched, i.e. have been sitting longest -
// inventory_availability has no per-batch received-date, so updated_at is
// the closest proxy available today (same "proxy, not a real port" caveat
// the design note gives Nearest Pincode's own distance calculation, see
// docs/product/research/oms-benchmark.md §12).
func singleLocationOldestStock(schema string, items []map[string]interface{}, sc *sourceScope) (string, bool, error) {
	cands, err := qualifyingLocationsFor(schema, items, sc)
	if err != nil {
		return "", false, err
	}
	best := ""
	var bestTime time.Time
	for _, c := range cands {
		if best == "" || c.oldestUpdated.Before(bestTime) {
			best = c.code
			bestTime = c.oldestUpdated
		}
	}
	return best, best != "", nil
}

// singleLocationLowestWorkload picks the qualifying location with the fewest
// open FulfillmentTask rows (openTaskCounts: not Dispatched, Rejected or
// Cancelled - 332.12 stopped counting a cancelled order's task as work) as a
// workload proxy.
func singleLocationLowestWorkload(schema string, items []map[string]interface{}, sc *sourceScope) (string, bool, error) {
	cands, err := qualifyingLocationsFor(schema, items, sc)
	if err != nil {
		return "", false, err
	}
	codes := make([]string, len(cands))
	for i, c := range cands {
		codes[i] = c.code
	}
	open, err := openTaskCounts(schema, codes)
	if err != nil {
		return "", false, err
	}
	best := ""
	bestWorkload := -1
	for _, c := range cands {
		workload := open[c.code]
		if best == "" || workload < bestWorkload {
			best = c.code
			bestWorkload = workload
		}
	}
	return best, best != "", nil
}

// singleLocationNearestPincode uses abs(orderPincode-locationPincode) as a
// distance proxy, per the design note's own validated shape (§12: "a real
// geo/zone lookup would be a genuine improvement, not just a port"). Returns
// ok=false (not an error) whenever the order has no pincode-shaped token in
// its shipping address or no qualifying location has a Location.pincode set
// - either way this strategy simply can't run, so the caller falls through
// to the next configured rule rather than failing the whole allocation.
func singleLocationNearestPincode(schema, shippingAddress string, items []map[string]interface{}, sc *sourceScope) (string, bool, error) {
	match := pincodeShapeRe.FindString(shippingAddress)
	if match == "" {
		return "", false, nil
	}
	if _, err := strconv.Atoi(match); err != nil {
		return "", false, nil
	}

	cands, err := qualifyingLocationsFor(schema, items, sc)
	if err != nil {
		return "", false, err
	}
	codes := make([]string, len(cands))
	for i, c := range cands {
		codes[i] = c.code
	}
	best, err := nearestLocationByPincode(schema, match, codes)
	return best, best != "", err
}

// nearestLocationByPincode ranks location codes by distance from a PIN and
// returns the nearest one that has a Location.pincode, or "". Shared by order
// sourcing and return routing (140.14.6) so both rank the same way.
func nearestLocationByPincode(schema, match string, codes []string) (string, error) {
	if _, err := strconv.Atoi(match); err != nil {
		return "", nil
	}
	pins := map[string]string{}
	for _, code := range codes {
		var locPincode sql.NullString
		err := db.DB.QueryRow(fmt.Sprintf(
			`SELECT data->>'pincode' FROM %s.documents WHERE doctype = 'Location' AND id = $1 AND deleted_at IS NULL`, schema),
			code).Scan(&locPincode)
		if err != nil && err != sql.ErrNoRows {
			return "", err
		}
		if locPincode.Valid && locPincode.String != "" {
			pins[code] = locPincode.String
		}
	}
	// Stage 146.4.4: real distance when the admin-imported PIN master knows the
	// order's PIN and every candidate's; otherwise today's PIN difference.
	dist, err := pinDistances(schema, match, pins)
	if err != nil {
		return "", err
	}
	best := ""
	bestDist := math.MaxFloat64
	for _, code := range codes {
		d, ok := dist[code]
		if !ok {
			continue
		}
		if best == "" || d < bestDist {
			best = code
			bestDist = d
		}
	}
	return best, nil
}

// splitShipmentPlan is the only strategy allowed to spread lines across more
// than one location: each line is sourced independently (highest-ATS among
// that line's own qualifying locations), so it can succeed even when no
// single location covers every line. ok=false only when at least one line
// has no qualifying location anywhere.
func splitShipmentPlan(schema string, lines []SalesOrderLineInput, sc *sourceScope) (*AllocationPlan, bool, error) {
	lineLocations := make([]string, len(lines))
	distinct := map[string]bool{}
	for i, l := range lines {
		item := []map[string]interface{}{{"sku": l.SKU, "qty": l.Qty}}
		cands, err := qualifyingLocationsFor(schema, item, sc)
		if err != nil {
			return nil, false, err
		}
		if len(cands) == 0 {
			return nil, false, nil
		}
		best := cands[0]
		for _, c := range cands[1:] {
			if c.totalATS > best.totalATS {
				best = c
			}
		}
		lineLocations[i] = best.code
		distinct[best.code] = true
	}
	return &AllocationPlan{LineLocations: lineLocations, Strategy: "Split Shipment", Split: len(distinct) > 1}, true, nil
}

// uniformPlan wraps a single location as the plan for every line - the
// result shape every single-location strategy above produces.
func uniformPlan(location, strategy string, n int) *AllocationPlan {
	locs := make([]string, n)
	for i := range locs {
		locs[i] = location
	}
	return &AllocationPlan{LineLocations: locs, Strategy: strategy, Split: false}
}

// ResolveAllocationPlan is the Allocation/Sourcing Engine (Stage 26.12.2):
// runs every Active AllocationRule (Stage 26.12.9) scoped to channel (or the
// global blank-channel rules) in ascending priority order, trying each rule's
// configured strategy until one produces a usable plan - the first rule to
// succeed wins, matching the checklist's own "priority-ordered" wording. A
// "Manual" rule always fails to produce a plan and stops the search
// immediately without trying lower-priority rules (it means "route this
// channel's orders to a human," not "skip me if I don't fit" - configure it
// as the lowest-priority catch-all so richer rules get a chance first).
//
// Falls back to the pre-26.12.2 Highest ATS single-node behavior
// (coveringFulfillmentNode; since 73.4.2.2 no plan, so a backorder, when no
// store covers the order) when no AllocationRule row is configured at all, so a tenant that hasn't touched
// the new master keeps today's exact out-of-the-box behavior - same
// "usable before any admin config" precedent as isCancellationBlocked's own
// fallback (engines/orders.go). Once at least one rule IS configured,
// exhausting every rule without a plan returns (nil, nil) instead of ever
// falling back to HO - the allocation-exception case; CreateSalesOrder/
// ReleaseOrderHold (engines/orders.go) hold the order with
// HoldAllocationFailed rather than this function itself erroring, mirroring
// validateOrderChain's "return a routable code, don't reject" contract. The
// resulting On Hold queue (SalesOrder rows with hold_reason=ALLOCATION_FAILED)
// *is* the "allocation exception queue" the checklist item calls for - no
// separate table needed, same "reuse the doctype list view" precedent Stage
// 26.12.1's hold routing and 26.12.7's planned exception dashboard both use.
func ResolveAllocationPlan(tenantID, channel, shippingAddress string, lines []SalesOrderLineInput) (*AllocationPlan, error) {
	return resolveAllocationPlanScoped(tenantID, channel, shippingAddress, lines, nil)
}

// resolveAllocationPlanScoped is ResolveAllocationPlan without the stores in
// exclude (332.1). Placement, a hop and the route preview all run it, so one
// rule chain and one set of ship-from limits decide every store choice.
func resolveAllocationPlanScoped(tenantID, channel, shippingAddress string, lines []SalesOrderLineInput, exclude map[string]bool) (*AllocationPlan, error) {
	return resolveAllocationPlanFor(tenantID, channel, shippingAddress, lines, exclude, false)
}

// channelShipOnly adds to exclude every stock location a Shopify channel
// under One location did not tick (407.1): Shopify shows those stores' stock
// added up, so only they ship its orders. Placement, a hop, a release from
// hold and the route preview all pass through resolveAllocationPlanFor, so
// one check covers them. Any other channel gets exclude back as it was; the
// caller's map is never changed.
func channelShipOnly(schema, channel string, exclude map[string]bool) (map[string]bool, error) {
	if strings.TrimSpace(channel) == "" {
		return exclude, nil
	}
	// A store is ticked by its record id; stock rows may carry its code.
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT l.id, COALESCE(l.data->>'code', '')
		FROM %[1]s.documents c
		JOIN %[1]s.documents l ON l.doctype = 'Location' AND l.id IN (SELECT jsonb_array_elements_text(c.data->'shopify'->'one_stores'))
		WHERE c.doctype = 'Channel' AND c.id = $1 AND c.data->'shopify'->>'stock_layout' = $2
		  AND jsonb_typeof(c.data->'shopify'->'one_stores') = 'array'`, schema), channel, ShopifyLayoutOne)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for rows.Next() {
		var id, code string
		if err := rows.Scan(&id, &code); err != nil {
			rows.Close()
			return nil, err
		}
		allowed[id] = true
		if code != "" {
			allowed[code] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(allowed) == 0 {
		return exclude, nil
	}
	locs, err := db.DB.Query(fmt.Sprintf(`SELECT DISTINCT location_code FROM %s.inventory_availability`, schema))
	if err != nil {
		return nil, err
	}
	defer locs.Close()
	out := map[string]bool{}
	for k, v := range exclude {
		out[k] = v
	}
	for locs.Next() {
		var loc string
		if err := locs.Scan(&loc); err != nil {
			return nil, err
		}
		if !allowed[loc] {
			out[loc] = true
		}
	}
	return out, locs.Err()
}

// resolveAllocationPlanFor is resolveAllocationPlanScoped for an order that
// must ship in one parcel when noSplit (332.12): Best Score weighs only
// single-store plans, and a split plan from any rule falls through to the
// next rule instead of holding the order.
func resolveAllocationPlanFor(tenantID, channel, shippingAddress string, lines []SalesOrderLineInput, exclude map[string]bool, noSplit bool) (*AllocationPlan, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, errors.New("no lines to allocate")
	}
	if exclude, err = channelShipOnly(schema, channel, exclude); err != nil {
		return nil, err
	}
	if exclude, err = withoutFBALocations(schema, exclude); err != nil { // 402.9
		return nil, err
	}

	items := make([]map[string]interface{}, len(lines))
	for i, l := range lines {
		items[i] = map[string]interface{}{"sku": l.SKU, "qty": l.Qty}
	}

	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT data->>'strategy' FROM %s.documents
		WHERE doctype = 'AllocationRule' AND status = 'Active' AND deleted_at IS NULL
		  AND (data->>'channel' = $1 OR data->>'channel' IS NULL OR data->>'channel' = '')
		ORDER BY (data->>'priority')::numeric ASC`, schema), channel)
	if err != nil {
		return nil, err
	}
	var strategies []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err == nil {
			strategies = append(strategies, s)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sc := newSourceScope(channel, shippingAddress)
	sc.exclude = exclude
	sc.noSplit = noSplit
	for _, strategy := range strategies {
		switch strategy {
		case "Manual":
			return nil, nil
		case "Highest ATS":
			if loc, ok, err := singleLocationHighestATS(schema, items, sc); err != nil {
				return nil, err
			} else if ok {
				return uniformPlan(loc, strategy, len(lines)), nil
			}
		case "Nearest Pincode":
			if loc, ok, err := singleLocationNearestPincode(schema, shippingAddress, items, sc); err != nil {
				return nil, err
			} else if ok {
				return uniformPlan(loc, strategy, len(lines)), nil
			}
		case "Lowest Workload":
			if loc, ok, err := singleLocationLowestWorkload(schema, items, sc); err != nil {
				return nil, err
			} else if ok {
				return uniformPlan(loc, strategy, len(lines)), nil
			}
		case "Oldest Stock":
			if loc, ok, err := singleLocationOldestStock(schema, items, sc); err != nil {
				return nil, err
			} else if ok {
				return uniformPlan(loc, strategy, len(lines)), nil
			}
		case "Split Shipment":
			if plan, ok, err := splitShipmentPlan(schema, lines, sc); err != nil {
				return nil, err
			} else if ok && !(noSplit && plan.Split) {
				return plan, nil
			}
		case StrategyBestScore:
			if plan, ok, err := bestScorePlan(schema, lines, sc); err != nil {
				return nil, err
			} else if ok {
				return plan, nil
			}
		}
		// This rule's strategy produced no usable plan - fall through to the
		// next rule in priority order.
	}

	if len(strategies) == 0 {
		// 73.4.2.2: when no store covers the order it waits for stock
		// (ALLOCATION_FAILED, a backorder) rather than being sent to HO and
		// refused there at reservation.
		loc, err := coveringFulfillmentNodeExcept(tenantID, items, exclude)
		if err != nil || loc == "" {
			return nil, err
		}
		return uniformPlan(loc, "Default", len(lines)), nil
	}

	return nil, nil
}

// ImportChannelOrder is the legacy channel-intake signature, retained so that
// existing callers keep compiling. As of Stage 35.1.1 it no longer has a body
// of its own: it maps its loose []map[string]interface{} payload onto
// SalesOrderLineInput and delegates to ImportChannelSalesOrder, so a channel
// order becomes a SalesOrder/SalesOrderLine like every other order.
//
// What it used to do, and why that was wrong: it resolved a single fulfilment
// node, wrote a CreateReservation per line, and then inserted only a
// channel_order_mapping row. The "5. Create POSCart document" step its own
// comment promised was never implemented, so every legacy channel import left
// stock reserved against no document at all - invisible to the order list, to
// allocation, to holds, and to the whole OMS engine layer.
//
// The one piece of its old contract that IS preserved is the replay error:
// callers of this name expect errors.New("ORDER_ALREADY_IMPORTED") rather than
// the idempotent "return the existing id" the SalesOrder path uses. New code
// should call ImportChannelSalesOrder directly and get the idempotent form.
func ImportChannelOrder(tenantID string, channel string, channelOrderID string, items []map[string]interface{}) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}

	var exists bool
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT EXISTS(
			SELECT 1 FROM %s.channel_order_mapping
			WHERE channel_order_id = $1 AND channel = $2
		)`, schema), channelOrderID, channel).Scan(&exists)
	if err != nil {
		return "", err
	}
	if exists {
		return "", errors.New("ORDER_ALREADY_IMPORTED")
	}

	return ImportChannelSalesOrder(tenantID, ChannelOrderInput{
		Channel:        channel,
		ChannelOrderID: channelOrderID,
		CustomerName:   channel + " order " + channelOrderID,
		PaymentStatus:  "Confirmed",
		Lines:          channelLinesFromLooseItems(items),
	})
}

// channelLinesFromLooseItems adapts the legacy []map[string]interface{} line
// shape to SalesOrderLineInput. Quantities are coerced through
// numericFromAny because the same map arrives both from Go test fixtures (int)
// and from json.Unmarshal (float64) - the old code type-asserted .(int) only,
// so every JSON-sourced line silently imported as qty 0.
func channelLinesFromLooseItems(items []map[string]interface{}) []SalesOrderLineInput {
	lines := make([]SalesOrderLineInput, 0, len(items))
	for _, item := range items {
		sku, _ := item["sku"].(string)
		if sku == "" {
			continue
		}
		lines = append(lines, SalesOrderLineInput{
			SKU:       sku,
			Qty:       int(numericFromAny(item["qty"])),
			UnitPrice: numericFromAny(item["unit_price"]),
		})
	}
	return lines
}

// numericFromAny coerces the numeric shapes a decoded channel payload can
// carry (int, int64, float64, json.Number, numeric string) to float64.
// Anything unrecognised is 0 rather than a panic - a channel is untrusted
// input and a malformed quantity must not take the intake path down.
func numericFromAny(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f
	}
	return 0
}

// MapChannelProduct registers mapping records between external channels and internal SKUs
func MapChannelProduct(tenantID string, channel string, sku string, channelSku string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}

	query := fmt.Sprintf(`
		INSERT INTO %s.channel_product_mapping (sku, channel, channel_sku) 
		VALUES ($1, $2, $3) 
		ON CONFLICT (sku, channel) DO UPDATE SET 
			channel_sku = EXCLUDED.channel_sku, 
			updated_at = CURRENT_TIMESTAMP`, schema)
	_, err = db.DB.Exec(query, sku, channel, channelSku)
	return err
}
