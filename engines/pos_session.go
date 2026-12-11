package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"wholeops_erp/db"
)

// Stage 20 Track B.1 (20.7/20.8): cashier session lifecycle with cash
// variance on close. POSSession is registered in doctype_meta for read-only
// browsing (migrations_stage20a_pos_maturity.sql grants no create/update to
// any role), so every write goes through OpenPOSSession/ClosePOSSession -
// cashier identity and the expected-cash figure can never be spoofed via the
// generic doc API the way a hand-crafted POSCart write technically still
// could be (a pre-existing gap in that doctype, out of scope here).

// GetOpenSessionForCashier returns the id of the Open POSSession for this
// cashier+location, or "" if none exists. Used both to gate checkout (20.7)
// and by the POS screen to know whether to show the Open/Close Session UI.
func GetOpenSessionForCashier(tenantID, location, cashier string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	var id string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT id FROM %s.documents
		WHERE doctype = 'POSSession' AND status = 'Open'
		  AND data->>'cashier' = $1 AND data->>'location' = $2
		LIMIT 1`, schema), cashier, location).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return id, err
}

// OpenPOSSession opens a new cashier session. cashier/userID are taken from
// the caller's resolved identity, never from the request body. Refuses a
// second concurrent Open session for the same cashier (any location) or the
// same location (any cashier) - one till, one active operator at a time.
func OpenPOSSession(tenantID, posProfile, location, cashier, userID string, openingCash float64) (string, error) {
	return openPOSSession(tenantID, posProfile, location, cashier, userID, openingCash, false)
}

// openPOSSession is OpenPOSSession; autoOpened marks a session the first sale
// opened (510.3), so the close and the session list can tell it apart.
func openPOSSession(tenantID, posProfile, location, cashier, userID string, openingCash float64, autoOpened bool) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	if location == "" || cashier == "" {
		return "", errors.New("location and cashier are required")
	}
	if openingCash < 0 {
		return "", errors.New("opening cash cannot be negative")
	}
	// Stage 53.2: refuse to bind a till to a place that does not sell. Checked
	// here rather than at the handler so the engine is the thing that holds the
	// rule - the same reason cashier identity is resolved here and not taken
	// from the request body.
	if err := ValidatePOSSellableLocation(tenantID, location); err != nil {
		return "", err
	}

	var existing string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT id FROM %s.documents
		WHERE doctype = 'POSSession' AND status = 'Open'
		  AND (data->>'cashier' = $1 OR data->>'location' = $2)
		LIMIT 1`, schema), cashier, location).Scan(&existing)
	if err == nil {
		// Stage 73.2.7: the next cashier takes the till over rather than
		// waiting for the first to sign back in and close.
		return "", fmt.Errorf("a session is already open for this cashier or location (%s) - close it first, or take it over from More... -> Take over this till", existing)
	} else if err != sql.ErrNoRows {
		return "", err
	}

	id := NewDocID("POSSESS")
	data := map[string]interface{}{
		"pos_profile":  posProfile,
		"location":     location,
		"cashier":      cashier,
		"opening_cash": openingCash,
		"status":       "Open",
	}
	if autoOpened {
		data["auto_opened"] = true
	}
	marshaled, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'POSSession', $2, 'Open', $3)`, schema), id, marshaled, userID)
	if err != nil {
		return "", err
	}
	return id, nil
}

// SettingPOSSessionAutoOpen (item 510.3) lets the first sale open the till:
// with it on, a sale, gift card, advance or held offline sale that finds no
// open session for its cashier at that store opens one with no opening cash
// instead of refusing with POSOFF-0238. Off as shipped.
const SettingPOSSessionAutoOpen = "pos.session.auto_open"

// POSSessionAutoOpen reports whether this tenant's till opens at the first sale.
func POSSessionAutoOpen(tenantID string) bool {
	return GetSettingBool(tenantID, SettingPOSSessionAutoOpen)
}

// SessionForSale is the cashier's open session at location for something that
// moves money. With pos.session.auto_open on and none open, it opens one (no
// opening cash, marked auto_opened) and returns it. It still returns "" where
// opening is refused - another cashier holds this till, this cashier holds one
// at another store, or the store does not sell - so the caller answers
// POSOFF-0238 as before. One lock per store and cashier keeps two first sales
// arriving together from opening two sessions.
func SessionForSale(tenantID, location, cashier, userID string) (string, error) {
	id, err := GetOpenSessionForCashier(tenantID, location, cashier)
	if err != nil || id != "" || location == "" || cashier == "" || !POSSessionAutoOpen(tenantID) {
		return id, err
	}
	ctx := context.Background()
	conn, err := db.DB.Conn(ctx)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	key := tenantID + ":pos-session-auto-open:" + location + ":" + cashier
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtext($1))`, key); err != nil {
		return "", err
	}
	defer conn.ExecContext(ctx, `SELECT pg_advisory_unlock(hashtext($1))`, key)
	// A first sale that waited on the lock finds the session the other opened.
	if id, err = GetOpenSessionForCashier(tenantID, location, cashier); err != nil || id != "" {
		return id, err
	}
	id, err = openPOSSession(tenantID, "", location, cashier, userID, 0, true)
	if err != nil {
		log.Printf("pos: till not opened by itself at %s for %s: %v", location, cashier, err)
		return "", nil
	}
	LogAuditEvent(tenantID, cashier, "POS_SESSION", "OPENED", fmt.Sprintf("Session %s opened at %s by the first sale (no opening cash)", id, location))
	return id, nil
}

