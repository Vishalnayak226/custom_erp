package engines

import (
	"encoding/json"
	"math"
	"testing"
	"wholeops_erp/db"
)

// TestGRNStepsRejectedUnitStaysOutOfStock (FA-20261005-05): a receipt of 10
// with 1 rejected unit posts 9 into stock, and the posted view reports the
// same 9 accepted and 1 rejected that the screen's posting message states.
func TestGRNStepsRejectedUnitStaysOutOfStock(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID = "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	if !grnLineTablesReady(db.DB, schema) {
		t.Skip("needs migrations_stage94_grn_steps.sql")
	}
	const (
		sku, vend, po, grnID, location = "TESTA5-ITEM", "TESTA5-VEND", "TESTA5-PO", "TESTA5-GRN", "TESTA5-LOC"
	)
	preserveSeries(t, schema, "DN", "VCN", "GRNBatchSeq", "VendorInvoice", "GRN")
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".gl_postings WHERE document_id = $1", grnID)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype = 'StockLedgerEntry' AND (data->>'voucher_id' = $1 OR data->>'voucher_id' LIKE $1 || '-C%')", grnID)
		db.DB.Exec("DELETE FROM "+schema+".grn_line WHERE grn_id = $1", grnID)
		db.DB.Exec("DELETE FROM "+schema+".grn_line_change WHERE grn_id = $1", grnID)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE id IN ($1,$2,$3,$4)", sku, vend, po, grnID)
		db.DB.Exec("DELETE FROM "+schema+".item_cost WHERE item_code = $1", sku)
		db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE sku = $1", sku)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype IN ('Batch','StockLedgerEntry') AND (data->>'item' = $1 OR data->>'item_id' = $1)", sku)
	}
	cleanup()
	defer cleanup()
	insert := func(id, doctype, status string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, raw, status); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	lines := func(rows ...map[string]interface{}) string {
		raw, _ := json.Marshal(rows)
		return string(raw)
	}
	insert(sku, "Item", "Active", map[string]interface{}{"code": sku, "name": "A5 Kurta", "hsn_code": "6204", "gst_rate": 5.0, "mrp": 199.0})
	insert(vend, "Vendor", "Active", map[string]interface{}{"code": vend, "name": "A5 Vendor"})
	insert(po, "PurchaseOrder", "Approved", map[string]interface{}{"code": po, "vendor": vend, "gst_mode": GSTModeExclusive, "total_amount": 1000, "grand_total": 1050,
		"items": lines(map[string]interface{}{"sku": sku, "qty": 10, "rate": 100.0})})
	payload := map[string]interface{}{
		"flow": "steps", "po_ids": po, "location": location,
		"vendor_invoice_no": "INV-A5-1", "vendor_invoice_date": "2026-11-15", "vendor_invoice_amount": 1050,
		"received_items": lines(map[string]interface{}{"sku": sku, "qty": 10, "invoice_rate": 100}),
	}
	if err := PrepareGRNPricing(tenantID, true, payload); err != nil {
		t.Fatalf("pricing: %v", err)
	}
	if err := PrepareGRNSteps(tenantID, "system", true, payload); err != nil {
		t.Fatalf("steps: %v", err)
	}
	if err := PrepareGRNBatchNumbers(tenantID, true, payload); err != nil {
		t.Fatalf("batch: %v", err)
	}
	payload["code"] = grnID
	insert(grnID, "GRN", strField(payload, "status"), payload)
	SyncGRNLineRows(tenantID, grnID)

	one, why := 1.0, "Torn in transit"
	if _, err := VerifyGRNStep(tenantID, "system", "Super Admin", grnID, GRNVerifyInput{Lines: []GRNVerifyLine{{LineNo: 1, RejectedQty: &one, RejectionReason: &why}}, Reason: "one torn"}); err != nil {
		t.Fatalf("verify: %v", err)
	}
	v, err := PriceCheckGRNStep(tenantID, "system", grnID, GRNPriceCheckInput{Regroup: true})
	if err != nil || len(v.Children) == 0 {
		t.Fatalf("view: %v children %d", err, len(v.Children))
	}
	if v, err = PostGRNChildStep(tenantID, "system", "", grnID, v.Children[0].Key, GRNPostInput{}); err != nil {
		t.Fatalf("post: %v", err)
	}
	var acc, rej float64
	for _, l := range v.Lines {
		acc += l.AcceptedQty
		rej += l.RejectedQty + l.DamagedQty
	}
	if acc != 9 || rej != 1 {
		t.Fatalf("posted view says %v accepted, %v rejected; want 9 and 1", acc, rej)
	}
	// The ledger keeps the rejected unit apart: 9 sellable, 1 set aside.
	var onHand, available, setAside float64
	db.DB.QueryRow("SELECT COALESCE(SUM(on_hand),0)::float8, COALESCE(SUM(available),0)::float8, COALESCE(SUM(qc_hold+damaged),0)::float8 FROM "+schema+".inventory_availability WHERE sku = $1 AND location_code = $2", sku, location).Scan(&onHand, &available, &setAside)
	if available != 9 || setAside != 1 || onHand != 10 {
		t.Fatalf("on hand %v, available %v, set aside %v; want 10, 9, 1 (the rejected unit must not become sellable)", onHand, available, setAside)
	}
	// 370.26: the GRN booked 9, so the stock value counts 9 - the rejected
	// unit is the vendor's until accepted. A customer return's QC-Hold units
	// (no GRN entry) are the company's and stay counted.
	if held := grnRejectedHeldBySKU(db.DB, schema)[sku]; held != 1 {
		t.Fatalf("GRN-rejected units held: %v, want 1", held)
	}
	if held := grnRejectedHeldBySKU(db.DB, schema, "ELSEWHERE-370")[sku]; held != 0 {
		t.Fatalf("another store's cut counted the rejected unit: %v", held)
	}
	if _, err := db.DB.Exec("UPDATE "+schema+".inventory_availability SET on_hand = on_hand + 2, qc_hold = qc_hold + 2 WHERE sku = $1 AND location_code = $2", sku, location); err != nil {
		t.Fatalf("customer-return hold: %v", err)
	}
	if held := grnRejectedHeldBySKU(db.DB, schema)[sku]; held != 1 {
		t.Fatalf("with a customer return on hold, GRN-rejected units: %v, want still 1", held)
	}
	var value float64
	if err := eachInventoryValuationRow(tenantID, map[string]string{}, func(row map[string]interface{}) error {
		if row["sku"] == sku {
			value, _ = row["total_value"].(float64)
		}
		return nil
	}); err != nil {
		t.Fatalf("valuation: %v", err)
	}
	var rate int64
	db.DB.QueryRow("SELECT COALESCE(avg_unit_cost_paise, 0) FROM "+schema+".item_cost WHERE item_code = $1", sku).Scan(&rate)
	if want := PaiseToRupees(rate * 11); rate == 0 || value != want {
		t.Fatalf("stock value %v at %d paise, want 11 units (9 accepted + 2 customer-return) = %v", value, rate, want)
	}
	// The catalog's Stock Valuation Summary takes the same unit off (erp-08
	// found the two reports apart), and its control total agrees with its rows.
	p := map[string]string{"location": location}
	def, ok := reportRegistry["cat-stock-valuation-summary"]
	if !ok {
		t.Fatal("cat-stock-valuation-summary is not wired")
	}
	rows, err := def.Run(tenantID, p)
	if err != nil {
		t.Fatalf("stock valuation summary: %v", err)
	}
	var catValue float64
	for _, r := range rows {
		catValue += catNum(r["stock_value_at_purchase_price"])
	}
	if want := PaiseToRupees(rate * 11); math.Abs(catValue-want) > 0.01 {
		t.Fatalf("Stock Valuation Summary %v, want %v as Inventory Valuation", catValue, want)
	}
	ctl, err := catStockValuationControls(tenantID, p, rows)
	if err != nil {
		t.Fatalf("controls: %v", err)
	}
	if math.Abs(ctl.DetailTotal-ctl.SummaryTotal) > 0.01 {
		t.Fatalf("control total %v against the rows' %v", ctl.SummaryTotal, ctl.DetailTotal)
	}
}
