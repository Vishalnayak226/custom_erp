package server

import (
	"encoding/json"
	"net/http"

	"wholeops_erp/engines"
)

// Stage 20 Track B.2 (WMS Maturity): putaway, bin-grouped pick lists,
// transfer-order pack/box-mapping, and cycle-count reconciliation. All
// role-open (any authenticated user), matching how handleCheckout and the
// Stage 20.7/20.8 POS session endpoints are scoped - a warehouse operator
// role doesn't exist separately from Store Manager/Cashier/HR-Admin today.

func handlePutaway(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	// Stage 59.4: owner_id (or the owner of grn_id's goods receipt) says whose
	// stock is going away; see engines.PutawayToBinForOwner.
	var req struct {
		BinCode string `json:"bin_code"`
		Sku     string `json:"sku"`
		Qty     int    `json:"qty"`
		OwnerID string `json:"owner_id"`
		GRNID   string `json:"grn_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.BinCode == "" || req.Sku == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'bin_code' and 'sku' are required")
		return
	}
	owner := req.OwnerID
	if owner == "" && req.GRNID != "" {
		owner = engines.ReceiptOwner(tenantID, req.GRNID)
	}
	if !requireRecordInScope(w, r, "Bin", req.BinCode, "putaway") { // 336
		return
	}
	warn := engines.PutawayFillWarning(tenantID, r.Header.Get("Resolved-Location"), req.BinCode, req.Sku, req.Qty) // 146.3.15, before the stock lands
	if err := engines.PutawayToBinForOwner(tenantID, r.Header.Get("Resolved-Location"), req.BinCode, req.Sku, req.Qty, owner, userID); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	out := map[string]string{"status": "success"}
	if warn != "" {
		out["warning"] = warn
	}
	_ = json.NewEncoder(w).Encode(out)
}

// handlePlaceHold (Stage 42.3.5) is the only creation path for a Hold
// document - role-open like handlePutaway, since PlaceHold's own checks
// (Active hold code, qty vs on-hand) are the real gate, not who is allowed
// to call it.
func handlePlaceHold(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		HoldCode     string `json:"hold_code"`
		Sku          string `json:"sku"`
		LocationCode string `json:"location_code"`
		BatchNo      string `json:"batch_no"`
		Qty          int    `json:"qty"`
		Reason       string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.HoldCode == "" || req.Sku == "" || req.LocationCode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'hold_code', 'sku' and 'location_code' are required")
		return
	}
	if !requireStoreInScope(w, r, "Hold", req.LocationCode) { // 336
		return
	}
	holdID, err := engines.PlaceHold(tenantID, req.HoldCode, req.Sku, req.LocationCode, req.BatchNo, req.Qty, req.Reason, userID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success", "id": holdID})
}

func handlePickList(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	taskID := r.URL.Query().Get("task_id")
	if taskID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameter 'task_id' is required")
		return
	}
	if !requireRecordInScope(w, r, "FulfillmentTask", taskID, "pick list") { // 336
		return
	}
	lines, err := engines.GenerateBinPickList(tenantID, taskID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if lines == nil {
		lines = []engines.PickListLine{}
	}
	_ = json.NewEncoder(w).Encode(lines)
}

func handleBinConditionTransition(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		BinCode       string `json:"bin_code"`
		Sku           string `json:"sku"`
		Qty           int    `json:"qty"`
		FromCondition string `json:"from_condition"`
		ToCondition   string `json:"to_condition"`
		OwnerID       string `json:"owner_id"` // Stage 59.4: whose units, in a shared bin
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.BinCode == "" || req.Sku == "" || req.FromCondition == "" || req.ToCondition == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'bin_code', 'sku', 'from_condition', and 'to_condition' are required")
		return
	}
	if !requireRecordInScope(w, r, "Bin", req.BinCode, "condition change") { // 336
		return
	}
	if err := engines.TransitionBinStockConditionForOwner(tenantID, req.BinCode, req.Sku, req.Qty, req.FromCondition, req.ToCondition, req.OwnerID, userID); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success"})
}

// Stage 26.12.3: FulfillmentTask Pick/Pack scan endpoints - see
// engines/fulfillment_pickpack.go's own package doc comment for how this
// relates to (and deliberately doesn't duplicate) the bin-pick-list
// endpoints above. Same role-open convention as the rest of this file.

func handlePickScan(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		TaskID string `json:"task_id"`
		Scan   string `json:"scan"`
		Qty    int    `json:"qty"` // 197.1: optional, units of this code at once (default 1)
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TaskID == "" || req.Scan == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'task_id' and 'scan' are required")
		return
	}
	if req.Qty == 0 {
		req.Qty = 1
	}
	if !requireRecordInScope(w, r, "FulfillmentTask", req.TaskID, "pick") { // 336
		return
	}
	sku, pickedQty, err := engines.ScanPickItemQty(tenantID, req.TaskID, req.Scan, req.Qty)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	// Stage 42.2.2: additive WarehouseTask retrofit, done from the handler
	// (which has Resolved-User-ID) rather than inside ScanPickItem itself,
	// which deliberately keeps its existing signature - see
	// FulfillmentTaskLocationCode's own comment for why.
	if loc, lerr := engines.FulfillmentTaskLocationCode(tenantID, req.TaskID); lerr == nil {
		userID := r.Header.Get("Resolved-User-ID")
		engines.LogCompletedWarehouseTask(tenantID, engines.NewWarehouseTask{
			TaskType: "Pick", LocationCode: loc, Item: sku, Qty: float64(req.Qty),
			SourceDocType: "FulfillmentTask", SourceDocID: req.TaskID,
		}, userID)
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"sku": sku, "picked_qty": pickedQty})
}

func handlePackScan(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		TaskID string `json:"task_id"`
		Scan   string `json:"scan"`
		Qty    int    `json:"qty"` // 197.1: optional, as at pick-scan
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TaskID == "" || req.Scan == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'task_id' and 'scan' are required")
		return
	}
	if req.Qty == 0 {
		req.Qty = 1
	}
	if !requireRecordInScope(w, r, "FulfillmentTask", req.TaskID, "pack") { // 336
		return
	}
	sku, packedQty, err := engines.ScanPackItemQty(tenantID, req.TaskID, req.Scan, req.Qty)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"sku": sku, "packed_qty": packedQty})
}

func handleShortPick(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		TaskID     string `json:"task_id"`
		Sku        string `json:"sku"`
		ReasonCode string `json:"reason_code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TaskID == "" || req.Sku == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'task_id' and 'sku' are required")
		return
	}
	if !requireRecordInScope(w, r, "FulfillmentTask", req.TaskID, "short pick") { // 336
		return
	}
	if err := engines.ShortPickLine(tenantID, req.TaskID, req.Sku, req.ReasonCode); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "short_picked"})
}

