package engines

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

// statusFixtureConnector is a local marketplace for 402.1: it returns what
// the test sets as its orders and keeps every status it is sent.
type statusFixtureConnector struct {
	mu     sync.Mutex
	orders []ConnectorOrder
	sent   []ConnectorStatusUpdate
}

func (c *statusFixtureConnector) Descriptor() ConnectorDescriptor {
	return ConnectorDescriptor{Code: "status-fixture", Kind: "marketplace", PullOrders: true, PushStatus: true}
}
func (c *statusFixtureConnector) ValidateCredentials(m map[string]string) error {
	if m["token"] == "" {
		return errors.New("token missing")
	}
	return nil
}
func (c *statusFixtureConnector) PullOrders(context.Context, map[string]string, ConnectorPullRequest) (ConnectorOrderPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ConnectorOrderPage{Orders: append([]ConnectorOrder(nil), c.orders...)}, nil
}
func (c *statusFixtureConnector) PushInventory(context.Context, map[string]string, []ConnectorInventoryUpdate) error {
	return nil
}
func (c *statusFixtureConnector) PushOrderStatus(_ context.Context, _ map[string]string, u ConnectorStatusUpdate) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, u)
	return nil
}
func (c *statusFixtureConnector) MapError(err error) string { return "" }
func (c *statusFixtureConnector) PublishProduct(context.Context, map[string]string, ChannelProductPayload) (string, error) {
	return "", nil
}
func (c *statusFixtureConnector) RateLimit() (int, time.Duration) { return 100, time.Minute }

