package engines

import (
	"errors"
	"testing"
)

// metaReportRows indexes a report's rows by one of its columns.
func metaReportRows(t *testing.T, rows []map[string]interface{}, key string) map[string]map[string]interface{} {
	t.Helper()
	out := map[string]map[string]interface{}{}
	for _, r := range rows {
		out[crmString(r[key])] = r
	}
	return out
}

// Item 486.8: Meta campaigns to real sales. Spend and Meta's ROAS from the
// pulled results; leads and conversions from the lead forms; customers
// credited by their first touch (a merged one is not), and their bills and
// web orders from the first touch for the credit window only.
func TestMetaCampaignSalesReport(t *testing.T) {
	e := newCRMTestEnv(t)
	if !metaTablesReady(e.schema) || !firstTouchReady(e.schema) {
		t.Skip("the 486.4 / 486.11 migrations are not applied to this database")
	}
	e.set(CRMMetaCreditDaysKey, "30")
	e.exec(`INSERT INTO {s}.meta_ad_insights (ad_account_id, day, ad_id, campaign_id, campaign_name, currency, spend, purchases, purchase_value) VALUES
		('123456789', CURRENT_DATE - 3, 'A1', '120201', 'Diwali', 'INR', 600, 2, 1800), ('123456789', CURRENT_DATE - 2, 'A1', '120201', 'Diwali', 'INR', 400, 1, 1200),
		('123456789', CURRENT_DATE - 2, 'A2', '120202', 'Holi', 'INR', 500, 0, 0), ('123456789', CURRENT_DATE - 200, 'A1', '120201', 'Diwali', 'INR', 999, 0, 0)`)
	e.exec(`INSERT INTO {s}.crm_leads (id, name, source, status) VALUES ('LEAD-S1', 'Asha', 'Meta Ads', 'Converted'), ('LEAD-S2', 'Bina', 'Meta Ads', 'New')`)
	e.exec(`INSERT INTO {s}.crm_lead_ads (lead_id, meta_lead_id, campaign_id, campaign_name) VALUES ('LEAD-S1', '9100001', '120201', 'Diwali'), ('LEAD-S2', '9100002', '120201', 'Diwali')`)

	touch := func(customer, campaign, name string, daysAgo int) {
		e.exec(`INSERT INTO {s}.crm_first_touch (customer_id, source, campaign_id, campaign_name, touched_at) VALUES ($1, 'Meta Ads', $2, $3, LOCALTIMESTAMP - make_interval(days => $4))`,
			customer, campaign, name, daysAgo)
	}
	a, _ := e.customer("Asha", nil)
	touch(a, "120201", "Diwali", 45)
	e.bill(a, 2000, 20, 1) // 25 days after the touch: credited
	e.bill(a, 700, 5, 1)   // 40 days after: past the 30-day window
	b, _ := e.customer("Bina", nil)
	touch(b, "120201", "Diwali", 10)
	e.exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by, created_at) VALUES ('SO-MS1', 'SalesOrder', $1, 'Confirmed', 'test', LOCALTIMESTAMP - INTERVAL '5 days')`,
		crmJSON(map[string]interface{}{"customer_id": b, "total_amount": 1500}))
	e.exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by, created_at) VALUES ('SO-MS2', 'SalesOrder', $1, 'Cancelled', 'test', LOCALTIMESTAMP - INTERVAL '4 days')`,
		crmJSON(map[string]interface{}{"customer_id": b, "total_amount": 9000}))
	c, _ := e.customer("Chitra", nil)
	touch(c, "120202", "Holi", 3)
	e.bill(c, 300, 10, 1) // before the touch: not the campaign's
	m, _ := e.customer("Merged one", nil)
	touch(m, "120201", "Diwali", 8)
	e.bill(m, 5000, 2, 1)
	e.exec(`UPDATE {s}.documents SET status = 'Merged' WHERE id = $1`, m)

	rows, err := RunMetaCampaignSales(e.tenantID, map[string]string{"from_date": "", "to_date": ""})
	if err != nil {
		t.Fatal(err)
	}
	got := metaReportRows(t, rows, "campaign")
	d := got["Diwali"]
	if d == nil {
		t.Fatalf("no Diwali row: %+v", rows)
	}
	for k, want := range map[string]float64{"spend": 1000, "leads": 2, "converted": 1, "customers": 2, "buyers": 2, "bills": 1, "web_orders": 1, "sales": 3500,
		"cost_per_customer": 500, "roas": 3.5, "meta_roas": 3} {
		if crmNum(d[k]) != want {
			t.Errorf("Diwali %s = %v, want %v", k, d[k], want)
		}
	}
	h := got["Holi"]
	if h == nil || crmNum(h["spend"]) != 500 || crmNum(h["customers"]) != 1 || crmNum(h["buyers"]) != 0 || crmNum(h["sales"]) != 0 || h["cost_per_customer"] != nil {
		t.Errorf("Holi: %+v", h)
	}
	if rows, err := RunMetaCampaignSales(e.tenantID, map[string]string{"campaign": "holi"}); err != nil || len(rows) != 1 {
		t.Errorf("campaign name has holi: %d rows, %v", len(rows), err)
	}
	// 491.2: refused as the report runner refuses input - GLOBAL-0002 on From.
	var ve *ValidationError
	if _, err := RunMetaCampaignSales(e.tenantID, map[string]string{"from_date": "2026-12-09", "to_date": "2026-12-01"}); !errors.As(err, &ve) || ve.Code != "GLOBAL-0002" || ve.SubFor != "From" {
		t.Errorf("From after To: want GLOBAL-0002 on From, got %v", err)
	}
	if _, err := RunCRMLeadFunnel(e.tenantID, map[string]string{"to_date": "12/01/2026"}); !errors.As(err, &ve) || ve.Code != "GLOBAL-0002" || ve.SubFor != "To" {
		t.Errorf("a To that is not a date: want GLOBAL-0002 on To, got %v", err)
	}
	// The report is registered with its number, under CRM.
	if def, ok := GetReportDefinition("meta-campaign-sales"); !ok || def.Category != "CRM" || reportNumbers["meta-campaign-sales"] != "R6082" {
		t.Errorf("registered as R6082: %+v %v %q", def, ok, reportNumbers["meta-campaign-sales"])
	}
}
