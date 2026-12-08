package engines

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"wholeops_erp/db"
)

// Ask 332 (325.1, 325.2): the hopping engine. Every test owns its SKUs and
// stores (T332-*), so the shared tenant's other stock never decides a hop.

type hop332 struct {
	t              *testing.T
	tenant, schema string
	n              int
	items          map[string]bool
}

var hop332Settings = []string{SettingHopAuto, SettingHopMaxHops, SettingHopManualChannels, SettingHopAcceptMinutes, SettingHopHoldStock, SettingStoreHours}

func newHop332(t *testing.T) *hop332 {
	t.Helper()
	db.InitDB(testConnStr())
	h := &hop332{t: t, tenant: "default", items: map[string]bool{}}
	h.schema, _ = db.GetTenantSchema(h.tenant)
	h.cleanup()
	t.Cleanup(h.cleanup)
	t14631Doc(t, h.schema, "T332-RULE", "AllocationRule", "Active", map[string]interface{}{
		"code": "T332-RULE", "rule_name": "t332", "strategy": "Highest ATS", "priority": -1000, "channel": "", "status": "Active"})
	t14631Doc(t, h.schema, "T332-RC-CANCEL", "ReasonCode", "Active", map[string]interface{}{
		"code": "T332-RC-CANCEL", "category": "Cancellation", "description": "t332"})
	for _, s := range []string{"T332-A", "T332-B", "T332-C"} {
		t14631Doc(t, h.schema, s, "Location", "Active", map[string]interface{}{"code": s, "name": s, "type": "Store", "status": "Active"})
	}
	return h
}

func (h *hop332) cleanup() {
	s := h.schema
	db.DB.Exec("DELETE FROM " + s + ".documents WHERE id LIKE 'T332-%' OR (doctype = 'FulfillmentTask' AND data->>'order_id' LIKE 'T332-%')" +
		" OR (doctype = 'Hold' AND data->>'sku' LIKE 'T332-%') OR (doctype = 'WarehouseTask' AND data->>'item' LIKE 'T332-%')")
	db.DB.Exec("DELETE FROM " + s + ".inventory_reservation WHERE sku LIKE 'T332-%'")
	db.DB.Exec("DELETE FROM " + s + ".bin_allocation WHERE sku LIKE 'T332-%'")
	db.DB.Exec("DELETE FROM " + s + ".inventory_availability WHERE sku LIKE 'T332-%'")
	for _, k := range hop332Settings {
		db.DB.Exec("DELETE FROM "+s+".system_settings WHERE key = $1", k)
		// The in-process cache outlives the row; a later test would still
		// read this test's value.
		settingsCacheMu.Lock()
		delete(settingsCache, settingsCacheKey(s, k))
		settingsCacheMu.Unlock()
	}
}

func (h *hop332) id(p string) string { h.n++; return fmt.Sprintf("T332-%s-%d", p, h.n) }

func (h *hop332) set(key, value string) {
	h.t.Helper()
	if err := SetSetting(h.tenant, key, value, "system"); err != nil {
		h.t.Fatalf("set %s: %v", key, err)
	}
}

func (h *hop332) stock(sku, loc string, qty int) {
	h.t.Helper()
	// A held order's release re-runs the order checks, which need the Item.
	if !h.items[sku] {
		t14631Doc(h.t, h.schema, sku, "Item", "Active", map[string]interface{}{"code": sku, "name": sku})
		h.items[sku] = true
	}
	if _, err := db.DB.Exec("INSERT INTO "+h.schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, $3, $3)", sku, loc, qty); err != nil {
		h.t.Fatal(err)
	}
}

type hopLine struct {
	sku, loc string
	qty      int
}

