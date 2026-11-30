package engines

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Item 340.1 (ask 340): one click decides every waiting approval the
// approver ticked, as one batch (blueprint AP-03..AP-08).
//
//   - The screen sends the frozen list it showed: each row's record type, id
//     and version (the updated_at it saw). Rows added later are not touched.
//   - Each row is decided on its own (DecideApproval's own row lock and
//     checks), so one refusal never blocks the rest. A row changed since the
//     screen loaded it is "stale" and left waiting; one already decided is
//     "already_actioned"; one the approver may not decide (their own, another
//     role's, a second-admin or individual-only record) is "ineligible".
//   - An approved row finishes what its approval completes (FinishApprovedDocument),
//     the same as approving it alone - unlike bulk-decide (26.4.6), which is
//     PIM content only and finishes nothing.
//   - Every row's approval_log comment carries the batch id, and one audit
//     event records the batch's counts and approved total.
//   - The HTTP route is command-keyed, so a retried click replays the answer.

// Approval batch outcomes, one per row.
const (
	ApprovalBatchApproved        = "approved"
	ApprovalBatchRejected        = "rejected"
	ApprovalBatchStale           = "stale"
	ApprovalBatchIneligible      = "ineligible"
	ApprovalBatchAlreadyActioned = "already_actioned"
	ApprovalBatchFailed          = "failed"
)

// approvalBatchMax bounds one batch: the approvals list shows at most
// pendingApprovalsCap rows, so a frozen list is never longer.
const approvalBatchMax = pendingApprovalsCap

// approvalIndividualOnly are decided one at a time, never in a batch: a
// manual journal, a period reopen, a write-off, a chart-of-accounts change, a
// credit release, a client removal and a payment run each need their own look
// (blueprint "individual-only" class). Second-admin and dual-control record
// types are added by ApprovalBatchEligible.
var approvalIndividualOnly = map[string]bool{
	"PasswordResetRequest":    true,
	ClientDataRemovalDoctype:  true,
	"JournalVoucher":          true,
	"IntercompanyTransaction": true,
	"PeriodReopenRequest":     true,
	"GLAccountChange":         true,
	ChallanWriteOffDoctype:    true,
	creditReleaseDoctype:      true,
	"PaymentProposal":         true,
	"TDSDeposit":              true, // 340.8: tax leaving the bank
	"PeriodCloseRequest":      true, // 340.4: month close
	"CustomerWriteOff":        true, // 340.19: bad debt written off
	"TallyOpening":            true, // 340.10: the opening books are decided on their own
	"AccountingException":     true, // 340.14: a gap is accepted or sent back on its own
}

// ApprovalBatchEligible says whether a record type may be decided in a batch.
func ApprovalBatchEligible(doctype string) bool {
	return !approvalIndividualOnly[doctype] && !secondAdminDoctypes[doctype] && !isDualControlDoctype(doctype)
}

// ApprovalBatchItem is one row of the frozen list the approver saw.
type ApprovalBatchItem struct {
	Doctype    string `json:"doctype"`
	DocumentID string `json:"document_id"`
	Version    string `json:"version"`
}

// ApprovalBatchResult is what happened to one row.
type ApprovalBatchResult struct {
	Doctype        string `json:"doctype"`
	DocumentID     string `json:"document_id"`
	Outcome        string `json:"outcome"`
	Code           string `json:"code,omitempty"`
	Reason         string `json:"reason,omitempty"`
	DocumentStatus string `json:"document_status,omitempty"`
}

// ApprovalBatch is one batch's answer.
type ApprovalBatch struct {
	BatchID  string                `json:"batch_id"`
	Decision string                `json:"decision"`
	Counts   map[string]int        `json:"counts"`
	Amount   float64               `json:"approved_amount"`
	Results  []ApprovalBatchResult `json:"results"`
}

