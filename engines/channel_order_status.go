package engines

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"time"

	"wholeops_erp/db"
)

// Ask 402.1 (user, 2026-12-01: "I want code ready only connector should be
// plugged to sync"). What happens to a connector channel's order after it is
// pulled, for every channel the connector SDK drives (Amazon, Flipkart,
// Myntra and the partner channels). Shopify keeps its own path
// (shopify_sync.go, 99.5-99.6); everything here skips a Shopify channel.
//
//   cancelled   a cancellation the channel sends is never imported; an
//               order already in is cancelled, or waits in the Channel
//               changes queue when it can no longer be.
//   shipped     each dispatched task goes back once, with its carrier,
//               tracking and the channel's own line ids (Amazon refuses a
//               shipment confirmation without its orderItemId).

const (
	channelOrderActor      = "channel-sync"
	channelShipmentJobType = "channel.shipment"
	channelShipPushField   = "channel_ship_push"
)

func init() {
	RegisterJobHandler(channelShipmentJobType, pushChannelShipmentJob)
}

// applyChannelCancellation cancels the OMS order made from a channel order
// the channel has since cancelled. An order never imported needs nothing.
// It reports what it did, as Shopify's change does.
func applyChannelCancellation(tenantID, schema, channel, channelOrderID string) (string, error) {
	var orderID, status, pending string
	err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT d.id, COALESCE(d.data->>'order_status', d.status, ''), COALESCE(d.data->>'channel_change_pending', '')
		  FROM %s.channel_order_mapping m JOIN %s.documents d ON d.id = m.order_id AND d.doctype = 'SalesOrder' AND d.deleted_at IS NULL
		 WHERE m.channel = $1 AND m.channel_order_id = $2`, schema, schema), channel, channelOrderID).Scan(&orderID, &status, &pending)
	if err == sql.ErrNoRows {
		return "not imported", nil
	}
	if err != nil {
		return "", err
	}
	if status == "Cancelled" {
		return "already cancelled", nil
	}
	markPending := func(what string) (string, error) {
		if pending == what {
			return "already waiting", nil
		}
		return "to the Channel changes queue", mergeSalesOrderData(schema, orderID, map[string]interface{}{"channel_change_pending": what})
	}
	reason := shopifyCancelReason(schema) // any active Cancellation reason, the customer one first
	if reason == "" {
		return markPending("cancelled in " + channel + " - no active Cancellation reason code to cancel it with")
	}
	if err := CancelOrder(tenantID, orderID, reason, channelOrderActor); err != nil {
		return markPending("cancelled in " + channel + ", but here it could not be: " + err.Error())
	}
	if pending != "" { // an earlier try that waited is done now
		_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data - 'channel_change_pending', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $1`, schema), orderID)
	}
	return "cancelled", nil
}

