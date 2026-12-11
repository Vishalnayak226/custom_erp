package engines

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Ask 432 (user, 2026-12-03): "by transaction required in stock movment & TO
// & TI"; the owner chose "load lines from a doc". Move Stock and New Transfer
// take a document's number and get its items and quantities, so a whole
// receipt is moved or sent on in one step instead of item by item:
//
//	GRN - what the receipt accepted and posted, at its store;
//	TI  - a TO as the receiving store sees it: the good units it received;
//	TO  - a TO as the sending store sees it, before dispatch: its lines.

// StockDocLine is one item of a document, summed over its lots.
type StockDocLine struct {
	SKU  string `json:"sku"`
	Name string `json:"name,omitempty"`
	Qty  int    `json:"qty"`
}

// StockDocLines is what a document gives Move Stock or New Transfer. From and
// To are where Move Stock starts: GRN and TI from where their receipts land
// (Locations by Transaction) to Main; TO from Main to where dispatch takes
// stock first.
type StockDocLines struct {
	Kind   string         `json:"kind"`
	ID     string         `json:"id"`
	Number string         `json:"number"`
	Status string         `json:"status"`
	Store  string         `json:"store"`
	From   string         `json:"from_location"`
	To     string         `json:"to_location"`
	Lines  []StockDocLine `json:"lines"`
}

// What a screen reads a document for.
const (
	StockDocForMove     = "move"     // Move Stock at one store
	StockDocForTransfer = "transfer" // New Transfer: send on what was received
)

func stockDocError(msg string) error { return stockLocationError("STKLOC-0866", msg) }

