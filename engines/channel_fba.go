package engines

// 402.9: FBA stock. Amazon keeps FBA stock in its own warehouse and ships
// those orders itself, so an FBA sale must not take stock from a store. An
// Amazon channel names its FBA location (Channel.fba_location), a stock
// location that stands for Amazon's warehouse:
//   - stock sent to FBA is a transfer to it (the transfer screens, nothing new);
//   - an order Amazon ships itself is reserved there, released, dispatched and
//     closed in one go (stock out and COGS at that location, no pick or pack),
//     and Amazon is told nothing, since it shipped it;
//   - when the FBA location lacks the stock, the order waits on hold, and its
//     release (by hand, or the backorder retry) looks only there;
//   - no other order is placed there (withoutFBALocations).
// A channel with no FBA location keeps the old rule: the order is not taken in.

import (
	"fmt"
	"time"

	"wholeops_erp/db"
)

// importFBAOrder takes in an order Amazon ships from its own warehouse, at the
// channel's FBA location, and books it shipped.
func importFBAOrder(tenantID, schema, channelCode string, cfg ChannelRuntimeConfig, o ConnectorOrder) (string, error) {
	location := ResolveFacilityCode(schema, cfg.FBALocation)
	orderID, err := ImportChannelSalesOrder(tenantID, ChannelOrderInput{Channel: channelCode, ChannelOrderID: o.ChannelOrderID, CustomerName: o.CustomerName, CustomerPhone: o.CustomerPhone, ShippingAddress: o.ShippingAddress, ShippingState: o.ShippingState, PaymentStatus: o.PaymentStatus, PreferredLocation: location, NoSplit: true, Lines: connectorOrderLines(o)})
	if err != nil {
		return "", err
	}
	fields := map[string]interface{}{"fba_location": location}
	if o.MarketplaceInvoiceNo != "" {
		fields["marketplace_invoice_no"] = o.MarketplaceInvoiceNo
	}
	if err := mergeSalesOrderData(schema, orderID, fields); err != nil {
		return "", err
	}
	if err := shipFBAOrder(tenantID, schema, orderID); err != nil {
		return "", fmt.Errorf("FBA order %s taken in but not booked as shipped from %s: %v", o.ChannelOrderID, location, err)
	}
	return "imported", nil
}

// shipFBAOrder books an FBA order reserved at its FBA location as shipped from
// there. An order still on hold (the location lacks the stock) or already
// shipped is left as it is, so calling it again changes nothing.
func shipFBAOrder(tenantID, schema, orderID string) error {
	_, order, err := fetchSalesOrder(tenantID, orderID)
	if err != nil {
		return err
	}
	switch strField(order, "order_status") {
	case "Reserved":
		if _, _, err := ReleaseOrderToFulfillment(tenantID, orderID, "system"); err != nil {
			return err
		}
		// Amazon accepted it itself; there is nothing to tell it.
		if err := mergeSalesOrderData(schema, orderID, map[string]interface{}{
			"acceptance_status": AcceptanceAccepted, "accepted_by": "system", "accepted_at": time.Now().UTC().Format(time.RFC3339),
		}); err != nil {
			return err
		}
	case OrderStatusReleased:
	default:
		return nil
	}
	tasks, err := pickupLiveTasks(db.DB, schema, orderID)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.status == "Dispatched" {
			continue
		}
		if err := TransitionTaskStatus(tenantID, t.id, "Dispatched"); err != nil {
			return err
		}
	}
	return evaluateOrderShipmentClosure(tenantID, schema, orderID, "system")
}

// fbaLocationPlan places every line at the FBA location, or returns nil when
// it lacks the stock for any of them.
func fbaLocationPlan(schema, location string, lines []SalesOrderLineInput) (*AllocationPlan, error) {
	items := make([]map[string]interface{}, 0, len(lines))
	for _, line := range lines {
		items = append(items, map[string]interface{}{"sku": line.SKU, "qty": line.Qty})
	}
	candidates, err := qualifyingLocations(schema, items)
	if err != nil {
		return nil, err
	}
	for _, c := range candidates {
		if c.code == location {
			return uniformPlan(location, "FBA Location", len(lines)), nil
		}
	}
	return nil, nil
}

// withoutFBALocations adds every channel's FBA location to exclude, by record
// id and by code: Amazon holds that stock, so no other order is placed there.
// The caller's map is never changed.
func withoutFBALocations(schema string, exclude map[string]bool) (map[string]bool, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT DISTINCT c.data->>'fba_location', COALESCE(l.data->>'code', '')
		FROM %[1]s.documents c
		LEFT JOIN %[1]s.documents l ON l.doctype = 'Location' AND l.id = c.data->>'fba_location' AND l.deleted_at IS NULL
		WHERE c.doctype = 'Channel' AND c.deleted_at IS NULL AND COALESCE(c.data->>'fba_location', '') <> ''`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var fba []string
	for rows.Next() {
		var id, code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, err
		}
		fba = append(fba, id)
		if code != "" {
			fba = append(fba, code)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(fba) == 0 {
		return exclude, nil
	}
	out := make(map[string]bool, len(exclude)+len(fba))
	for k, v := range exclude {
		out[k] = v
	}
	for _, loc := range fba {
		out[loc] = true
	}
	return out, nil
}
