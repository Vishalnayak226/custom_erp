package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"wholeops_erp/engines"
)

// Stage 14.6: application version, embedded from the repo-root VERSION file
// at compile time so it can never drift out of sync with the binary that
// reads it. gitCommit/buildTime default to "dev"/"unknown" for a bare
// `go build` and are only populated by manage.ps1's release action, via
// `-ldflags "-X main.gitCommit=... -X main.buildTime=..."`.
//
//go:embed VERSION
var embeddedVersion string

var (
	gitCommit = "dev"
	buildTime = "unknown"
	// releaseVersion is the release number deploy.ps1 stamps on a production
	// build (cmd/releasever applies the numbering rule). Empty on any other
	// build, which then reports the VERSION file.
	releaseVersion = ""
)

// currentAppVersion returns the embedded VERSION file's content with
// surrounding whitespace (the trailing newline every text file has)
// trimmed - callers want "0.1.0", not "0.1.0\n".
// App version/build-stamp vars, rate limiting, CORS, inbound-webhook
// signature verification, and the security/feature/module gating middleware
// chain apiMiddleware wraps every route in. Extracted from the original
// single-file main.go (Stage 19 folder restructuring, 2026-07-19) - see
// routes.go for where these are actually wired together.

func currentAppVersion() string {
	if v := strings.TrimSpace(releaseVersion); v != "" {
		return v
	}
	return strings.TrimSpace(embeddedVersion)
}

// BuildIdentity is the running binary's version, commit and build time, for
// cmd/server's -record-release.
func BuildIdentity() (version, commit, built string) {
	return currentAppVersion(), gitCommit, buildTime
}

// releaseDate is the calendar day the running binary was built, derived from
// the ldflags-injected buildTime rather than stored separately - one stamped
// value cannot drift from itself. Returns "" for an unstamped `go build`
// (buildTime == "unknown"), which the UI renders as a development build.
func releaseDate() string {
	t, err := time.Parse(time.RFC3339, buildTime)
	if err != nil {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

// RequestContext holds basic metadata for tracking execution
type RequestContext struct {
	TenantID      string
	CorrelationID string
	UserID        string
	Role          string
	LocationCode  string
}

// RateLimiter is a sliding-window limiter keyed by caller (ip:category, plus
// a session fingerprint when the caller holds a token this server signed).
//
// 47.11.1 - bounded state. Keys used to be deleted never: each new key (a
// rotating IP, or before sessionFingerprint checked signatures, any junk
// bearer token) stayed in the map for the life of the process, ~119 bytes a
// key measured, so key churn grew memory without limit. Now:
//   - keys whose newest hit is older than the window are swept, at most once
//     every rateLimitSweepEvery;
//   - the table never holds more than rateLimitMaxKeys keys. A new key that
//     finds it full, after a forced sweep, is counted in a shared overflow
//     bucket for its limit instead. Keys already in the table keep their own
//     budgets, so a flood of new keys throttles newcomers, never existing
//     callers. Overflow use is logged once per sweep.
//
// Memory is therefore at most rateLimitMaxKeys entries, each holding at most
// its limit's worth of timestamps (refused requests are not stored).
//
// Replica semantics: this state is per process, on purpose. Behind N replicas
// without sticky routing a caller can draw up to N x a category's budget; the
// limiter damps abuse and protects each process's own capacity, it is not an
// exact cross-replica quota. Security state that must hold across replicas is
// already in PostgreSQL: account lockout (users.failed_login_count /
// locked_until), MFA and reset tokens, sessions' credential_version.
type RateLimiter struct {
	mu           sync.Mutex
	requests     map[string][]time.Time
	maxKeys      int
	window       time.Duration // longest window any caller has asked for
	lastSweep    time.Time
	overflowHits int // since the last sweep, for the ops log line
	clock        func() time.Time
}

const (
	rateLimitMaxKeys    = 100000
	rateLimitSweepEvery = 10 * time.Second
	// A forced sweep (table full) is itself rate limited, so a flood of new
	// keys cannot turn every request into a full scan.
	rateLimitForcedSweepEvery = time.Second
)

func NewRateLimiter() *RateLimiter {
	return &RateLimiter{
		requests:  make(map[string][]time.Time),
		maxKeys:   rateLimitMaxKeys,
		lastSweep: time.Now(),
		clock:     time.Now,
	}
}

func (rl *RateLimiter) Allow(key string, limit int, duration time.Duration) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.clock()
	if duration > rl.window {
		rl.window = duration
	}
	if now.Sub(rl.lastSweep) >= rateLimitSweepEvery {
		rl.sweep(now)
	}
	if _, known := rl.requests[key]; !known && len(rl.requests) >= rl.maxKeys {
		if now.Sub(rl.lastSweep) >= rateLimitForcedSweepEvery {
			rl.sweep(now)
		}
		if len(rl.requests) >= rl.maxKeys {
			rl.overflowHits++
			key = fmt.Sprintf("\x00overflow:%d:%s", limit, duration)
		}
	}

	cutoff := now.Add(-duration)
	var valid []time.Time
	for _, t := range rl.requests[key] {
		if t.After(cutoff) {
			valid = append(valid, t)
		}
	}

	if len(valid) >= limit {
		rl.requests[key] = valid
		return false
	}

	rl.requests[key] = append(valid, now)
	return true
}

// RetryAfter is how long until the key's oldest hit leaves the window and one
// more request fits, so a 429 can say when to come back (47.11.2). Zero when
// the key has no hits (it was folded into an overflow bucket).
func (rl *RateLimiter) RetryAfter(key string, duration time.Duration) time.Duration {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	hits := rl.requests[key]
	if len(hits) == 0 {
		return 0
	}
	if wait := hits[0].Add(duration).Sub(rl.clock()); wait > 0 {
		return wait
	}
	return 0
}

// sweep drops every key with no hit inside the longest window. Caller holds mu.
func (rl *RateLimiter) sweep(now time.Time) {
	cutoff := now.Add(-rl.window)
	for key, hits := range rl.requests {
		if len(hits) == 0 || !hits[len(hits)-1].After(cutoff) {
			delete(rl.requests, key)
		}
	}
	if rl.overflowHits > 0 {
		log.Printf("[RATE-LIMIT] key table full (%d keys); %d requests from new callers shared overflow budgets since the last sweep", len(rl.requests), rl.overflowHits)
		rl.overflowHits = 0
	}
	rl.lastSweep = now
}

var globalLimiter = NewRateLimiter()

// Per-tenant concurrency quota (24.30, loophole #32). This app runs one
// shared db.DB connection pool (db/db.go's dbMaxOpenConns, currently 50)
// across every tenant's schema via search_path, not a separate pool per
// tenant - a real per-tenant *pool* would be a bigger architecture change
// than this single-process/single-Postgres-instance app's current scale
// justifies (24.30's own checklist note). This bounds each tenant's share
// of that one shared pool instead: capping how many of a tenant's requests
// can be in-flight at once (each holding a connection) so one noisy tenant
// can't starve every other tenant of the shared pool.
// Stage 30.7: the "platform.per_tenant_max_concurrent_requests" setting
// (default still 15), bounded 1..500 in the registry.
func perTenantMaxConcurrentRequestsFor(tenantID string) int {
	return engines.GetSettingInt(tenantID, "platform.per_tenant_max_concurrent_requests")
}

type tenantConcurrencyLimiter struct {
	mu       sync.Mutex
	inFlight map[string]int
	heavy    map[string]int
	total    int // BLD-029: requests in flight across every client
}

// Once this fraction (3/4) of the server-wide cap is in use, a client at or
// over its fair share waits while a client under its share is still admitted.
const globalFairShareNum, globalFairShareDen = 3, 4

// globalMaxConcurrentRequests is the registered server-wide cap on requests
// in flight (BLD-029), read from the default client like the other
// platform-wide settings.
func globalMaxConcurrentRequests() int {
	return engines.GetSettingInt("default", "platform.global_max_concurrent_requests")
}

var tenantConcurrency = &tenantConcurrencyLimiter{inFlight: make(map[string]int), heavy: make(map[string]int)}

// busyRefusals counts admission refusals per tenant. A refusal used to write
// one system_error_logs row each (GLOBAL-0010 is log-required), so during a
// flood every turned-away request still spent a shared pool connection - the
// thing the refusal exists to protect (BLD-029: 85 refusals took the pool to
// 50 of 50). Now one summary row per tenant per minute carries the count.
var busyRefusals = struct {
	sync.Mutex
	pending map[string]int
	logged  map[string]time.Time
}{pending: map[string]int{}, logged: map[string]time.Time{}}

const busyRefusalLogEvery = time.Minute

// refuseBusy answers a request its tenant has no slot for: the same 503 body
// writeAPIErrorGeneric gives GLOBAL-0010, logged as a per-minute summary.
func refuseBusy(w http.ResponseWriter, r *http.Request, tenantID, message string) {
	entry := errorCatalog["GLOBAL-0010"]
	busyRefusals.Lock()
	busyRefusals.pending[tenantID]++
	count := 0
	if time.Since(busyRefusals.logged[tenantID]) >= busyRefusalLogEvery {
		count = busyRefusals.pending[tenantID]
		busyRefusals.pending[tenantID] = 0
		busyRefusals.logged[tenantID] = time.Now()
		if len(busyRefusals.logged) > authStateLikeCap {
			busyRefusals.logged = map[string]time.Time{tenantID: time.Now()}
			busyRefusals.pending = map[string]int{}
		}
	}
	busyRefusals.Unlock()
	_, _, correlationID := resolvedContext(r)
	if count > 0 {
		engines.LogSystemError(tenantID, correlationID, entry.Severity, entry.Module,
			fmt.Sprintf("[GLOBAL-0010] %d request(s) turned away in the last minute: this client is at its concurrency cap | last: %s %s", count, r.Method, r.URL.Path), "")
	}
	responseMessage := message
	if entry.UserMessage != "" {
		responseMessage = entry.UserMessage
	}
	w.Header().Set("Retry-After", "2")
	writeResponse(w, http.StatusServiceUnavailable, apiErrorBody{
		Error:         responseMessage,
		UserAction:    entry.UserAction,
		Code:          "GLOBAL-0010",
		CorrelationID: correlationID,
		Retryable:     entry.Retryable,
		DisplayStyle:  entry.DisplayStyle,
	})
}

// authStateLikeCap bounds the refusal bookkeeping like the other per-tenant
// maps (49.18.2): one entry per tenant, cleared if it ever grows past this.
const authStateLikeCap = 10000

// isHeavyRead names the reads that may run long - report runs and exports.
// 47.11.3: they may hold at most half of a tenant's slots, so a burst of them
// cannot leave a sale, a receipt or a sign-in waiting to finish.
func isHeavyRead(r *http.Request) bool {
	return r.Method == http.MethodGet && (strings.HasPrefix(r.URL.Path, "/api/v1/reports/") || strings.Contains(r.URL.Path, "/export"))
}

// priorityReserve (Stage 49.13.2) is the slots above a tenant's cap that only
// sign-in, health, cancellation and the emergency security controls may use,
// so a flood of ordinary work can never keep the administrator from signing
// in and stopping it. Small on purpose: each holds a pool connection.
const priorityReserve = 3

// isPriorityRequest names the requests that may use priorityReserve.
func isPriorityRequest(r *http.Request) bool {
	p := r.URL.Path
	switch p {
	case "/api/v1/login", "/api/v1/health", "/api/v1/ready":
		return true
	}
	return strings.HasPrefix(p, "/api/v1/auth/") || strings.HasPrefix(p, "/api/v1/admin/security/") ||
		(r.Method == http.MethodPost && strings.HasSuffix(p, "/cancel"))
}

// tillWriteReserve (370.14) is the slots above both caps - the client's and
// the server's - that only till and stock writes may use, so imports, report
// runs and screen reads that fill a client's share never keep a cashier's
// sale or a stock move waiting. A till write is also never turned away by the
// fair-share guard: it is the work that guard exists to keep moving. Small on
// purpose, like priorityReserve: each slot holds a pool connection, and the
// default caps (15 a client, 44 the server) plus this stay under the pool (50).
const tillWriteReserve = 3

// tillWritePrefixes are the till and stock writes tillWriteReserve protects:
// the sale, every POS write, stock adjustments and moves, transfers, goods
// receipts, returns and store counts. tillWriteUploads are file uploads under
// those prefixes; they are bulk work, not a till write.
var (
	tillWritePrefixes = []string{"/api/v1/pos/", "/api/v1/inventory/adjustments", "/api/v1/stock-locations/move",
		"/api/v1/transfer/", "/api/v1/grn-steps/", "/api/v1/returns", "/api/v1/store-app/counts"}
	tillWriteUploads = []string{"/api/v1/pos/offers/item-lists", "/api/v1/transfer/allocation"}
)

// isTillOrStockWrite names the requests that may use tillWriteReserve.
func isTillOrStockWrite(r *http.Request) bool {
	if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch {
		return false
	}
	p := r.URL.Path
	if p == "/api/v1/checkout" {
		return true
	}
	for _, up := range tillWriteUploads {
		if strings.HasPrefix(p, up) {
			return false
		}
	}
	for _, pre := range tillWritePrefixes {
		if strings.HasPrefix(p, pre) {
			return true
		}
	}
	return false
}

// lightAdmissionWait (47.11.3) is how long an ordinary request waits for a
// slot before it is turned away. A screen open fires its reads at once - the
// shell's boot calls and the list's own, 28 for a record list over HTTP/2 -
// and the cap used to refuse the ones past it on the spot (14 of 30 in
// TestStage47113NormalScreenBurstIsNotTurnedAway, 8 of 30 on the user's
// screen). A waiting request holds a goroutine, not a pool connection, which
// is what the cap protects; a flood still gets its 503 once the wait is up.
// Report runs and exports do not wait: they are told to come back (47.11.3).
const lightAdmissionWait = 1500 * time.Millisecond

// acquireClassWait is acquireClass that, for an ordinary request, keeps
// trying every 10 ms until wait is up or the caller has gone.
//
// Stage 49.10.5: the tenant's cap is read once per request, outside the
// limiter's lock. It was read on every 10 ms poll, under the one lock every
// tenant's admission and release share - a read that waits on the database
// (a client's schema look-up while the pool is exhausted) held that lock, so
// every client's sign-in and health check stalled behind it.
func (l *tenantConcurrencyLimiter) acquireClassWait(done <-chan struct{}, tenantID string, heavy, priority bool, wait time.Duration) bool {
	return l.acquireLaneWait(done, tenantID, heavy, priority, false, wait)
}

// acquireLaneWait is acquireClassWait with the till-write lane (370.14).
func (l *tenantConcurrencyLimiter) acquireLaneWait(done <-chan struct{}, tenantID string, heavy, priority, till bool, wait time.Duration) bool {
	limit := perTenantMaxConcurrentRequestsFor(tenantID)
	globalCap := globalMaxConcurrentRequests()
	if l.acquireLaneGlobal(tenantID, heavy, priority, till, limit, globalCap) {
		return true
	}
	if heavy || wait <= 0 {
		return false
	}
	deadline := time.Now().Add(wait)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return false
		case <-tick.C:
		}
		if l.acquireLaneGlobal(tenantID, heavy, priority, till, limit, globalCap) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
	}
}

