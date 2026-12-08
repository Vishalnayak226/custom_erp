package engines

import (
	"encoding/json"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// TestLostSalesAtTheTill is item 323.17: a store that records lost sales takes
// "Asked, not in stock" with or without the substitute; a store that does not
// refuses it, and the report sums what was kept.
func TestLostSalesAtTheTill(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	doc := func(id, doctype string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'system')", id, doctype, raw); err != nil {
			t.Fatal(err)
		}
	}
	doc("LOC-LS1", "Location", map[string]interface{}{"code": "LS-ON", "name": "On", "type": "Store", "lost_sales_capture": "Yes"})
	doc("LOC-LS2", "Location", map[string]interface{}{"code": "LS-OFF", "name": "Off", "type": "Store"})
	doc("ITEM-LSA", "Item", map[string]interface{}{"code": "LSA", "name": "Shirt A", "substitute_item": "LSB"})
	doc("ITEM-LSB", "Item", map[string]interface{}{"code": "LSB", "name": "Shirt B"})
	doc("ITEM-LSC", "Item", map[string]interface{}{"code": "LSC", "name": "Shirt C", "substitute_item": "GONE"})

	if o, err := LostSaleOfferFor(tenantID, "LSA", "LOC-LS1"); err != nil || !o.Capture || o.Substitute != "LSB" || o.SubstituteName != "Shirt B" {
		t.Fatalf("offer at a recording store: %+v %v", o, err)
	}
	if o, _ := LostSaleOfferFor(tenantID, "LSC", "LS-ON"); !o.Capture || o.Substitute != "" {
		t.Fatalf("a substitute that does not exist is not offered: %+v", o)
	}
	if o, _ := LostSaleOfferFor(tenantID, "LSA", "LS-OFF"); o.Capture || o.Substitute != "" {
		t.Fatalf("off by default: %+v", o)
	}

	ls, err := RecordLostSale(tenantID, "cashier1", LostSaleInput{Sku: "ITEM-LSA", Location: "LOC-LS1"})
	if err != nil || ls.Sku != "LSA" || ls.Location != "LS-ON" || ls.Qty != 1 || ls.Substitute != "" || ls.RecordedBy != "cashier1" {
		t.Fatalf("asked, not in stock: %+v %v", ls, err)
	}
	if ls, err = RecordLostSale(tenantID, "cashier1", LostSaleInput{Sku: "LSA", Location: "LS-ON", Qty: 2, Substitute: "ITEM-LSB"}); err != nil || ls.Substitute != "LSB" {
		t.Fatalf("substitution: %+v %v", ls, err)
	}
	for _, c := range []struct {
		in   LostSaleInput
		want string
	}{
		{LostSaleInput{Sku: "LSA", Location: "LS-OFF"}, "does not record"},
		{LostSaleInput{Sku: "LSA", Location: "NOWHERE"}, "no such store"},
		{LostSaleInput{Sku: "NOPE", Location: "LS-ON"}, "no such item"},
		{LostSaleInput{Sku: "LSA", Location: "LS-ON", Substitute: "NOPE"}, "no such substitute"},
		{LostSaleInput{Sku: "LSA", Location: "LS-ON", Substitute: "ITEM-LSA"}, "own substitute"},
		{LostSaleInput{Sku: "LSA", Location: "LS-ON", Qty: -1}, "quantity"},
		{LostSaleInput{Sku: "LSA", Location: "LS-ON", Qty: 5000}, "quantity"},
		{LostSaleInput{Location: "LS-ON"}, "choose the item"},
	} {
		if _, err := RecordLostSale(tenantID, "cashier1", c.in); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%+v: want %q, got %v", c.in, c.want, err)
		}
	}

	rows, err := LostSales(tenantID, "LOC-LS1", 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("report: %+v %v", rows, err)
	}
	if r := rows[0]; r.Location != "LS-ON" || r.Sku != "LSA" || r.Asked != 3 || r.Times != 2 || r.Substituted != 2 || r.Substitutes != "LSB" || r.Last == "" {
		t.Fatalf("report row: %+v", r)
	}
	if rows, _ := LostSales(tenantID, "LS-OFF", 0); len(rows) != 0 {
		t.Fatalf("the other store has none: %+v", rows)
	}
}
