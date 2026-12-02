package engines

// Items 323.11 and 323.25 (asks 323 and 331, decisions D5 and D9): what one
// item x location needs, and the one network pass that fills those needs
// from stock before anything is bought.
//
// planSeries is the shared calculation (D5). At the Default level - no
// policy, review period 0, typed safety - it gives exactly the old reorder
// point: demand over the lead time plus safety stock, ordered when the
// position falls below it. A policy adds a review period (order up to the
// reorder point plus the review period's demand), Min-max, One-for-one,
// Order only and Manual/exit.
//
// The need is split in the order it is filled: customer orders first, then
// the display floor at arrival, then the rest of the policy target.
//
// allocate is the redistribution (323.25, D9): a greedy pass over one ledger
// of spare stock, so a donor's piece is promised once. Needs are taken by
// tier, then by fewest days of cover. For each need the donors are tried in
// this order: aged (slow or excess) store stock first, then warehouses, then
// other stores' spare; inside each, the cheapest lane, then the nearest. A
// donor is never in another legal entity, never a location that needs the
// same item, and its lane must arrive in time. A store-to-store move for the
// policy target is skipped when the lane costs more than the piece.

import (
	"math"
	"sort"
	"strings"
)

const (
	planTierOrders = 0
	planTierFloor  = 1
	planTierTarget = 2
	planTiers      = 3
)

var planTierNames = [planTiers]string{"customer order", "display floor", "policy target"}

// Reason codes on every planned line.
const (
	planReasonOrders = "CUSTOMER_ORDER"
	planReasonFloor  = "DISPLAY_FLOOR"
	planReasonTarget = "FORECAST"
	planFromAged     = "AGED_STOCK"
	planFromWH       = "WAREHOUSE"
	planFromSpare    = "SPARE_STOCK"
	planFromBuy      = "PURCHASE"
)

var planTierReasons = [planTiers]string{planReasonOrders, planReasonFloor, planReasonTarget}

// seriesIn is everything planSeries needs about one item x location.
type seriesIn struct {
	Policy      ResolvedPolicy
	Rate, Sigma float64
	Forecast    *plannedForecast // nil = no forecast row: Rate is used flat
	Lead        planLead
	OnHand      float64 // available + inward + QC pending
	Available   float64 // QC-cleared, what may be given
	FirmIn      float64 // receipts due before arrival
	LateIn      float64 // receipts due after arrival (not counted)
	BackOrders  float64
	Promised    float64 // claimed by open stock requests from here
	ServicePct  float64 // the setting, when the policy sets none
	UnitCost    float64 // the item's cost, for a service target from cost (323.28)
}

// seriesOut is what planSeries decided, with the figures its trace shows.
type seriesOut struct {
	DemandLead, DemandReview float64
	SafetyTyped              int
	SafetyComputed           int
	SafetyUsed               int
	SafetyBasis              string
	ServiceTyped             float64
	ServiceUsed              float64 // the service target safety was computed for
	ServiceFrom              string  // policy, cost or setting
	SigmaX                   float64
	ReviewDays               int
	ReorderAt                float64 // the trigger level, in position terms
	Target                   float64 // order up to
	Position                 float64
	Need                     float64
	Tiers                    [planTiers]float64
	Spare                    float64
	Rule                     string
	Urgent                   bool
}

func (in seriesIn) demandOver(days float64) float64 {
	if in.Forecast != nil {
		return in.Forecast.over(days)
	}
	return math.Max(in.Rate, 0) * math.Max(days, 0)
}

// serviceFromCost is the service target an (R,S) policy earns from its costs
// (323.28, Vandeput ch. 8): 1 - hR/b, where h is what one piece costs to hold
// for a day (cost x holding % a year / 365), R the review days (at least one)
// and b what one piece short costs. It is kept between 50 and 99.9 per cent.
// A policy with a service target of its own, or without both costs, does not
// use it.
func serviceFromCost(cost, holdingPct, shortage, review float64) (float64, bool) {
	if cost <= 0 || holdingPct <= 0 || shortage <= 0 {
		return 0, false
	}
	h := cost * holdingPct / 100 / 365
	s := (1 - h*math.Max(review, 1)/shortage) * 100
	return math.Round(math.Min(math.Max(s, 50), 99.9)*10) / 10, true
}

