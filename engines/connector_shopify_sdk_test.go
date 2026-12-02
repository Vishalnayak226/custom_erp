package engines

import (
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
)

// fakeShopify answers the GraphQL calls the Stage 99 connector makes, by the
// operation each query names, and records what it was sent.
type fakeShopify struct {
	payoutOrder string          // the order the fake payout pays
	notStocked  map[string]bool // 400.2: inventory items stocked at no location
	// 407.2: the plan's location limit (0 is 10), whether the app may make
	// locations, and the locations it made (listed as active after).
	locationLimit  int
	writeLocations bool
	added          []ShopifyLocation
	// 405.3: the bulk price job. bulkPolls is how many status reads answer
	// RUNNING; bulkStatus ends it (blank is COMPLETED); the first bulkGone
	// reads answer as if Shopify no longer had it; bulkRefuse names products
	// it refuses.
	bulkFile   []byte
	bulkPolls  int
	bulkStatus string
	bulkGone   int
	bulkRefuse map[string]bool
	mu         sync.Mutex
	seen       map[string][]map[string]interface{} // operation -> variables sent
}

func (f *fakeShopify) record(op string, vars map[string]interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seen == nil {
		f.seen = map[string][]map[string]interface{}{}
	}
	f.seen[op] = append(f.seen[op], vars)
}

