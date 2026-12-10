package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"wholeops_erp/db"
	"wholeops_erp/engines"

	"golang.org/x/crypto/bcrypt"
)

// Admin-only user and role-permission management (Stage 21 QA fix): the
// "Users" and "Roles" sidebar items routed to view names the frontend
// router had no case for, always falling through to a "Module Setup
// Pending" placeholder despite admin-guide.md explicitly documenting a
// working Users screen ("New users are created as records in the system
// itself, via the Users screen"). None of this existed anywhere - no
// endpoint reads or writes tenant_default.users/role_permissions outside
// login/MFA/self-service-profile (a raw SQL table, not a generic doctype,
// so the existing /api/v1/doc/{doctype} engine can't reach it either).
// All handlers here are HR/Admin-only, matching every other admin screen's
// existing role check (e.g. handlers_integrations_admin.go).

// requireHRAdmin is the single shared admin gate every HR/Admin-only handler
// in this codebase calls through (17 call sites as of Stage 24 loophole
// review) - the one choke point to close loophole #1 (ERP_LOOPHOLES_ANALYSIS.md
// Critical #1, "Extension Token Scope Not Enforced in All Handlers") for all
// of them at once, rather than adding a Resolved-Purpose check to each
// handler individually. A SignExtensionToken carries no "role" claim, so
// role would already be "" here and fail the role check below - this
// explicit check is defense-in-depth against a future role_permissions-style
// misconfiguration ever granting "" a role, not a fix for a currently
// reachable bypass.
//
// Stage 125: a client's Admin passes too - it administers its own client.
// requireSuperAdmin is the same gate for the platform's developer views.
func requireHRAdmin(w http.ResponseWriter, r *http.Request, role string) bool {
	return requireAdminGate(w, r, engines.HasFullAccess(role))
}

func requireSuperAdmin(w http.ResponseWriter, r *http.Request, role string) bool {
	return requireAdminGate(w, r, engines.IsSuperAdmin(role))
}

// requireAdminCapability (Stage 132.15) is full access, or a role whose
// template holds this one admin capability by name (Setup Operator) - the
// in-handler twin of checkRouteCapability's LevelAdmin rule.
func requireAdminCapability(w http.ResponseWriter, r *http.Request, capability string) bool {
	role := r.Header.Get("Resolved-Role")
	return requireAdminGate(w, r, engines.HasFullAccess(role) || engines.RoleHasCapability(role, capability))
}

func requireAdminGate(w http.ResponseWriter, r *http.Request, allowed bool) bool {
	if r.Header.Get("Resolved-Purpose") == "extension" {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Extension tokens cannot access admin/configuration endpoints")
		return false
	}
	if !allowed {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "Only HR/Admin can access this")
		return false
	}
	return true
}

// forbidSupportUserTarget answers 404 when an admin action names the client's
// hidden support user (Stage 125.2): a client's Admin must not reset, move or
// switch off the account the platform operator opens the client with - and
// may not learn it exists.
func forbidSupportUserTarget(w http.ResponseWriter, r *http.Request, targetID string) bool {
	if engines.IsPlatformSupportUser(r.Header.Get("Resolved-Tenant-ID"), targetID) {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "User not found")
		return true
	}
	return false
}

// handleVerifyAuditLogChain (24.24) is the on-demand "checked periodically"
// half of the audit-log tamper-evidence checksum chain - an operator (or a
// future scheduled job) hits this to find out whether any row's checksum no
// longer matches its recomputed content, rather than only ever preventing
// tampering silently via the write-time chain in engines.LogAuditEvent.
func handleVerifyAuditLogChain(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method != http.MethodGet {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	intact, brokenAt, err := engines.VerifyAuditLogChain(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"intact": intact, "broken_at": brokenAt})
}

// 134.6 (47.10.1): most user accounts the admin user list returns, alphabetical by username.
const adminUserListCap = 2000

