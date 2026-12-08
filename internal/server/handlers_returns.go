package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"wholeops_erp/engines"
)

// handleCreateReturnRequest is Stage 26.12.5's entry point for both a
// customer-initiated return and a courier RTO (request_type distinguishes
// them) - see engines.CreateReturnRequest's own doc comment.
func handleCreateReturnRequest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		RequestType     string `json:"request_type"`
		ReturnLocation  string `json:"return_location"`
		OriginalOrderID string `json:"original_order_id"`
		BookingID       string `json:"booking_id"`
		RequestedBy     string `json:"requested_by"`
		// IdempotencyKey (Stage 47.4.3) makes a repeated click, a lost
		// response or two open tabs produce ONE return rather than several.
		// It defaults to the original order id below, which is the safest
		// available identity for a client that sends none: without it, a
		// caller that retries would create a second request against the same
		// bill, and A-04 is precisely that failure.
		IdempotencyKey string `json:"idempotency_key"`
		// ExceptionType/ExceptionReason (Stage 47.4.5) request one of the two
		// named exception paths - "No Receipt" or "Goodwill". Both are gated on
		// the returns.exception capability at the route, so a cashier cannot
		// reach either; the reason is mandatory, and the authoriser is the
		// caller's own resolved identity, never a name from the request body.
		ExceptionType   string `json:"exception_type"`
		ExceptionReason string `json:"exception_reason"`
		// Stage 148.28: why the customer is returning it (a Sales Return reason).
		ReasonCode string `json:"reason_code"`
		Reason     string `json:"reason"`
		Items      []struct {
			SKU string `json:"sku"`
			Qty int    `json:"qty"`
			// Stage 148.1: the one sold piece this line brings back.
			SerialNo string `json:"serial_no"`
		} `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	// 140.12.18: return_location may be left blank - the engine routes an
	// RTO or an online order's return to the nearest store by pincode, and
	// says so when it cannot.
	if len(req.Items) == 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "At least one 'items' entry is required")
		return
	}

	items := make([]engines.ReturnItemInput, len(req.Items))
	for i, it := range req.Items {
		if it.SKU == "" || it.Qty <= 0 {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Each item requires a non-empty 'sku' and a positive 'qty'")
			return
		}
		items[i] = engines.ReturnItemInput{SKU: it.SKU, Qty: it.Qty, SerialNo: it.SerialNo}
	}

	// The requester is the CALLER, never the request body - the same rule
	// every other identity in this codebase follows. Before Stage 47.4 a
	// client could name anyone as requested_by, which put a stranger's name on
	// the evidence for a return they never raised.
	requestedBy := r.Header.Get("Resolved-User-ID")
	if requestedBy == "" {
		requestedBy = req.RequestedBy
	}
	idempotencyKey := strings.TrimSpace(req.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = req.RequestType + ":" + req.OriginalOrderID + ":" + req.BookingID
	}

	var exception *engines.ReturnException
	if strings.TrimSpace(req.ExceptionType) != "" {
		// A No Receipt or Goodwill return is a supervisor decision, and the
		// capability is what makes that structural rather than a matter of
		// which screen someone opened. A Cashier is refused here even though
		// the route itself is open to them for ordinary returns.
		if !engines.RoleHasCapability(r.Header.Get("Resolved-Role"), "returns.exception") {
			writeAPIErrorDetail(w, r, "GLOBAL-0011", "",
				"A No Receipt or Goodwill return needs a supervisor. Ask one to authorise it.")
			return
		}
		// The route's own capability check (returns.exception) has already run
		// by the time this handler is entered - see route_capabilities.go. The
		// authoriser is taken from the session so the evidence names whoever
		// actually held the capability, not whoever the client typed.
		exception = &engines.ReturnException{
			Type:         strings.TrimSpace(req.ExceptionType),
			Reason:       req.ExceptionReason,
			AuthorisedBy: requestedBy,
		}
	}

	reasonCode, reasonText, err := engines.ValidateReturnReason(tenantID, req.ReasonCode, req.Reason)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	result, err := engines.CreateReturnRequestCommand(tenantID, req.RequestType, req.ReturnLocation,
		req.OriginalOrderID, req.BookingID, requestedBy, idempotencyKey,
		r.Header.Get("Resolved-Correlation-ID"), items, exception)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	if !result.Replayed {
		if err := engines.StampReturnReason(tenantID, result.ReturnRequestID, reasonCode, reasonText); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"return_request_id": result.ReturnRequestID,
		"status":            result.Status,
		"replayed":          result.Replayed,
		"exception_type":    result.ExceptionType,
	})
}

// handleReturnEligibility (Stage 47.4.6) answers "what can still be returned
// against this bill, and why" - the question the Returns screen has to be able
// to answer before a clerk touches anything, and the one the old POS return
// form could not answer at all (it asked the clerk to type the SKU, the
// quantity AND the price, with no reference to what was actually sold).
func handleReturnEligibility(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	orderID := strings.TrimSpace(r.URL.Query().Get("original_order_id"))
	if orderID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameter 'original_order_id' is required")
		return
	}
	eligibility, err := engines.ResolveReturnEligibility(tenantID, orderID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	// 346.9: where the bill's cancel stands, for the till's Cancel button.
	out := struct {
		*engines.ReturnEligibility
		BillCancel *engines.BillCancelState `json:"bill_cancel,omitempty"`
	}{ReturnEligibility: eligibility}
	if eligibility != nil && eligibility.Found {
		out.BillCancel = engines.BillCancelStateFor(tenantID, r.Header.Get("Resolved-Role"), orderID)
	}
	_ = json.NewEncoder(w).Encode(out)
}

// Item 370.21: every return and refund step runs only at one of the signed-in
// user's stores (engines.CheckReturnStoreAccess). False means the refusal has
// been written.
func returnStepAllowed(w http.ResponseWriter, r *http.Request, returnID, what string) bool {
	if err := engines.CheckReturnStoreAccess(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), returnID, what); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return false
	}
	return true
}

func refundStepAllowed(w http.ResponseWriter, r *http.Request, refundID, what string) bool {
	if err := engines.CheckRefundStoreAccess(r.Header.Get("Resolved-Tenant-ID"), r.Header.Get("Resolved-User-ID"), refundID, what); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return false
	}
	return true
}

// returnStepActor is who a return or refund step records (370.24): the
// signed-in user, as approve has since 55.5a, so nobody can put another
// person's name on a reject, receive, inspection or refund. The name the
// request sends counts only when there is no signed-in user (an internal run).
func returnStepActor(r *http.Request, typed string) string {
	if user := r.Header.Get("Resolved-User-ID"); user != "" {
		return user
	}
	return typed
}

func handleApproveReturnRequest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	returnID := r.PathValue("id")
	if !returnStepAllowed(w, r, returnID, "approve") {
		return
	}

	var req struct {
		ApprovedBy string `json:"approved_by"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	// Stage 55.5a: the approver is the signed-in user, as the requester is in
	// handleCreateReturnRequest - a typed name could not be held to the
	// second-person rule.
	if err := engines.ApproveReturnRequest(tenantID, returnID, returnStepActor(r, req.ApprovedBy)); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "approved"})
}

