package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"wholeops_erp/engines"
)

// Stage 38 - the public API boundary.
//
// This is deliberately a SECOND middleware rather than a branch inside
// apiMiddleware. The two admit different callers on different evidence: a human
// session presents a JWT and inherits a role; an integration presents an opaque
// key and holds only its explicit scopes. Folding them together is how a public
// route accidentally inherits a human's permissions, so the split is the
// safety property, not a stylistic choice.
//
// Every /api/public/v1 route runs through here, and the order below is load
// bearing:
//
//	authenticate -> authorize scope -> admit (38.3) -> de-duplicate (38.5)
//	-> handle -> record (38.9)
//
// Authentication precedes admission so an unauthenticated flood cannot consume
// a real credential's budget. Admission precedes idempotency so a caller
// hammering the same key still gets rate limited. Recording is last and
// unconditional, so a rejected call is as visible as a successful one.

const publicAPIPathPrefix = "/api/public/v1/"

// publicAPIAuthFailureMessage is the single response for every authentication
// failure - absent header, malformed key, unknown prefix, wrong tenant, revoked
// key, expired key, hash mismatch. A caller learns that it is not authenticated
// and nothing else, so the endpoint cannot be used to enumerate which tenants
// or key prefixes exist.
const publicAPIAuthFailureMessage = "Invalid API credential."

// publicAPIResponseRecorder captures what was sent so the traffic log can
// record the status and the idempotency store can replay the body. The body
// buffer is capped because a large export must not be held twice in memory.
type publicAPIResponseRecorder struct {
	http.ResponseWriter
	status    int
	body      bytes.Buffer
	capture   bool
	truncated bool
}

const publicAPIMaxCapturedBody = 256 << 10

func (rec *publicAPIResponseRecorder) WriteHeader(status int) {
	if rec.status == 0 {
		rec.status = status
	}
	rec.ResponseWriter.WriteHeader(status)
}

func (rec *publicAPIResponseRecorder) Write(b []byte) (int, error) {
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	if rec.capture {
		if rec.body.Len()+len(b) > publicAPIMaxCapturedBody {
			rec.truncated = true
			rec.capture = false
			rec.body.Reset()
		} else {
			rec.body.Write(b)
		}
	}
	return rec.ResponseWriter.Write(b)
}

func (rec *publicAPIResponseRecorder) statusOrOK() int {
	if rec.status == 0 {
		return http.StatusOK
	}
	return rec.status
}

