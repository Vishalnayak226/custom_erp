package engines

import (
	"custom_erp/db"
	"testing"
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
