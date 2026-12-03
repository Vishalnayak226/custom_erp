package engines

import (
	"reflect"
	"strings"
	"testing"
)

// 386.1/386.2: which module does each Shopify part, and which app's login
// each part uses. Pure logic; no database.

// withShopifyModules makes the client hold exactly these modules for one test.
func withShopifyModules(t *testing.T, held ...string) {
	t.Helper()
	old := shopifyModuleOn
	shopifyModuleOn = func(_, module string) bool {
		for _, m := range held {
			if m == module {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { shopifyModuleOn = old })
}

func TestShopifyOwnerFollowsTheModulesHeld(t *testing.T) {
	cases := []struct {
		work string
		on   []string
		want string
	}{
		{"publish", []string{shopifyOMS}, ""}, // publishing is PIM's alone
		{"publish", []string{shopifyPIM, shopifyOMS}, shopifyPIM},
		{"link", []string{shopifyOMS}, shopifyOMS},             // OMS alone still links by SKU
		{"link", []string{shopifyPIM, shopifyOMS}, shopifyPIM}, // the owner first
		{"stock", []string{shopifyPIM}, shopifyPIM},
		{"stock", []string{shopifyPIM, shopifyOMS}, shopifyOMS},
		{"orders", []string{shopifyPIM, shopifyCRM}, ""},
		{"carts", []string{shopifyCRM}, shopifyCRM},
		{"carts", []string{shopifyPIM, shopifyOMS}, ""},
	}
	for _, c := range cases {
		if got := shopifyOwner(c.work, c.on); got != c.want {
			t.Errorf("shopifyOwner(%q, %v) = %q, want %q", c.work, c.on, got, c.want)
		}
	}
}

func TestShopifyWorkModuleRefusesAPartNoHeldModuleDoes(t *testing.T) {
	withShopifyModules(t, shopifyCRM)
	if _, err := shopifyWorkModule("t1", "publish"); err == nil || !strings.Contains(err.Error(), "PIM module") {
		t.Fatalf("publish without PIM: err = %v, want one naming the PIM module", err)
	}
	if _, err := shopifyWorkModule("t1", "stock"); err == nil || !strings.Contains(err.Error(), "OMS or PIM") {
		t.Fatalf("stock without OMS or PIM: err = %v, want one naming both", err)
	}
	if m, err := shopifyWorkModule("t1", "carts"); err != nil || m != shopifyCRM {
		t.Fatalf("carts with CRM: %q, %v", m, err)
	}
	if !shopifyDoes("t1", "carts") || shopifyDoes("t1", "orders") {
		t.Fatal("shopifyDoes: CRM does carts and not orders")
	}
	if got := ShopifyModulesOn("t1"); !reflect.DeepEqual(got, []string{"crm"}) {
		t.Fatalf("ShopifyModulesOn = %v, want [crm]", got)
	}
}

func TestShopifyLoginUsesAModulesOwnAppElseTheMain(t *testing.T) {
	cred := map[string]string{
		"shop_domain": "x.myshopify.com", "client_id": "main", "client_secret": "s-main", "webhook_secret": "s-main",
		"oms.client_id": "oms-app", "oms.client_secret": "s-oms", "oms.webhook_secret": "s-oms",
	}
	if got := shopifyLogin(cred, shopifyOMS); got["client_id"] != "oms-app" || got["client_secret"] != "s-oms" || got["shop_domain"] != "x.myshopify.com" {
		t.Fatalf("OMS login = %v, want the OMS app on the same shop", got)
	}
	if got := shopifyLogin(cred, shopifyPIM); got["client_id"] != "main" {
		t.Fatalf("PIM login = %v, want the main one", got)
	}
	if got := shopifyLoginForWork(cred, "orders"); got["client_id"] != "oms-app" {
		t.Fatalf("orders login = %v, want the OMS app", got)
	}
	if got := shopifyLoginForWork(cred, "publish"); got["client_id"] != "main" {
		t.Fatalf("publish login = %v, want the main one", got)
	}
	// stock's owner is OMS, so its own app wins even though PIM may do it too.
	if got := shopifyLoginForWork(cred, "stock"); got["client_id"] != "oms-app" {
		t.Fatalf("stock login = %v, want the OMS app", got)
	}
}

func TestShopifyLoginGroupsSplitThePartsByApp(t *testing.T) {
	cred := map[string]string{
		"client_id": "main", "client_secret": "s-main",
		"oms.client_id": "oms-app", "oms.client_secret": "s-oms",
	}
	groups := shopifyLoginGroups(cred, []string{shopifyPIM, shopifyOMS, shopifyCRM})
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2 (main app, OMS app)", len(groups))
	}
	main, oms := groups[0], groups[1]
	if main.module != "" || !reflect.DeepEqual(main.moduleNames(), []string{"pim", "crm"}) || !reflect.DeepEqual(main.works, []string{"publish", "link", "prices", "carts", "segments", "codes"}) {
		t.Fatalf("main group = %q %v %v", main.module, main.moduleNames(), main.works)
	}
	if oms.module != shopifyOMS || oms.login["client_id"] != "oms-app" || !reflect.DeepEqual(oms.works, []string{"stock", "orders", "payouts"}) {
		t.Fatalf("OMS group = %q %v %v", oms.module, oms.login["client_id"], oms.works)
	}
	topics := strings.Join(shopifyGroupTopics(oms), ",")
	if !strings.Contains(topics, "ORDERS_CREATE") || !strings.Contains(topics, "APP_UNINSTALLED") || strings.Contains(topics, "CHECKOUTS") {
		t.Fatalf("OMS app topics = %s", topics)
	}
	if topics := strings.Join(shopifyGroupTopics(main), ","); !strings.Contains(topics, "CHECKOUTS_CREATE") || strings.Contains(topics, "ORDERS_") {
		t.Fatalf("main app topics = %s, want CRM's carts and no orders", topics)
	}

	// The main app's client ID typed again under a module is still one app.
	cred["oms.client_id"] = "main"
	if groups := shopifyLoginGroups(cred, []string{shopifyPIM, shopifyOMS}); len(groups) != 1 || groups[0].module != "" {
		t.Fatalf("same client ID: %d groups, want 1 main group", len(groups))
	}
	if logins := shopifyAllLogins(cred); len(logins) != 1 {
		t.Fatalf("same client ID: %d logins for clean-up, want 1", len(logins))
	}
}

func TestShopifyAllLoginsListsEveryAppOnce(t *testing.T) {
	cred := map[string]string{
		"pim.client_id": "pim-app", "pim.client_secret": "s-pim",
		"crm.client_id": "crm-app", "crm.client_secret": "s-crm",
	}
	logins := shopifyAllLogins(cred) // no main login saved
	if len(logins) != 2 || logins[0]["client_id"] != "pim-app" || logins[1]["client_id"] != "crm-app" {
		t.Fatalf("logins = %v, want the PIM and CRM apps", logins)
	}
}

func TestMergeShopifyLoginsNeedsALoginForEveryModuleHeld(t *testing.T) {
	withShopifyModules(t, shopifyPIM, shopifyOMS)

	// Nothing typed: the main login is asked for.
	fields := map[string]string{"shop_domain": "x.myshopify.com"}
	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{}, nil); !strings.Contains(msg, "client ID and client secret") {
		t.Fatalf("empty: %q", msg)
	}
	// Only OMS has its own app: PIM still has none.
	fields = map[string]string{}
	own := map[string]ShopifyLoginForm{"oms": {ClientID: "oms-app", ClientSecret: "s-oms"}}
	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{}, own); !strings.Contains(msg, "one app for each module") {
		t.Fatalf("OMS only: %q", msg)
	}
	// Both modules with their own app: no main login needed.
	own["pim"] = ShopifyLoginForm{ClientID: "pim-app", ClientSecret: "s-pim"}
	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{}, own); msg != "" {
		t.Fatalf("both own apps: %q", msg)
	}
	if fields["oms.webhook_secret"] != "s-oms" || fields["pim.webhook_secret"] != "s-pim" {
		t.Fatalf("each app's webhook secret is its client secret: %v", fields)
	}
	if apps := shopifyApps(fields); !apps["oms"].ClientSecret || apps["oms"].ClientID != "oms-app" || len(apps) != 2 {
		t.Fatalf("shopifyApps = %v", apps)
	}

	// A new OMS secret keeps the old one for the week of overlap.
	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{}, map[string]ShopifyLoginForm{"oms": {ClientSecret: "s-oms-2"}}); msg != "" {
		t.Fatalf("rotate: %q", msg)
	}
	if fields["oms.webhook_secret"] != "s-oms-2" || fields["oms.webhook_secret_previous"] != "s-oms" || fields["oms.webhook_secret_rotated_at"] == "" {
		t.Fatalf("rotate kept: %v", fields)
	}

	// Removing PIM's app leaves PIM without a login, unless a main one is saved.
	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{}, map[string]ShopifyLoginForm{"pim": {Remove: true}}); !strings.Contains(msg, "one app for each module") {
		t.Fatalf("remove without main: %q", msg)
	}
	for k := range fields {
		if strings.HasPrefix(k, "pim.") {
			t.Fatalf("remove left %s", k)
		}
	}
	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{ClientID: "main", ClientSecret: "s-main"}, nil); msg != "" {
		t.Fatalf("main login saved: %q", msg)
	}
	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{}, map[string]ShopifyLoginForm{"oms": {Remove: true}}); msg != "" {
		t.Fatalf("OMS removed, main saved: %q", msg)
	}
	for k := range fields {
		if strings.HasPrefix(k, "oms.") {
			t.Fatalf("remove left %s", k)
		}
	}

	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{}, map[string]ShopifyLoginForm{"wms": {ClientID: "a", ClientSecret: "b"}}); msg != "unknown module wms" {
		t.Fatalf("unknown module: %q", msg)
	}
	if msg := MergeShopifyLogins("t1", fields, ShopifyLoginForm{}, map[string]ShopifyLoginForm{"crm": {ClientID: "crm-app"}}); !strings.Contains(msg, "CRM app: both") {
		t.Fatalf("half a login: %q", msg)
	}
}

