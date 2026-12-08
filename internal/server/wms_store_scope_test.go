package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"wholeops_erp/db"
	"wholeops_erp/engines"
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

// TestShippingActionsRefuseAnotherStoresRecord (319.3): the Guide org cycle
// booked, manifested and handed over another store's order by id. A Store
// Manager at HO is now answered 404 GLOBAL-0004 for a status change on another
// store's pick task, booking it, handing over its manifest, its tracking, RTO
// and courier AWB, pickup and cancel, an NDR case on it, and starting its
// warehouse task (a booking is held to its pick task, else its manifest; an
// NDR case to its booking), and 403 GLOBAL-0011 naming the store for building
// a manifest, opening the work queue or assembling a bundle there. Their own
// store's task is not refused for scope, and an Admin is not refused at all.
func TestShippingActionsRefuseAnotherStoresRecord(t *testing.T) {
	db.InitDB(testConnStr())
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/fulfillment/task/transition", apiMiddleware(handleFulfillmentTaskTransition))
	mux.HandleFunc("POST /api/v1/marketplace/logistics/book", apiMiddleware(handleLogisticsBook))
	mux.HandleFunc("POST /api/v1/marketplace/logistics/manifest", apiMiddleware(handleGenerateManifest))
	mux.HandleFunc("POST /api/v1/marketplace/logistics/manifest/handover", apiMiddleware(handleHandoverManifest))
	mux.HandleFunc("POST /api/v1/marketplace/logistics/tracking", apiMiddleware(handleShipmentTracking))
	mux.HandleFunc("POST /api/v1/marketplace/logistics/rto", apiMiddleware(handleShipmentRTO))
	mux.HandleFunc("POST /api/v1/marketplace/couriers/{provider}/awb", apiMiddleware(handleCourierAllocateAWB))
	mux.HandleFunc("POST /api/v1/marketplace/couriers/{provider}/pickup", apiMiddleware(handleCourierPickup))
	mux.HandleFunc("POST /api/v1/marketplace/couriers/{provider}/cancel", apiMiddleware(handleCourierCancel))
	mux.HandleFunc("POST /api/v1/marketplace/ndr/{id}/resolve", apiMiddleware(handleNDRResolve))
	mux.HandleFunc("POST /api/v1/wms/work-queue", apiMiddleware(handleWorkQueue))
	mux.HandleFunc("POST /api/v1/wms/bundles/{operation}", apiMiddleware(handleBundleAssembly))
	users := seedGeneratedCaseUsers(t)
	manager, admin := users[engines.RoleStoreManager], users[engines.RoleAdmin]
	sfx := contractUniqueID()
	ip := mfaTestIP()
	const other = "S3193-ELSEWHERE"

	mine, theirs := "S3193-FT-HO-"+sfx, "S3193-FT-X-"+sfx
	stage4934SeedDoc(t, mine, "FulfillmentTask", "HO", map[string]interface{}{"location_code": "HO"})
	stage4934SeedDoc(t, theirs, "FulfillmentTask", other, map[string]interface{}{"location_code": other})
	manifest := "S3193-MF-X-" + sfx
	stage4934SeedDoc(t, manifest, "Manifest", other, map[string]interface{}{"location_code": other})
	booking, manifested := "S3193-LB-X-"+sfx, "S3193-LB-M-"+sfx
	stage4934SeedDoc(t, booking, "LogisticsBooking", "", map[string]interface{}{"fulfillment_task_id": theirs})
	stage4934SeedDoc(t, manifested, "LogisticsBooking", "", map[string]interface{}{"manifest_id": manifest})
	ndr := "S3193-NDR-X-" + sfx
	stage4934SeedDoc(t, ndr, "NDRCase", "", map[string]interface{}{"booking_id": booking})
	wt := "S3193-WT-X-" + sfx
	stage4934SeedDoc(t, wt, "WarehouseTask", other, map[string]interface{}{"location_code": other})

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
		{"move a pick task", "/api/v1/fulfillment/task/transition", map[string]interface{}{"task_id": theirs, "status": "Picking"}},
		{"book a shipment", "/api/v1/marketplace/logistics/book", map[string]interface{}{"order_id": "S3193-NOPE", "fulfillment_task_id": theirs, "carrier": "S3193"}},
		{"hand over a manifest", "/api/v1/marketplace/logistics/manifest/handover", map[string]interface{}{"manifest_id": manifest}},
		{"record tracking", "/api/v1/marketplace/logistics/tracking", map[string]interface{}{"booking_id": booking, "status": "Delivered"}},
		{"record an RTO on a manifested booking", "/api/v1/marketplace/logistics/rto", map[string]interface{}{"booking_id": manifested, "reason": "S3193"}},
		{"allocate an AWB", "/api/v1/marketplace/couriers/delhivery/awb", map[string]interface{}{"booking_id": booking}},
		{"schedule a pickup", "/api/v1/marketplace/couriers/delhivery/pickup", map[string]interface{}{"booking_id": booking, "pickup_at": "2026-12-01T10:00:00Z"}},
		{"cancel a shipment", "/api/v1/marketplace/couriers/delhivery/cancel", map[string]interface{}{"booking_id": booking}},
		{"resolve an NDR", "/api/v1/marketplace/ndr/" + ndr + "/resolve", map[string]interface{}{"action": "reattempt"}},
		{"start a warehouse task", "/api/v1/wms/work-queue", map[string]interface{}{"action": "start", "task_id": wt}},
	}
	for _, c := range refused {
		if status, code, body := call(manager, c.path, c.body); status != http.StatusNotFound || code != "GLOBAL-0004" {
			t.Errorf("%s on another store's record by a Store Manager at HO: %d %s, want 404 GLOBAL-0004", c.name, status, body)
		}
	}
	forbidden := []struct {
		name, path string
		body       interface{}
	}{
		{"build a manifest", "/api/v1/marketplace/logistics/manifest", map[string]interface{}{"courier": "S3193", "location_code": other}},
		{"open the work queue", "/api/v1/wms/work-queue", map[string]interface{}{"action": "list", "location_code": other}},
		{"assemble a bundle", "/api/v1/wms/bundles/assemble", map[string]interface{}{"bundle_sku": "S3193-NOPE", "location_code": other, "quantity": 1}},
	}
	for _, c := range forbidden {
		if status, code, body := call(manager, c.path, c.body); status != http.StatusForbidden || code != "GLOBAL-0011" || !strings.Contains(body, other) {
			t.Errorf("%s at another store by a Store Manager at HO: %d %s, want 403 GLOBAL-0011 naming the store", c.name, status, body)
		}
	}

	if _, code, body := call(manager, "/api/v1/fulfillment/task/transition", map[string]interface{}{"task_id": mine, "status": "S3193-NOPE"}); code == "GLOBAL-0004" || code == "GLOBAL-0011" {
		t.Errorf("a status change on their own store's task was refused for scope: %s", body)
	}
	if _, code, body := call(admin, "/api/v1/marketplace/logistics/tracking", map[string]interface{}{"booking_id": booking, "status": "S3193-NOPE"}); code == "GLOBAL-0004" || code == "GLOBAL-0011" {
		t.Errorf("tracking on another store's booking by an Admin was refused for scope: %s", body)
	}
}
