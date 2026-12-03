package engines

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// 386.1: a client may hold any one, two or all three of PIM, OMS and CRM, and
// the Shopify link does only the parts of the modules it holds. Each part
// ("work") lists the modules that may do it; the first one the client holds
// owns it. 386.2: each module may have its own Shopify app - a pim., oms. or
// crm. login in the same channel credential - and a module without one uses
// the main login. One app per module is the recommended set-up: Shopify's
// rate limit is per app, and removing one module's app stops only that module.

const (
	shopifyPIM = "pim"
	shopifyOMS = "oms"
	shopifyCRM = "crm_loyalty"
)

// shopifyModules are the modules the Shopify link serves, in the order the
// screen shows them.
var shopifyModules = []string{shopifyPIM, shopifyOMS, shopifyCRM}

// shopifyModuleShort is a module's name in the API and its login's key prefix.
var shopifyModuleShort = map[string]string{shopifyPIM: "pim", shopifyOMS: "oms", shopifyCRM: "crm"}

// shopifyModuleName is a module's name in a message.
var shopifyModuleName = map[string]string{shopifyPIM: "PIM", shopifyOMS: "OMS", shopifyCRM: "CRM"}

// shopifyWork: which modules may do each part, the owner first.
var shopifyWork = map[string][]string{
	"publish": {shopifyPIM},             // products go out
	"link":    {shopifyPIM, shopifyOMS}, // existing Shopify products linked by SKU
	"prices":  {shopifyPIM, shopifyOMS},
	"stock":   {shopifyOMS, shopifyPIM}, // stock per location and the mismatch report
	"orders":  {shopifyOMS},             // pull, order webhooks, refunds, shipping/cancel/RTO back
	"payouts": {shopifyOMS},
	"carts":   {shopifyCRM}, // web-shop carts for the CRM journey
	// 412.1: CRM's segments go as customer tags and Shopify segments, its
	// coupons as discount codes.
	"segments": {shopifyCRM},
	"codes":    {shopifyCRM},
}

// shopifyWorkOrder is shopifyWork's keys in a fixed order.
var shopifyWorkOrder = []string{"publish", "link", "prices", "stock", "orders", "payouts", "carts", "segments", "codes"}

// shopifyWorkScopes are the access each part needs. shopifyFulfilScope stands
// for any one of shopifyFulfilScopes. Payouts' read_shopify_payments_payouts
// is optional and reported on its own (ShopifyCheck.Payouts).
const shopifyFulfilScope = "write_merchant_managed_fulfillment_orders"

var shopifyWorkScopes = map[string][]string{
	"publish":  {"read_products", "write_products", "read_inventory", "write_inventory", "read_locations", "write_publications"},
	"link":     {"read_products"},
	"prices":   {"read_products", "write_products"},
	"stock":    {"read_products", "read_inventory", "write_inventory", "read_locations"},
	"orders":   {"read_orders", "write_orders", "read_customers", shopifyFulfilScope},
	"carts":    {"read_orders"}, // Shopify sends checkout webhooks to an app with read_orders
	"segments": {"read_customers", "write_customers"},
	"codes":    {"read_discounts", "write_discounts"},
}

// shopifyWorkTopics are the webhooks each part listens to; every app also
// listens to APP_UNINSTALLED.
var shopifyWorkTopics = map[string][]string{
	"orders": {"ORDERS_CREATE", "ORDERS_UPDATED", "ORDERS_CANCELLED", "REFUNDS_CREATE", "FULFILLMENTS_CREATE"},
	"carts":  {"CHECKOUTS_CREATE", "CHECKOUTS_UPDATE"},
}

// shopifyModuleOn is IsModuleEnabled; a test swaps it.
var shopifyModuleOn = func(tenantID, module string) bool {
	on, _ := IsModuleEnabled(tenantID, module)
	return on
}

// ShopifyModulesOn are the Shopify modules the client holds, as short names
// (pim, oms, crm) for the screen.
func ShopifyModulesOn(tenantID string) []string {
	out := []string{}
	for _, m := range shopifyModulesOn(tenantID) {
		out = append(out, shopifyModuleShort[m])
	}
	return out
}

func shopifyModulesOn(tenantID string) []string {
	out := []string{}
	for _, m := range shopifyModules {
		if shopifyModuleOn(tenantID, m) {
			out = append(out, m)
		}
	}
	return out
}

// shopifyOwner is the module that does a part for this set of modules, or "".
func shopifyOwner(work string, on []string) string {
	for _, m := range shopifyWork[work] {
		for _, o := range on {
			if o == m {
				return m
			}
		}
	}
	return ""
}