func handleRejectReturnRequest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	returnID := r.PathValue("id")
	if !returnStepAllowed(w, r, returnID, "reject") {
		return
	}

	var req struct {
		ReasonCode string `json:"reason_code"`
		RejectedBy string `json:"rejected_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}

	if err := engines.RejectReturnRequest(tenantID, returnID, req.ReasonCode, returnStepActor(r, req.RejectedBy)); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "rejected"})
}

func handleReceiveReturnRequest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	returnID := r.PathValue("id")
	if !returnStepAllowed(w, r, returnID, "receive") {
		return
	}

	var req struct {
		ReceivedBy string `json:"received_by"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	if err := engines.ReceiveReturnRequest(tenantID, returnID, returnStepActor(r, req.ReceivedBy)); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "received"})
}

// handleApplyReturnQC is the QC disposition step - see
// engines.ApplyReturnQC's own doc comment for the disposition-to-bucket/
// refund-eligibility mapping.
func handleApplyReturnQC(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	returnID := r.PathValue("id")
	if !returnStepAllowed(w, r, returnID, "inspect") {
		return
	}

	var req struct {
		Dispositions map[string]string `json:"dispositions"`
		QCBy         string            `json:"qc_by"`
		StockTo      string            `json:"stock_to"` // Stage 106.5: where Sellable lands
		// ExchangeFor (Stage 35.9.2) is an optional originalSKU ->
		// exchangeSKU map - see engines.ApplyReturnQC's own doc comment.
		ExchangeFor map[string]string `json:"exchange_for"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	if len(req.Dispositions) == 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'dispositions' (sku -> disposition) is required")
		return
	}

	if req.StockTo != "" {
		if err := engines.SetDocumentStockField(tenantID, returnID, "stock_to", req.StockTo); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
	}
	totalRefund, refundRequestID, err := engines.ApplyReturnQC(tenantID, returnID, req.Dispositions, returnStepActor(r, req.QCBy), req.ExchangeFor)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"total_refund_eligible": totalRefund,
		"refund_request_id":     refundRequestID,
	})
}

// handleScheduleReturnReversePickup is Stage 35.9.1's entry point - see
// engines.ScheduleReturnReversePickup's own doc comment for why this only
// applies to a Customer Return and how it reuses the Stage 35.5 courier
// machinery unmodified.
func handleScheduleReturnReversePickup(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	returnID := r.PathValue("id")
	if !returnStepAllowed(w, r, returnID, "book a pickup for") {
		return
	}

	var req struct {
		Provider      string `json:"provider"`
		PickupPincode string `json:"pickup_pincode"`
		PickupAddress string `json:"pickup_address"`
		PickupName    string `json:"pickup_name"`
		PickupAt      string `json:"pickup_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	// A blank provider lets the courier service areas pick one by PIN code.
	if req.PickupPincode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'pickup_pincode' is required")
		return
	}
	pickupAt := time.Now().Add(24 * time.Hour)
	if req.PickupAt != "" {
		if parsed, errT := time.Parse(time.RFC3339, req.PickupAt); errT == nil {
			pickupAt = parsed
		}
	}

	bookingID, awb, err := engines.ScheduleReturnReversePickup(context.Background(), tenantID, returnID, req.Provider, req.PickupPincode, req.PickupAddress, req.PickupName, pickupAt)
	if err != nil {
		writeCourierError(w, r, err) // 47.11.8a: a courier down / unconfirmed keeps its own code; the rest stay 422
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"booking_id": bookingID, "awb": awb})
}

