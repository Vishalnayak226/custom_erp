package engines

import (
	"testing"
	"time"

	"wholeops_erp/db"
)

// Ask 343 (332.12-332.14): Best Score, the store scorecard and the hop report.
// The tests reuse the hop harness (T332-* rows, cleaned before and after) and
// add stores with PINs: N1 and N2 at the order's PIN, W 100 away, F far.

var score343Settings = []string{SettingScoreDistance, SettingScoreStock, SettingScoreWorkload, SettingScoreParcels,
	SettingScorecardRejectPct, SettingScorecardDays, SettingScorecardMinTasks}

const addr343 = "1 Test Road, Bengaluru 560001"

func newScore343(t *testing.T, strategy string) *hop332 {
	t.Helper()
	h := newHop332(t)
	clear := func() {
		for _, k := range score343Settings {
			db.DB.Exec("DELETE FROM "+h.schema+".system_settings WHERE key = $1", k)
			settingsCacheMu.Lock()
			delete(settingsCache, settingsCacheKey(h.schema, k))
			settingsCacheMu.Unlock()
		}
	}
	clear()
	t.Cleanup(clear)
	if strategy != "" {
		t14631Doc(t, h.schema, "T332-RULE343", "AllocationRule", "Active", map[string]interface{}{
			"code": "T332-RULE343", "rule_name": "t343", "strategy": strategy, "priority": -2000, "channel": "", "status": "Active"})
	}
	for code, pin := range map[string]string{"T332-N1": "560001", "T332-N2": "560001", "T332-W": "560101", "T332-F": "110001"} {
		t14631Doc(t, h.schema, code, "Location", "Active", map[string]interface{}{
			"code": code, "name": code, "type": "Store", "status": "Active", "pincode": pin})
	}
	return h
}

func plan343(t *testing.T, h *hop332, noSplit bool, lines ...SalesOrderLineInput) *AllocationPlan {
	t.Helper()
	p, err := resolveAllocationPlanFor(h.tenant, "", addr343, lines, nil, noSplit)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	return p
}

func wantPlan343(t *testing.T, p *AllocationPlan, strategy string, split bool, locs ...string) {
	t.Helper()
	if p == nil {
		t.Fatalf("no plan, want %v by %s", locs, strategy)
	}
	if p.Strategy != strategy || p.Split != split || len(p.LineLocations) != len(locs) {
		t.Fatalf("plan %+v, want %v by %s split=%v", p, locs, strategy, split)
	}
	for i := range locs {
		if p.LineLocations[i] != locs[i] {
			t.Fatalf("plan %+v, want %v", p, locs)
		}
	}
}

func task343(t *testing.T, h *hop332, loc, status string, extra map[string]interface{}) string {
	t.Helper()
	id := h.id("FT")
	d := map[string]interface{}{"code": id, "order_id": h.id("SO"), "location_code": loc, "status": status}
	for k, v := range extra {
		d[k] = v
	}
	t14631Doc(t, h.schema, id, "FulfillmentTask", status, d)
	return id
}

// 332.12: Best Score weighs distance, stock depth, workload and parcels.
func TestBestScore343(t *testing.T) {
	h := newScore343(t, StrategyBestScore)
	line := func(sku string) SalesOrderLineInput { return SalesOrderLineInput{SKU: sku, Qty: 1} }

	// Distance beats depth: F holds more but is far.
	h.stock("T332-SKA", "T332-F", 20)
	h.stock("T332-SKA", "T332-N1", 10)
	wantPlan343(t, plan343(t, h, false, line("T332-SKA")), StrategyBestScore, false, "T332-N1")

	// W holds both lines 100 away; N1 and N2 hold one each at the order's PIN.
	// Defaults: W costs 40 + 2, the split 2 + 30, so the split wins.
	h.stock("T332-SKB1", "T332-W", 10)
	h.stock("T332-SKB2", "T332-W", 10)
	h.stock("T332-SKB1", "T332-N1", 10)
	h.stock("T332-SKB2", "T332-N2", 10)
	both := []SalesOrderLineInput{line("T332-SKB1"), line("T332-SKB2")}
	wantPlan343(t, plan343(t, h, false, both...), StrategyBestScore, true, "T332-N1", "T332-N2")

	// One parcel only: W.
	wantPlan343(t, plan343(t, h, true, both...), StrategyBestScore, false, "T332-W", "T332-W")

	// A dearer extra parcel keeps the order in one store.
	h.set(SettingScoreParcels, "50")
	wantPlan343(t, plan343(t, h, false, both...), StrategyBestScore, false, "T332-W", "T332-W")

	// Every weight 0: all plans tie, and fewer parcels wins.
	for _, k := range []string{SettingScoreDistance, SettingScoreStock, SettingScoreWorkload, SettingScoreParcels} {
		h.set(k, "0")
	}
	wantPlan343(t, plan343(t, h, false, both...), StrategyBestScore, false, "T332-W", "T332-W")
	h.set(SettingScoreDistance, "40")
	h.set(SettingScoreParcels, "30")

	// Workload: two open tasks at N1 make N2 the cheaper of two equal stores.
	h.stock("T332-SKC", "T332-N1", 10)
	h.stock("T332-SKC", "T332-N2", 10)
	wantPlan343(t, plan343(t, h, false, line("T332-SKC")), StrategyBestScore, false, "T332-N1")
	h.set(SettingScoreWorkload, "10")
	task343(t, h, "T332-N1", "Pending", nil)
	task343(t, h, "T332-N1", "Picking", nil)
	wantPlan343(t, plan343(t, h, false, line("T332-SKC")), StrategyBestScore, false, "T332-N2")

	// No single store and one parcel only: Best Score falls through to the
	// next rule (Highest ATS), which cannot place it either.
	h.stock("T332-SKD1", "T332-N1", 10)
	h.stock("T332-SKD2", "T332-N2", 10)
	split := []SalesOrderLineInput{line("T332-SKD1"), line("T332-SKD2")}
	if p := plan343(t, h, true, split...); p != nil {
		t.Fatalf("one parcel only with no single store: got %+v, want no plan", p)
	}
	wantPlan343(t, plan343(t, h, false, split...), StrategyBestScore, true, "T332-N1", "T332-N2")
}