func TestShopifyMissingScopesPerPart(t *testing.T) {
	granted := []string{"write_products", "read_inventory", "write_orders", "read_customers", "write_fulfillments"}
	if got := shopifyMissingScopes(granted, []string{"orders"}); len(got) != 0 {
		t.Fatalf("orders: missing %v (write_orders implies read_orders; write_fulfillments stands for the fulfil scope)", got)
	}
	if got := shopifyMissingScopes(granted, []string{"publish", "stock"}); !reflect.DeepEqual(got, []string{"write_inventory", "read_locations", "write_publications"}) {
		t.Fatalf("publish+stock: missing %v", got)
	}
	if got := shopifyMissingScopes(nil, []string{"carts"}); !reflect.DeepEqual(got, []string{"read_orders"}) {
		t.Fatalf("carts: missing %v", got)
	}
	// 412.1: CRM's segments and coupon codes need customers and discounts.
	if got := shopifyMissingScopes(granted, []string{"segments", "codes"}); !reflect.DeepEqual(got, []string{"write_customers", "read_discounts", "write_discounts"}) {
		t.Fatalf("segments+codes: missing %v", got)
	}
}

func TestShopifyTopicWork(t *testing.T) {
	for topic, want := range map[string]string{
		"orders/create": "orders", "ORDERS_UPDATED": "orders", "refunds/create": "orders", "fulfillments/create": "orders",
		"checkouts/update": "carts", "CHECKOUTS_CREATE": "carts",
		"app/uninstalled": "", "products/update": "",
	} {
		if got := shopifyTopicWork(topic); got != want {
			t.Errorf("shopifyTopicWork(%q) = %q, want %q", topic, got, want)
		}
	}
}