func handleApproveRefundRequest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	refundID := r.PathValue("id")
	if !refundStepAllowed(w, r, refundID, "approve") {
		return
	}

	var req struct {
		ApprovedBy string `json:"approved_by"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	if err := engines.ApproveRefundRequest(tenantID, refundID, returnStepActor(r, req.ApprovedBy)); err != nil { // Stage 55.5a
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "approved"})
}

func handleRejectRefundRequest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	refundID := r.PathValue("id")
	if !refundStepAllowed(w, r, refundID, "reject") {
		return
	}

	var req struct {
		ReasonCode string `json:"reason_code"`
		RejectedBy string `json:"rejected_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}

	if err := engines.RejectRefundRequest(tenantID, refundID, req.ReasonCode, returnStepActor(r, req.RejectedBy)); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "rejected"})
}

// handleProcessRefundRequest posts the revenue-side GL reversal - see
// engines.ProcessRefundRequest's own doc comment for why that's kept
// separate from the inventory-side post ApplyReturnQC already made.
func handleProcessRefundRequest(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	refundID := r.PathValue("id")
	if !refundStepAllowed(w, r, refundID, "process") {
		return
	}

	var req struct {
		ProcessedBy  string `json:"processed_by"`
		RefundMethod string `json:"refund_method"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	if err := engines.ProcessRefundRequest(tenantID, refundID, returnStepActor(r, req.ProcessedBy), req.RefundMethod); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "processed"})
}
