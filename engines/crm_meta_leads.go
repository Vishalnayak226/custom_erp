package engines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"wholeops_erp/db"
)

// Item 486.4: Meta lead forms become CRM leads. A form fill arrives by Meta's
// signed webhook (the Page's "leadgen" field, sent through the client's own
// Meta app), and every 15 minutes a look at the last 24 hours is the backstop:
// a lead the webhook missed - or every lead while the app is still in
// development mode, when Meta sends real leads to no webhook - still arrives.
// A lead is one lead however often it comes (crm_lead_ads.meta_lead_id is
// unique). It is matched to an existing customer by phone, then email; a new
// person with a phone is also kept as a customer at once (486.5, decided
// 2026-12-08: so a journey can reach them; first came from Meta Ads, 486.11),
// and Convert still makes the deal. When the form's consent box was ticked, a
// grant is recorded on that customer's consent ledger for each channel the
// lead gave a contact for - for an email-only lead, when it is converted. The
// customer gets a "lead from an ad" event, which starts the Meta lead journeys
// (486.5). Nothing is sent to Meta (486.9).

// CRMLeadSourceMeta is the lead source of a Meta lead form.
const CRMLeadSourceMeta = "Meta Ads"

const (
	metaLeadPollEvery = 15 * time.Minute
	metaLeadWindow    = 24 * time.Hour
	metaLeadFields    = "id,created_time,field_data,ad_id,ad_name,adset_id,adset_name,campaign_id,campaign_name,form_id,platform,is_organic,custom_disclaimer_responses"
)

// CRMLeadAd is where a lead from an ad came from, as the lead screens show it.
type CRMLeadAd struct {
	Campaign string `json:"campaign,omitempty"`
	AdSet    string `json:"adset,omitempty"`
	Ad       string `json:"ad,omitempty"`
	Form     string `json:"form,omitempty"`
	Platform string `json:"platform,omitempty"`
	Consent  bool   `json:"consent"`
}

