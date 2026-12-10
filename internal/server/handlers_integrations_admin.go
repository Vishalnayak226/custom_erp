package server

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Stage 9 integrations (Unicommerce, Pine Labs, CleverTap), integration
// event log query/retry, SaaS tenant provisioning, feature flags, module
// governance/entitlements, version endpoints, patch-proposal decisions, and
// the 3rd-party extension hook/token admin screens.

func handleUnicommerceCredentials(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !engines.HasFullAccess(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only an administrator can configure Unicommerce credentials")
		return
	}
	var req struct {
		StoreCode string `json:"store_code"`
		APIKey    string `json:"api_key"`
		APISecret string `json:"api_secret"`
		BaseURL   string `json:"base_url"`
		ExpiresAt string `json:"expires_at"` // 49.8.5, optional
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	if req.StoreCode == "" || req.APIKey == "" || req.APISecret == "" || req.BaseURL == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'store_code', 'api_key', 'api_secret', and 'base_url' are required")
		return
	}
	if err := engines.SaveUnicommerceCredentialBy(tenantID, req.StoreCode, req.APIKey, req.APISecret, req.BaseURL, credentialActor(r), req.ExpiresAt); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved", "store_code": req.StoreCode})
}

func handleGetUnicommerceCredentials(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	creds, err := engines.GetUnicommerceCredentials(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if creds == nil {
		creds = []map[string]interface{}{}
	}
	_ = json.NewEncoder(w).Encode(creds)
}

func handleUnicommerceOrder(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		ChannelOrderID string `json:"channel_order_id"`
		StoreCode      string `json:"store_code"`
		Items          []struct {
			Sku       string  `json:"sku"`
			Qty       int     `json:"qty"`
			UnitPrice float64 `json:"unit_price"`
		} `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	if req.ChannelOrderID == "" || req.StoreCode == "" || len(req.Items) == 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'channel_order_id', 'store_code', and 'items' are required")
		return
	}
	lines := make([]engines.SalesOrderLineInput, 0, len(req.Items))
	for _, item := range req.Items {
		lines = append(lines, engines.SalesOrderLineInput{SKU: item.Sku, Qty: item.Qty, UnitPrice: item.UnitPrice})
	}
	orderID, err := engines.ImportUnicommerceSalesOrder(tenantID, req.ChannelOrderID, req.StoreCode, lines)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "imported", "order_id": orderID})
}

func handleListUnicommerceOrders(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	orders, err := engines.ListUnicommerceOrders(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if orders == nil {
		orders = []map[string]interface{}{}
	}
	_ = json.NewEncoder(w).Encode(orders)
}

func handleListUnicommerceInventorySyncs(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	syncs, err := engines.ListUnicommerceInventorySyncs(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if syncs == nil {
		syncs = []map[string]interface{}{}
	}
	_ = json.NewEncoder(w).Encode(syncs)
}

// =========================================================================
// Stage 9.1: Pine Labs Plutus Integration Handlers
// =========================================================================

func handlePineLabsCredentials(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !engines.HasFullAccess(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only an administrator can configure Pine Labs credentials")
		return
	}
	var req struct {
		TerminalID string `json:"terminal_id"`
		APIKey     string `json:"api_key"`
		MerchantID string `json:"merchant_id"`
		BaseURL    string `json:"base_url"`
		ExpiresAt  string `json:"expires_at"` // 49.8.5, optional
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	if req.TerminalID == "" || req.APIKey == "" || req.MerchantID == "" || req.BaseURL == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'terminal_id', 'api_key', 'merchant_id', and 'base_url' are required")
		return
	}
	if err := engines.SavePineLabsCredentialBy(tenantID, req.TerminalID, req.APIKey, req.MerchantID, req.BaseURL, credentialActor(r), req.ExpiresAt); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved", "terminal_id": req.TerminalID})
}

func handleGetPineLabsCredentials(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	creds, err := engines.GetPineLabsCredentials(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if creds == nil {
		creds = []map[string]interface{}{}
	}
	_ = json.NewEncoder(w).Encode(creds)
}

func handlePineLabsTransaction(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		TransactionID string  `json:"transaction_id"`
		TerminalID    string  `json:"terminal_id"`
		CartNumber    string  `json:"cart_number"`
		Amount        float64 `json:"amount"`
		PaymentMode   string  `json:"payment_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	if req.TransactionID == "" || req.TerminalID == "" || req.CartNumber == "" || req.Amount <= 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'transaction_id', 'terminal_id', 'cart_number', and positive 'amount' are required")
		return
	}
	paymentMode := req.PaymentMode
	if paymentMode == "" {
		paymentMode = "Card"
	}
	if err := engines.RecordPineLabsTransaction(tenantID, req.TransactionID, req.TerminalID, req.CartNumber, req.Amount, paymentMode); err != nil {
		if err.Error() == "TRANSACTION_ALREADY_RECORDED" {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ignored", "details": "Transaction already recorded"})
			return
		}
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "recorded", "transaction_id": req.TransactionID})
}

