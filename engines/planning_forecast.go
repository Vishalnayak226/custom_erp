package engines

// Items 323.18 and 323.19 (asks 323 and 331, decision D7): the forecast.
//
// The run forecasts one store cluster at a time (a location with no cluster is
// its own), which bounds memory and keeps every comparison inside a cluster.
//
// 323.19 Back-test. Per category x cluster, up to fcSampleSeries of the
// series with the most clean days are walked by every method. At each of the
// last fcOrigins weekly cut-offs a method forecasts the next fcBacktestH days
// from what it had seen by then, and is scored on the clean days that
// followed: MAE, bias (forecast minus actual over actual), WAPE (absolute
// error over actual) and MASE (error over the in-sample error of last week's
// same day). A method scored on fewer than fcCoverage of the cut-offs seasonal
// naive was scored on is left out. The method with the lowest WAPE is chosen
// only if it beats seasonal naive (week); otherwise seasonal naive is. A
// group nothing could be scored in uses the 28-day moving average. Scores go
// to planning_backtest (the accuracy report reads them).
//
// 323.18 Forecast. Each dense series walks its group's method to yesterday:
// the path is the next fcHorizon days, the rate is the path's mean and sigma
// is the spread of its one-step errors over the last fcSigmaDays days. A
// sparse series (fewer than fcSparseSellingDays selling days, or fewer than
// fcSparseCleanDays clean days) is too thin to fit alone: the sparse series
// of one product family x cluster (category when there is no family) are
// added up, the total is forecast with the group's method, and each item takes
// its share of the last fcShareDays days' demand. Its sigma combines the
// total's spread with the split: sqrt(share^2 sigma^2 + share(1-share) mu).
// Then launch items (323.21), overrides (323.22) and events (323.20) - see
// planning_forecast_adjust.go.

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	fcHorizon            = 56
	fcOrigins            = 8
	fcOriginStep         = 7
	fcBacktestH          = 7
	fcSampleSeries       = 40
	fcSigmaDays          = 91
	fcSparseSellingDays  = 8
	fcSparseCleanDays    = 28
	fcShareDays          = 91
	fcCoverage           = 0.8
	fcWriteBatch         = 2000
	fcFallbackMethod     = fcMethodMA28
	fcConfidenceNormal   = "normal"
	fcConfidenceLow      = "low"
	fcLevelItem          = "item"
	fcLevelFamilyCluster = "family x cluster"
	fcLevelLaunch        = "launch"
)

// fcSeries is one demand series and what the run knows about it.
type fcSeries struct {
	*demandSeries
	item   planItem
	loc    *requestLocation
	events []planningEvent
	sparse bool
}

// fcRow is one forecast the run writes.
type fcRow struct {
	SKU, Location, Method, Level, Override, Confidence string
	Path                                               []float64
	ModelRate, Sigma                                   float64
	item                                               planItem
	loc                                                *requestLocation
}

// forecastInput is what one forecast pass needs.
type forecastInput struct {
	TenantID, Schema string
	Locs             requestLocations
	Covered          []*requestLocation
	Items            map[string]planItem
	Events           []planningEvent
	Overrides        []forecastOverride
	Ramp             []float64
	OutlierFactor    float64
	HistoryDays      int
	Today            time.Time
	Version          string
}

// ForecastCounts is what one pass did (the run's counts).
type ForecastCounts struct {
	Series      int `json:"series"`
	Dense       int `json:"dense"`
	Sparse      int `json:"sparse"`
	Launch      int `json:"launch"`
	Overridden  int `json:"overridden"`
	EventLifted int `json:"event_lifted"`
	Groups      int `json:"groups"`
}

// clusterKey groups locations: their cluster, else the location alone.
func clusterKey(l *requestLocation) (key, label string) {
	if c := strings.TrimSpace(l.Cluster); c != "" {
		return "cluster:" + strings.ToUpper(c), c
	}
	ref := firstNonEmpty(l.Code, l.ID)
	return "loc:" + strings.ToUpper(ref), ref
}

