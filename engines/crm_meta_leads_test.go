package engines

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// Item 486.4 against a fake Graph API: lead forms need the Page ID; the
// 15-minute look reads the Page's forms with the Page's own token and takes
// the last 24 hours of leads; a lead matching a customer by phone records the
// form's consent box on that customer at once; a new person with a phone is
// kept as a customer at once too (486.5), first came from Meta Ads (486.11),
// with the box recorded; each gets a "lead from an ad" event; a lead with no
// phone or email is not kept; looking again adds nothing; the webhook answers Meta's verify check, refuses a wrong signature,
// and a lead it brings twice is one lead.

const metaLeadPage = "1122334455"

type metaLeadFake struct {
	mu                   sync.Mutex
	userToken, pageToken string
	secret               string
	leads                []map[string]interface{}
}

func (f *metaLeadFake) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		send := func(v interface{}) { _ = json.NewEncoder(w).Encode(v) }
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if got := r.URL.Query().Get("appsecret_proof"); got != metaAppSecretProof(token, f.secret) {
			t.Errorf("appsecret_proof %q is not the one for the token sent", got)
		}
		p := strings.TrimPrefix(r.URL.Path, "/"+MetaGraphVersion+"/")
		switch {
		case p == metaLeadPage && r.URL.Query().Get("fields") == "access_token":
			if token != f.userToken {
				w.WriteHeader(http.StatusBadRequest)
				send(map[string]interface{}{"error": map[string]interface{}{"code": 190, "message": "Invalid OAuth access token"}})
				return
			}
			send(map[string]interface{}{"id": metaLeadPage, "access_token": f.pageToken})
		case token != f.pageToken:
			w.WriteHeader(http.StatusBadRequest)
			send(map[string]interface{}{"error": map[string]interface{}{"code": 190, "message": "lead forms are read with the Page's token"}})
		case p == metaLeadPage+"/leadgen_forms":
			send(map[string]interface{}{"data": []interface{}{map[string]interface{}{"id": "900100", "name": "Diwali form"}}})
		case p == "900100/leads":
			if f := r.URL.Query().Get("filtering"); !strings.Contains(f, `"time_created"`) || !strings.Contains(f, "GREATER_THAN") {
				t.Errorf("the look asks for the last 24 hours only: %s", f)
			}
			send(map[string]interface{}{"data": f.leads})
		case p == "900100":
			send(map[string]interface{}{"id": "900100", "name": "Diwali form"})
		default:
			for _, l := range f.leads {
				if l["id"] == p {
					send(l)
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
			send(map[string]interface{}{"error": map[string]interface{}{"code": 100, "message": "unknown path " + p}})
		}
	}
}

func metaFakeLead(id, name, phone, email string, consent bool, extra map[string]string) map[string]interface{} {
	fields := []interface{}{map[string]interface{}{"name": "full_name", "values": []string{name}}}
	if phone != "" {
		fields = append(fields, map[string]interface{}{"name": "phone_number", "values": []string{phone}})
	}
	if email != "" {
		fields = append(fields, map[string]interface{}{"name": "email", "values": []string{email}})
	}
	for k, v := range extra {
		fields = append(fields, map[string]interface{}{"name": k, "values": []string{v}})
	}
	l := map[string]interface{}{"id": id, "created_time": time.Now().UTC().Format("2006-01-02T15:04:05-0700"), "field_data": fields,
		"form_id": "900100", "campaign_id": "C1", "campaign_name": "Diwali", "adset_id": "S1", "adset_name": "Women 25-40", "ad_id": "A1", "ad_name": "Reel 2",
		"platform": "ig", "is_organic": false}
	if consent {
		l["custom_disclaimer_responses"] = []interface{}{map[string]interface{}{"checkbox_key": "marketing", "is_checked": "1"}}
	}
	return l
}

