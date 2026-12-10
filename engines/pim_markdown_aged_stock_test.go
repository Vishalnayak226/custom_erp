package engines

import (
	"encoding/json"
	"testing"
	"time"

	"wholeops_erp/db"
)

// Item 496.8: aged stock with weak sales becomes one Draft markdown plan per
// store the person may work at. An item received lately, one that still
// sells, one a live plan already holds (by item or by category), one at a
// warehouse and one at another person's store are left out; an ended plan
// holds nothing; a second press drafts nothing new; the switch turns it off.
func TestAgedStockDraftsAMarkdownPlan(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	n := 0
	insert := func(doctype, status string, daysAgo int, data map[string]interface{}) {
		t.Helper()
		n++
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ($1, $2, $3, $4, 'system', now() - make_interval(days => $5))",
			NewDocID("AGT"), doctype, raw, status, daysAgo); err != nil {
			t.Fatalf("insert %s #%d: %v", doctype, n, err)
		}
	}
	move := func(store, sku, voucher string, qty float64, daysAgo int) {
		insert("StockLedgerEntry", "Submitted", daysAgo, map[string]interface{}{"warehouse_id": store, "item_id": sku, "qty": qty, "voucher_type": voucher})
	}
	stock := func(store, sku string, qty int) {
		t.Helper()
		if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, $3, $3)", sku, store, qty); err != nil {
			t.Fatalf("stock %s at %s: %v", sku, store, err)
		}
	}
	if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ('LOC-AGS1', 'Location', $1, 'Active', 'system'), ('LOC-AGW1', 'Location', $2, 'Active', 'system')",
		`{"code":"AGS1","name":"Aged Store One","type":"Store"}`, `{"code":"AGW1","name":"Aged Warehouse","type":"Warehouse"}`); err != nil {
		t.Fatalf("locations: %v", err)
	}
	for sku, cat := range map[string]string{"AG-OLD": "Tees", "AG-NEW": "Tees", "AG-SELL": "Tees", "AG-HELD": "Tees", "AG-SOCK": "Socks"} {
		insert("Item", "Active", 400, map[string]interface{}{"code": sku, "category": cat})
	}
	// AG-OLD: received 120 days ago, two sold since - aged and weak.
	move("AGS1", "AG-OLD", "GRN", 50, 120)
	move("AGS1", "AG-OLD", "POSInvoice", -2, 10)
	stock("AGS1", "AG-OLD", 48)
	// AG-NEW: received 20 days ago.
	move("AGS1", "AG-NEW", "GRN", 30, 20)
	stock("AGS1", "AG-NEW", 30)
	// AG-SELL: old, but 20 of 50 sold in the last 60 days.
	move("AGS1", "AG-SELL", "GRN", 50, 120)
	move("AGS1", "AG-SELL", "POSInvoice", -20, 15)
	stock("AGS1", "AG-SELL", 30)
	// AG-HELD: a Scheduled plan for every store names it.
	move("AGS1", "AG-HELD", "GRN", 40, 200)
	stock("AGS1", "AG-HELD", 40)
	// AG-SOCK: a Draft plan for this store names its category.
	move("AGS1", "AG-SOCK", "GRN", 40, 200)
	stock("AGS1", "AG-SOCK", 40)
	// The same old item at a warehouse and at a store the person cannot work at.
	move("AGW1", "AG-OLD", "GRN", 50, 300)
	stock("AGW1", "AG-OLD", 50)
	move("AGS2", "AG-OLD", "GRN", 50, 300)
	stock("AGS2", "AG-OLD", 50)

	today := BusinessToday()
	day, _ := time.Parse("2006-01-02", today)
	future, past := day.AddDate(0, 0, 20).Format("2006-01-02"), day.AddDate(0, 0, -5).Format("2006-01-02")
	insert("MarkdownPlan", "Scheduled", 5, map[string]interface{}{"name": "held", "items": "AG-HELD", "percent_off": 10, "start_date": today, "end_date": future, "status": "Scheduled"})
	insert("MarkdownPlan", "Draft", 5, map[string]interface{}{"name": "socks", "category": "Socks", "percent_off": 10, "start_date": today, "end_date": future, "stores": "LOC-AGS1", "status": "Draft"})
	insert("MarkdownPlan", "Scheduled", 40, map[string]interface{}{"name": "over", "items": "AG-OLD", "percent_off": 10, "start_date": past, "end_date": past, "status": "Scheduled"})

	access := StoreAccess{Home: "AGS1", Stores: map[string]bool{"AGS1": true, "AGW1": true}}
	res, err := DraftAgedStockMarkdowns(tenantID, "system", access)
	if err != nil {
		t.Fatalf("DraftAgedStockMarkdowns: %v", err)
	}
	if len(res.Drafts) != 1 || res.Drafts[0].Items != 1 || res.Drafts[0].Store != "Aged Store One" || res.Covered != 2 || res.Days != 90 || res.Percent != 20 {
		t.Fatalf("want one draft for Aged Store One with AG-OLD only, two items already held: %+v", res)
	}
	var raw []byte
	var status string
	if err := db.DB.QueryRow("SELECT data, status FROM "+schema+".documents WHERE id = $1", res.Drafts[0].ID).Scan(&raw, &status); err != nil {
		t.Fatalf("read the draft: %v", err)
	}
	var plan map[string]interface{}
	_ = json.Unmarshal(raw, &plan)
	tomorrow := day.AddDate(0, 0, 1)
	if status != "Draft" || plan["items"] != "AG-OLD" || plan["stores"] != "LOC-AGS1" || plan["percent_off"] != 20.0 || plan["status"] != "Draft" ||
		plan["start_date"] != tomorrow.Format("2006-01-02") || plan["end_date"] != tomorrow.AddDate(0, 0, 29).Format("2006-01-02") || plan["source"] != AgedMarkdownSource {
		t.Fatalf("the draft is not the plan the merchandiser should find: %s %v", status, plan)
	}
	if err := ValidateMarkdownPlan(plan); err != nil {
		t.Fatalf("the draft does not pass the plan's own save check: %v", err)
	}

	again, err := DraftAgedStockMarkdowns(tenantID, "system", access)
	if err != nil || len(again.Drafts) != 0 || again.Covered != 3 {
		t.Fatalf("a second press drafted again: %+v %v", again, err)
	}

	if err := SetSetting(tenantID, SettingAgedMarkdownDrafts, "false", "system"); err != nil {
		t.Fatalf("switch off: %v", err)
	}
	if _, err := DraftAgedStockMarkdowns(tenantID, "system", access); err != ErrAgedMarkdownOff {
		t.Fatalf("switched off, want ErrAgedMarkdownOff, got %v", err)
	}
}
