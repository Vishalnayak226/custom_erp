package engines

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// TestChannelFileRoundTrip is 402.4 end to end on a channel with no keys:
// an Amazon-style order report is read with no saved layout, previewed,
// imported once (the channel's line ids kept, FBA, cancelled, pending and
// bad rows left out), seen as already in the second time, and a later
// cancellation in the report cancels the order. Its stock sheet lists the
// mapped SKUs, and its dispatch sheet names each shipped line by the
// channel's line id with the carrier and tracking. With no keys saved, a
// dispatch queues no API shipment job.
func TestChannelFileRoundTrip(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	insert := func(id, doctype, status string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, raw, status); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	for _, sku := range []string{"FIL-A", "FIL-B"} {
		insert("ITEM-"+sku, "Item", "Active", map[string]interface{}{"code": sku, "name": "File item " + sku})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, 'HO', 50, 50)", sku); err != nil {
			t.Fatal(err)
		}
	}
	insert("AMZF", "Channel", "Active", map[string]interface{}{"code": "AMZF", "platform": "amazon", "location_code": "HO"})
	if err := SetSetting(tenantID, SettingRequireRehearsal, "false", "system"); err != nil {
		t.Fatal(err)
	}
	// FIL-A is listed under the channel's own SKU; FIL-B is sold under the item's.
	if err := UpsertChannelSKUMapping(tenantID, ChannelSKUMapping{SKU: "FIL-A", Channel: "AMZF", ChannelSKU: "AMZ-FIL-A"}); err != nil {
		t.Fatal(err)
	}

	const head = "order-id\torder-item-id\tsku\tquantity-purchased\titem-price\titem-promotion-discount\trecipient-name\tship-address-1\tship-city\tship-state\tship-postal-code\tfulfillment-channel\torder-status\n"
	row := func(id, item, sku, qty, price, discount, channel, status string) string {
		return strings.Join([]string{id, item, sku, qty, price, discount, "Asha Rao", "1 File Road", "Pune", "MH", "411001", channel, status}, "\t") + "\n"
	}
	report := head +
		row("405-1", "I-1", "AMZ-FIL-A", "2", "1000", "100", "Merchant", "Unshipped") +
		row("405-1", "I-2", "FIL-B", "1", "500", "0", "Merchant", "Unshipped") +
		row("405-1", "I-2", "FIL-B", "1", "500", "0", "Merchant", "Unshipped") + // the same order item again
		row("405-2", "I-3", "AMZ-FIL-A", "1", "400", "0", "Amazon", "Shipped") +
		row("405-3", "I-4", "FIL-B", "0", "300", "0", "Merchant", "Cancelled") +
		row("405-5", "I-5", "FIL-B", "1", "300", "0", "Merchant", "Pending") +
		row("405-6", "I-6", "AMZ-FIL-A", "1", "700", "0", "Merchant", "Unshipped") +
		row("405-7", "I-7", "FIL-B", "two", "300", "0", "Merchant", "Unshipped")

	// A preview with an unknown SKU names it and writes nothing.
	pv, err := ImportChannelOrderFile(tenantID, "AMZF", []byte(report+row("405-9", "I-9", "NOPE-1", "1", "100", "0", "Merchant", "Unshipped")), false)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if !pv.Guessed || pv.Applied || pv.OrdersTotal != 6 || len(pv.Issues) != 2 {
		t.Fatalf("preview: guessed=%v applied=%v orders=%d issues=%+v", pv.Guessed, pv.Applied, pv.OrdersTotal, pv.Issues)
	}
	want := map[string]int{channelFileNew: 3, channelFileChannelShips: 1, channelFileNothingToCxl: 1, channelFileSkipped: 1}
	for k, n := range want {
		if pv.Counts[k] != n {
			t.Fatalf("preview counts = %v, want %v", pv.Counts, want)
		}
	}
	byID := map[string]ChannelFileOrder{}
	for _, o := range pv.Orders {
		byID[o.ChannelOrderID] = o
	}
	if o := byID["405-1"]; o.Lines != 2 || o.Units != 3 || o.Value != 1400 || o.Customer != "Asha Rao" || len(o.UnknownSKUs) != 0 {
		t.Fatalf("405-1 preview = %+v (two lines, 900 after the discount plus 500)", o)
	}
	if o := byID["405-9"]; len(o.UnknownSKUs) != 1 || o.UnknownSKUs[0] != "NOPE-1" {
		t.Fatalf("405-9 names its unknown SKU: %+v", o)
	}
	if o := byID["405-5"]; o.Action != channelFileSkipped+" (Pending)" {
		t.Fatalf("405-5 action = %q", o.Action)
	}
	var n int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".documents WHERE doctype = 'SalesOrder'").Scan(&n)
	if n != 0 {
		t.Fatalf("a preview writes nothing: %d orders", n)
	}

	res, err := ImportChannelOrderFile(tenantID, "AMZF", []byte(report), true)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !res.Applied || res.Imported != 2 || res.Failed != 0 || res.Cancelled != 0 {
		t.Fatalf("apply: imported=%d failed=%d cancelled=%d orders=%+v", res.Imported, res.Failed, res.Cancelled, res.Orders)
	}
	orderOf := func(ref string) (id, status string) {
		_ = db.DB.QueryRow("SELECT id, COALESCE(data->>'order_status', status) FROM "+schema+".documents WHERE doctype = 'SalesOrder' AND data->>'channel' = 'AMZF' AND data->>'channel_order_id' = $1", ref).Scan(&id, &status)
		return
	}
	for _, ref := range []string{"405-2", "405-3", "405-5", "405-7"} {
		if id, _ := orderOf(ref); id != "" {
			t.Fatalf("%s must not be imported: %s", ref, id)
		}
	}
	first, _ := orderOf("405-1")
	if first == "" {
		t.Fatal("405-1 was not imported")
	}
	lines := map[string]string{}
	rows, err := db.DB.Query("SELECT data->>'sku', COALESCE(data->>'channel_line_id', '') FROM "+schema+".documents WHERE doctype = 'SalesOrderLine' AND data->>'order_id' = $1", first)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var sku, id string
		_ = rows.Scan(&sku, &id)
		lines[sku] = id
	}
	rows.Close()
	if len(lines) != 2 || lines["FIL-A"] != "I-1" || lines["FIL-B"] != "I-2" {
		t.Fatalf("405-1 lines map the channel SKU and keep the line ids: %v", lines)
	}

	again, err := ImportChannelOrderFile(tenantID, "AMZF", []byte(report), true)
	if err != nil || again.Imported != 0 || again.Counts[channelFileAlreadyIn] != 2 {
		t.Fatalf("the same report again: imported=%d counts=%v err=%v", again.Imported, again.Counts, err)
	}
	if runs := countSyncRuns(t, schema, "AMZF", "Order File"); runs != 2 {
		t.Fatalf("each import is a sync run: %d", runs)
	}

	// The second order leaves the warehouse: its dispatch sheet line, and no
	// API job for a channel with no keys.
	second, _ := orderOf("405-6")
	insert("FT-FIL-6", "FulfillmentTask", "Dispatched", map[string]interface{}{"order_id": second, "location_code": "HO",
		"items": []map[string]interface{}{{"sku": "FIL-A", "qty": 1}}, "dispatched_at": time.Now().UTC().Format(time.RFC3339)})
	insert("LB-FIL-6", "LogisticsBooking", "AWB Assigned", map[string]interface{}{"order_id": second, "carrier": "Delhivery", "awb_number": "AWB-6"})
	queueChannelShipments(tenantID, schema, second)
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".async_jobs WHERE job_type = $1", channelShipmentJobType).Scan(&n)
	if n != 0 {
		t.Fatalf("a channel with no keys ships by its dispatch sheet, not a job: %d jobs", n)
	}
	sheet, err := ChannelDispatchSheet(tenantID, "AMZF", "", "")
	if err != nil {
		t.Fatalf("dispatch sheet: %v", err)
	}
	today := BusinessToday()
	wantSheet := "order-id\torder-item-id\tquantity\tship-date\tcarrier-name\ttracking-number\n405-6\tI-6\t1\t" + today + "\tDelhivery\tAWB-6\n"
	if string(sheet.Body) != wantSheet || sheet.Rows != 1 || sheet.FileName != "AMZF-dispatch-"+today+"-to-"+today+".txt" {
		t.Fatalf("dispatch sheet %s:\n%q\nwant\n%q", sheet.FileName, sheet.Body, wantSheet)
	}
	if _, err := ChannelDispatchSheet(tenantID, "AMZF", today, "2000-01-01"); err == nil {
		t.Fatal("a to date before the from date is refused")
	}

	// The stock sheet: the mapped SKU, under the channel's name for it.
	stock, err := ChannelStockSheet(tenantID, "AMZF")
	if err != nil {
		t.Fatalf("stock sheet: %v", err)
	}
	ats, err := ComputeSellableSKUATS(tenantID, "FIL-A", "HO")
	if err != nil {
		t.Fatal(err)
	}
	if ats < 0 {
		ats = 0
	}
	if want := "sku\tquantity\nAMZ-FIL-A\t" + strconv.Itoa(ats) + "\n"; string(stock.Body) != want {
		t.Fatalf("stock sheet %q, want %q", stock.Body, want)
	}

	// The report later shows 405-1 cancelled: the order is cancelled.
	cancelled := head + row("405-1", "I-1", "AMZ-FIL-A", "2", "1000", "100", "Merchant", "Canceled") +
		row("405-1", "I-2", "FIL-B", "1", "500", "0", "Merchant", "Canceled")
	cx, err := ImportChannelOrderFile(tenantID, "AMZF", []byte(cancelled), false)
	if err != nil || cx.Counts[channelFileCancel] != 1 {
		t.Fatalf("cancellation preview: counts=%v err=%v", cx.Counts, err)
	}
	cx, err = ImportChannelOrderFile(tenantID, "AMZF", []byte(cancelled), true)
	if err != nil || cx.Cancelled != 1 {
		t.Fatalf("cancellation: cancelled=%d orders=%+v err=%v", cx.Cancelled, cx.Orders, err)
	}
	if _, status := orderOf("405-1"); status != "Cancelled" {
		t.Fatalf("405-1 status = %s", status)
	}
}

