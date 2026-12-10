package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"wholeops_erp/db"
)

// ErrApprovalRoleMismatch (Stage 25 Batch 3) wraps DecideApproval's
// role-mismatch failure so a caller can distinguish it from every other
// reason DecideApproval can fail (document not found, wrong status,
// maker-checker violation) without string-matching the error text. Doctype-
// specific callers - e.g. handleDecideApproval mapping this to PURCHA-0083
// for PurchaseOrder - check errors.Is against this sentinel; every other
// doctype's DecideApproval call is unaffected, since none of them look for it.
var ErrApprovalRoleMismatch = errors.New("approver role does not match the amount's required approval role")

// ApprovalRule is one amount-slab -> required-role routing entry for a
// doctype. A doctype with zero rules simply isn't approval-gated.
type ApprovalRule struct {
	ID           int      `json:"id"`
	Doctype      string   `json:"doctype"`
	MinAmount    float64  `json:"min_amount"`
	MaxAmount    *float64 `json:"max_amount"`
	RequiredRole string   `json:"required_role"`
}

// GetApprovalRules lists every configured routing rule (admin-facing
// configuration screen, same self-service pattern as prefix_configs).
func GetApprovalRules(tenantID string) ([]ApprovalRule, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, doctype, min_amount, max_amount, required_role
		FROM %s.approval_rules ORDER BY doctype, min_amount`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rules []ApprovalRule
	for rows.Next() {
		var r ApprovalRule
		if err := rows.Scan(&r.ID, &r.Doctype, &r.MinAmount, &r.MaxAmount, &r.RequiredRole); err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rules, nil
}

// UpsertApprovalRule (24.8) creates or edits one approval_rules row, with a
// save-time overlap check the table itself never had: two rules for the
// same doctype whose [min_amount, max_amount] ranges intersect would
// otherwise silently coexist, and requiredApproverRole's own lookup
// (`ORDER BY min_amount DESC LIMIT 1`) would just pick the higher-min_amount
// one with no warning that the lower one is now partly unreachable.
// ruleID == nil creates a new rule; non-nil edits that row (and excludes it
// from its own overlap check). This is also, incidentally, the first way to
// manage approval_rules through the API at all - previously only reachable
// via a direct SQL migration insert, unlike prefix_configs/feature_flags'
// existing self-service pattern this table's own comment says it follows.
func UpsertApprovalRule(tenantID, doctype string, minAmount float64, maxAmount *float64, requiredRole string, ruleID *int) (int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	if doctype == "" || requiredRole == "" {
		return 0, fmt.Errorf("doctype and required_role are required")
	}
	if maxAmount != nil && *maxAmount < minAmount {
		return 0, fmt.Errorf("max_amount cannot be less than min_amount")
	}

	excludeID := -1
	if ruleID != nil {
		excludeID = *ruleID
	}
	var overlapping int
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT id FROM %s.approval_rules
		WHERE doctype = $1 AND id != $2
		  AND ($3::numeric IS NULL OR min_amount <= $3)
		  AND (max_amount IS NULL OR max_amount >= $4)
		LIMIT 1`, schema), doctype, excludeID, maxAmount, minAmount).Scan(&overlapping)
	if err == nil {
		return 0, fmt.Errorf("this range overlaps existing approval rule id %d for %s", overlapping, doctype)
	} else if err != sql.ErrNoRows {
		return 0, err
	}

	if ruleID != nil {
		_, err = db.DB.Exec(fmt.Sprintf(`
			UPDATE %s.approval_rules SET min_amount = $1, max_amount = $2, required_role = $3
			WHERE id = $4`, schema), minAmount, maxAmount, requiredRole, *ruleID)
		return *ruleID, err
	}
	var newID int
	err = db.DB.QueryRow(fmt.Sprintf(`
		INSERT INTO %s.approval_rules (doctype, min_amount, max_amount, required_role)
		VALUES ($1, $2, $3, $4) RETURNING id`, schema), doctype, minAmount, maxAmount, requiredRole).Scan(&newID)
	return newID, err
}

// DeleteApprovalRule (Stage 26.3.3) removes one amount-slab routing rule -
// the admin screen's counterpart to UpsertApprovalRule, since a config
// screen that can create/edit rules but never retire a mistaken one isn't
// genuinely usable. Deleting the last rule for a doctype simply makes that
// doctype ungated again, the same as it would be if a rule had never been
// added (requiredApproverRole/IsApprovalGated already treat zero rows that way).
func DeleteApprovalRule(tenantID string, ruleID int) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	res, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.approval_rules WHERE id = $1`, schema), ruleID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("approval rule %d not found", ruleID)
	}
	return nil
}

// requiredApproverRole finds the rule matching doctype+amount. Returns
// ("", nil) if the doctype has no rules configured at all (not gated) -
// callers must distinguish that from a real error.
func requiredApproverRole(tenantID, doctype string, amount float64) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	var role string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT required_role FROM %s.approval_rules
		WHERE doctype = $1 AND min_amount <= $2 AND (max_amount IS NULL OR max_amount >= $2)
		ORDER BY min_amount DESC LIMIT 1`, schema), doctype, amount).Scan(&role)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return role, err
}

