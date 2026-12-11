package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"

	"wholeops_erp/db"
	"wholeops_erp/engines"

	"golang.org/x/crypto/bcrypt"
)

// Self-service "My Profile" endpoints (Stage 21): view own account info
// (including a best-effort linked Employee lookup), change own password,
// and set a personal client-side idle-timeout preference. All three read
// the caller's identity from apiMiddleware's Resolved-* headers - there is
// no admin-on-behalf-of-another-user path here, this is self-service only.

// allowedIdleTimeouts mirrors the options offered on the frontend's Profile
// screen. 0 means "never" (rely solely on the server-side JWT session TTL
// in engines/auth.go's tokenTTL(), not a client-side inactivity timer).
var allowedIdleTimeouts = map[int]bool{0: true, 15: true, 30: true, 60: true, 120: true, 720: true}

// allowedThemes (Stage 28.2) mirrors the frontend's theme selector. 'system'
// defers to the OS via the CSS prefers-color-scheme media query.
var allowedThemes = map[string]bool{"light": true, "dark": true, "system": true}

func handleGetProfile(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	var username, email, role, status, locationCode, themePref string
	var mfaEnabled bool
	var idleTimeout int
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT username, COALESCE(email, ''), role, status, mfa_enabled, idle_timeout_minutes, location_code, COALESCE(theme_preference, 'system')
		FROM %s.users WHERE id = $1`, schema), userID).
		Scan(&username, &email, &role, &status, &mfaEnabled, &idleTimeout, &locationCode, &themePref)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "User not found")
		return
	}

	// Best-effort linked Employee lookup (Employee.user_id -> this user's
	// id). This direction has no existing query anywhere else in the
	// codebase - engines.SyncEmployeeAccessLink only writes the other way
	// (Employee save -> users.status). No match just means "not linked",
	// not an error.
	var employeeID, employeeName string
	_ = db.DB.QueryRow(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'name', '')
		FROM %s.documents
		WHERE doctype = 'Employee' AND data->>'user_id' = $1 AND deleted_at IS NULL
		LIMIT 1`, schema), userID).Scan(&employeeID, &employeeName)

	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"id":                   userID,
		"username":             username,
		"email":                email,
		"role":                 role,
		"status":               status,
		"mfa_enabled":          mfaEnabled,
		"idle_timeout_minutes": idleTimeout,
		"theme_preference":     themePref,
		"employee_id":          employeeID,
		"employee_name":        employeeName,
		// 24.1: read-only here, same as role - admin-managed via the Users
		// screen (handleSetUserLocation), not self-service editable.
		"location_code": locationCode,
		// Stage 130.7: the header and tab title name the company.
		"company_name": engines.CompanyDisplayName(tenantID),
		// Ask 346.14: the till suggests as the cashier types unless the client
		// turned it off. Admin settings are not readable by a cashier.
		"pos_suggest": engines.GetSettingBool(tenantID, engines.SettingPOSSuggest),
		// 507.1: the transfer screen shows one Send and one Receive when on.
		"simple_transfers": engines.SimpleTransfersOn(tenantID),
	})
}

