package engines

// 419.4-419.6, 419.9: a migration reads each source's export, recognises its
// tables, lists the masters it names that are missing, loads in order
// (parents before children), and a second run of the same files changes
// nothing.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"

	"wholeops_erp/db"
)

func migrationUTF16LE(s string) []byte {
	out := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

const migrationTallyXML = `<?xml version="1.0" encoding="UTF-16"?>
<ENVELOPE><HEADER><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER><BODY><IMPORTDATA><REQUESTDATA>
<TALLYMESSAGE xmlns:UDF="TallyUDF"><UNIT NAME="Nos" RESERVEDNAME=""><NAME>Nos</NAME><ORIGINALNAME>Numbers</ORIGINALNAME><ISSIMPLEUNIT>Yes</ISSIMPLEUNIT></UNIT></TALLYMESSAGE>
<TALLYMESSAGE><STOCKGROUP NAME="Apparel"><PARENT>&#4; Primary</PARENT></STOCKGROUP></TALLYMESSAGE>
<TALLYMESSAGE><STOCKGROUP NAME="Shirts"><PARENT>Apparel</PARENT></STOCKGROUP></TALLYMESSAGE>
<TALLYMESSAGE><LEDGER NAME="Acme Traders"><PARENT>Sundry Creditors</PARENT><LEDSTATENAME>Karnataka</LEDSTATENAME>
  <ADDRESS.LIST TYPE="String"><ADDRESS>12 Market Road</ADDRESS></ADDRESS.LIST><OPENINGBALANCE>-1500.00</OPENINGBALANCE></LEDGER></TALLYMESSAGE>
<TALLYMESSAGE><LEDGER NAME="Ravi Kumar"><PARENT>Sundry Debtors</PARENT><LEDGERMOBILE>98450 12345</LEDGERMOBILE></LEDGER></TALLYMESSAGE>
<TALLYMESSAGE><LEDGER NAME="HDFC Bank"><PARENT>Bank Accounts</PARENT></LEDGER></TALLYMESSAGE>
<TALLYMESSAGE><STOCKITEM NAME="Oxford Shirt"><PARENT>Shirts</PARENT><BASEUNITS>Nos</BASEUNITS>
  <GSTDETAILS.LIST><HSNCODE>6205</HSNCODE><STATEWISEDETAILS.LIST><RATEDETAILS.LIST><GSTRATEDUTYHEAD>CGST</GSTRATEDUTYHEAD><GSTRATE>6</GSTRATE></RATEDETAILS.LIST>
  <RATEDETAILS.LIST><GSTRATEDUTYHEAD>IGST</GSTRATEDUTYHEAD><GSTRATE>12</GSTRATE></RATEDETAILS.LIST></STATEWISEDETAILS.LIST></GSTDETAILS.LIST></STOCKITEM></TALLYMESSAGE>
<TALLYMESSAGE><VOUCHER VCHTYPE="Sales"><DATE>20260401</DATE></VOUCHER></TALLYMESSAGE>
<TALLYMESSAGE><VOUCHER VCHTYPE="Sales"><DATE>20260402</DATE></VOUCHER></TALLYMESSAGE>
</REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>`

func colOf(t *testing.T, tb *migrationTable, header string) int {
	t.Helper()
	for i, h := range tb.header {
		if strings.EqualFold(h, header) {
			return i
		}
	}
	t.Fatalf("%s has no column %q: %v", tb.name, header, tb.header)
	return -1
}

func TestMigrationReadsEachSourceExport(t *testing.T) {
	// Tally XML, as Tally writes it: UTF-16 with control characters.
	tables, source, why, notes, err := migrationTables("Master.xml", migrationUTF16LE(migrationTallyXML))
	if err != nil {
		t.Fatal(err)
	}
	if source == nil || source.Key != "tally" || why == "" {
		t.Fatalf("source = %+v (%q), want tally", source, why)
	}
	got := map[string]*migrationTable{}
	for _, tb := range tables {
		got[tb.name] = tb
	}
	for _, name := range []string{"Units", "Stock groups", "Ledgers · Vendors", "Ledgers · Customers", "Stock items"} {
		if got[name] == nil {
			t.Fatalf("no %q table; have %v", name, tables)
		}
	}
	if v := got["Ledgers · Vendors"]; len(v.rows) != 1 || v.leftOut != 1 || v.hint != "Vendor" {
		t.Errorf("vendors: %d rows, %d left out (the bank), hint %q", len(v.rows), v.leftOut, v.hint)
	}
	if c := got["Ledgers · Customers"]; len(c.rows) != 1 || c.rows[0][colOf(t, c, "Name")] != "Ravi Kumar" {
		t.Errorf("customers: %v", c.rows)
	}
	sg := got["Stock groups"]
	if p := sg.rows[0][colOf(t, sg, "PARENT")]; p != "" {
		t.Errorf("Tally's root group must read as no parent, got %q", p)
	}
	si := got["Stock items"]
	if r := si.rows[0][colOf(t, si, "GSTRATE")]; r != "12" {
		t.Errorf("a GST rate given per duty head keeps the integrated rate: got %q", r)
	}
	if !strings.Contains(strings.Join(notes, " "), "2 voucher") {
		t.Errorf("vouchers are left out and counted: %v", notes)
	}

	// Each preset knows its system by the headers.
	for _, c := range []struct{ key, csv string }{
		{"busy", "Name,Alias,Print Name,Group,Main Unit,Sales Price\nOxford,OX1,Oxford Shirt,Shirts,Pcs,999\n"},
		{"marg", "Product,Company,Pack,Rate,GST,HSN,Unit\nCrocin,GSK,10 TAB,30,12,3004,Strip\n"},
		{"zoho", "Item ID,Item Name,SKU,Usage unit,Rate,HSN/SAC\n4600001,Oxford Shirt,OX1,pcs,999,6205\n"},
		{"vyapar", "Item Name,Item Code,HSN,Sale Price,Tax Rate,Inclusive Of Tax\nOxford Shirt,OX1,6205,999,GST@18%,Yes\n"},
		{"shopify", "Handle,Title,Variant SKU,Option1 Name,Option1 Value,Variant Price,Image Src\n" +
			"oxford,Oxford,OX-S,Size,S,999,a.jpg\noxford,,OX-M,Size,M,999,\noxford,,,,,,b.jpg\n"},
	} {
		tables, source, _, _, err := migrationTables(c.key+".csv", []byte(c.csv))
		if err != nil {
			t.Fatalf("%s: %v", c.key, err)
		}
		if source == nil || source.Key != c.key {
			t.Errorf("%s export read as %+v", c.key, source)
			continue
		}
		tb := tables[0]
		switch c.key {
		case "vyapar":
			if r := tb.rows[0][colOf(t, tb, "Tax Rate")]; r != "18" {
				t.Errorf("Vyapar's GST@18%% reads as %q", r)
			}
		case "shopify":
			if len(tb.rows) != 2 || tb.rows[1][colOf(t, tb, "Title")] != "Oxford / M" {
				t.Errorf("Shopify variants: %v", tb.rows)
			}
		}
	}

	// A plain workbook with a title above the header and a total row below.
	book, err := WriteXLSXBook([]XLSXSheet{{Name: "Customers", Rows: [][]XLSXCell{
		{{Text: "My Shop Pvt Ltd"}}, {{Text: "Customer list"}}, {},
		{{Text: "Name"}, {Text: "Phone"}, {Text: "City"}},
		{{Text: "Asha Rao"}, {Text: "9845012345"}, {Text: "Mysuru"}},
		{{Text: "Total"}, {Text: ""}, {Text: ""}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	tables, source, _, _, err = migrationTables("old.xlsx", book)
	if err != nil {
		t.Fatal(err)
	}
	if source != nil || len(tables) != 1 || tables[0].headerRow != 4 || len(tables[0].rows) != 1 {
		t.Fatalf("plain workbook: source %+v, %d tables, header row %d, rows %v", source, len(tables), tables[0].headerRow, tables[0].rows)
	}

	// Semicolons, the delimiter a European Excel writes.
	tables, _, _, _, err = migrationTables("list.csv", []byte("name;phone\nAsha;98450\n"))
	if err != nil || len(tables[0].header) != 2 {
		t.Fatalf("semicolon CSV: %v %v", tables, err)
	}

	// What cannot be read is refused with a reason.
	for name, data := range map[string][]byte{"old.xls": {0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, "empty.csv": nil} {
		_, _, _, _, err := migrationTables(name, data)
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Code != "GLOBAL-0002" {
			t.Errorf("%s: want GLOBAL-0002, got %v", name, err)
		}
	}
}

func TestMigrationLoadsInOrderAndRerunChangesNothing(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	ctx := context.Background()
	count := func(doctype string) (n int) {
		db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".documents WHERE doctype = $1 AND deleted_at IS NULL", doctype).Scan(&n)
		return
	}
	field := func(doctype, name, f string) (v string) {
		db.DB.QueryRow("SELECT COALESCE(data->>$3, '') FROM "+schema+".documents WHERE doctype = $1 AND data->>'name' = $2 AND deleted_at IS NULL", doctype, name, f).Scan(&v)
		return
	}
	files := []MigrationFile{
		{Name: "items.csv", Data: []byte("Name,Category,UOM,HSN Code,GST Rate,Sale Price,MRP\n" +
			"Oxford Shirt,Shirts,PCS,6205,12,999,1299\nLinen Shirt,Shirts,PCS,6205,12,1499,1999\n")},
		{Name: "categories.csv", Data: []byte("Name,Parent\nShirts,Men\nMen,Apparel\nApparel,\n")},
		{Name: "ledgers.csv", Data: []byte("Name,Under\nAcme Traders,Sundry Creditors\nRavi Kumar,Sundry Debtors\nHDFC Bank,Bank Accounts\n")},
	}

	runOnce := func(label string) map[string]interface{} {
		t.Helper()
		run, err := StartMigrationRun(tenantID, "migrator", files)
		if err != nil {
			t.Fatalf("%s: start: %v", label, err)
		}
		// Several files are kept as one zip named after the first.
		if run["file_name"] != "items.csv + 2 more.zip" {
			t.Errorf("%s: run named %v, want items.csv + 2 more.zip", label, run["file_name"])
		}
		id, _ := run["id"].(string)
		// A vendor's state is mandatory and the file has none: confirm refuses,
		// naming the field as the page does.
		_, err = ConfirmMigrationRun(ctx, tenantID, id, "migrator", RoleSuperAdmin)
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Code != "DATAIM-0164" || !strings.Contains(ve.Message, "State") {
			t.Fatalf("%s: confirm without the vendors' state: %v", label, err)
		}
		if _, err := DetectMigrationRun(tenantID, id, map[string]MigrationChoice{
			// 410.5: a vendor not registered for GST is URP.
			"ledgers.csv#Vendor": {Fill: map[string]string{"state": "Karnataka", "gstin": "URP"}},
		}); err != nil {
			t.Fatalf("%s: detect with choices: %v", label, err)
		}
		run, err = ConfirmMigrationRun(ctx, tenantID, id, "migrator", RoleSuperAdmin)
		if err != nil {
			t.Fatalf("%s: confirm: %v", label, err)
		}
		if _, err := ConfirmMigrationRun(ctx, tenantID, id, "migrator", RoleSuperAdmin); err == nil {
			t.Errorf("%s: a run is confirmed once", label)
		}
		for i := 0; i < 80 && run["status"] != MigrationDone; i++ {
			if run, err = ContinueMigrationRun(ctx, tenantID, id, "migrator", RoleSuperAdmin); err != nil {
				t.Fatalf("%s: continue: %v", label, err)
			}
		}
		if run["status"] != MigrationDone {
			t.Fatalf("%s: run did not finish: %v", label, run["message"])
		}
		return run
	}

	first := runOnce("first run")
	raw, _ := json.Marshal(first["report"])
	var rep MigrationReport
	json.Unmarshal(raw, &rep)
	order := []string{}
	for _, p := range rep.Parts {
		order = append(order, p.Doctype)
		if p.Doctype == "Category" && (p.Levels != 3 || p.Counts.Committed != 3) {
			t.Errorf("categories load a level at a time: %d levels, %d loaded (%s)", p.Levels, p.Counts.Committed, p.Result)
		}
		if p.Doctype == "Item" && p.Counts.Committed != 2 {
			t.Errorf("items: %d loaded (%s)", p.Counts.Committed, p.Result)
		}
	}
	if strings.Join(order, ",") != "Category,Vendor,Customer,Item" {
		t.Errorf("load order: %v", order)
	}
	made := map[string]bool{}
	for _, mm := range rep.Missing {
		made[mm.Doctype+":"+mm.Value] = mm.Created == "made"
	}
	// The unit column fills Item.uom only while "Buy in packs, stock in pieces"
	// is on; with it off the field is hidden and the column is left out.
	packs := GetSettingBool("default", SettingPackUnits)
	if !made["HSNCode:6205"] || made["UOM:PCS"] != packs || (packs && len(made) != 2) || (!packs && len(made) != 1) {
		t.Errorf("missing masters made: %v, buy in packs %v (Shirts is in the upload, so it is not missing)", made, packs)
	}
	men, apparel, shirts := field("Category", "Men", "code"), field("Category", "Apparel", "code"), field("Category", "Shirts", "code")
	if men == "" || field("Category", "Men", "parent") != apparel || field("Category", "Shirts", "parent") != men {
		t.Errorf("parents are linked by code: Men %q under %q, Shirts under %q", men, field("Category", "Men", "parent"), field("Category", "Shirts", "parent"))
	}
	// The row names its category; the load finds it by name and the item save
	// keeps the category's name, which is what prints and stickers show.
	wantUOM := ""
	if packs {
		wantUOM = "PCS"
	}
	if shirts == "" || field("Item", "Oxford Shirt", "category") != "Shirts" || field("Item", "Oxford Shirt", "uom") != wantUOM {
		t.Errorf("item's masters: category %q (want Shirts), uom %q (want %q)", field("Item", "Oxford Shirt", "category"), field("Item", "Oxford Shirt", "uom"), wantUOM)
	}
	if field("Vendor", "Acme Traders", "state") != "Karnataka" || field("Customer", "Ravi Kumar", "name") == "" || field("Vendor", "HDFC Bank", "name") != "" {
		t.Errorf("ledgers: vendor state %q, customer %q, bank loaded %q", field("Vendor", "Acme Traders", "state"), field("Customer", "Ravi Kumar", "name"), field("Vendor", "HDFC Bank", "name"))
	}
	before := map[string]int{}
	for _, dt := range []string{"Category", "Item", "Vendor", "Customer", "UOM", "HSNCode"} {
		before[dt] = count(dt)
	}
	oxford := field("Item", "Oxford Shirt", "code")

	// The same files again: every row finds its record, nothing is added.
	second := runOnce("second run")
	raw, _ = json.Marshal(second["report"])
	rep = MigrationReport{}
	json.Unmarshal(raw, &rep)
	if len(rep.Missing) != 0 {
		t.Errorf("second run still finds masters missing: %+v", rep.Missing[0])
	}
	for dt, n := range before {
		if got := count(dt); got != n {
			t.Errorf("second run changed the %s count from %d to %d", dt, n, got)
		}
	}
	if field("Item", "Oxford Shirt", "code") != oxford {
		t.Errorf("second run renumbered an item")
	}
}
