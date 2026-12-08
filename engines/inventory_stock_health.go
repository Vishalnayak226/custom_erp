package engines

// Item 323.24 (ask 331): stock health. Every item x location the latest
// planning run covered, and every piece in stock by its receipt age, gets one
// of four grades. The planning run (which stock may be given) and the Stock
// health and Piece age reports read the same rule, stockHealthGrade:
//
//	Blocked               held by Planning Readiness (book and ledger differ,
//	                      negative stock, ...)
//	Dead or end of life   the item is End of life or Exit, or its policy is
//	                      Manual/exit; or the stock covers more than the dead
//	                      days; or, with no forecast demand, nothing has sold
//	                      there for the dead days
//	Slow or excess        the stock covers more than the slow days, has no
//	                      forecast demand, or is above the plan's target
//	Healthy or protected  everything else; Launch items and stock at or under
//	                      the display floor are always here
//
// The slow and dead days are the policy's (323.10), else the settings. Dead
// and end-of-life stock is the exit list: the Stock health report filtered to
// that grade, for the buyer to mark down, return to the vendor or dispose
// of. It is never transferred automatically (scenario 4).

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

// The four grades.
const (
	HealthGood    = "Healthy or protected"
	HealthSlow    = "Slow or excess"
	HealthDead    = "Dead or end of life"
	HealthBlocked = "Blocked"
)

// healthIn is what one grade is made from.
type healthIn struct {
	Available, Rate   float64
	Floor             float64 // the display floor the plan keeps here
	Target            float64 // the plan's order-up-to level; 0 = none
	SlowDays          int
	DeadDays          int
	SaleAge           int // days since the last sale here; -1 = not known
	Lifecycle, Policy string
	Held              string // the readiness reason, when held
	Warehouse         bool   // a warehouse sells nothing itself: no cover or sale-age rule
}

// healthOut is one grade and why.
type healthOut struct {
	Grade, Reason string
	Cover         float64 // days of cover; -1 = no forecast demand
	Excess        float64 // pieces above the plan's target
}

func stockHealthGrade(in healthIn) healthOut {
	out := healthOut{Grade: HealthGood, Cover: -1}
	if in.Rate > 0 {
		out.Cover = math.Round(in.Available/in.Rate*10) / 10
	}
	switch {
	case in.Held != "":
		out.Grade, out.Reason = HealthBlocked, in.Held
		return out
	case strings.EqualFold(in.Lifecycle, "End of life") || strings.EqualFold(in.Lifecycle, "Exit") || in.Policy == PolicyManualExit:
		out.Grade, out.Reason = HealthDead, "end of life"
		return out
	case strings.EqualFold(in.Lifecycle, "Launch") || in.Policy == PolicyLaunch:
		out.Reason = "launch"
		return out
	case in.Floor > 0 && in.Available <= in.Floor:
		out.Reason = "holds the display floor"
		return out
	case in.Warehouse:
		return out
	}
	if in.Rate > 0 {
		switch {
		case in.DeadDays > 0 && out.Cover > float64(in.DeadDays):
			out.Grade, out.Reason = HealthDead, fmt.Sprintf("%g days of cover", out.Cover)
			return out
		case in.SlowDays > 0 && out.Cover > float64(in.SlowDays):
			out.Grade, out.Reason = HealthSlow, fmt.Sprintf("%g days of cover", out.Cover)
			return out
		}
	} else {
		if in.DeadDays > 0 && in.SaleAge >= in.DeadDays {
			out.Grade, out.Reason = HealthDead, fmt.Sprintf("no sale in %d days", in.SaleAge)
			return out
		}
		out.Grade, out.Reason = HealthSlow, "no forecast demand"
		return out
	}
	if in.Target > 0 && in.Available > in.Target {
		out.Excess = math.Round((in.Available-in.Target)*100) / 100
		out.Grade, out.Reason = HealthSlow, "above the plan's target"
	}
	return out
}

