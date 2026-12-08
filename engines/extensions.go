package engines

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"wholeops_erp/db"
)

// ExtensionHook mirrors one row of tenant_default.extension_hooks for API
// responses. Secret is deliberately never included here - it's returned
// once, at creation time, by RegisterExtensionHook's return value only.
type ExtensionHook struct {
	ID        string    `json:"id"`
	HookPoint string    `json:"hook_point"`
	Doctype   string    `json:"doctype"`
	TargetURL string    `json:"target_url"`
	Enabled   bool      `json:"enabled"`
	TimeoutMs int       `json:"timeout_ms"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	// APIVersion is the hook contract the hook was written against; Sunset is
	// the last day this build serves it, when a newer version has replaced it.
	APIVersion int    `json:"api_version"`
	Sunset     string `json:"api_sunset,omitempty"`
}

// Stage 47.11.7: the hook contract's version (policy 48.5.6). A hook declares
// the version it was written against; registration refuses one this build
// does not serve. A breaking change to the payload or the hook points adds a
// new version here and gives the old one a sunset date, so hooks already
// registered keep working through that deprecation window; every payload
// names its version.
const HookAPIVersion = 1

// hookAPIVersions are the versions this build serves: version -> sunset date
// (YYYY-MM-DD, the last day it is served), "" while it is current.
var hookAPIVersions = map[int]string{1: ""}

// CheckHookAPIVersion refuses a version this build does not serve, or one past
// its sunset. 0 means "the current one".
func CheckHookAPIVersion(version int, today string) (int, error) {
	if version == 0 {
		version = HookAPIVersion
	}
	sunset, ok := hookAPIVersions[version]
	if !ok {
		return 0, &ValidationError{Code: "EXT-0292", Message: fmt.Sprintf("hook API version %d is not served by this build (current: %d)", version, HookAPIVersion)}
	}
	if sunset != "" && today > sunset {
		return 0, &ValidationError{Code: "EXT-0292", Message: fmt.Sprintf("hook API version %d was retired after %s; register against version %d", version, sunset, HookAPIVersion)}
	}
	return version, nil
}

// ExtensionHookLogEntry mirrors one row of tenant_default.extension_hook_log.
type ExtensionHookLogEntry struct {
	ID                 string    `json:"id"`
	HookID             string    `json:"hook_id"`
	RequestPayloadHash string    `json:"request_payload_hash"`
	ResponseStatus     *int      `json:"response_status,omitempty"`
	LatencyMs          int       `json:"latency_ms"`
	Error              *string   `json:"error,omitempty"`
	CalledAt           time.Time `json:"called_at"`
}

type extensionHookRow struct {
	ID        string
	TargetURL string
	Secret    string
	TimeoutMs int
	Schema    string // the client the hook belongs to (49.8.7a's Outside calls)
}

// generateExtensionSecret returns a high-entropy HMAC signing secret for a
// new hook - same "generated + shown once" pattern generateRandomPassword
// already uses for tenant admin passwords, applied here to a different kind
// of one-time secret.
func generateExtensionSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// validateHookTargetURL rejects any target_url that isn't https:// - a
// document's payload (business data, potentially including customer/vendor
// details) would otherwise be sent to a 3rd party over plain, interceptable
// HTTP. Plain http:// stays allowed only for localhost/loopback so a hired
// developer can register a hook against their own machine during local
// development without needing a real TLS cert for that.
//
// BLD-031: the https branch used to return nil unconditionally, with no
// check at all that the hostname doesn't resolve to a private/internal
// address or the cloud metadata endpoint - unlike webhook.go's
// validateWebhookURL (Stage 38.4's outbound webhooks), which has always done
// this resolution check. A hostile or compromised extension could register
// an ordinary-looking https hostname that resolves to an internal service,
// and every document.before_save/after_save hook call would happily deliver
// that tenant's document payload to it. Now reuses
// resolvesToPublicAddressOnly, the same check, so the two mechanisms can't
// drift apart again. This function is called both here at registration time
// and again by callHookWithRecovery immediately before every delivery - DNS
// can change between the two (the same TOCTOU reasoning validateWebhookURL's
// own comment already states), so a create-time-only check would be a
// classic bypass.
func validateHookTargetURL(targetURL string) error {
	if targetURL == "" {
		return fmt.Errorf("target_url is required")
	}
	u, err := url.Parse(targetURL)
	if err != nil {
		return fmt.Errorf("target_url is not a valid URL: %v", err)
	}
	if u.Scheme == "https" {
		return resolvesToPublicAddressOnly(u.Hostname())
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost") {
			return nil
		}
		return fmt.Errorf("target_url must use https:// (plain http:// is only allowed for localhost/loopback addresses)")
	}
	return fmt.Errorf("target_url must use https://")
}

// RegisterExtensionHook creates a new hook and returns its id + secret. The
// secret is never persisted in plaintext-retrievable form beyond this one
// return - callers must capture it now.
func RegisterExtensionHook(tenantID, hookPoint, doctype, targetURL string, timeoutMs int, createdBy string, apiVersion ...int) (id string, secret string, err error) {
	if hookPoint != "document.before_save" && hookPoint != "document.after_save" {
		return "", "", fmt.Errorf("invalid hook_point %q: must be 'document.before_save' or 'document.after_save'", hookPoint)
	}
	version := 0
	if len(apiVersion) > 0 {
		version = apiVersion[0]
	}
	if version, err = CheckHookAPIVersion(version, BusinessToday()); err != nil {
		return "", "", err
	}
	if err := validateHookTargetURL(targetURL); err != nil {
		return "", "", err
	}
	if timeoutMs <= 0 || timeoutMs > 10000 {
		timeoutMs = 3000
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return "", "", err
	}
	secret, err = generateExtensionSecret()
	if err != nil {
		return "", "", err
	}
	query := fmt.Sprintf(`
		INSERT INTO %s.extension_hooks (hook_point, doctype, target_url, secret, timeout_ms, created_by, api_version)
		VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`, schema)
	err = db.DB.QueryRow(query, hookPoint, doctype, targetURL, secret, timeoutMs, createdBy, version).Scan(&id)
	if err != nil {
		return "", "", err
	}
	return id, secret, nil
}

// ListExtensionHooks returns every hook for a tenant, secrets excluded.
func ListExtensionHooks(tenantID string) ([]ExtensionHook, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, hook_point, doctype, target_url, enabled, timeout_ms, COALESCE(created_by, ''), created_at, api_version
		FROM %s.extension_hooks ORDER BY created_at DESC`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ExtensionHook
	for rows.Next() {
		var h ExtensionHook
		if err := rows.Scan(&h.ID, &h.HookPoint, &h.Doctype, &h.TargetURL, &h.Enabled, &h.TimeoutMs, &h.CreatedBy, &h.CreatedAt, &h.APIVersion); err != nil {
			return nil, err
		}
		h.Sunset = hookAPIVersions[h.APIVersion]
		out = append(out, h)
	}
	return out, rows.Err()
}

