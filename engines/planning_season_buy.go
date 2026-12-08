package engines

// Item 323.28 (ask 331): the one-time season buy. For an item bought once for
// a season, with no reorder, the right quantity is where the chance of
// selling one more piece equals the critical ratio cu / (cu + co)
// (Vandeput ch. 11):
//
//	cu  what a piece short costs: price less cost, the margin lost
//	co  what a piece left over costs: cost less what it fetches after the
//	    season (planning.season_salvage_pct of cost)
//
// Season demand is the stored forecast over the season's days (its path, then
// its last rate), with the forecast's daily spread grown by the square root of
// the days. Order up to = demand + z x spread, z at the critical ratio; the buy
// is that less the stock already available there.

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	PlanningSeasonSalvageSetting = "planning.season_salvage_pct"
	seasonDefaultDays            = 90
)

func init() {
	RegisterSetting(SettingDefinition{Key: PlanningSeasonSalvageSetting, Module: "Inventory", Label: "Season buy: end-of-season value",
		Type: SettingTypeFloat, Default: "30", Unit: "%", Min: settingBound(0), Max: settingBound(100),
		Description: "What an unsold piece fetches after the season, as a per cent of its cost."})
}

// seasonBuy is the critical-ratio quantity for one item at one location.
func seasonBuy(price, cost, salvagePct, mean, sd, available float64) (ratio, upTo, buy float64) {
	cu := price - cost
	co := cost * (1 - math.Min(math.Max(salvagePct, 0), 100)/100)
	if cu <= 0 || mean <= 0 {
		return 0, 0, 0 // no margin, or no demand: nothing to buy
	}
	ratio = cu / (cu + co)
	z := normInv(math.Min(math.Max(ratio, 0.001), 0.999))
	upTo = math.Max(math.Ceil(mean+z*math.Max(sd, 0)-1e-9), 0)
	return ratio, upTo, math.Max(upTo-math.Max(available, 0), 0)
}

// SeasonBuyRow is one item x location's season buy.
type SeasonBuyRow struct {
	Location  string  `json:"location"`
	Sku       string  `json:"sku"`
	Category  string  `json:"category"`
	Price     float64 `json:"price"`
	Cost      float64 `json:"cost"`
	Short     float64 `json:"short_cost"`
	Over      float64 `json:"over_cost"`
	Ratio     float64 `json:"critical_ratio_pct"`
	Demand    float64 `json:"season_demand"`
	Spread    float64 `json:"spread"`
	UpTo      float64 `json:"order_up_to"`
	Available float64 `json:"available"`
	Buy       float64 `json:"buy"`
	Value     float64 `json:"value"`
}

// SeasonBuy lists the season buy for every forecast item, optionally at one
// location or in one category. days <= 0 is 90.
func SeasonBuy(tenantID, location, category string, days int) ([]SeasonBuyRow, error) {
	if days <= 0 {
		days = seasonDefaultDays
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	salvage := GetSettingFloat(tenantID, PlanningSeasonSalvageSetting)
	var refs []string
	if location = strings.TrimSpace(location); location != "" {
		refs = []string{location}
		locs, err := loadRequestLocations(schema)
		if err != nil {
			return nil, err
		}
		if l := locs.get(location); l != nil {
			refs = []string{l.ID, l.Code}
		}
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		WITH it AS (
			SELECT id, COALESCE(NULLIF(data->>'code', ''), id) AS code, COALESCE(data->>'category', '') AS category,
			       COALESCE(NULLIF(data->>'sale_price', '')::numeric, NULLIF(data->>'mrp', '')::numeric, 0)::float8 AS price,
			       COALESCE(NULLIF(data->>'standard_cost', '')::numeric, 0)::float8 AS cost
			  FROM %[1]s.documents WHERE doctype = 'Item' AND deleted_at IS NULL
		)
		SELECT f.location_code, f.sku, it.category, it.price, it.cost, f.daily_rate::float8, f.sigma_daily::float8, f.path::text,
		       (SELECT COALESCE(SUM(a.available), 0) FROM %[1]s.inventory_availability a
		         WHERE a.sku = f.sku AND a.location_code = f.location_code)::float8
		  FROM %[1]s.planning_forecast f
		  JOIN it ON it.id = f.sku OR it.code = f.sku
		 WHERE (cardinality($1::text[]) = 0 OR f.location_code = ANY($1))
		   AND ($2 = '' OR lower(it.category) = lower($2))
		 ORDER BY f.location_code, f.sku`, schema), pq.Array(refs), strings.TrimSpace(category))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SeasonBuyRow{}
	seen := map[string]bool{}
	for rows.Next() {
		var r SeasonBuyRow
		var f plannedForecast
		var path string
		if err := rows.Scan(&r.Location, &r.Sku, &r.Category, &r.Price, &r.Cost, &f.Rate, &f.Sigma, &path, &r.Available); err != nil {
			return nil, err
		}
		if k := r.Location + "|" + r.Sku; seen[k] {
			continue // an item whose id and code both match
		} else {
			seen[k] = true
		}
		_ = json.Unmarshal([]byte(path), &f.Path)
		mean, sd := f.over(float64(days)), f.Sigma*math.Sqrt(float64(days))
		ratio, upTo, buy := seasonBuy(r.Price, r.Cost, salvage, mean, sd, r.Available)
		r.Short = round2(math.Max(r.Price-r.Cost, 0))
		r.Over = round2(r.Cost * (1 - math.Min(math.Max(salvage, 0), 100)/100))
		r.Ratio = math.Round(ratio*1000) / 10
		r.Demand, r.Spread, r.UpTo, r.Buy = round2(mean), round2(sd), upTo, buy
		r.Value = round2(buy * r.Cost)
		out = append(out, r)
	}
	return out, rows.Err()
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "season-buy", Label: "Season buy", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "location", Label: "Location"},
			{Key: "sku", Label: "Item"},
			{Key: "category", Label: "Category"},
			{Key: "price", Label: "Price"},
			{Key: "cost", Label: "Cost"},
			{Key: "short_cost", Label: "Cost of one short"},
			{Key: "over_cost", Label: "Cost of one over"},
			{Key: "critical_ratio_pct", Label: "Critical ratio %"},
			{Key: "season_demand", Label: "Season demand"},
			{Key: "spread", Label: "Spread"},
			{Key: "order_up_to", Label: "Order up to"},
			{Key: "available", Label: "Available"},
			{Key: "buy", Label: "Buy"},
			{Key: "value", Label: "Value"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "category", Label: "Category (optional)", Type: "text"},
			{Key: "days", Label: "Season days (optional, 90)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			days := 0
			fmt.Sscanf(strings.TrimSpace(params["days"]), "%d", &days)
			rows, err := SeasonBuy(tenantID, params["location"], params["category"], days)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
