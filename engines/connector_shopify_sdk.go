package engines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Stage 99.1 (user, 2026-10-19: "Shopify Integration"; D1-D6 approved
// 2026-10-21): Shopify as a full connector under the Stage 35.6 SDK -
// credential check naming what is missing, order pull, stock push per
// location, fulfilment / cancellation / RTO back to Shopify, webhook
// registration, publishing a design with its variants, linking existing
// products, reading stock levels and payouts. GraphQL Admin API only
// (shopifyAPIVersion); every call goes through callShopifyGraphQL, so the
// rate limiter, egress rules and error codes are the existing ones. The
// orchestration (what is sent when, the links kept) is shopify_sync.go.
//
// D1: the ERP owns products, prices and stock; Shopify owns online orders
// and their payments. D2: a custom app's admin token per client.

type shopifySDKConnector struct{ shopifyConnector }

func init() {
	// Replaces the Stage 35.6 legacy wrapper for Shopify (registered from
	// connector_zz_legacy_sdk.go before this stage).
	registerOmnichannelConnector(shopifySDKConnector{})
}

func (shopifySDKConnector) Descriptor() ConnectorDescriptor {
	return ConnectorDescriptor{Code: "Shopify", Kind: "webstore", PullOrders: true, PushInventory: true, PublishCatalogue: true, PushStatus: true}
}

// ValidateCredentials: the shop address and a login - a Dev Dashboard app's
// client ID and secret (381.2), or a fixed access token.
func (shopifySDKConnector) ValidateCredentials(cred map[string]string) error {
	if strings.TrimSpace(cred["shop_domain"]) == "" {
		return fmt.Errorf("Shopify credential missing shop_domain")
	}
	if shopifyUsesClientCredentials(cred) || strings.TrimSpace(cred["access_token"]) != "" {
		return nil
	}
	if strings.TrimSpace(cred["client_id"]) != "" || strings.TrimSpace(cred["client_secret"]) != "" {
		return fmt.Errorf("Shopify credential needs both client_id and client_secret")
	}
	return fmt.Errorf("Shopify credential missing client_id and client_secret (or access_token)")
}

func (shopifySDKConnector) MapError(err error) string {
	var v *ValidationError
	if errors.As(err, &v) && v.Code != "" {
		return v.Code
	}
	return DefaultConnectorErrorCode(err)
}

func shopifyGQL(ctx context.Context, cred map[string]string, query string, vars map[string]interface{}, out interface{}) error {
	resp, err := shopifyCall(ctx, cred, query, vars) // 381.2: fixed or 24-hour token
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.Data, out); err != nil {
		return fmt.Errorf("shopify returned an unexpected answer: %v", err)
	}
	return nil
}

type shopifyUserError struct {
	Field   []string `json:"field"`
	Message string   `json:"message"`
}

func shopifyUserErrors(errs []shopifyUserError, what string) error {
	if len(errs) == 0 {
		return nil
	}
	msgs := make([]string, len(errs))
	for i, e := range errs {
		msgs[i] = e.Message
	}
	msg := fmt.Sprintf("shopify refused %s: %s", what, strings.Join(msgs, "; "))
	return &ValidationError{Code: classifyConnectorError(msg), Message: msg}
}

type shopifyMoney struct {
	ShopMoney struct {
		Amount string `json:"amount"`
	} `json:"shopMoney"`
}

func (m shopifyMoney) f() float64 {
	v, _ := strconv.ParseFloat(m.ShopMoney.Amount, 64)
	return v
}

// --- 99.1.2 the credential check -----------------------------------------------

// ShopifyRequiredScopes are the custom app's access the connector uses.
// Fulfilment needs one of the fulfilment-order scopes (shopifyFulfilScopes).
var ShopifyRequiredScopes = []string{"read_products", "write_products", "read_inventory", "write_inventory", "read_locations",
	"read_orders", "write_orders", "read_customers", "write_publications"} // 400.3: the Online Store

var shopifyFulfilScopes = []string{"write_merchant_managed_fulfillment_orders", "write_assigned_fulfillment_orders", "write_third_party_fulfillment_orders", "write_fulfillments"}

// ShopifyLocation is one Shopify location.
type ShopifyLocation struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// ShopifyCheck is what Test connection shows.
type ShopifyCheck struct {
	Shop          string            `json:"shop"`
	Domain        string            `json:"domain"`
	Currency      string            `json:"currency"`
	Locations     []ShopifyLocation `json:"locations"`
	Scopes        []string          `json:"scopes"`
	MissingScopes []string          `json:"missing_scopes"`
	Payouts       bool              `json:"payouts"`        // read_shopify_payments_payouts granted
	Apps          []ShopifyAppCheck `json:"apps,omitempty"` // 386.2: one line per app the modules use
}

const shopifyCheckQuery = `query { shop { name myshopifyDomain currencyCode }
  currentAppInstallation { accessScopes { handle } }
  locations(first: 50) { edges { node { id name isActive } } } }`

// CheckShopify tests the token, lists the shop's locations and names any
// access the app is missing.
func (shopifySDKConnector) CheckShopify(ctx context.Context, cred map[string]string) (ShopifyCheck, error) {
	var out struct {
		Shop struct {
			Name     string `json:"name"`
			Domain   string `json:"myshopifyDomain"`
			Currency string `json:"currencyCode"`
		} `json:"shop"`
		App struct {
			Scopes []struct {
				Handle string `json:"handle"`
			} `json:"accessScopes"`
		} `json:"currentAppInstallation"`
		Locations struct {
			Edges []struct {
				Node struct {
					ID     string `json:"id"`
					Name   string `json:"name"`
					Active bool   `json:"isActive"`
				} `json:"node"`
			} `json:"edges"`
		} `json:"locations"`
	}
	if err := shopifyGQL(ctx, cred, shopifyCheckQuery, nil, &out); err != nil {
		return ShopifyCheck{}, err
	}
	c := ShopifyCheck{Shop: out.Shop.Name, Domain: out.Shop.Domain, Currency: out.Shop.Currency, Locations: []ShopifyLocation{}, MissingScopes: []string{}}
	has := map[string]bool{}
	for _, s := range out.App.Scopes {
		c.Scopes = append(c.Scopes, s.Handle)
		has[s.Handle] = true
		if strings.HasPrefix(s.Handle, "write_") {
			has["read_"+strings.TrimPrefix(s.Handle, "write_")] = true // a write scope implies its read
		}
	}
	for _, s := range ShopifyRequiredScopes {
		if !has[s] {
			c.MissingScopes = append(c.MissingScopes, s)
		}
	}
	fulfil := false
	for _, s := range shopifyFulfilScopes {
		fulfil = fulfil || has[s]
	}
	if !fulfil {
		c.MissingScopes = append(c.MissingScopes, "write_merchant_managed_fulfillment_orders")
	}
	c.Payouts = has["read_shopify_payments_payouts"]
	for _, e := range out.Locations.Edges {
		c.Locations = append(c.Locations, ShopifyLocation{ID: e.Node.ID, Name: e.Node.Name, Active: e.Node.Active})
	}
	return c, nil
}

// --- orders: one shape for the pull and the webhooks --------------------------------

// ShopifyAddress is a Shopify address, flattened.
type ShopifyAddress struct {
	Name, Address1, Address2, City, Province, ProvinceCode, Zip, Country, Phone string
}

func (a ShopifyAddress) Line() string {
	parts := []string{}
	for _, p := range []string{a.Address1, a.Address2, a.City, a.Province, a.Zip, a.Country} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, strings.TrimSpace(p))
		}
	}
	return strings.Join(parts, ", ")
}

// ShopifyTaxLine is one tax line (CGST / SGST / IGST... as Shopify titles it).
type ShopifyTaxLine struct {
	Title  string  `json:"title"`
	Rate   float64 `json:"rate"`
	Amount float64 `json:"amount"`
}

// ShopifyOrderLine is one line of a Shopify order.
type ShopifyOrderLine struct {
	LineID    string           `json:"line_id"`
	SKU       string           `json:"sku"`
	Title     string           `json:"title"`
	Qty       int              `json:"qty"`
	UnitPrice float64          `json:"unit_price"` // before discounts
	Discount  float64          `json:"discount"`   // the whole line's
	Tax       []ShopifyTaxLine `json:"tax"`
	// Discounts is Discount by discount type, from the line's discount
	// allocations, which carry order-level codes too (346.7). Offer names the
	// largest of them (its code or title).
	Discounts map[string]float64 `json:"discounts,omitempty"`
	Offer     string             `json:"offer,omitempty"`
}

// shopifyAllocation is one discount's share of a line.
type shopifyAllocation struct {
	amount     float64
	kind, name string
}

// allocate sets the line's discount from its allocations, when it has any.
func (l *ShopifyOrderLine) allocate(allocs []shopifyAllocation) {
	var total, top float64
	for _, a := range allocs {
		if a.amount <= 0 {
			continue
		}
		if l.Discounts == nil {
			l.Discounts = map[string]float64{}
		}
		l.Discounts[a.kind] = round2(l.Discounts[a.kind] + a.amount)
		total += a.amount
		if a.amount > top {
			top, l.Offer = a.amount, strings.TrimSpace(a.name)
		}
	}
	if total > 0 {
		l.Discount = round2(total)
	}
}

// shopifyDiscountKind names a Shopify discount application as a discount type
// (346.7). kind is the REST type or the GraphQL __typename; target is its
// target selection. A typed code is a coupon; a manual or automatic discount
// is on the bill when it targets every line, else on the item.
func shopifyDiscountKind(kind, target string) string {
	all := strings.EqualFold(target, "all")
	switch strings.ToLower(kind) {
	case "discount_code", "discountcodeapplication":
		return DiscountCoupon
	case "manual", "manualdiscountapplication":
		if all {
			return DiscountManualBill
		}
		return DiscountManualItem
	}
	if all {
		return DiscountOfferBill
	}
	return DiscountOfferItem
}

