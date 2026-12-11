package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"wholeops_erp/engines"
)

// Stage 85.C: the customer at the till (engines/pos_customers.go).

// handlePOSCustomerLookup finds the customer with a mobile number, or (ask
// 215.2, gstin=) with a GSTIN for the till's B2B panel.
func handlePOSCustomerLookup(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if ok, err := checkPermission(tenantID, r.Header.Get("Resolved-Role"), "Customer", "read"); err != nil || !ok {
		writeAPIError(w, r, "GLOBAL-0011", "")
		return
	}
	if g := strings.TrimSpace(r.URL.Query().Get("gstin")); g != "" {
		c, found, err := engines.LookupCustomerByGSTIN(tenantID, g)
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"found": found, "gstin": strings.ToUpper(g), "customer": c})
		return
	}
	c, found, phone, err := engines.LookupCustomerByPhone(tenantID, strings.TrimSpace(r.URL.Query().Get("phone")))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"found": found, "phone": phone, "customer": c})
}

// handlePOSWalkInCustomer is the store's walk-in customer, made on first use.
func handlePOSWalkInCustomer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Store string `json:"store"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if strings.TrimSpace(req.Store) == "" {
		req.Store = r.Header.Get("Resolved-Location")
	}
	if !requireStoreAccess(w, r, req.Store) {
		return
	}
	c, err := engines.EnsureWalkInCustomer(r.Header.Get("Resolved-Tenant-ID"), req.Store)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(c)
}

// handlePOSHighValuePolicy is when a bill needs the buyer's address or PAN,
// and the cash limit - so the till asks before Complete Sale. With
// customer_id (ask 215.4) it adds the cash that customer paid today.
func handlePOSHighValuePolicy(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	out := struct {
		engines.HighValuePolicy
		CashToday     float64 `json:"cash_today"`
		B2BPOOptional bool    `json:"b2b_po_optional"` // 215.2: the till's B2B panel
	}{HighValuePolicy: engines.HighValuePolicyFor(tenantID), B2BPOOptional: engines.GetSettingBool(tenantID, "pos.b2b.po_optional")}
	if id := strings.TrimSpace(r.URL.Query().Get("customer_id")); id != "" && out.CashLimit > 0 {
		if ok, err := checkPermission(tenantID, r.Header.Get("Resolved-Role"), "Customer", "read"); err == nil && ok {
			out.CashToday, _ = engines.CustomerCashToday(tenantID, id, r.URL.Query().Get("cart_number"))
		}
	}
	_ = json.NewEncoder(w).Encode(out)
}

// --- Stage 85.D3: customer advances at the till ------------------------------

// tillSession is the caller's open session at the store, or a written error:
// an advance moves money, so it is taken where a sale would be.
func tillSession(w http.ResponseWriter, r *http.Request, store string) (string, bool) {
	if !requireStoreAccess(w, r, store) {
		return "", false
	}
	// 510.3: with pos.session.auto_open on, the advance opens the till.
	id, err := engines.SessionForSale(r.Header.Get("Resolved-Tenant-ID"), store, r.Header.Get("Resolved-Username"), r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to check cashier session")
		return "", false
	}
	if id == "" {
		writeAPIError(w, r, "POSOFF-0238", "")
		return "", false
	}
	return id, true
}

// handlePOSAdvances: GET lists (customer_id, store, open=1); POST takes one.
func handlePOSAdvances(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		list, err := engines.ListCustomerAdvances(tenantID, q.Get("customer_id"), q.Get("store"), q.Get("open") == "1")
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to list advances")
			return
		}
		// Stage 130.12: the till's Use button also offers the customer's
		// store credit, as one more row it can pay from.
		if q.Get("with_store_credit") == "1" && strings.TrimSpace(q.Get("customer_id")) != "" {
			if bal, errSC := engines.StoreCreditBalance(tenantID, q.Get("customer_id")); errSC == nil && bal > 0 {
				list = append(list, engines.CustomerAdvance{Number: engines.StoreCreditTenderRef, CustomerID: q.Get("customer_id"), Balance: bal, Status: "Store credit",
					NeedsCode: engines.StoreCreditNeedsCode(tenantID)}) // 403.11
			}
		}
		_ = json.NewEncoder(w).Encode(list)
		return
	}
	var req engines.TakeAdvanceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid advance")
		return
	}
	if strings.TrimSpace(req.Location) == "" {
		req.Location = r.Header.Get("Resolved-Location")
	}
	session, ok := tillSession(w, r, req.Location)
	if !ok {
		return
	}
	a, err := engines.TakeCustomerAdvance(tenantID, r.Header.Get("Resolved-Username"), session, req)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(a)
}

// handlePOSAdvanceRefund pays an advance back to its original tender.
func handlePOSAdvanceRefund(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Number         string  `json:"number"`
		Amount         float64 `json:"amount"`
		Reason         string  `json:"reason"`
		Location       string  `json:"location"`
		IdempotencyKey string  `json:"idempotency_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid refund")
		return
	}
	if strings.TrimSpace(req.Location) == "" {
		req.Location = r.Header.Get("Resolved-Location")
	}
	session, ok := tillSession(w, r, req.Location)
	if !ok {
		return
	}
	a, voucher, err := engines.RefundCustomerAdvance(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Username"), session,
		req.Number, req.Amount, req.Reason, req.Location, req.IdempotencyKey)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"advance": a, "voucher": voucher})
}

