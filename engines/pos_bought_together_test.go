package engines

import (
	"encoding/json"
	"testing"

	"wholeops_erp/db"
)

// Item 496.10: items on the same paid bills are offered together, counted
// per store group (a cluster's stores add up, a store with no cluster stands
// alone), only from three bills up, never from a cancelled or unpaid bill;
// lines stored as a JSON string count too. A known customer's recent bills
// carry their item names and the till names their favourite category. The
// till-suggestions switch turns both off.
func TestBoughtTogetherAtTheTill(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	defer forgetPOSPairs(tenantID)
	n := 0
	insert := func(doctype, status string, data map[string]interface{}) string {
		t.Helper()
		n++
		id := NewDocID("BTT")
		raw, _ := json.Marshal(data)
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ($1, $2, $3, $4, 'system', now() - make_interval(days => $5))",
			id, doctype, raw, status, n%20); err != nil {
			t.Fatalf("insert %s #%d: %v", doctype, n, err)
		}
		return id
	}
	lines := func(skus ...string) []interface{} {
		out := []interface{}{}
		for _, s := range skus {
			out = append(out, map[string]interface{}{"sku": s, "qty": 1})
		}
		return out
	}
	bill := func(store, customer string, skus ...string) {
		insert("POSCart", "Paid", map[string]interface{}{"location": store, "customer_id": customer, "items": lines(skus...)})
	}
	insert("Location", "Active", map[string]interface{}{"code": "BT1", "name": "North One", "store_cluster": "North"})
	insert("Location", "Active", map[string]interface{}{"code": "BT2", "name": "North Two", "store_cluster": "North"})
	insert("Location", "Active", map[string]interface{}{"code": "BT3", "name": "Alone"})
	for sku, v := range map[string][2]string{"BT-A": {"Tee", "Tees"}, "BT-B": {"Socks", "Socks"}, "BT-C": {"Cap", "Caps"}, "BT-D": {"Belt", "Belts"}} {
		insert("Item", "Active", map[string]interface{}{"code": sku, "name": v[0], "category": v[1]})
	}
	// A with B: twice at BT1 and once at BT2 - three bills in the North group.
	bill("BT1", "", "BT-A", "BT-B")
	bill("BT1", "", "BT-A", "BT-B")
	bill("BT2", "", "BT-A", "BT-B")
	// A with C: two paid bills, one cancelled, one not paid - two count.
	bill("BT1", "", "BT-A", "BT-C")
	bill("BT1", "", "BT-A", "BT-C")
	insert("POSCart", "Paid", map[string]interface{}{"location": "BT1", "items": lines("BT-A", "BT-C"), "bill_cancelled": "true"})
	insert("POSCart", "Draft", map[string]interface{}{"location": "BT1", "items": lines("BT-A", "BT-C")})
	// A with D at the store with no cluster; one bill keeps its lines as a JSON string.
	bill("BT3", "", "BT-A", "BT-D")
	bill("BT3", "", "BT-A", "BT-D")
	raw, _ := json.Marshal(lines("BT-A", "BT-D"))
	insert("POSCart", "Paid", map[string]interface{}{"location": "BT3", "items": string(raw)})

	if set := posPairsFor(tenantID, false); set == nil {
		t.Fatal("the day's count did not run")
	}
	chips := BoughtTogether(tenantID, "BT2", "BT-A")
	if len(chips) != 1 || chips[0].SKU != "BT-B" || chips[0].Bills != 3 || chips[0].Name != "Socks" {
		t.Fatalf("North group, A: want B on 3 bills only (C has two counted bills, D is another group's): %+v", chips)
	}
	if chips := BoughtTogether(tenantID, "bt3", "BT-A"); len(chips) != 1 || chips[0].SKU != "BT-D" {
		t.Fatalf("the store with no cluster, A: want D (one bill's lines are a JSON string): %+v", chips)
	}
	if chips := BoughtTogether(tenantID, "BT1", "BT-C"); len(chips) != 0 {
		t.Fatalf("C: want nothing: %+v", chips)
	}

	// Know the customer: two Tees and a pair of Socks over two bills.
	bill("BT1", "BT-CUST", "BT-A", "BT-B")
	bill("BT1", "BT-CUST", "BT-A")
	ctx, err := TillCustomerContextFor(tenantID, "BT-CUST")
	if err != nil {
		t.Fatalf("TillCustomerContextFor: %v", err)
	}
	if ctx.FavouriteCategory != "Tees" || len(ctx.RecentBills) != 2 || len(ctx.RecentBills[0].Items) == 0 {
		t.Fatalf("want Tees as the favourite and item names on both bills: %+v", ctx)
	}
	names := map[string]bool{}
	for _, b := range ctx.RecentBills {
		for _, it := range b.Items {
			names[it] = true
		}
	}
	if !names["Tee"] || !names["Socks"] {
		t.Fatalf("item names on the recent bills: %+v", ctx.RecentBills)
	}

	if err := SetSetting(tenantID, SettingPOSSuggest, "false", "system"); err != nil {
		t.Fatalf("switch off: %v", err)
	}
	if chips := BoughtTogether(tenantID, "BT2", "BT-A"); len(chips) != 0 {
		t.Fatalf("suggestions off, still chips: %+v", chips)
	}
	if ctx, err := TillCustomerContextFor(tenantID, "BT-CUST"); err != nil || ctx.FavouriteCategory != "" || len(ctx.RecentBills[0].Items) != 0 {
		t.Fatalf("suggestions off, still the customer's taste: %+v %v", ctx, err)
	}
}
