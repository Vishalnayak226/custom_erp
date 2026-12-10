package engines

import (
	"encoding/json"
	"testing"
	"time"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// 495.20 (roadmap 482.4): one web order followed end to end through the
// engine calls the screens make - promise, split across two stores,
// re-sourcing a line to a third store, pick and pack, a package split into two
// boxes, OMS bills, bookings, labels, manifests and handover, a delivery
// exception that ends in return to origin, the RTO return received and QC'd,
// its refund paid - and then the order is checked against the stock, the
// ledger and the order-to-cash reconciliation.
func TestOmnichannelOrderEndToEnd(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID = "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const (
		orderID = "T495-OC-SO"
		lineA   = "T495-OC-SOL-A"
		lineB   = "T495-OC-SOL-B"
		skuA    = "T495-OC-A"
		skuB    = "T495-OC-B"
		s1      = "T495-OC-S1" // A's first store; it cannot ship, so A moves to s3
		s2      = "T495-OC-S2" // B's store
		s3      = "T495-OC-S3"
		courier = "T495-OC-COURIER"
	)
	var made []string // documents with generated ids, removed at the end
	cleanup := func() {
		sweep := `(id LIKE 'T495-OC-%' OR data->>'order_id' = $1 OR data->>'sales_order_id' = $1 OR data->>'original_order_id' = $1
			OR (doctype = 'Manifest' AND data->>'courier' = $2) OR id = ANY($3))`
		ids := pq.Array(made)
		db.DB.Exec("DELETE FROM "+schema+".gl_postings WHERE document_id IN (SELECT id FROM "+schema+".documents WHERE "+sweep+")", orderID, courier, ids)
		db.DB.Exec("DELETE FROM "+schema+".gl_postings WHERE document_id = ANY($1)", ids)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype = 'StockLedgerEntry' AND data->>'item_id' IN ($1, $2)", skuA, skuB)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype = 'NDRCase' AND data->>'booking_id' IN (SELECT id FROM "+schema+".documents WHERE doctype = 'LogisticsBooking' AND data->>'order_id' = $1)", orderID)
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE "+sweep, orderID, courier, ids)
		db.DB.Exec("DELETE FROM "+schema+".inventory_reservation WHERE sku IN ($1, $2)", skuA, skuB)
		db.DB.Exec("DELETE FROM "+schema+".bin_allocation WHERE sku IN ($1, $2)", skuA, skuB)
		db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE sku IN ($1, $2)", skuA, skuB)
	}
	cleanup()
	t.Cleanup(cleanup)

	seed := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		data["code"] = id
		b, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, b, status); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	stock := func(sku, loc string, qty int) {
		t.Helper()
		if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, $3, $3)", sku, loc, qty); err != nil {
			t.Fatalf("stock %s@%s: %v", sku, loc, err)
		}
	}
	shelf := func(sku, loc string) (onHand, reserved int) {
		_ = db.DB.QueryRow("SELECT on_hand, reserved FROM "+schema+".inventory_availability WHERE sku = $1 AND location_code = $2", sku, loc).Scan(&onHand, &reserved)
		return
	}
	for _, sku := range []string{skuA, skuB} {
		seed(sku, "Item", "Active", map[string]interface{}{"name": sku, "barcode": sku, "status": "Active", "standard_cost": 40,
			"hsn_code": "6109", "gst_rate": 18.0, "tax_treatment": "Taxable", "sale_price": 118.0})
	}
	for _, s := range []string{s1, s2, s3} {
		seed(s, "Location", "Active", map[string]interface{}{"name": s, "type": "Store", "status": "Active"})
	}
	stock(skuA, s1, 2)
	stock(skuB, s2, 1)
	stock(skuA, s3, 5)

	// 1. Promise. Each line is promised from its store's stock, and the order
	// takes the later of the two dates. The setting is put back at once, so
	// no other test reads it.
	if err := SetSetting(tenantID, SettingPromiseDates, "true", "system"); err != nil {
		t.Fatalf("promise setting: %v", err)
	}
	pA, errA := PromiseForLine(tenantID, skuA, 2, s1, "Web")
	pB, errB := PromiseForLine(tenantID, skuB, 1, s2, "Web")
	db.DB.Exec("DELETE FROM "+schema+".system_settings WHERE key = $1", SettingPromiseDates)
	settingsCacheMu.Lock()
	delete(settingsCache, settingsCacheKey(schema, SettingPromiseDates))
	settingsCacheMu.Unlock()
	if errA != nil || errB != nil || pA.Date == "" || pB.Date == "" {
		t.Fatalf("line promises: A %+v %v, B %+v %v", pA, errA, pB, errB)
	}
	op := OrderPromise([]string{skuA, skuB}, []PromiseResult{pA, pB})
	want := pA.Date
	if pB.Date > want {
		want = pB.Date
	}
	if op.Date != want {
		t.Fatalf("order promise %+v, want the later line date %s", op, want)
	}

	// 2. The order: A at s1 and B at s2, so it is released as two tasks.
	seed(orderID, "SalesOrder", "Reserved", map[string]interface{}{"order_status": "Reserved", "channel": "Web", "total_amount": 354,
		"customer_name": "T495 Customer", "shipping_address": "1 Test Road, Bengaluru 560001", "payment_status": "Confirmed", "promise_date": op.Date})
	seed(lineA, "SalesOrderLine", "Reserved", map[string]interface{}{"order_id": orderID, "sku": skuA, "qty": 2, "unit_price": 118.0, "location_code": s1, "line_status": "Reserved"})
	seed(lineB, "SalesOrderLine", "Reserved", map[string]interface{}{"order_id": orderID, "sku": skuB, "qty": 1, "unit_price": 118.0, "location_code": s2, "line_status": "Reserved"})
	for _, l := range []struct {
		sku, loc, line string
		qty            int
	}{{skuA, s1, lineA, 2}, {skuB, s2, lineB, 1}} {
		if _, err := CreateReservation(tenantID, l.sku, l.loc, l.qty, "Online", 0, ReservationAttribution{OrderID: orderID, LineID: l.line}); err != nil {
			t.Fatalf("reserve %s: %v", l.sku, err)
		}
	}
	tasks, _, err := ReleaseOrderToFulfillment(tenantID, orderID, "system")
	if err != nil || len(tasks) != 2 {
		t.Fatalf("release: %v %v, want two tasks", tasks, err)
	}
	taskAt := map[string]string{}
	for _, id := range tasks {
		var loc string
		db.DB.QueryRow("SELECT data->>'location_code' FROM "+schema+".documents WHERE id = $1", id).Scan(&loc)
		taskAt[loc] = id
	}
	if taskAt[s1] == "" || taskAt[s2] == "" {
		t.Fatalf("tasks by store: %v", taskAt)
	}

	// 3. Re-sourcing: s1 cannot ship A, so a person moves it to s3. s1's
	// reservation is released and s3 holds the two units.
	moved, err := MoveFulfillmentTask(tenantID, taskAt[s1], s3, "store short", "system")
	if err != nil || len(moved.NewTasks) != 1 {
		t.Fatalf("move A to s3: %+v %v", moved, err)
	}
	taskA, taskB := moved.NewTasks[0], taskAt[s2]
	if _, r := shelf(skuA, s1); r != 0 {
		t.Errorf("s1 still reserves %d after the move", r)
	}
	if _, r := shelf(skuA, s3); r != 2 {
		t.Errorf("s3 reserves %d after the move, want 2", r)
	}

	// 4. Pick and pack both tasks.
	for task, line := range map[string]struct {
		sku string
		qty int
	}{taskA: {skuA, 2}, taskB: {skuB, 1}} {
		for i := 0; i < line.qty; i++ {
			if _, _, err := ScanPickItem(tenantID, task, line.sku); err != nil {
				t.Fatalf("pick %s: %v", line.sku, err)
			}
		}
		for i := 0; i < line.qty; i++ {
			if _, _, err := ScanPackItem(tenantID, task, line.sku); err != nil {
				t.Fatalf("pack %s: %v", line.sku, err)
			}
		}
		if err := CompletePackTask(tenantID, task); err != nil {
			t.Fatalf("complete pack %s: %v", task, err)
		}
	}

	// 5. Packages: A's two units go out in two boxes, B in one. Book does what
	// the screen does: one booking per task, which names the task's first box
	// (47.11.8b). The label waits until every box of the task is billed (495.28).
	pkgA, err := CreateShippingPackageFromTask(tenantID, taskA, "system")
	if err != nil {
		t.Fatalf("package A: %v", err)
	}
	pkgA2, err := SplitShippingPackage(tenantID, pkgA, []ShippingPackageLine{{SKU: skuA, Qty: 1}}, "system")
	if err != nil {
		t.Fatalf("split A: %v", err)
	}
	pkgB, err := CreateShippingPackageFromTask(tenantID, taskB, "system")
	if err != nil {
		t.Fatalf("package B: %v", err)
	}
	made = append(made, pkgA, pkgA2, pkgB)
	bill := func(pkg string) {
		t.Helper()
		id, _, err := GenerateOMSBillForPackage(tenantID, pkg, "system", PackInvoiceOptions{})
		if err != nil {
			t.Fatalf("bill %s: %v", pkg, err)
		}
		made = append(made, id)
	}
	bill(pkgA)
	bill(pkgB)
	bookA, err := CreateLogisticsBooking(tenantID, orderID, taskA, courier, "", "560001", 40)
	if err != nil {
		t.Fatalf("book A: %v", err)
	}
	bookB, err := CreateLogisticsBooking(tenantID, orderID, taskB, courier, "", "560001", 40)
	if err != nil {
		t.Fatalf("book B: %v", err)
	}
	made = append(made, bookA, bookB)
	if _, err := GenerateShippingLabel(tenantID, bookA); err == nil {
		t.Fatal("A's label printed while its split box had no bill")
	}
	bill(pkgA2)
	for _, bk := range []string{bookA, bookB} {
		if _, err := GenerateShippingLabel(tenantID, bk); err != nil {
			t.Fatalf("label %s: %v", bk, err)
		}
	}

	// 6. One manifest per store, handed over: the order is Shipped, the stock
	// leaves each store once, and each box is shipped with one posted ERP bill.
	for _, store := range []string{s3, s2} {
		m, n, err := GenerateManifest(tenantID, courier, store)
		if err != nil || n != 1 {
			t.Fatalf("manifest %s: %s %d %v, want 1 booking", store, m, n, err)
		}
		made = append(made, m)
		if err := HandoverManifest(tenantID, m, "system"); err != nil {
			t.Fatalf("handover %s: %v", store, err)
		}
	}
	if st, _, _ := GetOrderStatus(tenantID, orderID); st != "Shipped" {
		t.Fatalf("order after handover: %q, want Shipped", st)
	}
	if oh, r := shelf(skuA, s3); oh != 3 || r != 0 {
		t.Errorf("s3 A after dispatch: on_hand %d reserved %d, want 3/0", oh, r)
	}
	if oh, r := shelf(skuB, s2); oh != 0 || r != 0 {
		t.Errorf("s2 B after dispatch: on_hand %d reserved %d, want 0/0", oh, r)
	}
	if oh, r := shelf(skuA, s1); oh != 2 || r != 0 {
		t.Errorf("s1 A was touched: on_hand %d reserved %d, want 2/0", oh, r)
	}
	for _, pkg := range []string{pkgA, pkgA2, pkgB} {
		if p, _ := loadShippingPackage(schema, pkg); p == nil || p.Status != "Shipped" {
			t.Errorf("box %s after handover: %+v, want Shipped", pkg, p)
		}
	}
	var invoices int
	var invoiced float64
	db.DB.QueryRow("SELECT COUNT(*), COALESCE(SUM((data->>'total_amount')::numeric), 0) FROM "+schema+".documents WHERE doctype = 'SalesInvoice' AND data->>'sales_order_id' = $1 AND deleted_at IS NULL", orderID).Scan(&invoices, &invoiced)
	if invoices != 3 || invoiced != 354 {
		t.Fatalf("ERP bills after handover: %d totalling %v, want 3 totalling 354 (one per box, no order-level second invoice)", invoices, invoiced)
	}

	// 7. Delivery: B arrives; A's parcel fails delivery and the exception is
	// resolved as return to origin.
	if err := RecordDeliveryEvent(tenantID, bookB, "Delivered", "system"); err != nil {
		t.Fatalf("deliver B: %v", err)
	}
	ndr, err := RecordNDR(tenantID, bookA, "Customer not available", "system")
	if err != nil {
		t.Fatalf("NDR: %v", err)
	}
	made = append(made, ndr)
	if err := ResolveNDR(tenantID, ndr, "rto", "customer refused", "system", time.Time{}); err != nil {
		t.Fatalf("resolve NDR as RTO: %v", err)
	}
	if err := RecordDeliveryEvent(tenantID, bookA, "Delivered", "system"); err == nil {
		t.Error("a parcel marked RTO was then marked delivered")
	}

	// 8. A's two units come back to s3, pass QC as sellable, and the refund
	// (two units at the line price) is approved and paid - once.
	ret, err := CreateReturnRequest(tenantID, "RTO", s3, "", bookA, "system", []ReturnItemInput{{SKU: skuA, Qty: 2}})
	if err != nil {
		t.Fatalf("RTO return: %v", err)
	}
	made = append(made, ret)
	if err := ApproveReturnRequest(tenantID, ret, "approver1"); err != nil {
		t.Fatalf("approve return: %v", err)
	}
	if err := ReceiveReturnRequest(tenantID, ret, "warehouse1"); err != nil {
		t.Fatalf("receive return: %v", err)
	}
	refund, refundID, err := ApplyReturnQC(tenantID, ret, map[string]string{skuA: "Sellable"}, "qc1")
	if err != nil {
		t.Fatalf("QC: %v", err)
	}
	made = append(made, refundID)
	if refund != 236 {
		t.Errorf("refund %v, want 236 (two units at the line price)", refund)
	}
	if err := ApproveRefundRequest(tenantID, refundID, "approver1"); err != nil {
		t.Fatalf("approve refund: %v", err)
	}
	if err := ProcessRefundRequest(tenantID, refundID, "finance1", "Original Payment Method"); err != nil {
		t.Fatalf("pay refund: %v", err)
	}
	if err := ProcessRefundRequest(tenantID, refundID, "finance1", "Original Payment Method"); err == nil {
		t.Error("a paid refund was paid again")
	}
	if oh, _ := shelf(skuA, s3); oh != 5 {
		t.Errorf("s3 A after the sellable return: on_hand %d, want 5", oh)
	}

	// 9. Settlement: every posting this order made balances, and the
	// order-to-cash reconciliation finds nothing wrong with it.
	var debit, credit int64
	db.DB.QueryRow("SELECT COALESCE(SUM(debit), 0), COALESCE(SUM(credit), 0) FROM "+schema+".gl_postings WHERE document_id IN (SELECT id FROM "+schema+".documents WHERE data->>'order_id' = $1 OR data->>'sales_order_id' = $1 OR data->>'original_order_id' = $1) OR document_id = ANY($2)",
		orderID, pq.Array(append(made, taskA, taskB))).Scan(&debit, &credit)
	if debit == 0 || debit != credit {
		t.Errorf("the order's postings: debit %d, credit %d paise - want equal and not zero", debit, credit)
	}
	rows, err := OrderToCashMismatches(tenantID, false)
	if err != nil {
		t.Fatalf("order-to-cash: %v", err)
	}
	for _, r := range rows {
		if r.Order == orderID {
			t.Errorf("order-to-cash mismatch on the order: %+v", r)
		}
	}
}
