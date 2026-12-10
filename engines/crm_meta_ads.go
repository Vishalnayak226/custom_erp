package engines

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"wholeops_erp/db"
)

// Items 486.1 / 486.2 / 486.7 / 486.10 - Meta ads (ask 486).
//
// A client connects its own Meta ad account: it makes a system user in its
// Business Manager, gives it the ad account (and its Page), and pastes the
// system user's access token here (decided 2026-12-07: the client's own token,
// so no Meta app review is needed). The token is encrypted with the channel
// credential keyring and never returned. Test reads the account, the token's
// expiry and permissions, and the Page.
//
// Every night (after 04:00 in the client's CRM time zone) the CRM worker pulls
// Meta's results per ad per day: 90 days the first time, then the last 7
// days, because Meta revises recent figures. A pull replaces the days it read.
// When Meta asks us to slow down, the pull waits an hour and tries again -
// nothing is shown as an error for that. Plain HTTPS, no Meta library
// (Article 1). Nothing is sent to Meta but the token and the questions asked:
// sending customer data back (486.9) was decided "not now".

// MetaGraphVersion is the Graph API version every Meta call uses when its
// connection names none (486.10): the ad results, and the WhatsApp sender, its
// readiness check and its template sync. Meta removes a version about two
// years after it ships; v26.0 shipped on 2026-07-29.
const MetaGraphVersion = "v26.0"

// CRMCodeMeta is the error code for a Meta connection refused or failing.
const CRMCodeMeta = "CRMPLT-1135"

// metaGraphBase is Meta's Graph API; tests point it at a fake server.
var metaGraphBase = "https://graph.facebook.com"

var metaHTTPClient = newOutboundClient(60*time.Second, false)

const (
	metaPullHour     = 4  // the nightly pull starts after this hour, client time
	metaBackfillDays = 90 // the first pull
	metaRepullDays   = 7  // every later pull
	metaChunkDays    = 7  // days asked for in one request series
	metaMaxPages     = 400
)

// metaNeededScopes: ads_read for the results; the rest for lead forms (486.4).
var metaNeededScopes = []struct{ Scope, For string }{
	{"ads_read", "ad results"},
	{"leads_retrieval", "lead forms"},
	{"pages_manage_metadata", "lead forms"},
	{"pages_read_engagement", "lead forms"},
}

var (
	metaDigits  = regexp.MustCompile(`^[0-9]{5,20}$`)
	metaVersion = regexp.MustCompile(`^v[0-9]{2}\.[0-9]$`)
)

// MetaAdAccount is a connected ad account as the screen sees it.
type MetaAdAccount struct {
	ID             string     `json:"id"`
	AdAccountID    string     `json:"ad_account_id"`
	PageID         string     `json:"page_id"`
	Name           string     `json:"name"`
	Currency       string     `json:"currency"`
	TimeZone       string     `json:"time_zone"`
	GraphVersion   string     `json:"graph_version"`
	Status         string     `json:"status"`
	TokenSet       bool       `json:"token_set"`
	AppSecretSet   bool       `json:"app_secret_set"`
	TokenExpiresAt *time.Time `json:"token_expires_at,omitempty"`
	Scopes         []string   `json:"scopes"`
	LastTestAt     *time.Time `json:"last_test_at,omitempty"`
	LastTestOK     bool       `json:"last_test_ok"`
	LastTestDetail string     `json:"last_test_detail"`
	LastPullAt     *time.Time `json:"last_pull_at,omitempty"`
	LastPullDay    string     `json:"last_pull_day,omitempty"`
	LastPullOK     bool       `json:"last_pull_ok"`
	LastPullDetail string     `json:"last_pull_detail"`
	NextPullAt     *time.Time `json:"next_pull_at,omitempty"`
	Backfilled     bool       `json:"backfilled"`
	Pulling        bool       `json:"pulling"`
	Days           int        `json:"days"`      // days with results held
	Spend30        float64    `json:"spend_30d"` // spend in the last 30 days
	UpdatedAt      time.Time  `json:"updated_at"`
	// 486.4: the Page's lead forms become CRM leads.
	LeadForms     bool       `json:"lead_forms"`
	HookKey       string     `json:"hook_key"` // the webhook address's key, also its verify token
	LeadsPolledAt *time.Time `json:"leads_polled_at,omitempty"`
	LeadsOK       bool       `json:"leads_ok"`
	LeadsDetail   string     `json:"leads_detail"`
	Leads30       int        `json:"leads_30d"` // leads in the last 30 days

	secret map[string]string
	schema string // the client, for the outside-call gate
}

// MetaAdAccountInput is a save from the Meta screen. A blank token or app
// secret keeps the one saved; Forget removes both and switches the account off
// (its results stay).
type MetaAdAccountInput struct {
	AdAccountID  string `json:"ad_account_id"`
	PageID       string `json:"page_id"`
	GraphVersion string `json:"graph_version"`
	Status       string `json:"status"`
	AccessToken  string `json:"access_token"`
	AppSecret    string `json:"app_secret"`
	Forget       bool   `json:"forget"`
	LeadForms    bool   `json:"lead_forms"` // 486.4
}

