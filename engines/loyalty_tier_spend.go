package engines

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"wholeops_erp/db"
)

// 297.4.1: a customer's tier spend is a running total. Every paid bill of a
// named customer used to add up all that customer's paid bills in the tier
// window twice (before and after the earn): 1 s a checkout at 50,000 bills,
// 11.8 s at 6 lakh. The total now sits in customer_tier_spend (one row per
// customer, a small table beside the Customer so editing a customer can never
// write an old total back) and is moved in the same transaction as what
// changes it: a bill paid at the till, a refund processed, a marketplace order
// settled (which leaves Paid, so the bills sum stopped counting it). It is
// added up from the bills the first time it is read, again when the window
// setting changes, by the nightly tier pass, and in the background once it is
// a day old, so a change made any other way (an offline bill dated into the
// past) is caught up within a day.

// customerTierSpend is what a customer's paid bills took over the tier window
// (loyalty.tier_window_days, 0 = all time), less what was refunded on them.
func customerTierSpend(tenantID, schema, customerID string) (float64, error) {
	window := GetSettingInt(tenantID, "loyalty.tier_window_days")
	var spend float64
	var rowWindow int
	var stale bool
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT spend, window_days, rebuilt_at < NOW() - INTERVAL '1 day'
		FROM %s.customer_tier_spend WHERE customer_id = $1`, schema), customerID).Scan(&spend, &rowWindow, &stale)
	if err == nil && rowWindow == window {
		if stale {
			rebuildTierSpendInBackground(schema, customerID, window)
		}
		return spend, nil
	}
	return rebuildCustomerTierSpend(schema, customerID, window)
}

// rebuildCustomerTierSpend adds the customer's bills up and stores the total.
// It holds the customer's tier-spend lock while it reads, and so does every
// move, so a bill or refund committing meanwhile is either in the sum or moves
// the stored total after it: never both, never neither. On a schema without
// the table the sum still answers; nothing is stored.
func rebuildCustomerTierSpend(schema, customerID string, window int) (float64, error) {
	tx, err := db.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err := lockTierSpendTx(tx, schema, customerID); err != nil {
		return 0, err
	}
	var spend, refunded float64
	if err := tx.QueryRow(fmt.Sprintf(tierSpendPaidSQL, schema), customerID, window).Scan(&spend); err != nil {
		return 0, err
	}
	if err := tx.QueryRow(fmt.Sprintf(tierSpendRefundedSQL, schema, schema), customerID, window).Scan(&refunded); err != nil {
		return spend, nil // as before: a refund lookup that fails counts no refunds, and is not stored
	}
	total := spend - refunded
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.customer_tier_spend (customer_id, window_days, spend, rebuilt_at)
		VALUES ($1, $2, $3, NOW()) ON CONFLICT (customer_id) DO UPDATE
		SET window_days = EXCLUDED.window_days, spend = EXCLUDED.spend, rebuilt_at = EXCLUDED.rebuilt_at`, schema),
		customerID, window, total); err != nil {
		return total, nil
	}
	_ = tx.Commit()
	return total, nil
}

// tierSpendRebuilding holds the customers whose total is being rebuilt in the
// background, so a busy customer's bills start one rebuild, not one each.
var tierSpendRebuilding sync.Map

func rebuildTierSpendInBackground(schema, customerID string, window int) {
	key := schema + ":" + customerID
	if _, busy := tierSpendRebuilding.LoadOrStore(key, true); busy {
		return
	}
	go func() {
		defer tierSpendRebuilding.Delete(key)
		if _, err := rebuildCustomerTierSpend(schema, customerID, window); err != nil {
			log.Printf("[LOYALTY-TIER] tier spend rebuild for %s in %s: %v", customerID, schema, err)
		}
	}()
}

