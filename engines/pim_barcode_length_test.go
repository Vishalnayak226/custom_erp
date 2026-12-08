package engines

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// Item 368.1 / 368.3: barcode length per client and per category, and the
// heal that shortens generated EAN-13s already on Items.

func testEAN(counter int) string {
	base := fmt.Sprintf("020%09d", counter)
	c, _ := gs1CheckDigit(base)
	return base + strconv.Itoa(c)
}

func TestShortBarcodeShapes(t *testing.T) {
	if got, err := shortBarcode("000001028", BarcodeLengthShort); err != nil || got != "001028" {
		t.Fatalf("6 digits: %q %v", got, err)
	}
	got, err := shortBarcode("000001028", BarcodeLengthEAN8)
	if err != nil || len(got) != 8 || !strings.HasPrefix(got, "2001028") {
		t.Fatalf("8 digits: %q %v", got, err)
	}
	if err := ValidateBarcodeCheckDigit(got); err != nil {
		t.Fatalf("8-digit code %q fails the GS1 check digit: %v", got, err)
	}
	if got, err := shortBarcode("000999999", BarcodeLengthShort); err != nil || got != "999999" {
		t.Fatalf("the last 6-digit code: %q %v", got, err)
	}
	for _, bad := range []struct {
		counter string
		length  int
	}{{"001000000", BarcodeLengthShort}, {"001000000", BarcodeLengthEAN8}, {"000000000", BarcodeLengthShort}, {"abc", BarcodeLengthEAN8}, {"000000005", BarcodeLengthEAN13}} {
		if got, err := shortBarcode(bad.counter, bad.length); err == nil {
			t.Errorf("shortBarcode(%q, %d) = %q, want an error", bad.counter, bad.length, got)
		}
	}
	for v, want := range map[string]int{"13": 13, "8": 8, " 6 ": 6, "Default": 0, "": 0, "7": 0} {
		if got := barcodeLengthFrom(v); got != want {
			t.Errorf("barcodeLengthFrom(%q) = %d, want %d", v, got, want)
		}
	}
}

func TestBarcodeCategoriesNearestLength(t *testing.T) {
	c := &barcodeCategories{
		length: map[string]int{"C-JEW": 8, "C-EAR": 6, "C-STUD": 0, "C-RING": 0, "C-A": 0, "C-B": 0},
		parent: map[string]string{"C-EAR": "JEW", "C-STUD": "Earrings", "C-RING": "C-JEW", "C-A": "C-B", "C-B": "C-A"},
		byID:   map[string]bool{"C-JEW": true, "C-EAR": true, "C-STUD": true, "C-RING": true, "C-A": true, "C-B": true},
		byCode: map[string]string{"JEW": "C-JEW", "EAR": "C-EAR"},
		byName: map[string]string{"jewellery": "C-JEW", "earrings": "C-EAR", "studs": "C-STUD"},
	}
	for ref, want := range map[string]int{
		"C-JEW": 8, "EAR": 6, "Earrings": 6, "studs": 6, // a child takes its nearest parent's length
		"C-RING": 8, "C-A": 0, "nothing": 0, "": 0, // a loop ends; an unknown category has none
	} {
		if got := c.lengthOf(ref); got != want {
			t.Errorf("lengthOf(%q) = %d, want %d", ref, got, want)
		}
	}
}

func seedBarcodeCategories(t *testing.T, schema string) {
	t.Helper()
	healSeed(t, schema, "Category", "BCL-JEW", map[string]interface{}{"code": "JEW", "name": "Jewellery", "status": "Active", "barcode_length": "8"})
	healSeed(t, schema, "Category", "BCL-EAR", map[string]interface{}{"code": "EAR", "name": "Earrings", "status": "Active", "parent": "JEW", "barcode_length": "6"})
	healSeed(t, schema, "Category", "BCL-STUD", map[string]interface{}{"code": "STUD", "name": "Studs", "status": "Active", "parent": "Earrings", "barcode_length": "Default"})
	healSeed(t, schema, "Category", "BCL-LOOSE", map[string]interface{}{"code": "LOOSE", "name": "Loose", "status": "Active", "barcode_length": "13"})
}