// order places a Reserved order with its stock reserved where each line says,
// then releases it to pick as the OMS does.
func (h *hop332) order(channel string, lines ...hopLine) (orderID string, lineIDs, tasks []string) {
	h.t.Helper()
	orderID = h.id("SO")
	t14631Doc(h.t, h.schema, orderID, "SalesOrder", "Reserved", map[string]interface{}{
		"code": orderID, "order_status": "Reserved", "channel": channel, "total_amount": 100, "customer_name": "T332",
		"shipping_address": "1 Test Road, Bengaluru 560001", "payment_status": "Confirmed"})
	for _, l := range lines {
		lineID := h.id("SOL")
		t14631Doc(h.t, h.schema, lineID, "SalesOrderLine", "Reserved", map[string]interface{}{
			"code": lineID, "order_id": orderID, "sku": l.sku, "qty": l.qty, "unit_price": 10, "location_code": l.loc, "line_status": "Reserved"})
		if _, err := CreateReservation(h.tenant, l.sku, l.loc, l.qty, "Online", 0, ReservationAttribution{OrderID: orderID, LineID: lineID}); err != nil {
			h.t.Fatalf("reserve: %v", err)
		}
		lineIDs = append(lineIDs, lineID)
	}
	tasks, _, err := ReleaseOrderToFulfillment(h.tenant, orderID, "system")
	if err != nil {
		h.t.Fatalf("release: %v", err)
	}
	return orderID, lineIDs, tasks
}

func (h *hop332) doc(id string) (status string, data map[string]interface{}) {
	h.t.Helper()
	var raw []byte
	if err := db.DB.QueryRow("SELECT status, data FROM "+h.schema+".documents WHERE id = $1", id).Scan(&status, &raw); err != nil {
		h.t.Fatalf("read %s: %v", id, err)
	}
	_ = json.Unmarshal(raw, &data)
	return status, data
}

func (h *hop332) reserved(sku, loc string) (reserved, held int) {
	h.t.Helper()
	_ = db.DB.QueryRow("SELECT reserved, hold_qty FROM "+h.schema+".inventory_availability WHERE sku = $1 AND location_code = $2", sku, loc).Scan(&reserved, &held)
	return
}

// liveTasks is the order's tasks still to pick, as store -> task id.
func (h *hop332) liveTasks(orderID string) map[string]string {
	h.t.Helper()
	rows, err := db.DB.Query("SELECT id, data->>'location_code' FROM "+h.schema+".documents WHERE doctype = 'FulfillmentTask' AND data->>'order_id' = $1 AND status NOT IN ('Dispatched', 'Rejected', 'Cancelled')", orderID)
	if err != nil {
		h.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, loc string
		_ = rows.Scan(&id, &loc)
		if _, dup := out[loc]; dup {
			h.t.Fatalf("two live tasks at %s for %s", loc, orderID)
		}
		out[loc] = id
	}
	return out
}

func (h *hop332) reject(task, reason string) *HopResult {
	h.t.Helper()
	res, err := RejectFulfillmentTask(h.tenant, task, reason, "", "system")
	if err != nil {
		h.t.Fatalf("reject %s: %v", task, err)
	}
	return res
}