// ShopifyOrder is a Shopify order as the ERP keeps it (99.5.1).
type ShopifyOrder struct {
	ID          string // numeric id (what the webhooks carry), the import key
	GID         string // gid://shopify/Order/...
	Number      string // "#1001"
	Email       string
	Phone       string
	CustomerID  string
	FirstName   string
	LastName    string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	CancelledAt *time.Time
	Financial   string // paid, pending, refunded...
	Fulfillment string
	Gateways    []string
	Currency    string
	Discount    float64 // order-level (all) discounts
	Shipping    float64
	Tax         []ShopifyTaxLine
	Total       float64
	Ship        ShopifyAddress
	Bill        ShopifyAddress
	Lines       []ShopifyOrderLine
	Tags        []string
	Note        string
	// CheckoutToken is the web-shop cart the order came from (Stage 101's
	// cart journey ends on it).
	CheckoutToken string
	// DiscountCodes are the codes typed at the checkout; one that is an ERP
	// voucher takes a use of it (Stage 101.11.2).
	DiscountCodes []string
	// Visit is where the buyer came from (486.3).
	Visit ShopifyVisit
}

// ShopifyVisit is where a web-shop buyer came from (486.3): the order's source
// name, the landing page and referrer of the visit that led to the order, its
// UTM tags and the click id a Meta ad leaves (fbclid), so a web order can be
// credited to a campaign.
type ShopifyVisit struct {
	SourceName    string // web, pos, or a sales channel's name
	LandingPage   string
	ReferringSite string
	UTMSource     string
	UTMMedium     string
	UTMCampaign   string
	UTMContent    string
	UTMTerm       string
	FBClid        string
}

// fillFromLanding takes the UTM tags and fbclid from the landing page's
// address where Shopify gave none of its own.
func (v *ShopifyVisit) fillFromLanding() {
	u, err := url.Parse(strings.TrimSpace(v.LandingPage))
	if err != nil {
		return
	}
	q := u.Query()
	for _, f := range []struct {
		dst *string
		key string
	}{{&v.UTMSource, "utm_source"}, {&v.UTMMedium, "utm_medium"}, {&v.UTMCampaign, "utm_campaign"},
		{&v.UTMContent, "utm_content"}, {&v.UTMTerm, "utm_term"}, {&v.FBClid, "fbclid"}} {
		if strings.TrimSpace(*f.dst) == "" {
			*f.dst = strings.TrimSpace(q.Get(f.key))
		}
	}
}

// data is what the ERP order keeps of the visit; empty values are left out.
func (v ShopifyVisit) data() map[string]interface{} {
	out := map[string]interface{}{}
	for k, s := range map[string]string{"channel_source_name": v.SourceName, "landing_site": v.LandingPage, "referring_site": v.ReferringSite,
		"utm_source": v.UTMSource, "utm_medium": v.UTMMedium, "utm_campaign": v.UTMCampaign, "utm_content": v.UTMContent,
		"utm_term": v.UTMTerm, "fbclid": v.FBClid} {
		if s = strings.TrimSpace(s); s != "" {
			out[k] = truncateRunes(s, 500)
		}
	}
	return out
}

// COD is a cash-on-delivery order.
func (o ShopifyOrder) COD() bool {
	for _, g := range o.Gateways {
		if strings.Contains(strings.ToLower(g), "cash on delivery") || strings.EqualFold(g, "cod") {
			return true
		}
	}
	return false
}

func shopifyGIDNumber(gid string) string {
	if i := strings.LastIndex(gid, "/"); i >= 0 {
		return gid[i+1:]
	}
	return gid
}

const shopifyOrderFields = `id legacyResourceId name email phone createdAt updatedAt cancelledAt displayFinancialStatus displayFulfillmentStatus
  paymentGatewayNames currencyCode tags note discountCodes sourceName
  customerJourneySummary { firstVisit { ` + shopifyVisitFields + ` } lastVisit { ` + shopifyVisitFields + ` } }
  totalDiscountsSet { shopMoney { amount } } totalShippingPriceSet { shopMoney { amount } } totalPriceSet { shopMoney { amount } }
  taxLines { title rate priceSet { shopMoney { amount } } }
  customer { id firstName lastName email phone }
  shippingAddress { name address1 address2 city province provinceCode zip country phone }
  billingAddress { name address1 address2 city province provinceCode zip country phone }
  lineItems(first: 100) { edges { node { id sku title quantity
    originalUnitPriceSet { shopMoney { amount } } totalDiscountSet { shopMoney { amount } }
    discountAllocations { allocatedAmountSet { shopMoney { amount } }
      discountApplication { __typename targetSelection ... on DiscountCodeApplication { code } ... on AutomaticDiscountApplication { title }
        ... on ManualDiscountApplication { title } ... on ScriptDiscountApplication { title } } }
    taxLines { title rate priceSet { shopMoney { amount } } } } } }`

// shopifyVisitFields is what an order's customer journey says of one visit
// (486.3; read_orders is enough).
const shopifyVisitFields = `landingPage referrerUrl utmParameters { source medium campaign content term }`

// shopifyGQLVisit is one visit of an order's customer journey (486.3).
type shopifyGQLVisit struct {
	LandingPage string `json:"landingPage"`
	Referrer    string `json:"referrerUrl"`
	UTM         *struct {
		Source   string `json:"source"`
		Medium   string `json:"medium"`
		Campaign string `json:"campaign"`
		Content  string `json:"content"`
		Term     string `json:"term"`
	} `json:"utmParameters"`
}

type shopifyGQLAddress struct {
	Name         string `json:"name"`
	Address1     string `json:"address1"`
	Address2     string `json:"address2"`
	City         string `json:"city"`
	Province     string `json:"province"`
	ProvinceCode string `json:"provinceCode"`
	Zip          string `json:"zip"`
	Country      string `json:"country"`
	Phone        string `json:"phone"`
}

func (a *shopifyGQLAddress) addr() ShopifyAddress {
	if a == nil {
		return ShopifyAddress{}
	}
	return ShopifyAddress{Name: a.Name, Address1: a.Address1, Address2: a.Address2, City: a.City, Province: a.Province, ProvinceCode: a.ProvinceCode, Zip: a.Zip, Country: a.Country, Phone: a.Phone}
}

type shopifyGQLTax struct {
	Title    string       `json:"title"`
	Rate     float64      `json:"rate"`
	PriceSet shopifyMoney `json:"priceSet"`
}

func gqlTaxes(in []shopifyGQLTax) []ShopifyTaxLine {
	out := make([]ShopifyTaxLine, 0, len(in))
	for _, t := range in {
		out = append(out, ShopifyTaxLine{Title: t.Title, Rate: t.Rate, Amount: t.PriceSet.f()})
	}
	return out
}

type shopifyGQLOrder struct {
	ID          string          `json:"id"`
	Legacy      string          `json:"legacyResourceId"`
	Name        string          `json:"name"`
	Email       string          `json:"email"`
	Phone       string          `json:"phone"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
	CancelledAt *time.Time      `json:"cancelledAt"`
	Financial   string          `json:"displayFinancialStatus"`
	Fulfillment string          `json:"displayFulfillmentStatus"`
	Gateways    []string        `json:"paymentGatewayNames"`
	Currency    string          `json:"currencyCode"`
	Tags        []string        `json:"tags"`
	Note        string          `json:"note"`
	Codes       []string        `json:"discountCodes"`
	Discounts   shopifyMoney    `json:"totalDiscountsSet"`
	Shipping    shopifyMoney    `json:"totalShippingPriceSet"`
	Total       shopifyMoney    `json:"totalPriceSet"`
	TaxLines    []shopifyGQLTax `json:"taxLines"`
	SourceName  string          `json:"sourceName"` // 486.3
	Journey     *struct {
		First *shopifyGQLVisit `json:"firstVisit"`
		Last  *shopifyGQLVisit `json:"lastVisit"`
	} `json:"customerJourneySummary"`
	Customer *struct {
		ID        string `json:"id"`
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
	} `json:"customer"`
	Ship      *shopifyGQLAddress `json:"shippingAddress"`
	Bill      *shopifyGQLAddress `json:"billingAddress"`
	LineItems struct {
		Edges []struct {
			Node struct {
				ID       string          `json:"id"`
				SKU      string          `json:"sku"`
				Title    string          `json:"title"`
				Quantity int             `json:"quantity"`
				Price    shopifyMoney    `json:"originalUnitPriceSet"`
				Discount shopifyMoney    `json:"totalDiscountSet"`
				TaxLines []shopifyGQLTax `json:"taxLines"`
				// 346.7: every discount's share of the line, order-level codes too.
				Allocations []struct {
					Amount shopifyMoney `json:"allocatedAmountSet"`
					App    struct {
						Type   string `json:"__typename"`
						Target string `json:"targetSelection"`
						Code   string `json:"code"`
						Title  string `json:"title"`
					} `json:"discountApplication"`
				} `json:"discountAllocations"`
			} `json:"node"`
		} `json:"edges"`
	} `json:"lineItems"`
}

func (g shopifyGQLOrder) order() ShopifyOrder {
	o := ShopifyOrder{ID: firstNonEmpty(g.Legacy, shopifyGIDNumber(g.ID)), GID: g.ID, Number: g.Name, Email: g.Email, Phone: g.Phone,
		CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt, CancelledAt: g.CancelledAt, Financial: strings.ToLower(g.Financial),
		Fulfillment: strings.ToLower(g.Fulfillment), Gateways: g.Gateways, Currency: g.Currency, Discount: g.Discounts.f(),
		Shipping: g.Shipping.f(), Total: g.Total.f(), Tax: gqlTaxes(g.TaxLines), Ship: g.Ship.addr(), Bill: g.Bill.addr(), Tags: g.Tags, Note: g.Note, DiscountCodes: g.Codes}
	o.Visit.SourceName = g.SourceName
	if g.Journey != nil { // the visit that led to the order: the last, or the only one
		if v := g.Journey.Last; v != nil || g.Journey.First != nil {
			if v == nil {
				v = g.Journey.First
			}
			o.Visit.LandingPage, o.Visit.ReferringSite = v.LandingPage, v.Referrer
			if v.UTM != nil {
				o.Visit.UTMSource, o.Visit.UTMMedium, o.Visit.UTMCampaign, o.Visit.UTMContent, o.Visit.UTMTerm = v.UTM.Source, v.UTM.Medium, v.UTM.Campaign, v.UTM.Content, v.UTM.Term
			}
		}
	}
	o.Visit.fillFromLanding()
	if g.Customer != nil {
		o.CustomerID, o.FirstName, o.LastName = shopifyGIDNumber(g.Customer.ID), g.Customer.FirstName, g.Customer.LastName
		o.Email, o.Phone = firstNonEmpty(o.Email, g.Customer.Email), firstNonEmpty(o.Phone, g.Customer.Phone)
	}
	for _, e := range g.LineItems.Edges {
		n := e.Node
		line := ShopifyOrderLine{LineID: shopifyGIDNumber(n.ID), SKU: n.SKU, Title: n.Title, Qty: n.Quantity,
			UnitPrice: n.Price.f(), Discount: n.Discount.f(), Tax: gqlTaxes(n.TaxLines)}
		allocs := make([]shopifyAllocation, 0, len(n.Allocations))
		for _, a := range n.Allocations {
			allocs = append(allocs, shopifyAllocation{amount: a.Amount.f(), kind: shopifyDiscountKind(a.App.Type, a.App.Target), name: firstNonEmpty(a.App.Code, a.App.Title)})
		}
		line.allocate(allocs)
		o.Lines = append(o.Lines, line)
	}
	return o
}

// shopifyRESTMoney reads a webhook's money ("12.50" or 12.5).
type shopifyRESTMoney float64

func (m *shopifyRESTMoney) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		*m = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	*m = shopifyRESTMoney(v)
	return err
}

type shopifyRESTAddress struct {
	Name         string `json:"name"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Address1     string `json:"address1"`
	Address2     string `json:"address2"`
	City         string `json:"city"`
	Province     string `json:"province"`
	ProvinceCode string `json:"province_code"`
	Zip          string `json:"zip"`
	Country      string `json:"country"`
	Phone        string `json:"phone"`
}

