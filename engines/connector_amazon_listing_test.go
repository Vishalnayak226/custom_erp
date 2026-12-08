package engines

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"wholeops_erp/db"
)

// amazonShirtSchema is a small product type schema in Amazon's shape:
// attributes are arrays of entries; marketplace and language come from
// $defs; an enum may be strict or sit in anyOf beside free text.
const amazonShirtSchema = `{
 "$defs": {
  "marketplace_id": {"type": "string", "anyOf": [{"type": "string"}, {"type": "string", "enum": ["A21TJRUUN4KGV"]}]},
  "language_tag": {"type": "string", "anyOf": [{"type": "string"}, {"type": "string", "enum": ["en_US", "en_IN", "hi_IN"]}]},
  "text": {"type": "object", "properties": {"value": {"type": "string"}, "language_tag": {"$ref": "#/$defs/language_tag"}, "marketplace_id": {"$ref": "#/$defs/marketplace_id"}}},
  "dimension": {"type": "object", "properties": {"value": {"type": "number"}, "unit": {"type": "string", "enum": ["centimeters", "inches"]}}}
 },
 "type": "object",
 "required": ["item_name", "brand"],
 "properties": {
  "item_name": {"type": "array", "items": {"$ref": "#/$defs/text"}},
  "brand": {"type": "array", "items": {"$ref": "#/$defs/text"}},
  "product_description": {"type": "array", "items": {"$ref": "#/$defs/text"}},
  "bullet_point": {"type": "array", "maxItems": 5, "items": {"$ref": "#/$defs/text"}},
  "condition_type": {"type": "array", "items": {"type": "object", "properties": {"value": {"type": "string", "enum": ["new_new", "used_good"], "enumNames": ["New", "Used - Good"]}, "marketplace_id": {"$ref": "#/$defs/marketplace_id"}}}},
  "color": {"type": "array", "items": {"type": "object", "properties": {"value": {"type": "string", "anyOf": [{"type": "string"}, {"type": "string", "enum": ["Navy Blue"]}]}, "language_tag": {"$ref": "#/$defs/language_tag"}, "marketplace_id": {"$ref": "#/$defs/marketplace_id"}}}},
  "number_of_items": {"type": "array", "items": {"type": "object", "properties": {"value": {"type": "integer"}, "marketplace_id": {"$ref": "#/$defs/marketplace_id"}}}},
  "item_weight": {"type": "array", "items": {"type": "object", "properties": {"value": {"type": "number"}, "unit": {"type": "string", "enum": ["grams", "kilograms"], "enumNames": ["Grams", "Kilograms"]}, "marketplace_id": {"$ref": "#/$defs/marketplace_id"}}}},
  "is_fragile": {"type": "array", "items": {"type": "object", "properties": {"value": {"type": "boolean"}, "marketplace_id": {"$ref": "#/$defs/marketplace_id"}}}},
  "item_package_dimensions": {"type": "array", "items": {"type": "object", "properties": {"length": {"$ref": "#/$defs/dimension"}, "marketplace_id": {"$ref": "#/$defs/marketplace_id"}}}}
 }
}`

type fakeAmazonListings struct {
	mu          sync.Mutex
	server      *httptest.Server
	definitions int
	puts        map[string]url.Values // sku -> query of its last PUT
	bodies      map[string][]byte
}