func handleListUsers(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	// supplier_code (26.4.10) is COALESCEd because it is null for every
	// non-supplier account, which is almost all of them. store_access /
	// stores (Stage 85.A2) are read through to_jsonb so the list still loads
	// on a schema the migration has not reached.
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, username, COALESCE(email, ''), role, status, location_code, COALESCE(supplier_code, ''),
		COALESCE(to_jsonb(u)->>'store_access', 'Inherit'), COALESCE((to_jsonb(u)->'stores')::text, '[]'),
		COALESCE(to_jsonb(u)->>'department', ''),
		COALESCE((SELECT e.id FROM %s.documents e WHERE e.doctype = 'Employee' AND e.deleted_at IS NULL AND e.data->>'user_id' = u.id
		          ORDER BY (e.status = 'Active') DESC LIMIT 1), ''),
		COALESCE(to_jsonb(u)->>'last_sign_in_at', ''), COALESCE(to_jsonb(u)->>'last_sign_in_ip', '')
		FROM %s.users u WHERE %s ORDER BY username LIMIT %d`, schema, schema, engines.NotSupportUserSQL("u"), adminUserListCap))
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()

	users := []map[string]interface{}{}
	for rows.Next() {
		var id, username, email, userRole, status, locationCode, supplierCode, storeAccess, storesJSON, department, employeeID, lastSignIn, lastSignInIP string
		if err := rows.Scan(&id, &username, &email, &userRole, &status, &locationCode, &supplierCode, &storeAccess, &storesJSON, &department, &employeeID, &lastSignIn, &lastSignInIP); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		stores := []string{}
		_ = json.Unmarshal([]byte(storesJSON), &stores)
		users = append(users, map[string]interface{}{
			"id": id, "username": username, "email": email, "role": userRole, "status": status, "location_code": locationCode,
			"supplier_code": supplierCode, "store_access": storeAccess, "stores": stores,
			// Stage 93.9: the person's department, and the employee it comes
			// from when HR links one.
			"department": department, "employee_id": employeeID,
			// Stage 49.2.1: "" until the account next signs in.
			"last_sign_in_at": lastSignIn,
			// Stage 47.16.3: where that sign-in came from, "" once cleared.
			"last_sign_in_ip": lastSignInIP,
		})
	}
	if err := rows.Err(); err != nil {
		log.Printf("handleListUsers: rows: %v", err)
	}
	_ = json.NewEncoder(w).Encode(users)
}

func handleListRoles(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	roles, err := tenantRoleNames(schema)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(roles)
}

// tenantRoleNames is every role the tenant knows about. It used to be
// DISTINCT users.role alone, so a role did not exist until someone held it -
// an admin could not set up "Purchase Clerk" and its permissions first and
// assign people afterwards (Stage 57.17). It is now the union of the role
// registry, the roles that have permissions, and the roles users hold. The
// registry is read separately and tolerantly, so this keeps answering on a
// schema the Stage 57 migration has not reached yet.
func tenantRoleNames(schema string) ([]string, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT role FROM %[1]s.users
		UNION SELECT role FROM %[1]s.role_permissions`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	roles := []string{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[strings.ToLower(name)] {
			return
		}
		seen[strings.ToLower(name)] = true
		roles = append(roles, name)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		add(name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if regRows, regErr := db.DB.Query(fmt.Sprintf(`SELECT name FROM %s.roles`, schema)); regErr == nil {
		for regRows.Next() {
			var name string
			if regRows.Scan(&name) == nil {
				add(name)
			}
		}
		if err := regRows.Err(); err != nil {
			return nil, err
		}
		regRows.Close()
	}
	add(engines.RoleAdmin) // built in (Stage 125), held or not
	sort.Strings(roles)
	return roles, nil
}

// roleNamePattern keeps role names to what reads well on a screen and in an
// audit line: letters, digits, spaces and a few separators, 2-60 characters.
var roleNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 &/_.-]{1,59}$`)

// handleCreateRole registers a new role (Stage 57.17). A role starts with no
// permissions at all - it can see nothing until the Roles screen grants it
// record types - which is the safe default for something an admin is still
// setting up.
func handleCreateRole(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}
	name := strings.Join(strings.Fields(req.Name), " ")
	if !roleNamePattern.MatchString(name) {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Role name must be 2-60 characters: letters, numbers, spaces and & / _ . -")
		return
	}
	// A name that normalises to the administrator role would silently grant
	// full admin rights (engines.IsSuperAdmin matches on the normalised key),
	// so it can never be created through this door.
	if engines.HasFullAccess(name) {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("%q is the built-in administrator role and cannot be created again.", name))
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	existing, err := tenantRoleNames(schema)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	for _, e := range existing {
		if strings.EqualFold(e, name) {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("A role named %q already exists.", e))
			return
		}
	}
	if _, err := db.DB.Exec(fmt.Sprintf(
		`INSERT INTO %s.roles (name, description, created_by) VALUES ($1, $2, $3)`, schema),
		name, strings.TrimSpace(req.Description), r.Header.Get("Resolved-Username")); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to create role.")
		return
	}
	engines.LogAuditEventCtx(r.Context(), tenantID, r.Header.Get("Resolved-Username"), "USER_MANAGEMENT", "ROLE_CREATED", fmt.Sprintf("Created role %s", name))
	// Stage 132.15: a new role named after a shipped template (Setup Operator,
	// Accountant...) starts with that template's access instead of none -
	// applied the way the role-template plan applies it, recorded with who
	// did it and revertible. Only a brand-new role: an existing one is never
	// rewritten here.
	out := map[string]string{"status": "success", "name": name}
	if tmpl, ok := engines.RoleTemplateFor(name); ok && strings.EqualFold(tmpl.Name, name) {
		if _, err := engines.ApplyRoleTemplateMigration(tenantID, []string{name}, r.Header.Get("Resolved-Username")); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "The role was created, but its template's access could not be applied: "+err.Error())
			return
		}
		out["template"] = tmpl.Name
	}
	_ = json.NewEncoder(w).Encode(out)
}

func handleCreateUser(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		Username     string `json:"username"`
		Password     string `json:"password"`
		Email        string `json:"email"`
		Role         string `json:"role"`
		LocationCode string `json:"location_code"`
		Department   string `json:"department"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}
	if req.Username == "" || req.Role == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "username and role are required")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	req.Role = strings.TrimSpace(req.Role)
	// 24.1: defaults to "HO" (the column's own DEFAULT) when omitted,
	// matching every existing user's behavior before this field existed.
	if req.LocationCode == "" {
		req.LocationCode = "HO"
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	actorUsername := r.Header.Get("Resolved-Username")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	// Stage 57.17: the role must be one the tenant has (built-in, or created
	// on the Roles screen). A typo used to create a user holding a role with
	// no permissions at all - a login that sees an empty app. The stored name
	// is the registered spelling, so "purchase clerk" lands as "Purchase Clerk".
	if knownRoles, roleErr := tenantRoleNames(schema); roleErr == nil {
		matched := ""
		for _, k := range knownRoles {
			if strings.EqualFold(k, req.Role) {
				matched = k
				break
			}
		}
		if matched == "" && !engines.HasFullAccess(req.Role) {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("Role %q does not exist yet - create it on the Roles screen first.", req.Role))
			return
		}
		if matched != "" {
			req.Role = matched
		}
	}
	// Stage 125 (D4): Super Admin is the platform operator's alone. A client's
	// top account is Admin; the operator reaches a client through the Control
	// Panel's Open instead of holding a login there. Only a Super Admin makes
	// another, and only in the operator's own client.
	if engines.IsSuperAdmin(req.Role) && (!engines.IsPlatformTenant(tenantID) || !engines.IsSuperAdmin(role)) {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Super Admin is kept for the platform operator. Give this person the Admin role.")
		return
	}

	// Stage 93.9: every person belongs to a department from day one (a
	// vendor's supplier-portal login excepted). Checked before the size limit
	// so a refusal names what is actually missing.
	var department interface{}
	if engines.DepartmentNeededForRole(req.Role) {
		if strings.TrimSpace(req.Department) == "" {
			writeAPIErrorDetail(w, r, "MASTER-0931", "", "Pick the user's department.")
			return
		}
		dept, err := engines.ResolveDepartmentReference(tenantID, req.Department)
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		department = dept
	}

	// 49.2.2: the shared baseline applies to an admin-chosen initial
	// password exactly as it does to a self-service change/reset.
	if err := engines.ValidatePasswordStrength(tenantID, req.Password, req.Username); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}

	// SAAS-0193 (Stage 25.8): checked before creating, not after - a tenant
	// with a configured max_users limit gets rejected instead of silently
	// exceeding it. No tenant_limits row for this tenant = no cap (open),
	// same as every other optional-config convention in this codebase.
	var activeUserCount int
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.users WHERE status = 'Active' AND %s`, schema, engines.NotSupportUserSQL("users"))).Scan(&activeUserCount); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	if err := engines.CheckTenantLimit(tenantID, "max_users", activeUserCount+1); err != nil {
		// Stage 50/AUD-06: CheckTenantLimit now returns a *ValidationError
		// (limit reached, handled as 422 above) or a wrapped operational
		// error (lookup itself failed) - the 500 fallback only applies to
		// the latter; writeEngineError still routes the ValidationError to
		// 422 via its own type check.
		writeEngineError(w, r, err, http.StatusInternalServerError)
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to hash password")
		return
	}

	// idle_timeout_minutes seeds from the tenant-configured default (Stage 28,
	// security.default_idle_timeout_minutes); the user can change their own on
	// the Profile screen afterwards. Falls back to the column DEFAULT behavior
	// (30) via the setting's own registered default.
	// 49.2.1: with the joiner approval on, the account starts Inactive.
	joinerStatus := "Active"
	if engines.IdentityChangeApprovalOn(tenantID) {
		joinerStatus = "Inactive"
	}
	_, err = db.DB.Exec(fmt.Sprintf(
		`INSERT INTO %s.users (id, username, password_hash, email, role, status, location_code, idle_timeout_minutes, must_change_password, department) VALUES ($1, $1, $2, $3, $4, $8, $5, $6, TRUE, $7)`, schema),
		req.Username, string(hash), req.Email, req.Role, req.LocationCode, engines.GetSettingInt(tenantID, "security.default_idle_timeout_minutes"), department, joinerStatus)
	if err != nil {
		msg := "Failed to create user."
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique constraint") {
			msg = fmt.Sprintf("Username %q is already taken.", req.Username)
		}
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, msg)
		return
	}

	engines.LogAuditEventCtx(r.Context(), tenantID, actorUsername, "USER_MANAGEMENT", "USER_CREATED", fmt.Sprintf("Created user %s with role %s", req.Username, req.Role))
	if joinerStatus == "Inactive" {
		reqID, reqErr := engines.RequestAccessChange(tenantID, engines.AccessChangeJoiner, req.Username, "new "+req.Role+" account", "", r.Header.Get("Resolved-User-ID"), role)
		if reqErr != nil {
			writeEngineError(w, r, reqErr, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "pending_approval", "request_id": reqID})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success"})
}

func handleSetUserStatus(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" || (req.Status != "Active" && req.Status != "Inactive") {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'id' and 'status' (Active or Inactive) are required")
		return
	}
	if forbidSupportUserTarget(w, r, req.ID) {
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	actorUsername := r.Header.Get("Resolved-Username")
	actorUserID := r.Header.Get("Resolved-User-ID")
	if req.ID == actorUserID && req.Status == "Inactive" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "You cannot deactivate your own account")
		return
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	if req.Status == "Active" {
		engines.MarkUserReactivated(schema, req.ID) // 49.2.1: a fresh dormant window
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET status = $1 WHERE id = $2`, schema), req.Status, req.ID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to update user status")
		return
	}

	// Stage 29.8: deactivating a user must end their live session now, not at
	// the end of the auth-state cache window.
	engines.InvalidateLiveUserState(tenantID, req.ID)

	engines.LogAuditEventCtx(r.Context(), tenantID, actorUsername, "USER_MANAGEMENT", "USER_STATUS_CHANGED", fmt.Sprintf("Set user %s status to %s", req.ID, req.Status))
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success"})
}