// MetaCheck is one line of a Test.
type MetaCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// MetaTestResult is what Test found.
type MetaTestResult struct {
	OK      bool           `json:"ok"`
	Checks  []MetaCheck    `json:"checks"`
	Account *MetaAdAccount `json:"account"`
}

func (a *MetaAdAccount) version() string {
	if a.GraphVersion != "" {
		return a.GraphVersion
	}
	return MetaGraphVersion
}

// metaTablesReady: both database updates have run (486.1's tables and 486.4's
// columns and crm_lead_ads ship together).
func metaTablesReady(schema string) bool {
	var ok bool
	_ = db.DB.QueryRow(`SELECT to_regclass($1) IS NOT NULL AND to_regclass($2) IS NOT NULL`, schema+".meta_ad_insights", schema+".crm_lead_ads").Scan(&ok)
	return ok
}

func metaSchema(tenantID string) (string, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return "", err
	}
	if !metaTablesReady(schema) {
		return "", crmErr(CRMCodeMeta, "Meta ads are not set up on this server yet (its database update has not run)")
	}
	return schema, nil
}

// --- saving and listing ----------------------------------------------------------

// SaveMetaAdAccount connects (id "") or changes an ad account.
func SaveMetaAdAccount(tenantID, id string, in MetaAdAccountInput, actor string) (*MetaAdAccount, error) {
	schema, err := metaSchema(tenantID)
	if err != nil {
		return nil, err
	}
	acct := strings.TrimPrefix(strings.TrimSpace(in.AdAccountID), "act_")
	if !metaDigits.MatchString(acct) {
		return nil, crmErr(CRMCodeMeta, "the ad account ID is the number Ads Manager shows (act_ in front is optional)")
	}
	page := strings.TrimSpace(in.PageID)
	if page != "" && !metaDigits.MatchString(page) {
		return nil, crmErr(CRMCodeMeta, "the Page ID is a number (Page > About > Page transparency)")
	}
	ver := strings.TrimSpace(in.GraphVersion)
	if ver != "" && !metaVersion.MatchString(ver) {
		return nil, crmErr(CRMCodeMeta, "the API version looks like %s, or leave it blank", MetaGraphVersion)
	}
	status := "Active"
	if strings.EqualFold(in.Status, "Off") || strings.EqualFold(in.Status, "Inactive") || in.Forget {
		status = "Off"
	}
	token, appSecret := strings.TrimSpace(in.AccessToken), strings.TrimSpace(in.AppSecret)
	if token != "" && (len(token) < 20 || len(token) > 2048 || strings.ContainsAny(token, " \t\r\n")) {
		return nil, crmErr(CRMCodeMeta, "that does not look like an access token - copy it again from Business Manager")
	}
	secret := map[string]string{}
	oldAcct := ""
	if id != "" {
		cur, err := metaLoadAccount(schema, id)
		if err != nil {
			return nil, err
		}
		secret, oldAcct = cur.secret, cur.AdAccountID
	}
	if in.Forget {
		secret = map[string]string{}
	}
	if token != "" {
		secret["access_token"] = token
	}
	if appSecret != "" {
		secret["app_secret"] = appSecret
	}
	if !in.Forget && secret["access_token"] == "" {
		return nil, crmErr(CRMCodeMeta, "paste the system user's access token")
	}
	leadForms := in.LeadForms && !in.Forget
	if leadForms && page == "" {
		return nil, crmErr(CRMCodeMeta, "lead forms need the Page ID - the forms belong to the Page")
	}
	hookKey, err := crmToken(18) // kept only where the account has none yet
	if err != nil {
		return nil, err
	}
	var enc []byte
	if len(secret) > 0 {
		if enc, err = encryptChannelCredential(secret); err != nil {
			return nil, err
		}
	}
	// A new token or account is pulled at the next worker pass, not tomorrow.
	repull := token != "" || acct != oldAcct
	if id == "" {
		id = NewDocID("META")
		_, err = db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.meta_ad_accounts (id, ad_account_id, page_id, graph_version, secret, status, created_by, lead_forms, hook_key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, schema), id, acct, page, ver, enc, status, actor, leadForms, hookKey)
	} else {
		_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.meta_ad_accounts SET ad_account_id = $2, page_id = $3, graph_version = $4, secret = $5, status = $6,
			last_pull_day = CASE WHEN $7 THEN NULL ELSE last_pull_day END, next_pull_at = CASE WHEN $7 THEN NULL ELSE next_pull_at END,
			last_test_ok = CASE WHEN $7 THEN FALSE ELSE last_test_ok END, lead_forms = $8,
			hook_key = CASE WHEN hook_key = '' THEN $9 ELSE hook_key END,
			leads_polled_at = CASE WHEN $8 AND NOT lead_forms THEN NULL ELSE leads_polled_at END, updated_at = NOW() WHERE id = $1`, schema),
			id, acct, page, ver, enc, status, repull, leadForms, hookKey)
	}
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, crmErr(CRMCodeMeta, "ad account %s is already connected - open it in the list", acct)
		}
		return nil, err
	}
	what := "saved"
	if in.Forget {
		what = "token removed"
	}
	LogAuditEvent(tenantID, actor, "META_AD_ACCOUNT_SAVED", "SUCCESS", fmt.Sprintf("act_%s (%s) %s, %s", acct, id, status, what))
	return metaLoadAccount(schema, id)
}

const metaAccountCols = `id, ad_account_id, page_id, name, currency, time_zone, graph_version, secret, status, token_expires_at, scopes,
	last_test_at, last_test_ok, last_test_detail, last_pull_at, COALESCE(to_char(last_pull_day, 'YYYY-MM-DD'), ''), last_pull_ok, last_pull_detail,
	next_pull_at, backfilled, updated_at, lead_forms, hook_key, leads_polled_at, leads_ok, leads_detail`

func metaScanAccount(sc interface{ Scan(...interface{}) error }, schema string) (*MetaAdAccount, error) {
	var a MetaAdAccount
	var enc []byte
	var scopes string
	var expires, tested, pulled, next, leadsPolled sql.NullTime
	if err := sc.Scan(&a.ID, &a.AdAccountID, &a.PageID, &a.Name, &a.Currency, &a.TimeZone, &a.GraphVersion, &enc, &a.Status, &expires, &scopes,
		&tested, &a.LastTestOK, &a.LastTestDetail, &pulled, &a.LastPullDay, &a.LastPullOK, &a.LastPullDetail, &next, &a.Backfilled, &a.UpdatedAt,
		&a.LeadForms, &a.HookKey, &leadsPolled, &a.LeadsOK, &a.LeadsDetail); err != nil {
		return nil, err
	}
	a.secret = map[string]string{}
	if len(enc) > 0 {
		sec, err := decryptChannelCredential(enc)
		if err != nil {
			return nil, err
		}
		a.secret = sec
	}
	a.TokenSet, a.AppSecretSet = a.secret["access_token"] != "", a.secret["app_secret"] != ""
	a.Scopes = []string{}
	for _, s := range strings.Split(scopes, ",") {
		if s = strings.TrimSpace(s); s != "" {
			a.Scopes = append(a.Scopes, s)
		}
	}
	for _, p := range []struct {
		src sql.NullTime
		dst **time.Time
	}{{expires, &a.TokenExpiresAt}, {tested, &a.LastTestAt}, {pulled, &a.LastPullAt}, {next, &a.NextPullAt}, {leadsPolled, &a.LeadsPolledAt}} {
		if p.src.Valid {
			t := p.src.Time
			*p.dst = &t
		}
	}
	_, a.Pulling = metaPullsRunning.Load(schema + "|" + a.ID)
	a.schema = schema
	return &a, nil
}

func metaLoadAccount(schema, id string) (*MetaAdAccount, error) {
	a, err := metaScanAccount(db.DB.QueryRow(fmt.Sprintf(`SELECT %s FROM %s.meta_ad_accounts WHERE id = $1`, metaAccountCols, schema), id), schema)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, crmNotFound("Meta ad account", id)
	}
	return a, err
}

// ListMetaAdAccounts lists the connected ad accounts with what each holds.
func ListMetaAdAccounts(tenantID string) ([]MetaAdAccount, error) {
	schema, err := metaSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT %s FROM %s.meta_ad_accounts ORDER BY created_at`, metaAccountCols, schema))
	if err != nil {
		return nil, err
	}
	out := []MetaAdAccount{}
	for rows.Next() {
		a, err := metaScanAccount(rows, schema)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	since := time.Now().In(crmLocation(schema)).AddDate(0, 0, -29).Format("2006-01-02")
	for i := range out {
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(DISTINCT day), COALESCE(SUM(spend) FILTER (WHERE day >= $2::date), 0) FROM %s.meta_ad_insights WHERE ad_account_id = $1`, schema),
			out[i].AdAccountID, since).Scan(&out[i].Days, &out[i].Spend30)
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.crm_lead_ads WHERE ad_account_id = $1 AND created_at >= public.erp_day_start($2::date)`, schema), // the client's day, not the server's
			out[i].AdAccountID, since).Scan(&out[i].Leads30)
	}
	return out, nil
}

