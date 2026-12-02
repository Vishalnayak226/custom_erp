package engines

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/lib/pq"
)

// The barcode-length heal (368.3). When a client or a category moves to 6- or
// 8-digit barcodes (368.1), Items made before keep their 13-digit generated
// EAN-13. Run heal gives each one the short code of its own counter number -
// "020" + 9-digit counter + check digit becomes the 6- or 8-digit code of the
// same counter, so no two Items can meet - and keeps the old code in the Item
// Barcode register (kind Additional), so a tag already on the shelf still
// scans as its Item.
//
// Only codes the generator made are touched: 13 digits starting "020", a
// right check digit and a counter of at most 999999. A code typed by hand,
// a code a short one would clash with, and an Item in a 13-digit category
// are left alone. The heal is Repeatable: the length can be changed again,
// so it waits whenever records need it and runs as often as asked.

const (
	healBarcodeLength = "barcode-length"
	// barcodeLengthHealIn is a live Item holding a generated EAN-13.
	barcodeLengthHealIn = `doctype = 'Item' AND deleted_at IS NULL AND data->>'barcode' ~ '^020[0-9]{10}$'`
)

func barcodeLengthHeal() healDef {
	return healDef{
		ID: healBarcodeLength, Item: "368.3", Title: "Barcode length", FieldLabel: "Barcode",
		Doctypes: []string{}, ReadOnly: true, Repeatable: true,
		count: func(q healQuerier, schema string) (int, error) {
			recs, _, err := barcodeLengthHealRecords(q, schema)
			return len(recs), err
		},
		records: func(q healQuerier, schema string, limit int) ([]HealRecord, error) {
			recs, _, err := barcodeLengthHealRecords(q, schema)
			if limit > 0 && len(recs) > limit {
				recs = recs[:limit]
			}
			return recs, err
		},
		check: func(HealRecord, string) error { return nil },
		apply: applyBarcodeLengthHeal,
	}
}

// generatedEANCounter is the counter number inside a generated EAN-13, or 0
// when code is not one, its check digit is wrong, or the number is too big
// for a short code.
func generatedEANCounter(code string) int {
	if len(code) != 13 || code[:3] != "020" || ValidateBarcodeCheckDigit(code) != nil {
		return 0
	}
	v, err := strconv.Atoi(code[3:12])
	if err != nil || v < 1 || v > shortBarcodeMaxSeq {
		return 0
	}
	return v
}

// barcodeLengthHealRecords is every Item the heal would shorten, in id order,
// with the Item code each belongs to (for its register row).
func barcodeLengthHealRecords(q healQuerier, schema string) ([]HealRecord, map[string]string, error) {
	cats, err := loadBarcodeCategories(q, schema)
	if err != nil {
		return nil, nil, err
	}
	client := clientBarcodeLength(schema)
	short := client != BarcodeLengthEAN13
	for _, n := range cats.length {
		short = short || (n > 0 && n != BarcodeLengthEAN13)
	}
	if !short {
		return nil, nil, nil // nothing anywhere is shorter than 13: no Item scan
	}
	rows, err := q.Query(fmt.Sprintf(`SELECT id, data::text FROM %s.documents WHERE `+barcodeLengthHealIn+` ORDER BY id`, schema))
	if err != nil {
		return nil, nil, err
	}
	var recs []HealRecord
	itemCodes := map[string]string{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return nil, nil, err
		}
		var d map[string]interface{}
		if json.Unmarshal([]byte(raw), &d) != nil {
			continue
		}
		old := strField(d, "barcode")
		counter := generatedEANCounter(old)
		if counter == 0 {
			continue
		}
		length := cats.lengthOf(pimString(d["category"]))
		if length == 0 {
			length = client
		}
		if length == BarcodeLengthEAN13 {
			continue
		}
		proposed, err := shortBarcode(strconv.Itoa(counter), length)
		if err != nil {
			continue
		}
		recs = append(recs, HealRecord{Doctype: "Item", ID: id, Label: itemAliasHealLabel(d, id), Current: old, Proposed: proposed})
		itemCodes[id] = strField(d, "code")
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(recs) == 0 {
		return nil, nil, nil
	}
	taken, err := barcodesTaken(q, schema, recs)
	if err != nil {
		return nil, nil, err
	}
	out := recs[:0] // still in id order
	seen := map[string]bool{}
	for _, r := range recs {
		blocked := seen[r.Proposed] // two Items holding one old code: the first keeps it
		for _, owner := range taken[r.Proposed] {
			blocked = blocked || owner != r.ID
		}
		if blocked {
			continue // the short code already names something else: left as it is
		}
		seen[r.Proposed] = true
		out = append(out, r)
	}
	return out, itemCodes, nil
}

