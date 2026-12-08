package engines

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"wholeops_erp/db"
)

// TestConnectorOrderLinesDiscounts (346.7): a pulled order's line discounts
// keep their kind, and a discount on the whole order is spread over the lines
// by value, in paise, netting their unit prices.
func TestConnectorOrderLinesDiscounts(t *testing.T) {
	// A code was typed: an untyped line discount is the coupon, and so is the
	// order's. Lines are worth 200 and 100, so the 30 splits 20 / 10.
	lines := connectorOrderLines(ConnectorOrder{CouponCode: " SAVE10 ", OrderDiscount: 30, Lines: []ConnectorOrderLine{
		{ChannelSKU: "A", Quantity: 2, UnitPrice: 100, Discount: 20},
		{ChannelSKU: "B", Quantity: 1, UnitPrice: 100, Discount: 5, DiscountType: "OFFER_ITEM", OfferName: " Summer sale "},
	}})
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(lines))
	}
	if d := lines[0].Discounts; len(d) != 1 || d[DiscountCoupon] != 40 || lines[0].UnitPrice != 90 {
		t.Errorf("line A = %v at %v, want coupon 40 at 90", d, lines[0].UnitPrice)
	}
	if d := lines[1].Discounts; len(d) != 2 || d[DiscountCoupon] != 10 || d[DiscountOfferItem] != 5 || lines[1].UnitPrice != 90 {
		t.Errorf("line B = %v at %v, want coupon 10 + offer_item 5 at 90", d, lines[1].UnitPrice)
	}
	if lines[0].CouponCode != "SAVE10" || lines[1].CouponCode != "SAVE10" || lines[1].OfferName != "Summer sale" {
		t.Errorf("names = %q %q %q", lines[0].CouponCode, lines[1].CouponCode, lines[1].OfferName)
	}
	doc := map[string]interface{}{}
	stampLineDiscounts(doc, lines[1])
	if doc["discount"] != 15.0 || doc["discount_type"] != DiscountCoupon || doc["offer_name"] != "Summer sale" || doc["coupon_code"] != "SAVE10" {
		t.Errorf("stamped line = %v, want 15 led by the coupon", doc)
	}

	// No code: the order's discount is the channel's offer on the bill, split
	// to the paise (3.33 + 3.33 + 3.34). Loyalty cannot come in as a discount.
	lines = connectorOrderLines(ConnectorOrder{OrderDiscount: 10, Lines: []ConnectorOrderLine{
		{ChannelSKU: "A", Quantity: 1, UnitPrice: 100, Discount: 4, DiscountType: "loyalty"},
		{ChannelSKU: "B", Quantity: 1, UnitPrice: 100},
		{ChannelSKU: "C", Quantity: 1, UnitPrice: 100},
	}})
	var spread int64
	for _, l := range lines {
		spread += RupeesToPaise(l.Discounts[DiscountOfferBill])
		if l.CouponCode != "" {
			t.Errorf("line %s has coupon %q with no code typed", l.SKU, l.CouponCode)
		}
	}
	if spread != 1000 || lines[2].Discounts[DiscountOfferBill] != 3.34 || lines[2].UnitPrice != 96.66 {
		t.Errorf("spread = %d paise, last %v at %v; want 1000, 3.34 at 96.66", spread, lines[2].Discounts, lines[2].UnitPrice)
	}
	if lines[0].Discounts[DiscountOfferItem] != 4 || lines[0].Discounts[DiscountLoyalty] != 0 {
		t.Errorf("a channel's loyalty = %v, want it as offer_item", lines[0].Discounts)
	}
}

