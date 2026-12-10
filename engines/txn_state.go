package engines

import (
	"fmt"
	"strings"
	"time"
	"wholeops_erp/db"
)

// 370.9 - one set of transaction states, and one place to resolve exceptions.
//
// Every module keeps its own status words (Draft, Pending Approval, Paid,
// Received, DeadLettered, REJECTED, UNKNOWN ...). A person deciding what needs
// them wants one question answered the same way everywhere: did it happen?
// These five answers are that. TxnStateOf maps a module's word onto them; the
// module's word stays on its own screen, and "My work" shows the shared state
// beside it (public/view-inbox.js colours the five).
const (
	TxnSaved          = "Saved"           // kept, not sent anywhere yet
	TxnPending        = "Pending"         // sent on: waiting for a person, a provider or the next step
	TxnPosted         = "Posted"          // its effect is recorded (stock, money or ledger)
	TxnFailed         = "Failed"          // refused or stopped part-way; nothing more happens until someone acts
	TxnOutcomeUnknown = "Outcome unknown" // started and no answer came back: check before trying again
)

// txnStateWords is every status word the modules use, normalised (lower case,
// one space). A word not listed (Cancelled, Void, Inactive ...) has no shared
// state: those are ends, not transactions in flight, and showing them as
// Posted or Failed would say something untrue.
var txnStateWords = map[string]string{
	"draft": TxnSaved, "saved": TxnSaved, "open": TxnSaved, "new": TxnSaved, "ready": TxnSaved,
	"not started": TxnSaved, "planned": TxnSaved, "unsubmitted": TxnSaved,

	"pending": TxnPending, "pending approval": TxnPending, "awaiting approval": TxnPending,
	"submitted": TxnPending, "queued": TxnPending, "submitting": TxnPending, "leased": TxnPending,
	"in progress": TxnPending, "inprogress": TxnPending, "processing": TxnPending,
	"partly received": TxnPending, "partially received": TxnPending, "partly returned": TxnPending,
	"in transit": TxnPending, "sent": TxnPending, "on hold": TxnPending, "held": TxnPending,

	"posted": TxnPosted, "completed": TxnPosted, "complete": TxnPosted, "paid": TxnPosted,
	"received": TxnPosted, "closed": TxnPosted, "delivered": TxnPosted, "settled": TxnPosted,
	"approved": TxnPosted, "succeeded": TxnPosted, "generated": TxnPosted, "reconciled": TxnPosted,
	"dispatched": TxnPosted, "shipped": TxnPosted, "fulfilled": TxnPosted, "invoiced": TxnPosted,
	"processed": TxnPosted, "registered": TxnPosted, "dispatched (events)": TxnPosted,

	"failed": TxnFailed, "rejected": TxnFailed, "error": TxnFailed, "deadlettered": TxnFailed,
	"dead lettered": TxnFailed, "quarantined": TxnFailed, "refused": TxnFailed, "manual review": TxnFailed,

	"unknown": TxnOutcomeUnknown, "cancel unknown": TxnOutcomeUnknown, "outcome unknown": TxnOutcomeUnknown,
	"reconcile": TxnOutcomeUnknown, "timed out": TxnOutcomeUnknown, "timeout": TxnOutcomeUnknown,
}

// TxnStateOf is the shared state for a module's status word ("" when the
// word has none).
func TxnStateOf(status string) string {
	w := strings.ToLower(strings.TrimSpace(status))
	w = strings.NewReplacer("_", " ", "-", " ").Replace(w)
	w = strings.Join(strings.Fields(w), " ")
	return txnStateWords[w]
}

// TxnStates is the five, in the order a list is read: what needs someone
// first.
func TxnStates() []string {
	return []string{TxnOutcomeUnknown, TxnFailed, TxnPending, TxnSaved, TxnPosted}
}

// exceptionRowStates gives the exception list's count rows
// (TransactionExceptionItems) their shared state, by title. Rows that are a
// follow-up on something already done (an e-way bill about to expire, goods
// out past their date) carry none.
var exceptionRowStates = map[string]string{
	"E-invoices needing attention":      TxnFailed,
	"E-invoices stuck in the queue":     TxnPending,
	"E-way bills failed or unconfirmed": TxnFailed,
	"E-way bills not made":              TxnSaved,
	"Reconciliation checks not tied":    TxnFailed,
}

