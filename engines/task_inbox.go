package engines

import (
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"
)

// Stage 73.3.3 - one task inbox.
//
// Pending approvals (approval.go), the OMS exception queues
// (oms_exception_queues.go) and PIM "My work" (pim_tasks.go) were three
// places to look. This is a read-only aggregation of those three sources -
// no new state, no new action: every row links back to the screen where the
// existing engine acts on it, so maker-checker, location scope and the PIM
// state machine stay exactly where they are.
//
// What makes a row the viewer's:
//   - an approval whose amount slab names the viewer's role (or any, for a
//     Super Admin), in their location, that they did not submit themselves;
//   - an OMS queue with work in it, for a role that may read sales orders;
//   - an open PIM task assigned to the viewer, or to their role and nobody yet.

// TaskInboxItem is one row of the inbox.
type TaskInboxItem struct {
	Source       string    `json:"source"` // Approval, Order desk, Catalog
	Title        string    `json:"title"`
	Reason       string    `json:"reason"`
	DocType      string    `json:"doctype,omitempty"`
	DocID        string    `json:"doc_id,omitempty"`
	View         string    `json:"view"`
	Queue        string    `json:"queue,omitempty"`
	DueDate      string    `json:"due_date,omitempty"`
	WaitingSince time.Time `json:"waiting_since"`
	Overdue      bool      `json:"overdue"`
	Count        int       `json:"count,omitempty"`
	Priority     string    `json:"priority,omitempty"`
	// State is the shared transaction state (370.9, txn_state.go): Saved,
	// Pending, Posted, Failed or Outcome unknown. Empty on rows that are a
	// to-do rather than a transaction (an approval, a catalog task).
	State string `json:"state,omitempty"`
	// NextStep (370.6) is what to do on opening the row, in a few words. A
	// source may set its own (an order-desk queue's next action); every other
	// row gets one from inboxNextStep, so Home and My work never show a row
	// without one.
	NextStep string `json:"next_step,omitempty"`
}

// inboxNextStep (370.6) is the default next step for a row whose source set
// none: by transaction state first, then by what the row opens.
func inboxNextStep(it TaskInboxItem) string {
	switch it.State {
	case TxnOutcomeUnknown:
		return "Check it happened, then retry or close"
	case TxnFailed:
		return "Fix the cause and retry"
	}
	switch {
	case it.Source == "Approval":
		return "Approve or reject"
	case it.DocType == "ImportJob":
		return "Fix the rows and resume"
	case it.DocType == "PIMImportSchedule":
		return "Fix the schedule and run it again"
	case it.DocType == "PIMTask":
		return "Do the task and mark it done"
	case it.Source == "CRM":
		return "Follow up and close the task"
	case it.Source == "Data quality":
		return "Fix or merge the records"
	case strings.HasPrefix(it.View, "einvoice"):
		return "Resend, extend or record it"
	case it.View == "reports":
		return "Find the difference and correct it"
	case it.Source == "Order desk":
		return "Work the queue"
	}
	return "Open and resolve"
}

// TaskInboxScope says which sources the viewer may see; the HTTP layer fills
// it from the same RBAC and entitlement checks the source screens use.
type TaskInboxScope struct {
	UserID, Username, Role, Location string
	OMS, PIM, CRM                    bool
	// Exceptions (Stage 130.16, R-TX-16): the transaction exception worklist.
	Exceptions bool
	// DataQuality (170.41): the master-data problem queue.
	DataQuality bool
	// Recovery (370.9): interrupted transactions - stopped bill cancels,
	// commands with no outcome or a failure, jobs and events out of retries.
	// Rows are limited to the viewer's stores (UserStoreAccess).
	Recovery bool
	// Channels (404.1): channel parts whose latest sync run failed, for the
	// account's administrators.
	Channels bool
	// Today (496.7): the "needs me today" queues the role may read.
	Today TodayScope
}

// TaskInbox is the whole inbox plus per-source counts and any source that
// could not be read (shown, never silently dropped).
type TaskInbox struct {
	Items  []TaskInboxItem   `json:"items"`
	Counts map[string]int    `json:"counts"`
	Errors map[string]string `json:"errors"`
}

