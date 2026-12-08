package engines

// Item 323.4 (asks 323 and 331): the closing stock of every item at every
// location, one row a day, so a forecast can tell a day with no sales from a
// day with nothing to sell (a stockout day is unknown demand, not zero).
//
// The planning worker writes today's row on every tick; the last tick of the
// day leaves the closing position. History before the table existed is rebuilt
// once by an admin from the stock ledger (job "planning.position_rebuild"),
// never at deploy (Article 5). The rebuild:
//   - sums each item's ledger lines by business day and carries the balance
//     forward over days with no movement;
//   - skips an item and location whose book does not agree with its ledger
//     today (323.3 lists those) - its history would be wrong;
//   - never overwrites a day the nightly snapshot already wrote;
//   - has no reservations in the ledger, so a rebuilt day's available is its
//     on hand.

import (
	"context"
	"fmt"
	"strings"
	"wholeops_erp/db"
)

const PlanningPositionRebuildJob = "planning.position_rebuild"

// SnapshotDailyPosition writes today's position for every item and location
// (upsert, so it can run as often as the worker ticks). Rebuilt rows for today
// are replaced too: the live book is better than the ledger's sum.
func SnapshotDailyPosition(tenantID string) (int64, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	return snapshotDailyPosition(schema)
}

func snapshotDailyPosition(schema string) (int64, error) {
	res, err := db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %[1]s.inventory_daily_position (day, sku, location_code, on_hand, available, stockout, source)
		SELECT public.erp_today(), sku, location_code, on_hand, available, available <= 0, 'snapshot'
		  FROM %[1]s.inventory_availability
		ON CONFLICT (day, sku, location_code) DO UPDATE
		   SET on_hand = EXCLUDED.on_hand, available = EXCLUDED.available,
		       stockout = EXCLUDED.stockout, source = 'snapshot'`, schema))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RebuildPositionInput is one rebuild: a location ("" = every location) and
// how many days back to start.
type RebuildPositionInput struct {
	Location string `json:"location_code"`
	Days     int    `json:"days"`
}

// QueueDailyPositionRebuild asks the job runner to rebuild history. One per
// location and day: a second click the same day is the same job.
func QueueDailyPositionRebuild(tenantID, userID string, in RebuildPositionInput) (string, error) {
	in.Location = strings.TrimSpace(in.Location)
	if in.Days <= 0 {
		in.Days = planningIntSetting(tenantID, PlanningHistoryDaysSetting, planningDefaultHistoryDays)
	}
	if in.Days > 1500 {
		return "", readinessErr("rebuild at most 1500 days")
	}
	payload := map[string]interface{}{"location_code": in.Location, "days": in.Days, "requested_by": userID}
	id, err := EnqueueJob(tenantID, PlanningPositionRebuildJob, payload,
		fmt.Sprintf("position-rebuild|%s|%s|%d", BusinessToday(), in.Location, in.Days))
	if err == nil {
		LogAuditEvent(tenantID, userID, "PLANNING_POSITION_REBUILD", "SUCCESS",
			fmt.Sprintf("Queued daily stock position rebuild (%d days, location %q)", in.Days, in.Location))
	}
	return id, err
}

// rebuildDailyPosition fills the history of one location ("" = all) from the
// stock ledger. It returns the rows written.
func rebuildDailyPosition(ctx context.Context, schema, location string, days int) (int64, error) {
	res, err := db.DB.ExecContext(ctx, fmt.Sprintf(`
		WITH moves AS (
			SELECT data->>'item_id' AS sku, data->>'warehouse_id' AS loc,
			       public.erp_local_date(created_at) AS day,
			       SUM(COALESCE(NULLIF(data->>'qty', '')::numeric, 0)) AS qty
			  FROM %[1]s.documents
			 WHERE doctype = 'StockLedgerEntry' AND deleted_at IS NULL
			   AND COALESCE(data->>'voucher_type', '') <> 'ConditionChange'
			   AND ($1 = '' OR data->>'warehouse_id' = $1)
			 GROUP BY 1, 2, 3
		), agrees AS (
			SELECT m.sku, m.loc
			  FROM moves m
			  JOIN %[1]s.inventory_availability ia ON ia.sku = m.sku AND ia.location_code = m.loc
			 GROUP BY m.sku, m.loc, ia.on_hand
			HAVING SUM(m.qty) = ia.on_hand
		), bal AS (
			SELECT m.sku, m.loc, m.day,
			       SUM(m.qty) OVER (PARTITION BY m.sku, m.loc ORDER BY m.day) AS on_hand,
			       LEAD(m.day) OVER (PARTITION BY m.sku, m.loc ORDER BY m.day) AS next_day
			  FROM moves m
			  JOIN agrees a ON a.sku = m.sku AND a.loc = m.loc
		)
		INSERT INTO %[1]s.inventory_daily_position (day, sku, location_code, on_hand, available, stockout, source)
		SELECT g.day, b.sku, b.loc, b.on_hand, b.on_hand, b.on_hand <= 0, 'rebuild'
		  FROM bal b
		 CROSS JOIN LATERAL (
			SELECT d::date AS day
			  FROM generate_series(GREATEST(b.day, public.erp_today() - $2::int),
			                       COALESCE(b.next_day - 1, public.erp_today() - 1), interval '1 day') d
		 ) g
		ON CONFLICT (day, sku, location_code) DO NOTHING`, schema), location, days)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func init() {
	RegisterJobHandler(PlanningPositionRebuildJob, func(ctx context.Context, schema string, job Job) (map[string]interface{}, error) {
		loc, _ := job.Payload["location_code"].(string)
		days := int(numFromInterface(job.Payload["days"]))
		if days <= 0 {
			days = planningDefaultHistoryDays
		}
		n, err := rebuildDailyPosition(ctx, schema, loc, days)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"rows": n}, nil
	})
}

// DailyPositionRow is one day of one item at one location.
type DailyPositionRow struct {
	Day       string  `json:"day"`
	OnHand    float64 `json:"on_hand"`
	Available float64 `json:"available"`
	Stockout  bool    `json:"stockout"`
	Source    string  `json:"source"`
}

// DailyPosition lists an item's days at a location, newest first.
func DailyPosition(tenantID, sku, location string, days int) ([]DailyPositionRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if days <= 0 || days > 1500 {
		days = 90
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT day::text, on_hand::float8, available::float8, stockout, source
		  FROM %s.inventory_daily_position
		 WHERE sku = $1 AND location_code = $2 AND day > public.erp_today() - $3::int
		 ORDER BY day DESC`, schema), sku, location, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DailyPositionRow{}
	for rows.Next() {
		var r DailyPositionRow
		if err := rows.Scan(&r.Day, &r.OnHand, &r.Available, &r.Stockout, &r.Source); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
