package engines

// Item 323.8 (asks 323, 331 and 345): stock that crosses legal entities.
//
// A transfer between locations of two legal entities is how stock moves from
// one entity to the other. Each receipt books what arrived as an intercompany
// sale at cost by the sender and an intercompany purchase at cost by the
// receiver: one IntercompanyTransaction, posted in the receipt's own database
// transaction through the existing two legs (engines/intercompany.go):
//
//	sender   (entity = from): Dr 1700 Due from Intercompany, Cr 1200 Inventory
//	receiver (entity = to):   Dr 1200 Inventory,            Cr 2500 Due to Intercompany
//
// at the item's cost with no margin, so the intercompany reconciliation, the
// eliminations and the consolidated trial balance read it like any other.
// Units lost in transit stay the sender's loss (written off as before) and
// never cross. Extra units, beyond what was sent, never left the sender's
// books, so they are not booked either. An item with no cost books nothing, as
// a sale does. The transfer's own approval stands for the document's, so it
// is created Approved and posted at once. A transfer is refused at creation
// unless both entities are set up and Active (inventory_entity_guard.go); if
// one is made Inactive while the stock is on the road, the receipt is refused
// and nothing is received until it is Active again.

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"wholeops_erp/db"
)

// entityMove is what a move between two locations means for legal entities.
type entityMove struct {
	crosses      bool   // the two ends belong to different legal entities
	fromID, toID string // their LegalEntity ids ("" when not set up)
	problem      string // why the move cannot be booked as intercompany ("" when it can)
}

// resolveLegalEntity finds the LegalEntity a location names, by id or by code
// (an id wins). It returns "" when none matches.
func resolveLegalEntity(schema, ref string) (id, status string, err error) {
	ref = strings.TrimSpace(ref)
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT id, COALESCE(status, '') FROM %s.documents
		 WHERE doctype = 'LegalEntity' AND deleted_at IS NULL AND (id = $1 OR data->>'code' = $1)
		 ORDER BY (id = $1) DESC LIMIT 1`, schema), ref).Scan(&id, &status)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	return id, status, err
}

// resolveEntityMove resolves both ends of a move to their legal entities.
func resolveEntityMove(schema string, from, to *requestLocation) (entityMove, error) {
	if !crossesEntities(from, to) {
		return entityMove{}, nil
	}
	fromID, fromStatus, err := resolveLegalEntity(schema, from.LegalEntity)
	if err != nil {
		return entityMove{}, err
	}
	toID, toStatus, err := resolveLegalEntity(schema, to.LegalEntity)
	if err != nil {
		return entityMove{}, err
	}
	if fromID != "" && fromID == toID { // one entity, named by id at one end and by code at the other
		return entityMove{}, nil
	}
	mv := entityMove{crosses: true, fromID: fromID, toID: toID}
	for _, end := range []struct {
		loc        *requestLocation
		id, status string
	}{{from, fromID, fromStatus}, {to, toID, toStatus}} {
		if end.id == "" {
			mv.problem = fmt.Sprintf("%s names legal entity %s, which is not set up", end.loc.label(), end.loc.LegalEntity)
			break
		}
		if end.status != "Active" {
			mv.problem = fmt.Sprintf("legal entity %s of %s is not Active", end.loc.LegalEntity, end.loc.label())
			break
		}
	}
	return mv, nil
}

// intercompanyStockLine is one item a receipt booked across entities.
type intercompanyStockLine struct {
	Sku      string  `json:"sku"`
	Qty      int     `json:"qty"`
	UnitCost float64 `json:"unit_cost"`
	Value    float64 `json:"value"`
}

// intercompanyStockDocID names the document one receipt books.
func intercompanyStockDocID(transferOrderID string, receiptNo int) string {
	return fmt.Sprintf("ICT-%s-R%d", transferOrderID, receiptNo)
}

// bookIntercompanyStockTx books, in the receipt's transaction, the units that
// crossed from the sender's legal entity to the receiver's. crossed holds the
// units per item that left the sender's books and arrived. It returns the
// IntercompanyTransaction id, or "" when the move stays inside one entity or
// carries no cost.
func bookIntercompanyStockTx(tx *sql.Tx, tenantID, schema, transferOrderID, transferCode string, receiptNo int,
	fromWarehouse, toWarehouse string, crossed map[string]int, userID string) (string, error) {
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return "", err
	}
	from, to := locs.get(fromWarehouse), locs.get(toWarehouse)
	mv, err := resolveEntityMove(schema, from, to)
	if err != nil || !mv.crosses {
		return "", err
	}
	skus := make([]string, 0, len(crossed))
	for sku, qty := range crossed {
		if qty > 0 {
			skus = append(skus, sku)
		}
	}
	sort.Strings(skus)
	// Item 340.17: a transfer dispatched into Stock in Transit sends at the cost
	// it was dispatched at, and the sender's leg credits 1260, not 1200.
	transitCosts, transitPosted := transferTransitTx(tx, schema, transferOrderID)
	fromAccount := accountInventory
	if transitPosted {
		fromAccount = accountStockInTransit
	}
	var lines []intercompanyStockLine
	var totalPaise int64
	for _, sku := range skus {
		costPaise, ok := ResolveQuoteUnitCostPaise(tenantID, sku)
		if transitPosted {
			costPaise, ok = transitCosts[sku], transitCosts[sku] > 0
		}
		if !ok || costPaise <= 0 {
			continue
		}
		value := costPaise * int64(crossed[sku])
		totalPaise += value
		lines = append(lines, intercompanyStockLine{Sku: sku, Qty: crossed[sku], UnitCost: PaiseToRupees(costPaise), Value: PaiseToRupees(value)})
	}
	if totalPaise <= 0 {
		return "", nil
	}
	refused := func(why string) error {
		return &ValidationError{Code: "STOCKT-0111", Message: fmt.Sprintf(
			"%s to %s crosses legal entities and its intercompany entry cannot be booked, so nothing was received: %s", from.label(), to.label(), why)}
	}
	if mv.problem != "" {
		return "", refused(mv.problem)
	}
	if strings.TrimSpace(transferCode) == "" {
		transferCode = transferOrderID
	}
	id := intercompanyStockDocID(transferOrderID, receiptNo)
	data := map[string]interface{}{
		"id": id, "code": id,
		"transaction_date":  BusinessToday(),
		"narration":         fmt.Sprintf("Stock transfer %s, receipt %d, at cost", transferCode, receiptNo),
		"from_entity":       mv.fromID,
		"from_account_code": fromAccount,
		"to_entity":         mv.toID,
		"to_account_code":   accountInventory,
		"amount":            PaiseToRupees(totalPaise),
		"status":            "Approved",
		"source_doctype":    "TransferOrder",
		"source_id":         transferOrderID,
		"receipt_no":        receiptNo,
		"from_location":     fromWarehouse,
		"to_location":       toWarehouse,
		"lines":             lines,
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
		var v *ValidationError
		if errors.As(err, &v) { // a posting rule said no: say so in the receipt's words
			return "", refused(v.Message)
		}
		return "", err
	}
	if _, err := bookTransferTaxInvoiceTx(tx, tenantID, schema, transferOrderID, transferCode, receiptNo, mv, fromWarehouse, toWarehouse, lines, userID); err != nil {
		return "", err
	}
	return id, nil
}
