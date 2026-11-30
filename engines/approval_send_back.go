package engines

import (
	"database/sql"
	"fmt"
)

// Item 340.15 (ask 340): an approver can send a document back to the person
// who sent it, with a note, instead of rejecting it. The document returns to
// Draft, the maker corrects it and sends it again, and that starts a new
// approval round.
//
// Send back undoes a person's submit: only a round that began when a real
// user sent the document from Draft (SubmitForApproval's "Submitted" row)
// can return to Draft. One the system raised (an accounting exception, a
// scheduled job's run), one a screen put straight into Pending Approval (a
// till close, a merge request) and one edited after approval have no Draft
// to return to, so they are approved or rejected. It is never part of a
// batch: each one needs its own note.

// ApprovalSentBack is the decision, and the approval history's action, for a
// document returned to its maker.
const ApprovalSentBack = "Sent back"

// approvalSentByPersonExpr is a SQL expression, on documents aliased d, that
// is true when the current round began with a real user's submit: the last
// approval row for the document is "Submitted", by a user who exists and is
// neither the system user nor a job.
func approvalSentByPersonExpr(schema string) string {
	return fmt.Sprintf(`COALESCE((SELECT l.action = 'Submitted' AND l.actor_user_id NOT IN ('', 'system')
			AND l.actor_user_id NOT LIKE 'system:%%'
			AND EXISTS (SELECT 1 FROM %[1]s.users u WHERE u.id = l.actor_user_id)
		FROM %[1]s.approval_log l
		WHERE l.doctype = d.doctype AND l.document_id = d.id
		  AND l.action IN ('Submitted', 'Modified', 'Approved', 'Rejected', '%[2]s')
		ORDER BY l.id DESC LIMIT 1), false)`, schema, ApprovalSentBack)
}

// approvalSentByPerson reports whether a person sent this document.
func approvalSentByPerson(q interface {
	QueryRow(string, ...interface{}) *sql.Row
}, schema, doctype, docID string) (bool, error) {
	var ok sql.NullBool
	err := q.QueryRow(fmt.Sprintf(`SELECT %s FROM %s.documents d WHERE d.doctype = $1 AND d.id = $2`,
		approvalSentByPersonExpr(schema), schema), doctype, docID).Scan(&ok)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return ok.Valid && ok.Bool, err
}

// sendBackRefusal is APPROV-0843 when this document cannot be sent back.
func sendBackRefusal(q interface {
	QueryRow(string, ...interface{}) *sql.Row
}, schema, doctype, docID string, inBatch bool) error {
	if inBatch {
		return &ValidationError{Code: "APPROV-0843", Message: "send back is one document at a time - open it and send it back"}
	}
	person, err := approvalSentByPerson(q, schema, doctype, docID)
	if err != nil {
		return err
	}
	if !person {
		return &ValidationError{Code: "APPROV-0843", Message: "only a document a person sent from Draft can be sent back - approve or reject this one"}
	}
	return nil
}

// afterSendBack undoes what sending the document held. A payment run's
// bills are freed, as on a rejection, and held again when it is sent again.
// No approval hook runs: a send back decides nothing.
func afterSendBack(tenantID, doctype, docID string) {
	if doctype == paymentRunDoctype {
		releasePaymentRun(tenantID, docID)
	}
}
