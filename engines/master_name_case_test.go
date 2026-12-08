package engines

import (
	"fmt"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// 380.3: minn had Category Antique and ANTIQUE, so every "Antique" row of an
// upload was refused as ambiguous. A new name another live record of the
// same type has, ignoring case, is refused; an old pair still saves under
// its own name; the Heal renames the newer of the pair.
func TestMasterNameCaseTwinsRefusedAndHealed(t *testing.T) {
	tenant, schema := healTestTenant(t)
	sfx := strings.ToUpper(schema[len(schema)-6:])
	old, twin := "CAT-NC-A-"+sfx, "CAT-NC-B-"+sfx
	healSeed(t, schema, "Category", old, map[string]interface{}{"code": old, "name": "Antique", "status": "Active"})
	healSeed(t, schema, "Category", twin, map[string]interface{}{"code": twin, "name": "ANTIQUE", "status": "Active"})
	healSeed(t, schema, "Category", "CAT-NC-F-"+sfx, map[string]interface{}{"code": "CAT-NC-F-" + sfx, "name": "Pewter", "status": "Active"})
	healSeed(t, schema, "Brand", "BR-NC-"+sfx, map[string]interface{}{"code": "BR-NC-" + sfx, "name": "Brass", "status": "Active"})

	err := CheckMasterNameCase(tenant, "", "Category", map[string]interface{}{"name": "  antique "})
	if ve, ok := err.(*ValidationError); !ok || ve.Code != "MASTER-1709" || !strings.Contains(ve.Message, old) {
		t.Fatalf("a new category named antique must be refused naming %s, got %v", old, err)
	}
	if err := CheckMasterNameCase(tenant, twin, "Category", map[string]interface{}{"name": "ANTIQUE", "status": "Inactive"}); err != nil {
		t.Fatalf("an old twin saved under its own name must pass, got %v", err)
	}
	if err := CheckMasterNameCase(tenant, "", "Category", map[string]interface{}{"name": "Brass"}); err != nil {
		t.Fatalf("a brand's name does not hold a category back, got %v", err)
	}
	if err := CheckMasterNameCase(tenant, "", "Brand", map[string]interface{}{"name": "BRASS"}); err == nil {
		t.Fatal("a brand named BRASS beside Brass must be refused")
	}
	if err := CheckMasterNameCase(tenant, "", "UOM", map[string]interface{}{"name": "antique"}); err != nil {
		t.Fatalf("a unit is found by code, not name, got %v", err)
	}

	// A CSV import: a row meeting a record, and a row meeting an earlier row.
	csv := "code,name,status\nCAT-NC-C-" + sfx + ",antique,Active\nCAT-NC-D-" + sfx + ",Copper Ware,Active\nCAT-NC-E-" + sfx + ",COPPER  ware,Active\n"
	res, err := BulkImportCSV(tenant, "Category", strings.NewReader(csv), "system", RoleSuperAdmin, true)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if res.FailedRows != 2 || res.SuccessRows != 1 {
		t.Fatalf("rows 2 and 4 must be refused and row 3 pass, got %+v", res)
	}

	// The Heal lists the newer twin with its code as the proposed name.
	const healID = "name-case-category"
	st, recs, err := HealRecords(tenant, healID)
	if err != nil {
		t.Fatalf("HealRecords: %v", err)
	}
	if st.Status != HealStatusWaiting || len(recs) != 1 || recs[0].ID != twin || recs[0].Proposed != "ANTIQUE ("+twin+")" {
		t.Fatalf("the heal must list %s with a proposed name, got %+v %+v", twin, st, recs)
	}
	if _, err := RunHeal(tenant, healID, "tester", map[string]string{"Category/" + twin: "antique"}); err == nil {
		t.Fatal("a typed name differing only in case must be refused")
	}
	if _, err := RunHeal(tenant, healID, "tester", map[string]string{"Category/" + twin: "PEWTER"}); err == nil {
		t.Fatal("a typed name another record has must be refused")
	}
	run, err := RunHeal(tenant, healID, "tester", nil)
	if err != nil || run.Fixed != 1 {
		t.Fatalf("RunHeal: %+v %v", run, err)
	}
	var name, by string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT data->>'name', COALESCE(updated_by, '') FROM %s.documents WHERE id = $1`, schema), twin).Scan(&name, &by); err != nil || name != "ANTIQUE ("+twin+")" {
		t.Fatalf("the twin must carry its proposed name, got %q %v", name, err)
	}
	if by != "tester" {
		t.Errorf("the rename must be made by whoever ran the heal, got %q", by)
	}
	if st, _, _ := HealRecords(tenant, healID); st.Status != HealStatusDone {
		t.Fatalf("the heal must be Done, got %+v", st)
	}
}
