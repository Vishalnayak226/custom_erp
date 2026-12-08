package engines

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"wholeops_erp/db"
)

// Ask 403 (the voucher BRD fit-gap): the rules a coupon follows. The record
// type stays Voucher (403.9); screens and guides call it a coupon.
//
//   - 403.1 save checks: a value above 0, a percentage of 1-90, an end after
//     the start, one code in any letter case, and a used coupon's code and
//     discount are fixed.
//   - 403.2 / 397.2 limits and scope: a Rs cap on a % coupon, uses per
//     customer, a minimum bill, stores / cities / brands / categories, and a
//     campaign's discount budget (used plus held), each refused with the
//     reason. voucher_redemptions keeps one row per use.
//   - 403.3 not with offers: the till keeps the offers or the coupon,
//     whichever leaves the lower bill.
//   - 403.4 approval: with crm.voucher_approval on, a new coupon, or a change
//     to a live one's terms, waits as Draft for the Voucher approval rule.
//   - 403.5 a lock on code entry after 5 wrong coupon or gift card numbers.
//   - 403.6 a customer's, a campaign's or a generated coupon's code is shown
//     as ••••AB12 to roles not named in crm.voucher_code_roles.

const (
	SettingVoucherApproval  = "crm.voucher_approval"
	SettingVoucherCodeRoles = "crm.voucher_code_roles"

	// CRMCodeCouponInvalid is a coupon that cannot be saved as it is (422).
	CRMCodeCouponInvalid = "CRMPLT-1133"
	// CRMCodeCouponLocked is code entry locked after wrong codes (429).
	CRMCodeCouponLocked = "CRMPLT-1134"

	voucherMaxPercent = 90
)

func init() {
	reg := func(d SettingDefinition) {
		d.Module = "CRM"
		RegisterSetting(d)
	}
	reg(SettingDefinition{Key: SettingVoucherApproval, Label: "Coupons need approval", Type: SettingTypeBool, Default: "false",
		Description: "On: a new coupon, or a change to a live coupon's discount, limits or dates, waits as Draft for the Voucher approval rule's approver (Settings > Approval Rules - set one first). Coupons a campaign issues follow the campaign's approval."})
	reg(SettingDefinition{Key: SettingVoucherCodeRoles, Label: "Roles that see full coupon codes", Type: SettingTypeString, Default: "Store Manager",
		Description: "Comma list of roles. Other roles see a customer's, a campaign's or a generated coupon's code as ••••AB12 on the coupon screens; administrators always see it in full."})
	RegisterApprovalDecisionHook("Voucher", false, voucherOnDecision)
}

func couponErr(field, format string, args ...interface{}) error {
	return &ValidationError{Code: CRMCodeCouponInvalid, SubFor: field, Message: fmt.Sprintf(format, args...)}
}

// --- 403.1 save checks -------------------------------------------------------

// voucherRuleFields are a coupon's terms: what changing one of them on a live
// coupon sends it for approval again (403.4), with its label for the change.
var voucherRuleFields = []struct{ key, label string }{
	{"code", "Code"}, {"discount_type", "Type"}, {"discount_value", "Discount"}, {"max_discount", "Max discount Rs"},
	{"min_bill", "Min bill Rs"}, {"max_uses", "Max uses"}, {"uses_per_customer", "Uses per customer"},
	{"valid_from", "From"}, {"expiry_date", "Expiry"}, {"customer_id", "Customer"}, {"channel", "Channel"},
	{"stores", "Stores"}, {"cities", "Cities"}, {"brands", "Brands"}, {"categories", "Categories"},
	{"not_with_offers", "Not with offers"},
}

var voucherNumberFields = map[string]bool{"discount_value": true, "max_discount": true, "min_bill": true, "max_uses": true, "uses_per_customer": true}

// validateVoucherFields is the field check every coupon save passes - the
// form, the API and a CSV import (validateDocumentWith).
func validateVoucherFields(data map[string]interface{}) error {
	value := numFromInterface(data["discount_value"])
	if value <= 0 {
		return couponErr("discount_value", "the discount must be more than 0")
	}
	if strField(data, "discount_type") == "Percentage" && value > voucherMaxPercent {
		return couponErr("discount_value", "a percentage coupon takes 1 to %d%% off", voucherMaxPercent)
	}
	from, to := strField(data, "valid_from"), strField(data, "expiry_date")
	if from != "" && to != "" && to < from {
		return couponErr("expiry_date", "the coupon ends on %s, before it starts on %s", to, from)
	}
	for _, f := range voucherRuleFields {
		if voucherNumberFields[f.key] && numFromInterface(data[f.key]) < 0 {
			return couponErr(f.key, "%s cannot be below 0", f.label)
		}
	}
	return nil
}

