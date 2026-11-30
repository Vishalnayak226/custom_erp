package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"custom_erp/db"
)

// Stage 130.9 (72.D c, user decision 2026-10-22): cancel a posted bill. A Store
// Manager or an administrator may cancel a bill on the day it was made. Every
// line comes back as sellable through the ordinary return - raised, received
// and inspected at the counter in one go, as a till exchange is (73.2.6) - so
// stock, revenue, tax, points and gift-card use are reversed by the code that
// already reverses them, and the money goes back to the tenders it was paid
// with. A bill from an earlier day, or one already partly returned, is
// returned instead. Each step is the return's own: one that fails leaves the
// return where it stopped, on the Returns screen.
//
// 346.9 (decision D3, "I need a bill cancellation with approval. Store manger
// can't do"): a Store Manager's cancel is a POSBillCancel request that waits
// in Approvals for the role Settings > Approval Rules names at the bill's
// amount (the release adds one rule, every amount, Area Manager); the
// approval cancels the bill. With no rule at the amount the Store Manager
// cancels at once, as before. An administrator always cancels at once. The
// request is raised on the bill's day; the approval may come later.

// RefundMethodOriginalPayment is the refund method a cancelled bill uses: back
// to each tender the bill was paid with (73.1.6).
const RefundMethodOriginalPayment = "Original Payment"

// POSBillCancelDoctype is a Store Manager's request to cancel a bill (346.9).
const POSBillCancelDoctype = "POSBillCancel"

// What a cancel did: the bill is cancelled, or the request waits for approval.
const (
	BillCancelStatusCancelled = "Cancelled"
	BillCancelStatusPending   = "Pending Approval"
)

// BillCancelResult says what cancelling a bill did.
type BillCancelResult struct {
	BillNo          string  `json:"bill_no"`
	Status          string  `json:"status"`
	RequestID       string  `json:"request_id,omitempty"`
	ReturnRequestID string  `json:"return_request_id"`
	RefundRequestID string  `json:"refund_request_id"`
	Refund          float64 `json:"refund"`
	Replayed        bool    `json:"replayed,omitempty"`
}

// CancelPOSBill is CancelPOSBillBy for a caller whose user id is its name.
func CancelPOSBill(tenantID, role, user, billNo, location, reason string) (*BillCancelResult, error) {
	return CancelPOSBillBy(tenantID, role, user, user, billNo, location, reason)
}

