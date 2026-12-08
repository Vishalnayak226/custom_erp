package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"

	"wholeops_erp/engines"
)

// Stage 23: standardized error-response plumbing. Every API error response
// should go through writeAPIError (a precise, curated errorCatalog code) or
// writeAPIErrorGeneric (a status-code fallback for call sites not yet mapped
// to a precise code) instead of http.Error/hand-rolled json.Encode calls, so
// every response gets the same {"error", "code", "correlation_id",
// "retryable"} JSON shape - apiMiddleware already sets Content-Type:
// application/json on every response (middleware.go:310), so a plain-text
// http.Error body silently breaks every frontend caller that does
// `await res.json()` (all of them - see public/app.js). See
// docs/specs/message_catalog.md for the full design.

// genericCodeForStatus maps an HTTP status to the nearest Global/Common (or
// Security) catalog code, for call sites with no precise scenario match.
// The original call site's own message text is still what's shown to the
// user (writeAPIErrorGeneric never overwrites it) - this only attaches a
// code so severity/log/audit metadata and the response envelope are
// consistent everywhere, even before per-scenario curation catches up.
var genericCodeForStatus = map[int]string{
	http.StatusBadRequest:          "GLOBAL-0002", // Invalid format
	http.StatusUnauthorized:        "GLOBAL-0009", // Session expired
	http.StatusForbidden:           "GLOBAL-0011", // Permission denied
	http.StatusNotFound:            "GLOBAL-0004", // Record not found
	http.StatusMethodNotAllowed:    "GLOBAL-0303", // Request method not allowed (73.C.8: was GLOBAL-0002, "Correct the field format")
	http.StatusConflict:            "GLOBAL-0006", // Concurrent update
	http.StatusUnprocessableEntity: "GLOBAL-0002", // Invalid format
	http.StatusTooManyRequests:     "SEC-0280",    // Rate limit exceeded
	http.StatusServiceUnavailable:  "GLOBAL-0010", // System unavailable
	http.StatusInternalServerError: "GLOBAL-0302", // Unexpected server error (gap-fill row, see message_catalog.md)
}

// placeholderRe matches the {field name}/{unique key}-style placeholder a
// catalog UserMessage may contain (at most one per message in the source
// matrix).
var placeholderRe = regexp.MustCompile(`\{[^}]+\}`)

// DisplayStyle (Stage 23.8) passes the catalog's own "Toast"/"Page banner"
// display style straight through to the client so showApiError (public/app.js)
// can dispatch to the matching non-blocking primitive instead of always
// defaulting to the blocking modal - the two styles it actually dispatches on
// are generic enough to render with no per-call-site field context; every
// other style (Inline field message, Modal popup, ...) keeps the modal
// fallback since only the call site knows which field it belongs to.
//
// Detail and UserAction (Stage 30.2.4) are the two halves of the answer that
// the envelope used to throw away. The catalog's UserMessage is intentionally
// generic ("Tax configuration is missing for this transaction. Please contact
// administrator.") because one row covers many call sites; the engine that
// actually rejected the request knows the specific reason ("item
// 'QA-TSHIRT-01' is missing hsn_code"), and the catalog itself carries a
// populated UserAction on all 302 rows telling the user what to do next.
// Neither ever reached the client, so an admin was told to contact an
// administrator about an unnamed item. Both are optional and additive: any
// existing client that reads only `error` is unaffected.
type apiErrorBody struct {
	Error         string `json:"error"`
	Detail        string `json:"detail,omitempty"`
	UserAction    string `json:"user_action,omitempty"`
	Code          string `json:"code,omitempty"`
	CorrelationID string `json:"correlation_id,omitempty"`
	Retryable     bool   `json:"retryable,omitempty"`
	DisplayStyle  string `json:"display_style,omitempty"`
	// Saved and SavedNote (Stage 47.14.4) are the "what saved / not saved"
	// line of a refused change - see savedOutcome. Present only on an error
	// answer to a request that tried to change something.
	Saved     string `json:"saved,omitempty"`
	SavedNote string `json:"saved_note,omitempty"`
	// Help (Stage 47.14.4) is "<article slug>#<anchor>" of this code in the in-app
	// help (the error code reference); empty when the article has no entry.
	Help string `json:"help,omitempty"`
	// Fix and DocsURL (205.4) ride on the API access refusals (APIKEY-xxxx): the one
	// thing to do, and where it is written down.
	Fix     string `json:"fix,omitempty"`
	DocsURL string `json:"docs_url,omitempty"`
}

