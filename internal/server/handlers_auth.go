package server

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"wholeops_erp/db"
	"wholeops_erp/engines"

	"golang.org/x/crypto/bcrypt"
)

// Login and TOTP MFA enrollment/activation/verification handlers.

func handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		// Stage 125.8: a remembered browser's token, standing in for the
		// authenticator code (never the password) - see mfa_trusted_devices.go.
		DeviceToken string `json:"device_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}

	// Stage 38.7: an expired sandbox tenant refuses new logins with the same
	// generic failure as a bad password - a caller learns their session is
	// dead, not why, the same choice the account-lockout check below makes.
	if expired, _ := engines.IsSandboxExpired(tenantID); expired {
		writeAPIError(w, r, "USERAC-0021", "")
		return
	}

	// 49.1.5: a suspended or deprovisioning tenant refuses new logins with the
	// same generic failure, for the same reason the sandbox check above does -
	// a caller learns the credential did not work, not why. The sessions that
	// tenant already issued are cut off separately, by the tenant gate in
	// engines.ResolveLiveUserState. A database failure here is NOT a refusal:
	// it must not sign a whole tenant out because one query blipped.
	operational, tenantErr := engines.TenantIsOperational(tenantID)
	if tenantErr != nil && !errors.Is(tenantErr, engines.ErrTenantNotRegistered) {
		writeAPIErrorGeneric(w, r, http.StatusServiceUnavailable, "Login is temporarily unavailable")
		return
	}
	if tenantErr != nil || !operational {
		writeAPIError(w, r, "USERAC-0021", "")
		return
	}

	// 195.1: once Guide's key is set, a browser driven by automation signs in
	// only with that key. Without it the caller gets the same generic failure
	// as a bad password, like the two checks above; why is told to the admin
	// in the audit log, never to the caller.
	if automatedSignInRefused(r) {
		// LOGIN, not LOGIN_ABUSE: that action fires the Urgent "password spray" detection.
		engines.LogAuditEventCtx(r.Context(), tenantID, "system", "LOGIN", "AUTOMATED_SIGN_IN_REFUSED", fmt.Sprintf("address %s: an automated browser without Guide's key tried to sign in as %q", clientIP(r), req.Username))
		writeAPIError(w, r, "USERAC-0021", "")
		return
	}

	// 134.5 (login_abuse.go): inside a backoff wait the password is not even
	// checked. Keyed by the name as typed, so it says nothing about the name.
	addr := clientIP(r)
	if wait := loginBackoffWait(tenantID, req.Username, addr); wait > 0 {
		w.Header().Set("Retry-After", fmt.Sprint(int(wait.Seconds())+1))
		writeAPIErrorGeneric(w, r, http.StatusTooManyRequests, "Too many sign-in attempts with this name. Try again in "+loginWaitText(wait)+".")
		return
	}
	loginFailure := func() {
		name := req.Username
		if len(name) > 80 {
			name = name[:80]
		}
		spray, distributed := loginFailed(tenantID, req.Username, addr)
		if spray {
			engines.LogAuditEventCtx(r.Context(), tenantID, "system", "LOGIN_ABUSE", "PASSWORD_SPRAY_SUSPECTED", fmt.Sprintf("address %s failed sign-ins for %d or more user names within 15 minutes", addr, loginWatchReport))
		}
		if distributed {
			engines.LogAuditEventCtx(r.Context(), tenantID, "system", "LOGIN_ABUSE", "DISTRIBUTED_GUESSING_SUSPECTED", fmt.Sprintf("user name %q failed sign-ins from %d or more addresses within 15 minutes", name, loginWatchReport))
		}
	}

	var u struct {
		ID                string
		Username          string
		PasswordHash      string
		Role              string
		LocationCode      string
		FailedLoginCount  int
		IsLocked          bool
		CredentialVersion int
	}

	// Query user details. is_locked is computed in SQL (locked_until > NOW())
	// rather than scanned and compared in Go - a real bug caught live while
	// verifying this: lib/pq returns a tz-naive `timestamp` column's value
	// tagged as UTC, but this app server's local clock is IST (UTC+5:30), so
	// comparing time.Now() (local) against the scanned value directly made a
	// genuinely-expired lock look like it was still ~5.5 hours in the
	// future. Computing the comparison in Postgres, against Postgres's own
	// NOW(), sidesteps any app-server-vs-database clock/timezone
	// reconciliation entirely rather than trying to get it right in Go.
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT id, username, password_hash, role, location_code, failed_login_count, (locked_until IS NOT NULL AND locked_until > NOW()), credential_version
		FROM %s.users
		WHERE username = $1 AND status = 'Active'`, schema), req.Username).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.LocationCode, &u.FailedLoginCount, &u.IsLocked, &u.CredentialVersion)
	if err != nil {
		// Generic security error message, after the same bcrypt time a real
		// account costs (134.5).
		spendLoginHashTime(req.Password)
		loginFailure()
		writeAPIError(w, r, "USERAC-0021", "")
		return
	}

	// Account-level brute-force lockout (Stage 14.21-14.24), independent of
	// and in addition to the existing IP-scoped rate limiter (Stage 13.14) -
	// that one alone doesn't slow down an attempt distributed across many
	// IPs against a single account. Deliberately the same generic error
	// message as every other login failure here - a distinguishable "your
	// account is locked" response would let an attacker confirm the
	// username is valid, the exact leak this endpoint's error messages
	// have consistently avoided elsewhere (e.g. a deactivated Employee).
	//
	// 134.5: the lock cannot be used to keep the person out - the right
	// password from a browser they proved with their authenticator (a
	// remembered device, Stage 125.8) signs in through it and clears it.
	pwErr := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password))
	if u.IsLocked {
		if pwErr != nil || req.DeviceToken == "" || !engines.TrustedMFADevice(tenantID, u.ID, req.DeviceToken, u.CredentialVersion) {
			loginFailure()
			writeAPIError(w, r, "USERAC-0021", "")
			return
		}
		engines.LogAuditEventCtx(r.Context(), tenantID, u.Username, "LOGIN", "LOCK_PASSED_REMEMBERED_DEVICE", "Account was locked by failed sign-ins; correct password from a remembered device signed in and cleared the lock")
	}

	// 49.2.2: bcrypt only, fails closed. This used to also accept an exact
	// string match against the stored password_hash ("fallback check for
	// local seed configs") - every seeded hash in db/migrations/migration.sql is a real
	// bcrypt hash, so that fallback had no legitimate caller, and its
	// failure mode is the wrong direction for a security control: if
	// password_hash were ever a plaintext value (a bad migration, a manual
	// SQL fix, test debris), that comparison would authenticate anyone who
	// typed the literal stored string, via a non-constant-time `!=`. Fail
	// closed instead - bcrypt is the only accepted credential form.
	if err = pwErr; err != nil {
		loginFailure()
		newCount := u.FailedLoginCount + 1
		if newCount >= accountLockoutThresholdFor(tenantID) {
			// NOW() + make_interval(...) is also computed in Postgres for the
			// same reason as the is_locked check above - the lockout window's
			// end time must be reckoned against the same clock it's later
			// compared to.
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET failed_login_count = $1, locked_until = NOW() + make_interval(mins => $2) WHERE id = $3`, schema),
				newCount, accountLockoutDurationMinutesFor(tenantID), u.ID)
			// Stage 49.11.1: the lock itself is a credential-lifecycle event.
			engines.LogAuditEventCtx(r.Context(), tenantID, u.Username, "LOGIN", "ACCOUNT_LOCKED", fmt.Sprintf("Locked for %d minutes after %d failed sign-ins", accountLockoutDurationMinutesFor(tenantID), newCount))
		} else {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET failed_login_count = $1 WHERE id = $2`, schema), newCount, u.ID)
		}
		writeAPIError(w, r, "USERAC-0021", "")
		return
	}

	// Correct password: clear any accumulated failure count/lock.
	loginSucceeded(tenantID, req.Username, addr)
	if u.FailedLoginCount > 0 {
		_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET failed_login_count = 0, locked_until = NULL WHERE id = $1`, schema), u.ID)
	}

	// 49.2.2: adaptive-hashing cost migration. bcrypt.DefaultCost can rise in
	// a future Go release (it has before); a hash minted under an older,
	// weaker cost is transparently upgraded the moment its plaintext is next
	// available - right here, at a successful login - rather than requiring
	// every account to change its password to benefit. Not a credential
	// change from the user's point of view, so credential_version is not
	// bumped and no other session is affected. Best-effort: a failure here
	// must not fail the login that already succeeded.
	if cost, costErr := bcrypt.Cost([]byte(u.PasswordHash)); costErr == nil && cost < bcrypt.DefaultCost {
		if upgraded, hashErr := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost); hashErr == nil {
			_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.users SET password_hash = $1 WHERE id = $2`, schema), string(upgraded), u.ID)
		}
	}

	// 49.1.5: the one-time credential handed over at provisioning is not a
	// standing password. While it is unrotated the successful response says so;
	// once its window has closed the account is refused - generically, like
	// every other failure here - until an operator reissues one with
	// `tenantctl rotate-bootstrap`, which is recorded in the tenant's evidence
	// trail. Evaluated for every account, not just 'admin': the check keys on
	// the stored hash matching the one that was issued, so it can only ever be
	// true for the account that credential was minted for.
	bootstrapState, bootstrapExpiry, bootstrapErr := engines.EvaluateTenantBootstrapCredential(tenantID, u.PasswordHash)
	if bootstrapErr == nil && bootstrapState == engines.BootstrapExpired {
		engines.LogAuditEventCtx(r.Context(), tenantID, u.Username, "LOGIN", "BOOTSTRAP_CREDENTIAL_EXPIRED",
			"Password correct, but it is the one-time provisioning credential and its rotation window has closed")
		_ = engines.RecordTenantLifecycleEvent(tenantID, engines.TenantEventBootstrapExpired, u.Username,
			"login refused: the one-time provisioning credential was never rotated and has expired")
		writeAPIError(w, r, "USERAC-0021", "")
		return
	}

	// MFA-mandatory roles (SEC-V2 Sec.12) never get a full session token
	// straight out of /login - they're routed into enrollment (first time)
	// or a TOTP challenge (subsequently) instead. Stage 125.8: unless this
	// browser was remembered after a correct code; it then counts as the
	// code, and the password above was still checked.
	rememberedDevice := false
	if engines.RequiresMFAAtLogin(tenantID, u.ID, u.Role) && req.DeviceToken != "" {
		if enabled, _, mfaErr := engines.GetUserMFAStatus(tenantID, u.ID); mfaErr == nil && enabled &&
			engines.TrustedMFADevice(tenantID, u.ID, req.DeviceToken, u.CredentialVersion) {
			rememberedDevice = true
			engines.LogAuditEventCtx(r.Context(), tenantID, u.Username, "LOGIN", "MFA_REMEMBERED_DEVICE", "Password correct; authenticator code skipped on a remembered device")
		}
	}
	if engines.RequiresMFAAtLogin(tenantID, u.ID, u.Role) && !rememberedDevice {
		enabled, _, mfaErr := engines.GetUserMFAStatus(tenantID, u.ID)
		if mfaErr != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to resolve MFA status")
			return
		}
		if !enabled {
			enrollToken := engines.SignPurposeToken(u.ID, u.Username, tenantID, "mfa_enroll", 10*time.Minute)
			engines.LogAuditEventCtx(r.Context(), tenantID, u.Username, "LOGIN", "MFA_ENROLLMENT_REQUIRED", "Password correct; TOTP enrollment required before a session can be issued")
			enrollResp := map[string]interface{}{
				"mfa_enrollment_required": true,
				"enrollment_token":        enrollToken,
			}
			// 49.1.5: this is the path a freshly provisioned tenant admin
			// actually takes on their first login, so the rotation notice has
			// to be here as well as on the plain token response below.
			if bootstrapState == engines.BootstrapPending {
				enrollResp["must_rotate_password"] = true
				if bootstrapExpiry != nil {
					enrollResp["password_rotation_due"] = bootstrapExpiry.Format(time.RFC3339)
				}
			}
			_ = json.NewEncoder(w).Encode(enrollResp)
			return
		}
		challengeToken := engines.SignPurposeToken(u.ID, u.Username, tenantID, "mfa_challenge", 5*time.Minute)
		engines.LogAuditEventCtx(r.Context(), tenantID, u.Username, "LOGIN", "MFA_CHALLENGE_ISSUED", "Password correct; awaiting TOTP code")
		passkeyIDs, _ := engines.PasskeyCredentialIDs(tenantID, u.ID) // 49.2.3
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"mfa_required":      true,
			"passkey_available": len(passkeyIDs) > 0,
			"challenge_token":   challengeToken,
			// Stage 125.8: 0 hides "Remember this device".
			"remember_days": engines.MFARememberDays(tenantID),
		})
		return
	}

	// 24.1: the user's own location_code, not a hardcoded "HO" - this used to
	// silently defeat every location-scoped authorization check in
	// handleGenericDoc (a Store Manager's token claimed "HO" access same as
	// everyone else's). Falls back to "HO" for legacy rows via the column's
	// own DEFAULT (db/migrations/migrations_stage24_security.sql), so an unassigned
	// user behaves exactly as before rather than losing access.
	token := engines.SignToken(u.ID, u.Username, u.Role, tenantID, u.LocationCode, u.CredentialVersion)
	engines.RecordSignInFrom(r.Context(), tenantID, u.ID) // 49.2.1: dormant-account clock
	// 49.11.7: a full-access sign-in is listed under Privileged sessions.
	engines.RecordPrivilegedSession(r.Context(), tenantID, u.ID, u.Username, u.Role, token, u.CredentialVersion)

	engines.LogAuditEventCtx(r.Context(), tenantID, u.Username, "LOGIN", "SUCCESS", fmt.Sprintf("User logged in successfully with role %s", u.Role))

	resp := map[string]string{
		"token": token,
		// Stage 40.3: the canonical name, so the profile chip never shows the
		// pre-rename spelling on a database that has not been migrated yet.
		"role": engines.CanonicalRole(u.Role),
		"user": u.Username,
	}
	// Stage 57.17: an administrator chose this password, so the shell goes
	// straight to "set your own password" instead of the app. apiMiddleware
	// enforces the same thing on every other call; this just saves the user
	// a failed screen load first.
	if live, liveErr := engines.ResolveLiveUserState(tenantID, u.ID); liveErr == nil && live.MustChangePassword {
		resp["password_change_required"] = "true"
	}
	// 49.1.5: still on the one-time provisioning credential. The session is
	// issued - refusing it outright would strand a tenant whose only account is
	// this one - but the caller is told, and told when it stops working.
	if bootstrapState == engines.BootstrapPending {
		resp["must_rotate_password"] = "true"
		if bootstrapExpiry != nil {
			resp["password_rotation_due"] = bootstrapExpiry.Format(time.RFC3339)
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// handleMFAEnroll issues a fresh (pending, not-yet-active) TOTP secret for
// the account named in a mfa_enroll purpose token. Safe to call more than
// once before activation - each call simply replaces the pending secret.
func handleMFAEnroll(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Resolved-Purpose") != "mfa_enroll" {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "This endpoint requires a pending MFA enrollment token from /api/v1/login")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")
	username := r.Header.Get("Resolved-Username")

	secret, err := engines.GenerateTOTPSecret()
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to generate MFA secret")
		return
	}
	if err := engines.SetPendingMFASecret(tenantID, userID, secret); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to store MFA secret")
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]string{
		"secret":      secret,
		"otpauth_url": engines.BuildOTPAuthURL(secret, username, "Wholeops ERP"),
	})
}

