package engines

import "fmt"

// 500.3: designs received before PIM's Products list existed join it
// through one Heal (Settings > Data Healer), never at deploy. A design a
// receipt posted after the change joins by itself (addPIMProductsFromReceipt,
// engines/pim_products.go).

const healPIMProducts = "pim-products-from-grns"

// pimReceivedDesignsSQL is every design a posted receipt brought in (a GRN
// line in the stock ledger) that is not on the Products list yet, with the
// first receipt that brought it.
const pimReceivedDesignsSQL = `SELECT i.data->>'family' AS design, MIN(sle.data->>'voucher_id') AS grn
	FROM %[1]s.documents sle
	JOIN %[1]s.documents i ON i.doctype = 'Item' AND i.id = sle.data->>'item_id' AND i.deleted_at IS NULL
	WHERE sle.doctype = 'StockLedgerEntry' AND sle.data->>'voucher_type' = 'GRN' AND COALESCE(i.data->>'family', '') <> ''
	  AND EXISTS (SELECT 1 FROM %[1]s.documents f WHERE f.doctype = 'ProductFamily' AND f.deleted_at IS NULL
	              AND (f.id = i.data->>'family' OR f.data->>'code' = i.data->>'family'))
	  AND NOT EXISTS (SELECT 1 FROM %[1]s.pim_products p WHERE p.design = i.data->>'family')
	GROUP BY 1`

func pimProductsHeal() healDef {
	return healDef{
		ID: healPIMProducts, Item: "500.3", Title: "Received designs join PIM's Products list", FieldLabel: "Becomes",
		Doctypes: []string{},
		ReadOnly: true,
		count: func(q healQuerier, schema string) (int, error) {
			var n int
			err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM (`+pimReceivedDesignsSQL+`) s`, schema)).Scan(&n)
			return n, err
		},
		records: func(q healQuerier, schema string, limit int) ([]HealRecord, error) {
			rows, err := q.Query(fmt.Sprintf(`SELECT s.design, s.grn, COALESCE(f.data->>'name', '') FROM (`+pimReceivedDesignsSQL+`) s
				LEFT JOIN %[1]s.documents f ON f.doctype = 'ProductFamily' AND f.id = s.design AND f.deleted_at IS NULL
				ORDER BY s.design LIMIT %[2]d`, schema, limit))
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			out := []HealRecord{}
			for rows.Next() {
				var design, grn, name string
				if err := rows.Scan(&design, &grn, &name); err != nil {
					return nil, err
				}
				label := design
				if name != "" {
					label += " · " + name
				}
				out = append(out, HealRecord{Doctype: "ProductFamily", ID: design, Label: label, Current: "Received on " + grn, Proposed: "On the Products list"})
			}
			return out, rows.Err()
		},
		check: func(r HealRecord, typed string) error {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: "Becomes", Message: "This heal takes no typed value."}
		},
		apply: func(q healQuerier, schema string, typed map[string]string) (int, int, error) {
			res, err := q.Exec(fmt.Sprintf(`INSERT INTO %[1]s.pim_products (design, source, grn, entered_by)
				SELECT design, 'Heal', grn, 'data_healer' FROM (`+pimReceivedDesignsSQL+`) s
				ON CONFLICT (design) DO NOTHING`, schema))
			if err != nil {
				return 0, 0, err
			}
			n, _ := res.RowsAffected()
			return int(n), 0, nil
		},
	}
}
