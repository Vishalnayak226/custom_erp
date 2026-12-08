package engines

// Item 323.16 (asks 323 and 331): cleaned demand history.
//
// planning_demand_daily holds, per complete business day, item and location:
//   - sales: till sales and posted invoices (soldQtySQL's rule);
//   - returns: what came back against a posted invoice, at the invoice's store
//     (till returns are not netted - owner's decision, ask 274);
//   - cancels: invoice lines of a cancelled invoice (shown, never demand);
//   - lost: what was asked for at the till and not in stock (323.17).
// Each night the run rewrites the last demandRewriteDays days, so late returns
// and edits land; the first run writes the whole history window. Today is
// never written: a forecast learns from complete days only. The flag column
// marks a day whose closing stock was nil (inventory_daily_position).
//
// Reading a series marks the days the model must not learn from:
//   - stockout: the day closed with nothing to sell - sales were capped, so
//     demand that day is unknown, not zero. A stockout day with no sales has no
//     demand row; the reader takes it from inventory_daily_position;
//   - outlier: the day sold more than planning.outlier_factor times the
//     item's usual selling day (the median) and at least demandOutlierMinExtra
//     more pieces;
//   - event: a PlanningEvent covered the day (markEventDays, 323.20).
// Demand is gross: sales + lost. Returns and cancels are kept as their own
// series (the plan, 323.16), so ask 274's rule on till returns still holds.
// An online order is one document - intake is idempotent on channel and
// channel order id (channel_order_mapping) - so it counts once.

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	demandRewriteDays     = 35
	demandOutlierMinExtra = 5.0
	demandOutlierMinDays  = 5

	dayClean    byte = 0
	dayStockout byte = 's'
	dayOutlier  byte = 'o'
	dayEvent    byte = 'e'
)

// demandDailySQL writes the days from today - $1 to yesterday. %[1]s is the
// tenant schema. Invoices are read 180 days further back so a return finds the
// invoice it came back against.
const demandDailySQL = `
	WITH inv AS (
		SELECT i.id, i.status, COALESCE(i.data->>'sales_order_id', '') AS so, COALESCE(i.data->>'location', '') AS location, i.created_at,
		       CASE WHEN jsonb_typeof(i.data->'items') = 'array' THEN i.data->'items'
		            WHEN jsonb_typeof(i.data->'items') = 'string' AND left(i.data->>'items', 1) = '[' THEN (i.data->>'items')::jsonb
		            ELSE '[]'::jsonb END AS items
		  FROM %[1]s.documents i
		 WHERE i.doctype = 'SalesInvoice' AND i.status IN ('Approved', 'Paid', 'Cancelled') AND i.deleted_at IS NULL
		   AND i.created_at >= NOW() - ($1::int + 181) * INTERVAL '1 day'
	), posted AS (
		SELECT id, so, location, created_at FROM inv WHERE status IN ('Approved', 'Paid')
	), ret AS (
		SELECT r.created_at, COALESCE(p.location, io.location) AS location,
		       CASE WHEN jsonb_typeof(r.data->'items') = 'array' THEN r.data->'items'
		            WHEN jsonb_typeof(r.data->'items') = 'string' AND left(r.data->>'items', 1) = '[' THEN (r.data->>'items')::jsonb
		            ELSE '[]'::jsonb END AS items
		  FROM %[1]s.documents r
		  LEFT JOIN posted p ON p.id = r.data->>'original_order_id'
		  LEFT JOIN (SELECT DISTINCT ON (so) so, location FROM posted WHERE so <> '' ORDER BY so, created_at) io
		         ON io.so = r.data->>'original_order_id'
		 WHERE r.doctype IN ('SalesReturn', 'ReturnRequest') AND r.deleted_at IS NULL
		   AND COALESCE(r.data->>'status', '') <> 'Rejected'
		   AND r.created_at >= NOW() - ($1::int + 1) * INTERVAL '1 day'
		   AND (p.id IS NOT NULL OR io.so IS NOT NULL)
	)
	INSERT INTO %[1]s.planning_demand_daily (day, sku, location_code, sales, returns, cancels, lost)
	SELECT s.day, s.sku, s.location, SUM(s.sales), SUM(s.returns), SUM(s.cancels), SUM(s.lost) FROM (
		SELECT public.erp_local_date(d.created_at), COALESCE(it->>'sku', ''), COALESCE(d.data->>'location', ''),
		       (it->>'qty')::numeric, 0::numeric, 0::numeric, 0::numeric
		  FROM %[1]s.documents d
		 CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(d.data->'items') = 'array' THEN d.data->'items' ELSE '[]'::jsonb END) it
		 WHERE d.doctype = 'POSCart' AND d.status IN ('Paid', 'Settled')
		   AND d.created_at >= NOW() - ($1::int + 1) * INTERVAL '1 day'
		   AND jsonb_typeof(it->'qty') = 'number'
		UNION ALL
		SELECT public.erp_local_date(inv.created_at), COALESCE(it->>'sku', ''), inv.location,
		       CASE WHEN inv.status = 'Cancelled' THEN 0 ELSE (it->>'qty')::numeric END, 0,
		       CASE WHEN inv.status = 'Cancelled' THEN (it->>'qty')::numeric ELSE 0 END, 0
		  FROM inv CROSS JOIN LATERAL jsonb_array_elements(inv.items) it
		 WHERE inv.created_at >= NOW() - ($1::int + 1) * INTERVAL '1 day' AND jsonb_typeof(it->'qty') = 'number'
		UNION ALL
		SELECT public.erp_local_date(ret.created_at), COALESCE(it->>'sku', ''), ret.location, 0, (it->>'qty')::numeric, 0, 0
		  FROM ret CROSS JOIN LATERAL jsonb_array_elements(ret.items) it
		 WHERE jsonb_typeof(it->'qty') = 'number'
		UNION ALL
		SELECT (l.created_at AT TIME ZONE public.erp_business_tz())::date, l.sku, l.location_code, 0, 0, 0, l.qty
		  FROM %[1]s.pos_lost_sales l
		 WHERE l.created_at >= NOW() - ($1::int + 1) * INTERVAL '1 day'
	) s(day, sku, location, sales, returns, cancels, lost)
	 WHERE s.day >= public.erp_today() - $1::int AND s.day < public.erp_today() AND s.sku <> '' AND s.location <> ''
	 GROUP BY 1, 2, 3`

