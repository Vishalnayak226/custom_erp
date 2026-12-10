package engines

import (
	"fmt"
	"strings"
	"time"
)

// Item 486.8 (ask 486): Meta campaigns to real sales. Per Meta campaign, the
// spend Meta reported (486.2) beside what the ERP itself saw: the leads its
// lead forms brought (486.4), how many were converted, the customers credited
// to it, how many of them bought, their bills and web orders, the ERP sales,
// the cost per buying customer, and ROAS on ERP sales beside Meta's own ROAS.
//
// A customer is credited to the Meta campaign of their first touch (486.11): a
// Meta lead form, or a first web-shop order whose Facebook / Instagram tags
// name the campaign. Their bills and web orders count from that first touch
// for crm.meta_credit_days (default 90). Spend, leads and credited customers
// are those of the chosen days; the sales of a customer credited on the last
// day may come later, within the window.

// CRMMetaCreditDaysKey is the credit window's setting.
const CRMMetaCreditDaysKey = "crm.meta_credit_days"

func init() {
	reg := func(d SettingDefinition) { d.Module = "CRM"; RegisterSetting(d) } // 496.19
	reg(SettingDefinition{Key: CRMMetaCreditDaysKey, Label: "Days a Meta campaign gets credit for a customer's sales", Type: SettingTypeInt, Default: "90",
		Min: settingBound(1), Max: settingBound(730),
		Description: "A customer who first came from a Meta campaign (a lead form, or a web-shop order tagged with it) is credited with their bills and web orders for this many days."})

	RegisterReport(ReportDefinition{ID: "meta-campaign-sales", Label: "Meta Campaigns to Sales", Category: "CRM", ModuleKey: "crm_loyalty", StoreKey: "-",
		Description: "Each Meta campaign's spend beside the ERP's own count: leads, leads converted, customers who first came from it, those who bought, " +
			"their bills and web orders and the sales. A customer's sales count from their first touch for the days set in CRM settings (default 90). " +
			"ROAS (ERP) is ERP sales / spend; ROAS (Meta) is Meta's own count. Spend is in the ad account's currency.",
		Params: []ReportParam{{Key: "from_date", Label: "From", Type: "date"}, {Key: "to_date", Label: "To", Type: "date"}, {Key: "campaign", Label: "Campaign name has"}},
		Columns: []ReportColumn{{Key: "campaign", Label: "Campaign"}, {Key: "currency", Label: "Currency"},
			{Key: "spend", Label: "Spend", Sensitive: true, Total: true}, {Key: "leads", Label: "Leads", Total: true},
			{Key: "converted", Label: "Leads converted", Total: true}, {Key: "customers", Label: "Customers credited", Total: true},
			{Key: "buyers", Label: "Customers who bought", Total: true}, {Key: "bills", Label: "Bills", Total: true},
			{Key: "web_orders", Label: "Web orders", Total: true}, {Key: "sales", Label: "ERP sales", Sensitive: true, Total: true},
			{Key: "cost_per_customer", Label: "Cost per buying customer", Sensitive: true},
			{Key: "roas", Label: "ROAS (ERP)"}, {Key: "meta_roas", Label: "ROAS (Meta)"}},
		Run: RunMetaCampaignSales,
	})
}

// crmReportInputErr refuses a report's own input the way the report runner
// does (341.3): GLOBAL-0002, 422, naming the field (491.2 - it was the Meta ad
// account's code, so a date mistake read "The Meta ad account cannot be used").
func crmReportInputErr(field, msg string) error {
	return &ValidationError{Code: "GLOBAL-0002", SubFor: field, Message: msg}
}

// crmReportDays reads a report's From / To (the client's days); blank To is
// today, blank From is days-1 before To.
func crmReportDays(schema string, params map[string]string, days int) (from, to string, err error) {
	loc := time.UTC
	if l, e := time.LoadLocation(crmZoneName(schema)); e == nil {
		loc = l
	}
	parse := func(key string) (time.Time, bool, error) {
		v := strings.TrimSpace(params[key])
		if v == "" {
			return time.Time{}, false, nil
		}
		t, e := time.Parse("2006-01-02", v)
		if e != nil {
			label := map[string]string{"from_date": "From", "to_date": "To"}[key]
			return time.Time{}, false, crmReportInputErr(label, label+" must be a date like 2026-11-29.")
		}
		return t, true, nil
	}
	t, ok, err := parse("to_date")
	if err != nil {
		return "", "", err
	}
	if !ok {
		n := time.Now().In(loc)
		t = time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	}
	f, ok, err := parse("from_date")
	if err != nil {
		return "", "", err
	}
	if !ok {
		f = t.AddDate(0, 0, -(days - 1))
	}
	if f.After(t) {
		return "", "", crmReportInputErr("From", "From must not be after To.")
	}
	return f.Format("2006-01-02"), t.Format("2006-01-02"), nil
}