// RequiredApproverRoleForAmount is the exported form of requiredApproverRole,
// for callers outside this package that need to decide *whether* to route a
// document through approval before creating it (e.g. handleCheckout's
// discount gate, Stage 20.10) rather than after the fact via SubmitForApproval.
func RequiredApproverRoleForAmount(tenantID, doctype string, amount float64) (string, error) {
	return requiredApproverRole(tenantID, doctype, amount)
}

// LowestApproverRoleForDoctype returns the approver named by the lowest
// configured slab for a doctype, and that slab's own min_amount. Both are
// zero-valued when the tenant has configured no rule for the doctype at all.
//
// Stage 47.2.3 uses it for the one case a threshold cannot express: a POS line
// nothing on the server prices, where there is no reference price to measure a
// discount against and therefore no amount to look up a slab with. "The server
// cannot check this price" is not a percentage, but it IS a review request, so
// it routes to whoever the tenant already trusts with the smallest one.
//
// minAmount comes back because the caller must record an amount the slab
// actually matches: SubmitForApproval re-derives the approver from the stored
// document, so routing on this role while storing an amount below the slab
// would fail approval outright ("no approval rule configured") instead of
// reaching the approver it just chose.
func LowestApproverRoleForDoctype(tenantID, doctype string) (role string, minAmount float64, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", 0, err
	}
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT required_role, min_amount FROM %s.approval_rules
		WHERE doctype = $1 ORDER BY min_amount ASC LIMIT 1`, schema), doctype).Scan(&role, &minAmount)
	if err == sql.ErrNoRows {
		return "", 0, nil
	}
	return role, minAmount, err
}

// IsApprovalGated reports whether any rule exists for doctype at all -
// used to decide whether the generic doc-update path needs to run the
// re-approval-on-edit check for this doctype.
func IsApprovalGated(tenantID, doctype string) (bool, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false, err
	}
	var count int
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.approval_rules WHERE doctype = $1`, schema), doctype).Scan(&count)
	return count > 0, err
}