// rebuildDemandHistory rewrites the recent days - or the whole window when
// nothing older is kept yet - and drops days older than the window.
func rebuildDemandHistory(tenantID, schema string) (int64, error) {
	hist := planningIntSetting(tenantID, PlanningHistoryDaysSetting, planningDefaultHistoryDays)
	days := hist
	var older bool
	if err := db.DB.QueryRow(fmt.Sprintf(
		`SELECT EXISTS (SELECT 1 FROM %s.planning_demand_daily WHERE day < public.erp_today() - $1::int)`, schema),
		demandRewriteDays).Scan(&older); err != nil {
		return 0, err
	}
	if older && demandRewriteDays < hist {
		days = demandRewriteDays
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM %s.planning_demand_daily
		 WHERE day >= public.erp_today() - $1::int OR day < public.erp_today() - $2::int`, schema), days, hist); err != nil {
		return 0, err
	}
	res, err := tx.Exec(fmt.Sprintf(demandDailySQL, schema), days)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %[1]s.planning_demand_daily d SET flag = 'stockout'
		  FROM %[1]s.inventory_daily_position p
		 WHERE p.day = d.day AND p.sku = d.sku AND p.location_code = d.location_code AND p.stockout
		   AND d.day >= public.erp_today() - $1::int`, schema), days); err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// demandSeries is one item at one location: a value per complete business day
// from its first demand to yesterday.
type demandSeries struct {
	SKU, Location string
	Start         time.Time // UTC midnight of the first day
	Qty           []float64
	Flag          []byte
}

// day is the date of index i.
func (s *demandSeries) day(i int) time.Time { return s.Start.AddDate(0, 0, i) }

// index is the position of a date, or -1 outside the series.
func (s *demandSeries) index(d time.Time) int {
	i := int(d.Sub(s.Start).Hours() / 24)
	if i < 0 || i >= len(s.Qty) {
		return -1
	}
	return i
}

// cleanDays counts the days a model may learn from.
func (s *demandSeries) cleanDays() int {
	n := 0
	for _, f := range s.Flag {
		if f == dayClean {
			n++
		}
	}
	return n
}

// recent is the demand on clean days among the last n days, and how many
// clean days there were.
func (s *demandSeries) recent(n int) (sum float64, days int) {
	for i := len(s.Qty) - 1; i >= 0 && i >= len(s.Qty)-n; i-- {
		if s.Flag[i] == dayClean {
			sum += s.Qty[i]
			days++
		}
	}
	return sum, days
}

// planDate parses "2006-01-02" as UTC midnight (date arithmetic only).
func planDate(v string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(v))
	return t, err == nil
}