// shopifyWorkModule is the module that does a part for this client, or an
// error naming the module it needs (CONN-0994).
func shopifyWorkModule(tenantID, work string) (string, error) {
	if m := shopifyOwner(work, shopifyModulesOn(tenantID)); m != "" {
		return m, nil
	}
	names := []string{}
	for _, m := range shopifyWork[work] {
		names = append(names, shopifyModuleName[m])
	}
	return "", shopifyError(fmt.Sprintf("this needs the %s module, which this account does not have", strings.Join(names, " or ")))
}

// shopifyDoes: the client holds a module that does this part.
func shopifyDoes(tenantID, work string) bool {
	return shopifyOwner(work, shopifyModulesOn(tenantID)) != ""
}

// shopifyHasLogin: the credential holds a login under this prefix ("" is the main one).
func shopifyHasLogin(cred map[string]string, prefix string) bool {
	return (strings.TrimSpace(cred[prefix+"client_id"]) != "" && strings.TrimSpace(cred[prefix+"client_secret"]) != "") ||
		strings.TrimSpace(cred[prefix+"access_token"]) != ""
}

// shopifyLogin is the login a module's work uses: its own app's when saved,
// else the main one. The result is a plain login (shop_domain, client_id,
// client_secret, access_token, webhook_secret).
func shopifyLogin(cred map[string]string, module string) map[string]string {
	p := shopifyModuleShort[module] + "."
	if module == "" || !shopifyHasLogin(cred, p) {
		return cred
	}
	out := map[string]string{"shop_domain": cred["shop_domain"]}
	for _, k := range []string{"client_id", "client_secret", "access_token", "webhook_secret"} {
		if v := cred[p+k]; v != "" {
			out[k] = v
		}
	}
	return out
}

// shopifyLoginForWork picks a login without knowing the client (the generic
// connector calls): the first of the part's modules with its own app, else
// the main login.
func shopifyLoginForWork(cred map[string]string, work string) map[string]string {
	for _, m := range shopifyWork[work] {
		if shopifyHasLogin(cred, shopifyModuleShort[m]+".") {
			return shopifyLogin(cred, m)
		}
	}
	return cred
}

// shopifyCredFor is the login for one part of a channel's work, refused when
// the client holds none of the modules that do it.
func shopifyCredFor(tenantID, channel, work string) (map[string]string, error) {
	m, err := shopifyWorkModule(tenantID, work)
	if err != nil {
		return nil, err
	}
	cred, err := shopifyCred(tenantID, channel)
	if err != nil {
		return nil, err
	}
	login := shopifyLogin(cred, m)
	if !shopifyHasLogin(login, "") {
		return nil, shopifyError(fmt.Sprintf("save the %s app's client ID and secret, or a main login, first", shopifyModuleName[m]))
	}
	return login, nil
}

// shopifyLoginGroup is one app and the modules and parts it serves.
type shopifyLoginGroup struct {
	module  string // "" for the main login
	login   map[string]string
	modules []string
	works   []string
}

// shopifyLoginGroups splits the client's parts by the app that does them.
func shopifyLoginGroups(cred map[string]string, on []string) []shopifyLoginGroup {
	var groups []shopifyLoginGroup
	find := func(key string) *shopifyLoginGroup {
		for i := range groups {
			if groups[i].module == key {
				return &groups[i]
			}
		}
		return nil
	}
	for _, m := range on {
		key, p := "", shopifyModuleShort[m]+"."
		if shopifyHasLogin(cred, p) && (cred[p+"client_id"] == "" || cred[p+"client_id"] != cred["client_id"]) {
			key = m // the main app's client ID typed again is the main app
		}
		g := find(key)
		if g == nil {
			groups = append(groups, shopifyLoginGroup{module: key, login: shopifyLogin(cred, key)})
			g = &groups[len(groups)-1]
		}
		g.modules = append(g.modules, m)
		for _, w := range shopifyWorkOrder {
			if shopifyOwner(w, on) == m {
				g.works = append(g.works, w)
			}
		}
	}
	return groups
}

// shopifyAppName names a login group in a message.
func (g shopifyLoginGroup) appName() string {
	if g.module == "" {
		return "the app"
	}
	return "the " + shopifyModuleName[g.module] + " app"
}

func (g shopifyLoginGroup) moduleNames() []string {
	out := []string{}
	for _, m := range g.modules {
		out = append(out, shopifyModuleShort[m])
	}
	return out
}