// handleMyPermissions (Stage 22.6) is the self-service read the sidebar
// needs to filter itself per-role: every authenticated user can call this
// for their own role (unlike /api/v1/admin/role-permissions, which lists
// every role's grants and stays HR/Admin-only). Deriving visibility from
// the same role_permissions table checkPermission() already enforces
// server-side (handlers_core_doc_engine.go:624) means an admin who creates
// a new role and grants it doctypes via the existing Roles screen sees the
// sidebar reflect that automatically - no code change needed per role.
// HR/Admin bypasses role_permissions entirely in checkPermission, so it's
// reported here as a flat is_admin flag rather than enumerating doctypes.
func handleMyPermissions(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	tenantID := r.Header.Get("Resolved-Tenant-ID")

	if engines.HasFullAccess(role) {
		// Stage 125: is_admin is a client's administrator (Admin too);
		// is_super_admin alone opens the platform's developer screens.
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"role":           role,
			"is_admin":       true,
			"is_super_admin": engines.IsSuperAdmin(role),
			// 132.10 (l): the server's operator allowlist - a client's own Super
			// Admin is not one, so the operator-only screens stay out of its menu.
			"is_platform_operator": engines.IsPlatformOperator(tenantID, r.Header.Get("Resolved-Username"), role),
			"doctypes":             []string{},
			"create":               []string{},
			"update":               []string{},
			"delete":               []string{},
			// Stage 47.2.3: the capabilities this session holds, so a screen
			// can offer a capability-gated action (the POS price override) from
			// the same source of truth checkRouteCapability enforces with,
			// instead of hardcoding a role name a template edit would
			// invalidate. Advisory only - the route check still decides.
			"capabilities": engines.CapabilitiesForRole(role),
			"own_screen":   madeOnOwnScreen,
		})
		return
	}

	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	// Stage 30.5.7: this used to return read grants only, so the frontend had
	// no way to know a role could see a record type but not create one - which
	// is why a Store Manager could fill in the whole New Item form and only
	// discover the refusal at Save. The other three verbs already exist on
	// role_permissions and are already enforced server-side; they were simply
	// never told to the client. Returned as separate lists rather than one
	// list of objects so the existing `doctypes` key keeps its exact shape and
	// any older client reading only that is unaffected.
	rows, err := db.DB.Query(fmt.Sprintf(
		`SELECT doctype_name, allow_read, allow_create, allow_update, allow_delete
		   FROM %s.role_permissions WHERE role = $1`, schema), role)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	doctypes := []string{}
	createable := []string{}
	updatable := []string{}
	deletable := []string{}
	jvSave := journalVoucherSaveAllowed(role)
	for rows.Next() {
		var d string
		var canRead, canCreate, canUpdate, canDelete bool
		if err := rows.Scan(&d, &canRead, &canCreate, &canUpdate, &canDelete); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		if d == "JournalVoucher" && !jvSave {
			canCreate, canUpdate = false, false // 245.5: the save would be refused
		}
		if canRead {
			doctypes = append(doctypes, d)
		}
		if canCreate {
			createable = append(createable, d)
		}
		if canUpdate {
			updatable = append(updatable, d)
		}
		if canDelete {
			deletable = append(deletable, d)
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("handleMyPermissions: rows: %v", err)
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"role":         role,
		"is_admin":     false,
		"doctypes":     doctypes,
		"create":       createable,
		"update":       updatable,
		"delete":       deletable,
		"capabilities": engines.CapabilitiesForRole(role),
		"own_screen":   madeOnOwnScreen,
	})
}

