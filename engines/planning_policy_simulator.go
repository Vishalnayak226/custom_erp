package engines

// Item 323.29 (ask 331): the policy simulator. Before a planner switches an
// item at a location to another policy, it replays the item's daily sales of
// the last N days under the policy in force and under the candidate, and
// compares what each would have done (Vandeput ch. 13; the blueprint's
// scenario comparison).
//
// Each scenario starts the window holding its own order-up-to level. Each day
// the order due that day arrives, the day's sales are served from stock (what
// cannot be served is lost, as at a till), and on a review day an order is
// placed up to the target when the position is at the trigger, shaped by the
// policy's minimum order and multiple. It arrives after the lead time. The
// trigger and target come from the calculation the run itself uses
// (planSeries), fed the rate and spread of the replayed days.

import (
	"fmt"
	"math"
	"strings"
	"wholeops_erp/db"
)

const (
	simDefaultDays = 180
	simMaxDays     = 730
)

// SimPolicyInput is the candidate: each field left zero keeps the current
// policy's value.
type SimPolicyInput struct {
	Type                                      string
	Min, Max, ReviewDays, LeadDays, SafetyQty int
	ServiceTarget                             float64
}

// PolicySimRow is one scenario's result.
type PolicySimRow struct {
	Location  string  `json:"location"`
	Scenario  string  `json:"scenario"`
	Policy    string  `json:"policy"`
	ReorderAt float64 `json:"reorder_at"`
	UpTo      float64 `json:"order_up_to"`
	Review    int     `json:"review_days"`
	Lead      float64 `json:"lead_days"`
	Demand    float64 `json:"demand"`
	Sold      float64 `json:"sold"`
	Fill      float64 `json:"fill_rate_pct"`
	OutDays   int     `json:"stockout_days"`
	InStock   float64 `json:"days_in_stock_pct"`
	AvgStock  float64 `json:"avg_stock"`
	AvgValue  float64 `json:"avg_stock_value"`
	Orders    int     `json:"orders"`
	Units     float64 `json:"units_ordered"`
}

// simulatePolicy replays sales against one trigger and target.
func simulatePolicy(p ResolvedPolicy, trigger, upTo float64, lead int, sales []float64) PolicySimRow {
	var r PolicySimRow
	onHand, onOrder, stockSum := upTo, 0.0, 0.0
	due := map[int]float64{}
	review := p.ReviewDays
	if review < 1 {
		review = 1
	}
	if lead < 1 {
		lead = 1 // ordered at the end of a day, it comes the next day at the soonest
	}
	minMax := p.Type == PolicyMinMax && p.Max > 0
	for day, d := range sales {
		if q := due[day]; q > 0 {
			onHand += q
			onOrder -= q
		}
		sold := math.Min(math.Max(d, 0), onHand)
		onHand -= sold
		r.Demand += math.Max(d, 0)
		r.Sold += sold
		if d > sold+1e-9 {
			r.OutDays++
		}
		if day%review == 0 {
			pos := onHand + onOrder
			hit := pos < trigger
			if minMax {
				hit = pos <= trigger
			}
			if hit && upTo > pos {
				q := math.Ceil(upTo - pos - 1e-9)
				if p.MOQ > 0 && q < float64(p.MOQ) {
					q = float64(p.MOQ)
				}
				if p.Multiple > 1 {
					q = math.Ceil(q/float64(p.Multiple)) * float64(p.Multiple)
				}
				due[day+lead] += q
				onOrder += q
				r.Orders++
				r.Units += q
			}
		}
		stockSum += onHand
	}
	if n := len(sales); n > 0 {
		r.AvgStock = round2(stockSum / float64(n))
		r.InStock = math.Round(float64(n-r.OutDays)/float64(n)*1000) / 10
	}
	if r.Demand > 0 {
		r.Fill = math.Round(r.Sold/r.Demand*1000) / 10
	}
	r.Demand, r.Sold = round2(r.Demand), round2(r.Sold)
	return r
}