// voucherCodeTaken: another coupon, or an offer, already uses the code in
// some letter case. The till looks codes up without case, so SAVE10 and
// save10 would be one code.
func voucherCodeTaken(schema, code, exceptID string) (bool, error) {
	var taken bool
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s.documents WHERE deleted_at IS NULL AND id <> $2
		AND ((doctype = 'Voucher' AND UPPER(data->>'code') = UPPER($1)) OR (doctype = 'Offer' AND UPPER(data->>'coupon_code') = UPPER($1))))`, schema),
		strings.TrimSpace(code), exceptID).Scan(&taken)
	return taken, err
}

// validateVoucherSave runs on a coupon save from the form or the API
// (ValidateTransactionalRules): a masked code is kept, the code is one of a
// kind, and a used coupon keeps its code and discount and its use count.
func validateVoucherSave(tenantID, docID string, priorData, payload map[string]interface{}) error {
	restoreMaskedVoucherCode(priorData, payload)
	if code := strField(payload, "code"); code != "" && code != "PENDING-NUMBER" {
		schema, err := db.GetTenantSchema(tenantID)
		if err != nil {
			return err
		}
		if taken, err := voucherCodeTaken(schema, code, docID); err != nil {
			return err
		} else if taken {
			return couponErr("code", "code %s is already used by another coupon or an offer", strings.ToUpper(code))
		}
	}
	return voucherKeepUsedTerms(priorData, payload)
}

// voucherKeepUsedTerms: the use count and last bill are the redemption's,
// never the form's; once a coupon is used its code and discount are fixed.
func voucherKeepUsedTerms(prior, payload map[string]interface{}) error {
	if prior == nil {
		payload["used_count"] = 0
		delete(payload, "last_used_on")
		return nil
	}
	for _, k := range []string{"used_count", "last_used_on", "reinstated_from"} {
		if v, ok := prior[k]; ok {
			payload[k] = v
		} else {
			delete(payload, k)
		}
	}
	if used := int(numFromInterface(prior["used_count"])); used > 0 {
		for _, k := range []string{"code", "discount_type", "discount_value"} {
			if !voucherValueSame(k, prior[k], payload[k]) {
				return couponErr(k, "this coupon has been used %d time(s), so its code and discount are fixed - end it and make a new one", used)
			}
		}
	}
	return nil
}

func voucherValueSame(key string, a, b interface{}) bool {
	if voucherNumberFields[key] {
		return numFromInterface(a) == numFromInterface(b)
	}
	if key == "not_with_offers" {
		return truthy(a) == truthy(b)
	}
	return strings.EqualFold(strings.TrimSpace(fmt.Sprint(voucherBlank(a))), strings.TrimSpace(fmt.Sprint(voucherBlank(b))))
}

func voucherBlank(v interface{}) interface{} {
	if v == nil {
		return ""
	}
	return v
}

// voucherTermsChange is "Discount 10 → 20 · Max uses 5 → 10", blank when no
// term changed.
func voucherTermsChange(prior, payload map[string]interface{}) string {
	var parts []string
	for _, f := range voucherRuleFields {
		if voucherValueSame(f.key, prior[f.key], payload[f.key]) {
			continue
		}
		show := func(v interface{}) string {
			if f.key == "not_with_offers" {
				if truthy(v) {
					return "yes"
				}
				return "no"
			}
			if s := strings.TrimSpace(fmt.Sprint(voucherBlank(v))); s != "" {
				return s
			}
			return "-"
		}
		parts = append(parts, fmt.Sprintf("%s %s → %s", f.label, show(prior[f.key]), show(payload[f.key])))
	}
	return strings.Join(parts, " · ")
}

// --- 403.4 approval -----------------------------------------------------------

// VoucherApprovalOn reports the setting.
func VoucherApprovalOn(tenantID string) bool { return GetSettingBool(tenantID, SettingVoucherApproval) }

func voucherApproverSet(tenantID string) error {
	role, _, err := LowestApproverRoleForDoctype(tenantID, "Voucher")
	if err != nil {
		return err
	}
	if role == "" {
		return couponErr("status", "coupons need approval, but no one approves coupons yet - add a Voucher rule under Settings > Approval Rules first")
	}
	return nil
}

// PrepareVoucherSave runs on a coupon save after the checks. With approval
// on, a new coupon waits as Draft, a draft is sent again on each save, a
// coupon waiting for approval cannot change, and a live coupon whose terms
// change goes back to Draft with the change written for the approver.
// submit says the caller sends it for approval once it is written.
func PrepareVoucherSave(tenantID string, isCreate bool, priorStatus string, priorData, payload map[string]interface{}) (submit bool, err error) {
	if !VoucherApprovalOn(tenantID) {
		return false, nil
	}
	if isCreate {
		if err := voucherApproverSet(tenantID); err != nil {
			return false, err
		}
		payload["status"] = "Draft"
		return true, nil
	}
	newStatus := strings.TrimSpace(fmt.Sprint(voucherBlank(payload["status"])))
	switch priorStatus {
	case "Pending Approval":
		if newStatus != "" && newStatus != priorStatus {
			return false, couponErr("status", "this coupon is waiting for approval - only its approval moves it")
		}
		if voucherTermsChange(priorData, payload) != "" {
			return false, couponErr("status", "this coupon is waiting for approval - change it after it is decided")
		}
	case "Draft":
		if newStatus == "Ended" {
			return false, nil
		}
		if err := voucherApproverSet(tenantID); err != nil {
			return false, err
		}
		payload["status"] = "Draft"
		return true, nil
	case "Active", "Paused":
		if change := voucherTermsChange(priorData, payload); change != "" && newStatus != "Ended" {
			if err := voucherApproverSet(tenantID); err != nil {
				return false, err
			}
			payload["approval_note"] = change
			payload["status"] = "Draft"
			return true, nil
		}
	}
	return false, nil
}

// ImportVoucherRow holds a CSV row to a coupon's save rules: one code in
// any case (in the file and stored), a used coupon keeps its terms, and with
// approval on a new row is a Draft - sent from the list with Submit for
// approval - while a live coupon's terms change only on its screen.
func ImportVoucherRow(tenantID string, isCreate bool, prior, docData map[string]interface{}, seen map[string]bool) error {
	restoreMaskedVoucherCode(prior, docData)
	if code := strings.ToUpper(strField(docData, "code")); code != "" && code != "PENDING-NUMBER" {
		if seen[code] {
			return couponErr("code", "code %s appears twice in this file", code)
		}
		seen[code] = true
		if prior == nil || !strings.EqualFold(strField(prior, "code"), code) {
			schema, err := db.GetTenantSchema(tenantID)
			if err != nil {
				return err
			}
			if taken, err := voucherCodeTaken(schema, code, strField(docData, "id")); err != nil {
				return err
			} else if taken {
				return couponErr("code", "code %s is already used by another coupon or an offer", code)
			}
		}
	}
	if err := voucherKeepUsedTerms(prior, docData); err != nil {
		return err
	}
	if !VoucherApprovalOn(tenantID) {
		return nil
	}
	if isCreate {
		if err := voucherApproverSet(tenantID); err != nil {
			return err
		}
		docData["status"] = "Draft"
		return nil
	}
	newStatus := strField(docData, "status")
	switch priorStatus := strField(prior, "status"); priorStatus {
	case "Pending Approval":
		if newStatus != priorStatus || voucherTermsChange(prior, docData) != "" {
			return couponErr("status", "this coupon is waiting for approval - change it after it is decided")
		}
	case "Draft":
		if newStatus != "Ended" {
			docData["status"] = "Draft"
		}
	case "Active", "Paused":
		if voucherTermsChange(prior, docData) != "" && newStatus != "Ended" {
			return couponErr("status", "coupons need approval - change a live coupon's terms on its screen")
		}
	}
	return nil
}

// voucherOnDecision turns the approval engine's Approved / Rejected into the
// coupon's own Active / Draft.
func voucherOnDecision(tenantID, docID, decision, actorUserID string) {
	data, _, _, err := fetchDocument(tenantID, "Voucher", docID)
	if err != nil {
		return
	}
	status := "Active"
	if decision == "Rejected" {
		status = "Draft"
	} else {
		delete(data, "approval_note")
	}
	if err := setDocumentStatus(tenantID, "Voucher", docID, status, data); err != nil {
		LogSystemError(tenantID, "", "ERROR", "voucherOnDecision", fmt.Sprintf("coupon %s: %v", docID, err), "")
		return
	}
	LogAuditEvent(tenantID, actorUserID, "COUPON_"+strings.ToUpper(decision), "SUCCESS", fmt.Sprintf("Coupon %s is %s", docID, status))
}

// --- 403.2 limits ---------------------------------------------------------------

// voucherAmountPaise is a coupon's discount on basePaise, capped by its Rs
// cap and by the base itself.
func voucherAmountPaise(v Voucher, basePaise int64) (int64, error) {
	var d int64
	switch v.DiscountType {
	case "Percentage":
		d = basePaise * int64(v.DiscountValue) / 100
		if v.MaxDiscount > 0 {
			if limit := RupeesToPaise(v.MaxDiscount); d > limit {
				d = limit
			}
		}
	case "Flat":
		d = RupeesToPaise(float64(v.DiscountValue))
	default:
		return 0, fmt.Errorf("coupon %q has an unknown discount type %q", v.Code, v.DiscountType)
	}
	if d > basePaise {
		d = basePaise
	}
	if d < 0 {
		d = 0
	}
	return d, nil
}

// voucherWorstCase is the most one use of the coupon can give: the flat
// value or the Rs cap; 0 when a % coupon has no cap (no limit to state).
func voucherWorstCase(discountType string, value, maxDiscount float64) float64 {
	if discountType == "Flat" {
		return value
	}
	return maxDiscount
}

type sqlQueryer interface {
	QueryRow(string, ...interface{}) *sql.Row
}

var voucherRedemptionsReady sync.Map // schema -> bool

func voucherHasRedemptions(q sqlQueryer, schema string) bool {
	if v, ok := voucherRedemptionsReady.Load(schema); ok {
		return v.(bool)
	}
	var ok bool
	_ = q.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, schema+".voucher_redemptions").Scan(&ok)
	if ok {
		voucherRedemptionsReady.Store(schema, true)
	}
	return ok
}

// checkVoucherCustomerUses: a coupon with uses per customer needs a known
// customer, who has used it fewer times than that (bills other than refID).
func checkVoucherCustomerUses(q sqlQueryer, schema string, v Voucher, customerID, refID string) error {
	if v.UsesPerCustomer <= 0 {
		return nil
	}
	if strings.TrimSpace(customerID) == "" {
		return fmt.Errorf("coupon %q is %d use(s) per customer - add the customer to the bill", v.Code, v.UsesPerCustomer)
	}
	if !voucherHasRedemptions(q, schema) {
		return nil
	}
	var n int
	if err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.voucher_redemptions WHERE UPPER(code) = UPPER($1) AND customer_id = $2 AND ref_id <> $3`, schema),
		v.Code, customerID, refID).Scan(&n); err != nil {
		return err
	}
	if n >= v.UsesPerCustomer {
		return fmt.Errorf("coupon %q has been used %d time(s) by this customer - its limit", v.Code, n)
	}
	return nil
}