// crmAttachLeadAds adds the ad a lead came from to each lead that has one.
func crmAttachLeadAds(schema string, leads []CRMLead) {
	if len(leads) == 0 || !metaTablesReady(schema) {
		return
	}
	ids := make([]string, len(leads))
	for i, l := range leads {
		ids[i] = l.ID
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT lead_id, campaign_name, adset_name, ad_name, form_name, platform, consent
		FROM %s.crm_lead_ads WHERE lead_id = ANY($1)`, schema), "{"+strings.Join(ids, ",")+"}")
	if err != nil {
		return
	}
	defer rows.Close()
	ads := map[string]*CRMLeadAd{}
	for rows.Next() {
		var id string
		var a CRMLeadAd
		if rows.Scan(&id, &a.Campaign, &a.AdSet, &a.Ad, &a.Form, &a.Platform, &a.Consent) == nil {
			ads[id] = &a
		}
	}
	if rows.Err() != nil {
		return
	}
	for i := range leads {
		leads[i].Ad = ads[leads[i].ID]
	}
}

// --- reading Meta --------------------------------------------------------------------

// metaPageToken is the Page's own token, which reads its lead forms; where
// Meta gives none, the account's token is tried.
func metaPageToken(ctx context.Context, a *MetaAdAccount) string {
	if m, err := metaGet(ctx, a, a.graphURL(a.PageID, url.Values{"fields": {"access_token"}})); err == nil {
		if t := crmString(m["access_token"]); t != "" {
			return t
		}
	}
	return a.secret["access_token"]
}

// metaList follows a list's pages and returns its rows.
func metaList(ctx context.Context, a *MetaAdAccount, token, next string) ([]map[string]interface{}, error) {
	var out []map[string]interface{}
	for page := 0; next != ""; page++ {
		if page >= metaMaxPages {
			return nil, fmt.Errorf("more than %d pages - stopped", metaMaxPages)
		}
		m, err := metaGetAs(ctx, a, token, next)
		if err != nil {
			return nil, err
		}
		for _, x := range asList(m["data"]) {
			if row, ok := x.(map[string]interface{}); ok {
				out = append(out, row)
			}
		}
		next = ""
		if p, ok := m["paging"].(map[string]interface{}); ok {
			next = crmString(p["next"])
		}
	}
	return out, nil
}

// metaPollLeads takes every lead of the Page's forms from the last 24 hours
// that is not here yet.
func metaPollLeads(ctx context.Context, schema string, a *MetaAdAccount) (int, error) {
	token := metaPageToken(ctx, a)
	forms, err := metaList(ctx, a, token, a.graphURL(a.PageID+"/leadgen_forms", url.Values{"fields": {"id,name"}, "limit": {"100"}}))
	if err != nil {
		return 0, err
	}
	since := time.Now().Add(-metaLeadWindow).Unix()
	filter := fmt.Sprintf(`[{"field":"time_created","operator":"GREATER_THAN","value":%d}]`, since)
	added := 0
	for _, f := range forms {
		formID := crmString(f["id"])
		if !metaDigits.MatchString(formID) {
			continue
		}
		leads, err := metaList(ctx, a, token, a.graphURL(formID+"/leads", url.Values{"fields": {metaLeadFields}, "filtering": {filter}, "limit": {"100"}}))
		if err != nil {
			return added, err
		}
		for _, l := range leads {
			ok, err := metaTakeLead(schema, a, l, crmString(f["name"]))
			if err != nil {
				return added, err
			}
			if ok {
				added++
			}
		}
	}
	return added, nil
}

// --- one lead -----------------------------------------------------------------------

// metaLeadAnswers reads a lead's answers: field name -> answer.
func metaLeadAnswers(l map[string]interface{}) map[string]string {
	out := map[string]string{}
	for _, x := range asList(l["field_data"]) {
		fd, ok := x.(map[string]interface{})
		if !ok {
			continue
		}
		var vals []string
		for _, v := range asList(fd["values"]) {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
				vals = append(vals, s)
			}
		}
		if name := strings.TrimSpace(crmString(fd["name"])); name != "" && len(vals) > 0 {
			out[name] = strings.Join(vals, ", ")
		}
	}
	return out
}

// metaLeadConsent: a consent box of the form was ticked.
func metaLeadConsent(l map[string]interface{}) bool {
	for _, x := range asList(l["custom_disclaimer_responses"]) {
		if d, ok := x.(map[string]interface{}); ok {
			switch strings.ToLower(strings.TrimSpace(fmt.Sprint(d["is_checked"]))) {
			case "1", "true", "yes":
				return true
			}
		}
	}
	return false
}

// metaMatchCustomer finds the customer a lead already is: by phone, then email.
func metaMatchCustomer(tenantID, schema, phone, email string) string {
	if phone != "" {
		if ref, found, _, err := LookupCustomerByPhone(tenantID, phone); err == nil && found {
			return ref.ID
		}
	}
	if email == "" {
		return ""
	}
	var id string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = 'Customer' AND deleted_at IS NULL AND status <> 'Merged'
		AND COALESCE(data->>'anonymized_at', '') = '' AND LOWER(data->>'email') = LOWER($1) ORDER BY created_at LIMIT 1`, schema), email).Scan(&id)
	return id
}

var metaLeadContactFields = map[string]bool{"full_name": true, "first_name": true, "last_name": true, "phone_number": true, "phone": true, "email": true}

