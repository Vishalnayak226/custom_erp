package engines

import (
	"database/sql"
	"fmt"
)

// The GRNI heal (340.20). A GRN received before 340.20 credited 2100, so what
// it received and no bill has cleared yet sits in Payables. Run heal moves each
// such GRN's uninvoiced value to GRNI 2120 (Dr 2100 / Cr 2120) in one
// transaction. A GRN a bill already stands on, and one with a part-billed
// value, keeps its 2100: the bill cleared it under the old rule.

const healGRNI = "grni-account"

// grniHealSQL is every GRN with a receipt value in 2100 and no bill on it, with
// that value. The 340.20 GRNI postings (keys ending :GRNI, :GRNI:<n> or
// :GRNI_HEAL) never count, and a GRN the heal moved before is left out.
const grniHealSQL = `
	SELECT g.id, COALESCE(NULLIF(g.data->>'code', ''), g.id), COALESCE(g.data->>'vendor', ''), SUM(p.credit - p.debit)
	  FROM %[1]s.documents g
	  JOIN %[1]s.gl_postings p ON p.document_type = 'GRN' AND p.document_id = g.id AND p.account_code IN %[2]s
	 WHERE g.doctype = 'GRN' AND g.deleted_at IS NULL AND g.status <> 'Cancelled'
	   AND COALESCE(p.idempotency_key, '') !~ ':GRNI(_HEAL)?(:[0-9]+)?$'
	   AND NOT EXISTS (SELECT 1 FROM %[1]s.documents v WHERE v.doctype = 'VendorInvoice' AND v.deleted_at IS NULL
	                    AND v.data->>'grn_id' = g.id AND v.status NOT IN ('Cancelled', 'Rejected', 'MismatchHold')
	                    AND v.data->'taxable_amount' IS NOT NULL)
	   AND NOT EXISTS (SELECT 1 FROM %[1]s.gl_postings h WHERE h.idempotency_key = 'GRN:' || g.id || ':GRNI_HEAL')
	 GROUP BY g.id, g.data
	HAVING SUM(p.credit - p.debit) > 0
	 ORDER BY g.id`

func grniHeal() healDef {
	return healDef{
		ID: healGRNI, Item: "340.20", Title: "GRNI account", FieldLabel: "Becomes",
		Doctypes: []string{"GRN"},
		ReadOnly: true,
		count:    countGRNIHeal,
		records:  grniHealRecords,
		check:    checkGRNIHealTyped,
		apply:    applyGRNIHeal,
	}
}

type grniHealRow struct {
	id, label, vendor string
	paise             int64
}

func grniHealRows(q healQuerier, schema string) ([]grniHealRow, error) {
	rows, err := q.Query(fmt.Sprintf(grniHealSQL, schema, controlAccountsIn(schema, AccountAPSuspense)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []grniHealRow
	for rows.Next() {
		var r grniHealRow
		if err := rows.Scan(&r.id, &r.label, &r.vendor, &r.paise); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func countGRNIHeal(q healQuerier, schema string) (int, error) {
	var n int
	err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM (`+grniHealSQL+`) x`, schema, controlAccountsIn(schema, AccountAPSuspense))).Scan(&n)
	return n, err
}

func grniHealRecords(q healQuerier, schema string, limit int) ([]HealRecord, error) {
	rows, err := grniHealRows(q, schema)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]HealRecord, 0, len(rows))
	for _, r := range rows {
		label := r.label
		if r.vendor != "" {
			label += " · " + r.vendor
		}
		out = append(out, HealRecord{Doctype: "GRN", ID: r.id, Label: label,
			Current:  fmt.Sprintf("2100 %.2f", PaiseToRupees(r.paise)),
			Proposed: fmt.Sprintf("2120 %.2f", PaiseToRupees(r.paise))})
	}
	return out, nil
}

func checkGRNIHealTyped(r HealRecord, typed string) error {
	return &ValidationError{Code: "GLOBAL-0002", SubFor: "Becomes", Message: "This heal takes no typed value."}
}

// applyGRNIHeal posts one balanced journal per GRN, all in the heal's
// transaction: a failure moves nothing. A second run finds nothing, and a
// repeated key would refuse a different amount rather than post twice.
func applyGRNIHeal(q healQuerier, schema string, typed map[string]string) (fixed, typedUsed int, err error) {
	tx, ok := q.(*sql.Tx)
	if !ok {
		return 0, 0, fmt.Errorf("the GRNI heal needs its transaction")
	}
	rows, err := grniHealRows(q, schema)
	if err != nil || len(rows) == 0 {
		return 0, 0, err
	}
	tenantID := schemaToTenantID(schema)
	if tenantID == "" {
		return 0, 0, fmt.Errorf("the client for %s was not found", schema)
	}
	if err := ensureGRNIAccountTx(tx, schema); err != nil {
		return 0, 0, err
	}
	for _, r := range rows {
		if err := grniLockTx(tx, schema, r.id); err != nil {
			return 0, 0, err
		}
		if err := PostDoubleEntryTx(tx, tenantID, schema, "GRN", r.id,
			map[string]int64{AccountAPSuspense: r.paise}, map[string]int64{AccountGRNI: r.paise}, "",
			fmt.Sprintf("GRN:%s:GRNI_HEAL", r.id)); err != nil {
			return 0, 0, fmt.Errorf("GRN %s: %w", r.label, err)
		}
		fixed++
	}
	return fixed, 0, nil
}
