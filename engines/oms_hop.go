package engines

// Ask 332 (items 332.1-332.8; it builds 325.1 and 325.2): the hopping engine.
//
// A store that cannot fill its pick task rejects it and the order hops. In one
// transaction that also holds the order row, so a cancel cannot cross it:
//   - the task's stock is released at the rejecting store, and for "Not on
//     shelf" or "Damaged" the open pieces are held out of sale until a count;
//   - the client's own routing rules choose the next store
//     (resolveAllocationPlanScoped: the rule chain and the ship-from limits
//     placement uses), skipping every store that already rejected the order;
//   - that store's stock is re-checked under a lock and reserved, and a new
//     task opens there. If the stock went meanwhile, the next store is tried.
//
// No store, the hop limit, the switch off or a channel a person routes: the
// order waits on hold (ALLOCATION_FAILED) instead of being parked at HO, which
// has no stock. The record of each hop sits on the tasks (hop_no, hop_of,
// reject_reason, hopped_to) and in the audit log; no table is added.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	SettingHopAuto           = "oms.hop.auto"
	SettingHopMaxHops        = "oms.hop.max_hops"
	SettingHopManualChannels = "oms.hop.manual_channels"
	SettingHopAcceptMinutes  = "oms.hop.accept_minutes"
	SettingHopHoldStock      = "oms.hop.hold_rejected_stock"

	// hopMaxTries bounds how many stores one hop tries when each one's stock
	// goes before it can be reserved.
	hopMaxTries = 5
)

func init() {
	RegisterSetting(SettingDefinition{Key: SettingHopAuto, Module: "OMS", Label: "Move rejected orders to the next store",
		Type: SettingTypeBool, Default: "true",
		Description: "On: when a store rejects a pick task, the order goes to the next store the routing rules choose. Off: it waits on hold for a person."})
	RegisterSetting(SettingDefinition{Key: SettingHopMaxHops, Module: "OMS", Label: "Most store moves per order",
		Type: SettingTypeInt, Default: "2", Min: settingBound(0),
		Description: "After this many moves, a rejected order waits on hold for a person."})
	RegisterSetting(SettingDefinition{Key: SettingHopManualChannels, Module: "OMS", Label: "Channels a person routes after a reject",
		Type: SettingTypeString, Default: "",
		Description: "Channel names, comma separated. A rejected order from one of them waits on hold for a person instead of moving by itself."})
	RegisterSetting(SettingDefinition{Key: SettingHopAcceptMinutes, Module: "OMS", Label: "Minutes a store has to start a pick task",
		Type: SettingTypeInt, Default: "0", Unit: "minutes", Min: settingBound(0),
		Description: "0 means no limit. A task still not started after this long is rejected as Not accepted in time and moves to the next store. A store with Store hours counts open minutes only."})
	RegisterSetting(SettingDefinition{Key: SettingHopHoldStock, Module: "OMS", Label: "Hold stock a store says is missing",
		Type: SettingTypeBool, Default: "true",
		Description: "On: a reject for Not on shelf or Damaged holds those pieces out of sale and asks the store for a count. The count releases the hold."})
}

// HopReason is one answer to "why can this store not fill the task?".
type HopReason struct {
	Code       string `json:"code"`
	Label      string `json:"label"`
	HoldsStock bool   `json:"holds_stock,omitempty"`
}

const (
	HopReasonNotFound = "not_found"
	HopReasonDamaged  = "damaged"
	HopReasonNoStaff  = "no_staff"
	HopReasonClosed   = "closed"
	HopReasonOther    = "other"
	HopReasonTimeout  = "timeout" // the acceptance timer
	HopReasonMoved    = "moved"   // an OMS user moved the task
)

var hopReasons = []HopReason{
	{HopReasonNotFound, "Not on shelf", true},
	{HopReasonDamaged, "Damaged", true},
	{HopReasonNoStaff, "No staff", false},
	{HopReasonClosed, "Store closed", false},
	{HopReasonOther, "Other", false},
	{HopReasonTimeout, "Not accepted in time", false},
	{HopReasonMoved, "Moved by a person", false},
}

func hopReasonFor(code string) (HopReason, bool) {
	for _, r := range hopReasons {
		if r.Code == code {
			return r, true
		}
	}
	return HopReason{}, false
}

