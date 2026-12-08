package engines

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// StockLedgerEntry is one append-only inventory-movement record (26.10.1).
// ItemID/WarehouseID/Qty/VoucherType/VoucherID are the original Phase 3
// fields; everything else is additive so a caller that only ever set those
// five still gets identical behavior. FromLocationID/ToLocationID name the
// finer bin/warehouse the stock moved between (distinct from WarehouseID,
// which stays the store/warehouse-level location_code inventory_availability
// itself is keyed on - see engines/wms.go's bin_stock, a separate finer
// breakdown of the same on-hand total); FromStatus/ToStatus name a
// Good/Damaged/QC-Hold/RTV condition change. A pure location or condition
// move that doesn't change on_hand/available (e.g. putaway, a bin-to-bin
// shelf move) is recorded with Qty 0 - a SUM over the entries stays correct
// since a zero contributes nothing, while the movement itself is still on
// the card.
type StockLedgerEntry struct {
	ItemID            string
	WarehouseID       string
	Qty               float64
	VoucherType       string
	VoucherID         string
	IdempotencyKey    string // non-empty: a second write with the same key is a no-op, so a retried call (e.g. a replayed offline sale) can't double-count
	FromLocationID    string
	ToLocationID      string
	FromStatus        string
	ToStatus          string
	UserID            string
	DeviceID          string
	BatchNo           string // Stage 42.1.3: the lot this movement was of. Empty for non-batch-tracked stock, which is most of it - it is what makes the ledger answerable for recall without a second history table.
	SerialNo          string // Stage 42.1.8: the unit this movement was of. Same convention as BatchNo - empty for non-serial-tracked stock, and what makes GetSerialMovementHistory a read of this table rather than a second store.
	OwnerID           string // Stage 42.5.5: the 3PL owner this movement was of. Same convention as BatchNo/SerialNo - empty unless the stock has been explicitly owner-segregated with RecordOwnerStock/ConsumeOwnerStock.
	StockLocation     string // Ask 459.3: where in the store (Main, Inward, Damage...); insertStockLedgerEntry fills it when empty
	stockLineSnapshot        // 49.5.5b: the UOM and rates as they were when this line posted
}

// WriteStockLedgerEntry writes an append-only inventory card record.
func WriteStockLedgerEntry(tenantID string, e StockLedgerEntry) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	return insertStockLedgerEntry(db.DB, schema, e)
}

// insertStockLedgerEntry writes one entry through q - the database, or a
// caller's transaction (WriteStockLedgerLinesTx, 74.1.5).
func insertStockLedgerEntry(q interface {
	Exec(string, ...interface{}) (sql.Result, error)
	QueryRow(string, ...interface{}) *sql.Row
}, schema string, e StockLedgerEntry) error {
	if e.IdempotencyKey != "" {
		var exists bool
		if err := q.QueryRow(fmt.Sprintf(stockLedgerKeyProbe, schema), // 47.9.3: index-served
			e.IdempotencyKey).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return nil
		}
	}

	if e.StockLocation == "" { // 459.3: every new line says where in its store
		e.StockLocation = ledgerStockLocation(q, schema, e)
	}
	if err := fillLedgerSnapshot(q, schema, &e); err != nil { // 49.5.5b.9-.11
		return err
	}
	id, marshaled, err := stockLedgerEntryDoc(e)
	if err != nil {
		return err
	}
	query := fmt.Sprintf(`
		INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, $2, $3, $4, $5)`, schema)
	_, err = q.Exec(query, id, "StockLedgerEntry", marshaled, "Active", "system")
	return err
}