func (a *shopifyRESTAddress) addr() ShopifyAddress {
	if a == nil {
		return ShopifyAddress{}
	}
	return ShopifyAddress{Name: firstNonEmpty(a.Name, strings.TrimSpace(a.FirstName+" "+a.LastName)), Address1: a.Address1, Address2: a.Address2,
		City: a.City, Province: a.Province, ProvinceCode: a.ProvinceCode, Zip: a.Zip, Country: a.Country, Phone: a.Phone}
}

type shopifyRESTTax struct {
	Title string           `json:"title"`
	Rate  float64          `json:"rate"`
	Price shopifyRESTMoney `json:"price"`
}

func restTaxes(in []shopifyRESTTax) []ShopifyTaxLine {
	out := make([]ShopifyTaxLine, 0, len(in))
	for _, t := range in {
		out = append(out, ShopifyTaxLine{Title: t.Title, Rate: t.Rate, Amount: float64(t.Price)})
	}
	return out
}

// ParseShopifyOrderWebhook reads an orders/* webhook body (REST JSON).
func ParseShopifyOrderWebhook(body []byte) (ShopifyOrder, error) {
	var w struct {
		ID             json.Number      `json:"id"`
		AdminGID       string           `json:"admin_graphql_api_id"`
		Name           string           `json:"name"`
		Email          string           `json:"email"`
		Phone          string           `json:"phone"`
		CreatedAt      time.Time        `json:"created_at"`
		UpdatedAt      time.Time        `json:"updated_at"`
		CancelledAt    *time.Time       `json:"cancelled_at"`
		Financial      string           `json:"financial_status"`
		Fulfillment    string           `json:"fulfillment_status"`
		Gateways       []string         `json:"payment_gateway_names"`
		Currency       string           `json:"currency"`
		Tags           string           `json:"tags"`
		CheckoutToken  string           `json:"checkout_token"`
		Note           string           `json:"note"`
		SourceName     string           `json:"source_name"`    // 486.3
		LandingSite    string           `json:"landing_site"`   // 486.3
		ReferringSite  string           `json:"referring_site"` // 486.3
		TotalDiscounts shopifyRESTMoney `json:"total_discounts"`
		TotalPrice     shopifyRESTMoney `json:"total_price"`
		TaxLines       []shopifyRESTTax `json:"tax_lines"`
		Customer       *struct {
			ID        json.Number `json:"id"`
			FirstName string      `json:"first_name"`
			LastName  string      `json:"last_name"`
			Email     string      `json:"email"`
			Phone     string      `json:"phone"`
		} `json:"customer"`
		Ship          *shopifyRESTAddress `json:"shipping_address"`
		Bill          *shopifyRESTAddress `json:"billing_address"`
		ShippingLines []struct {
			Price shopifyRESTMoney `json:"price"`
		} `json:"shipping_lines"`
		LineItems []struct {
			ID            json.Number      `json:"id"`
			SKU           string           `json:"sku"`
			Title         string           `json:"title"`
			Quantity      int              `json:"quantity"`
			Price         shopifyRESTMoney `json:"price"`
			TotalDiscount shopifyRESTMoney `json:"total_discount"`
			TaxLines      []shopifyRESTTax `json:"tax_lines"`
			// 346.7: every discount's share of the line, order-level codes too.
			DiscountAllocations []struct {
				Amount shopifyRESTMoney `json:"amount"`
				Index  int              `json:"discount_application_index"`
			} `json:"discount_allocations"`
		} `json:"line_items"`
		DiscountCodes []struct {
			Code string `json:"code"`
		} `json:"discount_codes"`
		DiscountApplications []struct {
			Type   string `json:"type"`
			Target string `json:"target_selection"`
			Code   string `json:"code"`
			Title  string `json:"title"`
		} `json:"discount_applications"`
	}
	if err := json.Unmarshal(body, &w); err != nil {
		return ShopifyOrder{}, fmt.Errorf("not a Shopify order: %v", err)
	}
	if w.ID.String() == "" {
		return ShopifyOrder{}, fmt.Errorf("the Shopify order has no id")
	}
	o := ShopifyOrder{ID: w.ID.String(), GID: firstNonEmpty(w.AdminGID, "gid://shopify/Order/"+w.ID.String()), Number: w.Name, Email: w.Email, Phone: w.Phone,
		CreatedAt: w.CreatedAt, UpdatedAt: w.UpdatedAt, CancelledAt: w.CancelledAt, Financial: strings.ToLower(w.Financial), Fulfillment: strings.ToLower(w.Fulfillment),
		Gateways: w.Gateways, Currency: w.Currency, Discount: float64(w.TotalDiscounts), Total: float64(w.TotalPrice), Tax: restTaxes(w.TaxLines),
		Ship: w.Ship.addr(), Bill: w.Bill.addr(), Note: w.Note, CheckoutToken: w.CheckoutToken,
		Visit: ShopifyVisit{SourceName: w.SourceName, LandingPage: w.LandingSite, ReferringSite: w.ReferringSite}}
	o.Visit.fillFromLanding()
	for _, d := range w.DiscountCodes {
		if d.Code != "" {
			o.DiscountCodes = append(o.DiscountCodes, d.Code)
		}
	}
	for _, t := range strings.Split(w.Tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			o.Tags = append(o.Tags, t)
		}
	}
	for _, s := range w.ShippingLines {
		o.Shipping += float64(s.Price)
	}
	if w.Customer != nil {
		o.CustomerID, o.FirstName, o.LastName = w.Customer.ID.String(), w.Customer.FirstName, w.Customer.LastName
		o.Email, o.Phone = firstNonEmpty(o.Email, w.Customer.Email), firstNonEmpty(o.Phone, w.Customer.Phone)
	}
	for _, l := range w.LineItems {
		line := ShopifyOrderLine{LineID: l.ID.String(), SKU: l.SKU, Title: l.Title, Qty: l.Quantity, UnitPrice: float64(l.Price),
			Discount: float64(l.TotalDiscount), Tax: restTaxes(l.TaxLines)}
		allocs := make([]shopifyAllocation, 0, len(l.DiscountAllocations))
		for _, a := range l.DiscountAllocations {
			al := shopifyAllocation{amount: float64(a.Amount), kind: DiscountOfferItem}
			if a.Index >= 0 && a.Index < len(w.DiscountApplications) {
				app := w.DiscountApplications[a.Index]
				al.kind, al.name = shopifyDiscountKind(app.Type, app.Target), firstNonEmpty(app.Code, app.Title)
			}
			allocs = append(allocs, al)
		}
		line.allocate(allocs)
		o.Lines = append(o.Lines, line)
	}
	return o, nil
}

const shopifyOrdersQuery = `query orders($first: Int!, $after: String, $query: String) {
  orders(first: $first, after: $after, query: $query, sortKey: UPDATED_AT) {
    pageInfo { hasNextPage endCursor }
    edges { node { ` + shopifyOrderFields + ` } } } }`

// PullShopifyOrders is one page of orders updated after since (99.5.2's
// 15-minute pull).
func (shopifySDKConnector) PullShopifyOrders(ctx context.Context, cred map[string]string, since time.Time, cursor string) ([]ShopifyOrder, string, error) {
	vars := map[string]interface{}{"first": 50, "query": fmt.Sprintf("updated_at:>'%s'", since.UTC().Format(time.RFC3339))}
	if cursor != "" {
		vars["after"] = cursor
	}
	var out struct {
		Orders struct {
			PageInfo struct {
				HasNext bool   `json:"hasNextPage"`
				End     string `json:"endCursor"`
			} `json:"pageInfo"`
			Edges []struct {
				Node shopifyGQLOrder `json:"node"`
			} `json:"edges"`
		} `json:"orders"`
	}
	if err := shopifyGQL(ctx, cred, shopifyOrdersQuery, vars, &out); err != nil {
		return nil, "", err
	}
	orders := make([]ShopifyOrder, 0, len(out.Orders.Edges))
	for _, e := range out.Orders.Edges {
		orders = append(orders, e.Node.order())
	}
	next := ""
	if out.Orders.PageInfo.HasNext {
		next = out.Orders.PageInfo.End
	}
	return orders, next, nil
}

