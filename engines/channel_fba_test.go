package engines

import (
	"context"
	"encoding/json"
	"testing"
	"wholeops_erp/db"
)

// TestFBAOrderShipsFromTheFBALocation is 402.9 on a connector channel with an
// FBA location: an order Amazon ships itself is booked shipped from that
// location (its stock, not the store's), once however often it is pulled, and
// the marketplace is told nothing; an FBA order the location cannot cover
// waits on hold and ships from there once stock lands, never from a store; no
// other order is placed at the FBA location; and a channel with no FBA
// location still takes no FBA order in.
func TestFBAOrderShipsFromTheFBALocation(t *testing.T) {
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
	stock := func(sku, loc string, qty int) {
		if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, $3, $3) ON CONFLICT (sku, location_code) DO UPDATE SET on_hand = EXCLUDED.on_hand, available = EXCLUDED.available", sku, loc, qty); err != nil {
			t.Fatal(err)
		}
	}
	onHand := func(sku, loc string) (n int) {
		_ = db.DB.QueryRow("SELECT on_hand FROM "+schema+".inventory_availability WHERE sku = $1 AND location_code = $2", sku, loc).Scan(&n)
		return
	}
	for _, sku := range []string{"FBA-A", "FBA-B"} {
		insert("ITEM-"+sku, "Item", "Active", map[string]interface{}{"code": sku, "name": "FBA item " + sku})
		stock(sku, "HO", 5)
	}
	stock("FBA-A", "FBA-IN", 40) // more than the store, so Highest ATS would pick it
	insert("FBA-IN", "Location", "Active", map[string]interface{}{"code": "FBA-IN", "name": "Amazon FBA"})
	insert("AR-FBA", "AllocationRule", "Active", map[string]interface{}{"strategy": "Highest ATS", "priority": 1})
	insert("FBAC", "Channel", "Active", map[string]interface{}{"code": "FBAC", "platform": "status-fixture", "location_code": "HO", "fba_location": "FBA-IN"})
	if err := SetSetting(tenantID, SettingRequireRehearsal, "false", "system"); err != nil { // 162.19, not under test
		t.Fatal(err)
	}
	if err := SaveChannelCredential(tenantID, "FBAC", map[string]string{"token": "local"}); err != nil {
		t.Fatalf("credential: %v", err)
	}
	fbaOrder := func(id, sku string, qty int) ConnectorOrder {
		return ConnectorOrder{ChannelOrderID: id, CustomerName: "FBA buyer", ShippingAddress: "4 Amazon Road, Pune 411001", ShippingState: "MH",
			PaymentStatus: "Confirmed", FulfilledByChannel: true, Lines: []ConnectorOrderLine{{ChannelSKU: sku, Quantity: qty, UnitPrice: 100, ChannelLineID: "L-" + id}}}
	}
	orderOf := func(ref string) (id, status, fba string) {
		_ = db.DB.QueryRow("SELECT id, COALESCE(data->>'order_status', status), COALESCE(data->>'fba_location', '') FROM "+schema+".documents WHERE doctype = 'SalesOrder' AND data->>'channel' = 'FBAC' AND data->>'channel_order_id' = $1", ref).Scan(&id, &status, &fba)
		return
	}
	taskAt := func(orderID string) (loc, status string) {
		_ = db.DB.QueryRow("SELECT COALESCE(data->>'location_code', ''), status FROM "+schema+".documents WHERE doctype = 'FulfillmentTask' AND data->>'order_id' = $1", orderID).Scan(&loc, &status)
		return
	}

	fixture.orders = []ConnectorOrder{fbaOrder("FBA-1", "FBA-A", 2), fbaOrder("FBA-2", "FBA-B", 1)}
	if _, _, err := PullChannelOrders(context.Background(), tenantID, "FBAC"); err != nil {
		t.Fatalf("pull: %v", err)
	}
	id1, status1, fba1 := orderOf("FBA-1")
	if id1 == "" || status1 != "Shipped" || fba1 != "FBA-IN" {
		t.Fatalf("FBA-1 is booked shipped from the FBA location: id=%q status=%q fba=%q", id1, status1, fba1)
	}
	if loc, st := taskAt(id1); loc != "FBA-IN" || st != "Dispatched" {
		t.Fatalf("FBA-1 leaves from FBA-IN: task at %q, %q", loc, st)
	}
	if got := onHand("FBA-A", "FBA-IN"); got != 38 {
		t.Fatalf("FBA-IN stock of FBA-A = %d, want 38", got)
	}
	if got := onHand("FBA-A", "HO"); got != 5 {
		t.Fatalf("an FBA sale took the store's stock: HO = %d, want 5", got)
	}
	id2, status2, _ := orderOf("FBA-2")
	if id2 == "" || status2 != "On Hold" || onHand("FBA-B", "HO") != 5 {
		t.Fatalf("FBA-2 waits for FBA stock, not the store's: id=%q status=%q HO=%d", id2, status2, onHand("FBA-B", "HO"))
	}
	if err := ReleaseOrderHold(tenantID, id2); err == nil {
		if _, st, _ := orderOf("FBA-2"); st != "On Hold" {
			t.Fatalf("a release with no FBA stock must not place FBA-2 at a store: %s", st)
		}
	}
	if onHand("FBA-B", "HO") != 5 {
		t.Fatal("releasing FBA-2 took the store's stock")
	}

	// The stock is sent to FBA (a transfer received there); the backorder
	// retry then ships FBA-2 from FBA-IN.
	stock("FBA-B", "FBA-IN", 3)
	if _, _, err := ReleaseBackorders(tenantID, "system"); err != nil {
		t.Fatal(err)
	}
	if _, st, _ := orderOf("FBA-2"); st != "Shipped" || onHand("FBA-B", "FBA-IN") != 2 || onHand("FBA-B", "HO") != 5 {
		t.Fatalf("FBA-2 ships from FBA-IN once stock lands: status=%s FBA-IN=%d HO=%d", st, onHand("FBA-B", "FBA-IN"), onHand("FBA-B", "HO"))
	}

	// Pulled again (Amazon reports it shipped now): nothing is booked twice.
	if _, _, err := PullChannelOrders(context.Background(), tenantID, "FBAC"); err != nil {
		t.Fatalf("second pull: %v", err)
	}
	if onHand("FBA-A", "FBA-IN") != 38 || onHand("FBA-B", "FBA-IN") != 2 {
		t.Fatalf("a second pull booked an FBA order again: A=%d B=%d", onHand("FBA-A", "FBA-IN"), onHand("FBA-B", "FBA-IN"))
	}
	var shipJobs int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".async_jobs WHERE job_type = $1", channelShipmentJobType).Scan(&shipJobs)
	if shipJobs != 0 {
		t.Fatalf("Amazon shipped an FBA order itself; %d shipment push(es) queued", shipJobs)
	}

	// No other order is placed at the FBA location.
	plan, err := resolveAllocationPlanFor(tenantID, "", "5 Store Road, Pune 411001", []SalesOrderLineInput{{SKU: "FBA-A", Qty: 1}}, nil, false)
	if err != nil || plan == nil || plan.LineLocations[0] != "HO" {
		t.Fatalf("a store order is placed at the store, never FBA-IN: plan=%+v err=%v", plan, err)
	}

	// A channel with no FBA location keeps the old rule.
	if _, err := db.DB.Exec("UPDATE " + schema + ".documents SET data = data - 'fba_location' WHERE doctype = 'Channel' AND id = 'FBAC'"); err != nil {
		t.Fatal(err)
	}
	fixture.orders = []ConnectorOrder{fbaOrder("FBA-3", "FBA-A", 1)}
	if processed, _, err := PullChannelOrders(context.Background(), tenantID, "FBAC"); err != nil || processed != 0 {
		t.Fatalf("no FBA location: processed=%d err=%v", processed, err)
	}
	if id, _, _ := orderOf("FBA-3"); id != "" {
		t.Fatalf("with no FBA location an FBA order is not taken in: %s", id)
	}
}
