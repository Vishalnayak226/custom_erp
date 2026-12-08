package engines

import (
	"errors"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// Item 332.16 (ask 355): store pickup and ship-to-store. These reuse the
// hopping fixture (oms_hop_test.go): its own stores, SKUs and rule.

const pickup332 = "T332-P"

// pickupStore adds T332-P, a store with an address and PIN code, so a pickup
// order can name it. Collected orders leave a draft invoice INV-<order>.
func (h *hop332) pickupStore() string {
	h.t.Helper()
	t14631Doc(h.t, h.schema, pickup332, "Location", "Active", map[string]interface{}{
		"code": pickup332, "name": "T332 Pickup", "type": "Store", "status": "Active",
		"address": "1 MG Road", "city": "Bengaluru", "state": "Karnataka", "pincode": "560001"})
	h.t.Cleanup(func() {
		db.DB.Exec("DELETE FROM " + h.schema + ".documents WHERE doctype = 'SalesInvoice' AND id LIKE 'INV-T332-%'")
	})
	return pickup332
}

// pickupOrder is h.order for a pickup order: the store is on the order before
// it is released, as CreateSalesOrder leaves it.
func (h *hop332) pickupOrder(store string, l hopLine) (orderID, task string) {
	h.t.Helper()
	orderID = h.id("SO")
	t14631Doc(h.t, h.schema, orderID, "SalesOrder", "Reserved", map[string]interface{}{
		"code": orderID, "order_status": "Reserved", "channel": "Web", "total_amount": 100, "customer_name": "T332",
		"shipping_address": "T332 Pickup, 1 MG Road", "shipping_pincode": "560001", "payment_status": "Confirmed", "pickup_store": store})
	lineID := h.id("SOL")
	t14631Doc(h.t, h.schema, lineID, "SalesOrderLine", "Reserved", map[string]interface{}{
		"code": lineID, "order_id": orderID, "sku": l.sku, "qty": l.qty, "unit_price": 10, "location_code": l.loc, "line_status": "Reserved"})
	if _, err := CreateReservation(h.tenant, l.sku, l.loc, l.qty, "Online", 0, ReservationAttribution{OrderID: orderID, LineID: lineID}); err != nil {
		h.t.Fatalf("reserve: %v", err)
	}
	tasks, _, err := ReleaseOrderToFulfillment(h.tenant, orderID, "system")
	if err != nil || len(tasks) != 1 {
		h.t.Fatalf("release: %v %v", tasks, err)
	}
	return orderID, tasks[0]
}

// knownCode swaps the order's pickup code for 123456: the real one is sent to
// the customer and only its hash is kept.
func (h *hop332) knownCode(orderID string) string {
	h.t.Helper()
	if _, err := db.DB.Exec("UPDATE "+h.schema+".documents SET data = data || jsonb_build_object('pickup_code_hash', $2::text) WHERE id = $1",
		orderID, pickupCodeHash(orderID, "123456")); err != nil {
		h.t.Fatal(err)
	}
	return "123456"
}

func wantPickupCode(t *testing.T, what string, err error, code string) {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Code != code {
		t.Errorf("%s: got %v, want %s", what, err, code)
	}
}

// The pickup store must be a live location with a PIN code; its address
// becomes the ship-to, whatever was typed.
func TestStorePickupStoreCheck(t *testing.T) {
	h := newHop332(t)
	ps := h.pickupStore()
	t14631Doc(t, h.schema, "T332-SHUT", "Location", "Inactive", map[string]interface{}{"code": "T332-SHUT", "name": "Shut", "pincode": "560002"})
	in := SalesOrderInput{PickupStore: " t332-p ", ShippingAddress: "9 Elsewhere", ShippingLine2: "Flat 2"}
	if err := applyPickupStore(h.tenant, &in); err != nil {
		t.Fatal(err)
	}
	if in.PickupStore != ps || in.ShippingAddress != "T332 Pickup, 1 MG Road" || in.ShippingLine2 != "" ||
		in.ShippingCity != "Bengaluru" || in.ShippingState != "Karnataka" || in.ShippingPincode != "560001" {
		t.Errorf("ship-to %+v", in)
	}
	wantPickupCode(t, "unknown store", applyPickupStore(h.tenant, &SalesOrderInput{PickupStore: "T332-NONE"}), "GLOBAL-0004")
	wantPickupCode(t, "no PIN code", applyPickupStore(h.tenant, &SalesOrderInput{PickupStore: "T332-A"}), "GLOBAL-0001")
	wantPickupCode(t, "inactive store", applyPickupStore(h.tenant, &SalesOrderInput{PickupStore: "T332-SHUT"}), "GLOBAL-0019")
	if err := applyPickupStore(h.tenant, &SalesOrderInput{}); err != nil {
		t.Errorf("no pickup store: %v", err)
	}
}

// CreateSalesOrder sends a pickup order to the pickup store first, even when
// the client's rule prefers another store; without the stock there, another
// store ships it to the pickup store.
func TestStorePickupPlacement(t *testing.T) {
	h := newHop332(t)
	ps := h.pickupStore()
	place := func(sku string) (string, string) {
		t.Helper()
		orderID, err := CreateSalesOrder(h.tenant, SalesOrderInput{Channel: "T332", ChannelOrderID: h.id("REF"), CustomerName: "T332",
			PaymentStatus: "Confirmed", PickupStore: ps, Lines: []SalesOrderLineInput{{SKU: sku, Qty: 1, UnitPrice: 10}}})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		t.Cleanup(func() {
			db.DB.Exec("DELETE FROM "+h.schema+".documents WHERE id = $1 OR id LIKE $1 || '-L%' OR id = 'INV-' || $1 OR (doctype = 'FulfillmentTask' AND data->>'order_id' = $1)", orderID)
		})
		var loc string
		if err := db.DB.QueryRow("SELECT COALESCE(data->>'location_code', '') FROM "+h.schema+".documents WHERE doctype = 'SalesOrderLine' AND data->>'order_id' = $1", orderID).Scan(&loc); err != nil {
			t.Fatal(err)
		}
		return orderID, loc
	}
	near, far := "T332-PS1", "T332-PS2"
	h.stock(near, ps, 2)
	h.stock(near, "T332-B", 10)
	h.stock(far, "T332-B", 10)

	orderID, loc := place(near)
	if loc != ps {
		t.Errorf("stock at the pickup store: placed at %s", loc)
	}
	if _, d := h.doc(orderID); strField(d, "pickup_store") != ps || !strings.HasPrefix(strField(d, "shipping_address"), "T332 Pickup") {
		t.Errorf("order %v", d)
	}
	tasks, _, err := ReleaseOrderToFulfillment(h.tenant, orderID, "system")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("release: %v %v", tasks, err)
	}
	if _, d := h.doc(tasks[0]); strField(d, "pickup_store") != ps || strField(d, "pickup_leg") != "" {
		t.Errorf("task at the pickup store: %v", d)
	}

	orderID, loc = place(far)
	if loc != "T332-B" {
		t.Errorf("no stock at the pickup store: placed at %s", loc)
	}
	tasks, _, err = ReleaseOrderToFulfillment(h.tenant, orderID, "system")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("release: %v %v", tasks, err)
	}
	if _, d := h.doc(tasks[0]); strField(d, "pickup_store") != ps || strField(d, "pickup_leg") != PickupLegToStore {
		t.Errorf("task shipped to the store: %v", d)
	}
}