// btAcc adds up one method's back-test errors in one group.
type btAcc struct {
	absErr, sumF, sumA, scaled float64
	n, scaledN, origins        int
}

// btScore is one method's result in one group.
type btScore struct {
	Method                string
	Series, Origins       int
	MAE, Bias, WAPE, MASE float64
	Chosen                bool
}

// backtestOrigins are the weekly cut-offs of a series of n days, oldest first.
func backtestOrigins(n int) []int {
	var out []int
	for k := fcOrigins - 1; k >= 0; k-- {
		if o := n - fcBacktestH - fcOriginStep*k; o >= 1 {
			out = append(out, o)
		}
	}
	return out
}

// seasonalScale is, for each day o, the mean absolute change from the same
// weekday a week before over the clean pairs before o - MASE's scale.
func seasonalScale(s *demandSeries) []float64 {
	out := make([]float64, len(s.Qty)+1)
	sum, n := 0.0, 0
	for t := 0; t <= len(s.Qty); t++ {
		if n > 0 {
			out[t] = sum / float64(n)
		}
		if t < len(s.Qty) && t >= 7 && s.Flag[t] == dayClean && s.Flag[t-7] == dayClean {
			sum += math.Abs(s.Qty[t] - s.Qty[t-7])
			n++
		}
	}
	return out
}

// backtestGroup scores every method on a sample and chooses one.
func backtestGroup(sample []*fcSeries) (string, []btScore) {
	methods := fcMethods()
	acc := map[string]*btAcc{}
	for _, m := range methods {
		acc[m.name] = &btAcc{}
	}
	for _, s := range sample {
		origins := backtestOrigins(len(s.Qty))
		if len(origins) == 0 {
			continue
		}
		scale := seasonalScale(s.demandSeries)
		for _, m := range methods {
			a := acc[m.name]
			w := newWalk(m, s.Start)
			oi := 0
			for i := 0; i < len(s.Qty); i++ {
				if oi < len(origins) && i == origins[oi] {
					oi++
					if i >= m.minDays && w.seen > 0 {
						f := w.forecast(fcBacktestH)
						scored := false
						for j := 0; j < fcBacktestH && i+j < len(s.Qty); j++ {
							if s.Flag[i+j] != dayClean {
								continue
							}
							x := s.Qty[i+j]
							e := math.Abs(f[j] - x)
							a.absErr += e
							a.sumF += f[j]
							a.sumA += x
							a.n++
							if sc := scale[i]; sc > 0 {
								a.scaled += e / sc
								a.scaledN++
							}
							scored = true
						}
						if scored {
							a.origins++
						}
					}
				}
				w.step(s.Qty[i], s.Flag[i] == dayClean)
			}
		}
	}

	sn := acc[fcMethodSNaive]
	var scores []btScore
	chosen, chosenW := "", 0.0
	for _, m := range methods {
		a := acc[m.name]
		if a.n == 0 || a.sumA <= 0 {
			continue
		}
		sc := btScore{Method: m.name, Series: len(sample), Origins: a.origins,
			MAE: a.absErr / float64(a.n), Bias: (a.sumF - a.sumA) / a.sumA, WAPE: a.absErr / a.sumA}
		if a.scaledN > 0 {
			sc.MASE = a.scaled / float64(a.scaledN)
		}
		scores = append(scores, sc)
		if sn.origins > 0 && float64(a.origins) < fcCoverage*float64(sn.origins) {
			continue
		}
		if chosen == "" || sc.WAPE < chosenW {
			chosen, chosenW = m.name, sc.WAPE
		}
	}
	switch {
	case chosen == "":
		chosen = fcFallbackMethod
	case sn.n > 0 && sn.sumA > 0 && chosenW >= sn.absErr/sn.sumA:
		chosen = fcMethodSNaive // nothing beat the benchmark
	}
	for i := range scores {
		scores[i].Chosen = scores[i].Method == chosen
	}
	return chosen, scores
}