// checkVoucherBudget: a campaign coupon fits in what is left of the
// campaign's discount budget after the discount already given and the most
// the codes held at other checkouts can give. The caller holds the budget's
// lock when it is about to spend.
func checkVoucherBudget(q sqlQueryer, schema string, v Voucher, refID string, discountPaise int64) error {
	if v.CampaignID == "" || !voucherHasRedemptions(q, schema) {
		return nil
	}
	var budget float64
	if err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(%s, 0) FROM %s.documents WHERE id = $1 AND doctype = 'Campaign'`,
		crmNumSQL("data->'voucher'->>'discount_budget'"), schema), v.CampaignID).Scan(&budget); err != nil || budget <= 0 {
		return nil // no campaign or no budget: no limit
	}
	var used int64
	if err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(discount_paise), 0) FROM %s.voucher_redemptions WHERE campaign_id = $1 AND ref_id <> $2`, schema),
		v.CampaignID, refID).Scan(&used); err != nil {
		return err
	}
	var held float64
	if crmHasReservations(q, schema) {
		if err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(CASE WHEN v.data->>'discount_type' = 'Flat' THEN COALESCE(%[2]s, 0) ELSE COALESCE(%[3]s, 0) END), 0)
			FROM %[1]s.crm_voucher_reservations r JOIN %[1]s.documents v ON v.doctype = 'Voucher' AND v.deleted_at IS NULL AND UPPER(v.data->>'code') = UPPER(r.code)
			WHERE r.status = 'Reserved' AND r.expires_at > LOCALTIMESTAMP AND r.ref_id <> $2 AND v.data->>'campaign_id' = $1`,
			schema, crmNumSQL("v.data->>'discount_value'"), crmNumSQL("v.data->>'max_discount'")), v.CampaignID, refID).Scan(&held); err != nil {
			return err
		}
	}
	budgetPaise := RupeesToPaise(budget)
	if used+RupeesToPaise(held)+discountPaise > budgetPaise {
		return fmt.Errorf("coupon %q would go over its campaign's discount budget (Rs %.0f; Rs %.0f given, Rs %.0f held at checkouts)",
			v.Code, budget, PaiseToRupees(used), held)
	}
	return nil
}

// recordVoucherUseTx writes the use's row (403.2), once per coupon and bill.
func recordVoucherUseTx(tx *sql.Tx, schema string, v Voucher, customerID, refID, channel string, discountPaise int64) error {
	if !voucherHasRedemptions(tx, schema) {
		return nil
	}
	_, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.voucher_redemptions (code, customer_id, ref_id, channel, discount_paise, campaign_id)
		VALUES ($1, NULLIF($2, ''), $3, $4, $5, NULLIF($6, '')) ON CONFLICT (code, ref_id) DO NOTHING`, schema),
		strings.ToUpper(v.Code), customerID, refID, channel, discountPaise, v.CampaignID)
	return err
}

