package engines

import (
	"encoding/json"
	"fmt"

	"wholeops_erp/db"
)

// The "Discounts by type" report (346.3: "report needs to be bifurcated"):
// one row per paid till bill that had a discount, a column for each type the
// user named, and the totals under the table. A bill the Data Healer has not
// stamped yet (346.6) is worked out from what it keeps, so the report is whole
// before the heal is run.

func init() {
	cols := []ReportColumn{{Key: "date", Label: "Date"}, {Key: "bill", Label: "Bill", Type: "doclink"}, {Key: "source", Label: "Source"},
		{Key: "store", Label: "Store"}, {Key: "cashier", Label: "Cashier"}}
	for _, t := range DiscountTypes {
		cols = append(cols, ReportColumn{Key: t.Key, Label: t.Label, Total: true})
	}
	cols = append(cols, ReportColumn{Key: "total", Label: "Total", Total: true})
	RegisterReport(ReportDefinition{ID: "discount-types", Label: "Discounts by type", Category: "Sales",
		Params:  []ReportParam{{Key: "from", Label: "From", Type: "date"}, {Key: "to", Label: "To", Type: "date"}},
		Columns: cols,
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			return DiscountTypesReport(tenantID, params["from"], params["to"])
		}})
}

// DiscountTypesReport is the report's rows, newest first.
func DiscountTypesReport(tenantID, from, to string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	where, args := "", []interface{}{}
	if from != "" {
		args = append(args, from)
		where += fmt.Sprintf(" AND created_at >= public.erp_day_start($%d::date)", len(args))
	}
	if to != "" {
		args = append(args, to)
		where += fmt.Sprintf(" AND created_at < public.erp_day_start($%d::date + 1)", len(args))
	}
	// Only what BillDiscountTypes reads, and only bills that can have a
	// discount: stamped with one, or (not stamped) with offers, a lowered
	// price, a gift card or store credit, or points or a return's credit.
	// OMS bills (346.5) count only when stamped; a bill made before 346.5
	// kept no channel discount to split.
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, doctype, to_char(created_at, 'YYYY-MM-DD'), COALESCE(data->>'bill_number', ''), COALESCE(data->>'location', ''),
		       CASE WHEN doctype = 'POSCart' THEN COALESCE(created_by, '') ELSE '' END,
		       jsonb_strip_nulls(jsonb_build_object('discount_types', data->'discount_types', 'applied_offers', data->'applied_offers',
		           'item_discount', data->'item_discount', 'gift_card_tenders', data->'gift_card_tenders', 'allocation', data->'allocation'))::text
		  FROM %s.documents
		 WHERE deleted_at IS NULL%s AND (
		       (doctype = 'POSCart' AND status = 'Paid'
		        AND CASE WHEN jsonb_typeof(data->'discount_types') = 'object' THEN data->'discount_types' <> '{}'::jsonb
		            ELSE COALESCE((data->>'offer_discount')::numeric, 0) > 0 OR COALESCE((data->>'item_discount')::numeric, 0) > 0
		              OR jsonb_array_length(CASE WHEN jsonb_typeof(data->'gift_card_tenders') = 'array' THEN data->'gift_card_tenders' ELSE '[]'::jsonb END) > 0
		              OR (data->'allocation')::text LIKE '%%Loyalty Points%%' OR (data->'allocation')::text LIKE '%%Exchange Credit%%' END)
		    OR (doctype = 'OMSBill' AND status <> 'Cancelled'
		        AND jsonb_typeof(data->'discount_types') = 'object' AND data->'discount_types' <> '{}'::jsonb))
		 ORDER BY created_at DESC, id`, schema, where), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, doctype, day, bill, store, cashier, raw string
		if err := rows.Scan(&id, &doctype, &day, &bill, &store, &cashier, &raw); err != nil {
			return nil, err
		}
		var data map[string]interface{}
		if json.Unmarshal([]byte(raw), &data) != nil {
			continue
		}
		types := BillDiscountTypes(data)
		if len(types) == 0 {
			continue // a gift card paid it, nothing was discounted
		}
		source := "Till"
		if doctype == "OMSBill" {
			source = "OMS"
		}
		row := map[string]interface{}{"date": day, "bill": firstNonEmpty(bill, id), "bill_doctype": doctype, "bill_id": id,
			"source": source, "store": store, "cashier": cashier, "total": DiscountTypesTotal(types)}
		for _, t := range DiscountTypes {
			row[t.Key] = types[t.Key]
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