// fitSeries walks a series with a method to yesterday: the path from today and
// the spread of the recent one-step errors.
func fitSeries(s *demandSeries, m fcMethod, h int) ([]float64, float64) {
	if len(s.Qty) < m.minDays {
		m, _ = fcMethodByName(fcFallbackMethod)
	}
	w := newWalk(m, s.Start)
	cut := len(s.Qty) - fcSigmaDays
	var sse float64
	var n int
	for i, x := range s.Qty {
		if e, ok := w.step(x, s.Flag[i] == dayClean); ok && i >= cut {
			sse += e * e
			n++
		}
	}
	sigma := 0.0
	if n > 0 {
		sigma = math.Sqrt(sse / float64(n))
	}
	if w.seen == 0 {
		return make([]float64, h), sigma
	}
	return clampNonNeg(w.forecast(h)), sigma
}

// sumSeries adds series up day by day; a day is clean when any member's is.
func sumSeries(members []*fcSeries) *demandSeries {
	start := members[0].Start
	for _, m := range members[1:] {
		if m.Start.Before(start) {
			start = m.Start
		}
	}
	end := planYesterday()
	n := int(end.Sub(start).Hours()/24) + 1
	out := &demandSeries{Start: start, Qty: make([]float64, n), Flag: make([]byte, n)}
	for i := range out.Flag {
		out.Flag[i] = dayStockout // until a member says otherwise
	}
	for _, m := range members {
		off := int(m.Start.Sub(start).Hours() / 24)
		for i, q := range m.Qty {
			j := off + i
			if j < 0 || j >= n || m.Flag[i] != dayClean {
				continue
			}
			out.Qty[j] += q
			out.Flag[j] = dayClean
		}
	}
	return out
}

// planKey is the one key a forecast is stored and read under: the item's code
// (else its id) and the location's code (else its id). Documents name a store
// or an item either way; under one key they are one series.
func planKey(items map[string]planItem, locs requestLocations, sku, loc string) (string, string) {
	if it, ok := items[sku]; ok {
		sku = firstNonEmpty(it.Code, it.ID)
	}
	if l := locs.get(loc); l != nil {
		loc = firstNonEmpty(l.Code, l.ID)
	}
	return sku, loc
}

// mergeSeries folds the parts of one item at one location into one series. A
// day is clean only when every part's is: a stockout is the store's, whichever
// name recorded it.
func mergeSeries(parts []*demandSeries) *demandSeries {
	if len(parts) == 1 {
		return parts[0]
	}
	start := parts[0].Start
	for _, p := range parts[1:] {
		if p.Start.Before(start) {
			start = p.Start
		}
	}
	n := int(planYesterday().Sub(start).Hours()/24) + 1
	out := &demandSeries{Start: start, Qty: make([]float64, n), Flag: make([]byte, n)}
	for _, p := range parts {
		off := int(p.Start.Sub(start).Hours() / 24)
		for i, q := range p.Qty {
			if j := off + i; j >= 0 && j < n {
				out.Qty[j] += q
				if p.Flag[i] != dayClean {
					out.Flag[j] = p.Flag[i]
				}
			}
		}
	}
	return out
}

// isSparse says a series is too thin to fit alone.
func isSparse(s *demandSeries) bool {
	selling, clean := 0, 0
	for i, q := range s.Qty {
		if s.Flag[i] == dayClean {
			clean++
			if q > 0 {
				selling++
			}
		}
	}
	return selling < fcSparseSellingDays || clean < fcSparseCleanDays
}

func groupLabel(v string) string {
	if strings.TrimSpace(v) == "" {
		return "(none)"
	}
	return v
}

