package engines

import (
	"encoding/json"
	"testing"
)

// 346.2: each applied offer is filed under the type the user named, and the
// payments that the bill shows as discounts (loyalty, a return's credit) are
// added in, with nothing taken twice.
func TestBillDiscountTypesClassifiesEveryKind(t *testing.T) {
	offers := []AppliedOffer{
		{OfferID: "MANUAL", OfferType: OfferTypeManual, Scope: offerScopeBill, Discount: 50},
		{OfferID: "VOUCHER:V1", OfferType: OfferTypeVoucher, Scope: offerScopeBill, CouponCode: "V1", Discount: 100},
		{OfferID: "OFF-1", OfferType: "Percent", Scope: "Category", CouponCode: "SAVE10", Discount: 20.5},
		{OfferID: "OFF-2", OfferType: "Percent", Scope: offerScopeBill, Discount: 30},
		{OfferID: "OFF-3", OfferType: "BuyXGetY", Scope: "SKU", Discount: 10.25},
		{OfferID: "OFF-4", OfferType: "Percent", Scope: "Category", Discount: 4.75},
	}
	got := billDiscountTypes(offers, 12.4, 2500, 7000, 3000)
	want := map[string]float64{
		DiscountManualBill:       50,
		DiscountVoucher:          100,
		DiscountCoupon:           20.5,
		DiscountOfferBill:        30,
		DiscountOfferItem:        15,
		DiscountManualItem:       12.4,
		DiscountLoyalty:          25,
		DiscountReturnRedemption: 100,
	}
	if len(got) != len(want) {
		t.Fatalf("types = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if total := DiscountTypesTotal(got); total != 352.9 {
		t.Errorf("total = %v, want 352.9", total)
	}
	// A bill with no discount keeps no types at all.
	if got := billDiscountTypes(nil, 0, 0, 0, 0); len(got) != 0 {
		t.Errorf("no discount: types = %v, want none", got)
	}
}

// A bill posted since 346.2 reads what it stored; an older one is worked out
// from its offers, item discount, allocation and tenders - the same answer.
func TestBillDiscountTypesStoredAndWorkedOut(t *testing.T) {
	var old map[string]interface{}
	if err := json.Unmarshal([]byte(`{
		"applied_offers": [{"offer_id": "MANUAL", "offer_type": "Manual", "scope": "Bill", "discount": 40},
			{"offer_id": "OFF-9", "offer_type": "Percent", "scope": "SKU", "discount": 15}],
		"item_discount": 5,
		"gift_card_tenders": [{"card": "Store credit", "amount_paise": 20000}, {"card": "XXXX1234", "amount_paise": 5000}],
		"allocation": [{"tenders": {"Loyalty Points": 1000, "Cash": 9000}},
			{"tenders": {"Loyalty Points": 500, "Exchange Credit": 2500}}]
	}`), &old); err != nil {
		t.Fatal(err)
	}
	got := BillDiscountTypes(old)
	want := map[string]float64{DiscountManualBill: 40, DiscountOfferItem: 15, DiscountManualItem: 5, DiscountLoyalty: 15, DiscountReturnRedemption: 225}
	if len(got) != len(want) {
		t.Fatalf("worked out = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("worked out %s = %v, want %v", k, got[k], v)
		}
	}

	// Stored types win over everything else on the bill, zeros dropped.
	old["discount_types"] = map[string]interface{}{"coupon": 12.0, "loyalty": 0.0}
	if got := BillDiscountTypes(old); len(got) != 1 || got[DiscountCoupon] != 12 {
		t.Errorf("stored = %v, want only coupon 12", got)
	}
}