// handleMFAActivate confirms a pending TOTP secret by verifying a code
// against it, activates MFA for the account, and - since this is also the
// completion of the original login attempt - issues the real session token.
func handleMFAActivate(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Resolved-Purpose") != "mfa_enroll" {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "This endpoint requires a pending MFA enrollment token from /api/v1/login")
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")

	_, secret, err := engines.GetUserMFAStatus(tenantID, userID)
	if err != nil || secret == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "No pending MFA enrollment found - call /api/v1/auth/mfa/enroll first")
		return
	}
	if !engines.VerifyTOTPCode(tenantID, secret, req.Code) {
		writeAPIError(w, r, "USERAC-0025", "")
		return
	}
	if err := engines.ActivateMFA(tenantID, userID); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to activate MFA")
		return
	}

	role, username, locationCode, credentialVersion, err := engines.LookupUserRoleAndUsername(tenantID, userID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "MFA activated but failed to issue session")
		return
	}

	// 32.5: recovery codes are minted here, at the one moment the user is
	// guaranteed to be looking at a setup screen. A failure to generate or
	// store them is NOT fatal to the login - MFA is already active and the
	// session is already earned, so refusing the token here would lock out an
	// account that just successfully enrolled. The user is told instead, and
	// can mint a set from their profile.
	recoveryCodes, recErr := engines.GenerateRecoveryCodes()
	if recErr == nil {
		recErr = engines.ReplaceRecoveryCodes(tenantID, userID, recoveryCodes)
	}
	if recErr != nil {
		recoveryCodes = nil
		// 206.5: the correlation id, not the user name - that column is a uuid.
		engines.LogSystemError(tenantID, r.Header.Get("Resolved-Correlation-ID"), "Medium", "User Access & Security",
			fmt.Sprintf("failed to issue MFA recovery codes for %s: %v", username, recErr), "")
	}

	token := engines.SignToken(userID, username, role, tenantID, locationCode, credentialVersion)
	engines.RecordSignInFrom(r.Context(), tenantID, userID) // 49.2.1
	// 49.11.7: a full-access sign-in is listed under Privileged sessions.
	engines.RecordPrivilegedSession(r.Context(), tenantID, userID, username, role, token, credentialVersion)
	engines.LogAuditEventCtx(r.Context(), tenantID, username, "LOGIN", "MFA_ENROLLED_AND_VERIFIED", "TOTP enrollment completed and verified")
	if len(recoveryCodes) > 0 {
		engines.LogAuditEventCtx(r.Context(), tenantID, username, "LOGIN", "MFA_RECOVERY_CODES_ISSUED",
			fmt.Sprintf("%d single-use recovery codes issued at enrollment", len(recoveryCodes)))
	}
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"token":          token,
		"role":           engines.CanonicalRole(role),
		"user":           username,
		"recovery_codes": recoveryCodes,
	})
}

