package engines

// Ask 343 (332.12): the Best Score allocation strategy.
//
// The other strategies each look at one thing: stock, distance, workload or
// age. Best Score weighs them together over every plan that can fill the
// order: each store that covers every line, the cheapest store for each line,
// and the split with the fewest parcels. Line by line, a plan costs the
// weighted distance, stock depth and workload of the store that ships the
// line. Each extra parcel adds a fixed cost. The cheapest plan wins. A tie
// goes to fewer parcels, then the lower store code. Each term is 0..1
// against the other stores the order could use, so the weights are points the
// client sets per term in OMS settings. The ship-from limits and the store
// scorecard (332.14) run first through qualifyingLocationsFor, so they narrow
// the stores here exactly as for every other strategy.

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	SettingScoreDistance = "oms.score.distance"
	SettingScoreStock    = "oms.score.stock"
	SettingScoreWorkload = "oms.score.workload"
	SettingScoreParcels  = "oms.score.parcels"

	// StrategyBestScore is the AllocationRule strategy this file adds.
	StrategyBestScore = "Best Score"

	scoreEps = 1e-9
)

func init() {
	RegisterSetting(SettingDefinition{Key: SettingScoreDistance, Module: "OMS", Label: "Best Score: distance weight",
		Type: SettingTypeInt, Default: "40", Min: settingBound(0), Max: settingBound(100),
		Description: "Points for the farthest store. Nearer stores cost less. Used only by a Best Score allocation rule."})
	RegisterSetting(SettingDefinition{Key: SettingScoreStock, Module: "OMS", Label: "Best Score: stock depth weight",
		Type: SettingTypeInt, Default: "20", Min: settingBound(0), Max: settingBound(100),
		Description: "Points when an order takes all of a store's stock. A store left with more stock costs less."})
	RegisterSetting(SettingDefinition{Key: SettingScoreWorkload, Module: "OMS", Label: "Best Score: workload weight",
		Type: SettingTypeInt, Default: "10", Min: settingBound(0), Max: settingBound(100),
		Description: "Points for the store with the most open pick tasks. A less busy store costs less."})
	RegisterSetting(SettingDefinition{Key: SettingScoreParcels, Module: "OMS", Label: "Best Score: cost per extra parcel",
		Type: SettingTypeInt, Default: "30", Min: settingBound(0), Max: settingBound(100),
		Description: "Points for each parcel after the first. Higher keeps an order in one store."})
}

type bestScoreWeights struct{ distance, stock, workload, parcels float64 }

func bestScoreWeightsFor(schema string) bestScoreWeights {
	w := func(key string) float64 { return float64(GetSettingIntForSchema(schema, key)) }
	return bestScoreWeights{w(SettingScoreDistance), w(SettingScoreStock), w(SettingScoreWorkload), w(SettingScoreParcels)}
}