// stockLedgerEntryDoc is the document one ledger entry is stored as - its new
// id and its JSON. The one place the shape lives: insertStockLedgerEntry writes
// it a row at a time, the synthetic tenant's bulk loader (47.9.1) many at once.
func stockLedgerEntryDoc(e StockLedgerEntry) (string, []byte, error) {
	id := NewDocIDCompact("SLE")
	docData := map[string]interface{}{
		"id":           id,
		"code":         id,
		"item_id":      e.ItemID,
		"warehouse_id": e.WarehouseID,
		"qty":          e.Qty,
		"voucher_type": e.VoucherType,
		"voucher_id":   e.VoucherID,
		"status":       "Active",
	}
	if e.IdempotencyKey != "" {
		docData["idempotency_key"] = e.IdempotencyKey
	}
	if e.FromLocationID != "" {
		docData["from_location_id"] = e.FromLocationID
	}
	if e.ToLocationID != "" {
		docData["to_location_id"] = e.ToLocationID
	}
	if e.FromStatus != "" {
		docData["from_status"] = e.FromStatus
	}
	if e.ToStatus != "" {
		docData["to_status"] = e.ToStatus
	}
	if e.UserID != "" {
		docData["user_id"] = e.UserID
	}
	if e.DeviceID != "" {
		docData["device_id"] = e.DeviceID
	}
	if e.BatchNo != "" {
		docData["batch_no"] = e.BatchNo
	}
	if e.SerialNo != "" {
		docData["serial_no"] = e.SerialNo
	}
	if e.OwnerID != "" {
		docData["owner_id"] = e.OwnerID
	}
	// 459.3: always present, "" where the line moves nothing in its store, so
	// the 459.4 Heal finds only lines written before it.
	docData["stock_location"] = e.StockLocation
	e.stockLineSnapshot.writeTo(docData)

	marshaled, err := json.Marshal(docData)
	return id, marshaled, err
}

// PostInventoryLedger updates the available stock levels upon a transaction commit (e.g., GRN posting)
// NegativeStockEvent (20.13) records a floor-check violation that was let
// through instead of rejected - only ever produced when allowNegative is
// true. Currently that's just one caller: FinalizePOSCheckout replaying an
// offline-queued sale, where the goods already physically left the store
// before the server could be asked whether stock covered it. Every other
// PostInventoryLedger caller passes allowNegative=false and keeps the
// original strict reject-on-insufficient-stock behavior unchanged.
type NegativeStockEvent struct {
	SKU                string
	LocationCode       string
	Shortfall          int // how far below zero available ended up (positive number)
	ResultingAvailable int
}

// PostInventoryLedger keeps its original signature for existing callers
// (engines/manufacturing*.go, engines/scale.go) that have no real voucher to
// tag a movement with - it delegates to PostInventoryLedgerWithVoucher with a
// generic "StockAdjustment" tag rather than every caller needing to change.
// A caller that does have real voucher/actor context should call
// PostInventoryLedgerWithVoucher directly instead (26.10.1 - see
// wms_receiving.go/pos_checkout.go).
func PostInventoryLedger(tenantID string, locationCode string, items []interface{}, allowNegative bool) ([]NegativeStockEvent, error) {
	return PostInventoryLedgerWithVoucher(tenantID, locationCode, items, allowNegative, "StockAdjustment", "", "")
}

// PostInventoryLedgerWithVoucher is PostInventoryLedger plus a StockLedgerEntry
// per line (26.10.1), tagged with a real voucher_type/voucher_id/user_id
// instead of PostInventoryLedger's generic fallback. Stage 132.20 (user
// decision 2026-10-26): the ledger lines are written in the movement's own
// transaction - a failed ledger write refuses the movement, where it used to
// commit the stock and log a warning for a line the Stock Ledger never showed.
func PostInventoryLedgerWithVoucher(tenantID string, locationCode string, items []interface{}, allowNegative bool, voucherType, voucherID, userID string) ([]NegativeStockEvent, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	events, ledgerLines, err := PostInventoryLedgerWithVoucherTx(tx, schema, locationCode, items, allowNegative)
	if err != nil {
		return nil, err
	}
	// Stage 85.B4: a goods receipt lands in its default location (Inward,
	// say) rather than Main, in the same transaction.
	if voucherType == "GRN" {
		if err := applyReceiptDefaultTx(tx, schema, "Goods Receipt", locationCode, ledgerLines, docStockField(tx, schema, voucherID, "stock_to")); err != nil {
			return nil, err
		}
	}
	if err := writeStockLedgerLinesInTx(tx, schema, locationCode, voucherType, voucherID, userID, ledgerLines); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return events, nil
}

