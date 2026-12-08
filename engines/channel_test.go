package engines

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

type stage356PagerConnector struct {
	mu       *sync.Mutex
	requests *[]ConnectorPullRequest
}

func (stage356PagerConnector) Descriptor() ConnectorDescriptor {
	return ConnectorDescriptor{Code: "Stage356Pager", Kind: "marketplace", PullOrders: true}
}
func (stage356PagerConnector) RateLimit() (int, time.Duration)             { return 100, time.Minute }
func (stage356PagerConnector) ValidateCredentials(map[string]string) error { return nil }
func (stage356PagerConnector) PublishProduct(context.Context, map[string]string, ChannelProductPayload) (string, error) {
	return "", nil
}
func (c stage356PagerConnector) PullOrders(_ context.Context, _ map[string]string, req ConnectorPullRequest) (ConnectorOrderPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	*c.requests = append(*c.requests, req)
	if len(*c.requests) == 1 {
		return ConnectorOrderPage{NextCursor: "PAGE-2"}, nil
	}
	return ConnectorOrderPage{}, nil
}
func (stage356PagerConnector) PushInventory(context.Context, map[string]string, []ConnectorInventoryUpdate) error {
	return nil
}
func (stage356PagerConnector) PushOrderStatus(context.Context, map[string]string, ConnectorStatusUpdate) error {
	return nil
}
func (stage356PagerConnector) MapError(err error) string { return DefaultConnectorErrorCode(err) }

