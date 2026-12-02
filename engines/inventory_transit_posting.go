package engines

// Item 340.17 (ask 340): stock in transit in the ledger, and the GST on a
// transfer between two registrations.
//
// Until now a transfer moved quantity only. From dispatch it moves value too:
//
//	dispatch            Dr 1260 Stock in Transit        Cr 1200 Inventory      (at cost)
//	receipt             Dr 1200 Inventory               Cr 1260 Stock in Transit
//	shortage            Dr loss (posting profile)       Cr 1260 Stock in Transit
//	return to source    Dr 1200 Inventory               Cr 1260 Stock in Transit
//
// Cost is the item's moving-average cost read once at dispatch and kept on
// the TransferOrder (transit_costs), so every receipt, loss and return clears
// the same value that left 1200 and 1260 nets to nothing when all is settled.
// A transfer dispatched before this item has no transit_posted mark and keeps
// its old behaviour; no old record is touched. A move between two legal
// entities clears the sender's 1260 through the intercompany entry
// (inventory_intercompany_stock.go), whose sender leg credits 1260 instead of
// 1200 for such a transfer. An item with no cost books nothing, as a sale does.
//
// Between two GSTINs the move is a supply (Schedule I): each receipt also
// issues a TransferInvoice for what arrived, at cost, and books the GST on it
// as two more intercompany entries per tax head: the sender's output GST
// (Dr 1700, Cr 2200/2201/2202) and the receiver's input credit (Dr 1500,
// Cr 2500). CGST and SGST when both GSTINs are in one state, IGST otherwise.

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const accountStockInTransit = "1260"

// transferTransit reads what dispatch kept on a TransferOrder: whether its
// value went to 1260, and each item's cost in paise.
func transferTransit(data map[string]interface{}) (costs map[string]int64, posted bool) {
	if p, _ := data["transit_posted"].(bool); !p {
		return nil, false
	}
	costs = map[string]int64{}
	if raw, _ := data["transit_costs"].(string); raw != "" {
		_ = json.Unmarshal([]byte(raw), &costs)
	}
	return costs, true
}