func TestMetaLeadFormsBecomeCRMLeads(t *testing.T) {
	e := newCRMTestEnv(t)
	if !metaTablesReady(e.schema) {
		t.Skip("the 486.1 / 486.4 migrations are not applied to this database")
	}
	userToken, secret := "EAAGuser"+strings.Repeat("u", 40), "app-secret-2"
	custID, custPhone := e.customer("Asha Rao", nil)
	fake := &metaLeadFake{userToken: userToken, pageToken: "EAAGpage" + strings.Repeat("p", 40), secret: secret, leads: []map[string]interface{}{
		metaFakeLead("70001", "Asha R", e.e164(custPhone), "", true, nil),
		metaFakeLead("70002", "Ravi Kumar", "+919876501234", "ravi.k@example.com", true, map[string]string{"city": "Pune"}),
		metaFakeLead("70003", "No Contact", "", "", true, nil),
	}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	oldBase, oldPrivate := metaGraphBase, outboundAllowPrivate
	metaGraphBase, outboundAllowPrivate = srv.URL, true
	t.Cleanup(func() { metaGraphBase, outboundAllowPrivate = oldBase, oldPrivate })

	// Lead forms need the Page.
	var ve *ValidationError
	if _, err := SaveMetaAdAccount(e.tenantID, "", MetaAdAccountInput{AdAccountID: "act_123456789", AccessToken: userToken, LeadForms: true}, "tester"); !errors.As(err, &ve) || ve.Code != CRMCodeMeta {
		t.Fatalf("lead forms without the Page ID: %v", err)
	}
	a, err := SaveMetaAdAccount(e.tenantID, "", MetaAdAccountInput{AdAccountID: "act_123456789", PageID: metaLeadPage, AccessToken: userToken, AppSecret: secret, LeadForms: true}, "tester")
	if err != nil {
		t.Fatal(err)
	}
	if !a.LeadForms || len(a.HookKey) < 20 {
		t.Fatalf("lead forms on, with a webhook key: %+v", a)
	}

	// The 15-minute look.
	if n, err := metaLeadPoll(e.schema, a); err != nil || n != 2 {
		t.Fatalf("the look: %d new, %v (want 2: no phone or email is not kept)", n, err)
	}
	if got := e.count(`SELECT COUNT(*) FROM {s}.crm_leads WHERE source = $1 AND created_by = 'meta'`, CRMLeadSourceMeta); got != 2 {
		t.Errorf("Meta Ads leads: %d", got)
	}
	known := e.str(`SELECT lead_id FROM {s}.crm_lead_ads WHERE meta_lead_id = '70001'`)
	fresh := e.str(`SELECT lead_id FROM {s}.crm_lead_ads WHERE meta_lead_id = '70002'`)
	if e.str(`SELECT COALESCE(customer_id, '') FROM {s}.crm_leads WHERE id = $1`, known) != custID {
		t.Errorf("the lead with a customer's phone is matched to them")
	}
	if got := e.count(`SELECT COUNT(*) FROM {s}.crm_consent_ledger WHERE customer_id = $1 AND source = 'meta_lead_form' AND action = 'granted' AND purpose = $2`, custID, CRMPurposeMarketing); got != 2 {
		t.Errorf("the ticked box: WhatsApp and SMS for a phone, got %d grant(s)", got)
	}
	freshCust := e.str(`SELECT COALESCE(customer_id, '') FROM {s}.crm_leads WHERE id = $1`, fresh)
	if freshCust == "" || freshCust == custID ||
		!strings.Contains(e.str(`SELECT COALESCE(notes, '') FROM {s}.crm_leads WHERE id = $1`, fresh), "city: Pune") {
		t.Errorf("a new person with a phone is kept as a customer too (486.5), the other answers in the lead's notes: %q", freshCust)
	}
	if ft := GetCRMFirstTouch(e.schema, freshCust); ft == nil || ft.Source != FirstTouchMeta || ft.CampaignName != "Diwali" {
		t.Errorf("the new customer first came from Meta Ads (486.11): %+v", ft)
	}
	if ft := GetCRMFirstTouch(e.schema, custID); ft != nil {
		t.Errorf("the customer who was already here keeps none: %+v", ft)
	}
	if got := e.count(`SELECT COUNT(*) FROM {s}.crm_consent_ledger WHERE customer_id = $1 AND source = 'meta_lead_form' AND action = 'granted'`, freshCust); got != 3 {
		t.Errorf("the new person's ticked box at once: WhatsApp, SMS and Email, got %d grant(s)", got)
	}
	if got := e.count(`SELECT COUNT(*) FROM {s}.crm_events WHERE event_type = $1 AND customer_id IN ($2, $3)`, CRMEventLeadFromAd, custID, freshCust); got != 2 {
		t.Errorf("each lead's customer gets a lead-from-an-ad event: %d", got)
	}
	acc, err := metaLoadAccount(e.schema, a.ID)
	if err != nil || !acc.LeadsOK || acc.LeadsDetail != "2 new lead(s)" || acc.LeadsPolledAt == nil {
		t.Errorf("the look's outcome on the account: %+v %v", acc, err)
	}
	leads, err := ListCRMLeads(e.tenantID, map[string]string{"status": "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range leads {
		if l.ID == fresh && (l.Ad == nil || l.Ad.Campaign != "Diwali" || l.Ad.Ad != "Reel 2" || l.Ad.Form != "Diwali form" || !l.Ad.Consent) {
			t.Errorf("the lead shows its ad: %+v", l.Ad)
		}
	}
	tl, err := GetCRMTimeline(e.tenantID, custID, "", 50, []string{"lead"})
	if err != nil || len(tl.Entries) != 1 || !strings.Contains(tl.Entries[0].Title, "Meta Ads · Diwali") {
		t.Errorf("the customer's timeline shows the lead: %+v %v", tl, err)
	}
	// Looking again adds nothing.
	if n, err := metaLeadPoll(e.schema, a); err != nil || n != 0 {
		t.Errorf("a second look: %d new, %v", n, err)
	}

	// Converting the new person makes the deal for the same customer; the box is not recorded twice.
	conv, err := ConvertCRMLead(e.tenantID, fresh, "", 0, "", "tester")
	if err != nil || conv.CustomerID != freshCust {
		t.Fatalf("convert: %+v %v", conv, err)
	}
	if got := e.count(`SELECT COUNT(*) FROM {s}.crm_consent_ledger WHERE customer_id = $1 AND source = 'meta_lead_form' AND action = 'granted'`, conv.CustomerID); got != 3 {
		t.Errorf("consent after conversion: %d grant(s)", got)
	}

	// The webhook: Meta's verify check, then signed notices.
	q := url.Values{"hub.mode": {"subscribe"}, "hub.verify_token": {a.HookKey}, "hub.challenge": {"ch-42"}}
	if got, err := VerifyMetaLeadsSubscription(e.tenantID, a.HookKey, q); err != nil || got != "ch-42" {
		t.Errorf("verify: %q %v", got, err)
	}
	q.Set("hub.verify_token", "wrong")
	if _, err := VerifyMetaLeadsSubscription(e.tenantID, a.HookKey, q); err == nil {
		t.Errorf("a wrong verify token is refused")
	}
	if _, err := VerifyMetaLeadsSubscription(e.tenantID, "no-such-key", url.Values{"hub.mode": {"subscribe"}, "hub.verify_token": {"no-such-key"}}); err == nil {
		t.Errorf("an unknown key is refused")
	}
	fake.mu.Lock()
	fake.leads = append(fake.leads, metaFakeLead("70004", "Meena S", "+919876505678", "", false, nil))
	fake.mu.Unlock()
	body := []byte(`{"object":"page","entry":[{"id":"` + metaLeadPage + `","time":1765190000,"changes":[{"field":"leadgen","value":{"leadgen_id":"70004","page_id":"` + metaLeadPage + `","form_id":"900100","created_time":1765190000}}]}]}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if _, err := HandleMetaLeadsWebhook(e.tenantID, a.HookKey, body, "sha256=00"); err == nil {
		t.Errorf("a wrong signature is refused")
	}
	if res, err := HandleMetaLeadsWebhook(e.tenantID, a.HookKey, body, sig); err != nil || res.Leads != 1 || res.Added != 1 {
		t.Fatalf("the webhook: %+v %v", res, err)
	}
	if res, err := HandleMetaLeadsWebhook(e.tenantID, a.HookKey, body, sig); err != nil || res.Added != 0 {
		t.Errorf("the same notice again adds nothing: %+v %v", res, err)
	}
	if e.str(`SELECT form_name FROM {s}.crm_lead_ads WHERE meta_lead_id = '70004'`) != "Diwali form" {
		t.Errorf("the webhook's lead keeps its form's name")
	}
	if n, _ := metaLeadPoll(e.schema, a); n != 0 {
		t.Errorf("the look after the webhook: %d new", n)
	}

	// Lead forms off: the webhook's address is refused.
	if _, err := SaveMetaAdAccount(e.tenantID, a.ID, MetaAdAccountInput{AdAccountID: "act_123456789", PageID: metaLeadPage}, "tester"); err != nil {
		t.Fatal(err)
	}
	if _, err := HandleMetaLeadsWebhook(e.tenantID, a.HookKey, body, sig); err == nil {
		t.Errorf("with lead forms off the webhook is refused")
	}
}