func planSeries(in seriesIn) seriesOut {
	p := in.Policy
	out := seriesOut{ReviewDays: p.ReviewDays, SafetyTyped: p.SafetyQty}
	L := math.Max(in.Lead.Days, 0)
	R := float64(p.ReviewDays)
	out.DemandLead = round2(in.demandOver(L))
	out.DemandReview = round2(in.demandOver(L+R) - in.demandOver(L))
	svc, from := p.ServiceTarget, "policy"
	if svc <= 0 {
		if s, ok := serviceFromCost(in.UnitCost, p.HoldingCostPct, p.ShortageCost, R); ok {
			svc, from = s, "cost"
		} else {
			svc, from = in.ServicePct, "setting"
		}
	}
	out.ServiceUsed, out.ServiceFrom = svc, from
	sr := computeSafety(safetyInput{Rate: in.Rate, Sigma: in.Sigma, LeadDays: L, LeadSD: in.Lead.SD,
		ReviewDays: R, ServicePct: svc, FillPct: p.FillTarget, Typed: p.SafetyQty})
	out.SafetyComputed, out.SafetyBasis, out.ServiceTyped, out.SigmaX = sr.Computed, sr.Basis, sr.ServiceTyped, sr.SigmaX
	out.SafetyUsed = p.SafetyQty
	if p.SafetyMode == SafetyComputed {
		out.SafetyUsed = sr.Computed
	} else {
		out.SafetyBasis = "typed"
	}
	floor := float64(p.DisplayFloor)
	shelf := math.Max(float64(out.SafetyUsed), floor)
	out.Position = in.OnHand + in.FirmIn - in.BackOrders
	keeps := 2*math.Ceil(in.Rate*L) + shelf // 324's spare rule, with the planned rate

	trigger, upTo := 0.0, 0.0
	planned := true
	typ := p.Type
	if typ == PolicyMinMax && p.Max <= 0 {
		typ = PolicyReorderPoint // a min-max with no max is planned like a reorder point
	}
	hit := func() bool { return out.Position < trigger }
	switch typ {
	case PolicyManualExit:
		out.Rule = "manual or exit: not planned"
		planned = false
	case PolicyOrderOnly:
		out.Rule = "order only: customer orders"
		keeps = 0
		hit = func() bool { return out.Position < 0 }
	case PolicyMinMax:
		trigger = math.Max(float64(p.Min), floor)
		upTo = math.Max(float64(p.Max), trigger)
		out.Rule = "min-max: at or below min, up to max"
		keeps = math.Max(keeps, float64(p.Min))
		hit = func() bool { return out.Position <= trigger }
	case PolicyOneForOne:
		trigger = math.Ceil(out.DemandLead) + shelf
		upTo = trigger
		out.Rule = "one-for-one: refill to lead demand + shelf"
	default:
		trigger = math.Ceil(out.DemandLead) + shelf
		upTo = trigger + math.Ceil(out.DemandReview)
		out.Rule = "reorder point: lead demand + safety"
		if R > 0 {
			out.Rule += ", up to review period"
		}
	}
	// A store x item config's max stock is its order-up-to level, as before.
	if lim := p.limits(); p.ConfigCode != "" && lim.maxStock > 0 {
		upTo = math.Max(float64(lim.maxStock), trigger)
	}
	out.ReorderAt, out.Target = trigger, upTo
	if planned && hit() {
		out.Need = math.Ceil(math.Max(0, upTo-out.Position) - 1e-9)
	}
	// Split the need in filling order.
	have := in.OnHand + in.FirmIn
	t0 := math.Min(out.Need, math.Max(0, math.Ceil(in.BackOrders-have-1e-9)))
	t1 := math.Min(out.Need-t0, math.Max(0, math.Ceil(in.BackOrders+out.DemandLead+floor-have-1e-9)-t0))
	out.Tiers = [planTiers]float64{t0, t1, out.Need - t0 - t1}

	if planned && out.Need == 0 {
		out.Spare = math.Max(0, math.Floor(in.Available-keeps-in.BackOrders-in.Promised))
	}
	switch {
	case t0 > 0:
		out.Urgent = true
	case out.Need > 0 && in.Rate > 0:
		cover := (out.Position - float64(out.SafetyUsed)) / in.Rate
		out.Urgent = cover < L // the order should have gone out already
	}
	return out
}

// allocNeed is one location's need for one item in one tier.
type allocNeed struct {
	Loc, SKU, Entity string
	Tier             int
	Qty              float64
	Cover            float64 // days of cover now; lower goes first
	MaxLane          float64 // a lane slower than this arrives too late
	UnitCost         float64
}

// allocDonor is one location's spare of one item.
type allocDonor struct {
	Loc, SKU, Entity string
	Spare            float64
	Warehouse, Aged  bool
}

// allocLane answers how long and how much a move takes.
type allocLane func(from, to string) (days, costPerPiece, km float64, kmKnown bool)

// allocMove is one planned transfer line.
type allocMove struct {
	From, To, SKU string
	Tier          int
	Qty           float64
	Reason        string
	LaneDays      float64
	CostPerPiece  float64
}

