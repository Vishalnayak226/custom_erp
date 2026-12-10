package server

import (
	"io"
	"net/http"

	"wholeops_erp/engines"
)

// Items 486.1 / 486.2 (ask 486): the client's Meta ad accounts. Every route is
// administrator-only (route level): an account holds the client's Meta token.
// The results themselves are read through the Meta Ads Performance report,
// which follows the report rules (module, role masking).
//
//	GET  /api/v1/crm/meta-ads/accounts            list
//	POST /api/v1/crm/meta-ads/accounts            connect one
//	PUT  /api/v1/crm/meta-ads/accounts/{id}       change, switch off, or forget the token
//	POST /api/v1/crm/meta-ads/accounts/{id}/test  ask Meta about the account, token and Page
//	POST /api/v1/crm/meta-ads/accounts/{id}/pull  pull now (in the background)
//	GET/POST /api/v1/crm/hooks/meta-leads?k=     Meta's lead webhook (public, signed; 486.4)

func handleMetaAdAccounts(w http.ResponseWriter, r *http.Request) {
	tenantID, id := r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id")
	if r.Method == http.MethodGet && id == "" {
		list, err := engines.ListMetaAdAccounts(tenantID)
		if err != nil {
			crmFail(w, r, err)
			return
		}
		crmOK(w, map[string]interface{}{"accounts": list, "graph_version": engines.MetaGraphVersion})
		return
	}
	if (id == "" && !crmMethod(w, r, http.MethodPost)) || (id != "" && !crmMethod(w, r, http.MethodPut)) {
		return
	}
	var in engines.MetaAdAccountInput
	if !crmDecode(w, r, &in) {
		return
	}
	a, err := engines.SaveMetaAdAccount(tenantID, id, in, crmActor(r))
	if err != nil {
		crmFail(w, r, err)
		return
	}
	crmOK(w, a)
}

func handleMetaAdAccountTest(w http.ResponseWriter, r *http.Request) {
	res, err := engines.TestMetaAdAccount(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), crmActor(r))
	if err != nil {
		crmFail(w, r, err)
		return
	}
	crmOK(w, res)
}

func handleMetaAdAccountPull(w http.ResponseWriter, r *http.Request) {
	a, err := engines.PullMetaAdAccountNow(r.Header.Get("Resolved-Tenant-ID"), r.PathValue("id"), crmActor(r))
	if err != nil {
		crmFail(w, r, err)
		return
	}
	crmOK(w, a)
}

// handleCRMHookMetaLeads is Meta's leadgen webhook for one connected account
// (486.4): GET verifies the subscription (the verify token is the address's
// key), POST carries a signed lead notice; the lead itself is read from Meta.
// Public like the WhatsApp hook: the key names the account, and the
// X-Hub-Signature-256 is checked against the account's app secret.
func handleCRMHookMetaLeads(w http.ResponseWriter, r *http.Request) {
	tenantID, key := r.Header.Get("Resolved-Tenant-ID"), r.URL.Query().Get("k")
	if r.Method == http.MethodGet {
		challenge, err := engines.VerifyMetaLeadsSubscription(tenantID, key, r.URL.Query())
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusForbidden, "Verification failed.")
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(challenge))
		return
	}
	if !crmMethod(w, r, http.MethodPost) {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusBadRequest, "Could not read the callback.")
		return
	}
	res, err := engines.HandleMetaLeadsWebhook(tenantID, key, body, r.Header.Get("X-Hub-Signature-256"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnauthorized, "Callback refused.")
		return
	}
	crmOK(w, res)
}
