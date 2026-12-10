package engines

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"wholeops_erp/db"
)

// Item 486.11 (ask 486): each customer keeps where they first came from. It is
// written once, when the customer is made, and never changed after:
//
//   - a converted lead that made the customer: the lead's source, and for a
//     Meta lead form (486.4) its campaign;
//   - the first web-shop order, when the shop import makes the customer: the
//     order's UTM tags (486.3); an ad on Facebook or Instagram names its Meta
//     campaign when the campaign is one the pulled results know (486.2);
//   - + New Customer at the till: the till's store.
//
// A merge keeps the earlier one. Customers made before this, or made any other
// way (the record screen, an import), have none. 486.8 credits a customer's
// sales to the Meta campaign kept here.

// First-touch sources: where a customer first came from.
const (
	FirstTouchMeta  = CRMLeadSourceMeta // a Meta lead form
	FirstTouchWeb   = "Web shop"        // the first web-shop order
	FirstTouchStore = "Store"           // made at the till
	FirstTouchLead  = "Lead"            // any other lead source
)

// FirstTouchSources are the sources the segment builder offers ("None" is the
// customers with no first touch).
var FirstTouchSources = []string{FirstTouchMeta, FirstTouchWeb, FirstTouchStore, FirstTouchLead, "None"}

// CRMFirstTouch is where a customer first came from, as the customer page shows it.
type CRMFirstTouch struct {
	Source       string    `json:"source"`
	Detail       string    `json:"detail,omitempty"`
	CampaignID   string    `json:"campaign_id,omitempty"`
	CampaignName string    `json:"campaign_name,omitempty"`
	UTMSource    string    `json:"utm_source,omitempty"`
	UTMMedium    string    `json:"utm_medium,omitempty"`
	UTMCampaign  string    `json:"utm_campaign,omitempty"`
	Store        string    `json:"store,omitempty"`
	RefID        string    `json:"ref_id,omitempty"`
	At           time.Time `json:"at"`
}

// firstTouchReady: the 486.11 table exists in this client.
func firstTouchReady(schema string) bool {
	var ok bool
	_ = db.DB.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, schema+".crm_first_touch").Scan(&ok)
	return ok
}

// recordFirstTouch keeps t as the customer's first touch unless one is kept
// already. A failure is logged, never returned: the customer is made either way.
// touched_at is on the documents' clock (session-local, as created_at), so a
// bill can be compared with it; a zero At is now.
func recordFirstTouch(schema, customerID string, t CRMFirstTouch) {
	if customerID == "" || t.Source == "" || !firstTouchReady(schema) {
		return
	}
	var at interface{}
	if !t.At.IsZero() {
		at = t.At
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.crm_first_touch (customer_id, source, detail, campaign_id, campaign_name, utm_source, utm_medium,
		utm_campaign, store, ref_id, touched_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, COALESCE($11::timestamp, LOCALTIMESTAMP)) ON CONFLICT (customer_id) DO NOTHING`, schema),
		customerID, truncateRunes(t.Source, 40), truncateRunes(t.Detail, 400), truncateRunes(t.CampaignID, 40), truncateRunes(t.CampaignName, 400),
		truncateRunes(t.UTMSource, 200), truncateRunes(t.UTMMedium, 200), truncateRunes(t.UTMCampaign, 400), truncateRunes(t.Store, 64),
		truncateRunes(t.RefID, 64), at); err != nil {
		if tenantID, e := tenantIDForSchema(schema); e == nil {
			LogSystemError(tenantID, "", "WARN", "crm_first_touch", fmt.Sprintf("first touch of %s not kept: %v", customerID, err), "")
		}
	}
}

// GetCRMFirstTouch reads a customer's first touch; nil when there is none.
func GetCRMFirstTouch(schema, customerID string) *CRMFirstTouch {
	if !firstTouchReady(schema) {
		return nil
	}
	var t CRMFirstTouch
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT source, detail, campaign_id, campaign_name, utm_source, utm_medium, utm_campaign, store, ref_id, touched_at
		FROM %s.crm_first_touch WHERE customer_id = $1`, schema), customerID).
		Scan(&t.Source, &t.Detail, &t.CampaignID, &t.CampaignName, &t.UTMSource, &t.UTMMedium, &t.UTMCampaign, &t.Store, &t.RefID, &t.At)
	if err != nil {
		return nil
	}
	if t.Store != "" {
		t.Detail = firstNonEmpty(t.Detail, crmStoreName(schema, t.Store))
	}
	return &t
}