// queueChannelShipments sends each dispatched task of a connector channel's
// order back to its channel once (the job key is the task), with the
// booking's carrier and tracking. It is called whenever an order's dispatch
// count changes, so a split order sends each package as it goes.
func queueChannelShipments(tenantID, schema, orderID string) {
	var channel, ref, fba string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'channel', ''), COALESCE(data->>'channel_order_id', ''), COALESCE(data->>'fba_location', '') FROM %s.documents WHERE doctype = 'SalesOrder' AND id = $1`, schema), orderID).Scan(&channel, &ref, &fba)
	// 402.9: Amazon shipped an FBA order itself, so it is told nothing.
	if channel == "" || ref == "" || fba != "" || isShopifyChannel(tenantID, channel) {
		return
	}
	cfg, err := LoadChannelRuntimeConfig(tenantID, channel)
	if err != nil {
		return // no connector channel (Manual, own website, a file channel)
	}
	connector, err := ResolveOmnichannelConnector(cfg.Platform)
	if err != nil || !connector.Descriptor().PushStatus {
		return
	}
	if has, _ := HasChannelCredential(tenantID, channel); !has {
		return // run on files: its dispatch sheet carries the shipments (402.4)
	}
	lineIDs, err := channelLineIDs(schema, orderID)
	if err != nil {
		LogSystemError(tenantID, "", "WARN", "channel.shipment", fmt.Sprintf("order %s: lines not read: %v", orderID, err), "")
		return
	}
	// Each task's place among the order's tasks is its package number; it
	// does not change as later tasks dispatch.
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT t.id, t.package_no, COALESCE(t.data->'items', '[]'::jsonb)::text,
		COALESCE(b.data->>'carrier', ''), COALESCE(NULLIF(b.data->>'tracking_number', ''), b.data->>'awb_number', '')
		FROM (SELECT id, status, data, ROW_NUMBER() OVER (ORDER BY created_at, id) AS package_no FROM %s.documents
		       WHERE doctype = 'FulfillmentTask' AND deleted_at IS NULL AND data->>'order_id' = $1) t
		%s
		WHERE t.status = 'Dispatched'`, schema, channelBookingLateral(schema)), orderID)
	if err != nil {
		LogSystemError(tenantID, "", "WARN", "channel.shipment", fmt.Sprintf("order %s: tasks not read: %v", orderID, err), "")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var taskID, itemsRaw, carrier, tracking string
		var packageNo int
		if rows.Scan(&taskID, &packageNo, &itemsRaw, &carrier, &tracking) != nil {
			continue
		}
		if carrier == EasyShipCarrier {
			continue // 402.5: Amazon marks an Easy Ship parcel shipped itself, at pickup
		}
		var taskLines []struct {
			SKU string  `json:"sku"`
			Qty float64 `json:"qty"`
		}
		_ = json.Unmarshal([]byte(itemsRaw), &taskLines)
		items := channelShipmentItems(lineIDs, taskLines)
		raw, _ := json.Marshal(items)
		payload := map[string]interface{}{"tenant_id": tenantID, "channel": channel, "order_id": orderID, "channel_order_id": ref,
			"task_id": taskID, "package_number": strconv.Itoa(packageNo), "carrier": carrier, "tracking": tracking, "items": string(raw)}
		if _, err := EnqueueJob(tenantID, channelShipmentJobType, payload, "channel:"+orderID+":ship:"+taskID); err != nil {
			LogSystemError(tenantID, "", "WARN", "channel.shipment", fmt.Sprintf("order %s: shipment %s not queued: %v", orderID, taskID, err), "")
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("queueChannelShipments: rows: %v", err)
	}
}

// channelOrderLine is one order line as the shipment needs it.
type channelOrderLine struct {
	sku, lineID string
	qty         int
}

