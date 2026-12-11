package server

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"wholeops_erp/engines"
)

// Fixed Assets, Expense Management, CRM/Loyalty, Manufacturing, the Shopify
// product-map/order-webhook, store fulfillment (task transitions, Return
// Anywhere), transfer-order dispatch/receive, purchase-requisition
// conversion, vendor-invoice match/pay, scale testing, marketplace
// settlement reconciliation, logistics booking, and the optimization engines
// (replenishment suggestions, SLA breach checks, demand forecasting).

func handleAssetRegister(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	results, err := engines.GetAssetRegister(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if results == nil {
		results = []engines.AssetRegisterEntry{}
	}
	_ = json.NewEncoder(w).Encode(results)
}

func handleCapitalizeAsset(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		AssetID         string  `json:"asset_id"`
		UsefulLifeYears float64 `json:"useful_life_years"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AssetID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'asset_id' is required")
		return
	}
	if err := engines.CapitalizeAssetWithLife(tenantID, req.AssetID, req.UsefulLifeYears); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	engines.LogAuditEvent(tenantID, userID, "ASSET_CAPITALIZE", "SUCCESS", fmt.Sprintf("Asset %s capitalised", req.AssetID))
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "capitalised"})
}

func handleTransferAsset(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	username := r.Header.Get("Resolved-Username")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		AssetID      string `json:"asset_id"`
		NewLocation  string `json:"new_location"`
		NewCustodian string `json:"new_custodian"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AssetID == "" || req.NewLocation == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'asset_id' and 'new_location' are required")
		return
	}
	if err := engines.TransferAsset(tenantID, req.AssetID, req.NewLocation, req.NewCustodian, username); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "transferred"})
}

func handleDisposeAsset(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	// Stage 55.16 (Batch D): proceeds (default 0) and the cash/bank account
	// they were received into (default 1100); the entry carries the gain or
	// loss.
	var req struct {
		AssetID      string  `json:"asset_id"`
		DisposalType string  `json:"disposal_type"`
		Proceeds     float64 `json:"proceeds"`
		ReceivedInto string  `json:"received_into"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.AssetID == "" || req.DisposalType == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'asset_id' and 'disposal_type' are required")
		return
	}
	result, err := engines.DisposeAssetWithProceeds(tenantID, req.AssetID, req.DisposalType, req.Proceeds, req.ReceivedInto)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	engines.LogAuditEvent(tenantID, userID, "ASSET_DISPOSE", "SUCCESS", fmt.Sprintf("Asset %s disposed (%s): proceeds %.2f into %s, gain/loss %.2f",
		req.AssetID, req.DisposalType, result.Proceeds, result.ReceivedInto, result.GainLoss))
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "disposed", "disposal": result})
}

// Expense Management (Stage 13.13c). Claim creation/listing and Manager
// Approval use the existing generic doc endpoint + approval engine (Stage
// 13.8); these two handlers cover the Finance Verification and Payment
// stages that come after.
func handleVerifyExpenseClaim(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		ClaimID string `json:"claim_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ClaimID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'claim_id' is required")
		return
	}
	if err := engines.VerifyExpenseClaim(tenantID, req.ClaimID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	engines.LogAuditEvent(tenantID, userID, "EXPENSE_VERIFY", "SUCCESS", fmt.Sprintf("Expense claim %s finance-verified", req.ClaimID))
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "verified"})
}