// 332.12: a Split Shipment plan for a one-parcel order falls through to the
// next rule instead of holding the order.
func TestSplitShipmentNoSplitFallsThrough343(t *testing.T) {
	h := newScore343(t, "Split Shipment")
	h.stock("T332-SKS1", "T332-W", 10)
	h.stock("T332-SKS2", "T332-W", 10)
	h.stock("T332-SKS1", "T332-N1", 20)
	h.stock("T332-SKS2", "T332-N2", 20)
	lines := []SalesOrderLineInput{{SKU: "T332-SKS1", Qty: 1}, {SKU: "T332-SKS2", Qty: 1}}
	wantPlan343(t, plan343(t, h, false, lines...), "Split Shipment", true, "T332-N1", "T332-N2")
	wantPlan343(t, plan343(t, h, true, lines...), "Highest ATS", false, "T332-W", "T332-W")
}

// 332.12: a cancelled order's task is not work (Lowest Workload and Best Score).
func TestOpenTaskCounts343(t *testing.T) {
	h := newScore343(t, "")
	task343(t, h, "T332-N1", FulfillmentTaskCancelled, nil)
	task343(t, h, "T332-N1", "Pending", nil)
	task343(t, h, "T332-N2", "Pending", nil)
	task343(t, h, "T332-N2", "Picking", nil)
	task343(t, h, "T332-N2", "Dispatched", nil)
	task343(t, h, "T332-N2", "Rejected", nil)
	open, err := openTaskCounts(h.schema, []string{"T332-N1", "T332-N2"})
	if err != nil {
		t.Fatal(err)
	}
	if open["T332-N1"] != 1 || open["T332-N2"] != 2 {
		t.Fatalf("open tasks %v, want N1 1, N2 2", open)
	}
}

// 332.14: a store over the reject line ranks lower until its rate falls, and
// still takes an order no other store can.
func TestStoreScorecard343(t *testing.T) {
	h := newScore343(t, "")
	for i := 0; i < 3; i++ {
		task343(t, h, "T332-W", "Rejected", map[string]interface{}{"reject_reason": HopReasonNotFound})
	}
	task343(t, h, "T332-W", "Rejected", map[string]interface{}{"reject_reason": HopReasonMoved})
	task343(t, h, "T332-W", "Dispatched", nil)
	for i := 0; i < 5; i++ {
		task343(t, h, "T332-N1", "Dispatched", nil)
	}
	h.stock("T332-SKE", "T332-W", 50)
	h.stock("T332-SKE", "T332-N1", 10)
	h.stock("T332-SKF", "T332-W", 50)
	order := []SalesOrderLineInput{{SKU: "T332-SKE", Qty: 1}}

	// Off by default: Highest ATS picks W.
	if lower, err := scorecardRankedLower(h.schema); err != nil || len(lower) != 0 {
		t.Fatalf("off by default: %v %v", lower, err)
	}
	wantPlan343(t, plan343(t, h, false, order...), "Highest ATS", false, "T332-W")

	// W rejected 3 of 4 (the person's move does not count): 75%.
	h.set(SettingScorecardRejectPct, "50")
	h.set(SettingScorecardMinTasks, "4")
	rows, err := StoreScorecard(h.tenant)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]StoreScore{}
	for _, r := range rows {
		got[r.Location] = r
	}
	if w := got["T332-W"]; w.Tasks != 4 || w.Rejected != 3 || w.RejectPct != 75 || w.RankedLower != "Yes" {
		t.Fatalf("W on the scorecard: %+v", w)
	}
	if n := got["T332-N1"]; n.Tasks != 5 || n.Rejected != 0 || n.RankedLower != "" {
		t.Fatalf("N1 on the scorecard: %+v", n)
	}
	wantPlan343(t, plan343(t, h, false, order...), "Highest ATS", false, "T332-N1")
	// Only W has the stock: it still gets the order.
	wantPlan343(t, plan343(t, h, false, SalesOrderLineInput{SKU: "T332-SKF", Qty: 1}), "Highest ATS", false, "T332-W")

	// Too few tasks to judge: not ranked lower.
	h.set(SettingScorecardMinTasks, "10")
	wantPlan343(t, plan343(t, h, false, order...), "Highest ATS", false, "T332-W")
}

