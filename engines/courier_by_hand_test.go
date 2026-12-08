package engines

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"wholeops_erp/db"
)

// 376.1: a booking no courier holds - Book on the Ship screen, or a courier
// with no connection here - has its Pickup and Cancel recorded by hand. A
// courier named GUIDE failed both with "unsupported courier provider" and the
// parcel was stuck at Make manifest.
func TestCourierByHandPickupAndCancel(t *testing.T) {
	spInitDB()
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	var ready bool
	if err := db.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM ` + schema + `.doctype_meta WHERE name='NDRCase')`).Scan(&ready); err != nil || !ready {
		t.Skip("db/migrations/migrations_stage35_5_courier_integration.sql has not been applied")
	}
	const carrier, loc = "BYHAND376", "TEST-376-LOC"
	cleanup := func() {
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE (doctype IN ('LogisticsBooking','FulfillmentTask') AND id LIKE 'TEST-376-%') OR (doctype='Manifest' AND data->>'courier'=$1)`, carrier)
		_, _ = db.DB.Exec(`DELETE FROM ` + schema + `.audit_logs WHERE details LIKE '%booking=TEST-376-%'`)
	}
	cleanup()
	t.Cleanup(cleanup)
	insert := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec(`INSERT INTO `+schema+`.documents (id,doctype,data,status,created_by) VALUES ($1,$2,$3,$4,'system')`, id, doctype, raw, status); err != nil {
			t.Fatal(err)
		}
	}
	book := func(id string, extra map[string]interface{}) {
		t.Helper()
		task := id + "-FT"
		insert(task, "FulfillmentTask", "Packed", map[string]interface{}{"code": task, "location_code": loc, "order_id": "TEST-376-ORDER"})
		data := map[string]interface{}{"code": id, "order_id": "TEST-376-ORDER", "fulfillment_task_id": task, "carrier": carrier, "destination_pincode": "560001", "status": "AWB Assigned", "awb_number": "AWB" + id}
		for k, v := range extra {
			data[k] = v
		}
		insert(id, "LogisticsBooking", "AWB Assigned", data)
	}
	fields := func(id string) (map[string]interface{}, string) {
		t.Helper()
		var raw []byte
		var status string
		if err := db.DB.QueryRow(`SELECT data, status FROM `+schema+`.documents WHERE id=$1`, id).Scan(&raw, &status); err != nil {
			t.Fatal(err)
		}
		var data map[string]interface{}
		_ = json.Unmarshal(raw, &data)
		return data, status
	}
	audited := func(action, id string) bool {
		var n int
		_ = db.DB.QueryRow(`SELECT count(*) FROM `+schema+`.audit_logs WHERE action=$1 AND details LIKE $2`, action, "%booking="+id+"%").Scan(&n)
		return n > 0
	}
	ctx, when := context.Background(), time.Now().Add(time.Hour)

	// Pickup is recorded here, with the name and time given; a second press
	// answers from the record.
	book("TEST-376-A", nil)
	ref, err := ScheduleCourierPickup(ctx, "default", carrier, "TEST-376-A", "Ravi", when)
	if err != nil || ref != CourierPickupByHand {
		t.Fatalf("pickup by hand: %q %v", ref, err)
	}
	if d, _ := fields("TEST-376-A"); d["pickup_by_hand"] != true || d["pickup_name"] != "Ravi" || d["pickup_scheduled_at"] != when.UTC().Format(time.RFC3339) || d["pickup_claimed_at"] != nil {
		t.Fatalf("pickup record: %v", d)
	}
	if !audited("COURIER_PICKUP_BY_HAND", "TEST-376-A") {
		t.Fatal("the pickup by hand is not in the audit log")
	}
	if ref, err := ScheduleCourierPickup(ctx, "default", carrier, "TEST-376-A", "Someone else", when); err != nil || ref != CourierPickupByHand {
		t.Fatalf("second pickup press: %q %v", ref, err)
	}
	if d, _ := fields("TEST-376-A"); d["pickup_name"] != "Ravi" {
		t.Fatalf("a second press changed the pickup: %v", d["pickup_name"])
	}

	// Cancel is recorded here; the parcel is free to be booked again, and a
	// manifest no longer takes the booking.
	if err := CancelCourierShipment(ctx, "default", carrier, "TEST-376-A"); err != nil {
		t.Fatalf("cancel by hand: %v", err)
	}
	d, status := fields("TEST-376-A")
	if d["cancelled_by_hand"] != true || d["courier_cancelled_at"] == nil || status != "AWB Assigned" {
		t.Fatalf("cancel record: %s %v", status, d)
	}
	if err := CancelCourierShipment(ctx, "default", carrier, "TEST-376-A"); err != nil {
		t.Fatalf("second cancel press: %v", err)
	}
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	live, err := liveBookingForTask(tx, schema, "TEST-376-A-FT")
	_ = tx.Rollback()
	if err != nil || live != "" {
		t.Fatalf("the cancelled booking still holds its parcel: %q %v", live, err)
	}
	if _, _, err := GenerateManifest("default", carrier, loc); err == nil || !strings.Contains(err.Error(), "no AWB-assigned shipments") {
		t.Fatalf("a manifest of only a cancelled booking: %v", err)
	}
	book("TEST-376-B", nil)
	if _, n, err := GenerateManifest("default", carrier, loc); err != nil || n != 1 {
		t.Fatalf("manifest beside a cancelled booking: %d %v", n, err)
	}
	if _, status := fields("TEST-376-A"); status != "AWB Assigned" {
		t.Fatalf("the cancelled booking was manifested: %s", status)
	}

	// A cancelled booking is not picked up, and a manifested one is not
	// cancelled.
	book("TEST-376-C", map[string]interface{}{"courier_cancelled_at": time.Now().UTC().Format(time.RFC3339), "cancelled_by_hand": true})
	if _, err := ScheduleCourierPickup(ctx, "default", carrier, "TEST-376-C", "Ravi", when); err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("pickup of a cancelled booking: %v", err)
	}
	if err := CancelCourierShipment(ctx, "default", carrier, "TEST-376-B"); err == nil || !strings.Contains(err.Error(), "cannot be cancelled") {
		t.Fatalf("cancel of a manifested booking: %v", err)
	}

	// A booking whose send to a courier has no answer may be at the courier:
	// it waits for Resolve, and nothing is recorded.
	book("TEST-376-D", map[string]interface{}{"awb_allocation_claimed_at": time.Now().UTC().Format(time.RFC3339Nano), "awb_booking_state": "uncertain", "awb_booking_provider": "delhivery"})
	_, err = ScheduleCourierPickup(ctx, "default", carrier, "TEST-376-D", "Ravi", when)
	wantCode47118a(t, "pickup of an unanswered booking", err, CourierUnconfirmedCode, "delhivery")
	wantCode47118a(t, "cancel of an unanswered booking", CancelCourierShipment(ctx, "default", carrier, "TEST-376-D"), CourierUnconfirmedCode, "delhivery")
	if d, _ := fields("TEST-376-D"); d["pickup_reference"] != nil || d["courier_cancelled_at"] != nil {
		t.Fatalf("an unanswered booking was changed: %v", d)
	}

	// A booking a courier holds still goes to that courier; one the app has no
	// connection to is refused plainly.
	book("TEST-376-E", map[string]interface{}{"provider_awb": "PAWB-376-E"})
	if _, err := ScheduleCourierPickup(ctx, "default", carrier, "TEST-376-E", "Ravi", when); err == nil || err.Error() != carrier+" is not connected to this app - nothing was sent to it" {
		t.Fatalf("pickup at a courier with no connection: %v", err)
	}
	if d, _ := fields("TEST-376-E"); d["pickup_reference"] != nil || d["pickup_claimed_at"] != nil {
		t.Fatalf("a refused pickup left a record: %v", d)
	}
}