func handlePayExpenseClaim(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		ClaimID string `json:"claim_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ClaimID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'claim_id' is required")
		return
	}
	payable, err := engines.PayExpenseClaim(tenantID, req.ClaimID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	engines.LogAuditEvent(tenantID, userID, "EXPENSE_PAY", "SUCCESS", fmt.Sprintf("Expense claim %s paid, payable_amount=%.2f", req.ClaimID, payable))
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "paid", "payable_amount": payable})
}

// CRM/Loyalty (Stage 13.13d, scoped MVP). Redemption is a standalone action
// (not wired into checkout's GL math - see handleCheckout) that burns
// points and returns their rupee discount value; the cashier applies that
// as a manual price adjustment before submitting the checkout.
func handleRedeemLoyaltyPoints(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		CustomerID  string `json:"customer_id"`
		Points      int    `json:"points"`
		ReferenceID string `json:"reference_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CustomerID == "" || req.Points <= 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'customer_id' and a positive 'points' are required")
		return
	}
	discountValue, err := engines.RedeemLoyaltyPoints(tenantID, req.CustomerID, req.Points, req.ReferenceID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"discount_value": discountValue})
}

func handleLoyaltyLedger(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	customerID := r.URL.Query().Get("customer_id")
	if customerID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameter 'customer_id' is required")
		return
	}
	balance, err := engines.GetLoyaltyBalance(tenantID, customerID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	ledger, err := engines.GetLoyaltyLedger(tenantID, customerID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if ledger == nil {
		ledger = []engines.LoyaltyLedgerEntry{}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"balance": balance, "ledger": ledger})
}

