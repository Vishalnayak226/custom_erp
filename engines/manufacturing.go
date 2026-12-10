package engines

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"wholeops_erp/db"
)

// Manufacturing (Stage 13.13e, scoped MVP per the Manufacturing add-on
// blueprint Sec.7.2/7.3): single-level BOM + a linear Production Order
// (Draft -> Material Issued -> Completed) only. Routing/Work Centers,
// MRP/Planning, Quality Plans/QC gates, Costing Sheets/variance, and the
// other manufacturing models (process/assembly/MTO/subcontracting/repair)
// are explicitly out of scope.

// bomComponent is one line of a BOM's components JSON array. SubBom/
// ScrapPercent (Stage 26.9.1/26.9.4) are additive - a component line with
// neither set behaves exactly as it did before that Stage.
type bomComponent struct {
	Sku          string  `json:"sku"`
	Qty          float64 `json:"qty"`
	SubBom       string  `json:"sub_bom,omitempty"`       // if set, this line is itself a manufactured sub-assembly (references another BOM's id) rather than a directly-issuable raw material
	ScrapPercent float64 `json:"scrap_percent,omitempty"` // extra qty issued to account for expected wastage on this line, e.g. 5 = issue 5% more than the pure qty*order-qty requirement
}

func fetchProductionOrder(tenantID, orderID string) (data map[string]interface{}, status string, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, "", err
	}
	var dataStr string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'ProductionOrder' AND id = $1`, schema), orderID).Scan(&dataStr, &status)
	if err != nil {
		return nil, "", err
	}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return nil, "", err
	}
	return data, status, nil
}

func fetchBOM(tenantID, bomID string) (parentItem string, components []bomComponent, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", nil, err
	}
	if bomID == "" {
		return "", nil, &ValidationError{Code: "MANUFA-0140", Message: "no BOM is maintained for this finished good"}
	}
	var dataStr, status string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'BOM' AND id = $1`, schema), bomID).Scan(&dataStr, &status)
	if err != nil {
		return "", nil, &ValidationError{Code: "MANUFA-0140", Message: fmt.Sprintf("BOM %s not found", bomID)}
	}
	if status != "" && status != "Active" {
		return "", nil, &ValidationError{Code: "MANUFA-0141", Message: fmt.Sprintf("BOM %s is %s, not Active - select an active BOM", bomID, status)}
	}
	var bom struct {
		ParentItem string `json:"parent_item"`
		Components string `json:"components"`
	}
	if err := json.Unmarshal([]byte(dataStr), &bom); err != nil {
		return "", nil, err
	}
	if err := json.Unmarshal([]byte(bom.Components), &components); err != nil {
		return "", nil, fmt.Errorf("BOM components field is not valid JSON: %v", err)
	}
	return bom.ParentItem, components, nil
}

// lockProductionOrderTx (Stage 135.19) reads a production order under its row
// lock. Material issue and finished-goods receipt read the status, post stock
// and save the new status in one transaction holding this lock, so two
// concurrent calls cannot both pass the status check and both post - the
// first commits, the second then sees the new status and stops.
func lockProductionOrderTx(tx *sql.Tx, schema, orderID string) (map[string]interface{}, string, error) {
	var dataStr, status string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE doctype = 'ProductionOrder' AND id = $1 FOR UPDATE`, schema), orderID).Scan(&dataStr, &status); err != nil {
		return nil, "", err
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return nil, "", err
	}
	return data, status, nil
}

// postProductionStockTx posts one production movement through the stock
// choke point and writes its ledger lines in the same transaction. posting
// ("ISSUE", "FINISH:2", ...) ends every line's idempotency key: keyed by order
// and SKU alone, a second partial completion's ledger line was swallowed as a
// replay of the first while its stock still moved (Stage 135.19).
func postProductionStockTx(tx *sql.Tx, schema, location, orderID, posting string, items []interface{}) error {
	_, lines, err := PostInventoryLedgerWithVoucherTx(tx, schema, location, items, false)
	if err != nil {
		return err
	}
	for _, e := range stockLedgerEntriesFor(location, "ProductionOrder", orderID, "", lines) {
		e.IdempotencyKey += ":" + posting
		if err := insertStockLedgerEntry(tx, schema, e); err != nil {
			return fmt.Errorf("stock ledger for %s at %s: %w", e.ItemID, location, err)
		}
	}
	return nil
}

// consumedValuePaiseTx (Stage 132.22) is what the consumption lines (qty < 0)
// take out of stock at each SKU's moving-average cost. The finished good
// carries that value in, so on-hand valuation keeps tying to GL 1200 Inventory
// Control - production posts no GL of its own (material and finished good are
// both in 1200). A SKU with no cost yet adds nothing.
func consumedValuePaiseTx(tx *sql.Tx, schema string, lines []interface{}) (int64, error) {
	var total int64
	for _, l := range lines {
		m, _ := l.(map[string]interface{})
		sku, _ := m["sku"].(string)
		qty := numFromInterface(m["qty"])
		if sku == "" || qty >= 0 {
			continue
		}
		var cost int64
		err := tx.QueryRow(fmt.Sprintf(`SELECT avg_unit_cost_paise FROM %s.item_cost WHERE item_code = $1`, schema), sku).Scan(&cost)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return 0, err
		}
		total += int64(math.Round(-qty * float64(cost)))
	}
	return total, nil
}

func saveProductionOrderStatusTx(tx *sql.Tx, schema, orderID, newStatus string, data map[string]interface{}) error {
	data["status"] = newStatus
	marshaled, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'ProductionOrder' AND id = $3`, schema), marshaled, newStatus, orderID)
	return err
}