func handlePineLabsReconcile(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !engines.HasFullAccess(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only an administrator can run Pine Labs reconciliation")
		return
	}
	result, err := engines.ReconcilePineLabsTransactions(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

func handleListPineLabsTransactions(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	txns, err := engines.ListPineLabsTransactions(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if txns == nil {
		txns = []map[string]interface{}{}
	}
	_ = json.NewEncoder(w).Encode(txns)
}

// =========================================================================
// Stage 9.1: CleverTap Integration Handlers
// =========================================================================

func handleCleverTapCredentials(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !engines.HasFullAccess(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only an administrator can configure CleverTap credentials")
		return
	}
	var req struct {
		AccountID string `json:"account_id"`
		Passcode  string `json:"passcode"`
		Region    string `json:"region"`
		ExpiresAt string `json:"expires_at"` // 49.8.5, optional
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request body")
		return
	}
	if req.AccountID == "" || req.Passcode == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'account_id' and 'passcode' are required")
		return
	}
	region := req.Region
	if region == "" {
		region = "in1"
	}
	if err := engines.SaveCleverTapCredentialBy(tenantID, req.AccountID, req.Passcode, region, credentialActor(r), req.ExpiresAt); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "saved", "account_id": req.AccountID})
}

func handleGetCleverTapCredentials(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	creds, err := engines.GetCleverTapCredentials(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if creds == nil {
		creds = []map[string]interface{}{}
	}
	_ = json.NewEncoder(w).Encode(creds)
}

func handleListCleverTapLogs(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	logs, err := engines.ListCleverTapEventLogs(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if logs == nil {
		logs = []map[string]interface{}{}
	}
	_ = json.NewEncoder(w).Encode(logs)
}

func handleGetIntegrationLogs(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	logs, err := engines.GetIntegrationLogs(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(logs)
}

func handleRetryIntegrationEvent(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req struct {
		EventID string `json:"event_id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid retry payload")
		return
	}

	if req.EventID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'event_id' is required")
		return
	}

	err := engines.RetryIntegrationEvent(tenantID, req.EventID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":   "queued_for_retry",
		"event_id": req.EventID,
	})
}

func handleProvisionTenant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !requirePlatformOperator(w, r) {
		return
	}

	var req struct {
		TenantID   string `json:"tenant_id"`
		SchemaName string `json:"schema_name"`
		// Packages (Stage 27, optional) - product keys from
		// engines.ProductPackages, e.g. ["wms","pim"]. Omitted entirely:
		// preserves today's exact behavior (every module stays enabled, as
		// ProvisionTenantSchema's schema clone already leaves it) - fully
		// backward compatible with any existing script/test that doesn't
		// pass this field. Present: resolves to the underlying module_keys
		// and sets entitlements to exactly that set (plus whatever is_core
		// requires, which SetModuleEntitlement enforces regardless).
		Packages []string `json:"packages"`
		// HostSlug (Stage 44.11, optional) - the tenant's own hostname label,
		// so <slug>.<TENANT_BASE_DOMAIN> resolves to it. Omitted: falls back
		// to tenant_id when that is already a legal DNS label, which is the
		// same rule the Stage 44.1 migration's backfill applied, so a tenant
		// provisioned before and after this field behave identically.
		// Explicitly "": no hostname, which is always a valid state.
		HostSlug *string `json:"host_slug"`
		// TrialDays (Stage 65.6, optional) - a free trial ending that many
		// days from now (engines.SetTenantTrial). Omitted or 0: no trial, the
		// behaviour every caller had before.
		TrialDays int `json:"trial_days"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid provisioning payload")
		return
	}

	if req.TenantID == "" || req.SchemaName == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'tenant_id' and 'schema_name' are required")
		return
	}
	if req.TrialDays < 0 || req.TrialDays > engines.MaxTrialDays {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("trial_days must be 0 (no trial) to %d", engines.MaxTrialDays))
		return
	}

	// Resolved BEFORE the schema is created, so a bad slug is a clean 422
	// rather than a half-provisioned tenant that has to be cleaned up by hand.
	desiredSlug := req.TenantID
	if req.HostSlug != nil {
		desiredSlug = *req.HostSlug
	}
	hostSlug, slugErr := normalizeHostSlug(desiredSlug)
	if slugErr != nil {
		if req.HostSlug == nil {
			// Derived, not asked for - a tenant_id that is not a legal label
			// simply means no hostname, exactly as the migration decided for
			// the ids already in the table.
			hostSlug = ""
		} else {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, slugErr.Error())
			return
		}
	}

	adminPassword, err := engines.ProvisionTenantSchema(req.TenantID, req.SchemaName, currentAppVersion())
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	if hostSlug != "" {
		// Best-effort, deliberately: the tenant exists and works by this
		// point, and the only thing a failure here costs is the branded
		// address, which handleSetTenantHostSlug can assign afterwards.
		// Failing the whole provision over it would be the worse trade.
		if _, err := db.DB.Exec(
			`UPDATE public.tenants SET host_slug = $1 WHERE tenant_id = $2`, hostSlug, req.TenantID); err != nil {
			log.Printf("[WARN] provisioned tenant %q but could not set host_slug %q: %v", req.TenantID, hostSlug, err)
		} else {
			invalidateTenantHostCache()
		}
	}

	if len(req.Packages) > 0 {
		// Stage 26.1.4 extracted this into engines.ApplyPackageSelection - a
		// shared choke point, since the entitlement admin screen's "apply a
		// plan to an existing tenant" action needs the exact same enable-
		// then-disable-with-retry convergence logic this provisioning path
		// originally had inline. Best-effort here, same as before the
		// extraction - the tenant schema itself is already provisioned by
		// this point, so a package-application hiccup shouldn't fail the
		// whole request; the new admin-screen caller (handleSetTenantPackage
		// below) is the one that actually surfaces this function's errors.
		_ = engines.ApplyPackageSelection(req.TenantID, req.Packages, "system:provision")
	}

	// Best-effort like the hostname above: the client exists and works, and
	// a trial missed here shows as "no trial" on the Control Panel, where it
	// can be set in one click.
	trialEndsAt := ""
	if req.TrialDays > 0 {
		if endsAt, err := engines.SetTenantTrial(req.TenantID, req.TrialDays, controlPanelActor(r), "set at provisioning"); err != nil {
			log.Printf("[WARN] provisioned tenant %q but could not start its %d-day trial: %v", req.TenantID, req.TrialDays, err)
		} else {
			trialEndsAt = endsAt.Format(time.RFC3339)
		}
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"status":              "provisioned",
		"tenant_id":           req.TenantID,
		"schema_name":         req.SchemaName,
		"admin_username":      "admin",
		"admin_password":      adminPassword,
		"admin_password_note": "Shown once - store it securely now. It is not persisted in plaintext anywhere and cannot be retrieved again.",
		"trial_ends_at":       trialEndsAt,
	})
}