// Stage 47.14.4: an error message answers four things in order - what
// happened (error, detail), what was saved (saved, saved_note), the safe next
// action (user_action) and the reference to quote (code, correlation_id).
//
// savedNotes are the only two sentences "saved" can carry, keyed so a client
// can translate by key. A 4xx refusal is the request turned away before it
// changed anything. A 5xx is a failure part-way that this server cannot vouch
// for, so it says so - the safe next action at a till is "check before you
// bill again", never a blind retry that sells the same goods twice.
var savedNotes = map[string]string{
	"no":      "Nothing was saved.",
	"unknown": "It is not certain this was saved. Check before you try again, so nothing is entered twice.",
}

// savedOutcome returns the saved key and its sentence for an error answer,
// or "" for a read (nothing to save) and for a non-error status.
func savedOutcome(r *http.Request, status int) (string, string) {
	if r == nil || status < 400 {
		return "", ""
	}
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return "", ""
	}
	key := "no"
	if status >= 500 {
		key = "unknown"
	}
	return key, savedNotes[key]
}

// placeholderFallbacks stand in for a catalog placeholder when the call site
// named no value for it, so a user never reads a literal "{field name}"
// (57 engine refusals use GLOBAL-0002 with no field named). The detail line
// under the headline is what names the field.
var placeholderFallbacks = map[string]string{
	"{field name}":    "this field",
	"{unique key}":    "details",
	"{linked record}": "record",
	"{status}":        "in progress",
	"{channel}":       "this channel",
	"{locale}":        "this language",
	"{reason}":        "see the detail below",
}

func fillPlaceholders(message, subFor string) string {
	if subFor != "" {
		return placeholderRe.ReplaceAllString(message, subFor)
	}
	return placeholderRe.ReplaceAllStringFunc(message, func(p string) string {
		if v, ok := placeholderFallbacks[p]; ok {
			return v
		}
		return "this value"
	})
}

// resolvedContext pulls the tenant/user/correlation context apiMiddleware
// already resolved onto the request (middleware.go:404-417), with the same
// "default" tenant fallback used elsewhere (e.g. the panic handler) for the
// few call sites that can fire before that context is fully populated.
func resolvedContext(r *http.Request) (tenantID, userID, correlationID string) {
	tenantID = r.Header.Get("Resolved-Tenant-ID")
	if tenantID == "" {
		tenantID = "default"
	}
	userID = r.Header.Get("Resolved-User-ID")
	correlationID = r.Header.Get("Resolved-Correlation-ID")
	return
}

// Stage 104.2: the Control Panel's Errors (24h) and the error-rate alert
// (engines) leave out rows for these codes - see engines.ClientErrorCodes.
// Read lazily, so the extension rows another init adds are included.
func init() {
	engines.ClientErrorCodes = clientErrorCodes
}

var (
	clientErrorCodesOnce sync.Once
	clientErrorCodesList []string
)

// clientErrorCodes lists the catalog codes answered with HTTP 2xx/4xx - a
// request the user can correct, or a note on a successful answer - as
// opposed to a 5xx failure of this server.
func clientErrorCodes() []string {
	clientErrorCodesOnce.Do(func() {
		for code, entry := range errorCatalog {
			if entry.HTTPStatus > 0 && entry.HTTPStatus < 500 {
				clientErrorCodesList = append(clientErrorCodesList, code)
			}
		}
		sort.Strings(clientErrorCodesList)
	})
	return clientErrorCodesList
}

// logForEntry fires the existing audit/system-error logging hooks
// (engines/logs.go) per the catalog row's Log Required/Audit Required
// flags, prefixing the message with the code so it stays grep-able in the
// existing log tables without a schema change.
func logForEntry(r *http.Request, entry CatalogEntry, message string) {
	if !entry.LogRequired && !entry.AuditRequired {
		return
	}
	tenantID, userID, correlationID := resolvedContext(r)
	tagged := "[" + entry.Code + "] " + message
	// 206.1: a 401 is the sign-in module's answer, not a fault - an expired
	// session wrote ~8 "Session expired" rows (one per call the page made).
	// Sign-ins are counted, locked and audited there (LOGIN, LOGIN_ABUSE).
	if entry.LogRequired && entry.HTTPStatus != http.StatusUnauthorized {
		// Stage 104.3: name the request, so a bare "record not found" can be
		// traced to the screen that asked. Path only - never the query string.
		logged := tagged
		if r.URL != nil {
			logged += " | " + r.Method + " " + r.URL.Path
		}
		engines.LogSystemError(tenantID, correlationID, entry.Severity, entry.Module, logged, "")
	}
	if entry.AuditRequired {
		engines.LogAuditEventCtx(r.Context(), tenantID, userID, entry.Code, "Error", tagged)
	}
}