func exceptionRowState(title string) string {
	if i := strings.LastIndex(title, ": "); i > 0 {
		title = title[:i]
	}
	return exceptionRowStates[title]
}

// commandLapseGrace is how long after its lease a command with no outcome is
// left alone before it is listed: the next retry from the till or the offline
// queue usually finishes it within a minute or two.
const commandLapseGrace = 10 * time.Minute

// recoveryRowCap bounds the per-record rows one source adds; past it one
// summary row says how many more there are.
const recoveryRowCap = 25

// commandViews says where each command's record is opened, by the longest
// leading part of its name that is listed ("procurement.grn" before
// "procurement"). A command not listed opens the audit log, which has every
// command by its reference. 370.9 (ask 449): each keyed command interrupted
// in turn showed GRN posting, PO send, e-way bills, reprints, job work and AI
// photos opening the audit log; they open their own screens now.
var commandViews = map[string]string{
	"pos": "sales-history", "returns": "returns", "inventory": "inventory", "finance": "finance",
	"approval": "approvals", "einvoice": "einvoice", "hr": "hr", "loyalty": "loyalty", "crm": "crm",
	"manufacturing": "manufacturing", "pim": "pim", "oms": "oms", "wms": "warehouse-cockpit",
	"procurement.grn": "grn", "procurement.purchase_order": "purchase-orders", "gst.ewaybill": "einvoice",
	"print.reprint": "reprint", "manufacturing.subcontract": "manufacturing:subcontracting", "pim.ai_photos": "pim:ai-photos",
	"procurement.purchase_job": "purchase-jobs", // 474.8
	"pos.cash":                 "pos",           // 495.25: cash in/out is made on the till
}

func commandView(command string) string {
	name := command
	if i := strings.IndexByte(name, ':'); i > 0 {
		name = name[:i]
	}
	for {
		if v, ok := commandViews[name]; ok {
			return v
		}
		i := strings.LastIndexByte(name, '.')
		if i <= 0 {
			return "audit-logs"
		}
		name = name[:i]
	}
}

// commandLabels are the names a person knows the commands by. A command not
// listed shows its own name.
var commandLabels = map[string]string{
	"pos.checkout": "Till sale", "returns.create": "Return", "pos.advance.take": "Advance",
	"pos.gift_card.issue": "Gift card", "inventory.adjustment.create": "Stock adjustment",
	"inventory.adjustment.post": "Stock adjustment", "inventory.challan.create": "Challan",
	"inventory.challan.dispatch": "Challan dispatch", "inventory.challan.return": "Challan return",
	"inventory.challan.cancel": "Challan cancel", "inventory.material.request": "Material request",
	"inventory.material.issue": "Material issue", "inventory.material.return": "Material return",
	"finance.journal_voucher.create": "Journal voucher", "finance.payment_proposal.execute": "Payment run",
	"approval.decide.batch": "Approval batch", "einvoice.document.action": "E-invoice",
	"hr.payroll.run": "Payroll run", "hr.loan.disburse": "Loan payout", "loyalty.points.redeem": "Points redeem",
	"crm.voucher.redeem": "Voucher redeem", "manufacturing.subcontract.send": "Job work send",
	"custom_orders.create": "Custom order", "pos.bill.correct": "Edit payment",
	"procurement.purchase_job.transfer": "Purchase to Store transfer", // 474.8
	// 370.9 (ask 449): the keyed commands that showed their raw name.
	"gst.ewaybill.action": "E-way bill", "print.reprint.request": "Reprint request", "pim.ai_photos.run": "AI photos run",
	"procurement.grn.pay": "Goods receipt payment", "procurement.grn.post_all": "Goods receipt posting",
	"procurement.grn.post_child": "Goods receipt posting", "procurement.purchase_order.send": "Purchase order send",
	"manufacturing.subcontract.charge": "Job work charge", "manufacturing.subcontract.receive": "Job work receipt",
	"manufacturing.subcontract.receive_lines": "Job work receipt",
	"manufacturing.operation.confirm":         "Operation confirmation", // 483.7
	"pos.cash.movement":                       "Cash in/out",            // 495.25
}

