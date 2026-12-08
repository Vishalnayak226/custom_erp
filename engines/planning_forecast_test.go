package engines

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"wholeops_erp/db"
)

// Items 323.5-323.7, 323.16 and 323.18-323.23 (ask 331): the forecast
// methods, demand cleaning, safety stock, lead times, events, overrides,
// launches and the entity guard, checked against figures worked by hand.

func fcNear(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

// fcRun feeds a model a series; learn[i] false is a day it may not learn from.
func fcRun(m fcModel, xs []float64, learn []bool) {
	for i, x := range xs {
		m.observe(x, learn == nil || learn[i])
	}
}

func TestForecastMethodsByHand(t *testing.T) {
	t.Run("mean, naive, drift and moving average learn only from clean days (323.18)", func(t *testing.T) {
		xs := []float64{1, 2, 3, 4, 5, 6, 0}
		learn := []bool{true, true, true, true, true, true, false} // the last day was a stockout
		mean, naive, drift, ma := &fcMean{}, &fcNaive{}, &fcDrift{}, newMA(28)
		for _, m := range []fcModel{mean, naive, drift, ma} {
			fcRun(m, xs, learn)
		}
		if got := mean.forecast(1)[0]; !fcNear(got, 3.5) {
			t.Fatalf("mean %v, want 3.5 (the stockout day left out)", got)
		}
		if got := naive.forecast(1)[0]; got != 6 {
			t.Fatalf("naive %v, want 6 (the last clean day)", got)
		}
		// slope 1 a day from day 0 to day 5; day 6 was skipped, so tomorrow is day 7.
		if got := drift.forecast(2); !fcNear(got[0], 8) || !fcNear(got[1], 9) {
			t.Fatalf("drift %v, want [8 9]", got)
		}
		if got := ma.forecast(1)[0]; !fcNear(got, 3.5) {
			t.Fatalf("moving average %v, want 3.5 with fewer than 28 clean days", got)
		}
	})

	t.Run("seasonal naive repeats last week, a missing weekday falls back (323.18)", func(t *testing.T) {
		m := newSNaive(7)
		week := []float64{0, 1, 2, 3, 4, 5, 6}
		fcRun(m, append(append([]float64{}, week...), 10, 11, 12, 13, 14, 15, 16),
			[]bool{true, true, true, true, true, true, true, true, false, true, true, true, true, true})
		got := m.forecast(7)
		want := []float64{10, 1, 12, 13, 14, 15, 16} // the second Tuesday was not clean: last week's 1 stands
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("seasonal naive %v, want %v", got, want)
			}
		}
	})

	t.Run("Croston: a stockout day is not a day without a sale (323.18)", func(t *testing.T) {
		plain := &fcCroston{alpha: 0.1}
		fcRun(plain, []float64{0, 0, 4, 0, 0, 0, 4}, nil)
		// size 4; gap 3, then 0.1x4 + 0.9x3 = 3.1
		if got := plain.forecast(1)[0]; !fcNear(got, 4/3.1) {
			t.Fatalf("Croston %v, want %v", got, 4/3.1)
		}
		sba := &fcCroston{alpha: 0.1, sba: true}
		fcRun(sba, []float64{0, 0, 4, 0, 0, 0, 4}, nil)
		if got := sba.forecast(1)[0]; !fcNear(got, 4/3.1*0.95) {
			t.Fatalf("Croston SBA %v, want %v", got, 4/3.1*0.95)
		}
		held := &fcCroston{alpha: 0.1}
		fcRun(held, []float64{0, 0, 4, 0, 0, 0, 4}, []bool{true, true, true, false, true, true, true})
		if got := held.forecast(1)[0]; !fcNear(got, 4.0/3) {
			t.Fatalf("Croston with a stockout day %v, want 4/3 (gap 3, not 4)", got)
		}
	})

	t.Run("fitSeries: a short series uses the fallback, the spread is the one-step error", func(t *testing.T) {
		s := &demandSeries{Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Qty: make([]float64, 10), Flag: make([]byte, 10)}
		for i := range s.Qty {
			s.Qty[i] = 3
		}
		s.Qty[4], s.Flag[4] = 40, dayOutlier
		drift, _ := fcMethodByName(fcMethodDrift) // needs 28 days
		path, sigma := fitSeries(s, drift, 5)
		for _, v := range path {
			if !fcNear(v, 3) {
				t.Fatalf("path %v, want 3 a day (the 28-day average, the outlier left out)", path)
			}
		}
		if sigma != 0 {
			t.Fatalf("sigma %v, want 0 on a flat series", sigma)
		}
	})

	t.Run("back-test cut-offs are weekly and leave a week to score (323.19)", func(t *testing.T) {
		got := backtestOrigins(100)
		if len(got) != fcOrigins || got[0] != 44 || got[len(got)-1] != 93 {
			t.Fatalf("origins %v, want 8 from 44 to 93", got)
		}
		if got := backtestOrigins(20); len(got) != 2 || got[0] != 6 || got[1] != 13 {
			t.Fatalf("origins of a short series %v, want [6 13]", got)
		}
	})
}