// saleAges is how long ago each item last sold at one location, from the
// demand history (323.16), keyed by the item's code. kept is how many days of
// history the location has at all: an item that never sold there counts from
// the later of its creation and the first day kept, so a location (or a
// client) whose history is still empty marks nothing dead.
type saleAges struct {
	last map[string]int
	kept int
}

func lastSaleAges(schema string, refs []string, key func(string) string) (saleAges, error) {
	out := saleAges{last: map[string]int{}}
	if err := db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE((public.erp_today() - MIN(day))::int, 0)
		  FROM %s.planning_demand_daily WHERE location_code = ANY($1)`, schema), pq.Array(refs)).Scan(&out.kept); err != nil {
		return out, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT sku, (public.erp_today() - MAX(day))::int
		  FROM %s.planning_demand_daily
		 WHERE location_code = ANY($1) AND sales > 0
		 GROUP BY sku`, schema), pq.Array(refs))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var sku string
		var age int
		if rows.Scan(&sku, &age) != nil {
			continue
		}
		k := key(sku)
		if cur, ok := out.last[k]; !ok || age < cur {
			out.last[k] = age
		}
	}
	return out, rows.Err()
}

// of is the days since the item last sold here.
func (a saleAges) of(sku string, it planItem, today time.Time) int {
	if d, ok := a.last[sku]; ok {
		return d
	}
	age := a.kept
	if c, err := time.ParseInLocation("2006-01-02", it.Created, BusinessLocation()); err == nil {
		if d := int(today.Sub(c).Hours() / 24); d < age {
			age = d
		}
	}
	if age < 0 {
		age = 0
	}
	return age
}

// StockHealthRow is one item at one location.
type StockHealthRow struct {
	LocationCode string  `json:"location_code"`
	LocationName string  `json:"location_name"`
	Sku          string  `json:"sku"`
	ItemName     string  `json:"item_name"`
	Category     string  `json:"category"`
	Vendor       string  `json:"vendor"`
	Grade        string  `json:"grade"`
	Reason       string  `json:"reason"`
	Available    float64 `json:"available"`
	CoverDays    float64 `json:"cover_days"`
	SaleAge      int     `json:"days_since_sale"`
	Excess       float64 `json:"excess"`
	Value        float64 `json:"value"`
	Policy       string  `json:"policy"`
}

// StockHealth grades every item x location the latest run planned, with
// today's available stock. location "" = every location; grade "" = all.
func StockHealth(tenantID, location, grade string) ([]StockHealthRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	return stockHealth(tenantID, schema, location, grade)
}