// writeStockLedgerLinesInTx (Stage 132.20) writes a movement's ledger lines in
// the movement's own transaction: a failure fails the caller, which rolls the
// movement back - never a stock change the Stock Ledger does not show.
// (WriteStockLedgerLinesTx is the command spine's, with its closed-period check.)
func writeStockLedgerLinesInTx(tx *sql.Tx, schema, locationCode, voucherType, voucherID, userID string, lines []PostedStockLine) error {
	lines, err := withStockLineUOMs(tx, schema, lines)
	if err != nil {
		return err
	}
	for _, e := range stockLedgerEntriesFor(locationCode, voucherType, voucherID, userID, lines) {
		if err := insertStockLedgerEntry(tx, schema, e); err != nil {
			return fmt.Errorf("stock ledger for %s at %s: %w", e.ItemID, locationCode, err)
		}
	}
	return nil
}

// PostedStockLine is one SKU/qty/lot movement PostInventoryLedgerWithVoucherTx
// applied to availability, handed back so the caller can write the matching
// stock-ledger entries (Stage 47.3.2).
type PostedStockLine struct {
	SKU     string
	Qty     int
	BatchNo string
	stockLineSnapshot
}

// PostInventoryLedgerWithVoucherTx is the availability half of
// PostInventoryLedgerWithVoucher, run inside the caller's transaction.
//
// Split out for Stage 47.3.2: a POS sale's stock decrement has to commit in the
// same transaction as its GL postings and loyalty burn, and it could not while
// this function opened and committed its own. Every non-POS caller keeps
// calling the wrapper above, which behaves exactly as before.
//
// 47.3.4's deterministic lock order lives here: lines are sorted by SKU before
// any row is locked, so two tills selling the same two SKUs acquire those locks
// in the same order and deadlock instead of... actually, precisely so they do
// NOT deadlock - one waits for the other rather than each holding what the
// other needs.
func PostInventoryLedgerWithVoucherTx(tx *sql.Tx, schema string, locationCode string, items []interface{}, allowNegative bool) ([]NegativeStockEvent, []PostedStockLine, error) {
	if len(items) == 0 {
		return nil, nil, nil
	}
	if err := db.SetSearchPath(tx, schema); err != nil {
		return nil, nil, err
	}
	// Deterministic lock order (47.3.4). Sorting a copy, not the caller's
	// slice - the caller's order is its own business and some callers reuse it.
	items = append([]interface{}(nil), items...)
	sort.SliceStable(items, func(i, j int) bool {
		return stockItemSKU(items[i]) < stockItemSKU(items[j])
	})

	var negativeEvents []NegativeStockEvent
	// Stage 42.1.3/42.1.4: PostedStockLine carries the lot this line was of,
	// when the caller knows it - through to the ledger entry rather than
	// written as a second entry, because a second entry would double-count the
	// same physical movement in every report that sums ledger qty.
	var postedLines []PostedStockLine

	for _, item := range items {
		itemMap, ok := item.(map[string]interface{})
		if !ok {
			continue
		}

		sku, _ := itemMap["sku"].(string)
		if sku == "" {
			continue
		}

		qtyVal := 0
		if val, exists := itemMap["qty"]; exists {
			switch v := val.(type) {
			case float64:
				qtyVal = int(v)
			case int:
				qtyVal = v
			}
		}

		if qtyVal == 0 {
			continue
		}
		// Stage 130.9 (72.D f): a line whose product type allows negative stock.
		lineAllowsNegative := allowNegative || lineMarkedNegativeAllowed(itemMap)

		// Floor-check: a negative delta (checkout/decrement) must not push available
		// stock below zero. Locks the row (FOR UPDATE) so concurrent checkouts against
		// the same SKU/location can't both pass the check before either commits.
		if qtyVal < 0 {
			// Stage 85.B3: the floor is Main - available less what is held
			// inside it (the client's own locations, hold codes) - so a sale
			// cannot take a unit set aside in Alteration or under a recall.
			var currentAvailable, reserved int
			err := tx.QueryRow(fmt.Sprintf(`
				SELECT available - blocked - hold_qty, reserved FROM %s.inventory_availability
				WHERE sku = $1 AND location_code = $2
				FOR UPDATE`, schema), sku, locationCode).Scan(&currentAvailable, &reserved)
			if err == sql.ErrNoRows {
				if !lineAllowsNegative {
					return nil, nil, &InsufficientStockError{SKU: sku, Location: locationCode, Available: 0, Requested: -qtyVal}
				}
				currentAvailable = 0
			} else if err != nil {
				return nil, nil, err
			}
			// Stage 135.18 (user decision 2026-10-27): a store sale leaves the
			// units reserved for orders at this location alone. Only a refusal
			// rule - a line that may go negative (offline sync, product type)
			// is not held back by it.
			heldForOrders := 0
			if itemMap["respect_reserved"] == true && !lineAllowsNegative && reserved > 0 {
				heldForOrders = reserved
				currentAvailable -= reserved
			}
			// Stage 85.B3: Main short, but QC Hold / Damage marked sellable -
			// the units the till offered come from there.
			if currentAvailable+qtyVal < 0 {
				covered, perr := drawFromSellablePoolsTx(tx, schema, sku, locationCode, -(currentAvailable + qtyVal))
				if perr != nil {
					return nil, nil, perr
				}
				currentAvailable += covered
			}
			if currentAvailable+qtyVal < 0 {
				if !lineAllowsNegative {
					short := &InsufficientStockError{SKU: sku, Location: locationCode, Available: currentAvailable, Requested: -qtyVal, Reserved: heldForOrders}
					if heldForOrders > 0 && short.Available < 0 {
						short.Available = 0
					}
					return nil, nil, short
				}
				resulting := currentAvailable + qtyVal
				negativeEvents = append(negativeEvents, NegativeStockEvent{
					SKU: sku, LocationCode: locationCode,
					Shortfall: -resulting, ResultingAvailable: resulting,
				})
			}
		}

		// Perform atomic upsert for stock availability
		query := fmt.Sprintf(`
			INSERT INTO %s.inventory_availability (sku, location_code, on_hand, available)
			VALUES ($1, $2, $3, $3)
			ON CONFLICT (sku, location_code) DO UPDATE SET
				on_hand = %s.inventory_availability.on_hand + EXCLUDED.on_hand,
				available = %s.inventory_availability.available + EXCLUDED.available,
				updated_at = CURRENT_TIMESTAMP`, schema, schema, schema)

		if _, err := tx.Exec(query, sku, locationCode, qtyVal); err != nil {
			return nil, nil, err
		}
		batchNo, _ := itemMap["batch_no"].(string)
		postedLines = append(postedLines, PostedStockLine{SKU: sku, Qty: qtyVal, BatchNo: strings.TrimSpace(batchNo), stockLineSnapshot: stockLineSnapshotFrom(itemMap)})
	}
	return negativeEvents, postedLines, nil
}

