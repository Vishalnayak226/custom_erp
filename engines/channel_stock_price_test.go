package engines

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

// feedFixtureConnector is the guard fixture with 402.2's parts: it sends
// price, and takes five or more listings as one feed whose outcome the test
// sets.
type feedFixtureConnector struct {
	*guardFixtureConnector
	feedMu  sync.Mutex
	feeds   [][]ConnectorInventoryUpdate
	outcome StockFeedOutcome
}

func (c *feedFixtureConnector) Descriptor() ConnectorDescriptor {
	return ConnectorDescriptor{Code: "feed-fixture", Kind: "marketplace", PullOrders: true, PushInventory: true, PushPrice: true}
}
func (c *feedFixtureConnector) StockFeedMin() int { return 5 }
func (c *feedFixtureConnector) SubmitStockFeed(_ context.Context, _ map[string]string, updates []ConnectorInventoryUpdate) (string, error) {
	c.feedMu.Lock()
	defer c.feedMu.Unlock()
	c.feeds = append(c.feeds, append([]ConnectorInventoryUpdate(nil), updates...))
	return fmt.Sprintf("FEED-%d", len(c.feeds)), nil
}
func (c *feedFixtureConnector) StockFeedResult(context.Context, map[string]string, string) (StockFeedOutcome, error) {
	c.feedMu.Lock()
	defer c.feedMu.Unlock()
	return c.outcome, nil
}
func (c *feedFixtureConnector) setOutcome(o StockFeedOutcome) {
	c.feedMu.Lock()
	defer c.feedMu.Unlock()
	c.outcome = o
}
func (c *feedFixtureConnector) feedCount() int {
	c.feedMu.Lock()
	defer c.feedMu.Unlock()
	return len(c.feeds)
}

type stockPriceRow struct {
	feedID  string
	place   int
	price   float64
	refusal string
}