// expectedCashForSession sums the Cash-mode sale totals of every Paid
// POSCart tagged with this session (handleCheckout stamps "pos_session" onto
// the cart's stored data at checkout time - see internal/server/handlers_pim_pos_finance.go),
// on top of the session's own opening float. A cart with no payment_mode at
// all (pre-Stage-20 data) is treated as Cash, matching the implicit-cash-only
// assumption that was true before 20.9.
//
// Stage 73.2.7: the whole day - opening float + cash sales - cash refunds +
// paid in - paid out - safe drops (engines/pos_cash_movements.go); 140.12.1
// adds cash advances in - out, through drawerExpected.
func expectedCashForSession(tenantID, sessionID string, openingCash float64) (float64, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	sales, err := sessionCashSales(schema, sessionID)
	if err != nil {
		return 0, err
	}
	refunds, err := sessionCashRefunds(schema, sessionID)
	if err != nil {
		return 0, err
	}
	moves, err := sessionCashMovements(schema, sessionID)
	if err != nil {
		return 0, err
	}
	advIn, advOut := sessionAdvanceCash(schema, sessionID)
	return drawerExpected(openingCash, round2(sales), refunds, moves, advIn, advOut), nil
}

// drawerExpected is the one expected-cash formula (140.12.1): the X-report
// and the till close both use it, so a close never disagrees with the
// X-report the cashier just read (cash advances taken / refunded included).
func drawerExpected(opening, cashSales, cashRefunds float64, moves map[string]float64, advancesIn, advancesOut float64) float64 {
	return round2(opening + cashSales - cashRefunds + moves[CashPaidIn] - moves[CashPaidOut] - moves[CashSafeDrop] + advancesIn - advancesOut)
}

