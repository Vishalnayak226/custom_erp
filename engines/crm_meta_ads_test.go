package engines

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

// Items 486.1 / 486.2 / 486.7 against a fake Graph API: connect (refusals,
// duplicate), Test, a paged 90-day pull, Meta's revisions replacing the days
// re-read, rate limits waited out, a refused token, a next-page link to
// another host refused, the report's grains and ratios, and the token never
// leaving the server.

type metaFakeRow struct {
	day, ad, campaign string
	page              int
	spend             string
}

type metaFake struct {
	mu        sync.Mutex
	rows      []metaFakeRow
	fail      map[string]interface{} // an error answer for insights
	badNext   bool
	token     string
	proof     string
	calls     int
	sawSecret bool // the token was seen in an address other than debug_token's
}

func (f *metaFake) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		if r.Header.Get("Authorization") != "Bearer "+f.token {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":190,"message":"Invalid OAuth access token"}}`))
			return
		}
		if strings.Contains(r.URL.RawQuery, f.token) && r.URL.Path != "/"+MetaGraphVersion+"/debug_token" {
			f.sawSecret = true // debug_token's question is the token itself
		}
		if r.URL.Query().Get("appsecret_proof") != f.proof {
			t.Errorf("appsecret_proof %q, want %q", r.URL.Query().Get("appsecret_proof"), f.proof)
		}
		send := func(v interface{}) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case r.URL.Path == "/"+MetaGraphVersion+"/act_123456789":
			send(map[string]interface{}{"name": "Minn Ads", "currency": "INR", "timezone_name": "Asia/Kolkata", "account_status": 1})
		case r.URL.Path == "/"+MetaGraphVersion+"/debug_token":
			if r.URL.Query().Get("input_token") != f.token {
				t.Errorf("debug_token asked about %q", r.URL.Query().Get("input_token"))
			}
			send(map[string]interface{}{"data": map[string]interface{}{"is_valid": true, "expires_at": time.Now().Add(60 * 24 * time.Hour).Unix(),
				"scopes": []string{"ads_read", "business_management"}}})
		case r.URL.Path == "/"+MetaGraphVersion+"/1122334455":
			send(map[string]interface{}{"name": "Minn"})
		case r.URL.Path == "/"+MetaGraphVersion+"/act_123456789/insights":
			if f.fail != nil {
				w.WriteHeader(http.StatusBadRequest)
				send(f.fail)
				return
			}
			var tr struct{ Since, Until string }
			_ = json.Unmarshal([]byte(r.URL.Query().Get("time_range")), &tr)
			if r.URL.Query().Get("level") != "ad" || r.URL.Query().Get("time_increment") != "1" {
				t.Errorf("insights asked %s", r.URL.RawQuery)
			}
			page := 1
			if r.URL.Query().Get("after") != "" {
				page = 2
			}
			data, more := []interface{}{}, false
			for _, row := range f.rows {
				if row.day < tr.Since || row.day > tr.Until {
					continue
				}
				if row.page != page {
					more = more || row.page > page
					continue
				}
				data = append(data, map[string]interface{}{"date_start": row.day, "date_stop": row.day, "ad_id": row.ad, "ad_name": "Ad " + row.ad,
					"adset_id": "AS1", "adset_name": "Set 1", "campaign_id": row.campaign, "campaign_name": "Campaign " + row.campaign, "account_currency": "INR",
					"spend": row.spend, "impressions": "1000", "reach": "800", "clicks": "50", "inline_link_clicks": "40",
					"actions": []map[string]string{{"action_type": "lead", "value": "3"}, {"action_type": "onsite_conversion.lead_grouped", "value": "2"},
						{"action_type": "omni_purchase", "value": "2"}, {"action_type": "purchase", "value": "2"}},
					"action_values": []map[string]string{{"action_type": "omni_purchase", "value": "1500.50"}, {"action_type": "purchase", "value": "1500.50"}}})
			}
			out := map[string]interface{}{"data": data}
			if more {
				next := "http://" + r.Host + r.URL.Path + "?" + r.URL.RawQuery + "&after=CURSOR"
				if f.badNext {
					next = "https://elsewhere.example/" + MetaGraphVersion + "/act_123456789/insights?after=CURSOR"
				}
				out["paging"] = map[string]interface{}{"next": next}
			}
			send(out)
		default:
			w.WriteHeader(http.StatusNotFound)
			send(map[string]interface{}{"error": map[string]interface{}{"code": 803, "message": "unknown path " + r.URL.Path}})
		}
	}
}

