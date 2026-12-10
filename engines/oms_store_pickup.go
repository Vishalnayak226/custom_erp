package engines

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"time"

	"wholeops_erp/db"
)

// 332.16 Store pickup and ship-to-store (plan D8, ask 355).
//
// A pickup order names the store the customer collects from (pickup_store).
// That store's own address is the ship-to, so routing, the courier booking and
// the invoice all see a real address. The pickup store is tried first; when it
// lacks the stock, routing picks another store, which packs it and ships it to
// the pickup store (pickup_leg "To store"). A pickup order never hops by itself.
//
// pickup_status on the order walks "" -> On the way -> Ready for pickup ->
// Collected. Ready is reached when every live task is packed at the pickup
// store or received there; it sends the "Ready for Pickup" notification with a
// 6-digit code. Only the code's hash is kept, so the code is not readable from
// the order. Collected asks for that code, or for Checked ID with the name of
// who collected; it dispatches what is still packed, ships the order (draft
// invoice), then marks it Delivered.

const (
	PickupOnTheWay   = "On the way"
	PickupReady      = "Ready for pickup"
	PickupCollected  = "Collected"
	PickupLegToStore = "To store"
)

// applyPickupStore checks the pickup store and makes its address the ship-to.
func applyPickupStore(tenantID string, in *SalesOrderInput) error {
	code := strings.TrimSpace(in.PickupStore)
	in.PickupStore = code
	if code == "" {
		return nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	var id, status string
	var raw []byte
	err = db.DB.QueryRow(fmt.Sprintf(
		`SELECT id, COALESCE(status, ''), data FROM %s.documents WHERE doctype = 'Location' AND lower(id) = lower($1) AND deleted_at IS NULL ORDER BY id LIMIT 1`, schema),
		code).Scan(&id, &status, &raw)
	if err == sql.ErrNoRows {
		return &ValidationError{Code: "GLOBAL-0004", SubFor: "SalesOrder", Message: fmt.Sprintf("Pickup store %q is not a location.", code)}
	} else if err != nil {
		return err
	}
	if status != "" && status != "Active" {
		return &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: fmt.Sprintf("Pickup store %s is %s.", id, status)}
	}
	var loc map[string]interface{}
	_ = json.Unmarshal(raw, &loc)
	pin := strings.TrimSpace(strField(loc, "pincode"))
	if pin == "" {
		return &ValidationError{Code: "GLOBAL-0001", SubFor: "SalesOrder", Message: fmt.Sprintf("Add the PIN code of %s under Locations first.", id)}
	}
	name := strings.TrimSpace(strField(loc, "name"))
	if name == "" {
		name = id
	}
	addr := name
	if a := strings.TrimSpace(strField(loc, "address")); a != "" {
		addr += ", " + a
	}
	in.PickupStore = id
	in.ShippingAddress, in.ShippingLine2 = addr, ""
	in.ShippingCity, in.ShippingState, in.ShippingPincode = strings.TrimSpace(strField(loc, "city")), strings.TrimSpace(strField(loc, "state")), pin
	return nil
}

// stampPickup marks a new task of a pickup order: the store it is for, and
// "To store" when another store ships it there.
func stampPickup(task, order map[string]interface{}, location string) {
	ps := strField(order, "pickup_store")
	if ps == "" {
		return
	}
	task["pickup_store"] = ps
	if !strings.EqualFold(location, ps) {
		task["pickup_leg"] = PickupLegToStore
	}
}

// pickupAfterPack readies a pickup order once its task is packed at the
// pickup store. It never fails the pack.
func pickupAfterPack(tenantID, taskID string) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	var orderID, ps, loc string
	if db.DB.QueryRow(fmt.Sprintf(
		`SELECT COALESCE(data->>'order_id', ''), COALESCE(data->>'pickup_store', ''), COALESCE(data->>'location_code', '')
		 FROM %s.documents WHERE doctype = 'FulfillmentTask' AND id = $1`, schema), taskID).Scan(&orderID, &ps, &loc) != nil {
		return
	}
	if orderID == "" || ps == "" || !strings.EqualFold(ps, loc) {
		return
	}
	if err := evaluatePickupReady(tenantID, orderID, "system"); err != nil {
		LogSystemError(tenantID, "", "ERROR", "pickupAfterPack", fmt.Sprintf("pickup order %s not readied: %v", orderID, err), "")
	}
}