// handleSetUserLocation (24.1) is the update path for an existing user's
// location_code - e.g. a Store Manager transferred to a different store.
// Mirrors handleSetUserStatus's shape exactly. Stage 93.9: where the person
// sits is their store and their department, so it takes the department too
// (either or both); a user linked to an employee takes the employee's.
func handleSetUserLocation(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		ID           string  `json:"id"`
		LocationCode string  `json:"location_code"`
		Department   *string `json:"department"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" || (req.LocationCode == "" && req.Department == nil) {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'id' and 'location_code' (or 'department') are required")
		return
	}
	if forbidSupportUserTarget(w, r, req.ID) {
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	actorUsername := r.Header.Get("Resolved-Username")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	if req.Department != nil {
		dept, err := engines.SetUserDepartment(tenantID, req.ID, *req.Department)
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		engines.LogAuditEventCtx(r.Context(), tenantID, actorUsername, "USER_MANAGEMENT", "USER_DEPARTMENT_CHANGED", fmt.Sprintf("Set user %s department to %s", req.ID, dept))
		if req.LocationCode == "" {
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "success", "department": dept})
			return
		}
	}

	// 49.2.1: with the joiner / mover approval on, a store change waits for a second admin.
	if engines.IdentityChangeApprovalOn(tenantID) {
		var current string
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(location_code, '') FROM %s.users WHERE id = $1`, schema), req.ID).Scan(&current)
		if current != req.LocationCode {
			reqID, reqErr := engines.RequestAccessChange(tenantID, engines.AccessChangeMover, req.ID, "store "+current+" to "+req.LocationCode, req.LocationCode, r.Header.Get("Resolved-User-ID"), role)
			if reqErr != nil {
				writeEngineError(w, r, reqErr, http.StatusUnprocessableEntity)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "pending_approval", "request_id": reqID})
			return
		}
	}

	if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET location_code = $1 WHERE id = $2`, schema), req.LocationCode, req.ID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to update user location")
		return
	}

	// Stage 29.8: location is now resolved live per request (it drives
	// location-scoped object filtering), so a transfer must invalidate the
	// cached state too or the user keeps seeing their old store's data.
	engines.InvalidateLiveUserState(tenantID, req.ID)

	engines.LogAuditEventCtx(r.Context(), tenantID, actorUsername, "USER_MANAGEMENT", "USER_LOCATION_CHANGED", fmt.Sprintf("Set user %s location to %s", req.ID, req.LocationCode))
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success"})
}

// handleRequestPasswordReset (49.2.4) is the admin-assisted "helpdesk"
// password reset - the gap the 2026-09-08 handover note flagged explicitly:
// there was no admin-driven way to reset another user's password at all,
// only self-service change/reset. A target with an ordinary role is reset
// immediately, the same shape handleAdminResetUserMFA already uses for MFA.
// A target who is a Super Admin instead routes through
// engines.RequestAdminPasswordReset's dual-control path - see its own doc
// comment for why.
func handleRequestPasswordReset(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
		return
	}
	var req struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'id' is required")
		return
	}
	if forbidSupportUserTarget(w, r, req.ID) {
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	actorUserID := r.Header.Get("Resolved-User-ID")
	if req.ID == actorUserID {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Use Change Password on your own Profile screen to reset your own password")
		return
	}

	result, err := engines.RequestAdminPasswordReset(tenantID, actorUserID, role, req.ID, req.Reason)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	status := "pending_approval"
	if result.Immediate {
		status = "success"
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"status":        status,
		"document_id":   result.DocumentID,
		"temp_password": result.TempPassword,
		"detail":        result.Detail,
	})
}

// rolePermissionRow is one record type's rights for a role.
type rolePermissionRow struct {
	DoctypeName string `json:"doctype_name"`
	AllowRead   bool   `json:"allow_read"`
	AllowCreate bool   `json:"allow_create"`
	AllowUpdate bool   `json:"allow_update"`
	AllowDelete bool   `json:"allow_delete"`
}

func handleRolePermissions(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	switch r.Method {
	case http.MethodGet:
		rows, err := db.DB.Query(fmt.Sprintf(
			`SELECT role, doctype_name, allow_read, allow_create, allow_update, allow_delete FROM %s.role_permissions ORDER BY role, doctype_name`, schema))
		if err != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
			return
		}
		defer rows.Close()

		grants := []map[string]interface{}{}
		for rows.Next() {
			var roleName, doctypeName string
			var allowRead, allowCreate, allowUpdate, allowDelete bool
			if err := rows.Scan(&roleName, &doctypeName, &allowRead, &allowCreate, &allowUpdate, &allowDelete); err != nil {
				writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
				return
			}
			grants = append(grants, map[string]interface{}{
				"role": roleName, "doctype_name": doctypeName,
				"allow_read": allowRead, "allow_create": allowCreate, "allow_update": allowUpdate, "allow_delete": allowDelete,
			})
		}
		if err := rows.Err(); err != nil {
			log.Printf("handleRolePermissions: rows: %v", err)
		}
		_ = json.NewEncoder(w).Encode(grants)

	case http.MethodPost:
		var req struct {
			Role        string `json:"role"`
			DoctypeName string `json:"doctype_name"`
			// DoctypeNames (Stage 57.17) grants the same rights on several
			// record types in one call - how the Roles screen gives a role a
			// whole module ("this user sees Procurement only") without a
			// request per record type.
			DoctypeNames []string `json:"doctype_names"`
			AllowRead    bool     `json:"allow_read"`
			AllowCreate  bool     `json:"allow_create"`
			AllowUpdate  bool     `json:"allow_update"`
			AllowDelete  bool     `json:"allow_delete"`
			// Grants (Stage 79) carries each record type's own rights, so the
			// Roles screen saves a whole role's module-by-module ticks in one
			// transaction instead of a request per combination.
			Grants []rolePermissionRow `json:"grants"`
			// Stage 49.3.6: why (recorded with the change), preview (answer
			// what the save would do and save nothing) and end_sessions
			// (sign the role's users out even for a change that would not).
			Reason      string `json:"reason"`
			Preview     bool   `json:"preview"`
			EndSessions bool   `json:"end_sessions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
			return
		}
		req.Role = strings.TrimSpace(req.Role)
		names := req.DoctypeNames
		if req.DoctypeName != "" {
			names = append([]string{req.DoctypeName}, names...)
		}
		grants := make([]rolePermissionRow, 0, len(names)+len(req.Grants))
		for _, name := range names {
			grants = append(grants, rolePermissionRow{name, req.AllowRead, req.AllowCreate, req.AllowUpdate, req.AllowDelete})
		}
		for _, g := range req.Grants {
			if g.DoctypeName = strings.TrimSpace(g.DoctypeName); g.DoctypeName != "" {
				grants = append(grants, g)
			}
		}
		if req.Role == "" || len(grants) == 0 {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Fields 'role' and 'doctype_name' (or 'doctype_names' or 'grants') are required")
			return
		}
		// Stage 49.3.6: one engine path records the before/after evidence,
		// flags dangerous grants and ends the sessions a high-risk reduction
		// must not leave open (engines/role_grant_change.go).
		change := engines.RoleGrantChangeRequest{
			Role: req.Role, Actor: r.Header.Get("Resolved-Username"), ActorUserID: r.Header.Get("Resolved-User-ID"),
			Reason: req.Reason, EndSessions: req.EndSessions,
		}
		if change.Actor == "" {
			change.Actor = change.ActorUserID
		}
		for _, g := range grants {
			change.Grants = append(change.Grants, engines.RoleGrantInput{Doctype: g.DoctypeName,
				Read: g.AllowRead, Create: g.AllowCreate, Update: g.AllowUpdate, Delete: g.AllowDelete})
		}
		if req.Preview {
			preview, err := engines.PreviewRoleGrantChange(tenantID, change)
			if err != nil {
				writeEngineError(w, r, err, http.StatusUnprocessableEntity)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "preview", "preview": preview})
			return
		}
		result, err := engines.ChangeRoleGrants(r.Context(), tenantID, change)
		if err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "success", "granted": len(grants),
			"change_id": result.ChangeID, "sessions_ended": result.SessionsEnded,
			"high_risk": result.Preview.HighRisk, "dangerous_gained": result.Preview.DangerousGained,
			"dangerous_removed": result.Preview.DangerousRemoved})

	default:
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed.")
	}
}