func (f *fakeShopify) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path { // 405.3: the price file's upload and the job's answer, outside the API
		case "/bulk-upload":
			file, _, err := r.FormFile("file")
			if err != nil || r.FormValue("key") != "tmp/bulk/prices.jsonl" {
				w.WriteHeader(400)
				return
			}
			b, _ := io.ReadAll(file)
			f.mu.Lock()
			f.bulkFile = b
			f.mu.Unlock()
			w.WriteHeader(201)
			return
		case "/bulk-result":
			f.mu.Lock()
			defer f.mu.Unlock()
			for i, raw := range strings.Split(strings.TrimSpace(string(f.bulkFile)), "\n") {
				var line struct {
					Product  string                   `json:"productId"`
					Variants []map[string]interface{} `json:"variants"`
				}
				_ = json.Unmarshal([]byte(raw), &line)
				answer := map[string]interface{}{"productVariants": line.Variants, "userErrors": []interface{}{}}
				if f.bulkRefuse[line.Product] {
					answer = map[string]interface{}{"productVariants": nil, "userErrors": []interface{}{map[string]interface{}{"field": []string{"variants"}, "message": "Price must be greater than 0"}}}
				}
				out, _ := json.Marshal(map[string]interface{}{"data": map[string]interface{}{"productVariantsBulkUpdate": answer}, "__lineNumber": i})
				_, _ = w.Write(append(out, '\n'))
			}
			return
		}
		if r.Header.Get("X-Shopify-Access-Token") != "tok" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"errors":"[API] Invalid API key or access token"}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Query     string                 `json:"query"`
			Variables map[string]interface{} `json:"variables"`
		}
		_ = json.Unmarshal(body, &req)
		q := req.Query
		data := `{}`
		switch {
		case strings.Contains(q, "stagedUploadsCreate"): // 405.3
			f.record("staged", req.Variables)
			data = `{"stagedUploadsCreate":{"stagedTargets":[{"url":"http://` + r.Host + `/bulk-upload","resourceUrl":null,"parameters":[{"name":"key","value":"tmp/bulk/prices.jsonl"},{"name":"Content-Type","value":"text/jsonl"}]}],"userErrors":[]}}`
		case strings.Contains(q, "bulkOperationRunMutation"):
			f.record("bulkRun", req.Variables)
			if req.Variables["path"] != "tmp/bulk/prices.jsonl" || !strings.Contains(fmt.Sprint(req.Variables["mutation"]), "productVariantsBulkUpdate") {
				data = `{"bulkOperationRunMutation":{"bulkOperation":null,"userErrors":[{"field":["stagedUploadPath"],"message":"Invalid staged upload path"}]}}`
				break
			}
			data = `{"bulkOperationRunMutation":{"bulkOperation":{"id":"gid://shopify/BulkOperation/1","status":"CREATED"},"userErrors":[]}}`
		case strings.Contains(q, "on BulkOperation"):
			f.record("bulkStatus", req.Variables)
			f.mu.Lock()
			status, gone := f.bulkStatus, f.bulkGone > 0
			if gone {
				f.bulkGone--
			} else if f.bulkPolls > 0 {
				f.bulkPolls--
				status = "RUNNING"
			}
			f.mu.Unlock()
			if status == "" {
				status = "COMPLETED"
			}
			url, partial := `"http://`+r.Host+`/bulk-result"`, "null"
			if status != "COMPLETED" {
				url, partial = "null", url
			}
			if status == "RUNNING" {
				url, partial = "null", "null"
			}
			data = `{"node":{"id":"gid://shopify/BulkOperation/1","status":"` + status + `","errorCode":null,"url":` + url + `,"partialDataUrl":` + partial + `}}`
			if gone {
				data = `{"node":null}`
			}
		case strings.Contains(q, "resourceLimits"): // 407.2, before the check (it asks for scopes too)
			f.record("limits", req.Variables)
			limit, scopes := f.locationLimit, `{"handle":"read_locations"}`
			if limit == 0 {
				limit = 10
			}
			if f.writeLocations {
				scopes += `,{"handle":"write_locations"}`
			}
			data = fmt.Sprintf(`{"shop":{"resourceLimits":{"locationLimit":%d}},"currentAppInstallation":{"accessScopes":[%s]}}`, limit, scopes)
		case strings.Contains(q, "locationAdd("):
			f.record("locationAdd", req.Variables)
			name, _ := req.Variables["input"].(map[string]interface{})["name"].(string)
			if name == "Refuse me" {
				data = `{"locationAdd":{"location":null,"userErrors":[{"field":["input","address"],"message":"Address is invalid","code":"INVALID"}]}}`
				break
			}
			f.mu.Lock()
			id := fmt.Sprintf("gid://shopify/Location/%d", 100+len(f.added))
			f.added = append(f.added, ShopifyLocation{ID: id, Name: name, Active: true})
			f.mu.Unlock()
			data = fmt.Sprintf(`{"locationAdd":{"location":{"id":%q,"name":%q},"userErrors":[]}}`, id, name)
		case strings.Contains(q, "currentAppInstallation"):
			f.record("check", req.Variables)
			data = `{"shop":{"name":"Demo","myshopifyDomain":"demo.myshopify.com","currencyCode":"INR"},
				"currentAppInstallation":{"accessScopes":[{"handle":"write_products"},{"handle":"read_inventory"},{"handle":"read_locations"},{"handle":"write_orders"},{"handle":"read_customers"},{"handle":"write_merchant_managed_fulfillment_orders"}]},
				"locations":{"edges":[{"node":{"id":"gid://shopify/Location/1","name":"Bengaluru","isActive":true}}]}}`
		case strings.Contains(q, "orders(first"):
			f.record("orders", req.Variables)
			data = `{"orders":{"pageInfo":{"hasNextPage":false,"endCursor":"c1"},"edges":[{"node":{
				"id":"gid://shopify/Order/9001","legacyResourceId":"9001","name":"#1001","email":"a@b.in","phone":"+919800000001",
				"createdAt":"2026-10-20T10:00:00Z","updatedAt":"2026-10-20T10:05:00Z","cancelledAt":null,
				"displayFinancialStatus":"PAID","displayFulfillmentStatus":"UNFULFILLED","paymentGatewayNames":["razorpay"],"currencyCode":"INR","tags":["web"],"note":"",
				"totalDiscountsSet":{"shopMoney":{"amount":"100.00"}},"totalShippingPriceSet":{"shopMoney":{"amount":"50.00"}},"totalPriceSet":{"shopMoney":{"amount":"1950.00"}},
				"taxLines":[{"title":"CGST","rate":0.025,"priceSet":{"shopMoney":{"amount":"45.00"}}},{"title":"SGST","rate":0.025,"priceSet":{"shopMoney":{"amount":"45.00"}}}],
				"customer":{"id":"gid://shopify/Customer/77","firstName":"Asha","lastName":"Rao","email":"a@b.in","phone":"+919800000001"},
				"shippingAddress":{"name":"Asha Rao","address1":"1 MG Road","address2":"","city":"Bengaluru","province":"Karnataka","provinceCode":"KA","zip":"560001","country":"India","phone":""},
				"billingAddress":null,
				"lineItems":{"edges":[{"node":{"id":"gid://shopify/LineItem/501","sku":"KURTA-RED-M","title":"Kurta","quantity":2,
					"originalUnitPriceSet":{"shopMoney":{"amount":"1000.00"}},"totalDiscountSet":{"shopMoney":{"amount":"100.00"}},
					"taxLines":[{"title":"CGST","rate":0.025,"priceSet":{"shopMoney":{"amount":"45.00"}}}]}}]}}}]}}`
		case strings.Contains(q, "inventorySetQuantities"):
			f.record("stock", req.Variables)
			// 400.2: an item the fake stocks at no location takes no quantity.
			var errs []string
			f.mu.Lock()
			for i, raw := range req.Variables["input"].(map[string]interface{})["quantities"].([]interface{}) {
				if f.notStocked[raw.(map[string]interface{})["inventoryItemId"].(string)] {
					errs = append(errs, fmt.Sprintf(`{"field":["input","quantities","%d","locationId"],"message":"The specified inventory item is not stocked at the location.","code":"ITEM_NOT_STOCKED_AT_LOCATION"}`, i))
				}
			}
			f.mu.Unlock()
			data = `{"inventorySetQuantities":{"userErrors":[` + strings.Join(errs, ",") + `]}}`
		case strings.Contains(q, "inventoryActivate"):
			f.record("activate", req.Variables)
			f.mu.Lock()
			delete(f.notStocked, req.Variables["item"].(string))
			f.mu.Unlock()
			data = `{"inventoryActivate":{"inventoryLevel":{"id":"gid://shopify/InventoryLevel/1"},"userErrors":[]}}`
		case strings.Contains(q, "fulfillmentOrders"):
			data = `{"order":{"fulfillmentOrders":{"edges":[{"node":{"id":"gid://shopify/FulfillmentOrder/1","status":"OPEN","lineItems":{"edges":[
				{"node":{"id":"gid://shopify/FulfillmentOrderLineItem/11","remainingQuantity":2,"lineItem":{"id":"gid://shopify/LineItem/501","sku":"KURTA-RED-M"}}},
				{"node":{"id":"gid://shopify/FulfillmentOrderLineItem/12","remainingQuantity":1,"lineItem":{"id":"gid://shopify/LineItem/502","sku":"KURTA-BLUE-M"}}}]}}}]}}}`
		case strings.Contains(q, "fulfillmentCreate"):
			f.record("fulfil", req.Variables)
			data = `{"fulfillmentCreate":{"fulfillment":{"id":"gid://shopify/Fulfillment/1","status":"SUCCESS"},"userErrors":[]}}`
		case strings.Contains(q, "orderCancel"):
			f.record("cancel", req.Variables)
			data = `{"orderCancel":{"orderCancelUserErrors":[]}}`
		case strings.Contains(q, "tagsAdd"):
			f.record("tags", req.Variables)
			data = `{"tagsAdd":{"userErrors":[]}}`
		case strings.Contains(q, "webhookSubscriptions(first"):
			data = `{"webhookSubscriptions":{"edges":[{"node":{"id":"gid://shopify/WebhookSubscription/1","topic":"ORDERS_CREATE","endpoint":{"__typename":"WebhookHttpEndpoint","callbackUrl":"https://erp.example/api/v1/integration/shopify/webhook?t=x"}}},
				{"node":{"id":"gid://shopify/WebhookSubscription/2","topic":"ORDERS_CREATE","endpoint":{"__typename":"WebhookHttpEndpoint","callbackUrl":"https://other.app/hook"}}}]}}`
		case strings.Contains(q, "webhookSubscriptionDelete"):
			f.record("whdel", req.Variables)
			data = `{"webhookSubscriptionDelete":{"userErrors":[]}}`
		case strings.Contains(q, "webhookSubscriptionCreate"):
			f.record("whadd", req.Variables)
			data = `{"webhookSubscriptionCreate":{"webhookSubscription":{"id":"x"},"userErrors":[]}}`
		case strings.Contains(q, "productSet("):
			f.record("productSet", req.Variables)
			// The product echoes back the variants it was sent, ids from the SKU.
			in, _ := req.Variables["input"].(map[string]interface{})
			pid := "gid://shopify/Product/300"
			if id, ok := in["id"].(string); ok && id != "" {
				pid = id
			}
			var edges []string
			for _, raw := range in["variants"].([]interface{}) {
				v := raw.(map[string]interface{})
				sku, _ := v["sku"].(string)
				bc, _ := v["barcode"].(string)
				price, _ := v["price"].(string)
				edges = append(edges, fmt.Sprintf(`{"node":{"id":"gid://shopify/ProductVariant/%s","sku":%q,"barcode":%q,"price":%q,"compareAtPrice":null,"inventoryItem":{"id":"gid://shopify/InventoryItem/%s"}}}`, sku, sku, bc, price, sku))
			}
			data = fmt.Sprintf(`{"productSet":{"product":{"id":%q,"variants":{"edges":[%s]}},"userErrors":[]}}`, pid, strings.Join(edges, ","))
		case strings.Contains(q, "includeInactive"): // 400.4
			f.record("locations", req.Variables)
			edges := `{"node":{"id":"gid://shopify/Location/1","name":"Bengaluru","isActive":true}},{"node":{"id":"gid://shopify/Location/9","name":"Old shop","isActive":false}}`
			f.mu.Lock()
			for _, l := range f.added { // 407.2
				edges += fmt.Sprintf(`,{"node":{"id":%q,"name":%q,"isActive":true}}`, l.ID, l.Name)
			}
			f.mu.Unlock()
			data = `{"locations":{"edges":[` + edges + `]}}`
		case strings.Contains(q, "publications(first"): // 400.3
			f.record("publications", req.Variables)
			data = `{"publications":{"edges":[{"node":{"id":"gid://shopify/Publication/2","name":"Point of Sale"}},{"node":{"id":"gid://shopify/Publication/1","name":"Online Store"}}]}}`
		case strings.Contains(q, "publishablePublish("):
			f.record("show", req.Variables)
			data = `{"publishablePublish":{"userErrors":[]}}`
		case strings.Contains(q, "metafieldsDelete("):
			f.record("mfDelete", req.Variables)
			data = `{"metafieldsDelete":{"deletedMetafields":[],"userErrors":[]}}`
		case strings.Contains(q, "productVariantsBulkUpdate"):
			f.record("prices", req.Variables)
			data = `{"productVariantsBulkUpdate":{"userErrors":[]}}`
		case strings.Contains(q, "payouts(first"):
			data = `{"shopifyPaymentsAccount":{"payouts":{"pageInfo":{"hasNextPage":false,"endCursor":""},"edges":[{"node":{"id":"gid://shopify/ShopifyPaymentsPayout/7","legacyResourceId":"7","issuedAt":"` + time.Now().UTC().Format(time.RFC3339) + `","status":"PAID","net":{"amount":"970.00"}}}]}}}`
		case strings.Contains(q, "balanceTransactions"):
			data = `{"shopifyPaymentsAccount":{"balanceTransactions":{"pageInfo":{"hasNextPage":false,"endCursor":""},"edges":[{"node":{"type":"CHARGE","amount":{"amount":"1000.00"},"fee":{"amount":"30.00"},"net":{"amount":"970.00"},"associatedOrder":{"id":"gid://shopify/Order/` + f.payoutOrder + `","name":"#1099"}}}]}}}`
		case strings.Contains(q, "productVariants(first"):
			data = `{"productVariants":{"pageInfo":{"hasNextPage":false,"endCursor":""},"edges":[{"node":{"id":"gid://shopify/ProductVariant/31","sku":"KURTA-RED-M","barcode":"890000000001","price":"999.00","compareAtPrice":null,"product":{"id":"gid://shopify/Product/300"},"inventoryItem":{"id":"gid://shopify/InventoryItem/41"}}}]}}`
		case strings.Contains(q, "nodes(ids"):
			data = `{"nodes":[{"id":"gid://shopify/InventoryItem/41","inventoryLevels":{"edges":[{"node":{"location":{"id":"gid://shopify/Location/1"},"quantities":[{"name":"available","quantity":7}]}}]}}]}`
		default:
			t.Errorf("unexpected query: %.80s", q)
		}
		_, _ = w.Write([]byte(`{"data":` + data + `}`))
	}
}

