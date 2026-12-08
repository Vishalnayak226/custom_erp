package engines

import (
	"testing"

	"wholeops_erp/db"
)

// Item 340.21: a retention rule on a books record is refused inside eight
// years after the year's end (9 years from the record), and an older, shorter
// row never lets the sweep clear a voucher's field.
func TestBooksRetentionFloorRefusesShortRulesAndHoldsTheSweep(t *testing.T) {
	tenant, schema := retentionTestSetup(t)
	const field = "test_books_note_34021"
	cleanup := func() {
		db.DB.Exec("DELETE FROM "+schema+".retention_policies WHERE field_name = $1", field)
		db.DB.Exec("DELETE FROM " + schema + ".documents WHERE id = 'T34021-SI'")
	}
	cleanup()
	defer cleanup()

	code := func(p RetentionPolicy) string {
		p.FieldName = field
		if err := SaveRetentionPolicy(tenant, "test", p); err != nil {
			if ve, ok := err.(*ValidationError); ok {
				return ve.Code
			}
			t.Fatalf("save %+v: %v", p, err)
		}
		return ""
	}
	cases := []struct {
		p    RetentionPolicy
		want string
	}{
		{RetentionPolicy{RecordType: "SalesInvoice", KeepFor: 2, KeepUnit: "years", ThenAction: "clear field"}, "SEC-1702"},
		{RetentionPolicy{RecordType: "SalesInvoice", KeepFor: 8, KeepUnit: "years", ThenAction: "clear field"}, "SEC-1702"},
		{RetentionPolicy{RecordType: "VendorInvoice", KeepFor: 107, KeepUnit: "months", ThenAction: "clear field"}, "SEC-1702"},
		{RetentionPolicy{RecordType: "JournalVoucher", KeepFor: BooksMinRetentionDays - 1, KeepUnit: "days", ThenAction: "clear field"}, "SEC-1702"},
		{RetentionPolicy{RecordType: "document_attachments", KeepFor: 1, KeepUnit: "years", ThenAction: "purge"}, "SEC-1702"},
		{RetentionPolicy{RecordType: "SalesInvoice", KeepFor: 0, KeepUnit: "months", ThenAction: "anonymise"}, "SEC-1702"},
		// At the floor, in any unit, and "off" pass.
		{RetentionPolicy{RecordType: "SalesInvoice", KeepFor: 9, KeepUnit: "years", ThenAction: "clear field"}, ""},
		{RetentionPolicy{RecordType: "VendorInvoice", KeepFor: 108, KeepUnit: "months", ThenAction: "clear field"}, ""},
		{RetentionPolicy{RecordType: "JournalVoucher", KeepFor: BooksMinRetentionDays, KeepUnit: "days", ThenAction: "clear field"}, ""},
		{RetentionPolicy{RecordType: "CreditNote", KeepFor: 0, KeepUnit: "days", ThenAction: "clear field"}, ""},
		// A record that is not part of the books keeps its short rule.
		{RetentionPolicy{RecordType: "GatePass", KeepFor: 30, KeepUnit: "days", ThenAction: "clear field"}, ""},
	}
	for _, c := range cases {
		if got := code(c.p); got != c.want {
			t.Errorf("%s keep %d %s then %s: got %q, want %q", c.p.RecordType, c.p.KeepFor, c.p.KeepUnit, c.p.ThenAction, got, c.want)
		}
	}

	// A row written before the floor (straight into the table) is read as the
	// floor by the sweep, so a year-old invoice keeps its field.
	if _, err := db.DB.Exec(`INSERT INTO `+schema+`.retention_policies (record_type, field_name, keep_for, keep_unit, then_action, legal_basis, note)
		VALUES ('SalesInvoice', $1, 30, 'days', 'clear field', 'test', 'test')
		ON CONFLICT (record_type, field_name) DO UPDATE SET keep_for = 30, keep_unit = 'days'`, field); err != nil {
		t.Fatalf("seed old row: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO ` + schema + `.documents (id, doctype, data, status, created_by, created_at)
		VALUES ('T34021-SI', 'SalesInvoice', '{"` + field + `":"kept"}', 'Draft', 'system', CURRENT_TIMESTAMP - interval '400 days')`); err != nil {
		t.Fatalf("seed invoice: %v", err)
	}
	var days int
	for _, c := range extraFieldClearings(tenant) {
		if c.Doctype == "SalesInvoice" && c.Field == field {
			days = c.Days
		}
	}
	if days != BooksMinRetentionDays {
		t.Fatalf("sweep days for the old 30-day row: %d, want %d", days, BooksMinRetentionDays)
	}
	if n, err := retentionClearField(tenant, schema, "SalesInvoice", field, days); err != nil || n != 0 {
		t.Fatalf("sweep cleared %d invoice(s) (%v), want 0", n, err)
	}
	var kept string
	db.DB.QueryRow(`SELECT COALESCE(data->>'` + field + `', '') FROM ` + schema + `.documents WHERE id = 'T34021-SI'`).Scan(&kept)
	if kept != "kept" {
		t.Fatalf("invoice field %q after the sweep, want kept", kept)
	}
}
