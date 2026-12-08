package engines

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// Items 419.2 and 419.3 (ask 419, smart migration): a file's columns are
// recognised for the record type, and its cells read the way the exporting
// system wrote them, only on a column the user confirmed.

func TestImportReadAmount(t *testing.T) {
	for in, want := range map[string]string{
		"1,23,456.50": "123456.5", "123,456.50": "123456.5", "Rs. 500": "500", "₹ 1,200": "1200",
		"500 INR": "500", "(250)": "-250", "250-": "-250", "-250": "-250", "1,200 Dr": "1200",
		"1,200 Cr": "-1200", "1200Cr.": "-1200", "(300) Cr": "300", "0 Cr": "0", "12'345": "12345",
		"7": "7", "0.50": "0.5",
	} {
		got, ok := readImportAmount(in)
		if !ok || got != want {
			t.Errorf("readImportAmount(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "1e5", "12-34", "1+2", "Rs.", "--5", "1.2.3"} {
		if got, ok := readImportAmount(in); ok {
			t.Errorf("readImportAmount(%q) = %q, read; want refused", in, got)
		}
	}
}

func TestImportReadYesNoAndOption(t *testing.T) {
	for in, want := range map[string]string{"Yes": "true", " y ": "true", "ACTIVE": "true", "1": "true", "No": "false", "inactive": "false", "0": "false"} {
		if got, ok := readImportYesNo(in); !ok || got != want {
			t.Errorf("readImportYesNo(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := readImportYesNo("maybe"); ok {
		t.Error("readImportYesNo read maybe")
	}
	opts := []string{"Open", "Non GST", "Resolved"}
	for in, want := range map[string]string{"open": "Open", "OPEN": "Open", "non-gst": "Non GST", "NON_GST": "Non GST"} {
		if got, ok := readImportOption(in, opts); !ok || got != want {
			t.Errorf("readImportOption(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := readImportOption("closed", opts); ok {
		t.Error("readImportOption read an option that is not there")
	}
	// Two options that reduce to the same key are never chosen between.
	if got, ok := readImportOption("ab", []string{"A-B", "A B"}); ok {
		t.Errorf("readImportOption chose %q between two options that read the same", got)
	}
}

func TestImportReadCellOnlyWithReader(t *testing.T) {
	if got := readImportCell(ImportColumnPick{}, "1,200 Dr"); got != "1,200 Dr" {
		t.Errorf("no reader changed the cell: %q", got)
	}
	if got := readImportCell(ImportColumnPick{Reader: ImportReaderAmount}, "abc"); got != "abc" {
		t.Errorf("an unreadable cell came back as %q, want it unchanged for the field check to name", got)
	}
	for _, c := range []struct{ reader, in, want string }{
		{ImportReaderDateDMY, "03/04/2025", "2025-04-03"},
		{ImportReaderDateMDY, "03/04/2025", "2025-03-04"},
		{ImportReaderDateYMD, "2025/04/03", "2025-04-03"},
		{ImportReaderDateMDY, "13/04/2025", "13/04/2025"}, // not a month-first date: left for the check
	} {
		if got := readImportCell(ImportColumnPick{Reader: c.reader}, c.in); got != c.want {
			t.Errorf("%s(%q) = %q, want %q", c.reader, c.in, got, c.want)
		}
	}
}

func TestImportDateReaderChoice(t *testing.T) {
	f := FieldMeta{Fieldname: "date_of_birth", Label: "Date of Birth", Fieldtype: "Date"}
	if r, note := importChooseReader(f, []string{"13/04/2025", "03/04/2025"}, DateOrderMDY, ""); r != ImportReaderDateDMY || note != "" {
		t.Errorf("a day above 12 first: %q %q, want day first with no note", r, note)
	}
	if r, _ := importChooseReader(f, []string{"04/13/2025", "03/04/2025"}, DateOrderDMY, ""); r != ImportReaderDateMDY {
		t.Errorf("a day above 12 second: %q, want month first", r)
	}
	if r, note := importChooseReader(f, []string{"03/04/2025"}, DateOrderDMY, ""); r != ImportReaderDateDMY || !strings.Contains(note, "2025-04-03") {
		t.Errorf("only dates that read both ways: %q %q, want the client's order and a note to check", r, note)
	}
	if r, note := importChooseReader(f, []string{"03/04/2025"}, DateOrderDMY, ImportReaderDateMDY); r != ImportReaderDateMDY || note != "" {
		t.Errorf("with an earlier confirmed order: %q %q, want that order", r, note)
	}
	if r, _ := importChooseReader(f, []string{"2025-04-03"}, DateOrderDMY, ""); r != "" {
		t.Errorf("ISO dates need no reader: %q", r)
	}
	n := FieldMeta{Fieldname: "credit_limit", Label: "Credit Limit", Fieldtype: "Number"}
	if r, _ := importChooseReader(n, []string{"500", "12.5"}, DateOrderDMY, ""); r != "" {
		t.Errorf("plain numbers need no reader: %q", r)
	}
	if r, note := importChooseReader(n, []string{"1,200 Dr", "300 Cr"}, DateOrderDMY, ""); r != ImportReaderAmount || note == "" {
		t.Errorf("Dr / Cr amounts: %q %q, want the amount reader and a note", r, note)
	}
}

func importTestFields() ([]FieldMeta, map[string]FieldMeta) {
	fields := []FieldMeta{
		{Fieldname: "name", Label: "Customer Name", Fieldtype: "Data", Mandatory: true},
		{Fieldname: "code", Label: "Code", Fieldtype: "Data"},
		{Fieldname: "gstin", Label: "GSTIN", Fieldtype: "Data"},
		{Fieldname: "phone", Label: "Phone", Fieldtype: "Data"},
		{Fieldname: "email", Label: "Email", Fieldtype: "Data"},
		{Fieldname: "date_of_birth", Label: "Date of Birth", Fieldtype: "Date"},
		{Fieldname: "credit_limit", Label: "Credit Limit", Fieldtype: "Number"},
	}
	byName := map[string]FieldMeta{}
	for _, f := range fields {
		byName[f.Fieldname] = f
	}
	return fields, byName
}

func TestImportColumnCandidates(t *testing.T) {
	fields, byName := importTestFields()
	gstins := []string{"27AAPFU0939F1ZV", "29AAACI1681G1ZM", "07AAACR5055K1Z7"}
	top := func(header string, cells []string) ImportColumnCandidate {
		t.Helper()
		cs := importColumnCandidates("Customer", fields, byName, header, cells)
		if len(cs) == 0 {
			return ImportColumnCandidate{}
		}
		return cs[0]
	}
	for _, c := range []struct {
		header string
		cells  []string
		field  string
		min    int
	}{
		{"gstin", gstins, "gstin", 100},
		{"Customer Name", nil, "name", 95},
		{"Party", nil, "name", 96},         // what the record type's exports call it
		{"GSTIN/UIN", gstins, "gstin", 90}, // a name other systems use
		{"Mobile No.", []string{"98765 43210"}, "phone", 90},
		{"Credit-Limit", nil, "credit_limit", 93},                          // the field name written another way
		{"Contact", []string{"a@b.in", "c@d.com", "x@y.org"}, "email", 80}, // nothing in the name: the cells
	} {
		got := top(c.header, c.cells)
		if got.Field != c.field || got.Confidence < c.min {
			t.Errorf("%q: %+v, want %s at %d or more", c.header, got, c.field, c.min)
		}
	}
	// A GSTIN column of names: the name match loses its confidence.
	if got := top("GSTIN/UIN", []string{"Ravi Traders", "Shah & Co", "Mehta Stores"}); got.Field != "gstin" || got.Confidence >= ImportColumnSureAt || !strings.Contains(got.Reason, "not GSTINs") {
		t.Errorf("contradicted name: %+v, want gstin below the bar", got)
	}
	if got := top("Remarks", []string{"call later", "ok"}); got.Field != "" {
		t.Errorf("a column with nothing to go on matched %+v", got)
	}
}

func TestImportColumnPicksAndTransform(t *testing.T) {
	fields := []FieldMeta{
		{Fieldname: "sku", Label: "SKU", Fieldtype: "Data"},
		{Fieldname: "qty", Label: "Qty", Fieldtype: "Number"},
		{Fieldname: "status", Label: "Status", Fieldtype: "Select", Options: "Open,Resolved"},
	}
	headers := []string{"item code", "qty", "status", "notes"}
	picks := []ImportColumnPick{{Header: "Item Code", Field: "sku"}, {Header: "qty", Field: "qty", Reader: ImportReaderAmount},
		{Header: "status", Field: "status", Reader: ImportReaderOption}, {Header: "notes"}}
	cols, err := normalizeImportColumnPicks(fields, headers, picks)
	if err != nil || len(cols) != 4 || cols[2].Options == nil {
		t.Fatalf("normalize: %+v, %v", cols, err)
	}
	got := transformImportRowWith(headers, []string{"A-1", "1,200", "open", "keep dry"}, cols)
	want := map[string]interface{}{"sku": "A-1", "qty": "1200", "status": "Open"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("transform %v, want %v", got, want)
	}
	if got := transformImportRowWith(headers, []string{"=cmd", "1", "Open", ""}, cols); got["sku"] != sanitizeCSVCell("=cmd") {
		t.Errorf("a formula cell was not made safe: %v", got["sku"])
	}
	for name, bad := range map[string][]ImportColumnPick{
		"no such field":  {{Header: "qty", Field: "nope"}},
		"field twice":    {{Header: "item code", Field: "sku"}, {Header: "notes", Field: "sku"}},
		"wrong reader":   {{Header: "item code", Field: "sku", Reader: ImportReaderAmount}},
		"no such column": {{Header: "colour", Field: "sku"}},
	} {
		if _, err := normalizeImportColumnPicks(fields, headers, bad); stagingCode(err) != "DATAIM-0492" {
			t.Errorf("%s: %v, want DATAIM-0492", name, err)
		}
	}
	// A map that reads every column as its header says is no map.
	asIs, err := normalizeImportColumnPicks(fields, []string{"sku", "qty", "notes"},
		[]ImportColumnPick{{Header: "sku", Field: "sku"}, {Header: "qty", Field: "qty"}, {Header: "notes"}})
	if err != nil || asIs != nil {
		t.Errorf("as-is map: %+v, %v; want none", asIs, err)
	}
}

// TestImportStagedWithColumns stages a file whose headers are not field names,
// under the map the user confirmed, and checks the rows read, the map is the
// next file's answer, and the same file with other columns is refused.
func TestImportStagedWithColumns(t *testing.T) {
	tenantID, schema := stagingTenant(t)
	ctx := context.Background()
	file := "Ref,Cart No,SKU,Qty Sold,Sale Value,Status,Notes\n" +
		"MC-1,C1,SKU1,2,\"1,23,456.50\",open,first\n" +
		"MC-2,C1,SKU2,3,(250),OPEN,\n"
	recs := [][]string{}
	for _, l := range strings.Split(strings.TrimSpace(file), "\n") {
		recs = append(recs, strings.Split(l, ",")) // only the header and examples matter here
	}
	rep, err := DetectImportColumnsFromHead(ctx, tenantID, stagingDoctype, []byte(file))
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	by := map[string]ImportColumnGuess{}
	for _, c := range rep.Columns {
		by[c.Key] = c
	}
	if g := by["sku"]; g.Field != "sku" || g.NeedsPick {
		t.Errorf("SKU: %+v", g)
	}
	if g := by["sale value"]; g.Field != "sale_value" || g.Reader != ImportReaderAmount || g.NeedsPick {
		t.Errorf("Sale Value: %+v, want sale_value read as amounts", g)
	}
	if g := by["status"]; g.Field != "status" || g.Reader != ImportReaderOption {
		t.Errorf("Status: %+v, want status read in any case", g)
	}
	if g := by["cart no"]; !g.NeedsPick || len(g.Candidates) == 0 || g.Candidates[0].Field != "cart_number" {
		t.Errorf("Cart No: %+v, want cart_number offered but not taken", g)
	}
	if g := by["notes"]; g.Field != "" || g.NeedsPick {
		t.Errorf("Notes: %+v, want left out", g)
	}
	if rep.AsIs || rep.NeedsPick != 1 {
		t.Errorf("report: as_is %v, needs_pick %d", rep.AsIs, rep.NeedsPick)
	}

	picks := []ImportColumnPick{{Header: "ref"}, {Header: "cart no", Field: "cart_number"}, {Header: "sku", Field: "sku"},
		{Header: "qty sold", Field: "qty"}, {Header: "sale value", Field: "sale_value", Reader: ImportReaderAmount},
		{Header: "status", Field: "status", Reader: ImportReaderOption}, {Header: "notes"}}
	// Leaving a mandatory field out is refused before anything is staged.
	noSKU := append([]ImportColumnPick(nil), picks...)
	noSKU[2] = ImportColumnPick{Header: "sku"}
	if _, err := StageImportBatchWithColumns(ctx, tenantID, stagingDoctype, strings.NewReader(file), "m.csv", "stg_maker", RoleSuperAdmin, noSKU); stagingCode(err) != "DATAIM-0164" {
		t.Fatalf("SKU left out: %v, want DATAIM-0164", err)
	}
	v, err := StageImportBatchWithColumns(ctx, tenantID, stagingDoctype, strings.NewReader(file), "m.csv", "stg_maker", RoleSuperAdmin, picks)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if len(v.Columns) != 7 {
		t.Fatalf("batch columns %+v", v.Columns)
	}
	if _, err = ValidateImportBatch(ctx, tenantID, v.ID, "stg_maker", RoleSuperAdmin); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if v, err = PreviewImportBatch(ctx, tenantID, v.ID); err != nil {
		t.Fatalf("preview: %v", err)
	}
	if v.Counts.Valid != 2 || v.Counts.Invalid != 0 {
		t.Fatalf("counts %+v, preview %+v", v.Counts, v.Preview)
	}
	var norm []byte
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT normalized FROM %s.import_staging_rows WHERE batch_id = $1 ORDER BY row_no LIMIT 1`, schema), v.ID).Scan(&norm); err != nil {
		t.Fatal(err)
	}
	var row map[string]interface{}
	_ = json.Unmarshal(norm, &row)
	if row["id"] != nil || row["sale_value"] != "123456.5" || row["status"] != "Open" || row["cart_number"] != "C1" {
		t.Errorf("first row read as %v", row)
	}
	if _, has := row["notes"]; has {
		t.Errorf("a column left out was kept: %v", row)
	}

	// The confirmed map is the next file's answer.
	rep2, err := MatchImportColumns(tenantID, stagingDoctype, strings.Split("Ref,Cart No,SKU,ID", ","), recs[1:])
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rep2.Columns {
		if c.Key == "cart no" && (c.Field != "cart_number" || c.NeedsPick || c.Confidence != 97) {
			t.Errorf("Cart No after a confirmed import: %+v", c)
		}
		if c.Key == "ref" && (c.Field != "" || c.NeedsPick || c.Confidence != 97) {
			t.Errorf("Ref after a confirmed import: %+v, want left out again", c)
		}
		// Our own record ID is always a field, so an update file keeps it.
		if c.Key == "id" && (c.Field != "id" || c.NeedsPick) {
			t.Errorf("ID: %+v, want the record ID", c)
		}
	}

	// The same file with the same map is the batch already made; with other
	// columns it is refused, since its rows were read the other way.
	again, err := StageImportBatchWithColumns(ctx, tenantID, stagingDoctype, strings.NewReader(file), "m.csv", "stg_maker", RoleSuperAdmin, picks)
	if err != nil || !again.AlreadyStaged || again.ID != v.ID {
		t.Fatalf("same file, same map: %v / %+v", err, again)
	}
	other := append([]ImportColumnPick(nil), picks...)
	other[4] = ImportColumnPick{Header: "sale value", Field: "sale_value"}
	if _, err := StageImportBatchWithColumns(ctx, tenantID, stagingDoctype, strings.NewReader(file), "m.csv", "stg_maker", RoleSuperAdmin, other); stagingCode(err) != "DATAIM-0493" {
		t.Fatalf("same file, other map: %v, want DATAIM-0493", err)
	}
}