// Hop outcomes.
const (
	HopOutcomeHopped  = "hopped"  // a new task is open at the next store
	HopOutcomeWaiting = "waiting" // no store has the stock: the order waits for stock
	HopOutcomePerson  = "person"  // the hop limit, the switch or the channel: a person routes it
)

// HopResult is what a reject or a move did.
type HopResult struct {
	TaskID   string   `json:"task_id"`
	OrderID  string   `json:"order_id,omitempty"`
	From     string   `json:"from"`
	To       []string `json:"to,omitempty"`
	NewTasks []string `json:"new_tasks,omitempty"`
	Rule     string   `json:"rule,omitempty"`
	Outcome  string   `json:"outcome"`
	Message  string   `json:"message"`
	Held     int      `json:"held,omitempty"` // pieces held for a count at the rejecting store
}

// RejectFulfillmentTask is a store saying it cannot fill a task. reason is a
// HopReason code ("" is Other); note is free text kept on the task.
func RejectFulfillmentTask(tenantID, taskID, reason, note, actor string) (*HopResult, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = HopReasonOther
	}
	if _, ok := hopReasonFor(reason); !ok || reason == HopReasonMoved {
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "reason", Message: "choose why this store cannot fill the task"}
	}
	return hopTask(tenantID, taskID, hopRequest{reason: reason, note: strings.TrimSpace(note), actor: actor})
}

// MoveFulfillmentTask is an OMS user sending an open task to a store they
// choose. The store's stock is re-checked under a lock; the ship-from limits
// and the hop limit do not apply, because a person decided.
func MoveFulfillmentTask(tenantID, taskID, toLocation, note, actor string) (*HopResult, error) {
	to := strings.TrimSpace(toLocation)
	if to == "" {
		return nil, &ValidationError{Code: "GLOBAL-0002", SubFor: "location_code", Message: "choose the store to move the task to"}
	}
	return hopTask(tenantID, taskID, hopRequest{reason: HopReasonMoved, note: strings.TrimSpace(note), actor: actor, to: to})
}

type hopRequest struct{ reason, note, actor, to string }

type hopItem struct {
	sku, lineID string
	qty, open   int // open: not yet picked or marked short
}