// --- talking to Meta ------------------------------------------------------------

// metaGraphError is an error answer from the Graph API.
type metaGraphError struct {
	Status  int
	Code    int
	Subcode int
	Message string
}

func (e *metaGraphError) Error() string {
	if e.Code != 0 {
		return fmt.Sprintf("Meta said (%d): %s", e.Code, e.Message)
	}
	return fmt.Sprintf("Meta answered HTTP %d: %s", e.Status, e.Message)
}

// throttled: Meta's rate limits (app, user, ad account, ads insights).
func (e *metaGraphError) throttled() bool {
	switch {
	case e.Status == http.StatusTooManyRequests, e.Code == 4, e.Code == 17, e.Code == 32, e.Code == 341, e.Code == 613:
		return true
	case e.Code >= 80000 && e.Code <= 80014:
		return true
	}
	return false
}

// tokenRefused: the token expired, was removed, or lacks a permission.
func (e *metaGraphError) tokenRefused() bool {
	return e.Code == 190 || e.Code == 102 || e.Code == 10 || (e.Code >= 200 && e.Code <= 299)
}

func metaAppSecretProof(token, appSecret string) string {
	m := hmac.New(sha256.New, []byte(appSecret))
	m.Write([]byte(token))
	return hex.EncodeToString(m.Sum(nil))
}