func handleSetFeatureFlag(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	role := r.Header.Get("Resolved-Role")
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can modify feature flags")
		return
	}

	var req struct {
		FeatureName string `json:"feature_name"`
		Enabled     bool   `json:"enabled"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid feature-flag payload")
		return
	}

	if req.FeatureName == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'feature_name' is required")
		return
	}

	err := engines.SetFeatureFlag(tenantID, req.FeatureName, req.Enabled)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":       "updated",
		"feature_name": req.FeatureName,
		"enabled":      req.Enabled,
	})
}

// handleListModules returns the global module catalog (tenant-independent) -
// what modules exist at all, regardless of any tenant's entitlements.
func handleListModules(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can view the module catalog")
		return
	}

	modules, err := engines.ListModules()
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(modules)
}

// handleListTenants (Stage 26.1.4) returns the public.tenants control-plane
// registry - which tenants exist at all, not any one tenant's data. Only
// consumer today is the module-entitlement admin screen's tenant picker;
// HR/Admin-only, same gate as every other admin/tenant-control endpoint in
// this file.
func handleListTenants(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !requirePlatformOperator(w, r) {
		return
	}

	// COALESCE so a tenant with no hostname of its own comes back as "" rather
	// than needing a NULL-aware scan on the client (Stage 44.11).
	rows, err := db.DB.Query(`SELECT tenant_id, name, created_at::text, COALESCE(host_slug, '') FROM public.tenants ORDER BY tenant_id`)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	type tenantRow struct {
		TenantID  string `json:"tenant_id"`
		Name      string `json:"name"`
		CreatedAt string `json:"created_at"`
		HostSlug  string `json:"host_slug"`
	}
	out := []tenantRow{}
	for rows.Next() {
		var t tenantRow
		if err := rows.Scan(&t.TenantID, &t.Name, &t.CreatedAt, &t.HostSlug); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		log.Printf("handleListTenants: rows: %v", err)
	}
	_ = json.NewEncoder(w).Encode(out)
}

// tenantUsageRow is one row of the Stage 26.1.5 tenant-usage/health
// dashboard: a tenant's live concurrency usage against the 24.30 per-tenant
// cap, its active-user count against any configured max_users limit, and
// whatever other tenant_limits rows exist for it.
type tenantUsageRow struct {
	TenantID         string         `json:"tenant_id"`
	Name             string         `json:"name"`
	InFlightRequests int            `json:"in_flight_requests"`
	ConcurrencyCap   int            `json:"concurrency_cap"`
	ActiveUsers      int            `json:"active_users"`
	ConfiguredLimits map[string]int `json:"configured_limits"`
}

// handleTenantUsage (Stage 26.1.5) is the tenant-usage/health dashboard's
// data source. Reuses the existing Stage 24.30 per-tenant concurrency
// limiter's live in-flight counts (in-process only, resets on restart -
// there is no other live-load signal to show alongside it) and the Stage
// 25.8 tenant_limits table (SAAS-0193) rather than introducing a new
// metering mechanism. HR/Admin-only, same gate as every other admin/tenant-
// control endpoint in this file.
func handleTenantUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !requirePlatformOperator(w, r) {
		return
	}

	rows, err := db.DB.Query(`SELECT tenant_id, name, schema_name FROM public.tenants ORDER BY tenant_id`)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	type tenantRef struct{ tenantID, name, schema string }
	var refs []tenantRef
	for rows.Next() {
		var t tenantRef
		if err := rows.Scan(&t.tenantID, &t.name, &t.schema); err != nil {
			rows.Close()
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		refs = append(refs, t)
	}
	if err := rows.Err(); err != nil {
		log.Printf("handleTenantUsage: rows: %v", err)
	}
	rows.Close()

	inFlight := tenantConcurrency.snapshot()

	out := make([]tenantUsageRow, 0, len(refs))
	for _, t := range refs {
		row := tenantUsageRow{
			TenantID:         t.tenantID,
			Name:             t.name,
			InFlightRequests: inFlight[t.tenantID],
			ConcurrencyCap:   perTenantMaxConcurrentRequestsFor(t.tenantID),
			ConfiguredLimits: map[string]int{},
		}

		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.users WHERE status = 'Active' AND %s`, t.schema, engines.NotSupportUserSQL("users"))).Scan(&row.ActiveUsers)

		limitRows, err := db.DB.Query(fmt.Sprintf(`SELECT limit_key, limit_value FROM %s.tenant_limits WHERE tenant_id = $1`, t.schema), t.tenantID)
		if err == nil {
			for limitRows.Next() {
				var key string
				var val int
				if limitRows.Scan(&key, &val) == nil {
					row.ConfiguredLimits[key] = val
				}
			}
			if err := limitRows.Err(); err != nil {
				log.Printf("handleTenantUsage: rows: %v", err)
			}
			limitRows.Close()
		}

		out = append(out, row)
	}

	_ = json.NewEncoder(w).Encode(out)
}

