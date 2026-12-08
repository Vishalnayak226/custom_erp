package engines

import (
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"testing"
	"wholeops_erp/db"
)

// Shared test scaffolding, same shape as costing_test.go's insert/itemsJSON
// helpers: direct document_table inserts, since these tests exercise
// engines-layer resolution logic, not the generic doc-API's own validation.
func stickerTestInsert(t *testing.T, schema, id, doctype string, data map[string]interface{}) {
	t.Helper()
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal %s %s: %v", doctype, id, err)
	}
	if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw); err != nil {
		t.Fatalf("insert %s %s: %v", doctype, id, err)
	}
}

func stickerTestCleanup(schema string, ids []string) {
	for _, id := range ids {
		db.DB.Exec("DELETE FROM " + schema + ".sticker_print_log WHERE source_doc_id = '" + id + "'")
		db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = $1", id)
	}
}

func TestResolveDocumentStickerLinesGRN(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}

	const grnID = "TEST52-GRN-LINES"
	ids := []string{grnID}
	stickerTestCleanup(schema, ids)
	defer stickerTestCleanup(schema, ids)

	receivedJSON, _ := json.Marshal([]map[string]interface{}{
		// Fully accepted line.
		{"sku": "TEST52-SKU-A", "qty": 10, "accepted_qty": 10},
		// Partially rejected/damaged - accepted_qty must derive to 10-2-1=7.
		{"sku": "TEST52-SKU-B", "qty": 10, "rejected_qty": 2, "damaged_qty": 1},
		// Fully rejected - contributes zero stickers, must not appear at all.
		{"sku": "TEST52-SKU-C", "qty": 5, "rejected_qty": 5},
		// Same SKU as A, different batch - must stay a separate line, not merge.
		{"sku": "TEST52-SKU-A", "qty": 3, "accepted_qty": 3, "batch_no": "LOT-2"},
	})
	stickerTestInsert(t, schema, grnID, "GRN", map[string]interface{}{
		"code": grnID, "location": "TEST52-LOC", "received_items": string(receivedJSON),
	})

	lines, err := ResolveDocumentStickerLines(tenantID, "GRN", grnID)
	if err != nil {
		t.Fatalf("ResolveDocumentStickerLines: %v", err)
	}
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines (SKU-C fully rejected excluded, SKU-A split by batch), got %d: %+v", len(lines), lines)
	}
	byKey := map[string]DocStickerLine{}
	for _, l := range lines {
		byKey[l.SKU+"|"+l.BatchNo] = l
	}
	if l, ok := byKey["TEST52-SKU-A|"]; !ok || l.Qty != 10 {
		t.Errorf("expected SKU-A (no batch) qty=10, got %+v (ok=%v)", l, ok)
	}
	if l, ok := byKey["TEST52-SKU-A|LOT-2"]; !ok || l.Qty != 3 {
		t.Errorf("expected SKU-A/LOT-2 qty=3, got %+v (ok=%v)", l, ok)
	}
	if l, ok := byKey["TEST52-SKU-B|"]; !ok || l.Qty != 7 {
		t.Errorf("expected SKU-B derived accepted qty=7 (10-2-1), got %+v (ok=%v)", l, ok)
	}
	if _, ok := byKey["TEST52-SKU-C|"]; ok {
		t.Error("fully-rejected SKU-C should not appear in stickerable lines")
	}
}

func TestResolveDocumentStickerLinesTransferOrder(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}

	const toID = "TEST52-TO-LINES"
	stickerTestCleanup(schema, []string{toID})
	defer stickerTestCleanup(schema, []string{toID})

	itemsJSON, _ := json.Marshal([]map[string]interface{}{
		{"sku": "TEST52-SKU-A", "qty": 4},
		{"sku": "TEST52-SKU-D", "qty": 6},
	})
	stickerTestInsert(t, schema, toID, "TransferOrder", map[string]interface{}{
		"transfer_number": toID, "items": string(itemsJSON),
	})

	lines, err := ResolveDocumentStickerLines(tenantID, "TransferOrder", toID)
	if err != nil {
		t.Fatalf("ResolveDocumentStickerLines: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %+v", len(lines), lines)
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].SKU < lines[j].SKU })
	if lines[0].SKU != "TEST52-SKU-A" || lines[0].Qty != 4 {
		t.Errorf("unexpected first line: %+v", lines[0])
	}
	if lines[1].SKU != "TEST52-SKU-D" || lines[1].Qty != 6 {
		t.Errorf("unexpected second line: %+v", lines[1])
	}
}