// --- Stage 47.7: audit evidence verification and checkpoints ---------------

// handleVerifyAuditEvidence replaces the chain verifier for callers that want
// the Stage 47.7 answer: per-row signature verification plus checkpoint
// verification, and an explicit statement of what was NOT covered.
//
// The older GET /admin/audit-logs/verify is deliberately left in place and
// unchanged. It reports on the legacy `checksum` chain, which still exists on
// historical rows; removing it would delete the only view of that data. The
// two answer different questions and say so.
func handleVerifyAuditEvidence(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	result, err := engines.VerifyAuditEvidence(tenantID)
	engines.RecordAuditVerification(tenantID, result, err) // 49.11.1
	if err != nil {
		// A verifier that cannot run is NOT a passing verifier, and must never
		// be reported as one (47.7.7).
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError,
			"Audit verification could not be completed - treat the evidence as unverified, not as intact.")
		return
	}
	// "Alert on missing verification, not just explicit failure": how long
	// since anything was checkpointed at all.
	overdue, since, _ := engines.AuditVerificationOverdue(tenantID, 48*time.Hour)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"verification":          result,
		"verification_overdue":  overdue,
		"hours_since_last_seal": int(since.Hours()),
	})
}

// handleWriteAuditCheckpoint seals everything written since the last
// checkpoint. Exposed as well as scheduled so an operator can take a seal
// immediately before an export, a restore drill or an auditor's visit.
func handleWriteAuditCheckpoint(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	cp, err := engines.WriteAuditCheckpoint(tenantID, "Periodic")
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to write an audit checkpoint")
		return
	}
	if cp == nil {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"checkpointed": false, "reason": "no new audit rows since the last checkpoint",
		})
		return
	}
	_ = json.NewEncoder(w).Encode(cp)
}