// sessionCashSales is the cash a session's paid sales took in.
func sessionCashSales(schema, sessionID string) (float64, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT data FROM %s.documents
		WHERE doctype = 'POSCart' AND status = 'Paid' AND data->>'pos_session' = $1`, schema), sessionID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	total := 0.0
	for rows.Next() {
		var dataStr string
		if err := rows.Scan(&dataStr); err != nil {
			return 0, err
		}
		var cart struct {
			PaymentMode string `json:"payment_mode"`
			Items       []struct {
				Qty       float64 `json:"qty"`
				SalePrice float64 `json:"sale_price"`
			} `json:"items"`
			Allocation []SaleLineAllocation `json:"allocation"`
		}
		if err := json.Unmarshal([]byte(dataStr), &cart); err != nil {
			continue
		}
		// Stage 73.1.6: a sale posted since 73.1.1 says exactly what it took in
		// cash - after offers, points, gift cards and any split - so the drawer
		// is held to that, not to the bill's list total.
		if len(cart.Allocation) > 0 {
			for _, a := range cart.Allocation {
				total += PaiseToRupees(a.Tenders["Cash"])
			}
			continue
		}
		if cart.PaymentMode != "" && cart.PaymentMode != "Cash" {
			continue
		}
		for _, item := range cart.Items {
			total += item.Qty * item.SalePrice
		}
	}
	return total, rows.Err()
}

// RecordOfflineHeartbeat (24.36) upserts the calling cashier's currently-
// queued offline cart_numbers for this session - a best-effort beacon the
// frontend fires whenever it has any network path (see public/app.js's
// sendOfflineQueueHeartbeat), so the server has a last-known-state
// checkpoint from *before* a gap, not just whatever eventually syncs. This
// can't see a cart queued and lost with literally zero connectivity ever in
// between (nothing can - the server was never told), but it closes the far
// more common case of a queue that existed for a while, with at least one
// connectivity blip, before being wiped.
func RecordOfflineHeartbeat(tenantID, sessionID, cashier, location string, cartNumbers []string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	if sessionID == "" {
		return errors.New("session_id is required")
	}
	marshaled, err := json.Marshal(cartNumbers)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.pos_offline_heartbeats (session_id, cashier, location, cart_numbers, updated_at)
		VALUES ($1, $2, $3, $4, CURRENT_TIMESTAMP)
		ON CONFLICT (session_id) DO UPDATE SET
			cashier = EXCLUDED.cashier, location = EXCLUDED.location,
			cart_numbers = EXCLUDED.cart_numbers, updated_at = CURRENT_TIMESTAMP`, schema),
		sessionID, cashier, location, marshaled)
	return err
}

// detectOfflineQueueGap (24.36) diffs the last heartbeat this session ever
// sent against which of those cart_numbers actually landed as a real
// POSCart document (any status - existence alone proves the server saw it;
// only a cart_number that never arrived at all counts as missing). Called
// from ClosePOSSession, not blocking - same "flag for review, don't block
// the shift from closing" posture Stage 20.13 already established for
// offline-sync stock shortfalls (POSOfflineSyncVariance).
func detectOfflineQueueGap(tenantID, schema, sessionID string) (missing []string, err error) {
	var cartNumbersJSON string
	var cashier, location string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT cart_numbers, cashier, location FROM %s.pos_offline_heartbeats WHERE session_id = $1`, schema), sessionID).
		Scan(&cartNumbersJSON, &cashier, &location)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var heartbeatCarts []string
	if err := json.Unmarshal([]byte(cartNumbersJSON), &heartbeatCarts); err != nil || len(heartbeatCarts) == 0 {
		return nil, nil
	}
	for _, cartNumber := range heartbeatCarts {
		var exists bool
		if err := db.DB.QueryRow(fmt.Sprintf(
			`SELECT EXISTS(SELECT 1 FROM %s.documents WHERE doctype = 'POSCart' AND id = $1)`, schema),
			cartNumber).Scan(&exists); err != nil {
			return nil, err
		}
		if !exists && !offlineSaleHeld(schema, cartNumber) { // 49.5.6a: held for validation arrived too
			missing = append(missing, cartNumber)
		}
	}
	if len(missing) == 0 {
		return nil, nil
	}

	missingJSON, _ := json.Marshal(missing)
	gapID := NewDocID("POSGAP")
	gapData := map[string]interface{}{
		"session_id":           sessionID,
		"cashier":              cashier,
		"location":             location,
		"missing_cart_numbers": string(missingJSON),
		"missing_count":        float64(len(missing)),
		"status":               "Open",
	}
	marshaled, _ := json.Marshal(gapData)
	if _, err := db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.documents (id, doctype, data, status, created_by)
		VALUES ($1, 'POSOfflineQueueGap', $2, 'Active', $3)`, schema), gapID, marshaled, cashier); err != nil {
		return missing, err
	}
	LogAuditEvent(tenantID, cashier, "POS_OFFLINE_QUEUE_GAP", "DETECTED",
		fmt.Sprintf("Session %s closed with %d offline sale(s) heartbeated but never synced: %v", sessionID, len(missing), missing))
	DispatchNotification(tenantID, "pos.offline_queue_gap", sessionID, map[string]string{
		"cashier":       cashier,
		"location":      location,
		"missing_count": fmt.Sprintf("%d", len(missing)),
	})
	return missing, nil
}