// approvalDecideOpts is what a batch adds to one DecideApproval call.
type approvalDecideOpts struct {
	version string  // the updated_at the approver saw; "" skips the check
	batchID string  // tagged on the approval_log comment
	amount  float64 // set by DecideApproval: the base amount decided
}

// errApprovalChanged: the document changed after the approver loaded it.
var errApprovalChanged = errors.New("changed since you opened the list - open it again to decide")

// errApprovalOwnInBatch: the approver raised, changed or sent the document.
var errApprovalOwnInBatch = errors.New("you raised, changed or sent this one - decide it on its own")

// approvalNotWaitingError: the document is no longer Pending Approval.
type approvalNotWaitingError struct{ status string }

func (e *approvalNotWaitingError) Error() string {
	return fmt.Sprintf("document is not awaiting approval (current status: %s)", e.status)
}

func newApprovalBatchID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "AB-" + time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

// DecideApprovalBatch decides the frozen list in one batch.
func DecideApprovalBatch(tenantID string, items []ApprovalBatchItem, actorUserID, actorRole, actorLocation, decision, comment, correlationID string) (*ApprovalBatch, error) {
	if decision != "Approved" && decision != "Rejected" {
		return nil, fmt.Errorf("decision must be 'Approved' or 'Rejected'")
	}
	if decision == "Rejected" && strings.TrimSpace(comment) == "" {
		return nil, &ValidationError{Code: "APPROV-0159", Message: "a comment is required to reject a document"}
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("select at least one document")
	}
	if len(items) > approvalBatchMax {
		return nil, fmt.Errorf("one batch decides at most %d documents", approvalBatchMax)
	}
	batch := &ApprovalBatch{BatchID: newApprovalBatchID(), Decision: decision, Counts: map[string]int{}}
	seen := map[string]bool{}
	for _, it := range items {
		res := ApprovalBatchResult{Doctype: it.Doctype, DocumentID: it.DocumentID}
		key := it.Doctype + "\x00" + it.DocumentID
		switch {
		case it.Doctype == "" || it.DocumentID == "":
			res.Outcome, res.Reason = ApprovalBatchFailed, "record type and id are required"
		case seen[key]:
			res.Outcome, res.Reason = ApprovalBatchAlreadyActioned, "listed twice in this batch"
		case !ApprovalBatchEligible(it.Doctype):
			res.Outcome, res.Reason = ApprovalBatchIneligible, "decided one at a time"
		default:
			seen[key] = true
			res = decideApprovalBatchRow(tenantID, it, actorUserID, actorRole, actorLocation, decision, comment, correlationID, batch)
		}
		seen[key] = true
		batch.Counts[res.Outcome]++
		batch.Results = append(batch.Results, res)
	}
	LogAuditEvent(tenantID, actorUserID, "APPROVAL_BATCH_DECISION", decision, fmt.Sprintf("batch %s: %d approved, %d rejected, %d stale, %d ineligible, %d already actioned, %d failed; approved total %.2f",
		batch.BatchID, batch.Counts[ApprovalBatchApproved], batch.Counts[ApprovalBatchRejected], batch.Counts[ApprovalBatchStale], batch.Counts[ApprovalBatchIneligible],
		batch.Counts[ApprovalBatchAlreadyActioned], batch.Counts[ApprovalBatchFailed], batch.Amount))
	return batch, nil
}

