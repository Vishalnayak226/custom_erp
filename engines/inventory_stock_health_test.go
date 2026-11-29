package engines

import (
	"testing"
	"time"
)

// Item 323.24: each rule of the stock health grade, in the order it applies.
func TestStockHealthGrade(t *testing.T) {
	base := healthIn{Available: 30, Rate: 1, SlowDays: 90, DeadDays: 180, SaleAge: 5}
	with := func(f func(*healthIn)) healthIn {
		in := base
		f(&in)
		return in
	}
	cases := []struct {
		name  string
		in    healthIn
		grade string
	}{
		{"30 days of cover", base, HealthGood},
		{"held by readiness wins over everything", with(func(in *healthIn) { in.Held = "ledger differs"; in.Lifecycle = "End of life" }), HealthBlocked},
		{"end of life", with(func(in *healthIn) { in.Lifecycle = "End of life" }), HealthDead},
		{"exit policy", with(func(in *healthIn) { in.Policy = PolicyManualExit }), HealthDead},
		{"launch is protected however slow", with(func(in *healthIn) { in.Lifecycle = "Launch"; in.Rate = 0.01 }), HealthGood},
		{"at the display floor is protected", with(func(in *healthIn) { in.Available, in.Floor, in.Rate = 4, 4, 0 }), HealthGood},
		{"a warehouse is never slow by cover", with(func(in *healthIn) { in.Warehouse = true; in.Rate = 0; in.SaleAge = 400 }), HealthGood},
		{"100 days of cover", with(func(in *healthIn) { in.Rate = 0.3 }), HealthSlow},
		{"200 days of cover", with(func(in *healthIn) { in.Rate = 0.15 }), HealthDead},
		{"no demand, sold recently", with(func(in *healthIn) { in.Rate = 0 }), HealthSlow},
		{"no demand, no sale in 180 days", with(func(in *healthIn) { in.Rate = 0; in.SaleAge = 180 }), HealthDead},
		{"above the plan's target", with(func(in *healthIn) { in.Target = 20 }), HealthSlow},
	}
	for _, c := range cases {
		if got := stockHealthGrade(c.in); got.Grade != c.grade {
			t.Errorf("%s: %s (%s), want %s", c.name, got.Grade, got.Reason, c.grade)
		}
	}
	if got := stockHealthGrade(with(func(in *healthIn) { in.Target = 20 })); got.Excess != 10 {
		t.Errorf("excess %g, want 10", got.Excess)
	}
}

// An item that never sold at a location counts from the later of its creation
// and the first day of history kept there, so an empty history marks nothing
// dead.
func TestSaleAgeCountsOnlyTheHistoryKept(t *testing.T) {
	today := time.Date(2026, 11, 29, 0, 0, 0, 0, BusinessLocation())
	old := planItem{Code: "X", Created: "2025-01-01"}
	if got := (saleAges{last: map[string]int{}, kept: 0}).of("X", old, today); got != 0 {
		t.Errorf("empty history: %d, want 0", got)
	}
	if got := (saleAges{last: map[string]int{}, kept: 300}).of("X", old, today); got != 300 {
		t.Errorf("300 days kept: %d, want 300", got)
	}
	recent := planItem{Code: "X", Created: "2026-11-19"}
	if got := (saleAges{last: map[string]int{}, kept: 300}).of("X", recent, today); got != 10 {
		t.Errorf("created 10 days ago: %d, want 10", got)
	}
	if got := (saleAges{last: map[string]int{"X": 7}, kept: 300}).of("X", old, today); got != 7 {
		t.Errorf("sold 7 days ago: %d, want 7", got)
	}
}