// Manufacturing (Stage 13.13e, scoped MVP). BOM/ProductionOrder creation
// and listing use the same generic doc endpoint as Vendor/Customer/etc;
// these two handlers cover the material-issue and completion actions,
// which need logic (BOM explosion, inventory posting) the generic endpoint
// doesn't have.
func handleIssueProductionMaterial(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !requireDocPermission(w, r, "ProductionOrder", "update", "You do not have permission to update production orders") {
		return
	}
	var req struct {
		OrderID string `json:"order_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'order_id' is required")
		return
	}
	if err := engines.IssueProductionMaterial(tenantID, req.OrderID); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	engines.LogAuditEvent(tenantID, userID, "PRODUCTION_MATERIAL_ISSUE", "SUCCESS", fmt.Sprintf("Material issued for production order %s", req.OrderID))
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "material_issued"})
}

func handleCompleteProductionOrder(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !requireDocPermission(w, r, "ProductionOrder", "update", "You do not have permission to update production orders") {
		return
	}
	var req struct {
		OrderID string `json:"order_id"`
		engines.OutputPieces
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.OrderID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'order_id' is required")
		return
	}
	req.UserID = userID
	if err := engines.CompleteProductionOrder(tenantID, req.OrderID, req.OutputPieces); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	engines.LogAuditEvent(tenantID, userID, "PRODUCTION_ORDER_COMPLETE", "SUCCESS", fmt.Sprintf("Production order %s completed, finished goods received", req.OrderID))
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "completed"})
}

func handleShopifyProductMap(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Failed to read request body")
		return
	}
	if !verifyShopifyWebhookSignature(r, body) {
		refuseWebhookSignature(w, r, "shopify:legacy")
		return
	}

	var req struct {
		Sku        string `json:"sku"`
		ChannelSku string `json:"channel_sku"`
	}

	if err := json.Unmarshal(body, &req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid mapping payload")
		return
	}

	if req.Sku == "" || req.ChannelSku == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'sku' and 'channel_sku' are required")
		return
	}

	err = engines.MapChannelProduct(tenantID, "Shopify", req.Sku, req.ChannelSku)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":  "mapped",
		"sku":     req.Sku,
		"channel": "Shopify",
	})
}

func handleShopifyOrderWebhook(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Failed to read request body")
		return
	}
	if !verifyShopifyWebhookSignature(r, body) {
		refuseWebhookSignature(w, r, "shopify:legacy")
		return
	}

	var req struct {
		ID       string `json:"id"`
		Customer struct {
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
		} `json:"customer"`
		ShippingAddress struct {
			Address1 string `json:"address1"`
			Address2 string `json:"address2"`
			City     string `json:"city"`
			Zip      string `json:"zip"`
		} `json:"shipping_address"`
		FinancialStatus string `json:"financial_status"`
		LineItems       []struct {
			Sku   string  `json:"sku"`
			Qty   int     `json:"qty"`
			Price float64 `json:"price,string"`
		} `json:"line_items"`
	}

	if err := json.Unmarshal(body, &req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid webhook payload")
		return
	}

	if req.ID == "" || len(req.LineItems) == 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'id' and 'line_items' are required")
		return
	}

	// Convert structure to slice of maps
	lines := make([]engines.SalesOrderLineInput, 0, len(req.LineItems))
	for _, item := range req.LineItems {
		lines = append(lines, engines.SalesOrderLineInput{SKU: item.Sku, Qty: item.Qty, UnitPrice: item.Price})
	}
	shippingAddress := strings.TrimSpace(strings.Join([]string{req.ShippingAddress.Address1, req.ShippingAddress.Address2, req.ShippingAddress.City, req.ShippingAddress.Zip}, " "))
	paymentStatus := "Pending"
	if req.FinancialStatus == "paid" || req.FinancialStatus == "partially_paid" {
		paymentStatus = "Confirmed"
	}
	orderID, err := engines.ImportChannelSalesOrder(tenantID, engines.ChannelOrderInput{Channel: "Shopify", ChannelOrderID: req.ID, CustomerName: strings.TrimSpace(req.Customer.FirstName + " " + req.Customer.LastName), ShippingAddress: shippingAddress, PaymentStatus: paymentStatus, Lines: lines})
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":   "imported",
		"order_id": orderID,
	})
}

func handleFulfillmentTaskTransition(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		TaskID string `json:"task_id"`
		Status string `json:"status"` // "Picking", "Packed", "Dispatched", "Rejected"
		Reason string `json:"reason"` // Rejected only (332.4): not_found, damaged, no_staff, closed, other
		Note   string `json:"note"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid transition payload")
		return
	}

	if req.TaskID == "" || req.Status == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'task_id' and 'status' are required")
		return
	}
	if !requireRecordInScope(w, r, "FulfillmentTask", req.TaskID, "status change") { // 319.3
		return
	}

	// 332.2/332.4: a reject hops the task through the routing engine and says
	// where the order went.
	if req.Status == "Rejected" {
		res, err := engines.RejectFulfillmentTask(tenantID, req.TaskID, req.Reason, req.Note, r.Header.Get("Resolved-User-ID"))
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": "transitioned", "task_id": req.TaskID, "new_status": "Rejected",
			"hop": res, "message": res.Message,
		})
		return
	}

	err := engines.TransitionTaskStatus(tenantID, req.TaskID, req.Status)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// A task dispatched here (not via a courier manifest) still has to move
	// its order to Shipped and draft the invoice - the same closure rule
	// HandoverManifest applies. The dispatch itself has committed, so a
	// closure failure is logged rather than reported as a failed dispatch.
	if req.Status == "Dispatched" {
		if cerr := engines.EvaluateTaskOrderShipment(tenantID, req.TaskID, r.Header.Get("Resolved-User-ID")); cerr != nil {
			engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "ERROR", r.URL.Path, fmt.Sprintf("task %s dispatched but order closure failed: %v", req.TaskID, cerr), "")
		}
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":     "transitioned",
		"task_id":    req.TaskID,
		"new_status": req.Status,
	})
}