func withFakeShopify(t *testing.T) (*fakeShopify, map[string]string) {
	t.Helper()
	f := &fakeShopify{}
	server := httptest.NewServer(f.handler(t))
	old := shopifyGraphQLURL
	shopifyGraphQLURL = func(string) string { return server.URL }
	t.Cleanup(func() { shopifyGraphQLURL = old; server.Close() })
	return f, map[string]string{"shop_domain": "demo.myshopify.com", "access_token": "tok"}
}

// Stage 99.1: Shopify as a full SDK connector, every call against a fake.
func TestStage991ShopifyConnector(t *testing.T) {
	f, cred := withFakeShopify(t)
	ctx := context.Background()
	c, err := ResolveOmnichannelConnector("Shopify")
	if err != nil {
		t.Fatal(err)
	}
	if d := c.Descriptor(); !d.PullOrders || !d.PushInventory || !d.PushStatus || !d.PublishCatalogue {
		t.Fatalf("Shopify is a full connector now: %+v", d)
	}
	sdk := c.(shopifySDKConnector)
	if err := sdk.ValidateCredentials(map[string]string{"shop_domain": "x"}); err == nil || !strings.Contains(err.Error(), "access_token") {
		t.Errorf("a missing token is named: %v", err)
	}

	// 99.1.2: the token works, the locations are listed, missing access named.
	chk, err := sdk.CheckShopify(ctx, cred)
	if err != nil {
		t.Fatal(err)
	}
	if chk.Shop != "Demo" || len(chk.Locations) != 1 || chk.Locations[0].Name != "Bengaluru" {
		t.Errorf("shop and locations: %+v", chk)
	}
	if strings.Join(chk.MissingScopes, ",") != "write_inventory,write_publications" {
		t.Errorf("only write_inventory and write_publications are missing (write_* covers read_*): %v", chk.MissingScopes)
	}
	if _, err := sdk.CheckShopify(ctx, map[string]string{"shop_domain": "demo.myshopify.com", "access_token": "bad"}); err == nil {
		t.Errorf("a wrong token is refused")
	}

	// Orders: the whole order, from the pull.
	orders, next, err := sdk.PullShopifyOrders(ctx, cred, time.Now().Add(-time.Hour), "")
	if err != nil || len(orders) != 1 || next != "" {
		t.Fatalf("pull: %v %v %q", orders, err, next)
	}
	o := orders[0]
	if o.ID != "9001" || o.Number != "#1001" || o.Shipping != 50 || o.Discount != 100 || len(o.Tax) != 2 || o.Ship.Province != "Karnataka" ||
		o.Phone != "+919800000001" || len(o.Lines) != 1 || o.Lines[0].Discount != 100 || o.Lines[0].UnitPrice != 1000 || shopifyPaymentStatus(o) != "Confirmed" {
		t.Errorf("the order as captured: %+v", o)
	}
	if !strings.Contains(f.seen["orders"][0]["query"].(string), "updated_at:>") {
		t.Errorf("the pull asks for orders updated since the last run: %v", f.seen["orders"][0])
	}

	// The webhook body (REST) reads into the same shape.
	w, err := ParseShopifyOrderWebhook([]byte(`{"id":9002,"name":"#1002","email":"c@d.in","phone":null,"created_at":"2026-10-20T10:00:00Z","updated_at":"2026-10-20T10:00:00Z",
		"financial_status":"pending","payment_gateway_names":["Cash on Delivery (COD)"],"currency":"INR","tags":"vip, web","total_discounts":"0.00","total_price":"500.00",
		"tax_lines":[{"title":"IGST","rate":0.05,"price":"23.81"}],"customer":{"id":88,"first_name":"Ravi","last_name":"K","phone":"9800000002"},
		"shipping_address":{"first_name":"Ravi","last_name":"K","address1":"2 Park St","city":"Kolkata","province":"West Bengal","province_code":"WB","zip":"700016","country":"India"},
		"shipping_lines":[{"price":"40.00"}],"line_items":[{"id":601,"sku":"KURTA-BLUE-M","title":"Kurta","quantity":1,"price":"460.00","total_discount":"0.00","tax_lines":[]}]}`))
	if err != nil || w.ID != "9002" || !w.COD() || shopifyPaymentStatus(w) != "COD" || w.Shipping != 40 || w.Ship.Name != "Ravi K" || len(w.Tags) != 2 || w.Phone != "9800000002" {
		t.Errorf("the webhook order: %+v %v", w, err)
	}

	// Stock: grouped, never below zero.
	if err := sdk.PushInventory(ctx, cred, []ConnectorInventoryUpdate{{ChannelSKU: "A", ProductID: "gid://shopify/InventoryItem/41", LocationCode: "gid://shopify/Location/1", Quantity: -3},
		{ChannelSKU: "B", ProductID: "gid://shopify/InventoryItem/42", LocationCode: "gid://shopify/Location/1", Quantity: 5}}); err != nil {
		t.Fatal(err)
	}
	qs := f.seen["stock"][0]["input"].(map[string]interface{})["quantities"].([]interface{})
	if len(f.seen["stock"]) != 1 || len(qs) != 2 || qs[0].(map[string]interface{})["quantity"].(float64) != 0 {
		t.Errorf("one grouped call, a negative sent as 0: %v", f.seen["stock"])
	}
	if err := sdk.PushInventory(ctx, cred, []ConnectorInventoryUpdate{{ChannelSKU: "A"}}); err == nil {
		t.Errorf("stock without its inventory item is refused")
	}

	// 400.2: an item Shopify stocks at no such location is stocked there first,
	// only that one, then the group goes again; the next send needs no stocking.
	f.mu.Lock()
	f.notStocked = map[string]bool{"gid://shopify/InventoryItem/42": true}
	f.mu.Unlock()
	two := []ConnectorInventoryUpdate{{ChannelSKU: "A", ProductID: "gid://shopify/InventoryItem/41", LocationCode: "gid://shopify/Location/1", Quantity: 2},
		{ChannelSKU: "B", ProductID: "gid://shopify/InventoryItem/42", LocationCode: "gid://shopify/Location/1", Quantity: 5}}
	if err := sdk.PushInventory(ctx, cred, two); err != nil {
		t.Fatalf("an item not stocked at the location is stocked there, then sent: %v", err)
	}
	if a := f.seen["activate"]; len(a) != 1 || a[0]["item"] != "gid://shopify/InventoryItem/42" || a[0]["loc"] != "gid://shopify/Location/1" || len(f.seen["stock"]) != 3 {
		t.Errorf("only item 42 stocked at Location/1, the group sent twice: activate %v, stock calls %d", a, len(f.seen["stock"]))
	}
	if err := sdk.PushInventory(ctx, cred, two); err != nil || len(f.seen["activate"]) != 1 || len(f.seen["stock"]) != 4 {
		t.Errorf("stocked once, the next send goes straight: %v, activate %d, stock calls %d", err, len(f.seen["activate"]), len(f.seen["stock"]))
	}
	if got := shopifyNotStocked([]shopifyStockError{{Message: "The specified inventory item is not stocked at the location."}}, 3); len(got) != 3 {
		t.Errorf("a refusal naming no quantity stocks every item in the group: %v", got)
	}
	if got := shopifyNotStocked([]shopifyStockError{{Field: []string{"input", "quantities", "0", "quantity"}, Message: "Quantity is too high"}}, 3); len(got) != 0 {
		t.Errorf("any other refusal stocks nothing: %v", got)
	}
	if lv, err := sdk.ReadStockLevels(ctx, cred, []string{"gid://shopify/InventoryItem/41"}); err != nil || len(lv) != 1 || lv[0].Available != 7 {
		t.Errorf("stock levels read back: %v %v", lv, err)
	}

	// 99.6: a part shipment by SKU with tracking; a cancellation; RTO.
	if err := sdk.PushOrderStatus(ctx, cred, ConnectorStatusUpdate{ChannelOrderID: "9001", Status: "Shipped", Carrier: "Delhivery", TrackingNumber: "TRK1",
		Items: []ConnectorStatusLine{{OrderItemID: "KURTA-RED-M", Quantity: 1}}}); err != nil {
		t.Fatal(err)
	}
	ff := f.seen["fulfil"][0]["fulfillment"].(map[string]interface{})
	lines := ff["lineItemsByFulfillmentOrder"].([]interface{})[0].(map[string]interface{})["fulfillmentOrderLineItems"].([]interface{})
	if len(lines) != 1 || lines[0].(map[string]interface{})["quantity"].(float64) != 1 || ff["trackingInfo"].(map[string]interface{})["number"] != "TRK1" {
		t.Errorf("part shipment of one red kurta with tracking: %v", ff)
	}
	if err := sdk.PushOrderStatus(ctx, cred, ConnectorStatusUpdate{ChannelOrderID: "9001", Status: "Cancelled"}); err != nil || f.seen["cancel"][0]["orderId"] != "gid://shopify/Order/9001" {
		t.Errorf("cancellation: %v %v", err, f.seen["cancel"])
	}
	if err := sdk.PushOrderStatus(ctx, cred, ConnectorStatusUpdate{ChannelOrderID: "9001", Status: "RTO"}); err != nil || len(f.seen["tags"]) != 1 {
		t.Errorf("RTO tag: %v", err)
	}

	// 99.2.2: our old subscription replaced, another app's kept.
	topics, err := sdk.RegisterWebhooks(ctx, cred, "https://erp.example/api/v1/integration/shopify/webhook?t=x&c=Shopify")
	if err != nil || len(topics) != len(ShopifyWebhookTopics) || len(f.seen["whdel"]) != 1 || f.seen["whdel"][0]["id"] != "gid://shopify/WebhookSubscription/1" {
		t.Errorf("webhooks: %v %v %v", topics, err, f.seen["whdel"])
	}

	// 99.3.1: a design with two variants, MRP as compare-at, weight.
	pid, links, err := sdk.PublishShopifyProduct(ctx, cred, ShopifyProductInput{Title: "Kurta", Vendor: "Acme", HSN: "6109", OptionOrder: []string{"Colour", "Size"},
		Variants: []ShopifyVariantInput{{SKU: "KURTA-RED-M", Barcode: "890000000001", Price: 999, CompareAt: 1299, WeightGram: 250, Options: map[string]string{"Colour": "Red", "Size": "M"}},
			{SKU: "KURTA-BLUE-M", Price: 999, CompareAt: 999, Options: map[string]string{"Colour": "Blue", "Size": "M"}}}})
	if err != nil || pid != "gid://shopify/Product/300" || len(links) != 2 || links[0].InventoryItemID == "" {
		t.Fatalf("publish: %v %v %v", pid, links, err)
	}
	in := f.seen["productSet"][0]["input"].(map[string]interface{})
	vs := in["variants"].([]interface{})
	if len(in["productOptions"].([]interface{})) != 2 || vs[0].(map[string]interface{})["compareAtPrice"] != "1299.00" || vs[1].(map[string]interface{})["compareAtPrice"] != nil || in["vendor"] != "Acme" {
		t.Errorf("options, compare-at only above the price, the brand: %v", in)
	}
	// 400.4: a mapped location deactivated (9) or gone (5) is dead; an active one is not.
	locs, err := sdk.ListLocations(ctx, cred)
	if err != nil || len(locs) != 2 || locs[1].Active {
		t.Errorf("locations, deactivated ones too: %v %v", locs, err)
	}
	dead := shopifyDeadLocations(map[string]string{"gid://shopify/Location/1": "S1", "gid://shopify/Location/9": "S9", "gid://shopify/Location/5": "S5"}, locs)
	if len(dead) != 2 || dead["gid://shopify/Location/9"] != "Old shop (store S9)" || dead["gid://shopify/Location/5"] != "gid://shopify/Location/5 (store S5)" {
		t.Errorf("dead locations: %v", dead)
	}
	// 400.3: onto the Online Store, never the shop's other channels.
	if err := sdk.ShowOnOnlineStore(ctx, cred, pid); err != nil || len(f.seen["show"]) != 1 || f.seen["show"][0]["id"] != pid ||
		f.seen["show"][0]["input"].([]interface{})[0].(map[string]interface{})["publicationId"] != "gid://shopify/Publication/1" {
		t.Errorf("shown on the Online Store: %v %v", err, f.seen["show"])
	}
	if vl, err := sdk.ListVariants(ctx, cred); err != nil || len(vl) != 1 || vl[0].SKU != "KURTA-RED-M" {
		t.Errorf("variants listed for linking: %v %v", vl, err)
	}
}