// DeleteExtensionHook removes a hook. Returns an error if no matching row existed.
func DeleteExtensionHook(tenantID, hookID string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	res, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.extension_hooks WHERE id = $1`, schema), hookID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no extension hook found with id %s", hookID)
	}
	return nil
}

// GetExtensionHookLog returns the most recent call log entries for one hook.
func GetExtensionHookLog(tenantID, hookID string) ([]ExtensionHookLogEntry, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, hook_id, request_payload_hash, response_status, latency_ms, error, called_at
		FROM %s.extension_hook_log WHERE hook_id = $1 ORDER BY called_at DESC LIMIT 100`, schema), hookID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ExtensionHookLogEntry
	for rows.Next() {
		var e ExtensionHookLogEntry
		var status sql.NullInt64
		var errMsg sql.NullString
		if err := rows.Scan(&e.ID, &e.HookID, &e.RequestPayloadHash, &status, &e.LatencyMs, &errMsg, &e.CalledAt); err != nil {
			return nil, err
		}
		if status.Valid {
			s := int(status.Int64)
			e.ResponseStatus = &s
		}
		if errMsg.Valid {
			e.Error = &errMsg.String
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func matchingHooks(tenantID, hookPoint, doctype string) ([]extensionHookRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, target_url, secret, timeout_ms FROM %s.extension_hooks
		WHERE hook_point = $1 AND enabled = TRUE AND (doctype = $2 OR doctype = '*')`, schema), hookPoint, doctype)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []extensionHookRow
	for rows.Next() {
		h := extensionHookRow{Schema: schema}
		if err := rows.Scan(&h.ID, &h.TargetURL, &h.Secret, &h.TimeoutMs); err == nil {
			out = append(out, h)
		}
	}
	return out, rows.Err()
}

func logHookCall(tenantID, hookID, payloadHash string, status int, latencyMs int, callErr error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	var errText sql.NullString
	if callErr != nil {
		// 49.18.2: bounded and redacted, as the system error log is.
		errText = sql.NullString{String: redactAndBoundLogField(callErr.Error(), maxSystemErrorMessageBytes), Valid: true}
	}
	var statusVal sql.NullInt64
	if status > 0 {
		statusVal = sql.NullInt64{Int64: int64(status), Valid: true}
	}
	_, _ = db.DB.Exec(fmt.Sprintf(`
		INSERT INTO %s.extension_hook_log (hook_id, request_payload_hash, response_status, latency_ms, error)
		VALUES ($1, $2, $3, $4, $5)`, schema), hookID, payloadHash, statusVal, latencyMs, errText)
}

// callHookWithRecovery POSTs an HMAC-signed payload to a hook's target URL.
// The actual HTTP call runs inside a goroutine with its own recover(), and
// the caller waits on a channel with a hard timeout margin beyond the
// http.Client's own timeout - so a hook that panics, hangs, or never
// responds can neither crash nor indefinitely block the calling request.
// This is what makes it safe to call synchronously from a before_save path
// that needs a real answer (proceed or block).
func callHookWithRecovery(hook extensionHookRow, payload []byte) (status int, latencyMs int, err error) {
	// 49.8.7a: the emergency switch, the client's Outside calls setting and
	// development stop a hook before it is called (outsideCallRefusal).
	// before_save then refuses the save - a check that did not run must not
	// let it through, the same rule as a hook that times out - and
	// after_save logs the refusal on the hook's call log.
	if reason := outsideCallRefusal(hook.Schema, http.MethodPost, hook.TargetURL); reason != "" {
		return 0, 0, &ValidationError{Code: "EXT-0289", SubFor: reason, Message: "the hook was not called: " + reason}
	}
	// BLD-031: re-validated immediately before every delivery, not only at
	// RegisterExtensionHook time - see validateHookTargetURL's own comment.
	if verr := validateHookTargetURL(hook.TargetURL); verr != nil {
		return 0, 0, verr
	}

	type result struct {
		status int
		err    error
	}
	resultCh := make(chan result, 1)
	start := time.Now()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				select {
				case resultCh <- result{0, fmt.Errorf("hook panicked: %v", r)}:
				default:
				}
			}
		}()
		sig := hmac.New(sha256.New, []byte(hook.Secret))
		sig.Write(payload)
		signature := hex.EncodeToString(sig.Sum(nil))

		client := newOutboundClient(time.Duration(hook.TimeoutMs)*time.Millisecond, false) // 134.2
		req, reqErr := http.NewRequest(http.MethodPost, hook.TargetURL, bytes.NewReader(payload))
		if reqErr != nil {
			resultCh <- result{0, reqErr}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Signature", "sha256="+signature)

		resp, doErr := client.Do(req)
		if doErr != nil {
			resultCh <- result{0, doErr}
			return
		}
		defer resp.Body.Close()
		resultCh <- result{resp.StatusCode, nil}
	}()

	select {
	case res := <-resultCh:
		// EXT-0290 (Stage 25.7): "Extension hook timeout" - the common
		// case (the http.Client's own Timeout firing, well before the
		// select's own safety-margin branch below ever would) surfaces
		// here as a net.Error satisfying Timeout().
		if netErr, ok := res.err.(net.Error); ok && netErr.Timeout() {
			return res.status, int(time.Since(start).Milliseconds()), &ValidationError{Code: "EXT-0290", Message: fmt.Sprintf("hook call timed out: %v", res.err)}
		}
		return res.status, int(time.Since(start).Milliseconds()), res.err
	case <-time.After(time.Duration(hook.TimeoutMs+1000) * time.Millisecond):
		// Safety margin over the HTTP client's own timeout - this branch
		// should be unreachable in practice (the client should always time
		// itself out first) but guarantees the caller is never blocked
		// forever regardless of what a misbehaving hook does.
		// EXT-0290 (Stage 25.7): "Extension hook timeout."
		return 0, int(time.Since(start).Milliseconds()), &ValidationError{Code: "EXT-0290", Message: "hook call exceeded safety timeout"}
	}
}

func hashPayload(payload []byte) string {
	h := sha256.Sum256(payload)
	return hex.EncodeToString(h[:])
}

func buildHookPayload(tenantID, actor, hookPoint, doctype, documentID string, data map[string]interface{}) []byte {
	payload, _ := json.Marshal(map[string]interface{}{
		// 47.11.7: one version is served today; a breaking v2 builds one payload per version.
		"api_version": HookAPIVersion,
		"hook_point":  hookPoint,
		"doctype":     doctype,
		"document_id": documentID,
		"tenant_id":   tenantID,
		// 49.3.2: who the save acts for - the signed-in user, or system:<worker> for
		// background work. Inside the signed body, so a receiver can trust it.
		"actor": actor,
		"data":  data,
	})
	return payload
}

// InvokeBeforeSaveHooks calls every enabled document.before_save hook
// matching this doctype, synchronously, in registration order. The first
// hook that errors or returns a non-2xx status blocks the save (returns a
// non-nil error) - a pricing or validation hook that doesn't run must not
// let the save silently proceed with an unreviewed value. No hooks matching
// is the overwhelmingly common case and returns immediately with no
// network call.
func InvokeBeforeSaveHooks(tenantID, actor, doctype, documentID string, data map[string]interface{}) error {
	hooks, err := matchingHooks(tenantID, "document.before_save", doctype)
	if err != nil || len(hooks) == 0 {
		return nil
	}
	// 49.3.2: a hook is never called without the user or worker it acts for -
	// no default actor. Only a caller bug reaches this, and the save stops.
	if strings.TrimSpace(actor) == "" {
		return fmt.Errorf("before_save hook not called: the save names no actor")
	}
	payload := buildHookPayload(tenantID, actor, "document.before_save", doctype, documentID, data)
	payloadHash := hashPayload(payload)

	for _, hook := range hooks {
		status, latencyMs, callErr := callHookWithRecovery(hook, payload)
		logHookCall(tenantID, hook.ID, payloadHash, status, latencyMs, callErr)
		if callErr != nil {
			// Preserve a precise *ValidationError (EXT-0290) rather than
			// flattening it into a new plain error - same reasoning
			// engines/procurement.go's ConvertRequisitionToOrder already
			// applies to GenerateSequence's errors.
			if verr, ok := callErr.(*ValidationError); ok {
				return verr
			}
			return fmt.Errorf("before_save hook failed: %v", callErr)
		}
		if status < 200 || status >= 300 {
			// EXT-0289 (Stage 25.7): "Extension hook rejected transaction."
			return &ValidationError{Code: "EXT-0289", Message: fmt.Sprintf("before_save hook rejected the save (status %d)", status), SubFor: fmt.Sprintf("HTTP status %d", status)}
		}
	}
	return nil
}

// InvokeAfterSaveHooksAsync fires every enabled document.after_save hook
// matching this doctype in the background - the caller (handleGenericDoc)
// does not wait for these, matching the design: a notification/sync hook
// can't roll back an already-valid save, so there's nothing useful for the
// HTTP response to wait on. Each call still goes through the same
// recover()-wrapped, timeout-bounded path as before_save for process safety.
func InvokeAfterSaveHooksAsync(tenantID, actor, doctype, documentID string, data map[string]interface{}) {
	hooks, err := matchingHooks(tenantID, "document.after_save", doctype)
	if err != nil || len(hooks) == 0 {
		return
	}
	if strings.TrimSpace(actor) == "" { // 49.3.2: as before_save - no default actor
		log.Printf("[EXTENSIONS] after_save hooks for %s %s not called: the save names no actor", doctype, documentID)
		return
	}
	payload := buildHookPayload(tenantID, actor, "document.after_save", doctype, documentID, data)
	payloadHash := hashPayload(payload)

	for _, hook := range hooks {
		hook := hook
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("[EXTENSIONS] after_save hook %s panicked outside callHookWithRecovery: %v", hook.ID, r)
				}
			}()
			status, latencyMs, callErr := callHookWithRecovery(hook, payload)
			logHookCall(tenantID, hook.ID, payloadHash, status, latencyMs, callErr)
			if callErr != nil {
				log.Printf("[EXTENSIONS] after_save hook %s failed (logged, save already committed): %v", hook.ID, callErr)
			}
		}()
	}
}