// --- 397.2 / 403.3 the bill ----------------------------------------------------

// tillBill is what a coupon's scope and "not with offers" need to know about
// the bill, line for line with the quote.
type tillBill struct {
	Location    string
	Skus        []string
	Left        []int64 // each line's value after the offers, paise
	Full        []int64 // each line's value before the offers, paise
	OffersPaise int64   // what the offers took off
	HasGifts    bool    // a free gift came with the offers
}

// voucherStoreAllowed: the bill's store is in the coupon's stores and cities
// (blank = all). A store matches by id or code; a city by the store's city.
func voucherStoreAllowed(schema string, v Voucher, location string) (bool, error) {
	if strings.TrimSpace(v.Stores) == "" && strings.TrimSpace(v.Cities) == "" {
		return true, nil
	}
	id, code, city := location, "", ""
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT id, COALESCE(data->>'code', ''), COALESCE(data->>'city', '') FROM %s.documents
		WHERE doctype = 'Location' AND (id = $1 OR data->>'code' = $1) LIMIT 1`, schema), location).Scan(&id, &code, &city)
	if strings.TrimSpace(v.Stores) != "" && !storeListed(v.Stores, id) && (code == "" || !storeListed(v.Stores, code)) {
		return false, nil
	}
	if strings.TrimSpace(v.Cities) != "" && (city == "" || !storeListed(v.Cities, city)) {
		return false, nil
	}
	return true, nil
}

// voucherLineScope marks the lines a coupon with brands or categories counts
// (nil: every line).
func voucherLineScope(schema string, v Voucher, skus []string) ([]bool, error) {
	if strings.TrimSpace(v.Brands) == "" && strings.TrimSpace(v.Categories) == "" {
		return nil, nil
	}
	type itemTags struct{ brand, category string }
	tags := map[string]itemTags{}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT data->>'code', COALESCE(data->>'brand', ''), COALESCE(data->>'category', '')
		FROM %s.documents WHERE doctype = 'Item' AND deleted_at IS NULL AND data->>'code' = ANY($1)`, schema), pqStringArray(skus))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sku string
		var t itemTags
		if rows.Scan(&sku, &t.brand, &t.category) == nil {
			tags[sku] = t
		}
	}
	in := make([]bool, len(skus))
	for i, sku := range skus {
		t := tags[sku]
		in[i] = (strings.TrimSpace(v.Brands) == "" || (t.brand != "" && storeListed(v.Brands, t.brand))) &&
			(strings.TrimSpace(v.Categories) == "" || (t.category != "" && storeListed(v.Categories, t.category)))
	}
	return in, rows.Err()
}

