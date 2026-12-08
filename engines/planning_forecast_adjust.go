package engines

// Items 323.20-323.22 (asks 323 and 331): what a planner adds to the model.
//
//   - 323.20 Events. A PlanningEvent lifts demand by a percent over its dates
//     for its scope. A past event day is marked so the model does not learn
//     the lift as normal demand; a future one lifts the forecast path. Where
//     two events cover the same day the larger lift applies, never both.
//   - 323.21 Launch. An item with "Forecast like" (analogue_item) is forecast
//     from that item while it is new: the analogue's rate at the location
//     (else the analogue's average in the cluster, else the family's average
//     at the location), times the launch ramp (planning.launch_ramp, one
//     percent per two weeks after the item was created). It is new while the
//     ramp lasts, or while its lifecycle stage says Launch.
//   - 323.22 Overrides. An Approved, unexpired ForecastOverride replaces an
//     item's rate or changes a family's or category's forecast by a percent.
//     Item beats family beats category, and an override for one location
//     beats one for all. Approval runs through the maker-checker engine
//     (approval_rules seeded by the migration), so a save can never mark one
//     Approved; DecideApproval stamps who approved it and when. Each night the
//     run writes what the override said and what the model said for the
//     covered series (planning_override_days), and the next night what sold,
//     so the override is scored against the model (FPP 4.7).
//
// Order on a path: the model (or launch) path, then the override, then the
// events - an override restates the base demand, and an event lifts whatever
// the base is.

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// ForecastOverrideDoctype is the record type of 323.22.
const (
	ForecastOverrideDoctype = "ForecastOverride"
	PlanningPolicyDoctype   = "PlanningPolicy"
	PlanningEventDoctype    = "PlanningEvent"
)

// launchBlockDays is one step of the launch ramp.
const launchBlockDays = 14

// planningEvent is one Active PlanningEvent.
type planningEvent struct {
	Code, Scope, Value string
	From, To           time.Time
	Uplift             float64 // percent
}

// planningScopeMatch reports whether an item at a location falls in a scope.
// Values compare without case; a location matches by id or code, an item by
// id or code.
func planningScopeMatch(scope, value string, it planItem, loc *requestLocation) bool {
	v := strings.TrimSpace(value)
	eq := func(cands ...string) bool {
		for _, c := range cands {
			if c != "" && strings.EqualFold(strings.TrimSpace(c), v) {
				return true
			}
		}
		return false
	}
	switch scope {
	case "All":
		return true
	case "Item":
		return eq(it.ID, it.Code)
	case "Product family":
		return eq(it.Family)
	case "Category":
		return eq(it.Category)
	}
	if loc == nil {
		return false
	}
	switch scope {
	case "Location":
		return eq(loc.ID, loc.Code)
	case "Cluster":
		return eq(loc.Cluster)
	case "Legal entity":
		return eq(loc.LegalEntity)
	}
	return false
}

func (e planningEvent) covers(it planItem, loc *requestLocation) bool {
	return planningScopeMatch(e.Scope, e.Value, it, loc)
}

// planningMasterStatus is the status a planning master is read by: the data
// field a save writes, else the row's status column.
const planningMasterStatus = `COALESCE(NULLIF(data->>'status', ''), status, '')`

