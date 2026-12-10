package engines

import (
	"fmt"
	"math"
	"strings"
)

// Item 486.6 (ask 486): the lead-to-customer funnel, by lead source or by Meta
// campaign. Each step holds the leads of the chosen days (made in them) that
// reached it, so every step is part of the one before:
//
//	Leads        made in the days chosen
//	Contacted    a message reached them, a task on them was done, the lead
//	             moved past New - or they became a customer
//	Customers    the lead was converted, or they bought after it
//	First bill   a paid bill or a web order after the lead
//	Repeat bill  a second one
//
// with each step's % of the one before and the average days between steps.
// By campaign shows Meta lead-form leads only, with each campaign's spend in
// the days chosen; by source shows Meta's spend on the "Meta Ads" row.

func init() {
	RegisterReport(ReportDefinition{ID: "crm-lead-funnel", Label: "Lead to Customer Funnel", Category: "CRM", ModuleKey: "crm_loyalty", StoreKey: "-",
		Description: "The leads made in the days chosen, by source or by Meta campaign, through each step: contacted (a message reached them, a task " +
			"on them was done or the lead moved past New), customer (converted, or bought), first bill and repeat bill (bills and web orders after the lead). " +
			"Each step's % is of the step before; days are averages between steps. Spend is Meta's, in the ad account's currency.",
		Params: []ReportParam{{Key: "from_date", Label: "From", Type: "date"}, {Key: "to_date", Label: "To", Type: "date"},
			{Key: "by", Label: "Show by", Type: "select", Options: "Source,Meta campaign"}},
		Columns: []ReportColumn{{Key: "group", Label: "Source or campaign"}, {Key: "spend", Label: "Spend", Sensitive: true, Total: true},
			{Key: "leads", Label: "Leads", Total: true},
			{Key: "contacted", Label: "Contacted", Total: true}, {Key: "contacted_pct", Label: "Contacted %"},
			{Key: "customers", Label: "Customers", Total: true}, {Key: "customers_pct", Label: "Customers %"},
			{Key: "first_bill", Label: "First bill", Total: true}, {Key: "first_bill_pct", Label: "First bill %"},
			{Key: "repeat_bill", Label: "Repeat bill", Total: true}, {Key: "repeat_bill_pct", Label: "Repeat bill %"},
			{Key: "days_to_contact", Label: "Days to contact"}, {Key: "days_to_customer", Label: "Days to customer"},
			{Key: "days_to_first_bill", Label: "Days to first bill"}, {Key: "days_to_repeat", Label: "Days to repeat"}},
		Run: RunCRMLeadFunnel,
	})
}