func scopedWeights(values []int64, in []bool) ([]int64, int64) {
	out := make([]int64, len(values))
	var sum int64
	for i, w := range values {
		if w > 0 && (in == nil || in[i]) {
			out[i] = w
			sum += w
		}
	}
	return out, sum
}

// priceTillVoucher is one coupon on one till bill: every rule, then what it
// takes off and which lines carry it.
func priceTillVoucher(schema string, v Voucher, customerID string, bill tillBill) (*TillVoucher, error) {
	if err := checkVoucherUsable(v, customerID, VoucherChannelPOS); err != nil {
		return nil, err
	}
	if err := checkVoucherCustomerUses(db.DB, schema, v, customerID, ""); err != nil {
		return nil, err
	}
	if ok, err := voucherStoreAllowed(schema, v, bill.Location); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("coupon %q is not for this store", v.Code)
	}
	_, billLeft := scopedWeights(bill.Left, nil)
	if v.MinBill > 0 && billLeft < RupeesToPaise(v.MinBill) {
		return nil, fmt.Errorf("coupon %q needs a bill of at least Rs %.0f", v.Code, v.MinBill)
	}
	in, err := voucherLineScope(schema, v, bill.Skus)
	if err != nil {
		return nil, err
	}
	weights, base := scopedWeights(bill.Left, in)
	if base <= 0 {
		if in != nil {
			return nil, fmt.Errorf("coupon %q is for other brands or categories - none on this bill", v.Code)
		}
		return nil, fmt.Errorf("coupon %q has nothing left to take off this bill", v.Code)
	}
	d, err := voucherAmountPaise(v, base)
	if err != nil {
		return nil, err
	}
	tv := &TillVoucher{Code: v.Code, DiscountPaise: d, Weights: weights}
	if v.NotWithOffers && bill.OffersPaise > 0 {
		if bill.HasGifts {
			return nil, fmt.Errorf("coupon %q is not with offers, and this bill has a free gift", v.Code)
		}
		fullWeights, fullBase := scopedWeights(bill.Full, in)
		alone, err := voucherAmountPaise(v, fullBase)
		if err != nil {
			return nil, err
		}
		if alone <= bill.OffersPaise {
			return nil, fmt.Errorf("coupon %q is not with offers, and the offers save more (Rs %.2f against Rs %.2f)",
				v.Code, PaiseToRupees(bill.OffersPaise), PaiseToRupees(alone))
		}
		tv = &TillVoucher{Code: v.Code, DiscountPaise: alone, Weights: fullWeights, DropOffers: true}
	}
	if err := checkVoucherBudget(db.DB, schema, v, "", tv.DiscountPaise); err != nil {
		return nil, err
	}
	return tv, nil
}