func stockPriceRows(t *testing.T, schema string) map[string]stockPriceRow {
	t.Helper()
	rows, err := db.DB.Query("SELECT channel_sku, COALESCE(last_feed_id,''), COALESCE(last_feed_message,0), COALESCE(last_sent_price,0)::float8, COALESCE(last_send_error,'') FROM " + schema + ".channel_product_mapping WHERE channel = 'GRD'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]stockPriceRow{}
	for rows.Next() {
		var sku string
		var r stockPriceRow
		if err := rows.Scan(&sku, &r.feedID, &r.place, &r.price, &r.refusal); err != nil {
			t.Fatal(err)
		}
		out[sku] = r
	}
	return out
}

func lastStockFeed(t *testing.T, schema string) map[string]interface{} {
	t.Helper()
	var last map[string]interface{}
	if raw := guardChannelData(t, schema, "stock_feed_last"); raw == "" || json.Unmarshal([]byte(raw), &last) != nil {
		t.Fatalf("stock_feed_last = %q", raw)
	}
	return last
}

// TestChannelStockPriceAndFeed is 402.2 end to end: the channel's price list
// goes with each listing's stock, a price change is sent like a stock change,
// a large push goes as one feed, the push waits while the marketplace works
// through it, and the feed's refusals, a failed feed and a feed never finished
// are each sent again.
func TestChannelStockPriceAndFeed(t *testing.T) {
	ctx := context.Background()
	tenantID, schema, fixture := guardChannel(t, 6)
	feed := &feedFixtureConnector{guardFixtureConnector: fixture}
	registerOmnichannelConnector(feed)
	t.Cleanup(func() {
		omnichannelConnectorMu.Lock()
		delete(omnichannelConnectors, "feed-fixture")
		omnichannelConnectorMu.Unlock()
		delete(connectorRegistry, "feed-fixture")
	})
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"platform": "feed-fixture", "price_list_code": "AMZ"}); err != nil {
		t.Fatal(err)
	}
	setPrices := func(prices map[string]float64) {
		t.Helper()
		items := []map[string]interface{}{}
		for sku, price := range prices {
			items = append(items, map[string]interface{}{"sku": sku, "price": price})
		}
		raw, _ := json.Marshal(map[string]interface{}{"price_list_code": "AMZ", "effective_from": "2000-01-01", "items": items})
		if _, err := db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'PriceListVersion'"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ('PLV-AMZ', 'PriceListVersion', $1, 'Approved', 'system')", raw); err != nil {
			t.Fatal(err)
		}
	}
	setPrices(map[string]float64{"GRD-1": 499, "GRD-2": 1299.5, "GRD-3": 99})

	// (a) Six listings reach the feed size: one feed, each with its price and
	// place, and nothing listing by listing.
	if processed, failed, err := pushChannelStock(ctx, tenantID, "GRD", false); err != nil || processed != 6 || failed != 0 {
		t.Fatalf("Push ATS: processed=%d failed=%d err=%v, want 6 in a feed", processed, failed, err)
	}
	if feed.feedCount() != 1 || len(fixture.takePushed()) != 0 {
		t.Fatalf("feeds=%d, want the push as one feed and none listing by listing", feed.feedCount())
	}
	want := map[string]float64{"L-1": 499, "L-2": 1299.5, "L-3": 99, "L-4": 0, "L-5": 0, "L-6": 0}
	place := map[string]int{}
	for i, u := range feed.feeds[0] {
		place[u.ChannelSKU] = i + 1
		if u.Price != want[u.ChannelSKU] || u.Quantity != 10 {
			t.Fatalf("feed sent %s at %d for %v, want 10 at %v", u.ChannelSKU, u.Quantity, u.Price, want[u.ChannelSKU])
		}
	}
	for sku, r := range stockPriceRows(t, schema) {
		if r.feedID != "FEED-1" || r.place != place[sku] || r.price != want[sku] || r.refusal != "" {
			t.Fatalf("%s = %+v, want FEED-1 place %d price %v", sku, r, place[sku], want[sku])
		}
	}
	if !strings.Contains(guardChannelData(t, schema, "stock_feed"), "FEED-1") {
		t.Fatal("the channel must keep the feed it is waiting on")
	}

	// (b) While the marketplace works: the schedule sends nothing and Push
	// ATS says why.
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 0 || feed.feedCount() != 1 {
		t.Fatalf("scheduled push during the feed: processed=%d err=%v feeds=%d, want it to wait", processed, err, feed.feedCount())
	}
	if _, _, err := pushChannelStock(ctx, tenantID, "GRD", false); err == nil || !strings.Contains(err.Error(), "still working through the stock feed of 6 listings") {
		t.Fatalf("Push ATS during the feed: %v, want it to say the marketplace is still working", err)
	}

	// (c) Done, with L-2 refused: the refusal lands on L-2, which alone goes
	// again, listing by listing, with its price.
	feed.setOutcome(StockFeedOutcome{Done: true, Refused: map[int]string{place["L-2"]: "8541 price too high"}})
	if waiting, err := settleChannelStockFeed(ctx, schema, "GRD", feed, map[string]string{"token": "local"}); err != nil || waiting != nil {
		t.Fatalf("settle: waiting=%v err=%v", waiting, err)
	}
	for sku, r := range stockPriceRows(t, schema) {
		if (sku == "L-2") != strings.Contains(r.refusal, "8541 price too high") {
			t.Fatalf("%s refusal = %q, want only L-2 refused", sku, r.refusal)
		}
	}
	if last := lastStockFeed(t, schema); last["id"] != "FEED-1" || last["refused"] != float64(1) || last["failed"] != nil {
		t.Fatalf("stock_feed_last = %v", last)
	}
	if guardChannelData(t, schema, "stock_feed") != "" {
		t.Fatal("a settled feed must not hold the next push")
	}
	if processed, failed, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 1 || failed != 0 {
		t.Fatalf("scheduled push after the report: processed=%d failed=%d err=%v, want L-2 again", processed, failed, err)
	}
	if got := fixture.takePushed(); len(got) != 1 || got[0].ChannelSKU != "L-2" || got[0].Price != 1299.5 {
		t.Fatalf("sent %+v, want L-2 at 1299.5", got)
	}

	// (d) A price change goes like a stock change: only L-3.
	setPrices(map[string]float64{"GRD-1": 499, "GRD-2": 1299.5, "GRD-3": 89})
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 1 {
		t.Fatalf("scheduled push after a price change: processed=%d err=%v", processed, err)
	}
	if got := fixture.takePushed(); len(got) != 1 || got[0].ChannelSKU != "L-3" || got[0].Price != 89 {
		t.Fatalf("sent %+v, want L-3 at 89", got)
	}

	// (e) A marketplace that takes no price is never sent one, and a price
	// change sends nothing to it.
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"platform": "guard-fixture"}); err != nil {
		t.Fatal(err)
	}
	setPrices(map[string]float64{"GRD-1": 450, "GRD-2": 1299.5, "GRD-3": 89})
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 0 {
		t.Fatalf("price change without price push: processed=%d err=%v, want nothing sent", processed, err)
	}
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", false); err != nil || processed != 6 {
		t.Fatalf("Push ATS without price push: processed=%d err=%v", processed, err)
	}
	for _, u := range fixture.takePushed() {
		if u.Price != 0 {
			t.Fatalf("%s sent with price %v to a marketplace that takes none", u.ChannelSKU, u.Price)
		}
	}
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"platform": "feed-fixture"}); err != nil {
		t.Fatal(err)
	}

	// (f) A feed the marketplace refuses whole is sent again whole.
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", false); err != nil || processed != 6 || feed.feedCount() != 2 {
		t.Fatalf("Push ATS: processed=%d err=%v feeds=%d, want FEED-2", processed, err, feed.feedCount())
	}
	feed.setOutcome(StockFeedOutcome{Done: true, Failed: "Amazon refused stock feed FEED-2: 9001 bad header"})
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 6 || feed.feedCount() != 3 {
		t.Fatalf("scheduled push after a failed feed: processed=%d err=%v feeds=%d, want all six again as FEED-3", processed, err, feed.feedCount())
	}
	if last := lastStockFeed(t, schema); last["id"] != "FEED-2" || !strings.Contains(fmt.Sprint(last["failed"]), "9001 bad header") {
		t.Fatalf("stock_feed_last = %v", last)
	}

	// (g) A feed still not done after two hours counts as refused whole.
	feed.setOutcome(StockFeedOutcome{})
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"stock_feed": channelStockFeedPending{ID: "FEED-3", SentAt: time.Now().UTC().Add(-3 * time.Hour), Listings: 6}}); err != nil {
		t.Fatal(err)
	}
	if processed, _, err := pushChannelStock(ctx, tenantID, "GRD", true); err != nil || processed != 6 || feed.feedCount() != 4 {
		t.Fatalf("scheduled push after a stuck feed: processed=%d err=%v feeds=%d, want all six again as FEED-4", processed, err, feed.feedCount())
	}
	if last := lastStockFeed(t, schema); last["id"] != "FEED-3" || !strings.Contains(fmt.Sprint(last["failed"]), "had not finished stock feed FEED-3") {
		t.Fatalf("stock_feed_last = %v", last)
	}
}

