package engines

// 397.3: Generate makes N coupons with the same terms in one go, each with an
// unguessable code (the campaign alphabet, crmCode), so whoever holds one
// cannot work out the next. The codes come back once, for printing; on the
// list they are masked for a role that does not see coupon codes, because a
// generated code is private (voucherCodePrivate). With approval on (403.4)
// they are made as Draft and each goes to the approver.

import (
	"encoding/json"
	"fmt"
	"strings"
	"wholeops_erp/db"
)

const couponBatchMax = 500

// CouponBatchInput is one Generate: how many, and the Voucher terms they share.
type CouponBatchInput struct {
	Count int                    `json:"count"`
	Terms map[string]interface{} `json:"terms"`
}

// CouponPrintLine is one generated coupon, with what its printed slip shows.
type CouponPrintLine struct {
	ID   string `json:"id"`
	Code string `json:"code"`
}

// CouponBatch is what Generate made.
type CouponBatch struct {
	Batch   string            `json:"batch"`
	Status  string            `json:"status"`
	Gives   string            `json:"gives"`
	Valid   string            `json:"valid"`
	Terms   []string          `json:"terms"`
	Coupons []CouponPrintLine `json:"coupons"`
}

// couponBatchFields are the terms a batch may set: the coupon rules less the
// code (made here) and the customer (a printed coupon is for whoever holds it).
func couponBatchTerms(in map[string]interface{}) map[string]interface{} {
	out := map[string]interface{}{}
	for _, f := range voucherRuleFields {
		if f.key == "code" || f.key == "customer_id" {
			continue
		}
		if v, ok := in[f.key]; ok && strings.TrimSpace(fmt.Sprint(voucherBlank(v))) != "" {
			out[f.key] = v
		}
	}
	return out
}

// GenerateCoupons makes the batch. The role must be able to create coupons
// and see full codes; the caller checks the first, this checks the second.
func GenerateCoupons(tenantID, userID, username, role string, in CouponBatchInput) (*CouponBatch, error) {
	if in.Count < 1 || in.Count > couponBatchMax {
		return nil, couponErr("count", "make 1 to %d coupons at a time", couponBatchMax)
	}
	if !RoleSeesVoucherCodes(tenantID, role) {
		return nil, couponErr("count", "your role does not see full coupon codes, so it cannot print them (Settings › CRM › Roles that see full coupon codes)")
	}
	terms := couponBatchTerms(in.Terms)
	if strField(terms, "discount_type") != "Flat" {
		terms["discount_type"] = "Percentage"
	}
	if numFromInterface(terms["max_uses"]) <= 0 {
		terms["max_uses"] = 1
	}
	if err := validateVoucherFields(terms); err != nil {
		return nil, err
	}
	status := "Active"
	approval := VoucherApprovalOn(tenantID)
	if approval {
		if err := voucherApproverSet(tenantID); err != nil {
			return nil, err
		}
		status = "Draft"
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	batch := NewDocID("CPB")
	out := &CouponBatch{Batch: batch, Status: status}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	for i := 0; i < in.Count; i++ {
		var code string
		for try := 0; ; try++ {
			if try == 20 {
				return nil, fmt.Errorf("could not find a free coupon code")
			}
			if code, err = crmCode("C", 10); err != nil {
				return nil, err
			}
			if seen[code] {
				continue
			}
			taken, err := voucherCodeTaken(schema, code, "")
			if err != nil {
				return nil, err
			}
			if !taken {
				break
			}
		}
		seen[code] = true
		data := map[string]interface{}{}
		for k, v := range terms {
			data[k] = v
		}
		data["code"], data["status"], data["used_count"], data["generated"], data["batch"] = code, status, 0, true, batch
		id := NewDocID("VCH")
		if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'Voucher', $2, $3, $4)`, schema),
			id, crmJSON(data), status, firstNonEmpty(username, userID)); err != nil {
			return nil, err
		}
		out.Coupons = append(out.Coupons, CouponPrintLine{ID: id, Code: code})
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	LogAuditEvent(tenantID, userID, "COUPON_BATCH_GENERATED", "SUCCESS", fmt.Sprintf("%d coupons, batch %s, %s", in.Count, batch, status))
	if approval {
		failed := 0
		for _, c := range out.Coupons {
			if err := SubmitForApproval(tenantID, "Voucher", c.ID, userID, role); err != nil {
				failed++
			}
		}
		out.Status = "Pending Approval"
		if failed > 0 {
			out.Status = fmt.Sprintf("Pending Approval (%d stay Draft: submit them from the list)", failed)
			LogAuditEvent(tenantID, userID, "COUPON_SUBMIT_FAILED", "FAILED", fmt.Sprintf("batch %s: %d of %d not submitted", batch, failed, in.Count))
		}
	}
	v := voucherFromData(terms)
	out.Gives, out.Valid, out.Terms = couponSlipWords(v)
	return out, nil
}

// couponSlipWords is what a printed coupon says: what it gives, when it is
// valid, and its conditions, in a few words each.
func couponSlipWords(v Voucher) (gives, valid string, terms []string) {
	gives = fmt.Sprintf("Rs %d off", v.DiscountValue)
	if v.DiscountType == "Percentage" {
		gives = fmt.Sprintf("%d%% off", v.DiscountValue)
		if v.MaxDiscount > 0 {
			gives += fmt.Sprintf(", up to Rs %.0f", v.MaxDiscount)
		}
	}
	switch {
	case v.ValidFrom != "" && v.ExpiryDate != "":
		valid = v.ValidFrom + " to " + v.ExpiryDate
	case v.ExpiryDate != "":
		valid = "Until " + v.ExpiryDate
	case v.ValidFrom != "":
		valid = "From " + v.ValidFrom
	}
	if v.MinBill > 0 {
		terms = append(terms, fmt.Sprintf("Bill of Rs %.0f or more", v.MinBill))
	}
	switch v.Channel {
	case VoucherChannelPOS:
		terms = append(terms, "In store only")
	case VoucherChannelOnline:
		terms = append(terms, "Online only")
	}
	for _, s := range []struct{ label, list string }{{"Stores", v.Stores}, {"Cities", v.Cities}, {"Brands", v.Brands}, {"Categories", v.Categories}} {
		if strings.TrimSpace(s.list) != "" {
			terms = append(terms, s.label+": "+strings.TrimSpace(s.list))
		}
	}
	if v.NotWithOffers {
		terms = append(terms, "Not with other offers")
	}
	if v.MaxUses > 1 {
		terms = append(terms, fmt.Sprintf("Use %d times", v.MaxUses))
	} else {
		terms = append(terms, "One use")
	}
	return gives, valid, terms
}

// CouponSlip is one existing coupon's printed words (397.3 Print from the
// list). A role that does not see full codes cannot print one.
func CouponSlip(tenantID, role, docID string) (*CouponBatch, error) {
	if !RoleSeesVoucherCodes(tenantID, role) {
		return nil, couponErr("code", "your role does not see full coupon codes, so it cannot print them")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var raw []byte
	var status string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT data, status FROM %s.documents WHERE id = $1 AND doctype = 'Voucher' AND deleted_at IS NULL`, schema), docID).Scan(&raw, &status); err != nil {
		return nil, couponErr("code", "no such coupon")
	}
	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	v := voucherFromData(data)
	out := &CouponBatch{Batch: strField(data, "batch"), Status: status, Coupons: []CouponPrintLine{{ID: docID, Code: v.Code}}}
	out.Gives, out.Valid, out.Terms = couponSlipWords(v)
	return out, nil
}