// 381.2: a Dev Dashboard app's client ID and secret. The connector asks for
// the 24-hour token, keeps it, asks again near its end or when Shopify
// refuses it, and names what to do when Shopify gives none.
func TestShopifyClientCredentialsLogin(t *testing.T) {
	_, fixed := withFakeShopify(t)
	ctx := context.Background()
	var mu sync.Mutex
	asked, reply := 0, ""
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		asked++
		mu.Unlock()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_id") != "cid" || r.Form.Get("client_secret") != "sec" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
			return
		}
		if reply != "" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(reply))
			return
		}
		_, _ = w.Write([]byte(`{"access_token":"tok","scope":"read_products","expires_in":86399}`))
	}))
	old := shopifyTokenURL
	shopifyTokenURL = func(string) string { return tokens.URL }
	t.Cleanup(func() { shopifyTokenURL = old; tokens.Close() })
	count := func() int { mu.Lock(); defer mu.Unlock(); return asked }

	cred := map[string]string{"shop_domain": "login381.myshopify.com", "client_id": "cid", "client_secret": "sec"}
	forgetShopifyToken(cred)
	sdk := shopifySDKConnector{}
	if err := sdk.ValidateCredentials(cred); err != nil {
		t.Fatalf("a client ID and secret are a login: %v", err)
	}
	if err := sdk.ValidateCredentials(map[string]string{"shop_domain": "x", "client_id": "cid"}); err == nil || !strings.Contains(err.Error(), "both") {
		t.Errorf("a client ID without its secret is named: %v", err)
	}
	if _, err := sdk.CheckShopify(ctx, cred); err != nil {
		t.Fatalf("the token from the client ID and secret works: %v", err)
	}
	if _, err := sdk.CheckShopify(ctx, cred); err != nil || count() != 1 {
		t.Errorf("the kept token is used again, asked %d times: %v", count(), err)
	}

	// Near its end: asked for again.
	key := shopifyTokenKey(cred)
	shopifyTokenMu.Lock()
	shopifyTokenCache[key] = shopifyCachedToken{token: "tok", expires: time.Now().Add(5 * time.Minute)}
	shopifyTokenMu.Unlock()
	if _, err := sdk.CheckShopify(ctx, cred); err != nil || count() != 2 {
		t.Errorf("a token 5 minutes from its end is renewed, asked %d times: %v", count(), err)
	}

	// Refused by Shopify (app reinstalled): forgotten, asked for once more.
	shopifyTokenMu.Lock()
	shopifyTokenCache[key] = shopifyCachedToken{token: "stale", expires: time.Now().Add(20 * time.Hour)}
	shopifyTokenMu.Unlock()
	if _, err := sdk.CheckShopify(ctx, cred); err != nil || count() != 3 {
		t.Errorf("a refused token is replaced, asked %d times: %v", count(), err)
	}

	// The fixed token of an older app still works, and never asks.
	if _, err := sdk.CheckShopify(ctx, fixed); err != nil || count() != 3 {
		t.Errorf("a fixed token works as saved, asked %d times: %v", count(), err)
	}

	// Shopify gives no token: the administrator is told what to do.
	forgetShopifyToken(cred)
	reply = `<html><body>400 - Oauth error app_not_installed: The application is not installed on this shop.</body></html>`
	if _, err := sdk.CheckShopify(ctx, cred); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("app not installed is named: %v", err)
	}
	reply = `{"error":"shop_not_permitted"}`
	if _, err := sdk.CheckShopify(ctx, cred); err == nil || !strings.Contains(err.Error(), "another organisation") {
		t.Errorf("a shop outside the app's organisation is named: %v", err)
	}
	reply = ""
	wrong := map[string]string{"shop_domain": "login381.myshopify.com", "client_id": "cid", "client_secret": "nope"}
	if _, err := sdk.CheckShopify(ctx, wrong); err == nil || !strings.Contains(err.Error(), "client ID or secret") {
		t.Errorf("a wrong secret is named: %v", err)
	}
	forgetShopifyToken(cred)
}

