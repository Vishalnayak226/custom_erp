package engines

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"wholeops_erp/db"
)

// 397.4: a paid bill earns one coupon for the next visit, from the live rule
// with the highest bill it reaches; a full return ends it while unused.
// 397.5: a referred friend gets a welcome coupon and the referrer's reward
// can be a coupon instead of points.
func TestCouponOnPurchaseAndReferralCoupons(t *testing.T) {
	e := newCRMTestEnv(t)
	code := func(err error) string {
		if ve, ok := err.(*ValidationError); ok {
			return ve.Code
		}
		return ""
	}
	insert := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		e.exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'test')`, id, doctype, crmJSON(data), status)
	}

	// --- the save check ----------------------------------------------------------
	ok := map[string]interface{}{"name": "Spend 2000", "min_bill": 2000, "discount_type": "Flat", "discount_value": 100, "starts_after_days": 1, "valid_days": 30, "send_on": "WhatsApp", "status": "Active"}
	if err := validateCouponOnPurchase(e.tenantID, ok); err != nil {
		t.Fatalf("a whole rule passes: %v", err)
	}
	bad := map[string]map[string]interface{}{
		"no bill":       {"min_bill": 0},
		"no value":      {"discount_value": 0},
		"95% off":       {"discount_type": "Percentage", "discount_value": 95},
		"0 days":        {"valid_days": 0},
		"starts below":  {"starts_after_days": -1},
		"send on fax":   {"send_on": "Fax"},
		"lost template": {"template_id": "TPL-NONE"},
	}
	for name, change := range bad {
		d := map[string]interface{}{}
		for k, v := range ok {
			d[k] = v
		}
		for k, v := range change {
			d[k] = v
		}
		if err := validateCouponOnPurchase(e.tenantID, d); code(err) != CRMCodeCouponInvalid {
			t.Errorf("%s: the save check let it through: %v", name, err)
		}
	}

	// --- rules, stock and a customer ---------------------------------------------
	const loc = "STORE-CP"
	insert("ITEM-NK", "Item", "Active", map[string]interface{}{"code": "ITEM-NK", "name": "Runner", "brand": "Nike", "sale_price": 3000.0, "hsn_code": "6403", "tax_treatment": "Exempt"})
	insert("ITEM-AD", "Item", "Active", map[string]interface{}{"code": "ITEM-AD", "name": "Tee", "brand": "Adidas", "sale_price": 1000.0, "hsn_code": "6109", "tax_treatment": "Exempt"})
	if _, err := PostInventoryLedger(e.tenantID, loc, []interface{}{map[string]interface{}{"sku": "ITEM-NK", "qty": 20.0}, map[string]interface{}{"sku": "ITEM-AD", "qty": 20.0}}, false); err != nil {
		t.Fatal(err)
	}
	insert("COP-ALL", CouponOnPurchaseDoctype, "Active", ok)
	insert("COP-NIKE", CouponOnPurchaseDoctype, "Active", map[string]interface{}{"name": "Nike 2500", "min_bill": 2500, "brands": "Nike", "discount_type": "Flat", "discount_value": 300,
		"starts_after_days": 0, "valid_days": 15, "send_on": "None", "status": "Active"})
	insert("COP-PAUSED", CouponOnPurchaseDoctype, "Active", map[string]interface{}{"name": "Paused", "min_bill": 2800, "discount_type": "Flat", "discount_value": 999, "valid_days": 30, "status": "Paused"})
	cust, _ := e.reachableCustomer("Asha Rao", CRMChannelWhatsApp)

	sell := func(cart, customer, sku string, qty int, price float64) map[string]interface{} {
		t.Helper()
		data := map[string]interface{}{"location": loc, "payment_mode": "Cash", "items": []map[string]interface{}{{"sku": sku, "qty": qty, "sale_price": price}}}
		if customer != "" {
			data["customer_id"] = customer
		}
		insert(cart, "POSCart", "Processing", data)
		if _, _, err := FinalizePOSCheckout(e.tenantID, cart, ""); err != nil {
			t.Fatalf("sale %s: %v", cart, err)
		}
		var raw []byte
		if err := db.DB.QueryRow(`SELECT data FROM `+e.schema+`.documents WHERE id = $1`, cart).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out := map[string]interface{}{}
		_ = json.Unmarshal(raw, &out)
		return out
	}
	voucher := func(field, id string) string {
		t.Helper()
		return e.str(`SELECT COALESCE(data->>'`+field+`', '') FROM {s}.documents WHERE id = $1 AND doctype = 'Voucher'`, id)
	}
	today := time.Now().In(crmLocation(e.schema))

	// A Nike bill of 3000 reaches the whole-bill rule (2000) and the Nike rule
	// (2500); the paused rule (2800) does not count. The Nike rule wins.
	nike := issuedCouponFromCart(sell("CART-CP1", cust, "ITEM-NK", 1, 3000))
	if nike == nil || nike.Gives != "Rs 300 off" {
		t.Fatalf("the Nike bill earns the Nike rule's coupon: %+v", nike)
	}
	if voucher("issued_rule", nike.ID) != "COP-NIKE" || voucher("issued_on_bill", nike.ID) != "CART-CP1" || voucher("customer_id", nike.ID) != cust || voucher("max_uses", nike.ID) != "1" {
		t.Errorf("the coupon is the customer's, used once, from its rule and bill")
	}
	if voucher("valid_from", nike.ID) != today.Format("2006-01-02") || voucher("expiry_date", nike.ID) != today.AddDate(0, 0, 14).Format("2006-01-02") {
		t.Errorf("starts today, valid 15 days: %s to %s", voucher("valid_from", nike.ID), voucher("expiry_date", nike.ID))
	}
	if n := e.count(`SELECT COUNT(*) FROM {s}.crm_sends WHERE run_kind = 'coupon' AND run_id = $1`, nike.ID); n != 0 {
		t.Errorf("a rule that sends on None queues nothing: %d", n)
	}
	if line := nike.Line(); !strings.Contains(line, nike.Code) || !strings.Contains(line, today.Format("2 Jan 2006")) {
		t.Errorf("the receipt line has the code and the dates: %q", line)
	}

	// Two Adidas tees, 2000: only the whole-bill rule; it starts tomorrow and is sent.
	adidas := issuedCouponFromCart(sell("CART-CP2", cust, "ITEM-AD", 2, 1000))
	if adidas == nil || adidas.Gives != "Rs 100 off" {
		t.Fatalf("the Adidas bill earns the whole-bill coupon: %+v", adidas)
	}
	if want := today.AddDate(0, 0, 1).Format("2006-01-02"); voucher("valid_from", adidas.ID) != want || adidas.From != want {
		t.Errorf("starts after 1 day: %s, want %s", voucher("valid_from", adidas.ID), want)
	}
	if n := e.count(`SELECT COUNT(*) FROM {s}.crm_sends WHERE run_kind = 'coupon' AND run_id = $1 AND customer_id = $2 AND channel = $3`, adidas.ID, cust, CRMChannelWhatsApp); n != 1 {
		t.Errorf("the coupon is queued on WhatsApp once: %d", n)
	}
	// The Audit trail names the rule for the note on the bill (406.3).
	if n := e.count(`SELECT COUNT(*) FROM {s}.audit_logs WHERE entity_id = 'CART-CP2' AND user_id = $1`, couponAuditActor); n != 1 {
		t.Errorf("the bill's coupon note is logged as the rule once: %d", n)
	}

	// Below every rule, and a bill with no customer: no coupon.
	if c := issuedCouponFromCart(sell("CART-CP3", cust, "ITEM-AD", 1, 1000)); c != nil {
		t.Errorf("a 1000 bill earns nothing: %+v", c)
	}
	if c := issuedCouponFromCart(sell("CART-CP4", "", "ITEM-NK", 1, 3000)); c != nil {
		t.Errorf("a bill without a customer earns nothing: %+v", c)
	}

	// --- a full return ends the unused coupon and its message --------------------
	e.exec(`UPDATE {s}.documents SET data = data || '{"used_count": 1}'::jsonb WHERE id = $1`, nike.ID)
	for i, bill := range []string{"CART-CP2", "CART-CP1"} {
		amount := []float64{2000, 3000}[i]
		insert("RR-CP"+bill[len(bill)-1:], "ReturnRequest", "Closed", map[string]interface{}{"original_order_id": bill, "total_refund_eligible": amount})
		for _, fn := range crmEventHandlers[CRMEventReturn] {
			fn(e.schema, crmEvent{CustomerID: cust, Type: CRMEventReturn, RefID: "RR-CP", Payload: map[string]interface{}{"bill": bill}})
		}
	}
	if st := e.str(`SELECT status FROM {s}.documents WHERE id = $1`, adidas.ID); st != "Ended" {
		t.Errorf("the returned bill's unused coupon ends: %s", st)
	}
	if st := e.str(`SELECT status || ' ' || COALESCE(reason_code, '') FROM {s}.crm_sends WHERE run_kind = 'coupon' AND run_id = $1`, adidas.ID); st != "Cancelled COUPON_ENDED" {
		t.Errorf("its message is cancelled: %s", st)
	}
	if n := e.count(`SELECT COUNT(*) FROM {s}.audit_logs WHERE entity_id = $1 AND user_id = $2`, adidas.ID, couponAuditActor); n != 1 {
		t.Errorf("the ended coupon is logged as the rule once: %d", n)
	}
	if st := e.str(`SELECT status FROM {s}.documents WHERE id = $1`, nike.ID); st != "Active" {
		t.Errorf("a coupon already used stays as it is: %s", st)
	}

	// --- a message that cannot be queued never costs the coupon ------------------
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	kept, err := crmIssueRewardCouponTx(tx, e.schema, crmRewardCoupon{Source: "purchase", CustomerID: cust, DiscountType: "Flat", Value: 50, ValidDays: 10,
		Channel: CRMChannelWhatsApp, TemplateID: "TPL-GONE"})
	if err != nil || kept == nil {
		tx.Rollback()
		t.Fatalf("a lost template does not stop the coupon: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit after a failed send: %v", err)
	}
	if voucher("code", kept.ID) != kept.Code {
		t.Error("the coupon is saved")
	}

	// --- 397.5 referral coupons --------------------------------------------------
	e.set("crm.referral_reward_points", "50")
	e.set(SettingReferralWelcomeCoupon, "150")
	e.set(SettingReferralRewardAs, "coupon")
	e.set(SettingReferralRewardCoupon, "200")
	ref, _ := e.customer("Isha Bose", nil)
	friend, _ := e.customer("Jai Bose", nil)
	rcode, err := CRMReferralCode(e.tenantID, ref)
	if err != nil {
		t.Fatal(err)
	}
	r, err := RecordCRMReferral(e.tenantID, friend, rcode, "test")
	if err != nil || r.Status != "Waiting" {
		t.Fatalf("referral: %+v %v", r, err)
	}
	if r.WelcomeCoupon != "Rs 150 off" || r.RewardPoints != 0 {
		t.Errorf("the friend gets a 150 coupon and the reward is not points: %+v", r)
	}
	crmGiveWelcomeCoupon(e.schema, r.ID)
	if n := e.count(`SELECT COUNT(*) FROM {s}.documents WHERE doctype = 'Voucher' AND data->>'customer_id' = $1 AND data->>'issued_by' = 'referral_welcome'`, friend); n != 1 {
		t.Errorf("one welcome coupon: %d", n)
	}
	bill := e.bill(friend, 1200, 0, 1)
	crmReferralOnBill(e.schema, crmEvent{CustomerID: friend, RefID: bill})
	e.exec(`UPDATE {s}.crm_referrals SET qualifies_on = CURRENT_DATE - 1 WHERE id = $1`, r.ID)
	crmReleaseReferrals(e.schema)
	crmReleaseReferrals(e.schema)
	if n := e.count(`SELECT COUNT(*) FROM {s}.documents WHERE doctype = 'Voucher' AND data->>'customer_id' = $1 AND data->>'issued_by' = 'referral_reward'`, ref); n != 1 {
		t.Errorf("the referrer gets one coupon: %d", n)
	}
	if n := e.count(`SELECT COALESCE(SUM(points), 0) FROM {s}.loyalty_point_ledger WHERE customer_id = $1 AND reference_doctype = 'CRMReferral'`, ref); n != 0 {
		t.Errorf("and no points: %d", n)
	}
	list, err := ListCRMReferrals(e.tenantID, ref)
	if err != nil || len(list) != 1 || list[0].Status != "Released" || list[0].Reward != "Rs 200 off" || list[0].WelcomeCoupon != "Rs 150 off" {
		t.Fatalf("the list shows both coupons, never the codes: %+v %v", list, err)
	}
}
