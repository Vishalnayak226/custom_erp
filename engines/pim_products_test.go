package engines

import (
	"fmt"
	"testing"

	"wholeops_erp/db"
)

// Ask 500: a design joins PIM's Products list when a receipt brings it in
// (500.3), once - its first entry stays; designs received before the list
// catch up through the Data Healer; the list shows each design's stage in
// the order it needs work (500.2) and one product's page lists what is
// still to fill, once for the whole design (500.4).
func TestPIMProductsListStagesAndHeal(t *testing.T) {
	tenant, schema := healTestTenant(t)
	seed := func(doctype, id, status string, data map[string]interface{}) {
		t.Helper()
		healSeed(t, schema, doctype, id, data)
		if status != "Active" {
			if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET status = $2 WHERE id = $1`, schema), id, status); err != nil {
				t.Fatal(err)
			}
		}
	}
	seed("ProductFamily", "PP500-D1", "Active", map[string]interface{}{"code": "PP500-D1", "name": "Ring one"})
	seed("ProductFamily", "PP500-D2", "Active", map[string]interface{}{"code": "PP500-D2", "name": "Chain two"})
	seed("Item", "PP500-I1", "Active", map[string]interface{}{"code": "PP500-I1", "name": "Ring one gold", "family": "PP500-D1"})
	seed("Item", "PP500-I2", "Active", map[string]interface{}{"code": "PP500-I2", "name": "Ring one silver", "family": "PP500-D1"})
	seed("Item", "PP500-I3", "Active", map[string]interface{}{"code": "PP500-I3", "name": "Chain two", "family": "PP500-D2"})
	seed("Item", "PP500-I4", "Active", map[string]interface{}{"code": "PP500-I4", "name": "No design"})
	// PP500-D2 came in on a receipt posted before the list existed.
	seed("StockLedgerEntry", "PP500-SLE1", "Active", map[string]interface{}{"item_id": "PP500-I3", "voucher_type": "GRN", "voucher_id": "GRN-OLD", "qty": 1})

	heal := func() HealState {
		t.Helper()
		list, err := ListHeals(tenant)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range list {
			if h.ID == healPIMProducts {
				return h
			}
		}
		t.Fatal("the heal is not listed")
		return HealState{}
	}
	if st := heal(); st.Status != HealStatusWaiting || st.Count != 1 || st.Item != "500.3" {
		t.Fatalf("the old receipt's design waits for the heal: %+v", st)
	}
	_, recs, err := HealRecords(tenant, healPIMProducts)
	if err != nil || len(recs) != 1 || recs[0].ID != "PP500-D2" || recs[0].Label != "PP500-D2 · Chain two" || recs[0].Current != "Received on GRN-OLD" {
		t.Fatalf("heal records: %+v %v", recs, err)
	}
	if list, err := ListPIMProducts(tenant, "", "", 0, 0); err != nil || list.Total != 0 {
		t.Fatalf("nothing is on the list before a receipt or the heal: %+v %v", list, err)
	}

	// A receipt brings in PP500-D1 (twice over: both its combinations) and an item with no design.
	addPIMProductsFromReceipt(tenant, "GRN-1", "tester", []interface{}{
		map[string]interface{}{"sku": "PP500-I1"}, map[string]interface{}{"sku": "PP500-I2"}, map[string]interface{}{"sku": "PP500-I4"},
	})
	res, err := RunHeal(tenant, healPIMProducts, "tester", nil)
	if err != nil || res.Fixed != 1 {
		t.Fatalf("heal run: %+v %v", res, err)
	}
	if st := heal(); st.Status != HealStatusDone {
		t.Errorf("the heal is Done after its run: %+v", st)
	}
	// A later receipt of PP500-D2 keeps its first entry.
	addPIMProductsFromReceipt(tenant, "GRN-2", "tester", []interface{}{map[string]interface{}{"sku": "PP500-I3"}})
	entries := map[string]string{}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT design, source || ':' || grn FROM %s.pim_products`, schema))
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var d, e string
		if err := rows.Scan(&d, &e); err != nil {
			t.Fatal(err)
		}
		entries[d] = e
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if len(entries) != 2 || entries["PP500-D1"] != "GRN:GRN-1" || entries["PP500-D2"] != "Heal:GRN-OLD" {
		t.Fatalf("entries: %v", entries)
	}

	// Both start at To fill: no core fields, no approved content.
	list, err := ListPIMProducts(tenant, "", "", 0, 0)
	if err != nil || list.Total != 2 || list.ToDo != 2 || list.Counts[PIMStageToFill] != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list.Rows[0].Items == 0 || list.Rows[0].Missing == 0 || list.Rows[0].Next == "" {
		t.Errorf("a row says what is left: %+v", list.Rows[0])
	}
	if found, _ := ListPIMProducts(tenant, "", "ring", 0, 0); found == nil || len(found.Rows) != 1 || found.Rows[0].Design != "PP500-D1" || found.Total != 1 {
		t.Errorf("search by name: %+v", found)
	}
	if photos, _ := ListPIMProducts(tenant, PIMStagePhotos, "", 0, 0); photos == nil || len(photos.Rows) != 0 || photos.Counts[PIMStageToFill] != 2 {
		t.Errorf("a stage filter keeps the counts of every stage: %+v", photos)
	}

	// The product page: Approved Content is one field for both combinations.
	p, err := GetPIMProduct(tenant, "PP500-D1")
	if err != nil || len(p.ProductItems) != 2 {
		t.Fatalf("product page: %+v %v", p, err)
	}
	var content *PIMProductField
	for i := range p.Fields {
		if p.Fields[i].Content {
			content = &p.Fields[i]
		}
	}
	if content == nil || content.Label != "Approved Content (en)" || len(content.Items) != 2 {
		t.Fatalf("content is one field for the design: %+v", p.Fields)
	}
	if _, err := GetPIMProduct(tenant, "PP500-I4"); err == nil {
		t.Error("a design not on the list is not found")
	} else if ve, ok := err.(*ValidationError); !ok || ve.Code != "GLOBAL-0004" {
		t.Errorf("not found: %v", err)
	}

	// Filled and approved: Photos; a real photo: Ready (AI photos are off here).
	for i, it := range []string{"PP500-I1", "PP500-I2"} {
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || $2::jsonb WHERE id = $1`, schema), it,
			fmt.Sprintf(`{"barcode": "8900500%d", "category": "Rings", "hsn_code": "7113", "gst_rate": "3"}`, i)); err != nil {
			t.Fatal(err)
		}
		seed("ProductContent", it+"::en", "Approved", map[string]interface{}{"product_id": it, "language": "en", "title": "Ring"})
	}
	stageOf := func(design string) PIMProductRow {
		t.Helper()
		p, err := GetPIMProduct(tenant, design)
		if err != nil {
			t.Fatal(err)
		}
		return p.PIMProductRow
	}
	if r := stageOf("PP500-D1"); r.Stage != PIMStagePhotos || r.Missing != 0 {
		t.Fatalf("filled, no photo: %+v", r)
	}
	seed("ProductMedia", "PP500-M1", "Active", map[string]interface{}{"item": "PP500-D1", "owner_doctype": "ProductFamily", "file_type": "image/jpeg", "media_role": "Main Image"})
	if r := stageOf("PP500-D1"); r.Stage != PIMStageReady || r.Photos != 1 || r.AINeeded != 0 {
		t.Fatalf("filled with a photo: %+v", r)
	}
	if todo, _ := ListPIMProducts(tenant, "To do", "", 0, 0); todo == nil || len(todo.Rows) != 1 || todo.Rows[0].Design != "PP500-D2" || todo.Counts[PIMStageReady] != 1 {
		t.Errorf("To do leaves out a Ready design: %+v", todo)
	}

	// Another client's list never shows this client's designs.
	if other, err := ListPIMProducts("default", "", "PP500", 0, 0); err != nil || len(other.Rows) != 0 {
		t.Errorf("another client's list: %+v %v", other, err)
	}
}

// 500.1 D3: a design is Ready once filled, with a real photo and every
// switched-on AI photo kind; Published wins over everything.
func TestPIMProductStageOrder(t *testing.T) {
	on := []AIPhotoInstruction{{Key: "white"}, {Key: "model"}}
	cases := []struct {
		f     pimProductFacts
		stage string
		made  int
	}{
		{pimProductFacts{missing: 2, photos: 1}, PIMStageToFill, 0},
		{pimProductFacts{photos: 0, aiKinds: map[string]bool{"white": true}}, PIMStagePhotos, 1},
		{pimProductFacts{photos: 1, aiKinds: map[string]bool{"white": true}}, PIMStageAIPhotos, 1},
		{pimProductFacts{photos: 1, aiKinds: map[string]bool{"white": true, "model": true, "festive": true}}, PIMStageReady, 2},
		{pimProductFacts{missing: 3, published: true}, PIMStagePublished, 0},
	}
	for i, c := range cases {
		stage, next, made, needed := pimProductStage(c.f, on)
		if stage != c.stage || made != c.made || needed != 2 || next == "" {
			t.Errorf("case %d: %s %q %d/%d, want %s %d/2", i, stage, next, made, needed, c.stage, c.made)
		}
	}
	if stage, _, _, needed := pimProductStage(pimProductFacts{photos: 1}, nil); stage != PIMStageReady || needed != 0 {
		t.Errorf("with AI photos off a filled design with a photo is Ready: %s %d", stage, needed)
	}
}
