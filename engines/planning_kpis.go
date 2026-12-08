package engines

// Item 323.14 (ask 331): the planning KPIs, one registered report over the
// last N days (30 unless asked), for one location or the whole network.
//
//	Service     stockout days on items the plan covers; customer orders filled
//	            by their promise date (first shipment booking or invoice)
//	Inventory   days of cover on planned store stock; slow and dead stock value
//	            (the 323.24 grades)
//	Planning    approval, override and reject rates of the run's lines
//	Execution   POs on time against the promised date and against the vendor's
//	            measured lead time + 1 day; transfers against the lane's
//	            measured time + 1 day
//
// A KPI with nothing to count says so in its basis and shows no value, so a
// new client never reads 0% as a result.

import (
	"fmt"
	"math"
	"strings"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const planningKPIDefaultDays = 30

// PlanningKPIRow is one figure.
type PlanningKPIRow struct {
	Location string   `json:"location"`
	Area     string   `json:"area"`
	KPI      string   `json:"kpi"`
	Value    *float64 `json:"value"`
	Unit     string   `json:"unit"`
	Basis    string   `json:"basis"`
}

func kpiPct(part, whole int) *float64 {
	if whole <= 0 {
		return nil
	}
	v := math.Round(float64(part)/float64(whole)*1000) / 10
	return &v
}

func kpiNum(v float64) *float64 {
	v = math.Round(v*10) / 10
	return &v
}

// PlanningKPIs is the report. location "" = every location.
func PlanningKPIs(tenantID, location string, days int) ([]PlanningKPIRow, error) {
	if days <= 0 {
		days = planningKPIDefaultDays
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return nil, err
	}
	var refs []string // nil = every location
	label := "All"
	want := ""
	if location != "" {
		l := locs.get(location)
		if l == nil {
			return nil, fmt.Errorf("no location %q", location)
		}
		want, label = l.ID, locRef(l)
		refs = []string{l.ID}
		if l.Code != "" && l.Code != l.ID {
			refs = append(refs, l.Code)
		}
	}
	window := fmt.Sprintf("last %d days", days)
	var out []PlanningKPIRow
	add := func(area, kpi string, v *float64, unit, basis string) {
		out = append(out, PlanningKPIRow{Location: label, Area: area, KPI: kpi, Value: v, Unit: unit, Basis: basis})
	}
	locFilter := func(col string, n int) string {
		if refs == nil {
			return ""
		}
		return fmt.Sprintf(" AND %s = ANY($%d)", col, n)
	}
	args := func(first ...interface{}) []interface{} {
		if refs != nil {
			first = append(first, pq.Array(refs))
		}
		return first
	}

	// Service.
	var outDays, itemDays int
	if err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT COUNT(*) FILTER (WHERE p.stockout), COUNT(*)
		  FROM %[1]s.inventory_daily_position p
		  JOIN %[1]s.planning_targets t ON t.sku = p.sku AND t.location_code = p.location_code
		 WHERE p.day >= public.erp_today() - $1::int AND p.day < public.erp_today()`+locFilter("p.location_code", 2), schema),
		args(days)...).Scan(&outDays, &itemDays); err != nil {
		return nil, err
	}
	add("Service", "Stockout days on planned items", kpiPct(outDays, itemDays), "%",
		fmt.Sprintf("%d of %d item-days, %s", outDays, itemDays, window))

	orderLoc := ""
	if refs != nil {
		orderLoc = fmt.Sprintf(` AND EXISTS (SELECT 1 FROM %s.documents l WHERE l.doctype = 'SalesOrderLine' AND l.deleted_at IS NULL
			AND l.data->>'order_id' = o.id AND l.data->>'location_code' = ANY($2))`, schema)
	}
	var due, onTime int
	if err := db.DB.QueryRow(fmt.Sprintf(`
		WITH o AS (
			SELECT o.id, left(o.data->>'promise_date', 10)::date AS promise
			  FROM %[1]s.documents o
			 WHERE o.doctype = 'SalesOrder' AND o.deleted_at IS NULL AND o.status <> 'Cancelled'
			   AND COALESCE(o.data->>'promise_date', '') ~ '^\d{4}-\d{2}-\d{2}'`+orderLoc+`
		)
		SELECT COUNT(*), COUNT(*) FILTER (WHERE f.first IS NOT NULL AND f.first <= o.promise)
		  FROM o
		  LEFT JOIN LATERAL (
			SELECT MIN(public.erp_local_date(d.created_at)) AS first FROM %[1]s.documents d
			 WHERE d.deleted_at IS NULL AND ((d.doctype = 'LogisticsBooking' AND d.data->>'order_id' = o.id)
			    OR (d.doctype = 'SalesInvoice' AND d.status IN ('Approved', 'Paid') AND d.data->>'sales_order_id' = o.id))
		  ) f ON TRUE
		 WHERE o.promise >= public.erp_today() - $1::int AND o.promise < public.erp_today()`, schema),
		args(days)...).Scan(&due, &onTime); err != nil {
		return nil, err
	}
	add("Service", "Customer orders filled on time", kpiPct(onTime, due), "%",
		fmt.Sprintf("%d of %d orders promised in the %s", onTime, due, window))

	// Inventory.
	var avail, rate float64
	if err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(SUM(a.available), 0)::float8, COALESCE(SUM(t.rate), 0)::float8
		  FROM %[1]s.planning_targets t
		  LEFT JOIN (SELECT sku, location_code, SUM(COALESCE(available, 0)) AS available
		               FROM %[1]s.inventory_availability GROUP BY sku, location_code) a
		         ON a.sku = t.sku AND a.location_code = t.location_code
		 WHERE t.rate > 0`+locFilter("t.location_code", 1), schema),
		args()...).Scan(&avail, &rate); err != nil {
		return nil, err
	}
	var cover *float64
	if rate > 0 {
		cover = kpiNum(avail / rate)
	}
	add("Inventory", "Days of cover", cover, "days",
		fmt.Sprintf("%g available against %g a day of forecast demand, items with demand", math.Round(avail), math.Round(rate*100)/100))

	health, err := stockHealth(tenantID, schema, location, "")
	if err != nil {
		return nil, err
	}
	var total, slow, dead float64
	for _, h := range health {
		total += h.Value
		switch h.Grade {
		case HealthSlow:
			slow += h.Value
		case HealthDead:
			dead += h.Value
		}
	}
	graded := fmt.Sprintf("of %g graded stock value", math.Round(total))
	if total <= 0 {
		graded = "no planned stock graded yet"
	}
	add("Inventory", "Slow or excess value", kpiNum(slow), "value", graded)
	add("Inventory", "Dead or end of life value", kpiNum(dead), "value", graded+"; the exit list")

	// Planning: the run's lines decided in the window.
	var decided, approved, rejected, overridden int
	propLoc := ""
	if refs != nil {
		propLoc = " AND p.data->>'location' = ANY($3)"
	}
	pargs := []interface{}{days, PlanningProposalSource}
	if refs != nil {
		pargs = append(pargs, pq.Array([]string{want, label}))
	}
	if err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT COUNT(*), COUNT(*) FILTER (WHERE p.status = 'Converted'), COUNT(*) FILTER (WHERE p.status = 'Rejected'),
		       COUNT(*) FILTER (WHERE p.status = 'Converted' AND (COALESCE(p.data->>'overridden', '') = 'true'
		              OR (p.data ? 'approved_qty' AND (p.data->>'approved_qty')::numeric <> COALESCE(NULLIF(p.data->>'suggested_qty', '')::numeric, 0))))
		  FROM %s.documents p
		 WHERE p.doctype = 'SupplyProposal' AND p.deleted_at IS NULL AND p.data->>'source' = $2
		   AND p.status IN ('Converted', 'Rejected')
		   AND COALESCE(p.data->>'decided_at', '') ~ '^\d{4}-\d{2}-\d{2}T'
		   AND (p.data->>'decided_at')::timestamptz >= NOW() - $1::int * INTERVAL '1 day'`+propLoc, schema),
		pargs...).Scan(&decided, &approved, &rejected, &overridden); err != nil {
		return nil, err
	}
	basis := fmt.Sprintf("of %d lines decided, %s", decided, window)
	add("Planning", "Approval rate", kpiPct(approved, decided), "%", basis)
	add("Planning", "Override rate", kpiPct(overridden, approved), "%", fmt.Sprintf("of %d lines approved, quantity changed", approved))
	add("Planning", "Reject rate", kpiPct(rejected, decided), "%", basis)

	// Execution.
	vendors, _, err := vendorLeadTimes(schema, days)
	if err != nil {
		return nil, err
	}
	var promised, promisedOnTime, receipts, nearMean int
	for k, s := range vendors {
		if !strings.HasPrefix(k, "vendor|") {
			continue
		}
		promised += s.promisedSamples
		promisedOnTime += s.promisedSamples - s.late
		m := s.mean()
		for _, d := range s.days {
			receipts++
			if d <= m+1 {
				nearMean++
			}
		}
	}
	add("Execution", "POs on time against the promised date", kpiPct(promisedOnTime, promised), "%",
		fmt.Sprintf("%d of %d receipts with a promised date, every location, %s", promisedOnTime, promised, window))
	add("Execution", "POs within the measured lead time + 1 day", kpiPct(nearMean, receipts), "%",
		fmt.Sprintf("%d of %d receipts, each vendor's own mean, every location", nearMean, receipts))

	lanes, err := transferLaneStats(schema, locs, days)
	if err != nil {
		return nil, err
	}
	var moved, laneOnTime int
	for k, s := range lanes {
		if want != "" && !strings.HasSuffix(k, "|"+want) {
			continue
		}
		m := s.mean()
		for _, d := range s.days {
			moved++
			if d <= m+1 {
				laneOnTime++
			}
		}
	}
	add("Execution", "Transfers within the lane's measured time + 1 day", kpiPct(laneOnTime, moved), "%",
		fmt.Sprintf("%d of %d transfers received, %s", laneOnTime, moved, window))
	return out, nil
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "planning-kpis", Label: "Planning KPIs", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "location", Label: "Location"},
			{Key: "area", Label: "Area"},
			{Key: "kpi", Label: "KPI"},
			{Key: "value", Label: "Value"},
			{Key: "unit", Label: "Unit"},
			{Key: "basis", Label: "Basis"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "days", Label: "Days back (optional, 30)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			days := 0
			fmt.Sscanf(strings.TrimSpace(params["days"]), "%d", &days)
			rows, err := PlanningKPIs(tenantID, strings.TrimSpace(params["location"]), days)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