// bestScorePlan is the Best Score strategy. ok=false (the chain falls
// through) when no plan covers every line.
func bestScorePlan(schema string, lines []SalesOrderLineInput, sc *sourceScope) (*AllocationPlan, bool, error) {
	n := len(lines)
	if n == 0 {
		return nil, false, nil
	}
	items := make([]map[string]interface{}, n)
	for i, l := range lines {
		items[i] = map[string]interface{}{"sku": l.SKU, "qty": l.Qty}
	}
	whole, err := qualifyingLocationsFor(schema, items, sc)
	if err != nil {
		return nil, false, err
	}
	// ats[store][line] is the line's sellable stock at the store.
	ats := map[string][]int{}
	note := func(code string, i, v int) {
		if ats[code] == nil {
			ats[code] = make([]int, n)
		}
		ats[code][i] = v
	}
	for _, c := range whole {
		for i, v := range c.lineATS {
			note(c.code, i, v)
		}
	}
	split := n > 1 && (sc == nil || !sc.noSplit)
	covers := make([]map[string]bool, n)
	if split {
		for i := range lines {
			cands, err := qualifyingLocationsFor(schema, items[i:i+1], sc)
			if err != nil {
				return nil, false, err
			}
			if len(cands) == 0 {
				split = false
				break
			}
			covers[i] = map[string]bool{}
			for _, c := range cands {
				covers[i][c.code] = true
				note(c.code, i, c.lineATS[0])
			}
		}
	}
	if len(whole) == 0 && !split {
		return nil, false, nil
	}

	codes := make([]string, 0, len(ats))
	for code := range ats {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	w := bestScoreWeightsFor(schema)
	dist, work, err := bestScoreTerms(schema, sc, codes)
	if err != nil {
		return nil, false, err
	}
	storeCost := func(code string) float64 { return w.distance*dist[code] + w.workload*work[code] }
	depth := func(code string, idx []int) float64 {
		q, a := 0, 0
		for _, i := range idx {
			q += lines[i].Qty
			a += ats[code][i]
		}
		if a <= 0 {
			return 0
		}
		return float64(q) / float64(a)
	}
	planCost := func(locs []string) (float64, int) {
		groups := map[string][]int{}
		for i, loc := range locs {
			groups[loc] = append(groups[loc], i)
		}
		cost := 0.0
		for loc, idx := range groups {
			cost += float64(len(idx)) / float64(n) * (storeCost(loc) + w.stock*depth(loc, idx))
		}
		return cost + w.parcels*float64(len(groups)-1), len(groups)
	}

	var plans [][]string
	for _, c := range whole {
		locs := make([]string, n)
		for i := range locs {
			locs[i] = c.code
		}
		plans = append(plans, locs)
	}
	if split {
		// The cheapest store for each line on its own.
		cheapest := make([]string, n)
		for i := range lines {
			best := math.MaxFloat64
			for _, code := range codes {
				if !covers[i][code] {
					continue
				}
				if c := storeCost(code) + w.stock*depth(code, []int{i}); c < best-scoreEps {
					best, cheapest[i] = c, code
				}
			}
		}
		plans = append(plans, cheapest)
		// The fewest parcels: the store that covers the most lines still open,
		// the cheaper store on a tie.
		fewest := make([]string, n)
		for left := n; left > 0; {
			pick, pickN, pickCost := "", 0, 0.0
			for _, code := range codes {
				k := 0
				for i := range lines {
					if fewest[i] == "" && covers[i][code] {
						k++
					}
				}
				if k > pickN || (k > 0 && k == pickN && storeCost(code) < pickCost-scoreEps) {
					pick, pickN, pickCost = code, k, storeCost(code)
				}
			}
			for i := range lines {
				if fewest[i] == "" && covers[i][pick] {
					fewest[i] = pick
					left--
				}
			}
		}
		plans = append(plans, fewest)
	}

	var best []string
	bestCost, bestParcels := 0.0, 0
	for _, p := range plans {
		c, k := planCost(p)
		if best == nil || c < bestCost-scoreEps || (math.Abs(c-bestCost) <= scoreEps && k < bestParcels) {
			best, bestCost, bestParcels = p, c, k
		}
	}
	return &AllocationPlan{LineLocations: best, Strategy: StrategyBestScore, Split: bestParcels > 1}, true, nil
}

// bestScoreTerms is each store's distance and workload, 0..1 against the
// other stores. With no PIN on the order, or none known for any store,
// distance counts for nobody; a store with no PIN counts as the farthest.
func bestScoreTerms(schema string, sc *sourceScope, codes []string) (dist, work map[string]float64, err error) {
	dist, work = map[string]float64{}, map[string]float64{}
	if sc != nil && sc.orderPin != "" {
		pins, err := storePins(schema, codes)
		if err != nil {
			return nil, nil, err
		}
		d, err := pinDistances(schema, sc.orderPin, pins)
		if err != nil {
			return nil, nil, err
		}
		if len(d) > 0 {
			maxD := 0.0
			for _, v := range d {
				maxD = math.Max(maxD, v)
			}
			for _, code := range codes {
				if v, ok := d[code]; !ok {
					dist[code] = 1
				} else if maxD > 0 {
					dist[code] = v / maxD
				}
			}
		}
	}
	open, err := openTaskCounts(schema, codes)
	if err != nil {
		return nil, nil, err
	}
	maxOpen := 0
	for _, v := range open {
		if v > maxOpen {
			maxOpen = v
		}
	}
	if maxOpen > 0 {
		for _, code := range codes {
			work[code] = float64(open[code]) / float64(maxOpen)
		}
	}
	return dist, work, nil
}

// storePins is each store's PIN, matched by id or code as the ship-from
// limits match a Location.
func storePins(schema string, codes []string) (map[string]string, error) {
	out := map[string]string{}
	if len(codes) == 0 {
		return out, nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'code', ''), COALESCE(data->>'pincode', '')
		  FROM %s.documents
		 WHERE doctype = 'Location' AND deleted_at IS NULL AND (id = ANY($1) OR data->>'code' = ANY($1))`, schema), pq.Array(codes))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, code, pin string
		if err := rows.Scan(&id, &code, &pin); err != nil {
			return nil, err
		}
		if pin = strings.TrimSpace(pin); pin == "" {
			continue
		}
		out[id] = pin
		if code != "" {
			out[code] = pin
		}
	}
	return out, rows.Err()
}

// pinDistances is each store's distance from the order's PIN: km when the
// admin-imported PIN master knows the order's PIN and every store's (Stage
// 146.4.4), otherwise the PIN difference. A store whose PIN is not a number
// is left out. Nearest Pincode and Best Score both rank by it.
func pinDistances(schema, orderPin string, pins map[string]string) (map[string]float64, error) {
	out := map[string]float64{}
	op, err := strconv.Atoi(orderPin)
	if err != nil {
		return out, nil
	}
	num := map[string]int{}
	all := []string{orderPin}
	for code, p := range pins {
		lp, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		num[code] = lp
		all = append(all, p)
	}
	coords, err := pinCoordinates(schema, all)
	if err != nil {
		return nil, err
	}
	useKm := len(num) > 0
	for code := range num {
		if _, ok := pinDistanceKm(coords, orderPin, pins[code]); !ok {
			useKm = false
			break
		}
	}
	for code, lp := range num {
		if useKm {
			out[code], _ = pinDistanceKm(coords, orderPin, pins[code])
		} else {
			out[code] = math.Abs(float64(op - lp))
		}
	}
	return out, nil
}

// openTaskCounts is each store's open pick tasks: not Dispatched, Rejected or
// Cancelled. Lowest Workload and Best Score both count work with it.
func openTaskCounts(schema string, codes []string) (map[string]int, error) {
	out := map[string]int{}
	if len(codes) == 0 {
		return out, nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT data->>'location_code', COUNT(*) FROM %s.documents
		 WHERE doctype = 'FulfillmentTask' AND deleted_at IS NULL AND data->>'location_code' = ANY($1)
		   AND status NOT IN ('Dispatched', 'Rejected', $2)
		 GROUP BY 1`, schema), pq.Array(codes), FulfillmentTaskCancelled)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var code string
		var k int
		if err := rows.Scan(&code, &k); err != nil {
			return nil, err
		}
		out[code] = k
	}
	return out, rows.Err()
}