// handleFulfillmentReturn is RETIRED as of Stage 47.4.1 (audit finding A-04).
//
// What it did, and why it could not be repaired in place: it took sale_price
// and cost_price straight from the browser, incremented stock with a bare
// ON CONFLICT upsert (no row lock, no floor check), committed that, and only
// then posted two GL reversals with NO idempotency key at all - its own
// comment said so. Its "already returned" pool was read from a single
// SalesReturn document with the deterministic id "RET-<originalOrderID>",
// whose repeat INSERT hit a primary-key conflict that this handler discarded.
// So the recorded returned-quantity total never advanced past what the FIRST
// call wrote, while stock and GL for every later call still went through: a
// cashier, a duplicated network retry, or two browser tabs could replay the
// same partial return arbitrarily far past what was ever sold.
//
// Every one of those properties is fixed in the ReturnRequest aggregate
// (engines/returns.go + returns_atomic.go): prices resolved from the immutable
// original sale lines, cumulative eligibility checked under a lock on the
// original sale, a tenant-scoped idempotency key, and stock + COGS + revenue +
// tax + refund all in one transaction with real posting keys.
//
// This is a hard 410 rather than a deletion, per 47.4.1's own wording ("or
// make it a hard deprecated error"): the route may still be called by an
// integration this repository cannot see, and a named refusal that says where
// to go is a better answer to that caller than a 404.
func handleFulfillmentReturn(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	engines.LogSystemError(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-Correlation-ID"),
		"WARN", r.URL.Path,
		"a caller used the retired POST /api/v1/fulfillment/return (Stage 47.4.1); it must move to POST /api/v1/returns/requests", "")
	w.WriteHeader(http.StatusGone)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"error": "This return endpoint has been retired because it could not enforce return eligibility or post stock and finance together.",
		"user_action": "Raise the return through POST /api/v1/returns/requests, which resolves prices from the original sale, " +
			"enforces cumulative returned quantity, and posts stock, COGS, revenue, tax and the refund in one transaction.",
		"code":        "SALESR-0131",
		"replaced_by": "POST /api/v1/returns/requests",
	})
}

