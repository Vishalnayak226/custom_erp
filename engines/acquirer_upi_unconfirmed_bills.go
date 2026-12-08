package engines

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// UPI bills not confirmed (384.1, ask 384). A till UPI bill is paid on the
// customer's word - the QR (185.1) and the UTR the cashier keys - until the
// provider's statement lists that payment (185.2). The statement matcher
// checks each statement row against a bill; this report checks the other
// way: each UPI payment on a till bill, on a day a loaded statement covers
// for its store, that no statement row confirms - no UTR keyed, a UTR no
// statement has, a statement amount that differs, or a UTR another bill
// also carries (one real payment shown for two bills).
//
// A store's covered days run from the first to the last payment day of the
// statement rows already matched to its bills, so a store whose provider's
// statements are not loaded, and days after the latest statement, list
// nothing.

func init() {
	RegisterReport(ReportDefinition{ID: "upi-bills-not-confirmed", Label: "UPI bills not confirmed", Category: "Finance",
		Params: []ReportParam{{Key: "from", Label: "From", Type: "date"}, {Key: "to", Label: "To", Type: "date"}},
		Columns: []ReportColumn{{Key: "date", Label: "Date"}, {Key: "bill", Label: "Bill", Type: "doclink"}, {Key: "store", Label: "Store"},
			{Key: "cashier", Label: "Cashier"}, {Key: "upi_ref", Label: "UPI ref"}, {Key: "amount", Label: "UPI amount", Total: true},
			{Key: "reason", Label: "Check"}},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			return UPIBillsNotConfirmed(tenantID, params["from"], params["to"])
		}})
}

// upiCoveredDays is each store's first and last day a matched statement row covers.
func upiCoveredDays(schema string) (map[string][2]string, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(c.data->>'location', ''), min(s.day), max(s.day)
		  FROM (SELECT data->>'bill' AS bill, COALESCE(NULLIF(data->>'sales_date', ''), data->>'settlement_date', '') AS day
		          FROM %[1]s.documents
		         WHERE doctype = $1 AND deleted_at IS NULL
		           AND COALESCE(data->>'payment_ref', '') <> '' AND COALESCE(data->>'bill', '') <> '') s
		  JOIN %[1]s.documents c ON c.id = s.bill AND c.doctype = 'POSCart'
		 WHERE s.day ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'
		 GROUP BY 1`, schema), AcquirerSettlementDoctype)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][2]string{}
	for rows.Next() {
		var store, first, last string
		if err := rows.Scan(&store, &first, &last); err != nil {
			return nil, err
		}
		out[store] = [2]string{first, last}
	}
	return out, rows.Err()
}

// UPIBillsNotConfirmed is the report's rows, newest first: one per UPI
// payment on a till bill that no statement row confirms.
func UPIBillsNotConfirmed(tenantID, from, to string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	out := []map[string]interface{}{}
	cover, err := upiCoveredDays(schema)
	if err != nil {
		return nil, err
	}
	lo, hi := "", ""
	for _, w := range cover {
		if lo == "" || w[0] < lo {
			lo = w[0]
		}
		if w[1] > hi {
			hi = w[1]
		}
	}
	if from = strings.TrimSpace(from); from > lo {
		lo = from
	}
	if to = strings.TrimSpace(to); to != "" && to < hi {
		hi = to
	}
	if lo == "" || lo > hi {
		return out, nil // no statement loaded yet, or none covers the days asked
	}

	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, to_char(public.erp_local_date(created_at), 'YYYY-MM-DD'), COALESCE(data->>'bill_number', ''),
		       COALESCE(data->>'location', ''), COALESCE(created_by, ''),
		       jsonb_strip_nulls(jsonb_build_object('payment_mode', data->'payment_mode', 'payment_reference', data->'payment_reference',
		           'tenders', data->'tenders', 'allocation', data->'allocation'))::text
		  FROM %s.documents
		 WHERE doctype = 'POSCart' AND status = 'Paid' AND deleted_at IS NULL
		   AND created_at >= public.erp_day_start($1::date) AND created_at < public.erp_day_start($2::date + 1)
		   AND (data->>'payment_mode' = 'UPI' OR data->'tenders' @> '[{"mode":"UPI"}]'::jsonb)
		 ORDER BY created_at DESC, id`, schema), lo, hi)
	if err != nil {
		return nil, err
	}
	type billPart struct {
		id, day, number, store, cashier string
		part                            upiPart
	}
	var parts []billPart
	refBills := map[string][]string{} // a UPI ref and the bills that carry it
	number := map[string]string{}
	for rows.Next() {
		var p billPart
		var raw string
		if err := rows.Scan(&p.id, &p.day, &p.number, &p.store, &p.cashier, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		var d map[string]interface{}
		if json.Unmarshal([]byte(raw), &d) != nil {
			continue
		}
		number[p.id] = firstNonEmpty(p.number, p.id)
		w, covered := cover[p.store]
		covered = covered && p.day >= w[0] && p.day <= w[1]
		for _, part := range cartUPIParts(d) {
			if part.amount <= 0.005 {
				continue // the Payment Mode part of a bill its split UPI parts paid
			}
			if part.ref != "" && (len(refBills[part.ref]) == 0 || refBills[part.ref][len(refBills[part.ref])-1] != p.id) {
				refBills[part.ref] = append(refBills[part.ref], p.id)
			}
			if covered {
				p.part = part
				parts = append(parts, p)
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// What the statements say for each ref: the first row's amount.
	stated := map[string]float64{}
	if len(refBills) > 0 {
		refs := make([]string, 0, len(refBills))
		for r := range refBills {
			refs = append(refs, r)
		}
		sort.Strings(refs)
		srows, err := db.DB.Query(fmt.Sprintf(`SELECT upper(btrim(data->>'payment_ref')), data FROM %s.documents
			WHERE doctype = $1 AND deleted_at IS NULL AND upper(btrim(COALESCE(data->>'payment_ref', ''))) = ANY($2::text[])
			ORDER BY created_at, id`, schema), AcquirerSettlementDoctype, pq.Array(refs))
		if err != nil {
			return nil, err
		}
		for srows.Next() {
			var ref string
			var raw []byte
			if err := srows.Scan(&ref, &raw); err != nil {
				srows.Close()
				return nil, err
			}
			var d map[string]interface{}
			if _, seen := stated[ref]; seen || json.Unmarshal(raw, &d) != nil {
				continue
			}
			amount := numFromInterface(d["gross"])
			if amount <= 0 {
				amount = round2(rowNet(d) + numFromInterface(d["fee"]))
			}
			stated[ref] = amount
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return nil, err
		}
	}

	for _, p := range parts {
		ref, reason := p.part.ref, ""
		if ref == "" {
			reason = "no UPI ref keyed"
		} else if bills := refBills[ref]; len(bills) > 1 {
			other := bills[0]
			if other == p.id {
				other = bills[1]
			}
			reason = "the same UPI ref is on bill " + number[other]
		} else if amount, ok := stated[ref]; !ok {
			reason = "no statement has this UPI ref"
		} else if math.Abs(amount-p.part.amount) > 0.005 {
			reason = fmt.Sprintf("the statement says %.2f", amount)
		}
		if reason == "" {
			continue
		}
		out = append(out, map[string]interface{}{"date": p.day, "bill": number[p.id], "bill_doctype": "POSCart", "bill_id": p.id,
			"store": p.store, "cashier": p.cashier, "upi_ref": ref, "amount": p.part.amount, "reason": reason})
	}
	return out, nil
}
