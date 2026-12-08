package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 483.7: a confirmation sent again after no answer is recorded once, and two
// deliberate partial confirmations are both recorded. The route had no
// command key, so a replay under the order quantity was booked as more good
// units, scrap and minutes.
func TestProductionConfirmationReplayRecordedOnce(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	const order, routing = "T4837-PO", "T4837-RT"
	cleanup := func() {
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.production_confirmations WHERE order_id = $1`, order)
		_, _ = db.DB.Exec(`DELETE FROM ` + schema + `.documents WHERE id LIKE 'T4837-%'`)
	}
	cleanup()
	defer cleanup()
	insert := func(id, doctype, status string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec(`INSERT INTO `+schema+`.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')`, id, doctype, raw, status); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	ops, _ := json.Marshal([]map[string]interface{}{{"seq": 10, "operation_name": "Cut"}})
	insert(routing, "Routing", "Active", map[string]interface{}{"code": routing, "operations": string(ops), "status": "Active"})
	insert(order, "ProductionOrder", "Material Issued", map[string]interface{}{"code": order, "quantity": 10.0, "status": "Material Issued", "routing_id": routing})

	confirm := commandKeyed("manufacturing.operation.confirm", handleConfirmProductionOperation) // as routes.go registers it
	send := func(key string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/manufacturing/confirm-operation",
			strings.NewReader(fmt.Sprintf(`{"order_id":%q,"seq":10,"good_qty":3,"minutes":5}`, order)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-User-ID", "admin")
		req.Header.Set("Resolved-Role", "Super Admin")
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		confirm(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("confirm with key %s: %d %s", key, rec.Code, rec.Body.String())
		}
		return rec.Code
	}
	recorded := func() (rows int, good, minutes float64) {
		_ = db.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(good_qty), 0), COALESCE(SUM(minutes), 0) FROM `+schema+`.production_confirmations WHERE order_id = $1`, order).Scan(&rows, &good, &minutes)
		return
	}

	first := fmt.Sprintf("t4837-%d-a", time.Now().UnixNano())
	send(first)
	send(first) // the same press, sent again after no answer
	if rows, good, minutes := recorded(); rows != 1 || good != 3 || minutes != 5 {
		t.Fatalf("a replayed confirmation: %d rows, %v good, %v min - want 1, 3, 5", rows, good, minutes)
	}
	send(fmt.Sprintf("t4837-%d-b", time.Now().UnixNano())) // a second, deliberate partial
	if rows, good, minutes := recorded(); rows != 2 || good != 6 || minutes != 10 {
		t.Fatalf("two deliberate partials: %d rows, %v good, %v min - want 2, 6, 10", rows, good, minutes)
	}
}