// RunMetaCampaignSales is the Meta Campaigns to Sales report's query.
func RunMetaCampaignSales(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if !metaTablesReady(schema) || !firstTouchReady(schema) {
		return []map[string]interface{}{}, nil
	}
	from, to, err := crmReportDays(schema, params, 90)
	if err != nil {
		return nil, err
	}
	window := GetSettingIntForSchema(schema, CRMMetaCreditDaysKey)
	if window < 1 {
		window = 90
	}
	zone := crmZoneName(schema)
	day := func(col string) string { return crmDocLocalSQL(col, zone) + "::date" }
	args := []interface{}{from, to, window}
	filter := ""
	if v := strings.TrimSpace(params["campaign"]); v != "" {
		args = append(args, "%"+strings.ToLower(v)+"%")
		filter = fmt.Sprintf(" WHERE LOWER(COALESCE(s.campaign_name, l.campaign_name, c.campaign_name, ids.campaign_id)) LIKE $%d", len(args))
	}
	rows, err := crmQueryRows(fmt.Sprintf(`WITH spend AS (
			SELECT campaign_id, MAX(campaign_name) AS campaign_name, MAX(currency) AS currency, SUM(spend) AS spend, SUM(purchase_value) AS meta_value
			FROM %[1]s.meta_ad_insights WHERE campaign_id <> '' AND day BETWEEN $1::date AND $2::date GROUP BY campaign_id),
		lead AS (
			SELECT a.campaign_id, MAX(a.campaign_name) AS campaign_name, COUNT(*) AS leads, COUNT(*) FILTER (WHERE l.status = 'Converted') AS converted
			FROM %[1]s.crm_lead_ads a JOIN %[1]s.crm_leads l ON l.id = a.lead_id
			WHERE a.campaign_id <> '' AND %[2]s BETWEEN $1::date AND $2::date GROUP BY a.campaign_id),
		cust AS (
			SELECT ft.customer_id, ft.campaign_id, ft.campaign_name, ft.touched_at FROM %[1]s.crm_first_touch ft
			JOIN %[1]s.documents c ON c.id = ft.customer_id AND c.doctype = 'Customer' AND c.deleted_at IS NULL AND COALESCE(c.status, '') <> 'Merged'
			WHERE ft.campaign_id <> '' AND %[3]s BETWEEN $1::date AND $2::date),
		bills AS (
			SELECT cu.customer_id, COUNT(*) AS bills, COALESCE(SUM(%[4]s), 0) AS sales
			FROM cust cu JOIN %[1]s.documents b ON b.doctype = 'POSCart' AND b.status = 'Paid' AND b.deleted_at IS NULL AND b.data->>'customer_id' = cu.customer_id
			  AND b.created_at >= cu.touched_at AND b.created_at < cu.touched_at + make_interval(days => $3::int)
			GROUP BY cu.customer_id),
		orders AS (
			SELECT cu.customer_id, COUNT(*) AS orders, COALESCE(SUM(%[5]s), 0) AS sales
			FROM cust cu JOIN %[1]s.documents o ON o.doctype = 'SalesOrder' AND o.deleted_at IS NULL AND COALESCE(o.status, '') NOT IN ('Cancelled', 'Draft')
			  AND o.data->>'customer_id' = cu.customer_id AND o.created_at >= cu.touched_at AND o.created_at < cu.touched_at + make_interval(days => $3::int)
			GROUP BY cu.customer_id),
		credit AS (
			SELECT cu.campaign_id, MAX(cu.campaign_name) AS campaign_name, COUNT(*) AS customers,
				COUNT(*) FILTER (WHERE COALESCE(b.bills, 0) + COALESCE(o.orders, 0) > 0) AS buyers,
				COALESCE(SUM(b.bills), 0) AS bills, COALESCE(SUM(o.orders), 0) AS orders, COALESCE(SUM(b.sales), 0) + COALESCE(SUM(o.sales), 0) AS sales
			FROM cust cu LEFT JOIN bills b ON b.customer_id = cu.customer_id LEFT JOIN orders o ON o.customer_id = cu.customer_id
			GROUP BY cu.campaign_id),
		ids AS (SELECT campaign_id FROM spend UNION SELECT campaign_id FROM lead UNION SELECT campaign_id FROM credit)
		SELECT ids.campaign_id, COALESCE(NULLIF(s.campaign_name, ''), NULLIF(l.campaign_name, ''), NULLIF(c.campaign_name, ''), ids.campaign_id) AS campaign,
			COALESCE(s.currency, '') AS currency, COALESCE(s.spend, 0) AS spend, COALESCE(s.meta_value, 0) AS meta_value,
			COALESCE(l.leads, 0) AS leads, COALESCE(l.converted, 0) AS converted, COALESCE(c.customers, 0) AS customers, COALESCE(c.buyers, 0) AS buyers,
			COALESCE(c.bills, 0) AS bills, COALESCE(c.orders, 0) AS web_orders, COALESCE(c.sales, 0) AS sales
		FROM ids LEFT JOIN spend s ON s.campaign_id = ids.campaign_id LEFT JOIN lead l ON l.campaign_id = ids.campaign_id
			LEFT JOIN credit c ON c.campaign_id = ids.campaign_id%[6]s
		ORDER BY COALESCE(s.spend, 0) DESC, COALESCE(c.sales, 0) DESC LIMIT 5001`,
		schema, day("l.created_at"), day("ft.touched_at"), strings.ReplaceAll(posCartSpendSQL, "data->", "b.data->"),
		crmNumSQL("o.data->>'total_amount'"), filter), args...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		spend, sales, metaValue := crmNum(r["spend"]), crmNum(r["sales"]), crmNum(r["meta_value"])
		for _, k := range []string{"leads", "converted", "customers", "buyers", "bills", "web_orders"} {
			r[k] = int64(crmNum(r[k]))
		}
		r["spend"], r["sales"] = round2(spend), round2(sales)
		r["cost_per_customer"] = metaRatio(spend, crmNum(r["buyers"]), 1)
		r["roas"] = metaRatio(sales, spend, 1)
		r["meta_roas"] = metaRatio(metaValue, spend, 1)
		delete(r, "meta_value")
	}
	return rows, nil
}