func handleDispatchTransferOrder(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	// Stage 73.1.7: lines optionally names the lots / serial numbers chosen
	// at the dispatch desk (identity only - quantities stay as approved).
	var req struct {
		TransferOrderID string                 `json:"transfer_order_id"`
		Lines           []engines.TransferLine `json:"lines"`
		ShortReasonCode string                 `json:"short_reason_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TransferOrderID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'transfer_order_id' is required")
		return
	}
	if err := engines.DispatchTransferOrderOpts(tenantID, req.TransferOrderID, userID, engines.DispatchOptions{Picks: req.Lines, ShortReasonCode: req.ShortReasonCode}); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "Dispatched", "transfer_order_id": req.TransferOrderID})
}

func handleReceiveTransferOrder(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	// Stage 73.1.7: each line may also carry damaged / lost / excess
	// quantities with a reason code, a lot and serial numbers; keep_open
	// leaves the rest in transit for a later receipt; receipt_key makes a
	// retry a no-op.
	var req struct {
		TransferOrderID string                        `json:"transfer_order_id"`
		ReceivedItems   []engines.TransferReceiptLine `json:"received_items"`
		KeepOpen        bool                          `json:"keep_open"`
		ReceiptKey      string                        `json:"receipt_key"`
		StockTo         string                        `json:"stock_to"` // Stage 106.5
		// 507.3: every unit still in transit, received as good, in one click.
		All bool `json:"all"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TransferOrderID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'transfer_order_id' is required")
		return
	}
	if req.All && len(req.ReceivedItems) == 0 {
		open, _, err := engines.TransferOpenLines(tenantID, req.TransferOrderID)
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		if len(open) == 0 {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Nothing on this transfer is in transit")
			return
		}
		req.ReceivedItems, req.KeepOpen = open, true
	}
	res, err := engines.ReceiveTransferOrderLines(tenantID, req.TransferOrderID, userID, engines.TransferReceiptRequest{
		Lines: req.ReceivedItems, KeepOpen: req.KeepOpen, ReceiptKey: req.ReceiptKey, StockTo: req.StockTo})
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

func handleConvertRequisition(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		RequisitionID string `json:"requisition_id"`
		Target        string `json:"target"` // "RFQ" or "PurchaseOrder"
		StoreCode     string `json:"store_code"`
		FinancialYear string `json:"financial_year"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.RequisitionID == "" || req.Target == "" || req.StoreCode == "" || req.FinancialYear == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'requisition_id', 'target', 'store_code', and 'financial_year' are required")
		return
	}
	// 148.14c: the role must be allowed to create what the conversion makes.
	if (req.Target == "RFQ" || req.Target == "PurchaseOrder") && !requireCreate(w, r, req.Target) {
		return
	}
	newID, err := engines.ConvertRequisitionToOrder(tenantID, req.RequisitionID, req.Target, req.StoreCode, req.FinancialYear, userID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "converted", "requisition_id": req.RequisitionID, "target": req.Target, "new_document_id": newID})
}

// handleCombineRequisitions (Stage 148.14) makes the open requisition lines of
// one vendor into a Draft PO per store.
func handleCombineRequisitions(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !requireCreate(w, r, "PurchaseOrder") {
		return
	}
	var req struct {
		VendorID string `json:"vendor_id"`
		Store    string `json:"store"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.VendorID) == "" {
		writeAPIError(w, r, "PURCHA-5014", "")
		return
	}
	res, err := engines.CombineRequisitionLines(tenantID, userID, req.VendorID, req.Store)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

func handleMatchVendorInvoice(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	// 148.12c: finance.post roles, or anyone who may update a vendor bill.
	role := r.Header.Get("Resolved-Role")
	if !engines.HasFullAccess(role) && !engines.RoleHasCapability(role, "finance.post") {
		if !requireUpdate(w, r, "VendorInvoice") {
			return
		}
	}
	var req struct {
		InvoiceID string `json:"invoice_id"`
		POID      string `json:"po_id"`
		GRNID     string `json:"grn_id"`
	}
	// po_id/grn_id are optional (FA-20261005-01/06): the invoice already
	// carries both, and asking the user to type them again was the second
	// half of that finding. If sent, they must agree with the invoice.
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.InvoiceID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'invoice_id' is required")
		return
	}
	m, err := engines.MatchVendorInvoiceAs(tenantID, r.Header.Get("Resolved-User-ID"), req.InvoiceID, req.POID, req.GRNID, 0) // 0: the client's configured tolerance, never the caller's
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"invoice_id": req.InvoiceID, "matched": m.Matched, "status": m.Status,
		"po_id": m.POID, "grn_id": m.GRNID, "match_details": m.Details, "reasons": m.Reasons,
	})
}