// TestChannelOrderRoundTrip is 402.1 end to end on a connector channel: the
// marketplace's line ids are kept, an order it ships itself (FBA) and one it
// cancelled are never imported, each dispatched package goes back once with
// its own line ids and package number (the middle one of three too), and a
// later cancellation cancels the order already in - after waiting in the
// Channel changes queue while no Cancellation reason code exists.
func TestChannelOrderRoundTrip(t *testing.T) {
	t.Setenv("ERP_ENABLE_EXTERNAL_SIDE_EFFECTS", "1")
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	fixture := &statusFixtureConnector{}
	registerOmnichannelConnector(fixture)
	defer func() {
		omnichannelConnectorMu.Lock()
		delete(omnichannelConnectors, "status-fixture")
		omnichannelConnectorMu.Unlock()
		delete(connectorRegistry, "status-fixture")
	}()

	insert := func(id, doctype, status string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, raw, status); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	for _, sku := range []string{"STS-A", "STS-B", "STS-C"} {
		insert("ITEM-"+sku, "Item", "Active", map[string]interface{}{"code": sku, "name": "Status item " + sku})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, 'HO', 50, 50)", sku); err != nil {
			t.Fatal(err)
		}
	}
	insert("STS", "Channel", "Active", map[string]interface{}{"code": "STS", "platform": "status-fixture", "location_code": "HO"})
	if err := SetSetting(tenantID, SettingRequireRehearsal, "false", "system"); err != nil { // 162.19, not under test
		t.Fatal(err)
	}
	if err := SaveChannelCredential(tenantID, "STS", map[string]string{"token": "local"}); err != nil {
		t.Fatalf("credential: %v", err)
	}
	order := func(id string, lines ...ConnectorOrderLine) ConnectorOrder {
		return ConnectorOrder{ChannelOrderID: id, CustomerName: "Status buyer", ShippingAddress: "3 Status Road, Pune 411001", ShippingState: "MH",
			PaymentStatus: "Confirmed", Lines: lines}
	}
	line := func(sku, id string, qty int) ConnectorOrderLine {
		return ConnectorOrderLine{ChannelSKU: sku, Quantity: qty, UnitPrice: 100, ChannelLineID: id}
	}
	fba := order("STS-FBA", line("STS-A", "L-F", 1))
	fba.FulfilledByChannel = true
	gone := order("STS-GONE", line("STS-A", "L-G", 1))
	gone.Status = ChannelOrderCancelled
	fixture.orders = []ConnectorOrder{order("STS-1", line("STS-A", "L-A", 2), line("STS-B", "L-B", 1), line("STS-C", "L-C", 1)),
		order("STS-2", line("STS-A", "L-D", 1)), fba, gone}

	orderOf := func(ref string) (id, status, pending string) {
		_ = db.DB.QueryRow("SELECT d.id, COALESCE(d.data->>'order_status', d.status), COALESCE(d.data->>'channel_change_pending', '') FROM "+schema+".documents d WHERE d.doctype = 'SalesOrder' AND d.data->>'channel' = 'STS' AND d.data->>'channel_order_id' = $1", ref).Scan(&id, &status, &pending)
		return
	}
	if processed, failed, err := PullChannelOrders(context.Background(), tenantID, "STS"); err != nil || processed != 2 || failed != 0 {
		t.Fatalf("pull: processed=%d failed=%d err=%v, want the two orders to fulfil", processed, failed, err)
	}
	for _, ref := range []string{"STS-FBA", "STS-GONE"} {
		if id, _, _ := orderOf(ref); id != "" {
			t.Fatalf("%s must not be imported (it is shipped by the channel, or cancelled): %s", ref, id)
		}
	}
	orderID, _, _ := orderOf("STS-1")
	if orderID == "" {
		t.Fatal("STS-1 was not imported")
	}
	ids := map[string]string{}
	rows, err := db.DB.Query("SELECT data->>'sku', COALESCE(data->>'channel_line_id', '') FROM "+schema+".documents WHERE doctype = 'SalesOrderLine' AND data->>'order_id' = $1", orderID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var sku, id string
		_ = rows.Scan(&sku, &id)
		ids[sku] = id
	}
	rows.Close()
	if ids["STS-A"] != "L-A" || ids["STS-B"] != "L-B" || ids["STS-C"] != "L-C" {
		t.Fatalf("order lines keep the channel's line ids: %v", ids)
	}

	// Three packages; the first two leave, one at a time.
	task := func(id, status, sku string, qty int) {
		insert(id, "FulfillmentTask", status, map[string]interface{}{"order_id": orderID, "location_code": "HO", "items": []map[string]interface{}{{"sku": sku, "qty": qty}}})
	}
	task("FT-STS-1", "Dispatched", "STS-A", 2)
	task("FT-STS-2", "Packed", "STS-B", 1)
	task("FT-STS-3", "Packed", "STS-C", 1)
	insert("LB-STS-1", "LogisticsBooking", "AWB Assigned", map[string]interface{}{"order_id": orderID, "fulfillment_task_id": "FT-STS-1", "carrier": "Delhivery", "tracking_number": "TRK-1"})
	insert("LB-STS-2", "LogisticsBooking", "AWB Assigned", map[string]interface{}{"order_id": orderID, "fulfillment_task_id": "FT-STS-2", "carrier": "Blue Dart", "awb_number": "AWB-2"})
	if err := evaluateOrderShipmentClosure(tenantID, schema, orderID, "tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec("UPDATE " + schema + ".documents SET status = 'Dispatched' WHERE id = 'FT-STS-2'"); err != nil {
		t.Fatal(err)
	}
	if err := evaluateOrderShipmentClosure(tenantID, schema, orderID, "tester"); err != nil {
		t.Fatal(err)
	}
	jobs, err := db.DB.Query("SELECT payload::text FROM "+schema+".async_jobs WHERE job_type = $1 ORDER BY idempotency_key", channelShipmentJobType)
	if err != nil {
		t.Fatal(err)
	}
	var payloads []map[string]interface{}
	for jobs.Next() {
		var raw string
		_ = jobs.Scan(&raw)
		var p map[string]interface{}
		_ = json.Unmarshal([]byte(raw), &p)
		payloads = append(payloads, p)
	}
	jobs.Close()
	if len(payloads) != 2 {
		t.Fatalf("each dispatched package is queued once, the middle one too: %d jobs", len(payloads))
	}
	for i, p := range payloads {
		if _, err := pushChannelShipmentJob(context.Background(), schema, Job{JobType: channelShipmentJobType, Payload: p}); err != nil {
			t.Fatalf("job %d: %v", i, err)
		}
	}
	if len(fixture.sent) != 2 {
		t.Fatalf("sent = %+v", fixture.sent)
	}
	first, second := fixture.sent[0], fixture.sent[1]
	if first.ChannelOrderID != "STS-1" || first.Status != "Shipped" || first.Carrier != "Delhivery" || first.TrackingNumber != "TRK-1" || first.PackageNumber != 1 ||
		len(first.Items) != 1 || first.Items[0] != (ConnectorStatusLine{OrderItemID: "L-A", Quantity: 2}) {
		t.Fatalf("first package = %+v", first)
	}
	if second.Carrier != "Blue Dart" || second.TrackingNumber != "AWB-2" || second.PackageNumber != 2 ||
		len(second.Items) != 1 || second.Items[0] != (ConnectorStatusLine{OrderItemID: "L-B", Quantity: 1}) {
		t.Fatalf("second package = %+v", second)
	}
	var shipPush string
	_ = db.DB.QueryRow("SELECT COALESCE(data->'channel_ship_push'->>'status', '') FROM "+schema+".documents WHERE id = $1", orderID).Scan(&shipPush)
	if shipPush != "Sent" {
		t.Fatalf("the order shows the shipment answer: %q", shipPush)
	}

	// STS-2 is cancelled in the channel: it waits while no reason code
	// exists to cancel it with, then is cancelled and leaves the queue. A new
	// client is seeded with Cancellation reasons, so they are switched off.
	if _, err := db.DB.Exec("UPDATE " + schema + ".documents SET status = 'Inactive' WHERE doctype = 'ReasonCode' AND data->>'category' = 'Cancellation'"); err != nil {
		t.Fatal(err)
	}
	cancelled := order("STS-2", line("STS-A", "L-D", 1))
	cancelled.Status = ChannelOrderCancelled
	fixture.orders = []ConnectorOrder{cancelled}
	if _, _, err := PullChannelOrders(context.Background(), tenantID, "STS"); err != nil {
		t.Fatal(err)
	}
	if _, status, pending := orderOf("STS-2"); status == "Cancelled" || pending == "" {
		t.Fatalf("with no Cancellation reason code it waits in the Channel changes queue: status=%s pending=%q", status, pending)
	}
	insert("RC-STS-CANCEL", "ReasonCode", "Active", map[string]interface{}{"code": "RC-STS-CANCEL", "category": "Cancellation", "description": "Cancelled in the channel"})
	if processed, _, err := PullChannelOrders(context.Background(), tenantID, "STS"); err != nil || processed != 1 {
		t.Fatalf("second cancellation pull: processed=%d err=%v", processed, err)
	}
	if _, status, pending := orderOf("STS-2"); status != "Cancelled" || pending != "" {
		t.Fatalf("the order is cancelled and its queue row cleared: status=%s pending=%q", status, pending)
	}
	if processed, _, err := PullChannelOrders(context.Background(), tenantID, "STS"); err != nil || processed != 0 {
		t.Fatalf("a cancellation seen again changes nothing: processed=%d err=%v", processed, err)
	}
}

