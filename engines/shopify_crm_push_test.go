package engines

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// crmShop is a Shopify that keeps customers' tags, segments and discount
// codes, for 412.1.
type crmShop struct {
	mu        sync.Mutex
	customers map[string]string          // email or phone -> gid
	tags      map[string]map[string]bool // gid -> tags
	segments  map[string][2]string       // gid -> name, query
	discounts map[string]map[string]interface{}
	active    map[string]bool
	calls     []string
	seq       int
}

func (s *crmShop) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string                 `json:"query"`
			Variables map[string]interface{} `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		s.mu.Lock()
		defer s.mu.Unlock()
		v := req.Variables
		str := func(k string) string { x, _ := v[k].(string); return x }
		ok := map[string]interface{}{"userErrors": []interface{}{}}
		var data map[string]interface{}
		q := req.Query
		switch {
		case strings.Contains(q, "query find"):
			key := strings.Trim(strings.TrimPrefix(strings.TrimPrefix(str("q"), "email:"), "phone:"), `"`)
			edges := []interface{}{}
			if gid := s.customers[key]; gid != "" {
				edges = append(edges, map[string]interface{}{"node": map[string]string{"id": gid}})
			}
			data = map[string]interface{}{"customers": map[string]interface{}{"edges": edges}}
		case strings.Contains(q, "query tagged"):
			tag := strings.Trim(strings.TrimPrefix(str("q"), "tag:"), "'")
			edges := []interface{}{}
			for gid, tags := range s.tags {
				if tags[tag] {
					edges = append(edges, map[string]interface{}{"node": map[string]string{"id": gid}})
				}
			}
			data = map[string]interface{}{"customers": map[string]interface{}{"edges": edges, "pageInfo": map[string]interface{}{"hasNextPage": false}}}
		case strings.Contains(q, "tagsAdd"), strings.Contains(q, "tagsRemove"):
			gid := str("id")
			if s.tags[gid] == nil {
				s.tags[gid] = map[string]bool{}
			}
			for _, tg := range v["tags"].([]interface{}) {
				s.tags[gid][tg.(string)] = strings.Contains(q, "tagsAdd")
				if !strings.Contains(q, "tagsAdd") {
					delete(s.tags[gid], tg.(string))
				}
			}
			field := "tagsAdd"
			if strings.Contains(q, "tagsRemove") {
				field = "tagsRemove"
			}
			data = map[string]interface{}{field: ok}
		case strings.Contains(q, "segmentCreate"):
			s.seq++
			id := "gid://shopify/Segment/" + string(rune('0'+s.seq))
			s.segments[id] = [2]string{str("name"), str("query")}
			data = map[string]interface{}{"segmentCreate": map[string]interface{}{"segment": map[string]string{"id": id}, "userErrors": []interface{}{}}}
		case strings.Contains(q, "segmentUpdate"):
			s.segments[str("id")] = [2]string{str("name"), str("query")}
			data = map[string]interface{}{"segmentUpdate": map[string]interface{}{"segment": map[string]string{"id": str("id")}, "userErrors": []interface{}{}}}
		case strings.Contains(q, "segmentDelete"):
			delete(s.segments, str("id"))
			data = map[string]interface{}{"segmentDelete": ok}
		case strings.Contains(q, "discountCodeBasicCreate"), strings.Contains(q, "discountCodeBasicUpdate"):
			d, _ := v["d"].(map[string]interface{})
			id, field := str("id"), "discountCodeBasicUpdate"
			if id == "" {
				s.seq++
				id, field = "gid://shopify/DiscountCodeNode/"+d["code"].(string), "discountCodeBasicCreate"
				s.active[id] = true
			}
			s.discounts[id] = d
			data = map[string]interface{}{field: map[string]interface{}{"codeDiscountNode": map[string]string{"id": id}, "userErrors": []interface{}{}}}
		case strings.Contains(q, "discountCodeDeactivate"), strings.Contains(q, "discountCodeActivate"):
			on := strings.Contains(q, "discountCodeActivate")
			s.active[str("id")] = on
			field := "discountCodeDeactivate"
			if on {
				field = "discountCodeActivate"
			}
			data = map[string]interface{}{field: map[string]interface{}{"codeDiscountNode": map[string]string{"id": str("id")}, "userErrors": []interface{}{}}}
		default:
			t.Errorf("unexpected Shopify call: %s", q)
		}
		name := strings.Fields(q)
		if len(name) > 1 {
			s.calls = append(s.calls, name[1])
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": data})
	}
}