// --- 403.5 wrong-code lockout ---------------------------------------------------

const (
	couponWrongLimit  = 5
	couponWrongWindow = 10 * time.Minute
	couponLockFor     = 10 * time.Minute
)

type couponTries struct {
	wrong       map[string]time.Time // a wrong code's hash -> last tried
	lockedUntil time.Time
}

// couponEntry is per server process: a restart lifts a lock, and the audit
// rows and the security event stay.
var couponEntry = struct {
	sync.Mutex
	users map[string]*couponTries
}{users: map[string]*couponTries{}}

func couponCodeHash(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:8])
}

// CouponEntryLocked refuses code entry for a user locked out (403.5).
func CouponEntryLocked(tenantID, userID string) error {
	if strings.TrimSpace(userID) == "" {
		return nil
	}
	couponEntry.Lock()
	t := couponEntry.users[tenantID+"|"+userID]
	var until time.Time
	if t != nil {
		until = t.lockedUntil
	}
	couponEntry.Unlock()
	if !time.Now().Before(until) {
		return nil
	}
	mins := int(math.Ceil(time.Until(until).Minutes()))
	return &ValidationError{Code: CRMCodeCouponLocked, Message: fmt.Sprintf(
		"code entry is locked after %d wrong coupon or gift card numbers - remove the code, or try again in %d min", couponWrongLimit, mins)}
}