// markPickupOnTheWay notes that a parcel left for the pickup store. It runs
// after every dispatch (evaluateOrderShipmentClosure) and changes nothing for
// any other order.
func markPickupOnTheWay(schema, orderID string) error {
	_, err := db.DB.Exec(fmt.Sprintf(`
		UPDATE %[1]s.documents o SET data = o.data || jsonb_build_object('pickup_status', $2::text), updated_at = CURRENT_TIMESTAMP
		WHERE o.doctype = 'SalesOrder' AND o.id = $1 AND COALESCE(o.data->>'pickup_store', '') <> '' AND COALESCE(o.data->>'pickup_status', '') = ''
		  AND EXISTS (SELECT 1 FROM %[1]s.documents t WHERE t.doctype = 'FulfillmentTask' AND t.data->>'order_id' = $1
		      AND t.status = 'Dispatched' AND t.data->>'pickup_leg' = $3 AND t.deleted_at IS NULL)`, schema),
		orderID, PickupOnTheWay, PickupLegToStore)
	return err
}

// pickupTask is one live task of a pickup order.
type pickupTask struct {
	id, status, leg, received string
}

func pickupLiveTasks(q interface {
	Query(string, ...interface{}) (*sql.Rows, error)
}, schema, orderID string) ([]pickupTask, error) {
	rows, err := q.Query(fmt.Sprintf(
		`SELECT id, COALESCE(status, ''), COALESCE(data->>'pickup_leg', ''), COALESCE(data->>'received_at_store', '')
		 FROM %s.documents WHERE doctype = 'FulfillmentTask' AND data->>'order_id' = $1 AND deleted_at IS NULL
		   AND COALESCE(status, '') NOT IN ('Rejected', 'Cancelled') ORDER BY id`, schema), orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []pickupTask
	for rows.Next() {
		var t pickupTask
		if err := rows.Scan(&t.id, &t.status, &t.leg, &t.received); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// evaluatePickupReady makes a pickup order Ready for pickup when every live
// task is packed at the store or received there, and every open line is in a
// task. It sends the code once; calling it again changes nothing.
func evaluatePickupReady(tenantID, orderID, by string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	var raw []byte
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT COALESCE(status, ''), data FROM %s.documents WHERE doctype = 'SalesOrder' AND id = $1 AND deleted_at IS NULL FOR UPDATE`, schema),
		orderID).Scan(&status, &raw); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	var order map[string]interface{}
	if err := json.Unmarshal(raw, &order); err != nil {
		return err
	}
	ps := strField(order, "pickup_store")
	if st := strField(order, "pickup_status"); ps == "" || st == PickupReady || st == PickupCollected {
		return nil
	}
	switch status {
	case "Cancelled", "Closed", "Delivered", "On Hold":
		return nil
	}
	tasks, err := pickupLiveTasks(tx, schema, orderID)
	if err != nil || len(tasks) == 0 {
		return err
	}
	for _, t := range tasks {
		if t.leg == PickupLegToStore {
			if t.received == "" {
				return nil
			}
		} else if t.status != "Packed" && t.status != "Dispatched" {
			return nil
		}
	}
	// A line still waiting for stock is in no task yet: not ready.
	var waiting int
	if err := tx.QueryRow(fmt.Sprintf(`
		SELECT COUNT(*) FROM %[1]s.documents l WHERE l.doctype = 'SalesOrderLine' AND l.data->>'order_id' = $1 AND l.deleted_at IS NULL
		  AND COALESCE(l.data->>'line_status', '') <> 'Cancelled'
		  AND NOT EXISTS (SELECT 1 FROM %[1]s.documents t, jsonb_array_elements(COALESCE(t.data->'items', '[]'::jsonb)) it
		      WHERE t.doctype = 'FulfillmentTask' AND t.data->>'order_id' = $1 AND t.deleted_at IS NULL
		        AND COALESCE(t.status, '') NOT IN ('Rejected', 'Cancelled') AND it->>'line_id' = l.id)`, schema), orderID).Scan(&waiting); err != nil {
		return err
	}
	if waiting > 0 {
		return nil
	}
	code, err := newPickupCode()
	if err != nil {
		return err
	}
	patch, _ := json.Marshal(map[string]interface{}{
		"pickup_status": PickupReady, "pickup_code_hash": pickupCodeHash(orderID, code), "ready_at": time.Now().UTC().Format(time.RFC3339),
	})
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = data || $2::jsonb, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $1`, schema),
		orderID, string(patch)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	DispatchNotification(tenantID, "Ready for Pickup", orderID, map[string]string{
		"pickup_code": code, "pickup_store": ps, "store_name": locationName(schema, ps)})
	LogAuditEvent(tenantID, by, "PICKUP_READY", "SUCCESS", fmt.Sprintf("Order %s ready for pickup at %s", orderID, ps))
	return nil
}

// locationName is the location's name, else its code.
func locationName(schema, code string) string {
	var name string
	_ = db.DB.QueryRow(fmt.Sprintf(
		`SELECT COALESCE(data->>'name', '') FROM %s.documents WHERE doctype = 'Location' AND id = $1`, schema), code).Scan(&name)
	if name == "" {
		return code
	}
	return name
}

func newPickupCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func pickupCodeHash(orderID, code string) string {
	sum := sha256.Sum256([]byte(orderID + ":" + strings.TrimSpace(code)))
	return hex.EncodeToString(sum[:])
}

// markParcelAtStore stamps a "To store" task as received at the pickup store.
// It returns false when there was nothing to stamp.
func markParcelAtStore(schema, taskID, by string) (bool, error) {
	patch, _ := json.Marshal(map[string]string{"received_at_store": time.Now().UTC().Format(time.RFC3339), "received_by": by})
	res, err := db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = data || $2::jsonb, updated_at = CURRENT_TIMESTAMP
		 WHERE doctype = 'FulfillmentTask' AND id = $1 AND data->>'pickup_leg' = $3 AND COALESCE(data->>'received_at_store', '') = ''`, schema),
		taskID, string(patch), PickupLegToStore)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// pickupParcelDelivered is RecordDeliveryEvent's turn for a pickup order: a
// parcel "Delivered" reached the pickup store, not the customer. It reports
// true when the order is a pickup order (the caller then sends nothing).
func pickupParcelDelivered(tenantID, orderID, taskID, by string) bool {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return false
	}
	var ps string
	if db.DB.QueryRow(fmt.Sprintf(
		`SELECT COALESCE(data->>'pickup_store', '') FROM %s.documents WHERE doctype = 'SalesOrder' AND id = $1`, schema), orderID).Scan(&ps) != nil || ps == "" {
		return false
	}
	if taskID != "" {
		if _, err := markParcelAtStore(schema, taskID, by); err != nil {
			LogSystemError(tenantID, "", "ERROR", "pickupParcelDelivered", fmt.Sprintf("task %s not marked received: %v", taskID, err), "")
		}
	}
	if err := evaluatePickupReady(tenantID, orderID, by); err != nil {
		LogSystemError(tenantID, "", "ERROR", "pickupParcelDelivered", fmt.Sprintf("pickup order %s not readied: %v", orderID, err), "")
	}
	return true
}

// PickupOrderStore is the store a pickup order is collected from ("" when it
// is not a pickup order). The route checks the user may act for that store.
func PickupOrderStore(tenantID, orderID string) (string, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", err
	}
	var ps string
	err = db.DB.QueryRow(fmt.Sprintf(
		`SELECT COALESCE(data->>'pickup_store', '') FROM %s.documents WHERE doctype = 'SalesOrder' AND id = $1 AND deleted_at IS NULL`, schema), orderID).Scan(&ps)
	if err == sql.ErrNoRows {
		return "", &ValidationError{Code: "GLOBAL-0004", SubFor: "SalesOrder", Message: fmt.Sprintf("Order %s not found.", orderID)}
	}
	return ps, err
}

// ReceivePickupParcels records that the parcels shipped to the pickup store
// have arrived: each dispatched "To store" task is marked received (through
// its courier booking when one is still on the way), then the order is
// readied. Calling it again changes nothing.
func ReceivePickupParcels(tenantID, orderID, by string) (int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	ps, err := PickupOrderStore(tenantID, orderID)
	if err != nil {
		return 0, err
	}
	if ps == "" {
		return 0, &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: fmt.Sprintf("Order %s is not a pickup order.", orderID)}
	}
	tasks, err := pickupLiveTasks(db.DB, schema, orderID)
	if err != nil {
		return 0, err
	}
	received, onTheWay := 0, 0
	for _, t := range tasks {
		if t.leg != PickupLegToStore || t.received != "" {
			continue
		}
		if t.status != "Dispatched" {
			onTheWay++
			continue
		}
		var bookingID string
		_ = db.DB.QueryRow(fmt.Sprintf(
			`SELECT id FROM %s.documents WHERE doctype = 'LogisticsBooking' AND data->>'fulfillment_task_id' = $1 AND deleted_at IS NULL
			   AND COALESCE(data->>'shipment_direction', '') <> 'Reverse' AND status IN ('Handed Over', 'In-Transit') ORDER BY id LIMIT 1`, schema),
			t.id).Scan(&bookingID)
		if bookingID != "" {
			if err := RecordDeliveryEvent(tenantID, bookingID, "Delivered", by); err != nil {
				return received, err
			}
		}
		ok, err := markParcelAtStore(schema, t.id, by)
		if err != nil {
			return received, err
		}
		if ok || bookingID != "" {
			received++
		}
	}
	if received == 0 {
		if onTheWay > 0 {
			return 0, &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: "Not dispatched to the store yet."}
		}
		return 0, &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: "Nothing on the way to the store."}
	}
	LogAuditEvent(tenantID, by, "PICKUP_RECEIVED", "SUCCESS", fmt.Sprintf("Order %s: %d parcel(s) received at %s", orderID, received, ps))
	return received, evaluatePickupReady(tenantID, orderID, by)
}

// PickupCollectInput is how the customer was checked at the counter: the
// pickup code, or Checked ID with the name of who collected.
type PickupCollectInput struct {
	Code        string
	CheckedID   bool
	CollectedBy string
}

// CollectPickupOrder hands a ready pickup order to the customer. It records
// the collection under the order lock, then dispatches what is still packed,
// ships the order (draft invoice) and marks it Delivered. A dispatch that
// fails puts the order back to Ready for pickup; a retry after a crash
// finishes the steps left.
func CollectPickupOrder(tenantID, orderID string, in PickupCollectInput, by string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	var raw []byte
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT COALESCE(status, ''), data FROM %s.documents WHERE doctype = 'SalesOrder' AND id = $1 AND deleted_at IS NULL FOR UPDATE`, schema),
		orderID).Scan(&status, &raw); err != nil {
		if err == sql.ErrNoRows {
			return &ValidationError{Code: "GLOBAL-0004", SubFor: "SalesOrder", Message: fmt.Sprintf("Order %s not found.", orderID)}
		}
		return err
	}
	var order map[string]interface{}
	if err := json.Unmarshal(raw, &order); err != nil {
		return err
	}
	ps := strField(order, "pickup_store")
	if ps == "" {
		return &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: fmt.Sprintf("Order %s is not a pickup order.", orderID)}
	}
	switch st := strField(order, "pickup_status"); {
	case st == PickupCollected:
		tx.Rollback()
		if status == "Delivered" {
			return &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: "Already collected."}
		}
		return finishPickupCollect(tenantID, schema, orderID, ps, by, false)
	case status == "Cancelled" || status == "Closed":
		return &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: fmt.Sprintf("Order %s is %s.", orderID, status)}
	case st != PickupReady:
		return &ValidationError{Code: "GLOBAL-0019", SubFor: "SalesOrder", Message: "Not ready for pickup yet."}
	}
	code, who := strings.TrimSpace(in.Code), strings.TrimSpace(in.CollectedBy)
	check := "Code"
	switch {
	case code != "":
		if pickupCodeHash(orderID, code) != strField(order, "pickup_code_hash") {
			return &ValidationError{Code: "GLOBAL-0002", SubFor: "SalesOrder", Message: "Wrong pickup code."}
		}
		if who == "" {
			who = strField(order, "customer_name")
		}
	case in.CheckedID && who != "":
		check = "Checked ID"
	default:
		return &ValidationError{Code: "GLOBAL-0001", SubFor: "SalesOrder", Message: "Type the pickup code, or tick Checked ID and type who collected."}
	}
	patch, _ := json.Marshal(map[string]interface{}{
		"pickup_status": PickupCollected, "collected_at": time.Now().UTC().Format(time.RFC3339),
		"collected_by": who, "collect_check": check, "collect_recorded_by": by,
	})
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = data || $2::jsonb, updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $1`, schema),
		orderID, string(patch)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	LogAuditEvent(tenantID, by, "PICKUP_COLLECTED", "SUCCESS", fmt.Sprintf("Order %s collected at %s by %s (%s)", orderID, ps, who, check))
	return finishPickupCollect(tenantID, schema, orderID, ps, by, true)
}

// billPickupParcels does for the parcels packed at the pickup store what
// HandoverManifest does for a courier's: they leave (Shipped) and each gets
// its ERP bill under its OMS bill's number, before the order closes. Parcels
// shipped to the store were billed at their own handover. Safe to run again.
func billPickupParcels(tenantID, schema, orderID, ps, by string) error {
	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT id FROM %s.documents WHERE doctype = 'ShippingPackage' AND data->>'order_id' = $1 AND deleted_at IS NULL
		   AND lower(COALESCE(data->>'location_code', '')) = lower($2) ORDER BY id`, schema), orderID, ps)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, id := range ids {
		p, err := loadShippingPackage(schema, id)
		if err != nil {
			return err
		}
		if p.Status == "Invoiced" {
			p.Status = "Shipped"
			if err := p.save(dbExecer{}, schema); err != nil {
				return fmt.Errorf("package %s not marked shipped: %v", id, err)
			}
		}
		if p.Status != "Shipped" {
			continue
		}
		if _, err := RaiseERPBillForPackage(tenantID, id, by); err != nil {
			LogSystemError(tenantID, "", "ERROR", "oms-erp-bill", fmt.Sprintf("pickup order %s, package %s: %v", orderID, id, err), "")
		}
	}
	return nil
}