func TestResolveDocumentStickerLinesUnsupportedDoctype(t *testing.T) {
	// A master record is not a source (SalesOrder became one in Stage 52.7).
	if _, err := ResolveDocumentStickerLines("default", "Item", "whatever"); !errors.Is(err, ErrUnsupportedStickerSource) {
		t.Fatalf("expected ErrUnsupportedStickerSource for a master doctype, got %v", err)
	}
}

func TestResolveStickerTemplateCategoryMatchAndDefaultFallback(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}

	const (
		earringTemplateID = "TEST52-TMPL-EARRING"
		defaultTemplateID = "TEST52-TMPL-DEFAULT"
	)
	ids := []string{earringTemplateID, defaultTemplateID}
	stickerTestCleanup(schema, ids)
	defer stickerTestCleanup(schema, ids)

	elements, _ := json.Marshal([]map[string]interface{}{
		{"id": "e1", "field": "name", "x_mm": 2, "y_mm": 2, "w_mm": 30, "h_mm": 6},
	})
	stickerTestInsert(t, schema, earringTemplateID, "StickerTemplate", map[string]interface{}{
		"code": earringTemplateID, "name": "Earring Tag", "categories": "Earrings, Studs",
		"label_width_mm": 40, "label_height_mm": 25, "elements": string(elements), "status": "Active",
	})
	stickerTestInsert(t, schema, defaultTemplateID, "StickerTemplate", map[string]interface{}{
		"code": defaultTemplateID, "name": "Fallback Tag", "is_default": true,
		"label_width_mm": 50, "label_height_mm": 30, "elements": string(elements), "status": "Active",
	})

	// Exact category match (case-insensitive, trimmed).
	t.Run("category match", func(t *testing.T) {
		tmpl, err := ResolveStickerTemplate(tenantID, "  earrings ")
		if err != nil {
			t.Fatalf("ResolveStickerTemplate: %v", err)
		}
		if tmpl == nil || tmpl.ID != earringTemplateID {
			t.Fatalf("expected the Earring Tag template, got %+v", tmpl)
		}
	})

	// No match on category -> falls back to the is_default template.
	t.Run("default fallback", func(t *testing.T) {
		tmpl, err := ResolveStickerTemplate(tenantID, "Necklaces")
		if err != nil {
			t.Fatalf("ResolveStickerTemplate: %v", err)
		}
		if tmpl == nil || tmpl.ID != defaultTemplateID {
			t.Fatalf("expected the default template, got %+v", tmpl)
		}
	})

	// No match and (temporarily) no default -> nil, not an error - this is
	// the pre-Stage-52-compatible "use the hardcoded layout" signal.
	t.Run("nil when nothing resolves", func(t *testing.T) {
		stickerTestCleanup(schema, []string{defaultTemplateID})
		defer stickerTestInsert(t, schema, defaultTemplateID, "StickerTemplate", map[string]interface{}{
			"code": defaultTemplateID, "name": "Fallback Tag", "is_default": true,
			"label_width_mm": 50, "label_height_mm": 30, "elements": string(elements), "status": "Active",
		})
		tmpl, err := ResolveStickerTemplate(tenantID, "Necklaces")
		if err != nil {
			t.Fatalf("ResolveStickerTemplate: %v", err)
		}
		if tmpl != nil {
			t.Fatalf("expected nil when no category matches and no default exists, got %+v", tmpl)
		}
	})
}