func lockTierSpendTx(tx *sql.Tx, schema, customerID string) error {
	_, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext($1))`, schema+":tier-spend:"+customerID)
	return err
}

// moveTierSpendForCartTx moves the customer's total by what a bill counts for
// (what it took, less the processed refunds on it): sign 1 as it is paid, -1
// as it leaves Paid. Call it in the transaction that changes the bill, after
// the change.
func moveTierSpendForCartTx(tx *sql.Tx, schema, customerID, cartID string, sign int) {
	if strings.TrimSpace(customerID) == "" {
		return
	}
	moveTierSpendTx(tx, schema, customerID, fmt.Sprintf(`UPDATE %[1]s.customer_tier_spend t SET spend = t.spend + $3 * d.amt
		FROM (SELECT (`+posCartSpendSQL+`) - COALESCE((SELECT SUM(COALESCE((r.data->>'net_amount')::numeric, (r.data->>'amount')::numeric, 0))
		        FROM %[1]s.documents r WHERE r.doctype = 'RefundRequest' AND r.data->>'status' = 'Processed' AND r.data->>'original_order_id' = c.id), 0) AS amt,
		        c.created_at
		        FROM %[1]s.documents c WHERE c.doctype = 'POSCart' AND c.id = $2) d
		WHERE t.customer_id = $1 AND (t.window_days = 0 OR d.created_at >= NOW() - make_interval(days => t.window_days))`, schema),
		customerID, cartID, sign)
}

// moveTierSpendForRefundTx takes a processed refund off its customer's total.
// Call it in the refund's transaction, after its status is Processed.
func moveTierSpendForRefundTx(tx *sql.Tx, schema, refundID string) {
	var customerID string
	if err := tx.QueryRow(fmt.Sprintf(`SELECT COALESCE(c.data->>'customer_id', '') FROM %[1]s.documents rf
		JOIN %[1]s.documents c ON c.doctype = 'POSCart' AND c.status = 'Paid' AND c.id = rf.data->>'original_order_id'
		WHERE rf.doctype = 'RefundRequest' AND rf.id = $1`, schema), refundID).Scan(&customerID); err != nil || customerID == "" {
		return
	}
	moveTierSpendTx(tx, schema, customerID, fmt.Sprintf(`UPDATE %[1]s.customer_tier_spend t SET spend = t.spend - r.amt
		FROM (SELECT COALESCE((rf.data->>'net_amount')::numeric, (rf.data->>'amount')::numeric, 0) AS amt, c.created_at
		        FROM %[1]s.documents rf JOIN %[1]s.documents c ON c.doctype = 'POSCart' AND c.status = 'Paid' AND c.id = rf.data->>'original_order_id'
		       WHERE rf.doctype = 'RefundRequest' AND rf.id = $2 AND rf.data->>'status' = 'Processed') r
		WHERE t.customer_id = $1 AND (t.window_days = 0 OR r.created_at >= NOW() - make_interval(days => t.window_days))`, schema),
		customerID, refundID)
}

// moveTierSpendTx runs one move under the customer's lock, inside a savepoint:
// a schema without the table, or any failure here, never fails the sale or the
// refund. The total then catches up at its next rebuild.
func moveTierSpendTx(tx *sql.Tx, schema, customerID, update string, args ...interface{}) {
	if _, err := tx.Exec(`SAVEPOINT tier_spend`); err != nil {
		return
	}
	err := lockTierSpendTx(tx, schema, customerID)
	if err == nil {
		if _, err = tx.Exec(update, args...); err == nil {
			_, _ = tx.Exec(`RELEASE SAVEPOINT tier_spend`)
			return
		}
	}
	_, _ = tx.Exec(`ROLLBACK TO SAVEPOINT tier_spend`)
	log.Printf("[LOYALTY-TIER] tier spend for %s in %s not moved (caught up at its next rebuild): %v", customerID, schema, err)
}

// forgetTierSpendTx drops customers' stored totals (in customer order, under
// their locks) so the next read adds their bills up again: for a change that
// moves bills between customers or dates, such as a merge or a backdated bill.
func forgetTierSpendTx(tx *sql.Tx, schema string, customerIDs ...string) {
	ids := append([]string(nil), customerIDs...)
	sort.Strings(ids)
	for _, id := range ids {
		if strings.TrimSpace(id) == "" {
			continue
		}
		moveTierSpendTx(tx, schema, id, fmt.Sprintf(`DELETE FROM %s.customer_tier_spend WHERE customer_id = $1`, schema), id)
	}
}