// handleGetModuleEntitlements returns the module catalog joined with the
// resolved tenant's current enabled/disabled state for each module.
func handleGetModuleEntitlements(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !allowTenantTarget(r, r.URL.Query().Get("tenant_id")) {
		writeAPIError(w, r, "PLATFORM-0317", "")
		return
	}

	tenantID := r.URL.Query().Get("tenant_id")
	if tenantID == "" {
		tenantID = r.Header.Get("Resolved-Tenant-ID")
	}

	entitlements, err := engines.ListModuleEntitlements(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(entitlements)
}

// handleSetModuleEntitlement enables or disables one module for a tenant.
// Core modules are rejected server-side by engines.SetModuleEntitlement -
// this handler just surfaces that error as a 400 rather than re-checking it.
func handleSetModuleEntitlement(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !requirePlatformOperator(w, r) {
		return
	}

	var req struct {
		TenantID  string `json:"tenant_id"`
		ModuleKey string `json:"module_key"`
		Enabled   bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid module-entitlement payload")
		return
	}
	if req.ModuleKey == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'module_key' is required")
		return
	}

	tenantID := req.TenantID
	if tenantID == "" {
		tenantID = r.Header.Get("Resolved-Tenant-ID")
	}

	grantedBy := r.Header.Get("Resolved-Username")
	if err := engines.SetModuleEntitlement(tenantID, req.ModuleKey, req.Enabled, grantedBy); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":     "updated",
		"tenant_id":  tenantID,
		"module_key": req.ModuleKey,
		"enabled":    req.Enabled,
	})
}

