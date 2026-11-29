package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"custom_erp/db"
	"custom_erp/engines"
)

// TestWmsFloorActionsRefuseAnotherStoresRecord (ask 336.1, 336.2): QA picked,
// packed and invoiced another store's work by sending its id. A Store Manager
// at HO is now answered 404 GLOBAL-0004 for each floor action on another
// store's pick task, package, count, loading task and sort slot (the last two
// held to the manifest and pick task they belong to), and 403 GLOBAL-0011 for
// starting a count at another store. Their own store's task is not refused
// for scope, and an Admin is not refused at all.
func TestWmsFloorActionsRefuseAnotherStoresRecord(t *testing.T) {
	db.InitDB(testConnStr())
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/wms/pick-scan", apiMiddleware(handlePickScan))
	mux.HandleFunc("POST /api/v1/wms/pack-complete", apiMiddleware(handlePackCompleteValidated))
	mux.HandleFunc("POST /api/v1/oms/shipping-packages/{id}/invoice", apiMiddleware(handleInvoiceShippingPackage))
	mux.HandleFunc("POST /api/v1/wms/cycle-count/reconcile", apiMiddleware(handleReconcileCycleCount))
	mux.HandleFunc("POST /api/v1/wms/physical-inventory/submit-count", apiMiddleware(handlePhysicalInventorySubmitCount))
	mux.HandleFunc("POST /api/v1/wms/physical-inventory/start", apiMiddleware(handlePhysicalInventoryStart))
	mux.HandleFunc("POST /api/v1/wms/loading/scan", apiMiddleware(handleLoadingScan))
	mux.HandleFunc("POST /api/v1/wms/sortation/confirm", apiMiddleware(handleSortSlotConfirm))
	users := seedGeneratedCaseUsers(t)
	manager, admin := users[engines.RoleStoreManager], users[engines.RoleAdmin]
	sfx := contractUniqueID()
	ip := mfaTestIP()
	const other = "S336-ELSEWHERE"

	mine, theirs := "S336-FT-HO-"+sfx, "S336-FT-X-"+sfx
	stage4934SeedDoc(t, mine, "FulfillmentTask", "HO", map[string]interface{}{"location_code": "HO"})
	stage4934SeedDoc(t, theirs, "FulfillmentTask", other, map[string]interface{}{"location_code": other})
	pkg := "S336-PKG-X-" + sfx
	stage4934SeedDoc(t, pkg, "ShippingPackage", other, map[string]interface{}{"location_code": other, "fulfillment_task_id": theirs})
	session, line := "S336-CS-X-"+sfx, "S336-CCL-X-"+sfx
	stage4934SeedDoc(t, line, "CycleCountLine", other, map[string]interface{}{"count_session": session})
	manifest, loading := "S336-MF-X-"+sfx, "S336-LT-X-"+sfx
	stage4934SeedDoc(t, manifest, "Manifest", other, map[string]interface{}{"location_code": other})
	stage4934SeedDoc(t, loading, "LoadingTask", "", map[string]interface{}{"manifest_id": manifest})
	slot := "S336-SLOT-X-" + sfx
	stage4934SeedDoc(t, slot, "SortSlot", "", map[string]interface{}{"fulfillment_task_id": theirs})

	call := func(token, path string, body interface{}) (int, string, string) {
		rec := doRequestFromIP(t, mux.ServeHTTP, http.MethodPost, path, token, body, ip)
		out := map[string]interface{}{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		code, _ := out["code"].(string)
		return rec.Code, code, rec.Body.String()
	}
	refused := []struct {
		name, path string
		body       interface{}
	}{
		{"pick", "/api/v1/wms/pick-scan", map[string]interface{}{"task_id": theirs, "scan": "S336-NOPE"}},
		{"pack", "/api/v1/wms/pack-complete", map[string]interface{}{"task_id": theirs}},
		{"invoice a package", "/api/v1/oms/shipping-packages/" + pkg + "/invoice", map[string]interface{}{}},
		{"reconcile a count", "/api/v1/wms/cycle-count/reconcile", map[string]interface{}{"count_session": session}},
		{"submit a count", "/api/v1/wms/physical-inventory/submit-count", map[string]interface{}{"line_id": line, "counted_qty": 1}},
		{"load a carton", "/api/v1/wms/loading/scan", map[string]interface{}{"loading_task_id": loading, "package_code": "S336-NOPE"}},
		{"confirm a sort slot", "/api/v1/wms/sortation/confirm", map[string]interface{}{"slot_id": slot, "qty": 1}},
	}
	for _, c := range refused {
		if status, code, body := call(manager, c.path, c.body); status != http.StatusNotFound || code != "GLOBAL-0004" {
			t.Errorf("%s on another store's record by a Store Manager at HO: %d %s, want 404 GLOBAL-0004", c.name, status, body)
		}
	}
	if status, code, body := call(manager, "/api/v1/wms/physical-inventory/start", map[string]interface{}{"location": other}); status != http.StatusForbidden || code != "GLOBAL-0011" || !strings.Contains(body, other) {
		t.Errorf("starting a count at another store by a Store Manager at HO: %d %s, want 403 GLOBAL-0011 naming the store", status, body)
	}

	// Their own store's task is answered on its merits, not as out of scope;
	// an Admin reaches the other store's task the same way.
	if _, code, body := call(manager, "/api/v1/wms/pick-scan", map[string]interface{}{"task_id": mine, "scan": "S336-NOPE"}); code == "GLOBAL-0004" || code == "GLOBAL-0011" {
		t.Errorf("pick on their own store's task was refused for scope: %s", body)
	}
	if _, code, body := call(admin, "/api/v1/wms/pick-scan", map[string]interface{}{"task_id": theirs, "scan": "S336-NOPE"}); code == "GLOBAL-0004" || code == "GLOBAL-0011" {
		t.Errorf("pick on another store's task by an Admin was refused for scope: %s", body)
	}
}