func hopTask(tenantID, taskID string, req hopRequest) (*HopResult, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.actor) == "" {
		req.actor = "system"
	}
	reason, _ := hopReasonFor(req.reason)

	var orderRef sql.NullString
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT data->>'order_id' FROM %s.documents WHERE id = $1 AND doctype = 'FulfillmentTask' AND deleted_at IS NULL`, schema),
		taskID).Scan(&orderRef); err == sql.ErrNoRows {
		return nil, &ValidationError{Code: "GLOBAL-0004", Message: fmt.Sprintf("task %s not found", taskID)}
	} else if err != nil {
		return nil, err
	}
	orderID := orderRef.String

	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return nil, err
	}

	// The order row first, then the task: the order release and cancel take
	// the same order, so a cancel and a hop wait for each other.
	var order map[string]interface{}
	if orderID != "" {
		var raw []byte
		err := tx.QueryRow(fmt.Sprintf(
			`SELECT data FROM %s.documents WHERE doctype = 'SalesOrder' AND id = $1 AND deleted_at IS NULL FOR UPDATE`, schema),
			orderID).Scan(&raw)
		if err == nil {
			if err := json.Unmarshal(raw, &order); err != nil {
				return nil, err
			}
		} else if err != sql.ErrNoRows {
			return nil, err
		}
	}

	var raw []byte
	var status string
	if err := tx.QueryRow(fmt.Sprintf(
		`SELECT data, status FROM %s.documents WHERE id = $1 AND doctype = 'FulfillmentTask' FOR UPDATE`, schema),
		taskID).Scan(&raw, &status); err != nil {
		return nil, fmt.Errorf("task %s not found: %v", taskID, err)
	}
	if status == "Dispatched" || status == "Rejected" || status == FulfillmentTaskCancelled {
		return nil, &ValidationError{Code: "GLOBAL-0019", Message: fmt.Sprintf("task %s is already %s", taskID, status)}
	}
	var task map[string]interface{}
	if err := json.Unmarshal(raw, &task); err != nil {
		return nil, err
	}
	from := strField(task, "location_code")
	if req.to != "" && strings.EqualFold(req.to, from) {
		return nil, &ValidationError{Code: "GLOBAL-0019", SubFor: "location_code", Message: fmt.Sprintf("task %s is already at %s", taskID, from)}
	}

	// A. This store lets go of the stock.
	var items []hopItem
	itemsRaw, _ := task["items"].([]interface{})
	for _, v := range itemsRaw {
		it, ok := v.(map[string]interface{})
		if !ok {
			continue
		}
		hi := hopItem{sku: strField(it, "sku"), lineID: strField(it, "line_id"), qty: taskItemQty(it)}
		hi.open = hi.qty - int(numFromInterface(it["picked_qty"])) - int(numFromInterface(it["short_qty"]))
		if hi.open < 0 {
			hi.open = 0
		}
		delete(it, "serial_nos") // Stage 148.1: the next store has its own pieces
		if _, err := tx.Exec(fmt.Sprintf(`
			UPDATE %s.inventory_availability SET reserved = GREATEST(0, reserved - $1), updated_at = CURRENT_TIMESTAMP
			WHERE sku = $2 AND location_code = $3`, schema), hi.qty, hi.sku, from); err != nil {
			return nil, err
		}
		if hi.lineID != "" {
			if _, err := tx.Exec(fmt.Sprintf(
				`DELETE FROM %s.inventory_reservation WHERE line_id = $1 AND location_code = $2`, schema), hi.lineID, from); err != nil {
				return nil, err
			}
		}
		items = append(items, hi)
	}

	// 325.2: pieces the store says are not there are held until a count.
	type heldStock struct {
		id, sku string
		qty     int
	}
	var holds []heldStock
	res := &HopResult{TaskID: taskID, OrderID: orderID, From: from}
	if reason.HoldsStock && GetSettingBoolForSchema(schema, SettingHopHoldStock) {
		for _, it := range items {
			id, err := holdNotFoundTx(tx, schema, fmt.Sprintf("%s on %s", reason.Label, taskID), it.sku, from, it.open, req.actor)
			if err != nil {
				return nil, err
			}
			if id != "" {
				holds = append(holds, heldStock{id, it.sku, it.open})
				res.Held += it.open
			}
		}
	}

	// B. Where it goes.
	lines := make([]SalesOrderLineInput, len(items))
	for i, it := range items {
		lines[i] = SalesOrderLineInput{SKU: it.sku, Qty: it.qty}
	}
	orderOwner := strField(order, "owner_id")
	hopNo := int(numFromInterface(task["hop_no"]))
	var placed map[string][]hopItem
	owners := map[string]string{}
	switch {
	case len(items) == 0:
		res.Outcome = HopOutcomePerson
	case req.to != "":
		// 73.B.6, as Switch facility: a store picked by hand must hold enough
		// of the owner's own stock - never another owner's.
		if owner := strings.TrimSpace(orderOwner); owner != "" {
			need := map[string]int{}
			for _, it := range items {
				need[it.sku] += it.qty
			}
			for _, sku := range hopSortedKeys(need) {
				a, err := OwnerAvailableToSell(tenantID, sku, req.to, owner)
				if err != nil {
					return nil, err
				}
				if a.Available < need[sku] {
					return nil, &ValidationError{Code: "ORDERM-0970", Message: fmt.Sprintf("%s has %d of %s's own %s, the order needs %d - pick a store holding the owner's stock", req.to, a.Available, owner, sku, need[sku])}
				}
			}
		}
		group := map[string][]hopItem{req.to: items}
		short, err := lockHopStockTx(tx, tenantID, schema, group, orderOwner, owners)
		if err != nil {
			return nil, err
		}
		if short != "" {
			return nil, &ValidationError{Code: "GLOBAL-0019", SubFor: "location_code",
				Message: fmt.Sprintf("%s does not have the stock for task %s", req.to, taskID)}
		}
		placed, res.Rule = group, "Moved"
	case !GetSettingBoolForSchema(schema, SettingHopAuto),
		channelListed(GetSettingStringForSchema(schema, SettingHopManualChannels), strField(order, "channel")),
		hopNo >= GetSettingIntForSchema(schema, SettingHopMaxHops),
		strField(order, "pickup_store") != "": // 332.16: the customer chose the store, so a pickup order never hops
		res.Outcome = HopOutcomePerson
	default:
		exclude, err := rejectedStores(tx, schema, orderID)
		if err != nil {
			return nil, err
		}
		exclude[from] = true
		for try := 0; try < hopMaxTries && placed == nil; try++ {
			plan, err := resolveAllocationPlanScoped(tenantID, strField(order, "channel"), ShippingAddressText(order), lines, exclude)
			if err != nil {
				return nil, err
			}
			if plan != nil && strings.TrimSpace(orderOwner) != "" {
				if plan, err = OwnerCheckedPlan(tenantID, orderOwner, lines, plan); err != nil {
					return nil, err
				}
			}
			if plan == nil {
				break
			}
			group := map[string][]hopItem{}
			for i, it := range items {
				group[plan.LineLocations[i]] = append(group[plan.LineLocations[i]], it)
			}
			short, err := lockHopStockTx(tx, tenantID, schema, group, orderOwner, owners)
			if err != nil {
				return nil, err
			}
			if short == "" {
				placed, res.Rule = group, plan.Strategy
				break
			}
			exclude[short] = true // its stock went since the plan read it
		}
		if placed == nil {
			res.Outcome = HopOutcomeWaiting
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if placed != nil {
		res.Outcome = HopOutcomeHopped
		expiresAt := time.Now().Add(time.Duration(GetSettingIntForSchema(schema, "inventory.reservation_ttl_seconds")) * time.Second)
		for _, loc := range hopSortedKeys(placed) {
			var taskItems []interface{}
			for _, it := range placed[loc] {
				if _, err := tx.Exec(fmt.Sprintf(`
					INSERT INTO %s.inventory_reservation (sku, location_code, quantity, reservation_type, expires_at, order_id, line_id)
					VALUES ($1, $2, $3, 'Online', $4, NULLIF($5, ''), NULLIF($6, ''))`, schema),
					it.sku, loc, it.qty, expiresAt, orderID, it.lineID); err != nil {
					return nil, err
				}
				if _, err := tx.Exec(fmt.Sprintf(`
					UPDATE %s.inventory_availability SET reserved = reserved + $1, updated_at = CURRENT_TIMESTAMP
					WHERE sku = $2 AND location_code = $3`, schema), it.qty, it.sku, loc); err != nil {
					return nil, err
				}
				if it.lineID != "" {
					if err := patchDocTx(tx, schema, "SalesOrderLine", it.lineID, map[string]interface{}{"location_code": loc}, ""); err != nil {
						return nil, err
					}
				}
				taskItems = append(taskItems, map[string]interface{}{"sku": it.sku, "qty": it.qty, "line_id": it.lineID})
			}
			newID := NewDocID("TSK")
			// A person's move is not an automatic hop: it keeps the count.
			routedBy, nextHop := "hop", hopNo+1
			if req.to != "" {
				routedBy, nextHop = "move", hopNo
			}
			newTask := map[string]interface{}{
				"code": newID, "order_id": orderID, "location_code": loc, "status": "Pending", "items": taskItems,
				"owner_id": owners[loc], "hop_no": nextHop, "hop_of": taskID, "routed_by": routedBy, "route_rule": res.Rule,
			}
			stampPickup(newTask, order, loc) // 332.16: a person's move of a pickup order ships to the store
			body, err := json.Marshal(newTask)
			if err != nil {
				return nil, err
			}
			if _, err := tx.Exec(fmt.Sprintf(
				`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'FulfillmentTask', $2, 'Pending', $3)`, schema),
				newID, body, req.actor); err != nil {
				return nil, err
			}
			res.To = append(res.To, loc)
			res.NewTasks = append(res.NewTasks, newID)
		}
		res.Message = "Moved to " + strings.Join(res.To, ", ")
	} else {
		// The lines wait unplaced; the order waits on hold.
		for _, it := range items {
			if it.lineID == "" {
				continue
			}
			if err := patchDocTx(tx, schema, "SalesOrderLine", it.lineID,
				map[string]interface{}{"location_code": "", "line_status": "Pending"}, "Pending"); err != nil {
				return nil, err
			}
		}
		res.Message = "No store has the stock · waiting for stock"
		if res.Outcome == HopOutcomePerson {
			res.Message = "Waiting for a person to route it"
		}
		if st := strField(order, "order_status"); order != nil && len(items) > 0 && (st == OrderStatusReleased || st == "Reserved") {
			order["order_status"] = "On Hold"
			order["hold_reason"] = HoldAllocationFailed
			order["hold_owner"] = ""
			order["hold_since"] = now
			order["route_note"] = fmt.Sprintf("%s rejected %s (%s)", from, taskID, reason.Label)
			order["route_by_person"] = res.Outcome == HopOutcomePerson
			order["hop_held"] = true // placed again, it goes back to Pick (332.9)
			body, err := json.Marshal(order)
			if err != nil {
				return nil, err
			}
			if _, err := tx.Exec(fmt.Sprintf(
				`UPDATE %s.documents SET data = $1, status = 'On Hold', updated_at = CURRENT_TIMESTAMP WHERE doctype = 'SalesOrder' AND id = $2`, schema),
				body, orderID); err != nil {
				return nil, err
			}
		}
	}
	if res.Held > 0 {
		res.Message += fmt.Sprintf(" · %d held for a count", res.Held)
	}

	// C. The rejected task keeps the record.
	task["status"] = "Rejected"
	task["reject_reason"] = reason.Code
	task["reject_label"] = reason.Label
	if req.note != "" {
		task["reject_note"] = req.note
	}
	task["rejected_by"] = req.actor
	task["rejected_at"] = now
	task["hop_outcome"] = res.Outcome
	task["hopped_to"] = res.To
	task["new_tasks"] = res.NewTasks
	if err := ReleaseTaskBinStockTx(tx, schema, taskID, ""); err != nil {
		return nil, err
	}
	body, err := json.Marshal(task)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(fmt.Sprintf(
		`UPDATE %s.documents SET data = $1, status = 'Rejected', updated_at = CURRENT_TIMESTAMP WHERE id = $2 AND doctype = 'FulfillmentTask'`, schema),
		body, taskID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	for _, h := range holds {
		raiseNotFoundCount(tenantID, h.id, from, "", h.sku, h.qty,
			fmt.Sprintf("%s rejected as %s: %d not found - count it", taskID, reason.Label, h.qty), req.actor)
	}
	action := "ORDER_HOPPED"
	if res.Outcome != HopOutcomeHopped {
		action = "ORDER_HOP_WAITING"
	}
	LogAuditEvent(tenantID, req.actor, action, "SUCCESS", fmt.Sprintf("Order %s: %s at %s (%s) - %s",
		firstNonEmpty(orderID, "-"), taskID, from, reason.Label, res.Message))
	return res, nil
}

// lockHopStockTx locks each store's stock rows for the group and re-checks
// them, in a fixed order so two hops never lock in opposite orders. It
// returns the first store that cannot cover its part ("" when all can) and
// fills owners with the task owner each store's new task works for.
func lockHopStockTx(tx *sql.Tx, tenantID, schema string, group map[string][]hopItem, orderOwner string, owners map[string]string) (string, error) {
	policy := atsPolicyFor(schema)
	for _, loc := range hopSortedKeys(group) {
		owner, err := ResolveTaskOwnerQ(tx, tenantID, schema, loc, orderOwner)
		if err != nil {
			if _, ok := err.(*ValidationError); ok {
				return loc, nil // a store this order's owner cannot use
			}
			return "", err
		}
		owners[loc] = owner
		need := map[string]int{}
		for _, it := range group[loc] {
			need[it.sku] += it.qty
		}
		for _, sku := range hopSortedKeys(need) {
			var available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held int
			err := tx.QueryRow(fmt.Sprintf(`
				SELECT available, reserved, safety_stock, blocked, qc_hold, damaged, channel_buffer, hold_qty
				FROM %s.inventory_availability WHERE sku = $1 AND location_code = $2 FOR UPDATE`, schema), sku, loc,
			).Scan(&available, &reserved, &safetyStock, &blocked, &qcHold, &damaged, &channelBuffer, &held)
			if err == sql.ErrNoRows {
				return loc, nil
			} else if err != nil {
				return "", err
			}
			if computeATS(policy, available, reserved, safetyStock, blocked, qcHold, damaged, channelBuffer, held) < need[sku] {
				return loc, nil
			}
		}
	}
	return "", nil
}

// rejectedStores is every store that has rejected one of the order's tasks. A
// store a person moved a task away from did not refuse it, so it is not here.
func rejectedStores(q healQuerier, schema, orderID string) (map[string]bool, error) {
	out := map[string]bool{}
	if orderID == "" {
		return out, nil
	}
	rows, err := q.Query(fmt.Sprintf(`
		SELECT DISTINCT COALESCE(data->>'location_code', '') FROM %s.documents
		WHERE doctype = 'FulfillmentTask' AND deleted_at IS NULL AND status = 'Rejected' AND data->>'order_id' = $1
		  AND COALESCE(data->>'reject_reason', '') <> $2`, schema), orderID, HopReasonMoved)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return nil, err
		}
		if loc != "" {
			out[loc] = true
		}
	}
	return out, rows.Err()
}

// patchDocTx merges fields into one document and, when status is given, sets it.
func patchDocTx(tx *sql.Tx, schema, doctype, id string, fields map[string]interface{}, status string) error {
	patch, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, err = tx.Exec(fmt.Sprintf(`
		UPDATE %s.documents SET data = data || $1::jsonb, status = COALESCE(NULLIF($2, ''), status), updated_at = CURRENT_TIMESTAMP
		WHERE doctype = $3 AND id = $4`, schema), string(patch), status, doctype, id)
	return err
}

// channelListed reports whether channel is in a comma-separated list.
func channelListed(list, channel string) bool {
	channel = strings.TrimSpace(channel)
	if channel == "" {
		return false
	}
	for _, c := range strings.Split(list, ",") {
		if strings.EqualFold(strings.TrimSpace(c), channel) {
			return true
		}
	}
	return false
}

func hopSortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// StartHopAcceptanceTimer rejects, as "Not accepted in time", every order's
// pick task still Pending after the client's oms.hop.accept_minutes (0: off),
// so a store that never answers does not hold an order.
func StartHopAcceptanceTimer(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !IsSchedulerLeader() || db.DB == nil {
					continue
				}
				schemas, err := sweepTenantSchemas("oms")
				if err != nil {
					continue
				}
				for _, schema := range schemas {
					mins := GetSettingIntForSchema(schema, SettingHopAcceptMinutes)
					if mins <= 0 {
						continue
					}
					tenantID, err := tenantIDForSchema(schema)
					if err != nil {
						continue
					}
					if _, err := expireUnacceptedTasks(tenantID, schema, mins); err != nil {
						log.Printf("[HOP] %s: %v", schema, err)
					}
				}
			}
		}
	}()
}

// expireUnacceptedTasks is one pass of the acceptance timer for one client.
// 332.15: a store with Store hours is timed in open minutes only; the wall
// clock still picks the candidates, since open minutes never exceed it.
// 332.16: a pickup order's task never hops, so the timer leaves it alone.
func expireUnacceptedTasks(tenantID, schema string, minutes int) (int, error) {
	hours, _ := parseStoreHours(GetSettingStringForSchema(schema, SettingStoreHours))
	closed := parseClosedDays(GetSettingStringForSchema(schema, SettingPromiseClosed))
	limit := 200
	if len(hours) > 0 {
		limit = 2000
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'location_code', ''), EXTRACT(EPOCH FROM now() - created_at)::float8 FROM %s.documents
		WHERE doctype = 'FulfillmentTask' AND deleted_at IS NULL AND status = 'Pending'
		  AND COALESCE(data->>'order_id', '') <> '' AND COALESCE(data->>'pickup_store', '') = ''
		  AND created_at < now() - make_interval(mins => $1)
		ORDER BY created_at, id LIMIT $2`, schema), minutes, limit)
	if err != nil {
		return 0, err
	}
	now := time.Now().In(BusinessLocation())
	var ids []string
	for rows.Next() {
		var id, store string
		var ageSeconds float64
		if err := rows.Scan(&id, &store, &ageSeconds); err != nil {
			rows.Close()
			return 0, err
		}
		if h, ok := hoursFor(hours, store); ok {
			sent := now.Add(-time.Duration(ageSeconds * float64(time.Second)))
			if !openMinutesReach(sent, now, h, closed, minutes) {
				continue
			}
		}
		ids = append(ids, id)
		if len(ids) == 200 {
			break
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if _, err := RejectFulfillmentTask(tenantID, id, HopReasonTimeout, "", "system"); err != nil {
			LogSystemError(tenantID, "", "WARN", "Omnichannel / OMS", fmt.Sprintf("acceptance timer on %s: %v", id, err), "")
			continue
		}
		n++
	}
	return n, nil
}