// posDrawerVarianceTolerance (POSOFF-0240, Stage 25.7) is the flat rupee
// threshold beyond which a counted-vs-expected cash variance needs a
// reason on record before the session can close - same "hardcoded-constant
// default" shape as vendor_invoice.go's defaultVendorInvoiceTolerancePercent.
// A flat amount rather than a percentage, since a drawer variance is a cash
// counting error, not proportional to the day's total sales the way a
// vendor invoice mismatch is proportional to the PO amount.
// Stage 30.7 made it the "pos.drawer_variance_tolerance" setting (default
// still 50), read per close so a change applies to the next session close.
func posDrawerVarianceToleranceFor(tenantID string) float64 {
	return GetSettingFloat(tenantID, "pos.drawer_variance_tolerance")
}

// ClosePOSSession computes the expected-cash figure server-side (never
// trusts a client-supplied expectation), stores the counted-vs-expected
// variance, and closes the session. Refuses to close a session that isn't
// this cashier's own Open session. varianceReason is required only when the
// variance exceeds posDrawerVarianceTolerance (POSOFF-0240) - same
// "silently record if small, require a reason if not" shape as
// TRN-0259's short-receive check.
//
// offlineGapCartNumbers (24.36) is non-nil when this session's last known
// offline-queue heartbeat named cart_numbers that never actually landed as
// real POSCart documents - see detectOfflineQueueGap. Never blocks the
// close (same "flag for review" posture as the cash-variance/stock-
// shortfall paths already use), it's returned purely so the caller can
// surface a warning.
//
// Stage 73.2.7: above the tolerance a reason is still required, and the
// session then waits for a manager (the POSSession approval rule) instead of
// closing - Pending Approval, so nothing more can be sold on it. The approver
// must not be the cashier and must be at the store; an approval closes it, a
// rejection reopens it for a recount. With no POSSession rule configured it
// closes with the reason on record, as before.
func ClosePOSSession(tenantID, sessionID, cashier string, countedCash float64, varianceReason string) (*POSSessionCloseResult, error) {
	return closePOSSession(tenantID, sessionID, cashier, countedCash, varianceReason, "")
}

