package engines

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// Ask 403 coupon rules (items 403.1-403.6, 397.2, 397.3): the checks that
// need no database.
func TestVoucherRulesPure(t *testing.T) {
	subFor := func(err error) string {
		var verr *ValidationError
		if errors.As(err, &verr) && verr.Code == CRMCodeCouponInvalid {
			return verr.SubFor
		}
		if err != nil {
			return "other: " + err.Error()
		}
		return ""
	}

	// 403.1: the field checks every save passes.
	for _, c := range []struct {
		name string
		data map[string]interface{}
		want string
	}{
		{"no discount", map[string]interface{}{"discount_type": "Flat", "discount_value": 0}, "discount_value"},
		{"over 90%", map[string]interface{}{"discount_type": "Percentage", "discount_value": 91}, "discount_value"},
		{"ends before it starts", map[string]interface{}{"discount_type": "Flat", "discount_value": 100, "valid_from": "2026-12-10", "expiry_date": "2026-12-01"}, "expiry_date"},
		{"negative min bill", map[string]interface{}{"discount_type": "Flat", "discount_value": 100, "min_bill": -1}, "min_bill"},
		{"90% with a cap", map[string]interface{}{"discount_type": "Percentage", "discount_value": 90, "max_discount": 500}, ""},
	} {
		if got := subFor(validateVoucherFields(c.data)); got != c.want {
			t.Errorf("%s: field %q, want %q", c.name, got, c.want)
		}
	}

	// 403.1: a used coupon keeps its code and discount; the use count is never the form's.
	prior := map[string]interface{}{"code": "SAVE10", "discount_type": "Percentage", "discount_value": 10.0, "used_count": 3.0, "min_bill": 500.0}
	if got := subFor(voucherKeepUsedTerms(prior, map[string]interface{}{"code": "SAVE10", "discount_type": "Percentage", "discount_value": 20.0})); got != "discount_value" {
		t.Errorf("changing a used coupon's discount: field %q, want discount_value", got)
	}
	payload := map[string]interface{}{"code": "save10", "discount_type": "Percentage", "discount_value": "10", "min_bill": 1000.0, "used_count": 0.0}
	if err := voucherKeepUsedTerms(prior, payload); err != nil || payload["used_count"] != 3.0 {
		t.Errorf("same code in lower case, new min bill: %v, used_count %v (want nil, 3)", err, payload["used_count"])
	}
	fresh := map[string]interface{}{"used_count": 7.0, "last_used_on": "2026-01-01"}
	if err := voucherKeepUsedTerms(nil, fresh); err != nil || fresh["used_count"] != 0 || fresh["last_used_on"] != nil {
		t.Errorf("a new coupon starts unused: %v %v", err, fresh)
	}

	// 403.4: what the approver is shown.
	if got, want := voucherTermsChange(map[string]interface{}{"discount_value": 10, "max_uses": 5}, map[string]interface{}{"discount_value": 20.0, "max_uses": "5", "not_with_offers": true}),
		"Discount 10 → 20 · Not with offers no → yes"; got != want {
		t.Errorf("terms change = %q, want %q", got, want)
	}
	if got := voucherTermsChange(map[string]interface{}{"code": "A1", "stores": nil}, map[string]interface{}{"code": "a1", "stores": ""}); got != "" {
		t.Errorf("no real change = %q, want blank", got)
	}

	// 403.2: the Rs cap and the base cap.
	for _, c := range []struct {
		v    Voucher
		base int64
		want int64
	}{
		{Voucher{Code: "P", DiscountType: "Percentage", DiscountValue: 10, MaxDiscount: 50}, 100000, 5000},
		{Voucher{Code: "P", DiscountType: "Percentage", DiscountValue: 10}, 100000, 10000},
		{Voucher{Code: "F", DiscountType: "Flat", DiscountValue: 500}, 20000, 20000},
	} {
		if got, err := voucherAmountPaise(c.v, c.base); err != nil || got != c.want {
			t.Errorf("%s %d on %d paise = %d, %v; want %d", c.v.DiscountType, c.v.DiscountValue, c.base, got, err, c.want)
		}
	}
	if _, err := voucherAmountPaise(Voucher{Code: "X", DiscountType: "Free"}, 100); err == nil {
		t.Error("an unknown discount type must be refused")
	}

	// 397.2: only the lines in scope carry the coupon.
	if w, sum := scopedWeights([]int64{100, 0, 300}, []bool{true, true, false}); sum != 100 || w[0] != 100 || w[2] != 0 {
		t.Errorf("scoped weights = %v %d, want [100 0 0] 100", w, sum)
	}
	if _, sum := scopedWeights([]int64{100, 0, 300}, nil); sum != 400 {
		t.Errorf("no scope: sum %d, want 400", sum)
	}

	// 403.6: masked codes, and which codes are private.
	if MaskVoucherCode("ABCD") != "••••" || MaskVoucherCode(" C7K2PQ9XAB ") != "••••9XAB" {
		t.Errorf("masks: %q %q", MaskVoucherCode("ABCD"), MaskVoucherCode(" C7K2PQ9XAB "))
	}
	if voucherCodePrivate(map[string]interface{}{"code": "DIWALI10"}) || !voucherCodePrivate(map[string]interface{}{"generated": true}) ||
		!voucherCodePrivate(map[string]interface{}{"customer_id": "C1"}) || !voucherCodePrivate(map[string]interface{}{"campaign_id": "CMP1"}) {
		t.Error("a shared code is public; a generated, customer or campaign code is private")
	}

	// 397.3: what a printed coupon says.
	gives, valid, terms := couponSlipWords(Voucher{DiscountType: "Percentage", DiscountValue: 15, MaxDiscount: 200, ValidFrom: "2026-12-01", ExpiryDate: "2026-12-31",
		MinBill: 999, Channel: VoucherChannelPOS, Brands: "Nike", NotWithOffers: true, MaxUses: 1})
	if gives != "15% off, up to Rs 200" || valid != "2026-12-01 to 2026-12-31" ||
		strings.Join(terms, "|") != "Bill of Rs 999 or more|In store only|Brands: Nike|Not with other offers|One use" {
		t.Errorf("slip = %q / %q / %q", gives, valid, terms)
	}
	if gives, _, terms := couponSlipWords(Voucher{DiscountType: "Flat", DiscountValue: 100, MaxUses: 3}); gives != "Rs 100 off" || strings.Join(terms, "|") != "Use 3 times" {
		t.Errorf("flat slip = %q %q", gives, terms)
	}

	// 397.3: a batch never copies a code or a customer.
	got := couponBatchTerms(map[string]interface{}{"code": "X", "customer_id": "C1", "discount_value": 5, "stores": nil, "brands": "", "min_bill": 100})
	if _, ok := got["code"]; ok || got["customer_id"] != nil || got["discount_value"] != 5 || got["min_bill"] != 100 {
		t.Errorf("batch terms = %v", got)
	}
	if _, ok := got["stores"]; ok {
		t.Errorf("a blank term is left out: %v", got)
	}
}