func decideApprovalBatchRow(tenantID string, it ApprovalBatchItem, actorUserID, actorRole, actorLocation, decision, comment, correlationID string, batch *ApprovalBatch) ApprovalBatchResult {
	res := ApprovalBatchResult{Doctype: it.Doctype, DocumentID: it.DocumentID}
	opts := &approvalDecideOpts{version: it.Version, batchID: batch.BatchID}
	if err := DecideApproval(tenantID, it.Doctype, it.DocumentID, actorUserID, actorRole, actorLocation, decision, comment, opts); err != nil {
		var notWaiting *approvalNotWaitingError
		var verr *ValidationError
		switch {
		case errors.As(err, &notWaiting):
			res.Outcome, res.DocumentStatus = ApprovalBatchAlreadyActioned, notWaiting.status
		case errors.Is(err, errApprovalChanged):
			res.Outcome = ApprovalBatchStale
		case errors.Is(err, ErrApprovalRoleMismatch), errors.Is(err, errApprovalOwnInBatch):
			res.Outcome = ApprovalBatchIneligible
		case errors.As(err, &verr) && (verr.Code == "APPROV-0840" || verr.Code == "APPROV-0841"):
			res.Outcome, res.Code = ApprovalBatchIneligible, verr.Code
		default:
			res.Outcome = ApprovalBatchFailed
			if errors.As(err, &verr) {
				res.Code = verr.Code
			}
		}
		res.Reason = err.Error()
		if strings.HasPrefix(res.Reason, "document not found") {
			res.Reason = "not found" // not the driver's "sql: no rows" text
		}
		return res
	}
	if decision == "Rejected" {
		res.Outcome, res.DocumentStatus = ApprovalBatchRejected, "Rejected"
		return res
	}
	if err := FinishApprovedDocument(tenantID, it.Doctype, it.DocumentID, actorUserID, correlationID); err != nil {
		res.Outcome, res.Reason, res.DocumentStatus = ApprovalBatchFailed, err.Error(), "Approved"
		return res
	}
	PublishDocumentEvent(tenantID, it.Doctype, it.DocumentID, "approved", "Approved")
	res.Outcome, res.DocumentStatus = ApprovalBatchApproved, DocumentStatusOf(tenantID, it.Doctype, it.DocumentID)
	batch.Amount += opts.amount
	return res
}

// FinishApprovedDocument completes what an approval was waiting to do for a
// few record types: a discount-gated POS sale is completed, a cycle-count
// variance posts, a vendor-invoice payment override pays. Approving one alone
// (/approval/decide) and in a batch both call it, so the two never differ.
func FinishApprovedDocument(tenantID, doctype, docID, actorUserID, correlationID string) error {
	switch doctype {
	case "POSCart":
		if _, _, err := FinalizePOSCheckout(tenantID, docID, correlationID); err != nil {
			return fmt.Errorf("Approved but failed to complete the sale: %v", err)
		}
	case "CycleCountLine":
		if err := PostCycleCountAdjustment(tenantID, docID, actorUserID); err != nil {
			return fmt.Errorf("Approved but failed to post the adjustment: %v", err)
		}
	case "VendorInvoice":
		if _, err := FinalizeVendorInvoiceOverridePayment(tenantID, docID, actorUserID); err != nil {
			return fmt.Errorf("Approved but failed to complete the payment: %v", err)
		}
	}
	return nil
}

// approvalDueHours: a waiting document is due soon after the reminder hours
// and overdue after the escalation hours (73.4.9's settings). With a setting
// at 0, Home counts 24 and 48 hours - for display only, nothing is sent.
func approvalDueHours(tenantID string) (soon, overdue int64) {
	soon, overdue = 24, 48
	if h := GetSettingInt(tenantID, SettingApprovalReminderHours); h > 0 {
		soon = int64(h)
	}
	if h := GetSettingInt(tenantID, SettingApprovalEscalationHours); h > 0 {
		overdue = int64(h)
	}
	return soon, overdue
}

// approvalRowMeta is what the approvals list adds to each waiting row under
// "_approval": its version for the batch's recheck, how long it has waited,
// whether it is due soon or overdue, and whether a batch may decide it.
func approvalRowMeta(doctype, version string, waitedHours, soonHours, overdueHours int64) map[string]interface{} {
	due := ""
	switch {
	case waitedHours >= overdueHours:
		due = "overdue"
	case waitedHours >= soonHours:
		due = "soon"
	}
	return map[string]interface{}{"version": version, "waited_hours": waitedHours, "due": due, "batch_ok": ApprovalBatchEligible(doctype)}
}