// metaTakeLead makes one Meta lead a CRM lead; false when it is here already
// or cannot be kept (no usable phone or email, or an erased person's).
func metaTakeLead(schema string, a *MetaAdAccount, l map[string]interface{}, formName string) (bool, error) {
	metaID := crmString(l["id"])
	if !metaDigits.MatchString(metaID) {
		return false, nil
	}
	var have bool
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s.crm_lead_ads WHERE meta_lead_id = $1)`, schema), metaID).Scan(&have); err != nil || have {
		return false, err
	}
	tenantID, err := tenantIDForSchema(schema)
	if err != nil {
		return false, err
	}
	ans := metaLeadAnswers(l)
	phone, email := "", truncateRunes(strings.TrimSpace(ans["email"]), 200)
	if p := firstNonEmpty(ans["phone_number"], ans["phone"]); p != "" {
		if ph := NormalizePhone(p, TenantPhoneCountry(tenantID)); ph.Valid {
			phone = ph.National
		}
	}
	if phone == "" && email == "" {
		return false, nil
	}
	if blocked, _ := CRMErasedContactBlocked(tenantID, phone, email); blocked {
		return false, nil
	}
	name := firstNonEmpty(ans["full_name"], strings.TrimSpace(ans["first_name"]+" "+ans["last_name"]), email, phone)
	var notes []string
	keys := make([]string, 0, len(ans))
	for k := range ans {
		if !metaLeadContactFields[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		notes = append(notes, strings.ReplaceAll(k, "_", " ")+": "+ans[k])
	}
	if p := firstNonEmpty(ans["phone_number"], ans["phone"]); p != "" && phone == "" {
		notes = append(notes, "phone as typed (not valid): "+p)
	}
	consent := metaLeadConsent(l)
	customer := metaMatchCustomer(tenantID, schema, phone, email)
	var created *time.Time
	if t, err := time.Parse("2006-01-02T15:04:05-0700", crmString(l["created_time"])); err == nil {
		t = t.UTC()
		created = &t
	}
	answers, _ := json.Marshal(ans)
	leadID := NewDocID("LEAD")
	// 486.5: a new person with a phone is kept as a customer too.
	var newCustomer map[string]interface{}
	if customer == "" && phone != "" {
		newCustomer = map[string]interface{}{"name": truncateRunes(name, 200), "phone": phone, "email": email, "status": "Active",
			"profile_sources": map[string]interface{}{"name": map[string]interface{}{"source": "meta_lead", "by": "meta", "at": time.Now().Format("2006-01-02 15:04")}}}
		if err := PrepareMasterNumber(tenantID, "", "Customer", true, newCustomer); err != nil {
			return false, err
		}
		customer = firstNonEmpty(strField(newCustomer, "id"), strField(newCustomer, "code"))
		if customer == "" {
			customer = NewDocID("CUST")
			newCustomer["code"] = customer
		}
	}

	tx, err := db.DB.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.crm_lead_ads (lead_id, meta_lead_id, ad_account_id, page_id, form_id, form_name, campaign_id, campaign_name,
		adset_id, adset_name, ad_id, ad_name, platform, organic, consent, answers, meta_created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17) ON CONFLICT (meta_lead_id) DO NOTHING`, schema),
		leadID, metaID, a.AdAccountID, a.PageID, truncateRunes(crmString(l["form_id"]), 40), truncateRunes(formName, 400),
		truncateRunes(crmString(l["campaign_id"]), 40), truncateRunes(crmString(l["campaign_name"]), 400),
		truncateRunes(crmString(l["adset_id"]), 40), truncateRunes(crmString(l["adset_name"]), 400),
		truncateRunes(crmString(l["ad_id"]), 40), truncateRunes(crmString(l["ad_name"]), 400),
		truncateRunes(crmString(l["platform"]), 20), truthy(l["is_organic"]), consent, answers, created)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 { // the webhook and the poll at once: the other one has it
		return false, nil
	}
	if newCustomer != nil {
		if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by) VALUES ($1, 'Customer', $2, 'Active', 'meta')`, schema),
			customer, crmJSON(newCustomer)); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.crm_leads (id, name, phone, email, source, owner, notes, customer_id, created_by)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, ''), 'meta')`, schema),
		leadID, truncateRunes(name, 200), phone, email, CRMLeadSourceMeta, crmAssignLeadOwner(schema, CRMLeadSourceMeta),
		truncateRunes(strings.Join(notes, "\n"), 2000), customer); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if customer != "" {
		metaLeadRecordConsent(tenantID, schema, leadID, customer, "meta")
		if newCustomer != nil {
			recordLeadFirstTouch(schema, leadID, customer) // 486.11
		}
		// 486.5: starts the journeys that start on a lead from an ad.
		if err := RecordCRMEvent(schema, customer, CRMEventLeadFromAd, leadID, map[string]interface{}{"lead": leadID,
			"campaign_id": crmString(l["campaign_id"]), "campaign_name": crmString(l["campaign_name"]), "form": formName}); err != nil {
			LogSystemError(tenantID, "", "WARN", "meta_leads", fmt.Sprintf("lead %s: journey event not recorded: %v", leadID, err), "")
		}
	}
	return true, nil
}