// transferTransitTx is transferTransit for an order read inside tx.
func transferTransitTx(tx *sql.Tx, schema, transferOrderID string) (map[string]int64, bool) {
	var raw []byte
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data FROM %s.documents WHERE doctype = 'TransferOrder' AND id = $1`, schema), transferOrderID).Scan(&raw); err != nil {
		return nil, false
	}
	var data map[string]interface{}
	if json.Unmarshal(raw, &data) != nil {
		return nil, false
	}
	return transferTransit(data)
}

// transitEntity is the LegalEntity id of a location ("" when it has none set
// up), the entity tag of every transit posting for that end.
func transitEntity(schema, location string) (string, error) {
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return "", err
	}
	loc := locs.get(location)
	if loc == nil || strings.TrimSpace(loc.LegalEntity) == "" {
		return "", nil
	}
	id, _, err := resolveLegalEntity(schema, loc.LegalEntity)
	return id, err
}

// postTransitDispatchTx moves the dispatched stock's value to 1260 in the
// dispatch transaction and marks the order, which the caller then saves.
func postTransitDispatchTx(tx *sql.Tx, tenantID, schema, transferOrderID, fromWarehouse string,
	data map[string]interface{}, dispatched []transferLine) error {
	costs := map[string]int64{}
	var total int64
	for _, l := range dispatched {
		c, ok := ResolveQuoteUnitCostPaise(tenantID, l.Sku)
		if !ok || c <= 0 {
			continue
		}
		costs[l.Sku] = c
		total += c * int64(l.Qty)
	}
	if total <= 0 {
		return nil
	}
	entity, err := transitEntity(schema, fromWarehouse)
	if err != nil {
		return err
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, "TransferOrder", transferOrderID,
		map[string]int64{accountStockInTransit: total}, map[string]int64{accountInventory: total},
		"", fmt.Sprintf("TransferOrder:%s:TRANSIT-OUT", transferOrderID), PostingOptions{Entity: entity}); err != nil {
		return err
	}
	raw, _ := json.Marshal(costs)
	data["transit_costs"] = string(raw)
	data["transit_posted"] = true
	return nil
}

// transitValue is units at the kept cost per item, in paise.
func transitValue(costs map[string]int64, units map[string]int) int64 {
	var total int64
	for sku, n := range units {
		if n > 0 {
			total += costs[sku] * int64(n)
		}
	}
	return total
}

// postTransitReceiptTx clears 1260 for one receipt: units that arrived (good and
// damaged) go back to 1200 unless they cross legal entities, where the
// intercompany entry clears it; units lost are written off through the posting
// profile a stock loss uses. reasons is the reason code per item.
func postTransitReceiptTx(tx *sql.Tx, tenantID, schema, transferOrderID string, costs map[string]int64,
	fromWarehouse, toWarehouse string, receiptNo int, arrived, lost map[string]int, reasons map[string]string) error {
	entity, err := transitEntity(schema, fromWarehouse)
	if err != nil {
		return err
	}
	opt := PostingOptions{Entity: entity}
	skus := make([]string, 0, len(lost))
	for sku, n := range lost {
		if n > 0 {
			skus = append(skus, sku)
		}
	}
	sort.Strings(skus)
	for _, sku := range skus {
		value := costs[sku] * int64(lost[sku])
		if value <= 0 {
			continue
		}
		acc := ResolvePostingAccounts(tenantID, PostingEventAdjustmentLoss,
			PostingContext{LegalEntity: locationLegalEntity(tenantID, fromWarehouse), ReasonCode: reasons[sku]}, accountStockAdjustment, accountInventory)
		if err := PostDoubleEntryTx(tx, tenantID, schema, "TransferOrder", transferOrderID,
			acc.Dr(value), map[string]int64{accountStockInTransit: value}, "",
			fmt.Sprintf("TransferOrder:%s:LOST:%d:%s", transferOrderID, receiptNo, sku), opt); err != nil {
			return err
		}
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return err
	}
	mv, err := resolveEntityMove(schema, locs.get(fromWarehouse), locs.get(toWarehouse))
	if err != nil {
		return err
	}
	if mv.crosses { // the intercompany entry clears the sender's 1260
		return nil
	}
	if value := transitValue(costs, arrived); value > 0 {
		return PostDoubleEntryTx(tx, tenantID, schema, "TransferOrder", transferOrderID,
			map[string]int64{accountInventory: value}, map[string]int64{accountStockInTransit: value}, "",
			fmt.Sprintf("TransferOrder:%s:TRANSIT-IN:%d", transferOrderID, receiptNo), opt)
	}
	return nil
}

// postTransitReturnTx brings returned units' value back from 1260 to 1200.
func postTransitReturnTx(tx *sql.Tx, tenantID, schema, transferOrderID string, data map[string]interface{},
	fromWarehouse string, eventNo int, returned map[string]int) error {
	costs, posted := transferTransit(data)
	if !posted {
		return nil
	}
	value := transitValue(costs, returned)
	if value <= 0 {
		return nil
	}
	entity, err := transitEntity(schema, fromWarehouse)
	if err != nil {
		return err
	}
	return PostDoubleEntryTx(tx, tenantID, schema, "TransferOrder", transferOrderID,
		map[string]int64{accountInventory: value}, map[string]int64{accountStockInTransit: value}, "",
		fmt.Sprintf("TransferOrder:%s:TRANSIT-RETURN:%d", transferOrderID, eventNo), PostingOptions{Entity: entity})
}

// --- GST between two registrations ---------------------------------------

// legalEntityGSTIN is the GSTIN a LegalEntity is registered under.
func legalEntityGSTIN(tx *sql.Tx, schema, entityID string) string {
	var g sql.NullString
	_ = tx.QueryRow(fmt.Sprintf(
		`SELECT data->>'gstin' FROM %s.documents WHERE doctype = 'LegalEntity' AND id = $1 AND deleted_at IS NULL`, schema), entityID).Scan(&g)
	return strings.ToUpper(strings.TrimSpace(g.String))
}

// transferInvoiceID names the tax invoice one receipt issues.
func transferInvoiceID(transferOrderID string, receiptNo int) string {
	return fmt.Sprintf("TINV-%s-R%d", transferOrderID, receiptNo)
}

// bookTransferTaxInvoiceTx issues, in the receipt's transaction, the tax
// invoice for what crossed between two GSTINs and books its GST. It returns ""
// and does nothing when either entity has no GSTIN or both share one.
func bookTransferTaxInvoiceTx(tx *sql.Tx, tenantID, schema, transferOrderID, transferCode string, receiptNo int,
	mv entityMove, fromWarehouse, toWarehouse string, lines []intercompanyStockLine, userID string) (string, error) {
	fromGSTIN, toGSTIN := legalEntityGSTIN(tx, schema, mv.fromID), legalEntityGSTIN(tx, schema, mv.toID)
	if fromGSTIN == "" || toGSTIN == "" || fromGSTIN == toGSTIN || len(lines) == 0 {
		return "", nil
	}
	fromState, toState := StateCodeFromGSTIN(fromGSTIN), StateCodeFromGSTIN(toGSTIN)
	if fromState == "" || toState == "" {
		return "", &ValidationError{Code: "FIN-1760", Message: fmt.Sprintf(
			"the tax invoice for %s cannot be issued, so nothing was received: the GSTIN of a legal entity on this transfer is not valid (%s, %s)", transferCode, fromGSTIN, toGSTIN)}
	}
	interstate := fromState != toState

	type invLine struct {
		Sku       string  `json:"sku"`
		HSN       string  `json:"hsn"`
		Qty       int     `json:"qty"`
		UnitCost  float64 `json:"unit_cost"`
		Taxable   float64 `json:"taxable_value"`
		Rate      float64 `json:"gst_rate"`
		CGST      float64 `json:"cgst"`
		SGST      float64 `json:"sgst"`
		IGST      float64 `json:"igst"`
		LineTotal float64 `json:"line_total"`
	}
	var out []invLine
	var taxable, cgst, sgst, igst int64
	for _, l := range lines {
		info, err := GetItemTaxInfo(tenantID, l.Sku)
		if err != nil {
			return "", &ValidationError{Code: "FIN-1761", Message: fmt.Sprintf(
				"the tax invoice for %s cannot be issued, so nothing was received: %v", transferCode, err)}
		}
		b, err := CalculateGST(l.Value, info.GSTRate, interstate)
		if err != nil {
			return "", err
		}
		il := invLine{Sku: l.Sku, HSN: info.HSNCode, Qty: l.Qty, UnitCost: l.UnitCost, Taxable: l.Value, Rate: info.GSTRate,
			CGST: b.CGST, SGST: b.SGST, IGST: b.IGST, LineTotal: b.TotalAmount}
		out = append(out, il)
		taxable += RupeesToPaise(l.Value)
		cgst += RupeesToPaise(b.CGST)
		sgst += RupeesToPaise(b.SGST)
		igst += RupeesToPaise(b.IGST)
	}
	invID := transferInvoiceID(transferOrderID, receiptNo)
	supply := "Intra-state"
	if interstate {
		supply = "Inter-state"
	}
	inv := map[string]interface{}{
		"id": invID, "code": invID, "invoice_number": invID, "invoice_date": BusinessToday(),
		"transfer_order_id": transferOrderID, "receipt_no": receiptNo,
		"from_entity": mv.fromID, "to_entity": mv.toID, "from_gstin": fromGSTIN, "to_gstin": toGSTIN,
		"from_store": fromWarehouse, "to_store": toWarehouse, "supply_type": supply,
		"taxable_value": PaiseToRupees(taxable), "cgst": PaiseToRupees(cgst), "sgst": PaiseToRupees(sgst), "igst": PaiseToRupees(igst),
		"total_tax": PaiseToRupees(cgst + sgst + igst), "invoice_value": PaiseToRupees(taxable + cgst + sgst + igst),
		"lines": out, "status": "Issued",
	}
	raw, err := json.Marshal(inv)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(fmt.Sprintf(
		`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'TransferInvoice', $2, 'Issued', $3)`, schema),
		invID, raw, userID); err != nil {
		return "", err
	}
	for _, head := range []struct {
		name, account string
		paise         int64
	}{{"CGST", "2200", cgst}, {"SGST", "2201", sgst}, {"IGST", "2202", igst}} {
		if head.paise <= 0 {
			continue
		}
		id := fmt.Sprintf("ICT-%s-R%d-%s", transferOrderID, receiptNo, head.name)
		data := map[string]interface{}{
			"id": id, "code": id, "transaction_date": BusinessToday(),
			"narration":   fmt.Sprintf("%s on tax invoice %s for stock transfer %s", head.name, invID, transferCode),
			"from_entity": mv.fromID, "from_account_code": head.account, // the sender's output GST
			"to_entity": mv.toID, "to_account_code": "1500", // the receiver's input credit
			"amount": PaiseToRupees(head.paise), "status": "Approved",
			"source_doctype": "TransferOrder", "source_id": transferOrderID, "receipt_no": receiptNo,
			"tax_invoice": invID,
		}
		marshaled, err := json.Marshal(data)
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(fmt.Sprintf(
			`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'IntercompanyTransaction', $2, 'Approved', $3)`, schema),
			id, marshaled, userID); err != nil {
			return "", err
		}
		if err := postIntercompanyTransactionTx(tx, tenantID, schema, id, data); err != nil {
			return "", err
		}
	}
	return invID, nil
}
