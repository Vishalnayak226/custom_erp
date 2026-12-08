package server

import (
	"testing"
	"wholeops_erp/db"
)

// 439.1: a record type with no form fields can never be saved on the generic
// form (META-0196 "This form is not configured"), so it must be on
// madeOnOwnScreen, which takes New off its list. AddonInstall (370.18) was
// missed and offered a blank New form.
func TestRecordTypesWithoutFieldsAreMadeOnOwnScreen(t *testing.T) {
	db.InitDB(testConnStr())
	rows, err := db.DB.Query(`SELECT m.name FROM tenant_default.doctype_meta m
		WHERE NOT EXISTS (SELECT 1 FROM tenant_default.doctype_fields f WHERE f.doctype_name = m.name)
		ORDER BY 1`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	own := map[string]bool{}
	for _, d := range madeOnOwnScreen {
		own[d] = true
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if !own[name] {
			t.Errorf("%s has no form fields but is not in madeOnOwnScreen, so its list offers a New that cannot save", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
}