func TestMetaAdsConnectTestPullReport(t *testing.T) {
	e := newCRMTestEnv(t)
	if !metaTablesReady(e.schema) {
		t.Skip("the 486.1 migration is not applied to this database (meta_ad_insights missing)")
	}
	token, secret := "EAAGtest"+strings.Repeat("x", 40), "app-secret-1"
	today := time.Now().In(crmLocation(e.schema))
	d1, d2 := today.AddDate(0, 0, -1).Format("2006-01-02"), today.AddDate(0, 0, -40).Format("2006-01-02")
	fake := &metaFake{token: token, proof: metaAppSecretProof(token, secret), rows: []metaFakeRow{
		{day: d1, ad: "A1", campaign: "C1", page: 1, spend: "100.25"},
		{day: d1, ad: "A2", campaign: "C1", page: 2, spend: "50"},
		{day: d2, ad: "A3", campaign: "C2", page: 1, spend: "10"},
	}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	oldBase, oldPrivate := metaGraphBase, outboundAllowPrivate
	metaGraphBase, outboundAllowPrivate = srv.URL, true
	t.Cleanup(func() { metaGraphBase, outboundAllowPrivate = oldBase, oldPrivate })

	code := func(err error) string {
		var ve *ValidationError
		if errors.As(err, &ve) {
			return ve.Code
		}
		return ""
	}
	// Refusals.
	for _, in := range []MetaAdAccountInput{
		{AdAccountID: "abc", AccessToken: token},
		{AdAccountID: "act_123456789"},
		{AdAccountID: "act_123456789", AccessToken: "short"},
		{AdAccountID: "act_123456789", AccessToken: token, PageID: "page"},
		{AdAccountID: "act_123456789", AccessToken: token, GraphVersion: "26"},
	} {
		if _, err := SaveMetaAdAccount(e.tenantID, "", in, "tester"); code(err) != CRMCodeMeta {
			t.Fatalf("save %+v: want %s, got %v", in, CRMCodeMeta, err)
		}
	}
	acct, err := SaveMetaAdAccount(e.tenantID, "", MetaAdAccountInput{AdAccountID: "act_123456789", PageID: "1122334455", AccessToken: token, AppSecret: secret}, "tester")
	if err != nil || acct.AdAccountID != "123456789" || !acct.TokenSet || !acct.AppSecretSet || acct.Status != "Active" {
		t.Fatalf("save: %+v %v", acct, err)
	}
	if _, err := SaveMetaAdAccount(e.tenantID, "", MetaAdAccountInput{AdAccountID: "123456789", AccessToken: token}, "tester"); code(err) != CRMCodeMeta {
		t.Fatalf("a second connection of the same account: %v", err)
	}

	// Test: account, token (expiry, scopes: lead-form ones missing is a note, not a failure), Page.
	res, err := TestMetaAdAccount(e.tenantID, acct.ID, "tester")
	if err != nil || !res.OK || res.Account.Name != "Minn Ads" || res.Account.Currency != "INR" || res.Account.TokenExpiresAt == nil || len(res.Account.Scopes) != 2 {
		t.Fatalf("test: %+v %+v %v", res, res.Account, err)
	}
	if !strings.Contains(res.Checks[2].Detail, "leads_retrieval") || res.Checks[3].Detail != "Minn" {
		t.Fatalf("test checks: %+v", res.Checks)
	}

	// First pull: 90 days, paged; "lead" and "omni_purchase" counted once each.
	a, _ := metaLoadAccount(e.schema, acct.ID)
	pr, err := metaPull(e.schema, a)
	if err != nil || pr.Rows != 3 || pr.From != today.AddDate(0, 0, -89).Format("2006-01-02") {
		t.Fatalf("first pull: %+v %v", pr, err)
	}
	var leads, purchases int
	var value, spend float64
	if err := db.DB.QueryRow(`SELECT leads, purchases, purchase_value, spend FROM `+e.schema+`.meta_ad_insights WHERE ad_id = 'A1'`).Scan(&leads, &purchases, &value, &spend); err != nil ||
		leads != 3 || purchases != 2 || value != 1500.5 || spend != 100.25 {
		t.Fatalf("A1 row: leads %d purchases %d value %v spend %v %v", leads, purchases, value, spend, err)
	}
	a, _ = metaLoadAccount(e.schema, acct.ID)
	if !a.Backfilled || !a.LastPullOK || a.LastPullDay != today.Format("2006-01-02") {
		t.Fatalf("after the first pull: %+v", a)
	}

	// Meta revises yesterday and drops A2: the 7-day re-pull replaces those days; day -40 is not re-read.
	fake.mu.Lock()
	fake.rows = []metaFakeRow{{day: d1, ad: "A1", campaign: "C1", page: 1, spend: "120"}}
	fake.mu.Unlock()
	if pr, err := metaPull(e.schema, a); err != nil || pr.Rows != 1 || pr.From != today.AddDate(0, 0, -6).Format("2006-01-02") {
		t.Fatalf("re-pull: %+v %v", pr, err)
	}
	var n int
	_ = db.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(spend), 0) FROM `+e.schema+`.meta_ad_insights`).Scan(&n, &spend)
	if n != 2 || spend != 130 {
		t.Fatalf("after the re-pull: %d rows, spend %v (want A1 at 120 and A3 at 10)", n, spend)
	}

	// The report: by campaign, and by day and ad (reach shown only there).
	rows, err := RunMetaAdsPerformance(e.tenantID, map[string]string{"by": "Campaign"})
	if err != nil || len(rows) != 2 || rows[0]["campaign"] != "Campaign C1" || rows[0]["spend"] != 120.0 || rows[0]["ctr"] != 5.0 || rows[0]["cost_per_lead"] != 40.0 || rows[0]["roas"] != 12.5 {
		t.Fatalf("by campaign: %v %v", rows, err)
	}
	if rows[0]["reach"] != nil {
		t.Fatalf("reach summed across days: %v", rows[0]["reach"])
	}
	rows, err = RunMetaAdsPerformance(e.tenantID, map[string]string{"by": "Day and ad", "from_date": d1, "to_date": d1})
	if err != nil || len(rows) != 1 || rows[0]["day"] != d1 || rows[0]["reach"] != int64(800) || rows[0]["impressions"] != int64(1000) {
		t.Fatalf("by day and ad: %v %v", rows, err)
	}
	// 491.2: a report's own input is refused as GLOBAL-0002 naming the field, not
	// as the ad account's code.
	if _, err := RunMetaAdsPerformance(e.tenantID, map[string]string{"by": "Region"}); code(err) != "GLOBAL-0002" {
		t.Fatalf("unknown grain: %v", err)
	}

	// Rate limit: waited out quietly, nothing marked failed, next try within the hour.
	fake.mu.Lock()
	fake.fail = map[string]interface{}{"error": map[string]interface{}{"code": 17, "message": "User request limit reached"}}
	fake.mu.Unlock()
	_, _ = db.DB.Exec(`UPDATE `+e.schema+`.meta_ad_accounts SET last_pull_day = NULL WHERE id = $1`, acct.ID)
	a, _ = metaLoadAccount(e.schema, acct.ID)
	if _, err := metaPull(e.schema, a); err == nil {
		t.Fatal("a throttled pull came back without an error")
	}
	a, _ = metaLoadAccount(e.schema, acct.ID)
	if a.NextPullAt == nil || a.LastPullDay != "" || !a.LastPullOK || !strings.Contains(a.LastPullDetail, "Waiting for Meta") {
		t.Fatalf("after a throttle: %+v", a)
	}

	// A next-page link to another host is not followed.
	fake.mu.Lock()
	fake.fail, fake.badNext = nil, true
	fake.rows = []metaFakeRow{{day: d1, ad: "A1", campaign: "C1", page: 1, spend: "1"}, {day: d1, ad: "A2", campaign: "C1", page: 2, spend: "1"}}
	fake.mu.Unlock()
	if _, err := metaPull(e.schema, a); err == nil || !strings.Contains(err.Error(), "another address") {
		t.Fatalf("next link elsewhere: %v", err)
	}
	_ = db.DB.QueryRow(`SELECT COALESCE(SUM(spend), 0) FROM `+e.schema+`.meta_ad_insights WHERE day = $1::date`, d1).Scan(&spend)
	if spend != 120 {
		t.Fatalf("a failed chunk changed its days: spend %v", spend)
	}

	// A refused token: failed for today, in words.
	fake.mu.Lock()
	fake.badNext, fake.token = false, "EAAGother"+strings.Repeat("y", 40)
	fake.mu.Unlock()
	if _, err := metaPull(e.schema, a); err == nil {
		t.Fatal("a refused token came back without an error")
	}
	a, _ = metaLoadAccount(e.schema, acct.ID)
	if a.LastPullOK || a.LastPullDay != today.Format("2006-01-02") || !strings.Contains(a.LastPullDetail, "token") {
		t.Fatalf("after a refused token: %+v", a)
	}

	// The token never leaves the server, and never rides in an address.
	list, err := ListMetaAdAccounts(e.tenantID)
	raw, _ := json.Marshal(list)
	if err != nil || len(list) != 1 || strings.Contains(string(raw), token) || strings.Contains(string(raw), secret) || list[0].Days != 2 {
		t.Fatalf("list: %s %v", raw, err)
	}
	if fake.sawSecret {
		t.Fatal("the token was sent in a URL")
	}

	// Outside production Meta itself is never called (only loopback test doubles are).
	t.Setenv("ENV", "")
	t.Setenv("ERP_ENABLE_EXTERNAL_SIDE_EFFECTS", "")
	metaGraphBase = "https://graph.facebook.com"
	fake.mu.Lock()
	before := fake.calls
	fake.mu.Unlock()
	if _, err := metaPull(e.schema, a); err == nil || err.Error() != outsideCallsDevelopment.reason() {
		t.Fatalf("a pull outside production: %v", err)
	}
	metaGraphBase = srv.URL
	if fake.calls != before {
		t.Fatal("the refused pull still reached a server")
	}

	// Remove the token: off, token gone, results kept.
	acct, err = SaveMetaAdAccount(e.tenantID, acct.ID, MetaAdAccountInput{AdAccountID: "123456789", Forget: true}, "tester")
	if err != nil || acct.TokenSet || acct.AppSecretSet || acct.Status != "Off" {
		t.Fatalf("forget: %+v %v", acct, err)
	}
	if _, err := PullMetaAdAccountNow(e.tenantID, acct.ID, "tester"); code(err) != CRMCodeMeta {
		t.Fatalf("pull without a token: %v", err)
	}
	_ = db.DB.QueryRow(`SELECT COUNT(*) FROM ` + e.schema + `.meta_ad_insights`).Scan(&n)
	if n != 2 {
		t.Fatalf("forgetting the token removed results: %d rows", n)
	}
}

// 486.10: every Meta call has one version to fall back on.
func TestMetaGraphVersionShared(t *testing.T) {
	if !metaVersion.MatchString(MetaGraphVersion) {
		t.Fatalf("MetaGraphVersion %q is not vNN.N", MetaGraphVersion)
	}
	a := &MetaAdAccount{}
	if u := a.graphURL("act_1", nil); !strings.Contains(u, "/"+MetaGraphVersion+"/act_1") {
		t.Fatalf("graph URL %s", u)
	}
}