func fetchDocument(tenantID, doctype, docID string) (data map[string]interface{}, status string, createdBy string, err error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, "", "", err
	}
	var dataStr string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT data, status, created_by FROM %s.documents
		WHERE doctype = $1 AND id = $2`, schema), doctype, docID).Scan(&dataStr, &status, &createdBy)
	if err != nil {
		return nil, "", "", err
	}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return nil, "", "", err
	}
	return data, status, createdBy, nil
}

func logApprovalAction(tenantID, doctype, docID, action, actorUserID, actorRole string, amount float64, comment string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.approval_log (doctype, document_id, action, actor_user_id, actor_role, amount, comment)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, schema), doctype, docID, action, actorUserID, actorRole, amount, comment)
	return err
}

func setDocumentStatus(tenantID, doctype, docID, newStatus string, data map[string]interface{}) error {
	return setDocumentStatusBy(tenantID, "", doctype, docID, newStatus, data)
}

// setDocumentStatusBy is setDocumentStatus with the person named in the
// record's audit row (406.3). An empty actor logs it as "system".
func setDocumentStatusBy(tenantID, actor, doctype, docID, newStatus string, data map[string]interface{}) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	data["status"] = newStatus
	marshaled, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = execAsActor(actor, fmt.Sprintf(`
		UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = $3 AND id = $4`, schema), marshaled, newStatus, doctype, docID)
	return err
}

// setDocumentStatusFrom is setDocumentStatus that only writes while the document
// is still in `from` (Stage 49.10.4): a stale reader cannot reopen a decided
// document.
func setDocumentStatusFrom(tenantID, doctype, docID, from, newStatus string, data map[string]interface{}) error {
	return setDocumentStatusFromBy(tenantID, "", doctype, docID, from, newStatus, data)
}

// setDocumentStatusFromBy is setDocumentStatusFrom with the person named in
// the record's audit row (406.3).
func setDocumentStatusFromBy(tenantID, actor, doctype, docID, from, newStatus string, data map[string]interface{}) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	data["status"] = newStatus
	marshaled, err := json.Marshal(data)
	if err != nil {
		return err
	}
	res, err := execAsActor(actor, fmt.Sprintf(`
		UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = $3 AND id = $4 AND status = $5`, schema), marshaled, newStatus, doctype, docID, from)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("document is no longer %s - it changed while it was being submitted", from)
	}
	return nil
}

// SubmitForApproval moves a Draft document into Pending Approval and logs
// the submission. Requires a configured approval_rules entry for the
// doctype - there's no silent no-op path for a doctype nobody set up.
func SubmitForApproval(tenantID, doctype, docID, requesterUserID, requesterRole string) error {
	data, status, _, err := fetchDocument(tenantID, doctype, docID)
	if err != nil {
		return fmt.Errorf("document not found: %v", err)
	}
	if status != "Draft" {
		return fmt.Errorf("only a Draft document can be submitted for approval (current status: %s)", status)
	}
	// Stage 47.13.4: where a submit check reads other documents, hold the
	// check's lock until this one has moved to Pending Approval, and read the
	// document again under it - two submitted at the same moment then see
	// each other instead of both passing.
	if key := approvalSubmitLockFor(tenantID, doctype, docID, data); key != "" {
		conn, err := db.DB.Conn(context.Background())
		if err != nil {
			return err
		}
		defer conn.Close()
		if _, err := conn.ExecContext(context.Background(), `SELECT pg_advisory_lock(hashtext($1))`, tenantID+":"+key); err != nil {
			return err
		}
		defer conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock(hashtext($1))`, tenantID+":"+key)
		if data, status, _, err = fetchDocument(tenantID, doctype, docID); err != nil {
			return fmt.Errorf("document not found: %v", err)
		}
		if status != "Draft" {
			return fmt.Errorf("only a Draft document can be submitted for approval (current status: %s)", status)
		}
	}
	if err := runApprovalSubmitChecks(tenantID, doctype, docID, data); err != nil {
		return err
	}

	// Stage 37.1.2: the BASE amount, so an approval slab written in the tenant's
	// own currency is never compared against a foreign-currency figure. Falls
	// back to the raw amount for documents saved before the currency stamp.
	amount := DocumentBaseAmount(data)
	role, err := requiredApproverRoleForDoc(tenantID, doctype, docID, data, amount) // Stage 148.39
	if err != nil {
		return err
	}
	delete(data, "escalated_to_role") // Stage 148.39: a fresh round starts un-escalated
	if role == "" {
		// ADMINC-0032 (Stage 25.5): "Approval workflow missing" - an exact
		// scenario match for a doctype with no approval_rules row to route
		// this submission to.
		return &ValidationError{Code: "ADMINC-0032", Message: fmt.Sprintf("%s has no approval rule configured - nothing to route this to", doctype)}
	}

	if err := setDocumentStatusFromBy(tenantID, requesterUserID, doctype, docID, "Draft", "Pending Approval", data); err != nil {
		return err
	}
	return logApprovalAction(tenantID, doctype, docID, "Submitted", requesterUserID, requesterRole, amount, "")
}

// secondAdminDoctypes exist only to force a second admin (49.2.4's Super
// Admin password reset, 89.8.3's opt-in treatment correction), so Stage 92's
// self-decision never applies to them.
var secondAdminDoctypes = map[string]bool{"PasswordResetRequest": true, "ItemTreatmentCorrection": true}

// Stage 92: who may approve or reject a document they submitted themselves.
// The approving-role check still applies on top.
const (
	SettingSelfApproval = "approvals.self_approval"
	SelfApprovalAnyone  = "anyone" // the default (the user, 2026-10-18: "Any one approve. Its ok.")
	SelfApprovalAdmins  = "admins"
	SelfApprovalNobody  = "nobody"
	// NewClientSelfApproval (Stage 49.10.6b) is what a client provisioned
	// from then on starts with (ProvisionTenantSchema saves it); clients that
	// existed before keep their choice, or the default above.
	NewClientSelfApproval = SelfApprovalNobody
	// 47.12.5 (ask 185): above this base amount an own decision needs a
	// written reason; 0 turns the rule off.
	SettingSelfApprovalReasonAbove = "approvals.self_approval_reason_above"
	ownDecisionReasonMin           = 10
)

// SubmitterMayDecideOwn reports whether a submitter in this role may decide
// their own document under the tenant's SettingSelfApproval.
func SubmitterMayDecideOwn(tenantID, doctype, role string) bool {
	if secondAdminDoctypes[doctype] || isDualControlDoctype(doctype) {
		return false
	}
	// Stage 101 D13: a client can make every campaign need a second person,
	// whatever the general setting below says.
	if doctype == "Campaign" && GetSettingBool(tenantID, "crm.campaign_second_approver") {
		return false
	}
	switch GetSettingString(tenantID, SettingSelfApproval) {
	case SelfApprovalAnyone:
		return true
	case SelfApprovalAdmins:
		return HasFullAccess(role)
	}
	return false
}

