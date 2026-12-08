package engines

import (
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// The stock ledger location heal (459.4; the owner chose "From now + fill
// old lines", 2026-12-05). From 459.3 every stock ledger line records where
// in its store the movement went. A line written before that has no
// stock_location; Run heal gives it one by the same rule a new line gets
// (ledgerStockLocation): the condition it names (QC Hold, Damage,
// In-Transit...), else its document's own From / To, else the client's
// setting in Stock Locations › Transactions as it is today - a best guess
// where that setting was changed since - else Main. A line that moved nothing
// inside its store (a bin move) gets an empty one and stays blank.

const healLedgerLocation = "stock-ledger-location"

const ledgerHealWhere = `doctype = 'StockLedgerEntry' AND deleted_at IS NULL AND NOT (data ? 'stock_location')`

func ledgerLocationHeal() healDef {
	return healDef{
		ID: healLedgerLocation, Item: "459.4", Title: "Stock ledger location", FieldLabel: "Location",
		Doctypes: []string{"StockLedgerEntry"},
		ReadOnly: true,
		count: func(q healQuerier, schema string) (int, error) {
			var n int
			err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE `+ledgerHealWhere, schema)).Scan(&n)
			return n, err
		},
		records: ledgerLocationHealRecords,
		check: func(r HealRecord, typed string) error {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: "Location", Message: "This heal takes no typed value."}
		},
		apply: applyLedgerLocationHeal,
	}
}

type ledgerHealRow struct {
	id    string
	entry StockLedgerEntry
}

// ledgerHealRows reads lines still without a location, a voucher's lines
// together so each voucher's rule is read once; limit 0 = all.
func ledgerHealRows(q healQuerier, schema string, limit int) ([]ledgerHealRow, error) {
	query := fmt.Sprintf(`SELECT id, COALESCE(data->>'item_id', ''), COALESCE(data->>'warehouse_id', ''),
		COALESCE((data->>'qty')::numeric, 0), COALESCE(data->>'voucher_type', ''), COALESCE(data->>'voucher_id', ''),
		COALESCE(data->>'from_status', ''), COALESCE(data->>'to_status', '')
		FROM %s.documents WHERE `+ledgerHealWhere+` ORDER BY data->>'voucher_type', data->>'voucher_id', id`, schema)
	if limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", limit)
	}
	rows, err := q.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ledgerHealRow
	for rows.Next() {
		var r ledgerHealRow
		e := &r.entry
		if err := rows.Scan(&r.id, &e.ItemID, &e.WarehouseID, &e.Qty, &e.VoucherType, &e.VoucherID, &e.FromStatus, &e.ToStatus); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func ledgerLocationHealRecords(q healQuerier, schema string, limit int) ([]HealRecord, error) {
	rows, err := ledgerHealRows(q, schema, limit)
	if err != nil {
		return nil, err
	}
	names := stockLocationNames(schema)
	out := make([]HealRecord, 0, len(rows))
	for _, r := range rows {
		e := r.entry
		proposed := "(none: nothing moved in the store)"
		if code := ledgerStockLocation(q, schema, e); code != "" {
			proposed = stockLocationName(names, code)
		}
		out = append(out, HealRecord{Doctype: "StockLedgerEntry", ID: r.id,
			Label:   strings.TrimSpace(fmt.Sprintf("%s %s · %s %+g at %s", e.VoucherType, e.VoucherID, e.ItemID, e.Qty, e.WarehouseID)),
			Current: "—", Proposed: proposed})
	}
	return out, nil
}

// applyLedgerLocationHeal writes every line's location in the heal's
// transaction, one UPDATE per location; a failure writes none. The change is
// recorded as made by whoever ran the heal (RunHeal names them, 406.4).
func applyLedgerLocationHeal(q healQuerier, schema string, typed map[string]string) (fixed, typedUsed int, err error) {
	rows, err := ledgerHealRows(q, schema, 0)
	if err != nil || len(rows) == 0 {
		return 0, 0, err
	}
	byCode := map[string][]string{}
	for _, r := range rows {
		code := ledgerStockLocation(q, schema, r.entry)
		byCode[code] = append(byCode[code], r.id)
	}
	for code, ids := range byCode {
		res, err := q.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('stock_location', $1::text),
			    updated_by = COALESCE(NULLIF(current_setting('erp.actor', true), ''), updated_by),
			    updated_at = CURRENT_TIMESTAMP, version = version + 1
			WHERE id = ANY($2) AND `+ledgerHealWhere, schema), code, pq.Array(ids))
		if err != nil {
			return 0, 0, err
		}
		n, _ := res.RowsAffected()
		fixed += int(n)
	}
	return fixed, 0, nil
}
