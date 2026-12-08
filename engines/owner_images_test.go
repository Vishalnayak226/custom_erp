package engines

import (
	"testing"
	"wholeops_erp/db"
)

// 338.1: the till's line picture is the item's own main image; an item with
// none shows its design's (found by the design's id or code); an item with
// neither, or no such item, has no picture and no error.
func TestItemImagesOrDesign(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".documents WHERE doctype = 'ProductMedia' AND data->>'item' LIKE 'S338-%'")
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id LIKE 'S338-%'")
	}
	cleanup()
	defer cleanup()

	docs := [][3]string{
		{"S338-FAM-ID", "ProductFamily", `{"code":"S338-D1","name":"Design"}`},
		{"S338-I1", "Item", `{"code":"S338-I1","name":"Photographed as a design","family":"S338-FAM-ID"}`},
		{"S338-I2", "Item", `{"code":"S338-I2","name":"Own photo","family":"S338-D1"}`},
		{"S338-I3", "Item", `{"code":"S338-I3","name":"No design"}`},
		{"S338-I4", "Item", `{"code":"S338-I4","name":"Design without photos","parent_product_code":"S338-NOPE"}`},
	}
	for _, d := range docs {
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", d[0], d[1], d[2]); err != nil {
			t.Fatalf("insert %s: %v", d[0], err)
		}
	}
	save := func(owner, code string, w int) string {
		t.Helper()
		a, err := saveOwnedMediaFile("default", owner, tinyTestJPEG(t, w, 100), code+".jpg", code, mainImageRole, "system", "", "")
		if err != nil {
			t.Fatalf("save %s: %v", code, err)
		}
		return a.ID
	}
	designImg := save("ProductFamily", "S338-D1", 300)
	ownImg := save("Item", "S338-I2", 200)

	first := func(code string) string {
		t.Helper()
		list, err := ItemImagesOrDesign("default", code)
		if err != nil {
			t.Fatalf("%s: %v", code, err)
		}
		if len(list) == 0 {
			return ""
		}
		return list[0].ID
	}
	if got := first("S338-I1"); got != designImg {
		t.Errorf("an item with no photo shows its design's (family holds the design's id): got %q, want %q", got, designImg)
	}
	if got := first("S338-I2"); got != ownImg {
		t.Errorf("an item's own photo wins over its design's: got %q, want %q", got, ownImg)
	}
	for _, code := range []string{"S338-I3", "S338-I4", "S338-MISSING"} {
		if got := first(code); got != "" {
			t.Errorf("%s has no picture, got %q", code, got)
		}
	}
}

// 401.1: a photo dropped on the Product Photos page goes to the design or
// combination it is named after anywhere in the catalog, by the PO page's
// rules: full number or a unique last part, a suffix allowed, the longest
// match wins, a shared last part matches nothing, and a design beats an item
// with the same number. Deleted records are not in the catalog.
func TestCatalogImageMatch(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		_, _ = db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id LIKE 'S401%'")
	}
	cleanup()
	defer cleanup()

	docs := [][3]string{
		{"S401-FAM-D1", "ProductFamily", `{"code":"S401D1","name":"Short design"}`},
		{"S401-ITEM-I1", "Item", `{"code":"S401I1","name":"Short item"}`},
		{"S401-FAM-LONG", "ProductFamily", `{"code":"S401TEST/D/000001","name":"Long design"}`},
		{"S401-ITEM-LONG", "Item", `{"code":"S401TEST/D/000001-Red-S","name":"Long combination"}`},
		{"S401-FAM-A", "ProductFamily", `{"code":"S401TEST/A/S401Q777","name":"Shared ending A"}`},
		{"S401-FAM-B", "ProductFamily", `{"code":"S401TEST/B/S401Q777","name":"Shared ending B"}`},
		{"S401-FAM-C", "ProductFamily", `{"code":"S401TEST/C/S401Q778","name":"Own ending"}`},
		{"S401-FAM-D2", "ProductFamily", `{"code":"S401D2","name":"Design and item"}`},
		{"S401-ITEM-D2", "Item", `{"code":"S401D2","name":"Design and item"}`},
		{"S401-ITEM-DEL", "Item", `{"code":"S401DEL1","name":"Deleted"}`},
	}
	for _, d := range docs {
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", d[0], d[1], d[2]); err != nil {
			t.Fatalf("insert %s: %v", d[0], err)
		}
	}
	if _, err := db.DB.Exec("UPDATE " + schema + ".documents SET deleted_at = now() WHERE id = 'S401-ITEM-DEL'"); err != nil {
		t.Fatal(err)
	}

	cases := []struct{ file, doctype, code string }{
		{"S401D1.jpg", "ProductFamily", "S401D1"},
		{"s401d1 back.JPG", "ProductFamily", "S401D1"},
		{"S401I1-2.jpg", "Item", "S401I1"},
		{"S401TEST_D_000001_Red_S.jpg", "Item", "S401TEST/D/000001-Red-S"},
		{"s401test-d-000001-red-s-2.png", "Item", "S401TEST/D/000001-Red-S"},
		{"S401TEST-D-000001-2.jpg", "ProductFamily", "S401TEST/D/000001"},
		{"S401Q778-front.jpg", "ProductFamily", "S401TEST/C/S401Q778"},
		{"S401D2.jpg", "ProductFamily", "S401D2"},
		{"S401PRE_S401D1.jpg", "ProductFamily", "S401D1"},
		{"s401pre-S401I1-2.jpg", "Item", "S401I1"},
		{"s401pre S401TEST_D_000001_Red_S.jpg", "Item", "S401TEST/D/000001-Red-S"},
		{"S401Q777.jpg", "", ""},
		{"S401DEL1.jpg", "", ""},
		{"S401NOPE.jpg", "", ""},
	}
	for _, c := range cases {
		doctype, code, reason, err := MatchCatalogImage("default", c.file)
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if doctype != c.doctype || code != c.code {
			t.Errorf("%s: got %q %q (%s), want %q %q", c.file, doctype, code, reason, c.doctype, c.code)
		}
		if c.code == "" && reason == "" {
			t.Errorf("%s matched nothing but gave no reason", c.file)
		}
	}
}