// CancelPOSBillBy cancels today's bill billNo at location, or asks for it to
// be cancelled. userID raises the request (who raised it never approves it);
// user is the name history shows.
func CancelPOSBillBy(tenantID, role, userID, user, billNo, location, reason string) (*BillCancelResult, error) {
	billNo, location, reason = strings.TrimSpace(billNo), strings.TrimSpace(location), strings.TrimSpace(reason)
	if role != RoleStoreManager && !HasFullAccess(role) {
		return nil, &ValidationError{Code: "GLOBAL-0011", Message: "only a Store Manager or an administrator can cancel a bill"}
	}
	if billNo == "" || location == "" {
		return nil, &ValidationError{Code: "POSOFF-1301", SubFor: "reason", Message: "say which bill, at which store, and why it is being cancelled"}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	// An approved request whose cancel did not go through is finished now,
	// for the reason it was approved with.
	req, err := openBillCancelRequest(schema, billNo)
	if err != nil {
		return nil, err
	}
	if req != nil && req.status == "Approved" {
		return finishBillCancelRequest(tenantID, schema, req.id, req.data, user)
	}
	if reason == "" {
		return nil, &ValidationError{Code: "POSOFF-1301", SubFor: "reason", Message: "say which bill, at which store, and why it is being cancelled"}
	}
	if _, done, err := checkBillCancel(tenantID, billNo, true); err != nil || done != nil {
		return done, err
	}
	if HasFullAccess(role) {
		return executeBillCancel(tenantID, user, billNo, location, reason, true, nil)
	}
	if req != nil {
		return &BillCancelResult{BillNo: billNo, Status: BillCancelStatusPending, RequestID: req.id, Replayed: true}, nil
	}
	amount, err := billCancelAmount(schema, billNo)
	if err != nil {
		return nil, err
	}
	approver, err := requiredApproverRole(tenantID, POSBillCancelDoctype, amount)
	if err != nil {
		return nil, err
	}
	if approver == "" {
		return executeBillCancel(tenantID, user, billNo, location, reason, true, nil)
	}
	return requestBillCancel(tenantID, schema, role, userID, user, billNo, location, reason, amount)
}

// checkBillCancel refuses a bill that cannot be cancelled, or returns the
// earlier cancel of one already cancelled; otherwise the lines to return.
// today keeps it to the bill's own day.
func checkBillCancel(tenantID, billNo string, today bool) ([]ReturnItemInput, *BillCancelResult, error) {
	elig, err := ResolveReturnEligibility(tenantID, billNo)
	if err != nil {
		return nil, nil, err
	}
	if !elig.Found {
		return nil, nil, &ValidationError{Code: "POSOFF-1301", SubFor: billNo, Message: fmt.Sprintf("no posted bill %s was found", billNo)}
	}
	if done, err := cancelledBill(tenantID, billNo); err != nil || done != nil {
		return nil, done, err
	}
	if err := refuseBillCancelAfterMemoSale(tenantID, billNo); err != nil { // 148.16
		return nil, nil, err
	}
	if today && elig.SaleDate != BusinessToday() {
		return nil, nil, &ValidationError{Code: "POSOFF-1301", SubFor: billNo, Message: fmt.Sprintf("bill %s is from %s - only today's bills can be cancelled; take a return for it instead", billNo, elig.SaleDate)}
	}
	var lines []ReturnItemInput
	for _, l := range elig.Lines {
		if l.AlreadyReturned > 0 {
			return nil, nil, &ValidationError{Code: "POSOFF-1301", SubFor: billNo, Message: fmt.Sprintf("part of bill %s was already returned - return the rest instead of cancelling", billNo)}
		}
		if l.RemainingQty > 0 {
			lines = append(lines, ReturnItemInput{SKU: l.SKU, Qty: l.RemainingQty})
		}
	}
	if len(lines) == 0 {
		return nil, nil, &ValidationError{Code: "POSOFF-1301", SubFor: billNo, Message: fmt.Sprintf("bill %s has nothing left to cancel", billNo)}
	}
	return lines, nil, nil
}

// executeBillCancel cancels the bill as user, one cancel per bill at a time:
// the checks run again under the bill's lock. extra is stamped on the bill
// with the cancel.
func executeBillCancel(tenantID, user, billNo, location, reason string, today bool, extra map[string]interface{}) (*BillCancelResult, error) {
	ctx := context.Background()
	conn, err := db.DB.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	key := tenantID + ":bill-cancel:" + billNo
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtext($1))`, key); err != nil {
		return nil, err
	}
	defer conn.ExecContext(ctx, `SELECT pg_advisory_unlock(hashtext($1))`, key)
	lines, done, err := checkBillCancel(tenantID, billNo, today)
	if err != nil || done != nil {
		return done, err
	}

	cmd, err := CreateReturnRequestCommand(tenantID, "Customer Return", location, billNo, "", user, "bill-cancel:"+billNo, "", lines, nil)
	if err != nil {
		return nil, err
	}
	returnID := cmd.ReturnRequestID
	// The manager's own decision at the counter, like an exchange: the
	// second-person rule (55.5a) does not apply to it.
	if err := approveReturnRequest(tenantID, returnID, user, false); err != nil {
		return nil, err
	}
	if err := ReceiveReturnRequest(tenantID, returnID, user); err != nil {
		return nil, err
	}
	dispositions := map[string]string{}
	for _, l := range lines {
		dispositions[l.SKU] = "Sellable"
	}
	refund, refundID, err := ApplyReturnQC(tenantID, returnID, dispositions, user)
	if err != nil {
		return nil, err
	}
	if refundID != "" {
		if err := approveRefundRequest(tenantID, refundID, user, false); err != nil {
			return nil, err
		}
		if err := ProcessRefundRequest(tenantID, refundID, user, RefundMethodOriginalPayment); err != nil {
			return nil, err
		}
	}
	out := &BillCancelResult{BillNo: billNo, Status: BillCancelStatusCancelled, ReturnRequestID: returnID, RefundRequestID: refundID, Refund: round2(refund)}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	fields := map[string]interface{}{
		"bill_cancelled": true, "cancelled_at": time.Now().Format(time.RFC3339), "cancelled_by": user,
		"cancel_reason": reason, "cancel_return_id": returnID, "cancel_refund_id": refundID, "cancel_refund": out.Refund,
	}
	for k, v := range extra {
		fields[k] = v
	}
	stamp, _ := json.Marshal(fields)
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || $2::jsonb, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = 'POSCart' AND id = $1`, schema), billNo, string(stamp)); err != nil {
		return nil, err
	}
	LogAuditEvent(tenantID, user, "POS_BILL_CANCELLED", "SUCCESS", fmt.Sprintf("Bill %s cancelled (%s): return %s, refund %.2f", billNo, reason, returnID, out.Refund))
	return out, nil
}

