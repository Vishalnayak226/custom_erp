package engines

// Item 323.26 (ask 331): redistribution outcome - the go-live gate of the
// network redistribution (phase 3). For every transfer the planning run
// proposed and a planner approved, it compares the moved pieces' sell-through
// at the receiving location over the N days after approval with the hold
// baseline: what the donor sold, over the same days, of the stock it kept.
//
//	moved              the approved quantity
//	sold after         sales of the item at the receiver in the N days, capped
//	                   at the quantity moved
//	donor kept         the donor's available stock on the approval day (the
//	                   nightly snapshot, taken before the day's approvals,
//	                   323.4) less the quantity moved
//	donor sold         the donor's sales of the item in the same N days,
//	                   capped at what it kept
//	lift               receiver sell-through less donor sell-through, in
//	                   percentage points
//
// Only moves whose N days have passed are shown. The first row adds up every
// move: a positive lift there is what "moved pieces sell better than the
// hold-or-exit baseline" means in the plan's phase 3 gate.

import (
	"fmt"
	"math"
	"strings"
	"wholeops_erp/db"
)

const outcomeDefaultSince = 180

// RedistributionOutcomeRow is one approved move, or the total.
type RedistributionOutcomeRow struct {
	Location     string   `json:"location"`
	FromLocation string   `json:"from_location"`
	Sku          string   `json:"sku"`
	DecidedOn    string   `json:"decided_on"`
	Moved        float64  `json:"moved"`
	Sold         float64  `json:"sold_after"`
	SellThrough  *float64 `json:"sell_through_pct"`
	DonorKept    float64  `json:"donor_kept"`
	DonorSold    float64  `json:"donor_sold"`
	DonorThrough *float64 `json:"donor_sell_through_pct"`
	Lift         *float64 `json:"lift_pts"`
}

func outcomePct(part, whole float64) *float64 {
	if whole <= 0 {
		return nil
	}
	v := math.Round(math.Min(part, whole)/whole*1000) / 10
	return &v
}

func (r *RedistributionOutcomeRow) finish() {
	r.SellThrough = outcomePct(r.Sold, r.Moved)
	r.DonorThrough = outcomePct(r.DonorSold, r.DonorKept)
	if r.SellThrough != nil && r.DonorThrough != nil {
		v := math.Round((*r.SellThrough-*r.DonorThrough)*10) / 10
		r.Lift = &v
	}
}

// RedistributionOutcome lists the approved moves of the last `since` days
// whose `days` have passed. location "" = every receiving location.
func RedistributionOutcome(tenantID, location string, days, since int) ([]RedistributionOutcomeRow, error) {
	if days <= 0 {
		days = planningIntSetting(tenantID, PlanningOutcomeDaysSetting, planningDefaultOutcomeDays)
	}
	if since <= 0 {
		since = outcomeDefaultSince
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		WITH locs AS (
			SELECT id, COALESCE(NULLIF(data->>'code', ''), id) AS code FROM %[1]s.documents
			 WHERE doctype = 'Location' AND deleted_at IS NULL
		), m AS (
			SELECT p.data->>'location' AS loc, p.data->>'from_location' AS src, p.data->>'sku' AS sku,
			       COALESCE(NULLIF(p.data->>'approved_qty', '')::numeric, NULLIF(p.data->>'suggested_qty', '')::numeric, 0) AS qty,
			       ((p.data->>'decided_at')::timestamptz AT TIME ZONE public.erp_business_tz())::date AS d
			  FROM %[1]s.documents p
			 WHERE p.doctype = 'SupplyProposal' AND p.deleted_at IS NULL AND p.data->>'source' = $1
			   AND p.data->>'action' = $2 AND p.status = $3
			   AND COALESCE(p.data->>'decided_at', '') ~ '^\d{4}-\d{2}-\d{2}T'
		), j AS (
			SELECT m.*, COALESCE(lt.id, m.loc) AS to_id, COALESCE(lt.code, m.loc) AS to_code,
			       COALESCE(lf.id, m.src) AS from_id, COALESCE(lf.code, m.src) AS from_code
			  FROM m
			  LEFT JOIN locs lt ON lt.id = m.loc
			  LEFT JOIN locs lf ON lf.id = m.src
			 WHERE m.d >= public.erp_today() - $5::int AND m.d + $4::int <= public.erp_today()
		)
		SELECT j.to_code, j.from_code, j.sku, j.d::text, j.qty::float8,
		       (SELECT COALESCE(SUM(x.sales), 0) FROM %[1]s.planning_demand_daily x
		         WHERE x.sku = j.sku AND x.location_code IN (j.to_id, j.to_code) AND x.day >= j.d AND x.day < j.d + $4::int)::float8,
		       (SELECT COALESCE(SUM(p.available), 0) FROM %[1]s.inventory_daily_position p
		         WHERE p.sku = j.sku AND p.location_code IN (j.from_id, j.from_code) AND p.day = j.d)::float8,
		       (SELECT COALESCE(SUM(x.sales), 0) FROM %[1]s.planning_demand_daily x
		         WHERE x.sku = j.sku AND x.location_code IN (j.from_id, j.from_code) AND x.day >= j.d AND x.day < j.d + $4::int)::float8
		  FROM j
		 WHERE ($6 = '' OR j.to_id = $6 OR j.to_code = $6)
		 ORDER BY j.d, j.to_code, j.sku`, schema),
		PlanningProposalSource, ProposalTransfer, ProposalConverted, days, since, strings.TrimSpace(location))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := RedistributionOutcomeRow{Location: "All", Sku: "All moves"}
	if location != "" {
		total.Location = location
	}
	out := []RedistributionOutcomeRow{}
	for rows.Next() {
		var r RedistributionOutcomeRow
		var onDay float64
		if err := rows.Scan(&r.Location, &r.FromLocation, &r.Sku, &r.DecidedOn, &r.Moved, &r.Sold, &onDay, &r.DonorSold); err != nil {
			return nil, err
		}
		r.Sold = math.Min(r.Sold, r.Moved)
		r.DonorKept = math.Max(onDay-r.Moved, 0)
		r.DonorSold = math.Min(r.DonorSold, r.DonorKept)
		r.finish()
		total.Moved += r.Moved
		total.Sold += r.Sold
		total.DonorKept += r.DonorKept
		total.DonorSold += r.DonorSold
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	total.finish()
	return append([]RedistributionOutcomeRow{total}, out...), nil
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "redistribution-outcome", Label: "Redistribution outcome", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "location", Label: "To"},
			{Key: "from_location", Label: "From"},
			{Key: "sku", Label: "Item"},
			{Key: "decided_on", Label: "Approved"},
			{Key: "moved", Label: "Moved"},
			{Key: "sold_after", Label: "Sold after"},
			{Key: "sell_through_pct", Label: "Sell-through %"},
			{Key: "donor_kept", Label: "Donor kept"},
			{Key: "donor_sold", Label: "Donor sold"},
			{Key: "donor_sell_through_pct", Label: "Donor sell-through %"},
			{Key: "lift_pts", Label: "Lift (points)"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "To location (optional)", Type: "text"},
			{Key: "days", Label: "Days after the move (optional)", Type: "text"},
			{Key: "since", Label: "Moves in the last days (optional, 180)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			days, since := 0, 0
			fmt.Sscanf(strings.TrimSpace(params["days"]), "%d", &days)
			fmt.Sscanf(strings.TrimSpace(params["since"]), "%d", &since)
			rows, err := RedistributionOutcome(tenantID, strings.TrimSpace(params["location"]), days, since)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