// ListTaskInbox assembles the viewer's inbox, overdue first, then oldest.
func ListTaskInbox(tenantID string, scope TaskInboxScope) (*TaskInbox, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	inbox := &TaskInbox{Items: []TaskInboxItem{}, Counts: map[string]int{}, Errors: map[string]string{}}

	// 1. Approvals routed to this role.
	if pending, err := ListPendingApprovals(tenantID, scope.Role, scope.Location); err != nil {
		inbox.Errors["approvals"] = err.Error()
	} else {
		batch, berr := loadInboxApprovalFacts(schema, scope.UserID, pending)
		if berr != nil {
			inbox.Errors["approvals"] = berr.Error()
			pending = nil
		}
		splitGuard := len(pending) > 0 && GetSettingBool(tenantID, SettingApprovalSplitGuard)
		var covers map[string]bool // 73.4.9: whom the viewer covers today, read once for the page
		for _, doc := range pending {
			doctype, _ := doc["doctype"].(string)
			id, _ := doc["id"].(string)
			f := batch.facts[inboxFactKey(doctype, id)]
			createdBy, waiting := f.createdBy, f.waiting
			if createdBy != "" && createdBy == scope.UserID && !SubmitterMayDecideOwn(tenantID, doctype, scope.Role) {
				continue // maker-checker: someone else decides this one
			}
			// Stage 49.3.5: nor one they changed or sent for approval.
			if scope.UserID != "" && f.made && !SubmitterMayDecideOwn(tenantID, doctype, scope.Role) {
				continue
			}
			amount := DocumentBaseAmount(doc)
			// Stage 49.3.5: routed at the split-adjusted amount, as submit and
			// decide are (requiredApproverRoleForDoc); the guard is read once for
			// the page, so with it Off this stays two queries however many items.
			approvedAt := amount
			if splitGuard {
				adjusted, err := splitAdjustedAmount(tenantID, doctype, id, amount)
				if err != nil {
					continue
				}
				approvedAt = adjusted
			}
			required := batch.requiredRole(tenantID, doctype, doc, approvedAt) // Stage 148.39; the slab was read once for the page
			if !HasFullAccess(scope.Role) && required != scope.Role {
				if covers == nil {
					covers = rolesCoveredToday(tenantID, scope.UserID)
				}
				if !mayAlsoDecideWith(tenantID, doctype, id, doc, createdBy, scope.UserID, scope.Role, required,
					&approvalCoverFacts{covers: covers, waitedHours: f.waitedHours, made: f.made}) {
					continue
				}
			}
			code := id
			for _, key := range []string{"code", "name", "po_number", "invoice_number"} {
				if v, _ := doc[key].(string); strings.TrimSpace(v) != "" {
					code = v
					break
				}
			}
			reason := fmt.Sprintf("Waiting for %s approval", required)
			if required == "" {
				reason = "Waiting for approval (no rule names a role, so an administrator decides)"
			}
			if amount > 0 {
				reason = fmt.Sprintf("%s - amount %.2f", reason, amount)
			}
			if createdBy != "" {
				reason += ", submitted by " + createdBy
			}
			inbox.Items = append(inbox.Items, TaskInboxItem{
				Source: "Approval", Title: doctype + " " + code, Reason: reason,
				DocType: doctype, DocID: id, View: "approvals", WaitingSince: waiting,
				Overdue: approvalRowOverdue(doc), // 496.7: past the escalation hours (2 days as shipped)
			})
			inbox.Counts["approvals"]++
		}
	}

	// 2. OMS exception queues with work in them.
	if scope.OMS {
		for _, def := range OMSExceptionQueueDefs {
			rows, capped, err := OMSExceptionQueueCapped(tenantID, def.ID)
			if err != nil {
				inbox.Errors["oms:"+def.ID] = err.Error()
				continue
			}
			if len(rows) == 0 {
				continue
			}
			oldest, _ := rows[0]["since"].(time.Time)
			first, _ := rows[0]["reason"].(string)
			next, _ := rows[0]["next_action"].(string)
			more := ""
			if capped {
				more = "+" // 267.3: the queue holds more than its cap
			}
			inbox.Items = append(inbox.Items, TaskInboxItem{
				Source: "Order desk", Title: fmt.Sprintf("%s: %d%s", def.Label, len(rows), more),
				Reason: "Oldest: " + first, NextStep: next, // 370.6: its own column now
				View: "oms", Queue: def.ID, WaitingSince: oldest, Count: len(rows),
				Overdue: time.Since(oldest) > 24*time.Hour,
			})
			inbox.Counts["oms"] += len(rows)
		}
	}

	// 3. PIM "My work": open tasks for this user, or for the role with no
	// named assignee yet.
	if scope.PIM {
		seen := map[string]bool{}
		add := func(filter PIMTaskFilter, unassignedOnly bool) {
			res, err := ListPIMTasks(tenantID, filter)
			if err != nil {
				inbox.Errors["pim"] = err.Error()
				return
			}
			for _, task := range res.Tasks {
				if seen[task.ID] || (unassignedOnly && (task.Assignee != "" || task.AssigneeRole != scope.Role)) {
					continue
				}
				seen[task.ID] = true
				title := task.Title
				if task.ItemCode != "" {
					title += " - " + task.ItemCode
				}
				reason := task.TaskType + " task, " + task.Status
				if task.Assignee == "" {
					reason += ", for anyone in " + task.AssigneeRole
				}
				inbox.Items = append(inbox.Items, TaskInboxItem{
					Source: "Catalog", Title: title, Reason: reason, DocType: "PIMTask", DocID: task.ID,
					View: "pim", DueDate: task.DueDate, WaitingSince: task.CreatedAt, Overdue: task.Overdue,
					Priority: task.Priority,
				})
				inbox.Counts["pim"]++
			}
		}
		// PIM stores an assignee as a username; fall back to the id, which
		// equals the username for every user created on screen.
		who := scope.Username
		if who == "" {
			who = scope.UserID
		}
		add(PIMTaskFilter{Assignee: who, OnlyOpen: true, Limit: 200}, false)
		add(PIMTaskFilter{OnlyOpen: true, Limit: 200}, true)
		inbox.addImportWork(schema, who, scope.UserID)
	}

	// 4. Stage 101.12 / 101.6.3: the CRM worklist - tasks for this user, or
	// for nobody yet at their store.
	if scope.CRM {
		who := firstNonEmpty(scope.Username, scope.UserID)
		if items, err := CRMTaskInboxItems(tenantID, who, scope.Location); err != nil {
			inbox.Errors["crm"] = err.Error()
		} else {
			inbox.Items = append(inbox.Items, items...)
			inbox.Counts["crm"] += len(items)
		}
	}

	// 5. Stage 130.16 (74.5.1, R-TX-16): tax failures, overdue balances,
	// stale provider jobs and reconciliation mismatches.
	if scope.Exceptions {
		if items, err := TransactionExceptionItems(tenantID); err != nil {
			inbox.Errors["exceptions"] = err.Error()
		} else {
			for i := range items {
				if items[i].State == "" {
					items[i].State = exceptionRowState(items[i].Title)
				}
			}
			inbox.Items = append(inbox.Items, items...)
			for _, it := range items {
				inbox.Counts["exceptions"] += it.Count
			}
		}
	}

	// 370.9: interrupted transactions, each with its original reference.
	if scope.Recovery {
		if access, err := UserStoreAccess(tenantID, scope.UserID); err != nil {
			inbox.Errors["recovery"] = err.Error()
		} else if items, err := RecoveryExceptionItems(tenantID, scope.UserID, access); err != nil {
			inbox.Errors["recovery"] = err.Error()
		} else {
			inbox.Items = append(inbox.Items, items...)
			for _, it := range items {
				inbox.Counts["exceptions"] += it.Count
			}
		}
	}

	if scope.DataQuality {
		if items, err := DataQualityInboxItems(tenantID); err != nil {
			inbox.Errors["data_quality"] = err.Error()
		} else {
			inbox.Items = append(inbox.Items, items...)
			for _, it := range items {
				inbox.Counts["data_quality"] += it.Count
			}
		}
	}

	// 404.1: a failed channel sync, one row per channel and part.
	if scope.Channels {
		if items, err := ChannelSyncFailureItems(tenantID); err != nil {
			inbox.Errors["channels"] = err.Error()
		} else {
			inbox.Items = append(inbox.Items, items...)
			inbox.Counts["channels"] += len(items)
		}
	}

	// 496.7: what needs the viewer today - one row per queue, their stores only.
	if scope.Today.any() {
		if access, err := UserStoreAccess(tenantID, scope.UserID); err != nil {
			inbox.Errors["today"] = err.Error()
		} else if items, errs, err := TodayInboxItems(tenantID, scope.Today, access); err != nil {
			inbox.Errors["today"] = err.Error()
		} else {
			for k, v := range errs {
				inbox.Errors[k] = v
			}
			inbox.Items = append(inbox.Items, items...)
			for _, it := range items {
				inbox.Counts["today"] += it.Count
			}
		}
	}

	for i := range inbox.Items {
		if inbox.Items[i].NextStep == "" {
			inbox.Items[i].NextStep = inboxNextStep(inbox.Items[i])
		}
	}
	sort.SliceStable(inbox.Items, func(i, j int) bool {
		a, b := inbox.Items[i], inbox.Items[j]
		if a.Overdue != b.Overdue {
			return a.Overdue
		}
		return a.WaitingSince.Before(b.WaitingSince)
	})
	return inbox, nil
}