// changeProductionOrder (495.23) reads the order under its row lock, lets
// change edit it and saves it in the same transaction. A scrap, rework or
// actual-cost note written while a completion commits used to save the copy
// it read before, putting back the old completed quantity and status, and two
// notes at once kept only one.
func changeProductionOrder(tenantID, orderID string, change func(data map[string]interface{}, status string) error) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	data, status, err := lockProductionOrderTx(tx, schema, orderID)
	if err != nil {
		return fmt.Errorf("production order not found: %v", err)
	}
	if err := change(data, status); err != nil {
		return err
	}
	if err := saveProductionOrderStatusTx(tx, schema, orderID, status, data); err != nil {
		return err
	}
	return tx.Commit()
}

// IssueProductionMaterial implements the "Material Issue" step: looks up
// the order's BOM, computes each component's required quantity
// (component.qty * order quantity), and decrements them from inventory at
// the order's location via the existing PostInventoryLedger engine (Stage
// 1/hardening_roadmap Phase 2.1's stock floor-check applies here too - an
// order can't issue material it doesn't have).
func IssueProductionMaterial(tenantID, orderID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	// Stage 135.19: one transaction under the order's row lock.
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	data, status, err := lockProductionOrderTx(tx, schema, orderID)
	if err != nil {
		return fmt.Errorf("production order not found: %v", err)
	}
	if status != "Draft" {
		return fmt.Errorf("only a Draft production order can have material issued (current status: %s)", status)
	}

	bomID, _ := data["bom_id"].(string)
	location, _ := data["location"].(string)
	orderQty := 0.0
	if v, ok := data["quantity"].(float64); ok {
		orderQty = v
	}
	if orderQty <= 0 {
		return fmt.Errorf("production order quantity must be positive")
	}

	// Stage 26.9.1: explodeBOMComponents recurses through any sub_bom
	// references and folds each line's scrap_percent (26.9.4) into the
	// returned per-unit quantity, so the loop below is unchanged from
	// before that Stage - it always just sees a flat list of raw materials.
	components, err := explodeBOMComponents(tenantID, bomID, 1.0, map[string]bool{}, 0)
	if err != nil {
		return err
	}
	if len(components) == 0 {
		return fmt.Errorf("BOM %s has no components to issue", bomID)
	}

	// Stage 60.4: a component whose item type is Backflush is not issued up
	// front - it is consumed at each completion in proportion to the quantity
	// finished (finishProductionQty). The full list is still snapshotted below,
	// so the BOM-changed check covers both halves.
	allComponents := components
	issueNow, backflush := splitBackflushComponents(tenantID, components)
	components = issueNow

	// MANUFA-0143: an explicit pre-check (rather than just relying on
	// PostInventoryLedger's own generic floor-check error below) so a raw
	// material shortage reports precisely, the same reason
	// DispatchTransferOrder (engines/transfer_orders.go) checks available
	// stock itself before posting instead of leaving it to the shared
	// ledger call - PostInventoryLedger is also used by checkout/GRN, which
	// have no catalog code of their own for this scenario, so its error
	// can't be changed without misattaching MANUFA-0143 to those callers too.
	for _, c := range components {
		required := wholeUnitsUp(c.Qty * orderQty)
		var available float64
		if errQ := tx.QueryRow(fmt.Sprintf(`SELECT available FROM %s.inventory_availability WHERE sku = $1 AND location_code = $2`, schema), c.Sku, location).Scan(&available); errQ != nil {
			available = 0
		}
		if available < required {
			return &ValidationError{Code: "MANUFA-0143", Message: fmt.Sprintf("raw material stock is insufficient for SKU %s at %s: available %v, required %v", c.Sku, location, available, required)}
		}
	}

	items := make([]interface{}, len(components))
	for i, c := range components {
		items[i] = map[string]interface{}{
			"sku": c.Sku,
			"qty": -wholeUnitsUp(c.Qty * orderQty), // negative to decrement, matching checkout's convention
		}
	}
	if len(items) > 0 {
		// Stage 132.18: the stock ledger names the order (it read "StockAdjustment", no document).
		if err := postProductionStockTx(tx, schema, location, orderID, "ISSUE", items); err != nil {
			return fmt.Errorf("material issue failed: %v", err)
		}
		// Stage 132.22: the issued material's value, handed to the finished good at completion.
		issued, err := consumedValuePaiseTx(tx, schema, items)
		if err != nil {
			return fmt.Errorf("material issue cost: %v", err)
		}
		data["material_cost_paise"] = issued
		if err := wipIssueTx(tx, tenantID, schema, orderID, data, issued); err != nil { // 170.13
			return fmt.Errorf("material issue WIP posting: %v", err)
		}
	}

	// Stage 26.9.2: snapshot the exploded requirement as issued, so
	// finishProductionQty can detect (MFG-0276) if the BOM document itself
	// is edited after this point, before the order is completed.
	if snapBytes, errM := json.Marshal(allComponents); errM == nil {
		data["bom_snapshot"] = string(snapBytes)
	}
	if len(backflush) > 0 {
		if bfBytes, errM := json.Marshal(backflush); errM == nil {
			data["backflush_components"] = string(bfBytes)
		}
	}

	if err := saveProductionOrderStatusTx(tx, schema, orderID, "Material Issued", data); err != nil {
		return err
	}
	return tx.Commit()
}

