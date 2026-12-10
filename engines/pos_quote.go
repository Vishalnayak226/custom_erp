package engines

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 47.2 - the server-authoritative POS quote (audit findings A-02/A-38).
//
// Before this file, a POS line's sale price and cost price came from exactly
// one place: the browser. public/app.js pushed every cart line as
// `{ salePrice: 0, costPrice: 0 }` and let the cashier type both, and
// handleCheckout decided whether the sale needed manager approval by reading a
// THIRD, unrelated client field - discount_pct. Nothing tied those three
// numbers together, so the same money could be rung up two ways: declared as a
// discount (gated on approval) or silently as a low price with discount_pct=0
// (not gated), delivering identical figures to the till, to inventory and to
// the GL. Cost was worse: whatever the client said went straight to COGS.
//
// ResolvePOSQuote is now the ONLY thing that decides what a POS line costs.
// Every price it returns comes from tenant master data - an approved
// PriceListVersion (Stage 37.6.4's effective-dated resolver, which had no
// production caller until this stage), the Item's own sale_price/mrp, or an
// explicitly approved POSPriceOverride - and it is re-resolved inside
// checkout, so a stale or tampered browser payload cannot influence the
// receipt, the GST return, the revenue posting or the approval decision.
//
// Deliberately NOT in this file: cost. See ResolveQuoteUnitCostPaise below -
// cost never travels on a quote, because a quote is what the cashier's screen
// renders, and 47.2.2's acceptance line is "Cashier never receives margin/cost
// fields."

// Price sources, in the precedence order ResolvePOSQuote applies them. The
// string is stored on the cart line and shown in evidence, so a later dispute
// can say exactly WHY a line was priced the way it was.
const (
	// PriceSourceOverride - an approved POSPriceOverride for this cart+SKU
	// (47.2.3). Beats every master price by construction: it is the only
	// mechanism by which a human may deviate from master data at all.
	PriceSourceOverride = "override"
	// PriceSourceContractList - the customer's own contract price list
	// (Customer.price_list_code).
	PriceSourceContractList = "contract_price_list"
	// PriceSourceDefaultList - the tenant/channel default price list
	// (setting pos.default_price_list).
	PriceSourceDefaultList = "default_price_list"
	// PriceSourceItemMaster - Item.sale_price.
	PriceSourceItemMaster = "item_sale_price"
	// PriceSourceItemMRP - Item.mrp, when no sale price is configured. Still
	// server-side master data, so still authoritative.
	PriceSourceItemMRP = "item_mrp"
	// PriceSourceCashierEntered - NOTHING on the server prices this SKU, and
	// pos.pricing_mode is 'assisted', so the operator's own typed figure is
	// used. This is the one source the server cannot verify, which is exactly
	// why QuoteResult.HasUnverifiedPrice is set for it and why checkout routes
	// such a cart through discount approval whenever the tenant has configured
	// one. In 'strict' mode this source cannot occur - the line is rejected.
	PriceSourceCashierEntered = "cashier_entered"
	// PriceSourceItemTypeFree - the item's type sells at zero price (Gift,
	// Free With Item; Stage 60.4). Master data, so authoritative; no override
	// or price list can make it chargeable.
	PriceSourceItemTypeFree = "item_type_free"
	// PriceSourceGWP - a promo-only gift (Stage 72.7) given free under a Gift
	// With Purchase offer; QuoteLine.PromotionRef names the offer.
	PriceSourceGWP = "gwp_offer"
)

// Pricing modes (setting pos.pricing_mode).
const (
	// PricingModeAssisted accepts an operator-typed price for a SKU the tenant
	// has not priced anywhere, and records it as unverified. Default, because
	// every tenant that exists today prices entirely at the till - making
	// strict the default would stop every one of them selling.
	PricingModeAssisted = "assisted"
	// PricingModeStrict refuses to sell anything the server cannot price.
	PricingModeStrict = "strict"
)

// quoteValidity is how long a quote's version is honoured before checkout
// treats it as stale on age alone (47.2.4). Short: a quote is a screenful of
// prices a cashier is looking at right now, not a document.
const quoteValidity = 30 * time.Minute

// QuoteLineRequest is one line of what the client is ASKING for - a selection,
// never an assertion. Note what is absent: no sale price, no cost price, no
// discount, no tax. FallbackUnitPrice is the operator's typed figure and is
// consulted for one case only (assisted mode, no server price at all).
type QuoteLineRequest struct {
	Sku               string  `json:"sku"`
	Qty               int     `json:"qty"`
	FallbackUnitPrice float64 `json:"unit_price,omitempty"`
	// Stage 94.6 (D2): the MRP the cashier picked when the SKU is on the
	// shelf at two MRPs, and the code that was scanned (a receipt-date
	// barcode names its receipt, so its MRP). Both are checked against the
	// batches on the shelf, never taken on trust.
	MRP     float64 `json:"mrp,omitempty"`
	Barcode string  `json:"barcode,omitempty"`
	// Stage 148.1: the pieces or lot the cashier scanned.
	SerialNos []string `json:"serial_nos,omitempty"`
	BatchNo   string   `json:"batch_no,omitempty"`
}

// QuoteRequest is the full set of selection inputs 47.2.1 names: item,
// location, customer/contract/price list, channel, quantity, date/time,
// currency, tax basis and eligible promotions.
type QuoteRequest struct {
	CartNumber  string             `json:"cart_number"`
	Location    string             `json:"location"`
	CustomerID  string             `json:"customer_id"`
	Channel     string             `json:"channel"`
	Currency    string             `json:"currency"`
	Interstate  bool               `json:"interstate"`
	CouponCodes []string           `json:"coupon_codes"`
	Lines       []QuoteLineRequest `json:"items"`
	// SkipOffers (item 358.2): automatic offers the cashier removed.
	SkipOffers []string `json:"skip_offers,omitempty"`
	// RedeemPoints (Stage 73.1.5) is the points the cashier wants this bill
	// to take; the quote prices them and caps them at what the bill allows.
	RedeemPoints int `json:"redeem_points"`
	// ManualDiscountPct / ManualDiscountAmount (Stage 85.E7, 77.13): the
	// cashier's own bill discount, as a % or an amount, applied after the
	// offers and vouchers.
	ManualDiscountPct    float64 `json:"manual_discount_pct"`
	ManualDiscountAmount float64 `json:"manual_discount_amount"`
	// B2B (ask 215.3) is the buyer block of a B2B bill: shipped to another
	// state it makes the bill inter-state, so the running total shows IGST.
	B2B *POSB2BBuyer `json:"b2b,omitempty"`
	// AsOf lets a backdated or offline-replayed sale price against the rules
	// that were in force when it happened. Zero means "now".
	AsOf time.Time `json:"-"`
}