// shopifyMissingScopes are the access a set of parts needs that a login lacks.
func shopifyMissingScopes(granted []string, works []string) []string {
	has := map[string]bool{}
	for _, s := range granted {
		has[s] = true
		if strings.HasPrefix(s, "write_") {
			has["read_"+strings.TrimPrefix(s, "write_")] = true // a write scope implies its read
		}
	}
	for _, s := range shopifyFulfilScopes {
		if has[s] {
			has[shopifyFulfilScope] = true
		}
	}
	seen, out := map[string]bool{}, []string{}
	for _, w := range works {
		for _, s := range shopifyWorkScopes[w] {
			if !has[s] && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// ShopifyAppCheck is Test connection's answer for one app (386.2).
type ShopifyAppCheck struct {
	Modules       []string `json:"modules"` // pim, oms, crm
	ClientID      string   `json:"client_id"`
	Shop          string   `json:"shop"`
	MissingScopes []string `json:"missing_scopes"`
	Error         string   `json:"error,omitempty"`
}

// checkShopifyLogins tests every app the client's modules use and names
// the access each lacks for the parts it does. The first app that answers
// gives the shop, its locations and currency.
func checkShopifyLogins(ctx context.Context, tenantID string, cred map[string]string) (ShopifyCheck, error) {
	on := shopifyModulesOn(tenantID)
	if len(on) == 0 {
		return ShopifyCheck{}, shopifyError("this account has none of PIM, OMS and CRM")
	}
	var out ShopifyCheck
	var firstErr error
	answered := false
	for _, g := range shopifyLoginGroups(cred, on) {
		app := ShopifyAppCheck{Modules: g.moduleNames(), ClientID: g.login["client_id"], MissingScopes: []string{}}
		chk, err := shopifyConn().CheckShopify(ctx, g.login)
		if err != nil {
			if g.module != "" {
				err = shopifyAppError(g, err)
			}
			if firstErr == nil {
				firstErr = err
			}
			app.Error = err.Error()
			out.Apps = append(out.Apps, app)
			continue
		}
		app.Shop, app.MissingScopes = chk.Shop, shopifyMissingScopes(chk.Scopes, g.works)
		out.Apps = append(out.Apps, app)
		if !answered {
			answered = true
			apps := out.Apps
			out = chk
			out.Apps, out.MissingScopes, out.Payouts = apps, []string{}, false
		}
		for _, w := range g.works {
			if w == "payouts" {
				out.Payouts = chk.Payouts
			}
		}
		for _, s := range app.MissingScopes {
			if g.module != "" {
				s = shopifyModuleName[g.module] + " app: " + s
			}
			out.MissingScopes = append(out.MissingScopes, s)
		}
	}
	if !answered {
		return out, firstErr
	}
	if shopifyOwner("payouts", on) == "" {
		out.Payouts = true // no OMS, nothing to say about payouts
	}
	return out, nil
}

// shopifyAppError names the module's app in a refusal.
func shopifyAppError(g shopifyLoginGroup, err error) error {
	var v *ValidationError
	if errors.As(err, &v) {
		return &ValidationError{Code: v.Code, Message: shopifyModuleName[g.module] + " app: " + v.Message}
	}
	return fmt.Errorf("%s app: %w", shopifyModuleName[g.module], err)
}

// shopifyGroupTopics are the webhooks one app registers.
func shopifyGroupTopics(g shopifyLoginGroup) []string {
	out := []string{}
	for _, w := range g.works {
		out = append(out, shopifyWorkTopics[w]...)
	}
	return append(out, "APP_UNINSTALLED")
}

// shopifyTopicWork is the part a webhook topic belongs to, "" for one every
// app sends (app/uninstalled) or one the ERP does not use.
func shopifyTopicWork(topic string) string {
	t := strings.ToUpper(strings.ReplaceAll(topic, "/", "_"))
	switch {
	case strings.HasPrefix(t, "ORDERS_") || strings.HasPrefix(t, "REFUNDS_") || strings.HasPrefix(t, "FULFILLMENTS_"):
		return "orders"
	case strings.HasPrefix(t, "CHECKOUTS_"):
		return "carts"
	}
	return ""
}

// shopifyAllLogins are every login saved on a channel: the main one (when
// saved) and each module's own app, for Disconnect's webhook clean-up.
func shopifyAllLogins(cred map[string]string) []map[string]string {
	out := []map[string]string{}
	if shopifyHasLogin(cred, "") {
		out = append(out, cred)
	}
	for _, m := range shopifyModules {
		p := shopifyModuleShort[m] + "."
		if shopifyHasLogin(cred, p) && (cred[p+"client_id"] == "" || cred[p+"client_id"] != cred["client_id"]) {
			out = append(out, shopifyLogin(cred, m))
		}
	}
	return out
}

// ShopifyLoginForm is one login typed on Connect (381.2, 386.2). A module's
// own app takes a client ID and secret; the main login may instead be an
// older app's fixed token. Remove drops a module's own app, so that module
// uses the main login again.
type ShopifyLoginForm struct {
	ClientID      string `json:"client_id"`
	ClientSecret  string `json:"client_secret"`
	AccessToken   string `json:"access_token,omitempty"`
	WebhookSecret string `json:"webhook_secret,omitempty"`
	Remove        bool   `json:"remove,omitempty"`
}

const shopifyNoLogin = "the app's client ID and client secret are needed"

// MergeShopifyLogins puts Connect's logins into the saved fields and checks
// that every module the client holds has one: its own app or the main one.
// It returns what is missing, or "".
func MergeShopifyLogins(tenantID string, fields map[string]string, main ShopifyLoginForm, own map[string]ShopifyLoginForm) string {
	mainMsg := MergeShopifyLogin(fields, "", main.ClientID, main.ClientSecret, main.AccessToken, main.WebhookSecret)
	if mainMsg != "" && mainMsg != shopifyNoLogin {
		return mainMsg
	}
	shorts := make([]string, 0, len(own))
	for s := range own {
		shorts = append(shorts, s)
	}
	sort.Strings(shorts)
	for _, short := range shorts {
		in, module := own[short], ""
		for m, s := range shopifyModuleShort {
			if s == short {
				module = m
			}
		}
		if module == "" {
			return "unknown module " + short
		}
		p := short + "."
		if in.Remove {
			for _, k := range []string{"client_id", "client_secret", "access_token", "webhook_secret", "webhook_secret_previous", "webhook_secret_rotated_at"} {
				delete(fields, p+k)
			}
			continue
		}
		if strings.TrimSpace(in.ClientID) == "" && strings.TrimSpace(in.ClientSecret) == "" &&
			fields[p+"client_id"] == "" && fields[p+"client_secret"] == "" && fields[p+"access_token"] == "" {
			continue // nothing typed, nothing saved: the module uses the main login
		}
		old := fields[p+"webhook_secret"]
		if msg := MergeShopifyLogin(fields, p, in.ClientID, in.ClientSecret, "", ""); msg != "" {
			return shopifyModuleName[module] + " app: " + msg
		}
		if old != "" && fields[p+"webhook_secret"] != old { // 134.3's week of overlap, for this app
			fields[p+"webhook_secret_previous"] = old
			fields[p+"webhook_secret_rotated_at"] = time.Now().UTC().Format(time.RFC3339)
		}
	}
	if mainMsg == "" {
		return ""
	}
	on := shopifyModulesOn(tenantID)
	if len(on) == 0 {
		return mainMsg
	}
	for _, m := range on {
		if !shopifyHasLogin(fields, shopifyModuleShort[m]+".") {
			return mainMsg + " (or one app for each module)"
		}
	}
	return ""
}

// ShopifyAppInfo is one module's own app on the setup page; the secret never
// leaves the server.
type ShopifyAppInfo struct {
	ClientID     string `json:"client_id"`
	ClientSecret bool   `json:"client_secret_set"`
}

// shopifyApps are the modules' own apps saved on a channel.
func shopifyApps(cred map[string]string) map[string]ShopifyAppInfo {
	out := map[string]ShopifyAppInfo{}
	for _, m := range shopifyModules {
		p := shopifyModuleShort[m] + "."
		if cred[p+"client_id"] != "" || cred[p+"client_secret"] != "" {
			out[shopifyModuleShort[m]] = ShopifyAppInfo{ClientID: cred[p+"client_id"], ClientSecret: cred[p+"client_secret"] != ""}
		}
	}
	return out
}

// ShopifyWebhookSigner checks a webhook's signature against every app's
// secret on the channel and says whose it is: "" for the main login, else
// the module (386.2). ok is false when none matches.
func ShopifyWebhookSigner(tenantID, channel string, body []byte, signature string) (module string, ok bool) {
	if VerifyWebhookHMACAny(body, signature, "", "base64", GetChannelWebhookSecrets(tenantID, channel)...) {
		return "", true
	}
	fields, err := getChannelCredential(tenantID, channel)
	if err != nil {
		return "", false
	}
	for _, m := range shopifyModules {
		p := shopifyModuleShort[m] + "."
		secrets := []string{}
		if s := fields[p+"webhook_secret"]; s != "" {
			secrets = append(secrets, s)
		}
		if prev := fields[p+"webhook_secret_previous"]; prev != "" {
			if at, err := time.Parse(time.RFC3339, fields[p+"webhook_secret_rotated_at"]); err == nil && time.Since(at) < webhookSecretOverlap {
				secrets = append(secrets, prev)
			}
		}
		if len(secrets) > 0 && VerifyWebhookHMACAny(body, signature, "", "base64", secrets...) {
			return m, true
		}
	}
	return "", false
}