// handleForgotPassword (24.28) is deliberately identical-response
// regardless of whether usernameOrEmail matched a real account - matching
// handleLogin's own USERAC-0021 generic-error convention, so this endpoint
// can't be used to enumerate valid usernames/emails.
func handleForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UsernameOrEmail string `json:"username_or_email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	// resetLinkBase points at this app's own frontend reset screen; the
	// token is appended as a query param by RequestPasswordReset. No
	// separate PUBLIC_APP_URL setting exists in this codebase yet, so this
	// reuses the request's own Origin when present (same-origin frontend,
	// the only deployment shape this app has today) and falls back to the
	// relative path otherwise.
	// 186.2: the sign-in page's own reset step (app.js showResetForm). The
	// token rides in the hash, so it never reaches a server or proxy log;
	// "/reset-password.html" never existed.
	resetLinkBase := "/#password_reset"
	if origin := r.Header.Get("Origin"); origin != "" {
		resetLinkBase = origin + resetLinkBase
	}
	if err := engines.RequestPasswordReset(tenantID, strings.TrimSpace(req.UsernameOrEmail), resetLinkBase); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to process request")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "If an account matches, a reset link has been sent."})
}

// handleResetPassword (24.28) completes a reset using the token minted by
// handleForgotPassword. Unlike that endpoint, this one's error IS specific
// (invalid/expired token) - there's no enumeration risk in confirming a
// token itself is bad, only in confirming which usernames/emails exist.
func handleResetPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	if err := engines.CompletePasswordReset(tenantID, strings.TrimSpace(req.Token), req.NewPassword); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "success"})
}

// handleMFAVerify completes login for an already-enrolled MFA account by
// checking a TOTP code against the stored active secret.
func handleMFAVerify(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Resolved-Purpose") != "mfa_challenge" {
		writeAPIErrorGeneric(w, r, http.StatusForbidden, "This endpoint requires an MFA challenge token from /api/v1/login")
		return
	}
	var req struct {
		Code           string `json:"code"`
		RememberDevice bool   `json:"remember_device"` // Stage 125.8
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "Invalid request payload")
		return
	}

	tenantID := r.Header.Get("Resolved-Tenant-ID")
	userID := r.Header.Get("Resolved-User-ID")

	enabled, secret, err := engines.GetUserMFAStatus(tenantID, userID)
	if err != nil || !enabled || secret == "" {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, "MFA is not enrolled for this account")
		return
	}

	// 32.5: a recovery code is accepted in place of a TOTP code, which is the
	// entire point of issuing them - the authenticator is assumed gone. TOTP
	// is tried first so the normal path costs nothing extra; only a 6-digit
	// code can ever match VerifyTOTPCode, so a recovery code never burns a
	// TOTP comparison and vice versa.
	usedRecoveryCode := false
	if !engines.VerifyTOTPCode(tenantID, secret, req.Code) {
		ok, recErr := engines.ConsumeRecoveryCode(tenantID, userID, req.Code)
		if recErr != nil {
			writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "Failed to verify recovery code")
			return
		}
		if !ok {
			writeAPIError(w, r, "USERAC-0025", "")
			return
		}
		usedRecoveryCode = true
	}

	role, username, locationCode, credentialVersion, err := engines.LookupUserRoleAndUsername(tenantID, userID)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, "MFA verified but failed to issue session")
		return
	}
	token := engines.SignToken(userID, username, role, tenantID, locationCode, credentialVersion)
	engines.RecordSignInFrom(r.Context(), tenantID, userID) // 49.2.1
	// 49.11.7: a full-access sign-in is listed under Privileged sessions.
	engines.RecordPrivilegedSession(r.Context(), tenantID, userID, username, role, token, credentialVersion)

	remaining := 0
	if usedRecoveryCode {
		remaining, _ = engines.CountUnusedRecoveryCodes(tenantID, userID)
		engines.LogAuditEventCtx(r.Context(), tenantID, username, "LOGIN", "MFA_RECOVERY_CODE_USED",
			fmt.Sprintf("Signed in with a single-use recovery code; %d remaining", remaining))
	} else {
		engines.LogAuditEventCtx(r.Context(), tenantID, username, "LOGIN", "MFA_VERIFIED", "TOTP code verified, session issued")
	}

	// used_recovery_code drives the frontend's "your authenticator is
	// probably gone - set up a new device" prompt. Without it the user gets a
	// session but is still one lost code away from the lockout this stage
	// exists to prevent.
	resp := map[string]interface{}{
		"token":                    token,
		"role":                     engines.CanonicalRole(role),
		"user":                     username,
		"used_recovery_code":       usedRecoveryCode,
		"recovery_codes_remaining": remaining,
	}
	// Stage 125.8: the browser keeps device_token and sends it with its next
	// login. Best-effort - failing to remember must not fail the sign-in.
	if req.RememberDevice {
		if deviceToken, days, rememberErr := engines.RememberMFADevice(tenantID, userID, r.UserAgent()); rememberErr == nil && deviceToken != "" {
			resp["device_token"], resp["device_days"] = deviceToken, days
			engines.LogAuditEventCtx(r.Context(), tenantID, username, "LOGIN", "MFA_DEVICE_REMEMBERED", fmt.Sprintf("This browser skips the authenticator code for %d days", days))
		}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// Generic CRUD handler wrapping security RBAC authorization and validation rules