func stockHealth(tenantID, schema, location, grade string) ([]StockHealthRow, error) {
	locs, scope, _, err := planningScopeLocations(tenantID, schema, "")
	if err != nil {
		return nil, err
	}
	rep, err := planningReadiness(tenantID, schema, "")
	if err != nil {
		return nil, err
	}
	holds := holdsFromReadiness(rep)
	book, err := loadPolicyBook(tenantID, schema)
	if err != nil {
		return nil, err
	}
	items, err := loadPlanItems(schema, nil)
	if err != nil {
		return nil, err
	}
	key := func(sku string) string {
		if it, ok := items[strings.TrimSpace(sku)]; ok {
			return firstNonEmpty(it.Code, it.ID)
		}
		return strings.TrimSpace(sku)
	}
	today, _ := time.ParseInLocation("2006-01-02", BusinessToday(), BusinessLocation())
	want := locs.canon(location)

	var out []StockHealthRow
	for _, l := range scope {
		if location != "" && l.ID != want {
			continue
		}
		refs := []string{l.ID}
		if l.Code != "" && l.Code != l.ID {
			refs = append(refs, l.Code)
		}
		type tgt struct {
			rate, target float64
			floor        int
			policy       string
			cost         float64
		}
		targets := map[string]tgt{}
		rows, err := db.DB.Query(fmt.Sprintf(`
			SELECT sku, rate::float8, target::float8, display_floor, policy_type, unit_cost::float8
			  FROM %s.planning_targets WHERE location_code = ANY($1)`, schema), pq.Array(refs))
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var sku string
			var t tgt
			if rows.Scan(&sku, &t.rate, &t.target, &t.floor, &t.policy, &t.cost) == nil {
				targets[key(sku)] = t
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(targets) == 0 {
			continue // not planned yet: nothing to grade against
		}
		stock := map[string]float64{}
		srows, err := db.DB.Query(fmt.Sprintf(`
			SELECT sku, COALESCE(available, 0)::float8 FROM %s.inventory_availability WHERE location_code = ANY($1)`, schema), pq.Array(refs))
		if err != nil {
			return nil, err
		}
		for srows.Next() {
			var sku string
			var q float64
			if srows.Scan(&sku, &q) == nil {
				stock[key(sku)] += q
			}
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return nil, err
		}
		ages, err := lastSaleAges(schema, refs, key)
		if err != nil {
			return nil, err
		}
		for sku, avail := range stock {
			if avail <= 0 {
				continue
			}
			t := targets[sku]
			it, ok := items[sku]
			if !ok {
				it = planItem{ID: sku, Code: sku}
			}
			p := book.resolve(it, l)
			_, why := holds.held(l.ID, sku)
			if why == "" {
				_, why = holds.held(l.ID, it.ID)
			}
			h := stockHealthGrade(healthIn{Available: avail, Rate: t.rate, Floor: float64(t.floor), Target: t.target,
				SlowDays: p.SlowDays, DeadDays: p.DeadDays, SaleAge: ages.of(sku, it, today),
				Lifecycle: it.Lifecycle, Policy: firstNonEmpty(t.policy, p.Type), Held: why, Warehouse: isWarehouseLoc(l)})
			if grade != "" && h.Grade != grade {
				continue
			}
			cost := t.cost
			if cost <= 0 {
				cost = it.Cost
			}
			out = append(out, StockHealthRow{LocationCode: locRef(l), LocationName: l.Name, Sku: sku, ItemName: it.Name,
				Category: it.Category, Vendor: it.Vendor, Grade: h.Grade, Reason: h.Reason, Available: avail,
				CoverDays: h.Cover, SaleAge: ages.of(sku, it, today), Excess: h.Excess,
				Value: math.Round(avail*cost*100) / 100, Policy: firstNonEmpty(t.policy, p.Type)})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LocationCode != out[j].LocationCode {
			return out[i].LocationCode < out[j].LocationCode
		}
		return out[i].Sku < out[j].Sku
	})
	return out, nil
}

// PieceAgeRow is one piece in stock.
type PieceAgeRow struct {
	SerialNo     string  `json:"serial_no"`
	Sku          string  `json:"sku"`
	ItemName     string  `json:"item_name"`
	LocationCode string  `json:"location_code"`
	ReceivedOn   string  `json:"received_on"`
	AgeDays      int     `json:"age_days"`
	Grade        string  `json:"grade"`
	Cost         float64 `json:"cost"`
}

// PieceAges grades every piece in stock by the days since it was received:
// over the slow days is Slow or excess, over the dead days Dead or end of
// life. An End of life item's pieces are all Dead or end of life.
func PieceAges(tenantID, location, grade string) ([]PieceAgeRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	locs, err := loadRequestLocations(schema)
	if err != nil {
		return nil, err
	}
	book, err := loadPolicyBook(tenantID, schema)
	if err != nil {
		return nil, err
	}
	items, err := loadPlanItems(schema, nil)
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf(`
		SELECT COALESCE(data->>'serial_no', ''), COALESCE(data->>'item', ''), COALESCE(data->>'location_code', ''),
		       public.erp_local_date(created_at)::text, (public.erp_today() - public.erp_local_date(created_at))::int,
		       COALESCE(NULLIF(data->>'receipt_cost_paise', '')::numeric, 0)::float8 / 100
		  FROM %s.documents
		 WHERE doctype = 'SerialNumber' AND deleted_at IS NULL AND COALESCE(data->>'status', status, '') = $1`, schema)
	args := []interface{}{SerialInStock}
	if location != "" {
		refs := []string{location}
		if l := locs.get(location); l != nil {
			refs = []string{l.ID}
			if l.Code != "" && l.Code != l.ID {
				refs = append(refs, l.Code)
			}
		}
		q += ` AND data->>'location_code' = ANY($2)`
		args = append(args, pq.Array(refs))
	}
	q += ` ORDER BY created_at, id LIMIT 20001`
	rows, err := db.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PieceAgeRow
	for rows.Next() {
		var r PieceAgeRow
		if err := rows.Scan(&r.SerialNo, &r.Sku, &r.LocationCode, &r.ReceivedOn, &r.AgeDays, &r.Cost); err != nil {
			return nil, err
		}
		it, ok := items[r.Sku]
		if !ok {
			it = planItem{ID: r.Sku, Code: r.Sku}
		}
		l := locs.get(r.LocationCode)
		if l == nil {
			l = &requestLocation{ID: r.LocationCode, Code: r.LocationCode}
		}
		p := book.resolve(it, l)
		r.Sku, r.ItemName, r.Grade = firstNonEmpty(it.Code, it.ID), it.Name, HealthGood
		switch {
		case strings.EqualFold(it.Lifecycle, "End of life") || strings.EqualFold(it.Lifecycle, "Exit") || p.Type == PolicyManualExit:
			r.Grade = HealthDead
		case p.DeadDays > 0 && r.AgeDays > p.DeadDays:
			r.Grade = HealthDead
		case p.SlowDays > 0 && r.AgeDays > p.SlowDays:
			r.Grade = HealthSlow
		}
		if grade != "" && r.Grade != grade {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// The reports, registered in the catalog.
func init() {
	pieceGrades := "," + strings.Join([]string{HealthGood, HealthSlow, HealthDead}, ",")
	grades := pieceGrades + "," + HealthBlocked
	RegisterReport(ReportDefinition{
		ID: "stock-health", Label: "Stock health and exit list", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "location_code", Label: "Location"},
			{Key: "sku", Label: "Item"},
			{Key: "item_name", Label: "Name"},
			{Key: "category", Label: "Category"},
			{Key: "grade", Label: "Grade"},
			{Key: "reason", Label: "Why"},
			{Key: "available", Label: "Available"},
			{Key: "cover_days", Label: "Days of cover (-1 = no demand)"},
			{Key: "days_since_sale", Label: "Days since sale"},
			{Key: "excess", Label: "Above target"},
			{Key: "value", Label: "Value"},
			{Key: "vendor", Label: "Vendor"},
			{Key: "policy", Label: "Policy"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "grade", Label: "Grade (optional)", Type: "select", Options: grades},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := StockHealth(tenantID, strings.TrimSpace(params["location"]), strings.TrimSpace(params["grade"]))
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
	RegisterReport(ReportDefinition{
		ID: "piece-age", Label: "Piece age", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "location_code", Label: "Location"},
			{Key: "serial_no", Label: "Serial"},
			{Key: "sku", Label: "Item"},
			{Key: "item_name", Label: "Name"},
			{Key: "received_on", Label: "Received"},
			{Key: "age_days", Label: "Age (days)"},
			{Key: "grade", Label: "Grade"},
			{Key: "cost", Label: "Cost"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "grade", Label: "Grade (optional)", Type: "select", Options: pieceGrades},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			rows, err := PieceAges(tenantID, strings.TrimSpace(params["location"]), strings.TrimSpace(params["grade"]))
			if err != nil {
				return nil, err
			}
			if len(rows) > maxReportRunRows {
				return nil, reportTooBig(maxReportRunRows)
			}
			return structsToRows(rows)
		},
	})
}
