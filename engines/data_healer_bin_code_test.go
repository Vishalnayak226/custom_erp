package engines

import (
	"fmt"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// TestDataHealBinCodePerBusiness (342.2): three codes are shared by two
// stores. The heal leaves the store with the oldest Bin record on the code and
// renames the other store's bin - its records, stock, batch, owner and LPN
// rows, allocations, open tasks, open count lines and serial numbers - to
// <STORE>-<code>, or the code typed. Closed work, the kept store and a code
// only one store uses stay as they were. It waits while a physical inventory
// is open at an affected store, and refuses a typed code already in use.
func TestDataHealBinCodePerBusiness(t *testing.T) {
	tenant, schema := healTestTenant(t)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(fmt.Sprintf(q, schema), args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	bin := func(id, code, store string) {
		healSeed(t, schema, "Bin", id, map[string]interface{}{"bin_code": code, "location": store, "status": "Active"})
	}
	// Seeded one after another, so the first of each code is the oldest.
	bin("HB-1", "A-01", "S1")    // keeps A-01
	bin("HB-2", "A-01", "S2")    // renamed with HB-3: one shelf at S2
	bin("HB-3", "A-01", "S2")    //
	bin("HB-4", "B-02", "S1")    // keeps B-02
	bin("HB-5", "B-02", "S3")    // S3-B-02 is taken, so S3-B-02-2
	bin("HB-6", "S3-B-02", "S3") //
	bin("HB-7", "C-03", "S2")    // one store only: untouched
	bin("HB-8", "D-04", "S1")    // keeps D-04
	bin("HB-9", "D-04", "S2")    // typed S2-D4-NEW

	exec(`INSERT INTO %s.bin_stock (bin_code, sku, location_code, condition, qty) VALUES
		('A-01', 'SKU-X', 'S1', 'Good', 5), ('A-01', 'SKU-Y', 'S2', 'Good', 3)`)
	exec(`INSERT INTO %s.bin_stock_batch (bin_code, sku, batch_no, condition, location_code, qty) VALUES
		('A-01', 'SKU-X', 'L1', 'Good', 'S1', 5), ('A-01', 'SKU-Y', 'L2', 'Good', 'S2', 3)`)
	exec(`INSERT INTO %s.bin_stock_owner (bin_code, sku, condition, owner_id, location_code, qty) VALUES
		('A-01', 'SKU-X', 'Good', 'O1', 'S1', 5), ('A-01', 'SKU-Y', 'Good', 'O2', 'S2', 3)`)
	exec(`INSERT INTO %s.bin_stock_lpn (lpn_code, bin_code, sku, condition, qty) VALUES
		('LPN-X', 'A-01', 'SKU-X', 'Good', 5), ('LPN-Y', 'A-01', 'SKU-Y', 'Good', 3)`)
	exec(`INSERT INTO %s.bin_allocation (task_id, sku, location_code, bin_code, qty) VALUES
		('T-X', 'SKU-X', 'S1', 'A-01', 1), ('T-Y', 'SKU-Y', 'S2', 'A-01', 1)`)

	healSeed(t, schema, "WarehouseTask", "HT-OPEN", map[string]interface{}{"from_bin": "A-01", "to_bin": "A-01", "location_code": "S2"})
	healSeed(t, schema, "WarehouseTask", "HT-DONE", map[string]interface{}{"from_bin": "A-01", "location_code": "S2"})
	healSeed(t, schema, "WarehouseTask", "HT-S1", map[string]interface{}{"from_bin": "A-01", "location_code": "S1"})
	healSeed(t, schema, "CycleCountLine", "HC-OPEN", map[string]interface{}{"bin": "A-01", "location": "S2"})
	healSeed(t, schema, "CycleCountLine", "HC-POSTED", map[string]interface{}{"bin": "A-01", "location": "S2"})
	healSeed(t, schema, "SerialNumber", "HS-S2", map[string]interface{}{"current_bin": "A-01", "location_code": "S2"})
	healSeed(t, schema, "SerialNumber", "HS-S1", map[string]interface{}{"current_bin": "A-01", "location_code": "S1"})
	healSeed(t, schema, "PhysicalInventory", "HP-S3", map[string]interface{}{"location": "S3"})
	exec(`UPDATE %s.documents SET status = 'Completed' WHERE id = 'HT-DONE'`)
	exec(`UPDATE %s.documents SET status = 'Posted' WHERE id = 'HC-POSTED'`)
	exec(`UPDATE %s.documents SET status = 'Counting' WHERE id = 'HP-S3'`)

	var st HealState
	list, err := ListHeals(tenant)
	if err != nil {
		t.Fatalf("ListHeals: %v", err)
	}
	for _, h := range list {
		if h.ID == healBinCode {
			st = h
		}
	}
	if st.Status != HealStatusWaiting || st.Count != 3 || len(st.Doctypes) != 1 || st.Doctypes[0] != "Bin" {
		t.Fatalf("want the heal waiting on 3 bins and holding the Bin form, got %+v", st)
	}
	_, recs, err := HealRecords(tenant, healBinCode)
	if err != nil {
		t.Fatalf("HealRecords: %v", err)
	}
	want := []HealRecord{
		{Doctype: "Bin", ID: "HB-2", Label: "A-01 at S2", Current: "A-01", Proposed: "S2-A-01"},
		{Doctype: "Bin", ID: "HB-5", Label: "B-02 at S3", Current: "B-02", Proposed: "S3-B-02-2"},
		{Doctype: "Bin", ID: "HB-9", Label: "D-04 at S2", Current: "D-04", Proposed: "S2-D-04"},
	}
	if fmt.Sprint(recs) != fmt.Sprint(want) {
		t.Fatalf("records:\n got %+v\nwant %+v", recs, want)
	}

	binCodeOf := func(id string) (c string) {
		db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'bin_code', '') FROM %s.documents WHERE id = $1`, schema), id).Scan(&c)
		return
	}
	// A physical inventory open at S3 stops the run; nothing changes.
	if _, err := RunHeal(tenant, healBinCode, "tester", nil); err == nil {
		t.Fatal("the heal ran while a physical inventory was open at S3")
	}
	if c := binCodeOf("HB-2"); c != "A-01" {
		t.Fatalf("a refused run renamed HB-2 to %s", c)
	}
	exec(`UPDATE %s.documents SET status = 'Closed' WHERE id = 'HP-S3'`)

	// 370.2: S1 and S2 both have SKU-X on hand and share bin A-01, so the
	// A-01 SKU-X row cannot be split between them: the list says count it,
	// the run is refused, and nothing changes until S2 has none left.
	exec(`INSERT INTO %s.inventory_availability (sku, location_code, on_hand, available) VALUES
		('SKU-X', 'S1', 5, 5), ('SKU-X', 'S2', 2, 2)`)
	if _, recs, err := HealRecords(tenant, healBinCode); err != nil || len(recs) == 0 || recs[0].Label != "A-01 at S2 · count SKU-X first" {
		t.Fatalf("unclear stock not shown: %v %+v", err, recs)
	}
	_, err = RunHeal(tenant, healBinCode, "tester", nil)
	if err == nil || !strings.Contains(err.Error(), "SKU-X in bin A-01 (stores S1, S2)") {
		t.Fatalf("the heal ran over unclear bin stock: %v", err)
	}
	if c := binCodeOf("HB-2"); c != "A-01" {
		t.Fatalf("a refused run renamed HB-2 to %s", c)
	}
	exec(`UPDATE %s.inventory_availability SET on_hand = 0, available = 0 WHERE sku = 'SKU-X' AND location_code = 'S2'`)

	// A typed code another bin has is refused.
	if _, err := RunHeal(tenant, healBinCode, "tester", map[string]string{"Bin/HB-9": "C-03"}); err == nil {
		t.Fatal("a typed code another bin uses was accepted")
	}
	if c := binCodeOf("HB-9"); c != "D-04" {
		t.Fatalf("a refused run renamed HB-9 to %s", c)
	}

	res, err := RunHeal(tenant, healBinCode, "tester", map[string]string{"Bin/HB-9": "S2-D4-NEW"})
	if err != nil {
		t.Fatalf("RunHeal: %v", err)
	}
	if res.Fixed != 3 || res.Typed != 1 || res.AlreadyDone {
		t.Fatalf("run: %+v", res)
	}
	for id, want := range map[string]string{"HB-1": "A-01", "HB-2": "S2-A-01", "HB-3": "S2-A-01", "HB-4": "B-02",
		"HB-5": "S3-B-02-2", "HB-6": "S3-B-02", "HB-7": "C-03", "HB-8": "D-04", "HB-9": "S2-D4-NEW"} {
		if c := binCodeOf(id); c != want {
			t.Errorf("%s bin_code = %s, want %s", id, c, want)
		}
	}
	// Each stock table: S1's row stays on A-01, S2's moved to S2-A-01.
	for _, tbl := range []string{"bin_stock", "bin_stock_batch", "bin_stock_owner", "bin_allocation"} {
		var s1, s2 string
		db.DB.QueryRow(fmt.Sprintf(`SELECT bin_code FROM %s.%s WHERE location_code = 'S1'`, schema, tbl)).Scan(&s1)
		db.DB.QueryRow(fmt.Sprintf(`SELECT bin_code FROM %s.%s WHERE location_code = 'S2'`, schema, tbl)).Scan(&s2)
		if s1 != "A-01" || s2 != "S2-A-01" {
			t.Errorf("%s: S1 row on %q, S2 row on %q; want A-01 and S2-A-01", tbl, s1, s2)
		}
	}
	for lpn, want := range map[string]string{"LPN-X": "A-01", "LPN-Y": "S2-A-01"} {
		var c string
		db.DB.QueryRow(fmt.Sprintf(`SELECT bin_code FROM %s.bin_stock_lpn WHERE lpn_code = $1`, schema), lpn).Scan(&c)
		if c != want {
			t.Errorf("%s on %q, want %s", lpn, c, want)
		}
	}
	field := func(id, key string) (v string) {
		db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>$2, '') FROM %s.documents WHERE id = $1`, schema), id, key).Scan(&v)
		return
	}
	for _, c := range []struct{ id, key, want string }{
		{"HT-OPEN", "from_bin", "S2-A-01"}, {"HT-OPEN", "to_bin", "S2-A-01"},
		{"HT-DONE", "from_bin", "A-01"}, {"HT-S1", "from_bin", "A-01"},
		{"HC-OPEN", "bin", "S2-A-01"}, {"HC-POSTED", "bin", "A-01"},
		{"HS-S2", "current_bin", "S2-A-01"}, {"HS-S1", "current_bin", "A-01"},
	} {
		if v := field(c.id, c.key); v != c.want {
			t.Errorf("%s %s = %q, want %q", c.id, c.key, v, c.want)
		}
	}
	if n, err := countBinCodeHeal(db.DB, schema); err != nil || n != 0 {
		t.Fatalf("shared codes left after the run: %d (%v)", n, err)
	}
	again, err := RunHeal(tenant, healBinCode, "tester", nil)
	if err != nil || !again.AlreadyDone {
		t.Fatalf("a second run: %+v %v", again, err)
	}
}