// RunCRMLeadFunnel is the Lead to Customer Funnel report's query.
func RunCRMLeadFunnel(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return nil, err
	}
	from, to, err := crmReportDays(schema, params, 90)
	if err != nil {
		return nil, err
	}
	byCampaign := strings.EqualFold(strings.TrimSpace(params["by"]), "Meta campaign")
	if !byCampaign && strings.TrimSpace(params["by"]) != "" && !strings.EqualFold(strings.TrimSpace(params["by"]), "Source") {
		return nil, crmErr(CRMCodeMeta, "show by Source or Meta campaign")
	}
	meta := metaTablesReady(schema)
	if byCampaign && !meta {
		return []map[string]interface{}{}, nil
	}
	group, join, spend := "COALESCE(NULLIF(l.source, ''), 'Other')", "", "NULL::numeric"
	if meta {
		join = fmt.Sprintf(" LEFT JOIN %s.crm_lead_ads a ON a.lead_id = l.id", schema)
	}
	where := ""
	if byCampaign {
		group = "COALESCE(NULLIF(a.campaign_name, ''), a.campaign_id)"
		where = " AND a.campaign_id <> ''"
		spend = fmt.Sprintf(`(SELECT SUM(spend) FROM %s.meta_ad_insights m WHERE m.campaign_id = step.campaign_id AND m.day BETWEEN $1::date AND $2::date)`, schema)
	} else if meta {
		spend = fmt.Sprintf(`CASE WHEN grp = $3 THEN (SELECT SUM(spend) FROM %s.meta_ad_insights m WHERE m.day BETWEEN $1::date AND $2::date) END`, schema)
	}
	zone := crmZoneName(schema)
	args := []interface{}{from, to}
	if !byCampaign && meta {
		args = append(args, CRMLeadSourceMeta)
	}
	rows, err := crmQueryRows(fmt.Sprintf(`WITH lead AS (
			SELECT l.id, l.status, l.created_at, l.converted_at, l.updated_at, COALESCE(l.customer_id, '') AS customer_id, %[3]s AS grp%[7]s
			FROM %[1]s.crm_leads l%[4]s WHERE %[2]s BETWEEN $1::date AND $2::date%[5]s),
		buys AS (
			SELECT ld.id, b.at, row_number() OVER (PARTITION BY ld.id ORDER BY b.at) AS n
			FROM lead ld JOIN (
				SELECT data->>'customer_id' AS cid, created_at AS at FROM %[1]s.documents WHERE doctype = 'POSCart' AND status = 'Paid' AND deleted_at IS NULL
				UNION ALL
				SELECT data->>'customer_id', created_at FROM %[1]s.documents WHERE doctype = 'SalesOrder' AND deleted_at IS NULL AND COALESCE(status, '') NOT IN ('Cancelled', 'Draft')
			) b ON ld.customer_id <> '' AND b.cid = ld.customer_id AND b.at >= ld.created_at),
		step AS (
			SELECT ld.*, b1.at AS first_at, b2.at AS second_at,
				LEAST(
					(SELECT MIN(sd.sent_at) FROM %[1]s.crm_sends sd WHERE ld.customer_id <> '' AND sd.customer_id = ld.customer_id AND sd.sent_at >= ld.created_at
					  AND sd.status IN ('Sending', 'Accepted', 'Delivered', 'Read', 'Simulated', 'Unknown')),
					(SELECT MIN(t.done_at) FROM %[1]s.crm_tasks t WHERE t.status = 'Done' AND t.done_at >= ld.created_at
					  AND (t.lead_id = ld.id OR (ld.customer_id <> '' AND t.customer_id = ld.customer_id))),
					CASE WHEN ld.status IN ('Contacted', 'Qualified') THEN ld.updated_at END,
					ld.converted_at, b1.at) AS contact_at,
				LEAST(ld.converted_at, b1.at) AS customer_at
			FROM lead ld LEFT JOIN buys b1 ON b1.id = ld.id AND b1.n = 1 LEFT JOIN buys b2 ON b2.id = ld.id AND b2.n = 2)
		SELECT grp AS "group", %[6]s AS spend, COUNT(*) AS leads,
			COUNT(*) FILTER (WHERE contact_at IS NOT NULL OR status = 'Converted') AS contacted,
			COUNT(*) FILTER (WHERE customer_at IS NOT NULL OR status = 'Converted') AS customers,
			COUNT(*) FILTER (WHERE first_at IS NOT NULL) AS first_bill, COUNT(*) FILTER (WHERE second_at IS NOT NULL) AS repeat_bill,
			AVG(EXTRACT(EPOCH FROM contact_at - created_at)) / 86400 AS days_to_contact,
			AVG(EXTRACT(EPOCH FROM customer_at - COALESCE(contact_at, created_at))) / 86400 AS days_to_customer,
			AVG(EXTRACT(EPOCH FROM first_at - customer_at)) / 86400 AS days_to_first_bill,
			AVG(EXTRACT(EPOCH FROM second_at - first_at)) / 86400 AS days_to_repeat
		FROM step GROUP BY grp%[8]s ORDER BY COUNT(*) DESC, grp LIMIT 5001`,
		schema, crmDocLocalSQL("l.created_at", zone)+"::date", group, join, where, spend, map[bool]string{true: ", a.campaign_id", false: ""}[byCampaign], map[bool]string{true: ", campaign_id", false: ""}[byCampaign]), args...)
	if err != nil {
		return nil, err
	}
	pct := func(a, b float64) interface{} {
		if b == 0 {
			return nil
		}
		return math.Round(a/b*1000) / 10
	}
	days := func(v interface{}) interface{} {
		if v == nil {
			return nil
		}
		return math.Round(crmNum(v)*10) / 10
	}
	for _, r := range rows {
		n := map[string]float64{}
		for _, k := range []string{"leads", "contacted", "customers", "first_bill", "repeat_bill"} {
			n[k] = crmNum(r[k])
			r[k] = int64(n[k])
		}
		if r["spend"] != nil {
			r["spend"] = round2(crmNum(r["spend"]))
		}
		r["contacted_pct"], r["customers_pct"] = pct(n["contacted"], n["leads"]), pct(n["customers"], n["contacted"])
		r["first_bill_pct"], r["repeat_bill_pct"] = pct(n["first_bill"], n["customers"]), pct(n["repeat_bill"], n["first_bill"])
		for _, k := range []string{"days_to_contact", "days_to_customer", "days_to_first_bill", "days_to_repeat"} {
			r[k] = days(r[k])
		}
	}
	return rows, nil
}

// CRMLeadFunnelTile is the CRM home's funnel tile (486.6): the leads of the
// last 90 days and how many became customers.
type CRMLeadFunnelTile struct {
	Leads     int    `json:"leads"`
	Customers int    `json:"customers"`
	From      string `json:"from"` // 491.3: the days counted, so the tile opens the report on them
	To        string `json:"to"`
}

func crmLeadFunnelTile(tenantID string) *CRMLeadFunnelTile {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return nil
	}
	from, to, err := crmReportDays(schema, nil, 90)
	if err != nil {
		return nil
	}
	rows, err := RunCRMLeadFunnel(tenantID, map[string]string{"from_date": from, "to_date": to})
	if err != nil {
		return nil
	}
	t := &CRMLeadFunnelTile{From: from, To: to}
	for _, r := range rows {
		t.Leads += int(crmNum(r["leads"]))
		t.Customers += int(crmNum(r["customers"]))
	}
	return t
}