func TestDemandOutliersAndSafetyStock(t *testing.T) {
	t.Run("an outlier is far above the usual selling day (323.16)", func(t *testing.T) {
		s := &demandSeries{Qty: []float64{2, 0, 2, 3, 2, 2, 40, 9}, Flag: make([]byte, 8)}
		markOutliers(s, 5)
		for i, f := range s.Flag {
			if want := byte(dayClean); i == 6 {
				if f != dayOutlier {
					t.Fatalf("day 6 (40) flag %q, want outlier", f)
				}
			} else if f != want {
				t.Fatalf("day %d flag %q, want clean", i, f)
			}
		}
		few := &demandSeries{Qty: []float64{2, 2, 40, 0}, Flag: make([]byte, 4)}
		markOutliers(few, 5)
		if few.Flag[2] != dayClean {
			t.Fatal("with fewer than five selling days nothing is an outlier")
		}
	})

	t.Run("safety stock: z x sqrt((L+R) sd^2 + sdL^2 d^2) (323.23)", func(t *testing.T) {
		cases := []struct {
			name string
			in   safetyInput
			want int
			sx   float64
			bas  string
		}{
			{"cycle 95%", safetyInput{Rate: 2, Sigma: 1, LeadDays: 3, ReviewDays: 1, ServicePct: 95}, 4, 2, "cycle service 95%"},
			{"lead time spread", safetyInput{Rate: 2, Sigma: 1, LeadDays: 3, LeadSD: 1, ReviewDays: 1, ServicePct: 95}, 5, math.Sqrt(8), "cycle service 95%"},
			{"review floor of a day", safetyInput{Rate: 2, Sigma: 1, LeadDays: 3, ServicePct: 95}, 4, 2, "cycle service 95%"},
			{"100% is capped", safetyInput{Rate: 2, Sigma: 1, LeadDays: 3, ReviewDays: 1, ServicePct: 100}, 7, 2, "cycle service 99.9%"},
			{"fill rate 98%", safetyInput{Rate: 2, Sigma: 1, LeadDays: 3, ReviewDays: 1, FillPct: 98}, 4, 2, "fill rate 98%"},
			{"no spread", safetyInput{Rate: 2, LeadDays: 3, ServicePct: 95}, 0, 0, "no spread"},
		}
		for _, c := range cases {
			got := computeSafety(c.in)
			if got.Computed != c.want || !fcNear(got.SigmaX, c.sx) || got.Basis != c.bas {
				t.Fatalf("%s: %+v, want %d from spread %.4f (%s)", c.name, got, c.want, c.sx, c.bas)
			}
		}
		if got := computeSafety(safetyInput{Rate: 2, Sigma: 1, LeadDays: 3, ReviewDays: 1, ServicePct: 95, Typed: 4}); got.ServiceTyped != 97.72 {
			t.Fatalf("a typed 4 covers %v%% of cycles, want 97.72", got.ServiceTyped)
		}
	})

	t.Run("lead time: policy, lane, vendor, default (323.5, 323.6)", func(t *testing.T) {
		stat := func(days ...float64) *leadStat {
			s := &leadStat{}
			for _, d := range days {
				s.add(d, 0, false)
			}
			return s
		}
		if s := stat(4, 6, 8); s.mean() != 6 || s.sd() != 2 {
			t.Fatalf("mean %v sd %v, want 6 and 2", s.mean(), s.sd())
		}
		src := leadSources{
			vendor:  map[string]*leadStat{"item|V1|A": stat(9, 9), "vendor|V1": stat(4, 6, 8)},
			lanes:   map[string]*leadStat{"W|S": stat(1, 2, 3), "W|T": stat(5)},
			defDays: 7,
		}
		w, s, tt := &requestLocation{ID: "W", Code: "W1"}, &requestLocation{ID: "S"}, &requestLocation{ID: "T"}
		it := planItem{Code: "A", Vendor: "V1"}
		for _, c := range []struct {
			name        string
			p           ResolvedPolicy
			it          planItem
			loc, feeder *requestLocation
			days, sd    float64
			source      string
		}{
			{"a typed figure wins", ResolvedPolicy{LeadDays: 5}, it, s, w, 5, 0, "policy"},
			{"a store fed by a warehouse uses the lane", ResolvedPolicy{}, it, s, w, 2, 1, "lane from W1"},
			{"a lane with one transfer is not measured", ResolvedPolicy{}, it, tt, w, 7, 0, "default"},
			{"two receipts are not enough, the vendor's three are", ResolvedPolicy{}, it, s, nil, 6, 2, "vendor"},
			{"no vendor", ResolvedPolicy{}, planItem{Code: "A"}, s, nil, 7, 0, "default"},
		} {
			got := src.leadFor(c.p, c.it, c.loc, c.feeder)
			if got.Days != c.days || !fcNear(got.SD, c.sd) || got.Source != c.source {
				t.Fatalf("%s: %+v, want %v days, sd %v, %q", c.name, got, c.days, c.sd, c.source)
			}
		}
	})

	t.Run("two legal entities never pair (323.7)", func(t *testing.T) {
		e1, e1b, e2, none := &requestLocation{LegalEntity: "E1"}, &requestLocation{LegalEntity: "e1"}, &requestLocation{LegalEntity: "E2"}, &requestLocation{}
		if !crossesEntities(e1, e2) || crossesEntities(e1, e1b) || crossesEntities(e1, none) || crossesEntities(e1, nil) {
			t.Fatal("crossesEntities: E1/E2 cross; same entity in any case, a blank entity or no location do not")
		}
	})
}

