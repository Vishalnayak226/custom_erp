package engines

import (
	"encoding/json"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// Item 496.7: "what needs me today" rows in the task inbox. Each queue counts
// only what is really waiting (a GRN under a day old, a posted step, a Draft
// PO, a matched bank line or a closed till does not count), a viewer sees
// only the queues their role may read and only their own stores' rows, and a
// client-wide queue (bank lines) only a viewer of every store sees.
func TestTodayQueuesInTheTaskInbox(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	defer forgetTodayFacts(tenantID)
	insert := func(id, doctype, status string, daysAgo int, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ($1, $2, $3, $4, 'system', now() - make_interval(days => $5))",
			id, doctype, raw, status, daysAgo); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	stock := func(sku, loc string, onHand, avail float64) {
		t.Helper()
		if _, err := db.DB.Exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ($1, $2, $3, $4)", sku, loc, onHand, avail); err != nil {
			t.Fatalf("stock %s %s: %v", sku, loc, err)
		}
	}

	insert("TD-GRN-1", "GRN", "Draft", 2, map[string]interface{}{"flow": "steps", "grn_step": "Received", "location": "S1"})
	insert("TD-GRN-2", "GRN", "Draft", 3, map[string]interface{}{"flow": "steps", "grn_step": "Priced", "location": "S2"})
	insert("TD-GRN-NEW", "GRN", "Draft", 0, map[string]interface{}{"flow": "steps", "grn_step": "Received", "location": "S1"})
	insert("TD-GRN-POSTED", "GRN", "Posted", 5, map[string]interface{}{"flow": "steps", "grn_step": "Posted", "location": "S1"})
	insert("TD-PO-1", "PurchaseOrder", "Approved", 30, map[string]interface{}{"location": "S1", "expected_delivery_date": "2026-01-01"})
	insert("TD-PO-DRAFT", "PurchaseOrder", "Draft", 30, map[string]interface{}{"location": "S1", "expected_delivery_date": "2026-01-01"})
	insert("TD-PO-LATER", "PurchaseOrder", "Approved", 1, map[string]interface{}{"location": "S1", "expected_delivery_date": "2099-01-01"})
	insert("TD-BANK-1", "BankStatementLine", "Active", 10, map[string]interface{}{"bank_account": "HDFC-01", "txn_date": "2026-01-01", "amount": 500})
	insert("TD-BANK-2", "BankStatementLine", "Active", 10, map[string]interface{}{"bank_account": "HDFC-01", "txn_date": "2026-01-01", "match_status": "Matched"})
	insert("TD-TILL-1", "POSSession", "Open", 2, map[string]interface{}{"location": "S1", "cashier": "cashier1"})
	insert("TD-TILL-2", "POSSession", "Closed", 2, map[string]interface{}{"location": "S1", "cashier": "cashier2"})
	stock("TD-NEG", "S1", -3, -3)
	// A top seller at S1 (sold there this month) that S1 has none of and S2 has.
	insert("TD-CART-1", "POSCart", "Paid", 2, map[string]interface{}{"location": "S1", "items": []interface{}{map[string]interface{}{"sku": "TD-TOP", "qty": 5}}})
	stock("TD-TOP", "S1", 0, 0)
	stock("TD-TOP", "S2", 7, 7)
	// S1 keeps bins and has 10 units of TD-BIN in none of them; S2 keeps no bins.
	insert("TD-BIN-A", "Bin", "Active", 30, map[string]interface{}{"location": "S1", "code": "A-01"})
	stock("TD-BIN", "S1", 10, 10)

	all := TodayScope{GRN: true, Putaway: true, Planning: true, PO: true, Bank: true, Till: true}
	rows := func(scope TodayScope, access StoreAccess) map[string]TaskInboxItem {
		t.Helper()
		forgetTodayFacts(tenantID)
		items, errs, err := TodayInboxItems(tenantID, scope, access)
		if err != nil || len(errs) > 0 {
			t.Fatalf("TodayInboxItems: %v %v", err, errs)
		}
		out := map[string]TaskInboxItem{}
		for _, it := range items {
			if it.Source != "Today" || it.View == "" || it.NextStep == "" {
				t.Fatalf("row without its source, screen or next step: %+v", it)
			}
			out[it.Queue] = it
		}
		return out
	}

	got := rows(all, StoreAccess{All: true})
	want := map[string]int{"grn_waiting": 2, "po_late": 1, "bank_unmatched": 1, "till_open": 1, "stock_negative": 1, "top_seller_out": 1, "putaway": 1}
	for q, n := range want {
		if got[q].Count != n {
			t.Errorf("%s: %d, want %d (%+v)", q, got[q].Count, n, got[q])
		}
	}
	if len(got) != len(want) {
		t.Errorf("queues: %v", got)
	}
	if r := got["top_seller_out"].Reason; !strings.Contains(r, "TD-TOP at S1 (S2 has 7)") {
		t.Errorf("top seller reason: %q", r)
	}
	if r := got["putaway"].Reason; !strings.Contains(r, "TD-BIN (10)") {
		t.Errorf("put-away reason: %q", r)
	}
	if r := got["grn_waiting"].Reason; !strings.HasPrefix(r, "TD-GRN-2, TD-GRN-1") {
		t.Errorf("GRNs oldest first: %q", r)
	}

	// A viewer of store S2 only: S2's GRN; nothing of S1's, and no bank lines.
	s2 := rows(all, StoreAccess{Home: "S2", Stores: map[string]bool{"S2": true}})
	if len(s2) != 1 || s2["grn_waiting"].Count != 1 || !strings.Contains(s2["grn_waiting"].Reason, "TD-GRN-2") {
		t.Fatalf("S2 viewer: %+v", s2)
	}
	// A role that may read only purchase orders sees only that queue.
	po := rows(TodayScope{PO: true}, StoreAccess{All: true})
	if len(po) != 1 || po["po_late"].Count != 1 {
		t.Fatalf("PO-only viewer: %+v", po)
	}
	if none, _, _ := TodayInboxItems(tenantID, TodayScope{}, StoreAccess{All: true}); len(none) != 0 {
		t.Fatalf("no scope, still rows: %+v", none)
	}
}
