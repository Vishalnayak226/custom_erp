package engines

// 405.4 Online selling and 405.5 the Channels dashboard. No platform is
// called: the marketplace is a channel row with SKU mappings, and the
// Shopify channel is links with what was last sent.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	online4054Mkt   = "CH-4054-MKT"
	online4054Shop  = "CH-4054-SHOP"
	online4054Store = "ST-4054"
)

var online4054Items = []string{"S4054-A", "S4054-B", "S4054-C"}

func online4054Ready(t *testing.T) string {
	t.Helper()
	schema := stage14645Ready(t)
	var ok bool
	_ = db.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema = $1 AND table_name = 'channel_product_mapping' AND column_name = 'stock_sync')`, schema).Scan(&ok)
	if !ok || !tableExists(schema, "shopify_links") {
		t.Skip("needs migrations_stage405_4_online_stock_switch.sql - run erp-server -migrate on this database")
	}
	return schema
}

func online4054Clean(schema string) {
	chs := pq.Array([]string{online4054Mkt, online4054Shop})
	db.DB.Exec("DELETE FROM "+schema+".channel_listings WHERE channel = ANY($1)", chs)
	db.DB.Exec("DELETE FROM "+schema+".channel_product_mapping WHERE channel = ANY($1)", chs)
	db.DB.Exec("DELETE FROM "+schema+".shopify_links WHERE channel = ANY($1)", chs)
	db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE location_code = $1", online4054Store)
	db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = ANY($1) OR (doctype IN ('SalesOrder','ChannelSyncRun') AND data->>'channel' = ANY($2))",
		pq.Array(append(append([]string{}, online4054Items...), online4054Store, online4054Mkt, online4054Shop)), chs)
	db.DB.Exec("DELETE FROM " + schema + ".audit_logs WHERE status = 'ONLINE_STOCK_SYNC' AND details LIKE '%S4054-%'")
}

// online4054Seed: A is on both channels and sent to both; B is on the
// marketplace only, never sent, with a pulled listing at 450; C is on both,
// sent to the marketplace at what the ERP has now, never sent to Shopify.
func online4054Seed(t *testing.T, schema string) (erpC int) {
	t.Helper()
	stage14645Insert(t, schema, online4054Store, "Location", map[string]interface{}{"code": online4054Store, "name": "Store 4054", "type": "Store", "status": "Active"})
	stage14645Insert(t, schema, online4054Mkt, "Channel", map[string]interface{}{"code": online4054Mkt, "name": "Marketplace 4054", "platform": "Amazon", "location_code": online4054Store})
	stage14645Insert(t, schema, online4054Shop, "Channel", map[string]interface{}{"code": online4054Shop, "name": "Shop 4054", "platform": "Shopify", "location_code": online4054Store})
	data := map[string]map[string]interface{}{
		"S4054-A": {"name": "Alpha ring", "sale_price": 100},
		"S4054-B": {"name": "Beta chain"},
		"S4054-C": {"name": "Gamma stud", "mrp": 50},
	}
	for _, id := range online4054Items {
		d := data[id]
		d["code"], d["status"] = id, "Active"
		stage14645Insert(t, schema, id, "Item", d)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, 10, 10)", id, online4054Store); err != nil {
			t.Fatal(err)
		}
		if err := UpsertChannelSKUMapping("default", ChannelSKUMapping{SKU: id, Channel: online4054Mkt, ChannelSKU: "MK-" + id, LocationCode: online4054Store}); err != nil {
			t.Fatal(err)
		}
	}
	erpC, err := ComputeSellableSKUATS("default", "S4054-C", online4054Store)
	if err != nil {
		t.Fatal(err)
	}
	mustExec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec("UPDATE "+schema+".channel_product_mapping SET last_sent_qty = 7, last_sent_at = CURRENT_TIMESTAMP WHERE channel = $1 AND sku = 'S4054-A'", online4054Mkt)
	mustExec("UPDATE "+schema+".channel_product_mapping SET last_sent_qty = $2, last_sent_at = CURRENT_TIMESTAMP WHERE channel = $1 AND sku = 'S4054-C'", online4054Mkt, erpC)
	mustExec("INSERT INTO "+schema+".channel_listings (channel, listing_ref, channel_sku, sku, price) VALUES ($1, 'L-4054-B', 'MK-S4054-B', 'S4054-B', 450)", online4054Mkt)
	mustExec("INSERT INTO "+schema+".shopify_links (channel, sku, last_price, last_stock) VALUES ($1, 'S4054-A', 999, $2::jsonb), ($1, 'S4054-C', 0, '{}'::jsonb)", online4054Shop, `{"`+online4054Store+`": 4}`)
	return erpC
}

func online4054Codes(err error) string {
	var v *ValidationError
	if errors.As(err, &v) {
		return v.Code
	}
	return ""
}

func TestOnlineSellingPageSwitchAndSheet(t *testing.T) {
	schema := online4054Ready(t)
	online4054Clean(schema)
	defer online4054Clean(schema)
	online4054Seed(t, schema)

	page, err := OnlineSelling("default", OnlineFilter{Q: "S4054-"}, 1, 50)
	if err != nil || page.Total != 3 || len(page.Rows) != 3 {
		t.Fatalf("page: total %d rows %d err %v", page.Total, len(page.Rows), err)
	}
	a, b, c := page.Rows[0], page.Rows[1], page.Rows[2]
	if a.SKU != "S4054-A" || b.SKU != "S4054-B" || c.SKU != "S4054-C" || a.Name != "Alpha ring" {
		t.Fatalf("rows in SKU order with names: %+v %+v %+v", a, b, c)
	}
	if m := a.Cells[online4054Mkt]; m == nil || !m.On || m.Result != "OK" || m.SentQty == nil || *m.SentQty != 7 || m.ChannelSKU != "MK-S4054-A" || m.Store != online4054Store {
		t.Errorf("A on the marketplace: %+v", m)
	}
	if s := a.Cells[online4054Shop]; s == nil || s.Result != "OK" || s.Price != 999 || s.SentQty == nil || *s.SentQty != 4 {
		t.Errorf("A on Shopify: %+v", s)
	}
	if m := b.Cells[online4054Mkt]; m == nil || m.Result != "Never sent" || m.Price != 450 {
		t.Errorf("B: never sent, priced from its listing: %+v", m)
	}
	if b.Cells[online4054Shop] != nil {
		t.Errorf("B is not on Shopify, so it has no cell: %+v", b.Cells[online4054Shop])
	}
	if s := c.Cells[online4054Shop]; s == nil || s.Result != "Never sent" {
		t.Errorf("C on Shopify was never sent: %+v", s)
	}

	// Filters: a name, a channel, a page, never sent; a bad filter is refused.
	if p, _ := OnlineSelling("default", OnlineFilter{Q: "alpha"}, 1, 50); p.Total != 1 || p.Rows[0].SKU != "S4054-A" {
		t.Errorf("search by name: %+v", p.Rows)
	}
	if p, _ := OnlineSelling("default", OnlineFilter{Q: "S4054-", Channel: online4054Shop}, 1, 50); p.Total != 2 {
		t.Errorf("Shopify only: %d", p.Total)
	}
	if p, _ := OnlineSelling("default", OnlineFilter{Q: "S4054-"}, 2, 2); p.Total != 3 || len(p.Rows) != 1 || p.Rows[0].SKU != "S4054-C" {
		t.Errorf("page 2 of 2-a-page: %d %+v", p.Total, p.Rows)
	}
	if p, _ := OnlineSelling("default", OnlineFilter{Q: "S4054-", Show: "never"}, 1, 50); p.Total != 2 || p.Rows[0].SKU != "S4054-B" || p.Rows[1].SKU != "S4054-C" {
		t.Errorf("never sent is B and C: %+v", p.Rows)
	}
	if _, err := OnlineSelling("default", OnlineFilter{Show: "maybe"}, 1, 50); online4054Codes(err) != "INTEGR-4810" {
		t.Errorf("bad show: %v", err)
	}
	if _, err := OnlineSelling("default", OnlineFilter{Channel: "NO-SUCH-4054"}, 1, 50); online4054Codes(err) != "INTEGR-4811" {
		t.Errorf("inactive channel: %v", err)
	}

	// One switch: A off on the marketplace keeps its stock back there, is
	// audited, and switching it off again changes nothing.
	res, err := SetOnlineStockSync("default", online4054Mkt, []string{"S4054-A"}, false, "tester")
	if err != nil || res.Changed != 1 || res.SKUs != 1 {
		t.Fatalf("A off: %+v %v", res, err)
	}
	if !listingStockOff("default", online4054Mkt)["S4054-A"] {
		t.Error("A off is not in the marketplace's stock-off set")
	}
	cfg, _ := LoadChannelRuntimeConfig("default", online4054Mkt)
	ups, err := channelStockUpdates("default", online4054Mkt, cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range ups {
		if u.ChannelSKU == "MK-S4054-A" {
			t.Error("A is switched off but its stock would still be sent")
		}
	}
	var audits int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".audit_logs WHERE action = 'INTEGRATION' AND status = 'ONLINE_STOCK_SYNC' AND details LIKE '%S4054-A%' AND user_id = 'tester'").Scan(&audits)
	if audits != 1 {
		t.Errorf("one audit row for the switch, got %d", audits)
	}
	if res, _ := SetOnlineStockSync("default", online4054Mkt, []string{"S4054-A"}, false, "tester"); res.Changed != 0 {
		t.Errorf("switching off again changes nothing: %+v", res)
	}
	if p, _ := OnlineSelling("default", OnlineFilter{Q: "S4054-", Show: "off"}, 1, 50); p.Total != 1 || p.Rows[0].Cells[online4054Mkt].Result != "Off" || !p.Rows[0].Cells[online4054Shop].On {
		t.Errorf("only A's marketplace cell is off: %+v", p.Rows)
	}

	// Every channel: A and C off everywhere (A's marketplace cell already is).
	if res, err := SetOnlineStockSync("default", "", []string{"S4054-A", "S4054-C", ""}, false, "tester"); err != nil || res.Changed != 3 || res.SKUs != 2 {
		t.Fatalf("A and C off everywhere: %+v %v", res, err)
	}
	if off := listingStockOff("default", online4054Shop); !off["S4054-A"] || !off["S4054-C"] {
		t.Errorf("Shopify stock-off set: %v", off)
	}
	if _, err := SetOnlineStockSync("default", "", nil, true, "tester"); online4054Codes(err) != "INTEGR-4812" {
		t.Errorf("no SKU: %v", err)
	}
	// All matching: every SKU the filter picks goes back on.
	if res, err := SetOnlineStockSyncByFilter("default", OnlineFilter{Q: "S4054-", Show: "off"}, true, "tester"); err != nil || res.Changed != 4 {
		t.Fatalf("all matching on: %+v %v", res, err)
	}
	if _, err := SetOnlineStockSyncByFilter("default", OnlineFilter{Q: "S4054-", Show: "off"}, true, "tester"); online4054Codes(err) != "INTEGR-4813" {
		t.Errorf("nothing matches: %v", err)
	}

	// A pulled listing and the SKU switch are one switch: off here turns the
	// listing off too, and the listing's own switch on turns the SKU back on.
	if res, _ := SetOnlineStockSync("default", online4054Mkt, []string{"S4054-B"}, false, "tester"); res.Changed != 1 {
		t.Errorf("B off counts once for its mapping and listing: %+v", res)
	}
	var listingOn bool
	_ = db.DB.QueryRow("SELECT stock_sync FROM "+schema+".channel_listings WHERE channel = $1 AND listing_ref = 'L-4054-B'", online4054Mkt).Scan(&listingOn)
	if listingOn {
		t.Error("B's listing is still on")
	}
	if err := SetListingStockSync("default", online4054Mkt, "L-4054-B", true, "tester"); err != nil {
		t.Fatal(err)
	}
	if listingStockOff("default", online4054Mkt)["S4054-B"] {
		t.Error("turning B's listing on did not turn its SKU back on")
	}

	// The sheet: checked first, nothing applied while any line is bad.
	good := "\ufeffsku,channel,stock\r\nS4054-A," + online4054Mkt + ",off\r\nS4054-B," + online4054Mkt + ",on\r\nS4054-C," + online4054Shop + ",no\r\n"
	dry, err := ApplyOnlineStockCSV("default", []byte(good), true, "tester")
	if err != nil || dry.Rows != 3 || dry.TurnOff != 2 || dry.Same != 1 || dry.TurnOn != 0 || len(dry.Errors) != 0 || dry.Applied {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if listingStockOff("default", online4054Mkt)["S4054-A"] {
		t.Error("a dry run changed a switch")
	}
	bad := "sku,channel,stock\nS4054-A," + online4054Mkt + ",maybe\nS4054-A,,on\nS4054-A,NO-SUCH-4054,on\nS4054-C," + online4054Shop + ",off\nS4054-C," + online4054Shop + ",on\nS4054-B," + online4054Shop + ",on\n"
	br, err := ApplyOnlineStockCSV("default", []byte(bad), false, "tester")
	if err != nil || br.Applied || br.Changed != 0 || len(br.Errors) != 5 {
		t.Fatalf("bad sheet: %+v %v", br, err)
	}
	lines := map[int]string{}
	for _, e := range br.Errors {
		lines[e.Line] = e.Message
	}
	for _, line := range []int{2, 3, 4, 6, 7} {
		if lines[line] == "" {
			t.Errorf("line %d has no error: %v", line, lines)
		}
	}
	if !strings.Contains(lines[7], "not on channel") {
		t.Errorf("line 7 names a SKU that is not on the channel: %q", lines[7])
	}
	if listingStockOff("default", online4054Shop)["S4054-C"] {
		t.Error("a sheet with bad lines applied its good line")
	}
	done, err := ApplyOnlineStockCSV("default", []byte(good), false, "tester")
	if err != nil || !done.Applied || done.Changed != 2 {
		t.Fatalf("apply: %+v %v", done, err)
	}
	if !listingStockOff("default", online4054Mkt)["S4054-A"] || !listingStockOff("default", online4054Shop)["S4054-C"] || listingStockOff("default", online4054Mkt)["S4054-B"] {
		t.Error("the sheet did not set the switches it named")
	}
	if _, err := ApplyOnlineStockCSV("default", []byte("sku,stock\nS4054-A,on\n"), true, "tester"); online4054Codes(err) != "INTEGR-4814" {
		t.Errorf("a sheet without a channel column: %v", err)
	}
}

func TestChannelsDashboardAndStockDrift(t *testing.T) {
	schema := online4054Ready(t)
	online4054Clean(schema)
	defer online4054Clean(schema)
	erpC := online4054Seed(t, schema)

	order := func(id, status, ago string, total float64, pending string) {
		t.Helper()
		data := map[string]interface{}{"channel": online4054Mkt, "order_status": status, "total_amount": total}
		if pending != "" {
			data["channel_change_pending"] = pending
		}
		stage14645Insert(t, schema, id, "SalesOrder", data)
		if _, err := db.DB.Exec("UPDATE "+schema+".documents SET created_at = CURRENT_TIMESTAMP - $2::interval WHERE id = $1", id, ago); err != nil {
			t.Fatal(err)
		}
	}
	order("SO-4054-1", "Confirmed", "0 minutes", 1000, "")
	order("SO-4054-2", "On Hold", "0 minutes", 300, "cancel")
	order("SO-4054-3", "Shipped", "3 days", 500, "")
	order("SO-4054-4", "Delivered", "20 days", 200, "")
	order("SO-4054-5", "Cancelled", "0 minutes", 999, "")
	order("SO-4054-6", "Delivered", "40 days", 777, "")
	if _, err := SetOnlineStockSync("default", online4054Mkt, []string{"S4054-A"}, false, "tester"); err != nil {
		t.Fatal(err)
	}

	rows, err := ChannelsDashboard("default")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]ChannelDashboardRow{}
	for _, r := range rows {
		by[r.Channel] = r
	}
	mk, ok := by[online4054Mkt]
	if !ok {
		t.Fatalf("the marketplace is not on the dashboard: %d rows", len(rows))
	}
	if mk.RevenueToday != 1300 || mk.OrdersToday != 2 || mk.Revenue7d != 1800 || mk.Orders7d != 3 || mk.Revenue30d != 2000 || mk.Orders30d != 4 {
		t.Errorf("revenue: today %v/%d, 7d %v/%d, 30d %v/%d", mk.RevenueToday, mk.OrdersToday, mk.Revenue7d, mk.Orders7d, mk.Revenue30d, mk.Orders30d)
	}
	if mk.OpenOrders != 2 || mk.OnHold != 1 || mk.ChangesPending != 1 {
		t.Errorf("open %d, on hold %d, changes %d", mk.OpenOrders, mk.OnHold, mk.ChangesPending)
	}
	if want := 700 + float64(erpC)*50; mk.ListedSKUs != 3 || mk.ListedUnits != int64(7+erpC) || mk.ListedValue != want || mk.StockOff != 1 {
		t.Errorf("listed %d SKUs, %d units, %v value (want %v), %d off", mk.ListedSKUs, mk.ListedUnits, mk.ListedValue, want, mk.StockOff)
	}
	if sh := by[online4054Shop]; sh.ListedSKUs != 2 || sh.ListedUnits != 4 || sh.ListedValue != 3996 {
		t.Errorf("Shopify listed: %d SKUs, %d units, %v", sh.ListedSKUs, sh.ListedUnits, sh.ListedValue)
	}

	// The marketplace's difference is against the stock last sent: A is
	// switched off and left out, B was never sent, C matches.
	d, err := ChannelStockDrift(context.Background(), "default", online4054Mkt)
	if err != nil || d.Source != "last sent" || d.Checked != 2 || d.Different != 1 || len(d.Rows) != 1 {
		t.Fatalf("drift: %+v %v", d, err)
	}
	if r := d.Rows[0]; r.SKU != "S4054-B" || r.ChannelSKU != "MK-S4054-B" || r.Note != "Never sent" {
		t.Errorf("drift row: %+v", r)
	}
	if _, err := SetOnlineStockSync("default", online4054Mkt, []string{"S4054-A"}, true, "tester"); err != nil {
		t.Fatal(err)
	}
	erpA, _ := ComputeSellableSKUATS("default", "S4054-A", online4054Store)
	wantA, wantDiff := "Changed since sent", 2
	if erpA == 7 {
		wantA, wantDiff = "", 1
	}
	d, _ = ChannelStockDrift(context.Background(), "default", online4054Mkt)
	notes := map[string]string{}
	for _, r := range d.Rows {
		notes[r.SKU] = r.Note
	}
	if d.Checked != 3 || d.Different != wantDiff || notes["S4054-B"] != "Never sent" || notes["S4054-A"] != wantA {
		t.Errorf("drift with A back on (sent 7, ERP %d): %+v", erpA, d)
	}
	if _, err := ChannelStockDrift(context.Background(), "default", "NO-SUCH-4054"); online4054Codes(err) != "INTEGR-4811" {
		t.Errorf("inactive channel: %v", err)
	}
}