// handleListProductPackages (Stage 26.1.4) returns the engines.ProductPackages
// catalog, so the entitlement admin screen can offer "apply this plan"
// buttons instead of only raw per-module toggles. Tenant-independent, same
// HR/Admin gate as handleListModules.
func handleListProductPackages(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can view the product package catalog")
		return
	}

	// engines.ProductPackage has no json tags (its only other caller,
	// handlers_profile.go's handleMyModules, builds its own snake_case
	// map[string]interface{} rather than relying on struct tags) - matching
	// that same shape here rather than letting this response fall back to
	// Go's default capitalized field names.
	pkgs := engines.ListProductPackages()
	out := make([]map[string]interface{}, 0, len(pkgs))
	for _, p := range pkgs {
		out = append(out, map[string]interface{}{
			"package_key":  p.PackageKey,
			"display_name": p.DisplayName,
			"url_prefix":   p.URLPrefix,
			"modules":      p.Modules,
		})
	}
	_ = json.NewEncoder(w).Encode(out)
}

// handleSetTenantPackage (Stage 26.1.4) applies a plan (one or more product
// packages) to a tenant in one call via engines.ApplyPackageSelection - the
// same convergence logic handleProvisionTenant uses at provisioning time,
// now reusable against an already-provisioned tenant from the admin screen.
// Unlike handleProvisionTenant's best-effort use of it, errors here ARE
// surfaced - there's no separate "provisioning succeeded" step to protect,
// so a failed apply should be visible to the admin who requested it.
func handleSetTenantPackage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !requirePlatformOperator(w, r) {
		return
	}

	var req struct {
		TenantID string   `json:"tenant_id"`
		Packages []string `json:"packages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid tenant-package payload")
		return
	}
	if req.TenantID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'tenant_id' is required")
		return
	}

	grantedBy := r.Header.Get("Resolved-Username")
	if _, err := engines.TransitionTenantPackages(req.TenantID, req.Packages, grantedBy, r.Header.Get("Idempotency-Key"), false); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	entitlements, err := engines.ListModuleEntitlements(req.TenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "updated",
		"tenant_id": req.TenantID,
		"packages":  req.Packages,
		"modules":   entitlements,
	})
}

// handleVersion (Stage 14.6) reports the running binary's build identity.
// Public (see publicRoutes) - an ops tool or client should be able to check
// what's running without authenticating first, same as any /version
// endpoint elsewhere.
func handleVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	out := map[string]string{
		"version":      currentAppVersion(),
		"git_commit":   gitCommit,
		"build_time":   buildTime,
		"release_date": releaseDate(),
	}
	// Stage 130.7 (120.5): off production the sign-in page and the tab title
	// name the environment, so nobody works on the wrong one. Production
	// says nothing.
	if env := os.Getenv("ENV"); env != "production" {
		if env == "" {
			env = "development"
		}
		out["env"] = env
	}
	_ = json.NewEncoder(w).Encode(out)
}

// handleHealth (24.14) is a liveness/readiness probe for a load balancer or
// process supervisor to point at - nothing existed for this before. Public
// (see publicRoutes), same tier as /version: a health checker shouldn't need
// a bearer token to ask "are you up". Pings the DB directly rather than
// trusting the pool's idle state, so a lost DB connection is reflected here
// even if no request has touched it recently.
//
// 24.34: also surfaces database/sql's own db_pool.Stats() (open/in-use/idle
// connections, wait count) - 24.13 tuned the pool's bounds but exposed no
// visibility into them, and this is the cheapest place to add it: no new
// dependency, no new endpoint, and it's already the one thing ops points a
// poller at.
func handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	// Stage 49.10.5: bounded. With every pool connection held, a bare Ping
	// waited for a free one indefinitely, so the deploy check and a load
	// balancer saw a hang rather than an answer; it now answers 503 within
	// readinessDBTimeout (the readiness probe's own bound), with the pool's
	// figures so the cause is visible.
	ctx, cancel := context.WithTimeout(r.Context(), readinessDBTimeout)
	defer cancel()
	if err := db.DB.PingContext(ctx); err != nil {
		stats := db.DB.Stats()
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "unavailable", "error": err.Error(),
			"db_pool": map[string]interface{}{"max_open_connections": stats.MaxOpenConnections, "in_use": stats.InUse, "wait_count": stats.WaitCount}})
		return
	}
	stats := db.DB.Stats()
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status": "ok",
		// Stage 50/BLD-006: deploy/remote_deploy.sh's wait_healthy polls this
		// endpoint to decide whether a deploy succeeded - a 200 alone cannot
		// tell it apart from the OLD process still answering because the
		// restart that was supposed to bring up the new build silently
		// failed (found via docs/qa/audit_deploy_mock.py's restart-fails
		// case: DEPLOY-OK was reported while the new binary/public were
		// never actually running). git_commit/build_time already exist as
		// ldflags-injected build identity (middleware.go) for exactly this
		// kind of "what is actually running" question; exposing them here
		// lets the health check confirm the SPECIFIC deploy it is polling
		// for, not just that something is alive.
		"git_commit": gitCommit,
		"build_time": buildTime,
		"db_pool": map[string]interface{}{
			"max_open_connections": stats.MaxOpenConnections,
			"open_connections":     stats.OpenConnections,
			"in_use":               stats.InUse,
			"idle":                 stats.Idle,
			"wait_count":           stats.WaitCount,
			"wait_duration_ms":     stats.WaitDuration.Milliseconds(),
		},
	})
}

// handleGetTenantVersion (Stage 14.6) surfaces what version was recorded
// against a tenant's schema at last provision/promotion time, alongside the
// live binary's own version, so a mismatch is visible from the API without
// SSH'ing into an instance. app_version here is a point-in-time compat/audit
// record, not live per-request dispatch - one running process can only ever
// serve one binary version, regardless of which tenant is asking.
func handleGetTenantVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	if !allowTenantTarget(r, r.URL.Query().Get("tenant_id")) {
		writeAPIError(w, r, "PLATFORM-0317", "")
		return
	}

	tenantID := r.URL.Query().Get("tenant_id")
	if tenantID == "" {
		tenantID = r.Header.Get("Resolved-Tenant-ID")
	}
	if tenantID == "" || tenantID == "default" {
		tenantID = "default"
	}

	var recordedVersion, pinnedVersion sql.NullString
	err := db.DB.QueryRow(`SELECT app_version, pinned_version FROM public.tenants WHERE tenant_id = $1`, tenantID).Scan(&recordedVersion, &pinnedVersion)
	if err == sql.ErrNoRows {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "Unknown tenant_id")
		return
	}
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	liveVersion := currentAppVersion()
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"tenant_id":        tenantID,
		"recorded_version": recordedVersion.String,
		"pinned_version":   pinnedVersion.String,
		"live_version":     liveVersion,
		"mismatch":         recordedVersion.Valid && recordedVersion.String != liveVersion,
	})
}

// handleListPatchProposals (Stage 14.13-14.16) lists patch-intake proposals,
// optionally filtered by status (defaults to "pending" - the queue an admin
// actually needs to act on; pass ?status=all to see everything).
func handleListPatchProposals(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can view patch proposals")
		return
	}

	status := r.URL.Query().Get("status")
	if status == "" {
		status = "pending"
	}
	if status == "all" {
		status = ""
	}

	proposals, err := engines.ListPatchProposals(status)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if proposals == nil {
		proposals = []engines.PatchProposal{}
	}
	_ = json.NewEncoder(w).Encode(proposals)
}

// decidePatchProposalRequest is the shared payload shape for both
// approve/reject - kept as two distinct routes (rather than one route with
// a decision field) so each action's intent is explicit in the URL, the
// same convention handleSetFeatureFlag/handleSetModuleEntitlement don't
// need but approval/rejection - a one-way decision - benefits from.
type decidePatchProposalRequest struct {
	ProposalID int    `json:"proposal_id"`
	Notes      string `json:"notes"`
}

func handleApprovePatchProposal(w http.ResponseWriter, r *http.Request) {
	decidePatchProposal(w, r, "approved")
}

func handleRejectPatchProposal(w http.ResponseWriter, r *http.Request) {
	decidePatchProposal(w, r, "rejected")
}

// decidePatchProposal records a human decision only - it never takes any
// further action itself. See engines/patchintake.go's package doc comment
// for why that boundary is deliberate: applying a real fix (a
// module-entitlement toggle, a code change promoted via promote.ps1) stays
// a separate, manual step using the tools already built in Phases A/C.
func decidePatchProposal(w http.ResponseWriter, r *http.Request, decision string) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can decide patch proposals")
		return
	}

	var req decidePatchProposalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid patch-proposal decision payload")
		return
	}
	if req.ProposalID == 0 {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'proposal_id' is required")
		return
	}

	decidedBy := r.Header.Get("Resolved-Username")
	if err := engines.DecidePatchProposal(req.ProposalID, decision, decidedBy, req.Notes); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":      "updated",
		"proposal_id": req.ProposalID,
		"decision":    decision,
	})
}

// handleCreateExtensionHook registers a new hook and returns its secret -
// shown exactly once, same "generated + never retrievable again" pattern
// tenant admin passwords already use (engines.ProvisionTenantSchema).
func handleCreateExtensionHook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can register extension hooks")
		return
	}

	var req struct {
		HookPoint string `json:"hook_point"`
		Doctype   string `json:"doctype"`
		TargetURL string `json:"target_url"`
		TimeoutMs int    `json:"timeout_ms"`
		// Stage 47.11.7: the hook contract version it was written for; 0 = current.
		APIVersion int `json:"api_version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid extension-hook payload")
		return
	}
	if req.Doctype == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'doctype' is required (use '*' to match every doctype)")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	createdBy := r.Header.Get("Resolved-Username")
	id, secret, err := engines.RegisterExtensionHook(tenantID, req.HookPoint, req.Doctype, req.TargetURL, req.TimeoutMs, createdBy, req.APIVersion)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"id":          id,
		"secret":      secret,
		"secret_note": "Shown once - store it securely now. It is not persisted in plaintext anywhere and cannot be retrieved again.",
	})
}

