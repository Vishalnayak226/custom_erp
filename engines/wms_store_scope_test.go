package engines

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"wholeops_erp/db"
)

// TestWmsSharedBinCodeStaysInItsStore (ask 336.3, 336.4): two stores both
// have a bin coded the same. Starting a count at one store freezes only its
// own bin and cancelling releases only that one; capacity counts only the
// store's own stock in that code; a putaway that would land on the other
// store's stock row is refused; and ScopeRecords returns both bins, so a
// floor action on the code is held to whichever the session may see.
func TestWmsSharedBinCodeStaysInItsStore(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID, schema = "default", "tenant_default"
	sfx := strconv.FormatInt(time.Now().UnixNano()%1_000_000_000_000, 36)
	storeA, storeB := "S336A-"+sfx, "S336B-"+sfx
	code := "S336-BIN-" + sfx
	skuA, skuB := "S336-A-"+sfx, "S336-B-"+sfx
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	t.Cleanup(func() {
		db.DB.Exec(`DELETE FROM tenant_default.documents WHERE id IN ($1, $2) OR data->>'location' IN ($1, $2) OR data->>'location_code' IN ($1, $2)`, storeA, storeB)
		db.DB.Exec(`DELETE FROM tenant_default.bin_stock WHERE bin_code = $1`, code)
		db.DB.Exec(`DELETE FROM tenant_default.inventory_availability WHERE location_code IN ($1, $2)`, storeA, storeB)
	})
	for _, s := range []string{storeA, storeB} {
		exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, 'Location', $2, 'Active', 'system')`,
			s, fmt.Sprintf(`{"code":%q,"name":%q,"location_type":"Store"}`, s, s))
	}
	// B's bin carries a status of its own, so a count at A that touched it
	// (freezing it, or "restoring" it to A's prior status) shows.
	exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, 'Bin', $2, 'Active', 'system')`,
		"S336-BA-"+sfx, fmt.Sprintf(`{"bin_code":%q,"location":%q,"status":"Active","bin_status":"Available","capacity":10}`, code, storeA))
	exec(`INSERT INTO tenant_default.documents (id, doctype, data, status, created_by) VALUES ($1, 'Bin', $2, 'Active', 'system')`,
		"S336-BB-"+sfx, fmt.Sprintf(`{"bin_code":%q,"location":%q,"status":"Active","bin_status":"Quarantine","capacity":10}`, code, storeB))
	exec(`INSERT INTO tenant_default.inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, 20, 20), ($3, $2, 5, 5), ($3, $4, 8, 8)`,
		skuA, storeA, skuB, storeB)
	// B's bin holds 8 of B's item.
	exec(`INSERT INTO tenant_default.bin_stock (bin_code, sku, condition, qty, location_code) VALUES ($1, $2, 'Good', 8, $3)`, code, skuB, storeB)

	// Capacity: A's bin is empty, so 9 fits in its 10, though the code holds
	// 8 more units at B.
	if fits, spare, err := binCapacityHeadroom(schema, storeA, code, skuA, 9); err != nil || !fits || spare != 10 {
		t.Fatalf("headroom of A's empty bin for 9: fits=%v spare=%v err=%v, want fits with 10 spare", fits, spare, err)
	}
	if err := putawayToBinAt(tenantID, storeA, code, skuA, 9, "system"); err != nil {
		t.Fatalf("putting 9 into A's bin (capacity 10, empty): %v", err)
	}
	var rowStore string
	var rowQty int
	if err := db.DB.QueryRow(`SELECT location_code, qty FROM tenant_default.bin_stock WHERE bin_code = $1 AND sku = $2 AND condition = 'Good'`, code, skuA).Scan(&rowStore, &rowQty); err != nil || rowStore != storeA || rowQty != 9 {
		t.Fatalf("A's stock row: %s %d (%v), want %s 9", rowStore, rowQty, err, storeA)
	}
	if fits, _, err := binCapacityHeadroom(schema, storeA, code, skuA, 2); err != nil || fits {
		t.Fatalf("headroom of A's bin (9 of 10) for 2 more: fits=%v err=%v, want no fit", fits, err)
	}
	if fits, _, err := binCapacityHeadroom(schema, storeB, code, skuB, 2); err != nil || !fits {
		t.Fatalf("headroom of B's bin (8 of 10) for 2 more: fits=%v err=%v, want a fit", fits, err)
	}

	// The other store's row: B's item in this code is B's stock.
	err := putawayToBinAt(tenantID, storeA, code, skuB, 1, "system")
	if err == nil || !strings.Contains(err.Error(), storeB) {
		t.Fatalf("putting B's item into A's bin of the same code: %v, want a refusal naming %s", err, storeB)
	}
	if err := db.DB.QueryRow(`SELECT location_code, qty FROM tenant_default.bin_stock WHERE bin_code = $1 AND sku = $2 AND condition = 'Good'`, code, skuB).Scan(&rowStore, &rowQty); err != nil || rowStore != storeB || rowQty != 8 {
		t.Fatalf("B's stock row after the refusal: %s %d (%v), want %s 8", rowStore, rowQty, err, storeB)
	}

	// Both bins come back for the code.
	if recs, err := ScopeRecords(tenantID, "Bin", code); err != nil || len(recs) != 2 {
		t.Fatalf("ScopeRecords for the shared code: %d records (%v), want 2", len(recs), err)
	}

	binStatus := func(store string) (s string) {
		db.DB.QueryRow(`SELECT COALESCE(data->>'bin_status', '') FROM tenant_default.documents WHERE doctype = 'Bin' AND data->>'bin_code' = $1 AND data->>'location' = $2`, code, store).Scan(&s)
		return
	}
	piID, _, err := StartPhysicalInventory(tenantID, storeA, "", "system")
	if err != nil {
		t.Fatalf("start a count at A: %v", err)
	}
	if a, b := binStatus(storeA), binStatus(storeB); a != "Counting" || b != "Quarantine" {
		t.Fatalf("after starting A's count: A's bin %q, B's bin %q; want Counting and Quarantine", a, b)
	}
	if err := CancelPhysicalInventory(tenantID, piID, "system"); err != nil {
		t.Fatalf("cancel A's count: %v", err)
	}
	if a, b := binStatus(storeA), binStatus(storeB); a != "Available" || b != "Quarantine" {
		t.Fatalf("after cancelling A's count: A's bin %q, B's bin %q; want Available and Quarantine", a, b)
	}
}
