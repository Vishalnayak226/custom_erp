package engines

import (
	"testing"

	"wholeops_erp/db"
)

// Ask 350 (350.1, 350.2): a plain box that names a record, a report, a user or
// an account suggests that list; a box whose name means something else on
// its record type, a box the server fills, and a record type whose module is
// off do not.
func TestOfferFieldSuggestions(t *testing.T) {
	db.InitDB(testConnStr())

	// Against the live meta: the screenshot's box (Scheduled Report's Report)
	// and a plain SKU box on a count line.
	for _, c := range []struct{ doctype, field, pick, suggest string }{
		{"ScheduledReport", "report_id", "", "report"},
		{"ReportFilterPreset", "owner", "", "user"},
		{"CycleCountLine", "sku", "Item", ""},
		{"PurchaseOrder", "location", "Location", ""}, // the strict rule's own, unchanged
	} {
		fields, err := GetDocTypeMeta("default", c.doctype)
		if err != nil {
			t.Fatal(err)
		}
		OfferFieldSuggestions("default", c.doctype, fields)
		found := false
		for _, f := range fields {
			if f.Fieldname != c.field {
				continue
			}
			found = true
			if f.PickFrom != c.pick || f.SuggestFrom != c.suggest {
				t.Errorf("%s.%s: pick_from %q suggest_from %q, want %q %q", c.doctype, c.field, f.PickFrom, f.SuggestFrom, c.pick, c.suggest)
			}
		}
		if !found {
			t.Fatalf("%s.%s is not a field", c.doctype, c.field)
		}
	}

	// The rule itself, with the module check answered up front.
	on := map[string]bool{"Item": true, "Customer": true, "Zone": true, "TradeChargeCode": true, "ChargeCode": true, "Vendor": true, "Brand": false}
	for _, c := range []struct {
		doctype string
		f       FieldMeta
		pick    string
		suggest string
	}{
		{"Hold", FieldMeta{Fieldname: "sku", Fieldtype: "Data"}, "Item", ""},
		{"Item", FieldMeta{Fieldname: "item_code", Fieldtype: "Data"}, "", ""},        // its own record type
		{"PackTemplate", FieldMeta{Fieldname: "customer", Fieldtype: "Data"}, "", ""}, // a name, not a code
		{"SerialNumber", FieldMeta{Fieldname: "owner", Fieldtype: "Data"}, "", ""},    // a 3PL owner, not a user
		{"Bin", FieldMeta{Fieldname: "zone", Fieldtype: "Data"}, "", ""},              // its screen picks it
		{"TradeChargeEntry", FieldMeta{Fieldname: "charge_code", Fieldtype: "Data"}, "TradeChargeCode", ""},
		{"CapturedCharge", FieldMeta{Fieldname: "charge_code", Fieldtype: "Data"}, "ChargeCode", ""},
		{"PurchaseOrder", FieldMeta{Fieldname: "vendor_id", Fieldtype: "Data", Mirrored: true}, "", ""}, // filled from vendor
		{"GRN", FieldMeta{Fieldname: "item", Fieldtype: "Data", ServerSet: true}, "", ""},
		{"Asset", FieldMeta{Fieldname: "vendor", Fieldtype: "Link", Options: "Vendor"}, "", ""}, // already a Link
		{"Asset", FieldMeta{Fieldname: "brand", Fieldtype: "Data"}, "", ""},                     // module off
		{"Budget", FieldMeta{Fieldname: "account_code", Fieldtype: "Data"}, "", "account"},
		{"ServiceTicket", FieldMeta{Fieldname: "assigned_to", Fieldtype: "Data"}, "", "user"},
		{"Asset", FieldMeta{Fieldname: "notes", Fieldtype: "Data"}, "", ""},
	} {
		f := c.f
		applyFieldSuggestion("default", c.doctype, &f, on)
		if f.PickFrom != c.pick || f.SuggestFrom != c.suggest {
			t.Errorf("%s.%s: pick_from %q suggest_from %q, want %q %q", c.doctype, f.Fieldname, f.PickFrom, f.SuggestFrom, c.pick, c.suggest)
		}
	}

	// A record type that does not exist offers nothing.
	if suggestTargetOn("default", "NoSuchRecordType") {
		t.Error("an unknown record type was offered")
	}

	// 350.3: a report's text filter that names a store or item suggests the
	// list; a date, a plain text box and a module that is off do not, and the
	// registered definition is never changed.
	params := []ReportParam{{Key: "sku", Type: "text"}, {Key: "location", Type: "text"}, {Key: "from_date", Type: "date"}, {Key: "notes", Type: "text"}}
	got := SuggestReportParams("default", params, func(string) bool { return true })
	want := []struct{ typ, opts string }{{"link", "Item"}, {"link", "Location"}, {"date", ""}, {"text", ""}}
	for i, w := range want {
		if got[i].Type != w.typ || got[i].Options != w.opts {
			t.Errorf("report filter %s: %q %q, want %q %q", got[i].Key, got[i].Type, got[i].Options, w.typ, w.opts)
		}
	}
	if params[0].Type != "text" || params[1].Type != "text" {
		t.Error("SuggestReportParams changed the registered filters")
	}
	if off := SuggestReportParams("default", params, func(string) bool { return false }); off[0].Type != "text" || off[1].Type != "text" {
		t.Error("a filter was offered a list from a module that is off")
	}
}