// runForecast forecasts every covered location, a cluster at a time.
func runForecast(in forecastInput) (ForecastCounts, error) {
	var counts ForecastCounts
	clusters := map[string][]*requestLocation{}
	labels := map[string]string{}
	for _, l := range in.Covered {
		k, lbl := clusterKey(l)
		clusters[k] = append(clusters[k], l)
		labels[k] = lbl
	}
	keys := make([]string, 0, len(clusters))
	for k := range clusters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	od := map[string]*overrideDay{}
	for _, k := range keys {
		if err := forecastCluster(in, clusters[k], labels[k], &counts, od); err != nil {
			return counts, fmt.Errorf("cluster %s: %w", labels[k], err)
		}
	}
	today := in.Today.Format("2006-01-02")
	if err := recordOverrideDays(in.Schema, today, in.Today.AddDate(0, 0, -1).Format("2006-01-02"), od); err != nil {
		return counts, err
	}
	return counts, nil
}

// forecastCluster is one cluster's pass: load, mark, back-test, fit, adjust,
// write.
func forecastCluster(in forecastInput, locs []*requestLocation, label string, counts *ForecastCounts, od map[string]*overrideDay) error {
	var refs []string
	for _, l := range locs {
		refs = append(refs, l.ID)
		if l.Code != "" && l.Code != l.ID {
			refs = append(refs, l.Code)
		}
	}
	raw, err := loadDemandSeries(in.Schema, refs, in.HistoryDays)
	if err != nil {
		return err
	}
	parts := map[string][]*demandSeries{}
	for _, s := range raw {
		sku, loc := planKey(in.Items, in.Locs, s.SKU, s.Location)
		parts[sku+"|"+loc] = append(parts[sku+"|"+loc], s)
	}
	keys := make([]string, 0, len(parts))
	for k := range parts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var all []*fcSeries
	for _, k := range keys {
		s := mergeSeries(parts[k])
		i := strings.Index(k, "|")
		s.SKU, s.Location = k[:i], k[i+1:]
		it, ok := in.Items[s.SKU]
		if !ok {
			it = planItem{ID: s.SKU, Code: s.SKU}
		}
		loc := in.Locs.get(s.Location)
		fs := &fcSeries{demandSeries: s, item: it, loc: loc, events: eventsFor(in.Events, it, loc)}
		markEventDays(s, fs.events)
		markOutliers(s, in.OutlierFactor)
		fs.sparse = isSparse(s)
		all = append(all, fs)
	}
	counts.Series += len(all)

	// 323.19: back-test per category within the cluster.
	byCat := map[string][]*fcSeries{}
	for _, s := range all {
		c := strings.ToUpper(strings.TrimSpace(s.item.Category))
		byCat[c] = append(byCat[c], s)
	}
	method := map[string]string{}
	var btRows []btScore
	var btGroups []string
	for cat, members := range byCat {
		var dense []*fcSeries
		for _, s := range members {
			if !s.sparse {
				dense = append(dense, s)
			}
		}
		sort.SliceStable(dense, func(i, j int) bool { return dense[i].cleanDays() > dense[j].cleanDays() })
		if len(dense) > fcSampleSeries {
			dense = dense[:fcSampleSeries]
		}
		chosen, scores := backtestGroup(dense)
		method[cat] = chosen
		grp := groupLabel(members[0].item.Category) + " x " + label
		for _, sc := range scores {
			btRows = append(btRows, sc)
			btGroups = append(btGroups, grp)
		}
		counts.Groups++
	}
	if err := writeBacktest(in.Schema, in.Version, btGroups, btRows); err != nil {
		return err
	}
	methodFor := func(it planItem) fcMethod {
		m, ok := fcMethodByName(method[strings.ToUpper(strings.TrimSpace(it.Category))])
		if !ok {
			m, _ = fcMethodByName(fcFallbackMethod)
		}
		return m
	}

	// 323.18: dense series alone, sparse ones pooled per family x cluster.
	var rows []*fcRow
	pools := map[string][]*fcSeries{}
	for _, s := range all {
		if s.sparse {
			fam := strings.TrimSpace(s.item.Family)
			key := "F|" + strings.ToUpper(fam)
			if fam == "" {
				key = "C|" + strings.ToUpper(strings.TrimSpace(s.item.Category))
			}
			pools[key] = append(pools[key], s)
			continue
		}
		m := methodFor(s.item)
		path, sigma := fitSeries(s.demandSeries, m, fcHorizon)
		rows = append(rows, &fcRow{SKU: s.SKU, Location: s.Location, Method: m.name, Level: fcLevelItem,
			Confidence: fcConfidenceNormal, Path: path, Sigma: sigma, item: s.item, loc: s.loc})
		counts.Dense++
	}
	poolKeys := make([]string, 0, len(pools))
	for k := range pools {
		poolKeys = append(poolKeys, k)
	}
	sort.Strings(poolKeys)
	for _, k := range poolKeys {
		members := pools[k]
		m := methodFor(members[0].item)
		aggPath, aggSigma := fitSeries(sumSeries(members), m, fcHorizon)
		mu := meanOf(aggPath)
		shares := make([]float64, len(members))
		total := 0.0
		for i, s := range members {
			shares[i], _ = s.recent(fcShareDays)
			total += shares[i]
		}
		for i, s := range members {
			share := 1 / float64(len(members))
			if total > 0 {
				share = shares[i] / total
			}
			path := make([]float64, len(aggPath))
			for d := range aggPath {
				path[d] = share * aggPath[d]
			}
			sigma := math.Sqrt(share*share*aggSigma*aggSigma + share*(1-share)*mu)
			rows = append(rows, &fcRow{SKU: s.SKU, Location: s.Location, Method: m.name, Level: fcLevelFamilyCluster,
				Confidence: fcConfidenceLow, Path: path, Sigma: sigma, item: s.item, loc: s.loc})
			counts.Sparse++
		}
	}

	// 323.21: launch items replace their model row while they are new.
	rows, counts.Launch = addLaunchRows(in, locs, rows, counts.Launch)

	// 323.22 then 323.20 on every row.
	for _, r := range rows {
		model := append([]float64(nil), r.Path...)
		ev := eventsFor(in.Events, r.item, r.loc)
		if len(applyEvents(model, in.Today, ev)) > 0 {
			counts.EventLifted++
		}
		r.ModelRate = meanOf(model)
		o := pickOverride(in.Overrides, r.item, r.loc)
		if o == nil {
			r.Path = model
			continue
		}
		applyOverride(r.Path, o)
		applyEvents(r.Path, in.Today, ev)
		if r.ModelRate > 0 {
			r.Sigma *= meanOf(r.Path) / r.ModelRate
		}
		r.Override = o.Code
		counts.Overridden++
		d := od[o.Code]
		if d == nil {
			d = &overrideDay{}
			od[o.Code] = d
		}
		d.Series++
		d.Model += model[0]
		d.Override += r.Path[0]
		d.SKUs = append(d.SKUs, r.SKU)
		d.Locations = append(d.Locations, r.Location)
	}
	return writeForecastRows(in.Schema, in.Version, refs, rows)
}