// QuoteLoyalty (Stage 73.1.5) is the points side of a bill, priced here at
// the tenant's own point value - the screen used to assume 1 point = Rs 1 and
// work the total out itself. MaxPoints is the most this bill can take (the
// balance, or the net bill at the point value, whichever is smaller); Points
// is the cashier's ask capped at it, Value what those points pay, and the
// Needs* fields what the redemption controls (73.1.4) will ask for first.
type QuoteLoyalty struct {
	Balance       int `json:"balance"`
	ValuePerPoint int `json:"value_per_point"`
	// ValuePaisePerPoint is the exact value (a point may be worth under Rs 1);
	// EligibleNet is the part of the bill points may pay for (Stage 146.2.3).
	ValuePaisePerPoint int64   `json:"value_paise_per_point"`
	EligibleNet        float64 `json:"eligible_net"`
	Limited            bool    `json:"limited,omitempty"`
	MaxPoints          int     `json:"max_points"`
	Points             int     `json:"points"`
	Value              float64 `json:"value"`
	NeedsOTP           bool    `json:"needs_otp,omitempty"`
	NeedsApproval      bool    `json:"needs_approval,omitempty"`
	ApproverRole       string  `json:"approver_role,omitempty"`
	// 146.2: what this bill will earn (base + bonus), for the till preview;
	// EarnBlocked is why a blocked member earns nothing.
	EarnPoints  int    `json:"earn_points,omitempty"`
	EarnBlocked string `json:"earn_blocked,omitempty"`
}

// QuoteLine is one priced line. Every monetary field on it was computed here,
// on the server, from tenant master data.
type QuoteLine struct {
	Sku string `json:"sku"`
	Qty int    `json:"qty"`
	// Stage 148.1: the pieces or lot the cashier scanned, carried to the cart.
	SerialNos []string `json:"serial_nos,omitempty"`
	BatchNo   string   `json:"batch_no,omitempty"`
	// UnitPrice is what this line is actually charged at, GST inclusive
	// (this codebase's sale-side rate convention - see ComputeGSTForLines).
	UnitPrice float64 `json:"unit_price"`
	// ReferencePrice is what master data says the line is worth WITHOUT any
	// override - the denominator of the discount the approval gate keys on.
	ReferencePrice float64 `json:"reference_price"`
	MRP            float64 `json:"mrp,omitempty"`
	// MRPChoices (Stage 94.6) lists the MRPs this SKU is on the shelf at when
	// there are two or more and none was picked - the till asks which.
	MRPChoices    []float64 `json:"mrp_choices,omitempty"`
	LineTotal     float64   `json:"line_total"`
	PriceSource   string    `json:"price_source"`
	PriceListCode string    `json:"price_list_code,omitempty"`
	OverrideID    string    `json:"override_id,omitempty"`
	// DiscountPct is this line's own deviation below ReferencePrice, 0 when
	// the line is charged at (or above) master price.
	DiscountPct float64 `json:"discount_pct"`
	// Stage 72: PromotionRef is the Gift With Purchase offer that authorised a
	// promo-only line; NotStocked marks a line whose item keeps no stock
	// (service, non-stock); BillMode is set when the item stays off the
	// customer's bill.
	PromotionRef string `json:"promotion_ref,omitempty"`
	NotStocked   bool   `json:"not_stocked,omitempty"`
	BillMode     string `json:"bill_mode,omitempty"`
	// Stage 73.1.1: OfferShare is this line's part of the bill's offer
	// discount and NetTotal = LineTotal - OfferShare, the value the customer
	// is charged for the line. GST is backed out of NetTotal, not LineTotal.
	OfferShare float64 `json:"offer_share"`
	NetTotal   float64 `json:"net_total"`
	// BillShare (ask 215.5) is the part of OfferShare that is the cashier's
	// bill discount; OfferShare - BillShare is the offers' and vouchers'.
	// OfferShare stays the whole, so GST, the ledger and returns are unchanged.
	// The item discount is the line's own: (ReferencePrice - UnitPrice) x Qty.
	BillShare float64 `json:"bill_share,omitempty"`
	// NoPoints (Stage 146.2.3): this line cannot be paid with points.
	NoPoints bool `json:"no_points,omitempty"`
	// BelowCost (item 273.4): sold below its cost; set only while
	// pos.below_cost_sale is on. The flag, never the cost. Not signed.
	BelowCost bool `json:"below_cost,omitempty"`
}