// addImportWork (Stage 55.11) adds the viewer's own import follow-ups: a
// schedule they own whose last run failed, and an import they ran that
// still has failed rows to fix and resume.
func (inbox *TaskInbox) addImportWork(schema, username, userID string) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'name', id), COALESCE(data->>'last_run_status', ''), COALESCE(data->>'last_run_at', ''),
		       updated_at AT TIME ZONE current_setting('TimeZone')
		FROM %s.documents
		WHERE doctype = 'PIMImportSchedule' AND deleted_at IS NULL AND status = 'Active'
		  AND COALESCE(data->>'last_run_status', '') LIKE 'Failed%%'
		  AND (data->>'owner' = $1 OR (COALESCE(data->>'owner', '') = '' AND created_by = $2))`, schema), username, userID)
	if err == nil {
		for rows.Next() {
			var id, name, status, lastRun string
			var at time.Time
			if rows.Scan(&id, &name, &status, &lastRun, &at) != nil {
				continue
			}
			inbox.Items = append(inbox.Items, TaskInboxItem{
				Source: "Catalog", Title: "Import schedule " + name, Reason: "Last run " + status,
				DocType: "PIMImportSchedule", DocID: id, View: "pim", WaitingSince: at, Overdue: true,
			})
			inbox.Counts["pim"]++
		}
		if err := rows.Err(); err != nil {
			log.Printf("addImportWork: rows: %v", err)
		}
		rows.Close()
	}
	rows, err = db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'source_doctype', data->>'doctype_name', ''), jsonb_array_length(COALESCE(data->'open_failed_rows', '[]'::jsonb)),
		       created_at AT TIME ZONE current_setting('TimeZone')
		FROM %s.documents
		WHERE doctype = 'ImportJob' AND deleted_at IS NULL AND created_by = $1 AND data->>'resumable' = 'true'
		ORDER BY created_at DESC LIMIT 50`, schema), userID)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, doctype string
		var open int
		var at time.Time
		if rows.Scan(&id, &doctype, &open, &at) != nil {
			continue
		}
		inbox.Items = append(inbox.Items, TaskInboxItem{
			Source: "Catalog", Title: fmt.Sprintf("Import %s: %d failed row(s)", id, open),
			Reason: "Fix the failed rows and resume - the rows that imported are not re-run", DocType: "ImportJob", DocID: id,
			View: "import-job", WaitingSince: at,
		})
		inbox.Counts["pim"]++
	}
	if err := rows.Err(); err != nil {
		log.Printf("addImportWork: rows: %v", err)
	}
}