// loadPlanningEvents reads the Active events that end on or after from.
func loadPlanningEvents(schema string, from time.Time) ([]planningEvent, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'code', id), COALESCE(data->>'scope_type', ''), COALESCE(data->>'scope_value', ''),
		       COALESCE(data->>'start_date', ''), COALESCE(data->>'end_date', ''), COALESCE(data->>'uplift_pct', '0')
		  FROM %s.documents
		 WHERE doctype = 'PlanningEvent' AND deleted_at IS NULL AND %s = 'Active'`, schema, planningMasterStatus))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []planningEvent
	for rows.Next() {
		var e planningEvent
		var start, end, uplift string
		if err := rows.Scan(&e.Code, &e.Scope, &e.Value, &start, &end, &uplift); err != nil {
			return nil, err
		}
		var ok1, ok2 bool
		e.From, ok1 = planDate(start)
		e.To, ok2 = planDate(end)
		e.Uplift, _ = strconv.ParseFloat(strings.TrimSpace(uplift), 64)
		if !ok1 || !ok2 || e.To.Before(from) || e.Uplift <= -100 {
			continue
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// eventsFor keeps the events that cover one item at one location.
func eventsFor(events []planningEvent, it planItem, loc *requestLocation) []planningEvent {
	var out []planningEvent
	for _, e := range events {
		if e.covers(it, loc) {
			out = append(out, e)
		}
	}
	return out
}

// markEventDays marks the clean days an event covered, so the model does not
// learn the lift as normal demand.
func markEventDays(s *demandSeries, events []planningEvent) {
	for _, e := range events {
		for d := e.From; !d.After(e.To); d = d.AddDate(0, 0, 1) {
			if i := s.index(d); i >= 0 && s.Flag[i] == dayClean {
				s.Flag[i] = dayEvent
			}
		}
	}
}

// eventLift is the multiplier on one day: the largest lift among the events
// covering it, 1 when none does.
func eventLift(events []planningEvent, d time.Time) float64 {
	lift, any := 0.0, false
	for _, e := range events {
		if d.Before(e.From) || d.After(e.To) {
			continue
		}
		if !any || e.Uplift > lift {
			lift, any = e.Uplift, true
		}
	}
	if !any {
		return 1
	}
	return 1 + lift/100
}

// applyEvents lifts a path that starts on day start; it returns the codes of
// the events that changed it.
func applyEvents(path []float64, start time.Time, events []planningEvent) []string {
	if len(events) == 0 {
		return nil
	}
	used := map[string]bool{}
	for i := range path {
		d := start.AddDate(0, 0, i)
		if m := eventLift(events, d); m != 1 {
			path[i] *= m
			for _, e := range events {
				if !d.Before(e.From) && !d.After(e.To) {
					used[e.Code] = true
				}
			}
		}
	}
	var codes []string
	for c := range used {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	return codes
}

// forecastOverride is one Approved, unexpired ForecastOverride.
type forecastOverride struct {
	Code, Scope, Value, Location string
	Rate                         float64
	HasRate                      bool
	Pct                          float64
}

// overrideScopeRank orders the scopes, most specific highest.
var overrideScopeRank = map[string]int{"Item": 3, "Product family": 2, "Category": 1}

// loadForecastOverrides reads the overrides in force today.
func loadForecastOverrides(schema, today string) ([]forecastOverride, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'code', id), COALESCE(data->>'scope_type', ''), COALESCE(data->>'scope_value', ''),
		       COALESCE(data->>'location_code', ''), COALESCE(data->>'daily_rate', ''), COALESCE(data->>'change_pct', '')
		  FROM %s.documents
		 WHERE doctype = 'ForecastOverride' AND deleted_at IS NULL AND %s = 'Approved'
		   AND COALESCE(data->>'expires_on', '') >= $1`, schema, planningMasterStatus), today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []forecastOverride
	for rows.Next() {
		var o forecastOverride
		var rate, pct string
		if err := rows.Scan(&o.Code, &o.Scope, &o.Value, &o.Location, &rate, &pct); err != nil {
			return nil, err
		}
		if _, ok := overrideScopeRank[o.Scope]; !ok {
			continue
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(rate), 64); err == nil && v >= 0 && o.Scope == "Item" {
			o.Rate, o.HasRate = v, true
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(pct), 64); err == nil && v > -100 {
			o.Pct = v
		}
		if !o.HasRate && o.Pct == 0 {
			continue // says nothing
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// pickOverride is the override that wins for one item at one location.
func pickOverride(list []forecastOverride, it planItem, loc *requestLocation) *forecastOverride {
	var best *forecastOverride
	bestRank := -1
	for i := range list {
		o := &list[i]
		if !planningScopeMatch(o.Scope, o.Value, it, loc) {
			continue
		}
		rank := overrideScopeRank[o.Scope] * 2
		if strings.TrimSpace(o.Location) != "" {
			if loc == nil || !(strings.EqualFold(o.Location, loc.Code) || strings.EqualFold(o.Location, loc.ID)) {
				continue
			}
			rank++
		}
		if rank > bestRank || (rank == bestRank && o.Code < best.Code) {
			best, bestRank = o, rank
		}
	}
	return best
}

// applyOverride restates a path in place. A rate keeps the path's shape and
// moves its mean to the rate; a change scales it.
func applyOverride(path []float64, o *forecastOverride) {
	if o == nil {
		return
	}
	if o.HasRate {
		m := meanOf(path)
		for i := range path {
			if m > 0 {
				path[i] *= o.Rate / m
			} else {
				path[i] = o.Rate
			}
		}
		return
	}
	for i := range path {
		path[i] *= 1 + o.Pct/100
	}
}

// parseLaunchRamp reads planning.launch_ramp: percents, comma separated.
func parseLaunchRamp(s string) []float64 {
	var out []float64
	for _, p := range strings.Split(s, ",") {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || v < 0 || v > 1000 {
			return parseLaunchRamp(planningDefaultLaunchRamp)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return parseLaunchRamp(planningDefaultLaunchRamp)
	}
	return out
}

// launchAge is how many days an item has been on sale, and whether it is
// still new: within the ramp, or its lifecycle stage says Launch.
func launchAge(it planItem, today time.Time, ramp []float64) (int, bool) {
	if strings.TrimSpace(it.Analogue) == "" {
		return 0, false
	}
	created, ok := planDate(it.Created)
	age := 0
	if ok {
		age = int(today.Sub(created).Hours() / 24)
	}
	if age < 0 {
		age = 0
	}
	if strings.EqualFold(strings.TrimSpace(it.Lifecycle), "Launch") {
		return age, true
	}
	return age, ok && age < len(ramp)*launchBlockDays
}

// launchPath is a launch item's path: base rate times the ramp step of each
// day; past the last step the last step holds.
func launchPath(base float64, age int, ramp []float64, h int) []float64 {
	out := make([]float64, h)
	for d := range out {
		step := (age + d) / launchBlockDays
		if step >= len(ramp) {
			step = len(ramp) - 1
		}
		out[d] = base * ramp[step] / 100
	}
	return out
}

// launchBase is where a launch item's rate comes from at one location: the
// analogue there, else the analogue's mean in the cluster, else the family's
// mean at the location. rates is the run's model rate by sku|location for
// every item of the cluster.
func launchBase(it planItem, analogue planItem, loc *requestLocation, clusterLocs []*requestLocation,
	rates map[string]float64, familyRates map[string][]float64) (float64, string) {
	at := func(sku string, l *requestLocation) (float64, bool) {
		if sku == "" {
			return 0, false
		}
		for _, k := range []string{l.Code, l.ID} {
			if r, ok := rates[sku+"|"+k]; ok && k != "" {
				return r, true
			}
		}
		return 0, false
	}
	for _, sku := range []string{analogue.Code, analogue.ID} {
		if r, ok := at(sku, loc); ok {
			return r, "analogue"
		}
	}
	var sum float64
	var n int
	for _, l := range clusterLocs {
		for _, sku := range []string{analogue.Code, analogue.ID} {
			if r, ok := at(sku, l); ok {
				sum += r
				n++
				break
			}
		}
	}
	if n > 0 {
		return sum / float64(n), "analogue in cluster"
	}
	if fam := strings.TrimSpace(it.Family); fam != "" {
		if v := familyRates[strings.ToUpper(fam)+"|"+loc.Code]; len(v) > 0 {
			return meanOf(v), "family"
		}
	}
	return 0, ""
}

// overrideDay is what one override said today across the series it covers.
type overrideDay struct {
	Series          int
	Model, Override float64
	SKUs, Locations []string
}

// recordOverrideDays scores yesterday's rows with what sold and writes
// today's. It runs after demand is rebuilt, so yesterday is complete.
func recordOverrideDays(schema, today, yesterday string, days map[string]*overrideDay) error {
	for code, d := range days {
		if _, err := db.DB.Exec(fmt.Sprintf(`
			UPDATE %[1]s.planning_override_days o
			   SET actual_qty = COALESCE((
			       SELECT SUM(x.sales + x.lost) FROM %[1]s.planning_demand_daily x
			         JOIN unnest($3::text[], $4::text[]) AS c(sku, loc) ON c.sku = x.sku AND c.loc = x.location_code
			        WHERE x.day = $2::date), 0)
			 WHERE o.override_code = $1 AND o.day = $2::date`, schema),
			code, yesterday, pq.Array(d.SKUs), pq.Array(d.Locations)); err != nil {
			return err
		}
		if _, err := db.DB.Exec(fmt.Sprintf(`
			INSERT INTO %s.planning_override_days (day, override_code, series, model_qty, override_qty)
			VALUES ($1::date, $2, $3, $4, $5)
			ON CONFLICT (day, override_code) DO UPDATE
			   SET series = EXCLUDED.series, model_qty = EXCLUDED.model_qty, override_qty = EXCLUDED.override_qty`, schema),
			today, code, d.Series, round2(d.Model), round2(d.Override)); err != nil {
			return err
		}
	}
	return nil
}

// StampForecastOverrideApproval writes who approved an override and when. It
// runs from the approval decision hook once the decision has committed.
func StampForecastOverrideApproval(tenantID, docID, actorUserID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	_, err = db.DB.Exec(fmt.Sprintf(`
		UPDATE %s.documents
		   SET data = data || jsonb_build_object('approved_by', $1::text, 'approved_on', $2::text), updated_at = CURRENT_TIMESTAMP
		 WHERE doctype = $3 AND id = $4`, schema), actorUserID, BusinessToday(), ForecastOverrideDoctype, docID)
	return err
}

// OverrideScore is one override scored against the model (the override
// report).
type OverrideScore struct {
	Code          string  `json:"code"`
	Days          int     `json:"days"`
	Actual        float64 `json:"actual"`
	ModelForecast float64 `json:"model_forecast"`
	Override      float64 `json:"override_forecast"`
	ModelError    float64 `json:"model_error"`
	OverrideError float64 `json:"override_error"`
	Verdict       string  `json:"verdict"`
}

// OverrideScores compares each override's forecast with the model's over the
// days already sold.
func OverrideScores(tenantID string) ([]OverrideScore, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT override_code, COUNT(*), SUM(actual_qty)::float8, SUM(model_qty)::float8, SUM(override_qty)::float8,
		       SUM(ABS(model_qty - actual_qty))::float8, SUM(ABS(override_qty - actual_qty))::float8
		  FROM %s.planning_override_days
		 WHERE actual_qty IS NOT NULL
		 GROUP BY override_code ORDER BY override_code`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OverrideScore{}
	for rows.Next() {
		var s OverrideScore
		if err := rows.Scan(&s.Code, &s.Days, &s.Actual, &s.ModelForecast, &s.Override, &s.ModelError, &s.OverrideError); err != nil {
			return nil, err
		}
		switch {
		case math.Abs(s.OverrideError-s.ModelError) < 0.005:
			s.Verdict = "Same"
		case s.OverrideError < s.ModelError:
			s.Verdict = "Override closer"
		default:
			s.Verdict = "Model closer"
		}
		s.Actual, s.ModelForecast, s.Override = round2(s.Actual), round2(s.ModelForecast), round2(s.Override)
		s.ModelError, s.OverrideError = round2(s.ModelError), round2(s.OverrideError)
		out = append(out, s)
	}
	return out, rows.Err()
}

func init() {
	RegisterApprovalDecisionHook(ForecastOverrideDoctype, false, func(tenantID, docID, decision, actor string) {
		if decision == "Approved" {
			if err := StampForecastOverrideApproval(tenantID, docID, actor); err != nil {
				log.Printf("[PLANNING] stamp override %s: %v", docID, err)
			}
		}
	})
	RegisterReport(ReportDefinition{
		ID: "forecast-overrides", Label: "Forecast overrides vs the model", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "code", Label: "Override"},
			{Key: "days", Label: "Days scored"},
			{Key: "actual", Label: "Sold"},
			{Key: "model_forecast", Label: "Model said"},
			{Key: "override_forecast", Label: "Override said"},
			{Key: "model_error", Label: "Model error"},
			{Key: "override_error", Label: "Override error"},
			{Key: "verdict", Label: "Closer"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := OverrideScores(tenantID)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
