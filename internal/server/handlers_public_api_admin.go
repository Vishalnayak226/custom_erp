package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"wholeops_erp/engines"
)

type issueAPICredentialRequest struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	ExpiresAt string   `json:"expires_at"`
	// AuthMode "oauth_client" issues an OAuth2 client (Stage 38.2d); blank or
	// "api_key" issues the opaque key, as before.
	AuthMode string `json:"auth_mode"`
	// Purpose (Stage 49.2.6) names what the integration does; with the one-per-purpose
	// setting on, a second Active credential for it is refused.
	Purpose string `json:"purpose"`
}

func parseAPICredentialExpiry(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, fmt.Errorf("expires_at must be an RFC3339 timestamp, for example 2027-08-11T00:00:00Z")
	}
	parsed = parsed.UTC()
	return &parsed, nil
}

// API credential administration deliberately stays behind the existing
// human-session Super Admin gate. The credentials created here are for the
// future curated /api/public/v1 surface and are never accepted as user
// sessions or extension tokens.
func handleIssueAPICredential(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	var req issueAPICredentialRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid API credential payload")
		return
	}
	expiresAt, err := parseAPICredentialExpiry(req.ExpiresAt)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	actor := r.Header.Get("Resolved-Username")
	purpose, err := engines.NormalizeAPICredentialPurpose(req.Purpose)
	if err == nil {
		err = engines.CheckAPICredentialPurposeFree(tenantID, purpose)
	}
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	if mode := strings.TrimSpace(req.AuthMode); mode == "oauth_client" {
		client, err := engines.IssueOAuthClient(tenantID, req.Name, req.Scopes, expiresAt, actor)
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		if err := engines.SetAPICredentialPurpose(tenantID, client.Credential.ID, purpose); err != nil {
			_ = engines.RevokeAPICredential(tenantID, client.Credential.ID)
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		client.Credential.Purpose = purpose
		engines.LogAuditEventCtx(r.Context(), tenantID, actor, "API_CREDENTIAL_ISSUED", "SUCCESS",
			fmt.Sprintf("credential=%s oauth_client_id=%s scopes=%s", client.Credential.ID, client.ClientID, strings.Join(client.Credential.Scopes, ",")))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(client)
		return
	} else if mode != "" && mode != "api_key" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "auth_mode must be api_key or oauth_client")
		return
	}
	issued, err := engines.IssueAPICredential(tenantID, req.Name, req.Scopes, expiresAt, actor)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	if err := engines.SetAPICredentialPurpose(tenantID, issued.Credential.ID, purpose); err != nil {
		_ = engines.RevokeAPICredential(tenantID, issued.Credential.ID)
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	issued.Credential.Purpose = purpose
	engines.LogAuditEventCtx(r.Context(), tenantID, actor, "API_CREDENTIAL_ISSUED", "SUCCESS",
		fmt.Sprintf("credential=%s prefix=%s scopes=%s", issued.Credential.ID, issued.Credential.KeyPrefix, strings.Join(issued.Credential.Scopes, ",")))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(issued)
}

func handleListAPICredentials(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	credentials, err := engines.ListAPICredentials(r.Header.Get("Resolved-Tenant-ID"))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"credentials":   credentials,
		"scope_catalog": engines.PublicAPIScopes(),
	})
}

func handleRotateAPICredential(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	actor := r.Header.Get("Resolved-Username")
	issued, err := engines.RotateAPICredential(tenantID, r.PathValue("id"), actor)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	engines.LogAuditEventCtx(r.Context(), tenantID, actor, "API_CREDENTIAL_ROTATED", "SUCCESS",
		fmt.Sprintf("old_credential=%s new_credential=%s new_prefix=%s", r.PathValue("id"), issued.Credential.ID, issued.Credential.KeyPrefix))
	w.Header().Set("Cache-Control", "no-store")
	if issued.Credential.AuthMode == "oauth_client" {
		_ = json.NewEncoder(w).Encode(engines.OAuthClientFromIssued(issued))
		return
	}
	_ = json.NewEncoder(w).Encode(issued)
}

func handleRevokeAPICredential(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	actor := r.Header.Get("Resolved-Username")
	credentialID := r.PathValue("id")
	if err := engines.RevokeAPICredential(tenantID, credentialID); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	engines.LogAuditEventCtx(r.Context(), tenantID, actor, "API_CREDENTIAL_REVOKED", "SUCCESS", "credential="+credentialID)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "revoked", "id": credentialID})
}

// handleSetAPICredentialLimits (Stage 38.3) pins one credential's budgets. A
// null value clears the override and returns that key to the tenant default,
// which is what makes "raise the plan limit" a one-setting change rather than a
// sweep over every issued key.
func handleSetAPICredentialLimits(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	var req struct {
		RateLimitPerMinute *int `json:"rate_limit_per_minute"`
		DailyQuota         *int `json:"daily_quota"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid API credential limit payload")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	actor := r.Header.Get("Resolved-Username")
	credentialID := r.PathValue("id")
	if err := engines.SetPublicAPICredentialLimits(tenantID, credentialID, req.RateLimitPerMinute, req.DailyQuota); err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	perMinute, perDay, err := engines.ResolvePublicAPICredentialLimits(tenantID, credentialID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	engines.LogAuditEventCtx(r.Context(), tenantID, actor, "API_CREDENTIAL_LIMITS_SET", "SUCCESS",
		fmt.Sprintf("credential=%s rate_per_minute=%d daily_quota=%d", credentialID, perMinute, perDay))
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"id": credentialID, "rate_limit_per_minute": perMinute, "daily_quota": perDay,
	})
}

// handleListAPICredentialTraffic (Stage 38.9) is the operator's "what has this
// key been doing" view. Metadata only - no request or response body is stored
// anywhere, so this cannot become a way to read another tenant's payloads.
func handleListAPICredentialTraffic(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	limit := 100
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	// Path value is empty on the tenant-wide route and set on the per-key one,
	// so one handler serves both without a second copy of this logic.
	entries, err := engines.ListPublicAPITraffic(tenantID, r.PathValue("id"), limit)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	response := map[string]interface{}{"entries": entries}
	if credentialID := r.PathValue("id"); credentialID != "" {
		perMinute, perDay, limitErr := engines.ResolvePublicAPICredentialLimits(tenantID, credentialID)
		if limitErr == nil {
			response["rate_limit_per_minute"] = perMinute
			response["daily_quota"] = perDay
		}
	}
	_ = json.NewEncoder(w).Encode(response)
}