// acquire returns true (and reserves a slot) if tenantID is below its
// concurrency cap (and, for a heavy read, below half of it). Callers that get
// true MUST call release exactly once with the same heavy flag.
func (l *tenantConcurrencyLimiter) acquire(tenantID string, heavy bool) bool {
	return l.acquireClass(tenantID, heavy, false)
}

// acquireClass is acquire with the priority lane: a priority request may go
// up to the cap plus priorityReserve.
func (l *tenantConcurrencyLimiter) acquireClass(tenantID string, heavy, priority bool) bool {
	return l.acquireClassGlobal(tenantID, heavy, priority, perTenantMaxConcurrentRequestsFor(tenantID), globalMaxConcurrentRequests())
}

// acquireClassLimit is acquireClass against a cap the caller already read;
// nothing under the lock touches the database.
func (l *tenantConcurrencyLimiter) acquireClassLimit(tenantID string, heavy, priority bool, limit int) bool {
	return l.acquireClassGlobal(tenantID, heavy, priority, limit, 0)
}

// acquireClassGlobal adds the server-wide guard (BLD-029). With globalCap > 0
// ordinary requests of all clients together hold at most globalCap slots (the
// shared pool minus a reserve); once 3/4 of it is in use a client at or over
// its fair share (globalCap / clients with work) is refused while a client
// under its share is still admitted. The priority lane is never blocked by
// it. globalCap 0 turns the guard off. Nothing here touches the database.
func (l *tenantConcurrencyLimiter) acquireClassGlobal(tenantID string, heavy, priority bool, limit, globalCap int) bool {
	return l.acquireLaneGlobal(tenantID, heavy, priority, false, limit, globalCap)
}

// acquireLaneGlobal is acquireClassGlobal with the till-write lane (370.14):
// a till or stock write may use tillWriteReserve above the client's cap and
// above the server-wide cap, and the fair-share guard never refuses it.
func (l *tenantConcurrencyLimiter) acquireLaneGlobal(tenantID string, heavy, priority, till bool, limit, globalCap int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	capFor := limit
	if priority {
		capFor += priorityReserve
	} else if till {
		capFor += tillWriteReserve
	}
	if l.inFlight[tenantID] >= capFor {
		return false
	}
	if globalCap > 0 && till && !priority {
		if l.total >= globalCap+tillWriteReserve {
			return false
		}
	} else if globalCap > 0 && !priority {
		if l.total >= globalCap {
			return false
		}
		if l.total >= globalCap*globalFairShareNum/globalFairShareDen {
			active := len(l.inFlight)
			if l.inFlight[tenantID] == 0 {
				active++
			}
			if l.inFlight[tenantID] >= max(1, globalCap/active) {
				return false
			}
		}
	}
	if heavy {
		if l.heavy[tenantID] >= max(1, limit/2) {
			return false
		}
		l.heavy[tenantID]++
	}
	l.inFlight[tenantID]++
	l.total++
	return true
}

func (l *tenantConcurrencyLimiter) release(tenantID string, heavy bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.total > 0 {
		l.total--
	}
	if heavy {
		if l.heavy[tenantID] > 1 {
			l.heavy[tenantID]--
		} else {
			delete(l.heavy, tenantID)
		}
	}
	// 47.11.1: a tenant leaves the map when its last request ends, so the
	// map holds only tenants with work in flight. It used to keep every
	// tenant id it had ever seen at 0, and before authentication the id can
	// be whatever a caller put in X-Tenant-ID or ?tenant_id=.
	if l.inFlight[tenantID] > 1 {
		l.inFlight[tenantID]--
	} else {
		delete(l.inFlight, tenantID)
	}
}

// snapshot returns a copy of current in-flight request counts per tenant,
// for the Stage 26.1.5 tenant-usage/health dashboard (handleTenantUsage).
// Only tenants with at least one in-flight request have an entry - callers
// must treat a missing tenant as 0, not as "unknown".
func (l *tenantConcurrencyLimiter) snapshot() map[string]int {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[string]int, len(l.inFlight))
	for k, v := range l.inFlight {
		out[k] = v
	}
	return out
}

// rateLimitCategory classifies a request into one of SEC-V2 5's API types
// and returns that category's per-minute budget (Stage 13.14). Categories
// SEC-V2 names that don't apply to this codebase are omitted rather than
// faked: Payment Callback (no payment gateway integration exists),
// GST/IRN retry (no real IRN integration - Stage 13.10 scoped that out
// explicitly), and POS Offline Sync (no offline-sync feature exists).
// Webhook signature/timestamp validation is tracked separately
// (micro_checklist Stage 9.2) - this function only assigns its rate budget.
// passwordChangeAllowedPaths are the only calls a session holding an
// administrator-issued password may make (Stage 57.17): setting a new one,
// and reading who it is so the forced-change screen can greet the user.
// purposeTokenRoutes are the only paths each purpose token may call (Stage
// 49.2.8); a purpose not listed may call nothing.
var purposeTokenRoutes = map[string]map[string]bool{
	"mfa_enroll":    {"/api/v1/auth/mfa/enroll": true, "/api/v1/auth/mfa/activate": true},
	"mfa_challenge": {"/api/v1/auth/mfa/verify": true, "/api/v1/auth/passkey/options": true, "/api/v1/auth/passkey/verify": true},
}

