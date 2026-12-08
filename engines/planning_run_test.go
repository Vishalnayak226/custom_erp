package engines

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

// Ask 331 (items 323.15, 323.12, 323.11): the planning run and its approval
// on a provisioned throwaway client, against the blueprint's section 9
// scenarios. Each scenario is named where it is checked.
func TestPlanningRunScenarios(t *testing.T) {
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
	doc := func(id, doctype, status string, data map[string]interface{}) {
		t.Helper()
		raw, _ := json.Marshal(data)
		exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, $2, $3, $4, 'system')", id, doctype, raw, status)
	}
	const (
		wh, s1, s2, s3, s4 = "PL-WH", "PL-S1", "PL-S2", "PL-S3", "PL-S4"
		x1, wx             = "PL-X1", "PL-WX" // the other legal entity
	)
	loc := func(id, typ, entity string) {
		doc(id, "Location", "Active", map[string]interface{}{"code": id, "name": id, "type": typ, "city": "Pune",
			"state": "Maharashtra", "legal_entity": entity})
	}
	loc(wh, "Warehouse", "E1")
	loc(s1, "Store", "E1")
	loc(s2, "Store", "E1")
	loc(s3, "Store", "E1")
	loc(s4, "Store", "E1")
	loc(x1, "Store", "E2")
	loc(wx, "Warehouse", "E2")
	for _, sku := range []string{"PA", "PB"} {
		doc("ITEM-"+sku, "Item", "Active", map[string]interface{}{"code": sku, "name": "Item " + sku, "standard_cost": 1000, "default_vendor": "V1"})
	}
	ledgerN := 0
	// stock writes a stock row; ledger is what the stock ledger sums to
	// (equal to on hand unless a test wants the two to differ).
	stock := func(sku, at string, avail, qc, reserved, ledger float64) {
		t.Helper()
		exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available, qc_hold, reserved) VALUES ($1, $2, $3, $4, $5, $6)",
			sku, at, avail+qc+reserved, avail, qc, reserved)
		if ledger != 0 {
			ledgerN++
			doc(fmt.Sprintf("SLE-PL-%d", ledgerN), "StockLedgerEntry", "Posted", map[string]interface{}{"item_id": sku, "warehouse_id": at, "qty": ledger})
		}
	}
	rpc := func(sku, at string, safety, max int) {
		doc("RPC-"+sku+"-"+at, "ReorderPointConfig", "Active", map[string]interface{}{"item": sku, "location_code": at,
			"safety_stock_qty": safety, "max_stock_qty": max})
	}

	stock("PA", s1, 1, 0, 0, 1)
	rpc("PA", s1, 5, 10) // S1 needs 10 - 1 = 9
	// Scenario 10: book 5, ledger 3 - PB is held at S1, its need with it.
	stock("PB", s1, 5, 0, 0, 3)
	rpc("PB", s1, 5, 10)
	// Scenarios 1 and 11: S2 holds 40, of which 30 wait on QC and 8 are
	// reserved for a sale - only 2 may be given, and the reserved sale's
	// line is not a back order on top of the reservation.
	stock("PA", s2, 2, 30, 8, 40)
	doc("SOL-PL-1", "SalesOrderLine", "Reserved", map[string]interface{}{"sku": "PA", "location_code": s2, "qty": 8})
	stock("PA", wh, 100, 0, 0, 100)
	// Scenario 2: S3 has a PO for 8 with 3 received, and a transfer of 4
	// with 1 received - 5 + 3 = 8 is still coming.
	stock("PA", s3, 0, 0, 0, 0)
	rpc("PA", s3, 10, 20) // position 8 < 10: needs 20 - 8 = 12
	today := BusinessToday()
	doc("PO-PL-1", "PurchaseOrder", "Partially Received", map[string]interface{}{"target_warehouse": s3, "expected_delivery_date": today,
		"items": `[{"sku":"PA","qty":8}]`})
	doc("GRN-PL-1", "GRN", "Posted", map[string]interface{}{"po_id": "PO-PL-1", "received_items": `[{"sku":"PA","qty":3,"accepted_qty":3}]`})
	doc("TO-PL-1", "TransferOrder", "Partially Received", map[string]interface{}{"from_warehouse": wh, "to_warehouse": s3,
		"items": `[{"sku":"PA","qty":4}]`, "transfer_balance": `[{"sku":"PA","dispatched":4,"received":1}]`,
		"dispatched_at": time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)})
	// Scenario 10: S4's Unicommerce feed is three days old - the store is held.
	stock("PA", s4, 0, 0, 0, 0)
	rpc("PA", s4, 5, 10)
	exec("INSERT INTO "+schema+".unicommerce_inventory_sync (sku, store_code, quantity, last_synced_at) VALUES ('PA', $1, 0, CURRENT_TIMESTAMP - INTERVAL '3 days')", s4)
	// Scenario 6: the other entity has plenty, aged - none of it may move to E1.
	stock("PA", x1, 50, 0, 0, 50)
	stock("PA", wx, 60, 0, 0, 60)
	// Scenario 4 (323.24): S3 holds 20 PC that last sold 190 days ago - dead
	// stock. S1 wants PC, but the dead pieces go to the exit list, never on
	// a transfer.
	doc("ITEM-PC", "Item", "Active", map[string]interface{}{"code": "PC", "name": "Item PC", "standard_cost": 1000, "default_vendor": "V1"})
	stock("PC", s3, 20, 0, 0, 20)
	rpc("PC", s1, 5, 10)
	exec("INSERT INTO "+schema+".planning_demand_daily (day, sku, location_code, sales, returns, cancels, lost) VALUES "+
		"(public.erp_today() - 200, 'PC', $1, 1, 0, 0, 0), (public.erp_today() - 190, 'PC', $1, 1, 0, 0, 0)", s3)
	exec("INSERT INTO " + schema + ".approval_rules (doctype, min_amount, max_amount, required_role) VALUES ('TransferOrder', 0, NULL, 'Store Manager') ON CONFLICT (doctype, min_amount) DO NOTHING")
	if err := SetSetting(tenantID, PlanningFeedMaxAgeSetting, "24", "test"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	lines := func(status string) []PlanningProposal {
		t.Helper()
		list, err := ListPlanningProposals(tenantID, "", status)
		if err != nil {
			t.Fatalf("ListPlanningProposals: %v", err)
		}
		return list
	}
	find := func(list []PlanningProposal, action, from, to, sku string) *PlanningProposal {
		for i := range list {
			p := &list[i]
			if p.Action == action && p.FromLocation == from && p.Location == to && p.Sku == sku {
				return p
			}
		}
		return nil
	}
	describe := func(list []PlanningProposal) string {
		var parts []string
		for _, p := range list {
			parts = append(parts, fmt.Sprintf("%s %s>%s %s %g [%s]", p.Action, p.FromLocation, p.Location, p.Sku, p.SuggestedQty, p.Status))
		}
		return strings.Join(parts, "; ")
	}
	toCount := func(proposalID string) int {
		t.Helper()
		var n int
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE doctype = 'TransferOrder' AND deleted_at IS NULL
			 AND $1 = ANY(string_to_array(COALESCE(data->>'source_proposal_ids', ''), ','))`, schema), proposalID).Scan(&n); err != nil {
			t.Fatalf("count transfers: %v", err)
		}
		return n
	}

	run, err := RunPlanning(tenantID, "planner", true)
	if err != nil {
		t.Fatalf("RunPlanning: %v", err)
	}
	if run.Status != "Done" {
		t.Fatalf("run status %q (%s)", run.Status, run.Error)
	}
	first := lines(ProposalOpen)

	t.Run("Open lists exactly the lines still to decide (323.13)", func(t *testing.T) {
		open := lines("Open")
		want := len(lines(ProposalOpen)) + len(lines(ProposalReviewed))
		if len(open) != want || want == 0 {
			t.Fatalf("Open lists %d lines, want %d (Proposed + Reviewed)", len(open), want)
		}
		for _, p := range open {
			if !planProposalOpen(p.Status) {
				t.Fatalf("Open lists %s at %s", p.ID, p.Status)
			}
		}
	})

	t.Run("one ledger: reserved and QC stock never given, each donor piece once (scenarios 1, 11)", func(t *testing.T) {
		fromS2 := find(first, ProposalTransfer, s2, s1, "PA")
		fromWH := find(first, ProposalTransfer, wh, s1, "PA")
		if fromS2 == nil || fromWH == nil {
			t.Fatalf("want S1 filled from S2 and the warehouse, got %s", describe(first))
		}
		if fromS2.SuggestedQty != 2 || fromWH.SuggestedQty != 7 {
			t.Fatalf("S1 gets %g from S2 and %g from WH, want 2 and 7 (S2 may give only its 2 cleared, unreserved pieces)",
				fromS2.SuggestedQty, fromWH.SuggestedQty)
		}
		var given float64
		for _, p := range first {
			if p.FromLocation == s2 {
				given += p.SuggestedQty
			}
		}
		if given != 2 {
			t.Fatalf("S2 gives %g in all, want 2", given)
		}
	})

	t.Run("only outstanding firm supply counts (scenario 2)", func(t *testing.T) {
		p := find(first, ProposalTransfer, wh, s3, "PA")
		if p == nil {
			t.Fatalf("want S3 filled from the warehouse, got %s", describe(first))
		}
		pos, _ := p.Trace["position"].(map[string]interface{})
		if fi := numFromInterface(pos["firm_in"]); fi != 8 {
			t.Fatalf("S3 firm in %g, want 8 (5 open on the PO + 3 still in transit)", fi)
		}
		if p.SuggestedQty != 12 {
			t.Fatalf("S3 gets %g, want 12", p.SuggestedQty)
		}
	})

	t.Run("entities stay apart (scenario 6)", func(t *testing.T) {
		for _, p := range first {
			if p.FromLocation == x1 || p.FromLocation == wx || p.Location == x1 || p.Location == wx {
				t.Fatalf("a line crosses into the other entity: %s", describe(first))
			}
		}
	})

	t.Run("dead stock goes to the exit list, never on a transfer (scenario 4, 323.24)", func(t *testing.T) {
		for _, p := range first {
			if p.Sku == "PC" && p.FromLocation == s3 {
				t.Fatalf("dead PC at S3 was offered: %s", describe(first))
			}
		}
		exit, err := StockHealth(tenantID, s3, HealthDead)
		if err != nil {
			t.Fatalf("StockHealth: %v", err)
		}
		if len(exit) != 1 || exit[0].Sku != "PC" || exit[0].Available != 20 || exit[0].Value != 20000 {
			t.Fatalf("S3 exit list %+v, want PC: 20 pieces worth 20000", exit)
		}
		s2rows, err := StockHealth(tenantID, s2, "")
		if err != nil {
			t.Fatalf("StockHealth: %v", err)
		}
		if len(s2rows) != 1 || s2rows[0].Sku != "PA" || s2rows[0].Grade != HealthSlow {
			t.Fatalf("S2 grades %+v, want PA Slow or excess (no forecast demand, no history yet)", s2rows)
		}
	})

	t.Run("a stale feed holds the store, a ledger mismatch holds the item (scenario 10)", func(t *testing.T) {
		for _, p := range first {
			if p.Location == s4 || p.FromLocation == s4 {
				t.Fatalf("held store S4 got a line: %s", describe(first))
			}
			if p.Sku == "PB" {
				t.Fatalf("held item PB got a line: %s", describe(first))
			}
		}
		var storeHeld, itemHeld bool
		for _, e := range run.Exceptions {
			if e.Kind == "held" && e.Location == s4 && e.SKU == "" {
				storeHeld = true
			}
			if e.Kind == "held" && e.Location == s1 && e.SKU == "PB" {
				itemHeld = true
			}
		}
		if !storeHeld || !itemHeld {
			t.Fatalf("exceptions %+v: want S4 held and PB at S1 held", run.Exceptions)
		}
	})

	t.Run("units and value reconcile", func(t *testing.T) {
		var units float64
		for _, p := range first {
			if p.Action == ProposalTransfer {
				units += p.SuggestedQty
			}
			if math.Abs(p.Value-p.SuggestedQty*p.UnitCost) > 0.01 || p.UnitCost != 1000 {
				t.Fatalf("%s: value %g for %g at %g", p.ID, p.Value, p.SuggestedQty, p.UnitCost)
			}
		}
		if units != 21 || run.Counts.TransferUnits != 21 || run.Counts.Transfers != 3 {
			t.Fatalf("transfer units %g, counted %g in %d lines; want 21 in 3", units, run.Counts.TransferUnits, run.Counts.Transfers)
		}
	})

	t.Run("another client cannot approve these lines", func(t *testing.T) {
		otherID, otherSchema := uniqueLifecycleTenant(t)
		defer dropLifecycleTenant(otherID, otherSchema)
		if _, err := ProvisionTenantSchema(otherID, otherSchema, "0.1.0-test"); err != nil {
			t.Fatalf("ProvisionTenantSchema: %v", err)
		}
		p := find(first, ProposalTransfer, wh, s1, "PA")
		res, err := ApprovePlanningProposals(otherID, "intruder", "Admin", PlanningApproveInput{IDs: []string{p.ID}})
		if err != nil {
			t.Fatalf("ApprovePlanningProposals: %v", err)
		}
		if len(res.Approved) != 0 || len(res.Failed) != 1 || !strings.Contains(res.Failed[0].Message, "no such proposal") {
			t.Fatalf("result %+v: want refused as no such proposal", res)
		}
		if toCount(p.ID) != 0 {
			t.Fatalf("a transfer was made from another client's approval")
		}
	})

	t.Run("two approvers at once make one transfer per line", func(t *testing.T) {
		ids := []string{find(first, ProposalTransfer, s2, s1, "PA").ID, find(first, ProposalTransfer, wh, s1, "PA").ID}
		var wg sync.WaitGroup
		results := make([]*PlanningApproveResult, 2)
		errs := make([]error, 2)
		for i := range results {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				results[i], errs[i] = ApprovePlanningProposals(tenantID, fmt.Sprintf("approver%d", i), "Admin", PlanningApproveInput{IDs: ids})
			}(i)
		}
		wg.Wait()
		approved := map[string]int{}
		for i := range results {
			if errs[i] != nil {
				t.Fatalf("approver %d: %v", i, errs[i])
			}
			for _, id := range results[i].Approved {
				approved[id]++
			}
		}
		for _, id := range ids {
			if approved[id] != 1 {
				t.Fatalf("%s approved %d times, want once (results %+v / %+v)", id, approved[id], results[0], results[1])
			}
			if n := toCount(id); n != 1 {
				t.Fatalf("%s is on %d transfers, want 1", id, n)
			}
		}
	})

	t.Run("a retry after a crash takes the transfer already made (scenario 9)", func(t *testing.T) {
		p := find(first, ProposalTransfer, wh, s3, "PA")
		// The crash: the transfer was made, the line never marked.
		made, err := CreateStockRequest(tenantID, "planner", "Admin", "", StockRequestInput{Location: s3, Reason: "Replenishment",
			Origin: PlanningProposalSource, Lines: []StockRequestLineIn{{SKU: "PA", Qty: 12, From: wh}}, SourceIDs: map[string][]string{wh: {p.ID}}})
		if err != nil || len(made.Transfers) != 1 {
			t.Fatalf("CreateStockRequest: %v %+v", err, made)
		}
		res, err := ApprovePlanningProposals(tenantID, "planner", "Admin", PlanningApproveInput{IDs: []string{p.ID}})
		if err != nil {
			t.Fatalf("ApprovePlanningProposals: %v", err)
		}
		if len(res.Approved) != 1 {
			t.Fatalf("result %+v: want the line approved", res)
		}
		if n := toCount(p.ID); n != 1 {
			t.Fatalf("%s is on %d transfers after the retry, want 1", p.ID, n)
		}
		var target, status string
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->>'target_id', ''), status FROM %s.documents WHERE id = $1`, schema), p.ID).
			Scan(&target, &status); err != nil {
			t.Fatalf("read line: %v", err)
		}
		if status != ProposalConverted || target != made.Transfers[0].ID {
			t.Fatalf("line %s points at %q, want Converted to %s", status, target, made.Transfers[0].ID)
		}
	})

	t.Run("the next run does not order again what was approved (scenario 9)", func(t *testing.T) {
		again, err := RunPlanning(tenantID, "planner", true)
		if err != nil || again.Status != "Done" {
			t.Fatalf("second run: %v %+v", err, again)
		}
		for _, p := range lines(ProposalOpen) {
			if p.Sku == "PA" && (p.Location == s1 || p.Location == s3) {
				t.Fatalf("second run proposes %s %s>%s %g again", p.Action, p.FromLocation, p.Location, p.SuggestedQty)
			}
		}
	})

	t.Run("the shared calculation reads the plan's figures (D5)", func(t *testing.T) {
		if got := plannedFiguresAt(tenantID, schema, s1); got != nil {
			t.Fatalf("figures %+v with the nightly run off, want none", got)
		}
		if err := SetSetting(tenantID, PlanningRunEnabledSetting, "true", "test"); err != nil {
			t.Fatalf("SetSetting: %v", err)
		}
		f, ok := plannedFiguresAt(tenantID, schema, s1)["PA"]
		if !ok || f.ReorderAt != 5 || f.Target != 10 || f.Safety != 5 {
			t.Fatalf("S1 PA figures %+v (found %v), want reorder at 5, up to 10, safety 5", f, ok)
		}
	})

	t.Run("daily stock history: rebuilt from an agreeing ledger, snapshot for today (323.4)", func(t *testing.T) {
		const h1 = "PL-H1"
		back := func(id, sku string, qty float64, daysAgo int) {
			raw, _ := json.Marshal(map[string]interface{}{"item_id": sku, "warehouse_id": h1, "qty": qty})
			exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ($1, 'StockLedgerEntry', $2, 'Posted', 'system', CURRENT_TIMESTAMP - make_interval(days => $3))",
				id, raw, daysAgo)
		}
		exec("INSERT INTO "+schema+".inventory_availability (sku, location_code, on_hand, available) VALUES ('PH', $1, 7, 7), ('PM', $1, 9, 9)", h1)
		back("SLE-H-1", "PH", 10, 6)
		back("SLE-H-2", "PH", -3, 1)
		back("SLE-H-3", "PM", 5, 6) // the book says 9: this pair is not rebuilt
		n, err := rebuildDailyPosition(context.Background(), schema, h1, 30)
		if err != nil || n == 0 {
			t.Fatalf("rebuild wrote %d rows: %v", n, err)
		}
		var onHand float64
		var source string
		if err := db.DB.QueryRow("SELECT on_hand::float8, source FROM "+schema+".inventory_daily_position WHERE sku = 'PH' AND location_code = $1 AND day = public.erp_today() - 4", h1).
			Scan(&onHand, &source); err != nil || onHand != 10 || source != "rebuild" {
			t.Fatalf("PH four days ago: %g %q %v, want 10 from the rebuild", onHand, source, err)
		}
		var pm int
		if err := db.DB.QueryRow("SELECT COUNT(*) FROM "+schema+".inventory_daily_position WHERE sku = 'PM' AND location_code = $1", h1).Scan(&pm); err != nil || pm != 0 {
			t.Fatalf("PM has %d rebuilt days (%v), want none: its ledger disagrees with the book", pm, err)
		}
		if again, err := rebuildDailyPosition(context.Background(), schema, h1, 30); err != nil || again != 0 {
			t.Fatalf("a second rebuild wrote %d rows (%v), want 0", again, err)
		}
		if _, err := snapshotDailyPosition(schema); err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		days, err := DailyPosition(tenantID, "PH", h1, 30)
		if err != nil || len(days) == 0 || days[0].Source != "snapshot" || days[0].Available != 7 {
			t.Fatalf("PH history %+v (%v), want today's snapshot of 7 first", days, err)
		}
	})

	t.Run("planning KPIs: decided lines, orders on time, the exit list's value (323.14)", func(t *testing.T) {
		// One order filled a day before its promise, one never filled.
		doc("SO-PL-K1", "SalesOrder", "Confirmed", map[string]interface{}{"promise_date": time.Now().AddDate(0, 0, -3).Format("2006-01-02")})
		doc("SO-PL-K2", "SalesOrder", "Confirmed", map[string]interface{}{"promise_date": time.Now().AddDate(0, 0, -2).Format("2006-01-02")})
		exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ('LB-PL-K1', 'LogisticsBooking', $1, 'Booked', 'system', CURRENT_TIMESTAMP - INTERVAL '4 days')",
			`{"order_id":"SO-PL-K1"}`)
		kpis, err := PlanningKPIs(tenantID, "", 30)
		if err != nil {
			t.Fatalf("PlanningKPIs: %v", err)
		}
		get := func(rows []PlanningKPIRow, name string) PlanningKPIRow {
			for _, r := range rows {
				if r.KPI == name {
					return r
				}
			}
			t.Fatalf("no KPI %q in %+v", name, rows)
			return PlanningKPIRow{}
		}
		val := func(r PlanningKPIRow) string {
			if r.Value == nil {
				return "none"
			}
			return fmt.Sprint(*r.Value)
		}
		// Three lines were approved above (two by the racing approvers, one on
		// the retry), none rejected, none changed.
		if r := get(kpis, "Approval rate"); val(r) != "100" || !strings.HasPrefix(r.Basis, "of 3 lines") {
			t.Fatalf("approval %s (%s), want 100 of 3", val(r), r.Basis)
		}
		if r := get(kpis, "Reject rate"); val(r) != "0" {
			t.Fatalf("reject %s, want 0", val(r))
		}
		if r := get(kpis, "Customer orders filled on time"); val(r) != "50" {
			t.Fatalf("orders on time %s (%s), want 50", val(r), r.Basis)
		}
		if r := get(kpis, "Dead or end of life value"); val(r) != "20000" {
			t.Fatalf("dead value %s, want 20000 (PC at S3)", val(r))
		}
		if r := get(kpis, "POs on time against the promised date"); r.Value != nil {
			t.Fatalf("PO on time %s with no receipts, want no value", val(r))
		}
		atS1, err := PlanningKPIs(tenantID, s1, 30)
		if err != nil {
			t.Fatalf("PlanningKPIs S1: %v", err)
		}
		if r := get(atS1, "Approval rate"); !strings.HasPrefix(r.Basis, "of 2 lines") || r.Location != s1 {
			t.Fatalf("S1 approval basis %q at %q, want 2 lines at %s", r.Basis, r.Location, s1)
		}
		if r := get(atS1, "Dead or end of life value"); val(r) != "0" {
			t.Fatalf("S1 dead value %s, want 0", val(r))
		}
	})

	t.Run("redistribution outcome: moved pieces against the donor's kept stock (323.26)", func(t *testing.T) {
		// 10 PO moved S2 -> S1 forty days ago; S2 had 30 that day, so kept 20.
		// In the 30 days after, S1 sold 6 (60%) and S2 sold 4 of its 20 (20%):
		// a lift of 40 points. S1's sale on day 35 is outside the window, and a
		// move ten days old has not finished its window yet.
		at := func(daysAgo int) string { return time.Now().AddDate(0, 0, -daysAgo).UTC().Format(time.RFC3339) }
		move := func(id string, daysAgo int) {
			doc(id, "SupplyProposal", ProposalConverted, map[string]interface{}{"source": PlanningProposalSource, "action": ProposalTransfer,
				"location": s1, "from_location": s2, "sku": "PO", "suggested_qty": 10, "approved_qty": 10, "decided_at": at(daysAgo)})
		}
		move("SP-PL-OUT1", 40)
		move("SP-PL-OUT2", 10)
		exec("INSERT INTO "+schema+".inventory_daily_position (day, sku, location_code, on_hand, available, stockout, source) "+
			"VALUES (public.erp_today() - 40, 'PO', $1, 30, 30, false, 'snapshot')", s2)
		exec("INSERT INTO "+schema+".planning_demand_daily (day, sku, location_code, sales, returns, cancels, lost) VALUES "+
			"(public.erp_today() - 38, 'PO', $1, 6, 0, 0, 0), (public.erp_today() - 5, 'PO', $1, 2, 0, 0, 0), "+
			"(public.erp_today() - 30, 'PO', $2, 4, 0, 0, 0)", s1, s2)
		rows, err := RedistributionOutcome(tenantID, "", 30, 0)
		if err != nil {
			t.Fatalf("RedistributionOutcome: %v", err)
		}
		pct := func(v *float64) string {
			if v == nil {
				return "none"
			}
			return fmt.Sprint(*v)
		}
		if len(rows) != 2 || rows[1].Sku != "PO" || rows[1].Location != s1 || rows[1].FromLocation != s2 {
			t.Fatalf("outcome rows %+v, want the total and the 40-day move only", rows)
		}
		r := rows[1]
		if r.Moved != 10 || r.Sold != 6 || r.DonorKept != 20 || r.DonorSold != 4 ||
			pct(r.SellThrough) != "60" || pct(r.DonorThrough) != "20" || pct(r.Lift) != "40" {
			t.Fatalf("move %+v sell-through %s donor %s lift %s, want 6/10, 4/20, +40", r, pct(r.SellThrough), pct(r.DonorThrough), pct(r.Lift))
		}
		if pct(rows[0].Lift) != "40" || rows[0].Moved != 10 {
			t.Fatalf("total %+v lift %s, want 10 moved and +40", rows[0], pct(rows[0].Lift))
		}
		if other, err := RedistributionOutcome(tenantID, s3, 30, 0); err != nil || len(other) != 1 || other[0].Lift != nil {
			t.Fatalf("S3 outcome %+v (%v), want only an empty total", other, err)
		}
	})
}

