package engines

import (
	"fmt"
	"testing"

	"wholeops_erp/db"
)

func locationLevelOf(t *testing.T, schema, id string) string {
	t.Helper()
	var level string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'level', '') FROM %s.documents WHERE id = $1`, schema), id).Scan(&level); err != nil {
		t.Fatalf("read %s: %v", id, err)
	}
	return level
}

// TestDataHealLocationLevelLifecycle (469.2): stores, warehouses and the HO
// saved with a blank Level get their Type; a set Level, a Type the Level list
// does not offer and a deleted location are left alone.
func TestDataHealLocationLevelLifecycle(t *testing.T) {
	tenant, schema := healTestTenant(t)
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.doctype_fields SET options = 'HO,Company,Division,DC,Warehouse,Store'
		WHERE doctype_name = 'Location' AND fieldname = 'level'`, schema)); err != nil {
		t.Fatalf("level options: %v", err)
	}
	healSeed(t, schema, "Location", "HEAL-T-ST1", map[string]interface{}{"code": "HEAL-T-ST1", "name": "Probe Store", "type": "Store"})
	healSeed(t, schema, "Location", "HEAL-T-WH1", map[string]interface{}{"code": "HEAL-T-WH1", "name": "Probe Warehouse", "type": "Warehouse", "level": ""})
	healSeed(t, schema, "Location", "HEAL-T-HO1", map[string]interface{}{"code": "HEAL-T-HO1", "name": "Probe HO", "type": "HO", "level": " "})
	healSeed(t, schema, "Location", "HEAL-T-DC1", map[string]interface{}{"code": "HEAL-T-DC1", "name": "Probe DC", "type": "Store", "level": "DC"})
	healSeed(t, schema, "Location", "HEAL-T-KI1", map[string]interface{}{"code": "HEAL-T-KI1", "name": "Probe Kiosk", "type": "Kiosk"})
	healSeed(t, schema, "Location", "HEAL-T-GN1", map[string]interface{}{"code": "HEAL-T-GN1", "name": "Probe Gone", "type": "Store"})
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET deleted_at = CURRENT_TIMESTAMP WHERE id = 'HEAL-T-GN1'`, schema)); err != nil {
		t.Fatal(err)
	}

	var st HealState
	list, err := ListHeals(tenant)
	if err != nil {
		t.Fatalf("ListHeals: %v", err)
	}
	for _, h := range list {
		if h.ID == healLocationLevel {
			st = h
		}
	}
	if st.Status != HealStatusWaiting || st.Count != 3 || len(st.Doctypes) != 1 || st.Doctypes[0] != "Location" || !st.ReadOnly {
		t.Fatalf("want the heal waiting on 3 locations, read-only, holding the Location form; got %+v", st)
	}

	_, recs, err := HealRecords(tenant, healLocationLevel)
	if err != nil {
		t.Fatalf("HealRecords: %v", err)
	}
	want := map[string]string{"HEAL-T-HO1": "HO", "HEAL-T-ST1": "Store", "HEAL-T-WH1": "Warehouse"}
	if len(recs) != 3 {
		t.Fatalf("records: %+v", recs)
	}
	for _, r := range recs {
		if want[r.ID] != r.Proposed {
			t.Errorf("record %s proposes %q, want %q", r.ID, r.Proposed, want[r.ID])
		}
	}

	res, err := RunHeal(tenant, healLocationLevel, "tester", nil)
	if err != nil {
		t.Fatalf("RunHeal: %v", err)
	}
	if res.Fixed != 3 || res.AlreadyDone {
		t.Fatalf("run: %+v", res)
	}
	for id, w := range map[string]string{"HEAL-T-ST1": "Store", "HEAL-T-WH1": "Warehouse", "HEAL-T-HO1": "HO", "HEAL-T-DC1": "DC", "HEAL-T-KI1": "", "HEAL-T-GN1": ""} {
		if got := locationLevelOf(t, schema, id); got != w {
			t.Errorf("%s level = %q, want %q", id, got, w)
		}
	}
	var by string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(updated_by, '') FROM %s.documents WHERE id = 'HEAL-T-ST1'`, schema)).Scan(&by); err != nil || by != "tester" {
		t.Errorf("HEAL-T-ST1 updated_by = %q (%v), want the person who ran the heal", by, err)
	}
	again, err := RunHeal(tenant, healLocationLevel, "tester", nil)
	if err != nil || !again.AlreadyDone {
		t.Fatalf("a second run: %+v %v", again, err)
	}
}
