package engines

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lib/pq"
)

// The discount-types heal (346.6). A bill posted since 346.2 keeps what each
// kind of discount took off it (data.discount_types); one posted before does
// not, so Bill History shows its offers as "Offers, not split". Run heal works
// each such bill's types out from what it does keep - its offers, item
// discount, allocation and tenders (BillDiscountTypes) - and stores them. No
// amount on the bill changes: this only names what was already taken off.

const healDiscountTypes = "discount-types"

// unsplitBillSQL is every posted till bill that has no discount types yet.
const unsplitBillSQL = `
	SELECT id, data::text FROM %s.documents
	 WHERE doctype = 'POSCart' AND deleted_at IS NULL AND data->>'payment_state' = 'Posted'
	   AND jsonb_typeof(data->'discount_types') IS DISTINCT FROM 'object'
	 ORDER BY id`

func discountTypesHeal() healDef {
	return healDef{
		ID: healDiscountTypes, Item: "346.6", Title: "Bill discounts by type", FieldLabel: "Becomes",
		Doctypes: []string{"POSCart"},
		ReadOnly: true,
		count:    countDiscountTypesHeal,
		records:  discountTypesHealRecords,
		check:    checkDiscountTypesTyped,
		apply:    applyDiscountTypesHeal,
	}
}

type unsplitBill struct {
	id, label string
	offers    float64
	types     map[string]float64
}

// unsplitBills reads every bill the heal would stamp, with its types worked out.
func unsplitBills(q healQuerier, schema string) ([]unsplitBill, error) {
	rows, err := q.Query(fmt.Sprintf(unsplitBillSQL, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []unsplitBill
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var d map[string]interface{}
		if json.Unmarshal([]byte(raw), &d) != nil {
			d = map[string]interface{}{}
		}
		out = append(out, unsplitBill{id: id, label: firstNonEmpty(strField(d, "bill_number"), id),
			offers: numFromInterface(d["offer_discount"]), types: BillDiscountTypes(d)})
	}
	return out, rows.Err()
}

func countDiscountTypesHeal(q healQuerier, schema string) (int, error) {
	var n int
	err := q.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM (`+unsplitBillSQL+`) b`, schema)).Scan(&n)
	return n, err
}

func discountTypesHealRecords(q healQuerier, schema string, limit int) ([]HealRecord, error) {
	bills, err := unsplitBills(q, schema)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(bills) > limit {
		bills = bills[:limit]
	}
	out := make([]HealRecord, 0, len(bills))
	for _, b := range bills {
		current := "No discount"
		if b.offers > 0 {
			current = fmt.Sprintf("Offers, not split %.2f", b.offers)
		}
		proposed := discountTypesText(b.types)
		if proposed == "" {
			proposed = "No discount"
		}
		out = append(out, HealRecord{Doctype: "POSCart", ID: b.id, Label: b.label, Current: current, Proposed: proposed})
	}
	return out, nil
}

// discountTypesText is a bill's types with an amount as one line, in the
// fixed order ("Coupon 40.00 · ..."); "" when there are none. The heal's
// Becomes column and the bill print (fields.discounts) both use it.
func discountTypesText(types map[string]float64) string {
	var parts []string
	for _, t := range DiscountTypes {
		if v := types[t.Key]; v > 0 {
			parts = append(parts, fmt.Sprintf("%s %.2f", t.Label, v))
		}
	}
	return strings.Join(parts, " · ")
}

func checkDiscountTypesTyped(r HealRecord, typed string) error {
	return &ValidationError{Code: "GLOBAL-0002", SubFor: "Becomes", Message: "This heal takes no typed value."}
}

// applyDiscountTypesHeal stamps the bills 500 at a time. A bill stamped since
// it was read (a second run) is left as it is.
func applyDiscountTypesHeal(q healQuerier, schema string, typed map[string]string) (fixed, typedUsed int, err error) {
	bills, err := unsplitBills(q, schema)
	if err != nil {
		return 0, 0, err
	}
	for start := 0; start < len(bills); start += 500 {
		end := start + 500
		if end > len(bills) {
			end = len(bills)
		}
		ids, bodies := make([]string, 0, end-start), make([]string, 0, end-start)
		for _, b := range bills[start:end] {
			body, err := json.Marshal(b.types)
			if err != nil {
				return 0, 0, err
			}
			ids, bodies = append(ids, b.id), append(bodies, string(body))
		}
		res, err := q.Exec(fmt.Sprintf(`
			UPDATE %s.documents d SET data = d.data || jsonb_build_object('discount_types', u.types::jsonb),
			       updated_at = CURRENT_TIMESTAMP, version = d.version + 1
			  FROM unnest($1::text[], $2::text[]) AS u(id, types)
			 WHERE d.doctype = 'POSCart' AND d.id = u.id
			   AND jsonb_typeof(d.data->'discount_types') IS DISTINCT FROM 'object'`, schema),
			pq.Array(ids), pq.Array(bodies))
		if err != nil {
			return 0, 0, err
		}
		n, _ := res.RowsAffected()
		fixed += int(n)
	}
	return fixed, 0, nil
}