func newFakeAmazonListings(t *testing.T) *fakeAmazonListings {
	f := &fakeAmazonListings{puts: map[string]url.Values{}, bodies: map[string][]byte{}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		token := r.Header.Get("x-amz-access-token")
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/schema/") {
			if token != "" {
				t.Errorf("the schema download must not carry the token")
			}
			_, _ = w.Write([]byte(amazonShirtSchema))
			return
		}
		if token != "token" {
			t.Errorf("%s %s without the token", r.Method, r.URL.Path)
		}
		q := r.URL.Query()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/definitions/2020-09-01/productTypes/SHIRT":
			if q.Get("marketplaceIds") != "A21TJRUUN4KGV" || q.Get("sellerId") != "SELLER" || q.Get("requirements") != "LISTING" {
				t.Errorf("definitions query = %v", q)
			}
			f.definitions++
			_, _ = w.Write([]byte(`{"productType":"SHIRT","schema":{"link":{"resource":"` + f.server.URL + `/schema/SHIRT","verb":"GET"}}}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/definitions/2020-09-01/productTypes/"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[{"code":"NOT_FOUND","message":"Product type not found"}]}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/listings/2021-08-01/items/SELLER/"):
			sku := strings.TrimPrefix(r.URL.Path, "/listings/2021-08-01/items/SELLER/")
			f.puts[sku] = q
			f.bodies[sku] = body
			switch {
			case q.Get("mode") == "VALIDATION_PREVIEW":
				_, _ = w.Write([]byte(`{"sku":"` + sku + `","status":"VALID","issues":[{"code":"90220","message":"'fabric_type' is required but not supplied.","severity":"ERROR","attributeNames":["fabric_type"]}]}`))
			case sku == "SKU-BAD":
				_, _ = w.Write([]byte(`{"sku":"SKU-BAD","status":"INVALID","submissionId":"S-2","issues":[{"code":"90220","message":"'fabric_type' is required but not supplied.","severity":"ERROR","attributeNames":["fabric_type"]}]}`))
			default:
				_, _ = w.Write([]byte(`{"sku":"` + sku + `","status":"ACCEPTED","submissionId":"S-1","issues":[{"code":"99022","message":"Image will follow","severity":"WARNING"}]}`))
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAmazonListings) creds() map[string]string {
	return map[string]string{"base_url": f.server.URL, "seller_id": "SELLER", "marketplace_id": "A21TJRUUN4KGV", "access_token": "token"}
}

// TestAmazonListingBySchema (402.3): the listing is shaped by the product
// type's schema - parts, numbers, yes/no, Amazon's own values, language and
// marketplace - a wrong value stops the send, and Amazon's refusal comes
// back with its code.
func TestAmazonListingBySchema(t *testing.T) {
	fake := newFakeAmazonListings(t)
	creds := fake.creds()
	connector := amazonSPConnector{}
	ctx := context.Background()

	good := ChannelProductPayload{ItemCode: "SKU-OK", Title: "Linen shirt", Description: "Soft linen", ProductType: "shirt", Attributes: map[string]string{
		"brand": "Acme", "bullet_point#1": "Breathable", "bullet_point#3": "Handmade", "color": "Teal",
		"number_of_items": "2", "item_weight": "0.25", "item_weight.unit": "Kilograms", "is_fragile": "no",
		"item_package_dimensions.length.value": "30", "item_package_dimensions.length.unit": "centimeters",
		"made_up": "x",
	}}
	sku, err := connector.PublishProduct(ctx, creds, good)
	if err != nil || sku != "SKU-OK" {
		t.Fatalf("PublishProduct = %q, %v", sku, err)
	}
	if fake.puts["SKU-OK"].Get("mode") != "" {
		t.Fatalf("a publish must not be a preview: %v", fake.puts["SKU-OK"])
	}
	var sent struct {
		ProductType  string                              `json:"productType"`
		Requirements string                              `json:"requirements"`
		Attributes   map[string][]map[string]interface{} `json:"attributes"`
	}
	if err := json.Unmarshal(fake.bodies["SKU-OK"], &sent); err != nil {
		t.Fatal(err)
	}
	if sent.ProductType != "SHIRT" || sent.Requirements != "LISTING" {
		t.Fatalf("sent %s / %s", sent.ProductType, sent.Requirements)
	}
	mp := "A21TJRUUN4KGV"
	want := map[string][]map[string]interface{}{
		"item_name":               {{"value": "Linen shirt", "language_tag": "en_IN", "marketplace_id": mp}},
		"product_description":     {{"value": "Soft linen", "language_tag": "en_IN", "marketplace_id": mp}},
		"brand":                   {{"value": "Acme", "language_tag": "en_IN", "marketplace_id": mp}},
		"bullet_point":            {{"value": "Breathable", "language_tag": "en_IN", "marketplace_id": mp}, {"value": "Handmade", "language_tag": "en_IN", "marketplace_id": mp}},
		"color":                   {{"value": "Teal", "language_tag": "en_IN", "marketplace_id": mp}},
		"condition_type":          {{"value": "new_new", "marketplace_id": mp}},
		"number_of_items":         {{"value": float64(2), "marketplace_id": mp}},
		"item_weight":             {{"value": 0.25, "unit": "kilograms", "marketplace_id": mp}},
		"is_fragile":              {{"value": false, "marketplace_id": mp}},
		"item_package_dimensions": {{"length": map[string]interface{}{"value": float64(30), "unit": "centimeters"}, "marketplace_id": mp}},
	}
	if !reflect.DeepEqual(sent.Attributes, want) {
		got, _ := json.Marshal(sent.Attributes)
		t.Fatalf("attributes sent:\n%s", got)
	}

	// The check asks Amazon without listing; the ERP's own warning and
	// Amazon's error both come back, and an error makes it Invalid.
	check, err := connector.CheckListing(ctx, creds, good)
	if err != nil {
		t.Fatal(err)
	}
	if q := fake.puts["SKU-OK"]; q.Get("mode") != "VALIDATION_PREVIEW" || q.Get("includedData") != "issues" {
		t.Fatalf("check query = %v", q)
	}
	if check.ProductType != "SHIRT" || check.Status != "INVALID" || len(check.Issues) != 2 {
		t.Fatalf("check = %+v", check)
	}
	if i := check.Issues[0]; i.Severity != "WARNING" || i.Code != "ERP" || !strings.Contains(i.Message, "made_up is not an attribute of product type SHIRT") {
		t.Fatalf("local issue = %+v", i)
	}
	if i := check.Issues[1]; i.Severity != "ERROR" || i.Code != "90220" || !reflect.DeepEqual(i.Attributes, []string{"fabric_type"}) {
		t.Fatalf("Amazon issue = %+v", i)
	}
	if fake.definitions != 1 {
		t.Fatalf("the schema is fetched once a day, fetched %d times", fake.definitions)
	}

	// A value of the wrong kind stops the send before anything leaves.
	wrong := ChannelProductPayload{ItemCode: "SKU-X", ProductType: "SHIRT", Attributes: map[string]string{"number_of_items": "two", "condition_type": "Brand new", "item_weight.unit": "grams"}}
	if _, err := connector.PublishProduct(ctx, creds, wrong); err == nil ||
		!strings.Contains(err.Error(), `number_of_items: "two" is not a whole number`) ||
		!strings.Contains(err.Error(), `condition_type: "Brand new" is not one of Amazon's values (new_new, used_good)`) {
		t.Fatalf("wrong values = %v", err)
	}
	if _, sentWrong := fake.bodies["SKU-X"]; sentWrong {
		t.Fatalf("a listing with a wrong value must not be sent")
	}

	// Amazon's own refusal fails the publish with its code.
	bad := ChannelProductPayload{ItemCode: "SKU-BAD", Title: "Shirt", ProductType: "SHIRT", Attributes: map[string]string{"brand": "Acme"}}
	if _, err := connector.PublishProduct(ctx, creds, bad); err == nil || err.Error() != "Amazon refused listing SKU-BAD (SHIRT): 90220 'fabric_type' is required but not supplied." {
		t.Fatalf("refused = %v", err)
	}

	// A product type Amazon does not have says so.
	if _, err := connector.PublishProduct(ctx, creds, ChannelProductPayload{ItemCode: "SKU-N", ProductType: "NOPE"}); err == nil || !strings.Contains(err.Error(), "Amazon product type NOPE") {
		t.Fatalf("unknown product type = %v", err)
	}
	if got := amazonProductType(map[string]string{"product_type": "pants"}, ChannelProductPayload{}); got != "PANTS" {
		t.Fatalf("credential product type = %q", got)
	}
	if got := amazonProductType(map[string]string{}, ChannelProductPayload{}); got != "PRODUCT" {
		t.Fatalf("default product type = %q", got)
	}
}

// TestChannelListingCheckByCategory (402.3): the product type comes from the
// category mapping, the preview diff shows it, and the check runs only on
// a channel whose marketplace can check listings.
func TestChannelListingCheckByCategory(t *testing.T) {
	t.Setenv("ERP_ENABLE_EXTERNAL_SIDE_EFFECTS", "1")
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	t.Cleanup(func() { dropLifecycleTenant(tenantID, schema) })
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	insert := func(id, doctype string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	if err := SetSetting(tenantID, SettingRequireRehearsal, "false", "system"); err != nil { // 162.19, not under test
		t.Fatal(err)
	}
	fake := newFakeAmazonListings(t)
	insert("LCK-AMZ", "Channel", map[string]interface{}{"code": "LCK-AMZ", "platform": "Amazon"})
	insert("LCK-AMZ2", "Channel", map[string]interface{}{"code": "LCK-AMZ2", "platform": "Amazon"})
	insert("LCK-WEB", "Channel", map[string]interface{}{"code": "LCK-WEB", "platform": ""})
	insert("SH-1", "Item", map[string]interface{}{"code": "SH-1", "name": "Linen shirt", "category": "Shirts", "brand_name": "Acme"})
	insert("LCK-CCM", "ChannelCategoryMap", map[string]interface{}{"code": "LCK-CCM", "channel": "LCK-AMZ", "erp_category": "Shirts", "channel_category": "Apparel > Shirts", "product_type": "SHIRT"})
	insert("LCK-CFM", "ChannelFieldMap", map[string]interface{}{"channel": "LCK-AMZ", "source_field": "brand_name", "target_field": "brand"})
	if err := SaveChannelCredential(tenantID, "LCK-AMZ", fake.creds()); err != nil {
		t.Fatal(err)
	}

	payload, err := BuildChannelPayload(tenantID, "SH-1", "LCK-AMZ")
	if err != nil || payload.ProductType != "SHIRT" || payload.Attributes["brand"] != "Acme" {
		t.Fatalf("payload = %+v, %v", payload, err)
	}
	preview, err := PreviewChannelDiff(tenantID, "SH-1", "LCK-AMZ")
	if err != nil {
		t.Fatal(err)
	}
	shown := false
	for _, f := range preview.Fields {
		shown = shown || (f.Field == "product_type" && f.New == "SHIRT" && f.Changed)
	}
	if !shown {
		t.Fatalf("the preview must show the product type: %+v", preview.Fields)
	}

	check, reason := CheckChannelListing(tenantID, "SH-1", "LCK-AMZ")
	if reason != "" || check == nil || check.ProductType != "SHIRT" || check.Status != "INVALID" {
		t.Fatalf("check = %+v, %q", check, reason)
	}
	var sent struct {
		Attributes map[string][]map[string]interface{} `json:"attributes"`
	}
	_ = json.Unmarshal(fake.bodies["SH-1"], &sent)
	if v := sent.Attributes["brand"]; len(v) != 1 || v[0]["value"] != "Acme" {
		t.Fatalf("checked attributes = %v", sent.Attributes)
	}
	if check, reason := CheckChannelListing(tenantID, "SH-1", "LCK-AMZ2"); check != nil || !strings.Contains(reason, "no credentials configured") {
		t.Fatalf("no credential = %+v, %q", check, reason)
	}
	if check, reason := CheckChannelListing(tenantID, "SH-1", "LCK-WEB"); check != nil || reason != "" {
		t.Fatalf("a channel that cannot check = %+v, %q", check, reason)
	}
}