// handleSealLegacyAudit (47.7.4, 103.4.1) takes the one boundary checkpoint
// over audit rows that were written before signing existed. It claims nothing
// about who wrote them; from the seal on, a changed row shows in the digest.
// Nothing new to seal is a clean "sealed": false, not an error.
func handleSealLegacyAudit(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	cp, err := engines.SealLegacyAuditRows(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to seal the older audit rows")
		return
	}
	if cp == nil {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"sealed": false, "reason": "no audit rows are waiting to be sealed"})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"sealed": true, "checkpoint": cp})
}

// handleRunAuditArchive triggers 47.7.6's archive pass on demand - an
// operator preparing for an auditor's visit or clearing a legacy backlog
// need not wait for the daily scheduler. allow_large_windows, when true,
// is the one way to process a window over maxRowsPerArchiveWindow: a
// deliberate choice, never the schedule's default.
func handleRunAuditArchive(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		AllowLargeWindows bool `json:"allow_large_windows"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeAPIErrorGeneric(w, r, http.StatusBadRequest, "Invalid request body")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	result, err := engines.RunAuditArchive(tenantID, req.AllowLargeWindows)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Archive pass failed: "+err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

// handleListAuditArchives lists archive metadata for the audit-log screen's
// archive tab - deliberately without row content, which ReadAuditArchive
// (query) and ExportAuditArchive (download) exist to fetch on demand.
func handleListAuditArchives(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	archives, err := engines.ListAuditArchives(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to list audit archives")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"archives": archives})
}

// handleReadAuditArchive is the query endpoint: decrypts, verifies and
// returns one archive's full content. The UI/caller filters client-side for
// now - these windows are checkpoint-sized (bounded well below
// maxRowsPerArchiveWindow for anything the automatic pass ever wrote), not
// the unbounded exports 47.10 is about.
func handleReadAuditArchive(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	archiveID := r.PathValue("id")
	manifest, err := engines.ReadAuditArchive(tenantID, archiveID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "Could not read archive: "+err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(manifest)
}

// handleExportAuditArchive is the same verified read as handleReadAuditArchive,
// returned as a downloadable file instead of an inline JSON body - the
// distinct requirement export drills for, per 47.7.6.
func handleExportAuditArchive(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	archiveID := r.PathValue("id")
	manifest, err := engines.ReadAuditArchive(tenantID, archiveID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusNotFound, "Could not read archive: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", attachmentDisposition("audit_archive_"+archiveID+".json"))
	_ = json.NewEncoder(w).Encode(manifest)
}

// handleRestoreAuditArchive is the restore drill's HTTP face - also the real
// legal-recovery path. restoredBy is the authenticated caller, not a
// client-supplied field: RestoreAuditArchive records it on the signed
// restore-event audit row, so it must be the identity the request actually
// authenticated as.
func handleRestoreAuditArchive(w http.ResponseWriter, r *http.Request) {
	role := r.Header.Get("Resolved-Role")
	if !requireHRAdmin(w, r, role) {
		return
	}
	if r.Method != http.MethodPost {
		writeAPIErrorGeneric(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	archiveID := r.PathValue("id")
	restoredBy := r.Header.Get("Resolved-User-ID")
	result, err := engines.RestoreAuditArchive(tenantID, archiveID, restoredBy)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusBadRequest, "Restore failed: "+err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

// handleRoleGrantChanges lists a role's change history (Stage 49.3.6): who
// changed it, why, the dangerous grants gained or lost, and whether a later
// rollback undid it. Evidence only; newest first.
func handleRoleGrantChanges(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	role := strings.TrimSpace(r.URL.Query().Get("role"))
	if role == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'role' is required")
		return
	}
	changes, err := engines.ListRoleGrantChanges(r.Header.Get("Resolved-Tenant-ID"), role)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to read the role's changes")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"changes": changes})
}

// handleRoleGrantRollback undoes one saved role change as a change of its own
// (Stage 49.3.6): later decisions stand and a dangerous grant is never handed
// back. The reason is required.
func handleRoleGrantRollback(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	var req struct {
		ChangeID string `json:"change_id"`
		Reason   string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.ChangeID) == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Field 'change_id' is required")
		return
	}
	actor := r.Header.Get("Resolved-Username")
	if actor == "" {
		actor = r.Header.Get("Resolved-User-ID")
	}
	result, outcome, err := engines.RollbackRoleGrantChange(r.Context(), r.Header.Get("Resolved-Tenant-ID"),
		strings.TrimSpace(req.ChangeID), actor, r.Header.Get("Resolved-User-ID"), req.Reason)
	if err != nil {
		writeEngineError(w, r, err, http.StatusUnprocessableEntity)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "success", "change_id": result.ChangeID,
		"sessions_ended": result.SessionsEnded, "restored": outcome.Restored, "superseded": outcome.Superseded,
		"withheld": outcome.Withheld, "gone": outcome.Gone})
}

// handleRoleLanding (Stage 47.14.5): GET lists the screens a role can land
// on and every role's landing (stored, else its template's); POST sets or
// clears one role's.
func handleRoleLanding(w http.ResponseWriter, r *http.Request) {
	if !requireHRAdmin(w, r, r.Header.Get("Resolved-Role")) {
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if r.Method == http.MethodPost {
		var req struct {
			Role string `json:"role"`
			View string `json:"view"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
			return
		}
		if err := engines.SetRoleLanding(tenantID, req.Role, req.View, r.Header.Get("Resolved-Username")); err != nil {
			writeEngineError(w, r, err, http.StatusUnprocessableEntity)
			return
		}
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	names, err := tenantRoleNames(schema)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	type entry struct {
		View     string `json:"view"`
		Template bool   `json:"template,omitempty"`
	}
	roles := map[string]entry{}
	for _, n := range names {
		v, fromTemplate := engines.ResolveRoleLanding(tenantID, n)
		roles[n] = entry{View: v, Template: fromTemplate}
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": "success", "options": engines.LandingChoices(), "roles": roles})
}