// PullOrders is the SDK's generic form (the scheduler uses shopify_sync.go's
// richer import; this keeps the SDK contract complete).
func (c shopifySDKConnector) PullOrders(ctx context.Context, cred map[string]string, req ConnectorPullRequest) (ConnectorOrderPage, error) {
	cred = shopifyLoginForWork(cred, "orders") // 386.2: the OMS app's login when it has one
	orders, next, err := c.PullShopifyOrders(ctx, cred, req.UpdatedAfter, req.Cursor)
	if err != nil {
		return ConnectorOrderPage{}, err
	}
	page := ConnectorOrderPage{NextCursor: next}
	for _, o := range orders {
		co := ConnectorOrder{ChannelOrderID: o.ID, CustomerName: strings.TrimSpace(o.FirstName + " " + o.LastName), CustomerPhone: o.Phone,
			ShippingAddress: o.Ship.Line(), ShippingState: o.Ship.Province, PaymentStatus: shopifyPaymentStatus(o)}
		for _, l := range o.Lines {
			co.Lines = append(co.Lines, ConnectorOrderLine{ChannelSKU: l.SKU, Quantity: l.Qty, UnitPrice: l.UnitPrice})
		}
		page.Orders = append(page.Orders, co)
	}
	return page, nil
}

// shopifyPaymentStatus is the ERP's payment status for a Shopify order: COD
// is collected on delivery; paid is confirmed.
func shopifyPaymentStatus(o ShopifyOrder) string {
	switch {
	case o.COD():
		return "COD"
	case o.Financial == "paid" || o.Financial == "partially_paid" || o.Financial == "partially_refunded":
		return "Confirmed"
	case o.Financial == "refunded" || o.Financial == "voided":
		return "Refunded"
	}
	return "Pending"
}

// --- stock -----------------------------------------------------------------------

const shopifyInventorySetMutation = `mutation set($input: InventorySetQuantitiesInput!) {
  inventorySetQuantities(input: $input) { userErrors { field message code } } }`

// 400.2: Shopify takes no quantity for an item it stocks at no such location.
const shopifyInventoryActivateMutation = `mutation activate($item: ID!, $loc: ID!) {
  inventoryActivate(inventoryItemId: $item, locationId: $loc) { inventoryLevel { id } userErrors { field message } } }`

type shopifyStockError struct {
	Field   []string `json:"field"`
	Message string   `json:"message"`
	Code    string   `json:"code"`
}

// PushInventory sets "available" quantities: ProductID is the variant's
// inventory item gid, LocationCode the Shopify location gid (shopify_sync.go
// builds them from the links and the location map). 250 per call, grouped.
func (shopifySDKConnector) PushInventory(ctx context.Context, cred map[string]string, updates []ConnectorInventoryUpdate) error {
	cred = shopifyLoginForWork(cred, "stock") // 386.2
	for start := 0; start < len(updates); start += 250 {
		end := start + 250
		if end > len(updates) {
			end = len(updates)
		}
		qs := make([]map[string]interface{}, 0, end-start)
		for _, u := range updates[start:end] {
			if u.ProductID == "" || u.LocationCode == "" {
				return fmt.Errorf("Shopify stock for %s needs its inventory item and location", u.ChannelSKU)
			}
			q := u.Quantity
			if q < 0 {
				q = 0
			}
			qs = append(qs, map[string]interface{}{"inventoryItemId": u.ProductID, "locationId": u.LocationCode, "quantity": q})
		}
		if err := shopifySetStock(ctx, cred, qs); err != nil {
			return err
		}
	}
	return nil
}

// shopifySetStock sends one group of quantities. When Shopify refuses some
// because the item is stocked at no such location (a product the ERP
// published, or one made in Shopify admin without stock there), it stocks
// those items there and sends the group once more (400.2).
func shopifySetStock(ctx context.Context, cred map[string]string, qs []map[string]interface{}) error {
	for try := 0; ; try++ {
		var out struct {
			Set struct {
				UserErrors []shopifyStockError `json:"userErrors"`
			} `json:"inventorySetQuantities"`
		}
		input := map[string]interface{}{"name": "available", "reason": "correction", "ignoreCompareQuantity": true, "quantities": qs}
		if err := shopifyGQL(ctx, cred, shopifyInventorySetMutation, map[string]interface{}{"input": input}, &out); err != nil {
			return err
		}
		errs := out.Set.UserErrors
		if len(errs) == 0 {
			return nil
		}
		missing := shopifyNotStocked(errs, len(qs))
		if try > 0 || len(missing) == 0 {
			ue := make([]shopifyUserError, len(errs))
			for i, e := range errs {
				ue[i] = shopifyUserError{Field: e.Field, Message: e.Message}
			}
			return shopifyUserErrors(ue, "the stock")
		}
		done := map[string]bool{}
		for _, i := range missing {
			item, _ := qs[i]["inventoryItemId"].(string)
			loc, _ := qs[i]["locationId"].(string)
			if done[item+" "+loc] {
				continue
			}
			done[item+" "+loc] = true
			if err := shopifyActivate(ctx, cred, item, loc); err != nil {
				return err
			}
		}
	}
}

// shopifyNotStocked is the quantities (by index) Shopify refused because the
// item is stocked at no such location; every one when such a refusal names
// no quantity.
func shopifyNotStocked(errs []shopifyStockError, n int) []int {
	var idx []int
	seen := map[int]bool{}
	for _, e := range errs {
		if e.Code != "ITEM_NOT_STOCKED_AT_LOCATION" && !strings.Contains(strings.ToLower(e.Message), "not stocked at the location") {
			continue
		}
		i := -1
		if len(e.Field) >= 3 && e.Field[1] == "quantities" {
			if v, err := strconv.Atoi(e.Field[2]); err == nil && v >= 0 && v < n {
				i = v
			}
		}
		if i < 0 {
			all := make([]int, n)
			for j := range all {
				all[j] = j
			}
			return all
		}
		if !seen[i] {
			seen[i] = true
			idx = append(idx, i)
		}
	}
	return idx
}