// metaLeadRecordConsent records the form's ticked consent box on the
// customer, once: a marketing grant on WhatsApp and SMS for a phone, on Email
// for an email.
func metaLeadRecordConsent(tenantID, schema, leadID, customerID, actor string) {
	if !metaTablesReady(schema) {
		return
	}
	var consent, done bool
	var phone, email, form, metaID string
	err := db.DB.QueryRow(fmt.Sprintf(`SELECT a.consent, a.consent_recorded, COALESCE(l.phone, ''), COALESCE(l.email, ''), a.form_name, a.meta_lead_id
		FROM %[1]s.crm_lead_ads a JOIN %[1]s.crm_leads l ON l.id = a.lead_id WHERE a.lead_id = $1`, schema), leadID).
		Scan(&consent, &done, &phone, &email, &form, &metaID)
	if err != nil || !consent || done {
		return
	}
	var channels []string
	if phone != "" {
		channels = append(channels, CRMChannelWhatsApp, CRMChannelSMS)
	}
	if email != "" {
		channels = append(channels, CRMChannelEmail)
	}
	for _, ch := range channels {
		if _, err := RecordCRMConsent(tenantID, CRMConsentInput{CustomerID: customerID, Channel: ch, Purpose: CRMPurposeMarketing, Action: CRMConsentGranted,
			Source: "meta_lead_form", Evidence: fmt.Sprintf("Meta lead %s, form %q: consent box ticked", metaID, form), RecordedBy: actor}); err != nil {
			LogSystemError(tenantID, "", "WARN", "meta_leads", fmt.Sprintf("consent of lead %s not recorded on %s: %v", leadID, customerID, err), "")
			return
		}
	}
	_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.crm_lead_ads SET consent_recorded = TRUE WHERE lead_id = $1`, schema), leadID)
}

// --- the webhook ----------------------------------------------------------------------

func metaAccountByHookKey(schema, key string) (*MetaAdAccount, error) {
	key = strings.TrimSpace(key)
	if key == "" || !metaTablesReady(schema) {
		return nil, crmErr(CRMCodeMeta, "unknown callback")
	}
	a, err := metaScanAccount(db.DB.QueryRow(fmt.Sprintf(`SELECT %s FROM %s.meta_ad_accounts WHERE hook_key = $1`, metaAccountCols, schema), key), schema)
	if err != nil || !a.LeadForms || a.Status != "Active" || !a.TokenSet {
		return nil, crmErr(CRMCodeMeta, "unknown callback")
	}
	return a, nil
}

// VerifyMetaLeadsSubscription answers Meta's webhook check (GET with
// hub.mode, hub.verify_token, hub.challenge): the verify token is the key.
func VerifyMetaLeadsSubscription(tenantID, key string, q url.Values) (string, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return "", crmErr(CRMCodeMeta, "unknown callback")
	}
	if _, err := metaAccountByHookKey(schema, key); err != nil {
		return "", err
	}
	if q.Get("hub.mode") != "subscribe" || q.Get("hub.verify_token") != key {
		return "", crmErr(CRMCodeMeta, "the verify token does not match")
	}
	return q.Get("hub.challenge"), nil
}

// MetaLeadsHookResult is what a webhook delivery did.
type MetaLeadsHookResult struct {
	Leads int `json:"leads"`
	Added int `json:"added"`
}

// HandleMetaLeadsWebhook takes Meta's signed leadgen callback: each new lead
// is read from Meta with the Page's token and becomes a CRM lead. The app
// secret is needed to check the signature; without it the 15-minute look
// still brings the leads in.
func HandleMetaLeadsWebhook(tenantID, key string, body []byte, signature string) (*MetaLeadsHookResult, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return nil, crmErr(CRMCodeMeta, "unknown callback")
	}
	a, err := metaAccountByHookKey(schema, key)
	if err != nil {
		return nil, err
	}
	if !crmVerifyWhatsAppSignature(a.secret["app_secret"], body, signature) { // the same X-Hub-Signature-256 check
		return nil, crmErr(CRMCodeMeta, "the signature does not match (is the app secret saved?)")
	}
	var hook struct {
		Entry []struct {
			Changes []struct {
				Field string `json:"field"`
				Value struct {
					LeadID json.Number `json:"leadgen_id"`
					PageID json.Number `json:"page_id"`
					FormID json.Number `json:"form_id"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if err := json.Unmarshal(body, &hook); err != nil {
		return nil, crmErr(CRMCodeMeta, "not a Meta leadgen callback")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res := &MetaLeadsHookResult{}
	token, forms := "", map[string]string{}
	for _, e := range hook.Entry {
		for _, c := range e.Changes {
			leadID, formID := c.Value.LeadID.String(), c.Value.FormID.String()
			if c.Field != "leadgen" || c.Value.PageID.String() != a.PageID || !metaDigits.MatchString(leadID) {
				continue
			}
			res.Leads++
			if token == "" {
				token = metaPageToken(ctx, a)
			}
			l, err := metaGetAs(ctx, a, token, a.graphURL(leadID, url.Values{"fields": {metaLeadFields}}))
			if err != nil {
				return res, err // Meta sends it again; the 15-minute look is the backstop
			}
			if _, ok := forms[formID]; !ok && metaDigits.MatchString(formID) {
				if f, err := metaGetAs(ctx, a, token, a.graphURL(formID, url.Values{"fields": {"name"}})); err == nil {
					forms[formID] = crmString(f["name"])
				}
			}
			ok, err := metaTakeLead(schema, a, l, forms[formID])
			if err != nil {
				return res, err
			}
			if ok {
				res.Added++
			}
		}
	}
	return res, nil
}

// --- the 15-minute look ---------------------------------------------------------------

var (
	metaLeadPollsRunning sync.Map // schema|account id -> true
	metaLeadTickChecked  sync.Map // schema -> time of the last look
)

func init() {
	registerCRMTick("meta leads", crmMetaLeadsTick)
}

// crmMetaLeadsTick looks, every 15 minutes, at the last 24 hours of each
// lead-form account's forms.
func crmMetaLeadsTick(schema string) {
	if last, ok := metaLeadTickChecked.Load(schema); ok && time.Since(last.(time.Time)) < time.Minute {
		return
	}
	metaLeadTickChecked.Store(schema, time.Now())
	if !metaTablesReady(schema) {
		return
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.meta_ad_accounts WHERE status = 'Active' AND lead_forms AND secret IS NOT NULL AND page_id <> ''
		AND (leads_polled_at IS NULL OR leads_polled_at <= NOW() - make_interval(mins => $1))`, schema), int(metaLeadPollEvery/time.Minute))
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	failed := rows.Err()
	rows.Close()
	if failed != nil {
		return
	}
	for _, id := range ids {
		metaRunLeadPollOnce(schema, id)
	}
}

// metaRunLeadPollOnce runs one look unless one is already running.
func metaRunLeadPollOnce(schema, id string) {
	key := schema + "|" + id
	if _, busy := metaLeadPollsRunning.LoadOrStore(key, true); busy {
		return
	}
	go func() {
		defer metaLeadPollsRunning.Delete(key)
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[META] lead look panicked in %s: %v", schema, r)
			}
		}()
		a, err := metaLoadAccount(schema, id)
		if err != nil || !a.TokenSet || !a.LeadForms {
			return
		}
		_, _ = metaLeadPoll(schema, a)
	}()
}

// metaLeadPoll runs one look and records its outcome on the account.
func metaLeadPoll(schema string, a *MetaAdAccount) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	added, err := metaPollLeads(ctx, schema, a)
	detail := "No new leads"
	if added > 0 {
		detail = fmt.Sprintf("%d new lead(s)", added)
	}
	if err != nil {
		var ge *metaGraphError
		if errors.As(err, &ge) && ge.throttled() {
			detail = "Waiting for Meta - next look in 15 minutes"
		} else {
			detail = metaPlain(err)
		}
		if added > 0 {
			detail = fmt.Sprintf("%d new lead(s), then: %s", added, detail)
		}
	}
	_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.meta_ad_accounts SET leads_polled_at = NOW(), leads_ok = $2, leads_detail = $3 WHERE id = $1`, schema),
		a.ID, err == nil, truncateRunes(detail, 500))
	return added, err
}