func TestPrintStickersForDocumentGroupsByCategoryAndLogsSource(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}

	const (
		earringSKU     = "TEST52-EARRING-SKU"
		necklaceSKU    = "TEST52-NECKLACE-SKU"
		grnID          = "TEST52-GRN-PRINT"
		printerCode    = "TEST52-PRINTER"
		earringTmplID  = "TEST52-TMPL-EARRING-2"
		necklaceTmplID = "TEST52-TMPL-NECKLACE-2"
	)
	ids := []string{earringSKU, necklaceSKU, grnID, printerCode, earringTmplID, necklaceTmplID}
	stickerTestCleanup(schema, ids)
	defer stickerTestCleanup(schema, ids)

	stickerTestInsert(t, schema, earringSKU, "Item", map[string]interface{}{"code": earringSKU, "name": "Gold Earring", "category": "Earrings", "hsn_code": "7113"})
	stickerTestInsert(t, schema, necklaceSKU, "Item", map[string]interface{}{"code": necklaceSKU, "name": "Gold Necklace", "category": "Necklace", "hsn_code": "7113"})
	stickerTestInsert(t, schema, printerCode, "Printer", map[string]interface{}{"code": printerCode, "name": "Test Printer", "status": "Active", "printer_language": "ZPL"})

	elements, _ := json.Marshal([]map[string]interface{}{{"id": "e1", "field": "name", "x_mm": 2, "y_mm": 2, "w_mm": 30, "h_mm": 6}})
	stickerTestInsert(t, schema, earringTmplID, "StickerTemplate", map[string]interface{}{
		"code": earringTmplID, "name": "Earring Tag", "categories": "Earrings",
		"label_width_mm": 40, "label_height_mm": 25, "elements": string(elements), "status": "Active",
	})
	stickerTestInsert(t, schema, necklaceTmplID, "StickerTemplate", map[string]interface{}{
		"code": necklaceTmplID, "name": "Necklace Tag", "categories": "Necklace",
		"label_width_mm": 60, "label_height_mm": 40, "elements": string(elements), "status": "Active",
	})

	receivedJSON, _ := json.Marshal([]map[string]interface{}{
		// Necklace line listed first on the GRN, to prove the returned labels
		// are re-sorted by category rather than left in received_items order.
		{"sku": necklaceSKU, "qty": 2, "accepted_qty": 2},
		{"sku": earringSKU, "qty": 5, "accepted_qty": 5},
	})
	stickerTestInsert(t, schema, grnID, "GRN", map[string]interface{}{
		"code": grnID, "location": "TEST52-LOC", "received_items": string(receivedJSON),
	})

	labels, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", nil)
	if err != nil {
		t.Fatalf("PrintStickersForDocument: %v", err)
	}
	if len(labels) != 2 {
		t.Fatalf("expected 2 labels, got %d: %+v", len(labels), labels)
	}
	if labels[0].Category != "Earrings" || labels[0].TemplateID != earringTmplID {
		t.Errorf("expected Earrings first (alphabetical) with the Earring template, got %+v", labels[0])
	}
	if labels[1].Category != "Necklace" || labels[1].TemplateID != necklaceTmplID {
		t.Errorf("expected Necklace second with the Necklace template, got %+v", labels[1])
	}
	if labels[0].Qty != 5 {
		t.Errorf("expected earring label Qty=5 (accepted_qty), got %d", labels[0].Qty)
	}
	if labels[1].Qty != 2 {
		t.Errorf("expected necklace label Qty=2 (accepted_qty), got %d", labels[1].Qty)
	}

	var count int
	if err := db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".sticker_print_log WHERE source_doctype = 'GRN' AND source_doc_id = $1", grnID).Scan(&count); err != nil {
		t.Fatalf("query sticker_print_log: %v", err)
	}
	if count != 2 {
		t.Errorf("expected 2 sticker_print_log rows tagged with this GRN, got %d", count)
	}

	// Selecting a single SKU is the "print one line" path - same function,
	// a length-1 selection.
	single, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", SKUSelections([]string{earringSKU}, nil))
	if err != nil {
		t.Fatalf("PrintStickersForDocument (single SKU): %v", err)
	}
	if len(single) != 1 || single[0].SKU != earringSKU {
		t.Fatalf("expected exactly the earring line, got %+v", single)
	}

	// copyOverrides takes precedence over the document's own accepted qty.
	overridden, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", SKUSelections([]string{earringSKU}, map[string]int{earringSKU: 9}))
	if err != nil {
		t.Fatalf("PrintStickersForDocument (override): %v", err)
	}
	if len(overridden) != 1 || overridden[0].Qty != 9 {
		t.Fatalf("expected the copy override (9) to win over accepted_qty (5), got %+v", overridden)
	}
}