// barcodesTaken maps each proposed code already used - as an Item's id, code
// or barcode, or a registered barcode - to the Items that use it ("" for a
// register row with no Item).
func barcodesTaken(q healQuerier, schema string, recs []HealRecord) (map[string][]string, error) {
	codes := make([]string, 0, len(recs))
	for _, r := range recs {
		codes = append(codes, r.Proposed)
	}
	rows, err := q.Query(fmt.Sprintf(`SELECT x.v, CASE WHEN d.doctype = 'Item' THEN d.id ELSE COALESCE(d.data->>'item', '') END
		FROM %s.documents d
		CROSS JOIN LATERAL (VALUES (d.id), (d.data->>'code'), (CASE WHEN d.doctype = 'Item' THEN d.data->>'barcode' END)) AS x(v)
		WHERE d.deleted_at IS NULL AND d.doctype IN ('Item', 'ItemBarcode') AND x.v = ANY($1::text[])`, schema), pq.Array(codes))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	taken := map[string][]string{}
	for rows.Next() {
		var code, owner string
		if err := rows.Scan(&code, &owner); err != nil {
			return nil, err
		}
		taken[code] = append(taken[code], owner)
	}
	return taken, rows.Err()
}

func applyBarcodeLengthHeal(q healQuerier, schema string, _ map[string]string) (fixed, typedUsed int, err error) {
	recs, itemCodes, err := barcodeLengthHealRecords(q, schema)
	if err != nil || len(recs) == 0 {
		return 0, 0, err
	}
	ids, olds, news := make([]string, 0, len(recs)), make([]string, 0, len(recs)), make([]string, 0, len(recs))
	regIDs, regData := make([]string, 0, len(recs)), make([]string, 0, len(recs))
	for _, r := range recs {
		ids, olds, news = append(ids, r.ID), append(olds, r.Current), append(news, r.Proposed)
		data, _ := json.Marshal(map[string]interface{}{
			"code": r.Current, "item": r.ID, "item_code": itemCodes[r.ID], "kind": "Additional", "status": "Active",
		})
		// Namespaced: a document id is shared by every record type in a client.
		regIDs, regData = append(regIDs, r.ID+"::"+r.Current), append(regData, string(data))
	}
	res, err := q.Exec(fmt.Sprintf(`UPDATE %s.documents d
		SET data = jsonb_set(d.data, '{barcode}', to_jsonb(u.code)), updated_at = CURRENT_TIMESTAMP, version = d.version + 1
		FROM unnest($1::text[], $2::text[], $3::text[]) AS u(id, old, code)
		WHERE d.id = u.id AND d.doctype = 'Item' AND d.deleted_at IS NULL AND d.data->>'barcode' = u.old`, schema),
		pq.Array(ids), pq.Array(olds), pq.Array(news))
	if err != nil {
		return 0, 0, err
	}
	if _, err := q.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by)
		SELECT r.id, 'ItemBarcode', r.data::jsonb, 'Active', 'system' FROM unnest($1::text[], $2::text[]) AS r(id, data)
		ON CONFLICT (id) DO NOTHING`, schema), pq.Array(regIDs), pq.Array(regData)); err != nil {
		return 0, 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), 0, nil
}