func planYesterday() time.Time {
	t, _ := planDate(BusinessToday())
	return t.AddDate(0, 0, -1)
}

// loadDemandSeries reads every series at the given locations over the last
// days: demand rows, then the stockout days of the same items. Keys are
// "sku|location".
func loadDemandSeries(schema string, locations []string, days int) (map[string]*demandSeries, error) {
	out := map[string]*demandSeries{}
	if len(locations) == 0 {
		return out, nil
	}
	end := planYesterday()
	from := end.AddDate(0, 0, -(days - 1))
	type pt struct {
		day time.Time
		qty float64
	}
	raw := map[string][]pt{}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, location_code, day::text, (sales + lost)::float8
		  FROM %s.planning_demand_daily
		 WHERE location_code = ANY($1) AND day >= $2::date AND day <= $3::date
		 ORDER BY location_code, sku, day`, schema), pq.Array(locations), from.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sku, loc, d string
		var q float64
		if rows.Scan(&sku, &loc, &d, &q) != nil {
			continue
		}
		t, ok := planDate(d)
		if !ok {
			continue
		}
		k := sku + "|" + loc
		raw[k] = append(raw[k], pt{t, q})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for k, pts := range raw {
		i := strings.Index(k, "|")
		s := &demandSeries{SKU: k[:i], Location: k[i+1:], Start: pts[0].day}
		n := int(end.Sub(s.Start).Hours()/24) + 1
		s.Qty, s.Flag = make([]float64, n), make([]byte, n)
		for _, p := range pts {
			if j := s.index(p.day); j >= 0 {
				s.Qty[j] += p.qty
			}
		}
		out[k] = s
	}

	srows, err := db.DB.Query(fmt.Sprintf(`
		SELECT p.sku, p.location_code, p.day::text
		  FROM %[1]s.inventory_daily_position p
		 WHERE p.stockout AND p.location_code = ANY($1) AND p.day >= $2::date AND p.day <= $3::date
		   AND EXISTS (SELECT 1 FROM %[1]s.planning_demand_daily d
		                WHERE d.location_code = p.location_code AND d.sku = p.sku AND d.day >= $2::date)`, schema),
		pq.Array(locations), from.Format("2006-01-02"), end.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer srows.Close()
	for srows.Next() {
		var sku, loc, d string
		if srows.Scan(&sku, &loc, &d) != nil {
			continue
		}
		s := out[sku+"|"+loc]
		t, ok := planDate(d)
		if s == nil || !ok {
			continue
		}
		if j := s.index(t); j >= 0 {
			s.Flag[j] = dayStockout
		}
	}
	if err := srows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// markOutliers flags the days that sold far above the item's usual selling
// day. Too few selling days and nothing is flagged.
func markOutliers(s *demandSeries, factor float64) {
	if factor <= 1 {
		factor = planningDefaultOutlierFactor
	}
	var selling []float64
	for i, q := range s.Qty {
		if q > 0 && s.Flag[i] == dayClean {
			selling = append(selling, q)
		}
	}
	if len(selling) < demandOutlierMinDays {
		return
	}
	sort.Float64s(selling)
	med := selling[len(selling)/2]
	if len(selling)%2 == 0 {
		med = (selling[len(selling)/2-1] + selling[len(selling)/2]) / 2
	}
	for i, q := range s.Qty {
		if s.Flag[i] == dayClean && q > factor*med && q >= med+demandOutlierMinExtra {
			s.Flag[i] = dayOutlier
		}
	}
}

// DemandHistoryRow is one day of one item at one location (the history view).
type DemandHistoryRow struct {
	Day     string  `json:"day"`
	Sales   float64 `json:"sales"`
	Returns float64 `json:"returns"`
	Cancels float64 `json:"cancels"`
	Lost    float64 `json:"lost"`
	Flag    string  `json:"flag"`
}

// DemandHistory lists an item's demand days at a location, newest first.
func DemandHistory(tenantID, sku, location string, days int) ([]DemandHistoryRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if days <= 0 || days > 1500 {
		days = 90
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT day::text, sales::float8, returns::float8, cancels::float8, lost::float8, flag
		  FROM %s.planning_demand_daily
		 WHERE sku = $1 AND location_code = $2 AND day >= public.erp_today() - $3::int
		 ORDER BY day DESC`, schema), sku, location, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DemandHistoryRow{}
	for rows.Next() {
		var r DemandHistoryRow
		if err := rows.Scan(&r.Day, &r.Sales, &r.Returns, &r.Cancels, &r.Lost, &r.Flag); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