// Stage 52.8 regression: a SKU received on two lots is two lines, so a
// selection has to address one of them. Before this, selection and copy
// overrides were keyed on SKU alone - picking either row printed both lots,
// and a copy override hit both.
func TestPrintStickersForDocumentSelectsOneLotOfASKU(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}

	const (
		sku         = "TEST52-LOT-SKU"
		grnID       = "TEST52-GRN-LOTS"
		printerCode = "TEST52-PRINTER-LOTS"
	)
	ids := []string{sku, grnID, printerCode}
	stickerTestCleanup(schema, ids)
	defer stickerTestCleanup(schema, ids)

	stickerTestInsert(t, schema, sku, "Item", map[string]interface{}{"code": sku, "name": "Dated Item", "category": "Earrings"})
	stickerTestInsert(t, schema, printerCode, "Printer", map[string]interface{}{"code": printerCode, "name": "Lot Printer", "status": "Active", "printer_language": "ZPL"})

	receivedJSON, _ := json.Marshal([]map[string]interface{}{
		{"sku": sku, "qty": 4, "accepted_qty": 4, "batch_no": "LOT-A"},
		{"sku": sku, "qty": 6, "accepted_qty": 6, "batch_no": "LOT-B"},
	})
	stickerTestInsert(t, schema, grnID, "GRN", map[string]interface{}{
		"code": grnID, "location": "TEST52-LOC", "received_items": string(receivedJSON),
	})

	// No selection = both lots, each with its own accepted qty.
	all, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", nil)
	if err != nil {
		t.Fatalf("PrintStickersForDocument (all): %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected both lots, got %d: %+v", len(all), all)
	}

	// Stage 52.9: the print log records each run's lot, so the two rows this
	// GRN just wrote for one SKU can be told apart.
	logRows, err := db.DB.Query("SELECT COALESCE(batch_no, ''), copies FROM "+schema+".sticker_print_log WHERE source_doc_id = $1 AND sku = $2", grnID, sku)
	if err != nil {
		t.Fatalf("read print log: %v", err)
	}
	loggedCopies := map[string]int{}
	for logRows.Next() {
		var batch string
		var copies int
		if err := logRows.Scan(&batch, &copies); err != nil {
			t.Fatalf("scan print log: %v", err)
		}
		loggedCopies[batch] = copies
	}
	logRows.Close()
	if len(loggedCopies) != 2 || loggedCopies["LOT-A"] != 4 || loggedCopies["LOT-B"] != 6 {
		t.Errorf("expected one log row per lot (LOT-A x4, LOT-B x6), got %v", loggedCopies)
	}
	history, err := GetPrintHistory(tenantID)
	if err != nil {
		t.Fatalf("GetPrintHistory: %v", err)
	}
	historyLots := map[string]bool{}
	for _, h := range history {
		if h.SourceDocID == grnID {
			historyLots[h.BatchNo] = true
		}
	}
	if !historyLots["LOT-A"] || !historyLots["LOT-B"] {
		t.Errorf("print history should carry both lots, got %v", historyLots)
	}

	// One lot's line only - this is the per-row Print button.
	one, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", []StickerLineSelection{{SKU: sku, BatchNo: "LOT-B"}})
	if err != nil {
		t.Fatalf("PrintStickersForDocument (one lot): %v", err)
	}
	if len(one) != 1 {
		t.Fatalf("expected exactly LOT-B's line, got %d: %+v", len(one), one)
	}
	if one[0].BatchNo != "LOT-B" || one[0].Qty != 6 {
		t.Errorf("expected LOT-B qty=6, got batch=%q qty=%d", one[0].BatchNo, one[0].Qty)
	}

	// A copy override applies to the lot it was asked for, not to the SKU.
	mixed, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", []StickerLineSelection{
		{SKU: sku, BatchNo: "LOT-A", Copies: 11},
		{SKU: sku, BatchNo: "LOT-B"},
	})
	if err != nil {
		t.Fatalf("PrintStickersForDocument (mixed): %v", err)
	}
	if len(mixed) != 2 {
		t.Fatalf("expected both lots, got %d: %+v", len(mixed), mixed)
	}
	byLot := map[string]int{}
	for _, l := range mixed {
		byLot[l.BatchNo] = l.Qty
	}
	if byLot["LOT-A"] != 11 {
		t.Errorf("expected LOT-A to take the override (11), got %d", byLot["LOT-A"])
	}
	if byLot["LOT-B"] != 6 {
		t.Errorf("expected LOT-B to keep its own accepted qty (6), got %d", byLot["LOT-B"])
	}

	// A SKU-only selection still means "every lot of this SKU", which is what
	// keeps the manual flow and any older API client working unchanged.
	legacy, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", SKUSelections([]string{sku}, nil))
	if err != nil {
		t.Fatalf("PrintStickersForDocument (SKU-only): %v", err)
	}
	if len(legacy) != 2 {
		t.Fatalf("expected a SKU-only selection to still cover both lots, got %d: %+v", len(legacy), legacy)
	}
}

