package engines

import (
	"encoding/json"
	"strings"
	"testing"
)

// 486.3: a web order keeps where its buyer came from, read alike from the
// 15-minute pull (GraphQL) and the order webhook (REST).
func TestShopifyOrderVisit(t *testing.T) {
	// The pull: the last visit is the one; its own UTM tags win over the
	// landing page's, which still gives the fbclid.
	var g shopifyGQLOrder
	if err := json.Unmarshal([]byte(`{"id":"gid://shopify/Order/1","legacyResourceId":"1","sourceName":"web",
		"customerJourneySummary":{"firstVisit":{"landingPage":"https://shop.in/?utm_source=google","referrerUrl":"https://google.com/"},
		"lastVisit":{"landingPage":"https://shop.in/products/kurta?utm_source=fb&fbclid=IwAR9","referrerUrl":"https://l.facebook.com/",
		"utmParameters":{"source":"facebook","medium":"paid","campaign":"Diwali Sale","content":"reel-2","term":""}}}}`), &g); err != nil {
		t.Fatal(err)
	}
	v := g.order().Visit
	if v.SourceName != "web" || v.UTMSource != "facebook" || v.UTMMedium != "paid" || v.UTMCampaign != "Diwali Sale" || v.UTMContent != "reel-2" ||
		v.FBClid != "IwAR9" || v.ReferringSite != "https://l.facebook.com/" || !strings.Contains(v.LandingPage, "/products/kurta") {
		t.Errorf("the pull's visit: %+v", v)
	}
	// Only one visit: the first is the one, and its tags come from its landing page.
	g = shopifyGQLOrder{}
	if err := json.Unmarshal([]byte(`{"id":"gid://shopify/Order/2","customerJourneySummary":{"firstVisit":{"landingPage":"https://shop.in/?utm_source=ig&utm_campaign=New%20Drop",
		"referrerUrl":null,"utmParameters":null},"lastVisit":null}}`), &g); err != nil {
		t.Fatal(err)
	}
	if v := g.order().Visit; v.UTMSource != "ig" || v.UTMCampaign != "New Drop" || v.ReferringSite != "" {
		t.Errorf("one visit: %+v", v)
	}
	// No journey (the buyer did not let the shop track the visit): nothing is kept.
	g = shopifyGQLOrder{}
	if err := json.Unmarshal([]byte(`{"id":"gid://shopify/Order/3","customerJourneySummary":null}`), &g); err != nil {
		t.Fatal(err)
	}
	if d := g.order().Visit.data(); len(d) != 0 {
		t.Errorf("no journey keeps nothing: %v", d)
	}

	// The webhook: landing_site is a path, and its query gives the tags.
	w, err := ParseShopifyOrderWebhook([]byte(`{"id":9003,"source_name":"web","referring_site":"https://l.facebook.com/",
		"landing_site":"/collections/kurtas?utm_source=facebook&utm_medium=paid&utm_campaign=Diwali+Sale&utm_content=reel-2&utm_term=red&fbclid=IwAR1"}`))
	if err != nil {
		t.Fatal(err)
	}
	d := w.Visit.data()
	if d["utm_source"] != "facebook" || d["utm_medium"] != "paid" || d["utm_campaign"] != "Diwali Sale" || d["utm_content"] != "reel-2" || d["utm_term"] != "red" ||
		d["fbclid"] != "IwAR1" || d["referring_site"] != "https://l.facebook.com/" || d["channel_source_name"] != "web" || d["landing_site"] == nil {
		t.Errorf("the webhook's visit: %v", d)
	}
	// A landing address that does not parse gives no tags; a long one is clipped.
	bad := ShopifyVisit{LandingPage: "/%zz?utm_source=x"}
	bad.fillFromLanding()
	if bad.UTMSource != "" {
		t.Errorf("a landing address that does not parse gives no tags: %+v", bad)
	}
	long := ShopifyVisit{LandingPage: "/?q=" + strings.Repeat("a", 900)}
	if n := len([]rune(long.data()["landing_site"].(string))); n != 500 {
		t.Errorf("a long landing page is clipped to 500: %d", n)
	}

	// The pull's query asks for both, and its braces still balance.
	if !strings.Contains(shopifyOrdersQuery, " sourceName") || !strings.Contains(shopifyOrdersQuery, "customerJourneySummary { firstVisit { landingPage") ||
		strings.Count(shopifyOrdersQuery, "{") != strings.Count(shopifyOrdersQuery, "}") {
		t.Errorf("the orders query: %s", shopifyOrdersQuery)
	}
}