// TestShopifyCRMPush is 412.1: a ticked segment becomes a customer tag on
// each member Shopify knows (found by email or phone, the id then kept) plus
// a Shopify segment on the tag; a member who left loses the tag; an unticked
// segment loses its tags and its Shopify segment. A coupon becomes a discount
// code with the same value, dates, minimum bill and use limit; one Shopify
// cannot hold is not sent and says why; one used up at the till is switched
// off; an unchanged one is not sent again.
func TestShopifyCRMPush(t *testing.T) {
	e := newCRMTestEnv(t)
	withShopifyModules(t, shopifyCRM)
	shop := &crmShop{customers: map[string]string{}, tags: map[string]map[string]bool{}, segments: map[string][2]string{},
		discounts: map[string]map[string]interface{}{}, active: map[string]bool{}}
	server := httptest.NewServer(shop.handler(t))
	old := shopifyGraphQLURL
	shopifyGraphQLURL = func(string) string { return server.URL }
	t.Cleanup(func() { shopifyGraphQLURL = old; server.Close() })
	ctx := context.Background()

	const ch = "SHOP-CRM"
	e.exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by) VALUES ($1, 'Channel', $2, 'Active', 'test')`, ch,
		crmJSON(map[string]interface{}{"code": ch, "name": "Web shop", "platform": "Shopify"}))
	e.set(SettingRequireRehearsal, "false") // 162.19, not under test
	if err := SaveChannelCredential(e.tenantID, ch, map[string]string{"shop_domain": "demo.myshopify.com", "access_token": "tok"}); err != nil {
		t.Fatal(err)
	}
	byEmail, _ := e.customer("Asha Rao", map[string]interface{}{"tags": "vip4121"})
	byPhone, phone := e.customer("Bala Iyer", map[string]interface{}{"tags": "vip4121", "email": ""})
	notThere, _ := e.customer("Chitra N", map[string]interface{}{"tags": "vip4121"})
	e.customer("Dev K", nil) // not in the segment
	emailOf := e.str(`SELECT data->>'email' FROM {s}.documents WHERE id = $1`, byEmail)
	shop.customers[emailOf] = "gid://shopify/Customer/1"
	shop.customers[e.e164(phone)] = "gid://shopify/Customer/2"
	shop.tags["gid://shopify/Customer/9"] = map[string]bool{} // tagged earlier, since left
	seg, err := SaveCRMSegment(e.tenantID, "", "VIP 4121", "", CRMSegmentGroup{Op: "and", Rules: []CRMSegmentRule{{Field: "tags", Value: "vip4121"}}}, "test")
	if err != nil {
		t.Fatal(err)
	}
	tag := shopifySegmentTag(seg.ID)
	shop.tags["gid://shopify/Customer/9"][tag] = true

	if err := SaveShopifyCRMSettings(e.tenantID, ch, true, []string{seg.ID}, "test"); err != nil {
		t.Fatal(err)
	}
	res, err := PushShopifySegments(ctx, e.tenantID, ch)
	if err != nil || len(res.Errors) > 0 {
		t.Fatalf("segments: %+v %v", res, err)
	}
	if res.Tagged != 2 || res.Untagged != 1 || res.NotOnShopify != 1 {
		t.Fatalf("two members tagged, the one who left untagged, one not on Shopify: %+v", res)
	}
	if !shop.tags["gid://shopify/Customer/1"][tag] || !shop.tags["gid://shopify/Customer/2"][tag] || shop.tags["gid://shopify/Customer/9"][tag] {
		t.Fatalf("tags on Shopify: %v", shop.tags)
	}
	if len(shop.segments) != 1 {
		t.Fatalf("one Shopify segment: %v", shop.segments)
	}
	for _, sg := range shop.segments {
		if sg[0] != "VIP 4121" || sg[1] != "customer_tags CONTAINS '"+tag+"'" {
			t.Fatalf("the Shopify segment is named as in the ERP and is a query on the tag: %v", sg)
		}
	}
	if got := e.str(`SELECT COALESCE(data->>'shopify_customer_id', '') FROM {s}.documents WHERE id = $1`, byPhone); got != "gid://shopify/Customer/2" {
		t.Fatalf("a member found by phone keeps the Shopify id: %q", got)
	}
	if got := e.str(`SELECT COALESCE(data->>'shopify_looked_up_at', '') FROM {s}.documents WHERE id = $1`, notThere); got == "" {
		t.Fatal("a member Shopify does not know is marked, so it is not searched every day")
	}

	// Sent again: nothing changes, and the kept ids need no search.
	shop.calls = nil
	if res, err = PushShopifySegments(ctx, e.tenantID, ch); err != nil || res.Tagged != 0 || res.Untagged != 0 {
		t.Fatalf("a second send changes nothing: %+v %v", res, err)
	}
	for _, c := range shop.calls {
		if strings.HasPrefix(c, "find") {
			t.Fatalf("a known member is searched again: %v", shop.calls)
		}
	}

	// Unticked: the tags and the Shopify segment go.
	if err := SaveShopifyCRMSettings(e.tenantID, ch, true, nil, "test"); err != nil {
		t.Fatal(err)
	}
	if res, err = PushShopifySegments(ctx, e.tenantID, ch); err != nil || res.Removed != 1 || res.Untagged != 2 || len(shop.segments) != 0 {
		t.Fatalf("an unticked segment is taken off Shopify: %+v %v segments=%v", res, err, shop.segments)
	}

	// Coupons.
	voucher := func(id string, data map[string]interface{}) {
		data["code"] = id
		e.exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by) VALUES ($1, 'Voucher', $2, 'Active', 'test')`, id, crmJSON(data))
	}
	voucher("WEB10", map[string]interface{}{"discount_type": "Percentage", "discount_value": 10, "valid_from": "2026-01-01", "expiry_date": "2099-12-31", "max_uses": 5, "min_bill": 999, "uses_per_customer": 1, "status": "Active"})
	voucher("FLAT200", map[string]interface{}{"discount_type": "Flat", "discount_value": 200, "expiry_date": "2099-12-31", "max_uses": 1, "status": "Active", "channel": "Any"})
	voucher("CAP20", map[string]interface{}{"discount_type": "Percentage", "discount_value": 20, "max_discount": 500, "expiry_date": "2099-12-31", "status": "Active"})
	voucher("TILL5", map[string]interface{}{"discount_type": "Flat", "discount_value": 5, "expiry_date": "2099-12-31", "status": "Active", "channel": "POS"})
	codes, err := PushShopifyCodes(ctx, e.tenantID, ch, false)
	if err != nil || codes.Sent != 2 || codes.NotSent != 1 || codes.Failed != 0 {
		t.Fatalf("WEB10 and FLAT200 sent, CAP20 not, TILL5 never looked at: %+v %v", codes, err)
	}
	if len(codes.Why) != 1 || !strings.HasPrefix(codes.Why[0], "CAP20: ") {
		t.Fatalf("the coupon not sent says why: %v", codes.Why)
	}
	web := shop.discounts["gid://shopify/DiscountCodeNode/WEB10"]
	value := web["customerGets"].(map[string]interface{})["value"].(map[string]interface{})
	if value["percentage"] != 0.1 || web["usageLimit"] != float64(5) || web["appliesOncePerCustomer"] != true ||
		web["minimumRequirement"].(map[string]interface{})["subtotal"].(map[string]interface{})["greaterThanOrEqualToSubtotal"] != "999.00" ||
		!strings.HasPrefix(web["startsAt"].(string), "2026-01-01T00:00:00") || !strings.HasPrefix(web["endsAt"].(string), "2099-12-31T23:59:59") {
		t.Fatalf("WEB10 as Shopify has it: %v", web)
	}
	flat := shop.discounts["gid://shopify/DiscountCodeNode/FLAT200"]
	if amt := flat["customerGets"].(map[string]interface{})["value"].(map[string]interface{})["discountAmount"].(map[string]interface{}); amt["amount"] != "200.00" {
		t.Fatalf("FLAT200 is Rs 200 off: %v", flat)
	}

	// Unchanged: nothing goes. Used up at the till: switched off.
	if codes, err = PushShopifyCodes(ctx, e.tenantID, ch, false); err != nil || codes.Sent+codes.Off+codes.NotSent != 0 {
		t.Fatalf("unchanged coupons are not sent again: %+v %v", codes, err)
	}
	if _, err := RedeemVoucher(e.tenantID, "FLAT200", "", "BILL-4121", 1000); err != nil {
		t.Fatalf("redeem at the till: %v", err)
	}
	if codes, err = PushShopifyCodes(ctx, e.tenantID, ch, false); err != nil || codes.Off != 1 || shop.active["gid://shopify/DiscountCodeNode/FLAT200"] {
		t.Fatalf("a coupon used up at the till is switched off on Shopify: %+v %v", codes, err)
	}
}