// Packed at the pickup store makes the order Ready for pickup with a code;
// Collected checks it, dispatches, ships and delivers the order once.
func TestStorePickupPackedThenCollected(t *testing.T) {
	h := newHop332(t)
	ps := h.pickupStore()
	const sku = "T332-PK1"
	h.stock(sku, ps, 3)
	orderID, task := h.pickupOrder(ps, hopLine{sku, ps, 1})

	wantPickupCode(t, "collect before ready", CollectPickupOrder(h.tenant, orderID, PickupCollectInput{Code: "123456"}, "system"), "GLOBAL-0019")
	if err := TransitionTaskStatus(h.tenant, task, "Packed"); err != nil {
		t.Fatal(err)
	}
	_, d := h.doc(orderID)
	hash := strField(d, "pickup_code_hash")
	if strField(d, "pickup_status") != PickupReady || len(hash) != 64 || strField(d, "ready_at") == "" {
		t.Fatalf("after pack: %v", d)
	}
	if err := evaluatePickupReady(h.tenant, orderID, "system"); err != nil {
		t.Fatal(err)
	}
	if _, d := h.doc(orderID); strField(d, "pickup_code_hash") != hash {
		t.Error("a second check sent a new code")
	}

	wantPickupCode(t, "nothing typed", CollectPickupOrder(h.tenant, orderID, PickupCollectInput{}, "system"), "GLOBAL-0001")
	wantPickupCode(t, "Checked ID, no name", CollectPickupOrder(h.tenant, orderID, PickupCollectInput{CheckedID: true}, "system"), "GLOBAL-0001")
	code := h.knownCode(orderID)
	wantPickupCode(t, "wrong code", CollectPickupOrder(h.tenant, orderID, PickupCollectInput{Code: "654321"}, "system"), "GLOBAL-0002")
	if st, _ := h.doc(task); st != "Packed" {
		t.Fatalf("a refused collect moved the task to %s", st)
	}

	if err := CollectPickupOrder(h.tenant, orderID, PickupCollectInput{Code: code}, "clerk"); err != nil {
		t.Fatalf("collect: %v", err)
	}
	st, d := h.doc(orderID)
	if st != "Delivered" || strField(d, "pickup_status") != PickupCollected || strField(d, "collect_check") != "Code" ||
		strField(d, "collected_by") != "T332" || strField(d, "collect_recorded_by") != "clerk" {
		t.Errorf("collected order: %s %v", st, d)
	}
	if st, _ := h.doc(task); st != "Dispatched" {
		t.Errorf("task %s, want Dispatched", st)
	}
	if res, _ := h.reserved(sku, ps); res != 0 {
		t.Errorf("reservation left: %d", res)
	}
	wantPickupCode(t, "second collect", CollectPickupOrder(h.tenant, orderID, PickupCollectInput{Code: code}, "clerk"), "GLOBAL-0019")
}