// The store that rejects is never chosen again, even with the most stock (the
// old reject stranded the order there), and each hop goes where the client's
// rule sends it, until the hop limit hands it to a person.
func TestOMSHopSkipsRejectingStoresUntilLimit(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S1"
	h.stock(sku, "T332-A", 10)
	h.stock(sku, "T332-B", 6)
	h.stock(sku, "T332-C", 8)
	order, lines, tasks := h.order("Web", hopLine{sku, "T332-A", 2})

	res := h.reject(tasks[0], HopReasonNoStaff)
	if res.Outcome != HopOutcomeHopped || strings.Join(res.To, ",") != "T332-C" || res.Rule != "Highest ATS" {
		t.Fatalf("first hop: %+v, want C by Highest ATS", res)
	}
	if r, held := h.reserved(sku, "T332-A"); r != 0 || held != 0 {
		t.Errorf("A after a no-staff reject: reserved %d, held %d; want 0, 0", r, held)
	}
	if r, _ := h.reserved(sku, "T332-C"); r != 2 {
		t.Errorf("C reserved %d, want 2", r)
	}
	if _, line := h.doc(lines[0]); strField(line, "location_code") != "T332-C" || strField(line, "line_status") != "Reserved" {
		t.Errorf("line after the hop: %v", line)
	}
	var n int
	db.DB.QueryRow("SELECT COUNT(*) FROM "+h.schema+".inventory_reservation WHERE line_id = $1 AND location_code = 'T332-C' AND quantity = 2", lines[0]).Scan(&n)
	if n != 1 {
		t.Errorf("C reservation rows for the line: %d, want 1", n)
	}
	st, old := h.doc(tasks[0])
	if st != "Rejected" || strField(old, "reject_reason") != HopReasonNoStaff || strField(old, "hop_outcome") != HopOutcomeHopped {
		t.Errorf("rejected task: %s %v", st, old)
	}
	_, nt := h.doc(res.NewTasks[0])
	if numFromInterface(nt["hop_no"]) != 1 || strField(nt, "hop_of") != tasks[0] || strField(nt, "routed_by") != "hop" {
		t.Errorf("new task record: %v", nt)
	}
	item := nt["items"].([]interface{})[0].(map[string]interface{})
	if _, picked := item["picked_qty"]; picked || taskItemQty(item) != 2 || strField(item, "line_id") != lines[0] {
		t.Errorf("new task must start clean with the whole line: %v", item)
	}

	// C rejects too: A and C are both skipped, so B.
	res = h.reject(res.NewTasks[0], HopReasonClosed)
	if strings.Join(res.To, ",") != "T332-B" {
		t.Fatalf("second hop: %+v, want B", res)
	}

	// Two moves made (the default limit): the third reject waits for a person.
	res = h.reject(res.NewTasks[0], HopReasonOther)
	if res.Outcome != HopOutcomePerson || len(res.NewTasks) != 0 {
		t.Fatalf("over the limit: %+v, want a person", res)
	}
	_, o := h.doc(order)
	if strField(o, "order_status") != "On Hold" || strField(o, "hold_reason") != HoldAllocationFailed || o["route_by_person"] != true {
		t.Errorf("order over the limit: %v", o)
	}
	if _, line := h.doc(lines[0]); strField(line, "line_status") != "Pending" || strField(line, "location_code") != "" {
		t.Errorf("line waiting for a person: %v", line)
	}
	for _, s := range []string{"T332-A", "T332-B", "T332-C"} {
		if r, _ := h.reserved(sku, s); r != 0 {
			t.Errorf("%s still reserves %d", s, r)
		}
	}
	if len(h.liveTasks(order)) != 0 {
		t.Error("a live task was left")
	}
	// The automatic retry leaves a person's order alone.
	ids, err := backorderIDs(h.schema)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if id == order {
			t.Error("the automatic retry picked up an order waiting for a person")
		}
	}
}

// Not on shelf holds the pieces at the store that said so and asks for a
// count; No staff (above) holds nothing.
func TestOMSHopNotOnShelfHoldsStock(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S2"
	h.stock(sku, "T332-A", 5)
	h.stock(sku, "T332-B", 5)
	_, _, tasks := h.order("Web", hopLine{sku, "T332-A", 2})

	res := h.reject(tasks[0], HopReasonNotFound)
	if res.Outcome != HopOutcomeHopped || res.Held != 2 || strings.Join(res.To, ",") != "T332-B" {
		t.Fatalf("not on shelf: %+v", res)
	}
	if r, held := h.reserved(sku, "T332-A"); r != 0 || held != 2 {
		t.Errorf("A: reserved %d, held %d; want 0, 2", r, held)
	}
	var counts int
	db.DB.QueryRow("SELECT COUNT(*) FROM "+h.schema+".documents WHERE doctype = 'WarehouseTask' AND data->>'item' = $1 AND data->>'task_type' = 'Count'", sku).Scan(&counts)
	if counts != 1 {
		t.Errorf("count tasks raised: %d, want 1", counts)
	}

	// The switch off: the reject holds nothing.
	h.set(SettingHopHoldStock, "false")
	_, _, tasks = h.order("Web", hopLine{sku, "T332-B", 1})
	res = h.reject(tasks[0], HopReasonDamaged)
	if res.Held != 0 {
		t.Errorf("hold switched off, still held %d", res.Held)
	}
}