// addLaunchRows forecasts the new items with an analogue (323.21) at the
// locations where the analogue sells or the item already has a series.
func addLaunchRows(in forecastInput, locs []*requestLocation, rows []*fcRow, n int) ([]*fcRow, int) {
	rates := map[string]float64{}
	famRates := map[string][]float64{}
	at := map[string]int{}
	for i, r := range rows {
		m := meanOf(r.Path)
		rates[r.SKU+"|"+r.Location] = m
		at[r.SKU+"|"+r.Location] = i
		if r.loc != nil && strings.TrimSpace(r.item.Family) != "" {
			k := strings.ToUpper(strings.TrimSpace(r.item.Family)) + "|" + r.loc.Code
			famRates[k] = append(famRates[k], m)
		}
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(in.Items))
	for _, it := range in.Items {
		if !seen[it.ID] {
			seen[it.ID] = true
			ids = append(ids, it.ID)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		it := in.Items[id]
		age, isNew := launchAge(it, in.Today, in.Ramp)
		if !isNew {
			continue
		}
		analogue, ok := in.Items[strings.TrimSpace(it.Analogue)]
		if !ok {
			continue
		}
		for _, loc := range locs {
			sku, lk := firstNonEmpty(it.Code, it.ID), firstNonEmpty(loc.Code, loc.ID)
			idx, has := at[sku+"|"+lk]
			base, src := launchBase(it, analogue, loc, locs, rates, famRates)
			if base <= 0 && !has {
				continue
			}
			path := launchPath(base, age, in.Ramp, fcHorizon)
			row := &fcRow{SKU: sku, Location: lk, Method: "launch from " + firstNonEmpty(src, "nothing yet"),
				Level: fcLevelLaunch, Confidence: fcConfidenceLow, Path: path, Sigma: math.Sqrt(meanOf(path)), item: it, loc: loc}
			if has {
				rows[idx] = row
			} else {
				rows = append(rows, row)
			}
			n++
		}
	}
	return rows, n
}

// writeBacktest replaces today's scores for the groups written.
func writeBacktest(schema, version string, groups []string, scores []btScore) error {
	if len(scores) == 0 {
		return nil
	}
	day := version
	if i := strings.LastIndex(version, "-r"); i > 0 {
		day = version[:i]
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.planning_backtest WHERE model_version LIKE $1 || '%%' AND grp = ANY($2)`, schema),
		day, pq.Array(groups)); err != nil {
		return err
	}
	var method []string
	var series, origins []int64
	var mae, bias, wape, mase []float64
	var chosen []bool
	for _, s := range scores {
		method = append(method, s.Method)
		series = append(series, int64(s.Series))
		origins = append(origins, int64(s.Origins))
		mae = append(mae, round4(s.MAE))
		bias = append(bias, round4(s.Bias))
		wape = append(wape, round4(s.WAPE))
		mase = append(mase, round4(s.MASE))
		chosen = append(chosen, s.Chosen)
	}
	_, err := db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.planning_backtest (model_version, grp, method, series, origins, mae, bias, wape, mase, chosen)
		SELECT $1, u.grp, u.method, u.series, u.origins, u.mae, u.bias, u.wape, u.mase, u.chosen
		  FROM unnest($2::text[], $3::text[], $4::int[], $5::int[], $6::float8[], $7::float8[], $8::float8[], $9::float8[], $10::bool[])
		       AS u(grp, method, series, origins, mae, bias, wape, mase, chosen)`, schema),
		version, pq.Array(groups), pq.Array(method), pq.Array(series), pq.Array(origins),
		pq.Array(mae), pq.Array(bias), pq.Array(wape), pq.Array(mase), pq.Array(chosen))
	return err
}