func commandLabel(command string) string {
	if l, ok := commandLabels[command]; ok {
		return l
	}
	return command
}

// claimStarter splits a claim's stored key ("<command>:<user>:<key>", see
// ClaimCommand's callers) into the user who started it and the key they sent.
func claimStarter(command, stored string) (user, key string) {
	rest := strings.TrimPrefix(stored, command+":")
	if i := strings.Index(rest, ":"); i > 0 {
		return rest[:i], rest[i+1:]
	}
	return "", rest
}

// RecoveryExceptionItems are the inbox's interrupted transactions (370.9):
// commands that started and never answered (outcome unknown), commands that
// failed and were not done since, bill cancels that stopped part-way (370.1),
// and background jobs and events that ran out of retries. Each row names the
// original reference, so the person resumes from it rather than starting
// again. A store-bound viewer sees only rows from stores they may work at; a
// row with no store reaches a viewer with every store and the person who
// started it (viewerID).
func RecoveryExceptionItems(tenantID, viewerID string, access StoreAccess) ([]TaskInboxItem, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var items []TaskInboxItem
	allows := func(store, starter string) bool {
		if store == "" {
			return access.All || (starter != "" && starter == viewerID)
		}
		return access.Allows(store)
	}

	// 1. Bill cancels stopped part-way: the cancel's return is open and the
	// bill is not marked cancelled. Cancel on the bill again finishes it from
	// that return (370.1).
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT r.data->>'original_order_id', r.id, COALESCE(b.data->>'location', ''),
		       r.updated_at AT TIME ZONE current_setting('TimeZone'), r.data->>'idempotency_key'
		  FROM %[1]s.documents r
		  JOIN %[1]s.documents b ON b.doctype = 'POSCart' AND b.id = r.data->>'original_order_id' AND b.deleted_at IS NULL
		 WHERE r.doctype = 'ReturnRequest' AND r.deleted_at IS NULL
		   AND COALESCE(r.data->>'idempotency_key', '') LIKE '%%:bill-cancel:%%'
		   AND COALESCE(r.data->>'status', r.status, '') <> 'Rejected'
		   AND COALESCE(b.data->>'bill_cancelled', 'false') <> 'true'
		 ORDER BY r.updated_at LIMIT 500`, schema))
	if err != nil {
		return nil, err
	}
	stopped := 0
	for rows.Next() {
		var bill, ret, store, key string
		var at time.Time
		if err := rows.Scan(&bill, &ret, &store, &at, &key); err != nil {
			rows.Close()
			return nil, err
		}
		if !isBillCancelKey(key, bill) || !allows(store, "") {
			continue
		}
		stopped++
		if stopped > recoveryRowCap {
			continue
		}
		items = append(items, TaskInboxItem{Source: "Exceptions", State: TxnFailed, Title: "Bill cancel stopped: " + bill,
			Reason:  "Return " + ret + " is open. Cancel the bill again; it finishes from that return.",
			DocType: "POSCart", DocID: bill, View: "sales-history", WaitingSince: at, Overdue: true, Count: 1})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if stopped > recoveryRowCap {
		items = append(items, TaskInboxItem{Source: "Exceptions", State: TxnFailed,
			Title:  fmt.Sprintf("Bill cancels stopped: %d more", stopped-recoveryRowCap),
			Reason: "Cancel each bill again from Bill history.", View: "sales-history", Overdue: true, Count: stopped - recoveryRowCap,
			WaitingSince: time.Now()})
	}

	// 2. Commands with no outcome: claimed, and the lease ran out with no
	// Completed or Failed. The work may or may not have happened: a checkout's
	// retry takes the claim over and finishes it once, while a command that
	// records its key after commit answers "in progress" until checked.
	// 3. Commands that failed and were not done since under the same record.
	// The table's clocks are session-local CURRENT_TIMESTAMP values, so the
	// windows are computed in SQL on the same clock, never from Go's.
	for _, src := range []struct {
		state, where, reason string
	}{
		{TxnOutcomeUnknown, `c.status = 'InProgress' AND c.lease_expires_at < CURRENT_TIMESTAMP - $1::interval`,
			"Started and no answer came back. Open it and check whether it happened before trying again."},
		{TxnFailed, `c.status = 'Failed' AND c.completed_at >= CURRENT_TIMESTAMP - interval '72 hours' AND $1::interval IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM %[1]s.command_idempotency d WHERE d.status = 'Completed' AND d.command = c.command
			                 AND COALESCE(d.document_id, '') <> '' AND d.document_id = c.document_id)`,
			"Stopped with an error and not done since. Open it, fix the cause and retry with the same reference."},
	} {
		if err := addCommandRows(&items, schema, src.state, src.where, src.reason, allows); err != nil {
			return nil, err
		}
	}

	// 4. Background jobs (webhook deliveries, exports, provider calls) and
	// events that ran out of retries. Counted, not listed: the jobs log has
	// each one with Retry.
	var n int
	var oldest time.Time
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*), COALESCE(MIN(updated_at), NOW()) FROM %s.async_jobs
		WHERE status IN ('DeadLettered', 'Quarantined')`, schema)).Scan(&n, &oldest); err == nil && n > 0 && access.All {
		items = append(items, TaskInboxItem{Source: "Exceptions", State: TxnFailed, Title: fmt.Sprintf("Background jobs out of retries: %d", n),
			Reason: "Deliveries, exports or provider calls that gave up. Retry each from the jobs log.", View: "audit-logs:jobs",
			Count: n, WaitingSince: oldest, Overdue: true})
	}
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*), COALESCE(MIN(created_at), NOW()) FROM %s.integration_event_outbox
		WHERE status = 'Failed'`, schema)).Scan(&n, &oldest); err == nil && n > 0 && access.All {
		items = append(items, TaskInboxItem{Source: "Exceptions", State: TxnFailed, Title: fmt.Sprintf("Events not sent: %d", n),
			Reason: "Sale, receipt or order events that could not be queued for partners. See the integration log.", View: "audit-logs:integration",
			Count: n, WaitingSince: oldest, Overdue: true})
	}
	return items, nil
}

// addCommandRows lists command claims matching where, one row per record up
// to recoveryRowCap and then one row for the rest. A claim's store is the
// store on the record it names (a till bill's location). A claim with no
// outcome names no record yet, so it goes to a viewer with every store and to
// the person who started it.
func addCommandRows(items *[]TaskInboxItem, schema, state, where, reason string, allows func(store, starter string) bool) error {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT c.command, c.idempotency_key, COALESCE(c.document_id, ''), COALESCE(c.response->>'error', ''),
		       COALESCE(c.completed_at, c.lease_expires_at, c.claimed_at) AT TIME ZONE current_setting('TimeZone'),
		       COALESCE((SELECT COALESCE(d.data->>'location', d.data->>'store', '') FROM %[1]s.documents d
		                  WHERE d.id = c.document_id AND d.deleted_at IS NULL LIMIT 1), '')
		  FROM %[1]s.command_idempotency c
		 WHERE `+where+`
		 ORDER BY 5 LIMIT 500`, schema), fmt.Sprintf("%d seconds", int(commandLapseGrace.Seconds())))
	if err != nil {
		return err
	}
	defer rows.Close()
	shown, more := 0, 0
	var moreSince time.Time
	for rows.Next() {
		var command, key, docID, errText, store string
		var at time.Time
		if err := rows.Scan(&command, &key, &docID, &errText, &at, &store); err != nil {
			return err
		}
		starter, sent := claimStarter(command, key)
		if !allows(store, starter) {
			continue
		}
		if shown >= recoveryRowCap {
			if more == 0 {
				moreSince = at
			}
			more++
			continue
		}
		shown++
		ref := docID
		if ref == "" {
			ref = sent
		}
		why := reason
		if errText != "" {
			why = strings.TrimSuffix(errText, ".") + ". " + reason
		}
		*items = append(*items, TaskInboxItem{Source: "Exceptions", State: state, Title: commandLabel(command) + ": " + ref, Reason: why,
			DocID: ref, View: commandView(command), WaitingSince: at, Overdue: true, Count: 1})
	}
	if more > 0 {
		*items = append(*items, TaskInboxItem{Source: "Exceptions", State: state, Title: fmt.Sprintf("%s: %d more", state, more),
			Reason: reason, View: "audit-logs", WaitingSince: moreSince, Overdue: true, Count: more})
	}
	return rows.Err()
}