// Stage 70: an item's label follows its Item's template, then its Item Type's,
// then its category's; a rule naming an Inactive template is skipped; and a
// template chosen for a line at print time beats the rules for that print.
func TestStickerTemplateRulesAndChosenTemplate(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}

	const (
		tmplItem, tmplType, tmplCat, tmplOff = "TEST68-TMPL-ITEM", "TEST68-TMPL-TYPE", "TEST68-TMPL-CAT", "TEST68-TMPL-OFF"
		tmplPType, productType, skuPType     = "TEST113-TMPL-PTYPE", "TEST113-PTYPE", "TEST113-SKU-PTYPE"
		itemType                             = "TEST68-TYPE"
		skuOwn, skuType, skuCat, skuOff      = "TEST68-SKU-OWN", "TEST68-SKU-TYPE", "TEST68-SKU-CAT", "TEST68-SKU-OFF"
		grnID, printerCode                   = "TEST68-GRN", "TEST68-PRINTER"
		category                             = "Test68 Rings"
	)
	ids := []string{tmplItem, tmplType, tmplCat, tmplOff, itemType, skuOwn, skuType, skuCat, skuOff, grnID, printerCode, tmplPType, productType, skuPType}
	stickerTestCleanup(schema, ids)
	defer stickerTestCleanup(schema, ids)
	defer InvalidateItemTypeCache(tenantID)

	elements, _ := json.Marshal([]map[string]interface{}{{"id": "e1", "field": "name", "x_mm": 2, "y_mm": 2, "w_mm": 30, "h_mm": 6}})
	for id, extra := range map[string]map[string]interface{}{
		tmplItem: {}, tmplType: {}, tmplCat: {"categories": category}, tmplOff: {"status": "Inactive"}, tmplPType: {},
	} {
		data := map[string]interface{}{"code": id, "name": id, "label_width_mm": 40, "label_height_mm": 20, "elements": string(elements), "status": "Active"}
		for k, v := range extra {
			data[k] = v
		}
		stickerTestInsert(t, schema, id, "StickerTemplate", data)
	}
	stickerTestInsert(t, schema, itemType, "ItemType", map[string]interface{}{"code": itemType, "sticker_template": tmplType, "status": "Active"})
	InvalidateItemTypeCache(tenantID)
	stickerTestInsert(t, schema, skuOwn, "Item", map[string]interface{}{"code": skuOwn, "name": "Own", "category": category, "item_type": itemType, "sticker_template": tmplItem})
	// Stage 113: a Product Type's template, found from the type's name the Item holds
	// (any case); the Item Type's still comes first, the category after.
	stickerTestInsert(t, schema, productType, "ProductType", map[string]interface{}{"code": productType, "name": "Test113 Ring", "sticker_template": tmplPType, "status": "Active"})
	stickerTestInsert(t, schema, skuType, "Item", map[string]interface{}{"code": skuType, "name": "Type", "category": category, "item_type": itemType, "product_type": "Test113 Ring"})
	stickerTestInsert(t, schema, skuPType, "Item", map[string]interface{}{"code": skuPType, "name": "PType", "category": category, "product_type": "test113 ring"})
	stickerTestInsert(t, schema, skuCat, "Item", map[string]interface{}{"code": skuCat, "name": "Cat", "category": category})
	stickerTestInsert(t, schema, skuOff, "Item", map[string]interface{}{"code": skuOff, "name": "Off", "category": category, "sticker_template": tmplOff})
	stickerTestInsert(t, schema, printerCode, "Printer", map[string]interface{}{"code": printerCode, "name": "Rule Printer", "status": "Active", "printer_language": "ZPL"})
	receivedJSON, _ := json.Marshal([]map[string]interface{}{
		{"sku": skuOwn, "qty": 1, "accepted_qty": 1}, {"sku": skuType, "qty": 2, "accepted_qty": 2},
		{"sku": skuCat, "qty": 3, "accepted_qty": 3}, {"sku": skuOff, "qty": 4, "accepted_qty": 4},
		{"sku": skuPType, "qty": 1, "accepted_qty": 1},
	})
	stickerTestInsert(t, schema, grnID, "GRN", map[string]interface{}{"code": grnID, "location": "TEST68-LOC", "received_items": string(receivedJSON)})

	preview, err := PreviewDocumentStickerLines(tenantID, "GRN", grnID)
	if err != nil {
		t.Fatalf("PreviewDocumentStickerLines: %v", err)
	}
	want := map[string][2]string{
		skuOwn:   {tmplItem, StickerRuleItem},
		skuType:  {tmplType, StickerRuleItemType},
		skuCat:   {tmplCat, StickerRuleCategory},
		skuOff:   {tmplCat, StickerRuleCategory}, // its own template is Inactive
		skuPType: {tmplPType, StickerRuleProductType},
	}
	for _, p := range preview {
		if w := want[p.SKU]; p.TemplateID != w[0] || p.TemplateRule != w[1] {
			t.Errorf("%s: template %q by %q, want %q by %q", p.SKU, p.TemplateID, p.TemplateRule, w[0], w[1])
		}
		// Stage 119.5: the line carries the type as the Item holds it, so the
		// Print screen can keep a pick as that type's rule.
		if p.SKU == skuPType && p.ProductType != "test113 ring" {
			t.Errorf("%s: product_type %q, want %q", p.SKU, p.ProductType, "test113 ring")
		}
	}

	// Chosen at print: Standard on the line whose Item names a template, and
	// the Item template on a line the category would decide.
	labels, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", []StickerLineSelection{
		{SKU: skuOwn, TemplateID: StickerTemplateStandard},
		{SKU: skuCat, TemplateID: tmplItem},
		{SKU: skuType},
	})
	if err != nil {
		t.Fatalf("PrintStickersForDocument: %v", err)
	}
	got := map[string]string{}
	for _, l := range labels {
		got[l.SKU] = l.TemplateID
	}
	if got[skuOwn] != "" || got[skuCat] != tmplItem || got[skuType] != tmplType || len(got) != 3 {
		t.Errorf("chosen templates not applied: %v", got)
	}
	var logged string
	if err := db.DB.QueryRow("SELECT COALESCE(template_id, '') FROM "+schema+".sticker_print_log WHERE source_doc_id = $1 AND sku = $2", grnID, skuCat).Scan(&logged); err != nil || logged != tmplItem {
		t.Errorf("print log should record the chosen template, got %q (%v)", logged, err)
	}

	// An Inactive template cannot be chosen.
	if _, err := PrintStickersForDocument(tenantID, "GRN", grnID, printerCode, "system", "", []StickerLineSelection{{SKU: skuCat, TemplateID: tmplOff}}); err == nil {
		t.Error("expected an Inactive chosen template to be refused")
	}
}