// writeForecastRows upserts a cluster's rows in batches, then drops the rows
// at its locations this run did not write.
func writeForecastRows(schema, version string, refs []string, rows []*fcRow) error {
	for start := 0; start < len(rows); start += fcWriteBatch {
		end := start + fcWriteBatch
		if end > len(rows) {
			end = len(rows)
		}
		var sku, loc, method, level, ovr, path, conf []string
		var rate, model, sigma []float64
		for _, r := range rows[start:end] {
			rounded := make([]float64, len(r.Path))
			for i, v := range r.Path {
				rounded[i] = math.Round(v*1000) / 1000
			}
			pj, _ := json.Marshal(rounded)
			sku = append(sku, r.SKU)
			loc = append(loc, r.Location)
			method = append(method, r.Method)
			level = append(level, r.Level)
			ovr = append(ovr, r.Override)
			path = append(path, string(pj))
			conf = append(conf, r.Confidence)
			rate = append(rate, round4(meanOf(r.Path)))
			model = append(model, round4(r.ModelRate))
			sigma = append(sigma, round4(r.Sigma))
		}
		if _, err := db.DB.Exec(fmt.Sprintf(`
			INSERT INTO %s.planning_forecast (sku, location_code, method, level, daily_rate, model_rate, override_code,
			       path, sigma_daily, confidence, model_version, computed_at)
			SELECT u.sku, u.loc, u.method, u.level, u.rate, u.model, u.ovr, u.path::jsonb, u.sigma, u.conf, $11, CURRENT_TIMESTAMP
			  FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::float8[], $6::float8[], $7::text[], $8::text[],
			              $9::float8[], $10::text[]) AS u(sku, loc, method, level, rate, model, ovr, path, sigma, conf)
			ON CONFLICT (sku, location_code) DO UPDATE SET
			       method = EXCLUDED.method, level = EXCLUDED.level, daily_rate = EXCLUDED.daily_rate,
			       model_rate = EXCLUDED.model_rate, override_code = EXCLUDED.override_code, path = EXCLUDED.path,
			       sigma_daily = EXCLUDED.sigma_daily, confidence = EXCLUDED.confidence,
			       model_version = EXCLUDED.model_version, computed_at = EXCLUDED.computed_at`, schema),
			pq.Array(sku), pq.Array(loc), pq.Array(method), pq.Array(level), pq.Array(rate), pq.Array(model),
			pq.Array(ovr), pq.Array(path), pq.Array(sigma), pq.Array(conf), version); err != nil {
			return err
		}
	}
	_, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.planning_forecast WHERE location_code = ANY($1) AND model_version <> $2`, schema),
		pq.Array(refs), version)
	return err
}

// plannedForecast is one stored forecast, as replenishment reads it.
type plannedForecast struct {
	Rate, Sigma                         float64
	Path                                []float64
	Method, Level, Confidence, Override string
}

// over is the demand over the next days: the path, then its last value.
func (f plannedForecast) over(days float64) float64 {
	if days <= 0 {
		return 0
	}
	whole := int(days)
	sum := 0.0
	for d := 0; d < whole; d++ {
		if d < len(f.Path) {
			sum += f.Path[d]
		} else if len(f.Path) > 0 {
			sum += f.Path[len(f.Path)-1]
		} else {
			sum += f.Rate
		}
	}
	frac := days - float64(whole)
	if frac > 0 {
		if whole < len(f.Path) {
			sum += frac * f.Path[whole]
		} else {
			sum += frac * f.Rate
		}
	}
	return sum
}

// loadForecasts reads the stored forecasts at some locations, keyed
// "sku|location".
func loadForecasts(schema string, refs []string) (map[string]plannedForecast, error) {
	out := map[string]plannedForecast{}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, location_code, daily_rate::float8, sigma_daily::float8, path::text, method, level, confidence, override_code
		  FROM %s.planning_forecast WHERE location_code = ANY($1)`, schema), pq.Array(refs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sku, loc, path string
		var f plannedForecast
		if err := rows.Scan(&sku, &loc, &f.Rate, &f.Sigma, &path, &f.Method, &f.Level, &f.Confidence, &f.Override); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(path), &f.Path)
		out[sku+"|"+loc] = f
	}
	return out, rows.Err()
}

