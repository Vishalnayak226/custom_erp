package engines

// Ask 343 (332.13): the hop report.
//
// One row per store for pick tasks created in the period: how many came by a
// hop, how many the store started and how fast, and how many it rejected,
// split by reason. "Orders waiting" is now, not the period: orders on hold
// for stock or a person whose last reject was at this store. The drill-down
// lists the store's rejected tasks. It reads what the hopping engine already
// writes on each task (332.1-332.8) plus accepted_at, stamped when a task
// leaves Pending.

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"wholeops_erp/db"
)

func init() {
	cols := []ReportColumn{
		{Key: "location_code", Label: "Store"},
		{Key: "tasks", Label: "Pick tasks", Total: true},
		{Key: "by_hop", Label: "Came by hop", Total: true},
		{Key: "started", Label: "Started", Total: true},
		{Key: "rejected", Label: "Rejected", Total: true},
	}
	for _, r := range hopReasons {
		cols = append(cols, ReportColumn{Key: r.Code, Label: r.Label, Total: true})
	}
	cols = append(cols,
		ReportColumn{Key: "reject_pct", Label: "Reject %"},
		ReportColumn{Key: "mins_to_start", Label: "Minutes to start"},
		ReportColumn{Key: "waiting", Label: "Orders waiting", Total: true},
	)
	RegisterReport(ReportDefinition{ID: "hop-report", Label: "Hop report", Category: "OMS",
		Columns:   cols,
		Params:    []ReportParam{{Key: "from", Label: "From", Type: "date"}, {Key: "to", Label: "To", Type: "date"}},
		Run:       hopReportRun,
		DrillDown: hopReportDrillDown,
	})
}

// hopReportWhere is the task filter both the report and its drill-down use.
func hopReportWhere(params map[string]string, args []interface{}) (string, []interface{}) {
	w := ` WHERE doctype = 'FulfillmentTask' AND deleted_at IS NULL
	   AND COALESCE(data->>'order_id', '') <> '' AND COALESCE(data->>'location_code', '') <> ''`
	if from := params["from"]; from != "" {
		args = append(args, from)
		w += fmt.Sprintf(" AND created_at >= public.erp_day_start($%d::date)", len(args))
	}
	if to := params["to"]; to != "" {
		args = append(args, to)
		w += fmt.Sprintf(" AND created_at < public.erp_day_start($%d::date + 1)", len(args))
	}
	return w, args
}

func hopReportRun(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	stores := map[string]map[string]interface{}{}
	row := func(loc string) map[string]interface{} {
		if r, ok := stores[loc]; ok {
			return r
		}
		r := map[string]interface{}{"location_code": loc, "tasks": 0, "by_hop": 0, "started": 0, "rejected": 0,
			"reject_pct": 0.0, "mins_to_start": 0.0, "waiting": 0}
		for _, h := range hopReasons {
			r[h.Code] = 0
		}
		stores[loc] = r
		return r
	}

	// Tasks, hops in, starts and time to start, per store.
	where, args := hopReportWhere(params, []interface{}{FulfillmentTaskCancelled})
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT data->>'location_code',
		       COUNT(*) FILTER (WHERE status <> $1),
		       COUNT(*) FILTER (WHERE status <> $1 AND COALESCE(data->>'hop_of', '') <> ''),
		       COUNT(*) FILTER (WHERE data->>'accepted_at' IS NOT NULL),
		       COALESCE(AVG(EXTRACT(EPOCH FROM ((data->>'accepted_at')::timestamptz - created_at)) / 60)
		                FILTER (WHERE data->>'accepted_at' IS NOT NULL), 0)
		  FROM %s.documents`+where+` GROUP BY 1`, schema), args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var loc string
		var tasks, byHop, started int
		var mins float64
		if err := rows.Scan(&loc, &tasks, &byHop, &started, &mins); err != nil {
			rows.Close()
			return nil, err
		}
		r := row(loc)
		r["tasks"], r["by_hop"], r["started"] = tasks, byHop, started
		r["mins_to_start"] = math.Round(mins*10) / 10
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Rejects by reason. A person's move is shown but is not the store's reject.
	where, args = hopReportWhere(params, nil)
	rows, err = db.DB.Query(fmt.Sprintf(`
		SELECT data->>'location_code', COALESCE(data->>'reject_reason', ''), COUNT(*)
		  FROM %s.documents`+where+` AND status = 'Rejected' GROUP BY 1, 2`, schema), args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var loc, reason string
		var n int
		if err := rows.Scan(&loc, &reason, &n); err != nil {
			rows.Close()
			return nil, err
		}
		r := row(loc)
		if _, known := hopReasonFor(reason); !known {
			reason = HopReasonOther
		}
		r[reason] = r[reason].(int) + n
		if reason != HopReasonMoved {
			r["rejected"] = r["rejected"].(int) + n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Orders waiting now, at the store that rejected them last.
	rows, err = db.DB.Query(fmt.Sprintf(`
		SELECT loc, COUNT(*) FROM (
		  SELECT DISTINCT ON (t.data->>'order_id') t.data->>'location_code' AS loc
		    FROM %[1]s.documents t
		    JOIN %[1]s.documents o ON o.doctype = 'SalesOrder' AND o.id = t.data->>'order_id' AND o.deleted_at IS NULL
		   WHERE t.doctype = 'FulfillmentTask' AND t.deleted_at IS NULL AND t.status = 'Rejected'
		     AND COALESCE(t.data->>'location_code', '') <> ''
		     AND o.status = 'On Hold' AND o.data->>'hold_reason' = $1
		   ORDER BY t.data->>'order_id', t.data->>'rejected_at' DESC NULLS LAST, t.created_at DESC
		) w GROUP BY loc`, schema), HoldAllocationFailed)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var loc string
		var n int
		if err := rows.Scan(&loc, &n); err != nil {
			rows.Close()
			return nil, err
		}
		row(loc)["waiting"] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]map[string]interface{}, 0, len(stores))
	for _, r := range stores {
		// The reject rate counts only tasks the store could have filled.
		if t := r["tasks"].(int) - r[HopReasonMoved].(int); t > 0 {
			r["reject_pct"] = math.Round(float64(r["rejected"].(int))*1000/float64(t)) / 10
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["location_code"].(string) < out[j]["location_code"].(string) })
	return out, nil
}

// hopReportDrillDown lists one store's rejected tasks in the period.
func hopReportDrillDown(tenantID, rowKey string, params map[string]string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	where, args := hopReportWhere(params, []interface{}{rowKey})
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, data FROM %s.documents`+where+` AND status = 'Rejected' AND data->>'location_code' = $1
		 ORDER BY data->>'rejected_at' DESC NULLS LAST, id LIMIT 500`, schema), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		var d map[string]interface{}
		_ = json.Unmarshal(raw, &d)
		reason := strField(d, "reject_label")
		if reason == "" {
			reason = strField(d, "reject_reason")
		}
		var to []string
		if list, ok := d["hopped_to"].([]interface{}); ok {
			for _, v := range list {
				if s, ok := v.(string); ok && s != "" {
					to = append(to, s)
				}
			}
		}
		out = append(out, map[string]interface{}{
			"task": id, "order": strField(d, "order_id"), "reason": reason, "note": strField(d, "reject_note"),
			"rejected_at": strField(d, "rejected_at"), "by": strField(d, "rejected_by"),
			"outcome": strField(d, "hop_outcome"), "moved_to": strings.Join(to, ", "),
		})
	}
	return out, rows.Err()
}