// Ship-to-store: another store packs and dispatches it (On the way); the
// pickup store receives it (Ready); the customer collects with Checked ID.
func TestStorePickupShipToStore(t *testing.T) {
	h := newHop332(t)
	ps := h.pickupStore()
	const sku = "T332-PK2"
	h.stock(sku, "T332-B", 3)
	orderID, task := h.pickupOrder(ps, hopLine{sku, "T332-B", 1})

	_, err := ReceivePickupParcels(h.tenant, orderID, "clerk")
	wantPickupCode(t, "receive before dispatch", err, "GLOBAL-0019")
	if err == nil || !strings.Contains(err.Error(), "Not dispatched") {
		t.Errorf("receive before dispatch: %v", err)
	}
	if err := TransitionTaskStatus(h.tenant, task, "Packed"); err != nil {
		t.Fatal(err)
	}
	if _, d := h.doc(orderID); strField(d, "pickup_status") != "" {
		t.Fatalf("packed at another store made it %q", strField(d, "pickup_status"))
	}
	if err := TransitionTaskStatus(h.tenant, task, "Dispatched"); err != nil {
		t.Fatal(err)
	}
	if err := EvaluateTaskOrderShipment(h.tenant, task, "system"); err != nil {
		t.Fatal(err)
	}
	if _, d := h.doc(orderID); strField(d, "pickup_status") != PickupOnTheWay {
		t.Fatalf("dispatched to the store: %q", strField(d, "pickup_status"))
	}

	n, err := ReceivePickupParcels(h.tenant, orderID, "clerk")
	if err != nil || n != 1 {
		t.Fatalf("receive: %d %v", n, err)
	}
	if _, d := h.doc(task); strField(d, "received_at_store") == "" || strField(d, "received_by") != "clerk" {
		t.Errorf("task not marked received: %v", d)
	}
	if _, d := h.doc(orderID); strField(d, "pickup_status") != PickupReady {
		t.Fatalf("received: %q", strField(d, "pickup_status"))
	}
	_, err = ReceivePickupParcels(h.tenant, orderID, "clerk")
	wantPickupCode(t, "second receive", err, "GLOBAL-0019")

	if err := CollectPickupOrder(h.tenant, orderID, PickupCollectInput{CheckedID: true, CollectedBy: "Asha (sister)"}, "clerk"); err != nil {
		t.Fatalf("collect: %v", err)
	}
	st, d := h.doc(orderID)
	if st != "Delivered" || strField(d, "collect_check") != "Checked ID" || strField(d, "collected_by") != "Asha (sister)" {
		t.Errorf("collected order: %s %v", st, d)
	}
}

// A pickup order never hops: a reject goes to a person, and the acceptance
// timer leaves its task alone.
func TestStorePickupNeverHops(t *testing.T) {
	h := newHop332(t)
	ps := h.pickupStore()
	const sku = "T332-PK3"
	h.stock(sku, ps, 1)
	h.stock(sku, "T332-A", 10)
	orderID, task := h.pickupOrder(ps, hopLine{sku, ps, 1})

	if _, err := db.DB.Exec("UPDATE "+h.schema+".documents SET created_at = now() - interval '10 years' WHERE id = $1", task); err != nil {
		t.Fatal(err)
	}
	if _, err := expireUnacceptedTasks(h.tenant, h.schema, 5*365*24*60); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.doc(task); st != "Pending" {
		t.Errorf("timer moved the pickup task to %s", st)
	}

	res := h.reject(task, HopReasonNoStaff)
	if res.Outcome != HopOutcomePerson {
		t.Errorf("reject outcome %s, want %s", res.Outcome, HopOutcomePerson)
	}
	if live := h.liveTasks(orderID); live["T332-A"] != "" {
		t.Errorf("hopped to T332-A: %v", live)
	}
}
