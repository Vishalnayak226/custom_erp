package engines

import (
	"fmt"
	"testing"
	"time"

	"wholeops_erp/db"
)

// Item 486.11: each customer keeps where they first came from - written once,
// when the customer is made, by a lead's conversion (a Meta lead form names its
// campaign), the first web-shop order (a Facebook ad's tags name the Meta
// campaign the pulled results know) or + New Customer at the till (the store).
// A conversion that finds the customer already there writes none; a merge
// keeps the earlier one; the customer page shows it and segments filter on it.
func TestCRMFirstTouchKeptOnce(t *testing.T) {
	e := newCRMTestEnv(t)
	if !firstTouchReady(e.schema) || !metaTablesReady(e.schema) {
		t.Skip("the 486.4 / 486.11 migrations are not applied to this database")
	}
	ft := func(id string) *CRMFirstTouch { return GetCRMFirstTouch(e.schema, id) }
	phone := func(n int) string {
		return fmt.Sprintf("97%08d", (time.Now().UnixNano()/1000+int64(n*104729))%100000000)
	}

	// A lead from an exhibition makes the customer: Lead · Exhibition.
	l, err := SaveCRMLead(e.tenantID, "", CRMLead{Name: "Ramesh", Phone: phone(1), Source: "Exhibition"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := ConvertCRMLead(e.tenantID, l.ID, "", 0, "", "test")
	if err != nil || conv.CustomerID == "" {
		t.Fatalf("convert: %+v %v", conv, err)
	}
	if got := ft(conv.CustomerID); got == nil || got.Source != FirstTouchLead || got.Detail != "Exhibition" || got.RefID != l.ID {
		t.Errorf("a lead's customer: %+v", got)
	}

	// A Meta lead form makes the customer: Meta Ads, its campaign.
	m, err := SaveCRMLead(e.tenantID, "", CRMLead{Name: "Meena", Phone: phone(2), Source: CRMLeadSourceMeta}, "test")
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO {s}.crm_lead_ads (lead_id, meta_lead_id, campaign_id, campaign_name, form_name, meta_created_at)
		VALUES ($1, '7700001', '120200001', 'Diwali', 'Diwali form', LOCALTIMESTAMP - INTERVAL '3 days')`, m.ID)
	mconv, err := ConvertCRMLead(e.tenantID, m.ID, "", 0, "", "test")
	if err != nil {
		t.Fatal(err)
	}
	metaCust := mconv.CustomerID
	got := ft(metaCust)
	if got == nil || got.Source != FirstTouchMeta || got.CampaignID != "120200001" || got.CampaignName != "Diwali" || time.Since(got.At) < 48*time.Hour {
		t.Errorf("a Meta lead's customer: %+v (want Meta Ads, campaign Diwali, at the lead's own time)", got)
	}

	// A lead whose phone is already a customer's makes no new customer, so no first touch.
	old, oldPhone := e.customer("Asha Rao", nil)
	o, err := SaveCRMLead(e.tenantID, "", CRMLead{Name: "Asha", Phone: oldPhone, Source: "Referral"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if c, err := ConvertCRMLead(e.tenantID, o.ID, "", 0, "", "test"); err != nil || c.CustomerID != old {
		t.Fatalf("a known phone converts to the known customer: %+v %v", c, err)
	}
	if got := ft(old); got != nil {
		t.Errorf("a customer made before 486.11 keeps none: %+v", got)
	}

	// The first web-shop order makes the customer; its Facebook tags name a known campaign.
	e.exec(`INSERT INTO {s}.meta_ad_insights (ad_account_id, day, ad_id, campaign_id, campaign_name, spend) VALUES ('123456789', CURRENT_DATE, 'A9', '120200009', 'Winter sale', 10)`)
	web := shopifyCustomer(e.tenantID, "", ShopifyOrder{Number: "#1001", Phone: "+91" + phone(3), FirstName: "Ravi",
		Visit: ShopifyVisit{SourceName: "web", UTMSource: "facebook", UTMMedium: "paid", UTMCampaign: "winter SALE", FBClid: "abc"}})
	if web == "" {
		t.Fatal("the shop order made no customer")
	}
	if got := ft(web); got == nil || got.Source != FirstTouchWeb || got.CampaignID != "120200009" || got.Detail != "facebook / paid" || got.RefID != "#1001" {
		t.Errorf("a web-shop customer: %+v", got)
	}
	plain := shopifyCustomer(e.tenantID, "", ShopifyOrder{Number: "#1002", Phone: "+91" + phone(4), Visit: ShopifyVisit{UTMSource: "google", UTMCampaign: "Winter sale"}})
	if got := ft(plain); got == nil || got.Source != FirstTouchWeb || got.CampaignID != "" {
		t.Errorf("a Google visit names no Meta campaign: %+v", got)
	}

	// + New Customer at the till: Store, with the till's store; the marker is never kept on the record.
	store := "LOC-FT" + fmt.Sprint(e.seq)
	e.exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by) VALUES ($1, 'Location', '{"name":"MG Road"}', 'Active', 'test')`, store)
	payload := map[string]interface{}{"name": "Till buyer", "phone": phone(5), "_made_at": "till", "_made_at_store": store}
	save, err := PrepareCRMCustomerSave(e.tenantID, "Customer", "Admin", true, map[string]interface{}{}, payload, "cashier", "form")
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := payload["_made_at"]; kept {
		t.Errorf("the till marker stays out of the record: %v", payload)
	}
	e.exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by) VALUES ('CUS-TILL1', 'Customer', $1, 'Active', 'test')`, crmJSON(payload))
	save.Commit("CUS-TILL1", true)
	if got := ft("CUS-TILL1"); got == nil || got.Source != FirstTouchStore || got.Store != store || got.Detail != "MG Road" {
		t.Errorf("a till customer: %+v", got)
	}
	// The record screen's save is not the till: no first touch.
	formPayload := map[string]interface{}{"name": "Form buyer", "phone": phone(6)}
	fsave, err := PrepareCRMCustomerSave(e.tenantID, "Customer", "Admin", true, map[string]interface{}{}, formPayload, "admin", "form")
	if err != nil {
		t.Fatal(err)
	}
	e.exec(`INSERT INTO {s}.documents (id, doctype, data, status, created_by) VALUES ('CUS-FORM1', 'Customer', $1, 'Active', 'test')`, crmJSON(formPayload))
	fsave.Commit("CUS-FORM1", true)
	if got := ft("CUS-FORM1"); got != nil {
		t.Errorf("a record-screen customer keeps none: %+v", got)
	}

	// Kept once: a later touch does not replace it.
	recordStoreFirstTouch(e.schema, metaCust, store)
	if got := ft(metaCust); got == nil || got.Source != FirstTouchMeta {
		t.Errorf("the first touch is written once: %+v", got)
	}

	// A merge keeps the earlier one: the till customer (today) takes the Meta customer's (3 days ago).
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := crmMergeRowsTx(tx, e.schema, "CUS-TILL1", metaCust); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	e.exec(`UPDATE {s}.documents SET status = 'Merged' WHERE id = $1`, metaCust) // as MergeCustomers does
	if got := ft("CUS-TILL1"); got == nil || got.Source != FirstTouchMeta || got.CampaignID != "120200001" {
		t.Errorf("the kept customer has the earlier first touch: %+v", got)
	}

	// The customer page shows it; segments filter on it.
	page, err := GetCRMCustomerPage(e.tenantID, "Admin", web)
	if err != nil || page.FirstTouch == nil || page.FirstTouch.Source != FirstTouchWeb {
		t.Errorf("the customer page: %+v %v", page, err)
	}
	count := func(rules ...CRMSegmentRule) int {
		t.Helper()
		c, err := CountCRMSegment(e.tenantID, "Admin", CRMSegmentGroup{Op: "and", Rules: rules}, "")
		if err != nil {
			t.Fatalf("segment %+v: %v", rules, err)
		}
		return c.Matched
	}
	if n := count(CRMSegmentRule{Field: "first_touch", Value: "Web shop"}); n != 2 {
		t.Errorf("first came from Web shop: %d, want 2", n)
	}
	if n := count(CRMSegmentRule{Field: "first_touch_campaign", Value: "winter sale"}); n != 1 {
		t.Errorf("first came from the Winter sale campaign: %d, want 1", n)
	}
	if n := count(CRMSegmentRule{Field: "first_touch_campaign", Value: "120200001"}); n != 1 {
		t.Errorf("by campaign id (the till customer after the merge): %d, want 1", n)
	}
	if n, all := count(CRMSegmentRule{Field: "first_touch", Value: "None"}), count(); n < 2 || n >= all {
		t.Errorf("first came from None: %d of %d", n, all)
	}
	if _, err := CountCRMSegment(e.tenantID, "Admin", CRMSegmentGroup{Op: "and", Rules: []CRMSegmentRule{{Field: "first_touch"}}}, ""); err == nil {
		t.Errorf("a first-touch rule with no value is refused")
	}
}