// writeResponse is the single place every API error response body gets
// written from, so the JSON shape can never drift between call sites.
func writeResponse(w http.ResponseWriter, status int, body apiErrorBody) {
	if body.Help == "" && body.Code != "" {
		body.Help = errorHelpTarget(body.Code)
	}
	if strings.HasPrefix(body.Code, "APIKEY-") {
		body.Fix = body.UserAction
		body.DocsURL = "/help/api-access#" + strings.ToLower(body.Code)
		if body.Help != "" {
			body.DocsURL = "/help/" + body.Help
		}
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeAPIError writes a standardized error response for a precise
// errorCatalog code. subFor, if non-empty, replaces the single {placeholder}
// the catalog message contains (e.g. "{field name}" -> "Vendor GSTIN");
// pass "" when the message has no placeholder or the generic wording is
// fine as-is.
func writeAPIError(w http.ResponseWriter, r *http.Request, code string, subFor string) {
	writeAPIErrorDetail(w, r, code, subFor, "")
}

// writeAPIErrorDetail is writeAPIError plus the specific reason the request
// was rejected (Stage 30.2.4). The catalog's UserMessage stays the headline -
// it is the curated, translatable, one-row-covers-many-call-sites text - and
// detail is the engine's own precise explanation shown underneath it, e.g.
// "item 'QA-TSHIRT-01' is missing hsn_code - required before it can be sold or
// purchased" under "Tax configuration is missing for this transaction."
//
// Pass a detail only for text that is safe to show a user: a business-rule
// explanation, never a raw driver/SQL error (see writeAPIErrorGeneric's own
// note on why 5xx internals stay server-side).
func writeAPIErrorDetail(w http.ResponseWriter, r *http.Request, code string, subFor string, detail string) {
	entry, ok := errorCatalog[code]
	if !ok {
		// Programmer error (typo'd code) - fail loudly in a way that's still
		// a valid, consistent envelope rather than panicking mid-response.
		saved, savedNote := savedOutcome(r, http.StatusInternalServerError)
		writeResponse(w, http.StatusInternalServerError, apiErrorBody{
			Error:     "Unexpected error occurred.",
			Code:      "GLOBAL-0302",
			Saved:     saved,
			SavedNote: savedNote,
		})
		return
	}

	message := fillPlaceholders(entry.UserMessage, subFor)

	// Log the detail when there is one - it is strictly more informative than
	// the generic headline the log used to record.
	logged := message
	if detail != "" {
		logged = message + " | " + detail
	}
	logForEntry(r, entry, logged)

	// A detail identical to the headline adds a duplicated line to every
	// dialog and no information. Stage 49.10.4: nor is database driver text a
	// reason a user can act on - it is on the log line above, not the screen.
	if detail == message || hasDriverText(detail) {
		detail = ""
	}

	_, _, correlationID := resolvedContext(r)
	saved, savedNote := savedOutcome(r, entry.HTTPStatus)
	writeResponse(w, entry.HTTPStatus, apiErrorBody{
		Error:         message,
		Detail:        detail,
		UserAction:    refusalHint(entry.Code, detail, entry.UserAction),
		Code:          entry.Code,
		CorrelationID: correlationID,
		Retryable:     entry.Retryable,
		DisplayStyle:  entry.DisplayStyle,
		Saved:         saved,
		SavedNote:     savedNote,
	})
}

// writeEngineError (Stage 25 Batch 3) is the same *engines.ValidationError
// type-assert dance handlers_core_doc_engine.go's generic doc POST path
// already does inline in three places - this gives the action-style
// handlers in handlers_operations.go/handlers_pim_pos_finance.go (which
// call a single-purpose engine function rather than going through the
// generic doc engine) the same one-liner instead of duplicating the
// assertion at every call site. fallbackStatus is used when err isn't a
// precisely-coded *engines.ValidationError.
func writeEngineError(w http.ResponseWriter, r *http.Request, err error, fallbackStatus int) {
	// BLD-046: an abandoned request is not a failure of this server, so it is
	// handled here - the one writer every engine-backed handler already funnels
	// through - rather than at each report/export/import call site. Status 499
	// ("Client Closed Request") is never actually read by anyone: the socket is
	// already gone. What matters is that the error catalog, the system-error log
	// and the 5xx alerting path are all skipped, so a user navigating away does
	// not register as a server error or page an on-call responder.
	if writeLeftOrTimedOut(w, r, err) {
		return
	}
	if verr, ok := err.(*engines.ValidationError); ok && verr.Code != "" {
		// Stage 30.2.4: verr.Message - the engine's own specific reason - used
		// to be discarded here in favour of the catalog's generic wording. It
		// now rides along as `detail`. These messages are written by this
		// codebase's own validators for a user to read, so they are safe to
		// show (unlike a raw 5xx internal error).
		writeAPIErrorDetail(w, r, verr.Code, verr.SubFor, verr.Message)
		return
	}
	// 140.14.1: any other engine path that lets a unique violation through is a
	// readable refusal too, not a 500.
	tenantID, _, _ := resolvedContext(r)
	if dup := engines.DuplicateKeyRefusal(tenantID, "", err); dup != nil {
		writeAPIErrorDetail(w, r, dup.Code, "", dup.Message)
		return
	}
	writeAPIErrorGeneric(w, r, fallbackStatus, err.Error())
}

// writeLeftOrTimedOut answers a request whose caller went away (an empty 499:
// no catalog entry, no system-error log, no 5xx alert) or whose envelope
// deadline ran out while they wait (Stage 49.4.4: GLOBAL-0308, telling them to
// send less, instead of an empty 499), and reports whether it answered.
func writeLeftOrTimedOut(w http.ResponseWriter, r *http.Request, err error) bool {
	if isAbandonedRequest(r, err) {
		w.WriteHeader(clientClosedRequestStatus)
		return true
	}
	if requestDeadlineExceeded(r, err) {
		writeAPIError(w, r, "GLOBAL-0308", "")
		return true
	}
	return false
}

// isAbandonedRequest reports whether err means "the caller went away"
// rather than "this request failed". BLD-046/BLD-052 both depend on the
// distinction: an abandoned request must not be written to the system error
// log, counted as a 5xx or allowed to page an on-call responder.
//
// Three signals, because a handler sees a different one depending on where
// it was when the client left:
//
//   - a cancellation error, when the work itself noticed ctx first;
//   - a done request context, which Go's http.Server cancels as soon as the
//     connection drops - the portable signal, and the one that catches a
//     streaming handler whose failure surfaced as a socket write error;
//   - an explicit broken-pipe/reset/closed-connection error, for the case
//     where the write failed before the context cancellation was observed.
//
// Deliberately NOT string-matching the platform's socket message
// ("wsasend: An existing connection was forcibly closed by the remote
// host." on Windows, "broken pipe" on Linux): that would be a different
// predicate on every OS, and the request-context check already covers both.
func isAbandonedRequest(r *http.Request, err error) bool {
	if err == nil {
		return false
	}
	if requestDeadlineExceeded(r, err) {
		return false
	}
	if engines.IsCancellation(err) {
		return true
	}
	if r != nil && r.Context().Err() != nil {
		return true
	}
	return errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, net.ErrClosed)
}

// requestDeadlineExceeded reports whether err stems from the request's own
// deadline (the 49.4.4 envelope's) running out, rather than the client
// leaving - the request context says which: DeadlineExceeded versus Canceled.
func requestDeadlineExceeded(r *http.Request, err error) bool {
	return err != nil && r != nil && errors.Is(r.Context().Err(), context.DeadlineExceeded)
}

// clientClosedRequestStatus mirrors nginx's non-standard 499. There is no
// RFC status for "the client went away", and returning 200 or 500 would both
// be wrong in access logs.
const clientClosedRequestStatus = 499

// writeAPIErrorGeneric writes a standardized error envelope for a call site
// that has no precise catalog scenario match yet. It keeps the caller's own
// message text verbatim and only attaches the nearest generic code (by HTTP
// status) so every response is at least consistently shaped and coded -
// EXCEPT for 5xx, where the caller's message is almost always a raw
// err.Error() from an internal failure (DB driver error, JSON marshal
// failure, ...), not curated user-facing text (unlike a 4xx call site's own
// message, e.g. "Field 'location' is required", which is deliberate and
// safe to show as-is).
//
// 20.6 (found via messy-data stress testing, 2026-07-25): this surfaced for
// real, not just in theory - a Unicode name (CJK/emoji) hits a Postgres
// encoding-mismatch error whose raw message
// ("character with byte sequence 0xe4 0xbd 0xa0 ... has no equivalent in
// encoding WIN1252") was going straight to the client. Past the specific
// info-leak/confusion risk, showing internal driver/schema detail to an end
// user on every unexpected 500 was already a real gap this generic-message
// fallback should have closed from the start. GLOBAL-0302's catalog message
// is shown instead; the raw message is still captured (LogRequired=true on
// that entry, via logForEntry below) so it's fully retrievable server-side
// by the correlation_id shown to the user - nothing is lost, only what's
// shown externally changes.
func writeAPIErrorGeneric(w http.ResponseWriter, r *http.Request, status int, message string) {
	// Stage 49.10.4: what the authenticated DAST sweep found at ~40 routes -
	// a handler passing err.Error() through, so "pq: invalid input syntax for
	// type uuid" or "sql: no rows in result set" reached the client, and a
	// value Postgres refused as malformed answered 500. Decided here, once,
	// for every caller: a missing row is "not found", a Postgres data
	// exception (SQLSTATE class 22 - a bad uuid, date or number, a NUL byte, a
	// negative OFFSET) is the request's fault, and driver text is logged,
	// never shown.
	raw := message
	status, driverText := classifyDriverMessage(status, message)
	// 312.1: since 283.3 a list read the user leaves stops its query in
	// Postgres, and the driver's "canceling statement" came back here as a 500
	// logged at Critical - one per abandoned list. A 5xx is judged by
	// writeEngineError's rule, so every caller passing a message gets it too.
	if status >= 500 && writeLeftOrTimedOut(w, r, errors.New(message)) {
		return
	}
	code, ok := genericCodeForStatus[status]
	if !ok {
		// GLOBAL-0302 ("Unexpected server error") only fits an unmapped 5xx -
		// an unmapped 4xx (e.g. 413 Payload Too Large) is a client-side
		// rejection, not a server failure, so it falls back to the generic
		// "Invalid format" bucket instead.
		if status >= 500 {
			code = "GLOBAL-0302"
		} else {
			code = "GLOBAL-0002"
		}
	}
	entry := errorCatalog[code]

	logForEntry(r, entry, raw)

	responseMessage := message
	switch {
	case status >= 500 && entry.UserMessage != "":
		responseMessage = entry.UserMessage
	case driverText && status == http.StatusNotFound && entry.UserMessage != "":
		responseMessage = entry.UserMessage
	case driverText:
		responseMessage = driverSafeMessage
	}

	_, _, correlationID := resolvedContext(r)
	saved, savedNote := savedOutcome(r, status)
	writeResponse(w, status, apiErrorBody{
		Saved:     saved,
		SavedNote: savedNote,
		Error:     responseMessage,
		// Stage 30.2.4: the catalog's UserAction is populated on all 302 rows
		// and had never been sent to a client. No `detail` here on purpose -
		// on a 4xx the caller's own specific message is already the headline,
		// and on a 5xx the raw internal message is deliberately withheld.
		UserAction:    refusalHint(code, message, entry.UserAction),
		Code:          code,
		CorrelationID: correlationID,
		Retryable:     entry.Retryable,
		DisplayStyle:  entry.DisplayStyle,
	})
}

// driverSafeMessage is what a 4xx says in place of a database driver's text.
const driverSafeMessage = "A value in this request is not valid."

// driverDataException matches the SQLSTATE lib/pq appends to its message,
// class 22 ("data exception"): the value sent is malformed for its column.
var driverDataException = regexp.MustCompile(`pq: .*\(22[0-9A-Z]{3}\)`)

// hasDriverText reports whether a message carries database driver output.
func hasDriverText(message string) bool {
	return strings.Contains(message, "pq: ") || strings.Contains(message, "sql: ")
}

// classifyDriverMessage (Stage 49.10.4) corrects the status of a message
// that carries database driver text, and reports whether it does: a missing
// row answers 404, a data exception answers 422 instead of 500.
func classifyDriverMessage(status int, message string) (int, bool) {
	if !hasDriverText(message) {
		return status, false
	}
	switch {
	case strings.Contains(message, sql.ErrNoRows.Error()):
		return http.StatusNotFound, true
	case status >= 500 && driverDataException.MatchString(message):
		return http.StatusUnprocessableEntity, true
	}
	return status, true
}

// CatalogEntries exposes the standardized message catalog as a slice, for
// cmd/gendocs to generate docs/guides/error-codes.md from. Exported purely so
// that reference page is produced from this exact map rather than transcribed
// by hand - a hand-copied list of 300 codes is stale the day someone adds one,
// which is precisely the class of drift Stage 30.3 had to spend a pass
// correcting. Returns copies; the catalog itself stays unexported and
// read-only.
func CatalogEntries() []CatalogEntry {
	out := make([]CatalogEntry, 0, len(errorCatalog))
	for _, e := range errorCatalog {
		out = append(out, e)
	}
	return out
}