// StockDocLinesFor reads the GRN or TO numbered number. For a move, store is
// the store moving the stock and the document must belong to it: a TO there
// is its TI when the store received it, its TO when the store sends it. For a
// transfer a TO is always read as received (TI).
func StockDocLinesFor(tenantID, number, store, purpose string) (StockDocLines, error) {
	var out StockDocLines
	number, store = strings.TrimSpace(number), strings.TrimSpace(store)
	if number == "" {
		return out, stockDocError("Type or scan a GRN or TO number.")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return out, err
	}
	keys := []string{number}
	if up := strings.ToUpper(number); up != number {
		keys = append(keys, up)
	}
	var raw string
	var doctype string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT id, doctype, data, status FROM %s.documents
		WHERE doctype IN ('GRN', 'TransferOrder', 'StockMove') AND deleted_at IS NULL
		  AND (id = ANY($1) OR data->>'code' = ANY($1) OR data->>'transfer_number' = ANY($1))
		ORDER BY CASE WHEN id = ANY($1) THEN 0 ELSE 1 END LIMIT 1`, schema), pq.Array(keys)).Scan(&out.ID, &doctype, &raw, &out.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return out, stockDocError(fmt.Sprintf("No GRN, TO or ST is numbered %s.", number))
	}
	if err != nil {
		return out, err
	}
	data := map[string]interface{}{}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return out, err
	}
	qty, order := map[string]int{}, []string{}
	add := func(sku string, n int) {
		if sku = strings.TrimSpace(sku); sku == "" || n <= 0 {
			return
		}
		if _, seen := qty[sku]; !seen {
			order = append(order, sku)
		}
		qty[sku] += n
	}

	if doctype == "StockMove" {
		// 507.2: an ST - a Move Stock record at one store - its items.
		out.Kind, out.Number, out.Store = "ST", out.ID, strField(data, "location")
		if sku := strField(data, "sku"); sku != "" {
			add(sku, int(numFromInterface(data["qty"])))
		}
		if ls, ok := data["lines"].([]interface{}); ok {
			for _, x := range ls {
				if l, ok := x.(map[string]interface{}); ok {
					add(strField(l, "sku"), int(numFromInterface(l["qty"])))
				}
			}
		}
		if len(order) == 0 {
			return out, stockDocError(fmt.Sprintf("%s has no items.", out.Number))
		}
		out.From, out.To = firstNonEmpty(strField(data, "to_location"), "MAIN"), "MAIN"
	} else if doctype == "GRN" {
		out.Kind, out.Number, out.Store = "GRN", firstNonEmpty(strField(data, "code"), out.ID), strField(data, "location")
		// A GRN posts its stock when Approved (postedAmountRules); a step-flow
		// GRN line by line, as each is posted.
		stepFlow := IsGRNStepFlow(data)
		if !stepFlow && out.Status != "Approved" {
			return out, stockDocError(fmt.Sprintf("%s is %s: nothing from it is in stock.", out.Number, out.Status))
		}
		for _, l := range grnLineMaps(data) {
			if stepFlow && !grnLinePosted(l) {
				continue
			}
			add(strField(l, "sku"), int(grnLineAcceptedQty(l)))
		}
		if len(order) == 0 {
			return out, stockDocError(fmt.Sprintf("%s has nothing posted to stock yet.", out.Number))
		}
		out.From, out.To = stockDefaultTo(schema, "Goods Receipt"), "MAIN"
	} else {
		out.Number = firstNonEmpty(strField(data, "transfer_number"), out.ID)
		from, to := strField(data, "from_warehouse"), strField(data, "to_warehouse")
		if purpose == StockDocForTransfer || (store != "" && store == to && store != from) {
			out.Kind, out.Store = "TI", to
			balances, err := loadTransferBalances(data)
			if err != nil {
				balances = nil // not dispatched yet: nothing received
			}
			for _, b := range balances {
				add(b.Sku, b.Received+b.Excess)
			}
			if len(order) == 0 {
				return out, stockDocError(fmt.Sprintf("%s has nothing received at %s yet.", out.Number, to))
			}
			out.From, out.To = stockDefaultTo(schema, "Transfer In"), "MAIN"
		} else {
			out.Kind, out.Store = "TO", from
			switch out.Status {
			case "Draft", "Pending Approval", "Approved", "Packed":
			default:
				return out, stockDocError(fmt.Sprintf("%s is %s: only a TO not yet dispatched can be moved at %s.", out.Number, out.Status, from))
			}
			lines, err := parseTransferItems(strField(data, "items"))
			if err != nil {
				return out, stockDocError(fmt.Sprintf("%s has no lines.", out.Number))
			}
			for _, l := range lines {
				add(l.Sku, l.Qty)
			}
			out.From, out.To = "MAIN", stockDefaultFrom(schema, "Transfer Out")
		}
	}
	if purpose != StockDocForTransfer && store != "" && out.Store != store {
		return out, stockDocError(fmt.Sprintf("%s belongs to %s, not this store.", out.Number, out.Store))
	}
	if out.From == "" {
		out.From = "MAIN"
	}
	if purpose == StockDocForTransfer {
		// 507.2 ("what is avl in that location"): a transfer sends no more
		// than the store has available now.
		if order, err = capToAvailable(schema, out.Store, order, qty); err != nil {
			return out, err
		}
		if len(order) == 0 {
			return out, stockDocError(fmt.Sprintf("Nothing from %s is available at %s now.", out.Number, out.Store))
		}
	}
	names := stockItemNames(db.DB, schema, order)
	out.Lines = make([]StockDocLine, 0, len(order))
	for _, sku := range order {
		out.Lines = append(out.Lines, StockDocLine{SKU: sku, Name: names[sku], Qty: qty[sku]})
	}
	return out, nil
}

// capToAvailable keeps each sku at no more than store has available (not
// reserved or held) and drops the ones it has none of, in order.
func capToAvailable(schema, store string, order []string, qty map[string]int) ([]string, error) {
	if len(order) == 0 {
		return order, nil
	}
	avail := map[string]int{}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT sku, COALESCE(available, 0) FROM %s.inventory_availability
		WHERE location_code = $1 AND sku = ANY($2)`, schema), store, pq.Array(order))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sku string
		var n float64
		if err := rows.Scan(&sku, &n); err != nil {
			return nil, err
		}
		avail[sku] = int(n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	kept := order[:0:0]
	for _, sku := range order {
		if n := avail[sku]; n > 0 {
			if qty[sku] > n {
				qty[sku] = n
			}
			kept = append(kept, sku)
		}
	}
	return kept, nil
}

// StockOnHandLines (507.2: "TO can be load from current Stock") is everything
// store has available now, as New Transfer's lines.
func StockOnHandLines(tenantID, store string) (StockDocLines, error) {
	out := StockDocLines{Kind: "STOCK", Number: "Current stock", Store: strings.TrimSpace(store), From: "MAIN", To: "MAIN"}
	if out.Store == "" {
		return out, stockDocError("Choose the From store first.")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return out, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT sku, COALESCE(available, 0) FROM %s.inventory_availability
		WHERE location_code = $1 AND COALESCE(available, 0) >= 1 ORDER BY sku`, schema), out.Store)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	qty, order := map[string]int{}, []string{}
	for rows.Next() {
		var sku string
		var n float64
		if err := rows.Scan(&sku, &n); err != nil {
			return out, err
		}
		if int(n) > 0 {
			order = append(order, sku)
			qty[sku] = int(n)
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if len(order) == 0 {
		return out, stockDocError(fmt.Sprintf("%s has no stock available now.", out.Store))
	}
	names := stockItemNames(db.DB, schema, order)
	out.Lines = make([]StockDocLine, 0, len(order))
	for _, sku := range order {
		out.Lines = append(out.Lines, StockDocLine{SKU: sku, Name: names[sku], Qty: qty[sku]})
	}
	return out, nil
}