// No store has it: the order waits for stock, never at HO. When stock lands
// the automatic retry places it - not back at the store that rejected it -
// and it goes straight back to pick.
func TestOMSHopNoStoreWaitsThenReturnsToPick(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S3"
	h.stock(sku, "T332-A", 3)
	order, lines, tasks := h.order("Web", hopLine{sku, "T332-A", 2})

	res := h.reject(tasks[0], HopReasonNoStaff)
	if res.Outcome != HopOutcomeWaiting {
		t.Fatalf("no store: %+v, want waiting", res)
	}
	_, o := h.doc(order)
	if strField(o, "order_status") != "On Hold" || strField(o, "hold_reason") != HoldAllocationFailed || o["route_by_person"] == true {
		t.Fatalf("order waiting for stock: %v", o)
	}
	var ho int
	db.DB.QueryRow("SELECT COUNT(*) FROM "+h.schema+".inventory_reservation WHERE line_id = $1", lines[0]).Scan(&ho)
	if ho != 0 {
		t.Errorf("a waiting line still reserves somewhere (%d rows)", ho)
	}
	ids, err := backorderIDs(h.schema)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, id := range ids {
		found = found || id == order
	}
	if !found {
		t.Error("the automatic retry does not see the waiting order")
	}

	// Still only A has it: the automatic retry does not send it back there.
	if err := releaseOrderHoldWith(h.tenant, order, false, "", true); err != nil {
		t.Fatal(err)
	}
	if _, o = h.doc(order); strField(o, "order_status") != "On Hold" {
		t.Fatalf("auto retry sent it back to the store that rejected it: %v", o)
	}

	// Stock lands at B: placed there, and back on a pick task by itself.
	h.stock(sku, "T332-B", 4)
	if err := releaseOrderHoldWith(h.tenant, order, false, "", true); err != nil {
		t.Fatal(err)
	}
	if _, o = h.doc(order); strField(o, "order_status") != OrderStatusReleased {
		t.Fatalf("after stock landed: %v, want Released", o)
	}
	if live := h.liveTasks(order); len(live) != 1 || live["T332-B"] == "" {
		t.Fatalf("live tasks: %v, want one at B", live)
	}
	if r, _ := h.reserved(sku, "T332-B"); r != 2 {
		t.Errorf("B reserved %d, want 2", r)
	}
}

// A till sells the piece between the plan and the lock: the hop sees it under
// the lock and takes the next store instead of promising it twice.
func TestOMSHopTillSaleRace(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S4"
	h.stock(sku, "T332-A", 2)
	h.stock(sku, "T332-B", 2)
	h.stock(sku, "T332-C", 3)
	_, _, tasks := h.order("Web", hopLine{sku, "T332-A", 2})

	till, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer till.Rollback()
	if _, err := till.Exec("SELECT 1 FROM "+h.schema+".inventory_availability WHERE sku = $1 AND location_code = 'T332-C' FOR UPDATE", sku); err != nil {
		t.Fatal(err)
	}
	type out struct {
		res *HopResult
		err error
	}
	done := make(chan out, 1)
	go func() {
		res, err := RejectFulfillmentTask(h.tenant, tasks[0], HopReasonNoStaff, "", "system")
		done <- out{res, err}
	}()
	// Wait until the hop is queued on C's row, then sell two there.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		db.DB.QueryRow(`SELECT COUNT(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%inventory_availability%FOR UPDATE%'`).Scan(&waiting)
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the hop never reached C's stock row")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := till.Exec("UPDATE "+h.schema+".inventory_availability SET available = 1, on_hand = 1 WHERE sku = $1 AND location_code = 'T332-C'", sku); err != nil {
		t.Fatal(err)
	}
	if err := till.Commit(); err != nil {
		t.Fatal(err)
	}
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	if strings.Join(got.res.To, ",") != "T332-B" {
		t.Fatalf("after the till sale: %+v, want B", got.res)
	}
	if r, _ := h.reserved(sku, "T332-C"); r != 0 {
		t.Errorf("C reserved %d after its stock went", r)
	}
}

