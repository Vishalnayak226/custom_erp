package engines

import (
	"encoding/json"
	"strings"
)

// Ask 346.2 (user, 2026-11-29: "There is 5-6 discount all should be tracked.
// Manual bill, Manual item, Offer bill(Automated), Offer Item(Automated),
// Coupon discount, Loyalty discount, Return Redemption, Voucher Discount").
//
// A paid bill keeps what each kind of discount took off it, as
// data.discount_types (rupees by key), stamped when the sale is posted. Bill
// History, the reports and the printed bill read it. Loyalty and return
// redemption are listed here so the bill shows them, but they stay payments
// in the books and in GST (decision 346.D1): this only names them.

// The discount types, in the order the user listed them.
const (
	DiscountManualBill       = "manual_bill"
	DiscountManualItem       = "manual_item"
	DiscountOfferBill        = "offer_bill"
	DiscountOfferItem        = "offer_item"
	DiscountCoupon           = "coupon"
	DiscountLoyalty          = "loyalty"
	DiscountReturnRedemption = "return_redemption"
	DiscountVoucher          = "voucher"
	// DiscountUnsplit is only ever read, never stored: on a bill posted
	// before 346.2 that the Data Healer has not reached yet, the offers'
	// total, which that bill does not split.
	DiscountUnsplit = "unsplit"
)

// DiscountType is one type and its name on screens and bills.
type DiscountType struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// DiscountTypes is every type in its fixed order.
var DiscountTypes = []DiscountType{
	{DiscountManualBill, "Manual bill"},
	{DiscountManualItem, "Manual item"},
	{DiscountOfferBill, "Offer bill"},
	{DiscountOfferItem, "Offer item"},
	{DiscountCoupon, "Coupon"},
	{DiscountLoyalty, "Loyalty"},
	{DiscountReturnRedemption, "Return redemption"},
	{DiscountVoucher, "Voucher"},
}

// offerDiscountTypes are the types inside a bill's offer discount (its
// applied offers), in the order a printed bill lists them.
var offerDiscountTypes = []string{DiscountManualBill, DiscountOfferBill, DiscountOfferItem, DiscountCoupon, DiscountVoucher}

// DiscountTypeLabel names a key; the unsplit one too.
func DiscountTypeLabel(key string) string {
	for _, t := range DiscountTypes {
		if t.Key == key {
			return t.Label
		}
	}
	if key == DiscountUnsplit {
		return "Offers, not split"
	}
	return key
}

// discountOfferType is which type an applied offer is: the cashier's own bill
// discount, an issued voucher, a coupon offer, or an automatic offer on the
// bill or on items.
func discountOfferType(o AppliedOffer) string {
	switch {
	case o.OfferType == OfferTypeManual:
		return DiscountManualBill
	case o.OfferType == OfferTypeVoucher:
		return DiscountVoucher
	case strings.TrimSpace(o.CouponCode) != "":
		return DiscountCoupon
	case o.Scope == offerScopeBill:
		return DiscountOfferBill
	default:
		return DiscountOfferItem
	}
}

// billDiscountTypes adds a bill's discounts up by type. itemDiscount is the
// quote's: what the lines' charged prices fall short of their list prices
// (an approved override). Only types with an amount are kept.
func billDiscountTypes(offers []AppliedOffer, itemDiscount float64, loyaltyPaise, storeCreditPaise, exchangePaise int64) map[string]float64 {
	paise := map[string]int64{
		DiscountManualItem:       RupeesToPaise(itemDiscount),
		DiscountLoyalty:          loyaltyPaise,
		DiscountReturnRedemption: storeCreditPaise + exchangePaise,
	}
	for _, o := range offers {
		paise[discountOfferType(o)] += RupeesToPaise(o.Discount)
	}
	out := map[string]float64{}
	for k, p := range paise {
		if p > 0 {
			out[k] = PaiseToRupees(p)
		}
	}
	return out
}

// storeCreditTenderPaise is the store credit among a bill's stored-value
// tenders - credit a return gave the customer, spent on this bill.
func storeCreditTenderPaise(tenders []GiftCardTender) int64 {
	var p int64
	for _, t := range tenders {
		if t.Masked == "Store credit" && t.AmountPaise > 0 {
			p += t.AmountPaise
		}
	}
	return p
}

// BillDiscountTypes is a paid bill's discounts by type: what it stored when
// it was posted, or, for a bill posted before 346.2, worked out from what it
// does store - its offers, item discount, allocation and tenders. The Data
// Healer stamps old bills with this.
func BillDiscountTypes(data map[string]interface{}) map[string]float64 {
	if stored, ok := data["discount_types"].(map[string]interface{}); ok {
		out := map[string]float64{}
		for k, v := range stored {
			if n := numFromInterface(v); n != 0 {
				out[k] = n
			}
		}
		return out
	}
	var offers []AppliedOffer
	if raw, err := json.Marshal(data["applied_offers"]); err == nil {
		_ = json.Unmarshal(raw, &offers)
	}
	tenders := billGiftCardTenders(data)
	// Loyalty and an exchange's credit are tenders in the sale's allocation,
	// per line, in paise (73.1.1).
	var loyalty, exchange int64
	if lines, ok := data["allocation"].([]interface{}); ok {
		for _, l := range lines {
			m, _ := l.(map[string]interface{})
			if t, ok := m["tenders"].(map[string]interface{}); ok {
				loyalty += int64(numFromInterface(t[TenderLoyaltyPoints]))
				exchange += int64(numFromInterface(t[TenderExchangeCredit]))
			}
		}
	}
	return billDiscountTypes(offers, numFromInterface(data["item_discount"]), loyalty, storeCreditTenderPaise(tenders), exchange)
}

// billGiftCardTenders is a stored bill's gift card, store credit and advance
// tenders.
func billGiftCardTenders(data map[string]interface{}) []GiftCardTender {
	var tenders []GiftCardTender
	if raw, err := json.Marshal(data["gift_card_tenders"]); err == nil {
		_ = json.Unmarshal(raw, &tenders)
	}
	return tenders
}

// DiscountTypesTotal is what every type took off, together.
func DiscountTypesTotal(types map[string]float64) float64 {
	var p int64
	for _, v := range types {
		p += RupeesToPaise(v)
	}
	return PaiseToRupees(p)
}