// madeApprovalRound (Stage 49.3.5) reports whether userID made the document's
// current approval round other than by creating it: they changed it last, or
// sent it for approval or changed it after approval since its last decision.
// Asked only where SubmitterMayDecideOwn says the submitter may not decide.
func madeApprovalRound(q interface {
	QueryRow(string, ...interface{}) *sql.Row
}, schema, doctype, docID, userID string) (bool, error) {
	var made bool
	err := q.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(d.updated_by, '') = $3 OR EXISTS (
			SELECT 1 FROM %[1]s.approval_log l
			WHERE l.doctype = $1 AND l.document_id = $2 AND l.actor_user_id = $3 AND l.action IN ('Submitted', 'Modified')
			  AND l.id > COALESCE((SELECT MAX(x.id) FROM %[1]s.approval_log x
				WHERE x.doctype = $1 AND x.document_id = $2 AND x.action IN ('Approved', 'Rejected', 'Sent back')), 0))
		FROM %[1]s.documents d WHERE d.doctype = $1 AND d.id = $2`, schema), doctype, docID, userID).Scan(&made)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return made, err
}

// ApprovalDecidedStatuses (Stage 49.3.5) are written only by DecideApproval on
// an approval-gated record type - never by a save, a bulk edit or an import.
// Pending Approval is not among them: a save may still reach it.
var ApprovalDecidedStatuses = []string{"Approved", "Rejected"}

// decidedStatusWriteError is GLOBAL-0019 for a write outside the approval flow
// that would move an approval-gated record into a decided status. Writing back
// the status a record already has is not a move.
func decidedStatusWriteError(gated bool, priorStatus, newStatus string) error {
	if !gated || newStatus == priorStatus {
		return nil
	}
	for _, s := range ApprovalDecidedStatuses {
		if newStatus == s {
			return &ValidationError{Code: "GLOBAL-0019", Message: fmt.Sprintf("Status %s is set only by the approval flow - save as Draft, then send it for approval.", newStatus)}
		}
	}
	return nil
}

// DecideApproval approves or rejects a Pending Approval document. Enforces:
//  1. Maker-checker segregation: the approver can never be the document's
//     original creator - unless SubmitterMayDecideOwn (Stage 92), in which
//     case the decision is marked as a self-decision in approval_log and audit.
//  2. Role authorization: the approver's role must match the amount-slab's
//     required_role, or be HR/Admin (the existing systemwide catch-all
//     admin role, same override this codebase already grants it elsewhere).
//  3. Location match: a non-HR/Admin approver must be at the document's
//     location (same "location" field convention used by the generic doc
//     endpoint's own object-level authorization).
//
// DecideApproval is wrapped in a single transaction that locks the document row
// (SELECT ... FOR UPDATE) for its whole duration, mirroring the same pattern
// engines/inventory.go uses to prevent oversell. Without this, two concurrent
// decide calls on the same document (a double-click, a retry, or two different
// checkers racing) could both read status="Pending Approval" before either
// commits, so both would pass every check and both would write a decision -
// producing duplicate approval_log rows for what's meant to be a single
// irreversible gate, with the final status determined by write-order rather
// than being deterministically the first decision received.
// Item 340.1: a batch passes opts (approval_batch.go) - the version the
// approver saw, the batch id for the log, and back the amount decided.
func DecideApproval(tenantID, doctype, docID, actorUserID, actorRole, actorLocation, decision, comment string, opts ...*approvalDecideOpts) error {
	if decision != "Approved" && decision != "Rejected" && decision != ApprovalSentBack { // 340.15
		return fmt.Errorf("decision must be 'Approved', 'Rejected' or 'Sent back'")
	}
	// APPROV-0159 (Stage 25.5): "Reject reason missing" - a brand new
	// check, decision=Rejected previously accepted an empty comment with no
	// enforcement at all.
	if decision == "Rejected" && strings.TrimSpace(comment) == "" {
		return &ValidationError{Code: "APPROV-0159", Message: "a comment is required to reject a document"}
	}
	// 340.15: the maker is told what to correct.
	if decision == ApprovalSentBack && strings.TrimSpace(comment) == "" {
		return &ValidationError{Code: "APPROV-0844", Message: "a note is required to send a document back"}
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var dataStr, status, createdBy, updatedAt string
	err = tx.QueryRow(fmt.Sprintf(`
		SELECT data, status, created_by, updated_at::text FROM %s.documents
		WHERE doctype = $1 AND id = $2 FOR UPDATE`, schema), doctype, docID).Scan(&dataStr, &status, &createdBy, &updatedAt)
	if err != nil {
		return fmt.Errorf("document not found: %v", err)
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return err
	}
	if status != "Pending Approval" {
		return &approvalNotWaitingError{status: status}
	}
	var batchOpts *approvalDecideOpts
	if len(opts) > 0 {
		batchOpts = opts[0]
	}
	if batchOpts != nil && batchOpts.version != "" && batchOpts.version != updatedAt {
		return errApprovalChanged
	}
	// 170.26: with the team scope on, a manager decides their team's leave only.
	if err := ApprovalTeamRefusal(tenantID, doctype, data, actorUserID, actorRole); err != nil {
		return err
	}
	selfDecision := actorUserID == createdBy
	// Stage 49.3.5: where the submitter may not decide, neither may whoever
	// last changed it or sent this round for approval - not only its creator.
	maker := selfDecision
	mayDecideOwn := SubmitterMayDecideOwn(tenantID, doctype, actorRole)
	if !maker && !mayDecideOwn {
		if maker, err = madeApprovalRound(tx, schema, doctype, docID, actorUserID); err != nil {
			return err
		}
	}
	if maker && !mayDecideOwn {
		// Stage 84.3: coded, so the screen says another approver must decide
		// instead of GLOBAL-0002's "Correct the field format".
		msg := "maker-checker violation: you cannot approve or reject a document you submitted"
		if !selfDecision {
			msg = "maker-checker violation: you cannot approve or reject a document you changed or sent for approval"
		}
		// 92.4: no setting lets the asker decide these, so they get their own
		// code - APPROV-0840's "change the setting" hint cannot help.
		if secondAdminDoctypes[doctype] {
			return &ValidationError{Code: "APPROV-0841", Message: msg + " - this one always needs a second admin"}
		}
		if isDualControlDoctype(doctype) {
			return &ValidationError{Code: "APPROV-0841", Message: msg + " - this one always needs a second person"}
		}
		return &ValidationError{Code: "APPROV-0840", Message: msg}
	}
	// 340.1: a batch never decides a document the approver raised, changed
	// or sent for approval, even where a setting lets them decide it alone.
	if batchOpts != nil {
		if !maker {
			if maker, err = madeApprovalRound(tx, schema, doctype, docID, actorUserID); err != nil {
				return err
			}
		}
		if maker {
			return errApprovalOwnInBatch
		}
	}
	if decision == ApprovalSentBack { // 340.15
		if err := sendBackRefusal(tx, schema, doctype, docID, batchOpts != nil); err != nil {
			return err
		}
	}
	ownReason := strings.TrimSpace(comment)
	if selfDecision {
		// Stage 92: kept visible as an exception, never a silent pass.
		comment = strings.TrimSpace("[decided by the submitter] " + comment)
	}

	// Stage 37.1.2: the BASE amount, so an approval slab written in the tenant's
	// own currency is never compared against a foreign-currency figure. Falls
	// back to the raw amount for documents saved before the currency stamp.
	amount := DocumentBaseAmount(data)
	// 47.12.5 (ask 185): an own decision above the amount the owner set needs
	// a written reason, so the monthly own-decisions report says why.
	if selfDecision {
		if limit := GetSettingFloat(tenantID, SettingSelfApprovalReasonAbove); limit > 0 && amount > limit && len([]rune(ownReason)) < ownDecisionReasonMin {
			return &ValidationError{Code: "APPROV-0842", Message: fmt.Sprintf("your own decision on a document above %.2f needs a written reason (at least %d characters)", limit, ownDecisionReasonMin)}
		}
	}
	requiredRole, err := requiredApproverRoleForDoc(tenantID, doctype, docID, data, amount) // Stage 148.39
	if err != nil {
		return err
	}
	if !HasFullAccess(actorRole) && actorRole != requiredRole && !mayAlsoDecide(tenantID, doctype, docID, data, createdBy, actorUserID, actorRole, requiredRole) {
		return fmt.Errorf("%w: this amount requires approval from role '%s'", ErrApprovalRoleMismatch, requiredRole)
	}
	if !HasFullAccess(actorRole) {
		if docLoc, ok := data["location"].(string); ok && docLoc != "" && docLoc != actorLocation {
			return fmt.Errorf("this document belongs to a different location")
		}
	}

	if batchOpts != nil {
		batchOpts.amount = amount
		if batchOpts.batchID != "" {
			comment = strings.TrimSpace(comment + " [batch " + batchOpts.batchID + "]")
		}
	}

	// 340.15: a document sent back returns to Draft; its history says "Sent back".
	newStatus := decision
	if decision == ApprovalSentBack {
		newStatus = "Draft"
	}
	data["status"] = newStatus
	marshaled, err := json.Marshal(data)
	if err != nil {
		return err
	}
	// 406.3: the decider is named in the record's audit row, not in
	// updated_by, which stays the maker the next round checks.
	if err := SetAuditActorTx(tx, actorUserID); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`
		UPDATE %s.documents SET data = $1, status = $2, updated_at = CURRENT_TIMESTAMP
		WHERE doctype = $3 AND id = $4`, schema), marshaled, newStatus, doctype, docID); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`
		INSERT INTO %s.approval_log (doctype, document_id, action, actor_user_id, actor_role, amount, comment)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, schema), doctype, docID, decision, actorUserID, actorRole, amount, comment); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	if selfDecision {
		LogAuditEvent(tenantID, actorUserID, "APPROVAL_SELF_DECISION", decision,
			fmt.Sprintf("%s %s %s by its own submitter (%s)", doctype, docID, strings.ToLower(decision), actorRole))
	}
	// 340.15: a send back decides nothing, so no decision hook runs.
	if decision == ApprovalSentBack {
		afterSendBack(tenantID, doctype, docID)
		return nil
	}

	// Stage 26.4.6: snapshot the just-approved ProductContent so a later bad
	// edit can be rolled back to this known-good copy. Best-effort and
	// outside the transaction above (the approval itself must never fail
	// because a snapshot write failed) - same "skip rather than fail the
	// whole operation" precedent ListWorkbench already sets.
	if doctype == "ProductContent" && decision == "Approved" {
		snapshotProductContentVersion(tenantID, docID, data, actorUserID)
	}

	// Stage 26.4.10: a QC-approved supplier submission becomes ProductContent
	// - as a Draft, so it still has to clear ProductContent's own approval
	// gate before anything a supplier wrote can reach a live channel.
	// Stage 89.8: a second admin approved an item treatment correction.
	if doctype == TreatmentCorrectionDoctype && decision == "Approved" {
		applyApprovedTreatmentCorrection(tenantID, docID, actorUserID)
	}
	// Stage 75.2: registered hooks (approval_hooks.go) - e-invoice cancel and
	// manual import, and any later engine that acts on a decision.
	runApprovalDecisionHooks(tenantID, doctype, docID, decision, actorUserID)
	if doctype == "SupplierSubmission" && decision == "Approved" {
		ApplyApprovedSupplierSubmission(tenantID, docID, data, actorUserID)
	}

	// Stage 26.6.4: an Approved JournalVoucher posts through PostDoubleEntry
	// here rather than waiting for a separate explicit "post" action - the
	// approval decision itself is the authorization to post.
	if doctype == "JournalVoucher" && decision == "Approved" {
		postApprovedJournalVoucher(tenantID, docID)
	}

	// Stage 37.2.2: an Approved IntercompanyTransaction posts its two
	// mirrored entity legs here, the same "the approval decision itself is
	// the authorization to post" reasoning JournalVoucher's own hook above
	// uses.
	if doctype == "IntercompanyTransaction" && decision == "Approved" {
		postApprovedIntercompanyTransaction(tenantID, docID)
	}

	// Stage 37.6.2: an Approved PrepaidExpenseSchedule books its upfront
	// cash outlay here and starts its monthly recognition clock - the same
	// "the approval decision itself is the authorization to post" reasoning
	// JournalVoucher's own hook above uses.
	if doctype == "PrepaidExpenseSchedule" && decision == "Approved" {
		postApprovedPrepaidExpenseSchedule(tenantID, docID)
	}

	// Stage 37.6.4: an Approved PriceListVersion supersedes any other
	// open-ended Active version of the same price list - the versioning
	// behaviour itself.
	if doctype == "PriceListVersion" && decision == "Approved" {
		postApprovedPriceListVersion(tenantID, docID)
	}

	// 47.13.6 (ask 185): an approved declaration pack adds the pack's
	// attributes the client does not have yet.
	if doctype == DeclarationPackDoctype && decision == "Approved" {
		ensureDeclarationPackAttributes(tenantID, docID, data)
	}

	// Stage 26.7.5: an Approved LoyaltyRedemptionRequest (a staff-restricted
	// large burn that VerifyAndRedeemLoyaltyOTP routed here instead of
	// redeeming immediately) actually burns the points here.
	if doctype == "LoyaltyRedemptionRequest" && decision == "Approved" {
		executeApprovedLoyaltyRedemption(tenantID, docID, data)
	}

	// Stage 73.2.11: an approved manual points adjustment posts.
	if doctype == "LoyaltyPointAdjustment" && decision == "Approved" {
		postApprovedLoyaltyAdjustment(tenantID, docID)
	}

	// Stage 146.2.6: an approved points transfer moves the points.
	if doctype == "LoyaltyPointTransfer" && decision == "Approved" {
		postApprovedLoyaltyPointsTransfer(tenantID, docID)
	}

	// Stage 73.2.7: a till close whose count was off by more than the
	// tolerance - approved closes it, rejected reopens it for a recount.
	if doctype == "POSSession" {
		finishPOSSessionApproval(tenantID, docID, decision)
	}

	// Stage 42.3.5: an Approved HoldReleaseRequest is the only path that may
	// ever move a Hold from Active to Released - see ReleaseHold's own doc
	// comment (engines/wms_holds.go). Best-effort/logged rather than failing
	// the approval decision itself: the maker-checker decision has already
	// committed above, and a hold left stuck Active after its release was
	// approved is a visible, correctable data state, not a silent one.
	if doctype == "TransferOrder" && decision == "Approved" {
		SyncTransferReservation(tenantID, docID) // 146.1.7 (setting off = no-op)
	}

	if doctype == "HoldReleaseRequest" && decision == "Approved" {
		if holdID, ok := data["hold_id"].(string); ok && holdID != "" {
			if errRelease := ReleaseHold(tenantID, holdID); errRelease != nil {
				LogSystemError(tenantID, "", "ERROR", "DecideApproval",
					fmt.Sprintf("HoldReleaseRequest %s approved but ReleaseHold(%s) failed: %v", docID, holdID, errRelease), "")
			}
		}
	}

	// Stage 73.1.10 (D09): an Approved PeriodReopenRequest reopens its period
	// and starts a new close round. Logged rather than failing the committed
	// decision; the period's close board offers the retry.
	// Stage 88.5.4: an approved stock adjustment moves the stock and books it
	// here. A refusal (the stock is no longer there) stays on the adjustment,
	// which remains Approved for Inventory ▸ Stock Adjustment's Post again.
	if doctype == InventoryAdjustmentDoctype && decision == "Approved" {
		if errPost := PostInventoryAdjustment(tenantID, docID, actorUserID); errPost != nil {
			LogSystemError(tenantID, "", "ERROR", "DecideApproval", fmt.Sprintf("InventoryAdjustment %s approved but not posted: %v", docID, errPost), "")
		}
	}

	if doctype == "PeriodReopenRequest" && decision == "Approved" {
		if errReopen := ApplyApprovedPeriodReopen(tenantID, docID, actorUserID); errReopen != nil {
			LogSystemError(tenantID, "", "ERROR", "DecideApproval",
				fmt.Sprintf("PeriodReopenRequest %s approved but the reopen failed: %v", docID, errReopen), "")
		}
	}

	return nil
}