// handleMyModules (Stage 27: Modular Product Packaging) is the self-service
// counterpart to GET /api/v1/admin/tenant/module-entitlements - that
// existing endpoint is HR/Admin-only, but every logged-in user's own
// frontend session needs to know which products/modules are enabled for
// their tenant so it can filter its own nav/URLs by entitlement (see
// public/app.js's applyModuleEntitlements()). Reuses
// engines.ListModuleEntitlements - no new engine code, same read the admin
// endpoint already uses, just exposed to any authenticated caller for their
// own tenant.
func handleMyModules(w http.ResponseWriter, r *http.Request) {
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	entitlements, err := engines.ListModuleEntitlements(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	enabled := []string{}
	var enabledOptional []string // excludes is_core - see ResolveSoleProductPackage
	for _, e := range entitlements {
		if e.Enabled {
			enabled = append(enabled, e.ModuleKey)
			if !e.IsCore {
				enabledOptional = append(enabledOptional, e.ModuleKey)
			}
		}
	}

	resp := map[string]interface{}{
		"enabled_modules": enabled,
	}
	// sole_package (Stage 27): a navigation hint only - if this tenant's
	// enabled optional modules resolve to exactly one sellable product, the
	// frontend uses this to redirect bare "/" straight to that product's own
	// URL. nil for a multi-product or full-suite tenant (today's full
	// sidebar experience, unchanged).
	if pkg := engines.ResolveSoleProductPackage(enabledOptional); pkg != nil {
		resp["sole_package"] = map[string]string{
			"package_key":  pkg.PackageKey,
			"display_name": pkg.DisplayName,
			"url_prefix":   pkg.URLPrefix,
		}
	}
	// Stage 47.14.5: the role's landing and the sidebar's maturity labels.
	resp["nav"] = engines.NavForRole(tenantID, r.Header.Get("Resolved-Role"))
	_ = json.NewEncoder(w).Encode(resp)
}

func handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email              *string `json:"email"`
		CurrentPassword    string  `json:"current_password"`
		IdleTimeoutMinutes *int    `json:"idle_timeout_minutes"`
		ThemePreference    *string `json:"theme_preference"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}
	if req.IdleTimeoutMinutes != nil && !allowedIdleTimeouts[*req.IdleTimeoutMinutes] {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "idle_timeout_minutes must be one of 0 (never), 15, 30, 60, 120, 720")
		return
	}
	if req.ThemePreference != nil && !allowedThemes[*req.ThemePreference] {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "theme_preference must be one of light, dark, system")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	username := r.Header.Get("Resolved-Username")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	oldEmail := ""
	if req.Email != nil {
		// 49.2.4: the account's recovery destination is exactly what a
		// hijacked session (a stolen token, an unattended workstation) would
		// change first to set up a takeover - pointing "forgot password" at
		// an address the attacker controls. Reauthentication with the
		// current password closes that, the same check handleChangePassword
		// already performs. A no-op resubmission of the same address (a form
		// that always sends every field) is exempt, so this can't break a
		// caller that only meant to change idle-timeout/theme.
		var currentHash string
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT password_hash, COALESCE(email, '') FROM %s.users WHERE id = $1`, schema), userID).
			Scan(&currentHash, &oldEmail); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusNotFound, "User not found")
			return
		}
		if *req.Email != oldEmail {
			if bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(req.CurrentPassword)) != nil {
				writeAPIError(w, r, "GLOBAL-0312", "") // 206.7: 403, so the user stays signed in
				return
			}
		}
	}

	if req.Email != nil {
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET email = $1 WHERE id = $2`, schema), *req.Email, userID); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to update email")
			return
		}
		if *req.Email != oldEmail {
			// Risk notification goes to the OLD address, if there is one -
			// the address most likely still read by the legitimate owner if
			// a hijacked session just redirected "forgot password"
			// somewhere else. Never sent to the new address: this is a risk
			// notice, not a confirmation flow.
			engines.SendRecoveryEmailChangedNotice(tenantID, oldEmail, username, *req.Email)
		}
	}
	if req.IdleTimeoutMinutes != nil {
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET idle_timeout_minutes = $1 WHERE id = $2`, schema), *req.IdleTimeoutMinutes, userID); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to update session preference")
			return
		}
	}
	if req.ThemePreference != nil {
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET theme_preference = $1 WHERE id = $2`, schema), *req.ThemePreference, userID); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to update theme preference")
			return
		}
	}

	engines.LogAuditEventCtx(r.Context(), tenantID, username, "PROFILE", "UPDATED", "Self-service profile update (email, idle-timeout, and/or theme preference)")
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success"})
}

func handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	username := r.Header.Get("Resolved-Username")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	// 49.2.2: the shared baseline (length, breached/common-password
	// denylist, trivial-sequence check) - checked before touching the
	// current-password hash so a rejected new password never costs a
	// bcrypt comparison either.
	if err := engines.ValidatePasswordStrength(tenantID, req.NewPassword, username); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	var currentHash, email string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT password_hash, COALESCE(email, '') FROM %s.users WHERE id = $1`, schema), userID).Scan(&currentHash, &email); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "User not found")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(req.CurrentPassword)) != nil {
		writeAPIError(w, r, "GLOBAL-0312", "") // 206.7: 403, so the user stays signed in
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to set new password")
		return
	}
	// 49.2.4: credential_version + 1 revokes every OTHER session on this
	// account (this request's own token keeps working - it is reissued with
	// the bumped version below, not invalidated by its own change) via
	// apiMiddleware's live-state re-check, same mechanism and reasoning as
	// engines.CompletePasswordReset.
	var newCredentialVersion int
	if err := db.DB.QueryRow(fmt.Sprintf(
		`UPDATE %s.users SET password_hash = $1, credential_version = credential_version + 1, must_change_password = FALSE WHERE id = $2 RETURNING credential_version`, schema),
		string(newHash), userID).Scan(&newCredentialVersion); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to set new password")
		return
	}

	// Immediate, not eventually-consistent within the ~30s live-state cache
	// window - see engines.CompletePasswordReset's identical call for why.
	engines.InvalidateLiveUserState(tenantID, userID)

	engines.LogAuditEventCtx(r.Context(), tenantID, username, "PROFILE", "PASSWORD_CHANGED", "User changed their own password; all other sessions revoked")
	engines.SendPasswordChangedNotice(tenantID, email, username, "your account settings")

	role := r.Header.Get("Resolved-Role")
	locationCode := r.Header.Get("Resolved-Location")
	newToken := engines.SignToken(userID, username, role, tenantID, locationCode, newCredentialVersion)
	engines.RecordSignInFrom(r.Context(), tenantID, userID) // 49.2.1a
	// 49.11.7: a full-access sign-in is listed under Privileged sessions.
	engines.RecordPrivilegedSession(r.Context(), tenantID, userID, username, role, newToken, newCredentialVersion)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success", "token": newToken})
}