// SimulatePolicy compares the policy in force for an item at a location with
// a candidate over the last `days` days of sales.
func SimulatePolicy(tenantID, sku, location string, days int, cand SimPolicyInput) ([]PolicySimRow, error) {
	sku, location = strings.TrimSpace(sku), strings.TrimSpace(location)
	if sku == "" || location == "" {
		return nil, planRunErr("choose an item and a location")
	}
	if days <= 0 {
		days = simDefaultDays
	}
	if days > simMaxDays {
		days = simMaxDays
	}
	if t := strings.TrimSpace(cand.Type); t != "" {
		ok := false
		for _, k := range []string{PolicyMinMax, PolicyReorderPoint, PolicyOneForOne} {
			if strings.EqualFold(t, k) {
				cand.Type, ok = k, true
			}
		}
		if !ok {
			return nil, planRunErr(fmt.Sprintf("a candidate is %s, %s or %s", PolicyMinMax, PolicyReorderPoint, PolicyOneForOne))
		}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return nil, err
	}
	l := locs.get(location)
	if l == nil {
		return nil, planRunErr("no such location")
	}
	items, err := loadPlanItems(schema, []string{sku})
	if err != nil {
		return nil, err
	}
	it, ok := items[sku]
	if !ok {
		return nil, planRunErr("no such item")
	}
	book, err := loadPolicyBook(tenantID, schema)
	if err != nil {
		return nil, err
	}
	cur := book.resolve(it, l)

	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(SUM(x.sales), 0)::float8
		  FROM generate_series((public.erp_today() - $1::int)::timestamp, (public.erp_today() - 1)::timestamp, interval '1 day') g(d)
		  LEFT JOIN %s.planning_demand_daily x ON x.day = g.d::date AND x.sku IN ($2, $3) AND x.location_code IN ($4, $5)
		 GROUP BY g.d ORDER BY g.d`, schema), days, it.ID, it.Code, l.ID, l.Code)
	if err != nil {
		return nil, err
	}
	var sales []float64
	for rows.Next() {
		var v float64
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return nil, err
		}
		sales = append(sales, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	mean, sd := 0.0, 0.0
	for _, v := range sales {
		mean += v
	}
	if n := float64(len(sales)); n > 0 {
		mean /= n
		for _, v := range sales {
			sd += (v - mean) * (v - mean)
		}
		if n > 1 {
			sd = math.Sqrt(sd / (n - 1))
		}
	}
	svc := GetSettingFloat(tenantID, PlanningServiceTargetSetting)
	if svc <= 0 {
		svc = planningDefaultServiceTarget
	}
	lead := float64(cur.LeadDays)
	if lead <= 0 {
		lead = float64(planningIntSetting(tenantID, PlanningDefaultLeadSetting, planningDefaultLeadDays))
	}

	next, nextLead := cur, lead
	next.Level, next.PolicyCode = "Candidate", ""
	if cand.Type != "" {
		next.Type = cand.Type
	}
	if cand.Min > 0 {
		next.Min = cand.Min
	}
	if cand.Max > 0 {
		next.Max = cand.Max
	}
	if cand.ReviewDays > 0 {
		next.ReviewDays = cand.ReviewDays
	}
	if cand.SafetyQty > 0 {
		next.SafetyQty, next.SafetyMode = cand.SafetyQty, SafetyTyped
	}
	if cand.ServiceTarget > 0 {
		next.ServiceTarget, next.SafetyMode = math.Min(cand.ServiceTarget, 99.9), SafetyComputed
	}
	if cand.LeadDays > 0 {
		nextLead = float64(cand.LeadDays)
	}

	run := func(name string, p ResolvedPolicy, leadDays float64) PolicySimRow {
		so := planSeries(seriesIn{Policy: p, Rate: mean, Sigma: sd, Lead: planLead{Days: leadDays, Source: "simulated"},
			ServicePct: svc, UnitCost: it.Cost})
		r := simulatePolicy(p, so.ReorderAt, so.Target, int(math.Ceil(leadDays)), sales)
		r.Location, r.Scenario = firstNonEmpty(l.Code, l.ID), name
		r.Policy = strings.TrimSpace(p.Type + " (" + firstNonEmpty(p.PolicyCode, p.ConfigCode, p.Level) + ")")
		r.ReorderAt, r.UpTo, r.Review, r.Lead = so.ReorderAt, so.Target, so.ReviewDays, leadDays
		r.AvgValue = round2(r.AvgStock * it.Cost)
		return r
	}
	return []PolicySimRow{run("Current", cur, lead), run("Candidate", next, nextLead)}, nil
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "policy-simulator", Label: "Policy simulator", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "location", Label: "Location"},
			{Key: "scenario", Label: "Scenario"},
			{Key: "policy", Label: "Policy"},
			{Key: "reorder_at", Label: "Reorder at"},
			{Key: "order_up_to", Label: "Order up to"},
			{Key: "review_days", Label: "Review days"},
			{Key: "lead_days", Label: "Lead days"},
			{Key: "demand", Label: "Demand"},
			{Key: "sold", Label: "Sold"},
			{Key: "fill_rate_pct", Label: "Fill rate %"},
			{Key: "stockout_days", Label: "Stock-out days"},
			{Key: "days_in_stock_pct", Label: "Days in stock %"},
			{Key: "avg_stock", Label: "Average stock"},
			{Key: "avg_stock_value", Label: "Average stock value"},
			{Key: "orders", Label: "Orders"},
			{Key: "units_ordered", Label: "Units ordered"},
		},
		Params: []ReportParam{
			{Key: "sku", Label: "Item", Type: "text", Required: true}, // 341.3: SimulatePolicy needs both
			{Key: "location", Label: "Location", Type: "text", Required: true},
			{Key: "days", Label: "Days replayed (optional, 180)", Type: "text"},
			{Key: "type", Label: "Candidate type (optional)", Type: "text"},
			{Key: "min", Label: "Candidate min (optional)", Type: "text"},
			{Key: "max", Label: "Candidate max (optional)", Type: "text"},
			{Key: "review_days", Label: "Candidate review days (optional)", Type: "text"},
			{Key: "lead_days", Label: "Candidate lead days (optional)", Type: "text"},
			{Key: "safety_qty", Label: "Candidate safety stock (optional)", Type: "text"},
			{Key: "service", Label: "Candidate service % (optional)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			num := func(k string) int {
				n := 0
				fmt.Sscanf(strings.TrimSpace(params[k]), "%d", &n)
				return n
			}
			svc := 0.0
			fmt.Sscanf(strings.TrimSpace(params["service"]), "%g", &svc)
			rows, err := SimulatePolicy(tenantID, params["sku"], params["location"], num("days"), SimPolicyInput{
				Type: params["type"], Min: num("min"), Max: num("max"), ReviewDays: num("review_days"),
				LeadDays: num("lead_days"), SafetyQty: num("safety_qty"), ServiceTarget: svc})
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
