package engines

// Item 323.17 (ask 331, D11): lost sales and substitutions at the till. When a
// customer asks for an item the store cannot sell, the cashier records "Asked,
// not in stock": the item, the store, how many and when. If the customer takes
// the item's substitute instead, the same record names it. Each store switches
// this on (Location: Asked, Not in Stock = Yes); it is off by default. The
// planning run reads the records as lost demand (planning_demand.go).

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const lostSaleMaxQty = 1000

// LostSaleOffer tells the till whether the store records lost sales and, for
// one item, which substitute to offer.
type LostSaleOffer struct {
	Capture        bool   `json:"capture"`
	Substitute     string `json:"substitute,omitempty"`
	SubstituteName string `json:"substitute_name,omitempty"`
}

// LostSaleInput is one "Asked, not in stock" from the till.
type LostSaleInput struct {
	Sku        string  `json:"sku"`
	Location   string  `json:"location"`
	Qty        float64 `json:"qty"`
	Substitute string  `json:"substitute"`
}

// LostSale is a recorded one.
type LostSale struct {
	ID         int64   `json:"id"`
	Sku        string  `json:"sku"`
	Location   string  `json:"location"`
	Qty        float64 `json:"qty"`
	Substitute string  `json:"substitute,omitempty"`
	RecordedBy string  `json:"recorded_by"`
	At         string  `json:"at"`
}

// lostSaleStore is the store's code and whether it records lost sales.
func lostSaleStore(schema, ref string) (code string, capture, found bool, err error) {
	var flag string
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(NULLIF(data->>'code', ''), id), COALESCE(data->>'lost_sales_capture', '')
		  FROM %s.documents
		 WHERE doctype = 'Location' AND deleted_at IS NULL AND (id = $1 OR data->>'code' = $1)
		 ORDER BY (data->>'code' = $1) DESC LIMIT 1`, schema), ref).Scan(&code, &flag)
	if err == sql.ErrNoRows {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	return code, strings.EqualFold(strings.TrimSpace(flag), "Yes"), true, nil
}

// lostSaleItem is an item's code, name and substitute.
func lostSaleItem(schema, ref string) (code, name, substitute string, found bool, err error) {
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(NULLIF(data->>'code', ''), id), COALESCE(NULLIF(data->>'name', ''), data->>'item_name', ''),
		       COALESCE(data->>'substitute_item', '')
		  FROM %s.documents
		 WHERE doctype = 'Item' AND deleted_at IS NULL AND (id = $1 OR data->>'code' = $1)
		 ORDER BY (data->>'code' = $1) DESC LIMIT 1`, schema), ref).Scan(&code, &name, &substitute)
	if err == sql.ErrNoRows {
		return "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", false, err
	}
	return code, name, strings.TrimSpace(substitute), true, nil
}

// LostSaleOfferFor answers the till: an unknown store simply does not record.
func LostSaleOfferFor(tenantID, sku, location string) (LostSaleOffer, error) {
	var out LostSaleOffer
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return out, err
	}
	location, sku = strings.TrimSpace(location), strings.TrimSpace(sku)
	if location == "" {
		return out, nil
	}
	_, capture, _, err := lostSaleStore(schema, location)
	if err != nil || !capture {
		return out, err
	}
	out.Capture = true
	if sku == "" {
		return out, nil
	}
	_, _, sub, found, err := lostSaleItem(schema, sku)
	if err != nil || !found || sub == "" {
		return out, err
	}
	code, name, _, found, err := lostSaleItem(schema, sub)
	if err != nil || !found {
		return out, err // a substitute that no longer exists is not offered
	}
	out.Substitute, out.SubstituteName = code, firstNonEmpty(name, code)
	return out, nil
}