// recordLeadFirstTouch: a lead's conversion made the customer.
func recordLeadFirstTouch(schema, leadID, customerID string) {
	if !firstTouchReady(schema) {
		return
	}
	var source string
	var created time.Time
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(source, ''), created_at FROM %s.crm_leads WHERE id = $1`, schema), leadID).Scan(&source, &created); err != nil {
		return
	}
	t := CRMFirstTouch{Source: FirstTouchLead, Detail: source, RefID: leadID, At: created}
	if metaTablesReady(schema) {
		var campID, campName, form string
		var metaAt sql.NullTime
		// meta_created_at is UTC; brought to the documents' clock.
		if db.DB.QueryRow(fmt.Sprintf(`SELECT campaign_id, campaign_name, form_name, (meta_created_at AT TIME ZONE 'UTC') AT TIME ZONE current_setting('TimeZone')
			FROM %s.crm_lead_ads WHERE lead_id = $1`, schema), leadID).
			Scan(&campID, &campName, &form, &metaAt) == nil {
			t.Source, t.Detail, t.CampaignID, t.CampaignName = FirstTouchMeta, form, campID, campName
			if metaAt.Valid {
				t.At = metaAt.Time
			}
		}
	}
	if t.Detail == "" && t.Source == FirstTouchLead {
		t.Detail = "Lead"
	}
	recordFirstTouch(schema, customerID, t)
}

// metaUTMSources are the utm_source values a Facebook or Instagram ad leaves.
var metaUTMSources = map[string]bool{"facebook": true, "fb": true, "instagram": true, "ig": true, "meta": true, "an": true, "messenger": true}

// metaCampaignForUTM finds the Meta campaign a web visit's tags name: by its
// id, else by its name, among the campaigns the pulled results know.
func metaCampaignForUTM(schema string, v ShopifyVisit) (id, name string) {
	tag := strings.TrimSpace(v.UTMCampaign)
	if tag == "" || !metaTablesReady(schema) || (!metaUTMSources[strings.ToLower(strings.TrimSpace(v.UTMSource))] && v.FBClid == "") {
		return "", ""
	}
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT campaign_id, campaign_name FROM %s.meta_ad_insights
		WHERE campaign_id <> '' AND (campaign_id = $1 OR LOWER(campaign_name) = LOWER($1)) ORDER BY (campaign_id = $1) DESC, day DESC LIMIT 1`, schema), tag).Scan(&id, &name)
	return id, name
}

// recordWebFirstTouch: the first web-shop order made the customer.
func recordWebFirstTouch(schema, customerID, orderNumber string, v ShopifyVisit) {
	if !firstTouchReady(schema) {
		return
	}
	detail := strings.Trim(strings.TrimSpace(v.UTMSource)+" / "+strings.TrimSpace(v.UTMMedium), " /")
	if detail == "" {
		detail = firstNonEmpty(strings.TrimSpace(v.ReferringSite), strings.TrimSpace(v.SourceName))
	}
	t := CRMFirstTouch{Source: FirstTouchWeb, Detail: detail, UTMSource: v.UTMSource, UTMMedium: v.UTMMedium, UTMCampaign: v.UTMCampaign, RefID: orderNumber}
	t.CampaignID, t.CampaignName = metaCampaignForUTM(schema, v)
	recordFirstTouch(schema, customerID, t)
}

// recordStoreFirstTouch: + New Customer at the till made the customer.
func recordStoreFirstTouch(schema, customerID, store string) {
	if store != "" {
		var ok bool
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s.documents WHERE doctype = 'Location' AND id = $1 AND deleted_at IS NULL)`, schema), store).Scan(&ok)
		if !ok {
			store = ""
		}
	}
	recordFirstTouch(schema, customerID, CRMFirstTouch{Source: FirstTouchStore, Store: store, RefID: customerID})
}

// crmMergeFirstTouchSQL keeps the earlier first touch on the customer kept in
// a merge ($1 kept, $2 merged away).
const crmMergeFirstTouchSQL = `INSERT INTO %[1]s.crm_first_touch AS k (customer_id, source, detail, campaign_id, campaign_name, utm_source, utm_medium,
		utm_campaign, store, ref_id, touched_at)
	SELECT $1, source, detail, campaign_id, campaign_name, utm_source, utm_medium, utm_campaign, store, ref_id, touched_at
	FROM %[1]s.crm_first_touch WHERE customer_id = $2
	ON CONFLICT (customer_id) DO UPDATE SET source = EXCLUDED.source, detail = EXCLUDED.detail, campaign_id = EXCLUDED.campaign_id,
		campaign_name = EXCLUDED.campaign_name, utm_source = EXCLUDED.utm_source, utm_medium = EXCLUDED.utm_medium,
		utm_campaign = EXCLUDED.utm_campaign, store = EXCLUDED.store, ref_id = EXCLUDED.ref_id, touched_at = EXCLUDED.touched_at
	WHERE EXCLUDED.touched_at < k.touched_at`