// QuoteResult is the whole authoritative answer: what the receipt says, what
// GST is filed on, what revenue is booked at, and what the approval gate
// decides from. One computation, four consumers - the same reason
// FinalizePOSCheckout reads the stored cart rather than taking totals as
// parameters.
type QuoteResult struct {
	QuoteID string `json:"quote_id"`
	// Version is an HMAC digest of this quote's full priced content, keyed
	// with the server's own signing secret. It is both the rule/price version
	// 47.2.1 asks for and the tamper-evident identity: a client cannot mint a
	// version for prices the server did not produce, and any change to any
	// input (a superseded price list, an edited item price, a new offer, a
	// revoked override) produces a different one, which is what makes
	// checkout's staleness check in 47.2.4 exact rather than heuristic.
	Version   string    `json:"quote_version"`
	IssuedAt  time.Time `json:"issued_at"`
	ExpiresAt time.Time `json:"expires_at"`

	Location   string `json:"location"`
	CustomerID string `json:"customer_id,omitempty"`
	Channel    string `json:"channel,omitempty"`
	Currency   string `json:"currency"`
	Interstate bool   `json:"interstate"`
	// PlaceOfSupply (ask 215.3) is the state code a B2B bill is supplied in.
	PlaceOfSupply string `json:"place_of_supply,omitempty"`

	Lines []QuoteLine `json:"lines"`

	// Subtotal is the sum of line totals at charged prices; ReferenceSubtotal
	// the same at master prices. Their difference is the manual money.
	Subtotal          float64 `json:"subtotal"`
	ReferenceSubtotal float64 `json:"reference_subtotal"`
	// ManualDiscountPct is (ReferenceSubtotal - Subtotal) / ReferenceSubtotal,
	// as a percentage - the server's own answer to "how far below master price
	// is this cart being sold?", which is what the discount-approval gate now
	// keys on instead of the client's discount_pct field. THIS IS THE A-02
	// FIX: it is derived from the money actually charged, so declaring a
	// discount honestly and hiding it in the unit price produce the identical
	// number and therefore the identical approval requirement.
	ManualDiscountPct float64 `json:"manual_discount_pct"`

	AppliedOffers []AppliedOffer `json:"applied_offers"`
	OfferDiscount float64        `json:"offer_discount"`
	// ItemDiscount and BillDiscount (ask 215.5) are the three discounts kept
	// apart: the lines' own cuts below their list price, and the cashier's bill
	// discount (also inside OfferDiscount, which is everything after the
	// charged price). Offers alone are OfferDiscount - BillDiscount.
	ItemDiscount   float64  `json:"item_discount,omitempty"`
	BillDiscount   float64  `json:"bill_discount,omitempty"`
	UnmatchedCodes []string `json:"unmatched_coupon_codes,omitempty"`
	// CouponMessages (Stage 73.2.10): why a code that IS an issued voucher
	// cannot be used on this bill (expired, used up, another customer's).
	CouponMessages map[string]string `json:"coupon_messages,omitempty"`

	GSTBreakdown GSTBreakdown `json:"gst_breakdown"`

	// Warnings (168.5): things to tell the cashier that do not stop the sale.
	// Not part of the signed version.
	Warnings []string `json:"warnings,omitempty"`

	// Total is what the customer owes before loyalty redemption, which is
	// applied at finalization because it burns a real balance. Stage 94.15: to
	// the whole rupee; RoundOff is the round-off line that got it there.
	Total    float64 `json:"total"`
	RoundOff float64 `json:"round_off"`
	// Stage 73.1.5: Loyalty is set whenever the cart has a customer, and
	// AmountDue = Total - Loyalty.Value is what the till asks the customer for
	// (before any gift card).
	Loyalty   *QuoteLoyalty `json:"loyalty,omitempty"`
	AmountDue float64       `json:"amount_due"`

	// HasUnverifiedPrice is true when any line fell through to
	// PriceSourceCashierEntered. Checkout treats such a cart as needing
	// approval whenever the tenant has configured ANY POSCart approval rule:
	// the server cannot check a price it has no reference for, so a human
	// must. A tenant with no rule configured is unaffected, which is exactly
	// today's behaviour for them.
	HasUnverifiedPrice bool     `json:"has_unverified_price"`
	UnpricedSKUs       []string `json:"unpriced_skus,omitempty"`

	// Stage 72.4/72.7: the gifts this cart has earned (the till prompts for
	// them), and - filled by the /pos/quote handler only - the packaging each
	// line consumes with the choices the cashier may switch to, plus any
	// component the store is short of. Not part of the signed version: none
	// of it changes what the customer pays.
	Gifts              []EligibleGift        `json:"gifts,omitempty"`
	Packaging          []ConsumptionLine     `json:"packaging,omitempty"`
	PackagingShortages []ConsumptionShortage `json:"packaging_shortages,omitempty"`
}

