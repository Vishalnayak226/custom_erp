package engines

// Item 323.23 (asks 323 and 331, decision D8): computed safety stock.
//
// Safety stock stays the typed figure unless a policy sets safety_mode to
// Computed. For a Computed policy the run works it out from the forecast's
// spread and the lead time's spread (Vandeput, Inventory Optimization,
// eq. 6.5):
//
//	sigma_x = sqrt((L + R) * sigma_d^2 + sigma_L^2 * d^2)
//	Ss      = z * sigma_x
//
// where d and sigma_d are the forecast's daily rate and daily spread, L and
// sigma_L the lead time and its spread in days, and R the review period.
// z comes from the cycle service target (the policy's, else the
// planning.service_target setting). A policy that sets fill_rate_target
// solves for the fill rate instead (Vandeput ch. 7): the expected units short
// in a cycle, sigma_x * G(k), may be at most (1 - target) of a cycle's demand,
// d * R; G is the standard normal loss function and k is found by bisection.
//
// Either way the result is rounded up to whole pieces and never negative. The
// display floor stays separate: it is added on top by the run, not mixed in.
//
// Every series also gets the service its typed figure gives, Phi(typed /
// sigma_x), so the safety stock check report can show where a typed number is
// far from what the targets need, before anyone switches a policy to Computed.

import (
	"fmt"
	"math"
	"strings"
	"wholeops_erp/db"
)

const (
	safetyMaxK        = 8.0  // bisection bound: G(8) is ~1e-16
	safetyMinPct      = 50.0 // below this a "target" is not a safety stock
	safetyMaxPct      = 99.9 // z for 100% is infinite
	safetyReviewFloor = 1.0  // a cycle is at least one day
)

func normCDF(x float64) float64 { return 0.5 * math.Erfc(-x/math.Sqrt2) }

func normPDF(x float64) float64 { return math.Exp(-x*x/2) / math.Sqrt(2*math.Pi) }

// normInv is z for a probability p in (0, 1).
func normInv(p float64) float64 { return math.Sqrt2 * math.Erfinv(2*p-1) }

// normLoss is the standard normal loss G(k): expected units short per unit of
// spread when k spreads are held as safety stock.
func normLoss(k float64) float64 { return normPDF(k) - k*(1-normCDF(k)) }

func clampPct(p float64) float64 {
	if p < safetyMinPct {
		return safetyMinPct
	}
	if p > safetyMaxPct {
		return safetyMaxPct
	}
	return p
}

// safetyInput is one item x location's figures.
type safetyInput struct {
	Rate, Sigma      float64 // forecast per day and its daily spread
	LeadDays, LeadSD float64
	ReviewDays       float64
	ServicePct       float64 // cycle service target, percent
	FillPct          float64 // fill rate target, percent; 0 = cycle service
	Typed            int
}

type safetyResult struct {
	SigmaX       float64 // spread of demand over lead + review
	Computed     int
	Basis        string  // "cycle service 95%" or "fill rate 98%"
	ServiceTyped float64 // percent of cycles the typed figure covers
}

func computeSafety(in safetyInput) safetyResult {
	r := in.ReviewDays
	if r < safetyReviewFloor {
		r = safetyReviewFloor
	}
	l := math.Max(in.LeadDays, 0)
	d := math.Max(in.Rate, 0)
	sx := math.Sqrt((l+r)*in.Sigma*in.Sigma + in.LeadSD*in.LeadSD*d*d)
	out := safetyResult{SigmaX: round4(sx)}
	if sx <= 0 {
		out.ServiceTyped = 100
		out.Basis = "no spread"
		return out
	}
	out.ServiceTyped = round2(100 * normCDF(float64(in.Typed)/sx))
	k := 0.0
	if in.FillPct > 0 {
		fill := clampPct(in.FillPct)
		out.Basis = fmt.Sprintf("fill rate %g%%", fill)
		want := (1 - fill/100) * d * r / sx // G(k) must not exceed this
		if want < normLoss(0) {
			lo, hi := 0.0, safetyMaxK
			for i := 0; i < 60; i++ {
				mid := (lo + hi) / 2
				if normLoss(mid) > want {
					lo = mid
				} else {
					hi = mid
				}
			}
			k = hi
		}
	} else {
		svc := clampPct(in.ServicePct)
		out.Basis = fmt.Sprintf("cycle service %g%%", svc)
		k = math.Max(0, normInv(svc/100))
	}
	out.Computed = int(math.Ceil(k*sx - 1e-9))
	if out.Computed < 0 {
		out.Computed = 0
	}
	return out
}

// planLead is the lead time a series plans with and where it came from.
type planLead struct {
	Days, SD float64
	Source   string
}

// leadSources is what the run reads once to resolve every series' lead time.
type leadSources struct {
	vendor  map[string]*leadStat // vendorLeadTimes
	lanes   map[string]*leadStat // transferLaneStats, "from|to" location ids
	defDays float64
}