// closePOSSession is the close itself; handedOverTo names the cashier taking
// the till over in a shift handover (TakeOverPOSSession), "" for a close.
func closePOSSession(tenantID, sessionID, cashier string, countedCash float64, varianceReason, handedOverTo string) (*POSSessionCloseResult, error) {
	if countedCash < 0 {
		return nil, errors.New("counted cash cannot be negative")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}

	// 481.1a: the till row is held FOR UPDATE from this read to the status
	// change, so a bill correction (which reads it FOR SHARE) lands before
	// the expected cash is counted or waits and then finds the till closed.
	// Stage 162.9: the variance posts in this same transaction (140.12.11),
	// so the session is never Closed with its cash variance missing.
	closeTx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer closeTx.Rollback()
	var dataStr, status string
	err = closeTx.QueryRow(fmt.Sprintf(`
		SELECT data, status FROM %s.documents WHERE doctype = 'POSSession' AND id = $1 FOR UPDATE`, schema), sessionID).
		Scan(&dataStr, &status)
	if err != nil {
		return nil, fmt.Errorf("session not found: %v", err)
	}
	if status != "Open" {
		return nil, fmt.Errorf("session is not open (current status: %s)", status)
	}
	var data map[string]interface{}
	if err := json.Unmarshal([]byte(dataStr), &data); err != nil {
		return nil, err
	}
	if sessionCashier, _ := data["cashier"].(string); sessionCashier != cashier {
		return nil, errors.New("only the cashier who opened this session can close it")
	}

	openingCash := 0.0
	if v, ok := data["opening_cash"].(float64); ok {
		openingCash = v
	}
	res := &POSSessionCloseResult{VarianceTolerance: posDrawerVarianceToleranceFor(tenantID)}
	res.Expected, err = expectedCashForSession(tenantID, sessionID, openingCash)
	if err != nil {
		return nil, err
	}
	// 49.5.6d: offline sales waiting on validation took cash too - the same
	// line the X-report shows (SessionCashPosition).
	if res.HeldOffline, err = sessionHeldOfflineCash(schema, sessionID); err != nil {
		return nil, err
	}
	res.Expected = round2(res.Expected + res.HeldOffline)
	res.Variance = round2(countedCash - res.Expected)

	if math.Abs(res.Variance) > res.VarianceTolerance && strings.TrimSpace(varianceReason) == "" {
		// POSOFF-0240 (Stage 25.7): "Drawer variance exceeds tolerance."
		return res, &ValidationError{Code: "POSOFF-0240", Message: fmt.Sprintf("cash variance of %.2f exceeds the %.2f tolerance - a reason is required to close this session", res.Variance, res.VarianceTolerance)}
	}
	res.RequiredApprover, err = varianceNeedsApproval(tenantID, res.Variance)
	if err != nil {
		return nil, err
	}

	res.Status = "Closed"
	if res.RequiredApprover != "" {
		// SubmitForApproval moves a Draft to Pending Approval and routes on
		// the document's amount - the size of the variance.
		res.Status = "Draft"
		data["amount"] = math.Abs(res.Variance)
	}
	data["status"] = res.Status
	data["expected_cash"] = res.Expected
	data["closing_counted_cash"] = countedCash
	data["variance"] = res.Variance
	if strings.TrimSpace(varianceReason) != "" {
		data["variance_reason"] = varianceReason
	}
	if handedOverTo != "" {
		data["handed_over_to"] = handedOverTo
	}
	marshaled, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if _, err = closeTx.Exec(fmt.Sprintf(`
		UPDATE %s.documents SET data = $1, status = $3, updated_at = CURRENT_TIMESTAMP
		WHERE id = $2`, schema), marshaled, sessionID, res.Status); err != nil {
		return nil, err
	}
	if res.RequiredApprover == "" {
		if err := postTillVarianceTx(closeTx, tenantID, schema, sessionID); err != nil {
			return nil, fmt.Errorf("the till was not closed: its cash variance could not be posted: %w", err)
		}
	}
	if err := closeTx.Commit(); err != nil {
		return nil, err
	}
	if res.RequiredApprover != "" {
		var createdBy string
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT created_by FROM %s.documents WHERE id = $1`, schema), sessionID).Scan(&createdBy)
		if err := SubmitForApproval(tenantID, "POSSession", sessionID, createdBy, "Cashier"); err != nil {
			return nil, err
		}
		res.Status = "Pending Approval"
	}

	gap, gapErr := detectOfflineQueueGap(tenantID, schema, sessionID)
	if gapErr != nil {
		log.Printf("[WARN] offline queue gap detection failed for session %s: %v", sessionID, gapErr)
	}
	res.OfflineGapCarts = gap
	return res, nil
}