// ResolvePOSQuote prices a cart from tenant master data alone.
//
// It is called from three places and must return the same answer for the same
// inputs in all three: the /pos/quote endpoint the cashier's screen renders
// from, checkout's own re-resolution (so a stale browser cannot influence the
// sale), and the price-override command (so an override is judged against the
// same reference price the sale will be).
func ResolvePOSQuote(tenantID string, req QuoteRequest) (*QuoteResult, error) {
	if len(req.Lines) == 0 {
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "items", Message: "a quote needs at least one line"}
	}
	asOf := req.AsOf
	if asOf.IsZero() {
		asOf = time.Now()
	}
	asOfDate := asOf.Format("2006-01-02")

	currency := strings.TrimSpace(req.Currency)
	if currency == "" {
		currency = GetSettingString(tenantID, SettingKeyFunctionalCurrency)
		if currency == "" {
			currency = "INR"
		}
	}

	mode := GetSettingString(tenantID, "pos.pricing_mode")
	if mode != PricingModeStrict {
		mode = PricingModeAssisted
	}

	contractList := customerPriceListCode(tenantID, req.CustomerID)
	defaultList := strings.TrimSpace(GetSettingString(tenantID, "pos.default_price_list"))
	overrides := approvedPriceOverrides(tenantID, req.CartNumber)
	freeItems, err := resolveFreeItemLines(tenantID, req.Lines)
	if err != nil {
		return nil, err
	}
	placeOfSupply := ""
	if req.B2B != nil && strings.TrimSpace(req.B2B.GSTIN) != "" {
		placeOfSupply, req.Interstate = POSB2BPlaceOfSupply(tenantID, req.Location, req.B2B)
	}

	result := &QuoteResult{
		QuoteID:    NewDocIDCompact("POSQ"),
		IssuedAt:   asOf.UTC(),
		ExpiresAt:  asOf.UTC().Add(quoteValidity),
		Location:   req.Location,
		CustomerID: req.CustomerID,
		Channel:    req.Channel,
		Currency:   currency,
		Interstate: req.Interstate,
		Lines:      make([]QuoteLine, 0, len(req.Lines)),

		PlaceOfSupply: placeOfSupply,
	}

	for _, in := range req.Lines {
		sku := strings.TrimSpace(in.Sku)
		if sku == "" || in.Qty <= 0 {
			return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "items",
				Message: fmt.Sprintf("every quote line needs a SKU and a positive quantity (sku=%q, qty=%d)", in.Sku, in.Qty)}
		}

		// Stage 72.2: what the item may do at the till (blueprint 14.1).
		policy, itemData, known := ItemPolicyForSKU(tenantID, sku)
		if known {
			if err := posSellabilityGate(tenantID, req.CartNumber, req.Location, sku, itemData, policy); err != nil {
				return nil, err
			}
			warn, err := lifecycleSale(tenantID, sku, itemData, BusinessToday()) // 168.5
			if err != nil {
				return nil, err
			}
			if warn != "" {
				result.Warnings = append(result.Warnings, warn)
			}
		}
		promoOnly := known && policy.Sellability == SellPromoOnly

		itemPrice, itemMRP := itemMasterPrices(tenantID, sku)

		// Reference price: what master data says this line is worth, ignoring
		// any override. Precedence is contract list, then default list, then
		// the item's own sale price, then its MRP.
		reference, refSource, refList := 0.0, "", ""
		if contractList != "" {
			if p, found, _ := ResolvePriceForSKU(tenantID, contractList, sku, asOfDate); found && p > 0 {
				reference, refSource, refList = p, PriceSourceContractList, contractList
			}
		}
		if reference == 0 && defaultList != "" {
			if p, found, _ := ResolvePriceForSKU(tenantID, defaultList, sku, asOfDate); found && p > 0 {
				reference, refSource, refList = p, PriceSourceDefaultList, defaultList
			}
		}
		if reference == 0 && itemPrice > 0 {
			reference, refSource = itemPrice, PriceSourceItemMaster
		}
		if reference == 0 && itemMRP > 0 {
			reference, refSource = itemMRP, PriceSourceItemMRP
		}
		// Stage 94.6 (D2): the MRP printed on the stock being sold - the
		// price when the item sells at MRP, and a ceiling on any other price.
		var mrpChoices []float64
		if known && policy.Tracked() {
			var shelfMRP float64
			if shelfMRP, mrpChoices = resolveLineBatchMRP(tenantID, req.Location, sku, in); shelfMRP > 0 {
				itemMRP = shelfMRP
				if refSource == PriceSourceItemMRP || reference == 0 {
					reference, refSource = shelfMRP, PriceSourceItemMRP
				} else if reference > shelfMRP {
					reference = shelfMRP
				}
			}
		}

		if reference > 0 { // 168.7: a running markdown plan lowers the reference, never the item master
			if p, ok := MarkdownPrice(tenantID, sku, req.Location, asOfDate, reference); ok {
				reference = p
			}
		}

		line := QuoteLine{Sku: sku, Qty: in.Qty, MRP: itemMRP, MRPChoices: mrpChoices, PriceListCode: refList, SerialNos: in.SerialNos, BatchNo: in.BatchNo}
		if known {
			line.NotStocked = !policy.Tracked()
			if policy.BillMode == BillHidden {
				line.BillMode = BillHidden
			}
		}

		switch {
		case freeItems[sku] || promoOnly:
			// A promo-only item is always given free of charge; whether this
			// cart has earned it is checked once the offers are known.
			// Stage 60.4: a zero-price item type is free, not discounted - its
			// reference is 0 too, so it never reads as a 100% manual discount.
			line.PriceListCode = ""
			line.PriceSource = PriceSourceItemTypeFree
		case reference > 0:
			line.ReferencePrice = round2(reference)
			line.UnitPrice = line.ReferencePrice
			line.PriceSource = refSource
		case mode == PricingModeStrict:
			// 47.2.2: strict tenants do not sell what they have not priced.
			return nil, &ValidationError{Code: "MASTER-0047", SubFor: sku,
				Message: fmt.Sprintf("no server-side price is configured for %q - set the item's Sale Price, or add it to an approved price list, before it can be sold (pos.pricing_mode is 'strict')", sku)}
		default:
			// Assisted: the operator's figure, recorded for what it is.
			if in.FallbackUnitPrice <= 0 {
				return nil, &ValidationError{Code: "MASTER-0047", SubFor: sku,
					Message: fmt.Sprintf("no server-side price is configured for %q and no price was entered for it", sku)}
			}
			line.UnitPrice = round2(in.FallbackUnitPrice)
			line.ReferencePrice = line.UnitPrice
			line.PriceSource = PriceSourceCashierEntered
			result.HasUnverifiedPrice = true
			result.UnpricedSKUs = append(result.UnpricedSKUs, sku)
		}

		// 47.2.3: an approved override replaces the charged price but never
		// the reference - so the deviation stays visible in the totals, in the
		// receipt and in the evidence, rather than being absorbed silently.
		if ov, ok := overrides[sku]; ok && !freeItems[sku] && !promoOnly {
			line.UnitPrice = round2(ov.price)
			line.OverrideID = ov.id
			line.PriceSource = PriceSourceOverride
		}

		if line.ReferencePrice > 0 && line.UnitPrice < line.ReferencePrice {
			line.DiscountPct = round2((line.ReferencePrice - line.UnitPrice) / line.ReferencePrice * 100)
			result.ItemDiscount += (line.ReferencePrice - line.UnitPrice) * float64(in.Qty)
		}
		line.LineTotal = round2(line.UnitPrice * float64(in.Qty))

		result.Subtotal += line.LineTotal
		result.ReferenceSubtotal += round2(line.ReferencePrice * float64(in.Qty))
		result.Lines = append(result.Lines, line)
	}

	result.Subtotal = round2(result.Subtotal)
	result.ReferenceSubtotal = round2(result.ReferenceSubtotal)
	result.ItemDiscount = round2(result.ItemDiscount)
	if result.ReferenceSubtotal > 0 && result.Subtotal < result.ReferenceSubtotal {
		result.ManualDiscountPct = round2((result.ReferenceSubtotal - result.Subtotal) / result.ReferenceSubtotal * 100)
	}

	// GST and offers are both computed from the RESOLVED prices, never the
	// requested ones - this is what makes the receipt, the GST return and the
	// revenue posting agree with each other by construction.
	//
	// Stage 73.1.1: offers first, then GST on what is left. A discount given
	// at the time of supply and shown on the bill is not part of the value of
	// supply, so tax is backed out of each line's net total; before this the
	// tax was worked out on the list price and the offer never reached the GL.
	offerLines := make([]OfferCartLine, len(result.Lines))
	for i, l := range result.Lines {
		offerLines[i] = OfferCartLine{Sku: l.Sku, Qty: l.Qty, SalePrice: l.UnitPrice}
	}

	offerEval, err := EvaluatePOSOffers(tenantID, OfferEvaluationInput{
		Lines:       offerLines,
		CustomerID:  req.CustomerID,
		CouponCodes: req.CouponCodes,
		Location:    req.Location,   // 215.8: an offer's stores
		CartNumber:  req.CartNumber, // 215.8: this bill never counts against a use limit
		SkipOffers:  req.SkipOffers, // 358.2
	})
	if err != nil {
		return nil, err
	}
	result.AppliedOffers = offerEval.Applied
	result.OfferDiscount = offerEval.TotalDiscount
	result.UnmatchedCodes = offerEval.UnmatchedCodes
	result.Gifts = offerEval.Gifts
	if err := authorizePromoLines(tenantID, req, result); err != nil {
		return nil, err
	}
	applyTillVoucher(tenantID, req.CustomerID, result, offerEval)
	applyManualDiscount(req, result, offerEval)

	gstLines := make([]GSTLineInput, len(result.Lines))
	for i := range result.Lines {
		l := &result.Lines[i]
		if i < len(offerEval.LineDiscounts) {
			l.OfferShare = offerEval.LineDiscounts[i]
		}
		l.NetTotal = round2(l.LineTotal - l.OfferShare)
		unitNet := 0.0
		if l.Qty > 0 {
			unitNet = l.NetTotal / float64(l.Qty)
		}
		gstLines[i] = GSTLineInput{Sku: l.Sku, Qty: l.Qty, UnitRate: unitNet}
	}
	breakdown, err := ComputeGSTForLines(tenantID, gstLines, req.Interstate)
	if err != nil {
		return nil, err
	}
	result.GSTBreakdown = breakdown
	markBelowCostLines(tenantID, result) // 273.4

	result.Total = round2(result.Subtotal - result.OfferDiscount)
	if result.Total < 0 {
		result.Total = 0
	}
	// Stage 94.15: the bill is paid to the whole rupee; finalization rounds the
	// same net the same way and books RoundOff to 5280.
	result.Total, result.RoundOff = RoundToRupee(result.Total)
	result.AmountDue = result.Total
	if strings.TrimSpace(req.CustomerID) != "" {
		eligible, err := markNoPointsLines(tenantID, result)
		if err != nil {
			return nil, err
		}
		loyalty, err := quoteLoyalty(tenantID, req.CustomerID, req.RedeemPoints, result.Total, eligible)
		if err != nil {
			return nil, err
		}
		previewLoyaltyEarn(tenantID, req.CustomerID, req.Location, result, loyalty) // 146.2
		result.Loyalty = loyalty
		result.AmountDue = round2(result.Total - loyalty.Value)
	}

	result.Version = signQuoteVersion(tenantID, result)
	return result, nil
}