// routeStoreCap bounds the stores the Route panel lists for one task.
const routeStoreCap = 20

// OrderRoute is the Route panel on the order screen (332.8): each hop the
// order made, and for each open task the store a reject would send it to now,
// with every other store's reason for being passed over. Read-only: it runs
// the same plan a hop runs, without the lock, so it can differ from the hop
// only when stock moves in between.
func OrderRoute(tenantID, orderID string) (map[string]interface{}, error) {
	schema, order, err := fetchSalesOrder(tenantID, orderID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, status, data FROM %s.documents
		WHERE doctype = 'FulfillmentTask' AND deleted_at IS NULL AND data->>'order_id' = $1
		ORDER BY created_at, id`, schema), orderID)
	if err != nil {
		return nil, err
	}
	type taskRow struct {
		id, status string
		data       map[string]interface{}
	}
	var tasks []taskRow
	for rows.Next() {
		var t taskRow
		var raw []byte
		if err := rows.Scan(&t.id, &t.status, &raw); err != nil {
			rows.Close()
			return nil, err
		}
		if err := json.Unmarshal(raw, &t.data); err != nil {
			rows.Close()
			return nil, err
		}
		tasks = append(tasks, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	hops := []map[string]interface{}{}
	rejected := map[string]bool{}
	for _, t := range tasks {
		if t.status != "Rejected" {
			continue
		}
		from := strField(t.data, "location_code")
		if strField(t.data, "reject_reason") != HopReasonMoved {
			rejected[from] = true
		}
		hops = append(hops, map[string]interface{}{
			"task": t.id, "from": from, "to": t.data["hopped_to"], "new_tasks": t.data["new_tasks"],
			"why": firstNonEmpty(strField(t.data, "reject_label"), "Rejected"), "note": strField(t.data, "reject_note"),
			"by": strField(t.data, "rejected_by"), "at": strField(t.data, "rejected_at"), "outcome": strField(t.data, "hop_outcome"),
		})
	}

	channel, addr := strField(order, "channel"), ShippingAddressText(order)
	person := ""
	switch {
	case !GetSettingBoolForSchema(schema, SettingHopAuto):
		person = "Moving rejected orders is off"
	case channelListed(GetSettingStringForSchema(schema, SettingHopManualChannels), channel):
		person = "A person routes " + channel + " orders"
	case strField(order, "pickup_store") != "":
		person = "Pickup orders never move by themselves"
	}
	maxHops := GetSettingIntForSchema(schema, SettingHopMaxHops)
	policy := atsPolicyFor(schema)

	next := []map[string]interface{}{}
	for _, t := range tasks {
		if t.status == "Dispatched" || t.status == "Rejected" || t.status == FulfillmentTaskCancelled {
			continue
		}
		from := strField(t.data, "location_code")
		var lines []SalesOrderLineInput
		var items []map[string]interface{}
		need := map[string]int{}
		raw, _ := t.data["items"].([]interface{})
		for _, v := range raw {
			it, ok := v.(map[string]interface{})
			if !ok {
				continue
			}
			sku, qty := strField(it, "sku"), taskItemQty(it)
			lines = append(lines, SalesOrderLineInput{SKU: sku, Qty: qty})
			items = append(items, map[string]interface{}{"sku": sku, "qty": qty})
			need[sku] += qty
		}
		entry := map[string]interface{}{"task": t.id, "store": from}
		why := person
		if why == "" && int(numFromInterface(t.data["hop_no"])) >= maxHops {
			why = fmt.Sprintf("It has moved %d times", maxHops)
		}
		if why != "" || len(lines) == 0 {
			entry["next"], entry["why"] = "", firstNonEmpty(why, "Nothing left to move")
			next = append(next, entry)
			continue
		}

		exclude := map[string]bool{from: true}
		for s := range rejected {
			exclude[s] = true
		}
		chosen := map[string]bool{}
		plan, err := resolveAllocationPlanScoped(tenantID, channel, addr, lines, exclude)
		if err != nil {
			return nil, err
		}
		if plan != nil && strField(order, "owner_id") != "" {
			if plan, err = OwnerCheckedPlan(tenantID, strField(order, "owner_id"), lines, plan); err != nil {
				return nil, err
			}
		}
		if plan != nil {
			for _, l := range plan.LineLocations {
				chosen[l] = true
			}
			entry["next"], entry["rule"] = strings.Join(hopSortedKeys(chosen), ", "), plan.Strategy
		} else {
			entry["next"], entry["why"] = "", "No store has the stock · it would wait for stock"
		}

		// Why each other store was passed over.
		covering, err := qualifyingLocationsFor(schema, items, nil)
		if err != nil {
			return nil, err
		}
		limited, err := applyShipLimits(schema, covering, newSourceScope(channel, addr))
		if err != nil {
			return nil, err
		}
		mayShip := map[string]bool{}
		for _, c := range limited {
			mayShip[c.code] = true
		}
		skus := hopSortedKeys(need)
		stock := map[string]map[string]int{} // store -> sku -> ATS
		srows, err := db.DB.Query(fmt.Sprintf(`
			SELECT location_code, sku, available, reserved, safety_stock, blocked, qc_hold, damaged, channel_buffer, hold_qty
			FROM %s.inventory_availability WHERE sku = ANY($1)`, schema), pq.Array(skus))
		if err != nil {
			return nil, err
		}
		for srows.Next() {
			var loc, sku string
			var a, r, s, b, q, d, c, h int
			if err := srows.Scan(&loc, &sku, &a, &r, &s, &b, &q, &d, &c, &h); err != nil {
				srows.Close()
				return nil, err
			}
			if stock[loc] == nil {
				stock[loc] = map[string]int{}
			}
			stock[loc][sku] = computeATS(policy, a, r, s, b, q, d, c, h)
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return nil, err
		}

		stores := []map[string]interface{}{}
		for _, loc := range hopSortedKeys(stock) {
			reason := "Ranked lower"
			switch {
			case chosen[loc]:
				reason = "Chosen"
			case loc == from:
				reason = "This task's store"
			case rejected[loc]:
				reason = "Rejected this order"
			default:
				for _, sku := range skus {
					if has := stock[loc][sku]; has < need[sku] {
						reason = fmt.Sprintf("Short of %s (has %d, needs %d)", sku, has, need[sku])
						break
					}
				}
				if reason == "Ranked lower" && !mayShip[loc] {
					reason = "Ship-from limit"
				}
			}
			stores = append(stores, map[string]interface{}{"store": loc, "why": reason})
		}
		// Chosen first, then the stores that had the stock, then the rest.
		rank := func(why string) int {
			switch {
			case why == "Chosen":
				return 0
			case why == "Ranked lower" || why == "Ship-from limit":
				return 1
			}
			return 2
		}
		sort.SliceStable(stores, func(i, j int) bool { return rank(stores[i]["why"].(string)) < rank(stores[j]["why"].(string)) })
		if len(stores) > routeStoreCap {
			entry["more"] = len(stores) - routeStoreCap
			stores = stores[:routeStoreCap]
		}
		entry["stores"] = stores
		next = append(next, entry)
	}
	return map[string]interface{}{"hops": hops, "next": next}, nil
}

// moveReleasedOrderTasks is Switch facility on an order already with the
// warehouse (332.7). Each open pick task not at the store moves there through
// the hop, one task per transaction, so a refusal leaves the tasks before it
// moved and the rest untouched. It returns how many order lines moved.
func moveReleasedOrderTasks(tenantID, schema, orderID, toLocation, actor string) (int, error) {
	toLocation = strings.TrimSpace(toLocation)
	if toLocation == "" {
		return 0, &ValidationError{Code: "GLOBAL-0019", SubFor: "location_code",
			Message: "Reallocate is closed once the order is with the warehouse. Reject its pick task, or switch it to a store."}
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(jsonb_array_length(data->'items'), 0) FROM %s.documents
		WHERE doctype = 'FulfillmentTask' AND deleted_at IS NULL AND data->>'order_id' = $1
		  AND status NOT IN ('Dispatched', 'Rejected', 'Cancelled')
		  AND COALESCE(data->>'location_code', '') <> $2
		ORDER BY id`, schema), orderID, toLocation)
	if err != nil {
		return 0, err
	}
	type openTask struct {
		id    string
		lines int
	}
	var tasks []openTask
	for rows.Next() {
		var t openTask
		if err := rows.Scan(&t.id, &t.lines); err != nil {
			rows.Close()
			return 0, err
		}
		tasks = append(tasks, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(tasks) == 0 {
		return 0, &ValidationError{Code: "GLOBAL-0019", SubFor: "location_code",
			Message: fmt.Sprintf("Every open pick task of order %s is already at %s.", orderID, toLocation)}
	}
	moved := 0
	for _, t := range tasks {
		if _, err := MoveFulfillmentTask(tenantID, t.id, toLocation, "", actor); err != nil {
			return moved, err
		}
		moved += t.lines
	}
	return moved, nil
}