// TestAmazonStockFeedContract is 402.2's Amazon side: the feed document, the
// upload to the signed address (no Amazon token), the feed, its status, and
// the gzipped processing report whose ERROR issues refuse their messages; and
// a listing's price as a purchasable_offer patch.
func TestAmazonStockFeedContract(t *testing.T) {
	var (
		mu       sync.Mutex
		uploaded []byte
		patched  = map[string][]byte{}
		polls    int
		server   *httptest.Server
	)
	var report bytes.Buffer
	zw := gzip.NewWriter(&report)
	_, _ = zw.Write([]byte(`{"header":{"sellerId":"SELLER"},"issues":[` +
		`{"messageId":2,"code":"8541","severity":"ERROR","message":"Price too high"},` +
		`{"messageId":1,"code":"99010","severity":"WARNING","message":"Only a note"},` +
		`{"messageId":2,"code":"90220","severity":"ERROR","message":"Attribute missing"}],"summary":{}}`))
	_ = zw.Close()
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		token := r.Header.Get("x-amz-access-token")
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		signed := strings.HasPrefix(r.URL.Path, "/upload/") || strings.HasPrefix(r.URL.Path, "/report/")
		if signed && token != "" {
			t.Errorf("%s %s carries the Amazon token; a signed address takes none", r.Method, r.URL.Path)
		}
		if !signed && token != "token" {
			t.Errorf("%s %s is missing the LWA access token", r.Method, r.URL.Path)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/feeds/2021-06-30/documents":
			if !strings.Contains(string(body), `"contentType":"application/json; charset=UTF-8"`) {
				t.Errorf("document body = %s", body)
			}
			_, _ = w.Write([]byte(`{"feedDocumentId":"DOC-1","url":"` + server.URL + `/upload/DOC-1"}`))
		case r.Method == http.MethodPut && r.URL.Path == "/upload/DOC-1":
			if r.Header.Get("Content-Type") != amazonFeedContentType {
				t.Errorf("upload Content-Type = %q", r.Header.Get("Content-Type"))
			}
			uploaded = body
		case r.Method == http.MethodPost && r.URL.Path == "/feeds/2021-06-30/feeds":
			var in struct {
				FeedType string   `json:"feedType"`
				IDs      []string `json:"marketplaceIds"`
				Doc      string   `json:"inputFeedDocumentId"`
			}
			if json.Unmarshal(body, &in) != nil || in.FeedType != "JSON_LISTINGS_FEED" || len(in.IDs) != 1 || in.IDs[0] != "A21TJRUUN4KGV" || in.Doc != "DOC-1" {
				t.Errorf("create feed body = %s", body)
			}
			_, _ = w.Write([]byte(`{"feedId":"FEED-9"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/feeds/2021-06-30/feeds/FEED-9":
			polls++
			if polls == 1 {
				_, _ = w.Write([]byte(`{"feedId":"FEED-9","processingStatus":"IN_PROGRESS"}`))
				return
			}
			_, _ = w.Write([]byte(`{"feedId":"FEED-9","processingStatus":"DONE","resultFeedDocumentId":"RES-9"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/feeds/2021-06-30/feeds/FEED-C":
			_, _ = w.Write([]byte(`{"feedId":"FEED-C","processingStatus":"CANCELLED"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/feeds/2021-06-30/feeds/FEED-F":
			_, _ = w.Write([]byte(`{"feedId":"FEED-F","processingStatus":"FATAL","resultFeedDocumentId":"RES-F"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/feeds/2021-06-30/documents/RES-9":
			_, _ = w.Write([]byte(`{"feedDocumentId":"RES-9","url":"` + server.URL + `/report/RES-9","compressionAlgorithm":"GZIP"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/feeds/2021-06-30/documents/RES-F":
			_, _ = w.Write([]byte(`{"feedDocumentId":"RES-F","url":"` + server.URL + `/report/RES-F"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/report/RES-9":
			_, _ = w.Write(report.Bytes())
		case r.Method == http.MethodGet && r.URL.Path == "/report/RES-F":
			_, _ = w.Write([]byte(`{"issues":[{"code":"4000","severity":"ERROR","message":"Header is not valid"}]}`))
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/listings/2021-08-01/items/SELLER/"):
			patched[strings.TrimPrefix(r.URL.Path, "/listings/2021-08-01/items/SELLER/")] = body
			_, _ = w.Write([]byte(`{"sku":"x","status":"ACCEPTED"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	creds := map[string]string{"base_url": server.URL, "seller_id": "SELLER", "marketplace_id": "A21TJRUUN4KGV", "access_token": "token"}
	connector := amazonSPConnector{}
	if !connector.Descriptor().PushPrice || connector.StockFeedMin() != 200 {
		t.Fatalf("Amazon must send price and take 200 listings or more as a feed")
	}
	updates := []ConnectorInventoryUpdate{{ChannelSKU: "L-1", Quantity: 4, Price: 499}, {ChannelSKU: "L-2", Quantity: 0}}

	feedID, err := connector.SubmitStockFeed(ctx, creds, updates)
	if err != nil || feedID != "FEED-9" {
		t.Fatalf("SubmitStockFeed = %q, %v", feedID, err)
	}
	type patch struct {
		Op    string                   `json:"op"`
		Path  string                   `json:"path"`
		Value []map[string]interface{} `json:"value"`
	}
	var sent struct {
		Header   map[string]string `json:"header"`
		Messages []struct {
			MessageID   int     `json:"messageId"`
			SKU         string  `json:"sku"`
			Operation   string  `json:"operationType"`
			ProductType string  `json:"productType"`
			Patches     []patch `json:"patches"`
		} `json:"messages"`
	}
	mu.Lock()
	err = json.Unmarshal(uploaded, &sent)
	mu.Unlock()
	if err != nil || sent.Header["sellerId"] != "SELLER" || sent.Header["version"] != "2.0" || len(sent.Messages) != 2 {
		t.Fatalf("uploaded feed = %s (%v)", uploaded, err)
	}
	m1, m2 := sent.Messages[0], sent.Messages[1]
	if m1.MessageID != 1 || m1.SKU != "L-1" || m1.Operation != "PATCH" || m1.ProductType != "PRODUCT" || len(m1.Patches) != 2 {
		t.Fatalf("message 1 = %+v", m1)
	}
	if p := m1.Patches[0]; p.Op != "merge" || p.Path != "/attributes/fulfillment_availability" || p.Value[0]["quantity"] != float64(4) {
		t.Fatalf("stock patch = %+v", p)
	}
	offer := m1.Patches[1]
	if offer.Op != "replace" || offer.Path != "/attributes/purchasable_offer" || offer.Value[0]["currency"] != "INR" || offer.Value[0]["marketplace_id"] != "A21TJRUUN4KGV" || !strings.Contains(fmt.Sprint(offer.Value[0]["our_price"]), "value_with_tax:499") {
		t.Fatalf("price patch = %+v", offer)
	}
	if m2.MessageID != 2 || m2.SKU != "L-2" || len(m2.Patches) != 1 {
		t.Fatalf("a listing with no price must send its stock alone: %+v", m2)
	}

	if out, err := connector.StockFeedResult(ctx, creds, "FEED-9"); err != nil || out.Done {
		t.Fatalf("IN_PROGRESS = %+v, %v, want not done", out, err)
	}
	out, err := connector.StockFeedResult(ctx, creds, "FEED-9")
	if err != nil || !out.Done || out.Failed != "" || len(out.Refused) != 1 || out.Refused[2] != "8541 Price too high; 90220 Attribute missing" {
		t.Fatalf("DONE = %+v, %v, want message 2 refused with both errors and the warning ignored", out, err)
	}
	if out, err := connector.StockFeedResult(ctx, creds, "FEED-C"); err != nil || !out.Done || !strings.Contains(out.Failed, "cancelled stock feed FEED-C") {
		t.Fatalf("CANCELLED = %+v, %v", out, err)
	}
	if out, err := connector.StockFeedResult(ctx, creds, "FEED-F"); err != nil || !out.Done || out.Failed != "Amazon could not process stock feed FEED-F: 4000 Header is not valid" {
		t.Fatalf("FATAL = %+v, %v", out, err)
	}

	results, err := connector.PushInventoryEach(ctx, creds, updates)
	if err != nil || len(results) != 2 || results[0] != nil || results[1] != nil {
		t.Fatalf("PushInventoryEach = %v, %v", results, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(string(patched["L-1"]), "/attributes/purchasable_offer") || strings.Contains(string(patched["L-2"]), "purchasable_offer") {
		t.Fatalf("listing patches: L-1 %s; L-2 %s; want the price on L-1 alone", patched["L-1"], patched["L-2"])
	}
}

// TestFlipkartPriceWithStock (405.2): Flipkart sends the price list's price
// with the MRP after each stock batch; a listing with no price, no MRP or a
// price above its MRP keeps its Flipkart price.
func TestFlipkartPriceWithStock(t *testing.T) {
	if !(flipkartConnector{}).Descriptor().PushPrice {
		t.Fatal("Flipkart must say it sends price, or the push drops it")
	}
	var (
		mu    sync.Mutex
		calls = map[string][]map[string]interface{}{}
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls[r.URL.Path] = append(calls[r.URL.Path], body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	updates := []ConnectorInventoryUpdate{
		{ChannelSKU: "FK-1", Quantity: 4, ProductID: "P1", Price: 499, MRP: 999},
		{ChannelSKU: "FK-2", Quantity: 2, ProductID: "P2"},
		{ChannelSKU: "FK-3", Quantity: 1, ProductID: "P3", Price: 1200, MRP: 999},
		{ChannelSKU: "FK-4", Quantity: 0, ProductID: "P4", Price: 300},
	}
	err := flipkartConnector{}.PushInventory(context.Background(), map[string]string{"base_url": server.URL, "access_token": "token", "location_id": "LOC"}, updates)
	if err != nil {
		t.Fatal(err)
	}
	stock, price := calls["/sellers/listings/v3/update/inventory"], calls["/sellers/listings/v3/update/price"]
	if len(stock) != 1 || len(stock[0]) != 4 {
		t.Fatalf("stock calls = %v, want one with all four listings", stock)
	}
	if len(price) != 1 || len(price[0]) != 1 {
		t.Fatalf("price calls = %v, want one with FK-1 only", price)
	}
	p, _ := price[0]["FK-1"].(map[string]interface{})
	money, _ := p["price"].(map[string]interface{})
	if p["product_id"] != "P1" || money["mrp"] != float64(999) || money["selling_price"] != float64(499) || money["currency"] != "INR" {
		t.Fatalf("FK-1 price = %v, want P1 at 499 with MRP 999 in INR", p)
	}
}

// TestChannelPriceListEverywhere (405.2): the channel's price list reaches
// every channel - the MRP rides with each price, the stock sheet's Price
// column carries it (blank for a SKU not on the list) and a Shopify channel
// whose own setup names no list takes the Channel form's.
func TestChannelPriceListEverywhere(t *testing.T) {
	tenantID, schema, _ := guardChannel(t, 3)
	if _, err := db.DB.Exec("UPDATE " + schema + ".documents SET data = data || '{\"mrp\": 999}' WHERE doctype = 'Item' AND id = 'ITEM-GRD-1'"); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]interface{}{"price_list_code": "FK", "effective_from": "2000-01-01",
		"items": []map[string]interface{}{{"sku": "GRD-1", "price": 499}, {"sku": "GRD-2", "price": 299.5}}})
	if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ('PLV-FK', 'PriceListVersion', $1, 'Approved', 'system')", raw); err != nil {
		t.Fatal(err)
	}
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"price_list_code": "FK",
		"file_profile": map[string]interface{}{"stock_columns": map[string]string{"sku": "SKU", "quantity": "Qty", "price": "Price"}, "sheet_format": "csv"}}); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadChannelRuntimeConfig(tenantID, "GRD")
	if err != nil {
		t.Fatal(err)
	}
	updates, err := channelStockUpdates(tenantID, "GRD", cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]float64{"L-1": {499, 999}, "L-2": {299.5, 0}, "L-3": {0, 0}}
	for _, u := range updates {
		if w := want[u.ChannelSKU]; u.Price != w[0] || u.MRP != w[1] {
			t.Fatalf("%s price %v MRP %v, want %v", u.ChannelSKU, u.Price, u.MRP, w)
		}
	}
	sheet, err := ChannelStockSheet(tenantID, "GRD")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.ReplaceAll(string(sheet.Body), "\r\n", "\n")
	for _, line := range []string{"SKU,Qty,Price", "L-1,10,499", "L-2,10,299.5", "L-3,10,"} {
		if !strings.Contains(got, line+"\n") {
			t.Fatalf("stock sheet lacks %q:\n%s", line, got)
		}
	}
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"platform": "Shopify"}); err != nil {
		t.Fatal(err)
	}
	if _, s, err := LoadShopifyChannel(tenantID, "GRD"); err != nil || s.PriceList != "FK" {
		t.Fatalf("Shopify price list = %q (%v), want the Channel form's FK", s.PriceList, err)
	}
	if err := mergeDocData(schema, "Channel", "GRD", map[string]interface{}{"shopify": map[string]interface{}{"price_list": "OWN"}}); err != nil {
		t.Fatal(err)
	}
	if _, s, _ := LoadShopifyChannel(tenantID, "GRD"); s.PriceList != "OWN" {
		t.Fatalf("Shopify price list = %q, want its own setup's OWN first", s.PriceList)
	}
}