// applyTillVoucher (Stage 73.2.10) tries the coupon codes no offer claimed as
// issued vouchers. The first usable one is applied after the offers, on what
// they left, shared across the lines by their remaining value exactly like an
// offer - so it reaches the net, the GST and a later return the same way -
// and listed with the applied offers (type Voucher) so checkout redeems it.
// A code that is a voucher but cannot be used here gets its reason.
// Ask 403: the coupon's stores, brands, minimum bill and caps are checked
// on this bill, and a coupon that is not with offers replaces them when it
// saves more (403.3).
func applyTillVoucher(tenantID, customerID string, result *QuoteResult, offerEval *OfferEvaluation) {
	if len(result.UnmatchedCodes) == 0 {
		return
	}
	bill := tillBill{Location: result.Location, OffersPaise: RupeesToPaise(offerEval.TotalDiscount), HasGifts: len(offerEval.Gifts) > 0}
	for i, l := range result.Lines {
		share := 0.0
		if i < len(offerEval.LineDiscounts) {
			share = offerEval.LineDiscounts[i]
		}
		bill.Skus = append(bill.Skus, l.Sku)
		bill.Full = append(bill.Full, RupeesToPaise(l.LineTotal))
		bill.Left = append(bill.Left, RupeesToPaise(l.LineTotal)-RupeesToPaise(share))
	}
	voucher, reasons := resolveTillVoucher(tenantID, customerID, result.UnmatchedCodes, bill)
	if len(reasons) > 0 {
		result.CouponMessages = reasons
	}
	if voucher == nil || voucher.DiscountPaise <= 0 {
		return
	}
	if voucher.DropOffers {
		var kept []AppliedOffer
		for _, o := range result.AppliedOffers {
			if o.OfferType == OfferTypeVoucher {
				kept = append(kept, o)
			} else if o.CouponCode != "" {
				result.UnmatchedCodes = append(result.UnmatchedCodes, o.CouponCode)
				if result.CouponMessages == nil {
					result.CouponMessages = map[string]string{}
				}
				result.CouponMessages[o.CouponCode] = "not with coupon " + voucher.Code
			}
		}
		result.AppliedOffers = kept
		for i := range offerEval.LineDiscounts {
			offerEval.LineDiscounts[i] = 0
		}
		offerEval.TotalDiscount = 0
		result.OfferDiscount = 0
	}
	for i, share := range allocatePaise(voucher.DiscountPaise, voucher.Weights) {
		if i < len(offerEval.LineDiscounts) {
			offerEval.LineDiscounts[i] = PaiseToRupees(RupeesToPaise(offerEval.LineDiscounts[i]) + share)
		}
	}
	discount := PaiseToRupees(voucher.DiscountPaise)
	result.AppliedOffers = append(result.AppliedOffers, AppliedOffer{
		OfferID: "VOUCHER:" + voucher.Code, Name: "Coupon " + voucher.Code, OfferType: OfferTypeVoucher, Scope: offerScopeBill,
		CouponCode: voucher.Code, Discount: discount, Description: "issued coupon",
	})
	result.OfferDiscount = round2(result.OfferDiscount + discount)
	unmatched := result.UnmatchedCodes[:0]
	for _, c := range result.UnmatchedCodes {
		if !strings.EqualFold(c, voucher.Code) {
			unmatched = append(unmatched, c)
		}
	}
	result.UnmatchedCodes = unmatched
}

// OfferTypeVoucher marks an applied "offer" that is an issued voucher.
const OfferTypeVoucher = "Voucher"

// OfferTypeManual marks the cashier's own bill discount (Stage 85.E7).
const OfferTypeManual = "Manual"