// NoteWrongCouponCodes counts a user's wrong coupon codes or gift card
// numbers: each new one is logged without the code, and the fifth different
// one in 10 minutes locks code entry for 10 minutes (security events show it).
func NoteWrongCouponCodes(tenantID, userID string, codes []string) {
	if strings.TrimSpace(userID) == "" || len(codes) == 0 {
		return
	}
	now := time.Now()
	key := tenantID + "|" + userID
	couponEntry.Lock()
	t := couponEntry.users[key]
	if t == nil {
		t = &couponTries{wrong: map[string]time.Time{}}
		couponEntry.users[key] = t
	}
	for h, at := range t.wrong {
		if now.Sub(at) > couponWrongWindow {
			delete(t.wrong, h)
		}
	}
	fresh := 0
	for _, c := range codes {
		if strings.TrimSpace(c) == "" {
			continue
		}
		h := couponCodeHash(c)
		if _, seen := t.wrong[h]; !seen {
			fresh++
		}
		t.wrong[h] = now
	}
	locked := false
	if len(t.wrong) >= couponWrongLimit && !now.Before(t.lockedUntil) {
		t.lockedUntil = now.Add(couponLockFor)
		t.wrong = map[string]time.Time{}
		locked = true
	}
	if len(couponEntry.users) > 2000 {
		for k, u := range couponEntry.users {
			if len(u.wrong) == 0 && !now.Before(u.lockedUntil) {
				delete(couponEntry.users, k)
			}
		}
	}
	couponEntry.Unlock()
	if fresh > 0 {
		LogAuditEvent(tenantID, userID, "COUPON_CODE_WRONG", "FAILED", fmt.Sprintf("%d wrong coupon or gift card number(s) tried (the codes are not logged)", fresh))
	}
	if locked {
		LogAuditEvent(tenantID, userID, "COUPON_ENTRY_LOCKED", "LOCKED", fmt.Sprintf("code entry locked for %d min after %d wrong coupon or gift card numbers in %d min",
			int(couponLockFor.Minutes()), couponWrongLimit, int(couponWrongWindow.Minutes())))
	}
}

// WrongCouponCodes are the codes no offer took that are nothing at all: no
// offer's code and no coupon. A real code that did not apply here (it has a
// reason in known) is not wrong.
func WrongCouponCodes(tenantID string, unmatched []string, known map[string]string) []string {
	if len(unmatched) == 0 {
		return nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil
	}
	var wrong []string
	for _, c := range unmatched {
		if _, ok := known[c]; ok {
			continue
		}
		if taken, err := voucherCodeTaken(schema, c, ""); err != nil || taken {
			continue
		}
		wrong = append(wrong, c)
	}
	return wrong
}

// NoteGiftCardMiss counts a gift card number that is not a card (POSOFF-0431)
// as a wrong code; the masked number stands for it.
func NoteGiftCardMiss(tenantID, userID string, err error) {
	if verr, ok := err.(*ValidationError); ok && verr.Code == "POSOFF-0431" {
		NoteWrongCouponCodes(tenantID, userID, []string{"GC:" + verr.SubFor})
	}
}

// --- 403.6 masked codes ---------------------------------------------------------

// MaskVoucherCode shows the last four characters only.
func MaskVoucherCode(code string) string {
	r := []rune(strings.TrimSpace(code))
	if len(r) <= 4 {
		return "••••"
	}
	return "••••" + string(r[len(r)-4:])
}

// voucherCodePrivate: a code made for one customer, by a campaign or by
// Generate is a key to money; a shared code (DIWALI10) is printed on posters.
func voucherCodePrivate(data map[string]interface{}) bool {
	return strField(data, "customer_id") != "" || strField(data, "campaign_id") != "" || truthy(data["generated"])
}

// RoleSeesVoucherCodes: administrators and the roles in
// crm.voucher_code_roles see every coupon code in full.
func RoleSeesVoucherCodes(tenantID, role string) bool {
	if HasFullAccess(role) {
		return true
	}
	for _, r := range strings.Split(GetSettingString(tenantID, SettingVoucherCodeRoles), ",") {
		if r = strings.TrimSpace(r); r != "" && normalizeRoleKey(r) == normalizeRoleKey(role) {
			return true
		}
	}
	return false
}

// MaskVoucherCodes masks a private coupon code in place for a role that
// does not see codes - where every Voucher read passes (FilterFieldsForRole).
func MaskVoucherCodes(tenantID, role string, data map[string]interface{}) {
	if data == nil || !voucherCodePrivate(data) || RoleSeesVoucherCodes(tenantID, role) {
		return
	}
	if c := strField(data, "code"); c != "" {
		data["code"] = MaskVoucherCode(c)
	}
}

// restoreMaskedVoucherCode keeps the stored code when a role that sees it
// masked saves the coupon back unchanged.
func restoreMaskedVoucherCode(prior, payload map[string]interface{}) {
	if prior == nil {
		return
	}
	stored := strField(prior, "code")
	if stored != "" && strField(payload, "code") == MaskVoucherCode(stored) && MaskVoucherCode(stored) != stored {
		payload["code"] = stored
	}
}