// cancelledBill is the result of a bill already cancelled, for a repeat.
func cancelledBill(tenantID, billNo string) (*BillCancelResult, error) {
	data, _, err := fetchDocData(tenantID, "POSCart", billNo)
	if err != nil || data == nil || !truthy(data["bill_cancelled"]) {
		return nil, nil
	}
	return &BillCancelResult{BillNo: billNo, Status: BillCancelStatusCancelled, RequestID: strField(data, "cancel_request_id"),
		ReturnRequestID: strField(data, "cancel_return_id"), RefundRequestID: strField(data, "cancel_refund_id"),
		Refund: numFromInterface(data["cancel_refund"]), Replayed: true}, nil
}

// billCancelAmount is what the bill was paid, the amount its approval rule is
// matched on (Bill History's Sales).
func billCancelAmount(schema, billNo string) (float64, error) {
	var amount float64
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(CASE WHEN jsonb_typeof(data->'amount_paid') = 'number' THEN (data->>'amount_paid')::numeric END, 0)
		FROM %s.documents WHERE doctype = 'POSCart' AND id = $1`, schema), billNo).Scan(&amount)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return amount, err
}

type billCancelRequest struct {
	id, status string
	data       map[string]interface{}
}

// openBillCancelRequest is the bill's request still waiting, or approved
// with its cancel not done; nil when there is none.
func openBillCancelRequest(schema, billNo string) (*billCancelRequest, error) {
	var r billCancelRequest
	var raw string
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT id, status, data::text FROM %s.documents
		WHERE doctype = $1 AND deleted_at IS NULL AND data->>'bill_number' = $2
		  AND (status = 'Pending Approval' OR (status = 'Approved' AND COALESCE(data->>'applied', '') <> 'true'))
		ORDER BY created_at DESC LIMIT 1`, schema), POSBillCancelDoctype, billNo).Scan(&r.id, &r.status, &raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(raw), &r.data)
	return &r, nil
}

// requestBillCancel raises the request and sends it for approval.
func requestBillCancel(tenantID, schema, role, userID, user, billNo, location, reason string, amount float64) (*BillCancelResult, error) {
	docID := NewDocID("POSBC")
	data, _ := json.Marshal(map[string]interface{}{"bill_number": billNo, "name": billNo, "store": location, "amount": round2(amount),
		"reason": reason, "requested_by": user, "status": "Draft"})
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Draft', $4)`, schema),
		docID, POSBillCancelDoctype, data, userID); err != nil {
		return nil, err
	}
	if err := SubmitForApproval(tenantID, POSBillCancelDoctype, docID, userID, role); err != nil {
		db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET deleted_at = CURRENT_TIMESTAMP WHERE doctype = $1 AND id = $2 AND status = 'Draft'`, schema), POSBillCancelDoctype, docID)
		return nil, err
	}
	LogAuditEvent(tenantID, user, "POS_BILL_CANCEL_REQUESTED", "SUCCESS", fmt.Sprintf("Cancel of bill %s sent for approval (%s): %s", billNo, reason, docID))
	return &BillCancelResult{BillNo: billNo, Status: BillCancelStatusPending, RequestID: docID}, nil
}

func init() {
	RegisterApprovalSubmitLock(POSBillCancelDoctype, func(tenantID, docID string, data map[string]interface{}) string {
		return "bill-cancel-request:" + strField(data, "bill_number")
	})
	RegisterApprovalSubmitCheck(POSBillCancelDoctype, checkBillCancelRequest)
	RegisterApprovalDecisionHook(POSBillCancelDoctype, true, applyBillCancelDecision)
}

// checkBillCancelRequest: one open request per bill, and none for a bill
// already cancelled.
func checkBillCancelRequest(tenantID, docID string, data map[string]interface{}) error {
	billNo := strField(data, "bill_number")
	if billNo == "" {
		return &ValidationError{Code: "POSOFF-1301", SubFor: "bill_number", Message: "say which bill is to be cancelled"}
	}
	if done, err := cancelledBill(tenantID, billNo); err != nil {
		return err
	} else if done != nil {
		return &ValidationError{Code: "POSOFF-1301", SubFor: billNo, Message: fmt.Sprintf("bill %s is already cancelled", billNo)}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	var other string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents
		WHERE doctype = $1 AND id <> $2 AND deleted_at IS NULL AND data->>'bill_number' = $3
		  AND (status = 'Pending Approval' OR (status = 'Approved' AND COALESCE(data->>'applied', '') <> 'true')) LIMIT 1`, schema),
		POSBillCancelDoctype, docID, billNo).Scan(&other)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return &ValidationError{Code: "POSOFF-1301", SubFor: billNo, Message: fmt.Sprintf("a cancel of bill %s is already waiting for approval (%s)", billNo, other)}
}

