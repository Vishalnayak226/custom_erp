package engines

import (
	"encoding/json"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// 397.1 - renaming a saved tier moves the name everywhere it is the key:
// the rule, customers (any case), offers, every segment version and journey
// rules. A clash, a bad number or a gone tier changes nothing. Own
// throwaway tenant.
func TestLoyaltyTierRename397(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	for _, r := range []LoyaltyTierRule{{Tier: "Bronze", MinSpend: 0, EarnMultiplier: 1}, {Tier: "Gold", MinSpend: 20000, EarnMultiplier: 2}} {
		if err := SaveLoyaltyTierRule(tenantID, r); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM ` + schema + `.loyalty_tier_rules WHERE tier NOT IN ('Bronze', 'Gold')`)
	tierID := func(name string) int {
		t.Helper()
		var id int
		if err := db.DB.QueryRow(`SELECT id FROM `+schema+`.loyalty_tier_rules WHERE tier = $1`, name).Scan(&id); err != nil {
			t.Fatalf("tier %s: %v", name, err)
		}
		return id
	}
	goldID, bronzeID := tierID("Gold"), tierID("Bronze")

	doc := func(id, doctype string, data map[string]interface{}) {
		raw, _ := json.Marshal(data)
		exec(`INSERT INTO `+schema+`.documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, 'Active', 'tester')`, id, doctype, raw)
	}
	c1, c2, c3, offer := "T397-C1-"+schema, "T397-C2-"+schema, "T397-C3-"+schema, "T397-OF-"+schema
	doc(c1, "Customer", map[string]interface{}{"name": "A", "loyalty_tier": "Gold"})
	doc(c2, "Customer", map[string]interface{}{"name": "B", "loyalty_tier": "gold"})
	doc(c3, "Customer", map[string]interface{}{"name": "C", "loyalty_tier": "Bronze"})
	doc(offer, "Offer", map[string]interface{}{"name": "Gold 10%", "customer_tier": "Gold", "discount_pct": 10})

	// A segment with two versions, the tier also inside a nested group.
	seg, err := SaveCRMSegment(tenantID, "", "Gold buyers", "", CRMSegmentGroup{Op: "and", Rules: []CRMSegmentRule{{Field: "tier", Cmp: "=", Value: "Gold"}}}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := SaveCRMSegment(tenantID, seg.ID, "Gold buyers", "", CRMSegmentGroup{Op: "and", Rules: []CRMSegmentRule{{Field: "city", Cmp: "=", Value: "Pune"},
		{Group: &CRMSegmentGroup{Op: "or", Rules: []CRMSegmentRule{{Field: "tier", Cmp: "=", Value: "gold"}, {Field: "tier", Cmp: "=", Value: "Bronze"}}}}}}, "tester"); err != nil {
		t.Fatal(err)
	}
	// A journey whose check step tests the tier, as a draft and a published version.
	journey := `{"steps": [{"id": "s1", "type": "check", "rule": {"field": "tier", "cmp": "=", "value": "Gold"}}]}`
	exec(`INSERT INTO `+schema+`.crm_journeys (id, name, draft, created_by) VALUES ('T397-J', 'Gold care', $1, 'tester')`, journey)
	exec(`INSERT INTO `+schema+`.crm_journey_versions (journey_id, version, definition, published_by) VALUES ('T397-J', 1, $1, 'tester')`, journey)

	// A bad number stops the save before the rename.
	if _, err := SaveLoyaltyTierRuleRenamed(tenantID, LoyaltyTierRule{ID: goldID, Tier: "Diamond", MinSpend: 20000, EarnMultiplier: 0}); err == nil {
		t.Fatal("a zero multiplier is refused")
	}
	tierID("Gold")

	rn, err := SaveLoyaltyTierRuleRenamed(tenantID, LoyaltyTierRule{ID: goldID, Tier: " Diamond ", MinSpend: 25000, EarnMultiplier: 2, Benefits: "Lounge", GraceDays: 10})
	if err != nil {
		t.Fatal(err)
	}
	if rn == nil || rn.From != "Gold" || rn.To != "Diamond" || rn.Customers != 2 || rn.Offers != 1 || rn.Rules != 4 {
		t.Fatalf("rename summary: %+v (want Gold to Diamond, 2 customers, 1 offer, 2 segment versions + journey version + draft)", rn)
	}
	if tierID("Diamond") != goldID {
		t.Fatal("the rename keeps the tier's id")
	}
	var minSpend float64
	var benefits string
	var grace int
	if err := db.DB.QueryRow(`SELECT min_spend, benefits, grace_days FROM `+schema+`.loyalty_tier_rules WHERE id = $1`, goldID).Scan(&minSpend, &benefits, &grace); err != nil {
		t.Fatal(err)
	}
	if minSpend != 25000 || benefits != "Lounge" || grace != 10 {
		t.Fatalf("the rest of the row saves with the rename: %v %q %d", minSpend, benefits, grace)
	}
	field := func(id, f string) string {
		t.Helper()
		var v string
		if err := db.DB.QueryRow(`SELECT COALESCE(data->>$2, '') FROM `+schema+`.documents WHERE id = $1`, id, f).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if field(c1, "loyalty_tier") != "Diamond" || field(c2, "loyalty_tier") != "Diamond" || field(c3, "loyalty_tier") != "Bronze" {
		t.Fatalf("customers: %q %q %q", field(c1, "loyalty_tier"), field(c2, "loyalty_tier"), field(c3, "loyalty_tier"))
	}
	if field(offer, "customer_tier") != "Diamond" {
		t.Fatalf("offer: %q", field(offer, "customer_tier"))
	}
	if tier := customerLoyaltyTier(schema, c1); tier != "Diamond" {
		t.Fatalf("the till reads the new name: %q", tier)
	}
	defs := func(q string) string {
		t.Helper()
		rows, err := db.DB.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var all []string
		for rows.Next() {
			var s string
			_ = rows.Scan(&s)
			all = append(all, s)
		}
		return strings.Join(all, "\n")
	}
	for _, q := range []string{
		`SELECT definition::text FROM ` + schema + `.crm_segment_versions WHERE segment_id = '` + seg.ID + `'`,
		`SELECT definition::text FROM ` + schema + `.crm_journey_versions WHERE journey_id = 'T397-J'`,
		`SELECT draft::text FROM ` + schema + `.crm_journeys WHERE id = 'T397-J'`,
	} {
		got := defs(q)
		if strings.Contains(strings.ToLower(got), `"gold"`) || !strings.Contains(got, `"Diamond"`) {
			t.Fatalf("%s\n%s", q, got)
		}
	}
	if got := defs(`SELECT definition::text FROM ` + schema + `.crm_segment_versions WHERE segment_id = '` + seg.ID + `' AND version = 2`); !strings.Contains(got, `"Bronze"`) || !strings.Contains(got, `"Pune"`) {
		t.Fatalf("other rules are left alone: %s", got)
	}
	// The segment still compiles and finds the renamed customers.
	cur, err := GetCRMSegment(tenantID, seg.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := crmCompileSegment(schema, &cur.Definition, 1); err != nil {
		t.Fatal(err)
	}

	// A name another tier has, in any case, is refused and changes nothing.
	if _, err := SaveLoyaltyTierRuleRenamed(tenantID, LoyaltyTierRule{ID: bronzeID, Tier: "diamond", EarnMultiplier: 1}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("a clash is refused: %v", err)
	}
	if tierID("Bronze") != bronzeID || field(c3, "loyalty_tier") != "Bronze" {
		t.Fatal("a refused rename changes nothing")
	}
	// The same name is a plain save; a case-only change renames.
	if rn, err := SaveLoyaltyTierRuleRenamed(tenantID, LoyaltyTierRule{ID: bronzeID, Tier: "Bronze", EarnMultiplier: 1}); err != nil || rn != nil {
		t.Fatalf("same name: %+v %v", rn, err)
	}
	if rn, err := SaveLoyaltyTierRuleRenamed(tenantID, LoyaltyTierRule{ID: goldID, Tier: "DIAMOND", MinSpend: 25000, EarnMultiplier: 2}); err != nil || rn == nil || rn.Customers != 2 {
		t.Fatalf("case-only rename: %+v %v", rn, err)
	}
	// A tier deleted meanwhile is reported, not recreated under its id.
	if _, err := SaveLoyaltyTierRuleRenamed(tenantID, LoyaltyTierRule{ID: 999999, Tier: "Ghost", EarnMultiplier: 1}); err == nil {
		t.Fatal("a gone tier is reported")
	}
}