func TestStage356ConnectorDescriptorCoverage(t *testing.T) {
	want := map[string]bool{"Amazon": true, "Flipkart": true, "Myntra": true, "Meesho": true, "Ajio": true, "Nykaa": true, "Blinkit": true, "Zepto": true, "SwiggyInstamart": true, "WooCommerce": true, "Shopify": true, "BigCommerce": true, "Magento": true}
	for _, descriptor := range ListConnectorDescriptors() {
		delete(want, descriptor.Code)
		if descriptor.Kind == "quick_commerce" && (!descriptor.RequiresLocation || !descriptor.NoSplit) {
			t.Errorf("quick-commerce connector %s must require one location and forbid splits", descriptor.Code)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing connector descriptors: %#v", want)
	}
	legacy, err := ResolveOmnichannelConnector("BigCommerce")
	if err != nil || legacy.Descriptor().PushInventory {
		t.Fatalf("legacy capability declaration is inaccurate: %#v %v", legacy, err)
	}
	// Stage 99.1: Shopify is a full connector now.
	if shopify, err := ResolveOmnichannelConnector("Shopify"); err != nil || !shopify.Descriptor().PushInventory || !shopify.Descriptor().PullOrders {
		t.Fatalf("Shopify should declare stock push and order pull: %v", err)
	}
}

func TestStage356WooCommerceOperations(t *testing.T) {
	var mu sync.Mutex
	seen := []string{}
	auth := "Basic " + base64.StdEncoding.EncodeToString([]byte("ck_test:cs_test"))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != auth {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/wp-json/wc/v3/orders":
			_ = json.NewEncoder(w).Encode([]map[string]interface{}{{"id": 35601, "status": "processing", "billing": map[string]interface{}{"phone": "9999999999"}, "shipping": map[string]interface{}{"first_name": "Test", "last_name": "Buyer", "address_1": "1 Main St", "city": "Bengaluru", "state": "KA", "postcode": "560001", "country": "IN"}, "line_items": []map[string]interface{}{{"sku": "WC-SKU", "quantity": 2, "price": 125.5}}}})
		case "/wp-json/wc/v3/products":
			_, _ = w.Write([]byte(`{"id":991}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()

	connector := wooCommerceConnector{}
	cred := map[string]string{"base_url": server.URL, "consumer_key": "ck_test", "consumer_secret": "cs_test"}
	page, err := connector.PullOrders(context.Background(), cred, ConnectorPullRequest{Limit: 100})
	if err != nil || len(page.Orders) != 1 || page.Orders[0].Lines[0].ChannelSKU != "WC-SKU" {
		t.Fatalf("pull: %#v %v", page, err)
	}
	if err := connector.PushInventory(context.Background(), cred, []ConnectorInventoryUpdate{{ChannelSKU: "WC-SKU", ProductID: "991", Quantity: 7}}); err != nil {
		t.Fatal(err)
	}
	if err := connector.PushOrderStatus(context.Background(), cred, ConnectorStatusUpdate{ChannelOrderID: "35601", Status: "Completed"}); err != nil {
		t.Fatal(err)
	}
	if id, err := connector.PublishProduct(context.Background(), cred, ChannelProductPayload{ItemCode: "WC-SKU", Title: "Test"}); err != nil || id != "991" {
		t.Fatalf("publish id=%q err=%v", id, err)
	}
	mu.Lock()
	joined := strings.Join(seen, "\n")
	mu.Unlock()
	for _, call := range []string{"GET /wp-json/wc/v3/orders", "PUT /wp-json/wc/v3/products/991", "PUT /wp-json/wc/v3/orders/35601", "POST /wp-json/wc/v3/products"} {
		if !strings.Contains(joined, call) {
			t.Errorf("missing %s in:\n%s", call, joined)
		}
	}
}

func TestStage356AmazonOrderContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/orders/2026-01-01/orders" {
			t.Errorf("path = %s", r.URL.Path)
		}
		query := r.URL.Query()
		// 402.1: FULFILLMENT carries a v2026 order's status and who ships it;
		// 402.14: CANCELLATION carries a buyer's request to cancel.
		if query.Get("includedData") != "BUYER,RECIPIENT,FULFILLMENT,CANCELLATION" || query.Get("paginationToken") != "NEXT-1" || query.Get("nextToken") != "" || query.Get("maxResultsPerPage") != "50" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		if r.Header.Get("x-amz-access-token") != "token" {
			t.Errorf("missing LWA access token")
		}
		w.Header().Set("Content-Type", "application/json")
		item := func(id string) string {
			return `"orderItems":[{"orderItemId":"` + id + `","quantityOrdered":2,"product":{"sellerSku":"AMZ-SKU","price":{"unitPrice":{"amount":"199.50","currencyCode":"INR"}}}}]`
		}
		_, _ = w.Write([]byte(`{"orders":[` +
			`{"orderId":"AMZ-356","fulfillment":{"fulfillmentStatus":"UNSHIPPED","fulfilledBy":"MERCHANT"},"buyer":{"buyerName":"Buyer"},"recipient":{"deliveryAddress":{"name":"Buyer","addressLine1":"1 Main","city":"Bengaluru","stateOrRegion":"KA","postalCode":"560001","countryCode":"IN","phone":"9999999999"}},` + item("OI-1") + `},` +
			`{"orderId":"AMZ-PART","fulfillment":{"fulfillmentStatus":"PARTIALLY_SHIPPED","fulfilledBy":"MERCHANT"},` + item("OI-2") + `},` +
			`{"orderId":"AMZ-CXL","fulfillment":{"fulfillmentStatus":"CANCELLED","fulfilledBy":"MERCHANT"},` + item("OI-3") + `},` +
			`{"orderId":"AMZ-FBA","fulfillment":{"fulfillmentStatus":"UNSHIPPED","fulfilledBy":"AMAZON"},` + item("OI-4") + `},` +
			`{"orderId":"AMZ-PEND","fulfillment":{"fulfillmentStatus":"PENDING","fulfilledBy":"MERCHANT"},` + item("OI-5") + `},` +
			`{"orderId":"AMZ-AVAIL","fulfillment":{"fulfillmentStatus":"PENDING_AVAILABILITY","fulfilledBy":"MERCHANT"},` + item("OI-6") + `},` +
			`{"orderId":"AMZ-UNF","fulfillment":{"fulfillmentStatus":"UNFULFILLABLE","fulfilledBy":"MERCHANT"},` + item("OI-7") + `},` +
			`{"orderId":"AMZ-SHIP","fulfillment":{"fulfillmentStatus":"SHIPPED","fulfilledBy":"MERCHANT"},` + item("OI-8") + `},` +
			`{"orderId":"AMZ-FBASHIP","fulfillment":{"fulfillmentStatus":"SHIPPED","fulfilledBy":"AMAZON"},` + item("OI-11") + `},` +
			`{"orderId":"AMZ-ASK","fulfillment":{"fulfillmentStatus":"UNSHIPPED","fulfilledBy":"MERCHANT"},"orderItems":[` +
			`{"orderItemId":"OI-9","quantityOrdered":1,"product":{"sellerSku":"AMZ-SKU"},"cancellation":{"cancellationRequest":{"requester":"BUYER","cancelReason":" Ordered by mistake "}}}]},` +
			`{"orderId":"AMZ-DONE","fulfillment":{"fulfillmentStatus":"UNSHIPPED","fulfilledBy":"MERCHANT"},"orderItems":[` +
			`{"orderItemId":"OI-10","quantityOrdered":1,"product":{"sellerSku":"AMZ-SKU"},"cancellation":{"cancellationRequest":{"requester":"BUYER","cancelReason":"Late"},"cancellationExecution":{"cancelledBy":"BUYER"}}}]}` +
			`],"pagination":{"nextToken":"NEXT-2"}}`))
	}))
	defer server.Close()
	connector := amazonSPConnector{}
	page, err := connector.PullOrders(context.Background(), map[string]string{"base_url": server.URL, "seller_id": "SELLER", "marketplace_id": "A21TJRUUN4KGV", "access_token": "token"}, ConnectorPullRequest{Cursor: "NEXT-1", Limit: 50})
	if err != nil || page.NextCursor != "NEXT-2" {
		t.Fatalf("page=%#v err=%v", page, err)
	}
	got := map[string]ConnectorOrder{}
	for _, o := range page.Orders {
		got[o.ChannelOrderID] = o
	}
	// Not paid, not fulfillable or already shipped by the seller: not
	// returned at all. An FBA order Amazon has shipped is (402.9).
	if len(page.Orders) != 7 {
		t.Fatalf("orders = %v, want AMZ-356, AMZ-PART, AMZ-CXL, AMZ-FBA, AMZ-FBASHIP, AMZ-ASK and AMZ-DONE", got)
	}
	if o := got["AMZ-FBASHIP"]; !o.FulfilledByChannel || o.Status != "" {
		t.Fatalf("a shipped FBA order comes back to be booked from the FBA location: %#v", o)
	}
	order := got["AMZ-356"]
	if order.CustomerName != "Buyer" || order.ShippingState != "KA" || order.Lines[0].ChannelSKU != "AMZ-SKU" || order.Lines[0].UnitPrice != 199.5 {
		t.Fatalf("order=%#v", order)
	}
	if order.Lines[0].ChannelLineID != "OI-1" || order.Status != "" || order.FulfilledByChannel {
		t.Fatalf("AMZ-356 = %#v, want line id OI-1, to fulfil, shipped by the seller", order)
	}
	if o := got["AMZ-PART"]; o.Status != "" || o.FulfilledByChannel {
		t.Fatalf("a part-shipped order still has lines to ship: %#v", o)
	}
	if o := got["AMZ-CXL"]; o.Status != ChannelOrderCancelled {
		t.Fatalf("a cancelled order must come back marked cancelled: %#v", o)
	}
	if o := got["AMZ-FBA"]; !o.FulfilledByChannel || o.Lines[0].ChannelLineID != "OI-4" {
		t.Fatalf("an FBA order must be marked shipped by the channel: %#v", o)
	}
	// 402.14: a buyer's request not yet carried out is read with its reason;
	// one already carried out, or an order with no request, is not.
	if o := got["AMZ-ASK"]; !o.CancelRequested || o.CancelReason != "Ordered by mistake" || o.Status != "" {
		t.Fatalf("a buyer's cancel request must be read: %#v", o)
	}
	if got["AMZ-DONE"].CancelRequested || order.CancelRequested || got["AMZ-CXL"].CancelRequested {
		t.Fatalf("only an open buyer request is read: done=%#v plain=%#v", got["AMZ-DONE"], order)
	}
}

// TestAmazonShipmentConfirmationBody pins what Amazon's confirmShipment gets
// (402.1): the order-item ids and quantities, a numeric package reference
// unique within the order, and the carrier by code and by name.
func TestAmazonShipmentConfirmationBody(t *testing.T) {
	var body map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/orders/v0/orders/AMZ-1/shipmentConfirmation" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	cred := map[string]string{"base_url": server.URL, "seller_id": "SELLER", "marketplace_id": "A21TJRUUN4KGV", "access_token": "token"}
	update := ConnectorStatusUpdate{ChannelOrderID: "AMZ-1", Status: "Shipped", Carrier: "Delhivery", TrackingNumber: "TRK-9", PackageNumber: 2,
		Items: []ConnectorStatusLine{{OrderItemID: "OI-1", Quantity: 1}}}
	if err := (amazonSPConnector{}).PushOrderStatus(context.Background(), cred, update); err != nil {
		t.Fatal(err)
	}
	pkg, _ := body["packageDetail"].(map[string]interface{})
	items, _ := pkg["orderItems"].([]interface{})
	if body["marketplaceId"] != "A21TJRUUN4KGV" || pkg["packageReferenceId"] != "2" || pkg["carrierCode"] != "Delhivery" || pkg["carrierName"] != "Delhivery" || pkg["trackingNumber"] != "TRK-9" || len(items) != 1 {
		t.Fatalf("body = %v", body)
	}
	if line, _ := items[0].(map[string]interface{}); line["orderItemId"] != "OI-1" || line["quantity"] != float64(1) {
		t.Fatalf("item = %v", items[0])
	}
	update.Items = []ConnectorStatusLine{{OrderItemID: "", Quantity: 1}}
	if err := (amazonSPConnector{}).PushOrderStatus(context.Background(), cred, update); err == nil {
		t.Fatal("a line without its order-item id must be refused here, not by Amazon")
	}
}

func TestStage356FlipkartOrderContract(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/sellers/v3/shipments/filter/" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"nextPageUrl":"https://next.example/page","shipments":[{"shipmentId":"SHIP-356","locationId":"LOC-FK","orderItems":[{"orderItemId":"ITEM-1","sku":"FK-SKU","quantity":3,"priceComponents":{"sellingPrice":275.25}}]}]}`))
	}))
	defer server.Close()
	connector := flipkartConnector{}
	page, err := connector.PullOrders(context.Background(), map[string]string{"base_url": server.URL, "access_token": "token"}, ConnectorPullRequest{})
	if err != nil || len(page.Orders) != 1 {
		t.Fatalf("page=%#v err=%v", page, err)
	}
	order := page.Orders[0]
	if order.LocationCode != "LOC-FK" || order.Lines[0].ChannelSKU != "FK-SKU" || order.Lines[0].UnitPrice != 275.25 || order.Lines[0].ChannelLineID != "ITEM-1" {
		t.Fatalf("order=%#v", order)
	}
}