// applyBillCancelDecision: an approval cancels the bill as the approver; a
// rejection leaves the bill as it is.
func applyBillCancelDecision(tenantID, docID, decision, actorUserID string) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	data, _, err := fetchDocData(tenantID, POSBillCancelDoctype, docID)
	if err != nil || data == nil {
		return
	}
	actor := usernameForUserID(schema, actorUserID)
	if decision != "Approved" {
		LogAuditEvent(tenantID, actor, "POS_BILL_CANCEL_REJECTED", "SUCCESS", fmt.Sprintf("Cancel of bill %s not approved: %s", strField(data, "bill_number"), docID))
		return
	}
	_, _ = finishBillCancelRequest(tenantID, schema, docID, data, actor)
}

// finishBillCancelRequest cancels the bill of an approved request as actor
// and records on the request whether it went through. One that failed stays
// open: the till shows why, and its Cancel button tries again. The void
// register names the approver, also when a retry finished the cancel.
func finishBillCancelRequest(tenantID, schema, docID string, data map[string]interface{}, actor string) (*BillCancelResult, error) {
	billNo := strField(data, "bill_number")
	approvedBy, approvedAt := strField(data, "approved_by"), strField(data, "approved_at")
	if approvedBy == "" {
		approvedBy, approvedAt = actor, time.Now().Format(time.RFC3339)
	}
	out, err := executeBillCancel(tenantID, actor, billNo, strField(data, "store"), strField(data, "reason"), false,
		map[string]interface{}{"cancel_request_id": docID, "cancel_requested_by": strField(data, "requested_by"),
			"cancel_approved_by": approvedBy, "cancel_approved_at": approvedAt})
	stamp := map[string]interface{}{"approved_by": approvedBy, "approved_at": approvedAt}
	if err != nil {
		stamp["cancel_error"] = err.Error()
		LogSystemError(tenantID, "", "ERROR", "CancelPOSBill", fmt.Sprintf("%s approved but bill %s not cancelled: %v", docID, billNo, err), "")
	} else {
		stamp["applied"], stamp["applied_at"], stamp["applied_by"] = true, time.Now().Format(time.RFC3339), actor
		stamp["return_request_id"], stamp["refund"] = out.ReturnRequestID, out.Refund
		out.RequestID = docID
	}
	raw, _ := json.Marshal(stamp)
	db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = (data - 'cancel_error') || $3::jsonb, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = $1 AND id = $2`, schema), POSBillCancelDoctype, docID, string(raw))
	return out, err
}

// BillCancelState is where a bill's cancel stands, for the till.
type BillCancelState struct {
	NeedsApproval bool   `json:"needs_approval,omitempty"` // a cancel by this role goes for approval
	RequestID     string `json:"request_id,omitempty"`
	Pending       bool   `json:"pending,omitempty"`
	Approved      bool   `json:"approved,omitempty"` // approved, cancel not done: Error says why
	Error         string `json:"error,omitempty"`
}

// BillCancelStateFor is the bill's cancel state for role; nil when there is
// nothing to say (no request, and the role cancels at once).
func BillCancelStateFor(tenantID, role, billNo string) *BillCancelState {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil
	}
	if done, _ := cancelledBill(tenantID, billNo); done != nil {
		return nil
	}
	if req, err := openBillCancelRequest(schema, billNo); err == nil && req != nil {
		return &BillCancelState{RequestID: req.id, Pending: req.status == "Pending Approval", Approved: req.status == "Approved",
			Error: strField(req.data, "cancel_error")}
	}
	if role != RoleStoreManager {
		return nil
	}
	amount, err := billCancelAmount(schema, billNo)
	if err != nil {
		return nil
	}
	if r, err := requiredApproverRole(tenantID, POSBillCancelDoctype, amount); err != nil || r == "" {
		return nil
	}
	return &BillCancelState{NeedsApproval: true}
}
