package engines

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/lib/pq"
)

// The stuck-order heal (332.10). Before ask 332, a store's reject released the
// line's stock and then, when that same store still showed the most stock,
// made no new task: the line stayed Reserved at the store that rejected it,
// with no reservation and no live task, and the order sat Released for good.
// Run heal puts each such line back to Pending with no store and the order on
// hold as Waiting for stock (ALLOCATION_FAILED), the state a reject leaves now;
// its retry, or the automatic one, then places it. Stock is not touched: the
// old reject already released it, and a line still holding a reservation is
// not this fault and is left alone.

const healOrderRoute = "order-route"

// strandedLineSQL is every line the old reject left behind, with its order.
const strandedLineSQL = `
	SELECT l.id, o.id, o.data::text
	  FROM %[1]s.documents l
	  JOIN %[1]s.documents o ON o.doctype = 'SalesOrder' AND o.deleted_at IS NULL
	   AND o.id = l.data->>'order_id' AND o.data->>'order_status' = 'Released'
	 WHERE l.doctype = 'SalesOrderLine' AND l.deleted_at IS NULL AND l.data->>'line_status' = 'Reserved'
	   AND EXISTS (SELECT 1 FROM %[1]s.documents t
	                WHERE t.doctype = 'FulfillmentTask' AND t.deleted_at IS NULL AND t.status = 'Rejected'
	                  AND t.data->>'order_id' = o.id AND t.data->>'location_code' = l.data->>'location_code'
	                  AND t.data->'items' @> jsonb_build_array(jsonb_build_object('line_id', l.id)))
	   AND NOT EXISTS (SELECT 1 FROM %[1]s.documents t
	                WHERE t.doctype = 'FulfillmentTask' AND t.deleted_at IS NULL
	                  AND t.status NOT IN ('Dispatched', 'Rejected', 'Cancelled')
	                  AND t.data->>'order_id' = o.id
	                  AND t.data->'items' @> jsonb_build_array(jsonb_build_object('line_id', l.id)))
	   AND NOT EXISTS (SELECT 1 FROM %[1]s.inventory_reservation r WHERE r.line_id = l.id)
	 ORDER BY o.id, l.id`

func orderRouteHeal() healDef {
	return healDef{
		ID: healOrderRoute, Item: "332.10", Title: "Orders stuck after a store reject", FieldLabel: "Becomes",
		ReadOnly: true,
		count:    countOrderRouteHeal,
		records:  orderRouteHealRecords,
		check:    checkOrderRouteTyped,
		apply:    applyOrderRouteHeal,
	}
}

type strandedOrder struct {
	id    string
	data  map[string]interface{}
	lines []string
}

// strandedOrders groups the stranded lines by order, in order id order.
func strandedOrders(q healQuerier, schema string) ([]strandedOrder, error) {
	rows, err := q.Query(fmt.Sprintf(strandedLineSQL, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []strandedOrder
	for rows.Next() {
		var lineID, orderID, raw string
		if err := rows.Scan(&lineID, &orderID, &raw); err != nil {
			return nil, err
		}
		if n := len(out); n > 0 && out[n-1].id == orderID {
			out[n-1].lines = append(out[n-1].lines, lineID)
			continue
		}
		var d map[string]interface{}
		if json.Unmarshal([]byte(raw), &d) != nil {
			d = map[string]interface{}{}
		}
		out = append(out, strandedOrder{id: orderID, data: d, lines: []string{lineID}})
	}
	return out, rows.Err()
}

func countOrderRouteHeal(q healQuerier, schema string) (int, error) {
	orders, err := strandedOrders(q, schema)
	return len(orders), err
}

func orderRouteHealRecords(q healQuerier, schema string, limit int) ([]HealRecord, error) {
	orders, err := strandedOrders(q, schema)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(orders) > limit {
		orders = orders[:limit]
	}
	out := make([]HealRecord, 0, len(orders))
	for _, o := range orders {
		out = append(out, HealRecord{Doctype: "SalesOrder", ID: o.id, Label: firstNonEmpty(strField(o.data, "code"), o.id),
			Current:  fmt.Sprintf("Released · %d line(s) on no pick task", len(o.lines)),
			Proposed: "Waiting for stock"})
	}
	return out, nil
}

func checkOrderRouteTyped(r HealRecord, typed string) error {
	return &ValidationError{Code: "GLOBAL-0002", SubFor: "Becomes", Message: "This heal takes no typed value."}
}

func applyOrderRouteHeal(q healQuerier, schema string, typed map[string]string) (fixed, typedUsed int, err error) {
	orders, err := strandedOrders(q, schema)
	if err != nil {
		return 0, 0, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, o := range orders {
		sort.Strings(o.lines)
		if _, err := q.Exec(fmt.Sprintf(`
			UPDATE %s.documents SET data = data || '{"line_status":"Pending","location_code":""}'::jsonb,
			       status = 'Pending', updated_at = CURRENT_TIMESTAMP, version = version + 1
			 WHERE doctype = 'SalesOrderLine' AND id = ANY($1)`, schema),
			pq.Array(o.lines)); err != nil {
			return 0, 0, err
		}
		o.data["order_status"] = "On Hold"
		o.data["hold_reason"] = HoldAllocationFailed
		o.data["hold_owner"] = ""
		o.data["hold_since"] = now
		o.data["route_note"] = "Stuck after a store reject; healed"
		o.data["hop_held"] = true // placed again, it goes back to Pick (332.9)
		body, err := json.Marshal(o.data)
		if err != nil {
			return 0, 0, err
		}
		if _, err := q.Exec(fmt.Sprintf(`
			UPDATE %s.documents SET data = $1, status = 'On Hold', updated_at = CURRENT_TIMESTAMP, version = version + 1
			 WHERE doctype = 'SalesOrder' AND id = $2 AND data->>'order_status' = 'Released'`, schema),
			body, o.id); err != nil {
			return 0, 0, err
		}
		fixed++
	}
	return fixed, 0, nil
}
