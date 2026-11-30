package engines

import (
	"database/sql"
	"fmt"
	"math"
)

// Goods Received Not Invoiced (340.20). A GRN credits 2120 instead of 2100, so
// 2100 holds only what a vendor is owed on a bill. Everything that clears a
// GRN's goods leg is a small journal under the GRN itself (Dr 2120 / Cr 2100),
// so what a GRN still holds is one sum on its own postings, and a GRN made
// before 340.20 (whose value sits in 2100) has nothing in 2120 to clear until
// the GRNI heal moves it. Variance, GST legs and payments stay where they were.

// AccountGRNI is the Goods Received Not Invoiced liability account.
const AccountGRNI = "2120"

// ensureGRNIAccountTx adds the account to a client that has not had the
// migration yet; a chart that has it is left as it is.
func ensureGRNIAccountTx(tx *sql.Tx, schema string) error {
	_, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.gl_accounts (account_code, account_name, account_type)
		VALUES ('2120', 'Goods Received Not Invoiced', 'Liability') ON CONFLICT (account_code) DO NOTHING`, schema))
	return err
}

// grniOpenQ is what a GRN still holds in 2120, in paise.
func grniOpenQ(q healQuerier, schema, grnID string) (int64, error) {
	var open int64
	err := q.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM(credit - debit), 0) FROM %s.gl_postings
		WHERE account_code = '2120' AND document_type = 'GRN' AND document_id = $1`, schema), grnID).Scan(&open)
	return open, err
}

// grniCreditAccountTx is the account a GRN's receipt credits: 2120, or 2100 when
// a vendor bill already stands on the GRN (a later part or correction then has
// no bill to clear it).
func grniCreditAccountTx(tx *sql.Tx, schema, grnID string) (string, error) {
	var billed bool
	if err := tx.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s.documents WHERE doctype = 'VendorInvoice'
		AND deleted_at IS NULL AND data->>'grn_id' = $1)`, schema), grnID).Scan(&billed); err != nil {
		return "", err
	}
	if billed {
		return AccountAPSuspense, nil
	}
	return AccountGRNI, ensureGRNIAccountTx(tx, schema)
}

// grniLockTx serialises the clearing of one GRN.
func grniLockTx(tx *sql.Tx, schema, grnID string) error {
	_, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext($1))`, schema+":grni:"+grnID)
	return err
}

// grniReclassTx moves up to want paise of a GRN's open GRNI to 2100 (Dr 2120 /
// Cr 2100) and returns what moved. Used where goods leave a GRN before a bill
// does: a purchase return, a correction down.
func grniReclassTx(tx *sql.Tx, tenantID, schema, grnID string, want int64, key string) (int64, error) {
	if grnID == "" || want <= 0 {
		return 0, nil
	}
	if err := grniLockTx(tx, schema, grnID); err != nil {
		return 0, err
	}
	open, err := grniOpenQ(tx, schema, grnID)
	if err != nil {
		return 0, err
	}
	n := minPaise(want, open)
	if n <= 0 {
		return 0, nil
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, "GRN", grnID,
		map[string]int64{AccountGRNI: n}, map[string]int64{AccountAPSuspense: n}, "", key); err != nil {
		return 0, fmt.Errorf("GRNI clearing: %w", err)
	}
	return n, nil
}

// settleBillGRNITx makes the goods a bill covers clear from GRNI: Dr 2120 / Cr
// 2100 under the GRN, up to what the GRN still holds. goods is the bill's goods
// value in paise (before tax and before its price variance). What the bill has
// cleared is kept on it, so a re-match posts only the change and a hold, a
// cancel or a mismatch gives it all back. keep leaves what is stored as it is.
func settleBillGRNITx(tx *sql.Tx, tenantID, schema, invoiceID, grnID string, invData map[string]interface{}, goods int64, matched, keep bool) error {
	stored := int64(math.Round(numFromInterface(invData["grni_cleared_paise"])))
	if grnID == "" || keep {
		return nil
	}
	if err := grniLockTx(tx, schema, grnID); err != nil {
		return err
	}
	var target int64
	if matched && goods > 0 {
		open, err := grniOpenQ(tx, schema, grnID)
		if err != nil {
			return err
		}
		target = minPaise(open+stored, goods)
	}
	delta := target - stored
	if delta == 0 {
		return nil
	}
	posts := int(numFromInterface(invData["grni_posts"])) + 1
	debits, credits := map[string]int64{AccountGRNI: delta}, map[string]int64{AccountAPSuspense: delta}
	if delta < 0 {
		debits, credits = map[string]int64{AccountAPSuspense: -delta}, map[string]int64{AccountGRNI: -delta}
	}
	if err := PostDoubleEntryTx(tx, tenantID, schema, "GRN", grnID, debits, credits, "",
		fmt.Sprintf("VendorInvoice:%s:GRNI:%d", invoiceID, posts)); err != nil {
		return fmt.Errorf("GRNI clearing: %w", err)
	}
	invData["grni_cleared_paise"] = target
	invData["grni_posts"] = posts
	return nil
}

// grniOverClearedQ counts GRNs whose 2120 holds a debit, which is more
// cleared than received. The period close reads it.
func grniOverClearedQ(q healQuerier, schema string) (int, error) {
	var n int
	err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM (SELECT document_id FROM %s.gl_postings
		WHERE account_code = '2120' AND document_type = 'GRN' GROUP BY document_id
		HAVING SUM(credit - debit) < 0) x`, schema)).Scan(&n)
	return n, err
}