func handlePayVendorInvoice(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	role := r.Header.Get("Resolved-Role")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		InvoiceID      string `json:"invoice_id"`
		OverrideReason string `json:"override_reason"`
		// Stage 37.1.3, both optional: the date the payment actually left and
		// the rate the bank actually gave. Omitted, this behaves exactly as it
		// did before - today's rate, resolved from the rate table.
		SettlementDate string  `json:"settlement_date"`
		ExchangeRate   float64 `json:"exchange_rate"`
		// Stage 73 / 55.10, both optional: a part-payment amount (omitted or
		// 0 = the whole outstanding balance) and a reference that makes a
		// retry idempotent. Not with override_reason - Override & Pay stays a
		// whole-bill, approval-routed payment.
		Amount    float64 `json:"amount"`
		Reference string  `json:"reference"`
		// 264.4: preview works out what a plain payment would post (rate, its
		// source, base amount) and posts nothing - see handleSettleSalesInvoice.
		Preview bool `json:"preview"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.InvoiceID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'invoice_id' is required")
		return
	}
	if req.Preview && req.OverrideReason == "" {
		preview, err := engines.PreviewInvoiceSettlement(tenantID, "VendorInvoice", req.InvoiceID,
			engines.SettlementOptions{SettlementDate: strings.TrimSpace(req.SettlementDate), ExchangeRate: req.ExchangeRate})
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(preview)
		return
	}
	if req.OverrideReason == "" && (req.Amount != 0 || strings.TrimSpace(req.Reference) != "") {
		res, err := engines.PayVendorInvoiceAmount(tenantID, req.InvoiceID, userID, req.Amount, req.Reference,
			engines.SettlementOptions{SettlementDate: strings.TrimSpace(req.SettlementDate), ExchangeRate: req.ExchangeRate})
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"status": res.Status, "invoice_id": req.InvoiceID, "amount_paid": res.Amount,
			"functional_amount": res.FunctionalAmount,
			"paid_amount":       res.SettledAmount, "outstanding_amount": res.OutstandingAmount,
			"reference": res.Reference, "replayed": res.Replayed,
		})
		return
	}
	amountPaid, pendingApproval, err := engines.PayVendorInvoice(tenantID, req.InvoiceID, userID, role, req.OverrideReason,
		engines.SettlementOptions{SettlementDate: strings.TrimSpace(req.SettlementDate), ExchangeRate: req.ExchangeRate})
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	// 24.11: an override no longer pays inline - it's routed to the approval
	// engine (engines/approval.go), same "pending_approval" response shape
	// the POS discount gate (Stage 20.10) already uses for the same reason.
	if pendingApproval {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "pending_approval", "invoice_id": req.InvoiceID})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "Paid", "invoice_id": req.InvoiceID, "amount_paid": amountPaid})
}

func handleScaleTest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		NumStores       int `json:"num_stores"`
		NumWorkers      int `json:"num_workers"`
		NumTransactions int `json:"num_transactions"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid scale test parameters")
		return
	}

	if req.NumStores <= 0 || req.NumWorkers <= 0 || req.NumTransactions <= 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Parameters 'num_stores', 'num_workers', and 'num_transactions' must be positive integers")
		return
	}

	// 1. Seed test data
	err := engines.SeedScaleTestData(tenantID, req.NumStores, "BAR-SCALE", 1000)
	if verr, ok := err.(*engines.ValidationError); ok {
		// Stage 47.16.4b: PLATFORM-0318 - only a sandbox client is load-tested.
		writeEngineError(w, r, verr, http.StatusUnprocessableEntity)
		return
	}
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, fmt.Sprintf("Failed to seed scale data: %v", err))
		return
	}

	// 2. Run simulation
	report, err := engines.RunScaleSimulation(tenantID, req.NumWorkers, req.NumTransactions, "BAR-SCALE", req.NumStores)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, fmt.Sprintf("Failed to execute scale simulation: %v", err))
		return
	}

	_ = json.NewEncoder(w).Encode(report)
}