func sameEntity(a, b string) bool {
	return a == "" || b == "" || strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// allocDonorsBySKU is the donors that may give, by item: a piece or more
// spare, at a location that does not need the same item.
func allocDonorsBySKU(needs []allocNeed, donors []allocDonor) map[string][]*allocDonor {
	receiving := map[string]bool{}
	for _, n := range needs {
		if n.Qty > 0 {
			receiving[n.Loc+"|"+n.SKU] = true
		}
	}
	bySKU := map[string][]*allocDonor{}
	for i := range donors {
		d := &donors[i]
		if d.Spare < 1 || receiving[d.Loc+"|"+d.SKU] {
			continue
		}
		bySKU[d.SKU] = append(bySKU[d.SKU], d)
	}
	return bySKU
}

// allocFit says whether donor d may fill need n, and how it ranks: 0 aged
// store stock, 1 warehouse, 2 another store's spare. allocate and its
// yardstick (allocBestFill, 323.30) both use it, so they follow one rule set.
func allocFit(n allocNeed, d *allocDonor, lane allocLane) (rank int, days, cost, km float64, known, ok bool) {
	if d.Loc == n.Loc || !sameEntity(d.Entity, n.Entity) {
		return
	}
	days, cost, km, known = lane(d.Loc, n.Loc)
	if n.MaxLane > 0 && days > n.MaxLane {
		return
	}
	rank = 2
	switch {
	case d.Aged && !d.Warehouse:
		rank = 0
	case d.Warehouse:
		rank = 1
	}
	if rank == 2 && n.Tier == planTierTarget && n.UnitCost > 0 && cost >= n.UnitCost {
		return // the lane costs more than the piece
	}
	return rank, days, cost, km, known, true
}

// allocate fills needs from donors over one ledger. It returns the moves and
// what is left of each need, keyed "loc|sku" per tier. It spends the donors'
// Spare as it goes.
func allocate(needs []allocNeed, donors []allocDonor, lane allocLane) ([]allocMove, map[string][planTiers]float64) {
	bySKU := allocDonorsBySKU(needs, donors)
	order := make([]allocNeed, len(needs))
	copy(order, needs)
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.Tier != b.Tier {
			return a.Tier < b.Tier
		}
		if a.Cover != b.Cover {
			return a.Cover < b.Cover
		}
		if a.Loc != b.Loc {
			return a.Loc < b.Loc
		}
		return a.SKU < b.SKU
	})
	left := map[string][planTiers]float64{}
	moves := map[string]*allocMove{}
	var keys []string
	for _, n := range order {
		key := n.Loc + "|" + n.SKU
		rest := math.Floor(n.Qty + 1e-9)
		type cand struct {
			d              *allocDonor
			rank           int
			days, cost, km float64
			known          bool
		}
		var cands []cand
		for _, d := range bySKU[n.SKU] {
			if d.Spare < 1 {
				continue
			}
			rank, days, cost, km, known, ok := allocFit(n, d, lane)
			if !ok {
				continue
			}
			cands = append(cands, cand{d, rank, days, cost, km, known})
		}
		sort.SliceStable(cands, func(i, j int) bool {
			a, b := cands[i], cands[j]
			if a.rank != b.rank {
				return a.rank < b.rank
			}
			if a.cost != b.cost {
				return a.cost < b.cost
			}
			if a.known != b.known {
				return a.known
			}
			if a.km != b.km {
				return a.km < b.km
			}
			return a.d.Loc < b.d.Loc
		})
		for _, c := range cands {
			if rest < 1 {
				break
			}
			take := math.Min(rest, math.Floor(c.d.Spare))
			if take < 1 {
				continue
			}
			c.d.Spare -= take
			rest -= take
			from := planFromSpare
			switch c.rank {
			case 0:
				from = planFromAged
			case 1:
				from = planFromWH
			}
			mk := c.d.Loc + "|" + n.Loc + "|" + n.SKU + "|" + planTierReasons[n.Tier] + "|" + from
			m := moves[mk]
			if m == nil {
				m = &allocMove{From: c.d.Loc, To: n.Loc, SKU: n.SKU, Tier: n.Tier,
					Reason: planTierReasons[n.Tier] + "/" + from, LaneDays: round2(c.days), CostPerPiece: c.cost}
				moves[mk] = m
				keys = append(keys, mk)
			}
			m.Qty += take
		}
		if rest > 0 {
			l := left[key]
			l[n.Tier] += rest
			left[key] = l
		}
	}
	out := make([]allocMove, 0, len(keys))
	for _, k := range keys {
		out = append(out, *moves[k])
	}
	return out, left
}

// shapePurchase turns a need into an order quantity: the reject allowance on
// top, then the store x item config's limits (the old shared rule), else the
// policy's MOQ and multiple.
func shapePurchase(need, position float64, p ResolvedPolicy) float64 {
	if need <= 0 {
		return 0
	}
	q := need
	if p.RejectPct > 0 {
		q = need * (1 + p.RejectPct/100)
	}
	n := int(math.Ceil(q - 1e-9))
	lim := p.limits()
	if p.ConfigCode == "" {
		lim.maxStock = 0 // a policy's max is its order-up-to level, already in need
	}
	return float64(shapeReorderQty(n, int(math.Floor(position)), lim))
}
