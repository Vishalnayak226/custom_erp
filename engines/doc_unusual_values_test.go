package engines

import (
	"encoding/json"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// Item 496.6: before a save, a value far from its own history is a warning
// with the reason. Only issued documents count as history, the document being
// edited is never its own, a party's own lines are used when it has three,
// a bill or claim repeating a party and amount within 7 days is named, a till
// discount is compared with the cashier's own bills, a journal account the
// user never used is named, and the client switch turns it all off.
func TestUnusualValuesWarnBeforeSave(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	insert := func(id, doctype, status string, daysAgo int, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ($1, $2, $3, $4, 'system', now() - make_interval(days => $5))",
			id, doctype, raw, status, daysAgo); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	lines := func(ls ...map[string]interface{}) string {
		raw, _ := json.Marshal(ls)
		return string(raw)
	}
	line := func(sku string, qty, rate float64) map[string]interface{} {
		return map[string]interface{}{"sku": sku, "qty": qty, "rate": rate}
	}
	check := func(user, doctype, id string, doc map[string]interface{}) []UnusualValue {
		t.Helper()
		out, err := CheckUnusualValues(tenantID, user, doctype, id, doc)
		if err != nil {
			t.Fatalf("CheckUnusualValues %s: %v", doctype, err)
		}
		return out
	}
	says := func(out []UnusualValue, field, part string) bool {
		for _, w := range out {
			if w.Field == field && strings.Contains(w.Message, part) {
				return true
			}
		}
		return false
	}

	t.Run("a PO line far from this vendor's own history", func(t *testing.T) {
		for i, q := range []float64{20, 30, 40, 50, 60} {
			insert("UV-PO-"+string(rune('A'+i)), "PurchaseOrder", "Approved", 10+i, map[string]interface{}{"vendor": "UV-V1", "items": lines(line("UV-TEE", q, 100+float64(i)))})
		}
		insert("UV-PO-DRAFT", "PurchaseOrder", "Draft", 1, map[string]interface{}{"vendor": "UV-V1", "items": lines(line("UV-TEE", 5000, 100))})
		insert("UV-PO-EDIT", "PurchaseOrder", "Approved", 1, map[string]interface{}{"vendor": "UV-V1", "items": lines(line("UV-TEE", 900, 100))})

		out := check("system", "PurchaseOrder", "UV-PO-EDIT", map[string]interface{}{"vendor": "UV-V1",
			"items": lines(line("UV-TEE", 500, 102), line("UV-TEE", 45, 1050), line("UV-NEW", 7, 9))})
		if len(out) != 2 || !says(out, "qty", "Line 1 (UV-TEE): qty 500 - this vendor's last 5 POs for it had 20 to 60.") || !says(out, "rate", "Line 2 (UV-TEE): rate") {
			t.Fatalf("want the qty of line 1 and the rate of line 2 (the Draft and the PO being edited are not history): %+v", out)
		}
		if out := check("system", "PurchaseOrder", "", map[string]interface{}{"vendor": "UV-V1", "items": lines(line("UV-TEE", 55, 104))}); len(out) != 0 {
			t.Fatalf("a usual line warned: %+v", out)
		}
		// A vendor with no history of its own is compared with anyone's.
		if out := check("system", "PurchaseOrder", "", map[string]interface{}{"vendor": "UV-V9", "items": lines(line("UV-TEE", 4000, 101))}); !says(out, "qty", "the last") {
			t.Fatalf("a new vendor's line was not compared with the item's history: %+v", out)
		}
	})

	t.Run("a transfer has a quantity and no rate", func(t *testing.T) {
		for i, q := range []float64{10, 12, 14} {
			insert("UV-TO-"+string(rune('A'+i)), "TransferOrder", "Received", 5+i, map[string]interface{}{"from_warehouse": "HO", "to_warehouse": "S1", "items": lines(map[string]interface{}{"sku": "UV-CAP", "qty": q})})
		}
		out := check("system", "TransferOrder", "", map[string]interface{}{"to_warehouse": "S1", "items": lines(map[string]interface{}{"sku": "UV-CAP", "qty": 140})})
		if len(out) != 1 || !says(out, "qty", "this store's last 3 transfers for it had 10 to 14") {
			t.Fatalf("transfer: %+v", out)
		}
	})

	t.Run("the same vendor and amount within 7 days", func(t *testing.T) {
		insert("UV-VI-1", "VendorInvoice", "Matched", 3, map[string]interface{}{"vendor_id": "UV-V1", "invoice_number": "INV-42", "invoice_amount": 12500, "invoice_date": ""})
		insert("UV-VI-2", "VendorInvoice", "Cancelled", 1, map[string]interface{}{"vendor_id": "UV-V1", "invoice_number": "INV-43", "invoice_amount": 777})
		// An expense bill as its screen sends it: lines of amount and GST rate.
		out := check("system", "VendorInvoice", "", map[string]interface{}{"vendor_id": "UV-V1", "lines": []interface{}{map[string]interface{}{"amount": 10000, "gst_rate": 25}}})
		if len(out) != 1 || !says(out, "amount", "as bill INV-42") {
			t.Fatalf("same amount: %+v", out)
		}
		if out := check("system", "VendorInvoice", "", map[string]interface{}{"vendor_id": "UV-V1", "invoice_amount": 777}); len(out) != 0 {
			t.Fatalf("a cancelled bill counted: %+v", out)
		}
		if out := check("system", "VendorInvoice", "", map[string]interface{}{"vendor_id": "UV-V2", "invoice_amount": 12500}); len(out) != 0 {
			t.Fatalf("another vendor's bill counted: %+v", out)
		}
		insert("UV-EX-1", "ExpenseClaim", "Approved", 20, map[string]interface{}{"employee_id": "E1", "amount": 900, "gst_amount": 100, "expense_date": "2026-01-01"})
		if out := check("system", "ExpenseClaim", "", map[string]interface{}{"employee_id": "E1", "amount": 1000, "expense_date": "2026-01-20"}); len(out) != 0 {
			t.Fatalf("a claim 19 days apart counted: %+v", out)
		}
		if out := check("system", "ExpenseClaim", "", map[string]interface{}{"employee_id": "E1", "amount": 1000, "expense_date": "2026-01-05"}); !says(out, "amount", "Same employee and amount") {
			t.Fatalf("a claim 4 days apart: %+v", out)
		}
	})

	t.Run("a till discount far above the cashier's own", func(t *testing.T) {
		for i := 0; i < 24; i++ {
			pct := 0.0
			if i%4 == 0 {
				pct = 5
			}
			insert("UV-CART-"+strings.Repeat("x", i+1), "POSCart", "Paid", 1, map[string]interface{}{"location": "S1", "manual_discount_pct": pct})
		}
		if out := check("system", "POSCart", "", map[string]interface{}{"location": "S1", "manual_discount_pct": 25}); !says(out, "discount_pct", "Discount 25% - your bills of the last 30 days gave up to 5%.") {
			t.Fatalf("25%% after bills of up to 5%%: %+v", out)
		}
		if out := check("system", "POSCart", "", map[string]interface{}{"location": "S1", "manual_discount_pct": 8}); len(out) != 0 {
			t.Fatalf("8%% warned: %+v", out)
		}
		// A cashier with no bills is compared with the store's.
		if out := check("u-new", "POSCart", "", map[string]interface{}{"location": "S1", "manual_discount_pct": 25}); !says(out, "discount_pct", "this store's bills") {
			t.Fatalf("a new cashier was not compared with the store: %+v", out)
		}
		if out := check("u-new", "POSCart", "", map[string]interface{}{"location": "S9", "manual_discount_pct": 25}); len(out) != 0 {
			t.Fatalf("no history at all still warned: %+v", out)
		}
	})

	t.Run("a journal account the user never used", func(t *testing.T) {
		jv := func(acc ...string) map[string]interface{} {
			var ls []map[string]interface{}
			for _, a := range acc {
				ls = append(ls, map[string]interface{}{"account_code": a, "debit": 10, "credit": 0})
			}
			return map[string]interface{}{"lines": lines(ls...)}
		}
		for i := 0; i < 4; i++ {
			insert("UV-JV-"+string(rune('A'+i)), "JournalVoucher", "Posted", 2, jv("1000", "2000"))
		}
		if out := check("system", "JournalVoucher", "", jv("1000", "4100")); len(out) != 0 {
			t.Fatalf("a user with four journals is still new to them all: %+v", out)
		}
		insert("UV-JV-E", "JournalVoucher", "Posted", 2, jv("1000", "2000"))
		insert("UV-JV-R", "JournalVoucher", "Rejected", 2, jv("4100"))
		out := check("system", "JournalVoucher", "", jv("1000", "4100", "4100"))
		if len(out) != 1 || !says(out, "account_code", "Line 2: account 4100 - not in any of your 5 journals.") {
			t.Fatalf("journal: %+v", out)
		}
	})

	t.Run("the client switch turns it off", func(t *testing.T) {
		if err := SetSetting(tenantID, SettingUnusualValueWarnings, "false", "system"); err != nil {
			t.Fatalf("SetSetting: %v", err)
		}
		defer SetSetting(tenantID, SettingUnusualValueWarnings, "true", "system")
		if out := check("system", "PurchaseOrder", "", map[string]interface{}{"vendor": "UV-V1", "items": lines(line("UV-TEE", 500, 102))}); len(out) != 0 {
			t.Fatalf("switched off, still warned: %+v", out)
		}
	})
}