// A person moves a task to the store they choose; the stock is re-checked,
// and a store without it, or the same store, is refused with nothing changed.
func TestOMSHopMoveByPerson(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S5"
	h.stock(sku, "T332-A", 2)
	h.stock(sku, "T332-B", 2)
	h.stock(sku, "T332-C", 9)
	order, _, tasks := h.order("Web", hopLine{sku, "T332-A", 2})

	if _, err := MoveFulfillmentTask(h.tenant, tasks[0], "T332-A", "", "system"); err == nil {
		t.Error("a move to the same store was allowed")
	}
	if _, err := MoveFulfillmentTask(h.tenant, tasks[0], "T332-Z", "", "system"); err == nil {
		t.Error("a move to a store with no stock was allowed")
	}
	if st, _ := h.doc(tasks[0]); st != "Pending" {
		t.Fatalf("a refused move changed the task: %s", st)
	}
	if r, _ := h.reserved(sku, "T332-A"); r != 2 {
		t.Fatalf("a refused move released A: reserved %d", r)
	}

	res, err := MoveFulfillmentTask(h.tenant, tasks[0], "T332-B", "customer asked", "system")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(res.To, ",") != "T332-B" || res.Rule != "Moved" {
		t.Fatalf("move: %+v, want B (C has more, but a person chose)", res)
	}
	_, nt := h.doc(res.NewTasks[0])
	if strField(nt, "routed_by") != "move" || numFromInterface(nt["hop_no"]) != 0 {
		t.Errorf("moved task record: %v", nt)
	}
	_, old := h.doc(tasks[0])
	if strField(old, "reject_reason") != HopReasonMoved || strField(old, "reject_note") != "customer asked" {
		t.Errorf("old task record: %v", old)
	}

	// The order screen's Switch facility does the same move once the order is
	// with the warehouse; Reallocate stays closed there (a reject re-plans).
	if _, err := SwitchOrderFacility(h.tenant, order, "", "system"); err == nil {
		t.Error("Reallocate was allowed on a released order")
	}
	moved, err := SwitchOrderFacility(h.tenant, order, "T332-C", "system")
	if err != nil || moved != 1 {
		t.Fatalf("switch a released order: moved %d, %v", moved, err)
	}
	if live := h.liveTasks(order); len(live) != 1 || live["T332-C"] == "" {
		t.Fatalf("live tasks after the switch: %v, want one at C", live)
	}
	if r, _ := h.reserved(sku, "T332-B"); r != 0 {
		t.Errorf("B still reserves %d after the switch", r)
	}
}

// A split order: one part waits, the other keeps picking. Retrying the wait
// makes a task for the waiting line only - never a second task for a line
// already being picked.
func TestOMSHopSplitOrderNoDuplicateTasks(t *testing.T) {
	h := newHop332(t)
	const s1, s2 = "T332-S6", "T332-S7"
	h.stock(s1, "T332-A", 1)
	h.stock(s2, "T332-B", 1)
	order, _, tasks := h.order("Web", hopLine{s1, "T332-A", 1}, hopLine{s2, "T332-B", 1})
	if len(tasks) != 2 {
		t.Fatalf("split order released as %d tasks", len(tasks))
	}
	live := h.liveTasks(order)
	// Not on shelf holds A's piece, so a person's Retry (which may pick any
	// store) cannot send it back there.
	if res := h.reject(live["T332-A"], HopReasonNotFound); res.Outcome != HopOutcomeWaiting {
		t.Fatalf("A part: %+v, want waiting", res)
	}
	h.stock(s1, "T332-C", 1)
	if err := ReleaseOrderHoldAs(h.tenant, order, "system"); err != nil {
		t.Fatal(err)
	}
	live2 := h.liveTasks(order)
	if len(live2) != 2 || live2["T332-B"] != live["T332-B"] || live2["T332-C"] == "" {
		t.Fatalf("after the retry: %v, want B's task kept and a new one at C", live2)
	}
	if _, o := h.doc(order); strField(o, "order_status") != OrderStatusReleased {
		t.Errorf("order after the retry: %v", o)
	}
}

// A cancel and a hop do not cross: a hopped order cancels its new task and
// frees its stock; a cancelled task cannot be rejected.
func TestOMSHopCancel(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S8"
	h.stock(sku, "T332-A", 2)
	h.stock(sku, "T332-B", 2)
	order, _, tasks := h.order("Web", hopLine{sku, "T332-A", 2})
	res := h.reject(tasks[0], HopReasonNoStaff)
	if err := CancelOrder(h.tenant, order, "T332-RC-CANCEL", "system"); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.doc(res.NewTasks[0]); st != FulfillmentTaskCancelled {
		t.Errorf("the hopped task after cancel: %s", st)
	}
	if r, _ := h.reserved(sku, "T332-B"); r != 0 {
		t.Errorf("B still reserves %d after cancel", r)
	}
	if _, err := RejectFulfillmentTask(h.tenant, res.NewTasks[0], HopReasonNoStaff, "", "system"); err == nil {
		t.Error("a cancelled task was rejected")
	}
}

