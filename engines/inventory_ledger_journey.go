package engines

import (
	"fmt"
	"log"

	"github.com/lib/pq"
	"wholeops_erp/db"
)

// Ask 467 (user, 2026-12-05): "Ledger will show entire products journey when
// it came to store when it went out txn name date +1,-1" and "Store Ledger
// will be barcode/Comb/Design wise". The Stock Ledger (R3078) takes one
// product as a barcode (the item's own or one in the barcode register), a
// combination (the Item's id or code) or a design (its family, by code or
// id), and names each line's transaction.

// ledgerProductClause is the SQL condition that keeps a ledger line whose
// item (col, an expression giving the line's item_id) is the product bind
// parameter n names. A design takes in every combination of it; a deleted
// item still matches, so its journey stays readable.
func ledgerProductClause(schema, col string, n int) string {
	return fmt.Sprintf(`(%[2]s = $%[3]d OR %[2]s IN (
		SELECT v.ref FROM %[1]s.documents d, LATERAL (VALUES (d.id), (d.data->>'code')) v(ref)
		 WHERE d.doctype = 'Item' AND v.ref IS NOT NULL
		   AND (d.id = $%[3]d OR d.data->>'code' = $%[3]d OR d.data->>'barcode' = $%[3]d
		        OR COALESCE(NULLIF(d.data->>'family', ''), d.data->>'parent_product_code') IN (
		            SELECT $%[3]d UNION ALL
		            SELECT r FROM %[1]s.documents f, LATERAL (VALUES (f.id), (f.data->>'code')) x(r)
		             WHERE f.doctype = 'ProductFamily' AND f.deleted_at IS NULL AND (f.id = $%[3]d OR f.data->>'code' = $%[3]d) AND r IS NOT NULL)
		        OR d.id IN (SELECT b.data->>'item' FROM %[1]s.documents b
		             WHERE b.doctype = 'ItemBarcode' AND b.deleted_at IS NULL AND (b.id = $%[3]d OR b.data->>'code' = $%[3]d)))))`,
		schema, col, n)
}

// ledgerTxnName is a ledger line's transaction as a person reads it: the
// Stock Locations › Transactions name where the voucher has one (Goods
// Receipt, POS Sale, Transfer In / Out ...), else its record type in words.
func ledgerTxnName(voucherType string, qty float64) string {
	if txn, _, _ := ledgerTxnRule(voucherType, qty); txn != "" {
		return txn
	}
	return humanizeDoctype(voucherType)
}

// addLedgerProductFacts names each row's transaction and adds its item's
// barcode and design, read once for the page.
func addLedgerProductFacts(schema string, rows []map[string]interface{}) {
	refs := []string{}
	seen := map[string]bool{}
	for _, r := range rows {
		r["txn_name"] = ledgerTxnName(fmt.Sprint(r["voucher_type"]), numFromInterface(r["qty"]))
		if id, _ := r["item_id"].(string); id != "" && !seen[id] {
			seen[id] = true
			refs = append(refs, id)
		}
	}
	if len(refs) == 0 {
		return
	}
	type facts struct{ barcode, family string }
	byRef := map[string]facts{}
	families := []string{}
	q, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'code', ''), COALESCE(data->>'barcode', ''),
		       COALESCE(NULLIF(data->>'family', ''), data->>'parent_product_code', '')
		FROM %s.documents WHERE doctype = 'Item' AND (id = ANY($1) OR data->>'code' = ANY($1))`, schema), pq.Array(refs))
	if err != nil {
		return
	}
	for q.Next() {
		var id, code string
		var f facts
		if q.Scan(&id, &code, &f.barcode, &f.family) != nil {
			continue
		}
		byRef[id] = f
		if code != "" {
			byRef[code] = f
		}
		if f.family != "" {
			families = append(families, f.family)
		}
	}
	if err := q.Err(); err != nil {
		log.Printf("addLedgerProductFacts: rows: %v", err)
	}
	q.Close()
	// A design is shown by its code, whether the item names it by code or id.
	design := map[string]string{}
	if len(families) > 0 {
		if fq, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(NULLIF(data->>'code', ''), id) FROM %s.documents
			WHERE doctype = 'ProductFamily' AND (id = ANY($1) OR data->>'code' = ANY($1))`, schema), pq.Array(families)); err == nil {
			for fq.Next() {
				var id, code string
				if fq.Scan(&id, &code) == nil {
					design[id], design[code] = code, code
				}
			}
			if err := fq.Err(); err != nil {
				log.Printf("addLedgerProductFacts: rows: %v", err)
			}
			fq.Close()
		}
	}
	for _, r := range rows {
		f := byRef[fmt.Sprint(r["item_id"])]
		r["barcode"] = f.barcode
		r["design"] = firstNonEmpty(design[f.family], f.family)
	}
}