func TestForecastEventsOverridesLaunches(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 3, 1+n, 0, 0, 0, 0, time.UTC) }

	t.Run("events lift their days and are left out of learning (323.20)", func(t *testing.T) {
		evs := []planningEvent{{Code: "SALE", From: day(1), To: day(2), Uplift: 20}, {Code: "FEST", From: day(2), To: day(2), Uplift: 50}}
		if eventLift(evs, day(0)) != 1 || !fcNear(eventLift(evs, day(1)), 1.2) || !fcNear(eventLift(evs, day(2)), 1.5) {
			t.Fatal("eventLift: none is 1, one event its lift, two the larger")
		}
		path := []float64{10, 10, 10, 10}
		codes := applyEvents(path, day(0), evs)
		if !fcNear(path[1], 12) || !fcNear(path[2], 15) || path[0] != 10 || path[3] != 10 || fmt.Sprint(codes) != "[FEST SALE]" {
			t.Fatalf("path %v codes %v, want [10 12 15 10] and [FEST SALE]", path, codes)
		}
		s := &demandSeries{Start: day(0), Qty: []float64{1, 1, 1, 1}, Flag: []byte{dayClean, dayClean, dayStockout, dayClean}}
		markEventDays(s, evs)
		if s.Flag[1] != dayEvent || s.Flag[2] != dayStockout || s.Flag[0] != dayClean || s.Flag[3] != dayClean {
			t.Fatalf("flags %q, want an event day, the stockout kept", s.Flag)
		}
		coat, store := planItem{Code: "C1", Category: "Coats"}, &requestLocation{ID: "L", Code: "S1", Cluster: "North"}
		if !planningScopeMatch("Category", "coats", coat, store) || !planningScopeMatch("Cluster", "NORTH", coat, store) ||
			planningScopeMatch("Cluster", "North", coat, nil) || !planningScopeMatch("All", "", coat, nil) {
			t.Fatal("planningScopeMatch: category and cluster match without case; a location scope needs a location")
		}
	})

	t.Run("the most specific override wins and restates the path (323.22)", func(t *testing.T) {
		list := []forecastOverride{
			{Code: "CAT", Scope: "Category", Value: "Coats", Pct: 10},
			{Code: "ITEM", Scope: "Item", Value: "C1", Rate: 3, HasRate: true},
			{Code: "ITEM-S1", Scope: "Item", Value: "C1", Location: "S1", Rate: 5, HasRate: true},
		}
		coat, other := planItem{Code: "C1", Category: "Coats"}, planItem{Code: "C2", Category: "Coats"}
		s1, s2 := &requestLocation{ID: "L1", Code: "S1"}, &requestLocation{ID: "L2", Code: "S2"}
		for _, c := range []struct {
			it   planItem
			loc  *requestLocation
			want string
		}{{coat, s1, "ITEM-S1"}, {coat, s2, "ITEM"}, {other, s1, "CAT"}} {
			if got := pickOverride(list, c.it, c.loc); got == nil || got.Code != c.want {
				t.Fatalf("%s at %s: %+v, want %s", c.it.Code, c.loc.Code, got, c.want)
			}
		}
		path := []float64{1, 2, 3}
		applyOverride(path, &list[1]) // mean 2 moved to 3, shape kept
		if !fcNear(path[0], 1.5) || !fcNear(path[1], 3) || !fcNear(path[2], 4.5) {
			t.Fatalf("rate override %v, want [1.5 3 4.5]", path)
		}
		applyOverride(path, &forecastOverride{Pct: -50})
		if !fcNear(path[1], 1.5) {
			t.Fatalf("a -50%% change %v, want half", path)
		}
		zero := []float64{0, 0}
		applyOverride(zero, &list[1])
		if zero[0] != 3 || zero[1] != 3 {
			t.Fatalf("a rate on an empty path %v, want the rate each day", zero)
		}
	})

	t.Run("a launch item ramps up from its analogue (323.21)", func(t *testing.T) {
		if got := parseLaunchRamp(" 50, 100 "); fmt.Sprint(got) != "[50 100]" {
			t.Fatalf("ramp %v, want [50 100]", got)
		}
		if got := parseLaunchRamp("50, x"); fmt.Sprint(got) != "[60 80 100]" {
			t.Fatalf("a bad ramp %v, want the default [60 80 100]", got)
		}
		ramp := []float64{60, 80, 100}
		p := launchPath(10, 0, ramp, 30)
		if p[0] != 6 || p[13] != 6 || p[14] != 8 || p[27] != 8 || p[28] != 10 || p[29] != 10 {
			t.Fatalf("launch path %v, want 6 for two weeks, 8 for two, then 10", p)
		}
		today := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC)
		if _, ok := launchAge(planItem{Created: "2026-03-21"}, today, ramp); ok {
			t.Fatal("an item with no analogue is not a launch")
		}
		if age, ok := launchAge(planItem{Analogue: "OLD", Created: "2026-03-21"}, today, ramp); !ok || age != 10 {
			t.Fatalf("ten days old with an analogue: %d %v, want 10 true", age, ok)
		}
		if _, ok := launchAge(planItem{Analogue: "OLD", Created: "2026-01-01"}, today, ramp); ok {
			t.Fatal("past the ramp an item is no longer a launch")
		}
		if _, ok := launchAge(planItem{Analogue: "OLD", Created: "2026-01-01", Lifecycle: "Launch"}, today, ramp); !ok {
			t.Fatal("the Launch stage keeps an item a launch")
		}
	})
}