// The acceptance timer rejects a task nobody started in time, and it hops.
func TestOMSHopAcceptanceTimer(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S9"
	h.stock(sku, "T332-A", 1)
	h.stock(sku, "T332-B", 1)
	_, _, tasks := h.order("Web", hopLine{sku, "T332-A", 1})
	// Ten years old, against a five-year limit: no other test's task qualifies.
	if _, err := db.DB.Exec("UPDATE "+h.schema+".documents SET created_at = now() - interval '10 years' WHERE id = $1", tasks[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := expireUnacceptedTasks(h.tenant, h.schema, 5*365*24*60); err != nil {
		t.Fatal(err)
	}
	st, d := h.doc(tasks[0])
	if st != "Rejected" || strField(d, "reject_reason") != HopReasonTimeout || strField(d, "hop_outcome") != HopOutcomeHopped {
		t.Fatalf("timed-out task: %s %v", st, d)
	}
}

// The Route panel: the hop, and where a reject would send the open task now,
// with each store's reason.
func TestOMSHopRouteView(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S10"
	h.stock(sku, "T332-A", 9)
	h.stock(sku, "T332-B", 5)
	h.stock(sku, "T332-C", 1)
	order, _, tasks := h.order("Web", hopLine{sku, "T332-A", 2})
	h.reject(tasks[0], HopReasonNoStaff) // to B

	route, err := OrderRoute(h.tenant, order)
	if err != nil {
		t.Fatal(err)
	}
	hops := route["hops"].([]map[string]interface{})
	if len(hops) != 1 || hops[0]["from"] != "T332-A" || hops[0]["why"] != "No staff" {
		t.Fatalf("hops: %v", hops)
	}
	next := route["next"].([]map[string]interface{})
	if len(next) != 1 || next[0]["store"] != "T332-B" {
		t.Fatalf("next: %v", next)
	}
	why := map[string]string{}
	for _, s := range next[0]["stores"].([]map[string]interface{}) {
		why[s["store"].(string)] = s["why"].(string)
	}
	if why["T332-A"] != "Rejected this order" || why["T332-B"] != "This task's store" || !strings.HasPrefix(why["T332-C"], "Short of") {
		t.Errorf("store reasons: %v", why)
	}
}

// The heal finds an order the old reject stranded and puts it to wait for
// stock. Run in a transaction rolled back, so the shared tenant's other
// records are never changed by the test.
func TestOMSHopHealStrandedOrder(t *testing.T) {
	h := newHop332(t)
	const sku = "T332-S11"
	h.stock(sku, "T332-A", 5)
	order, line := h.id("SO"), h.id("SOL")
	t14631Doc(t, h.schema, order, "SalesOrder", OrderStatusReleased, map[string]interface{}{"code": order, "order_status": OrderStatusReleased})
	t14631Doc(t, h.schema, line, "SalesOrderLine", "Reserved", map[string]interface{}{"code": line, "order_id": order, "sku": sku, "qty": 2, "location_code": "T332-A", "line_status": "Reserved"})
	t14631Doc(t, h.schema, h.id("TSK"), "FulfillmentTask", "Rejected", map[string]interface{}{"order_id": order, "location_code": "T332-A", "status": "Rejected",
		"items": []interface{}{map[string]interface{}{"sku": sku, "qty": 2, "line_id": line}}})

	heal := orderRouteHeal()
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	recs, err := heal.records(tx, h.schema, 0)
	if err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, r := range recs {
		listed = listed || r.ID == order
	}
	if !listed {
		t.Fatalf("the stranded order is not listed: %v", recs)
	}
	if err := heal.check(recs[0], "x"); err == nil {
		t.Error("a typed value was accepted")
	}
	if _, _, err := heal.apply(tx, h.schema, nil); err != nil {
		t.Fatal(err)
	}
	var os, ls string
	tx.QueryRow("SELECT data->>'order_status' || '/' || (data->>'hold_reason') FROM "+h.schema+".documents WHERE id = $1", order).Scan(&os)
	tx.QueryRow("SELECT data->>'line_status' || '/' || (data->>'location_code') FROM "+h.schema+".documents WHERE id = $1", line).Scan(&ls)
	if os != "On Hold/"+HoldAllocationFailed || ls != "Pending/" {
		t.Errorf("after the heal: order %q, line %q", os, ls)
	}
}