// CompleteProductionOrder implements "Finished Goods Receipt": posts the
// produced quantity of the BOM's parent item (and Stage 26.9.4 by-products)
// into inventory at the order's location. Kept as a one-shot "complete the
// entire remaining balance" call for backward compatibility with the
// existing frontend action and handler - Stage 26.9.6's finishProductionQty
// (engines/manufacturing_mrp.go) is what actually does the work now, shared
// with the new explicit ReportPartialCompletion.
func CompleteProductionOrder(tenantID, orderID string, output ...OutputPieces) error {
	data, status, err := fetchProductionOrder(tenantID, orderID)
	if err != nil {
		return fmt.Errorf("production order not found: %v", err)
	}
	if status != "Material Issued" && status != "In Process" {
		return fmt.Errorf("only a production order with material already issued can be completed (current status: %s)", status)
	}

	orderQty := numFromInterface(data["quantity"])
	completedSoFar := numFromInterface(data["completed_qty"])
	remaining := orderQty - completedSoFar
	if remaining <= 0 {
		return fmt.Errorf("production order has no remaining quantity to complete")
	}
	return finishProductionQty(tenantID, orderID, remaining, output...)
}

// wholeUnitsUp is a component requirement in the whole units stock moves in:
// a fractional total (2.2 x 4 = 8.8) issues the next whole unit, 9 - never
// short (73.B.1, user decision 2026-10-22: round up).
func wholeUnitsUp(q float64) float64 { return math.Ceil(q - 1e-9) }

// splitBackflushComponents separates the components issued at Material Issue
// from those whose item type is Backflush (Stage 60.4), which are consumed at
// completion instead. Stage 72: "is it backflushed" is the item's resolved
// Consumption (Auto backflush) - which the old Backflush flag still maps to - so
// a Packaging-profile component is backflushed here too.
func splitBackflushComponents(tenantID string, components []bomComponent) (issueNow, backflush []bomComponent) {
	for _, c := range components {
		item, err := ResolveItemBySKU(tenantID, c.Sku)
		if err == nil && ItemPolicyFor(tenantID, item.Data).Consumption == ConsumeAutoBackflush {
			backflush = append(backflush, c)
			continue
		}
		issueNow = append(issueNow, c)
	}
	return issueNow, backflush
}

// backflushLines turns an order's recorded backflush components into the
// negative ledger lines for qty finished units, after checking the stock is
// there (MANUFA-0143, the same refusal Material Issue gives).
func backflushLines(tenantID, schema, location string, data map[string]interface{}, qty float64) ([]interface{}, error) {
	raw, _ := data["backflush_components"].(string)
	if raw == "" {
		return nil, nil
	}
	var components []bomComponent
	if err := json.Unmarshal([]byte(raw), &components); err != nil {
		return nil, fmt.Errorf("production order's backflush components are not valid JSON: %v", err)
	}
	lines := make([]interface{}, 0, len(components))
	// 73.B.1: whole units, rounded up on the running total, so a partial
	// completion never consumes more in all than the whole order would.
	before := numFromInterface(data["completed_qty"])
	for _, c := range components {
		required := wholeUnitsUp(c.Qty*(before+qty)) - wholeUnitsUp(c.Qty*before)
		if required <= 0 {
			continue
		}
		var available float64
		if errQ := db.DB.QueryRow(fmt.Sprintf(`SELECT available FROM %s.inventory_availability WHERE sku = $1 AND location_code = $2`, schema), c.Sku, location).Scan(&available); errQ != nil {
			available = 0
		}
		if available < required {
			return nil, &ValidationError{Code: "MANUFA-0143", Message: fmt.Sprintf("backflush stock is insufficient for SKU %s at %s: available %v, required %v", c.Sku, location, available, required)}
		}
		lines = append(lines, map[string]interface{}{"sku": c.Sku, "qty": -required})
	}
	return lines, nil
}