// applyManualDiscount (Stage 85.E7, 77.13) takes the cashier's bill discount
// - a % of what the offers left, or an amount, never more than that - off the
// bill the way a voucher is: shared across the lines by their remaining
// value, so it reaches the net, the GST, the receipt and a later return.
// Whether it needs a reason or a manager is checkout's (approval slabs).
func applyManualDiscount(req QuoteRequest, result *QuoteResult, offerEval *OfferEvaluation) {
	if req.ManualDiscountPct <= 0 && req.ManualDiscountAmount <= 0 {
		return
	}
	weights := make([]int64, len(result.Lines))
	var left int64
	for i, l := range result.Lines {
		share := 0.0
		if i < len(offerEval.LineDiscounts) {
			share = offerEval.LineDiscounts[i]
		}
		weights[i] = RupeesToPaise(l.LineTotal) - RupeesToPaise(share)
		if weights[i] < 0 {
			weights[i] = 0
		}
		left += weights[i]
	}
	var discount int64
	if req.ManualDiscountAmount > 0 {
		discount = RupeesToPaise(req.ManualDiscountAmount)
	} else {
		pct := req.ManualDiscountPct
		if pct > 100 {
			pct = 100
		}
		discount = int64(math.Round(float64(left) * pct / 100))
	}
	if discount > left {
		discount = left
	}
	if discount <= 0 {
		return
	}
	for i, share := range allocatePaise(discount, weights) {
		if i < len(offerEval.LineDiscounts) {
			offerEval.LineDiscounts[i] = PaiseToRupees(RupeesToPaise(offerEval.LineDiscounts[i]) + share)
		}
		if i < len(result.Lines) {
			result.Lines[i].BillShare = PaiseToRupees(share) // 215.5: kept apart from the offers
		}
	}
	amount := PaiseToRupees(discount)
	result.BillDiscount = amount
	desc := "cashier's bill discount"
	if req.ManualDiscountAmount <= 0 {
		desc = fmt.Sprintf("%.2f%% bill discount", req.ManualDiscountPct)
	}
	result.AppliedOffers = append(result.AppliedOffers, AppliedOffer{
		OfferID: "MANUAL", Name: "Discount", OfferType: OfferTypeManual, Scope: offerScopeBill, Discount: amount, Description: desc,
	})
	result.OfferDiscount = round2(result.OfferDiscount + amount)
}

// ManualDiscountShare is the cashier's discount as a % of the bill before it,
// from a quote - what the reason rule and the approval slabs look at.
func ManualDiscountShare(q *QuoteResult) float64 {
	manual := 0.0
	for _, o := range q.AppliedOffers {
		if o.OfferType == OfferTypeManual {
			manual += o.Discount
		}
	}
	base := q.Subtotal - (q.OfferDiscount - manual)
	if manual <= 0 || base <= 0 {
		return 0
	}
	return round2(manual / base * 100)
}

// ManualDiscountTotalPct (ask 215.5) is how far below list price the cashier's
// own discounts take the cart: the lines' cuts below list and the bill
// discount together, as a % of the list-price subtotal. Offers are the
// business's own and are left out. The approval gate takes the larger of this
// and the two parts, so a 9% line cut plus a 9% bill discount is judged as
// the 17% it is, not as two 9%s under a 10% slab.
func ManualDiscountTotalPct(q *QuoteResult) float64 {
	if q.ReferenceSubtotal <= 0 {
		return 0
	}
	cut := q.ReferenceSubtotal - q.Subtotal + q.BillDiscount
	if cut <= 0 {
		return 0
	}
	return round2(cut / q.ReferenceSubtotal * 100)
}

// quoteLoyalty prices the points a cart wants to redeem against what the bill
// and the customer's balance allow. A negative balance (a return took back
// points already spent - D03) redeems nothing.
func quoteLoyalty(tenantID, customerID string, wanted int, total, eligibleNet float64) (*QuoteLoyalty, error) {
	balance, err := GetLoyaltyBalance(tenantID, customerID)
	if err != nil {
		return nil, err
	}
	vp := loyaltyPointValuePaise(tenantID)
	capNet := total
	if eligibleNet < capNet {
		capNet = eligibleNet // 146.2.3: lines that cannot be paid with points are left out
	}
	l := &QuoteLoyalty{Balance: balance, ValuePerPoint: int(vp / 100), ValuePaisePerPoint: vp, EligibleNet: capNet}
	l.Limited = eligibleNet < total
	l.MaxPoints = loyaltyPaiseToPoints(tenantID, RupeesToPaise(capNet))
	if balance < l.MaxPoints {
		l.MaxPoints = balance
	}
	if l.MaxPoints < 0 {
		l.MaxPoints = 0
	}
	l.Points = wanted
	if l.Points > l.MaxPoints {
		l.Points = l.MaxPoints
	}
	if l.Points < 0 {
		l.Points = 0
	}
	l.Value = PaiseToRupees(loyaltyPointsPaise(tenantID, l.Points))
	if l.Points > 0 {
		req, err := LoyaltyRedemptionRequirementFor(tenantID, l.Points)
		if err != nil {
			return nil, err
		}
		l.NeedsOTP, l.NeedsApproval, l.ApproverRole = req.NeedsOTP, req.NeedsApproval, req.ApproverRole
	}
	return l, nil
}

// markNoPointsLines flags the lines that cannot be paid with points and returns
// the net of the others - what points may pay for (Stage 146.2.3).
func markNoPointsLines(tenantID string, q *QuoteResult) (float64, error) {
	skus := make([]string, len(q.Lines))
	for i, l := range q.Lines {
		skus[i] = l.Sku
	}
	excluded, err := LoyaltyNoPointsSKUs(tenantID, skus)
	if err != nil {
		return 0, err
	}
	eligible, anyExcluded := 0.0, false
	for i := range q.Lines {
		q.Lines[i].NoPoints = excluded[q.Lines[i].Sku]
		if q.Lines[i].NoPoints {
			anyExcluded = true
		} else {
			eligible += q.Lines[i].NetTotal
		}
	}
	if !anyExcluded {
		return q.Total, nil // nothing excluded: the bill as it always was
	}
	return round2(eligible), nil
}

// signQuoteVersion produces the tamper-evident version digest. It covers every
// figure that could change what the customer pays, plus the tenant, so a
// version minted for one tenant's cart can never validate against another's.
// Deliberately NOT covered: QuoteID, IssuedAt and ExpiresAt - two quotes for
// the identical cart under identical rules must share a version, which is the
// whole point of using it as the staleness check.
func signQuoteVersion(tenantID string, q *QuoteResult) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "pos-quote-v1|%s|%s|%s|%s|%s|%t", tenantID, q.Location, q.CustomerID, q.Channel, q.Currency, q.Interstate)
	for _, l := range q.Lines {
		fmt.Fprintf(&sb, "|%s:%d:%.2f:%.2f:%s:%s", l.Sku, l.Qty, l.UnitPrice, l.ReferencePrice, l.PriceSource, l.OverrideID)
	}
	fmt.Fprintf(&sb, "|%.2f|%.2f|%.2f|%.2f|%.2f", q.Subtotal, q.ReferenceSubtotal, q.OfferDiscount, q.GSTBreakdown.TotalTax, q.Total)
	// 73.1.5: points change what the customer pays, so a changed point value
	// makes the quote stale like a changed price. A cart redeeming nothing
	// keeps the version it always had.
	if q.Loyalty != nil && q.Loyalty.Points > 0 {
		fmt.Fprintf(&sb, "|L%d:%d", q.Loyalty.Points, q.Loyalty.ValuePaisePerPoint)
	}
	// Offers can change what is applied without changing the totals (a
	// like-for-like swap), which still means the cashier is looking at a
	// different bill than the one that will print.
	codes := make([]string, 0, len(q.AppliedOffers))
	for _, o := range q.AppliedOffers {
		codes = append(codes, fmt.Sprintf("%s:%.2f", o.OfferID, o.Discount))
	}
	sort.Strings(codes)
	sb.WriteString("|" + strings.Join(codes, ","))

	mac := hmac.New(sha256.New, jwtSigningKey.secret)
	mac.Write([]byte(sb.String()))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// QuoteIsStale reports whether a version the client is holding still describes