func (a *MetaAdAccount) graphURL(path string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	return strings.TrimRight(metaGraphBase, "/") + "/" + a.version() + "/" + strings.TrimLeft(path, "/") + "?" + q.Encode()
}

// metaGet asks the Graph API. The token goes in the Authorization header, never
// in the address; with an app secret saved, appsecret_proof is added. Only
// Meta's own address is ever called (a next-page link elsewhere is refused).
// The one exception to "never in the address" is debug_token, whose question
// is the token itself (input_token), sent to Meta over HTTPS only.
func metaGet(ctx context.Context, a *MetaAdAccount, rawURL string) (map[string]interface{}, error) {
	return metaGetAs(ctx, a, a.secret["access_token"], rawURL)
}

// metaGetAs is metaGet with another of the client's tokens: its Page's, for
// the Page's lead forms (486.4).
func metaGetAs(ctx context.Context, a *MetaAdAccount, token, rawURL string) (map[string]interface{}, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	base, _ := url.Parse(metaGraphBase)
	if u.Scheme != base.Scheme || u.Host != base.Host {
		return nil, fmt.Errorf("Meta gave a link to another address (%s) - not followed", u.Host)
	}
	// Reads only: refused in a sandbox client and, outside production, for any
	// address but loopback; under the emergency switch reads still go (49.8.7).
	if why := outsideCallRefusal(a.schema, http.MethodGet, u.String()); why != "" {
		return nil, errors.New(why)
	}
	q := u.Query()
	q.Del("access_token")
	if s := a.secret["app_secret"]; s != "" && q.Get("appsecret_proof") == "" {
		q.Set("appsecret_proof", metaAppSecretProof(token, s))
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := metaHTTPClient.Do(req)
	if err != nil {
		// Without the address: debug_token's carries the token, and this text is saved and shown.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("Meta not reached: %v", err)
	}
	defer resp.Body.Close()
	raw, err := readOutboundBody(resp.Body, 16<<20)
	if err != nil {
		return nil, err
	}
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		if resp.StatusCode >= 400 {
			return nil, &metaGraphError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
		}
		return nil, fmt.Errorf("Meta's answer is not JSON: %v", err)
	}
	if e, ok := m["error"].(map[string]interface{}); ok || resp.StatusCode >= 400 {
		ge := &metaGraphError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode)}
		if e != nil {
			ge.Code = int(crmNum(e["code"]))
			ge.Subcode = int(crmNum(e["error_subcode"]))
			if msg := crmString(e["message"]); msg != "" {
				ge.Message = msg
			}
		}
		return nil, ge
	}
	return m, nil
}

func crmNum(v interface{}) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int64: // SUM of an integer column
		return float64(t)
	case int:
		return float64(t)
	case int32:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	case json.Number:
		f, _ := t.Float64()
		return f
	}
	return 0
}

// metaPlain turns a Graph error into words for the screen.
func metaPlain(err error) string {
	var ge *metaGraphError
	if errors.As(err, &ge) {
		switch {
		case ge.throttled():
			return "Meta asked us to slow down"
		case ge.Code == 190:
			return "Meta refused the token (expired or removed) - paste a new one"
		case ge.Code == 100 && ge.Subcode == 33:
			return "Meta does not show this ID to this token - check the ID and that the system user was given it"
		case ge.tokenRefused():
			return "the token lacks a permission Meta needs here: " + ge.Message
		}
		return ge.Error()
	}
	return err.Error()
}

