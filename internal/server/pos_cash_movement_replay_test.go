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
	"wholeops_erp/engines"
)

// 495.25: cash in/out sent twice with one key (a double tap, a resend after no
// answer) is booked once; a new key is a second, deliberate movement. The
// route had no command key, so each resend booked the movement again.
func TestPOSCashMovementReplayBookedOnce(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UnixNano()
	loc := fmt.Sprintf("T49525-LOC-%d", stamp)
	reason := fmt.Sprintf("T49525-RC-%d", stamp)
	cashier := fmt.Sprintf("t49525-cashier-%d", stamp)
	var session string
	cleanup := func() {
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE doctype = 'POSCashMovement' AND data->>'location' = $1`, loc)
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE doctype = 'POSSession' AND data->>'location' = $1`, loc)
		_, _ = db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE id IN ($1, $2)`, loc, reason)
	}
	cleanup()
	defer cleanup()
	insert := func(id, doctype string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec(`INSERT INTO `+schema+`.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')`, id, doctype, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	insert(loc, "Location", map[string]interface{}{"code": loc, "name": "Store 495.25", "type": "Store", "sellable": "Yes"})
	insert(reason, "ReasonCode", map[string]interface{}{"code": reason, "category": "Cash Movement", "status": "Active"})
	if session, err = engines.OpenPOSSession("default", "", loc, cashier, "system", 1000); err != nil {
		t.Fatalf("open session: %v", err)
	}

	move := commandKeyed("pos.cash.movement", handlePOSCashMovement) // as routes.go registers it
	send := func(key string) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/pos/session/cash-movement",
			strings.NewReader(fmt.Sprintf(`{"session_id":%q,"movement_type":"Paid In","amount":250,"reason_code":%q}`, session, reason)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Resolved-Tenant-ID", "default")
		req.Header.Set("Resolved-User-ID", "system")
		req.Header.Set("Resolved-Username", cashier)
		req.Header.Set("Resolved-Role", "Cashier")
		req.Header.Set("Idempotency-Key", key)
		rec := httptest.NewRecorder()
		move(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("cash movement with key %s: %d %s", key, rec.Code, rec.Body.String())
		}
	}
	booked := func() (n int, total float64) {
		_ = db.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM((data->>'amount')::numeric), 0) FROM `+schema+`.documents
			WHERE doctype = 'POSCashMovement' AND data->>'session_id' = $1`, session).Scan(&n, &total)
		return
	}

	first := fmt.Sprintf("t49525-%d-a", stamp)
	send(first)
	send(first) // the same tap, sent again
	if n, total := booked(); n != 1 || total != 250 {
		t.Fatalf("a replayed cash movement: %d booked, %v in total - want 1, 250", n, total)
	}
	send(fmt.Sprintf("t49525-%d-b", stamp)) // a second, deliberate Paid In
	if n, total := booked(); n != 2 || total != 500 {
		t.Fatalf("two deliberate cash movements: %d booked, %v in total - want 2, 500", n, total)
	}
}