func handleMarketplaceReconcile(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		Channel      string   `json:"channel"`
		SettlementID string   `json:"settlement_id"`
		TotalSale    int      `json:"total_sale"`
		Commission   int      `json:"commission"`
		NetPayout    int      `json:"net_payout"`
		OrderIDs     []string `json:"order_ids"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid reconciliation payload")
		return
	}

	if req.SettlementID == "" || req.Channel == "" || req.TotalSale <= 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'settlement_id', 'channel', and positive 'total_sale' are required")
		return
	}

	err := engines.ProcessMarketplaceSettlement(tenantID, req.Channel, req.SettlementID, req.TotalSale, req.Commission, req.NetPayout, req.OrderIDs)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":        "reconciled",
		"settlement_id": req.SettlementID,
		"net_received":  fmt.Sprintf("%d", req.NetPayout),
	})
}

func handleLogisticsBook(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		OrderID            string `json:"order_id"`
		FulfillmentTaskID  string `json:"fulfillment_task_id"`
		Carrier            string `json:"carrier"`
		TrackingNumber     string `json:"tracking_number"`
		DestinationPincode string `json:"destination_pincode"`
		ShippingCharge     int    `json:"shipping_charge"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid logistics payload")
		return
	}

	if req.OrderID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'order_id' is required")
		return
	}
	if !requireRecordInScope(w, r, "FulfillmentTask", req.FulfillmentTaskID, "book") { // 319.3
		return
	}
	// Stage 26.12.4: a blank carrier with no destination pincode has nothing
	// to auto-select against - WMSLOG-0137 ("logistics partner required"),
	// same as before. A blank carrier WITH a pincode now attempts real
	// auto-selection via engines.CheckCourierServiceability; finding no
	// serviceable courier is the real WMSLOG-0138 ("AWB generation failed")
	// case the catalog reserved for this before any AWB-generation call
	// existed to attach it to.
	// 402.5: Amazon's own courier collects an Easy Ship order.
	if req.Carrier == "" && engines.IsEasyShipOrder(tenantID, req.OrderID) {
		req.Carrier = engines.EasyShipCarrier
	}
	if req.Carrier == "" {
		if req.DestinationPincode == "" {
			writeAPIError(w, r, "WMSLOG-0137", "")
			return
		}
		options, errS := engines.CheckCourierServiceability(tenantID, req.DestinationPincode)
		if errS != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, errS.Error())
			return
		}
		if len(options) == 0 {
			writeAPIError(w, r, "WMSLOG-0138", "")
			return
		}
	}

	bookingID, err := engines.CreateLogisticsBooking(tenantID, req.OrderID, req.FulfillmentTaskID, req.Carrier, req.TrackingNumber, req.DestinationPincode, req.ShippingCharge)
	if err != nil {
		writeCourierError(w, r, err) // 47.11.8b: a task already booked is INTEGR-4719 (409)
		return
	}

	resp := map[string]string{"status": "booked", "booking_id": bookingID}
	// 402.5: an Easy Ship parcel is booked with Amazon now. If Amazon refuses
	// (no slot, the box's size missing) the booking stays, and Book with
	// Amazon on Make manifest tries again.
	if strings.EqualFold(req.Carrier, engines.EasyShipCarrier) {
		if awb, errA := engines.BookEasyShip(r.Context(), tenantID, bookingID); errA != nil {
			resp["amazon_error"] = errA.Error()
		} else {
			resp["awb"] = awb.AWB
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// handleCourierServiceability (Stage 26.12.4) previews which couriers, if
// any, service a destination pincode - lets the frontend booking form show
// a live courier choice before submitting, off the same
// engines.CheckCourierServiceability CreateLogisticsBooking uses internally.
func handleCourierServiceability(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	pincode := r.URL.Query().Get("destination_pincode")
	options, err := engines.CheckCourierServiceability(tenantID, pincode)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if options == nil {
		options = []engines.CourierOption{}
	}
	_ = json.NewEncoder(w).Encode(options)
}

// handleGenerateManifest (Stage 26.12.4) groups every AWB-assigned shipment
// for one courier+location pair into a new Manifest.
func handleGenerateManifest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		Courier      string `json:"courier"`
		LocationCode string `json:"location_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid manifest payload")
		return
	}
	if !requireStoreInScope(w, r, "Manifest", req.LocationCode) { // 319.3
		return
	}
	manifestID, count, err := engines.GenerateManifest(tenantID, req.Courier, req.LocationCode)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"manifest_id":    manifestID,
		"shipment_count": count,
	})
}

// handleHandoverManifest (Stage 26.12.4) is the handover cascade's HTTP
// entry point - see engines.HandoverManifest for the shipment/task/order
// three-way status cascade this triggers.
func handleHandoverManifest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		ManifestID string `json:"manifest_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ManifestID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'manifest_id' is required")
		return
	}
	if !requireRecordInScope(w, r, "Manifest", req.ManifestID, "handover") { // 319.3
		return
	}
	if err := engines.HandoverManifest(tenantID, req.ManifestID, userID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "handed_over", "manifest_id": req.ManifestID})
}