func handlePackTransferOrder(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		TransferOrderID string                   `json:"transfer_order_id"`
		Boxes           []map[string]interface{} `json:"boxes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TransferOrderID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'transfer_order_id' is required")
		return
	}
	if err := engines.PackTransferOrder(tenantID, req.TransferOrderID, userID, req.Boxes); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "Packed"})
}

func handleReconcileCycleCount(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	role := r.Header.Get("Resolved-Role")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		CountSession string `json:"count_session"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.CountSession == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'count_session' is required")
		return
	}
	// Stage 73.1.8: also reports lines sent for a blind recount by a
	// configured trigger, and recount lines still waiting to be counted.
	if !requireRecordInScope(w, r, engines.CycleCountSessionScope, req.CountSession, "reconcile") { // 336
		return
	}
	res, err := engines.ReconcileCycleCountDetailed(tenantID, req.CountSession, userID, role)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

// handleCycleCountSessionLines (Stage 55.6) feeds the Cycle Count screen's
// session work table - lines with their state, and book quantities only
// once reconciled.
func handleCycleCountSessionLines(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("count_session")
	if session == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Query parameter 'count_session' is required")
		return
	}
	if !requireRecordInScope(w, r, engines.CycleCountSessionScope, session, "read") { // 336
		return
	}
	lines, err := engines.CycleCountSessionLines(r.Header.Get("Resolved-Tenant-ID"), session)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(lines)
}