// 332.13: the hop report and its drill-down.
func TestHopReport343(t *testing.T) {
	h := newScore343(t, "")
	at := func(d time.Duration) string { return time.Now().UTC().Add(d).Format(time.RFC3339) }
	task343(t, h, "T332-W", "Picking", map[string]interface{}{"accepted_at": at(10 * time.Minute)})
	task343(t, h, "T332-W", "Dispatched", map[string]interface{}{"accepted_at": at(20 * time.Minute), "hop_of": "T332-FT-0", "hop_no": 1})
	task343(t, h, "T332-W", "Rejected", map[string]interface{}{"reject_reason": HopReasonMoved, "reject_label": "Moved by a person", "rejected_at": at(0)})
	waitingSO := h.id("SO")
	t14631Doc(t, h.schema, waitingSO, "SalesOrder", "On Hold", map[string]interface{}{
		"code": waitingSO, "order_status": "On Hold", "hold_reason": HoldAllocationFailed})
	rejected := h.id("FT")
	t14631Doc(t, h.schema, rejected, "FulfillmentTask", "Rejected", map[string]interface{}{
		"code": rejected, "order_id": waitingSO, "location_code": "T332-W", "reject_reason": HopReasonNotFound,
		"reject_label": "Not on shelf", "rejected_at": at(time.Minute), "hop_outcome": HopOutcomeWaiting})

	var today string
	if err := db.DB.QueryRow("SELECT public.erp_today()::text").Scan(&today); err != nil {
		t.Fatal(err)
	}
	for _, params := range []map[string]string{{}, {"from": today, "to": today}} {
		rows, err := hopReportRun(h.tenant, params)
		if err != nil {
			t.Fatal(err)
		}
		var w map[string]interface{}
		for _, r := range rows {
			if r["location_code"] == "T332-W" {
				w = r
			}
		}
		if w == nil {
			t.Fatalf("no row for T332-W (%v)", params)
		}
		want := map[string]int{"tasks": 4, "by_hop": 1, "started": 2, "rejected": 1, HopReasonNotFound: 1, HopReasonMoved: 1, "waiting": 1}
		for k, v := range want {
			if w[k] != v {
				t.Fatalf("%s = %v, want %d (%v)", k, w[k], v, w)
			}
		}
		if pct := w["reject_pct"].(float64); pct != 33.3 {
			t.Fatalf("reject %% = %v, want 33.3", pct)
		}
		if m := w["mins_to_start"].(float64); m < 14.5 || m > 15.5 {
			t.Fatalf("minutes to start = %v, want about 15", m)
		}
	}
	// A day before today has none of them.
	rows, err := hopReportRun(h.tenant, map[string]string{"to": "2000-01-01"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r["location_code"] == "T332-W" && r["tasks"] != 0 {
			t.Fatalf("tasks outside the period counted: %v", r)
		}
	}

	drill, err := hopReportDrillDown(h.tenant, "T332-W", map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if len(drill) != 2 || drill[0]["task"] != rejected || drill[0]["reason"] != "Not on shelf" || drill[0]["outcome"] != HopOutcomeWaiting {
		t.Fatalf("drill-down: %v", drill)
	}
}

// 332.13: a task records when the store started it, once.
func TestTaskAcceptedAt343(t *testing.T) {
	task := &pickPackTask{status: "Pending", data: map[string]interface{}{}}
	recomputeTaskStatus(task)
	first, _ := task.data["accepted_at"].(string)
	if task.status != "Picking" || first == "" {
		t.Fatalf("scan start: %s %v", task.status, task.data)
	}
	task.data["accepted_at"] = "2026-01-01T00:00:00Z"
	stampTaskAccepted(task.data)
	if task.data["accepted_at"] != "2026-01-01T00:00:00Z" {
		t.Fatalf("accepted_at overwritten: %v", task.data["accepted_at"])
	}

	h := newHop332(t)
	h.stock("T332-SKG", "T332-A", 5)
	_, _, tasks := h.order("", hopLine{"T332-SKG", "T332-A", 1})
	if len(tasks) != 1 {
		t.Fatalf("tasks %v", tasks)
	}
	if _, d := h.doc(tasks[0]); d["accepted_at"] != nil {
		t.Fatalf("a new task is not started: %v", d["accepted_at"])
	}
	if err := TransitionTaskStatus(h.tenant, tasks[0], "Packed"); err != nil {
		t.Fatal(err)
	}
	if _, d := h.doc(tasks[0]); d["accepted_at"] == nil {
		t.Fatalf("Pending -> Packed did not stamp accepted_at: %v", d)
	}
}