func TestStage356SKUExceptionResolution(t *testing.T) {
	spInitDB()
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	var ready bool
	if err := db.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM ` + schema + `.doctype_meta WHERE name='ChannelSKUException')`).Scan(&ready); err != nil {
		t.Fatal(err)
	}
	if !ready {
		t.Skip("db/migrations/migrations_stage35_6_channel_breadth.sql has not been applied")
	}
	const channel, channelSKU, sku = "TEST-STAGE356", "EXT-356", "ERP-356"
	cleanup := func() {
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE doctype='ChannelSKUException' AND data->>'channel'=$1`, channel)
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.channel_product_mapping WHERE channel=$1`, channel)
	}
	cleanup()
	t.Cleanup(cleanup)
	if err := RecordChannelSKUException("default", channel, channelSKU, "ORDER-1"); err != nil {
		t.Fatal(err)
	}
	if err := RecordChannelSKUException("default", channel, channelSKU, "ORDER-2"); err != nil {
		t.Fatal(err)
	}
	exceptions, err := ListOpenChannelSKUExceptions("default", channel)
	if err != nil || len(exceptions) != 1 || exceptions[0].Occurrences != 2 || exceptions[0].LastOrderID != "ORDER-2" {
		t.Fatalf("exceptions=%#v err=%v", exceptions, err)
	}
	if err := UpsertChannelSKUMapping("default", ChannelSKUMapping{SKU: sku, Channel: channel, ChannelSKU: channelSKU, ExternalProductID: "PRODUCT-356", LocationCode: "LOC-356"}); err != nil {
		t.Fatal(err)
	}
	exceptions, err = ListOpenChannelSKUExceptions("default", channel)
	if err != nil || len(exceptions) != 0 {
		t.Fatalf("resolved exceptions=%#v err=%v", exceptions, err)
	}
	mappings, err := ListChannelSKUMappings("default", channel)
	if err != nil || len(mappings) != 1 || mappings[0].ExternalProductID != "PRODUCT-356" || mappings[0].LocationCode != "LOC-356" {
		t.Fatalf("mappings=%#v err=%v", mappings, err)
	}
}

func TestStage356OrderPaginationKeepsWindowAndClearsCursor(t *testing.T) {
	spInitDB()
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	const channel = "TEST-STAGE356-PAGER"
	_, _ = db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE id=$1 OR (doctype='ChannelSyncRun' AND data->>'channel'=$1)`, channel)
	_, _ = db.DB.Exec(`DELETE FROM `+schema+`.channel_credentials WHERE channel_code=$1`, channel)
	t.Cleanup(func() {
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE id=$1 OR (doctype='ChannelSyncRun' AND data->>'channel'=$1)`, channel)
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.channel_credentials WHERE channel_code=$1`, channel)
	})
	data, _ := json.Marshal(map[string]interface{}{"code": channel, "platform": "Stage356Pager", "sync_interval_minutes": 15, "status": "Active"})
	if _, err := db.DB.Exec(`INSERT INTO `+schema+`.documents(id,doctype,data,status,created_by) VALUES($1,'Channel',$2,'Active','system')`, channel, data); err != nil {
		t.Fatal(err)
	}
	if err := SaveChannelCredential("default", channel, map[string]string{"token": "test"}); err != nil {
		t.Fatal(err)
	}
	requests := []ConnectorPullRequest{}
	registerOmnichannelConnector(stage356PagerConnector{mu: &sync.Mutex{}, requests: &requests})
	processed, failed, err := PullChannelOrders(context.Background(), "default", channel)
	if err != nil || processed != 0 || failed != 0 || len(requests) != 2 {
		t.Fatalf("processed=%d failed=%d requests=%#v err=%v", processed, failed, requests, err)
	}
	if requests[0].Cursor != "" || requests[1].Cursor != "PAGE-2" || !requests[0].UpdatedAfter.Equal(requests[1].UpdatedAfter) {
		t.Fatalf("pagination did not preserve its window: %#v", requests)
	}
	var cursor, cursorStarted string
	if err := db.DB.QueryRow(`SELECT COALESCE(data->>'last_cursor',''),COALESCE(data->>'last_cursor_started_at','') FROM `+schema+`.documents WHERE id=$1`, channel).Scan(&cursor, &cursorStarted); err != nil {
		t.Fatal(err)
	}
	if cursor != "" || cursorStarted != "" {
		t.Fatalf("completed pagination left cursor=%q started=%q", cursor, cursorStarted)
	}
}