var passwordChangeAllowedPaths = map[string]bool{
	"/api/v1/me/change-password": true,
	"/api/v1/me":                 true,
}

func rateLimitCategory(path, method string) (category string, limit int) {
	switch {
	case strings.HasPrefix(path, "/api/v1/procurement/vendor-link/public"):
		// Stage 148.18: the vendor's signed PO link has no session, so it is keyed by address and kept tight.
		return "vendor-link", 20
	case path == "/api/v1/security/csp-report":
		// Stage 57: a browser posts one report per violation - ~28 per page
		// load today (report-only style-src-attr) - with no Authorization
		// header, so these landed in the IP-keyed "default" bucket. Several
		// tills behind one shop IP then used up 60/min on reports alone and
		// the next ordinary unauthenticated request (the login screen's own
		// calls) was refused with a Rate Limit message. Reports get their own
		// bucket so this noise can never starve a real request. Each report
		// is one log line, so a generous ceiling is still a ceiling.
		return "csp-report", 600
	case path == "/api/v1/logs/browser-error":
		// 158.3: the app reports at most five of its own errors a page, so
		// they get a small bucket of their own and never spend the 60/min
		// a user's real calls share.
		return "browser-error", 20
	case strings.HasSuffix(path, "/login") || strings.HasSuffix(path, "/mfa/verify") || strings.HasSuffix(path, "/mfa/activate") ||
		strings.HasSuffix(path, "/forgot-password") || strings.HasSuffix(path, "/reset-password") ||
		strings.HasSuffix(path, "/operator-handoff"):
		// Login API: also covers MFA code submission (brute-forceable
		// 6-digit TOTP) and password reset request/completion (24.28) -
		// both are exactly the kind of low-frequency, high-sensitivity
		// action that needs the tightest budget, not the 60/min default.
		return "login", 5
	case (strings.HasPrefix(path, "/api/v1/import/") && method != "GET") ||
		(strings.HasPrefix(path, "/api/v1/pim/import-templates/") && (strings.HasSuffix(path, "/preview") || strings.HasSuffix(path, "/import"))) ||
		strings.HasPrefix(path, "/api/v1/pim/product-sheet/"): // 146.5.4: same file work, same budget
		// Bulk Upload API: file processing is the heaviest per-request cost
		// in this codebase, so it gets the tightest non-login budget.
		// BLD-046: the templated PIM import path (RunPIMImportTemplate) does
		// the same CSV parse/validate/write work as the plain /api/v1/import/
		// path below but previously fell through to the generic 60/min
		// "default" bucket - 6x looser for equivalent per-request cost, just
		// because its route doesn't share the /api/v1/import/ prefix.
		// preview-mapping (a lightweight template lookup, no file upload) is
		// deliberately not included here; nor (297.2) are the import screens'
		// own lookups, GET .../template and .../load-order: choosing a few
		// record types in a minute spent the budget the file itself needs.
		return "bulk-upload", 10
	case strings.HasPrefix(path, "/api/v1/reports/") || strings.HasSuffix(path, "/finance/trial-balance"):
		// Report API: SEC-V2 asks these be restricted/queued as "heavy".
		//
		// Stage 30.5.9: raised from 20 to 60. The catalog has grown to 46
		// reports across 12 categories, and simply clicking through them to
		// see what they do tripped the limit part-way with a bare "Too many
		// requests" - the budget was sized when browsing the catalog wasn't
		// something a user could do. 60/min is still a real ceiling on
		// scripted abuse (these are the heaviest queries here) while leaving
		// interactive browsing alone. Combined with the per-session keying
		// below, one user can no longer consume a shared site's whole budget.
		return "report", 60
	case strings.HasPrefix(path, "/api/v1/integration/shopify/") || strings.HasPrefix(path, "/api/v1/integration/courier/") ||
		strings.HasPrefix(path, "/api/v1/integration/razorpay/"):
		// Webhook API: bursts from the external platform are expected and
		// legitimate, so this gets a higher budget than login/reports.
		return "webhook", 30
	case path == "/api/v1/pricing/line":
		// Stage 148.26: one price lookup per item picked on an invoice, so it
		// shares the generous search budget, not the 60/min default.
		return "search", 100
	case strings.HasPrefix(path, "/api/v1/doc/") && method == "GET":
		// Search API: the generic doc list/get endpoint. Already paginated
		// server-side (Stage 1.4/hardening_roadmap Phase 2.4), so a
		// generous budget is safe here.
		return "search", 100
	case method == "GET" && (isImageReadPath(path) || strings.HasPrefix(path, "/media/")): // 146.5.9: signed public image addresses
		// Stage 95: a PO's Images page loads one thumbnail per image - 40 on
		// a 20-line PO - and the browser keeps each one (an image id never
		// changes what it names), so image reads get their own bucket rather
		// than spending the 60/min every other call shares.
		return "image", 600
	case method == "POST" && (path == "/api/v1/images" ||
		(strings.HasPrefix(path, "/api/v1/procurement/purchase-order/") && strings.HasSuffix(path, "/images"))):
		// Stage 95: dropping a folder of photos on a PO is one upload per file.
		return "image-upload", 120
	case method == "PUT" && strings.HasPrefix(path, "/api/v1/uploads/"):
		// 297.2: a large import file goes up in pieces of 64 KiB to 1 MiB, so
		// a 100 MB file on a fast line is a hundred or more PUTs a minute.
		// They get their own bucket and never spend what other calls share.
		return "upload-piece", 600
	case method == "GET" && (path == "/api/v1/version" || path == "/api/v1/branding" || path == "/api/v1/branding/logo"):
		// Stage 141.4: what every page load and the sign-in screen ask first -
		// small, read-only and the same for everyone - in their own bucket, so
		// refreshing can never leave a client without its logo or a screen
		// without the build it runs.
		return "shell", 300
	default:
		return "default", 60
	}
}

// signedInDefaultLimit (Stage 141.4) is the "default" budget for a request
// carrying a session this server signed. One load of a setup screen makes 16
// such calls, so 60/min ran out after three or four refreshes (user video,
// 2026-10-29) and the failed calls emptied the menu. 300/min is still a
// per-session ceiling on a script; signed-out callers keep 60 and login keeps 5.
const signedInDefaultLimit = 300

// signedInSearchLimit (451.1) is the record-read ("search", GET /api/v1/doc/...)
// budget for a signed session: the same as everything else it calls. Record
// reads are most of what a screen asks, yet the bucket stayed at 100 when the
// default went to 300, so one heavy list (minn, 2026-12-04: a name read per
// cell) left every other screen on "Rate Limit" for a minute. Signed-out
// callers keep 100.
const signedInSearchLimit = 300

func isImageReadPath(path string) bool {
	if strings.HasPrefix(path, "/api/v1/images/") {
		return true
	}
	return strings.HasPrefix(path, "/api/v1/pim/media/") &&
		(strings.HasSuffix(path, "/thumbnail") || strings.HasSuffix(path, "/file") || strings.Contains(path, "/transform/"))
}