// handleShipmentTracking (Stage 26.12.4) is the tracking-sync ingestion
// point (engines.RecordDeliveryEvent) - WMSLOG-0139 ("delivery status
// could not be updated") is the catalog code reserved for exactly this
// call before it existed.
func handleShipmentTracking(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		BookingID string `json:"booking_id"`
		Status    string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.BookingID == "" || req.Status == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'booking_id' and 'status' are required")
		return
	}
	if !requireRecordInScope(w, r, "LogisticsBooking", req.BookingID, "tracking") { // 319.3
		return
	}
	if err := engines.RecordDeliveryEvent(tenantID, req.BookingID, req.Status, userID); err != nil {
		writeAPIError(w, r, "WMSLOG-0139", "")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated", "booking_id": req.BookingID, "new_status": req.Status})
}

// handleShipmentRTO (Stage 26.12.4) captures a courier-reported RTO event
// (engines.RecordRTO) - stock/refund handling is Stage 26.12.5's scope.
func handleShipmentRTO(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		BookingID string `json:"booking_id"`
		Reason    string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.BookingID == "" || req.Reason == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'booking_id' and 'reason' are required")
		return
	}
	if !requireRecordInScope(w, r, "LogisticsBooking", req.BookingID, "rto") { // 319.3
		return
	}
	if err := engines.RecordRTO(tenantID, req.BookingID, req.Reason, userID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "rto", "booking_id": req.BookingID})
}

// handleShippingLabel (Stage 26.12.4) returns engines.GenerateShippingLabel's
// plain-text label for one booking.
func handleShippingLabel(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	bookingID := r.URL.Query().Get("booking_id")
	if bookingID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameter 'booking_id' is required")
		return
	}
	label, err := engines.GenerateShippingLabel(tenantID, bookingID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if engines.IsEasyShipBooking(tenantID, bookingID) {
		w.Header().Set("X-Label-Pdf", "amazon") // 402.5: the parcel carries Amazon's own label
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(label))
}

func handleReplenishmentSuggestions(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	locCode := r.URL.Query().Get("location_code")
	if locCode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameter 'location_code' is required")
		return
	}

	// Parse optional lead_time and safety_stock parameters
	leadTime := 7
	safetyStock := 10
	if ltStr := r.URL.Query().Get("lead_time"); ltStr != "" {
		_, _ = fmt.Sscanf(ltStr, "%d", &leadTime)
	}
	if ssStr := r.URL.Query().Get("safety_stock"); ssStr != "" {
		_, _ = fmt.Sscanf(ssStr, "%d", &safetyStock)
	}

	suggestions, err := engines.GetReplenishmentSuggestions(tenantID, locCode, leadTime, safetyStock)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(suggestions)
}

func handleSLABreaches(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	// Default comes from the tenant's configured productivity threshold
	// (Stage 30.7 - was a hardcoded 120.0); an explicit query param still wins.
	threshold := engines.GetSettingFloat(tenantID, "wms.productivity_threshold_minutes")
	if threshStr := r.URL.Query().Get("threshold"); threshStr != "" {
		_, _ = fmt.Sscanf(threshStr, "%f", &threshold)
	}

	reports, err := engines.GetSLABreaches(tenantID, threshold)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(reports)
}

func handleDemandForecast(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		LocationCode string `json:"location_code"`
		SKU          string `json:"sku"`
		ForecastDays int    `json:"forecast_days"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid forecasting payload")
		return
	}

	if req.LocationCode == "" || req.SKU == "" || req.ForecastDays <= 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'location_code', 'sku', and positive 'forecast_days' are required")
		return
	}

	forecasted, err := engines.ForecastDemand(tenantID, req.LocationCode, req.SKU, req.ForecastDays)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"location_code":     req.LocationCode,
		"sku":               req.SKU,
		"forecast_days":     req.ForecastDays,
		"forecasted_demand": forecasted,
	})
}

// =========================================================================
// Stage 9.1: Unicommerce Integration Handlers
// =========================================================================