// Ask 403 with a database: Generate (397.3), approval (403.4), the lockout
// (403.5), masked codes (403.6) and the till's rules (397.2, 403.2, 403.3).
func TestVoucherRulesTenant(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schemaName := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schemaName)
	if _, err := ProvisionTenantSchema(tenantID, schemaName, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	insert := func(id, doctype string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schemaName+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	verr := func(err error) *ValidationError {
		var v *ValidationError
		if errors.As(err, &v) {
			return v
		}
		return &ValidationError{}
	}

	// --- 403.5 lockout: the fifth different wrong code locks entry -------------
	const user = "u403"
	defer func() {
		couponEntry.Lock()
		delete(couponEntry.users, tenantID+"|"+user)
		couponEntry.Unlock()
	}()
	NoteWrongCouponCodes(tenantID, user, []string{"BAD1", "BAD2", "BAD3", "BAD4"})
	NoteWrongCouponCodes(tenantID, user, []string{"bad4"}) // the same code again is not a new one
	if err := CouponEntryLocked(tenantID, user); err != nil {
		t.Errorf("four different wrong codes must not lock: %v", err)
	}
	NoteWrongCouponCodes(tenantID, user, []string{"BAD5"})
	if err := CouponEntryLocked(tenantID, user); verr(err).Code != CRMCodeCouponLocked {
		t.Errorf("the fifth wrong code: %v, want %s", err, CRMCodeCouponLocked)
	}
	if err := CouponEntryLocked(tenantID, "someone-else"); err != nil {
		t.Errorf("a lock is one user's: %v", err)
	}

	// --- 397.3 Generate ------------------------------------------------------------
	terms := map[string]interface{}{"code": "MINE", "customer_id": "C1", "discount_type": "Flat", "discount_value": 100, "min_bill": 500}
	if _, err := GenerateCoupons(tenantID, "u1", "cashier", RoleCashier, CouponBatchInput{Count: 2, Terms: terms}); verr(err).SubFor != "count" {
		t.Errorf("a cashier does not see codes, so cannot generate: %v", err)
	}
	if _, err := GenerateCoupons(tenantID, "u1", "manager", RoleStoreManager, CouponBatchInput{Count: couponBatchMax + 1, Terms: terms}); verr(err).SubFor != "count" {
		t.Errorf("over the batch limit: %v", err)
	}
	batch, err := GenerateCoupons(tenantID, "u1", "manager", RoleStoreManager, CouponBatchInput{Count: 3, Terms: terms})
	if err != nil || len(batch.Coupons) != 3 || batch.Status != "Active" || batch.Gives != "Rs 100 off" {
		t.Fatalf("generate 3: %v %+v", err, batch)
	}
	codes := map[string]bool{}
	for _, c := range batch.Coupons {
		if c.Code == "MINE" || len(c.Code) < 8 || codes[c.Code] {
			t.Errorf("generated code %q must be new, long and one of a kind", c.Code)
		}
		codes[c.Code] = true
	}
	var n int
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM `+schemaName+`.documents WHERE doctype = 'Voucher' AND data->>'batch' = $1
		AND data->>'generated' = 'true' AND COALESCE(data->>'customer_id', '') = '' AND status = 'Active'`, batch.Batch).Scan(&n)
	if n != 3 {
		t.Errorf("stored batch rows = %d, want 3 active generated coupons with no customer", n)
	}
	first := batch.Coupons[0]

	// --- 403.6 masked codes, Print ---------------------------------------------------
	data := map[string]interface{}{"code": first.Code, "generated": true}
	MaskVoucherCodes(tenantID, RoleCashier, data)
	if data["code"] != MaskVoucherCode(first.Code) {
		t.Errorf("a cashier sees %v, want it masked", data["code"])
	}
	data = map[string]interface{}{"code": first.Code, "generated": true}
	MaskVoucherCodes(tenantID, RoleStoreManager, data)
	if data["code"] != first.Code {
		t.Errorf("a store manager sees %v, want the full code", data["code"])
	}
	if _, err := CouponSlip(tenantID, RoleCashier, first.ID); err == nil {
		t.Error("a cashier cannot print a coupon")
	}
	if slip, err := CouponSlip(tenantID, RoleStoreManager, first.ID); err != nil || slip.Coupons[0].Code != first.Code || slip.Batch != batch.Batch {
		t.Errorf("print one: %v %+v", err, slip)
	}

	// --- 403.1 one code in any case; 403.5 a real code is not a wrong one -----------
	if err := validateVoucherSave(tenantID, "", nil, map[string]interface{}{"code": strings.ToLower(first.Code)}); verr(err).SubFor != "code" {
		t.Errorf("a second coupon with the same code in lower case: %v", err)
	}
	if wrong := WrongCouponCodes(tenantID, []string{strings.ToLower(first.Code), "NOPE123"}, nil); len(wrong) != 1 || wrong[0] != "NOPE123" {
		t.Errorf("wrong codes = %v, want [NOPE123]", wrong)
	}

	// --- 403.4 approval ---------------------------------------------------------------
	if err := SetSetting(tenantID, SettingVoucherApproval, "true", "test"); err != nil {
		t.Fatalf("turn approval on: %v", err)
	}
	if _, err := PrepareVoucherSave(tenantID, true, "", nil, map[string]interface{}{"code": "NEW1"}); verr(err).SubFor != "status" {
		t.Errorf("approval on with no Voucher rule: %v", err)
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.approval_rules (doctype, min_amount, required_role) VALUES ('Voucher', 0, $1)`, schemaName), RoleStoreManager); err != nil {
		t.Fatalf("approval rule: %v", err)
	}
	created := map[string]interface{}{"code": "NEW1", "status": "Active"}
	if submit, err := PrepareVoucherSave(tenantID, true, "", nil, created); err != nil || !submit || created["status"] != "Draft" {
		t.Errorf("a new coupon waits as Draft: %v %v %v", submit, err, created["status"])
	}
	live := map[string]interface{}{"code": "LIVE", "discount_type": "Flat", "discount_value": 100.0, "max_uses": 5.0}
	changed := map[string]interface{}{"code": "LIVE", "discount_type": "Flat", "discount_value": 150.0, "max_uses": 5.0, "status": "Active"}
	if submit, err := PrepareVoucherSave(tenantID, false, "Active", live, changed); err != nil || !submit || changed["status"] != "Draft" || changed["approval_note"] != "Discount 100 → 150" {
		t.Errorf("a live coupon's new discount goes back for approval: %v %v %v", submit, err, changed)
	}
	same := map[string]interface{}{"code": "LIVE", "discount_type": "Flat", "discount_value": 100.0, "max_uses": 5.0, "status": "Paused"}
	if submit, err := PrepareVoucherSave(tenantID, false, "Active", live, same); err != nil || submit || same["status"] != "Paused" {
		t.Errorf("pausing without a term change needs no approval: %v %v %v", submit, err, same)
	}
	if _, err := PrepareVoucherSave(tenantID, false, "Pending Approval", live, changed); verr(err).SubFor != "status" {
		t.Errorf("a coupon waiting for approval cannot change: %v", err)
	}
	held, err := GenerateCoupons(tenantID, "u1", "manager", RoleStoreManager, CouponBatchInput{Count: 2, Terms: terms})
	if err != nil || !strings.HasPrefix(held.Status, "Pending Approval") {
		t.Fatalf("generate with approval on: %v %+v", err, held)
	}
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM `+schemaName+`.documents WHERE doctype = 'Voucher' AND data->>'batch' = $1 AND status = 'Active'`, held.Batch).Scan(&n)
	if n != 0 {
		t.Errorf("%d coupon(s) of a batch made with approval on went live", n)
	}
	_ = SetSetting(tenantID, SettingVoucherApproval, "false", "test")

	// --- 397.2 / 403.2 / 403.3 the till --------------------------------------------------
	const loc = "STORE-VR"
	insert(loc, "Location", map[string]interface{}{"code": loc, "name": "Store VR", "type": "Store", "city": "Pune", "sellable": "Yes"})
	insert("ITEM-VR-N", "Item", map[string]interface{}{"code": "VR-N", "name": "Shoe N", "brand": "Nike"})
	insert("ITEM-VR-A", "Item", map[string]interface{}{"code": "VR-A", "name": "Shoe A", "brand": "Adidas"})
	base := Voucher{Code: "TILL10", DiscountType: "Percentage", DiscountValue: 10, Status: "Active"}
	bill := tillBill{Location: loc, Skus: []string{"VR-N", "VR-A"}, Left: []int64{60000, 40000}, Full: []int64{60000, 40000}}
	price := func(v Voucher, customer string, b tillBill) (*TillVoucher, error) {
		return priceTillVoucher(schemaName, v, customer, b)
	}
	if tv, err := price(base, "", bill); err != nil || tv.DiscountPaise != 10000 {
		t.Errorf("10%% of Rs 1000: %v %+v", err, tv)
	}
	v := base
	v.MinBill = 1500
	if _, err := price(v, "", bill); err == nil || !strings.Contains(err.Error(), "at least Rs 1500") {
		t.Errorf("under the min bill: %v", err)
	}
	v = base
	v.Stores = "OTHER-STORE"
	if _, err := price(v, "", bill); err == nil {
		t.Error("a coupon for another store must be refused")
	}
	v.Stores, v.Cities = loc, "pune"
	if _, err := price(v, "", bill); err != nil {
		t.Errorf("this store, this city: %v", err)
	}
	v = base
	v.Brands = "nike"
	if tv, err := price(v, "", bill); err != nil || tv.DiscountPaise != 6000 || tv.Weights[1] != 0 {
		t.Errorf("a Nike coupon counts the Nike line only: %v %+v", err, tv)
	}
	v.Brands = "Puma"
	if _, err := price(v, "", bill); err == nil || !strings.Contains(err.Error(), "other brands") {
		t.Errorf("no line of the coupon's brand: %v", err)
	}
	v = base
	v.NotWithOffers = true
	offered := tillBill{Location: loc, Skus: []string{"VR-N"}, Left: []int64{90000}, Full: []int64{100000}, OffersPaise: 10000}
	if _, err := price(v, "", offered); err == nil || !strings.Contains(err.Error(), "offers save more") {
		t.Errorf("the offers save as much as the coupon: %v", err)
	}
	offered.Left, offered.OffersPaise = []int64{95000}, 5000
	if tv, err := price(v, "", offered); err != nil || !tv.DropOffers || tv.DiscountPaise != 10000 {
		t.Errorf("the coupon saves more, so the offers go: %v %+v", err, tv)
	}
	offered.HasGifts = true
	if _, err := price(v, "", offered); err == nil || !strings.Contains(err.Error(), "free gift") {
		t.Errorf("not with offers and a free gift: %v", err)
	}

	// uses per customer and the campaign budget, from the redemption rows
	insert("CMP-VR", "Campaign", map[string]interface{}{"name": "VR", "voucher": map[string]interface{}{"discount_budget": 100}})
	v = Voucher{Code: "CAMP80", DiscountType: "Flat", DiscountValue: 80, Status: "Active", UsesPerCustomer: 1, CampaignID: "CMP-VR"}
	if _, err := price(v, "", bill); err == nil || !strings.Contains(err.Error(), "add the customer") {
		t.Errorf("a per-customer coupon with no customer: %v", err)
	}
	if tv, err := price(v, "CUST-VR", bill); err != nil || tv.DiscountPaise != 8000 {
		t.Errorf("Rs 80 inside a Rs 100 budget: %v %+v", err, tv)
	}
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := recordVoucherUseTx(tx, schemaName, v, "CUST-VR", "BILL-1", VoucherChannelPOS, 5000); err != nil {
		tx.Rollback()
		t.Fatalf("record a use: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := price(v, "CUST-VR", bill); err == nil || !strings.Contains(err.Error(), "by this customer") {
		t.Errorf("the customer's second use: %v", err)
	}
	if _, err := price(v, "CUST-OTHER", bill); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Errorf("Rs 50 given + Rs 80 is over the Rs 100 budget: %v", err)
	}
}
