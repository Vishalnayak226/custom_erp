package engines

// Ask 343 (332.14): the store scorecard.
//
// A store that rejects many of its pick tasks ranks lower when orders are
// placed and when they hop, until its rate falls. The rate is the share of
// its pick tasks from the last N days that it rejected. A person moving an
// order does not count against the store, and a cancelled order's task is not
// counted at all. Ranking lower is a soft ship-from rule in applyShipLimits:
// the store sits below every store that can fill the order, and still takes
// the order when no other store can. Off (0) by default.

import (
	"fmt"
	"math"
	"sort"

	"wholeops_erp/db"
)

const (
	SettingScorecardRejectPct = "oms.scorecard.reject_pct"
	SettingScorecardDays      = "oms.scorecard.days"
	SettingScorecardMinTasks  = "oms.scorecard.min_tasks"
)

func init() {
	RegisterSetting(SettingDefinition{Key: SettingScorecardRejectPct, Module: "OMS", Label: "Rank a store lower at this reject rate",
		Type: SettingTypeInt, Default: "0", Unit: "%", Min: settingBound(0), Max: settingBound(100),
		Description: "0 means off. A store that rejects this share of its pick tasks or more ranks below the other stores until its rate falls. A person moving an order does not count."})
	RegisterSetting(SettingDefinition{Key: SettingScorecardDays, Module: "OMS", Label: "Days the reject rate covers",
		Type: SettingTypeInt, Default: "14", Unit: "days", Min: settingBound(1), Max: settingBound(365),
		Description: "The store scorecard counts pick tasks from this many days back."})
	RegisterSetting(SettingDefinition{Key: SettingScorecardMinTasks, Module: "OMS", Label: "Pick tasks before a store is ranked",
		Type: SettingTypeInt, Default: "5", Min: settingBound(1),
		Description: "A store with fewer pick tasks in the period is never ranked lower."})

	RegisterReport(ReportDefinition{ID: "store-scorecard", Label: "Store scorecard", Category: "OMS",
		Columns: []ReportColumn{
			{Key: "location_code", Label: "Store"},
			{Key: "tasks", Label: "Pick tasks", Total: true},
			{Key: "rejected", Label: "Rejected", Total: true},
			{Key: "reject_pct", Label: "Reject %"},
			{Key: "ranked_lower", Label: "Ranked lower"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := StoreScorecard(tenantID)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		}})
}

// StoreScore is one store's line on the scorecard.
type StoreScore struct {
	Location    string  `json:"location_code"`
	Tasks       int     `json:"tasks"`
	Rejected    int     `json:"rejected"`
	RejectPct   float64 `json:"reject_pct"`
	RankedLower string  `json:"ranked_lower"` // "Yes" or ""
}

// StoreScorecard is every store with pick tasks in the period, worst rate
// first.
func StoreScorecard(tenantID string) ([]StoreScore, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := storeScores(schema)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].RejectPct != rows[j].RejectPct {
			return rows[i].RejectPct > rows[j].RejectPct
		}
		return rows[i].Location < rows[j].Location
	})
	return rows, nil
}

// scorecardRankedLower is the stores ranked lower now (empty when off).
func scorecardRankedLower(schema string) (map[string]bool, error) {
	out := map[string]bool{}
	if GetSettingIntForSchema(schema, SettingScorecardRejectPct) <= 0 {
		return out, nil
	}
	rows, err := storeScores(schema)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.RankedLower != "" {
			out[r.Location] = true
		}
	}
	return out, nil
}

func storeScores(schema string) ([]StoreScore, error) {
	pct := GetSettingIntForSchema(schema, SettingScorecardRejectPct)
	days := GetSettingIntForSchema(schema, SettingScorecardDays)
	if days < 1 {
		days = 1
	}
	minTasks := GetSettingIntForSchema(schema, SettingScorecardMinTasks)
	if minTasks < 1 {
		minTasks = 1
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT data->>'location_code',
		       COUNT(*) FILTER (WHERE status <> $2 AND COALESCE(data->>'reject_reason', '') <> $3),
		       COUNT(*) FILTER (WHERE status = 'Rejected' AND COALESCE(data->>'reject_reason', '') <> $3)
		  FROM %s.documents
		 WHERE doctype = 'FulfillmentTask' AND deleted_at IS NULL
		   AND COALESCE(data->>'order_id', '') <> '' AND COALESCE(data->>'location_code', '') <> ''
		   AND created_at >= now() - make_interval(days => $1)
		 GROUP BY 1`, schema), days, FulfillmentTaskCancelled, HopReasonMoved)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoreScore{}
	for rows.Next() {
		var r StoreScore
		if err := rows.Scan(&r.Location, &r.Tasks, &r.Rejected); err != nil {
			return nil, err
		}
		if r.Tasks == 0 {
			continue
		}
		r.RejectPct = math.Round(float64(r.Rejected)*1000/float64(r.Tasks)) / 10
		if pct > 0 && r.Tasks >= minTasks && r.Rejected*100 >= pct*r.Tasks {
			r.RankedLower = "Yes"
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