// shopifyActivate stocks one item at one location. A first send for a large
// catalogue can run into Shopify's rate limit: it waits and tries again.
func shopifyActivate(ctx context.Context, cred map[string]string, item, loc string) error {
	var out struct {
		A struct {
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"inventoryActivate"`
	}
	if err := shopifyGQLWait(ctx, cred, shopifyInventoryActivateMutation, map[string]interface{}{"item": item, "loc": loc}, &out); err != nil {
		return err
	}
	return shopifyUserErrors(out.A.UserErrors, "stocking an item at the location")
}

// shopifyGQLWait is shopifyGQL that waits and asks again, up to five times,
// while Shopify answers Throttled: these calls run one per item or product.
func shopifyGQLWait(ctx context.Context, cred map[string]string, query string, vars map[string]interface{}, out interface{}) error {
	for wait := 1; ; wait++ {
		err := shopifyGQL(ctx, cred, query, vars, out)
		if err == nil || wait >= 6 || !strings.Contains(err.Error(), "Throttled") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(wait) * time.Second):
		}
	}
}

// 400.4: every location, deactivated ones too, so a stock send can leave out
// a mapped location Shopify has since deactivated.
const shopifyAllLocationsQuery = `query { locations(first: 250, includeInactive: true) { edges { node { id name isActive } } } }`

// ListLocations lists the shop's locations, active or not.
func (shopifySDKConnector) ListLocations(ctx context.Context, cred map[string]string) ([]ShopifyLocation, error) {
	var out struct {
		Locations struct {
			Edges []struct {
				Node struct {
					ID     string `json:"id"`
					Name   string `json:"name"`
					Active bool   `json:"isActive"`
				} `json:"node"`
			} `json:"edges"`
		} `json:"locations"`
	}
	if err := shopifyGQLWait(ctx, cred, shopifyAllLocationsQuery, nil, &out); err != nil {
		return nil, err
	}
	locs := []ShopifyLocation{}
	for _, e := range out.Locations.Edges {
		locs = append(locs, ShopifyLocation{ID: e.Node.ID, Name: e.Node.Name, Active: e.Node.Active})
	}
	return locs, nil
}

// shopifyDeadLocations are the mapped locations Shopify no longer has active
// (deactivated or deleted), each named with its store for the message.
func shopifyDeadLocations(mapped map[string]string, locs []ShopifyLocation) map[string]string {
	known := map[string]ShopifyLocation{}
	for _, l := range locs {
		known[l.ID] = l
	}
	dead := map[string]string{}
	for id, store := range mapped {
		l, ok := known[id]
		if ok && l.Active {
			continue
		}
		name := id
		if ok && l.Name != "" {
			name = l.Name
		}
		dead[id] = fmt.Sprintf("%s (store %s)", name, store)
	}
	return dead
}

// ShopifyStockLevel is one variant's available quantity at one location.
type ShopifyStockLevel struct {
	InventoryItemID string `json:"inventory_item_id"`
	LocationID      string `json:"location_id"`
	Available       int    `json:"available"`
}

const shopifyLevelsQuery = `query levels($ids: [ID!]!) { nodes(ids: $ids) { ... on InventoryItem { id
  inventoryLevels(first: 50) { edges { node { location { id } quantities(names: ["available"]) { name quantity } } } } } } }`

// ReadStockLevels reads what Shopify shows as available for inventory items
// (99.4.2's mismatch report).
func (shopifySDKConnector) ReadStockLevels(ctx context.Context, cred map[string]string, itemIDs []string) ([]ShopifyStockLevel, error) {
	out := []ShopifyStockLevel{}
	for start := 0; start < len(itemIDs); start += 100 {
		end := start + 100
		if end > len(itemIDs) {
			end = len(itemIDs)
		}
		var res struct {
			Nodes []*struct {
				ID     string `json:"id"`
				Levels struct {
					Edges []struct {
						Node struct {
							Location struct {
								ID string `json:"id"`
							} `json:"location"`
							Quantities []struct {
								Name     string `json:"name"`
								Quantity int    `json:"quantity"`
							} `json:"quantities"`
						} `json:"node"`
					} `json:"edges"`
				} `json:"inventoryLevels"`
			} `json:"nodes"`
		}
		if err := shopifyGQL(ctx, cred, shopifyLevelsQuery, map[string]interface{}{"ids": itemIDs[start:end]}, &res); err != nil {
			return nil, err
		}
		for _, n := range res.Nodes {
			if n == nil {
				continue
			}
			for _, e := range n.Levels.Edges {
				lvl := ShopifyStockLevel{InventoryItemID: n.ID, LocationID: e.Node.Location.ID}
				for _, q := range e.Node.Quantities {
					if q.Name == "available" {
						lvl.Available = q.Quantity
					}
				}
				out = append(out, lvl)
			}
		}
	}
	return out, nil
}

// --- 99.6 status back to Shopify -----------------------------------------------------

const shopifyFulfilmentOrdersQuery = `query fo($id: ID!) { order(id: $id) { fulfillmentOrders(first: 20) { edges { node { id status
  lineItems(first: 100) { edges { node { id remainingQuantity lineItem { id sku } } } } } } } } }`

const shopifyFulfilmentCreateMutation = `mutation fulfil($fulfillment: FulfillmentInput!) {
  fulfillmentCreate(fulfillment: $fulfillment) { fulfillment { id status } userErrors { field message } } }`

const shopifyOrderCancelMutation = `mutation cancel($orderId: ID!, $reason: OrderCancelReason!, $refund: Boolean!, $restock: Boolean!, $notify: Boolean) {
  orderCancel(orderId: $orderId, reason: $reason, refund: $refund, restock: $restock, notifyCustomer: $notify) {
    orderCancelUserErrors { field message } } }`

const shopifyTagsAddMutation = `mutation tags($id: ID!, $tags: [String!]!) { tagsAdd(id: $id, tags: $tags) { userErrors { field message } } }`

func shopifyOrderGID(id string) string {
	if strings.HasPrefix(id, "gid://") {
		return id
	}
	return "gid://shopify/Order/" + id
}

// PushOrderStatus sends the ERP's step to Shopify: Shipped / Dispatched
// creates the fulfilment with carrier and tracking (a part shipment when
// Items name lines and quantities - by Shopify line id or SKU); Cancelled /
// Rejected cancels the order (stock back, no automatic refund); RTO tags it.
func (shopifySDKConnector) PushOrderStatus(ctx context.Context, cred map[string]string, u ConnectorStatusUpdate) error {
	cred = shopifyLoginForWork(cred, "orders") // 386.2
	orderGID := shopifyOrderGID(u.ChannelOrderID)
	switch strings.ToLower(strings.TrimSpace(u.Status)) {
	case "shipped", "dispatched", "fulfilled", "handed over":
		var fo struct {
			Order *struct {
				FOs struct {
					Edges []struct {
						Node struct {
							ID     string `json:"id"`
							Status string `json:"status"`
							Lines  struct {
								Edges []struct {
									Node struct {
										ID        string `json:"id"`
										Remaining int    `json:"remainingQuantity"`
										LineItem  struct {
											ID  string `json:"id"`
											SKU string `json:"sku"`
										} `json:"lineItem"`
									} `json:"node"`
								} `json:"edges"`
							} `json:"lineItems"`
						} `json:"node"`
					} `json:"edges"`
				} `json:"fulfillmentOrders"`
			} `json:"order"`
		}
		if err := shopifyGQL(ctx, cred, shopifyFulfilmentOrdersQuery, map[string]interface{}{"id": orderGID}, &fo); err != nil {
			return err
		}
		if fo.Order == nil {
			return fmt.Errorf("Shopify order %s was not found", u.ChannelOrderID)
		}
		want := map[string]int{} // line id or sku -> qty; empty = everything left
		for _, it := range u.Items {
			want[strings.ToLower(it.OrderItemID)] += it.Quantity
		}
		groups := []map[string]interface{}{}
		for _, e := range fo.Order.FOs.Edges {
			if st := strings.ToUpper(e.Node.Status); st != "OPEN" && st != "IN_PROGRESS" {
				continue
			}
			lines := []map[string]interface{}{}
			for _, le := range e.Node.Lines.Edges {
				n := le.Node
				qty := n.Remaining
				if len(want) > 0 {
					key := strings.ToLower(shopifyGIDNumber(n.LineItem.ID))
					q, ok := want[key]
					if !ok {
						key = strings.ToLower(n.LineItem.SKU)
						q, ok = want[key]
					}
					if !ok {
						continue
					}
					if q < qty {
						qty = q
					}
					want[key] -= qty
				}
				if qty > 0 {
					lines = append(lines, map[string]interface{}{"id": n.ID, "quantity": qty})
				}
			}
			if len(lines) > 0 {
				groups = append(groups, map[string]interface{}{"fulfillmentOrderId": e.Node.ID, "fulfillmentOrderLineItems": lines})
			}
		}
		if len(groups) == 0 {
			return nil // already fulfilled in Shopify
		}
		f := map[string]interface{}{"lineItemsByFulfillmentOrder": groups, "notifyCustomer": true}
		if u.TrackingNumber != "" || u.Carrier != "" {
			f["trackingInfo"] = map[string]interface{}{"number": u.TrackingNumber, "company": u.Carrier}
		}
		var out struct {
			Create struct {
				UserErrors []shopifyUserError `json:"userErrors"`
			} `json:"fulfillmentCreate"`
		}
		if err := shopifyGQL(ctx, cred, shopifyFulfilmentCreateMutation, map[string]interface{}{"fulfillment": f}, &out); err != nil {
			return err
		}
		return shopifyUserErrors(out.Create.UserErrors, "the fulfilment")
	case "cancelled", "canceled", OrderDecisionRejected:
		var out struct {
			Cancel struct {
				Errors []shopifyUserError `json:"orderCancelUserErrors"`
			} `json:"orderCancel"`
		}
		if err := shopifyGQL(ctx, cred, shopifyOrderCancelMutation, map[string]interface{}{"orderId": orderGID, "reason": "OTHER", "refund": false, "restock": true, "notify": true}, &out); err != nil {
			return err
		}
		return shopifyUserErrors(out.Cancel.Errors, "the cancellation")
	case "rto", "returned to origin":
		return shopifyAddTags(ctx, cred, orderGID, []string{"RTO"})
	case strings.ToLower(OrderDecisionAccepted):
		return shopifyAddTags(ctx, cred, orderGID, []string{"ERP accepted"})
	}
	return nil // a step Shopify has no word for
}

func shopifyAddTags(ctx context.Context, cred map[string]string, gid string, tags []string) error {
	var out struct {
		Add struct {
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"tagsAdd"`
	}
	if err := shopifyGQL(ctx, cred, shopifyTagsAddMutation, map[string]interface{}{"id": gid, "tags": tags}, &out); err != nil {
		return err
	}
	return shopifyUserErrors(out.Add.UserErrors, "the tag")
}

// --- 99.2.2 webhooks --------------------------------------------------------------

// ShopifyWebhookTopics are the topics the ERP listens to.
var ShopifyWebhookTopics = []string{"ORDERS_CREATE", "ORDERS_UPDATED", "ORDERS_CANCELLED", "REFUNDS_CREATE", "FULFILLMENTS_CREATE", "CHECKOUTS_CREATE", "CHECKOUTS_UPDATE", "APP_UNINSTALLED"}

const shopifyWebhooksQuery = `query { webhookSubscriptions(first: 100) { edges { node { id topic endpoint { __typename ... on WebhookHttpEndpoint { callbackUrl } } } } } }`

const shopifyWebhookCreateMutation = `mutation create($topic: WebhookSubscriptionTopic!, $sub: WebhookSubscriptionInput!) {
  webhookSubscriptionCreate(topic: $topic, webhookSubscription: $sub) { webhookSubscription { id } userErrors { field message } } }`

const shopifyWebhookDeleteMutation = `mutation del($id: ID!) { webhookSubscriptionDelete(id: $id) { userErrors { field message } } }`

// shopifyHooksAt lists the shop's webhook subscriptions pointing at callback
// (compared without its query string) and deletes them: how many went, and
// the error of any the shop refused to delete.
func shopifyHooksAt(ctx context.Context, cred map[string]string, callback string) (removed int, refused error, err error) {
	var list struct {
		Subs struct {
			Edges []struct {
				Node struct {
					ID       string `json:"id"`
					Topic    string `json:"topic"`
					Endpoint struct {
						CallbackURL string `json:"callbackUrl"`
					} `json:"endpoint"`
				} `json:"node"`
			} `json:"edges"`
		} `json:"webhookSubscriptions"`
	}
	if err := shopifyGQL(ctx, cred, shopifyWebhooksQuery, nil, &list); err != nil {
		return 0, nil, err
	}
	base := strings.SplitN(callback, "?", 2)[0]
	for _, e := range list.Subs.Edges {
		if strings.SplitN(e.Node.Endpoint.CallbackURL, "?", 2)[0] == base {
			var out struct {
				Delete struct {
					UserErrors []shopifyUserError `json:"userErrors"`
				} `json:"webhookSubscriptionDelete"`
			}
			if err := shopifyGQL(ctx, cred, shopifyWebhookDeleteMutation, map[string]interface{}{"id": e.Node.ID}, &out); err != nil {
				return removed, refused, err
			}
			if uerr := shopifyUserErrors(out.Delete.UserErrors, "removing the "+e.Node.Topic+" webhook"); uerr != nil {
				refused = uerr
				continue
			}
			removed++
		}
	}
	return removed, refused, nil
}

// DeregisterWebhooks (49.8.5) removes the subscriptions pointing at callback -
// Disconnect's cleanup at the shop; another app's are left alone.
func (shopifySDKConnector) DeregisterWebhooks(ctx context.Context, cred map[string]string, callback string) (int, error) {
	removed, refused, err := shopifyHooksAt(ctx, cred, callback)
	if err == nil {
		err = refused
	}
	return removed, err
}

// RegisterWebhooks points every topic at callback: subscriptions already on
// it are replaced ("Register again"), others' are left alone.
func (c shopifySDKConnector) RegisterWebhooks(ctx context.Context, cred map[string]string, callback string) ([]string, error) {
	return c.RegisterWebhookTopics(ctx, cred, callback, ShopifyWebhookTopics)
}

// RegisterWebhookTopics points these topics at callback for the app whose
// login this is; Shopify keeps each app's subscriptions apart (386.2).
func (shopifySDKConnector) RegisterWebhookTopics(ctx context.Context, cred map[string]string, callback string, topics []string) ([]string, error) {
	// A subscription the shop will not delete is replaced by the new one
	// anyway, so only a failed call stops the registration.
	if _, _, err := shopifyHooksAt(ctx, cred, callback); err != nil {
		return nil, err
	}
	done := []string{}
	for _, topic := range topics {
		var out struct {
			Create struct {
				UserErrors []shopifyUserError `json:"userErrors"`
			} `json:"webhookSubscriptionCreate"`
		}
		if err := shopifyGQL(ctx, cred, shopifyWebhookCreateMutation, map[string]interface{}{"topic": topic,
			"sub": map[string]interface{}{"callbackUrl": callback, "format": "JSON"}}, &out); err != nil {
			return done, err
		}
		if err := shopifyUserErrors(out.Create.UserErrors, "the "+topic+" webhook"); err != nil {
			return done, err
		}
		done = append(done, topic)
	}
	return done, nil
}

// --- 99.3 products ----------------------------------------------------------------

// ShopifyVariantInput is one ERP item as a Shopify variant.
type ShopifyVariantInput struct {
	SKU        string            `json:"sku"`
	Barcode    string            `json:"barcode"`
	Price      float64           `json:"price"`
	CompareAt  float64           `json:"compare_at"` // the MRP, shown struck through
	WeightGram float64           `json:"weight_g"`
	Options    map[string]string `json:"options"` // option name -> value (Colour -> Red)
	VariantGID string            `json:"variant_gid,omitempty"`
	// Metafields (Stage 146.5.1): this combination's PIM attribute values,
	// custom.<attribute_code>. Empty unless the PIM content setting is on.
	Metafields []ShopifyMetafield `json:"-"`
}

// ShopifyMetafield is one custom.<Key> text metafield (D13).
type ShopifyMetafield struct {
	Key   string
	Value string
	// Namespace and Type default to custom and single_line_text_field. The
	// product relations (146.5.12) are Shopify's own recommendation
	// metafields: a list of product references.
	Namespace string
	Type      string
}

// ShopifyProductInput is one ERP design (or a single item) as a product.
type ShopifyProductInput struct {
	ProductGID  string // set to update the linked product, never a duplicate
	Title       string
	Description string
	Vendor      string // the brand
	ProductType string
	HSN         string
	Archived    bool
	OptionOrder []string
	Variants    []ShopifyVariantInput
	// Stage 146.5.1: the approved PIM content, all empty unless the
	// shopify.publish_pim_content setting is on.
	Tags           []string
	SEOTitle       string
	SEODescription string
	Metafields     []ShopifyMetafield
}

// shopifyMetafieldInputs is the productSet metafields list: the HSN code the
// product always carried, then the PIM attribute metafields.
func shopifyMetafieldInputs(hsn string, extra []ShopifyMetafield) []map[string]interface{} {
	out := []map[string]interface{}{}
	if hsn != "" {
		out = append(out, map[string]interface{}{"namespace": "custom", "key": "hsn_code", "type": "single_line_text_field", "value": hsn})
	}
	for _, m := range extra {
		if m.Key == "" || (m.Key == "hsn_code" && m.Namespace == "") || strings.TrimSpace(m.Value) == "" {
			continue
		}
		out = append(out, map[string]interface{}{"namespace": firstNonEmpty(m.Namespace, "custom"), "key": m.Key,
			"type": firstNonEmpty(m.Type, "single_line_text_field"), "value": m.Value})
	}
	return out
}

const shopifyMetafieldDefinitionMutation = `mutation def($definition: MetafieldDefinitionInput!) {
  metafieldDefinitionCreate(definition: $definition) { createdDefinition { id } userErrors { field message code } } }`

// EnsureMetafieldDefinitions creates the custom.<key> definitions that are
// missing (ownerType PRODUCT or PRODUCTVARIANT); one that already exists is
// fine. Returns the keys that now exist.
func (shopifySDKConnector) EnsureMetafieldDefinitions(ctx context.Context, cred map[string]string, ownerType string, keys []string) ([]string, error) {
	done := []string{}
	for _, key := range keys {
		var out struct {
			Create struct {
				UserErrors []struct {
					Message string `json:"message"`
					Code    string `json:"code"`
				} `json:"userErrors"`
			} `json:"metafieldDefinitionCreate"`
		}
		def := map[string]interface{}{"name": key, "namespace": "custom", "key": key, "type": "single_line_text_field", "ownerType": ownerType}
		if err := shopifyGQL(ctx, cred, shopifyMetafieldDefinitionMutation, map[string]interface{}{"definition": def}, &out); err != nil {
			return done, err
		}
		for _, e := range out.Create.UserErrors {
			if e.Code == "TAKEN" {
				continue // already defined
			}
			return done, fmt.Errorf("shopify refused the field definition %s: %s", key, e.Message)
		}
		done = append(done, key)
	}
	return done, nil
}

const shopifyProductMediaQuery = `query media($id: ID!) { product(id: $id) { media(first: 100) { edges { node { id } } } } }`

// ProductMediaIDs lists a product's picture ids.
func (shopifySDKConnector) ProductMediaIDs(ctx context.Context, cred map[string]string, productGID string) ([]string, error) {
	var out struct {
		Product *struct {
			Media struct {
				Edges []struct {
					Node struct {
						ID string `json:"id"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"media"`
		} `json:"product"`
	}
	if err := shopifyGQL(ctx, cred, shopifyProductMediaQuery, map[string]interface{}{"id": productGID}, &out); err != nil {
		return nil, err
	}
	ids := []string{}
	if out.Product != nil {
		for _, e := range out.Product.Media.Edges {
			ids = append(ids, e.Node.ID)
		}
	}
	return ids, nil
}

const shopifyDeleteMediaMutation = `mutation delmedia($productId: ID!, $mediaIds: [ID!]!) {
  productDeleteMedia(productId: $productId, mediaIds: $mediaIds) { deletedMediaIds mediaUserErrors { field message } } }`

// DeleteProductMedia removes pictures so a changed set can be uploaded fresh.
func (shopifySDKConnector) DeleteProductMedia(ctx context.Context, cred map[string]string, productGID string, mediaIDs []string) error {
	if len(mediaIDs) == 0 {
		return nil
	}
	var out struct {
		Del struct {
			Errors []shopifyUserError `json:"mediaUserErrors"`
		} `json:"productDeleteMedia"`
	}
	if err := shopifyGQL(ctx, cred, shopifyDeleteMediaMutation, map[string]interface{}{"productId": productGID, "mediaIds": mediaIDs}, &out); err != nil {
		return err
	}
	return shopifyUserErrors(out.Del.Errors, "the old pictures")
}

const shopifyDeleteMetafieldsMutation = `mutation metafieldsDelete($metafields: [MetafieldIdentifierInput!]!) {
  metafieldsDelete(metafields: $metafields) { deletedMetafields { key } userErrors { field message } } }`

// DeleteProductMetafields removes a product's metafields by namespace and key
// (321.1). One the product does not have is not an error.
func (shopifySDKConnector) DeleteProductMetafields(ctx context.Context, cred map[string]string, productGID string, mfs []ShopifyMetafield) error {
	ids := []map[string]interface{}{}
	for _, m := range mfs {
		ids = append(ids, map[string]interface{}{"ownerId": productGID, "namespace": firstNonEmpty(m.Namespace, "custom"), "key": m.Key})
	}
	if productGID == "" || len(ids) == 0 {
		return nil
	}
	var out struct {
		Del struct {
			Errors []shopifyUserError `json:"userErrors"`
		} `json:"metafieldsDelete"`
	}
	if err := shopifyGQL(ctx, cred, shopifyDeleteMetafieldsMutation, map[string]interface{}{"metafields": ids}, &out); err != nil {
		return err
	}
	return shopifyUserErrors(out.Del.Errors, "the old metafields")
}

// ShopifyVariantLink is a variant as Shopify keeps it.
type ShopifyVariantLink struct {
	SKU             string `json:"sku"`
	Barcode         string `json:"barcode"`
	ProductGID      string `json:"product_gid"`
	VariantGID      string `json:"variant_gid"`
	InventoryItemID string `json:"inventory_item_id"`
	Price           float64
	CompareAt       float64
	Title           string // the variant's display name, read by ListVariants
}

const shopifyProductSetVariantsMutation = `mutation productSet($input: ProductSetInput!) {
  productSet(input: $input, synchronous: true) {
    product { id variants(first: 100) { edges { node { id sku barcode price compareAtPrice inventoryItem { id } } } } }
    userErrors { field message } } }`

func shopifyMoneyString(v float64) string { return strconv.FormatFloat(round2(v), 'f', 2, 64) }

// PublishShopifyProduct creates or updates a product with its options and
// variants (productSet: what is sent is what Shopify keeps - a variant left
// out is removed), and returns each variant's link.
func (shopifySDKConnector) PublishShopifyProduct(ctx context.Context, cred map[string]string, p ShopifyProductInput) (string, []ShopifyVariantLink, error) {
	input := map[string]interface{}{"title": p.Title, "descriptionHtml": p.Description, "status": "ACTIVE"}
	if p.Archived {
		input["status"] = "ARCHIVED"
	}
	if p.ProductGID != "" {
		input["id"] = p.ProductGID
	}
	if p.Vendor != "" {
		input["vendor"] = p.Vendor
	}
	if p.ProductType != "" {
		input["productType"] = p.ProductType
	}
	if mf := shopifyMetafieldInputs(p.HSN, p.Metafields); len(mf) > 0 {
		input["metafields"] = mf
	}
	if len(p.Tags) > 0 {
		input["tags"] = p.Tags
	}
	if p.SEOTitle != "" || p.SEODescription != "" {
		seo := map[string]interface{}{}
		if p.SEOTitle != "" {
			seo["title"] = p.SEOTitle
		}
		if p.SEODescription != "" {
			seo["description"] = p.SEODescription
		}
		input["seo"] = seo
	}
	options := p.OptionOrder
	if len(options) > 0 {
		opts := []map[string]interface{}{}
		for _, name := range options {
			seen := map[string]bool{}
			vals := []map[string]interface{}{}
			for _, v := range p.Variants {
				if val := v.Options[name]; val != "" && !seen[val] {
					seen[val] = true
					vals = append(vals, map[string]interface{}{"name": val})
				}
			}
			if len(vals) > 0 {
				opts = append(opts, map[string]interface{}{"name": name, "values": vals})
			}
		}
		input["productOptions"] = opts
	} else {
		input["productOptions"] = []map[string]interface{}{{"name": "Title", "values": []map[string]interface{}{{"name": "Default Title"}}}}
	}
	vars := []map[string]interface{}{}
	for _, v := range p.Variants {
		ov := []map[string]interface{}{}
		if len(options) == 0 {
			ov = append(ov, map[string]interface{}{"optionName": "Title", "name": "Default Title"})
		}
		for _, name := range options {
			if val := v.Options[name]; val != "" {
				ov = append(ov, map[string]interface{}{"optionName": name, "name": val})
			}
		}
		vi := map[string]interface{}{"optionValues": ov, "sku": v.SKU, "price": shopifyMoneyString(v.Price),
			"inventoryItem": map[string]interface{}{"tracked": true}}
		if v.VariantGID != "" {
			vi["id"] = v.VariantGID
		}
		if mf := shopifyMetafieldInputs("", v.Metafields); len(mf) > 0 {
			vi["metafields"] = mf
		}
		if v.Barcode != "" {
			vi["barcode"] = v.Barcode
		}
		if v.CompareAt > v.Price {
			vi["compareAtPrice"] = shopifyMoneyString(v.CompareAt)
		}
		if v.WeightGram > 0 {
			vi["inventoryItem"] = map[string]interface{}{"tracked": true, "measurement": map[string]interface{}{"weight": map[string]interface{}{"value": v.WeightGram, "unit": "GRAMS"}}}
		}
		vars = append(vars, vi)
	}
	input["variants"] = vars
	var out struct {
		Set struct {
			Product *struct {
				ID       string `json:"id"`
				Variants struct {
					Edges []struct {
						Node struct {
							ID        string `json:"id"`
							SKU       string `json:"sku"`
							Barcode   string `json:"barcode"`
							Price     string `json:"price"`
							CompareAt string `json:"compareAtPrice"`
							Item      struct {
								ID string `json:"id"`
							} `json:"inventoryItem"`
						} `json:"node"`
					} `json:"edges"`
				} `json:"variants"`
			} `json:"product"`
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"productSet"`
	}
	if err := shopifyGQL(ctx, cred, shopifyProductSetVariantsMutation, map[string]interface{}{"input": input}, &out); err != nil {
		return "", nil, err
	}
	if err := shopifyUserErrors(out.Set.UserErrors, "the product"); err != nil {
		return "", nil, err
	}
	if out.Set.Product == nil {
		return "", nil, fmt.Errorf("shopify did not return the product")
	}
	links := []ShopifyVariantLink{}
	for _, e := range out.Set.Product.Variants.Edges {
		n := e.Node
		price, _ := strconv.ParseFloat(n.Price, 64)
		cmp, _ := strconv.ParseFloat(n.CompareAt, 64)
		links = append(links, ShopifyVariantLink{SKU: n.SKU, Barcode: n.Barcode, ProductGID: out.Set.Product.ID, VariantGID: n.ID, InventoryItemID: n.Item.ID, Price: price, CompareAt: cmp})
	}
	return out.Set.Product.ID, links, nil
}

// 400.3: a product made through the API is on no sales channel, so the web
// shop does not show it. Its first publish puts it on the Online Store.
const shopifyPublicationsQuery = `query { publications(first: 50) { edges { node { id name } } } }`

const shopifyPublishablePublishMutation = `mutation show($id: ID!, $input: [PublicationInput!]!) {
  publishablePublish(id: $id, input: $input) { userErrors { field message } } }`

// ShowOnOnlineStore puts a product on the shop's Online Store. A shop with no
// Online Store (a headless shop) is left as it is.
func (shopifySDKConnector) ShowOnOnlineStore(ctx context.Context, cred map[string]string, productGID string) error {
	var pubs struct {
		Publications struct {
			Edges []struct {
				Node struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"node"`
			} `json:"edges"`
		} `json:"publications"`
	}
	if err := shopifyGQLWait(ctx, cred, shopifyPublicationsQuery, nil, &pubs); err != nil {
		return err
	}
	store := ""
	for _, e := range pubs.Publications.Edges {
		if e.Node.Name == "Online Store" {
			store = e.Node.ID
		}
	}
	if store == "" {
		return nil
	}
	var out struct {
		P struct {
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"publishablePublish"`
	}
	vars := map[string]interface{}{"id": productGID, "input": []map[string]interface{}{{"publicationId": store}}}
	if err := shopifyGQLWait(ctx, cred, shopifyPublishablePublishMutation, vars, &out); err != nil {
		return err
	}
	return shopifyUserErrors(out.P.UserErrors, "showing the product on the Online Store")
}

const shopifyVariantPricesMutation = `mutation prices($productId: ID!, $variants: [ProductVariantsBulkInput!]!) {
  productVariantsBulkUpdate(productId: $productId, variants: $variants) { userErrors { field message } } }`

// PushVariantPrices sends prices for one product's variants (99.3.3).
func (shopifySDKConnector) PushVariantPrices(ctx context.Context, cred map[string]string, productGID string, variants []ShopifyVariantLink) error {
	vs := shopifyVariantPriceInputs(variants) // 405.3: the bulk job's lines are the same
	var out struct {
		Upd struct {
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"productVariantsBulkUpdate"`
	}
	if err := shopifyGQL(ctx, cred, shopifyVariantPricesMutation, map[string]interface{}{"productId": productGID, "variants": vs}, &out); err != nil {
		return err
	}
	return shopifyUserErrors(out.Upd.UserErrors, "the prices")
}

const shopifyVariantsPageQuery = `query variants($after: String) { productVariants(first: 250, after: $after) {
  pageInfo { hasNextPage endCursor } edges { node { id sku barcode displayName price compareAtPrice product { id } inventoryItem { id } } } } }`

// ListVariants reads every variant in the shop (99.3.2's "Link existing
// Shopify products" matches them by SKU or barcode). At most 40 pages.
func (shopifySDKConnector) ListVariants(ctx context.Context, cred map[string]string) ([]ShopifyVariantLink, error) {
	out := []ShopifyVariantLink{}
	after := ""
	for page := 0; page < 40; page++ {
		vars := map[string]interface{}{}
		if after != "" {
			vars["after"] = after
		}
		var res struct {
			V struct {
				PageInfo struct {
					HasNext bool   `json:"hasNextPage"`
					End     string `json:"endCursor"`
				} `json:"pageInfo"`
				Edges []struct {
					Node struct {
						ID        string `json:"id"`
						SKU       string `json:"sku"`
						Barcode   string `json:"barcode"`
						Display   string `json:"displayName"`
						Price     string `json:"price"`
						CompareAt string `json:"compareAtPrice"`
						Product   struct {
							ID string `json:"id"`
						} `json:"product"`
						Item struct {
							ID string `json:"id"`
						} `json:"inventoryItem"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"productVariants"`
		}
		if err := shopifyGQL(ctx, cred, shopifyVariantsPageQuery, vars, &res); err != nil {
			return nil, err
		}
		for _, e := range res.V.Edges {
			n := e.Node
			price, _ := strconv.ParseFloat(n.Price, 64)
			cmp, _ := strconv.ParseFloat(n.CompareAt, 64)
			out = append(out, ShopifyVariantLink{SKU: n.SKU, Barcode: n.Barcode, ProductGID: n.Product.ID, VariantGID: n.ID, InventoryItemID: n.Item.ID, Price: price, CompareAt: cmp, Title: n.Display})
		}
		if !res.V.PageInfo.HasNext {
			break
		}
		after = res.V.PageInfo.End
	}
	return out, nil
}

// --- 99.7 payouts -------------------------------------------------------------------

// ShopifyPayout is one Shopify Payments payout and the orders in it.
type ShopifyPayout struct {
	ID       string              `json:"id"`
	IssuedAt time.Time           `json:"issued_at"`
	Status   string              `json:"status"`
	Net      float64             `json:"net"`
	Lines    []ShopifyPayoutLine `json:"lines"`
}

// ShopifyPayoutLine is one balance transaction: an order's charge or refund,
// with Shopify's fee.
type ShopifyPayoutLine struct {
	Type    string  `json:"type"`
	OrderID string  `json:"order_id"` // numeric
	Order   string  `json:"order"`    // "#1001"
	Amount  float64 `json:"amount"`
	Fee     float64 `json:"fee"`
	Net     float64 `json:"net"`
}

const shopifyPayoutsQuery = `query payouts($after: String) { shopifyPaymentsAccount { payouts(first: 20, after: $after, reverse: true) {
  pageInfo { hasNextPage endCursor } edges { node { id legacyResourceId issuedAt status net { amount } } } } } }`

const shopifyPayoutLinesQuery = `query lines($q: String!, $after: String) { shopifyPaymentsAccount { balanceTransactions(first: 100, after: $after, query: $q) {
  pageInfo { hasNextPage endCursor } edges { node { type amount { amount } fee { amount } net { amount } associatedOrder { id name } } } } } }`

type shopifyMoneyV2 struct {
	Amount string `json:"amount"`
}

func (m shopifyMoneyV2) f() float64 {
	v, _ := strconv.ParseFloat(m.Amount, 64)
	return v
}

// ReadPayouts reads payouts issued since (newest first, at most 60) with
// their transactions.
func (shopifySDKConnector) ReadPayouts(ctx context.Context, cred map[string]string, since time.Time) ([]ShopifyPayout, error) {
	out := []ShopifyPayout{}
	after := ""
	for page := 0; page < 3; page++ {
		vars := map[string]interface{}{}
		if after != "" {
			vars["after"] = after
		}
		var res struct {
			Acct *struct {
				Payouts struct {
					PageInfo struct {
						HasNext bool   `json:"hasNextPage"`
						End     string `json:"endCursor"`
					} `json:"pageInfo"`
					Edges []struct {
						Node struct {
							ID       string         `json:"id"`
							Legacy   string         `json:"legacyResourceId"`
							IssuedAt time.Time      `json:"issuedAt"`
							Status   string         `json:"status"`
							Net      shopifyMoneyV2 `json:"net"`
						} `json:"node"`
					} `json:"edges"`
				} `json:"payouts"`
			} `json:"shopifyPaymentsAccount"`
		}
		if err := shopifyGQL(ctx, cred, shopifyPayoutsQuery, vars, &res); err != nil {
			return nil, err
		}
		if res.Acct == nil {
			return out, nil // the shop does not use Shopify Payments
		}
		stop := false
		for _, e := range res.Acct.Payouts.Edges {
			n := e.Node
			if !since.IsZero() && n.IssuedAt.Before(since) {
				stop = true
				continue
			}
			out = append(out, ShopifyPayout{ID: firstNonEmpty(n.Legacy, shopifyGIDNumber(n.ID)), IssuedAt: n.IssuedAt, Status: strings.ToLower(n.Status), Net: n.Net.f()})
		}
		if stop || !res.Acct.Payouts.PageInfo.HasNext {
			break
		}
		after = res.Acct.Payouts.PageInfo.End
	}
	for i := range out {
		after := ""
		for page := 0; page < 10; page++ {
			vars := map[string]interface{}{"q": "payout_id:" + out[i].ID}
			if after != "" {
				vars["after"] = after
			}
			var res struct {
				Acct *struct {
					Tx struct {
						PageInfo struct {
							HasNext bool   `json:"hasNextPage"`
							End     string `json:"endCursor"`
						} `json:"pageInfo"`
						Edges []struct {
							Node struct {
								Type   string         `json:"type"`
								Amount shopifyMoneyV2 `json:"amount"`
								Fee    shopifyMoneyV2 `json:"fee"`
								Net    shopifyMoneyV2 `json:"net"`
								Order  *struct {
									ID   string `json:"id"`
									Name string `json:"name"`
								} `json:"associatedOrder"`
							} `json:"node"`
						} `json:"edges"`
					} `json:"balanceTransactions"`
				} `json:"shopifyPaymentsAccount"`
			}
			if err := shopifyGQL(ctx, cred, shopifyPayoutLinesQuery, vars, &res); err != nil {
				return nil, err
			}
			if res.Acct == nil {
				break
			}
			for _, e := range res.Acct.Tx.Edges {
				n := e.Node
				l := ShopifyPayoutLine{Type: strings.ToLower(n.Type), Amount: n.Amount.f(), Fee: n.Fee.f(), Net: n.Net.f()}
				if n.Order != nil {
					l.OrderID, l.Order = shopifyGIDNumber(n.Order.ID), n.Order.Name
				}
				out[i].Lines = append(out[i].Lines, l)
			}
			if !res.Acct.Tx.PageInfo.HasNext {
				break
			}
			after = res.Acct.Tx.PageInfo.End
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].IssuedAt.Before(out[b].IssuedAt) })
	return out, nil
}

const shopifyAssignedLocationQuery = `query loc($id: ID!) { order(id: $id) { fulfillmentOrders(first: 5) { edges { node { assignedLocation { location { id } } } } } } }`

// AssignedLocation is the Shopify location Shopify chose to fulfil an order
// from (D5: the ERP store mapped to it ships it), "" if none.
func (shopifySDKConnector) AssignedLocation(ctx context.Context, cred map[string]string, orderID string) (string, error) {
	var out struct {
		Order *struct {
			FOs struct {
				Edges []struct {
					Node struct {
						Assigned struct {
							Location *struct {
								ID string `json:"id"`
							} `json:"location"`
						} `json:"assignedLocation"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"fulfillmentOrders"`
		} `json:"order"`
	}
	if err := shopifyGQL(ctx, cred, shopifyAssignedLocationQuery, map[string]interface{}{"id": shopifyOrderGID(orderID)}, &out); err != nil {
		return "", err
	}
	if out.Order != nil {
		for _, e := range out.Order.FOs.Edges {
			if e.Node.Assigned.Location != nil && e.Node.Assigned.Location.ID != "" {
				return e.Node.Assigned.Location.ID, nil
			}
		}
	}
	return "", nil
}

const shopifyCreateMediaIDsMutation = `mutation media($productId: ID!, $media: [CreateMediaInput!]!) {
  productCreateMedia(productId: $productId, media: $media) { media { id } mediaUserErrors { field message } } }`

// UploadProductImages stages images and attaches them to a product,
// returning the new media ids in the images' order ("" for one that failed).
func (shopifySDKConnector) UploadProductImages(ctx context.Context, cred map[string]string, productGID string, images []ChannelImage) ([]string, error) {
	ids := make([]string, len(images))
	if len(images) == 0 {
		return ids, nil
	}
	staged := make([]map[string]interface{}, len(images))
	for i, img := range images {
		staged[i] = map[string]interface{}{"filename": img.Filename, "mimeType": img.MIMEType, "httpMethod": "POST", "resource": "IMAGE", "fileSize": strconv.Itoa(len(img.Bytes))}
	}
	var st struct {
		Create struct {
			Targets []struct {
				URL         string                     `json:"url"`
				ResourceURL string                     `json:"resourceUrl"`
				Parameters  []shopifyStagedTargetParam `json:"parameters"`
			} `json:"stagedTargets"`
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"stagedUploadsCreate"`
	}
	if err := shopifyGQL(ctx, cred, shopifyStagedUploadsCreateMutation, map[string]interface{}{"input": staged}, &st); err != nil {
		return ids, err
	}
	if err := shopifyUserErrors(st.Create.UserErrors, "the picture upload"); err != nil {
		return ids, err
	}
	if len(st.Create.Targets) != len(images) {
		return ids, fmt.Errorf("shopify staged %d of %d pictures", len(st.Create.Targets), len(images))
	}
	media := []map[string]interface{}{}
	order := []int{}
	for i, img := range images {
		t := st.Create.Targets[i]
		if err := putStagedUpload(ctx, t.URL, t.Parameters, img); err != nil {
			continue
		}
		media = append(media, map[string]interface{}{"originalSource": t.ResourceURL, "mediaContentType": "IMAGE", "alt": img.Filename})
		order = append(order, i)
	}
	if len(media) == 0 {
		return ids, fmt.Errorf("no picture could be uploaded")
	}
	var out struct {
		Create struct {
			Media []struct {
				ID string `json:"id"`
			} `json:"media"`
			Errors []shopifyUserError `json:"mediaUserErrors"`
		} `json:"productCreateMedia"`
	}
	if err := shopifyGQL(ctx, cred, shopifyCreateMediaIDsMutation, map[string]interface{}{"productId": productGID, "media": media}, &out); err != nil {
		return ids, err
	}
	for k, m := range out.Create.Media {
		if k < len(order) {
			ids[order[k]] = m.ID
		}
	}
	return ids, shopifyUserErrors(out.Create.Errors, "a picture")
}

const shopifyVariantMediaMutation = `mutation vm($productId: ID!, $variants: [ProductVariantsBulkInput!]!) {
  productVariantsBulkUpdate(productId: $productId, variants: $variants) { userErrors { field message } } }`

// AttachVariantImages gives variants their own picture (variant gid ->
// media id). Shopify may still be processing a new picture; a refusal is
// returned for the caller to note, never fatal to the publish.
func (shopifySDKConnector) AttachVariantImages(ctx context.Context, cred map[string]string, productGID string, media map[string]string) error {
	vs := []map[string]interface{}{}
	for variant, mediaID := range media {
		if variant != "" && mediaID != "" {
			vs = append(vs, map[string]interface{}{"id": variant, "mediaId": mediaID})
		}
	}
	if len(vs) == 0 {
		return nil
	}
	var out struct {
		Upd struct {
			UserErrors []shopifyUserError `json:"userErrors"`
		} `json:"productVariantsBulkUpdate"`
	}
	if err := shopifyGQL(ctx, cred, shopifyVariantMediaMutation, map[string]interface{}{"productId": productGID, "variants": vs}, &out); err != nil {
		return err
	}
	return shopifyUserErrors(out.Upd.UserErrors, "the variant pictures")
}