// TestShopifyDiscountAllocations (346.7): a Shopify line's discount comes from
// its allocations, order-level codes included, named by kind.
func TestShopifyDiscountAllocations(t *testing.T) {
	o, err := ParseShopifyOrderWebhook([]byte(`{"id": 34671, "name": "#34671", "total_discounts": "25.00", "total_price": "175.00",
	  "discount_codes": [{"code": "WELCOME"}],
	  "discount_applications": [
	    {"type": "automatic", "target_selection": "entitled", "title": "Buy 2 save"},
	    {"type": "discount_code", "target_selection": "all", "code": "WELCOME"}],
	  "line_items": [
	    {"id": 1, "sku": "A", "title": "A", "quantity": 2, "price": "50.00", "total_discount": "10.00",
	     "discount_allocations": [{"amount": "10.00", "discount_application_index": 0}, {"amount": "10.00", "discount_application_index": 1}]},
	    {"id": 2, "sku": "B", "title": "B", "quantity": 1, "price": "100.00", "total_discount": "0.00",
	     "discount_allocations": [{"amount": "5.00", "discount_application_index": 1}]}]}`))
	if err != nil || len(o.Lines) != 2 {
		t.Fatalf("parse: %v (%d lines)", err, len(o.Lines))
	}
	a, b := o.Lines[0], o.Lines[1]
	if a.Discount != 20 || a.Discounts[DiscountOfferItem] != 10 || a.Discounts[DiscountCoupon] != 10 || a.Offer != "Buy 2 save" {
		t.Errorf("line A = %v %v %q, want 20 = offer_item 10 + coupon 10", a.Discount, a.Discounts, a.Offer)
	}
	if b.Discount != 5 || b.Discounts[DiscountCoupon] != 5 || b.Offer != "WELCOME" {
		t.Errorf("line B = %v %v %q, want the order code's 5", b.Discount, b.Discounts, b.Offer)
	}
	in := SalesOrderLineInput{SKU: "A", Qty: 2}
	shopifyLineDiscounts(&in, a, o.DiscountCodes, true)
	if in.Discounts[DiscountVoucher] != 10 || in.Discounts[DiscountCoupon] != 0 || in.CouponCode != "WELCOME" {
		t.Errorf("an ERP voucher's code = %v %q, want voucher 10", in.Discounts, in.CouponCode)
	}

	var g shopifyGQLOrder
	if err := json.Unmarshal([]byte(`{"id": "gid://shopify/Order/34672", "legacyResourceId": "34672", "discountCodes": [],
	  "lineItems": {"edges": [{"node": {"id": "gid://shopify/LineItem/1", "sku": "A", "quantity": 1,
	    "originalUnitPriceSet": {"shopMoney": {"amount": "100.0"}}, "totalDiscountSet": {"shopMoney": {"amount": "0.0"}},
	    "discountAllocations": [{"allocatedAmountSet": {"shopMoney": {"amount": "12.5"}},
	      "discountApplication": {"__typename": "ManualDiscountApplication", "targetSelection": "ALL", "title": "Staff"}}]}}]}}`), &g); err != nil {
		t.Fatal(err)
	}
	if l := g.order().Lines[0]; l.Discount != 12.5 || l.Discounts[DiscountManualBill] != 12.5 || l.Offer != "Staff" {
		t.Errorf("GraphQL line = %v %v %q, want manual_bill 12.5", l.Discount, l.Discounts, l.Offer)
	}
}