// leadFor picks a series' lead time: a typed policy figure first; a store fed
// by a warehouse uses that lane's measured transfer time; otherwise the item's
// default vendor's measured receipt time; otherwise the default setting. A
// measured figure needs planningLeadMinReceipts movements.
func (s leadSources) leadFor(p ResolvedPolicy, it planItem, loc, feeder *requestLocation) planLead {
	if p.LeadDays > 0 {
		return planLead{Days: float64(p.LeadDays), Source: "policy"}
	}
	if feeder != nil && loc != nil {
		if st := s.lanes[feeder.ID+"|"+loc.ID]; st != nil && st.n >= planningLeadMinReceipts {
			return planLead{Days: st.mean(), SD: st.sd(), Source: "lane from " + feeder.label()}
		}
		return planLead{Days: s.defDays, Source: "default"}
	}
	if it.Vendor != "" {
		for _, sku := range []string{it.Code, it.ID} {
			if sku == "" {
				continue
			}
			if m, sd, level, ok := measuredLead(s.vendor, it.Vendor, sku, it.Category); ok {
				return planLead{Days: m, SD: sd, Source: level}
			}
		}
	}
	return planLead{Days: s.defDays, Source: "default"}
}

// SafetyCheckRow is one line of the safety stock check: the typed figure
// beside what the targets need, from the latest run.
type SafetyCheckRow struct {
	SKU          string  `json:"sku"`
	Location     string  `json:"location"`
	Policy       string  `json:"policy"`
	Mode         string  `json:"mode"`
	Rate         float64 `json:"daily_rate"`
	Sigma        float64 `json:"sigma_daily"`
	LeadDays     float64 `json:"lead_days"`
	LeadSD       float64 `json:"lead_sd"`
	LeadSource   string  `json:"lead_source"`
	ReviewDays   int     `json:"review_days"`
	Typed        int     `json:"safety_typed"`
	Computed     int     `json:"safety_computed"`
	Used         int     `json:"safety_used"`
	Basis        string  `json:"basis"`
	ServiceTyped float64 `json:"service_typed_pct"`
	Gap          int     `json:"gap"` // computed minus typed
	RunID        string  `json:"run"`
}

// SafetyCheck reads planning_targets. gapOnly keeps lines where the typed
// figure is more than a quarter away from the computed one.
func SafetyCheck(tenantID, location, sku string, gapOnly bool) ([]SafetyCheckRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf(`
		SELECT sku, location_code, policy_level || CASE WHEN policy_code <> '' THEN ' ' || policy_code ELSE '' END,
		       safety_mode, rate, sigma, lead_days, lead_sd, lead_source, review_days,
		       safety_typed, safety_computed, safety_used, safety_basis, service_typed, run_id
		  FROM %s.planning_targets
		 WHERE ($1 = '' OR location_code = $1) AND ($2 = '' OR sku = $2)
		 ORDER BY location_code, sku
		 LIMIT 5000`, schema)
	rows, err := db.DB.Query(q, strings.TrimSpace(location), strings.TrimSpace(sku))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SafetyCheckRow{}
	for rows.Next() {
		var r SafetyCheckRow
		if err := rows.Scan(&r.SKU, &r.Location, &r.Policy, &r.Mode, &r.Rate, &r.Sigma, &r.LeadDays, &r.LeadSD,
			&r.LeadSource, &r.ReviewDays, &r.Typed, &r.Computed, &r.Used, &r.Basis, &r.ServiceTyped, &r.RunID); err != nil {
			return nil, err
		}
		r.Gap = r.Computed - r.Typed
		if gapOnly {
			base := math.Max(float64(r.Computed), 1)
			if math.Abs(float64(r.Gap)) <= 0.25*base {
				continue
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "safety-stock-check", Label: "Safety stock check", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "sku", Label: "Item"},
			{Key: "location", Label: "Location"},
			{Key: "policy", Label: "Policy"},
			{Key: "mode", Label: "Mode"},
			{Key: "safety_typed", Label: "Typed"},
			{Key: "safety_computed", Label: "Computed"},
			{Key: "safety_used", Label: "Used"},
			{Key: "gap", Label: "Gap"},
			{Key: "service_typed_pct", Label: "Typed covers %"},
			{Key: "basis", Label: "Target"},
			{Key: "daily_rate", Label: "Per day"},
			{Key: "sigma_daily", Label: "Spread per day"},
			{Key: "lead_days", Label: "Lead days"},
			{Key: "lead_sd", Label: "Lead spread"},
			{Key: "lead_source", Label: "Lead from"},
			{Key: "review_days", Label: "Review days"},
			{Key: "run", Label: "Run"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "sku", Label: "Item (optional)", Type: "text"},
			{Key: "gap_only", Label: "Only big gaps", Type: "select", Options: "No,Yes"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := SafetyCheck(tenantID, params["location"], params["sku"], params["gap_only"] == "Yes")
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