func publicAPIMutating(method string) bool {
	switch strings.ToUpper(method) {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// publicAPIMiddleware wraps one curated public route. requiredScope names the
// single scope a credential must hold; a route with no scope cannot be
// registered, which is what stops a public endpoint from silently defaulting to
// "any valid key will do".
func publicAPIMiddleware(requiredScope string, next http.HandlerFunc) http.HandlerFunc {
	if strings.TrimSpace(requiredScope) == "" {
		panic("publicAPIMiddleware: every public route must declare a scope")
	}
	return func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		correlationID := generateUUID()
		w.Header().Set("X-Correlation-ID", correlationID)
		w.Header().Set("Content-Type", "application/json")
		r.Header.Set("Resolved-Correlation-ID", correlationID)

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}

		rec := &publicAPIResponseRecorder{ResponseWriter: w}
		entry := engines.PublicAPILogEntry{
			Method: r.Method, Path: r.URL.Path, RequiredScope: requiredScope,
			CorrelationID: correlationID, ClientIP: clientIP(r),
		}
		tenantID := strings.TrimSpace(r.Header.Get("X-Tenant-ID"))
		// The log is written from a defer so that a panic, an early rejection
		// and a normal response are all recorded by the same code path.
		recorded := false
		record := func(outcome string) {
			if recorded {
				return
			}
			recorded = true
			entry.StatusCode = rec.statusOrOK()
			entry.DurationMS = int(time.Since(started).Milliseconds())
			entry.Outcome = outcome
			logTenant := tenantID
			if logTenant == "" {
				// An unauthenticated call with no usable tenant still deserves a
				// trace; "default" is where this deployment's own operational
				// logs already land.
				logTenant = "default"
			}
			engines.RecordPublicAPIRequest(logTenant, entry)
			// 205.22: a server fault on the public API reaches operations, at most once in ten minutes per company.
			if entry.StatusCode >= 500 {
				engines.AlertPublicAPIFault(logTenant, r.URL.Path, entry.StatusCode, correlationID)
			}
		}

		// Stage 49.4.4: the same shared request envelope apiMiddleware applies.
		r, cancelDeadline, ok := enforceRequestEnvelope(rec, r)
		if !ok {
			record("envelope_rejected")
			return
		}
		defer cancelDeadline()

		rawKey := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		// 205.4 (D10): a new key carries its company code, so X-Tenant-ID is
		// optional for it. When both are sent and differ, the call is refused with
		// the one generic answer.
		if keyTenant := engines.PublicAPIKeyTenant(rawKey); keyTenant != "" {
			if tenantID != "" && tenantID != keyTenant {
				writeAPIErrorGeneric(rec, r, http.StatusUnauthorized, publicAPIAuthFailureMessage)
				record("auth_failed")
				return
			}
			tenantID = keyTenant
		}
		if tenantID == "" {
			writeAPIErrorGeneric(rec, r, http.StatusUnauthorized, publicAPIAuthFailureMessage)
			record("auth_failed")
			return
		}
		r.Header.Set("Resolved-Tenant-ID", tenantID)

		// Stage 38.2d: an OAuth access token or an API key, judged by its own
		// rules but failing with the same single answer.
		var credential *engines.APICredential
		var err error
		if engines.IsOAuthAccessToken(rawKey) {
			credential, err = engines.AuthenticateOAuthAccessToken(tenantID, rawKey)
		} else {
			credential, err = engines.AuthenticateAPICredential(tenantID, strings.TrimSpace(rawKey))
		}
		if err != nil {
			if !errors.Is(err, engines.ErrInvalidAPICredential) {
				writeAPIErrorGeneric(rec, r, http.StatusServiceUnavailable, "Unable to verify the API credential - please retry shortly.")
				record("auth_error")
				return
			}
			// 205.4: once the secret itself proves right, say why the key stopped.
			if !engines.IsOAuthAccessToken(rawKey) {
				if code := engines.DiagnoseRefusedAPIKey(tenantID, strings.TrimSpace(rawKey)); code != "" {
					writeAPIErrorDetail(rec, r, code, "", "")
					record("refused:" + code)
					return
				}
			}
			writeAPIErrorGeneric(rec, r, http.StatusUnauthorized, publicAPIAuthFailureMessage)
			record("auth_failed")
			return
		}
		entry.CredentialID = credential.ID
		entry.KeyPrefix = credential.KeyPrefix
		// The non-secret prefix, so a handler can say which integration acted.
		r.Header.Set("Resolved-API-Credential", credential.KeyPrefix)

		// 205.4: the ceiling, applied once for every route. The key's own list
		// (IP, old secret, claim), the owner still active, the module in the plan
		// and on the key, the document type shown and on the key, and the owner's
		// rights today. A records route names its document type in the path.
		access, accessErr := engines.LoadAPIKeyAccess(tenantID, credential.ID)
		if accessErr != nil {
			writeAPIErrorGeneric(rec, r, http.StatusServiceUnavailable, "Unable to verify the API credential - please retry shortly.")
			record("auth_error")
			return
		}
		doctype := r.PathValue("doctype")
		refusal, ceilingErr := engines.CheckAPIKeyCall(tenantID, credential, access, doctype, publicAPIActionFor(r), clientIP(r))
		if ceilingErr == nil && refusal == nil && publicAPIIsDecision(r) && !access.CanApprove {
			refusal = &engines.APIRefusal{Code: engines.APIKeyNoApproval, Detail: "this key may not approve or reject"}
		}
		// 205.14 / 205.15: an action or a report names a module, not a document type.
		if ceilingErr == nil && refusal == nil {
			if module, write := publicAPIModuleCall(r); module != "" {
				refusal, ceilingErr = engines.CheckAPIKeyModule(tenantID, credential, access, module, write)
			}
		}
		if ceilingErr != nil {
			writeAPIErrorGeneric(rec, r, http.StatusServiceUnavailable, "Unable to verify the API credential - please retry shortly.")
			record("auth_error")
			return
		}
		if refusal != nil {
			writeAPIErrorDetail(rec, r, refusal.Code, "", refusal.Detail)
			record("refused:" + refusal.Code)
			return
		}
		switch requiredScope {
		case publicAPIDynamicScope, publicAPIKeySelfScope:
			// the module and level were judged by the ceiling above
		default:
			if !engines.APICredentialHasScope(credential, requiredScope) {
				// Naming the missing scope is safe and saves an integrator a support
				// ticket - it reveals nothing beyond what their own key already is.
				writeAPIErrorGeneric(rec, r, http.StatusForbidden,
					fmt.Sprintf("This API credential does not hold the %q scope required by this endpoint.", requiredScope))
				record("scope_denied")
				return
			}
		}
		r = r.WithContext(context.WithValue(r.Context(), publicAPICallKey{}, &publicAPICall{Credential: credential, Access: access}))

		budget, retryAfter, admitErr := engines.AdmitPublicAPIRequest(tenantID, credential.ID)
		if budget != nil {
			rec.Header().Set("X-RateLimit-Limit", strconv.Itoa(budget.RateLimitPerMinute))
			rec.Header().Set("X-RateLimit-Remaining", strconv.Itoa(budget.RateRemaining))
			rec.Header().Set("X-Quota-Limit", strconv.Itoa(budget.DailyQuota))
			rec.Header().Set("X-Quota-Remaining", strconv.Itoa(budget.DailyRemaining))
		}
		if admitErr != nil {
			if errors.Is(admitErr, engines.ErrPublicAPIRateLimited) || errors.Is(admitErr, engines.ErrPublicAPIQuotaExceeded) {
				seconds := int(retryAfter.Seconds())
				if seconds < 1 {
					seconds = 1
				}
				rec.Header().Set("Retry-After", strconv.Itoa(seconds))
				message := fmt.Sprintf("Rate limit of %d requests per minute exceeded for this API credential. Retry in %d second(s).", budget.RateLimitPerMinute, seconds)
				outcome := "rate_limited"
				if errors.Is(admitErr, engines.ErrPublicAPIQuotaExceeded) {
					message = fmt.Sprintf("Daily quota of %d requests exhausted for this API credential. It resets at midnight, in %d second(s).", budget.DailyQuota, seconds)
					outcome = "quota_exceeded"
				}
				writeAPIErrorDetail(rec, r, "SEC-0280", "", message)
				record(outcome)
				return
			}
			writeAPIErrorGeneric(rec, r, http.StatusServiceUnavailable, "Unable to evaluate this credential's request budget - please retry shortly.")
			record("admit_error")
			return
		}

		// Stage 49.12.3: read-only mode refuses an API client's change too.
		if publicAPIMutating(r.Method) && engines.GetSettingBool(tenantID, engines.SettingReadOnly) {
			refuseReadOnly(rec, r, tenantID, "api:"+credential.KeyPrefix, r.Method+" "+r.URL.Path)
			record("read_only")
			return
		}

		// 38.5. Every mutating public call carries an idempotency key, so a
		// client that retries after a timeout cannot create a second order.
		idempotencyKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		claimed := false
		if publicAPIMutating(r.Method) {
			r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
			body, readErr := io.ReadAll(r.Body)
			if readErr != nil {
				writeAPIErrorGeneric(rec, r, http.StatusRequestEntityTooLarge, "Request body is too large.")
				record("body_too_large")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			entry.IdempotencyKey = idempotencyKey

			replay, idemErr := engines.BeginIdempotentRequest(tenantID, credential.ID, idempotencyKey, r.Method, r.URL.Path, body)
			switch {
			case errors.Is(idemErr, engines.ErrIdempotencyKeyRequired):
				writeAPIErrorGeneric(rec, r, http.StatusBadRequest,
					"An Idempotency-Key header is required on every mutating public API request, so a retry cannot be mistaken for a second request.")
				record("idempotency_missing")
				return
			case errors.Is(idemErr, engines.ErrIdempotencyKeyReused):
				writeAPIErrorGeneric(rec, r, http.StatusConflict,
					"This Idempotency-Key has already been used for a different request. Use a new key for a new request.")
				record("idempotency_conflict")
				return
			case errors.Is(idemErr, engines.ErrIdempotencyOutcomeUnknown):
				// 495.19: the server stopped under the first request; it is
				// never run again by itself.
				writeAPIErrorGeneric(rec, r, http.StatusConflict,
					"The first request with this Idempotency-Key stopped before it answered, so whether it took effect is unknown. Check the record, then send the request again with a new key.")
				record("idempotency_outcome_unknown")
				return
			case errors.Is(idemErr, engines.ErrIdempotencyInProgress):
				rec.Header().Set("Retry-After", "1")
				writeAPIErrorGeneric(rec, r, http.StatusConflict,
					"An identical request with this Idempotency-Key is still being processed. Retry shortly.")
				record("idempotency_in_progress")
				return
			case idemErr != nil:
				writeEngineError(rec, r, idemErr, http.StatusUnprocessableEntity)
				record("idempotency_error")
				return
			}
			if replay != nil {
				rec.Header().Set("Idempotency-Replayed", "true")
				rec.WriteHeader(replay.StatusCode)
				_, _ = rec.ResponseWriter.Write([]byte(replay.Body))
				record("idempotent_replay")
				return
			}
			claimed = true
			rec.capture = true
		}

		// A panic must not leave an idempotency key wedged in "In Progress" -
		// that would lock the caller out of retrying for the whole retention
		// window over a bug on our side.
		defer func() {
			if err := recover(); err != nil {
				if claimed {
					engines.ReleaseIdempotentRequest(tenantID, credential.ID, idempotencyKey)
				}
				engines.LogSystemError(tenantID, correlationID, "PANIC", r.URL.Path, fmt.Sprintf("%v", err), string(debug.Stack()))
				entry2 := errorCatalog["GLOBAL-0302"]
				writeResponse(rec, entry2.HTTPStatus, apiErrorBody{
					Error: entry2.UserMessage, Code: entry2.Code,
					CorrelationID: correlationID, Retryable: entry2.Retryable,
				})
				record("panic")
			}
		}()

		if !tenantConcurrency.acquire(tenantID, false) {
			if claimed {
				engines.ReleaseIdempotentRequest(tenantID, credential.ID, idempotencyKey)
			}
			writeAPIErrorGeneric(rec, r, http.StatusServiceUnavailable, "Too many concurrent requests in flight for this tenant - please retry shortly.")
			record("shed")
			return
		}
		// Stage 73.1.9: GL rows this call posts name the API key, not a user.
		// The slot goes back from a defer so a handler panic returns it too
		// (483.2); a leaked slot stays taken until restart, and enough of them
		// shed every later call for the client.
		func() {
			defer tenantConcurrency.release(tenantID, false)
			defer engines.BindPostingActor(engines.PostingActor{
				PostedBy: "service:api-key:" + credential.KeyPrefix, SourceCommand: r.Method + " " + r.URL.Path})()
			next.ServeHTTP(rec, r)
		}()

		if claimed {
			if rec.truncated {
				// The response was too large to store, so it cannot be replayed
				// honestly. Releasing the claim is the safe direction: a retry
				// re-executes rather than receiving a truncated body that would
				// parse as a valid, wrong answer.
				engines.ReleaseIdempotentRequest(tenantID, credential.ID, idempotencyKey)
			} else if err := engines.CompleteIdempotentRequest(tenantID, credential.ID, idempotencyKey, rec.statusOrOK(), rec.body.String()); err != nil {
				engines.LogSystemError(tenantID, correlationID, "Error", r.URL.Path, "store idempotent response: "+err.Error(), "")
			}
		}
		record("handled")
	}
}

// Scope sentinels for the routes whose scope depends on the call (205.7, 205.9).
// A records route needs <module>:read or <module>:write for the document type in
// its path; /me needs only a valid key.
const (
	publicAPIDynamicScope = "<module>:read or <module>:write"
	publicAPIKeySelfScope = "any valid key"
)

type publicAPICallKey struct{}

// publicAPICall is what the middleware proved about the call, for the handler.
type publicAPICall struct {
	Credential *engines.APICredential
	Access     *engines.APIKeyAccess
}

func publicAPICallFrom(r *http.Request) *publicAPICall {
	call, _ := r.Context().Value(publicAPICallKey{}).(*publicAPICall)
	return call
}

// publicAPIActionFor maps the request to the right the owner must hold.
func publicAPIActionFor(r *http.Request) string {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		return "read"
	case http.MethodDelete:
		return "delete"
	case http.MethodPut, http.MethodPatch:
		return "update"
	case http.MethodPost:
		if r.PathValue("id") != "" {
			return "update"
		}
		return "create"
	}
	return "update"
}

func publicAPIIsDecision(r *http.Request) bool {
	return r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/approve") || strings.HasSuffix(r.URL.Path, "/reject"))
}