// stockItemSKU reads one raw item map's sku for the deterministic sort above.
// A malformed entry sorts first and is skipped by the loop, exactly as before.
func stockItemSKU(item interface{}) string {
	m, ok := item.(map[string]interface{})
	if !ok {
		return ""
	}
	s, _ := m["sku"].(string)
	return s
}

// InsufficientStockError distinguishes a BUSINESS shortage - there genuinely is
// not enough stock - from a retryable database conflict, which 47.3.4 requires
// callers to tell apart: retrying a shortage forever helps nobody, and failing
// a serialization conflict as "out of stock" tells the cashier a lie.
type InsufficientStockError struct {
	SKU       string
	Location  string
	Available int
	Requested int
	Reserved  int // units held for orders that the floor left alone (135.18)
}

func (e *InsufficientStockError) Error() string {
	if e.Reserved > 0 {
		return fmt.Sprintf("insufficient stock for SKU %s at %s: available %d (%d more reserved for orders), requested %d", e.SKU, e.Location, e.Available, e.Reserved, e.Requested)
	}
	return fmt.Sprintf("insufficient stock for SKU %s at %s: available %d, requested %d", e.SKU, e.Location, e.Available, e.Requested)
}

// stockLedgerEntriesFor is the ledger entries a voucher's movements make -
// shared by WriteStockLedgerLinesTx (74.1.5), so the
// two cannot drift in how they merge lines or key a replay.
func stockLedgerEntriesFor(locationCode, voucherType, voucherID, userID string, lines []PostedStockLine) []StockLedgerEntry {
	// Lines that share a key (one SKU, and lot, on two lines of the same
	// voucher) are one movement of their summed qty. Written separately, the
	// second was swallowed as a replay of the first, so the ledger showed 2 of
	// a GRN's 2+4 while availability rightly took 6 (found Stage 61.1, when
	// every SKU on a GRN started sharing one batch number).
	if voucherID != "" {
		merged := make([]PostedStockLine, 0, len(lines))
		at := map[[2]string]int{}
		for _, p := range lines {
			k := [2]string{p.SKU, p.BatchNo}
			if i, ok := at[k]; ok {
				merged[i].stockLineSnapshot = merged[i].stockLineSnapshot.merge(merged[i].Qty, p.stockLineSnapshot, p.Qty)
				merged[i].Qty += p.Qty
				continue
			}
			at[k] = len(merged)
			merged = append(merged, p)
		}
		lines = merged
	}
	entries := make([]StockLedgerEntry, 0, len(lines))
	for _, p := range lines {
		entry := StockLedgerEntry{
			ItemID: p.SKU, WarehouseID: locationCode, Qty: float64(p.Qty),
			VoucherType: voucherType, VoucherID: voucherID, UserID: userID,
			BatchNo: p.BatchNo, stockLineSnapshot: p.stockLineSnapshot,
		}
		if voucherID != "" {
			entry.IdempotencyKey = fmt.Sprintf("%s:%s:%s:%s", voucherType, voucherID, locationCode, p.SKU)
			// Two lots of one SKU on one voucher are two real movements, and
			// without the lot in the key the second would be swallowed as a
			// replay of the first. Appended only when there IS a lot, so every
			// key minted before Stage 42 is byte-identical to what it was.
			if p.BatchNo != "" {
				entry.IdempotencyKey += ":" + p.BatchNo
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

// computeATS is the ATP formula's one shared choke point - CreateReservation's
// admission check, GetAvailableToSell's read, FindBestFulfillmentNode's
// sourcing comparison (engines/sourcing.go) and every report call this
// instead of each repeating the formula, so they can't drift apart.
//
// Stage 85.B3: Main is available less the carve-outs inside it (blocked = the
// client's own locations, held = hold codes); reserved, safety stock and the
// channel buffer come off that. QC Hold and Damage are pools OUTSIDE
// available - every writer (returns QC, goods-receipt QC, transfer-in damage)
// adds them to on_hand and never to available - so they are added when the
// client marks them sellable, and otherwise simply not counted. Until 85.B
// this subtracted them as well, so a damaged return lowered the sellable
// figure of the good stock beside it (engines_test's "3 Sellable + 2
// Damaged" case read as 1 sellable).
func computeATS(p ATSPolicy, available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held int) int {
	ats := available - reserved - safetyStock - blocked - channelBuffer - held
	if p.QCHoldSellable {
		ats += qcHold
	}
	if p.DamagedSellable {
		ats += damaged
	}
	return ats
}

// ReservationAttribution (Stage 35.3.7) names the order line a reservation was
// made for. Variadic on CreateReservation so the existing call sites that have
// no order - a cart hold, the load-test harness, the manual reservation API -
// need no change and keep writing an unattributed row, which is the honest
// record for them.
type ReservationAttribution struct {
	OrderID string
	LineID  string
}

// CreateReservation reserves stock temporarily for cart holds or online orders
func CreateReservation(tenantID string, sku string, locationCode string, qty int, resType string, expirySec int, attribution ...ReservationAttribution) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	if err := db.SetSearchPath(tx, schema); err != nil {
		return "", err
	}

	// 1. Calculate Available-to-Sell (ATS) stock first. FOR UPDATE (24.7) -
	// without it, two concurrent reservations against the same SKU/location
	// could both read sufficient ATS before either commits and over-reserve;
	// the decrement path above (PostInventoryLedger) already locks this same
	// way, this closes the inconsistency.
	var onHand, available, committed, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held int
	err = tx.QueryRow(fmt.Sprintf(`
		SELECT on_hand, available, committed, reserved, safety_stock, blocked, qc_hold, damaged, channel_buffer, hold_qty
		FROM %s.inventory_availability
		WHERE sku = $1 AND location_code = $2
		FOR UPDATE`, schema), sku, locationCode).Scan(&onHand, &available, &committed, &reserved, &safetyStock, &blocked, &qcHold, &damaged, &channelBuffer, &held)
	if err != nil {
		// If no inventory availability record exists, we cannot reserve stock
		return "", fmt.Errorf("insufficient stock for reservation of SKU: %s", sku)
	}

	ats := computeATS(atsPolicyFor(schema), available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held)
	if ats < qty {
		return "", fmt.Errorf("insufficient stock available for reservation (ATS: %d, requested: %d)", ats, qty)
	}

	// 2. Insert reservation record. expirySec <= 0 means "use the tenant's
	// configured online-reservation hold" (Stage 28) - CreateReservation is the
	// single choke point every online/channel reservation routes its default
	// TTL through, so editing inventory.reservation_ttl_seconds reaches all of
	// them at once. Callers that pass an explicit value (short cart holds,
	// tests) are unaffected.
	if expirySec <= 0 {
		expirySec = GetSettingInt(tenantID, "inventory.reservation_ttl_seconds")
	}
	expiresAt := time.Now().Add(time.Duration(expirySec) * time.Second)
	var orderArg, lineArg interface{}
	if len(attribution) > 0 {
		if strings.TrimSpace(attribution[0].OrderID) != "" {
			orderArg = strings.TrimSpace(attribution[0].OrderID)
		}
		if strings.TrimSpace(attribution[0].LineID) != "" {
			lineArg = strings.TrimSpace(attribution[0].LineID)
		}
	}
	var resID string
	err = tx.QueryRow(fmt.Sprintf(`
		INSERT INTO %s.inventory_reservation (sku, location_code, quantity, reservation_type, expires_at, order_id, line_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id::text`, schema), sku, locationCode, qty, resType, expiresAt, orderArg, lineArg).Scan(&resID)
	if err != nil {
		return "", err
	}

	// 3. Update reservation count in availability read model
	_, err = tx.Exec(fmt.Sprintf(`
		UPDATE %s.inventory_availability 
		SET reserved = reserved + $1, updated_at = CURRENT_TIMESTAMP 
		WHERE sku = $2 AND location_code = $3`, schema), qty, sku, locationCode)
	if err != nil {
		return "", err
	}

	err = tx.Commit()
	return resID, err
}

// MaxATSBatch is how many SKUs one AvailableToSellMany call takes.
const MaxATSBatch = 100

// AvailableToSellMany is GetAvailableToSell's ats for many SKUs at one
// location, in one read (ask 262.1: the till's search list shows each match's
// sellable quantity). A SKU with no stock row is 0; a Virtual bundle is
// counted from its components, as GetAvailableToSell does.
func AvailableToSellMany(tenantID string, skus []string, locationCode string) (map[string]int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(skus))
	for _, s := range skus {
		out[s] = 0
	}
	if len(skus) == 0 {
		return out, nil
	}
	policy := atsPolicyFor(schema)
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, available, reserved, safety_stock, blocked, qc_hold, damaged, channel_buffer, hold_qty
		  FROM %s.inventory_availability
		 WHERE sku = ANY($1) AND location_code = $2`, schema), pq.Array(skus), locationCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sku string
		var available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held int
		if err := rows.Scan(&sku, &available, &reserved, &safetyStock, &blocked, &qcHold, &damaged, &channelBuffer, &held); err != nil {
			return nil, err
		}
		out[sku] = computeATS(policy, available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	bundles, err := db.DB.Query(fmt.Sprintf(`
		SELECT DISTINCT data->>'bundle_sku' FROM %s.documents
		 WHERE doctype = 'ProductBundle' AND status = 'Active' AND deleted_at IS NULL
		   AND data->>'fulfillment_mode' = 'Virtual' AND data->>'bundle_sku' = ANY($1)`, schema), pq.Array(skus))
	if err != nil {
		return nil, err
	}
	var virtual []string
	for bundles.Next() {
		var sku string
		if err := bundles.Scan(&sku); err != nil {
			bundles.Close()
			return nil, err
		}
		virtual = append(virtual, sku)
	}
	bundles.Close()
	if err := bundles.Err(); err != nil {
		return nil, err
	}
	for _, sku := range virtual {
		ats, err := ComputeSellableSKUATS(tenantID, sku, locationCode)
		if err != nil {
			return nil, err
		}
		out[sku] = ats
	}
	return out, nil
}

// GetAvailableToSell computes ATS (Available-to-Sell) per the 7-term ATP
// formula - see computeATS's own doc comment for the shared formula.
func GetAvailableToSell(tenantID string, sku string, locationCode string) (map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if bundle, found, bundleErr := loadActiveProductBundle(tenantID, sku); bundleErr != nil {
		return nil, bundleErr
	} else if found && bundle.FulfillmentMode == "Virtual" {
		ats, atsErr := ComputeSellableSKUATS(tenantID, sku, locationCode)
		if atsErr != nil {
			return nil, atsErr
		}
		return map[string]interface{}{"sku": sku, "location_code": locationCode, "ats": ats, "derived_from_components": true, "component_count": len(bundle.Components)}, nil
	}

	var onHand, available, committed, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held int
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT on_hand, available, committed, reserved, safety_stock, blocked, qc_hold, damaged, channel_buffer, hold_qty
		FROM %s.inventory_availability
		WHERE sku = $1 AND location_code = $2`, schema), sku, locationCode).Scan(&onHand, &available, &committed, &reserved, &safetyStock, &blocked, &qcHold, &damaged, &channelBuffer, &held)
	if err == sql.ErrNoRows {
		// Fallback to zeros
		return map[string]interface{}{
			"sku":            sku,
			"location_code":  locationCode,
			"on_hand":        0,
			"available":      0,
			"committed":      0,
			"reserved":       0,
			"safety_stock":   0,
			"blocked":        0,
			"qc_hold":        0,
			"damaged":        0,
			"channel_buffer": 0,
			"hold_qty":       0,
			"ats":            0,
		}, nil
	} else if err != nil {
		return nil, err
	}

	ats := computeATS(atsPolicyFor(schema), available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held)
	out := map[string]interface{}{
		"sku":            sku,
		"location_code":  locationCode,
		"on_hand":        onHand,
		"available":      available,
		"committed":      committed,
		"reserved":       reserved,
		"safety_stock":   safetyStock,
		"blocked":        blocked,
		"qc_hold":        qcHold,
		"damaged":        damaged,
		"channel_buffer": channelBuffer,
		"hold_qty":       held,
		"ats":            ats,
	}
	// Stage 85.B5: the same stock by named location (Main, Damage, Inward,
	// the client's own...), each saying whether it sells - what the till and
	// the WMS show. Best-effort: a schema without the master just omits it.
	if locs, lerr := StockLocationBalances(tenantID, sku, locationCode); lerr == nil {
		out["locations"] = locs
	}
	return out, nil
}
