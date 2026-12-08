package engines

// Item 323.6 (asks 323 and 331): transfer lanes - how long stock takes to
// move between two locations and what a piece costs to send.
//
// Lane time is measured: from a transfer's dispatch to its first receipt
// event, over the window, per from -> to pair. Distance is the PIN-code
// distance ask 324 uses. The cost per piece is the client's own figure by
// distance band (Settings > Inventory: near, mid, far; far also covers an
// unknown distance). The planning run reads lane time to date a transfer's
// arrival, and the redistribution (323.25) weighs the cost.

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"
)

const transferLaneDefaultDays = 180

// TransferLaneRow is one from -> to pair.
type TransferLaneRow struct {
	From         string  `json:"from"`
	FromName     string  `json:"from_name"`
	To           string  `json:"to"`
	ToName       string  `json:"to_name"`
	Transfers    int     `json:"transfers"`
	MeanDays     float64 `json:"mean_days"`
	SDDays       float64 `json:"sd_days"`
	MinDays      float64 `json:"min_days"`
	MaxDays      float64 `json:"max_days"`
	DistanceKm   float64 `json:"distance_km"` // -1 = not known
	Band         string  `json:"band"`
	CostPerPiece float64 `json:"cost_per_piece"`
}

// transferLaneStats is dispatch-to-first-receipt days per "from|to" (location
// ids), over the last days.
func transferLaneStats(schema string, locs requestLocations, days int) (map[string]*leadStat, error) {
	if days <= 0 {
		days = transferLaneDefaultDays
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'from_warehouse', ''), COALESCE(data->>'to_warehouse', ''),
		       data->>'dispatched_at', COALESCE(data->>'transfer_events', '')
		  FROM %s.documents
		 WHERE doctype = 'TransferOrder' AND deleted_at IS NULL
		   AND COALESCE(data->>'dispatched_at', '') <> '' AND COALESCE(data->>'transfer_events', '') <> ''
		   AND updated_at > CURRENT_TIMESTAMP - make_interval(days => $1)`, schema), days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*leadStat{}
	for rows.Next() {
		var from, to, sent, raw string
		if rows.Scan(&from, &to, &sent, &raw) != nil {
			continue
		}
		at, err := time.Parse(time.RFC3339, sent)
		if err != nil {
			continue
		}
		var events []transferEvent
		if json.Unmarshal([]byte(raw), &events) != nil {
			continue
		}
		var got time.Time
		for _, e := range events {
			if e.Kind != "Receipt" {
				continue
			}
			if t, err := time.Parse(time.RFC3339, e.At); err == nil && (got.IsZero() || t.Before(got)) {
				got = t
			}
		}
		if got.IsZero() {
			continue
		}
		d := math.Max(0, math.Round(got.Sub(at).Hours()/24*10)/10)
		k := locs.canon(from) + "|" + locs.canon(to)
		s := out[k]
		if s == nil {
			s = &leadStat{}
			out[k] = s
		}
		s.add(d, 0, false)
	}
	return out, rows.Err()
}

// laneBand is the distance band and the client's cost per piece for it.
func laneBand(tenantID string, km float64, known bool) (string, float64) {
	near := float64(planningIntSetting(tenantID, PlanningLaneNearKmSetting, planningDefaultLaneNearKm))
	mid := float64(planningIntSetting(tenantID, PlanningLaneMidKmSetting, planningDefaultLaneMidKm))
	cost := func(key string, def float64) float64 {
		if raw := strings.TrimSpace(GetSettingString(tenantID, key)); raw != "" {
			return GetSettingFloat(tenantID, key)
		}
		return def
	}
	switch {
	case !known:
		return "Unknown", cost(PlanningLaneCostFarSetting, planningDefaultLaneCostFarRupe)
	case km <= near:
		return "Near", cost(PlanningLaneCostNearSetting, planningDefaultLaneCostNearRupe)
	case km <= mid:
		return "Mid", cost(PlanningLaneCostMidSetting, planningDefaultLaneCostMidRupe)
	default:
		return "Far", cost(PlanningLaneCostFarSetting, planningDefaultLaneCostFarRupe)
	}
}

// TransferLanes is the report: every lane with history, optionally touching
// one location.
func TransferLanes(tenantID, location string, days int) ([]TransferLaneRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return nil, err
	}
	stats, err := transferLaneStats(schema, locs, days)
	if err != nil {
		return nil, err
	}
	only := ""
	if strings.TrimSpace(location) != "" {
		only = locs.canon(location)
	}
	var pins []string
	for k := range stats {
		i := strings.Index(k, "|")
		for _, id := range []string{k[:i], k[i+1:]} {
			if l := locs.byID[id]; l != nil && l.Pincode != "" {
				pins = append(pins, l.Pincode)
			}
		}
	}
	coords, _ := pinCoordinates(schema, pins)
	out := []TransferLaneRow{}
	for k, s := range stats {
		i := strings.Index(k, "|")
		from, to := k[:i], k[i+1:]
		if only != "" && from != only && to != only {
			continue
		}
		r := TransferLaneRow{From: from, FromName: from, To: to, ToName: to, Transfers: s.n,
			MeanDays: round2(s.mean()), SDDays: round2(s.sd()), MinDays: s.min, MaxDays: s.max, DistanceKm: -1}
		f, t := locs.byID[from], locs.byID[to]
		if f != nil {
			r.FromName = f.label()
		}
		if t != nil {
			r.ToName = t.label()
		}
		km, known := 0.0, false
		if f != nil && t != nil {
			km, known = pinDistanceKm(coords, f.Pincode, t.Pincode)
		}
		if known {
			r.DistanceKm = math.Round(km)
		}
		r.Band, r.CostPerPiece = laneBand(tenantID, km, known)
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out, nil
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "transfer-lanes", Label: "Transfer lanes", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "from_name", Label: "From"},
			{Key: "to_name", Label: "To"},
			{Key: "transfers", Label: "Transfers"},
			{Key: "mean_days", Label: "Mean days"},
			{Key: "sd_days", Label: "Spread (days)"},
			{Key: "min_days", Label: "Fastest"},
			{Key: "max_days", Label: "Slowest"},
			{Key: "distance_km", Label: "Km (-1 = not known)"},
			{Key: "band", Label: "Band"},
			{Key: "cost_per_piece", Label: "Cost per piece"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "days", Label: "Days back (optional, 180)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			days := 0
			fmt.Sscanf(strings.TrimSpace(params["days"]), "%d", &days)
			rows, err := TransferLanes(tenantID, params["location"], days)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
