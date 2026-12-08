package engines

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"wholeops_erp/db"
)

// Ask 346.5 (user, 2026-11-29: "It can flow from oms also, Need to take care
// of that also. Myntra and ownwebsite/shopify will flow to oms"). An OMS bill
// keeps its discount by type, as a till bill does (346.2). A channel order's
// line keeps what the channel took off it and which kind of discount it was
// (346.7); the bill adds up the share of each line it ships. The line's
// unit_price is already net of that discount, so the bill's money is
// unchanged: this only names what was taken off.

// ChannelDiscountType maps what a channel calls a line's discount onto the
// discount types. One of the type keys is kept as sent. Anything else is a
// coupon when the order had a code typed at checkout, else an automatic offer
// on the item. Loyalty and return redemption are payments (346.D1), so a
// channel cannot book them as a discount.
func ChannelDiscountType(kind string, coupon bool) string {
	k := strings.ToLower(strings.TrimSpace(kind))
	switch k {
	case DiscountManualBill, DiscountManualItem, DiscountOfferBill, DiscountOfferItem, DiscountCoupon, DiscountVoucher:
		return k
	}
	if coupon {
		return DiscountCoupon
	}
	return DiscountOfferItem
}

// packageDiscountTypes is what each kind of discount took off the items in
// one package, from its order's lines. A SKU is read from its first line, the
// same line that prices it (orderLineUnitPrices).
func packageDiscountTypes(schema, orderID string, items []ShippingPackageLine) (map[string]float64, error) {
	out := map[string]float64{}
	if strings.TrimSpace(orderID) == "" || len(items) == 0 {
		return out, nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT data->>'sku', COALESCE(data->>'qty', '0'), COALESCE(data->>'discount', '0'), COALESCE(data->>'discount_type', ''),
		        CASE WHEN jsonb_typeof(data->'discount_types') = 'object' THEN (data->'discount_types')::text ELSE '{}' END
		   FROM %s.documents
		  WHERE doctype = 'SalesOrderLine' AND deleted_at IS NULL AND data->>'order_id' = $1
		  ORDER BY created_at, id`, schema), orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type lineDiscount struct {
		qty   float64
		kinds map[string]float64
	}
	bySKU := map[string]lineDiscount{}
	for rows.Next() {
		var sku, qty, discount, kind, kindsJSON string
		if err := rows.Scan(&sku, &qty, &discount, &kind, &kindsJSON); err != nil {
			return nil, err
		}
		if _, seen := bySKU[sku]; seen {
			continue
		}
		// A line with more than one kind keeps them in discount_types (346.7).
		var kinds map[string]float64
		_ = json.Unmarshal([]byte(kindsJSON), &kinds)
		if len(kinds) == 0 {
			kinds = map[string]float64{kind: numFromInterface(discount)}
		}
		bySKU[sku] = lineDiscount{qty: numFromInterface(qty), kinds: kinds}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	paise := map[string]int64{}
	for _, it := range items {
		l, ok := bySKU[it.SKU]
		if !ok || l.qty <= 0 || it.Qty <= 0 {
			continue
		}
		for kind, discount := range l.kinds {
			if discount > 0 {
				paise[ChannelDiscountType(kind, false)] += RupeesToPaise(discount * float64(it.Qty) / l.qty)
			}
		}
	}
	for k, p := range paise {
		if p > 0 {
			out[k] = PaiseToRupees(p)
		}
	}
	return out, nil
}

// connectorOrderLines turns a pulled order's lines into order lines that keep
// what the channel took off each one and which kind it was (346.7). A discount
// on the whole order is spread over the lines by value: a coupon when a code
// was typed, else the channel's offer on the bill.
func connectorOrderLines(o ConnectorOrder) []SalesOrderLineInput {
	code := strings.TrimSpace(o.CouponCode)
	lines := make([]SalesOrderLineInput, 0, len(o.Lines))
	for _, l := range o.Lines {
		in := SalesOrderLineInput{SKU: l.ChannelSKU, Qty: l.Quantity, UnitPrice: l.UnitPrice, OfferName: strings.TrimSpace(l.OfferName), ChannelLineID: l.ChannelLineID}
		addLineDiscount(&in, ChannelDiscountType(l.DiscountType, code != ""), l.Discount)
		lines = append(lines, in)
	}
	if o.OrderDiscount > 0 {
		kind := DiscountOfferBill
		if code != "" {
			kind = DiscountCoupon
		}
		spreadChannelOrderDiscount(lines, o.OrderDiscount, kind)
	}
	if code != "" {
		for i := range lines {
			if lines[i].Discounts[DiscountCoupon] > 0 {
				lines[i].CouponCode = code
			}
		}
	}
	return lines
}

// addLineDiscount adds what one kind of discount took off a whole line.
func addLineDiscount(l *SalesOrderLineInput, kind string, amount float64) {
	if amount = round2(amount); amount <= 0 {
		return
	}
	if l.Discounts == nil {
		l.Discounts = map[string]float64{}
	}
	l.Discounts[kind] = round2(l.Discounts[kind] + amount)
}

// spreadChannelOrderDiscount spreads a discount on the whole order over its
// lines by value, in paise so the shares add up to it exactly; the last line
// takes what is left. Each line's unit price drops by its share, so the order
// still totals what the buyer paid.
func spreadChannelOrderDiscount(lines []SalesOrderLineInput, amount float64, kind string) {
	total := RupeesToPaise(amount)
	var value int64
	last := -1
	for i, l := range lines {
		if l.Qty > 0 && l.UnitPrice > 0 {
			value += RupeesToPaise(l.UnitPrice * float64(l.Qty))
			last = i
		}
	}
	if total <= 0 || value <= 0 {
		return
	}
	if total > value {
		total = value
	}
	left := total
	for i := range lines {
		l := &lines[i]
		if l.Qty <= 0 || l.UnitPrice <= 0 {
			continue
		}
		lineValue := RupeesToPaise(l.UnitPrice * float64(l.Qty))
		share := total * lineValue / value
		if i == last {
			share = left
		}
		left -= share
		l.UnitPrice = round2(PaiseToRupees(lineValue-share) / float64(l.Qty))
		addLineDiscount(l, kind, PaiseToRupees(share))
	}
}

// stampLineDiscounts writes a channel line's discounts onto its SalesOrderLine
// document: discount is the whole line's, discount_type its largest kind (what
// a one-kind reader uses) and discount_types every kind (346.7).
func stampLineDiscounts(doc map[string]interface{}, l SalesOrderLineInput) {
	if name := strings.TrimSpace(l.OfferName); name != "" {
		doc["offer_name"] = name
	}
	if code := strings.TrimSpace(l.CouponCode); code != "" {
		doc["coupon_code"] = code
	}
	kinds := make([]string, 0, len(l.Discounts))
	var total int64
	for k, v := range l.Discounts {
		if v > 0 {
			kinds = append(kinds, k)
			total += RupeesToPaise(v)
		}
	}
	if len(kinds) == 0 {
		return
	}
	sort.Slice(kinds, func(i, j int) bool {
		if a, b := l.Discounts[kinds[i]], l.Discounts[kinds[j]]; a != b {
			return a > b
		}
		return kinds[i] < kinds[j]
	})
	types := make(map[string]interface{}, len(kinds))
	for _, k := range kinds {
		types[k] = round2(l.Discounts[k])
	}
	doc["discount"] = PaiseToRupees(total)
	doc["discount_type"] = kinds[0]
	doc["discount_types"] = types
}