func firstNonBlank(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

// --- Stage 85.E2/85.E3: the store's tenders and salesmen ---------------------

func handlePOSTenders(w http.ResponseWriter, r *http.Request) {
	store := firstNonBlank(r.URL.Query().Get("store"), r.Header.Get("Resolved-Location"))
	list, err := engines.StoreTenders(r.Header.Get("Resolved-Tenant-ID"), store)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to list tenders")
		return
	}
	_ = json.NewEncoder(w).Encode(list)
}

func handlePOSSalesmen(w http.ResponseWriter, r *http.Request) {
	store := firstNonBlank(r.URL.Query().Get("store"), r.Header.Get("Resolved-Location"))
	list, mode, err := engines.StoreSalesmen(r.Header.Get("Resolved-Tenant-ID"), store)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to list salesmen")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"mode": mode, "salesmen": list})
}

// handlePOSBills (Stage 85.E4) finds paid bills to return: by bill number,
// mobile, name and/or date - at the working store, or (scope=mine) every
// store the user has been given.
func handlePOSBills(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	q := r.URL.Query()
	stores, ok := posSearchStores(w, r)
	if !ok {
		return
	}
	// 346.12: with centralised returns on, any store returns any bill, so a
	// typed search covers every store (a date alone stays at these stores).
	if strings.TrimSpace(q.Get("q")) != "" && engines.GetSettingBool(tenantID, engines.SettingCentralisedReturn) {
		stores = nil
	}
	bills, err := engines.SearchStoreBills(r.Context(), tenantID, stores, q.Get("q"), q.Get("date"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError) // 49.10.4: a bad date or a NUL byte is the request's fault, not a 500
		return
	}
	_ = json.NewEncoder(w).Encode(bills)
}

// posSearchStores is the stores a bill search covers: the working store, or
// (scope=mine) every store the user has been given - nil when that is all.
func posSearchStores(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	if r.URL.Query().Get("scope") != "mine" {
		return []string{r.Header.Get("Resolved-Location")}, true
	}
	access, err := engines.UserStoreAccess(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusServiceUnavailable, "Unable to read your stores - please retry shortly")
		return nil, false
	}
	if access.All {
		return nil, true
	}
	return access.List(), true
}

// handlePOSSalesHistory (ask 215, 215.12) is POS > Sales History: store and
// online bills and returns, newest first, between two dates and/or by any
// field - at the working store or (scope=mine) the user's stores.
func handlePOSSalesHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	stores, ok := posSearchStores(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	// part=rows or part=totals: the screen asks for its rows first and the
	// totals after, so adding up never holds the list (297.4). No part: both.
	h, err := engines.SearchSalesHistory(r.Context(), r.Header.Get("Resolved-Tenant-ID"), engines.SalesHistoryFilter{Stores: stores,
		From: q.Get("from"), To: q.Get("to"), Q: q.Get("q"), Kind: q.Get("kind"), Source: q.Get("source"), Limit: limit, Offset: offset,
		NoTotals: q.Get("part") == "rows", TotalsOnly: q.Get("part") == "totals"})
	if err != nil {
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(h)
}

// handleStoreCreditOTPStart - POST /api/v1/pos/store-credit/otp/start
// {customer_id, cart_number} (403.11): sends the customer the code that lets
// their store credit pay this bill.
func handleStoreCreditOTPStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CustomerID string `json:"customer_id"`
		CartNumber string `json:"cart_number"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request")
		return
	}
	id, err := engines.StartStoreCreditOTP(r.Header.Get("Resolved-Tenant-ID"), req.CustomerID, req.CartNumber, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"challenge_id": id})
}

// handleStoreCreditOTPVerify - POST /api/v1/pos/store-credit/otp/verify
// {challenge_id, otp} (403.11): the code the customer read back.
func handleStoreCreditOTPVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ChallengeID string `json:"challenge_id"`
		OTP         string `json:"otp"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request")
		return
	}
	if err := engines.VerifyStoreCreditOTP(r.Header.Get("Resolved-Tenant-ID"), strings.TrimSpace(req.ChallengeID), strings.TrimSpace(req.OTP)); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"verified": true, "challenge_id": req.ChallengeID})
}
