package engines

import "testing"

// Item 323.30: the yardstick is the most pieces any assignment could move
// under allocate's own rules. It is never below the greedy pass, it finds
// the piece greedy loses when an early need takes a later need's only
// donor, and it leaves the donors' spare alone for allocate.
func TestPlanningAllocatorGap(t *testing.T) {
	// Lanes take a day and cost 10 a piece, except W2 to B, which takes 10
	// days - too slow for B.
	lane := func(from, to string) (float64, float64, float64, bool) {
		if from == "W2" && to == "B" {
			return 10, 10, 5, true
		}
		return 1, 10, 5, true
	}
	run := func(needs []allocNeed, donors []allocDonor) (best, gap float64) {
		best = allocBestFill(needs, donors, lane)
		moves, _ := allocate(needs, donors, lane)
		return best, allocGap(best, moves)
	}

	t.Run("greedy loses a piece", func(t *testing.T) {
		// A goes first (less cover) and takes aged S1, the only donor fast
		// enough for B. The best plan sends W2 to A and S1 to B.
		needs := []allocNeed{
			{Loc: "A", SKU: "X", Tier: planTierOrders, Qty: 1, Cover: 1, MaxLane: 7},
			{Loc: "B", SKU: "X", Tier: planTierOrders, Qty: 1, Cover: 2, MaxLane: 7},
		}
		donors := []allocDonor{{Loc: "S1", SKU: "X", Spare: 1, Aged: true}, {Loc: "W2", SKU: "X", Spare: 1, Warehouse: true}}
		if best := allocBestFill(needs, donors, lane); best != 2 || donors[0].Spare != 1 || donors[1].Spare != 1 {
			t.Fatalf("best %g, spare %g/%g; want 2 with the spare untouched", best, donors[0].Spare, donors[1].Spare)
		}
		if best, gap := run(needs, donors); best != 2 || gap != 1 {
			t.Fatalf("best %g gap %g, want 2 and 1", best, gap)
		}
	})

	t.Run("no gap when greedy is best", func(t *testing.T) {
		needs := []allocNeed{
			{Loc: "A", SKU: "X", Tier: planTierOrders, Qty: 3, Cover: 1, MaxLane: 7},
			{Loc: "B", SKU: "X", Tier: planTierFloor, Qty: 4, Cover: 2, MaxLane: 7},
			{Loc: "A", SKU: "Y", Tier: planTierTarget, Qty: 2, Cover: 1, MaxLane: 7, UnitCost: 1000},
		}
		donors := []allocDonor{{Loc: "S1", SKU: "X", Spare: 5}, {Loc: "S2", SKU: "Y", Spare: 9}}
		if best, gap := run(needs, donors); best != 7 || gap != 0 {
			t.Fatalf("best %g gap %g, want 7 (5 of X, 2 of Y) and 0", best, gap)
		}
	})

	t.Run("same rules as allocate", func(t *testing.T) {
		needs := []allocNeed{
			{Loc: "A", SKU: "X", Entity: "E1", Tier: planTierTarget, Qty: 9, Cover: 1, MaxLane: 7, UnitCost: 5},
			// R needs X too, so it cannot give; no lane reaches it in time.
			{Loc: "R", SKU: "X", Entity: "E1", Tier: planTierOrders, Qty: 1, Cover: 1, MaxLane: 0.5},
		}
		donors := []allocDonor{
			{Loc: "O", SKU: "X", Entity: "E2", Spare: 4, Aged: true}, // another legal entity
			{Loc: "R", SKU: "X", Entity: "E1", Spare: 4},             // needs the item itself
			{Loc: "S", SKU: "X", Entity: "E1", Spare: 4},             // store spare, lane 10 > piece 5
			{Loc: "W", SKU: "X", Entity: "E1", Spare: 2, Warehouse: true},
		}
		best, gap := run(needs, donors)
		if best != 2 || gap != 0 {
			t.Fatalf("best %g gap %g, want only the warehouse's 2 and no gap", best, gap)
		}
	})
}
