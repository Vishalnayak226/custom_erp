package engines

import (
	"encoding/json"
	"sync"
	"testing"

	"wholeops_erp/db"
)

// Item 510.3: with pos.session.auto_open on, the first sale opens the till.
// Off (as shipped) nothing opens; on, it opens once with no opening cash,
// marked auto_opened; first sales arriving together open one session; a till
// another cashier holds and a store that does not sell are still refused.
func TestPOSSessionAutoOpenAtFirstSale(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schemaName := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schemaName)
	if _, err := ProvisionTenantSchema(tenantID, schemaName, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	insert := func(id string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schemaName+".documents (id, doctype, data, status, created_by) VALUES ($1, 'Location', $2, 'Active', 'system')", id, raw); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	insert("STORE-AO", map[string]interface{}{"code": "STORE-AO", "name": "Store AO", "type": "Store", "sellable": "Yes"})
	insert("STORE-AO2", map[string]interface{}{"code": "STORE-AO2", "name": "Store AO2", "type": "Store", "sellable": "Yes"})
	insert("WH-AO", map[string]interface{}{"code": "WH-AO", "name": "Warehouse AO", "type": "Warehouse", "sellable": "No"})
	openCount := func(cashier string) int {
		t.Helper()
		var n int
		if err := db.DB.QueryRow("SELECT count(*) FROM "+schemaName+".documents WHERE doctype = 'POSSession' AND status = 'Open' AND data->>'cashier' = $1", cashier).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Off: today's behaviour - nothing opens, the caller answers POSOFF-0238.
	if id, err := SessionForSale(tenantID, "STORE-AO", "ao-cashier-a", "ao-user-a"); err != nil || id != "" {
		t.Fatalf("setting off: got %q, %v; want no session", id, err)
	}
	if n := openCount("ao-cashier-a"); n != 0 {
		t.Fatalf("setting off opened %d sessions", n)
	}

	if err := SetSetting(tenantID, SettingPOSSessionAutoOpen, "true", "system"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if !POSSessionAutoOpen(tenantID) {
		t.Fatal("POSSessionAutoOpen is false after the setting was turned on")
	}

	// On: the first sale opens the till, with no opening cash, marked.
	id, err := SessionForSale(tenantID, "STORE-AO", "ao-cashier-a", "ao-user-a")
	if err != nil || id == "" {
		t.Fatalf("setting on: got %q, %v; want a new session", id, err)
	}
	var raw []byte
	var createdBy string
	if err := db.DB.QueryRow("SELECT data, created_by FROM "+schemaName+".documents WHERE id = $1", id).Scan(&raw, &createdBy); err != nil {
		t.Fatal(err)
	}
	var data map[string]interface{}
	_ = json.Unmarshal(raw, &data)
	if data["auto_opened"] != true || data["opening_cash"] != 0.0 || data["location"] != "STORE-AO" || data["cashier"] != "ao-cashier-a" || createdBy != "ao-user-a" {
		t.Fatalf("auto-opened session data = %v, created_by %q", data, createdBy)
	}
	// The next sale uses it rather than opening another.
	if again, err := SessionForSale(tenantID, "STORE-AO", "ao-cashier-a", "ao-user-a"); err != nil || again != id {
		t.Fatalf("second sale: got %q, %v; want %q", again, err, id)
	}

	// First sales arriving together open one session.
	var wg sync.WaitGroup
	got := make([]string, 10)
	errs := make([]error, 10)
	for i := range got {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			got[i], errs[i] = SessionForSale(tenantID, "STORE-AO2", "ao-cashier-b", "ao-user-b")
		}(i)
	}
	wg.Wait()
	for i := range got {
		if errs[i] != nil || got[i] == "" || got[i] != got[0] {
			t.Fatalf("concurrent first sales: %v / %v", got, errs)
		}
	}
	if n := openCount("ao-cashier-b"); n != 1 {
		t.Fatalf("concurrent first sales opened %d sessions, want 1", n)
	}

	// Still refused: a till another cashier holds, a store that does not sell,
	// a cashier whose till is open at another store.
	if id, err := SessionForSale(tenantID, "STORE-AO", "ao-cashier-c", "ao-user-c"); err != nil || id != "" {
		t.Fatalf("till held by another cashier: got %q, %v; want none", id, err)
	}
	if id, err := SessionForSale(tenantID, "WH-AO", "ao-cashier-d", "ao-user-d"); err != nil || id != "" {
		t.Fatalf("non-selling store: got %q, %v; want none", id, err)
	}
	if id, err := SessionForSale(tenantID, "STORE-AO2", "ao-cashier-a", "ao-user-a"); err != nil || id != "" {
		t.Fatalf("cashier open at another store: got %q, %v; want none", id, err)
	}
	if n := openCount("ao-cashier-c") + openCount("ao-cashier-d"); n != 0 {
		t.Fatalf("refused cases opened %d sessions", n)
	}

	// It closes like any till: no sales, counted 0, no variance.
	res, err := ClosePOSSession(tenantID, id, "ao-cashier-a", 0, "")
	if err != nil || res.Status != "Closed" {
		t.Fatalf("close auto-opened session: %+v, %v", res, err)
	}
}