// allocate never promises a donor's piece twice, and fills the earliest tier
// first.
func TestPlanningAllocateNeverOverAllocates(t *testing.T) {
	needs := []allocNeed{
		{Loc: "A", SKU: "X", Tier: planTierTarget, Qty: 5, Cover: 1, MaxLane: 7, UnitCost: 1000},
		{Loc: "B", SKU: "X", Tier: 0, Qty: 4, Cover: 2, MaxLane: 7, UnitCost: 1000},
	}
	donors := []allocDonor{{Loc: "D", SKU: "X", Spare: 6, Aged: true}, {Loc: "E", SKU: "X", Spare: 3, Entity: "OTHER"}}
	needs[0].Entity, needs[1].Entity, donors[0].Entity = "E1", "E1", "E1"
	moves, left := allocate(needs, donors, func(from, to string) (float64, float64, float64, bool) { return 1, 10, 5, true })
	given := map[string]float64{}
	got := map[string]float64{}
	for _, m := range moves {
		given[m.From] += m.Qty
		got[m.To] += m.Qty
	}
	if given["D"] != 6 || given["E"] != 0 {
		t.Fatalf("given %v: want D's 6 and nothing across entities", given)
	}
	if got["B"] != 4 || got["A"] != 2 || left["A|X"][planTierTarget] != 3 {
		t.Fatalf("B got %g, A got %g with %v left; want 4, 2 and 3 left", got["B"], got["A"], left["A|X"])
	}
}

// At the Default level a series is planned exactly like the old reorder
// point: rate x lead + safety, refilled to it.
func TestPlanningSeriesMatchesOldReorderPoint(t *testing.T) {
	out := planSeries(seriesIn{Policy: ResolvedPolicy{Level: "Default", SafetyQty: 4}, Rate: 2,
		Lead: planLead{Days: 7}, OnHand: 10, Available: 10})
	if out.ReorderAt != 18 || out.Target != 18 || out.Need != 8 {
		t.Fatalf("reorder at %g, target %g, need %g; want 18, 18, 8", out.ReorderAt, out.Target, out.Need)
	}
	if out.Spare != 0 {
		t.Fatalf("a needing series has spare %g", out.Spare)
	}
}