// Ask 363.2: the print screen's lines show each item's Combination ID and
// Design No, and a sticker can print the Design No. A design is found by its
// id or its code; an item with no design has none.
func TestStickerLinesCarryDesignNoAndCombinationID(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const (
		famID  = "TEST363-FAM-ID"
		itemID = "TEST363-ITEM-ID"
		bare   = "TEST363-BARE"
		grnID  = "TEST363-GRN"
	)
	ids := []string{famID, itemID, bare, grnID}
	stickerTestCleanup(schema, ids)
	defer stickerTestCleanup(schema, ids)
	stickerTestInsert(t, schema, famID, "ProductFamily", map[string]interface{}{"code": "TEST363-FAM", "name": "Ring", "design_number": "TEST363-D86"})
	stickerTestInsert(t, schema, itemID, "Item", map[string]interface{}{"code": "TEST363-C1", "name": "Ring Red", "family": "TEST363-FAM", "category": "Rings"})
	stickerTestInsert(t, schema, bare, "Item", map[string]interface{}{"code": bare, "name": "Loose Bead", "category": "Rings"})
	received, _ := json.Marshal([]map[string]interface{}{
		{"sku": "TEST363-C1", "qty": 1, "accepted_qty": 1},
		{"sku": bare, "qty": 2, "accepted_qty": 2},
	})
	stickerTestInsert(t, schema, grnID, "GRN", map[string]interface{}{"code": grnID, "location": "TEST363-LOC", "received_items": string(received)})

	preview, err := PreviewDocumentStickerLines(tenantID, "GRN", grnID)
	if err != nil {
		t.Fatalf("PreviewDocumentStickerLines: %v", err)
	}
	want := map[string][2]string{"TEST363-C1": {"TEST363-C1", "TEST363-D86"}, bare: {bare, ""}}
	if len(preview) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(preview), len(want), preview)
	}
	for _, p := range preview {
		if w := want[p.SKU]; p.Code != w[0] || p.DesignNo != w[1] {
			t.Errorf("%s: code %q design no %q, want %q and %q", p.SKU, p.Code, p.DesignNo, w[0], w[1])
		}
	}

	for sku, wantNo := range map[string]string{"TEST363-C1": "TEST363-D86", itemID: "TEST363-D86", bare: ""} {
		label, err := resolveStickerLabel(tenantID, schema, sku, "", "", "", "", "", "")
		if err != nil {
			t.Fatalf("resolveStickerLabel %s: %v", sku, err)
		}
		if got := label.Fields["design_no"]; got != wantNo {
			t.Errorf("%s: design_no %q, want %q", sku, got, wantNo)
		}
		if got := StickerFieldText(StickerElement{Field: "design_no"}, label); got != wantNo {
			t.Errorf("%s: printed design_no %q, want %q", sku, got, wantNo)
		}
	}
}