// TestPlanningHistoryFromTheDatabase reads lead times, lanes and demand from
// documents, and refuses a transfer across entities once the client says so.
func TestPlanningHistoryFromTheDatabase(t *testing.T) {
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
	doc := func(id, doctype, status, data string, at time.Time) {
		t.Helper()
		exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ($1, $2, $3, $4, 'system', $5)",
			id, doctype, data, status, at)
	}
	now := time.Now()
	for _, l := range [][3]string{{"LOC-W1", "W1", "E1"}, {"LOC-S1", "S1", "E1"}, {"LOC-S2", "S2", "E2"}} {
		doc(l[0], "Location", "Active", fmt.Sprintf(`{"code":%q,"legal_entity":%q}`, l[1], l[2]), now)
	}
	doc("IT-A", "Item", "Active", `{"code":"A","category":"Coats"}`, now)

	// Three POs received 4, 6 and 8 days after approval; the second a day late.
	loc := BusinessLocation()
	for i, d := range []float64{4, 6, 8} {
		approved := now.Add(-time.Duration(10*(i+1)) * 24 * time.Hour)
		expected := ""
		if i < 2 {
			expected = approved.Add(5 * 24 * time.Hour).In(loc).Format("2006-01-02")
		}
		po := fmt.Sprintf("PO-%d", i)
		doc(po, "PurchaseOrder", "Approved", fmt.Sprintf(`{"vendor":"V1","expected_delivery_date":%q}`, expected), approved)
		doc("GRN-"+po, "GRN", "Approved", fmt.Sprintf(`{"po_id":%q,"received_at":%q,"received_items":[{"sku":"A","qty":5}]}`,
			po, approved.Add(time.Duration(d*24)*time.Hour).Format(time.RFC3339)), now)
	}
	// Three transfers W1 -> S1 received 1, 2 and 3 days after dispatch.
	for i := 1; i <= 3; i++ {
		sent := now.Add(-5 * 24 * time.Hour)
		doc(fmt.Sprintf("TO-%d", i), "TransferOrder", "Received", fmt.Sprintf(
			`{"from_warehouse":"W1","to_warehouse":"S1","dispatched_at":%q,"transfer_events":[{"kind":"Receipt","at":%q}]}`,
			sent.Format(time.RFC3339), sent.Add(time.Duration(i)*24*time.Hour).Format(time.RFC3339)), now)
	}

	t.Run("vendor lead time from PO approval to first receipt (323.5)", func(t *testing.T) {
		stats, _, err := vendorLeadTimes(schema, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"item|V1|A", "cat|V1|Coats", "vendor|V1"} {
			s := stats[k]
			if s == nil || s.n != 3 || !fcNear(s.mean(), 6) || !fcNear(s.sd(), 2) || s.promisedSamples != 2 || s.late != 1 {
				t.Fatalf("%s: %+v, want 3 receipts, mean 6, sd 2, 2 promised, 1 late", k, s)
			}
		}
		if m, sd, level, ok := measuredLead(stats, "V1", "A", "Coats"); !ok || !fcNear(m, 6) || !fcNear(sd, 2) || level != "vendor x item" {
			t.Fatalf("measuredLead %v %v %q %v, want 6, 2, vendor x item", m, sd, level, ok)
		}
	})

	t.Run("transfer lane time from dispatch to first receipt (323.6)", func(t *testing.T) {
		locs, err := loadRequestLocations(schema)
		if err != nil {
			t.Fatal(err)
		}
		lanes, err := transferLaneStats(schema, locs, 0)
		if err != nil {
			t.Fatal(err)
		}
		if s := lanes["LOC-W1|LOC-S1"]; s == nil || s.n != 3 || !fcNear(s.mean(), 2) || !fcNear(s.sd(), 1) {
			t.Fatalf("lane W1 -> S1: %+v (all %v), want 3 transfers, mean 2, sd 1", s, lanes)
		}
	})

	t.Run("demand history: sales, cancels and asks by day, a stockout day flagged (323.16)", func(t *testing.T) {
		yesterday := now.Add(-24 * time.Hour)
		doc("CART-1", "POSCart", "Paid", `{"location":"S1","items":[{"sku":"A","qty":2}]}`, yesterday)
		doc("INV-1", "SalesInvoice", "Cancelled", `{"location":"S1","items":[{"sku":"A","qty":4}]}`, yesterday)
		exec("INSERT INTO "+schema+".pos_lost_sales (sku, location_code, qty, recorded_by, created_at) VALUES ('A', 'S1', 3, 'test', $1)", yesterday)
		exec("INSERT INTO " + schema + ".inventory_daily_position (day, sku, location_code, stockout) VALUES (public.erp_today() - 1, 'A', 'S1', TRUE)")
		if _, err := rebuildDemandHistory(tenantID, schema); err != nil {
			t.Fatal(err)
		}
		rows, err := DemandHistory(tenantID, "A", "S1", 30)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0].Sales != 2 || rows[0].Cancels != 4 || rows[0].Lost != 3 || rows[0].Flag != "stockout" {
			t.Fatalf("history %+v, want one day: sold 2, cancelled 4, asked 3, stockout", rows)
		}
	})

	t.Run("a transfer across entities: allowed by default once both are set up, refused when the client says so (323.7, 323.8)", func(t *testing.T) {
		var ve *ValidationError
		if err := validateCrossEntityTransfer(tenantID, "W1", "S2"); !errors.As(err, &ve) || ve.Code != "STOCKT-0111" {
			t.Fatalf("E1 and E2 not set up as legal entities: %v, want STOCKT-0111 (the intercompany entry could not be booked)", err)
		}
		doc("LE-E1", "LegalEntity", "Active", `{"code":"E1","name":"Entity one"}`, now) // named by code
		doc("E2", "LegalEntity", "Active", `{"code":"E2X","name":"Entity two"}`, now)   // named by id
		if err := validateCrossEntityTransfer(tenantID, "W1", "S2"); err != nil {
			t.Fatalf("by default the transfer is allowed: %v", err)
		}
		if err := SetSetting(tenantID, CrossEntityTransferSetting, crossEntityTransferRefuse, "test"); err != nil {
			t.Fatal(err)
		}
		if err := validateCrossEntityTransfer(tenantID, "W1", "S2"); !errors.As(err, &ve) || ve.Code != "STOCKT-0111" {
			t.Fatalf("W1 (E1) -> S2 (E2): %v, want STOCKT-0111", err)
		}
		if err := validateCrossEntityTransfer(tenantID, "W1", "S1"); err != nil {
			t.Fatalf("within one entity: %v", err)
		}
	})
}