// 381.2: saving a login - the one typed is the one used; the client secret
// signs the webhooks.
func TestMergeShopifyLogin(t *testing.T) {
	f := map[string]string{"shop_domain": "a.myshopify.com", "access_token": "shpat_old", "webhook_secret": "old"}
	if msg := MergeShopifyLogin(f, "", "cid", "sec", "", ""); msg != "" || f["access_token"] != "" || f["client_id"] != "cid" || f["webhook_secret"] != "sec" {
		t.Errorf("a client ID and secret replace a fixed token and sign webhooks: %q %v", msg, f)
	}
	if msg := MergeShopifyLogin(f, "", "", "", "", ""); msg != "" || f["client_secret"] != "sec" {
		t.Errorf("blank boxes keep the saved login: %q %v", msg, f)
	}
	if msg := MergeShopifyLogin(f, "", "", "", "", "hook2"); msg != "" || f["webhook_secret"] != "hook2" || f["client_secret"] != "sec" {
		t.Errorf("a typed webhook secret is kept: %q %v", msg, f)
	}
	if msg := MergeShopifyLogin(f, "", "", "", "shpat_new", ""); msg != "" || f["client_id"] != "" || f["client_secret"] != "" || f["access_token"] != "shpat_new" {
		t.Errorf("a fixed token typed alone replaces the client login: %q %v", msg, f)
	}
	g := map[string]string{"shop_domain": "a.myshopify.com"}
	if msg := MergeShopifyLogin(g, "", "cid", "", "", ""); !strings.Contains(msg, "both") {
		t.Errorf("a client ID without its secret is refused: %q", msg)
	}
	if msg := MergeShopifyLogin(map[string]string{}, "", "", "", "", ""); msg == "" {
		t.Errorf("no login at all is refused")
	}
}