// TestChannelBuyerCancelHold is 402.14 on a connector channel: an order whose
// buyer asked the marketplace to cancel it is held so it is not packed, both
// when the request comes with the first pull and when it comes on a later
// one. A person may release it to ship, and the next pull does not hold it
// again. When the marketplace then cancels it, it is cancelled here (402.1).
func TestChannelBuyerCancelHold(t *testing.T) {
	t.Setenv("ERP_ENABLE_EXTERNAL_SIDE_EFFECTS", "1")
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	fixture := &statusFixtureConnector{}
	registerOmnichannelConnector(fixture)
	defer func() {
		omnichannelConnectorMu.Lock()
		delete(omnichannelConnectors, "status-fixture")
		omnichannelConnectorMu.Unlock()
		delete(connectorRegistry, "status-fixture")
	}()

	insert := func(id, doctype, status string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, raw, status); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	insert("ITEM-BCX-A", "Item", "Active", map[string]interface{}{"code": "BCX-A", "name": "Buyer cancel item"})
	if _, err := db.DB.Exec("INSERT INTO " + schema + ".inventory_availability (sku, location_code, on_hand, available) VALUES ('BCX-A', 'HO', 50, 50)"); err != nil {
		t.Fatal(err)
	}
	insert("BCX", "Channel", "Active", map[string]interface{}{"code": "BCX", "platform": "status-fixture", "location_code": "HO"})
	if err := SetSetting(tenantID, SettingRequireRehearsal, "false", "system"); err != nil { // 162.19, not under test
		t.Fatal(err)
	}
	if err := SaveChannelCredential(tenantID, "BCX", map[string]string{"token": "local"}); err != nil {
		t.Fatalf("credential: %v", err)
	}
	order := func(id, line string) ConnectorOrder {
		return ConnectorOrder{ChannelOrderID: id, CustomerName: "Cancel buyer", ShippingAddress: "4 Cancel Road, Pune 411001", ShippingState: "MH",
			PaymentStatus: "Confirmed", Lines: []ConnectorOrderLine{{ChannelSKU: "BCX-A", Quantity: 1, UnitPrice: 100, ChannelLineID: line}}}
	}
	asked := func(o ConnectorOrder) ConnectorOrder {
		o.CancelRequested = true
		o.CancelReason = "Ordered by mistake"
		return o
	}
	type state struct{ id, status, docStatus, hold, reason, heldAt string }
	orderOf := func(ref string) (s state) {
		_ = db.DB.QueryRow(`SELECT d.id, COALESCE(d.data->>'order_status', ''), d.status, COALESCE(d.data->>'hold_reason', ''),
			COALESCE(d.data->>'buyer_cancel_reason', ''), COALESCE(d.data->>'buyer_cancel_held_at', '')
			FROM `+schema+`.documents d WHERE d.doctype = 'SalesOrder' AND d.data->>'channel' = 'BCX' AND d.data->>'channel_order_id' = $1`, ref).
			Scan(&s.id, &s.status, &s.docStatus, &s.hold, &s.reason, &s.heldAt)
		return
	}
	pull := func(orders ...ConnectorOrder) {
		t.Helper()
		fixture.mu.Lock()
		fixture.orders = orders
		fixture.mu.Unlock()
		if _, failed, err := PullChannelOrders(context.Background(), tenantID, "BCX"); err != nil || failed != 0 {
			t.Fatalf("pull: failed=%d err=%v", failed, err)
		}
	}

	// BCX-1 comes in with the request; BCX-2 comes in clean and gets one later.
	pull(asked(order("BCX-1", "L-1")), order("BCX-2", "L-2"))
	first := orderOf("BCX-1")
	if first.id == "" || first.status != "On Hold" || first.docStatus != "On Hold" || first.hold != HoldBuyerCancel || first.reason != "Ordered by mistake" || first.heldAt == "" {
		t.Fatalf("an order the buyer asked to cancel is held: %+v", first)
	}
	if second := orderOf("BCX-2"); second.id == "" || second.status == "On Hold" || second.reason != "" {
		t.Fatalf("an order with no request is not held: %+v", second)
	}
	pull(order("BCX-1", "L-1"), asked(order("BCX-2", "L-2")))
	if second := orderOf("BCX-2"); second.status != "On Hold" || second.hold != HoldBuyerCancel {
		t.Fatalf("a request on a later pull holds the order already in: %+v", second)
	}

	// A person decides to ship BCX-1 after all; the request seen again does
	// not hold it a second time.
	if err := ReleaseOrderHoldAs(tenantID, first.id, "tester"); err != nil {
		t.Fatalf("release: %v", err)
	}
	if s := orderOf("BCX-1"); s.status == "On Hold" {
		t.Fatalf("the release takes it off hold: %+v", s)
	}
	pull(asked(order("BCX-1", "L-1")))
	if s := orderOf("BCX-1"); s.status == "On Hold" {
		t.Fatalf("a released request is not held again: %+v", s)
	}

	// The marketplace cancels BCX-2 while it is held: it is cancelled here.
	gone := order("BCX-2", "L-2")
	gone.Status = ChannelOrderCancelled
	pull(gone)
	if s := orderOf("BCX-2"); s.status != "Cancelled" {
		t.Fatalf("the marketplace's cancellation cancels the held order: %+v", s)
	}
}