// channelLineIDs reads an order's lines in order, with the channel's id for
// each (402.1).
func channelLineIDs(schema, orderID string) ([]channelOrderLine, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT COALESCE(data->>'sku', ''), COALESCE(data->>'channel_line_id', ''), COALESCE(data->>'qty', '0')
		FROM %s.documents WHERE doctype = 'SalesOrderLine' AND deleted_at IS NULL AND data->>'order_id' = $1
		  AND COALESCE(data->>'line_status', '') <> 'Cancelled' ORDER BY created_at, id`, schema), orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []channelOrderLine
	for rows.Next() {
		var l channelOrderLine
		var qty string
		if err := rows.Scan(&l.sku, &l.lineID, &qty); err != nil {
			return nil, err
		}
		l.qty = int(numFromInterface(qty))
		out = append(out, l)
	}
	return out, rows.Err()
}

// channelShipmentItems names a task's shipped quantities by the channel's
// line ids. A SKU on two lines fills the first before the second; a line the
// channel sent no id for is named by its SKU, as the partner channels expect.
func channelShipmentItems(lines []channelOrderLine, shipped []struct {
	SKU string  `json:"sku"`
	Qty float64 `json:"qty"`
}) []ConnectorStatusLine {
	left := make([]int, len(lines))
	for i, l := range lines {
		left[i] = l.qty
	}
	var out []ConnectorStatusLine
	for _, s := range shipped {
		want := int(s.Qty)
		if s.SKU == "" || want <= 0 {
			continue
		}
		for i, l := range lines {
			if want == 0 {
				break
			}
			if l.sku != s.SKU || left[i] <= 0 {
				continue
			}
			take := want
			if take > left[i] {
				take = left[i]
			}
			left[i] -= take
			want -= take
			out = append(out, ConnectorStatusLine{OrderItemID: firstNonEmpty(l.lineID, l.sku), Quantity: take})
		}
		if want > 0 { // more shipped than ordered under that SKU: the channel decides
			out = append(out, ConnectorStatusLine{OrderItemID: s.SKU, Quantity: want})
		}
	}
	return out
}

// pushChannelShipmentJob is the job: sent, simulated (a sandbox client, or
// outside calls off) or retried by the runner. The order keeps the last
// attempt on channel_ship_push, which the order screen shows.
func pushChannelShipmentJob(ctx context.Context, schema string, job Job) (map[string]interface{}, error) {
	str := func(k string) string { v, _ := job.Payload[k].(string); return v }
	tenantID, orderID := str("tenant_id"), str("order_id")
	record := func(status, detail string) {
		_ = mergeSalesOrderData(schema, orderID, map[string]interface{}{channelShipPushField: map[string]interface{}{
			"task_id": str("task_id"), "tracking": str("tracking"), "status": status, "error": detail,
			"at": time.Now().UTC().Format(time.RFC3339), "attempts": job.Attempts + 1}})
	}
	ok, reason := OutsideCallsAllowed(schema) // 49.8.7a
	if sandbox, _ := IsSandboxSchema(schema); sandbox || !ok {
		record("Simulated", firstNonEmpty(reason, "a sandbox client")+" - nothing was sent")
		return map[string]interface{}{"simulated": true}, nil
	}
	var items []ConnectorStatusLine
	_ = json.Unmarshal([]byte(str("items")), &items)
	pkg, _ := strconv.Atoi(str("package_number"))
	err := PushChannelOrderStatus(ctx, tenantID, str("channel"), ConnectorStatusUpdate{ChannelOrderID: str("channel_order_id"), Status: "Shipped",
		Carrier: str("carrier"), TrackingNumber: str("tracking"), Items: items, PackageNumber: pkg})
	if err != nil {
		record("Failed", err.Error())
		return nil, err
	}
	record("Sent", "")
	return map[string]interface{}{"sent": true}, nil
}

// HoldBuyerCancel holds a channel order whose buyer asked the marketplace to
// cancel it (402.14), so it is not packed. The marketplace's cancellation
// then cancels it here (402.1); a person who decides to ship it releases it.
const HoldBuyerCancel = "BUYER_CANCEL"

// holdForBuyerCancel holds an order once for its buyer's cancel request. An
// order already shipped or cancelled is left alone. One on a credit or
// floor-rate hold, or already with the warehouse, keeps its state and only
// carries the request, which its order page shows. A released hold is not
// placed again by the next pull.
func holdForBuyerCancel(tenantID, schema, orderID, reason string) error {
	_, data, err := fetchSalesOrder(tenantID, orderID)
	if err != nil {
		return err
	}
	status := strField(data, "order_status")
	for _, t := range terminalOrderStatuses {
		if status == t {
			return nil
		}
	}
	if strField(data, "buyer_cancel_held_at") != "" {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	fields := map[string]interface{}{"buyer_cancel_reason": reason}
	if strField(data, "buyer_cancel_requested_at") == "" {
		fields["buyer_cancel_requested_at"] = now
	}
	held := strField(data, "hold_reason")
	if (status == "On Hold" && (held == HoldCredit || held == HoldMargin)) || orderMutationAllowed(tenantID, status, "Hold") != nil {
		return mergeSalesOrderData(schema, orderID, fields)
	}
	fields["order_status"] = "On Hold"
	fields["hold_reason"] = HoldBuyerCancel
	fields["hold_owner"] = ""
	fields["hold_since"] = now
	fields["buyer_cancel_held_at"] = now
	if err := mergeSalesOrderData(schema, orderID, fields); err != nil {
		return err
	}
	if _, err := execAsActor(channelOrderActor, fmt.Sprintf(`UPDATE %s.documents SET status = 'On Hold' WHERE doctype = 'SalesOrder' AND id = $1`, schema), orderID); err != nil {
		return err
	}
	LogAuditEvent(tenantID, channelOrderActor, "ORDER_BUYER_CANCEL_HELD", "SUCCESS", orderID+": "+reason)
	return nil
}
