package engines

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"

	"wholeops_erp/db"
)

// Item 496.11 (ask 496, smarter ERP phase 5): the owner's morning question,
// "was yesterday normal?". Each store's paid till sales on a day against the
// same weekday of the four weeks before it. The usual is the average of those
// weekdays that had any sales (a store open two weeks is compared with those
// two). A day more than storeDayFarOff away from its usual is flagged, and so
// is a store with a usual and no sales at all. The Owner's day dashboard
// (dashboard_custom.go) shows it with the Today counts and emails it.

const storeDayFarOff = 0.30 // 30% above or below the usual

func init() {
	RegisterReport(ReportDefinition{ID: "store-sales-vs-usual", Label: "Store sales vs the usual weekday", Category: "Sales",
		Params: []ReportParam{{Key: "date", Label: "Day (blank: yesterday)", Type: "date"}, {Key: "location", Label: "Store", Type: "text"}},
		Columns: []ReportColumn{{Key: "store", Label: "Store"}, {Key: "day", Label: "Day"}, {Key: "sales", Label: "Sales", Total: true},
			{Key: "bills", Label: "Bills", Total: true}, {Key: "avg_bill", Label: "Average bill"}, {Key: "usual", Label: "Usual for the weekday", Total: true},
			{Key: "change_pct", Label: "Change %"}, {Key: "check", Label: "Check"}},
		StoreKey: "store",
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			return StoreSalesVsUsual(tenantID, params["date"], params["location"])
		}})
}

// StoreSalesVsUsual compares each store's sales on day (YYYY-MM-DD; blank is
// yesterday, the business day) with the same weekday of the four weeks before.
func StoreSalesVsUsual(tenantID, day, store string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	day = strings.TrimSpace(day)
	if day == "" {
		t, _ := time.Parse("2006-01-02", BusinessToday())
		day = t.AddDate(0, 0, -1).Format("2006-01-02")
	}
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return nil, &ValidationError{Code: "GLOBAL-0002", Message: "the day is written YYYY-MM-DD"}
	}
	days := make([]string, 5) // the day, then the same weekday 1-4 weeks back
	for i := range days {
		days[i] = d.AddDate(0, 0, -7*i).Format("2006-01-02")
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(d.data->>'location', ''), public.erp_local_date(d.created_at)::text,
		       SUM(CASE WHEN d.data->>'total_sale_price' ~ '^-?[0-9]+(\.[0-9]+)?$' THEN (d.data->>'total_sale_price')::numeric ELSE 0 END)::float8,
		       COUNT(*)
		  FROM %s.documents d
		 WHERE %s AND public.erp_local_date(d.created_at) = ANY($1::date[]) AND ($2 = '' OR d.data->>'location' = $2)
		 GROUP BY 1, 2`, schema, posPaidBill), pq.Array(days), strings.TrimSpace(store))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type dayFig struct {
		sales float64
		bills int
	}
	byStore := map[string]map[string]dayFig{}
	for rows.Next() {
		var st, on string
		var f dayFig
		if err := rows.Scan(&st, &on, &f.sales, &f.bills); err != nil {
			return nil, err
		}
		if byStore[st] == nil {
			byStore[st] = map[string]dayFig{}
		}
		byStore[st][on] = f
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	stores := make([]string, 0, len(byStore))
	for st := range byStore {
		stores = append(stores, st)
	}
	sort.Strings(stores)
	out := []map[string]interface{}{}
	for _, st := range stores {
		figs := byStore[st]
		today := figs[day]
		var sum float64
		weeks := 0
		for _, past := range days[1:] {
			if f, ok := figs[past]; ok && f.sales != 0 {
				sum += f.sales
				weeks++
			}
		}
		label := st
		if label == "" {
			label = "No store" // a bill saved without its store
		}
		row := map[string]interface{}{"store": label, "day": day, "sales": round2(today.sales), "bills": today.bills,
			"avg_bill": 0.0, "usual": 0.0, "change_pct": "", "check": "No earlier weeks"}
		if today.bills > 0 {
			row["avg_bill"] = round2(today.sales / float64(today.bills))
		}
		if weeks > 0 {
			usual := sum / float64(weeks)
			row["usual"] = round2(usual)
			change := (today.sales - usual) / usual
			row["change_pct"] = fmt.Sprintf("%+.0f%%", math.Round(change*100))
			row["check"] = ""
			switch {
			case today.bills == 0:
				row["check"] = "No sales"
			case change <= -storeDayFarOff:
				row["check"] = "Far below usual"
			case change >= storeDayFarOff:
				row["check"] = "Far above usual"
			}
		}
		out = append(out, row)
	}
	// Flagged stores first, then by store.
	flagged := func(r map[string]interface{}) bool {
		c := r["check"]
		return c == "No sales" || c == "Far below usual" || c == "Far above usual"
	}
	sort.SliceStable(out, func(i, j int) bool { return flagged(out[i]) && !flagged(out[j]) })
	return out, nil
}
