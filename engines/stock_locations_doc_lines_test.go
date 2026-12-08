package engines

import (
	"encoding/json"
	"errors"
	"testing"
	"wholeops_erp/db"
)

// Ask 432: by transaction. Pinned: a move of several lines is all or nothing
// and records its lines and source under one number; a GRN, a TI (a TO the
// store received) and a TO (one the store is sending) give their items, and
// a document of another store, one not yet in stock or already dispatched is
// refused with STKLOC-0866.
func TestStockMoveByTransaction(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const (
		store = "S432-STORE"
		other = "S432-OTHER"
		skuA  = "S432-A"
		skuB  = "S432-B"
	)
	docIDs := []string{store, other, "S432-GRN", "S432-GRN2", "S432-TO1", "S432-TO2", "S432-TO3"}
	restore := func() {
		for _, sku := range []string{skuA, skuB} {
			db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE sku = $1", sku)
			db.DB.Exec("DELETE FROM "+schema+".stock_location_balance WHERE sku = $1", sku)
		}
		for _, id := range docIDs {
			db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = $1", id)
		}
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype = 'StockMove' AND data->>'location' = $1", store)
	}
	restore()
	defer restore()

	insert := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, raw, status); err != nil {
			t.Fatalf("%s %s: %v", doctype, id, err)
		}
	}
	insert(store, "Location", "Active", map[string]interface{}{"code": store, "name": "S432 Store", "type": "Store", "status": "Active"})
	insert(other, "Location", "Active", map[string]interface{}{"code": other, "name": "S432 Other", "type": "Store", "status": "Active"})
	if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $3, 10, 10), ($2, $3, 4, 4)", skuA, skuB, store); err != nil {
		t.Fatalf("stock: %v", err)
	}
	locQty := func(sku, code string) int {
		t.Helper()
		rows, err := StockLocationBalances(tenantID, sku, store)
		if err != nil {
			t.Fatalf("balances: %v", err)
		}
		for _, r := range rows {
			if r.Code == code {
				return r.Qty
			}
		}
		return 0
	}
	var ve *ValidationError

	// One line short: nothing moves.
	if _, err := MoveStock(tenantID, StockMoveRequest{Store: store, From: "MAIN", To: "DAMAGE",
		Lines: []StockMoveLine{{SKU: skuA, Qty: 3}, {SKU: skuB, Qty: 9}}}, "system", "tester"); !errors.As(err, &ve) || ve.Code != "STKLOC-0864" {
		t.Fatalf("B short: want STKLOC-0864, got %v", err)
	}
	if locQty(skuA, "MAIN") != 10 || locQty(skuA, "DAMAGE") != 0 {
		t.Fatalf("a refused move moved A: Main %d, Damage %d", locQty(skuA, "MAIN"), locQty(skuA, "DAMAGE"))
	}
	if _, err := MoveStock(tenantID, StockMoveRequest{Store: store, From: "MAIN", To: "DAMAGE",
		Lines: []StockMoveLine{{SKU: skuA, Qty: 1}, {SKU: skuB, Qty: 0}}}, "system", "tester"); !errors.As(err, &ve) || ve.Code != "STKLOC-0863" {
		t.Errorf("a 0 line: want STKLOC-0863, got %v", err)
	}

	// Two lines of A merge; one number for the lot.
	number, err := MoveStock(tenantID, StockMoveRequest{Store: store, From: "MAIN", To: "DAMAGE", SourceDoc: "S432-GRN",
		Lines: []StockMoveLine{{SKU: skuA, Qty: 3}, {SKU: skuB, Qty: 2}, {SKU: skuA, Qty: 1}}}, "system", "tester")
	if err != nil {
		t.Fatalf("multi-line move: %v", err)
	}
	if locQty(skuA, "MAIN") != 6 || locQty(skuA, "DAMAGE") != 4 || locQty(skuB, "MAIN") != 2 || locQty(skuB, "DAMAGE") != 2 {
		t.Fatalf("after the move: A %d/%d, B %d/%d", locQty(skuA, "MAIN"), locQty(skuA, "DAMAGE"), locQty(skuB, "MAIN"), locQty(skuB, "DAMAGE"))
	}
	var raw string
	if err := db.DB.QueryRow("SELECT data FROM "+schema+".documents WHERE id = $1 AND doctype = 'StockMove'", number).Scan(&raw); err != nil {
		t.Fatalf("move record: %v", err)
	}
	var rec struct {
		Qty       int    `json:"qty"`
		LineCount int    `json:"line_count"`
		SourceDoc string `json:"source_doc"`
		Lines     []struct {
			SKU string `json:"sku"`
			Qty int    `json:"qty"`
		} `json:"lines"`
	}
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		t.Fatalf("record: %v", err)
	}
	if rec.Qty != 6 || rec.LineCount != 2 || rec.SourceDoc != "S432-GRN" || len(rec.Lines) != 2 || rec.Lines[0].SKU != skuA || rec.Lines[0].Qty != 4 {
		t.Errorf("record: %+v", rec)
	}

	lines := func(d StockDocLines) map[string]int {
		m := map[string]int{}
		for _, l := range d.Lines {
			m[l.SKU] = l.Qty
		}
		return m
	}
	// GRN: the accepted quantity, summed per item; typed in lower case.
	insert("S432-GRN", "GRN", "Approved", map[string]interface{}{"code": "S432-GRN", "location": store,
		"received_items": `[{"sku":"S432-A","qty":5,"rejected_qty":1},{"sku":"S432-B","qty":3,"accepted_qty":2},{"sku":"S432-A","qty":1}]`})
	d, err := StockDocLinesFor(tenantID, "s432-grn", store, StockDocForMove)
	if err != nil {
		t.Fatalf("GRN: %v", err)
	}
	if got := lines(d); d.Kind != "GRN" || d.Store != store || d.To != "MAIN" || d.From == "" || got[skuA] != 5 || got[skuB] != 2 || len(got) != 2 {
		t.Errorf("GRN: %+v", d)
	}
	if _, err := StockDocLinesFor(tenantID, "S432-GRN", other, StockDocForMove); !errors.As(err, &ve) || ve.Code != "STKLOC-0866" {
		t.Errorf("GRN at another store: want STKLOC-0866, got %v", err)
	}
	insert("S432-GRN2", "GRN", "Draft", map[string]interface{}{"code": "S432-GRN2", "location": store, "received_items": `[{"sku":"S432-A","qty":5}]`})
	if _, err := StockDocLinesFor(tenantID, "S432-GRN2", store, StockDocForMove); !errors.As(err, &ve) || ve.Code != "STKLOC-0866" {
		t.Errorf("draft GRN: want STKLOC-0866, got %v", err)
	}

	// TI: a TO this store received gives the good units it received.
	insert("S432-TO1", "TransferOrder", "Partially Received", map[string]interface{}{"transfer_number": "S432-TO1", "from_warehouse": other, "to_warehouse": store,
		"transfer_balance": `[{"sku":"S432-A","dispatched":5,"received":3,"excess":1},{"sku":"S432-B","dispatched":2}]`})
	d, err = StockDocLinesFor(tenantID, "S432-TO1", store, StockDocForMove)
	if err != nil {
		t.Fatalf("TI: %v", err)
	}
	if got := lines(d); d.Kind != "TI" || d.Store != store || got[skuA] != 4 || len(got) != 1 {
		t.Errorf("TI: %+v", d)
	}
	d, err = StockDocLinesFor(tenantID, "S432-TO1", "", StockDocForTransfer)
	if err != nil || d.Kind != "TI" || d.Store != store {
		t.Errorf("TI for a transfer: %+v, %v", d, err)
	}

	// TO: one this store is sending, before dispatch; a cancelled line is left out.
	insert("S432-TO2", "TransferOrder", "Approved", map[string]interface{}{"transfer_number": "S432-TO2", "from_warehouse": store, "to_warehouse": other,
		"items": `[{"sku":"S432-B","qty":2},{"sku":"S432-A","qty":1,"cancelled":true}]`})
	d, err = StockDocLinesFor(tenantID, "S432-TO2", store, StockDocForMove)
	if err != nil {
		t.Fatalf("TO: %v", err)
	}
	if got := lines(d); d.Kind != "TO" || d.From != "MAIN" || got[skuB] != 2 || len(got) != 1 {
		t.Errorf("TO: %+v", d)
	}
	insert("S432-TO3", "TransferOrder", "Dispatched", map[string]interface{}{"transfer_number": "S432-TO3", "from_warehouse": store, "to_warehouse": other,
		"items": `[{"sku":"S432-B","qty":2}]`})
	if _, err := StockDocLinesFor(tenantID, "S432-TO3", store, StockDocForMove); !errors.As(err, &ve) || ve.Code != "STKLOC-0866" {
		t.Errorf("dispatched TO: want STKLOC-0866, got %v", err)
	}
	if _, err := StockDocLinesFor(tenantID, "S432-NONE", store, StockDocForMove); !errors.As(err, &ve) || ve.Code != "STKLOC-0866" {
		t.Errorf("unknown number: want STKLOC-0866, got %v", err)
	}
}
