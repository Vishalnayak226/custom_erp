package engines

import "testing"

// Item 486.6: the lead-to-customer funnel. Each step is part of the one
// before; contacted counts a done task on the lead, a lead moved past New, a
// conversion or a bill; customers are converted leads or leads who bought;
// bills and web orders after the lead are its first and repeat bill. By
// source the Meta Ads row carries Meta's spend; by campaign, each campaign's.
func TestCRMLeadFunnelReport(t *testing.T) {
	e := newCRMTestEnv(t)
	if !metaTablesReady(e.schema) {
		t.Skip("the 486.4 migration is not applied to this database")
	}
	e.exec(`INSERT INTO {s}.meta_ad_insights (ad_account_id, day, ad_id, campaign_id, campaign_name, spend) VALUES
		('123456789', CURRENT_DATE - 1, 'A1', '120301', 'Diwali', 800), ('123456789', CURRENT_DATE - 1, 'A2', '120302', 'Holi', 200)`)
	x, _ := e.customer("Xavier", nil)
	y, _ := e.customer("Yamini", nil)
	e.exec(`INSERT INTO {s}.crm_leads (id, name, source, status, customer_id, created_at, updated_at, converted_at) VALUES
		('LEAD-F1', 'New walk-in', 'Walk-in', 'New', NULL, LOCALTIMESTAMP - INTERVAL '10 days', LOCALTIMESTAMP - INTERVAL '10 days', NULL),
		('LEAD-F2', 'Called walk-in', 'Walk-in', 'Contacted', NULL, LOCALTIMESTAMP - INTERVAL '10 days', LOCALTIMESTAMP - INTERVAL '8 days', NULL),
		('LEAD-F3', 'Xavier', 'Meta Ads', 'New', $1, LOCALTIMESTAMP - INTERVAL '9 days', LOCALTIMESTAMP - INTERVAL '9 days', NULL),
		('LEAD-F4', 'Yamini', 'Meta Ads', 'Converted', $2, LOCALTIMESTAMP - INTERVAL '6 days', LOCALTIMESTAMP - INTERVAL '4 days', LOCALTIMESTAMP - INTERVAL '4 days'),
		('LEAD-F5', 'Too old', 'Walk-in', 'New', NULL, LOCALTIMESTAMP - INTERVAL '200 days', LOCALTIMESTAMP - INTERVAL '200 days', NULL)`, x, y)
	e.exec(`INSERT INTO {s}.crm_lead_ads (lead_id, meta_lead_id, campaign_id, campaign_name) VALUES ('LEAD-F3', '9200003', '120301', 'Diwali'), ('LEAD-F4', '9200004', '120301', 'Diwali')`)
	// Xavier: a call done a day after the lead, then two bills; a bill before the lead does not count.
	e.exec(`INSERT INTO {s}.crm_tasks (id, kind, title, lead_id, status, done_at) VALUES ('TSK-F3', 'call', 'Call', 'LEAD-F3', 'Done', LOCALTIMESTAMP - INTERVAL '8 days')`)
	e.bill(x, 100, 30, 1)
	e.bill(x, 1000, 7, 1)
	e.bill(x, 500, 2, 1)

	rows, err := RunCRMLeadFunnel(e.tenantID, map[string]string{"by": "Source"})
	if err != nil {
		t.Fatal(err)
	}
	got := metaReportRows(t, rows, "group")
	w, m := got["Walk-in"], got[CRMLeadSourceMeta]
	if w == nil || m == nil {
		t.Fatalf("rows: %+v", rows)
	}
	for k, want := range map[string]float64{"leads": 2, "contacted": 1, "customers": 0, "first_bill": 0, "contacted_pct": 50} {
		if crmNum(w[k]) != want {
			t.Errorf("Walk-in %s = %v, want %v", k, w[k], want)
		}
	}
	if w["spend"] != nil {
		t.Errorf("Walk-in has no spend: %v", w["spend"])
	}
	for k, want := range map[string]float64{"spend": 1000, "leads": 2, "contacted": 2, "customers": 2, "first_bill": 1, "repeat_bill": 1,
		"contacted_pct": 100, "customers_pct": 100, "first_bill_pct": 50, "repeat_bill_pct": 100, "days_to_contact": 1.5, "days_to_repeat": 5} {
		if crmNum(m[k]) != want {
			t.Errorf("Meta Ads %s = %v, want %v", k, m[k], want)
		}
	}

	rows, err = RunCRMLeadFunnel(e.tenantID, map[string]string{"by": "Meta campaign"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || crmString(rows[0]["group"]) != "Diwali" || crmNum(rows[0]["spend"]) != 800 || crmNum(rows[0]["leads"]) != 2 {
		t.Errorf("by Meta campaign: %+v", rows)
	}
	if _, err := RunCRMLeadFunnel(e.tenantID, map[string]string{"by": "Store"}); err == nil {
		t.Errorf("an unknown Show by is refused")
	}
	if tile := crmLeadFunnelTile(e.tenantID); tile == nil || tile.Leads != 4 || tile.Customers != 2 {
		t.Errorf("the CRM home tile: %+v", tile)
	}
	if reportNumbers["crm-lead-funnel"] != "R6081" {
		t.Errorf("numbered R6081: %q", reportNumbers["crm-lead-funnel"])
	}
}