func TestGenerateItemBarcodeByCategory(t *testing.T) {
	tenant, schema := healTestTenant(t)
	seedBarcodeCategories(t, schema)

	if got, err := GenerateItemBarcode(tenant, "", ""); err != nil || len(got) != 13 || !strings.HasPrefix(got, "020") {
		t.Fatalf("no category, client default: %q %v", got, err)
	}
	six, err := GenerateItemBarcode(tenant, "Studs", "")
	if err != nil || len(six) != 6 {
		t.Fatalf("Studs (under Earrings): %q %v", six, err)
	}
	eight, err := GenerateItemBarcode(tenant, "JEW", "")
	if err != nil || len(eight) != 8 || eight[0] != '2' || ValidateBarcodeCheckDigit(eight) != nil {
		t.Fatalf("Jewellery: %q %v", eight, err)
	}

	// A short code typed by hand on another Item is skipped for the next number.
	v, _ := strconv.Atoi(six)
	healSeed(t, schema, "Item", "BCL-TYPED", map[string]interface{}{"code": "TYPED", "name": "Typed", "barcode": fmt.Sprintf("%06d", v+2)})
	next, err := GenerateItemBarcode(tenant, "EAR", "")
	if err != nil || next != fmt.Sprintf("%06d", v+3) {
		t.Fatalf("after a typed %06d: got %q %v, want %06d", v+2, next, err, v+3)
	}

	// The client's length applies to an Item with no category or one that sets none.
	if err := SetSetting(tenant, barcodeLengthSetting, "8", "tester"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	for _, cat := range []string{"", "No such category"} {
		if got, err := GenerateItemBarcode(tenant, cat, ""); err != nil || len(got) != 8 {
			t.Fatalf("client 8, category %q: %q %v", cat, got, err)
		}
	}
	if got, err := GenerateItemBarcode(tenant, "Loose", ""); err != nil || len(got) != 13 {
		t.Fatalf("a 13-digit category under a client at 8: %q %v", got, err)
	}

	// A new Item saved with no barcode gets its category's length.
	payload := map[string]interface{}{"category": "Earrings"}
	PrepareItemBarcode(tenant, true, payload)
	if b, _ := payload["barcode"].(string); len(b) != 6 {
		t.Fatalf("PrepareItemBarcode for Earrings gave %q", b)
	}
}

func barcodeHealState(t *testing.T, tenant string) HealState {
	t.Helper()
	heals, err := ListHeals(tenant)
	if err != nil {
		t.Fatalf("ListHeals: %v", err)
	}
	for _, h := range heals {
		if h.ID == healBarcodeLength {
			return h
		}
	}
	t.Fatal("the barcode-length heal is not listed")
	return HealState{}
}

func itemBarcodeOf(t *testing.T, schema, id string) string {
	t.Helper()
	var b string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'barcode', '') FROM %s.documents WHERE id = $1`, schema), id).Scan(&b); err != nil {
		t.Fatalf("read %s: %v", id, err)
	}
	return b
}

func TestDataHealBarcodeLength(t *testing.T) {
	tenant, schema := healTestTenant(t)
	seedBarcodeCategories(t, schema)
	item := func(id, category, barcode string) {
		healSeed(t, schema, "Item", id, map[string]interface{}{"code": id, "name": id, "status": "Active", "category": category, "barcode": barcode})
	}
	item("BCL-A", "Earrings", testEAN(1028))
	item("BCL-B", "Jewellery", testEAN(1029))
	item("BCL-C", "", testEAN(1031)) // the client's length

	// Nothing is shorter than 13 for an Item with no category: only A and B.
	st := barcodeHealState(t, tenant)
	if st.Status != HealStatusWaiting || st.Count != 2 || !st.Repeatable || len(st.Doctypes) != 0 {
		t.Fatalf("want the heal waiting on 2 items, repeatable, holding no form: %+v", st)
	}

	// Left alone: a typed code, a wrong check digit, a 13-digit category, and
	// an Item whose short code another Item already uses.
	item("BCL-TYPED", "Earrings", "8901234567892")
	bad := testEAN(1032)
	item("BCL-BAD", "Earrings", bad[:12]+strconv.Itoa((int(bad[12]-'0')+1)%10))
	item("BCL-L13", "Loose", testEAN(1033))
	item("BCL-CLASH", "Earrings", testEAN(1034))
	item("001034", "", "")

	_, recs, err := HealRecords(tenant, healBarcodeLength)
	if err != nil {
		t.Fatalf("HealRecords: %v", err)
	}
	b8, _ := shortBarcode("1029", BarcodeLengthEAN8)
	if len(recs) != 2 || recs[0].ID != "BCL-A" || recs[0].Current != testEAN(1028) || recs[0].Proposed != "001028" ||
		recs[1].ID != "BCL-B" || recs[1].Proposed != b8 {
		t.Fatalf("records: %+v", recs)
	}

	res, err := RunHeal(tenant, healBarcodeLength, "tester", nil)
	if err != nil || res.Fixed != 2 || res.AlreadyDone {
		t.Fatalf("run: %+v %v", res, err)
	}
	for id, want := range map[string]string{"BCL-A": "001028", "BCL-B": b8, "BCL-C": testEAN(1031), "BCL-TYPED": "8901234567892",
		"BCL-L13": testEAN(1033), "BCL-CLASH": testEAN(1034)} {
		if got := itemBarcodeOf(t, schema, id); got != want {
			t.Errorf("%s barcode = %q, want %q", id, got, want)
		}
	}
	// The old code still scans as its Item.
	if got := resolveRegisteredBarcode(schema, testEAN(1028)); got != "BCL-A" {
		t.Errorf("the old Earrings code resolves to %q, want BCL-A", got)
	}
	var kind string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT data->>'kind' FROM %s.documents WHERE id = $1 AND doctype = 'ItemBarcode'`, schema),
		"BCL-A::"+testEAN(1028)).Scan(&kind); err != nil || kind != "Additional" {
		t.Errorf("register row: kind %q %v", kind, err)
	}

	// Nothing left: Done, but never recorded - it waits again when needed.
	if st := barcodeHealState(t, tenant); st.Status != HealStatusDone || st.Count != 0 || st.DoneAt != "" {
		t.Fatalf("after the run: %+v", st)
	}
	var recorded int
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE id = $1`, schema), dataHealDocID(tenant, healBarcodeLength)).Scan(&recorded)
	if recorded != 0 {
		t.Fatal("a repeatable heal was recorded Done")
	}
	if err := SetSetting(tenant, barcodeLengthSetting, "8", "tester"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	if st := barcodeHealState(t, tenant); st.Status != HealStatusWaiting || st.Count != 1 {
		t.Fatalf("client moved to 8: want BCL-C waiting, got %+v", st)
	}
	if res, err := RunHeal(tenant, healBarcodeLength, "tester", nil); err != nil || res.Fixed != 1 {
		t.Fatalf("second run: %+v %v", res, err)
	}
	if got := itemBarcodeOf(t, schema, "BCL-C"); len(got) != 8 {
		t.Errorf("BCL-C after the second run: %q", got)
	}
}

// Item 368.2: on minn the categories are materials ("Imported CZ") and
// Earring is the Item's Product Type, so a product type carries a length
// too. A new barcode takes the category's length (or its parents'), else
// the product type's, else the client's; the heal reads the same rule.
func TestBarcodeLengthByProductType(t *testing.T) {
	tenant, schema := healTestTenant(t)
	seedBarcodeCategories(t, schema)
	healSeed(t, schema, "Category", "BCL-ICZ", map[string]interface{}{"code": "ICZ", "name": "Imported CZ", "status": "Active", "barcode_length": "Default"})
	healSeed(t, schema, "ProductType", "BCL-PT-EAR", map[string]interface{}{"code": "PTEAR", "name": "Earring", "status": "Active", "barcode_length": "6"})
	healSeed(t, schema, "ProductType", "BCL-PT-RING", map[string]interface{}{"code": "PTRING", "name": "Ring", "status": "Active", "barcode_length": "Default"})
	if err := SetSetting(tenant, barcodeLengthSetting, "8", "tester"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	for _, c := range []struct {
		category, productType string
		want                  int
	}{
		{"Imported CZ", "Earring", 6},    // category on Default: the product type's
		{"Imported CZ", "PTEAR", 6},      // by code
		{"Imported CZ", "BCL-PT-EAR", 6}, // by id
		{"", "earring", 6},               // no category, name in any case
		{"Imported CZ", "Ring", 8},       // product type on Default: the client's
		{"Imported CZ", "", 8},
		{"Loose", "Earring", 13}, // the category's own length wins
		{"Jewellery", "Earring", 8},
	} {
		got, err := GenerateItemBarcode(tenant, c.category, c.productType)
		if err != nil || len(got) != c.want {
			t.Errorf("category %q, product type %q: %q %v, want %d digits", c.category, c.productType, got, err, c.want)
		}
	}

	payload := map[string]interface{}{"category": "Imported CZ", "product_type": "BCL-PT-EAR"}
	PrepareItemBarcode(tenant, true, payload)
	if b, _ := payload["barcode"].(string); len(b) != 6 {
		t.Fatalf("PrepareItemBarcode for an Earring in Imported CZ gave %q", b)
	}

	// The heal shortens to the product type's length when only the product
	// type is short (client back at 13), and leaves a 13-digit category alone.
	if err := SetSetting(tenant, barcodeLengthSetting, "13", "tester"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	item := func(id, category, productType, barcode string) {
		healSeed(t, schema, "Item", id, map[string]interface{}{"code": id, "name": id, "status": "Active",
			"category": category, "product_type": productType, "barcode": barcode})
	}
	item("BCL-PT1", "Imported CZ", "Earring", testEAN(2041))
	item("BCL-PT2", "Imported CZ", "Ring", testEAN(2042))
	item("BCL-PT3", "Loose", "Earring", testEAN(2043))
	_, recs, err := HealRecords(tenant, healBarcodeLength)
	if err != nil {
		t.Fatalf("HealRecords: %v", err)
	}
	var got []string
	for _, r := range recs {
		if strings.HasPrefix(r.ID, "BCL-PT") {
			got = append(got, r.ID+"="+r.Proposed)
		}
	}
	if strings.Join(got, ",") != "BCL-PT1=002041" {
		t.Fatalf("heal records for product types: %v", got)
	}
}
