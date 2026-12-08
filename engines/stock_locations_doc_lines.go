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
		WHERE doctype IN ('GRN', 'TransferOrder') AND deleted_at IS NULL
		  AND (id = ANY($1) OR data->>'code' = ANY($1) OR data->>'transfer_number' = ANY($1))
		ORDER BY CASE WHEN id = ANY($1) THEN 0 ELSE 1 END LIMIT 1`, schema), pq.Array(keys)).Scan(&out.ID, &doctype, &raw, &out.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return out, stockDocError(fmt.Sprintf("No GRN or TO is numbered %s.", number))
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

	if doctype == "GRN" {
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
	names := stockItemNames(db.DB, schema, order)
	out.Lines = make([]StockDocLine, 0, len(order))
	for _, sku := range order {
		out.Lines = append(out.Lines, StockDocLine{SKU: sku, Name: names[sku], Qty: qty[sku]})
	}
	return out, nil
}