// TestWooCommerceCouponDiscount (346.7): a WooCommerce line's subtotal less
// its total is the coupon's, and the code comes with it.
func TestWooCommerceCouponDiscount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id": 34673, "status": "processing", "coupon_lines": [{"code": "TENOFF"}],
		  "line_items": [{"sku": "WC-A", "quantity": 2, "price": 90, "subtotal": "200.00", "total": "180.00"},
		                 {"sku": "WC-B", "quantity": 1, "price": 50, "subtotal": "50.00", "total": "50.00"}]}]`))
	}))
	defer server.Close()
	page, err := wooCommerceConnector{}.PullOrders(context.Background(), map[string]string{"base_url": server.URL, "consumer_key": "ck", "consumer_secret": "cs"}, ConnectorPullRequest{})
	if err != nil || len(page.Orders) != 1 {
		t.Fatalf("pull: %v %v", page, err)
	}
	o := page.Orders[0]
	if o.CouponCode != "TENOFF" || o.Lines[0].Discount != 20 || o.Lines[1].Discount != 0 {
		t.Fatalf("order = %q, discounts %v / %v; want TENOFF, 20 / 0", o.CouponCode, o.Lines[0].Discount, o.Lines[1].Discount)
	}
	lines := connectorOrderLines(o)
	if lines[0].Discounts[DiscountCoupon] != 20 || lines[0].UnitPrice != 90 || lines[0].CouponCode != "TENOFF" || len(lines[1].Discounts) != 0 {
		t.Errorf("lines = %+v", lines)
	}
}

// TestChannelOrderDiscountsReachTheBill (346.7): an imported channel order's
// lines keep every kind, and a package's bill takes its shipped share of each.
func TestChannelOrderDiscountsReachTheBill(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID = "default"
	const sku = "CHANNEL-DISC-TEST-SKU"
	const channel = "ChannelDiscountTest"
	const channelOrderID = "CHANNEL-DISC-TEST-1"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatal(err)
	}
	clean := func() {
		_, _ = db.DB.Exec("DELETE FROM "+schema+".channel_order_mapping WHERE channel = $1 AND channel_order_id = $2", channel, channelOrderID)
		_, _ = db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype = 'SalesOrderLine' AND data->>'order_id' IN (SELECT id FROM "+schema+".documents WHERE doctype = 'SalesOrder' AND data->>'channel_order_id' = $1)", channelOrderID)
		_, _ = db.DB.Exec("DELETE FROM "+schema+".documents WHERE doctype = 'SalesOrder' AND data->>'channel_order_id' = $1", channelOrderID)
		_, _ = db.DB.Exec("DELETE FROM "+schema+".inventory_availability WHERE sku = $1", sku)
		_, _ = db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = $1", "ITEM-"+sku)
	}
	clean()
	t.Cleanup(clean)
	item, _ := json.Marshal(map[string]interface{}{"code": sku, "name": "Channel discount test item"})
	if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'Item', $2, 'Active', 'system')", "ITEM-"+sku, item); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, 'HO', 20, 20)", sku); err != nil {
		t.Fatal(err)
	}
	// 10 units: the item's offer took 20 off the line, the typed code 30 more.
	lines := connectorOrderLines(ConnectorOrder{CouponCode: "MYN30", OrderDiscount: 30, Lines: []ConnectorOrderLine{
		{ChannelSKU: sku, Quantity: 10, UnitPrice: 100, Discount: 20, DiscountType: DiscountOfferItem, OfferName: "Flat 20"},
	}})
	orderID, err := ImportChannelSalesOrder(tenantID, ChannelOrderInput{Channel: channel, ChannelOrderID: channelOrderID, CustomerName: "Discount Customer",
		ShippingAddress: "1 Channel Road, Bengaluru 560001", PaymentStatus: "Confirmed", Lines: lines})
	if err != nil {
		t.Fatalf("ImportChannelSalesOrder: %v", err)
	}
	var raw, kind, unit string
	if err := db.DB.QueryRow("SELECT COALESCE(data->>'discount_types', ''), COALESCE(data->>'discount_type', ''), data->>'unit_price' FROM "+schema+".documents WHERE doctype = 'SalesOrderLine' AND data->>'order_id' = $1", orderID).Scan(&raw, &kind, &unit); err != nil {
		t.Fatal(err)
	}
	if raw != `{"coupon": 30, "offer_item": 20}` || kind != DiscountCoupon || unit != "97" {
		t.Errorf("order line = %s led by %q at %s, want coupon 30 + offer_item 20 at 97", raw, kind, unit)
	}
	got, err := packageDiscountTypes(schema, orderID, []ShippingPackageLine{{SKU: sku, Qty: 4}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[DiscountCoupon] != 12 || got[DiscountOfferItem] != 8 {
		t.Errorf("4 of 10 shipped = %v, want coupon 12 + offer_item 8", got)
	}
}
