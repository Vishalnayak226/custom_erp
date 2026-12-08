package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"
	"wholeops_erp/db"
)

// PO auto-cancel (the user, 2026-10-17: "a days config for PO auto cancel" -
// counted from approval; a partly received PO has the rest short-closed).
//
// procurement.po_auto_cancel_days = N > 0: an Approved PO whose approval is N
// days old is cancelled when nothing has been received against it, and its
// open balance short-closed when something has - a PO with a receipt is never
// cancelled or deleted (Stage 65.2). The approval is the PO's latest
// approval_log "Approved" row; a PO approved without an approval rule has none
// and counts from its creation. A fully received PO is left as it is.

// poAutoCancelReason is the short-close reason the sweep records.
const poAutoCancelReason = "AUTO-EXPIRY"

// POAutoCancelResult is what one run did for a tenant.
type POAutoCancelResult struct {
	Cancelled   []string `json:"cancelled"`
	ShortClosed []string `json:"short_closed"`
	Errors      []string `json:"errors,omitempty"`
}

// RunPOAutoCancel applies procurement.po_auto_cancel_days to one tenant.
func RunPOAutoCancel(tenantID string) (*POAutoCancelResult, error) {
	out := &POAutoCancelResult{}
	days := GetSettingInt(tenantID, "procurement.po_auto_cancel_days")
	if days <= 0 {
		return out, nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT d.id, COALESCE(d.data->>'location', '') FROM %[1]s.documents d
		WHERE d.doctype = 'PurchaseOrder' AND d.status = 'Approved' AND d.deleted_at IS NULL
		AND COALESCE((SELECT MAX(l.created_at) FROM %[1]s.approval_log l
			WHERE l.doctype = 'PurchaseOrder' AND l.document_id = d.id AND l.action = 'Approved'), d.created_at)
			<= LOCALTIMESTAMP - make_interval(days => $1)
		ORDER BY d.created_at`, schema), days)
	if err != nil {
		return nil, err
	}
	type duePO struct{ id, location string }
	var due []duePO
	for rows.Next() {
		var p duePO
		if err := rows.Scan(&p.id, &p.location); err != nil {
			rows.Close()
			return nil, err
		}
		due = append(due, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, p := range due {
		receipts, err := PurchaseOrderReceipts(tenantID, p.id)
		if err != nil {
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", p.id, err))
			continue
		}
		if len(receipts) == 0 {
			ok, err := autoCancelPurchaseOrder(schema, p.id, days)
			if err != nil {
				out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", p.id, err))
			} else if ok {
				out.Cancelled = append(out.Cancelled, p.id)
				LogAuditEvent(tenantID, "system", "PURCHASE_ORDER_AUTO_CANCELLED", "SUCCESS", fmt.Sprintf(
					"PO %s cancelled: nothing received within %d days of approval", p.id, days))
			}
			continue
		}
		if _, err := shortClosePurchaseOrder(tenantID, p.id, "system", poAutoCancelReason,
			fmt.Sprintf("auto-closed %d days after approval", days), p.location); err != nil {
			var v *ValidationError
			if errors.As(err, &v) && v.Code == "PURCHA-0488" {
				continue // fully received, or no longer Approved
			}
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", p.id, err))
			continue
		}
		out.ShortClosed = append(out.ShortClosed, p.id)
	}
	return out, nil
}

// autoCancelPurchaseOrder cancels an Approved PO in one statement that also
// re-checks no receipt exists, so a GRN saved since the check keeps it open.
func autoCancelPurchaseOrder(schema, poID string, days int) (bool, error) {
	patch, _ := json.Marshal(map[string]interface{}{
		"status": "Cancelled", "auto_cancelled": true, "cancelled_by": "system",
		"cancelled_at":  time.Now().UTC().Format(time.RFC3339),
		"cancel_reason": fmt.Sprintf("Auto-cancelled: nothing received within %d days of approval", days),
	})
	res, err := db.DB.Exec(fmt.Sprintf(`UPDATE %[1]s.documents SET data = data || $1::jsonb, status = 'Cancelled', updated_at = CURRENT_TIMESTAMP
		WHERE doctype = 'PurchaseOrder' AND id = $2 AND status = 'Approved'
		AND NOT EXISTS (SELECT 1 FROM %[1]s.documents g WHERE g.doctype = 'GRN' AND g.status != 'Cancelled' AND g.deleted_at IS NULL
			AND (g.data->>'po_id' = $2 OR (',' || COALESCE(g.data->>'po_ids', '') || ',') LIKE '%%,' || $2 || ',%%'))`, schema), patch, poID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// poCancellableStatuses are the statuses a user may cancel a PO from (484.3).
var poCancellableStatuses = map[string]bool{"Draft": true, "Pending Approval": true, "Approved": true, "Rejected": true}

// POCancelResult says what Cancel did: the PO cancelled, or - goods being
// received on it - its open rest closed.
type POCancelResult struct {
	POID        string   `json:"po_id"`
	Status      string   `json:"status"` // Cancelled, or Closed when part was received
	ClosedUnits float64  `json:"closed_units,omitempty"`
	Claims      []string `json:"claims,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

// CancelPurchaseOrder is the PO list's Cancel (484.3, the owner: "I need PO
// cancelation. It should work" / "If partial grn done, partal PO can be
// closed. Once GRN done can't do anything"), with a reason:
//   - nothing received: the PO is Cancelled (Draft, Pending Approval,
//     Approved or Rejected). Until now only the auto-cancel sweep above could;
//   - part received: the open rest is closed - the short-close, so the PO is
//     Closed and rejected goods still held go on a claim; every receipt must
//     be finished first, or a closed PO would refuse its last save;
//   - fully received: nothing is left to cancel.
//
// The cancel's UPDATE re-checks the status and the receipts, so a GRN or an
// approval saved since the reads below keeps the PO as it is. A Pending
// Approval PO leaves the approvals queue with it (the queue reads the status).
func CancelPurchaseOrder(tenantID, poID, userID, reasonCode, note, storeCode string) (*POCancelResult, error) {
	po, status, err := fetchDocData(tenantID, "PurchaseOrder", poID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &ValidationError{Code: "GLOBAL-0004", Message: fmt.Sprintf("no purchase order %s", poID)}
	} else if err != nil {
		return nil, err
	}
	number := strField(po, "po_number")
	if number == "" {
		number = poID
	}
	grns, err := PurchaseOrderReceipts(tenantID, poID)
	if err != nil {
		return nil, err
	}
	if len(grns) > 0 {
		return cancelPORest(tenantID, poID, number, status, userID, reasonCode, note, storeCode)
	}
	code, text, err := ReasonForException(tenantID, "Cancellation", reasonCode, note)
	if err != nil {
		return nil, err
	}
	if text == "" {
		return nil, &ValidationError{Code: "PURCHA-9365", Message: "cancelling a purchase order needs a reason - choose one, or type it"}
	}
	if !poCancellableStatuses[status] {
		return nil, &ValidationError{Code: "PURCHA-9365", Message: fmt.Sprintf("PO %s is %s, so it cannot be cancelled", number, status)}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	patch, _ := json.Marshal(map[string]interface{}{
		"status": "Cancelled", "cancelled_by": userID, "cancelled_at": time.Now().UTC().Format(time.RFC3339),
		"cancel_reason": text, "cancel_reason_code": code, "cancelled_from": status,
	})
	res, err := db.DB.Exec(fmt.Sprintf(`UPDATE %[1]s.documents SET data = data || $1::jsonb, status = 'Cancelled',
		updated_at = CURRENT_TIMESTAMP, updated_by = $4, version = COALESCE(version, 1) + 1
		WHERE doctype = 'PurchaseOrder' AND id = $2 AND status = $3 AND deleted_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM %[1]s.documents g WHERE g.doctype = 'GRN' AND g.status != 'Cancelled' AND g.deleted_at IS NULL
			AND (g.data->>'po_id' = $2 OR (',' || COALESCE(g.data->>'po_ids', '') || ',') LIKE '%%,' || $2 || ',%%'))`, schema),
		patch, poID, status, userID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, &ValidationError{Code: "PURCHA-9365", Message: fmt.Sprintf("PO %s changed while it was being cancelled (a goods receipt or an approval) - open it again", number)}
	}
	LogAuditEvent(tenantID, userID, "PURCHASE_ORDER_CANCELLED", "SUCCESS", fmt.Sprintf("PO %s cancelled from %s: %s", number, status, text))
	return &POCancelResult{POID: poID, Status: "Cancelled"}, nil
}

// cancelPORest is Cancel on a PO with goods received: the open rest is closed
// through the short-close (a Cancellation reason code, the claim, the audit).
// A receipt that is not yet Approved / Posted / Completed still has a save
// ahead of it, which a closed PO refuses (PURCHA-0489), so it is finished first.
func cancelPORest(tenantID, poID, number, status, userID, reasonCode, note, storeCode string) (*POCancelResult, error) {
	if status != "Approved" {
		return nil, &ValidationError{Code: "PURCHA-9365", Message: fmt.Sprintf("PO %s is %s, so nothing on it can be cancelled", number, status)}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var grnID, grnStatus string
	err = db.DB.QueryRow(fmt.Sprintf(`SELECT id, status FROM %s.documents WHERE doctype = 'GRN' AND deleted_at IS NULL
		AND status NOT IN ('Cancelled', 'Approved', 'Posted', 'Completed', 'Closed')
		AND (data->>'po_id' = $1 OR (',' || COALESCE(data->>'po_ids', '') || ',') LIKE '%%,' || $1 || ',%%')
		ORDER BY created_at LIMIT 1`, schema), poID).Scan(&grnID, &grnStatus)
	if err == nil {
		return nil, &ValidationError{Code: "PURCHA-9365", Message: fmt.Sprintf(
			"goods receipt %s on PO %s is still %s - finish or cancel it, then cancel the rest of the PO", grnID, number, grnStatus)}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	recon, err := PurchaseOrderReconciliation(tenantID, poID)
	if err != nil {
		return nil, err
	}
	open := 0.0
	for _, l := range recon.Lines {
		open += l.Open
	}
	if open <= 0 {
		return nil, &ValidationError{Code: "PURCHA-9365", Message: fmt.Sprintf("PO %s is fully received - nothing is left to cancel", number)}
	}
	sc, err := ShortClosePurchaseOrder(tenantID, poID, userID, reasonCode, note, storeCode)
	if err != nil {
		return nil, err
	}
	return &POCancelResult{POID: poID, Status: "Closed", ClosedUnits: sc.ClosedUnits, Claims: sc.Claims, Warnings: sc.Warnings}, nil
}

// StartPOAutoCancelWorker runs RunPOAutoCancel for every tenant each tick -
// the StartDunningWorker shape, so a new tenant is picked up without a restart.
func StartPOAutoCancelWorker(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !IsSchedulerLeader() { // 134.7: one server runs each sweep
					continue
				}
				if db.DB == nil {
					continue
				}
				schemas, err := sweepTenantSchemas()
				if err != nil {
					log.Printf("[PO-AUTO-CANCEL] Failed to list tenant schemas: %v", err)
					continue
				}
				for _, schema := range schemas {
					tenantID, err := tenantIDForSchema(schema)
					if err != nil {
						continue
					}
					res, err := RunPOAutoCancel(tenantID)
					if err != nil {
						log.Printf("[PO-AUTO-CANCEL] %s: %v", schema, err)
						continue
					}
					if len(res.Cancelled)+len(res.ShortClosed) > 0 {
						log.Printf("[PO-AUTO-CANCEL] %s: cancelled %v, short-closed %v", schema, res.Cancelled, res.ShortClosed)
					}
					for _, e := range res.Errors {
						log.Printf("[PO-AUTO-CANCEL] %s: %s", schema, e)
					}
				}
			}
		}
	}()
}