// TestChannelFileLayout is the layout a file channel keeps: guessed from a
// Myntra-style Excel sample, saved, and then the only way its report is read.
func TestChannelFileLayout(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	raw, _ := json.Marshal(map[string]interface{}{"code": "MYNF", "platform": "myntra", "location_code": "HO"})
	if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ('MYNF', 'Channel', $1, 'Active', 'system')", raw); err != nil {
		t.Fatal(err)
	}
	text := func(v ...string) []XLSXCell {
		out := make([]XLSXCell, len(v))
		for i, s := range v {
			out[i] = XLSXCell{Text: s}
		}
		return out
	}
	sample, err := WriteXLSX(XLSXSheet{Name: "Orders", Rows: [][]XLSXCell{
		text("Myntra seller orders"), // a title line above the header
		text("Order Release Id", "Seller SKU Code", "Quantity", "Final Amount", "Customer Name", "State", "Order Status"),
		text("MY-1", "FIL-A", "1", "999", "Ravi", "KA", "WP"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	g, err := GuessChannelFileProfile(tenantID, "MYNF", sample)
	if err != nil {
		t.Fatalf("guess: %v", err)
	}
	if len(g.Missing) != 0 || len(g.Sample) != 1 || firstOf(g.Profile.Columns["order_id"]) != "Order Release Id" ||
		firstOf(g.Profile.Columns["sku"]) != "Seller SKU Code" || firstOf(g.Profile.Columns["line_total"]) != "Final Amount" ||
		firstOf(g.Profile.Columns["status"]) != "Order Status" || g.Profile.SheetFormat != "csv" {
		t.Fatalf("guess = %+v", g)
	}

	bad := g.Profile
	bad.Columns = map[string][]string{"sku": {"Seller SKU Code"}}
	if _, err := SaveChannelFileProfile(tenantID, "MYNF", bad, "tester"); err == nil {
		t.Fatal("a layout with no order id column is refused")
	}
	bad = g.Profile
	bad.Columns = map[string][]string{"order_id": {"Order Release Id"}, "sku": {"Seller SKU Code", "Style Id"}}
	if _, err := SaveChannelFileProfile(tenantID, "MYNF", bad, "tester"); err == nil {
		t.Fatal("two columns for the SKU are refused")
	}
	keep := g.Profile
	keep.Columns = map[string][]string{"order_id": {"Order Release Id"}, "sku": {"Seller SKU Code"}, "quantity": {"Quantity"}}
	keep.SheetFormat = "xlsx"
	if _, err := SaveChannelFileProfile(tenantID, "MYNF", keep, "tester"); err != nil {
		t.Fatalf("save: %v", err)
	}
	p, saved, err := LoadChannelFileProfile(tenantID, "MYNF")
	if err != nil || !saved || p.SavedBy != "tester" || p.SheetFormat != "xlsx" || len(p.Columns) != 3 {
		t.Fatalf("load: saved=%v p=%+v err=%v", saved, p, err)
	}
	res, err := ImportChannelOrderFile(tenantID, "MYNF", sample, false)
	if err != nil || res.Guessed || res.OrdersTotal != 1 || res.Orders[0].ChannelOrderID != "MY-1" {
		t.Fatalf("a saved layout reads the report: %+v err=%v", res, err)
	}
	// A report whose columns the saved layout does not name is refused.
	if _, err := ImportChannelOrderFile(tenantID, "MYNF", []byte("order-id,sku\n1,FIL-A\n"), false); err == nil {
		t.Fatal("a report the saved layout does not fit is refused")
	}
	stock, err := ChannelStockSheet(tenantID, "MYNF")
	if err != nil || !strings.HasSuffix(stock.FileName, ".xlsx") || len(stock.Body) == 0 {
		t.Fatalf("stock sheet in the saved format: %s err=%v", stock.FileName, err)
	}
	sheets, err := ReadXLSX(stock.Body)
	if err != nil || len(sheets) != 1 || len(sheets[0].Rows) != 1 || sheets[0].Rows[0][0] != "SKU" {
		t.Fatalf("an empty stock sheet still has its header: %+v err=%v", sheets, err)
	}
}

func countSyncRuns(t *testing.T, schema, channel, operation string) int {
	t.Helper()
	var n int
	if err := db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".documents WHERE doctype = 'ChannelSyncRun' AND data->>'channel' = $1 AND data->>'operation' = $2", channel, operation).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
