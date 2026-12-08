package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"wholeops_erp/engines"
)

// Stage 73.2.11 - manual loyalty point adjustments (engines/loyalty_admin.go).
// Raised by a Store Manager or HR/Admin; at or above the approval value they
// wait for another manager under Approvals.

// handleLoyaltyAdjustments - POST /api/v1/loyalty/adjustments
// {customer_id, points (+ credit / - debit), reason_code, note}, and
// GET /api/v1/loyalty/adjustments?customer_id= .
func handleLoyaltyAdjustments(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method == http.MethodGet {
		list, err := engines.ListLoyaltyAdjustments(tenantID, strings.TrimSpace(r.URL.Query().Get("customer_id")))
		if err != nil {
			writeEngineError(w, r, err, http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"adjustments": list})
		return
	}
	if !requireStoreManager(w, r) {
		return
	}
	var req struct {
		CustomerID string `json:"customer_id"`
		Points     int    `json:"points"`
		ReasonCode string `json:"reason_code"`
		Note       string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request")
		return
	}
	adj, err := engines.RequestLoyaltyAdjustment(tenantID, req.CustomerID, req.Points, req.ReasonCode, req.Note,
		r.Header.Get("Resolved-User-ID"), r.Header.Get("Resolved-Role"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(adj)
}

// handleLoyaltyVoucherOverview - GET /api/v1/loyalty/vouchers (Stage 55.17):
// every voucher in words - what it gives, for whom, where, its dates, whether
// it can be used now and why not, and what it has taken off paid bills.
func handleLoyaltyVoucherOverview(w http.ResponseWriter, r *http.Request) {
	list, err := engines.ListVoucherOverview(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Role"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"vouchers": list})
}

// handleCouponGenerate - POST /api/v1/loyalty/coupons/generate {count, terms}
// (397.3): N coupons with unguessable codes, returned once for printing.
// The role must be able to create coupons; the engine checks it sees codes.
func handleCouponGenerate(w http.ResponseWriter, r *http.Request) {
	tenantID, role := r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Role")
	if ok, err := checkPermission(tenantID, role, "Voucher", "create"); err != nil || !ok {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return
	}
	var in engines.CouponBatchInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request")
		return
	}
	out, err := engines.GenerateCoupons(tenantID, r.Header.Get("Resolved-User-ID"), r.Header.Get("Resolved-Username"), role, in)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(out)
}

// handleCouponSlip - GET /api/v1/loyalty/coupons/{id}/slip (397.3): one
// coupon's printed words, for a role that may read coupons and sees codes.
func handleCouponSlip(w http.ResponseWriter, r *http.Request) {
	tenantID, role := r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Role")
	if ok, err := checkPermission(tenantID, role, "Voucher", "read"); err != nil || !ok {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return
	}
	out, err := engines.CouponSlip(tenantID, role, r.PathValue("id"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	engines.LogAuditEvent(tenantID, r.Header.Get("Resolved-User-ID"), "COUPON_PRINTED", "SUCCESS", "coupon "+r.PathValue("id"))
	_ = json.NewEncoder(w).Encode(out)
}

// handleCouponExport - POST /api/v1/loyalty/coupons/export {count} (403.6):
// the coupon list's CSV is made in the browser, so the browser reports it
// here first. The path makes it a bulk export: the middleware logs
// DATA_EXPORT and the export freeze refuses it, and then nothing downloads.
func handleCouponExport(w http.ResponseWriter, r *http.Request) {
	tenantID, role := r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Role")
	if ok, err := checkPermission(tenantID, role, "Voucher", "read"); err != nil || !ok {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return
	}
	var in struct {
		Count int `json:"count"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Count < 1 {
		writeAPIErrorGeneric(w, r, http.StatusBadRequest, "Say how many coupons are exported.")
		return
	}
	codes := "masked codes"
	if engines.RoleSeesVoucherCodes(tenantID, role) {
		codes = "full codes"
	}
	engines.LogAuditEvent(tenantID, r.Header.Get("Resolved-User-ID"), "COUPON_CODES_EXPORTED", "SUCCESS",
		fmt.Sprintf("%d coupons, %s, by %s", in.Count, codes, r.Header.Get("Resolved-Username")))
	w.WriteHeader(http.StatusNoContent)
}

// handleLoyaltyCampaignOverview - GET /api/v1/loyalty/campaigns (Stage
// 55.17): every campaign with who it would pick today and what it has brought
// in so far.
func handleLoyaltyCampaignOverview(w http.ResponseWriter, r *http.Request) {
	list, err := engines.ListCampaignOverview(r.Header.Get("Resolved-Tenant-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"campaigns": list})
}

// handleLoyaltyTransfers - Stage 146.2.6. GET /api/v1/loyalty/transfers?customer_id=
// {enabled, transfers}; POST {from_customer, to_customer, points} starts a
// transfer and sends the sender a one-time code.
func handleLoyaltyTransfers(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method == http.MethodGet {
		out := map[string]interface{}{"enabled": engines.LoyaltyTransfersEnabled(tenantID), "transfers": []engines.LoyaltyTransfer{}}
		if id := strings.TrimSpace(r.URL.Query().Get("customer_id")); id != "" {
			list, err := engines.ListLoyaltyPointsTransfers(tenantID, id)
			if err != nil {
				writeEngineError(w, r, err, http.StatusInternalServerError)
				return
			}
			out["transfers"] = list
		}
		_ = json.NewEncoder(w).Encode(out)
		return
	}
	if !requireStoreManager(w, r) {
		return
	}
	var req struct {
		FromCustomer string `json:"from_customer"`
		ToCustomer   string `json:"to_customer"`
		Points       int    `json:"points"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request")
		return
	}
	t, err := engines.RequestLoyaltyPointsTransfer(tenantID, req.FromCustomer, req.ToCustomer, req.Points, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(t)
}

// handleLoyaltyTransferConfirm - POST /api/v1/loyalty/transfers/{id}/confirm
// {otp}: the code the sender read out; posts, or waits for approval.
func handleLoyaltyTransferConfirm(w http.ResponseWriter, r *http.Request) {
	if !requireStoreManager(w, r) {
		return
	}
	var req struct {
		OTP string `json:"otp"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request")
		return
	}
	t, err := engines.ConfirmLoyaltyPointsTransfer(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), req.OTP,
		r.Header.Get("Resolved-User-ID"), r.Header.Get("Resolved-Role"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(t)
}
