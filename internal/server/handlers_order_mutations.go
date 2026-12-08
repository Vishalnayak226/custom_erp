package server

import (
	"encoding/json"
	"net/http"
	"wholeops_erp/engines"
)

// Stage 35.3 - the order-mutation HTTP surface: item-level hold/unhold, order
// edit, switch facility, set priority and split.
//
// Each is a POST to the order (or line) it acts on, matching the shape the
// three 26.12.1 routes already use (POST /api/v1/orders/{id}/hold and
// friends), so the console's action bar hits one consistent family of URLs.

// handleHoldOrderLine is 35.3.1: stop one line without stopping the order.
func handleHoldOrderLine(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		ReasonCode string `json:"reason_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	if req.ReasonCode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'reason_code' is required")
		return
	}
	if err := engines.HoldOrderLine(tenantID, r.PathValue("lineId"), req.ReasonCode, r.Header.Get("Resolved-User-ID")); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "held"})
}

// handleReleaseOrderLineHold is 35.3.1's other half.
func handleReleaseOrderLineHold(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if err := engines.ReleaseOrderLineHold(tenantID, r.PathValue("lineId"), r.Header.Get("Resolved-User-ID")); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "released"})
}

// handleEditOrder is 35.3.2. Pointer fields so an omitted key means "leave it
// alone" rather than "blank it" - a partial edit is the normal case here.
func handleEditOrder(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		CustomerName    *string           `json:"customer_name"`
		CustomerPhone   *string           `json:"customer_phone"`
		CustomerRef     *string           `json:"customer_reference"` // Stage 73.2.9
		ShippingAddress *string           `json:"shipping_address"`
		BillingAddress  *string           `json:"billing_address"`
		PaymentStatus   *string           `json:"payment_status"`
		DeliveryDate    *string           `json:"delivery_date"` // Stage 148.32
		CustomFields    map[string]string `json:"custom_fields"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	err := engines.EditSalesOrder(tenantID, r.PathValue("id"), engines.OrderEdit{
		CustomerName:    req.CustomerName,
		CustomerPhone:   req.CustomerPhone,
		CustomerRef:     req.CustomerRef,
		ShippingAddress: req.ShippingAddress,
		BillingAddress:  req.BillingAddress,
		PaymentStatus:   req.PaymentStatus,
		DeliveryDate:    req.DeliveryDate,
		CustomFields:    req.CustomFields,
	}, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
}

// handleSwitchOrderFacility is 35.3.3. An empty location re-runs the
// allocation engine instead of forcing a specific node - that is the console's
// "Reallocate" button.
func handleSwitchOrderFacility(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		LocationCode string `json:"location_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	moved, err := engines.SwitchOrderFacility(tenantID, r.PathValue("id"), req.LocationCode, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "moved", "lines_moved": moved})
}

// handleSetOrderPriority is 35.3.4.
func handleSetOrderPriority(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		Priority string `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	if err := engines.SetOrderPriority(tenantID, r.PathValue("id"), req.Priority, r.Header.Get("Resolved-User-ID")); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "updated", "priority": req.Priority})
}

// handleSplitOrder is 35.3.5.
func handleSplitOrder(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		LineIDs []string `json:"line_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	groupID, err := engines.SplitOrder(tenantID, r.PathValue("id"), req.LineIDs, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "split", "fulfillment_group": groupID})
}

// handlePickQueue exposes 35.3.4's priority-ordered picking worklist - the
// thing that makes the Expedite flag operational rather than decorative.
func handlePickQueue(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	// 197.3: Pick follows the store picked in the top bar, as Pack and Ship do
	// (Stage 106.6); under "All stores", every store or the one asked for.
	location, _ := inventoryStore(r, r.URL.Query().Get("location_code"))
	tasks, err := engines.PickTasksInPriorityOrder(tenantID, location)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"tasks": tasks})
}

// handleEditOrderLines is Stage 73.2.15: quantity changes, removals and new
// lines up to the pick cutoff, re-reserving stock and rechecking payment.
func handleEditOrderLines(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Changes []engines.OrderLineChange `json:"changes"`
		Reason  string                    `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	result, err := engines.EditOrderLines(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), req.Changes, req.Reason, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

// handleSubstituteOrderLine is Stage 73.4.2.5: the line swapped for its
// item's set substitute, as one line edit.
func handleSubstituteOrderLine(w http.ResponseWriter, r *http.Request) {
	result, err := engines.SubstituteOrderLine(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), r.PathValue("lineId"), r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

// handleCreateReplacementOrder is Stage 73.2.15: a no-charge Replacement or
// Reship linked to a shipped order. request_key makes a retry safe.
func handleCreateReplacementOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind       string                    `json:"kind"`
		Lines      []engines.ReplacementLine `json:"lines"`
		Reason     string                    `json:"reason"`
		RequestKey string                    `json:"request_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	orderID, created, err := engines.CreateReplacementOrder(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"),
		req.Kind, req.Lines, req.Reason, req.RequestKey, r.Header.Get("Resolved-User-ID"))
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	if created {
		w.WriteHeader(http.StatusCreated)
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"order_id": orderID, "created": created})
}

// handleOrderPickup is 332.16: the pickup store's two steps on a pickup order.
// action "received" records the parcels shipped to the store; "collected"
// hands the order over, against the pickup code or Checked ID and a name. The
// user must be allowed the pickup store (the order's own store scope).
func handleOrderPickup(w http.ResponseWriter, r *http.Request) {
	tenantID, orderID := r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id")
	var req struct {
		Action      string `json:"action"`
		Code        string `json:"code"`
		CheckedID   bool   `json:"checked_id"`
		CollectedBy string `json:"collected_by"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid payload")
		return
	}
	store, err := engines.PickupOrderStore(tenantID, orderID)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	if !requireStoreInScope(w, r, "FulfillmentTask", store) {
		return
	}
	by := r.Header.Get("Resolved-User-ID")
	switch req.Action {
	case "received":
		n, err := engines.ReceivePickupParcels(tenantID, orderID, by)
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "received", "parcels": n})
	case "collected":
		if err := engines.CollectPickupOrder(tenantID, orderID, engines.PickupCollectInput{
			Code: req.Code, CheckedID: req.CheckedID, CollectedBy: req.CollectedBy}, by); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "collected"})
	default:
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "action must be received or collected")
	}
}