// finishPickupCollect dispatches what is still packed, ships the order and
// marks it Delivered. first: the collection was recorded just now, so a failed
// dispatch puts the order back to Ready for pickup.
func finishPickupCollect(tenantID, schema, orderID, ps, by string, first bool) error {
	tasks, err := pickupLiveTasks(db.DB, schema, orderID)
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if t.status == "Dispatched" {
			continue
		}
		if err := TransitionTaskStatus(tenantID, t.id, "Dispatched"); err != nil {
			if first {
				if _, errBack := db.DB.Exec(fmt.Sprintf(
					`UPDATE %s.documents SET data = (data - 'collected_at' - 'collected_by' - 'collect_check' - 'collect_recorded_by') || jsonb_build_object('pickup_status', $2::text),
					 updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $1`, schema), orderID, PickupReady); errBack != nil {
					LogSystemError(tenantID, "", "ERROR", "CollectPickupOrder", fmt.Sprintf("order %s not put back to Ready: %v", orderID, errBack), "")
				}
				LogAuditEvent(tenantID, by, "PICKUP_COLLECTED", "FAILED", fmt.Sprintf("Order %s back to Ready for pickup: %v", orderID, err))
			}
			return err
		}
	}
	if err := billPickupParcels(tenantID, schema, orderID, ps, by); err != nil {
		return err
	}
	if err := evaluateOrderShipmentClosure(tenantID, schema, orderID, by); err != nil {
		return err
	}
	res, err := db.DB.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = jsonb_set(data, '{order_status}', '"Delivered"'), status = 'Delivered', updated_at = CURRENT_TIMESTAMP
		 WHERE doctype = 'SalesOrder' AND id = $1 AND status = 'Shipped'`, schema), orderID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	DispatchNotification(tenantID, "Order Delivered", orderID, map[string]string{"pickup_store": ps})
	if err := loyaltyOnlineOrderDelivered(tenantID, orderID); err != nil {
		LogSystemError(tenantID, by, "ERROR", "CollectPickupOrder", fmt.Sprintf("online order points for %s not given: %v", orderID, err), "")
	}
	return nil
}