// ApprovalLogEntry is one row of a document's approval history - submitted/
// approved/rejected/modified, with whatever comment the actor gave (a
// rejection's comment is mandatory, APPROV-0159).
type ApprovalLogEntry struct {
	Action    string `json:"action"`
	ActorUser string `json:"actor_user_id"`
	ActorRole string `json:"actor_role"`
	Comment   string `json:"comment"`
	CreatedAt string `json:"created_at"`
}

// ListApprovalLog (Stage 26.4.5) surfaces one document's approval_log
// history - in particular, a rejection's mandatory comment, which until now
// was only ever visible by querying the table directly. No new storage:
// approval_log already captures this on every Submit/Approve/Reject/Modified
// action (Stage 13.8).
func ListApprovalLog(tenantID, doctype, docID string) ([]ApprovalLogEntry, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT action, actor_user_id, actor_role, COALESCE(comment, ''), created_at::text
		FROM %s.approval_log WHERE doctype = $1 AND document_id = $2 ORDER BY created_at ASC`, schema), doctype, docID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ApprovalLogEntry{}
	for rows.Next() {
		var e ApprovalLogEntry
		if err := rows.Scan(&e.Action, &e.ActorUser, &e.ActorRole, &e.Comment, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// BulkDecideApproval (Stage 26.4.6) applies one approve/reject decision to a
// bounded selection of Pending Approval documents. Each DecideApproval call
// is already its own atomic, row-locked transaction, so this is a tolerant
// loop rather than one all-or-nothing transaction: one document failing a
// check (e.g. a maker-checker violation) shouldn't block the other selected
// documents from being decided, mirroring BulkUpdateDocuments' own
// partial-failure reporting shape (PIM-0235) rather than introducing a
// second one.
func BulkDecideApproval(tenantID, doctype string, docIDs []string, actorUserID, actorRole, actorLocation, decision, comment string) (succeeded []string, failed map[string]string, err error) {
	if decision == ApprovalSentBack { // 340.15: each one needs its own note
		return nil, nil, &ValidationError{Code: "APPROV-0843", Message: "send back is one document at a time - open it and send it back"}
	}
	if len(docIDs) == 0 {
		return nil, nil, fmt.Errorf("select at least one document")
	}
	maxBulkDocs := maxPIMBulkEditDocumentsFor(tenantID)
	if len(docIDs) > maxBulkDocs {
		return nil, nil, fmt.Errorf("bulk approval supports at most %d documents at a time", maxBulkDocs)
	}
	succeeded = []string{}
	failed = map[string]string{}
	for _, docID := range docIDs {
		if decErr := DecideApproval(tenantID, doctype, docID, actorUserID, actorRole, actorLocation, decision, comment); decErr != nil {
			failed[docID] = decErr.Error()
		} else {
			succeeded = append(succeeded, docID)
		}
	}
	return succeeded, failed, nil
}

// ResetToPendingOnEdit implements "re-approval-on-edit": editing a document
// that was already Approved sends it back through the approval flow rather
// than letting the edit silently stand approved. Callers should only invoke
// this when the document's status *before* the edit was "Approved" - it
// re-derives the amount from the freshly-saved data so a routing-relevant
// change (e.g. total_amount) re-evaluates against the right slab next time.
func ResetToPendingOnEdit(tenantID, doctype, docID, editorUserID, editorRole string, data map[string]interface{}) error {
	// Stage 37.1.2: the BASE amount, so an approval slab written in the tenant's
	// own currency is never compared against a foreign-currency figure. Falls
	// back to the raw amount for documents saved before the currency stamp.
	amount := DocumentBaseAmount(data)
	delete(data, "escalated_to_role") // Stage 148.39
	if err := setDocumentStatusBy(tenantID, editorUserID, doctype, docID, "Pending Approval", data); err != nil {
		return err
	}
	return logApprovalAction(tenantID, doctype, docID, "Modified", editorUserID, editorRole, amount, "Reset to Pending Approval after edit")
}

const pendingApprovalsCap = 500

// ListPendingApprovals returns every Pending Approval document across all
// approval-gated doctypes, scoped the same way the generic doc list is:
// HR/Admin sees everything, everyone else only their own location's queue.
func ListPendingApprovals(tenantID, role, location string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}

	// 340.1/340.2: each row's version (for the batch's recheck) and its wait.
	query := fmt.Sprintf(`
		SELECT id, doctype, data, updated_at::text, EXTRACT(EPOCH FROM (NOW() - updated_at))::bigint / 3600, %[2]s FROM %[1]s.documents d
		WHERE status = 'Pending Approval'`, schema, approvalSentByPersonExpr(schema)) // 340.15: send_back_ok
	var args []interface{}
	if !HasFullAccess(role) {
		query += " AND (COALESCE(data->>'location', data->>'location_code') = $1 OR COALESCE(data->>'location', data->>'location_code') IS NULL)"
		args = append(args, location)
	}
	// 134.6 (47.10.1): the newest pendingApprovalsCap - a queue longer than
	// that is worked from the top, not loaded whole.
	query += fmt.Sprintf(" ORDER BY updated_at DESC LIMIT %d", pendingApprovalsCap)

	rows, err := db.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	soonHours, overdueHours := approvalDueHours(tenantID)
	var results []map[string]interface{}
	for rows.Next() {
		var id, doctype, dataStr, version string
		var waited int64
		var sendBackOK bool
		if err := rows.Scan(&id, &doctype, &dataStr, &version, &waited, &sendBackOK); err != nil {
			return nil, err
		}
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
			// 24.18: a nil map from a failed unmarshal would otherwise panic
			// on the assignment just below ("assignment to entry in nil
			// map") - log and skip this row rather than crashing the whole
			// approvals inbox for every other pending document.
			LogSystemError(tenantID, "", "ERROR", "ListPendingApprovals", fmt.Sprintf("corrupt data for %s %s: %v", doctype, id, err), "")
			continue
		}
		data["id"] = id
		data["doctype"] = doctype
		meta := approvalRowMeta(doctype, version, waited, soonHours, overdueHours)
		meta["send_back_ok"] = sendBackOK
		data["_approval"] = meta
		results = append(results, data)
	}
	return results, rows.Err()
}

// extractAmount pulls a routing amount out of a document's data, checking
// the field names actually used by seeded doctypes (total_amount today;
// extend this list as more doctypes are approval-gated). "discount_amount"
// is POSCart-specific (Stage 20.10): its approval_rules row routes on
// discount percentage, not the cart's rupee total, so handleCheckout stores
// the discount percentage under this key rather than "amount"/"total_amount"
// to avoid colliding with those keys' rupee-amount meaning on other doctypes.
// "variance_qty" is CycleCountLine-specific (Stage 20.22): routes on the
// absolute quantity variance, not a rupee amount. "invoice_amount" is
// VendorInvoice-specific (24.11's override-approval routing) - without it,
// every VendorInvoice decision would route/log as amount 0 regardless of
// the real invoice_amount, which happens to still pick the right role
// today only because this stage seeded a single flat 0..NULL rule for the
// doctype - a tiered slab would route every override to the lowest tier.
// "points_value" is LoyaltyRedemptionRequest-specific (Stage 26.7.5): routes
// on the redemption's rupee value (points * redemptionValuePerPoint), not a
// generic "amount"/"total_amount", to avoid colliding with those keys'
// meaning on other doctypes the same way "discount_amount"/"variance_qty"
// already don't.
func extractAmount(data map[string]interface{}) float64 {
	for _, key := range []string{"total_amount", "amount", "discount_amount", "variance_qty", "invoice_amount", "points_value"} {
		if v, ok := data[key]; ok {
			switch n := v.(type) {
			case float64:
				return n
			case int:
				return float64(n)
			}
		}
	}
	return 0
}