// Ask 393.1: each line of the Print Stickers table carries the MRP its sticker
// prints - the lot's own MRP when the receipt set one, else the item's.
func TestStickerLinesCarryMRP(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const (
		lotItem = "TEST393-LOT-ID"
		plain   = "TEST393-PLAIN"
		batchID = "TEST393-BATCH-ID"
		grnID   = "TEST393-GRN"
	)
	ids := []string{lotItem, plain, batchID, grnID}
	stickerTestCleanup(schema, ids)
	defer stickerTestCleanup(schema, ids)
	stickerTestInsert(t, schema, lotItem, "Item", map[string]interface{}{"code": "TEST393-C1", "name": "Ring Red", "category": "Rings", "mrp": 1299})
	stickerTestInsert(t, schema, plain, "Item", map[string]interface{}{"code": plain, "name": "Loose Bead", "category": "Rings", "mrp": "799"})
	stickerTestInsert(t, schema, batchID, "Batch", map[string]interface{}{"item": "TEST393-C1", "batch_no": "TEST393-L1", "mrp": 1499})
	received, _ := json.Marshal([]map[string]interface{}{
		{"sku": "TEST393-C1", "qty": 1, "accepted_qty": 1, "batch_no": "TEST393-L1"},
		{"sku": plain, "qty": 2, "accepted_qty": 2},
	})
	stickerTestInsert(t, schema, grnID, "GRN", map[string]interface{}{"code": grnID, "location": "TEST393-LOC", "received_items": string(received)})

	preview, err := PreviewDocumentStickerLines(tenantID, "GRN", grnID)
	if err != nil {
		t.Fatalf("PreviewDocumentStickerLines: %v", err)
	}
	want := map[string]float64{"TEST393-C1": 1499, plain: 799}
	if len(preview) != len(want) {
		t.Fatalf("got %d lines, want %d: %+v", len(preview), len(want), preview)
	}
	for _, p := range preview {
		if p.MRP != want[p.SKU] {
			t.Errorf("%s: MRP %v, want %v", p.SKU, p.MRP, want[p.SKU])
		}
		// The screen shows what the sticker prints.
		label, err := resolveStickerLabel(tenantID, schema, p.SKU, "", "GRN", grnID, p.BatchNo, "", "")
		if err != nil {
			t.Fatalf("resolveStickerLabel %s: %v", p.SKU, err)
		}
		if printed, _ := strconv.ParseFloat(label.Fields["mrp"], 64); printed != p.MRP {
			t.Errorf("%s: screen MRP %v, sticker prints %q", p.SKU, p.MRP, label.Fields["mrp"])
		}
	}
}