// RecordLostSale keeps one "Asked, not in stock".
func RecordLostSale(tenantID, user string, in LostSaleInput) (*LostSale, error) {
	in.Sku, in.Location, in.Substitute = strings.TrimSpace(in.Sku), strings.TrimSpace(in.Location), strings.TrimSpace(in.Substitute)
	if in.Sku == "" || in.Location == "" {
		return nil, planRunErr("choose the item and the store")
	}
	if in.Qty == 0 {
		in.Qty = 1
	}
	if in.Qty < 0 || in.Qty > lostSaleMaxQty {
		return nil, planRunErr(fmt.Sprintf("a quantity above 0 and up to %d", lostSaleMaxQty))
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	store, capture, found, err := lostSaleStore(schema, in.Location)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, planRunErr("no such store")
	}
	if !capture {
		return nil, planRunErr("this store does not record Asked, not in stock (Location: Asked, Not in Stock)")
	}
	sku, _, _, found, err := lostSaleItem(schema, in.Sku)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, planRunErr("no such item")
	}
	sub := ""
	if in.Substitute != "" {
		var ok bool
		if sub, _, _, ok, err = lostSaleItem(schema, in.Substitute); err != nil {
			return nil, err
		}
		if !ok {
			return nil, planRunErr("no such substitute item")
		}
		if strings.EqualFold(sub, sku) {
			return nil, planRunErr("an item cannot be its own substitute")
		}
	}
	out := &LostSale{Sku: sku, Location: store, Qty: in.Qty, Substitute: sub, RecordedBy: user}
	var at time.Time
	if err := db.DB.QueryRow(fmt.Sprintf(`
		INSERT INTO %s.pos_lost_sales (sku, location_code, qty, substitute_sku, recorded_by)
		VALUES ($1, $2, $3, $4, $5) RETURNING id, created_at`, schema),
		sku, store, in.Qty, sub, user).Scan(&out.ID, &at); err != nil {
		return nil, err
	}
	out.At = at.UTC().Format(time.RFC3339)
	return out, nil
}

// LostSalesRow is one item at one store over the report's days.
type LostSalesRow struct {
	Location    string  `json:"location"`
	Sku         string  `json:"sku"`
	Asked       float64 `json:"asked"`
	Times       int     `json:"times"`
	Substituted float64 `json:"substituted"`
	Substitutes string  `json:"substitutes"`
	Last        string  `json:"last_asked"`
}

// LostSales sums what the tills recorded over the last `days` days (30 when 0).
func LostSales(tenantID, location string, days int) ([]LostSalesRow, error) {
	if days <= 0 {
		days = 30
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	refs := []string{}
	if location = strings.TrimSpace(location); location != "" {
		refs = append(refs, location)
		if code, _, ok, err := lostSaleStore(schema, location); err != nil {
			return nil, err
		} else if ok {
			refs = append(refs, code)
		}
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT location_code, sku, SUM(qty)::float8, COUNT(*)::int,
		       COALESCE(SUM(qty) FILTER (WHERE substitute_sku <> ''), 0)::float8,
		       COALESCE(string_agg(DISTINCT NULLIF(substitute_sku, ''), ', '), ''),
		       to_char(MAX(created_at) AT TIME ZONE public.erp_business_tz(), 'YYYY-MM-DD HH24:MI')
		  FROM %s.pos_lost_sales
		 WHERE created_at >= NOW() - $1::int * INTERVAL '1 day'
		   AND (cardinality($2::text[]) = 0 OR location_code = ANY($2))
		 GROUP BY location_code, sku
		 ORDER BY SUM(qty) DESC, location_code, sku`, schema), days, pq.Array(refs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LostSalesRow{}
	for rows.Next() {
		var r LostSalesRow
		if err := rows.Scan(&r.Location, &r.Sku, &r.Asked, &r.Times, &r.Substituted, &r.Substitutes, &r.Last); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "lost-sales", Label: "Lost sales at the till", Category: "Inventory",
		Columns: []ReportColumn{
			{Key: "location", Label: "Location"},
			{Key: "sku", Label: "Item"},
			{Key: "asked", Label: "Asked"},
			{Key: "times", Label: "Times"},
			{Key: "substituted", Label: "Took the substitute"},
			{Key: "substitutes", Label: "Substitutes"},
			{Key: "last_asked", Label: "Last asked"},
		},
		Params: []ReportParam{
			{Key: "location", Label: "Location (optional)", Type: "text"},
			{Key: "days", Label: "Days (optional, 30)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			days := 0
			fmt.Sscanf(strings.TrimSpace(params["days"]), "%d", &days)
			rows, err := LostSales(tenantID, params["location"], days)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