func handleListExtensionHooks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can view extension hooks")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	hooks, err := engines.ListExtensionHooks(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if hooks == nil {
		hooks = []engines.ExtensionHook{}
	}
	_ = json.NewEncoder(w).Encode(hooks)
}

func handleDeleteExtensionHook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can delete extension hooks")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	hookID := r.PathValue("id")
	if err := engines.DeleteExtensionHook(tenantID, hookID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "deleted", "id": hookID})
}

func handleGetExtensionHookLog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can view extension hook logs")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	hookID := r.PathValue("id")
	logEntries, err := engines.GetExtensionHookLog(tenantID, hookID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if logEntries == nil {
		logEntries = []engines.ExtensionHookLogEntry{}
	}
	_ = json.NewEncoder(w).Encode(logEntries)
}

// handleIssueExtensionToken issues a tenant-and-doctype-scoped token for a
// 3rd-party developer's extension code to call back into this API with -
// the only credential it ever receives, alongside the inbound hook payload
// itself. Never the core repo, never a full session, never another tenant.
func handleIssueExtensionToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	role := r.Header.Get("Resolved-Role")
	if !engines.IsSuperAdmin(role) {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can issue extension tokens")
		return
	}

	var req struct {
		ScopeDoctype string `json:"scope_doctype"`
		TTLMinutes   int    `json:"ttl_minutes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid extension-token payload")
		return
	}
	if req.ScopeDoctype == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'scope_doctype' is required")
		return
	}
	ttl := time.Duration(req.TTLMinutes) * time.Minute
	if req.TTLMinutes <= 0 || ttl > 24*time.Hour {
		ttl = time.Hour
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	token := engines.SignExtensionToken(tenantID, req.ScopeDoctype, ttl)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"token":              token,
		"scope_doctype":      req.ScopeDoctype,
		"expires_in_minutes": int(ttl.Minutes()),
	})
}