// safeFilterKeyRe allowlists dynamic query-filter keys before they're spliced into SQL
// (data->>'<key>'). Only plain identifiers are permitted - no quotes, operators, or whitespace.
var safeFilterKeyRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,63}$`)

// maxListFilterValues bounds a repeated list filter (267.1: status=A&status=B
// matches either) - enough for any status group, never an open-ended IN list.
const maxListFilterValues = 20

// Pagination bounds for the generic document list endpoint. defaultListLimit applies
// even when the caller passes no limit/offset at all, so the endpoint can never return
// a truly unbounded result set; maxListLimit caps what a caller can explicitly request.
// Stage 30.7: both are now settings ("platform.default_list_limit" /
// "platform.max_list_limit", defaults still 500 and 1000) with registry
// bounds, so they can be retuned per tenant without a redeploy.
func defaultListLimitFor(tenantID string) int {
	return engines.GetSettingInt(tenantID, "platform.default_list_limit")
}

func maxListLimitFor(tenantID string) int {
	return engines.GetSettingInt(tenantID, "platform.max_list_limit")
}

// corsAllowedOrigins is the explicit CORS allowlist. Local dev origins are always
// included; CORS_ALLOWED_ORIGINS (comma-separated) adds more for real deployments.
// An Origin not in this set never gets Access-Control-Allow-Origin/-Credentials -
// the browser blocks the cross-origin response, which is the point.
var corsAllowedOrigins = loadCORSAllowlist()

// Account-level brute-force lockout thresholds (Stage 14.21-14.24). 10
// attempts is deliberately more permissive than the IP-scoped rate
// limiter's 5/min (Stage 13.14) - that one already stops a single-source
// burst; this one exists for the distributed case, so it shouldn't also
// punish a legitimate user who mistypes a password a few times.
// Stage 30.7 moved both to the settings registry
// ("security.account_lockout_threshold" / "...\_duration_minutes", defaults
// still 10 and 15m) so an admin can retune them without a redeploy.
func accountLockoutThresholdFor(tenantID string) int {
	return engines.GetSettingInt(tenantID, "security.account_lockout_threshold")
}

func accountLockoutDurationMinutesFor(tenantID string) int {
	return engines.GetSettingInt(tenantID, "security.account_lockout_duration_minutes")
}

// shopifyWebhookSecret (Stage 14.21-14.24, closes the same gap the
// re-opened Stage 9.2 item tracked) - same override-via-env-var pattern as
// JWT_SECRET/CORS_ALLOWED_ORIGINS. Unlike JWT_SECRET, this can't be
// auto-generated and silently persisted: it has to match a value
// configured on Shopify's side too.
//
// 24.35 (2026-07-25): an unset secret used to mean "skip verification,
// accept the request anyway" - that fails OPEN, so anyone who knows (or
// guesses) this endpoint's URL could POST an unauthenticated forged
// "Shopify" order/product payload and have it processed as genuine. Fails
// CLOSED instead now, matching engines.VerifyWebhookHMAC's (BigCommerce)
// posture: no secret configured means the integration isn't set up for
// this environment, so inbound webhook traffic is rejected outright, not
// silently trusted.
var shopifyWebhookSecret = os.Getenv("SHOPIFY_WEBHOOK_SECRET")
var shopifyWebhookSecretWarnOnce sync.Once

// verifyShopifyWebhookSignature checks the X-Shopify-Hmac-Sha256 header
// (base64 HMAC-SHA256 of the raw body) against shopifyWebhookSecret, using
// a constant-time comparison. Returns false (rejects the request) if no
// secret is configured (logging a one-time warning in that case so an
// operator notices the endpoint is currently rejecting all traffic) or if
// the signature doesn't match.
func verifyShopifyWebhookSignature(r *http.Request, body []byte) bool {
	if shopifyWebhookSecret == "" {
		shopifyWebhookSecretWarnOnce.Do(func() {
			log.Println("[SECURITY] SHOPIFY_WEBHOOK_SECRET is not set - inbound Shopify webhooks are being REJECTED (fail-closed). Set it before wiring up real Shopify traffic.")
		})
		return false
	}
	sig := r.Header.Get("X-Shopify-Hmac-Sha256")
	if sig == "" {
		return false
	}
	h := hmac.New(sha256.New, []byte(shopifyWebhookSecret))
	h.Write(body)
	expected := base64.StdEncoding.EncodeToString(h.Sum(nil))
	return hmac.Equal([]byte(sig), []byte(expected))
}

// publicRoutes lists the only endpoints reachable with no bearer token at
// all (Stage 14.6 adds /api/v1/version to what was previously just /login -
// a client/ops tool needs to be able to check what build is running without
// first authenticating). Deliberately a small, explicit allowlist rather
// than a path-prefix rule, so adding a new public route is always a
// one-line, reviewable decision.
var publicRoutes = map[string]bool{
	"/api/v1/login":   true,
	"/api/v1/version": true,
	// Stage 134.10: the client's brand for its own sign-in page - company
	// name, colour, logo; nothing when branding is off.
	"/api/v1/branding":      true,
	"/api/v1/branding/logo": true,
	"/api/v1/health":        true,
	// BLD-052: same tier as /health - a load balancer deciding whether to
	// send traffic here cannot hold a bearer token. Reports only this
	// repository's own migration filenames and build identity, never
	// tenant data.
	"/api/v1/ready":                true,
	"/api/v1/security/csp-report":  true,
	"/api/v1/auth/forgot-password": true,
	"/api/v1/auth/reset-password":  true,
	// Stage 125.2: the single-use hand-off code is the credential.
	"/api/v1/auth/operator-handoff": true,
	// Stage 102.1.4: a shared store phone's sign-in screen has no session.
	// The phone's registration token (and, for pin/login, the person's PIN)
	// is the credential, checked in the handler; pin/login ends in /login, so
	// it shares the password login's 5-a-minute bucket.
	"/api/v1/store-app/device/check": true,
	"/api/v1/store-app/pin/login":    true,
	// Stage 35.5: couriers cannot hold a human ERP bearer token. These two
	// fixed provider endpoints are public only up to their handler's mandatory
	// per-tenant HMAC verification; a missing or invalid signature is 401.
	"/api/v1/integration/courier/delhivery/tracking":  true,
	"/api/v1/integration/courier/shiprocket/tracking": true,
	// Stage 99: Shopify's webhooks, proven by the channel's own HMAC secret.
	"/api/v1/integration/shopify/webhook": true,
	// 185.3: Razorpay's payment-link webhooks, proven by the client's webhook secret.
	"/api/v1/integration/razorpay/webhook": true,
	// 50.12: Razorpay subscription webhooks for the platform's own account, same HMAC proof.
	"/api/v1/integration/razorpay/subscription-webhook": true,
	// Stage 39.6: the Knowledge Center is authenticated by default. These three
	// serve only articles whose own frontmatter says `public: true` - the
	// integration/API subset an integrator needs before they have a login. The
	// handlers refuse every other slug with the same 404 an unknown slug gets.
	"/api/v1/help/public/index":        true,
	"/api/v1/help/public/article":      true,
	"/api/v1/help/public/search-index": true,
	// Stage 36.3.4: PIM import hook. An external system holds only its own
	// minted token (X-Hook-Token), never a session - public only up to that
	// header's mandatory verification inside the handler, the same posture
	// the two courier tracking routes above already take with their HMAC.
	"/api/v1/pim/import/hook": true,
	// Stage 36.4.4: PIM catalog share link. A partner holds only the share
	// token (?token=, verified inside the handler by SHA-256 digest
	// comparison), never a session - the same posture as the hook above,
	// carried as a query parameter instead of a header because this route
	// has to be openable from a plain browser click.
	"/api/v1/pim/catalog-share": true,
	// Stage 101: a customer's own preference / unsubscribe and feedback pages
	// (the link's random token, stored only as a hash, is the credential; it
	// names no customer), and provider callbacks (the sender's callback key,
	// plus WhatsApp's X-Hub-Signature-256 checked against the app secret).
	"/api/v1/crm/public/preferences":                  true,
	"/api/v1/crm/public/unsubscribe":                  true,
	"/api/v1/crm/public/feedback":                     true,
	"/api/v1/procurement/vendor-link/public":          true,
	"/api/v1/procurement/vendor-link/public/proposal": true,
	"/api/v1/procurement/vendor-link/public/invoice":  true,
	"/api/v1/crm/hooks/whatsapp":                      true,
	"/api/v1/crm/hooks/sms":                           true,
	"/api/v1/crm/hooks/email":                         true,
	"/api/v1/crm/hooks/webhook":                       true,
	// 486.4: Meta's lead webhook - the address's key names the account, and
	// X-Hub-Signature-256 is checked against its app secret.
	"/api/v1/crm/hooks/meta-leads": true,
	// BLD-031 (2026-09-23): Shopify itself cannot hold a human ERP bearer
	// token either - the same reasoning as the courier routes above, missed
	// when these two were added (Stage 14.21-14.24/16). Without this entry
	// apiMiddleware's own "no token and not an explicit public route" gate
	// (below) rejected every genuine Shopify webhook call with a 401 before
	// verifyShopifyWebhookSignature ever ran, making the real inbound
	// integration unreachable regardless of SHOPIFY_WEBHOOK_SECRET being
	// configured correctly - found by the first HTTP-level test either route
	// ever had. Public only up to that mandatory signature check.
	"/api/v1/integration/shopify/order":       true,
	"/api/v1/integration/shopify/product/map": true,
}

func loadCORSAllowlist() map[string]bool {
	allowed := map[string]bool{
		"http://localhost:8080": true,
		"http://127.0.0.1:8080": true,
	}
	if v := os.Getenv("CORS_ALLOWED_ORIGINS"); v != "" {
		for _, o := range strings.Split(v, ",") {
			if o = strings.TrimSpace(o); o != "" {
				// 49.4.2: exact origins only; "null", "*" and paths are dropped.
				if norm, ok := normalizeCORSOrigin(o); ok {
					allowed[norm] = true
				} else {
					log.Printf("[cors] ignoring CORS_ALLOWED_ORIGINS entry %q: not an exact scheme://host[:port] origin", o)
				}
			}
		}
	}
	return allowed
}

func generateUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Middleware wrapper to inject TenantID, User Claims, and enforce security policies
// securityHeaders sets browser-enforced defensive headers on every response -
// static assets and API alike - by wrapping the whole mux once, rather than
// depending on every future route remembering to add apiMiddleware.
//
// 47.8.2: script-src is now enforced as 'self' with no inline exception. The
// migration that made this possible removed all 126 inline event-handler
// attributes (109 in app.js/view-*.js, 17 in index.html) in favour of the
// delegated data-act dispatcher in public/app.js; index.html already carried
// no inline <script> blocks, every script being an external file.
//
// No nonce and no hash list, deliberately. A nonce exists to permit inline
// <script> elements, and there are none - it would add a per-request value to
// generate, thread into the HTML and defeat static caching of index.html, to
// permit something this app does not do. Worth noting a nonce would not have
// helped with the actual blocker either: script-src nonces do not whitelist
// inline event-handler ATTRIBUTES (that needs 'unsafe-hashes', which is a
// weaker position than removing them). 'self' with zero inline script is the
// strictest and simplest of the three.
//
// Verified before flipping: a browser sweep of all 29 views against the
// report-only candidate reported zero violations of any directive and zero
// page errors; every one of the 128 data-act reference sites resolves to a
// real function.
//
// style-src is 'self' too (49.4.3, ask 191): run-time styles go through the
// CSSOM (data-css applied by applyDataCss, constructed sheets by adoptCss in
// public/app.js), which the policy allows; a style="..." attribute or a
// <style> element in markup is refused. Flipped the same way as script-src:
// a crawl of all 74 menu views and 323 doctype lists and New forms against
// the report-only candidate logged zero style-src violations and zero page
// errors, and the 35 print paths passed with it enforced.
// TestPublicStylesGoThroughTheCSSOM keeps new markup styles out. The
// report-only header now carries the Trusted Types trial alone.
// frame-ancestors 'none' keeps clickjacking protection.
func securityHeaders(next http.Handler) http.Handler {
	// Stage 40.4: style-src/font-src used to carve out Google Fonts, because
	// public/styles.css @imported fonts.googleapis.com. That import is gone -
	// the app now uses the platform UI font and loads no third-party resource
	// of any kind - so the two exceptions came out with it. 'self' everywhere
	// is both faster (no third-party round trip on the critical path) and
	// strictly tighter: nothing outside this origin can be fetched at all.
	const csp = "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self'; " +
		"font-src 'self'; " +
		// blob: (not just data:) is required for the PIM media gallery
		// (Stage 15.2/26.4.4): images/thumbnails are fetched as authenticated
		// blobs and rendered via URL.createObjectURL, since a plain <img src>
		// can't carry the Authorization header the media endpoints require -
		// found via a live browser check (CSP was silently blocking every
		// media thumbnail/preview in the gallery until this was added).
		"img-src 'self' data: blob:; " +
		// The print agent (PrintBridge, Stage 31.1; it speaks the QZ Tray
		// protocol) is a local WebSocket bridge, not a third-party service -
		// both hosts are loopback (localhost.qz.io is the protocol's public DNS
		// name that resolves to 127.0.0.1, per public/print-agent.js's own
		// comment; used only so an https:// page gets a certificate the agent
		// can present for a loopback socket). Found by a live browser check,
		// the same way as the img-src exception above: without this,
		// `connect-src 'self'` silently blocked all 8 of the agent's candidate
		// ports and one-click printing fell back to the browser dialog on
		// every single job, with no visible error anywhere. 203.2 made the
		// plain socket 127.0.0.1 (the agent listens there only), which
		// `localhost` does not match in CSP, so both names are allowed (193).
		"connect-src 'self' ws://localhost:* ws://127.0.0.1:* wss://localhost.qz.io:*; " +
		// Stage 137.5: a hidden frame opens printbridge://wake to start
		// PrintBridge when it is not answering (public/print-agent.js). Only
		// that scheme; a frame of any other site stays refused.
		"frame-src 'self' printbridge:; " +
		"object-src 'none'; " +
		"base-uri 'self'; " +
		"form-action 'self'; " +
		"frame-ancestors 'none'"
	// The report-only copy of the enforced policy sends what it would refuse to
	// the report endpoint (the enforced policy has no report-uri). With
	// CSP_TRUSTED_TYPES_TRIAL=on it also carries the next step, Trusted Types,
	// reported and not enforced, for the reason script-src and style-src were
	// reported first: the violations are seen in real journeys before a policy
	// refuses them.
	const cspReportOnlyBase = "default-src 'self'; " +
		"script-src 'self'; " +
		"style-src 'self'; " +
		"font-src 'self'; " +
		"img-src 'self' data: blob:; " +
		"connect-src 'self' ws://localhost:* ws://127.0.0.1:* wss://localhost.qz.io:*; " +
		"frame-src 'self' printbridge:; " +
		"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; "
	cspReportOnly := cspReportOnlyBase + "report-uri /api/v1/security/csp-report"
	if cspTrustedTypesTrial() {
		// 49.4.3: every string-to-DOM sink (innerHTML, insertAdjacentHTML, ...) not given a TrustedHTML is
		// reported as a trusted-types-sink violation and still runs.
		cspReportOnly = cspReportOnlyBase + "require-trusted-types-for 'script'; " + "report-uri /api/v1/security/csp-report"
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		// Strict-Transport-Security is a no-op over plain HTTP (dev today) and
		// only takes effect once served over TLS - safe to set unconditionally.
		w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("Content-Security-Policy-Report-Only", cspReportOnly)
		// Set here rather than on the reverse proxy (Stage 26.1.3) so the
		// guarantee holds whether or not Caddy is in front - the tunnel-only
		// access path today bypasses the proxy entirely.
		//
		// no-referrer: this app's URLs carry document ids and report filters,
		// and nothing here needs a Referer. The only outbound requests the CSP
		// permits are Google Fonts, which don't.
		w.Header().Set("Referrer-Policy", "no-referrer")
		// Deny the ambient-capability APIs outright. The app uses none of them;
		// stating so stops a future dependency or an injected script from
		// silently reaching for one. The one exception is the store app's
		// camera, see permissionsPolicyFor.
		w.Header().Set("Permissions-Policy", permissionsPolicyFor(r.URL.Path))
		next.ServeHTTP(w, r)
	})
}

// cspTrustedTypesTrial reports whether the report-only policy carries the
// Trusted Types trial (49.4.3). Off unless CSP_TRUSTED_TYPES_TRIAL is on, 1 or
// true (238.2): the app writes markup through innerHTML hundreds of times a
// screen, and the browser files a report for each one (about 1 ms a write on a
// laptop, 20 ms on a slow phone). Turn it on for a CSP sweep crawl only.
func cspTrustedTypesTrial() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CSP_TRUSTED_TYPES_TRIAL"))) {
	case "on", "1", "true":
		return true
	}
	return false
}

// permissionsPolicyFor allows the camera, same-origin only, on the store app
// (public/store/, Stage 102.1.2 - scanning a barcode with the phone) and
// keeps every capability denied everywhere else, the ERP screens included.
func permissionsPolicyFor(path string) string {
	camera := "camera=()"
	if path == "/store" || strings.HasPrefix(path, "/store/") {
		camera = "camera=(self)"
	}
	return "geolocation=(), microphone=(), " + camera + ", payment=(), usb=(), interest-cohort=()"
}

// featureGate 403s a request if the resolved tenant has the named feature
// flag disabled. Must be composed inside apiMiddleware (e.g.
// apiMiddleware(featureGate("wms_integration", handler))) since it reads
// Resolved-Tenant-ID, which apiMiddleware sets before calling next. Any
// failure to positively confirm "enabled" (DB error, flag never registered
// for this tenant) blocks the request - same fail-closed default
// engines.IsFeatureEnabled already applies for an unregistered flag.
func featureGate(featureName string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID := r.Header.Get("Resolved-Tenant-ID")
		enabled, _ := engines.IsFeatureEnabled(tenantID, featureName)
		if !enabled {
			// Decided (docs/micro_checklist.md 23.13): the matrix's SAAS-0192
			// "Feature flag disabled" row specifies a soft 200/inline
			// response, but this gate deliberately keeps failing closed with
			// 403. A disabled-feature request is exactly the kind of
			// authorization check that should never look like success to a
			// caller that didn't pass it - a soft 200 here would mean every
			// caller (including this codebase's own frontend fetch helpers,
			// which treat any 2xx as "request succeeded") has to separately
			// inspect the body to discover the action never ran, which is a
			// worse and more error-prone contract than a plain 403. Kept as
			// a generic-coded 403 rather than adopting the matrix's row.
			writeAPIErrorGeneric(w, r, http.StatusForbidden, fmt.Sprintf("Feature '%s' is disabled for this tenant", featureName))
			return
		}
		next(w, r)
	}
}

// moduleGate 403s a request if the resolved tenant has the named functional
// module disabled (Stage 14.1, public.modules / tenant_default.module_entitlements
// - see engines/modules.go). Sibling of featureGate: same composition rule
// (must sit inside apiMiddleware so Resolved-Tenant-ID is already set), same
// fail-closed default. featureGate gates optional external integrations
// (Shopify/WMS/forecasting); moduleGate gates whole functional areas of the
// core product (HR, Manufacturing, Assets, ...) - the two are independent
// and can both wrap the same handler.
func moduleGate(moduleKey string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID := r.Header.Get("Resolved-Tenant-ID")
		enabled, _ := engines.IsModuleEnabled(tenantID, moduleKey)
		if !enabled {
			// SAAS-0191 "Module disabled for tenant" - exact scenario + status
			// (403) match for this gate.
			writeAPIError(w, r, "SAAS-0191", "")
			return
		}
		next(w, r)
	}
}

// moduleGateAny admits a tenant with any one of the modules. Stage 88.2: the
// fulfillment task's pick, pack and reject routes serve OMS ▸ Pick / Pack as
// well as the WMS floor, so an OMS-only tenant can fulfil its own orders.
func moduleGateAny(moduleKeys []string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tenantID := r.Header.Get("Resolved-Tenant-ID")
		for _, key := range moduleKeys {
			if enabled, _ := engines.IsModuleEnabled(tenantID, key); enabled {
				next(w, r)
				return
			}
		}
		writeAPIError(w, r, "SAAS-0191", "")
	}
}

// trustProxy (Stage 28.4) is set when the app runs behind a trusted reverse
// proxy (Caddy - see deploy/Caddyfile). Off by default: without a proxy in
// front, a direct client could forge X-Forwarded-For, so the socket's
// RemoteAddr is the only trustworthy source of the client IP.
var trustProxy = os.Getenv("TRUST_PROXY") == "1" || strings.EqualFold(os.Getenv("TRUST_PROXY"), "true")

// defaultTrustedProxyCIDRs mirrors what deploy/Caddyfile trusts
// (`trusted_proxies static private_ranges`) plus loopback, since Caddy reaches
// the Go process over 127.0.0.1. Kept in sync with that file by hand - they
// describe the same trust boundary from two sides.
var defaultTrustedProxyCIDRs = []string{
	"127.0.0.0/8", "::1/128",
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16",
	"fc00::/7",
	"169.254.0.0/16", "fe80::/10",
}

// trustedProxyNets is the set of hops whose own address is never the client.
// TRUSTED_PROXY_CIDRS (comma-separated) extends it, and that is the whole
// mechanism Cloudflare activation needs: add Cloudflare's published edge CIDRs
// to that variable and per-client rate limiting keeps working through their
// proxy, with no code change and no redeploy of this binary's logic.
var trustedProxyNets = loadTrustedProxyNets()

func loadTrustedProxyNets() []*net.IPNet {
	specs := append([]string{}, defaultTrustedProxyCIDRs...)
	if extra := os.Getenv("TRUSTED_PROXY_CIDRS"); extra != "" {
		for _, spec := range strings.Split(extra, ",") {
			if spec = strings.TrimSpace(spec); spec != "" {
				specs = append(specs, spec)
			}
		}
	}
	nets := make([]*net.IPNet, 0, len(specs))
	for _, spec := range specs {
		_, network, err := net.ParseCIDR(spec)
		if err != nil {
			// A typo in TRUSTED_PROXY_CIDRS must not silently widen or narrow
			// the trust boundary without saying so.
			log.Printf("[WARN] ignoring unparseable trusted proxy CIDR %q: %v", spec, err)
			continue
		}
		nets = append(nets, network)
	}
	return nets
}

func isTrustedProxyIP(ip net.IP) bool {
	for _, network := range trustedProxyNets {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// trustedClientIPHeader (422.1) names a header the edge in front of this
// server sets to the real client address and that a client cannot set through
// it - Railway's edge sets X-Real-IP so. Railway's edge nodes change address
// per request and are rented space (CDN77), so trusting their ranges for the
// X-Forwarded-For walk would let anyone renting one choose their own bucket;
// this names the one header instead. Off unless TRUSTED_CLIENT_IP_HEADER is
// set, and read only when the socket peer is a trusted proxy (the platform's
// own hop), so a direct caller cannot use it. The droplet's Caddy needs none.
var trustedClientIPHeader = strings.TrimSpace(os.Getenv("TRUSTED_CLIENT_IP_HEADER"))

// trustedClientHeaderIP is that header's address, or "" when it is off, the
// peer is not a trusted proxy, or the value is not one address.
func trustedClientHeaderIP(r *http.Request, remote string) string {
	if trustedClientIPHeader == "" {
		return ""
	}
	peer := net.ParseIP(remote)
	if peer == nil || !isTrustedProxyIP(peer) {
		return ""
	}
	if ip := net.ParseIP(strings.TrimSpace(r.Header.Get(trustedClientIPHeader))); ip != nil {
		return ip.String()
	}
	return ""
}

// clientIP returns the caller's source IP for rate-limiting.
//
// Behind a trusted proxy, RemoteAddr is the proxy's own loopback address,
// which would collapse every client into one shared rate-limit bucket and
// defeat per-IP login throttling - so the address has to come from
// X-Forwarded-For instead. net.SplitHostPort correctly strips the port from
// both IPv4 (host:port) and IPv6 ([::1]:port) RemoteAddr forms.
//
// Stage 43.3: the header is walked RIGHT-to-LEFT, returning the first entry
// that is not itself a trusted proxy, rather than taking the left-most entry.
// The distinction is security-relevant, because only the right-hand end of
// that header is written by infrastructure you control: each proxy appends the
// address it actually saw, so anything further left was supplied by the
// previous hop and, at the far left, by the client itself. Taking the left-most
// entry means a client can send `X-Forwarded-For: 1.2.3.4`, land in a bucket of
// its own choosing, and rotate it per request to bypass the 5/min/IP auth limit
// entirely - the exact bypass deploy/Caddyfile's `trusted_proxies` setting
// exists to prevent, but relying on the proxy alone leaves the app correct only
// for as long as that one config line stays right.
//
// This is also what go-live-decisions.md §5 pre-specified as the code-side
// prerequisite for putting Cloudflare in front: with right-to-left parsing in
// place, activation is adding Cloudflare's edge CIDRs to TRUSTED_PROXY_CIDRS,
// not a change to this function.
func clientIP(r *http.Request) string {
	remote := r.RemoteAddr
	if host, _, err := net.SplitHostPort(remote); err == nil {
		remote = host
	}
	if !trustProxy {
		return remote
	}
	if ip := trustedClientHeaderIP(r, remote); ip != "" {
		return ip
	}
	xff := r.Header.Get("X-Forwarded-For")
	if xff == "" {
		return remote
	}
	hops := strings.Split(xff, ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(strings.TrimSpace(hops[i]))
		if ip == nil {
			// A malformed entry is attacker-supplied padding as often as it is
			// a broken proxy; skipping it keeps the walk going toward the
			// trustworthy end rather than bailing out to a shared bucket.
			continue
		}
		if isTrustedProxyIP(ip) {
			continue
		}
		return ip.String()
	}
	// Every hop was a trusted proxy (or unparseable): the request genuinely
	// originated inside the trusted network, so the socket address is the best
	// answer available.
	return remote
}

// sessionFingerprint (Stage 30.5.9) is a short, stable, non-reversible tag for
// whoever is making this request, used only to give each session its own
// rate-limit bucket instead of sharing one per IP.
//
// It hashes the bearer token rather than using the resolved user id because
// the rate limiter runs before authentication - on purpose, so a flood of
// unauthenticated or invalid-token requests is limited too. A request with no
// token returns "", which keeps the original IP-only bucket. The value never
// leaves the process (it is a map key, never logged or returned), and the
// truncated SHA-256 means a leaked limiter key can't reconstruct a token.
//
// 47.11.1: only a token this server signed, and that has not expired, gets
// its own bucket. Anything else in the header used to as well, so rotating
// junk tokens from one address got a fresh budget per request (200,000
// requests, zero refusals, measured) and a new limiter key each time. Junk
// now shares the address's own bucket. ParseToken is a signature and expiry
// check against the in-memory keyring - no database read.
func sessionFingerprint(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	token, isBearer := strings.CutPrefix(auth, "Bearer ")
	if !isBearer || token == "" {
		return ""
	}
	if _, err := engines.ParseToken(token); err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(auth))
	return base64.RawURLEncoding.EncodeToString(sum[:8])
}

func apiMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		correlationID := generateUUID()
		w.Header().Set("X-Correlation-ID", correlationID)
		w.Header().Set("Content-Type", "application/json")
		// 49.4.5: no API answer is kept by a browser or proxy cache unless its
		// handler says so (a handler's own Cache-Control replaces this one).
		w.Header().Set("Cache-Control", "no-store")
		// Published to the request early (rather than only at the end of this
		// function, with the other Resolved-* fields) so writeAPIError/
		// writeAPIErrorGeneric can read it from any rejection point below,
		// including ones that fire before tenant/auth resolution.
		r.Header.Set("Resolved-Correlation-ID", correlationID)
		// BLD-052: also carried on the request context, so the durable async
		// work this request queues (async_jobs, integration_event_outbox) is
		// stamped with the same id without every enqueue call site having to
		// accept and forward a header value. See engines/correlation.go.
		r = r.WithContext(engines.WithCorrelationID(r.Context(), correlationID))
		// Stage 49.11.2: the client address (the trusted-proxy rule's answer)
		// and a short device summary, for every security event this request
		// writes - set here so a refusal before sign-in records them too.
		r = r.WithContext(engines.WithRequestSource(r.Context(), clientIP(r), r.UserAgent()))
		// 195.1: Guide's key is checked and taken off the request here, before
		// anything below can log or echo it (security_automation_key.go).
		r = takeAutomationKey(r)

		// 1. CORS Headers (explicit allowlist - never reflect an arbitrary Origin)
		origin := r.Header.Get("Origin")
		// 49.4.2: the answer depends on Origin, so no cache may share it.
		w.Header().Add("Vary", "Origin")
		if originAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			// 195.1: X-ERP-Automated too, so an automated browser on a
			// separately-hosted front end gets the wrong-password answer, not a CORS error.
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Tenant-ID, X-ERP-Automated")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			// BLD-034: X-Total-Count (the generic doc-list endpoint's real
			// result count) isn't one of the CORS-safelisted response headers
			// a cross-origin fetch() can read by default - without this, a
			// separately-hosted frontend origin would see the header on the
			// wire but response.headers.get() would always return null.
			w.Header().Set("Access-Control-Expose-Headers", "X-Total-Count, X-Total-Count-Estimated")
		}

		if r.Method == "OPTIONS" {
			if originAllowed(origin) {
				w.Header().Add("Vary", "Access-Control-Request-Method")
				w.Header().Add("Vary", "Access-Control-Request-Headers")
				w.Header().Set("Access-Control-Max-Age", "600")
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		// 49.4.2: a write from an origin that is neither allowlisted nor this
		// server (CSRF_ORIGIN_CHECK: report by default, enforce, off).
		if crossOriginWriteRefused(r) {
			writeAPIErrorGeneric(w, r, http.StatusForbidden, "This request came from an address that is not allowed to change data here.")
			return
		}

		// 2. Payload size limit: now part of the shared request envelope
		// (Stage 49.4.4), applied below once panic recovery is in place.

		// 3. Rate Limiter - per-API-type budgets (Stage 13.14, SEC-V2 5).
		// Keyed by ip+category rather than ip alone, so heavy traffic on one
		// API type (e.g. search) can't exhaust the budget for an unrelated
		// one (e.g. login) - they're independent buckets, not a shared pool.
		ip := clientIP(r)
		category, limit := rateLimitCategory(r.URL.Path, r.Method)
		// Stage 30.5.9: the bucket is also keyed by the caller's own session,
		// not by IP alone. Every user of a site that reaches the internet
		// through one address - an office, a store's router, anything behind
		// NAT - used to draw down a single shared budget, so one person
		// browsing the report catalog could rate-limit their colleagues. The
		// key is a fingerprint of the bearer token rather than the resolved
		// user id because this runs before authentication (deliberately: an
		// unauthenticated flood must be limited too). An unauthenticated
		// request has no fingerprint and falls back to the IP-only bucket,
		// exactly as before.
		limiterKey := ip + ":" + category
		if fp := sessionFingerprint(r); fp != "" {
			limiterKey += ":" + fp
			switch category {
			case "default":
				limit = signedInDefaultLimit
			case "search":
				limit = signedInSearchLimit
			}
		}
		// 195.1: Guide's key lifts every per-minute budget except sign-in's.
		if category != "login" && hasAutomationKey(r) {
			limit = automationKeyLimit
		}
		if !globalLimiter.Allow(limiterKey, limit, time.Minute) {
			if wait := globalLimiter.RetryAfter(limiterKey, time.Minute); wait > 0 {
				w.Header().Set("Retry-After", fmt.Sprint(int(wait.Seconds())+1))
			}
			// SEC-0280 "Rate limit exceeded" - exact scenario + status (429) match.
			// The detail says how long the wait is; the bare catalog message
			// left a user with no idea whether to retry in a second or an hour.
			writeAPIErrorDetail(w, r, "SEC-0280", "", fmt.Sprintf("This is the %s limit of %d requests per minute. Please wait up to a minute and try again.", category, limit))
			return
		}

		// Panic Recovery. Logging stays a direct engines.LogSystemError call
		// (not the writeAPIError/logForEntry path) so severity is literally
		// "PANIC" - LogSystemError special-cases that exact string to fire an
		// immediate ops alert (engines/logs.go), which the catalog's
		// "Critical" severity for GLOBAL-0302 must not silently swallow.
		defer func() {
			if err := recover(); err != nil {
				stackTrace := string(debug.Stack())
				errMsg := fmt.Sprintf("%v", err)
				tenantID := r.Header.Get("Resolved-Tenant-ID")
				if tenantID == "" {
					tenantID = "default"
				}
				engines.LogSystemError(tenantID, correlationID, "PANIC", r.URL.Path, errMsg, stackTrace)

				entry := errorCatalog["GLOBAL-0302"]
				writeResponse(w, entry.HTTPStatus, apiErrorBody{
					Error:         entry.UserMessage,
					Code:          entry.Code,
					CorrelationID: correlationID,
					Retryable:     entry.Retryable,
				})
			}
		}()

		// 3.5 Shared request envelope (Stage 49.4.4): method, content type,
		// body/header/JSON bounds, duplicate keys, and the request deadline
		// every handler inherits through r.Context().
		r, cancelDeadline, ok := enforceRequestEnvelope(w, r)
		if !ok {
			return
		}
		defer cancelDeadline()

		// 4. Token & Tenant Resolution
		//
		// Stage 44: the Host header is consulted first. <slug>.<base-domain>
		// is a tenant's own hostname, and it is a stronger pre-auth signal
		// than X-Tenant-ID or ?tenant_id=, both of which are simply whatever
		// the caller typed - a hostname had to survive DNS and a certificate
		// to get here. It stays a pre-auth signal only: the bearer token below
		// still overrides it, so this never widens what a session can reach.
		hostTenantID, hostTenantOK := tenantForHost(r.Host)

		tenantID := hostTenantID
		if tenantID == "" {
			tenantID = r.Header.Get("X-Tenant-ID")
		}
		if tenantID == "" {
			tenantID = r.URL.Query().Get("tenant_id")
		}
		if tenantID == "" {
			tenantID = "default"
		}

		userID := ""
		username := ""
		role := ""
		locationCode := ""
		storeView := "" // Stage 106.6: "store" = lists follow the working store
		purpose := ""
		scopeDoctype := ""
		storeDevice := ""

		// BLD-029: the per-tenant slot (24.30) is taken as soon as the tenant
		// is known - for a session, right after its token names it - so a
		// flood from one client is turned away before its requests spend
		// shared pool connections on the sandbox, live-state and entitlement
		// lookups below. Measured with the slot taken last: a 100-request
		// burst from one client took the pool to 50 of 50 and kept another
		// client waiting up to a second for a connection.
		heavy := isHeavyRead(r)
		admitted := false
		admit := func() bool {
			if !tenantConcurrency.acquireLaneWait(r.Context().Done(), tenantID, heavy, isPriorityRequest(r), isTillOrStockWrite(r), lightAdmissionWait) {
				msg := "Too many concurrent requests in flight for this tenant - please retry shortly"
				if heavy {
					msg = "Reports and exports are busy for this business right now - this one did not run. Try again in a few seconds."
				}
				refuseBusy(w, r, tenantID, msg)
				return false
			}
			admitted = true
			return true
		}

		// Inspect Authorization Header
		authHeader := r.Header.Get("Authorization")
		if strings.HasPrefix(authHeader, "Bearer ") {
			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
			claims, err := engines.ParseToken(tokenStr)
			if err == nil {
				userID = claims["id"]
				username = claims["user"]
				role = claims["role"]
				tenantID = claims["tenant"]
				locationCode = claims["loc"]
				purpose = claims["purpose"]
				// Stage 49.2.8: a purpose token is good only for its own step.
				// The MFA enrollment / challenge tokens a password alone earns
				// used to pass as a full session with the user's live role -
				// the second factor could be skipped entirely. Extension tokens
				// keep their own doctype scope (handleGenericDoc).
				if purpose != "" && purpose != "extension" && !purposeTokenRoutes[purpose][r.URL.Path] {
					writeAPIError(w, r, "GLOBAL-0009", "")
					return
				}
				scopeDoctype = claims["scope_doctype"]
				// Stage 102.1.4: a PIN sign-in on a registered store phone
				// names that phone; removing the phone ends the session now.
				storeDevice = claims["dev"]
				if storeDevice != "" && !engines.StoreAppDeviceActive(claims["tenant"], storeDevice) {
					writeAPIError(w, r, "GLOBAL-0009", "")
					return
				}

				// Stage 44: a token is authoritative for its own tenant, so
				// the hostname must agree with it or the request is refused.
				// Letting the token silently win would serve tenant A's data
				// under tenant B's branding and URL - not a data breach (the
				// claim still scopes every query) but exactly the kind of
				// cross-tenant confusion a per-tenant hostname exists to
				// prevent. Same generic 401 as any other dead session: the
				// caller learns their session is not valid here, not why.
				if hostTenantOK && hostTenantID != tenantID {
					// Stage 49.11.1: a tenant-routing refusal is recorded on the
					// client whose address was used, naming whose session it was.
					engines.LogAuditEventCtx(r.Context(), hostTenantID, username, "TENANT_ROUTING", "REFUSED", fmt.Sprintf("A session of client %q was used on this client's address", tenantID))
					writeAPIError(w, r, "GLOBAL-0009", "")
					return
				}
				// The token's tenant is final here (BLD-029).
				if !admit() {
					return
				}
				defer tenantConcurrency.release(tenantID, heavy)

				// Sandbox expiry re-check (Stage 38.7), same reasoning as the
				// live user-state re-check just below: a token minted before
				// expiry must not keep working past it just because the token
				// itself has not yet expired. Checked first so an expired
				// sandbox fails the same way regardless of which user is asking.
				if tenantID != "" && purpose != "extension" {
					if expired, _ := engines.IsSandboxExpired(tenantID); expired {
						writeAPIError(w, r, "GLOBAL-0009", "")
						return
					}
				}
				// Stage 49.3.3: an extension token carries no user, so the
				// live-state check below (which refuses a suspended or purged
				// client) never runs for it - and a purged client's id would
				// otherwise resolve to the default schema (db.GetTenantSchema's
				// fallback). Its client must be registered and serving.
				if purpose == "extension" {
					if operational, err := engines.TenantIsOperational(tenantID); err != nil || !operational {
						writeAPIError(w, r, "GLOBAL-0009", "")
						return
					}
				}

				// Live user-state re-check (Stage 29.8). A token's claims are
				// frozen at issue time, so without this a deactivated user
				// kept full access until their token expired (up to
				// JWT_EXPIRY_HOURS, 24h by default) and a demoted user kept
				// asserting their old role for just as long. Re-read the
				// authoritative row and let it win over the claim.
				//
				// Extension tokens (Stage 14.17-14.20) carry no user at all -
				// they're issued to a 3rd-party hook, not a person - so there
				// is no row to check and they're skipped. MFA
				// enrollment/challenge tokens ARE checked: they carry a real
				// user id, and an account deactivated mid-enrollment should
				// not be able to finish the flow.
				if userID != "" && purpose != "extension" {
					live, errLive := engines.ResolveLiveUserState(tenantID, userID)
					if errLive != nil {
						if engines.IsUserNotActiveError(errLive) {
							// Same generic 401 as an expired token - a caller
							// learns their session is dead, not why.
							writeAPIError(w, r, "GLOBAL-0009", "")
							return
						}
						// A database failure must not be mistaken for a
						// deactivation: logging every user out because a
						// replica hiccuped would turn a blip into an outage.
						// Fail retryable instead.
						writeAPIErrorGeneric(w, r, http.StatusServiceUnavailable, "Unable to verify session state - please retry shortly")
						return
					}
					// The DB is authoritative for both, so a role change or a
					// location reassignment takes effect on the live session
					// rather than at next login.
					role = live.Role
					// Stage 90.A: the token's store is the working store the
					// user switched to - kept only while they may still work
					// there, otherwise their home store.
					locationCode = live.WorkingStore(locationCode)
					if live.ListsFollowWorkingStore() {
						storeView = engines.StoreViewStore
					}

					// 49.2.2/49.2.4: a full session token (purpose == "",
					// i.e. never an MFA enrollment/challenge or extension
					// token - those don't carry "cv" at all) is void the
					// moment its credential_version claim stops matching the
					// row's current value. This is what makes a password
					// change/reset (handlers_profile.go,
					// engines/password_reset.go) revoke every OTHER session
					// it did not itself just issue, on the same ~30s SLO the
					// role/status re-check above already uses - no token
					// denylist, no logout endpoint. A token minted before
					// this claim existed carries no "cv" at all and is
					// rejected the same way, which is the intended one-time
					// effect of shipping this control: every session active
					// at deploy time is asked to sign in again.
					if purpose == "" {
						tokenCV, cvErr := strconv.Atoi(claims["cv"])
						if cvErr != nil || tokenCV != live.CredentialVersion {
							writeAPIError(w, r, "GLOBAL-0009", "")
							return
						}
						// 49.11.7: an administrator ended this one session.
						if engines.HasFullAccess(live.Role) && engines.PrivilegedSessionEnded(tenantID, claims["jti"]) {
							writeAPIError(w, r, "GLOBAL-0009", "")
							return
						}
						// 162.15: signed out on the server, or idle past the
						// client's server idle limit.
						if engines.UserSessionRefused(r.Context(), tenantID, userID, claims["jti"], engines.TokenExpiry(claims)) {
							writeAPIError(w, r, "GLOBAL-0009", "")
							return
						}
						// Stage 57.17: an administrator chose this password (a
						// new account, or an admin-issued reset), so until the
						// user sets their own, the only thing the session may do
						// is set it. Enforced here rather than only in the
						// browser, so the temporary password cannot be used to
						// work through the API either. The header is the stable
						// marker the shell keys its forced-change screen on.
						if live.MustChangePassword && !passwordChangeAllowedPaths[r.URL.Path] {
							w.Header().Set("X-Password-Change-Required", "1")
							writeAPIErrorGeneric(w, r, http.StatusForbidden, "Set a new password to continue - the one you signed in with was issued by an administrator.")
							return
						}
					}
				}
			} else {
				// GLOBAL-0009 "Session expired" - closest catalog match for a
				// rejected/expired bearer token (401).
				writeAPIError(w, r, "GLOBAL-0009", "")
				return
			}
		} else if !publicRoutes[r.URL.Path] {
			// No token and this isn't one of the explicit public routes: reject.
			writeAPIError(w, r, "GLOBAL-0009", "")
			return
		} else if !hostTenantOK && tenantID != "default" {
			// 49.3.2a: without a session the client id is whatever the caller
			// put in X-Tenant-ID or ?tenant_id= (a hostname was already checked
			// by tenantHostGate). An unregistered one - a mistyped client code
			// at sign-in - is refused rather than served as the default client.
			if _, err := engines.TenantIsOperational(tenantID); errors.Is(err, engines.ErrTenantNotRegistered) {
				writeAPIError(w, r, "SAAS-0188", "No client is registered with that client code - check it and try again.")
				return
			}
		}

		// Attach Resolved Context fields (Resolved-Correlation-ID was already
		// set at the top of this function, before rate-limit/auth could reject).
		r.Header.Set("Resolved-Tenant-ID", tenantID)
		// 49.8.7a: a connector, courier or hook this request calls out to
		// obeys this client's own Outside calls switch (engines/outside_calls.go).
		r = r.WithContext(engines.WithOutsideCallsTenant(r.Context(), tenantID))
		// 49.8.6: every job this request queues is stamped with its user.
		r = r.WithContext(engines.WithJobActor(r.Context(), userID))
		// 49.3.8a: and every row a CSV import files is held to its store.
		r = r.WithContext(engines.WithSessionStore(r.Context(), locationCode))
		r.Header.Set("Resolved-User-ID", userID)
		r.Header.Set("Resolved-Username", username)
		// Stage 40.3: canonicalise the role once, here, so a token minted
		// before the HR/Admin -> Super Admin rename (or a tenant schema
		// restored from an older snapshot) presents the current name to every
		// handler and to the profile chip. Authorisation never depends on this
		// normalisation - engines.IsSuperAdmin accepts both names either way -
		// so a stale session keeps working; this only stops the UI showing two
		// spellings for one role.
		r.Header.Set("Resolved-Role", engines.CanonicalRole(role))
		r.Header.Set("Resolved-Location", locationCode)
		r.Header.Set("Resolved-Store-View", storeView)
		// Resolved-Purpose is only non-empty for narrowly-scoped MFA
		// enrollment/challenge tokens (see engines.SignPurposeToken) - a full
		// session token has no "purpose" claim, so this stays "".
		r.Header.Set("Resolved-Purpose", purpose)
		// Resolved-Scope-Doctype is only non-empty for an extension token
		// (Stage 14.17-14.20, engines.SignExtensionToken) - enforced
		// explicitly in handleGenericDoc, not a general-purpose claim.
		r.Header.Set("Resolved-Scope-Doctype", scopeDoctype)
		// Stage 102.1.4: the registered phone a PIN session runs on, else "".
		r.Header.Set("Resolved-Store-Device", storeDevice)

		// Stage 47.1.1: route-capability enforcement (route_capabilities.go),
		// once every Resolved-* header above is set. Skipped only for
		// extension tokens (purpose == "extension") - those carry no user/role
		// at all (see the "Extension tokens... carry no user" comment above),
		// and every route they can reach already checks Resolved-Scope-Doctype
		// explicitly (handleGenericDoc) - a role-capability check would have
		// nothing to compare against and must not silently deny a legitimate
		// extension call. matchedRoutePattern recovers the exact pattern
		// string routes.go registered for this request (see its own comment
		// for why it is a dedicated lookup mux, not http.DefaultServeMux).
		if purpose != "extension" {
			pattern := matchedRoutePattern(r)
			allowed, classification, _ := checkRouteCapability(pattern, role)
			// Stage 49.11.2: the capability this request needed and the policy
			// that decided it, on every security event it writes - a refusal
			// below included.
			r = r.WithContext(engines.WithRequestPolicy(r.Context(), classification.Capability, policyVersion()))
			if !allowed {
				// GLOBAL-0011 "Permission denied" - exact scenario match,
				// audited (AuditRequired: true in the catalog entry).
				writeAPIError(w, r, "GLOBAL-0011", "")
				return
			}
		}

		// Stage 49.2.3: MFA assurance tiers - one check for every action a tier
		// names (engines/mfa_tiers.go). Off by default; report-only logs.
		if purpose == "" && userID != "" {
			pattern := matchedRoutePattern(r)
			capability := ""
			if c, ok := routeCapabilities[pattern]; ok {
				capability = c.Capability
			}
			if tiers := engines.MFATiersForAction(pattern, capability, isBulkExport(r)); len(tiers) > 0 {
				d := engines.EvaluateMFATier(tenantID, userID, role, tiers)
				if d.Refuse || d.Report {
					engines.LogMFATierDecision(r.Context(), tenantID, username, d, r.Method+" "+r.URL.Path)
				}
				if d.Refuse {
					writeAPIErrorGeneric(w, r, http.StatusForbidden, "This action needs two-factor sign-in. Set up an authenticator in Profile, then sign in again.")
					return
				}
			}
		}

		// BLD-021: generic CRUD, metadata, reactivation and CSV routes all
		// carry a doctype path parameter. Resolve its entitlement once at
		// their common boundary, including scoped extension requests.
		if doctype := r.PathValue("doctype"); doctype != "" {
			moduleKey, err := engines.ModuleForDoctype(tenantID, doctype)
			if err != nil {
				writeEngineError(w, r, err, http.StatusInternalServerError)
				return
			}
			if err := engines.RequireModules(tenantID, moduleKey); err != nil {
				writeEngineError(w, r, err, http.StatusServiceUnavailable)
				return
			}
		}

		// 24.30: per-tenant concurrency quota. A session already holds its
		// slot (taken right after its token, BLD-029); a request without a
		// token takes it here, once tenantID is resolved from the host,
		// header or default. Rejects fast rather than letting an
		// already-overloaded tenant's next request queue for a shared pool
		// connection another tenant needs too.
		if !admitted {
			if !admit() {
				return
			}
			defer tenantConcurrency.release(tenantID, heavy)
		}

		// Stage 73.1.9: a GL row posted while serving this request names its
		// user and route (engines/posting_actor.go).
		command := r.Method + " " + r.URL.Path
		if pattern := matchedRoutePattern(r); pattern != "" {
			command = pattern
		}
		defer engines.BindPostingActor(engines.RequestPostingActor(userID, username, purpose, command))()

		// Stage 49.12.3: read-only mode - every change refused here, once
		// (security_read_only.go); X-Read-Only drives the app's banner.
		if tenantID != "" {
			readOnly := engines.GetSettingBool(tenantID, engines.SettingReadOnly)
			if userID != "" {
				w.Header().Set("X-Read-Only", map[bool]string{true: "1", false: "0"}[readOnly])
			}
			if readOnly && readOnlyRefuses(r, matchedRoutePattern(r)) {
				refuseReadOnly(w, r, tenantID, username, command)
				return
			}
		}

		// Stage 49.11.1 / 49.12.3: a bulk export is a security event, and the
		// client's emergency export freeze stops every one here, once.
		if isBulkExport(r) {
			if !strings.HasPrefix(r.URL.Path, "/api/v1/admin/audit-logs/") && engines.GetSettingBool(tenantID, engines.SettingFreezeExports) {
				engines.LogAuditEventCtx(r.Context(), tenantID, username, "DATA_EXPORT", "REFUSED_FROZEN", command)
				writeAPIErrorGeneric(w, r, http.StatusLocked, "Exports are paused for this business by an administrator. Ask your administrator.")
				return
			}
			rec := &exportStatusRecorder{ResponseWriter: w, status: http.StatusOK}
			defer func() {
				if rec.status < 400 {
					engines.LogAuditEventCtx(r.Context(), tenantID, username, "DATA_EXPORT", "SUCCESS", command)
				}
			}()
			w = rec
		}

		// 227.1: a module's own route that moves a document's status (cancel,
		// submit, approve) sends the same webhook event the document route does.
		// The document route publishes its own (handlers_doc_events.go).
		if r.Method == http.MethodPost && tenantID != "" && r.PathValue("doctype") == "" {
			if id := r.PathValue("id"); id != "" && engines.DocumentEventsWanted(tenantID) {
				if doctype, prior := engines.DocumentByID(tenantID, id); doctype != "" {
					defer publishStatusMove(tenantID, doctype, id, prior)
				}
			}
		}

		next.ServeHTTP(w, r)
	}
}

// publishStatusMove sends a document's event when a route moved its status.
func publishStatusMove(tenantID, doctype, id, prior string) {
	if after := engines.DocumentStatusOf(tenantID, doctype, id); after != "" && after != prior {
		engines.PublishDocumentEvent(tenantID, doctype, id, engines.EventForStatusChange(true, prior, after), after)
	}
}

// isBulkExport names the requests that take data out in bulk: exports, report
// downloads and CSV files. Status and cancel calls on an export are not one.
func isBulkExport(r *http.Request) bool {
	p := r.URL.Path
	if strings.HasSuffix(p, "/cancel") || p == "/api/v1/reports/exports" {
		return false
	}
	// 146.5.6: a feed run hands over or emails the same file as a template export.
	if strings.HasPrefix(p, "/api/v1/pim/feeds/") && strings.HasSuffix(p, "/run") {
		return true
	}
	return strings.Contains(p, "/export") || strings.HasSuffix(p, ".csv") || strings.Contains(p, "payroll-export")
}

// exportStatusRecorder keeps the status an export answered with, so only a
// delivered export is logged. Flush and Unwrap keep streaming exports working.
type exportStatusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (e *exportStatusRecorder) WriteHeader(code int) {
	if !e.wroteHeader {
		e.status, e.wroteHeader = code, true
	}
	e.ResponseWriter.WriteHeader(code)
}

func (e *exportStatusRecorder) Flush() {
	if f, ok := e.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (e *exportStatusRecorder) Unwrap() http.ResponseWriter { return e.ResponseWriter }