// TestMetaAdAccount asks Meta about the account, the token and the Page, and
// keeps what it learnt.
func TestMetaAdAccount(tenantID, id, actor string) (*MetaTestResult, error) {
	schema, err := metaSchema(tenantID)
	if err != nil {
		return nil, err
	}
	a, err := metaLoadAccount(schema, id)
	if err != nil {
		return nil, err
	}
	if !a.TokenSet {
		return nil, crmErr(CRMCodeMeta, "save the access token first")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	res := &MetaTestResult{OK: true}
	add := func(name string, ok bool, detail string) {
		res.Checks = append(res.Checks, MetaCheck{Name: name, OK: ok, Detail: detail})
		res.OK = res.OK && ok
	}

	name, currency, zone := a.Name, a.Currency, a.TimeZone
	m, err := metaGet(ctx, a, a.graphURL("act_"+a.AdAccountID, url.Values{"fields": {"name,currency,timezone_name,account_status"}}))
	if err != nil {
		add("Ad account", false, metaPlain(err))
	} else {
		name, currency, zone = crmString(m["name"]), crmString(m["currency"]), crmString(m["timezone_name"])
		st := int(crmNum(m["account_status"]))
		states := map[int]string{1: "active", 2: "disabled", 3: "unsettled (a payment is due)", 7: "under Meta's risk review", 8: "pending settlement", 9: "in grace period", 100: "pending closure", 101: "closed"}
		detail := fmt.Sprintf("%s, %s, %s, %s", name, currency, zone, firstNonEmpty(states[st], fmt.Sprintf("status %d", st)))
		// A disabled or closed account still has results to read; it is shown, not refused.
		add("Ad account", true, detail)
	}

	var expires *time.Time
	var scopes []string
	if m, err := metaGet(ctx, a, a.graphURL("debug_token", url.Values{"input_token": {a.secret["access_token"]}})); err == nil {
		d, _ := m["data"].(map[string]interface{})
		if d != nil && d["is_valid"] == false {
			add("Token", false, "Meta says the token is not valid - make a new one")
		} else {
			if exp := int64(crmNum(d["expires_at"])); exp > 0 {
				t := time.Unix(exp, 0)
				expires = &t
			}
			for _, s := range asList(d["scopes"]) {
				scopes = append(scopes, crmString(s))
			}
			if expires != nil {
				add("Token", time.Until(*expires) > 7*24*time.Hour, "expires "+expires.In(crmLocation(schema)).Format("2 Jan 2006"))
			} else {
				add("Token", true, "never expires")
			}
		}
	} else if m, err2 := metaGet(ctx, a, a.graphURL("me/permissions", nil)); err2 == nil {
		for _, p := range asList(m["data"]) {
			pm, _ := p.(map[string]interface{})
			if pm != nil && crmString(pm["status"]) == "granted" {
				scopes = append(scopes, crmString(pm["permission"]))
			}
		}
		add("Token", true, "accepted (Meta did not say when it expires)")
	} else {
		add("Token", false, metaPlain(err2))
	}
	if scopes != nil {
		have := map[string]bool{}
		for _, s := range scopes {
			have[s] = true
		}
		var missing []string
		adsOK := true
		for _, n := range metaNeededScopes {
			if !have[n.Scope] {
				missing = append(missing, n.Scope+" ("+n.For+")")
				adsOK = adsOK && n.Scope != "ads_read"
			}
		}
		if len(missing) == 0 {
			add("Permissions", true, "all there")
		} else {
			add("Permissions", adsOK, "missing: "+strings.Join(missing, ", "))
		}
	}

	if a.PageID != "" {
		if m, err := metaGet(ctx, a, a.graphURL(a.PageID, url.Values{"fields": {"name"}})); err != nil {
			add("Page", false, metaPlain(err))
		} else {
			add("Page", true, crmString(m["name"]))
		}
	}

	detail := make([]string, 0, len(res.Checks))
	for _, c := range res.Checks {
		if !c.OK {
			detail = append(detail, c.Name+": "+c.Detail)
		}
	}
	var exp interface{}
	if expires != nil {
		exp = expires.UTC().Format("2006-01-02 15:04:05")
	}
	_, err = db.DB.Exec(fmt.Sprintf(`UPDATE %s.meta_ad_accounts SET name = $2, currency = $3, time_zone = $4, token_expires_at = ($5::timestamp AT TIME ZONE 'UTC') AT TIME ZONE current_setting('TimeZone'),
		scopes = $6, last_test_at = NOW(), last_test_ok = $7, last_test_detail = $8, updated_at = NOW() WHERE id = $1`, schema),
		id, name, currency, zone, exp, strings.Join(scopes, ","), res.OK, strings.Join(detail, "; "))
	if err != nil {
		return nil, err
	}
	LogAuditEvent(tenantID, actor, "META_AD_ACCOUNT_TESTED", map[bool]string{true: "SUCCESS", false: "FAILURE"}[res.OK], fmt.Sprintf("act_%s (%s)", a.AdAccountID, id))
	res.Account, err = metaLoadAccount(schema, id)
	return res, err
}

func asList(v interface{}) []interface{} {
	l, _ := v.([]interface{})
	return l
}

// --- pulling results -------------------------------------------------------------

const metaInsightFields = "date_start,ad_id,ad_name,adset_id,adset_name,campaign_id,campaign_name,account_currency,spend,impressions,reach,clicks,inline_link_clicks,actions,action_values"

// Meta counts a lead or a purchase under several action types; the first one
// present is taken, so nothing is counted twice ("lead" and "omni_purchase"
// already add up the on-Facebook and website ones).
var (
	metaLeadActions     = []string{"lead", "onsite_conversion.lead_grouped", "leadgen_grouped", "offsite_conversion.fb_pixel_lead"}
	metaPurchaseActions = []string{"omni_purchase", "purchase", "offsite_conversion.fb_pixel_purchase", "onsite_web_purchase"}
)

type metaInsightRow struct {
	Day                               string
	AdID, AdName, AdsetID, AdsetName  string
	CampaignID, CampaignName          string
	Currency                          string
	Spend, PurchaseValue              float64
	Impressions, Reach, Clicks, Links int64
	Leads, Purchases                  int64
}

func metaAction(list interface{}, types []string) float64 {
	byType := map[string]float64{}
	for _, x := range asList(list) {
		if m, ok := x.(map[string]interface{}); ok {
			byType[crmString(m["action_type"])] = crmNum(m["value"])
		}
	}
	for _, t := range types {
		if v, ok := byType[t]; ok {
			return v
		}
	}
	return 0
}

func metaParseInsight(m map[string]interface{}) (metaInsightRow, bool) {
	r := metaInsightRow{Day: crmString(m["date_start"]), AdID: crmString(m["ad_id"]), AdName: crmString(m["ad_name"]),
		AdsetID: crmString(m["adset_id"]), AdsetName: crmString(m["adset_name"]), CampaignID: crmString(m["campaign_id"]),
		CampaignName: crmString(m["campaign_name"]), Currency: crmString(m["account_currency"])}
	if _, err := time.Parse("2006-01-02", r.Day); err != nil || r.AdID == "" {
		return r, false
	}
	r.Spend = math.Round(crmNum(m["spend"])*100) / 100
	r.Impressions, r.Reach = int64(crmNum(m["impressions"])), int64(crmNum(m["reach"]))
	r.Clicks, r.Links = int64(crmNum(m["clicks"])), int64(crmNum(m["inline_link_clicks"]))
	r.Leads = int64(math.Round(metaAction(m["actions"], metaLeadActions)))
	r.Purchases = int64(math.Round(metaAction(m["actions"], metaPurchaseActions)))
	r.PurchaseValue = math.Round(metaAction(m["action_values"], metaPurchaseActions)*100) / 100
	return r, true
}

// metaFetchInsights reads every ad's results per day for since..until, all pages.
func metaFetchInsights(ctx context.Context, a *MetaAdAccount, since, until string) ([]metaInsightRow, error) {
	tr, _ := json.Marshal(map[string]string{"since": since, "until": until})
	next := a.graphURL("act_"+a.AdAccountID+"/insights", url.Values{
		"level": {"ad"}, "time_increment": {"1"}, "time_range": {string(tr)}, "fields": {metaInsightFields},
		"limit": {"500"}, "use_unified_attribution_setting": {"true"},
	})
	var out []metaInsightRow
	for page := 0; next != ""; page++ {
		if page >= metaMaxPages {
			return nil, fmt.Errorf("more than %d pages of results for %s to %s - stopped", metaMaxPages, since, until)
		}
		m, err := metaGet(ctx, a, next)
		if err != nil {
			return nil, err
		}
		for _, x := range asList(m["data"]) {
			if row, ok := x.(map[string]interface{}); ok {
				if r, ok := metaParseInsight(row); ok {
					out = append(out, r)
				}
			}
		}
		next = ""
		if p, ok := m["paging"].(map[string]interface{}); ok {
			next = crmString(p["next"])
		}
	}
	return out, nil
}

// metaStoreDays replaces the results of since..until with rows, in one
// transaction (a failed page leaves the days as they were).
func metaStoreDays(schema, acct, since, until string, rows []metaInsightRow) error {
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(fmt.Sprintf(`DELETE FROM %s.meta_ad_insights WHERE ad_account_id = $1 AND day BETWEEN $2::date AND $3::date`, schema), acct, since, until); err != nil {
		return err
	}
	stmt, err := tx.Prepare(fmt.Sprintf(`INSERT INTO %s.meta_ad_insights (ad_account_id, day, ad_id, ad_name, adset_id, adset_name, campaign_id, campaign_name, currency,
		spend, impressions, reach, clicks, link_clicks, leads, purchases, purchase_value, pulled_at)
		VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, NOW())
		ON CONFLICT (ad_account_id, day, ad_id) DO UPDATE SET ad_name = EXCLUDED.ad_name, adset_id = EXCLUDED.adset_id, adset_name = EXCLUDED.adset_name,
		campaign_id = EXCLUDED.campaign_id, campaign_name = EXCLUDED.campaign_name, currency = EXCLUDED.currency, spend = EXCLUDED.spend,
		impressions = EXCLUDED.impressions, reach = EXCLUDED.reach, clicks = EXCLUDED.clicks, link_clicks = EXCLUDED.link_clicks,
		leads = EXCLUDED.leads, purchases = EXCLUDED.purchases, purchase_value = EXCLUDED.purchase_value, pulled_at = NOW()`, schema))
	if err != nil {
		return err
	}
	defer stmt.Close()
	cut := func(s string) string {
		if r := []rune(s); len(r) > 400 {
			return string(r[:400])
		}
		return s
	}
	for _, r := range rows {
		if _, err := stmt.Exec(acct, r.Day, r.AdID, cut(r.AdName), r.AdsetID, cut(r.AdsetName), r.CampaignID, cut(r.CampaignName), r.Currency,
			r.Spend, r.Impressions, r.Reach, r.Clicks, r.Links, r.Leads, r.Purchases, r.PurchaseValue); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MetaPullResult is one pull's outcome.
type MetaPullResult struct {
	From, To string
	Rows     int
}

var metaPullsRunning sync.Map // schema|account id -> true

// metaPull reads the account's days from Meta and records the outcome on the
// account. The first pull reads 90 days, later ones the last 7.
func metaPull(schema string, a *MetaAdAccount) (*MetaPullResult, error) {
	today := time.Now().In(crmLocation(schema))
	days := metaRepullDays
	if !a.Backfilled {
		days = metaBackfillDays
	}
	start := today.AddDate(0, 0, -(days - 1))
	res := &MetaPullResult{From: start.Format("2006-01-02"), To: today.Format("2006-01-02")}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	var err error
	for from := start; !from.After(today) && err == nil; from = from.AddDate(0, 0, metaChunkDays) {
		to := from.AddDate(0, 0, metaChunkDays-1)
		if to.After(today) {
			to = today
		}
		f, t := from.Format("2006-01-02"), to.Format("2006-01-02")
		var rows []metaInsightRow
		if rows, err = metaFetchInsights(ctx, a, f, t); err == nil {
			if err = metaStoreDays(schema, a.AdAccountID, f, t, rows); err == nil {
				res.Rows += len(rows)
			}
		}
	}
	q := fmt.Sprintf(`UPDATE %s.meta_ad_accounts SET last_pull_at = NOW(), updated_at = NOW(), `, schema)
	var ge *metaGraphError
	switch {
	case err == nil:
		_, _ = db.DB.Exec(q+`last_pull_day = $2::date, last_pull_ok = TRUE, last_pull_detail = $3, next_pull_at = NULL, backfilled = TRUE WHERE id = $1`,
			a.ID, res.To, fmt.Sprintf("%d results, %s to %s", res.Rows, res.From, res.To))
	case errors.As(err, &ge) && ge.throttled():
		// Waited out quietly: the days already read stay, the rest come in an hour.
		_, _ = db.DB.Exec(q+`next_pull_at = NOW() + INTERVAL '1 hour', last_pull_detail = 'Waiting for Meta - next try within the hour' WHERE id = $1`, a.ID)
	default:
		// Tried once today; tomorrow's pull reads these days again.
		_, _ = db.DB.Exec(q+`last_pull_day = $2::date, last_pull_ok = FALSE, last_pull_detail = $3, next_pull_at = NULL WHERE id = $1`,
			a.ID, res.To, metaPlain(err))
		log.Printf("[META] %s act_%s: pull failed: %v", schema, a.AdAccountID, err)
	}
	return res, err
}

// metaRunPullOnce runs one pull unless one is already running for the account.
func metaRunPullOnce(schema, id string) bool {
	key := schema + "|" + id
	if _, busy := metaPullsRunning.LoadOrStore(key, true); busy {
		return false
	}
	go func() {
		defer metaPullsRunning.Delete(key)
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[META] pull panicked in %s: %v", schema, r)
			}
		}()
		a, err := metaLoadAccount(schema, id)
		if err != nil || !a.TokenSet {
			return
		}
		_, _ = metaPull(schema, a)
	}()
	return true
}

// PullMetaAdAccountNow starts a pull in the background ("Pull now"); the list
// shows it running and then its outcome.
func PullMetaAdAccountNow(tenantID, id, actor string) (*MetaAdAccount, error) {
	schema, err := metaSchema(tenantID)
	if err != nil {
		return nil, err
	}
	a, err := metaLoadAccount(schema, id)
	if err != nil {
		return nil, err
	}
	if !a.TokenSet {
		return nil, crmErr(CRMCodeMeta, "save the access token first")
	}
	if metaRunPullOnce(schema, id) {
		LogAuditEvent(tenantID, actor, "META_AD_PULL_STARTED", "SUCCESS", fmt.Sprintf("act_%s (%s)", a.AdAccountID, id))
	}
	a.Pulling = true
	return a, nil
}

var metaTickChecked sync.Map // schema -> time of the last look

func init() {
	registerCRMTick("meta ads", crmMetaAdsTick)
}

// crmMetaAdsTick starts the nightly pull of every active account not yet
// pulled today (after 04:00 client time), and a waited-out pull when its hour
// is up. It looks at most every five minutes per client.
func crmMetaAdsTick(schema string) {
	if last, ok := metaTickChecked.Load(schema); ok && time.Since(last.(time.Time)) < 5*time.Minute {
		return
	}
	metaTickChecked.Store(schema, time.Now())
	if !metaTablesReady(schema) {
		return
	}
	now := time.Now().In(crmLocation(schema))
	if now.Hour() < metaPullHour {
		return
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.meta_ad_accounts WHERE status = 'Active' AND secret IS NOT NULL
		AND (last_pull_day IS NULL OR last_pull_day < $1::date) AND (next_pull_at IS NULL OR next_pull_at <= NOW())`, schema), now.Format("2006-01-02"))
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
		metaRunPullOnce(schema, id)
	}
}

// --- the report (486.7) -------------------------------------------------------------

var metaReportGrains = map[string]struct{ sel, group string }{
	"campaign": {"'' AS day, MAX(campaign_name) AS campaign, '' AS adset, '' AS ad, NULL::bigint AS reach", "campaign_id, currency"},
	"adset":    {"'' AS day, MAX(campaign_name) AS campaign, MAX(adset_name) AS adset, '' AS ad, NULL::bigint AS reach", "campaign_id, adset_id, currency"},
	"ad":       {"'' AS day, MAX(campaign_name) AS campaign, MAX(adset_name) AS adset, MAX(ad_name) AS ad, NULL::bigint AS reach", "campaign_id, adset_id, ad_id, currency"},
	"day":      {"to_char(day, 'YYYY-MM-DD') AS day, '' AS campaign, '' AS adset, '' AS ad, NULL::bigint AS reach", "day, currency"},
	// Reach is people, not a count that adds up: shown only per ad per day.
	"day_ad": {"to_char(day, 'YYYY-MM-DD') AS day, MAX(campaign_name) AS campaign, MAX(adset_name) AS adset, MAX(ad_name) AS ad, SUM(reach) AS reach", "day, campaign_id, adset_id, ad_id, currency"},
}

func metaRatio(a, b, scale float64) interface{} {
	if b == 0 {
		return nil
	}
	return math.Round(a/b*scale*100) / 100
}

// RunMetaAdsPerformance is the Meta Ads Performance report's query.
func RunMetaAdsPerformance(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
	schema, err := crmSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if !metaTablesReady(schema) {
		return []map[string]interface{}{}, nil
	}
	// "Show by" comes as its label (Campaign, Ad set, Ad, Day, Day and ad).
	by := strings.NewReplacer(" and ", "_", " ", "").Replace(strings.ToLower(strings.TrimSpace(params["by"])))
	if by == "" {
		by = "campaign"
	}
	g, ok := metaReportGrains[by]
	if !ok {
		return nil, crmReportInputErr("Show by", "Show by must be Campaign, Ad set, Ad, Day or Day and ad.") // 491.2
	}
	where, args := "", []interface{}{}
	for _, p := range []struct{ key, op string }{{"from_date", ">="}, {"to_date", "<="}} {
		if v := strings.TrimSpace(params[p.key]); v != "" {
			if _, err := time.Parse("2006-01-02", v); err != nil {
				label := map[string]string{"from_date": "From", "to_date": "To"}[p.key]
				return nil, crmReportInputErr(label, label+" must be a date like 2026-11-29.") // 491.2
			}
			args = append(args, v)
			where += fmt.Sprintf(" AND day %s $%d::date", p.op, len(args))
		}
	}
	if v := strings.TrimSpace(params["campaign"]); v != "" {
		args = append(args, "%"+strings.ToLower(v)+"%")
		where += fmt.Sprintf(" AND LOWER(campaign_name) LIKE $%d", len(args))
	}
	rows, err := crmQueryRows(fmt.Sprintf(`SELECT %s, currency, SUM(spend) AS spend, SUM(impressions) AS impressions, SUM(clicks) AS clicks,
		SUM(link_clicks) AS link_clicks, SUM(leads) AS leads, SUM(purchases) AS purchases, SUM(purchase_value) AS purchase_value
		FROM %s.meta_ad_insights WHERE TRUE%s GROUP BY %s ORDER BY 1 DESC, SUM(spend) DESC LIMIT 20001`, g.sel, schema, where, g.group), args...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		spend, imp, clicks := crmNum(r["spend"]), crmNum(r["impressions"]), crmNum(r["clicks"])
		leads, value := crmNum(r["leads"]), crmNum(r["purchase_value"])
		for _, k := range []string{"impressions", "clicks", "link_clicks", "leads", "purchases"} {
			r[k] = int64(crmNum(r[k]))
		}
		if r["reach"] != nil {
			r["reach"] = int64(crmNum(r["reach"]))
		}
		r["spend"], r["purchase_value"] = math.Round(spend*100)/100, math.Round(value*100)/100
		r["ctr"] = metaRatio(clicks, imp, 100)
		r["cpc"] = metaRatio(spend, clicks, 1)
		r["cpm"] = metaRatio(spend, imp, 1000)
		r["cost_per_lead"] = metaRatio(spend, leads, 1)
		r["roas"] = metaRatio(value, spend, 1)
	}
	return rows, nil
}

func init() {
	RegisterReport(ReportDefinition{ID: "meta-ads-performance", Label: "Meta Ads Performance", Category: "CRM", ModuleKey: "crm_loyalty", StoreKey: "-",
		Description: "Meta's own results for each campaign, ad set, ad or day: spend, impressions, clicks, leads and the purchases Meta counted. " +
			"Days are the ad account's days in Meta. Pulled from Meta every night (CRM > Meta Ads); Meta revises the last few days, so they can change. " +
			"Purchases and ROAS are Meta's count, not the ERP's bills.",
		Params: []ReportParam{{Key: "from_date", Label: "From", Type: "date"}, {Key: "to_date", Label: "To", Type: "date"},
			{Key: "by", Label: "Show by", Type: "select", Options: "Campaign,Ad set,Ad,Day,Day and ad"}, {Key: "campaign", Label: "Campaign name has"}},
		Columns: []ReportColumn{{Key: "day", Label: "Day"}, {Key: "campaign", Label: "Campaign"}, {Key: "adset", Label: "Ad set"}, {Key: "ad", Label: "Ad"},
			{Key: "currency", Label: "Currency"}, {Key: "spend", Label: "Spend", Sensitive: true, Total: true}, {Key: "impressions", Label: "Impressions", Total: true},
			{Key: "reach", Label: "Reach"}, {Key: "clicks", Label: "Clicks", Total: true}, {Key: "link_clicks", Label: "Link clicks", Total: true},
			{Key: "ctr", Label: "CTR %"}, {Key: "cpc", Label: "Cost per click", Sensitive: true}, {Key: "cpm", Label: "Cost per 1,000", Sensitive: true},
			{Key: "leads", Label: "Leads", Total: true}, {Key: "cost_per_lead", Label: "Cost per lead", Sensitive: true},
			{Key: "purchases", Label: "Purchases (Meta)", Total: true}, {Key: "purchase_value", Label: "Purchase value (Meta)", Sensitive: true, Total: true},
			{Key: "roas", Label: "ROAS (Meta)"}},
		Run: RunMetaAdsPerformance,
	})
}