// ForecastRow is one forecast as the forecast report shows it.
type ForecastRow struct {
	SKU        string  `json:"sku"`
	Location   string  `json:"location"`
	Method     string  `json:"method"`
	Level      string  `json:"level"`
	DailyRate  float64 `json:"daily_rate"`
	ModelRate  float64 `json:"model_rate"`
	Override   string  `json:"override"`
	Sigma      float64 `json:"sigma_daily"`
	Next28     float64 `json:"next_28_days"`
	Confidence string  `json:"confidence"`
	Computed   string  `json:"computed"`
}

// Forecasts lists the stored forecasts, optionally for one location or item.
func Forecasts(tenantID, location, sku string, limit int) ([]ForecastRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, location_code, method, level, daily_rate::float8, model_rate::float8, override_code, sigma_daily::float8,
		       path::text, confidence, to_char(computed_at AT TIME ZONE public.erp_business_tz(), 'YYYY-MM-DD HH24:MI')
		  FROM %s.planning_forecast
		 WHERE ($1 = '' OR location_code = $1) AND ($2 = '' OR sku = $2)
		 ORDER BY daily_rate DESC, sku, location_code LIMIT $3`, schema), strings.TrimSpace(location), strings.TrimSpace(sku), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ForecastRow{}
	for rows.Next() {
		var r ForecastRow
		var path string
		if err := rows.Scan(&r.SKU, &r.Location, &r.Method, &r.Level, &r.DailyRate, &r.ModelRate, &r.Override, &r.Sigma,
			&path, &r.Confidence, &r.Computed); err != nil {
			return nil, err
		}
		f := plannedForecast{Rate: r.DailyRate}
		_ = json.Unmarshal([]byte(path), &f.Path)
		r.Next28 = round2(f.over(28))
		r.DailyRate, r.ModelRate, r.Sigma = round2(r.DailyRate), round2(r.ModelRate), round2(r.Sigma)
		out = append(out, r)
	}
	return out, rows.Err()
}

// AccuracyRow is one method's latest back-test in one group.
type AccuracyRow struct {
	Group   string  `json:"group"`
	Method  string  `json:"method"`
	Chosen  string  `json:"chosen"`
	Series  int     `json:"series"`
	Origins int     `json:"origins"`
	MAE     float64 `json:"mae"`
	Bias    float64 `json:"bias_pct"`
	WAPE    float64 `json:"wape_pct"`
	MASE    float64 `json:"mase"`
	Version string  `json:"version"`
}

// ForecastAccuracy is the latest back-test of every group.
func ForecastAccuracy(tenantID, group string) ([]AccuracyRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT b.grp, b.method, b.chosen, b.series, b.origins, b.mae::float8, b.bias::float8, b.wape::float8, b.mase::float8, b.model_version
		  FROM %[1]s.planning_backtest b
		  JOIN (SELECT grp, MAX(computed_at) AS at FROM %[1]s.planning_backtest GROUP BY grp) l
		    ON l.grp = b.grp AND l.at = b.computed_at
		 WHERE ($1 = '' OR b.grp ILIKE '%%' || $1 || '%%')
		 ORDER BY b.grp, b.chosen DESC, b.wape`, schema), strings.TrimSpace(group))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccuracyRow{}
	for rows.Next() {
		var r AccuracyRow
		var chosen bool
		if err := rows.Scan(&r.Group, &r.Method, &chosen, &r.Series, &r.Origins, &r.MAE, &r.Bias, &r.WAPE, &r.MASE, &r.Version); err != nil {
			return nil, err
		}
		if chosen {
			r.Chosen = "Yes"
		}
		r.MAE, r.MASE = round2(r.MAE), round2(r.MASE)
		r.Bias, r.WAPE = round2(r.Bias*100), round2(r.WAPE*100)
		out = append(out, r)
	}
	return out, rows.Err()
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "planning-forecast", Label: "Demand forecast", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "sku", Label: "Item"},
			{Key: "location", Label: "Location"},
			{Key: "daily_rate", Label: "Per day"},
			{Key: "next_28_days", Label: "Next 28 days"},
			{Key: "model_rate", Label: "Model per day"},
			{Key: "override", Label: "Override"},
			{Key: "sigma_daily", Label: "Spread per day"},
			{Key: "method", Label: "Method"},
			{Key: "level", Label: "Level"},
			{Key: "confidence", Label: "Confidence"},
			{Key: "computed", Label: "Computed"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "sku", Label: "Item (optional)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := Forecasts(tenantID, params["location"], params["sku"], 0)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
	RegisterReport(ReportDefinition{
		ID: "forecast-accuracy", Label: "Forecast accuracy (back-test)", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "group", Label: "Category x cluster"},
			{Key: "method", Label: "Method"},
			{Key: "chosen", Label: "Chosen"},
			{Key: "wape_pct", Label: "WAPE %"},
			{Key: "bias_pct", Label: "Bias %"},
			{Key: "mae", Label: "MAE"},
			{Key: "mase", Label: "MASE"},
			{Key: "series", Label: "Series"},
			{Key: "origins", Label: "Cut-offs"},
			{Key: "version", Label: "Run"},
		},
		Params: []ReportParam{
			{Key: "group", Label: "Group (optional)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := ForecastAccuracy(tenantID, params["group"])
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