// the quote the server just re-resolved (47.2.4). An empty submitted version
// means the client never asked for a quote at all, which is not staleness -
// checkout simply prices it fresh.
func QuoteIsStale(submittedVersion string, fresh *QuoteResult) bool {
	if strings.TrimSpace(submittedVersion) == "" {
		return false
	}
	return submittedVersion != fresh.Version
}

// --- master-data lookups ---------------------------------------------------

// itemMasterPrices reads Item.sale_price and Item.mrp. A missing item, or one
// with neither field set, returns zeroes - the caller decides what that means
// (rejection in strict mode, an operator-entered price in assisted).
func itemMasterPrices(tenantID, sku string) (salePrice, mrp float64) {
	data, _, err := fetchDocData(tenantID, "Item", sku)
	if err != nil {
		return 0, 0
	}
	salePrice, _ = parityNumber(data["sale_price"])
	mrp, _ = parityNumber(data["mrp"])
	return salePrice, mrp
}

// customerPriceListCode resolves the customer's contract price list. A walk-in
// sale (no customer) or a customer without one returns "".
func customerPriceListCode(tenantID, customerID string) string {
	if strings.TrimSpace(customerID) == "" {
		return ""
	}
	data, _, err := fetchDocData(tenantID, "Customer", customerID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(pimString(data["price_list_code"]))
}

type resolvedOverride struct {
	id    string
	price float64
}

// approvedPriceOverrides loads every Approved POSPriceOverride for a cart, by
// SKU. Only 'Approved' counts: one still Pending Approval, or Rejected, or
// already Consumed by a completed sale, must not price anything.
func approvedPriceOverrides(tenantID, cartNumber string) map[string]resolvedOverride {
	out := map[string]resolvedOverride{}
	if strings.TrimSpace(cartNumber) == "" {
		return out
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return out
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, data->>'sku', data->>'override_price' FROM %s.documents
		WHERE doctype = 'POSPriceOverride' AND deleted_at IS NULL AND status = 'Approved'
		  AND data->>'cart_number' = $1
		ORDER BY created_at ASC`, schema), cartNumber)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, sku, priceStr string
		if err := rows.Scan(&id, &sku, &priceStr); err != nil {
			continue
		}
		var price float64
		if _, err := fmt.Sscanf(priceStr, "%f", &price); err != nil || price < 0 {
			continue
		}
		// Last approved override for a SKU wins (ORDER BY created_at), so a
		// corrected second override supersedes the first without needing a
		// delete on an evidence document.
		out[sku] = resolvedOverride{id: id, price: price}
	}
	if err := rows.Err(); err != nil {
		log.Printf("approvedPriceOverrides: rows: %v", err)
	}
	return out
}

// An override is retired (status Consumed) by the sale it priced, inside that
// sale's own transaction: see finalizePOSCheckoutTx in pos_checkout.go. A sale
// that rolls back leaves it Approved; a replayed cart number finds nothing.

// --- 47.2.3: the price-override command ------------------------------------

// PriceOverrideRequest is what POST /api/v1/pos/price-override accepts. Note
// what it does NOT accept: the reference price. That is resolved here, from
// the same quote engine the sale will use, so an approver cannot be shown - or
// judged against - a reference the requester invented.
type PriceOverrideRequest struct {
	CartNumber    string  `json:"cart_number"`
	Sku           string  `json:"sku"`
	Qty           int     `json:"qty"`
	Location      string  `json:"location"`
	CustomerID    string  `json:"customer_id"`
	OverridePrice float64 `json:"override_price"`
	Reason        string  `json:"reason"`
	ReasonCode    string  `json:"reason_code"` // Stage 74.1.1
}

// PriceOverrideResult is the command's answer.
type PriceOverrideResult struct {
	OverrideID     string  `json:"override_id"`
	Status         string  `json:"status"`
	ReferencePrice float64 `json:"reference_price"`
	OverridePrice  float64 `json:"override_price"`
	DiscountPct    float64 `json:"discount_pct"`
	RequiredRole   string  `json:"required_role,omitempty"`
	QuoteVersion   string  `json:"quote_version"`
}

// RecordPriceOverride is the separate, capability-gated command 47.2.3 asks
// for. It replaces "type a lower number into the price box" with: resolve the
// server's own reference price, compute the real deviation from it, check that
// deviation against the tenant's configured threshold, and write immutable
// evidence carrying reason, actor, before/after amount and quote version.
//
// The threshold reuses the existing approval_rules slabs (doctype
// 'POSPriceOverride'), so a tenant configures it on the same Approval Rules
// screen as every other maker-checker limit. No rule configured means the
// capability itself is the whole gate - which is still strictly more than the
// nothing that guarded this before.
func RecordPriceOverride(tenantID, actorUserID, actorRole string, req PriceOverrideRequest) (*PriceOverrideResult, error) {
	sku := strings.TrimSpace(req.Sku)
	if strings.TrimSpace(req.CartNumber) == "" || sku == "" {
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "cart_number", Message: "cart_number and sku are required"}
	}
	if req.OverridePrice < 0 {
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "override_price", Message: "an override price cannot be negative"}
	}
	// Stage 74.1.1: the reason code beside the typed reason.
	if code, text, rerr := ReasonForException(tenantID, ReasonPriceOverride, req.ReasonCode, req.Reason); rerr != nil {
		return nil, rerr
	} else {
		req.ReasonCode, req.Reason = code, text
	}
	if strings.TrimSpace(req.Reason) == "" {
		// A price deviation with no stated reason is not evidence, it is a
		// hole with a signature on it.
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "reason", Message: "a reason is required for a price override"}
	}
	if strings.TrimSpace(req.Location) == "" {
		// Location is what scopes this evidence to one store (scope_policy.go
		// treats POSPriceOverride as location-mandatory). An override written
		// without one would be either invisible or visible everywhere,
		// depending on the reader's scope - neither is acceptable for a record
		// of a price deviation.
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "location", Message: "a location is required for a price override"}
	}
	qty := req.Qty
	if qty <= 0 {
		qty = 1
	}

	// Resolve the reference WITHOUT this cart's existing overrides applying to
	// the line being overridden - RecordPriceOverride passes an empty cart
	// number precisely so a second override is judged against master price,
	// not against the first override's already-reduced figure.
	quote, err := ResolvePOSQuote(tenantID, QuoteRequest{
		Location:   req.Location,
		CustomerID: req.CustomerID,
		Lines:      []QuoteLineRequest{{Sku: sku, Qty: qty, FallbackUnitPrice: req.OverridePrice}},
	})
	if err != nil {
		return nil, err
	}
	line := quote.Lines[0]
	reference := line.ReferencePrice

	discountPct := 0.0
	if reference > 0 && req.OverridePrice < reference {
		discountPct = round2((reference - req.OverridePrice) / reference * 100)
	}

	// 47.2.3's "allowed threshold": above it, the override is not the
	// approver's to grant and lands Pending Approval for a higher role.
	requiredRole, err := RequiredApproverRoleForAmount(tenantID, "POSPriceOverride", discountPct)
	if err != nil {
		return nil, err
	}
	status := "Approved"
	approvedBy := actorUserID
	if requiredRole != "" && !roleSatisfies(actorRole, requiredRole) {
		status = "Pending Approval"
		approvedBy = ""
	}

	overrideID := NewDocID("POSOVR")
	payload := map[string]interface{}{
		"cart_number":     req.CartNumber,
		"sku":             sku,
		"location":        req.Location,
		"reference_price": reference,
		"override_price":  round2(req.OverridePrice),
		"discount_pct":    discountPct,
		"reason":          strings.TrimSpace(req.Reason),
		"reason_code":     req.ReasonCode, // Stage 74.1.1
		"requested_by":    actorUserID,
		"approved_by":     approvedBy,
		"quote_version":   quote.Version,
		"status":          status,
	}
	if status == "Pending Approval" {
		// extractAmount (engines/approval.go) reads discount_amount as the
		// slab value - percentage here, same convention handleCheckout's
		// POSCart gate already uses.
		payload["discount_amount"] = discountPct
	}
	marshaled, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	insertStatus := status
	if status == "Pending Approval" {
		// SubmitForApproval requires a Draft starting status, same as
		// handleCheckout's discount-gated cart claim.
		insertStatus = "Draft"
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'POSPriceOverride', $2, $3, $4)`, schema),
		overrideID, marshaled, insertStatus, actorUserID); err != nil {
		return nil, err
	}
	if status == "Pending Approval" {
		if err := SubmitForApproval(tenantID, "POSPriceOverride", overrideID, actorUserID, actorRole); err != nil {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = 'Failed' WHERE doctype = 'POSPriceOverride' AND id = $1`, schema), overrideID)
			return nil, err
		}
	}

	LogAuditEvent(tenantID, actorUserID, "POS_PRICE_OVERRIDE", status, fmt.Sprintf(
		"cart %s sku %s: reference %.2f -> %.2f (%.2f%% off), reason %q, quote %s",
		req.CartNumber, sku, reference, req.OverridePrice, discountPct, req.Reason, quote.Version))

	return &PriceOverrideResult{
		OverrideID:     overrideID,
		Status:         status,
		ReferencePrice: reference,
		OverridePrice:  round2(req.OverridePrice),
		DiscountPct:    discountPct,
		RequiredRole:   requiredRole,
		QuoteVersion:   quote.Version,
	}, nil
}

// roleSatisfies reports whether the acting role can itself grant an override
// the rules say needs requiredRole. Super Admin always can; otherwise the role
// must be the named one exactly - deliberately not a hierarchy, because this
// codebase has no role ranking to consult and inventing one here would be a
// guess that silently widens authority.
func roleSatisfies(actorRole, requiredRole string) bool {
	if HasFullAccess(actorRole) {
		return true
	}
	return actorRole == requiredRole
}

// --- 47.2.2: server-side cost resolution -----------------------------------

// ResolveQuoteUnitCostPaise is the cost half of "the client asserts nothing".
// Precedence: a real recorded moving-average cost (engines/costing.go), then
// the item's own standard_cost master field, then zero.
//
// There is deliberately no client fallback. ResolveCOGSUnitCostPaise, which
// this replaces at the checkout call site, took the browser's cost_price as
// its last resort - which was, until Stage 37.3.3, the ONLY cost that ever
// reached COGS. Zero is the honest answer when the tenant has never recorded
// what an item cost, and recordCostingGap makes that visible instead of
// letting a client-supplied number paper over it.
func ResolveQuoteUnitCostPaise(tenantID, sku string) (costPaise int64, resolved bool) {
	if unitCostPaise, hasCost, err := GetItemUnitCost(tenantID, sku); err == nil && hasCost {
		return unitCostPaise, true
	}
	if data, _, err := fetchDocData(tenantID, "Item", sku); err == nil {
		if std, _ := parityNumber(data["standard_cost"]); std > 0 {
			return RupeesToPaise(std), true
		}
	}
	return 0, false
}

// RecordCostingGap writes one POSCostingGap per line whose cost could not be
// resolved from any server-side source, so a zero COGS is a visible, reviewable
// fact rather than a silent understatement of cost of sales. Best-effort and
// non-blocking, exactly like recordOfflineSyncVariance: the sale has already
// happened by the time this runs.
func RecordCostingGap(tenantID, cartNumber, sku string, qty int, saleValue float64) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	payload, err := json.Marshal(map[string]interface{}{
		"cart_number": cartNumber,
		"sku":         sku,
		"qty":         qty,
		"sale_value":  round2(saleValue),
		"status":      "Open",
	})
	if err != nil {
		return
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'POSCostingGap', $2, 'Open', 'system')`, schema),
		NewDocID("POSCOSTGAP"), payload); err != nil {
		LogSystemError(tenantID, "", "ERROR", "RecordCostingGap",
			fmt.Sprintf("cart %s sku %s: could not record the costing gap: %v", cartNumber, sku, err), "")
	}
}
