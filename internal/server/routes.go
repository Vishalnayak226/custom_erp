package server

import (
	"context"
	_ "embed"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"wholeops_erp/db"
	"wholeops_erp/engines"
	"wholeops_erp/internal/webasset"
)

// Run is the server's real entrypoint (called from cmd/server/main.go) - DB
// init, background worker startup, every route registration, and
// http.ListenAndServe. The route table just wires a path to a handler
// defined in one of this package's other handlers_*.go files.

func Run() {
	// Initialize database connection
	db.InitDB(db.ConnStringFromEnv())

	// Stage 30.2.2: say so when the binary carries migrations this database
	// has never had applied. Deliberately a warning and not an automatic
	// apply - schema changes against a live database are an operator
	// decision, and two instances starting at once must not both try. Run
	// `erp-server -migrate` to close the gap.
	if pending, err := db.PendingMigrations(); err == nil && len(pending) > 0 {
		log.Printf("WARNING: %d database migration(s) have not been applied to this database (oldest: %s). Run `erp-server -migrate` to apply them.", len(pending), pending[0])
	}

	// 20.6: warn (or, in production, refuse to start) if the connected
	// database isn't UTF8-encoded - found via messy-data stress testing,
	// see db.EnforceUTF8Encoding's own comment for why this matters.
	if err := db.EnforceUTF8Encoding(); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}

	// 24.27: refuse to start in production if the seed admin credential
	// from db/migrations/migration.sql is still active - a fresh dev/test install is
	// unaffected (this only fires the hard-stop when ENV=production).
	if err := engines.EnforceNoDefaultAdminCredentialInProduction(); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}

	// Stage 49.1.3: the fail-fast production configuration validator - the
	// general form of the two checks above. Logs every security-baseline
	// finding at every ENV (so a developer sees the same list they will meet
	// in production), and refuses to start only when ENV=production and a
	// finding is blocking. See engines/security_baseline.go for the full
	// check list and why non-production only warns.
	if err := engines.EnforceProductionSecurityBaseline(); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}

	// Stage 47.0.5/47.11.6 Gate 0: log this instance's external-side-effect
	// posture and quarantine any stale webhook_delivery job left Pending
	// from before this boot, both before any worker below starts polling -
	// so a dev/test boot cannot silently deliver leftover queued work.
	engines.LogEnvironmentBanner()
	engines.QuarantineStaleExternalDispatchJobs()

	// 24.15: one cancellable context threaded into every background worker,
	// canceled from the SIGINT/SIGTERM handler at the bottom of this
	// function so a process stop tells them to finish their current tick
	// and exit instead of just being killed mid-flight.
	workerCtx, cancelWorkers := context.WithCancel(context.Background())

	// Start Outbox background poller (Scale and Omnichannel integration queue)
	engines.StartOutboxWorker(workerCtx, 5*time.Second)

	// Start PIM Publish Queue background poller (Stage 15.2 - stub connector,
	// see engines/pim_publish.go's file header for the real-connector caveat)
	engines.StartPublishQueueWorker(workerCtx, 10*time.Second)
	// Stage 35.6: order pull + ATS inventory sync for every Active Channel.
	// One worker owns both directions so a connector cannot race two cursors.
	engines.StartChannelSyncWorker(workerCtx, 5*time.Minute)

	// Start Magento Open Source order-change poller (Stage 16.4) - the
	// substitute for native webhooks Magento Open Source does not have.
	// Adobe Commerce Cloud channels use real webhooks instead and are
	// skipped by this poller (see engines/connector_magento.go).
	engines.StartMagentoPollWorker(workerCtx, 60*time.Second)

	// Start Patch/Bug-Intake background worker (Stage 14.13-14.16). Never
	// mutates tenant/business state - see engines/patchintake.go's file
	// header for why that's true by construction, not just by convention.
	engines.StartPatchIntakeWorker(workerCtx, 24*time.Hour)

	// Start Ops Alert Monitor (Stage 17.10) - polls every minute, alerts if
	// a tenant schema logs 20+ system_error_logs rows within a 5-minute
	// window (a single PANIC alerts immediately instead, from inside
	// engines.LogSystemError). No-ops until OPS_ALERT_WEBHOOK_URL is set -
	// see engines/alerting.go.
	engines.StartAlertMonitor(workerCtx, 1*time.Minute, 5*time.Minute, 20)
	// 205.20 / 205.21: API key expiry reminders (30, 7, 1 days) and the failure alert, every 15 minutes.
	engines.StartAPIKeyWatchWorker(workerCtx, 15*time.Minute)
	// BLD-052: alert when durable async work is building up beyond the
	// tenant's configured depth/age thresholds; delivery follows the same
	// webhook gate and bounded redaction rules.
	engines.StartQueueSaturationMonitor(workerCtx, 30*time.Second)
	// Stage 49.11.4: security detections over the audit log, every 5 minutes.
	engines.StartSecurityDetectionSweep(workerCtx, 5*time.Minute)
	// Stage 49.11.6: optional security-event export, one bounded batch per client a minute.
	engines.StartSecurityExportWorker(workerCtx, 1*time.Minute)
	// Stage 49.2.1 / 49.2.6: dormant accounts and unused API credentials,
	// hourly; both off until a client's admin picks a period.
	engines.StartIdentityLifecycleSweep(workerCtx, 1*time.Hour)

	// Start Backup Freshness Monitor (Stage 43.2) - hourly check that a
	// nightly backup actually exists and is under 36h old. 36 rather than 24
	// so a single late or slow run does not page anyone; two consecutive
	// missed nights always does, which is the signal hypercare-plan.md's
	// rollback trigger is written against. Disables itself where there is no
	// backup directory (every dev box), and no-ops in delivery until
	// OPS_ALERT_WEBHOOK_URL is set - see engines/alerting.go.
	engines.StartBackupFreshnessMonitor(workerCtx, 1*time.Hour, 36*time.Hour)
	// Stage 49.11.7: the public addresses' certificates, for the Control Panel and CERT_EXPIRING.
	engines.StartCertificateExpiryWatch(workerCtx, 6*time.Hour)
	engines.StartStorageWatch(workerCtx, time.Hour) // Stage 49.13.3b: DISK_LOW, WAL_LARGE

	// Start Stage 9.1 Integration Workers (Unicommerce, Pine Labs, CleverTap)
	engines.StartUnicommerceWorker(workerCtx, 30*time.Second)
	engines.StartPineLabsReconciliationWorker(workerCtx, 5*time.Minute)
	engines.StartCleverTapWorker(workerCtx, 30*time.Second)

	// Start Report Export Worker (Stage 20.37) - polls for Pending
	// ReportExportJob documents and runs them in the background.
	engines.StartReportExportWorker(workerCtx, 10*time.Second)
	// Start Report Export Retention Sweeper (BLD-046) - the
	// StartJobRunnerRetentionSweeper precedent, keeping ReportExportJob
	// documents (each carrying its own generated CSV) bounded instead of
	// accumulating forever for an export nobody downloads.
	engines.StartReportExportRetentionSweeper(workerCtx, 1*time.Hour)

	// Start Scheduled Report Worker (Stage 26.10.4) - a scan for Active
	// ScheduledReport documents whose next run date and time have come.
	// 424.6: every five minutes, so a schedule goes out close to its time.
	engines.StartScheduledReportWorker(workerCtx, 5*time.Minute)

	// Start Wave Auto-Creation Worker (Stage 42.4.1, open decision 5) -
	// hourly scan for Active WaveTemplates whose run_daily_at has arrived
	// today, reusing the same ticker/schema-fanout shape as the scheduled
	// report worker above rather than a second timer mechanism.
	engines.StartWaveAutoCreationWorker(workerCtx, 1*time.Hour)

	// Start Recurring Journal Worker (Stage 26.6.4) - daily-granularity scan
	// for Recurring Template JournalVouchers whose next_run_date has arrived.
	engines.StartRecurringJournalWorker(workerCtx, 1*time.Hour)

	// Start PIM Import Schedule Worker (Stage 36.3.1) - hourly scan for
	// Active Drop-Directory PIMImportSchedules whose next_run_date has
	// arrived, reusing the same ticker/schema-fanout shape as the scheduled
	// report and wave-auto-creation workers above.
	engines.StartPIMImportScheduleWorker(workerCtx, 1*time.Hour)

	// Start PIM Export Schedule Worker (Stage 36.4.2) - same ticker/
	// schema-fanout shape, delivering an export template's output via the
	// existing outbox instead of scanning a directory.
	engines.StartPIMExportScheduleWorker(workerCtx, 1*time.Hour)

	// Start Loyalty Expiry Worker (Stage 26.7.3) - daily-granularity sweep
	// of lapsed loyalty point lots.
	engines.StartLoyaltyExpiryWorker(workerCtx, 1*time.Hour)

	// 403.7: an expired gift card's balance to income, off until
	// pos.gift_card_breakage.
	engines.StartGiftCardBreakageWorker(workerCtx, 1*time.Hour)

	// Start Dunning Worker (Stage 37.4.4) - daily-granularity scan of
	// overdue SalesInvoices, dispatching Reminder/Escalation notifications
	// through the existing outbox.
	engines.StartDunningWorker(workerCtx, 1*time.Hour)
	// 324.4: locations switched on ask for what they are short, daily at the client's hour.
	engines.StartStockRequestAutoWorker(workerCtx, 1*time.Hour)
	// 323.13: the nightly inventory plan, after the client's hour (D13).
	engines.StartPlanningWorker(workerCtx, 1*time.Hour)
	// 340.4: send each ended month for closing (off until finance.month_close_auto).
	engines.StartMonthCloseWorker(workerCtx, 1*time.Hour)
	// 340.13: match, pair and post bank lines by themselves (off until finance.bank_autopost).
	engines.StartBankAutoPostWorker(workerCtx, 1*time.Hour)
	// 340.14: every gap in the books gets an owner and a due date (off until finance.exceptions_auto).
	engines.StartAccountingExceptionWorker(workerCtx, 1*time.Hour)
	// 140.12.12: card / UPI settlement rows find their bank credit.
	engines.StartAcquirerSettlementMatcher(workerCtx, 1*time.Hour)
	engines.StartBackorderReleaser(workerCtx, 15*time.Minute) // 73.4.2.2, orders.backorder_auto_release
	engines.StartHopAcceptanceTimer(workerCtx, time.Minute)   // 332.6, oms.hop.accept_minutes (0 = off)
	engines.StartStockAgeInspectionWorker(workerCtx, 6*time.Hour)

	// PO auto-cancel (procurement.po_auto_cancel_days, 2026-10-17) - hourly
	// check of Approved POs past the days after approval.
	engines.StartPOAutoCancelWorker(workerCtx, 1*time.Hour)
	engines.StartPieceHoldWorker(workerCtx, 1*time.Hour) // Stage 148.41

	// Start Amortization Worker (Stage 37.6.1/37.6.2) - monthly-granularity
	// recognition of deferred revenue and prepaid expense schedules.
	engines.StartAmortizationWorker(workerCtx, 1*time.Hour)
	engines.StartSaaSBillingWorker(workerCtx, 1*time.Hour) // 50.12: grace and cancellation sweep

	// Lease worker (170.5): monthly interest, payment and ROU depreciation (or
	// rent) per Active lease; idempotent per lease per period.
	engines.StartLeaseWorker(workerCtx, 1*time.Hour)

	// Start Recurring Billing Worker (Stage 37.6.3) - the
	// StartRecurringJournalWorker precedent, spawning a Draft SalesInvoice
	// per due RecurringSalesContract.
	engines.StartRecurringBillingWorker(workerCtx, 1*time.Hour)
	engines.StartProjectRevenueWorker(workerCtx, 6*time.Hour) // 170.33
	engines.StartServiceSLAWorker(workerCtx, 10*time.Minute)  // 170.34

	// Stage 75.2.6: the e-invoice (IRN) queue. A tenant with no enabled GSTIN
	// costs one EXISTS query per tick.
	engines.StartEInvoiceWorker(workerCtx, 1*time.Minute)

	// Start Maintenance Scheduling Worker (Stage 37.9.4) - the identical
	// pattern, spawning a Scheduled MaintenanceOrder per due
	// MaintenanceSchedule.
	engines.StartMaintenanceSchedulingWorker(workerCtx, 1*time.Hour)

	// Start Dashboard Digest Worker (Stage 37.11.3) - the
	// StartScheduledReportWorker precedent, running every tile in a saved
	// DashboardLayout and delivering one combined CSV through the outbox.
	engines.StartDashboardDigestWorker(workerCtx, 1*time.Hour)

	// Start Async Job Runner (Stage 38.6) - claims and executes Pending/
	// lease-expired async_jobs rows every 10 seconds, the same cadence as
	// the Report Export worker (another short-latency, user-visible queue).
	engines.StartJobRunnerWorker(workerCtx, 10*time.Second)
	// Start Job Runner Retention Sweeper (Stage 38.6) - the
	// StartPublicAPIRuntimeSweeper precedent, keeping async_jobs bounded.
	engines.StartJobRunnerRetentionSweeper(workerCtx, 1*time.Hour)
	// Stage 47.18.3: the same for the integration outbox / event log and the
	// extension hook call log.
	engines.StartIntegrationLogRetentionSweeper(workerCtx, 1*time.Hour)
	// Start Audit Evidence Scheduler (Stage 47.7.7) - enqueues the hourly
	// checkpoint and verification jobs onto the runner above. Hourly rather
	// than continuous: a checkpoint seals a window, and an hour is short
	// enough that an undetected deletion has a small blast radius while being
	// long enough that the checkpoint table stays small.
	engines.StartAuditEvidenceScheduler(workerCtx, 1*time.Hour)
	// Start Audit Archive Scheduler (Stage 47.7.6) - a daily pass enqueuing
	// RunAuditArchive per tenant. Daily rather than hourly: archiving acts on
	// day-granularity retention windows (minArchiveAfterDays=30 floor), so a
	// tighter cadence buys nothing. The scheduled job never overrides
	// maxRowsPerArchiveWindow - see that constant's comment.
	engines.StartAuditArchiveScheduler(workerCtx, 24*time.Hour)
	// Start Asset Depreciation Scheduler (Stage 55.16 Batch D) - hourly tick,
	// but the job's key carries the month, so each tenant's depreciation job
	// runs once a calendar month on the runner above.
	engines.StartAssetDepreciationScheduler(workerCtx, 1*time.Hour)

	// Start Campaign Worker (Stage 26.7.4) - daily-granularity scan for
	// Active campaigns whose birthday/lapsed-customer trigger newly
	// matches a customer.
	engines.StartCampaignWorker(workerCtx, 1*time.Hour)
	// Stage 101: the CRM worker - events into journeys, due campaign runs,
	// the send gate, unknown-outcome sweeps, alerts and the daily jobs.
	engines.StartCRMWorker(workerCtx, 20*time.Second)

	// Start Competitor Undercut Worker (Stage 34.3) - hourly scan for SKUs
	// where a newly-recorded CompetitorPrice observation sits more than
	// market.undercut_threshold_pct below our last transacted price. Reads
	// only; alerts through the existing DispatchNotification path. No-ops for
	// any tenant that leaves the threshold at its 0 default.
	engines.StartCompetitorUndercutWorker(workerCtx, 1*time.Hour)

	// Start Reservation Sweeper (Stage 35.3.7) - releases expired cart holds
	// and reservations left behind by lines that are no longer reserved. It
	// never expires a live order's reservation on time alone; see the file
	// header in engines/reservation_sweeper.go for why that distinction is the
	// whole safety argument. Skips any tenant whose database has not had the
	// Stage 35.3.7 migration applied yet.
	engines.StartReservationSweeper(workerCtx, 5*time.Minute)

	// Start Public API Runtime Sweeper (Stage 38.3/38.5/38.9) - hourly deletion
	// of expired idempotency keys and traffic-log rows past their retention.
	// Skips any tenant whose database has not had the Stage 38.3 migration
	// applied yet, so it is safe to ship ahead of the migration.
	engines.StartPublicAPIRuntimeSweeper(workerCtx, 1*time.Hour)

	// Stage 102.1.3: store app push alerts - new approvals and low stock,
	// looked for every minute, sent through the job runner.
	engines.StartWebPushAlertWorker(workerCtx, 1*time.Minute)

	// Stage 130.10 (78.3 a, e, g): vendor reminders, requisition expiry,
	// transfers in transit too long.
	engines.StartDayLimitsWorker(workerCtx, 1*time.Hour)

	// Stage 130.9 (72.D b): items whose scheduled tax change has come due
	// take the new GST rate / HSN as their own.
	engines.StartItemTaxChangeWorker(workerCtx, 1*time.Hour)
	// Stage 168.10: effective-dated item changes due today are applied.
	engines.StartScheduledItemChangeWorker(workerCtx, 10*time.Minute)

	// Stage 47.9.3: slow-statement fingerprints for the platform Control
	// Panel - pg_stat_activity looked at every 15 s, kept in memory, no
	// parameter values. ERP_SLOW_QUERY_MS sets the threshold (0 = off).
	engines.StartSlowQuerySampler(workerCtx, 15*time.Second)

	// Stage 130.8: gift card numbers still stored as typed are sealed (hash
	// + encrypted copy) before the first request is served.
	engines.EncryptStoredValueCardsOnBoot()

	registerRoutes()
	runHTTPServer(cancelWorkers)
}

// registerRoutes is the production registration path, also exercised without
// launching workers by the module-manifest and entitlement integration tests.
func registerRoutes() {
	registerAIAccessRoutes()
	http.HandleFunc("GET /api/v1/admin/ai-access/clients", apiMiddleware(moduleGate("ai_access", handleListAIAccessClients)))
	http.HandleFunc("POST /api/v1/admin/ai-access/clients", apiMiddleware(moduleGate("ai_access", handleIssueAIAccessClient)))
	http.HandleFunc("GET /api/v1/orders/assistant-drafts", apiMiddleware(moduleGate("ai_access", handleListAssistantDrafts)))
	http.HandleFunc("POST /api/v1/orders/{id}/submit-assistant-draft", apiMiddleware(moduleGate("ai_access", handleSubmitAssistantDraft)))
	// Stage 47.8: CSP reports are public browser beacons, size-capped by their
	// handler and reduced to safe directive summaries before logging.
	http.HandleFunc("POST /api/v1/security/csp-report", apiMiddleware(handleCSPReport))

	// Authentication API
	http.HandleFunc("POST /api/v1/login", apiMiddleware(handleLogin))

	// Version (Stage 14.6) - public, same tier as /login, so a client/ops
	// tool can check what build is running without authenticating first.
	http.HandleFunc("GET /api/v1/version", apiMiddleware(handleVersion))
	// Stage 134.10: a client's own brand - public for its sign-in page.
	http.HandleFunc("GET /api/v1/branding", apiMiddleware(handleBranding))
	http.HandleFunc("GET /api/v1/branding/logo", apiMiddleware(handleBrandingLogo))
	http.HandleFunc("POST /api/v1/admin/branding/logo", apiMiddleware(handleBrandingLogoAdmin))
	http.HandleFunc("DELETE /api/v1/admin/branding/logo", apiMiddleware(handleBrandingLogoAdmin))
	// Health check (24.14) - for a load balancer/process supervisor to poll;
	// same public tier as /version, no bearer token required.
	http.HandleFunc("GET /api/v1/health", apiMiddleware(handleHealth))
	// BLD-052: readiness is a separate verdict from liveness - see
	// handlers_readiness.go for why one endpoint cannot answer both.
	http.HandleFunc("GET /api/v1/ready", apiMiddleware(handleReadiness))
	// Stage 44: the gate behind Caddy's on_demand_tls "ask" directive - Caddy
	// calls this before requesting a certificate for a hostname it has not
	// seen, and issues only on a 2xx.
	//
	// Registered without apiMiddleware on purpose: Caddy calls it over
	// 127.0.0.1 mid-TLS-handshake with no bearer token to present, and
	// putting it in a rate-limit bucket would mean a burst of handshakes
	// could block certificate issuance for a legitimate tenant. It is not
	// under /api/v1 so deploy/Caddyfile can block /internal/* wholesale on
	// the public listener without pattern-matching a single API path.
	http.HandleFunc("GET /internal/tls-ask", handleTLSAsk)
	// Stage 146.5.9: a product image at its signed public address, for marketplace
	// feeds. No apiMiddleware (the fetcher has no login); the signature is the
	// credential and the handler checks it. See handlers_public_media.go.
	http.HandleFunc("GET /media/{tenant}/{id}/{sig}", handlePublicMedia)
	http.HandleFunc("POST /api/v1/auth/mfa/enroll", apiMiddleware(handleMFAEnroll))
	http.HandleFunc("POST /api/v1/auth/mfa/activate", apiMiddleware(handleMFAActivate))
	http.HandleFunc("POST /api/v1/auth/mfa/verify", apiMiddleware(handleMFAVerify))
	// Password reset (24.28) - both public (a locked-out user has no bearer
	// token to present), rate-limited in the same tight "login" bucket as
	// /login itself (see rateLimitCategory).
	http.HandleFunc("POST /api/v1/auth/forgot-password", apiMiddleware(handleForgotPassword))
	http.HandleFunc("POST /api/v1/auth/reset-password", apiMiddleware(handleResetPassword))
	http.HandleFunc("POST /api/v1/auth/operator-handoff", apiMiddleware(handleOperatorHandoff)) // Stage 125.2
	http.HandleFunc("POST /api/v1/auth/logout", apiMiddleware(handleLogout))                    // 162.15

	// Self-service User Profile (Stage 21)
	http.HandleFunc("GET /api/v1/me", apiMiddleware(handleGetProfile))
	http.HandleFunc("PUT /api/v1/me", apiMiddleware(handleUpdateProfile))
	http.HandleFunc("POST /api/v1/me/change-password", apiMiddleware(handleChangePassword))
	http.HandleFunc("GET /api/v1/me/permissions", apiMiddleware(handleMyPermissions))
	// Self-service module entitlements (Stage 27) - any authenticated user
	// can read which products/modules are enabled for their OWN tenant, the
	// same way handleMyPermissions already does for role permissions. The
	// existing GET /api/v1/admin/tenant/module-entitlements stays HR/Admin-
	// only and untouched; this is the read a regular Cashier/Store-Manager
	// session needs so the frontend can filter its own nav by entitlement.
	http.HandleFunc("GET /api/v1/me/modules", apiMiddleware(handleMyModules))

	// Setup guidance + localization (Stage 41). Both are self-service reads
	// on the same tier as /me/permissions and /me/modules: every screen needs
	// them to render correctly for the signed-in user, so restricting them to
	// an admin would just mean a Cashier's screens render wrong.
	http.HandleFunc("GET /api/v1/setup/status", apiMiddleware(handleSetupStatus))
	// Stage 55.3: the setup path in dependency order.
	http.HandleFunc("GET /api/v1/setup/path", apiMiddleware(handleSetupPath))
	http.HandleFunc("GET /api/v1/setup/path/{step}/history", apiMiddleware(handleSetupStepHistory)) // Stage 47.12.4
	http.HandleFunc("POST /api/v1/setup/path/{step}/note", apiMiddleware(handleSetupStepNote))
	// Stage 47.12 / 49.17.3: go-live scope, structure graph and the three packs. Admin only.
	http.HandleFunc("GET /api/v1/golive/scope", apiMiddleware(goLiveGate(handleGoLiveScopeGet)))
	http.HandleFunc("POST /api/v1/golive/scope", apiMiddleware(goLiveGate(handleGoLiveScopeSave)))
	http.HandleFunc("GET /api/v1/golive/graph", apiMiddleware(goLiveGate(handleGoLiveGraph)))
	http.HandleFunc("POST /api/v1/golive/graph/scope", apiMiddleware(goLiveGate(handleGoLiveGraphScope)))
	http.HandleFunc("GET /api/v1/golive/packs/{pack}", apiMiddleware(goLiveGate(handleGoLivePack)))
	http.HandleFunc("POST /api/v1/golive/packs/{pack}/evidence", apiMiddleware(goLiveGate(handleGoLiveEvidence)))
	http.HandleFunc("POST /api/v1/golive/packs/{pack}/waive", apiMiddleware(goLiveGate(handleGoLiveWaive)))
	http.HandleFunc("POST /api/v1/golive/packs/{pack}/waive/end", apiMiddleware(goLiveGate(handleGoLiveWaiveEnd)))
	http.HandleFunc("POST /api/v1/golive/packs/{pack}/signoff", apiMiddleware(goLiveGate(handleGoLiveSignOff)))
	http.HandleFunc("GET /api/v1/localization", apiMiddleware(handleGetLocalization))

	// MFA recovery and device migration (Stage 32.5). Unlike the three
	// /auth/mfa/* endpoints above - which run on short-lived purpose tokens
	// mid-login - these take a normal session token, because they are things a
	// signed-in user does about their own account. Between them they close the
	// lockout hole: recovery codes to get in without the authenticator, and a
	// re-enroll pair to move the authenticator to a new phone (which the
	// login-time /auth/mfa/enroll cannot do, being reachable only by accounts
	// that are not yet enrolled).
	http.HandleFunc("GET /api/v1/me/mfa/recovery-codes", apiMiddleware(handleMFARecoveryStatus))
	http.HandleFunc("POST /api/v1/me/mfa/recovery-codes/regenerate", apiMiddleware(handleMFARegenerateRecoveryCodes))
	http.HandleFunc("POST /api/v1/me/mfa/reenroll", apiMiddleware(handleMFAReenrollStart))
	http.HandleFunc("POST /api/v1/me/mfa/reenroll/confirm", apiMiddleware(handleMFAReenrollConfirm))
	http.HandleFunc("POST /api/v1/me/mfa/reenroll/cancel", apiMiddleware(handleMFAReenrollCancel))
	http.HandleFunc("POST /api/v1/me/mfa/devices/forget", apiMiddleware(handleForgetMyMFADevices)) // Stage 125.8
	http.HandleFunc("GET /api/v1/me/passkeys", apiMiddleware(handleListMyPasskeys))                // 49.2.3
	http.HandleFunc("POST /api/v1/me/passkeys/options", apiMiddleware(handlePasskeyRegisterOptions))
	http.HandleFunc("POST /api/v1/me/passkeys", apiMiddleware(handlePasskeyRegisterFinish))
	http.HandleFunc("DELETE /api/v1/me/passkeys/{id}", apiMiddleware(handleDeleteMyPasskey))
	http.HandleFunc("POST /api/v1/auth/passkey/options", apiMiddleware(handlePasskeyAssertOptions))
	http.HandleFunc("POST /api/v1/auth/passkey/verify", apiMiddleware(handlePasskeyAssertVerify))

	// Admin user/role management (Stage 21 QA fix) - the Users/Roles sidebar
	// items had never had a backend at all. HR/Admin-only, enforced in each handler.
	http.HandleFunc("GET /api/v1/admin/users", apiMiddleware(handleListUsers))
	http.HandleFunc("POST /api/v1/admin/users", apiMiddleware(handleCreateUser))
	http.HandleFunc("POST /api/v1/admin/users/status", apiMiddleware(handleSetUserStatus))
	http.HandleFunc("POST /api/v1/admin/users/location", apiMiddleware(handleSetUserLocation))
	// 32.5: an admin-side escape hatch for a colleague who lost both their
	// phone and their recovery codes. Puts the account back into the
	// enrollment state rather than disabling MFA, so the next login still has
	// to set up an authenticator.
	http.HandleFunc("POST /api/v1/admin/users/reset-mfa", apiMiddleware(handleAdminResetUserMFA))
	// 49.2.4: the admin-assisted "helpdesk" password reset. Immediate for an
	// ordinary target; dual-control (a second, different Super Admin must
	// approve via the existing generic /api/v1/approval/decide) for a target
	// who is a Super Admin - see engines.RequestAdminPasswordReset.
	http.HandleFunc("POST /api/v1/admin/users/reset-password", apiMiddleware(handleRequestPasswordReset))
	// 26.4.10: links a Supplier login to the Vendor it speaks for. Without
	// it a supplier account cannot be finished from inside the app.
	http.HandleFunc("POST /api/v1/admin/users/supplier", apiMiddleware(handleSetUserSupplier))
	// Stage 85.A: store access per role and user, and the working store at
	// the top of the screen (handlers_store_access.go).
	http.HandleFunc("GET /api/v1/admin/users/stores", apiMiddleware(handleUserStores))
	http.HandleFunc("POST /api/v1/admin/users/stores", apiMiddleware(handleUserStores))
	http.HandleFunc("GET /api/v1/admin/roles/stores", apiMiddleware(handleRoleStores))
	http.HandleFunc("POST /api/v1/admin/roles/stores", apiMiddleware(handleRoleStores))
	http.HandleFunc("GET /api/v1/me/stores", apiMiddleware(handleMyStores))
	http.HandleFunc("POST /api/v1/me/working-store", apiMiddleware(handleSwitchWorkingStore))
	// Stage 85.B: store stock locations (handlers_stock_locations.go).
	http.HandleFunc("GET /api/v1/stock-locations", apiMiddleware(handleStockLocations))
	http.HandleFunc("POST /api/v1/stock-locations", apiMiddleware(handleStockLocations))
	http.HandleFunc("POST /api/v1/stock-locations/stores", apiMiddleware(handleStoreStockLocations))
	http.HandleFunc("POST /api/v1/stock-locations/defaults", apiMiddleware(handleStockLocationDefault))
	http.HandleFunc("GET /api/v1/stock-locations/balance", apiMiddleware(handleStockLocationBalance))
	http.HandleFunc("GET /api/v1/stock-locations/txn-header", apiMiddleware(handleStockTxnHeader)) // Stage 106.5
	http.HandleFunc("POST /api/v1/stock-locations/move", apiMiddleware(handleMoveStock))
	http.HandleFunc("GET /api/v1/stock-locations/doc-lines", apiMiddleware(handleStockDocLines)) // ask 432
	// Stage 88.5: Inventory ▸ Dashboard, MRP Change and Stock Adjustment (handlers_inventory_erp.go).
	http.HandleFunc("GET /api/v1/inventory/dashboard", apiMiddleware(moduleGate("inventory", handleInventoryDashboard)))
	http.HandleFunc("GET /api/v1/inventory/stock", apiMiddleware(moduleGate("inventory", handleInventoryStock))) // Stage 145
	http.HandleFunc("POST /api/v1/inventory/mrp-changes", apiMiddleware(moduleGate("inventory", handleCreateMRPChange)))
	http.HandleFunc("POST /api/v1/inventory/mrp-changes/{id}/cancel", apiMiddleware(moduleGate("inventory", handleCancelMRPChange)))
	http.HandleFunc("POST /api/v1/inventory/adjustments", apiMiddleware(moduleGate("inventory", commandKeyed("inventory.adjustment.create", handleCreateInventoryAdjustment))))
	http.HandleFunc("POST /api/v1/inventory/adjustments/{id}/post", apiMiddleware(moduleGate("inventory", handlePostInventoryAdjustment)))
	// Stage 130.14 (74.2.3b): preview before saving; the linked reversal.
	http.HandleFunc("POST /api/v1/inventory/adjustments/preview", apiMiddleware(moduleGate("inventory", handlePreviewInventoryAdjustment)))
	http.HandleFunc("POST /api/v1/inventory/adjustments/{id}/reverse", apiMiddleware(moduleGate("inventory", handleReverseInventoryAdjustment)))
	// Stage 148.40: correct a batch or serial's attributes, with history.
	http.HandleFunc("GET /api/v1/inventory/pieces/{doctype}/{id}", apiMiddleware(moduleGate("inventory", handleGetPieceAttributes)))
	http.HandleFunc("POST /api/v1/inventory/pieces/{doctype}/{id}/correct", apiMiddleware(moduleGate("inventory", handleCorrectPieceAttributes)))
	http.HandleFunc("GET /api/v1/inventory/piece-holds", apiMiddleware(moduleGate("inventory", handleListPieceHolds)))
	http.HandleFunc("POST /api/v1/inventory/piece-holds", apiMiddleware(moduleGate("inventory", handlePlacePieceHold)))
	http.HandleFunc("POST /api/v1/inventory/piece-holds/release", apiMiddleware(moduleGate("inventory", handleReleasePieceHold)))
	// Stage 130.15 (74.2.4): internal Material Issue / Return.
	http.HandleFunc("POST /api/v1/inventory/material-requests", apiMiddleware(moduleGate("inventory", commandKeyed("inventory.material.request", handleCreateMaterialRequest))))
	http.HandleFunc("POST /api/v1/inventory/material-requests/{id}/issue", apiMiddleware(moduleGate("inventory", commandKeyed("inventory.material.issue", handleIssueMaterial))))
	http.HandleFunc("POST /api/v1/inventory/material-requests/{id}/return", apiMiddleware(moduleGate("inventory", commandKeyed("inventory.material.return", handleReturnMaterial))))
	// Stage 130.16 (74.3.1): delivery challans.
	http.HandleFunc("POST /api/v1/inventory/challans", apiMiddleware(moduleGate("inventory", commandKeyed("inventory.challan.create", handleCreateDeliveryChallan))))
	http.HandleFunc("POST /api/v1/inventory/challans/{id}/dispatch", apiMiddleware(moduleGate("inventory", commandKeyed("inventory.challan.dispatch", handleDispatchDeliveryChallan))))
	http.HandleFunc("POST /api/v1/inventory/challans/{id}/return", apiMiddleware(moduleGate("inventory", commandKeyed("inventory.challan.return", handleReturnDeliveryChallan))))
	http.HandleFunc("POST /api/v1/inventory/challans/{id}/cancel", apiMiddleware(moduleGate("inventory", commandKeyed("inventory.challan.cancel", handleCancelDeliveryChallan))))
	http.HandleFunc("POST /api/v1/inventory/challans/{id}/write-off", apiMiddleware(moduleGate("inventory", handleRequestChallanWriteOff)))
	// Stage 85.E8: uploaded line codes to items.
	http.HandleFunc("POST /api/v1/lines/resolve", apiMiddleware(handleResolveLineCodes))
	// Stage 85.C: the customer at the till (handlers_pos_customers.go).
	http.HandleFunc("GET /api/v1/pos/customer-lookup", apiMiddleware(handlePOSCustomerLookup))
	http.HandleFunc("POST /api/v1/pos/walk-in-customer", apiMiddleware(handlePOSWalkInCustomer))
	http.HandleFunc("GET /api/v1/pos/high-value-policy", apiMiddleware(handlePOSHighValuePolicy))
	// Stage 85.D3: customer advances.
	http.HandleFunc("GET /api/v1/pos/advances", apiMiddleware(handlePOSAdvances))
	http.HandleFunc("POST /api/v1/pos/advances", apiMiddleware(commandKeyed("pos.advance.take", handlePOSAdvances)))
	http.HandleFunc("POST /api/v1/pos/advances/refund", apiMiddleware(handlePOSAdvanceRefund))
	// 403.11: the customer's code before their store credit pays a bill.
	http.HandleFunc("POST /api/v1/pos/store-credit/otp/start", apiMiddleware(handleStoreCreditOTPStart))
	http.HandleFunc("POST /api/v1/pos/store-credit/otp/verify", apiMiddleware(handleStoreCreditOTPVerify))
	// Stage 85.E2/85.E3: the store's tenders and salesmen.
	http.HandleFunc("GET /api/v1/pos/tenders", apiMiddleware(handlePOSTenders))
	http.HandleFunc("GET /api/v1/pos/salesmen", apiMiddleware(handlePOSSalesmen))
	http.HandleFunc("GET /api/v1/pos/bills", apiMiddleware(handlePOSBills))
	http.HandleFunc("GET /api/v1/pos/sales-history", apiMiddleware(handlePOSSalesHistory)) // ask 215 (215.12)
	// 323.17: "Asked, not in stock" (pos_lost_sales.go).
	http.HandleFunc("GET /api/v1/pos/lost-sales/offer", apiMiddleware(handlePOSLostSaleOffer))
	http.HandleFunc("POST /api/v1/pos/lost-sales", apiMiddleware(handlePOSLostSale))
	http.HandleFunc("GET /api/v1/admin/roles", apiMiddleware(handleListRoles))
	http.HandleFunc("GET /api/v1/admin/roles/landing", apiMiddleware(handleRoleLanding))
	http.HandleFunc("POST /api/v1/admin/roles/landing", apiMiddleware(handleRoleLanding))
	// Stage 57.17: create a role before anyone holds it, so an admin can set
	// up "Purchase Clerk" and its permissions first and then assign people.
	http.HandleFunc("POST /api/v1/admin/roles", apiMiddleware(handleCreateRole))
	http.HandleFunc("GET /api/v1/admin/role-permissions", apiMiddleware(handleRolePermissions))
	http.HandleFunc("POST /api/v1/admin/role-permissions", apiMiddleware(handleRolePermissions))
	http.HandleFunc("GET /api/v1/admin/role-permissions/changes", apiMiddleware(handleRoleGrantChanges))
	http.HandleFunc("POST /api/v1/admin/role-permissions/rollback", apiMiddleware(handleRoleGrantRollback))

	// Stage 47.1.5-47.1.7: role templates, their reviewed/reversible tenant
	// migration, the SoD conflict catalog and the "why allowed / why denied"
	// administrator preview. All Admin-level (route_capabilities.go), so
	// Super-Admin-only is enforced once in apiMiddleware.
	http.HandleFunc("GET /api/v1/admin/role-templates", apiMiddleware(handleListRoleTemplates))
	http.HandleFunc("GET /api/v1/admin/role-templates/plan", apiMiddleware(handleRoleTemplatePlan))
	http.HandleFunc("POST /api/v1/admin/role-templates/apply", apiMiddleware(handleApplyRoleTemplates))
	http.HandleFunc("POST /api/v1/admin/role-templates/revert", apiMiddleware(handleRevertRoleTemplates))
	http.HandleFunc("GET /api/v1/admin/role-templates/migrations", apiMiddleware(handleListRoleTemplateMigrations))
	http.HandleFunc("GET /api/v1/admin/access-preview", apiMiddleware(handleAccessPreview))
	http.HandleFunc("GET /api/v1/admin/sod-conflicts", apiMiddleware(handleSoDCatalog))

	// Stage 28.1: module-by-module admin configuration (system_settings).
	http.HandleFunc("GET /api/v1/admin/settings", apiMiddleware(handleGetSettings))
	http.HandleFunc("PUT /api/v1/admin/settings", apiMiddleware(handleUpdateSettings))
	// Stage 128: the Setup Workbook - a whole organisation's setup from one Excel file.
	http.HandleFunc("GET /api/v1/admin/setup-workbook/template", apiMiddleware(handleSetupWorkbookTemplate))
	http.HandleFunc("GET /api/v1/admin/setup-workbook/export", apiMiddleware(handleSetupWorkbookExport))
	http.HandleFunc("POST /api/v1/admin/setup-workbook/preview", apiMiddleware(handleSetupWorkbookPreview))
	http.HandleFunc("POST /api/v1/admin/setup-workbook/apply", apiMiddleware(handleSetupWorkbookApply))
	http.HandleFunc("GET /api/v1/admin/setup-workbook/runs", apiMiddleware(handleSetupWorkbookRuns))
	http.HandleFunc("GET /api/v1/admin/setup-workbook/runs/{id}", apiMiddleware(handleSetupWorkbookRun))
	http.HandleFunc("GET /api/v1/admin/setup-workbook/runs/{id}/file", apiMiddleware(handleSetupWorkbookRunFile))
	// 419.4-419.7: a migration - another system's export recognised and loaded.
	http.HandleFunc("GET /api/v1/admin/migration/runs", apiMiddleware(handleMigrationRuns))
	http.HandleFunc("POST /api/v1/admin/migration/runs", apiMiddleware(handleMigrationRunCreate))
	http.HandleFunc("GET /api/v1/admin/migration/runs/{id}", apiMiddleware(handleMigrationRun))
	http.HandleFunc("POST /api/v1/admin/migration/runs/{id}/detect", apiMiddleware(handleMigrationRunDetect))
	http.HandleFunc("POST /api/v1/admin/migration/runs/{id}/confirm", apiMiddleware(handleMigrationRunConfirm))
	http.HandleFunc("POST /api/v1/admin/migration/runs/{id}/continue", apiMiddleware(handleMigrationRunContinue))
	// 419.8: full history - past documents posted, tied out, periods locked.
	http.HandleFunc("GET /api/v1/admin/migration/history", apiMiddleware(handleHistoryRuns))
	http.HandleFunc("POST /api/v1/admin/migration/history", apiMiddleware(handleHistoryRunCreate))
	http.HandleFunc("GET /api/v1/admin/migration/history/{id}", apiMiddleware(handleHistoryRun))
	http.HandleFunc("POST /api/v1/admin/migration/history/{id}/check", apiMiddleware(handleHistoryRunCheck))
	http.HandleFunc("POST /api/v1/admin/migration/history/{id}/discard", apiMiddleware(handleHistoryRunDiscard))
	http.HandleFunc("POST /api/v1/admin/migration/history/{id}/post", apiMiddleware(handleHistoryRunPost))
	http.HandleFunc("POST /api/v1/admin/migration/history/{id}/closing", apiMiddleware(handleHistoryRunClosing))
	http.HandleFunc("POST /api/v1/admin/migration/history/{id}/stock-values", apiMiddleware(handleHistoryRunStockValues))
	http.HandleFunc("POST /api/v1/admin/migration/history/{id}/finish", apiMiddleware(handleHistoryRunFinish))
	http.HandleFunc("GET /api/v1/admin/migration/history/{id}/documents", apiMiddleware(handleHistoryRunDocuments))
	http.HandleFunc("GET /api/v1/ops/deployment-status", apiMiddleware(handleDeploymentStatus))
	http.HandleFunc("GET /api/v1/ops/backup-status", apiMiddleware(handleBackupStatus))
	http.HandleFunc("GET /api/v1/ops/alerting-status", apiMiddleware(handleAlertingStatus)) // Stage 55.21

	// Generic DocType CRUD APIs (Go 1.22 enhanced routing)
	http.HandleFunc("/api/v1/doc/{doctype}", apiMiddleware(handleGenericDoc))
	http.HandleFunc("/api/v1/doc/{doctype}/{id}", apiMiddleware(handleGenericDoc))
	http.HandleFunc("POST /api/v1/doc/{doctype}/{id}/reactivate", apiMiddleware(handleReactivateMasterDocument))
	// 496.6: a value far from its own history, asked just before a save (a warning, never a refusal).
	http.HandleFunc("POST /api/v1/unusual-values/check", apiMiddleware(handleDocUnusualCheck))
	// Stage 139.3: which record type holds a document number (Ctrl+K, a scan).
	http.HandleFunc("GET /api/v1/doc-find", apiMiddleware(handleDocFind))

	// Availability & Reservation APIs
	http.HandleFunc("GET /api/v1/availability", apiMiddleware(handleGetAvailability))
	// Ask 363: an item's Design No and Combination ID for any screen, and the
	// till's "Search by" choices (handlers_item_search.go).
	http.HandleFunc("GET /api/v1/items/describe", apiMiddleware(handleDescribeItems))
	http.HandleFunc("GET /api/v1/items/search-by", apiMiddleware(handleItemSearchBy))
	// Stage 102.3.1: the store app's scan-an-item lookup (public/store/).
	http.HandleFunc("GET /api/v1/store-app/item", apiMiddleware(handleStoreAppItem))
	// Stage 102 (2026-10-22): the rest of the store app (handlers_store_app_more.go).
	http.HandleFunc("GET /api/v1/store-app/push/key", apiMiddleware(handleStoreAppPushKey))
	http.HandleFunc("GET /api/v1/store-app/push", apiMiddleware(handleStoreAppPush))
	http.HandleFunc("POST /api/v1/store-app/push", apiMiddleware(handleStoreAppPush))
	http.HandleFunc("POST /api/v1/store-app/push/off", apiMiddleware(handleStoreAppPushOff))
	http.HandleFunc("GET /api/v1/store-app/devices", apiMiddleware(handleStoreAppDevices))
	http.HandleFunc("POST /api/v1/store-app/devices", apiMiddleware(handleStoreAppDevices))
	http.HandleFunc("POST /api/v1/store-app/devices/{id}/remove", apiMiddleware(handleStoreAppDeviceRemove))
	http.HandleFunc("POST /api/v1/store-app/device/check", apiMiddleware(handleStoreAppDeviceCheck))
	http.HandleFunc("POST /api/v1/store-app/pin/login", apiMiddleware(handleStoreAppPINLogin))
	http.HandleFunc("GET /api/v1/store-app/pin", apiMiddleware(handleStoreAppPIN))
	http.HandleFunc("POST /api/v1/store-app/pin", apiMiddleware(handleStoreAppPIN))
	http.HandleFunc("POST /api/v1/store-app/pin/remove", apiMiddleware(handleStoreAppPINRemove))
	http.HandleFunc("GET /api/v1/store-app/today", apiMiddleware(moduleGate("sales", handleStoreAppToday)))
	http.HandleFunc("GET /api/v1/store-app/earnings", apiMiddleware(moduleGate(engines.ModuleSalesIncentives, handleStoreAppEarnings)))
	http.HandleFunc("GET /api/v1/store-app/low-stock", apiMiddleware(moduleGate("inventory", handleStoreAppLowStock)))
	http.HandleFunc("GET /api/v1/store-app/receive", apiMiddleware(handleStoreAppReceiveList))
	http.HandleFunc("GET /api/v1/store-app/receive/{kind}/{id}", apiMiddleware(handleStoreAppReceiveDocument))
	http.HandleFunc("GET /api/v1/store-app/counts", apiMiddleware(moduleGate("wms", handleStoreAppCounts)))
	http.HandleFunc("POST /api/v1/store-app/counts", apiMiddleware(moduleGate("wms", handleStoreAppCounts)))
	http.HandleFunc("GET /api/v1/store-app/inspections", apiMiddleware(moduleGate("quality", handleStoreAppInspections)))
	http.HandleFunc("POST /api/v1/store-app/inspections/result", apiMiddleware(moduleGate("quality", handleStoreAppInspectionResult)))
	http.HandleFunc("POST /api/v1/store-app/inspections/dispose", apiMiddleware(moduleGate("quality", handleStoreAppInspectionDispose)))
	http.HandleFunc("GET /api/v1/stock-age-inspections", apiMiddleware(moduleGate("quality", handleStockAgeInspections)))
	http.HandleFunc("POST /api/v1/stock-age-inspections", apiMiddleware(moduleGate("quality", handleStockAgeInspections)))
	http.HandleFunc("GET /api/v1/store-app/sources", apiMiddleware(moduleGate("inventory", handleStoreAppSources)))
	http.HandleFunc("GET /api/v1/store-app/labels", apiMiddleware(moduleGate("stickers", handleStoreAppLabels)))
	http.HandleFunc("POST /api/v1/store-app/labels", apiMiddleware(moduleGate("stickers", handleStoreAppLabels)))
	http.HandleFunc("POST /api/v1/store-app/orders", apiMiddleware(moduleGate("oms", handleStoreAppOrder)))
	http.HandleFunc("POST /api/v1/reserve", apiMiddleware(handleCreateReservation))

	// Stage 26.12.1: Order Engine - create (validate/reserve chain), the
	// Hold engine's manual place/release actions, and the stage-gated
	// cancellation matrix. moduleGate("oms",...) since this is squarely OMS,
	// same convention as the other oms-gated routes below.
	http.HandleFunc("POST /api/v1/orders", apiMiddleware(moduleGate("oms", handleCreateSalesOrder)))
	http.HandleFunc("POST /api/v1/orders/{id}/hold", apiMiddleware(moduleGate("oms", handlePlaceOrderHold)))
	http.HandleFunc("POST /api/v1/orders/{id}/release-hold", apiMiddleware(moduleGate("oms", handleReleaseOrderHold)))
	http.HandleFunc("POST /api/v1/orders/{id}/margin-release", apiMiddleware(moduleGate("oms", handleMarginRelease)))
	http.HandleFunc("POST /api/v1/pricing/line", apiMiddleware(handlePricingLine))
	http.HandleFunc("GET /api/v1/pricing/flags", apiMiddleware(moduleGate("oms", handlePricingFlags)))
	http.HandleFunc("POST /api/v1/pricing/endings/preview", apiMiddleware(handlePriceEndingsPreview))
	http.HandleFunc("POST /api/v1/pricing/endings/apply", apiMiddleware(handlePriceEndingsApply))
	http.HandleFunc("POST /api/v1/orders/{id}/cancel", apiMiddleware(moduleGate("oms", handleCancelOrder)))
	http.HandleFunc("POST /api/v1/orders/{id}/release-to-fulfillment", apiMiddleware(moduleGate("oms", handleReleaseOrderToFulfillment)))
	http.HandleFunc("POST /api/v1/orders/{id}/convert-to-bill", apiMiddleware(moduleGate("oms", handleConvertOrderToBill))) // 346.8

	// Stage 35.2: the OMS Console. Read endpoints for the faceted list, the
	// one-call order detail, the report-backed tiles and global search, plus
	// bulk actions and saved views. The console's per-order actions reuse the
	// three routes above and 35.3's mutation routes below - no duplicate
	// action API.
	http.HandleFunc("GET /api/v1/oms/orders", apiMiddleware(moduleGate("oms", handleOMSOrderList)))
	http.HandleFunc("GET /api/v1/oms/orders/search", apiMiddleware(moduleGate("oms", handleOMSOrderSearch)))
	http.HandleFunc("GET /api/v1/oms/orders/{id}", apiMiddleware(moduleGate("oms", handleOMSOrderDetail)))
	http.HandleFunc("GET /api/v1/oms/promise", apiMiddleware(moduleGate("oms", handlePromisePreview)))
	http.HandleFunc("POST /api/v1/oms/backorders/release", apiMiddleware(moduleGate("oms", handleReleaseBackorders))) // 73.4.2.2
	http.HandleFunc("GET /api/v1/oms/tiles", apiMiddleware(moduleGate("oms", handleOMSConsoleTiles)))
	// Stage 73.2.14 exception queues.
	http.HandleFunc("GET /api/v1/oms/queues", apiMiddleware(moduleGate("oms", handleOMSExceptionQueues)))
	http.HandleFunc("GET /api/v1/oms/queues/{queue}", apiMiddleware(moduleGate("oms", handleOMSExceptionQueues)))
	http.HandleFunc("POST /api/v1/oms/orders/bulk", apiMiddleware(moduleGate("oms", handleOMSBulkAction)))
	http.HandleFunc("GET /api/v1/oms/views", apiMiddleware(moduleGate("oms", handleOMSSavedViews)))
	http.HandleFunc("POST /api/v1/oms/views", apiMiddleware(moduleGate("oms", handleOMSSavedViews)))
	http.HandleFunc("DELETE /api/v1/oms/views/{id}", apiMiddleware(moduleGate("oms", handleOMSDeleteSavedView)))

	// Stage 35.3: order-mutation surface parity with Uniware - item-level
	// hold, order edit, switch facility, priority and split. Every one is
	// gated by the same StatusTransitionRule master (26.12.9) the
	// cancellation matrix uses, so the rules stay configurable per tenant.
	http.HandleFunc("POST /api/v1/orders/{id}/edit", apiMiddleware(moduleGate("oms", handleEditOrder)))
	http.HandleFunc("POST /api/v1/orders/{id}/switch-facility", apiMiddleware(moduleGate("oms", handleSwitchOrderFacility)))
	http.HandleFunc("POST /api/v1/orders/{id}/priority", apiMiddleware(moduleGate("oms", handleSetOrderPriority)))
	http.HandleFunc("POST /api/v1/orders/{id}/pickup", apiMiddleware(moduleGate("oms", handleOrderPickup))) // 332.16
	http.HandleFunc("POST /api/v1/orders/{id}/split", apiMiddleware(moduleGate("oms", handleSplitOrder)))
	// Stage 73.2.15 order changes after release.
	http.HandleFunc("POST /api/v1/orders/{id}/lines", apiMiddleware(moduleGate("oms", handleEditOrderLines)))
	http.HandleFunc("POST /api/v1/orders/{id}/lines/{lineId}/substitute", apiMiddleware(moduleGate("oms", handleSubstituteOrderLine))) // 73.4.2.5
	http.HandleFunc("POST /api/v1/orders/{id}/payment", apiMiddleware(moduleGate("oms", handleRecordOrderPayment)))                    // 73.4.2.3
	http.HandleFunc("POST /api/v1/oms/carrier-claims", apiMiddleware(moduleGate("oms", handleRaiseCarrierClaim)))                      // 73.4.2.6
	http.HandleFunc("POST /api/v1/oms/carrier-claims/{id}/move", apiMiddleware(moduleGate("oms", handleMoveCarrierClaim)))             // 73.4.2.6
	http.HandleFunc("POST /api/v1/oms/freight/reconcile", apiMiddleware(moduleGate("oms", handleReconcileFreightInvoices)))            // 73.4.2.7
	http.HandleFunc("POST /api/v1/orders/{id}/replacement", apiMiddleware(moduleGate("oms", handleCreateReplacementOrder)))
	http.HandleFunc("POST /api/v1/order-lines/{lineId}/hold", apiMiddleware(moduleGate("oms", handleHoldOrderLine)))
	http.HandleFunc("POST /api/v1/order-lines/{lineId}/release-hold", apiMiddleware(moduleGate("oms", handleReleaseOrderLineHold)))
	http.HandleFunc("GET /api/v1/oms/pick-queue", apiMiddleware(moduleGate("oms", handlePickQueue)))

	// Stage 35.4: the outbound document chain - shipping package, invoice
	// from pack, gate pass, credit note. The invoice route is the one that
	// closes 26.12.3's deferred invoice-from-pack item; the label and
	// manifest ordering rule it enables is enforced inside the existing
	// shipment engine, not here, so it applies to every caller.
	http.HandleFunc("POST /api/v1/oms/shipping-packages", apiMiddleware(moduleGate("oms", handleCreateShippingPackage)))
	http.HandleFunc("GET /api/v1/oms/shipping-packages", apiMiddleware(moduleGate("oms", handleListShippingPackages)))
	http.HandleFunc("POST /api/v1/oms/shipping-packages/{id}/update", apiMiddleware(moduleGate("oms", handleUpdateShippingPackage)))
	http.HandleFunc("POST /api/v1/oms/shipping-packages/{id}/split", apiMiddleware(moduleGate("oms", handleSplitShippingPackage)))
	http.HandleFunc("POST /api/v1/oms/shipping-packages/{id}/cancel", apiMiddleware(moduleGate("oms", handleCancelShippingPackage)))
	http.HandleFunc("POST /api/v1/oms/shipping-packages/{id}/invoice", apiMiddleware(moduleGate("oms", handleInvoiceShippingPackage)))
	http.HandleFunc("POST /api/v1/oms/gate-passes", apiMiddleware(moduleGate("oms", handleCreateGatePass)))
	http.HandleFunc("GET /api/v1/oms/gate-passes", apiMiddleware(moduleGate("oms", handleSearchGatePasses)))
	http.HandleFunc("POST /api/v1/oms/gate-passes/{id}/update", apiMiddleware(moduleGate("oms", handleUpdateGatePass)))
	http.HandleFunc("POST /api/v1/oms/gate-passes/{id}/issue", apiMiddleware(moduleGate("oms", handleGatePassTransition("issue"))))
	http.HandleFunc("POST /api/v1/oms/gate-passes/{id}/complete", apiMiddleware(moduleGate("oms", handleGatePassTransition("complete"))))
	http.HandleFunc("POST /api/v1/oms/gate-passes/{id}/discard", apiMiddleware(moduleGate("oms", handleGatePassTransition("discard"))))
	http.HandleFunc("POST /api/v1/orders/{id}/credit-notes", apiMiddleware(moduleGate("oms", handleOrderCreditNotes)))

	// Stage 26.12.5: Returns/RTO/QC/Refund - a request/approval-gated
	// workflow. As of Stage 47.4.1 this is the ONLY return path: the instant
	// POST /api/v1/fulfillment/return (ProcessReturnAnywhere) it used to sit
	// beside is retired to a hard 410, because it could not enforce
	// cumulative return eligibility or post stock and finance together (audit
	// A-04). moduleGate("oms",...) since ReturnRequest/RefundRequest are OMS
	// doctypes, same convention as the Order Engine routes above.
	http.HandleFunc("POST /api/v1/returns", apiMiddleware(moduleGate("oms", handleCreateReturnRequest)))
	// Stage 47.4.6: what can still be returned against a bill, and why. The
	// Returns screen renders from this rather than asking a clerk to know.
	http.HandleFunc("GET /api/v1/returns/eligibility", apiMiddleware(moduleGate("oms", handleReturnEligibility)))
	http.HandleFunc("POST /api/v1/returns/{id}/approve", apiMiddleware(moduleGate("oms", handleApproveReturnRequest)))
	http.HandleFunc("POST /api/v1/returns/{id}/reject", apiMiddleware(moduleGate("oms", handleRejectReturnRequest)))
	http.HandleFunc("POST /api/v1/returns/{id}/receive", apiMiddleware(moduleGate("oms", handleReceiveReturnRequest)))
	http.HandleFunc("POST /api/v1/returns/{id}/qc", apiMiddleware(moduleGate("oms", handleApplyReturnQC)))
	// Stage 35.9.1: courier reverse pickup for a Customer Return.
	http.HandleFunc("POST /api/v1/returns/{id}/reverse-pickup", apiMiddleware(moduleGate("oms", handleScheduleReturnReversePickup)))
	http.HandleFunc("POST /api/v1/refunds/{id}/approve", apiMiddleware(moduleGate("oms", handleApproveRefundRequest)))
	http.HandleFunc("POST /api/v1/refunds/{id}/reject", apiMiddleware(moduleGate("oms", handleRejectRefundRequest)))
	http.HandleFunc("POST /api/v1/refunds/{id}/process", apiMiddleware(moduleGate("oms", handleProcessRefundRequest)))

	// Stage 35.8: Settlement/payment reconciliation. Import itself reuses
	// POST /api/v1/import/MarketplaceSettlementLine (registered generically
	// above, no dedicated route needed) - these are the matching/dispute/
	// write-off actions layered on top of it.
	http.HandleFunc("POST /api/v1/oms/settlements/reconcile", apiMiddleware(moduleGate("oms", handleReconcileMarketplaceSettlements)))
	http.HandleFunc("POST /api/v1/oms/settlements/{id}/dispute", apiMiddleware(moduleGate("oms", handleRaiseSettlementDispute)))
	http.HandleFunc("POST /api/v1/oms/settlements/{id}/resolve", apiMiddleware(moduleGate("oms", handleResolveSettlementDispute)))
	http.HandleFunc("POST /api/v1/oms/settlements/{id}/write-off", apiMiddleware(moduleGate("oms", handleWriteOffSettlementVariance)))

	// WMS Maturity (Stage 20 Track B.2): putaway, bin-grouped pick lists,
	// transfer-order pack/box-mapping, cycle-count reconciliation.
	// moduleGate("wms",...) added Stage 27 (Modular Product Packaging) - these
	// were previously registered role-open with no module-entitlement check
	// at all, which was fine while WMS was just a feature of one indivisible
	// product but stopped being safe once WMS became its own sellable
	// product (see engines/modules.go's ProductPackages) - a tenant that
	// never bought WMS must not be able to reach these.
	http.HandleFunc("POST /api/v1/wms/putaway", apiMiddleware(moduleGate("wms", handlePutaway)))
	http.HandleFunc("POST /api/v1/wms/hold/place", apiMiddleware(moduleGate("wms", handlePlaceHold)))
	http.HandleFunc("GET /api/v1/wms/pick-list", apiMiddleware(moduleGate("wms", handlePickList)))
	http.HandleFunc("POST /api/v1/wms/condition-transition", apiMiddleware(moduleGate("wms", handleBinConditionTransition)))
	http.HandleFunc("POST /api/v1/wms/transfer/pack", apiMiddleware(moduleGate("wms", handlePackTransferOrder)))
	// Stage 26.12.3: FulfillmentTask Pick/Pack scan endpoints - same module
	// gate as the pick-list/putaway/condition-transition floor-ops routes above.
	http.HandleFunc("POST /api/v1/wms/pick-scan", apiMiddleware(moduleGateAny([]string{"oms", "wms"}, handlePickScan)))
	http.HandleFunc("POST /api/v1/wms/pack-scan", apiMiddleware(moduleGateAny([]string{"oms", "wms"}, handlePackScan)))
	http.HandleFunc("POST /api/v1/wms/short-pick", apiMiddleware(moduleGateAny([]string{"oms", "wms"}, handleShortPick)))
	// Stage 42.4.6: this route now runs through handlePackCompleteValidated
	// (handlers_wms_outbound.go), which defers to the same, unchanged
	// CompletePackTask after an additive pre-pack checklist.
	http.HandleFunc("POST /api/v1/wms/pack-complete", apiMiddleware(moduleGateAny([]string{"oms", "wms"}, handlePackCompleteValidated)))
	http.HandleFunc("POST /api/v1/wms/cycle-count/reconcile", apiMiddleware(moduleGate("wms", handleReconcileCycleCount)))

	// Stage 26.5 (WMS Enterprise Maturity Sprint): cross-dock staging, LPN/
	// carton/pallet grouping, bin-to-bin replenishment, wave/batch picking,
	// cartonization suggestions, the ABC cycle-count planner, and the
	// blind-recount + variance-reason cycle-count workflow. Same
	// moduleGate("wms",...) as every other floor-ops route above.
	http.HandleFunc("POST /api/v1/wms/cross-dock/check", apiMiddleware(moduleGate("wms", handleCrossDockCheck)))
	http.HandleFunc("POST /api/v1/wms/cross-dock/putaway", apiMiddleware(moduleGate("wms", handleCrossDockPutaway)))
	http.HandleFunc("POST /api/v1/wms/cross-dock/planned-putaway", apiMiddleware(moduleGate("wms", handlePlannedCrossDockPutaway)))
	http.HandleFunc("POST /api/v1/wms/lpn/assign", apiMiddleware(moduleGate("wms", handleLPNAssign)))
	http.HandleFunc("GET /api/v1/wms/lpn/contents", apiMiddleware(moduleGate("wms", handleLPNContents)))
	http.HandleFunc("GET /api/v1/wms/bin-replenishment/suggestions", apiMiddleware(moduleGate("wms", handleBinReplenishmentSuggestions)))
	http.HandleFunc("POST /api/v1/wms/bin-replenishment/execute", apiMiddleware(moduleGate("wms", handleBinReplenishmentExecute)))
	http.HandleFunc("GET /api/v1/wms/bin-contents", apiMiddleware(moduleGate("wms", handleBinContents)))
	http.HandleFunc("POST /api/v1/wms/bin-move", apiMiddleware(moduleGate("wms", handleBinMove)))
	http.HandleFunc("POST /api/v1/wms/bin-generator", apiMiddleware(moduleGate("wms", handleBinGenerator)))
	http.HandleFunc("POST /api/v1/wms/wave/assign", apiMiddleware(moduleGate("wms", handleWaveAssign)))
	http.HandleFunc("GET /api/v1/wms/wave/pick-list", apiMiddleware(moduleGate("wms", handleWavePickList)))
	// Stage 130.13 (80.7 b, d): a picked line kept on the server; a wave sorted.
	http.HandleFunc("POST /api/v1/wms/wave/pick-confirm", apiMiddleware(moduleGate("wms", handleWavePickConfirm)))
	http.HandleFunc("POST /api/v1/wms/sortation/assign-wave", apiMiddleware(moduleGate("wms", handleSortSlotAssignWave)))
	// 26.5.16 (P2, go-ahead 2026-07-27): robotics/conveyor/scale inbound integration
	http.HandleFunc("POST /api/v1/wms/robotics/event", apiMiddleware(moduleGate("wms", handleRoboticsEvent)))
	http.HandleFunc("POST /api/v1/wms/cartonization/suggest", apiMiddleware(moduleGate("wms", handleCartonizationSuggest)))
	http.HandleFunc("GET /api/v1/wms/cycle-count/abc-plan", apiMiddleware(moduleGate("wms", handleABCCycleCountPlan)))
	http.HandleFunc("POST /api/v1/wms/cycle-count/recount/request", apiMiddleware(moduleGate("wms", handleRequestRecount)))
	http.HandleFunc("POST /api/v1/wms/cycle-count/recount/submit", apiMiddleware(moduleGate("wms", handleSubmitRecountValue)))
	http.HandleFunc("POST /api/v1/wms/cycle-count/variance-reason", apiMiddleware(moduleGate("wms", handleSetCycleCountVarianceReason)))
	http.HandleFunc("POST /api/v1/wms/cycle-count/post-adjustment", apiMiddleware(moduleGate("wms", handleRetryCycleCountPost)))
	http.HandleFunc("GET /api/v1/wms/cycle-count/session", apiMiddleware(moduleGate("wms", handleCycleCountSessionLines)))  // Stage 55.6
	http.HandleFunc("GET /api/v1/wms/inbound-work", apiMiddleware(moduleGate("wms", handleInboundWork)))                    // Stage 55.7
	http.HandleFunc("POST /api/v1/wms/yard/check-in", apiMiddleware(moduleGate("wms", handleYardCheckIn)))                  // Stage 55.7
	http.HandleFunc("POST /api/v1/wms/yard/{id}/door", apiMiddleware(moduleGate("wms", handleYardAssignDoor)))              // Stage 55.7
	http.HandleFunc("GET /api/v1/wms/outbound-work", apiMiddleware(moduleGate("wms", handleOutboundWork)))                  // Stage 55.8
	http.HandleFunc("POST /api/v1/wms/wave/from-selection", apiMiddleware(moduleGate("wms", handleWaveFromSelection)))      // Stage 55.8
	http.HandleFunc("GET /api/v1/wms/labor/standard-preview", apiMiddleware(moduleGate("wms", handleLaborStandardPreview))) // Stage 55.8
	http.HandleFunc("GET /api/v1/wms/billing/review", apiMiddleware(moduleGate("wms", handleBillingReview)))                // Stage 55.8
	// Stage 42.1 (traceability foundation): batch/lot floor actions. Same
	// moduleGate("wms", ...) as every other floor-ops route above. The three
	// read paths (near-expiry watchlist, batch stock inquiry, batch movement
	// history) are ReportDefinitions served by the generic report endpoint, so
	// they deliberately have no routes of their own.
	http.HandleFunc("POST /api/v1/wms/batch/putaway", apiMiddleware(moduleGate("wms", handleBatchPutaway)))
	http.HandleFunc("POST /api/v1/wms/batch/consume", apiMiddleware(moduleGate("wms", handleBatchConsume)))
	http.HandleFunc("POST /api/v1/wms/batch/status", apiMiddleware(moduleGate("wms", handleBatchStatus)))
	http.HandleFunc("POST /api/v1/wms/batch/expiry-sweep", apiMiddleware(moduleGate("wms", handleBatchExpirySweep)))
	http.HandleFunc("GET /api/v1/wms/batch/allocation-preview", apiMiddleware(moduleGate("wms", handleBatchAllocationPreview)))
	// 42.1.8 - the serial analogues. Same "reports own the read paths" split:
	// serial-inquiry and serial-movement-history are ReportDefinitions, not
	// routes here.
	http.HandleFunc("POST /api/v1/wms/serial/putaway", apiMiddleware(moduleGate("wms", handleSerialPutaway)))
	http.HandleFunc("POST /api/v1/wms/serial/status", apiMiddleware(moduleGate("wms", handleSerialStatus)))
	// 42.2 - the warehouse task spine. handleNextTask is the RF/mobile
	// dispatch call; handleTransitionTask is the one lifecycle route every
	// future floor action (start/complete/except/cancel) funnels through.
	http.HandleFunc("POST /api/v1/wms/tasks/next", apiMiddleware(moduleGate("wms", handleNextTask)))
	http.HandleFunc("POST /api/v1/wms/tasks/transition", apiMiddleware(moduleGate("wms", handleTransitionTask)))
	http.HandleFunc("POST /api/v1/wms/work-queue", apiMiddleware(moduleGate("wms", handleWorkQueue)))
	http.HandleFunc("POST /api/v1/wms/piece-codes", apiMiddleware(moduleGate("wms", handlePieceCodeMint)))
	// 42.2.7 - directed putaway suggestion; 42.2.10 - the warehouse cockpit.
	http.HandleFunc("GET /api/v1/wms/putaway/suggest-bin", apiMiddleware(moduleGate("wms", handleSuggestPutawayBin)))
	http.HandleFunc("GET /api/v1/wms/cockpit", apiMiddleware(moduleGate("wms", handleWarehouseCockpit)))

	// Stage 42.4 - outbound depth. Same moduleGate("wms", ...) as every other
	// floor-ops route above.
	http.HandleFunc("POST /api/v1/wms/wave/create", apiMiddleware(moduleGate("wms", handleWaveCreate)))
	http.HandleFunc("POST /api/v1/wms/wave/template/run", apiMiddleware(moduleGate("wms", handleWaveTemplateRun)))
	http.HandleFunc("POST /api/v1/wms/wave/transition", apiMiddleware(moduleGate("wms", handleWaveTransition)))
	http.HandleFunc("GET /api/v1/wms/wave/monitor", apiMiddleware(moduleGate("wms", handleWaveMonitor)))
	http.HandleFunc("POST /api/v1/wms/sortation/provision-slots", apiMiddleware(moduleGate("wms", handleSortSlotProvision)))
	http.HandleFunc("POST /api/v1/wms/sortation/assign", apiMiddleware(moduleGate("wms", handleSortSlotAssign)))
	http.HandleFunc("POST /api/v1/wms/sortation/confirm", apiMiddleware(moduleGate("wms", handleSortSlotConfirm)))
	http.HandleFunc("POST /api/v1/wms/sortation/clear", apiMiddleware(moduleGate("wms", handleSortSlotClear)))
	http.HandleFunc("GET /api/v1/wms/sortation/slots", apiMiddleware(moduleGate("wms", handleSortSlotList)))
	http.HandleFunc("POST /api/v1/wms/cartonization/suggest-v2", apiMiddleware(moduleGate("wms", handleCartonizationSuggestV2)))
	http.HandleFunc("GET /api/v1/wms/packing-validation", apiMiddleware(moduleGate("wms", handlePackingValidation)))
	http.HandleFunc("GET /api/v1/wms/pack-template/resolve", apiMiddleware(moduleGate("wms", handlePackTemplateResolve)))
	http.HandleFunc("POST /api/v1/wms/lpn/deconsolidate", apiMiddleware(moduleGate("wms", handleDeconsolidateLPN)))
	http.HandleFunc("POST /api/v1/wms/loading/create", apiMiddleware(moduleGate("wms", handleLoadingTaskCreate)))
	http.HandleFunc("POST /api/v1/wms/loading/scan", apiMiddleware(moduleGate("wms", handleLoadingScan)))
	http.HandleFunc("POST /api/v1/wms/loading/complete", apiMiddleware(moduleGate("wms", handleLoadingComplete)))
	http.HandleFunc("POST /api/v1/wms/loading/depart", apiMiddleware(moduleGate("wms", handleLoadingDepart)))
	http.HandleFunc("GET /api/v1/wms/loading/bol", apiMiddleware(moduleGate("wms", handleBillOfLading)))
	http.HandleFunc("POST /api/v1/wms/vas/create", apiMiddleware(moduleGate("wms", handleVASTaskCreate)))
	http.HandleFunc("POST /api/v1/wms/vas/complete", apiMiddleware(moduleGate("wms", handleVASTaskComplete)))

	// Stage 42.5 - inventory control depth: physical inventory, the
	// CycleClass-aware cycle-count plan, demand-driven/wave-triggered/
	// dynamic pick-face replenishment, and facility hierarchy/copy. Same
	// moduleGate("wms", ...) as every other floor-ops route above. Slotting
	// v2 and the two facility-inventory inquiries add no routes here - see
	// handlers_wms_inventory_depth.go's own comment: they're
	// ReportDefinitions served by the generic report endpoint.
	http.HandleFunc("POST /api/v1/wms/physical-inventory/start", apiMiddleware(moduleGate("wms", handlePhysicalInventoryStart)))
	http.HandleFunc("POST /api/v1/wms/physical-inventory/submit-count", apiMiddleware(moduleGate("wms", handlePhysicalInventorySubmitCount)))
	http.HandleFunc("POST /api/v1/wms/physical-inventory/reconcile", apiMiddleware(moduleGate("wms", handlePhysicalInventoryReconcile)))
	http.HandleFunc("POST /api/v1/wms/physical-inventory/close", apiMiddleware(moduleGate("wms", handlePhysicalInventoryClose)))
	http.HandleFunc("POST /api/v1/wms/physical-inventory/cancel", apiMiddleware(moduleGate("wms", handlePhysicalInventoryCancel)))
	http.HandleFunc("GET /api/v1/wms/cycle-count/plan", apiMiddleware(moduleGate("wms", handleCycleCountPlan)))
	http.HandleFunc("GET /api/v1/wms/bin-replenishment/demand-driven", apiMiddleware(moduleGate("wms", handleDemandDrivenReplenishmentSuggestions)))
	http.HandleFunc("GET /api/v1/wms/bin-replenishment/wave", apiMiddleware(moduleGate("wms", handleWaveReplenishmentSuggestions)))
	http.HandleFunc("GET /api/v1/wms/bin-replenishment/dynamic-pickface", apiMiddleware(moduleGate("wms", handleDynamicPickFaceSuggestions)))
	http.HandleFunc("POST /api/v1/wms/bin-replenishment/dynamic-pickface/apply", apiMiddleware(moduleGate("wms", handleApplyDynamicPickFaceMinMax)))
	http.HandleFunc("GET /api/v1/wms/facility/children", apiMiddleware(moduleGate("wms", handleFacilityChildren)))
	http.HandleFunc("GET /api/v1/wms/facility/descendants", apiMiddleware(moduleGate("wms", handleFacilityDescendants)))
	http.HandleFunc("POST /api/v1/wms/facility/copy", apiMiddleware(moduleGate("wms", handleFacilityCopy)))
	// 42.5.5 - multi-owner stock segregation. Same manual assign/consume shape
	// as the batch breakdown's /wms/batch/putaway and /wms/batch/consume.
	http.HandleFunc("POST /api/v1/wms/owner-stock/assign", apiMiddleware(moduleGate("wms", handleOwnerStockAssign)))
	http.HandleFunc("POST /api/v1/wms/owner-stock/consume", apiMiddleware(moduleGate("wms", handleOwnerStockConsume)))
	// Stage 59.2-59.5: order owner, owner availability, exception correction.
	http.HandleFunc("POST /api/v1/wms/order-owner", apiMiddleware(moduleGate("wms", handleSetOrderOwner)))
	http.HandleFunc("GET /api/v1/wms/owner-availability", apiMiddleware(moduleGate("wms", handleOwnerAvailability)))
	http.HandleFunc("POST /api/v1/wms/owner-stock/correct", apiMiddleware(moduleGate("wms", handleCorrectOwnerStock)))
	// Stage 47.5.1 (audit A-05): one owner per warehouse is the supported 3PL
	// configuration, because allocation and picking are owner-blind.
	http.HandleFunc("POST /api/v1/wms/owner/assign-warehouse", apiMiddleware(moduleGate("wms", handleWarehouseOwnerAssign)))
	http.HandleFunc("GET /api/v1/wms/owner/mixed-locations", apiMiddleware(moduleGate("wms", handleMixedOwnerLocations)))

	// Stage 42.6 - engineered labour planning and 3PL billing. The associated
	// masters stay on the generic document API; these are the calculation and
	// system-write actions that must not be editable like ordinary documents.
	http.HandleFunc("GET /api/v1/wms/labor/plan", apiMiddleware(moduleGate("wms", handleLaborPlan)))
	http.HandleFunc("GET /api/v1/wms/billing/charges", apiMiddleware(moduleGate("wms", handleCapturedCharges)))
	http.HandleFunc("POST /api/v1/wms/billing/charges", apiMiddleware(moduleGate("wms", handleCapturedCharges)))
	http.HandleFunc("POST /api/v1/wms/billing/invoices", apiMiddleware(moduleGate("wms", handleCapturedChargeInvoice)))
	http.HandleFunc("POST /api/v1/wms/billing/storage/snapshot", apiMiddleware(moduleGate("wms", handleStorageBalanceSnapshot)))
	http.HandleFunc("GET /api/v1/wms/billing/storage", apiMiddleware(moduleGate("wms", handleStorageBillingV2)))
	http.HandleFunc("POST /api/v1/wms/billing/storage/capture", apiMiddleware(moduleGate("wms", handleCaptureStorageCharges)))

	// Checkout & Finance APIs
	http.HandleFunc("POST /api/v1/checkout", apiMiddleware(handleCheckout))
	http.HandleFunc("POST /api/v1/pos/session/open", apiMiddleware(handlePOSSessionOpen))
	http.HandleFunc("POST /api/v1/pos/session/close", apiMiddleware(handlePOSSessionClose))
	http.HandleFunc("GET /api/v1/pos/session/current", apiMiddleware(handlePOSSessionCurrent))
	http.HandleFunc("POST /api/v1/pos/offline-heartbeat", apiMiddleware(handlePOSOfflineHeartbeat))
	http.HandleFunc("POST /api/v1/pos/till-series", apiMiddleware(handlePOSTillSeries))
	// Stage 49.5.6a: offline sales held for validation (POS > Offline Sales).
	http.HandleFunc("GET /api/v1/pos/offline-sales", apiMiddleware(handleListOfflineSales))
	http.HandleFunc("GET /api/v1/pos/offline-sales/{id}", apiMiddleware(handleGetOfflineSale))
	http.HandleFunc("POST /api/v1/pos/offline-sales/{id}/validate", apiMiddleware(handleValidateOfflineSale))
	http.HandleFunc("POST /api/v1/pos/offline-sales/{id}/reject", apiMiddleware(handleRejectOfflineSale))
	// Stage 30.7: read-only offer preview for the POS cart. Checkout
	// re-evaluates server-side regardless, so this never sets the price.
	http.HandleFunc("POST /api/v1/pos/offers/preview", apiMiddleware(handlePOSOffersPreview))
	// 215.10: an offer's item lists from a CSV of offer, list, code rows (?dry_run=1 previews).
	http.HandleFunc("POST /api/v1/pos/offers/item-lists", apiMiddleware(handleOfferItemListImport))
	// Stage 47.2: the server-authoritative quote the till renders, and the
	// capability-gated price-override command that is the only way to deviate
	// from it. Checkout re-resolves the quote regardless of what either
	// returned, so neither can set a price on its own.
	http.HandleFunc("POST /api/v1/pos/quote", apiMiddleware(handlePOSQuote))
	// Stage 73.1.4: what a till redemption needs before the sale (handlers_pos_loyalty.go).
	http.HandleFunc("POST /api/v1/pos/loyalty/redemption/start", apiMiddleware(moduleGate("crm_loyalty", handleStartPOSRedemption)))
	http.HandleFunc("POST /api/v1/pos/loyalty/redemption/verify", apiMiddleware(moduleGate("crm_loyalty", handleVerifyPOSRedemption)))
	http.HandleFunc("GET /api/v1/pos/loyalty/redemption/status", apiMiddleware(moduleGate("crm_loyalty", handlePOSRedemptionStatus)))
	http.HandleFunc("GET /api/v1/pos/customer-context", apiMiddleware(handlePOSCustomerContext)) // Stage 73.3.2
	http.HandleFunc("GET /api/v1/pos/bought-together", apiMiddleware(handlePOSBoughtTogether))   // 496.10
	// Stage 73.2.7: till cash movements, handover, the drawer (handlers_pos_cash.go).
	http.HandleFunc("POST /api/v1/pos/session/cash-movement", apiMiddleware(commandKeyed("pos.cash.movement", handlePOSCashMovement))) // 495.25
	http.HandleFunc("POST /api/v1/pos/session/takeover", apiMiddleware(handlePOSSessionTakeover))
	http.HandleFunc("GET /api/v1/pos/session/summary", apiMiddleware(handlePOSSessionSummary))
	// Stage 73.2.5: hold and resume a bill (handlers_pos_held.go).
	http.HandleFunc("POST /api/v1/pos/held-bills", apiMiddleware(handleHoldPOSBill))
	http.HandleFunc("GET /api/v1/pos/held-bills", apiMiddleware(handleListHeldPOSBills))
	http.HandleFunc("POST /api/v1/pos/held-bills/{id}/{action}", apiMiddleware(handleHeldPOSBillAction))
	// Stage 73.2.6: exchange at the till (handlers_pos_held.go).
	http.HandleFunc("POST /api/v1/pos/exchange/start", apiMiddleware(moduleGate("oms", handleStartPOSExchange)))
	// Stage 130.9: cancel today's posted bill (handlers_pos_held.go).
	http.HandleFunc("POST /api/v1/pos/bills/{id}/cancel", apiMiddleware(moduleGate("oms", handleCancelPOSBill)))
	// Ask 476.2: correct a saved bill's payment and salesman (handlers_pos_held.go).
	http.HandleFunc("GET /api/v1/pos/bills/{id}/correction", apiMiddleware(handlePOSBillCorrection))
	http.HandleFunc("POST /api/v1/pos/bills/{id}/correct", apiMiddleware(commandKeyed("pos.bill.correct", handleCorrectPOSBill)))
	// Stage 73.2.11: manual point adjustments (handlers_loyalty_admin.go).
	http.HandleFunc("/api/v1/loyalty/adjustments", apiMiddleware(moduleGate("crm_loyalty", handleLoyaltyAdjustments)))
	// Stage 146.2.6: points transfer between customers (handlers_loyalty_admin.go).
	http.HandleFunc("/api/v1/loyalty/transfers", apiMiddleware(moduleGate("crm_loyalty", handleLoyaltyTransfers)))
	http.HandleFunc("POST /api/v1/loyalty/transfers/{id}/confirm", apiMiddleware(moduleGate("crm_loyalty", handleLoyaltyTransferConfirm)))
	// Stage 55.17: vouchers and campaigns in words, for the Loyalty screen.
	http.HandleFunc("GET /api/v1/loyalty/vouchers", apiMiddleware(moduleGate("crm_loyalty", handleLoyaltyVoucherOverview)))
	http.HandleFunc("GET /api/v1/loyalty/campaigns", apiMiddleware(moduleGate("crm_loyalty", handleLoyaltyCampaignOverview)))
	http.HandleFunc("POST /api/v1/loyalty/coupons/generate", apiMiddleware(moduleGate("crm_loyalty", handleCouponGenerate)))
	http.HandleFunc("GET /api/v1/loyalty/coupons/{id}/slip", apiMiddleware(moduleGate("crm_loyalty", handleCouponSlip)))
	http.HandleFunc("POST /api/v1/loyalty/coupons/export", apiMiddleware(moduleGate("crm_loyalty", handleCouponExport)))
	http.HandleFunc("POST /api/v1/pos/price-override", apiMiddleware(handlePOSPriceOverride))
	// Stage 47.3.3: the two ends of a payment-provider round trip. The
	// authorization is raised by /checkout itself with authorize_only, so
	// pricing, approval and idempotency stay on one code path.
	http.HandleFunc("POST /api/v1/pos/payment/confirm", apiMiddleware(handlePOSPaymentConfirm))
	http.HandleFunc("POST /api/v1/pos/payment/void", apiMiddleware(handlePOSPaymentVoid))
	// Stage 72.6 / 72.8 (item & material master): consumption entry, gift cards
	// as stored value (handlers_item_master.go).
	http.HandleFunc("POST /api/v1/inventory/consumption", apiMiddleware(moduleGate("inventory", handlePostConsumptionEntry)))
	http.HandleFunc("GET /api/v1/inventory/consumption/book", apiMiddleware(moduleGate("inventory", handleConsumptionBookStock)))
	// Stage 89: the Item master asked once - org defaults, kinds of item, where
	// each field is asked, attributes per type (handlers_item_setup.go).
	http.HandleFunc("GET /api/v1/inventory/item-setup", apiMiddleware(handleGetItemSetup))
	http.HandleFunc("PUT /api/v1/inventory/item-setup/fields", apiMiddleware(handleSaveItemFieldRules))
	http.HandleFunc("POST /api/v1/inventory/item-setup/fields/list", apiMiddleware(handleCreateItemFieldList))
	http.HandleFunc("GET /api/v1/inventory/item-attributes", apiMiddleware(handleGetItemAttributes))
	http.HandleFunc("GET /api/v1/inventory/attribute-map/suggest", apiMiddleware(handleSuggestAttributeMap))
	http.HandleFunc("POST /api/v1/inventory/attribute-value", apiMiddleware(handleAddItemAttributeValue))
	http.HandleFunc("POST /api/v1/inventory/treatment-correction/preview", apiMiddleware(handleTreatmentCorrectionPreview))
	http.HandleFunc("POST /api/v1/inventory/treatment-correction/apply", apiMiddleware(handleTreatmentCorrectionApply))
	http.HandleFunc("POST /api/v1/pos/gift-card/issue", apiMiddleware(commandKeyed("pos.gift_card.issue", handleIssueGiftCard)))
	http.HandleFunc("POST /api/v1/pos/gift-card/balance", apiMiddleware(handleGiftCardBalance))
	http.HandleFunc("POST /api/v1/stored-value/cards", apiMiddleware(handleRegisterGiftCards))
	http.HandleFunc("POST /api/v1/stored-value/cards/action", apiMiddleware(handleGiftCardAction))
	http.HandleFunc("GET /api/v1/finance/trial-balance", apiMiddleware(handleTrialBalance))
	http.HandleFunc("GET /api/v1/finance/auditor-pack", apiMiddleware(handleAuditorPack)) // 340.7
	http.HandleFunc("GET /api/v1/finance/periods", apiMiddleware(handleAccountingPeriods))
	http.HandleFunc("POST /api/v1/finance/periods", apiMiddleware(handleAccountingPeriods))
	http.HandleFunc("POST /api/v1/finance/periods/{id}/close", apiMiddleware(handleCloseAccountingPeriod))
	http.HandleFunc("POST /api/v1/finance/periods/{id}/hold", apiMiddleware(handleHoldAccountingPeriod))
	http.HandleFunc("POST /api/v1/finance/periods/{id}/release", apiMiddleware(handleReleaseAccountingPeriod))
	http.HandleFunc("GET /api/v1/finance/gstr1-filed", apiMiddleware(handleGSTR1FiledMonths))
	http.HandleFunc("POST /api/v1/finance/gstr1-filed/{month}", apiMiddleware(handleGSTR1MarkFiled))
	http.HandleFunc("POST /api/v1/finance/gstr1-filed/{month}/unmark", apiMiddleware(handleGSTR1Unmark))
	http.HandleFunc("GET /api/v1/finance/set-off/suggestions", apiMiddleware(handleSetOffSuggestions))
	http.HandleFunc("GET /api/v1/finance/set-off/pairs/{id}/balances", apiMiddleware(handleSetOffBalances))
	http.HandleFunc("GET /api/v1/finance/set-off/{id}/statement", apiMiddleware(handleSetOffStatement))
	http.HandleFunc("POST /api/v1/finance/set-off/{id}/reverse", apiMiddleware(handleSetOffReverse))
	http.HandleFunc("GET /api/v1/finance/periods/{id}/close-checklist", apiMiddleware(handlePeriodCloseChecklist))
	// Stage 73.1.10 close tasks + controlled reopen, 73.2.16 bank workbench
	// (handlers_finance_close.go).
	http.HandleFunc("GET /api/v1/finance/periods/{id}/close-board", apiMiddleware(handlePeriodCloseBoard))
	http.HandleFunc("POST /api/v1/finance/periods/{id}/close-tasks/{task}/{action}", apiMiddleware(handlePeriodCloseTaskAction))
	http.HandleFunc("POST /api/v1/finance/periods/{id}/reopen-request", apiMiddleware(handlePeriodReopenRequest))
	http.HandleFunc("POST /api/v1/finance/period-reopen/{request}/apply", apiMiddleware(handlePeriodReopenApply))
	// 340.4: the system checks the tasks and sends one close request; apply retries an approved one.
	http.HandleFunc("POST /api/v1/finance/periods/{id}/close-request", apiMiddleware(handlePeriodCloseRequest))
	http.HandleFunc("POST /api/v1/finance/period-close/{request}/apply", apiMiddleware(handlePeriodCloseApply))
	http.HandleFunc("GET /api/v1/finance/bank-reconciliation/workbench", apiMiddleware(handleBankReconWorkbench))
	http.HandleFunc("GET /api/v1/finance/bank-reconciliation/lines/{id}/candidates", apiMiddleware(handleBankLineCandidates))
	http.HandleFunc("POST /api/v1/finance/bank-reconciliation/lines/{id}/{action}", apiMiddleware(handleBankLineAction))
	http.HandleFunc("POST /api/v1/finance/bank-reconciliation/rule-match", apiMiddleware(handleBankRuleMatch))
	http.HandleFunc("POST /api/v1/finance/bank-statement/import", apiMiddleware(handleBankStatementImport))

	// Finance Maturity (Stage 20 Track B.3): bank reconciliation, payment
	// proposals/batch, TDS-aware vendor payment, debit/credit notes,
	// SalesInvoice post/settle (the AR side Receivables Ageing reads).
	http.HandleFunc("POST /api/v1/finance/bank-reconcile", apiMiddleware(handleBankReconcile))
	http.HandleFunc("POST /api/v1/finance/reconciliation/exceptions", apiMiddleware(handleReconciliationException))
	http.HandleFunc("POST /api/v1/finance/payment-proposal", apiMiddleware(handlePaymentProposal))
	http.HandleFunc("POST /api/v1/finance/payment-proposal/{id}/execute", apiMiddleware(commandKeyed("finance.payment_proposal.execute", handleExecutePaymentProposal)))
	// Stage 26.6.5: bank-file generation + duplicate-UTR check for an
	// Executed proposal.
	http.HandleFunc("GET /api/v1/finance/payment-proposal/{id}/payment-file", apiMiddleware(handleGeneratePaymentFile))
	http.HandleFunc("POST /api/v1/finance/payment-proposal/{id}/record-utr", apiMiddleware(handleRecordPaymentUTR))
	http.HandleFunc("POST /api/v1/finance/payment-proposal/{id}/bank-response", apiMiddleware(handlePaymentBankResponse))
	http.HandleFunc("GET /api/v1/finance/payment-proposal/{id}/utrs", apiMiddleware(handleListPaymentUTRs))
	// 340.8: TDS due list, deposit and challan, and the vendors' Form 131 certificates.
	http.HandleFunc("GET /api/v1/finance/tds/due", apiMiddleware(handleTDSDue))
	http.HandleFunc("POST /api/v1/finance/tds/deposit", apiMiddleware(handleCreateTDSDeposit))
	http.HandleFunc("POST /api/v1/finance/tds/deposit/{id}/challan", apiMiddleware(handleRecordTDSChallan))
	http.HandleFunc("GET /api/v1/finance/tds/certificates", apiMiddleware(handleTDSCertificates))
	http.HandleFunc("POST /api/v1/finance/tds/certificates", apiMiddleware(handleOpenTDSCertificate))
	http.HandleFunc("POST /api/v1/finance/tds/certificates/{id}/received", apiMiddleware(handleTDSCertificateReceived))
	http.HandleFunc("POST /api/v1/procurement/vendor-invoice/pay-with-tds", apiMiddleware(moduleGate("procurement", handlePayVendorInvoiceWithTDS)))
	http.HandleFunc("POST /api/v1/finance/debit-note/{id}/post", apiMiddleware(handlePostDebitNote))
	http.HandleFunc("POST /api/v1/finance/credit-note/{id}/post", apiMiddleware(handlePostCreditNote))
	http.HandleFunc("POST /api/v1/finance/sales-invoice/{id}/post", apiMiddleware(handlePostSalesInvoice))
	http.HandleFunc("POST /api/v1/finance/sales-invoice/{id}/settle", apiMiddleware(handleSettleSalesInvoice))
	http.HandleFunc("POST /api/v1/finance/sales-invoice/{id}/write-off", apiMiddleware(handleSalesInvoiceWriteOff)) // 340.19
	// 340.10: opening balances from Tally - preview, send for approval, where it stands.
	http.HandleFunc("POST /api/v1/finance/tally-opening/preview", apiMiddleware(handleTallyOpeningPreview))
	http.HandleFunc("POST /api/v1/finance/tally-opening/send", apiMiddleware(handleTallyOpeningSend))
	http.HandleFunc("GET /api/v1/finance/tally-opening", apiMiddleware(handleTallyOpeningStatus))
	// 185.3: a Razorpay payment link for what the invoice owes; its keys; its public webhook.
	http.HandleFunc("POST /api/v1/finance/sales-invoice/{id}/payment-link", apiMiddleware(handleSalesInvoicePaymentLink))
	http.HandleFunc("GET /api/v1/razorpay/credentials", apiMiddleware(handleGetRazorpayCredentials))
	http.HandleFunc("POST /api/v1/razorpay/credentials", apiMiddleware(handleRazorpayCredentials))
	http.HandleFunc("POST /api/v1/integration/razorpay/webhook", apiMiddleware(inboundWebhookGate(handleRazorpayWebhook)))
	// 50.12 (ask 193, ADR-009): the platform's SaaS subscription - Razorpay subscription webhook, impact preview, plans, usage and cost.
	http.HandleFunc("POST /api/v1/integration/razorpay/subscription-webhook", apiMiddleware(inboundWebhookGate(handleSaaSSubscriptionWebhook)))
	http.HandleFunc("POST /api/v1/admin/tenant/package/impact", apiMiddleware(handlePackageImpact))
	http.HandleFunc("GET /api/v1/saas/subscription", apiMiddleware(handleMySubscription))
	http.HandleFunc("GET /api/v1/admin/saas/plan", apiMiddleware(handleSaaSPlans))
	http.HandleFunc("POST /api/v1/admin/saas/plan", apiMiddleware(handleSaaSPlans))
	http.HandleFunc("POST /api/v1/admin/saas/subscribe", apiMiddleware(handleSaaSSubscribe))
	http.HandleFunc("POST /api/v1/admin/saas/reconcile", apiMiddleware(handleSaaSReconcile))
	http.HandleFunc("GET /api/v1/admin/saas/costs", apiMiddleware(handleSaaSCosts))
	// 140.12.5 / 140.12.6: back-office receipts across invoices, TDS, bank, on account.
	http.HandleFunc("GET /api/v1/finance/receipts", apiMiddleware(handleCustomerReceipts))
	http.HandleFunc("POST /api/v1/finance/receipts", apiMiddleware(handleCustomerReceipts))
	http.HandleFunc("GET /api/v1/finance/receipts/open-items", apiMiddleware(handleCustomerOpenItems))
	http.HandleFunc("POST /api/v1/finance/sales-invoice/{id}/cancel", apiMiddleware(handleCancelSalesInvoice))                  // 140.12.8
	http.HandleFunc("POST /api/v1/finance/acquirer-settlements/match", apiMiddleware(handleMatchAcquirerSettlements))           // 140.12.12
	http.HandleFunc("POST /api/v1/pim/channels/{code}/apply-pack", apiMiddleware(moduleGate("pim", handlePIMApplyChannelPack))) // 140.12.22
	http.HandleFunc("GET /api/v1/crm/readiness", apiMiddleware(moduleGate("crm_loyalty", handleCRMReadiness)))                  // 140.12.26
	http.HandleFunc("POST /api/v1/crm/senders/{id}/test", apiMiddleware(moduleGate("crm_loyalty", handleCRMSenderTest)))        // 140.12.26
	http.HandleFunc("GET /api/v1/crm/sender-presets", apiMiddleware(moduleGate("crm_loyalty", handleCRMSenderPresets)))         // 140.12.26
	// 486.1 / 486.2: Meta ad accounts (handlers_crm_meta_ads.go), administrator-only.
	http.HandleFunc("/api/v1/crm/meta-ads/accounts", apiMiddleware(moduleGate("crm_loyalty", handleMetaAdAccounts)))
	http.HandleFunc("/api/v1/crm/meta-ads/accounts/{id}", apiMiddleware(moduleGate("crm_loyalty", handleMetaAdAccounts)))
	http.HandleFunc("POST /api/v1/crm/meta-ads/accounts/{id}/test", apiMiddleware(moduleGate("crm_loyalty", handleMetaAdAccountTest)))
	http.HandleFunc("POST /api/v1/crm/meta-ads/accounts/{id}/pull", apiMiddleware(moduleGate("crm_loyalty", handleMetaAdAccountPull)))
	http.HandleFunc("/api/v1/crm/hooks/meta-leads", apiMiddleware(inboundWebhookGate(moduleGate("crm_loyalty", handleCRMHookMetaLeads)))) // 486.4

	// Stage 37.1.4/37.1.5 - FX revaluation and the presentation-currency trial
	// balance. GET previews the revaluation and POST commits it; the split is
	// the verb, not a flag, so a preview can never post. The three 37.1.5
	// reports need no route - they are registered ReportDefinitions and the
	// generic report catalog already serves and exports them.
	http.HandleFunc("GET /api/v1/finance/fx-revaluation", apiMiddleware(handleFXRevaluation))
	http.HandleFunc("POST /api/v1/finance/fx-revaluation", apiMiddleware(handleFXRevaluation))
	http.HandleFunc("GET /api/v1/finance/trial-balance/presentation", apiMiddleware(handleTrialBalancePresentationCurrency))

	// Journal Voucher (Stage 26.6.4) - manual GL entries, reversal,
	// recurring templates. Submit-for-approval/approve/reject reuse the
	// generic /api/v1/approval/submit|decide endpoints below (doctype
	// "JournalVoucher") - no new endpoint needed for that part.
	http.HandleFunc("POST /api/v1/finance/journal-voucher", apiMiddleware(commandKeyed("finance.journal_voucher.create", handleCreateJournalVoucher)))
	http.HandleFunc("POST /api/v1/finance/journal-voucher/{id}/reverse", apiMiddleware(handleReverseJournalVoucher))
	http.HandleFunc("POST /api/v1/finance/journal-voucher/{id}/retry-post", apiMiddleware(handleRetryPostJournalVoucher))
	http.HandleFunc("POST /api/v1/finance/journal-voucher/recurring", apiMiddleware(handleCreateRecurringJournalTemplate))

	// Multi-entity & intercompany (Stage 37.2.2). Submit-for-approval/
	// approve/reject reuse the generic /api/v1/approval/submit|decide
	// endpoints below (doctype "IntercompanyTransaction") - no new endpoint
	// needed for that part. The three new reports (entity-trial-balance,
	// intercompany-reconciliation, consolidated-trial-balance) need no
	// route either - they are registered ReportDefinitions served by the
	// generic report catalog, the same posture 37.1.5 already took.
	http.HandleFunc("POST /api/v1/finance/intercompany-transaction", apiMiddleware(handleCreateIntercompanyTransaction))
	http.HandleFunc("POST /api/v1/finance/intercompany-transaction/{id}/retry-post", apiMiddleware(handleRetryPostIntercompanyTransaction))

	// Costing & valuation (Stage 37.3.2). The inventory-valuation report
	// needs no route - it is a registered ReportDefinition served by the
	// generic report catalog.
	http.HandleFunc("POST /api/v1/finance/landed-cost-voucher", apiMiddleware(handleCreateLandedCostVoucher))
	http.HandleFunc("POST /api/v1/finance/landed-cost-voucher/{id}/apply", apiMiddleware(handleApplyLandedCostVoucher))
	http.HandleFunc("POST /api/v1/finance/charge-entries/bill", apiMiddleware(handleBillChargeEntries))

	// Service management (Stage 37.8). ServiceContract is read/list/create
	// via the generic doc API - only ServiceTicket's dedicated lifecycle
	// actions need routes. The SLA breach report needs no route either - a
	// registered ReportDefinition served by the generic report catalog.
	// Stage 55.18: the read-only service desk, contract coverage and project ledger.
	http.HandleFunc("GET /api/v1/service/desk", apiMiddleware(moduleGate("service", handleServiceDesk)))
	http.HandleFunc("GET /api/v1/service/contracts/{id}", apiMiddleware(moduleGate("service", handleServiceContractView)))
	http.HandleFunc("GET /api/v1/projects/{id}/ledger", apiMiddleware(moduleGate("finance", handleProjectLedger)))
	http.HandleFunc("POST /api/v1/service/ticket", apiMiddleware(moduleGate("service", handleCreateServiceTicket)))
	http.HandleFunc("POST /api/v1/service/ticket/{id}/assign", apiMiddleware(moduleGate("service", handleAssignServiceTicket)))
	http.HandleFunc("POST /api/v1/service/ticket/{id}/start", apiMiddleware(moduleGate("service", handleStartServiceTicket)))
	http.HandleFunc("POST /api/v1/service/ticket/{id}/resolve", apiMiddleware(moduleGate("service", handleResolveServiceTicket)))
	http.HandleFunc("POST /api/v1/service/ticket/{id}/close", apiMiddleware(moduleGate("service", handleCloseServiceTicket)))
	http.HandleFunc("POST /api/v1/service/ticket/{id}/cancel", apiMiddleware(moduleGate("service", handleCancelServiceTicket)))

	// Quality & maintenance (Stage 37.9). InspectionPlan/MaintenanceSchedule
	// are read/list/create via the generic doc API - only lifecycle actions
	// need routes here.
	http.HandleFunc("POST /api/v1/quality/coa", apiMiddleware(moduleGate("quality", handleCreateCertificateOfAnalysis)))
	http.HandleFunc("POST /api/v1/quality/coa/{id}/release", apiMiddleware(moduleGate("quality", handleReleaseCertificateOfAnalysis)))
	http.HandleFunc("POST /api/v1/quality/coa/{id}/reject", apiMiddleware(moduleGate("quality", handleRejectCertificateOfAnalysis)))
	http.HandleFunc("POST /api/v1/quality/ncr", apiMiddleware(moduleGate("quality", handleCreateNonConformanceReport)))
	http.HandleFunc("POST /api/v1/quality/ncr/{id}/investigate", apiMiddleware(moduleGate("quality", handleInvestigateNonConformanceReport)))
	http.HandleFunc("POST /api/v1/quality/ncr/{id}/plan-corrective-action", apiMiddleware(moduleGate("quality", handlePlanCorrectiveAction)))
	http.HandleFunc("POST /api/v1/quality/ncr/{id}/close", apiMiddleware(moduleGate("quality", handleCloseNonConformanceReport)))
	http.HandleFunc("POST /api/v1/quality/scar", apiMiddleware(moduleGate("quality", handleOpenSCAR)))
	http.HandleFunc("POST /api/v1/quality/scar/{id}/step", apiMiddleware(moduleGate("quality", handleAdvanceSCAR)))
	http.HandleFunc("GET /api/v1/quality/aql-plan", apiMiddleware(moduleGate("quality", handleAQLPlan)))
	http.HandleFunc("POST /api/v1/quality/maintenance-order/{id}/start", apiMiddleware(moduleGate("quality", handleStartMaintenanceOrder)))
	http.HandleFunc("POST /api/v1/quality/maintenance-order/{id}/complete", apiMiddleware(moduleGate("quality", handleCompleteMaintenanceOrder)))
	http.HandleFunc("POST /api/v1/quality/maintenance-order/{id}/cancel", apiMiddleware(moduleGate("quality", handleCancelMaintenanceOrder)))
	// Stage 55.13: source-linked inspections and their disposition; Draft maintenance orders scheduled.
	http.HandleFunc("POST /api/v1/quality/inspection", apiMiddleware(moduleGate("quality", handleRecordQualityInspection)))
	http.HandleFunc("POST /api/v1/quality/inspection/{id}/dispose", apiMiddleware(moduleGate("quality", handleDisposeQualityInspection)))
	http.HandleFunc("POST /api/v1/quality/maintenance-order/{id}/schedule", apiMiddleware(moduleGate("quality", handleScheduleMaintenanceOrder)))
	http.HandleFunc("POST /api/v1/quality/maintenance-order", apiMiddleware(moduleGate("quality", handleCreateMaintenanceOrder)))

	// Approval / Workflow Engine (maker-checker)
	http.HandleFunc("POST /api/v1/approval/submit", apiMiddleware(handleSubmitApproval))
	http.HandleFunc("POST /api/v1/approval/decide", apiMiddleware(handleDecideApproval))
	http.HandleFunc("POST /api/v1/approval/bulk-decide", apiMiddleware(handleBulkDecideApproval))
	http.HandleFunc("POST /api/v1/approval/decide-batch", apiMiddleware(commandKeyed("approval.decide.batch", handleDecideApprovalBatch))) // 340.1
	http.HandleFunc("GET /api/v1/approval/log", apiMiddleware(handleApprovalLog))
	http.HandleFunc("GET /api/v1/finance/dry-run", apiMiddleware(handleFinanceDryRun)) // 340.16
	http.HandleFunc("GET /api/v1/approval/pending", apiMiddleware(handleListPendingApprovals))
	// Stage 73.3.3: one task inbox (approvals + OMS queues + PIM My work).
	http.HandleFunc("GET /api/v1/inbox", apiMiddleware(handleTaskInbox))
	http.HandleFunc("/api/v1/approval/rules", apiMiddleware(handleApprovalRules))

	// GST / Tax Engine
	http.HandleFunc("POST /api/v1/gst/calculate", apiMiddleware(handleCalculateGST))

	// Report Catalog (Stage 14.1: module-gated - "reports")
	http.HandleFunc("GET /api/v1/reports/current-stock", apiMiddleware(moduleGate("reports", handleCurrentStockReport)))
	http.HandleFunc("GET /api/v1/reports/sales-register", apiMiddleware(moduleGate("reports", handleSalesRegisterReport)))
	http.HandleFunc("GET /api/v1/reports/vendor-ledger", apiMiddleware(moduleGate("reports", handleVendorLedgerReport)))
	http.HandleFunc("GET /api/v1/reports/payables-ageing", apiMiddleware(moduleGate("reports", handlePayablesAgeingReport)))
	http.HandleFunc("GET /api/v1/reports/receivables-ageing", apiMiddleware(moduleGate("reports", handleReceivablesAgeingReport)))
	http.HandleFunc("GET /api/v1/reports/gst-return-summary", apiMiddleware(moduleGate("reports", handleGSTReturnSummary)))
	http.HandleFunc("GET /api/v1/reports/gstr1-json", apiMiddleware(moduleGate("reports", handleGSTR1JSON)))
	http.HandleFunc("POST /api/v1/gstr2b/import", apiMiddleware(moduleGate("reports", handleGSTR2BImport)))
	http.HandleFunc("POST /api/v1/gstr2b/reconcile", apiMiddleware(moduleGate("reports", handleGSTR2BReconcile)))
	http.HandleFunc("POST /api/v1/gstr2b/lines/{id}/decision", apiMiddleware(moduleGate("reports", handleGSTR2BDecision)))

	// Stage 75.2.9: e-invoice (IRN) - Tax Integration Settings and the IRN
	// Exception Workbench (handlers_einvoice.go).
	http.HandleFunc("GET /api/v1/einvoice/profiles", apiMiddleware(moduleGate("finance", handleListEInvoiceProfiles)))
	http.HandleFunc("POST /api/v1/einvoice/profiles", apiMiddleware(moduleGate("finance", handleSaveEInvoiceProfile)))
	http.HandleFunc("POST /api/v1/einvoice/profiles/{gstin}/test", apiMiddleware(moduleGate("finance", handleTestEInvoiceProfile)))
	http.HandleFunc("GET /api/v1/einvoice/documents", apiMiddleware(moduleGate("finance", handleListEInvoiceDocuments)))
	http.HandleFunc("GET /api/v1/einvoice/documents/{id}", apiMiddleware(moduleGate("finance", handleGetEInvoiceDocument)))
	http.HandleFunc("POST /api/v1/einvoice/documents/{id}/{action}", apiMiddleware(moduleGate("finance", commandKeyed("einvoice.document.action", handleEInvoiceDocumentAction))))
	http.HandleFunc("GET /api/v1/einvoice/badges/{doctype}", apiMiddleware(handleEInvoiceBadges))
	http.HandleFunc("GET /api/v1/einvoice/reconciliation", apiMiddleware(moduleGate("finance", handleEInvoiceReconciliation)))
	http.HandleFunc("POST /api/v1/einvoice/run", apiMiddleware(moduleGate("finance", handleRunEInvoiceWorker)))

	// Report Engine framework (Stage 20 Track B.4): generic catalog/run/
	// drill-down/async-export, on top of the same reports above and new
	// catalog additions (engines/report_definitions.go).
	http.HandleFunc("GET /api/v1/reports/catalog", apiMiddleware(moduleGate("reports", handleReportCatalog)))
	http.HandleFunc("GET /api/v1/reports/ask", apiMiddleware(moduleGate("reports", handleReportAsk)))                     // 348.1
	http.HandleFunc("GET /api/v1/reports/ask/words", apiMiddleware(moduleGate("reports", handleListAskWords)))            // 474.7
	http.HandleFunc("POST /api/v1/reports/ask/words", apiMiddleware(moduleGate("reports", handleSaveAskWord)))            // 474.7
	http.HandleFunc("DELETE /api/v1/reports/ask/words/{word}", apiMiddleware(moduleGate("reports", handleDeleteAskWord))) // 474.7
	http.HandleFunc("GET /api/v1/reports/run/{id}", apiMiddleware(moduleGate("reports", handleRunReport)))
	http.HandleFunc("GET /api/v1/reports/drilldown/{id}", apiMiddleware(moduleGate("reports", handleReportDrillDown)))
	http.HandleFunc("POST /api/v1/reports/export", apiMiddleware(moduleGate("reports", handleCreateReportExport)))
	http.HandleFunc("GET /api/v1/reports/export/{id}", apiMiddleware(moduleGate("reports", handleGetReportExport)))
	// Stage 55.20: the requester's own exports, and cancelling a Pending one.
	http.HandleFunc("GET /api/v1/reports/exports", apiMiddleware(moduleGate("reports", handleListMyReportExports)))
	http.HandleFunc("POST /api/v1/reports/export/{id}/cancel", apiMiddleware(moduleGate("reports", handleCancelReportExport)))
	// Stage 55.20: schedules and digests (pause / resume / run), and a report's recent runs.
	http.HandleFunc("GET /api/v1/reports/schedules", apiMiddleware(moduleGate("reports", handleListReportSchedules)))
	http.HandleFunc("POST /api/v1/reports/schedules/{kind}/{id}/{action}", apiMiddleware(moduleGate("reports", handleReportScheduleAction)))
	http.HandleFunc("GET /api/v1/reports/runs/{id}", apiMiddleware(moduleGate("reports", handleRecentReportRuns)))

	// Stage 37.11: role dashboards - savable layouts on top of the report
	// engine above. DashboardDigest needs no route here - it is a plain
	// registered doctype the generic doc API already handles.
	http.HandleFunc("GET /api/v1/dashboards/layouts", apiMiddleware(moduleGate("reports", handleDashboardLayouts)))
	http.HandleFunc("POST /api/v1/dashboards/layouts", apiMiddleware(moduleGate("reports", handleDashboardLayouts)))
	http.HandleFunc("DELETE /api/v1/dashboards/layouts/{id}", apiMiddleware(moduleGate("reports", handleDeleteDashboardLayout)))
	// Stage 100: custom dashboards - datasets, queries, saved dashboards.
	http.HandleFunc("GET /api/v1/dashboards/datasets", apiMiddleware(moduleGate("reports", handleDashboardDatasets)))
	http.HandleFunc("POST /api/v1/dashboards/query", apiMiddleware(moduleGate("reports", handleDashboardQuery)))
	http.HandleFunc("POST /api/v1/dashboards/export", apiMiddleware(moduleGate("reports", handleDashboardExport)))
	http.HandleFunc("GET /api/v1/dashboards/custom", apiMiddleware(moduleGate("reports", handleCustomDashboards)))
	http.HandleFunc("POST /api/v1/dashboards/custom", apiMiddleware(moduleGate("reports", handleCustomDashboards)))
	http.HandleFunc("GET /api/v1/dashboards/custom/{id}", apiMiddleware(moduleGate("reports", handleCustomDashboard)))
	http.HandleFunc("DELETE /api/v1/dashboards/custom/{id}", apiMiddleware(moduleGate("reports", handleCustomDashboard)))
	http.HandleFunc("POST /api/v1/dashboards/custom/{id}/copy", apiMiddleware(moduleGate("reports", handleCopyCustomDashboard)))
	http.HandleFunc("POST /api/v1/dashboards/custom/{id}/digest", apiMiddleware(moduleGate("reports", handleScheduleDashboardDigest)))
	http.HandleFunc("GET /api/v1/dashboards/home", apiMiddleware(moduleGate("reports", handleHomeDashboard)))

	// RFQ / Vendor Quote / Quote Comparison (Stage 14.1: module-gated - "rfq")
	http.HandleFunc("GET /api/v1/rfq/quotes", apiMiddleware(moduleGate("rfq", handleGetVendorQuotesForRFQ)))
	http.HandleFunc("POST /api/v1/rfq/select-quote", apiMiddleware(moduleGate("rfq", handleSelectWinningQuote)))
	// Stage 73.2.1-73.2.3: RFQ lines and invitations, comparable quotes, award -> PO once.
	http.HandleFunc("POST /api/v1/rfq/save", apiMiddleware(moduleGate("rfq", handleSaveRFQ)))
	http.HandleFunc("POST /api/v1/rfq/{id}/invite", apiMiddleware(moduleGate("rfq", handleInviteRFQVendors)))
	http.HandleFunc("POST /api/v1/rfq/{id}/decline", apiMiddleware(moduleGate("rfq", handleDeclineRFQ)))
	http.HandleFunc("POST /api/v1/rfq/{id}/quote", apiMiddleware(moduleGate("rfq", handleRecordVendorQuote)))
	http.HandleFunc("GET /api/v1/rfq/{id}/comparison", apiMiddleware(moduleGate("rfq", handleRFQComparison)))
	http.HandleFunc("POST /api/v1/rfq/{id}/award", apiMiddleware(moduleGate("rfq", handleAwardRFQ)))

	// Sticker / Barcode Printing (Stage 14.1: module-gated - "stickers")
	http.HandleFunc("POST /api/v1/stickers/print", apiMiddleware(moduleGate("stickers", handlePrintStickers)))
	http.HandleFunc("GET /api/v1/stickers/history", apiMiddleware(moduleGate("stickers", handlePrintHistory)))
	// Stage 52: read-only preview of a GRN/Transfer Order's sticker lines
	// (category + resolved template per line) before a bulk print is run.
	http.HandleFunc("GET /api/v1/stickers/preview", apiMiddleware(moduleGate("stickers", handlePreviewStickers)))
	// 134.1b: the Document list for roles that print stickers but cannot read receipts.
	http.HandleFunc("GET /api/v1/stickers/documents", apiMiddleware(moduleGate("stickers", handleStickerSourceDocs)))

	// Silent printing through the local print agent (Stage 31.1). Shares the "stickers" module key
	// with the routes above because the Printer Master these all resolve
	// against is already mapped to it - a new key would 403 every existing
	// tenant until their plan was edited.
	http.HandleFunc("GET /api/v1/print/agent/certificate", apiMiddleware(moduleGate("stickers", handleAgentCertificate)))
	http.HandleFunc("POST /api/v1/print/agent/sign", apiMiddleware(moduleGate("stickers", handleAgentSign)))
	http.HandleFunc("GET /api/v1/print/agent/printers", apiMiddleware(moduleGate("stickers", handleAgentPrinters)))
	http.HandleFunc("GET /api/v1/print/agent/assignments", apiMiddleware(moduleGate("stickers", handleAgentPrinterChoices)))
	http.HandleFunc("POST /api/v1/print/agent/assignments", apiMiddleware(moduleGate("stickers", handleAgentPrinterChoices)))
	http.HandleFunc("POST /api/v1/print/agent/payload", apiMiddleware(moduleGate("stickers", handleAgentPrintPayload)))
	http.HandleFunc("GET /api/v1/print/agent/log", apiMiddleware(moduleGate("stickers", handleAgentPrintLog)))
	http.HandleFunc("POST /api/v1/print/agent/log", apiMiddleware(moduleGate("stickers", handleAgentPrintLog)))
	// The same handlers under the path used before ask 263: a page loaded before
	// a deploy calls these until it is reloaded.
	http.HandleFunc("GET /api/v1/print/qz/certificate", apiMiddleware(moduleGate("stickers", handleAgentCertificate)))
	http.HandleFunc("POST /api/v1/print/qz/sign", apiMiddleware(moduleGate("stickers", handleAgentSign)))
	http.HandleFunc("GET /api/v1/print/qz/printers", apiMiddleware(moduleGate("stickers", handleAgentPrinters)))
	http.HandleFunc("GET /api/v1/print/qz/assignments", apiMiddleware(moduleGate("stickers", handleAgentPrinterChoices)))
	http.HandleFunc("POST /api/v1/print/qz/assignments", apiMiddleware(moduleGate("stickers", handleAgentPrinterChoices)))
	http.HandleFunc("POST /api/v1/print/qz/payload", apiMiddleware(moduleGate("stickers", handleAgentPrintPayload)))
	http.HandleFunc("GET /api/v1/print/qz/log", apiMiddleware(moduleGate("stickers", handleAgentPrintLog)))
	http.HandleFunc("POST /api/v1/print/qz/log", apiMiddleware(moduleGate("stickers", handleAgentPrintLog)))

	// HR Foundation (Stage 14.1: module-gated - "hr")
	http.HandleFunc("GET /api/v1/hr/payroll-export", apiMiddleware(moduleGate("hr", handlePayrollExport)))

	// HR/Payroll Maturity Sprint (Stage 26.8, module-gated - "hr")
	http.HandleFunc("GET /api/v1/hr/salary-components", apiMiddleware(moduleGate("hr", handleSalaryComponentsPreview)))
	http.HandleFunc("POST /api/v1/hr/run-payroll", apiMiddleware(moduleGate("hr", commandKeyed("hr.payroll.run", handleRunPayroll))))
	http.HandleFunc("POST /api/v1/hr/post-payslip", apiMiddleware(moduleGate("hr", handlePostPayslip)))
	http.HandleFunc("POST /api/v1/hr/disburse-loan", apiMiddleware(moduleGate("hr", commandKeyed("hr.loan.disburse", handleDisburseEmployeeLoan))))
	// Ask 170 group F (170.22-170.25): calibration, ECR, Form 24Q, revision arrears
	http.HandleFunc("GET /api/v1/hr/appraisal-cycles/{id}/rating-spread", apiMiddleware(moduleGate("hr", handleAppraisalRatingSpread)))
	http.HandleFunc("POST /api/v1/hr/appraisals/{id}/calibrate", apiMiddleware(moduleGate("hr", handleCalibrateAppraisal)))
	http.HandleFunc("GET /api/v1/hr/pf-ecr", apiMiddleware(moduleGate("hr", handlePFECR)))
	http.HandleFunc("GET /api/v1/hr/form-24q", apiMiddleware(moduleGate("hr", handleForm24Q)))
	http.HandleFunc("GET /api/v1/hr/salary-revisions/{id}/arrears", apiMiddleware(moduleGate("hr", handleSalaryRevisionArrears)))
	http.HandleFunc("GET /api/v1/hr/my-employee", apiMiddleware(moduleGateAny([]string{"hr", "expenses"}, handleMyEmployeeRecord))) // 132.10 (m): Expenses reads it too
	http.HandleFunc("GET /api/v1/hr/leave-balance", apiMiddleware(moduleGate("hr", handleLeaveBalance)))                            // Stage 55.14
	// Stage 55.14 guided HR journeys (handlers_hr_journeys.go).
	http.HandleFunc("POST /api/v1/hr/onboarding/{id}/steps", apiMiddleware(moduleGate("hr", handleOnboardingStep)))
	http.HandleFunc("POST /api/v1/hr/onboarding/{id}/create-login", apiMiddleware(moduleGate("hr", handleCreateLoginFromOnboarding))) // 170.19
	http.HandleFunc("POST /api/v1/hr/job-offers/{id}/accept", apiMiddleware(moduleGate("hr", handleAcceptJobOffer)))                  // 170.18
	http.HandleFunc("GET /api/v1/hr/certificates-expiring", apiMiddleware(moduleGate("hr", handleExpiringCertificates)))              // 170.21
	http.HandleFunc("GET /api/v1/hr/people-analytics", apiMiddleware(moduleGate("hr", handlePeopleAnalytics)))                        // 170.27
	http.HandleFunc("GET /api/v1/hr/grievance-access", apiMiddleware(moduleGate("hr", handleGrievanceAccess)))

	// Fixed Asset Management (Stage 14.1: module-gated - "assets")
	http.HandleFunc("GET /api/v1/assets/register", apiMiddleware(moduleGate("assets", handleAssetRegister)))
	http.HandleFunc("GET /api/v1/assets/{id}/lifecycle", apiMiddleware(moduleGate("assets", handleAssetLifecycle))) // Stage 55.16
	http.HandleFunc("POST /api/v1/assets/capitalize", apiMiddleware(moduleGate("assets", handleCapitalizeAsset)))
	http.HandleFunc("POST /api/v1/assets/transfer", apiMiddleware(moduleGate("assets", handleTransferAsset)))
	http.HandleFunc("POST /api/v1/assets/dispose", apiMiddleware(moduleGate("assets", handleDisposeAsset)))
	http.HandleFunc("GET /api/v1/assets/{id}/disposal-preview", apiMiddleware(moduleGate("assets", handleAssetDisposalPreview))) // Stage 55.16 Batch D
	http.HandleFunc("POST /api/v1/assets/depreciation/run", apiMiddleware(moduleGate("assets", handleRunAssetDepreciation)))     // Stage 55.16 Batch D
	// Ask 170: leases, capital work in progress, impairment and revaluation.
	http.HandleFunc("POST /api/v1/assets/leases/{id}/activate", apiMiddleware(moduleGate("assets", handleLeaseActivate)))
	http.HandleFunc("POST /api/v1/assets/leases/run", apiMiddleware(moduleGate("assets", handleLeaseRunDue)))
	http.HandleFunc("POST /api/v1/assets/cwip/start", apiMiddleware(moduleGate("assets", handleAssetCWIPStart)))
	http.HandleFunc("POST /api/v1/assets/cwip/capitalize", apiMiddleware(moduleGate("assets", handleAssetCWIPCapitalize)))
	http.HandleFunc("GET /api/v1/assets/{id}/cwip", apiMiddleware(moduleGate("assets", handleAssetCWIPTotal)))
	http.HandleFunc("POST /api/v1/assets/adjust", apiMiddleware(moduleGate("assets", handleAssetAdjust)))

	// Expense Management (Stage 14.1: module-gated - "expenses")
	http.HandleFunc("POST /api/v1/expenses/verify", apiMiddleware(moduleGate("expenses", handleVerifyExpenseClaim)))
	http.HandleFunc("POST /api/v1/expenses/pay", apiMiddleware(moduleGate("expenses", handlePayExpenseClaim)))
	http.HandleFunc("POST /api/v1/expenses/advance/pay", apiMiddleware(moduleGate("expenses", handlePayEmployeeAdvance)))             // 170.30
	http.HandleFunc("POST /api/v1/projects/milestone/complete", apiMiddleware(moduleGate("finance", handleCompleteProjectMilestone))) // 170.32
	http.HandleFunc("POST /api/v1/projects/revenue/run", apiMiddleware(moduleGate("finance", handleRunProjectRevenue)))               // 170.33
	// Stage 55.15b: document attachments (expense receipts first). Module and
	// document access are checked per doctype inside (handlers_attachments.go).
	http.HandleFunc("POST /api/v1/attachments/{doctype}/{id}", apiMiddleware(handleAddAttachment))
	http.HandleFunc("GET /api/v1/attachments/{doctype}/{id}", apiMiddleware(handleListAttachments))
	http.HandleFunc("GET /api/v1/attachments/{doctype}", apiMiddleware(handleAttachmentCounts))
	http.HandleFunc("GET /api/v1/attachments/file/{attachmentID}", apiMiddleware(handleDownloadAttachment))
	http.HandleFunc("DELETE /api/v1/attachments/file/{attachmentID}", apiMiddleware(handleRemoveAttachment))
	http.HandleFunc("POST /api/v1/attachments/file/{attachmentID}/remove", apiMiddleware(handleRemoveAttachment))

	// CRM / Loyalty (Stage 14.1: module-gated - "crm_loyalty")
	http.HandleFunc("POST /api/v1/loyalty/redeem", apiMiddleware(moduleGate("crm_loyalty", commandKeyed("loyalty.points.redeem", handleRedeemLoyaltyPoints))))
	http.HandleFunc("GET /api/v1/loyalty/ledger", apiMiddleware(moduleGate("crm_loyalty", handleLoyaltyLedger)))
	// Stage 26.7.2/26.7.3: voucher redemption (create/list/bulk-issue reuse
	// the generic doctype/CSV-import endpoints - Voucher is a flat-schema
	// Master) and the loyalty tier rules admin config.
	http.HandleFunc("POST /api/v1/crm/voucher/validate", apiMiddleware(moduleGate("crm_loyalty", handleValidateVoucher)))
	http.HandleFunc("POST /api/v1/crm/voucher/redeem", apiMiddleware(moduleGate("crm_loyalty", commandKeyed("crm.voucher.redeem", handleRedeemVoucher))))
	http.HandleFunc("/api/v1/crm/loyalty-tier-rules", apiMiddleware(moduleGate("crm_loyalty", handleLoyaltyTierRules)))
	// Stage 26.7.5: OTP + fraud/staff-restriction gated redemption - an
	// opt-in alternative to the immediate /loyalty/redeem above.
	http.HandleFunc("POST /api/v1/crm/loyalty-redemption/initiate", apiMiddleware(moduleGate("crm_loyalty", handleInitiateSecureLoyaltyRedemption)))
	http.HandleFunc("POST /api/v1/crm/loyalty-redemption/verify", apiMiddleware(moduleGate("crm_loyalty", handleVerifySecureLoyaltyRedemption)))
	// 26.7.9/26.7.11 (P2, go-ahead 2026-07-27): householding/merge + inbound CleverTap segment sync
	http.HandleFunc("POST /api/v1/crm/customer/merge", apiMiddleware(moduleGate("crm_loyalty", handleMergeCustomers)))
	// Stage 101: the CRM platform (handlers_crm_platform.go). Method-less
	// patterns dispatch on the method inside the handler.
	http.HandleFunc("GET /api/v1/crm/meta", apiMiddleware(moduleGate("crm_loyalty", handleCRMMeta)))
	http.HandleFunc("GET /api/v1/crm/dashboard", apiMiddleware(moduleGate("crm_loyalty", handleCRMDashboard)))
	http.HandleFunc("GET /api/v1/crm/customers", apiMiddleware(moduleGate("crm_loyalty", handleCRMCustomers)))
	http.HandleFunc("/api/v1/crm/customers/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMCustomer)))
	http.HandleFunc("/api/v1/crm/customers/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMCustomer)))
	http.HandleFunc("GET /api/v1/crm/duplicates", apiMiddleware(moduleGate("crm_loyalty", handleCRMDuplicates)))
	http.HandleFunc("POST /api/v1/crm/merges", apiMiddleware(moduleGate("crm_loyalty", handleCRMMerge)))
	http.HandleFunc("/api/v1/crm/segments", apiMiddleware(moduleGate("crm_loyalty", handleCRMSegments)))
	http.HandleFunc("/api/v1/crm/segments/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMSegments)))
	http.HandleFunc("/api/v1/crm/lists", apiMiddleware(moduleGate("crm_loyalty", handleCRMLists)))
	http.HandleFunc("/api/v1/crm/lifecycle", apiMiddleware(moduleGate("crm_loyalty", handleCRMLifecycle)))
	http.HandleFunc("/api/v1/crm/templates", apiMiddleware(moduleGate("crm_loyalty", handleCRMTemplates)))
	http.HandleFunc("/api/v1/crm/templates/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMTemplates)))
	http.HandleFunc("/api/v1/crm/templates/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMTemplates)))
	http.HandleFunc("/api/v1/crm/senders", apiMiddleware(moduleGate("crm_loyalty", handleCRMSenders)))
	http.HandleFunc("/api/v1/crm/senders/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMSenders)))
	http.HandleFunc("/api/v1/crm/campaigns", apiMiddleware(moduleGate("crm_loyalty", handleCRMCampaigns)))
	http.HandleFunc("/api/v1/crm/campaigns/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMCampaigns)))
	http.HandleFunc("/api/v1/crm/campaigns/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMCampaigns)))
	http.HandleFunc("/api/v1/crm/campaign-runs/{id}/{action}", apiMiddleware(moduleGate("crm_loyalty", handleCRMCampaignRun)))
	http.HandleFunc("/api/v1/crm/messages", apiMiddleware(moduleGate("crm_loyalty", handleCRMMessages)))
	http.HandleFunc("/api/v1/crm/messages/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMMessages)))
	http.HandleFunc("/api/v1/crm/journeys", apiMiddleware(moduleGate("crm_loyalty", handleCRMJourneys)))
	http.HandleFunc("/api/v1/crm/journeys/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMJourneys)))
	http.HandleFunc("/api/v1/crm/journeys/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMJourneys)))
	http.HandleFunc("/api/v1/crm/surveys", apiMiddleware(moduleGate("crm_loyalty", handleCRMSurveys)))
	http.HandleFunc("/api/v1/crm/surveys/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMSurveys)))
	http.HandleFunc("/api/v1/crm/surveys/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMSurveys)))
	http.HandleFunc("/api/v1/crm/tickets", apiMiddleware(moduleGate("crm_loyalty", handleCRMTickets)))
	http.HandleFunc("/api/v1/crm/tickets/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMTickets)))
	http.HandleFunc("/api/v1/crm/tickets/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMTickets)))
	http.HandleFunc("/api/v1/crm/conversations", apiMiddleware(moduleGate("crm_loyalty", handleCRMConversations)))
	http.HandleFunc("/api/v1/crm/conversations/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMConversations)))
	http.HandleFunc("/api/v1/crm/conversations/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMConversations)))
	http.HandleFunc("POST /api/v1/crm/voucher-holds/{action}", apiMiddleware(moduleGate("crm_loyalty", handleCRMVoucherHold)))
	http.HandleFunc("/api/v1/crm/referrals", apiMiddleware(moduleGate("crm_loyalty", handleCRMReferrals)))
	http.HandleFunc("/api/v1/crm/referrals/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMReferrals)))
	http.HandleFunc("/api/v1/crm/tasks", apiMiddleware(moduleGate("crm_loyalty", handleCRMTasks)))
	http.HandleFunc("/api/v1/crm/tasks/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMTasks)))
	http.HandleFunc("/api/v1/crm/tasks/{id}/{action}", apiMiddleware(moduleGate("crm_loyalty", handleCRMTasks)))
	http.HandleFunc("/api/v1/crm/stores/{store}/slots", apiMiddleware(moduleGate("crm_loyalty", handleCRMStoreSlots)))
	http.HandleFunc("GET /api/v1/crm/stores/{store}/slots/{day}", apiMiddleware(moduleGate("crm_loyalty", handleCRMStoreSlots)))
	http.HandleFunc("/api/v1/crm/appointments", apiMiddleware(moduleGate("crm_loyalty", handleCRMAppointments)))
	http.HandleFunc("/api/v1/crm/appointments/{id}/{action}", apiMiddleware(moduleGate("crm_loyalty", handleCRMAppointments)))
	http.HandleFunc("/api/v1/crm/holds", apiMiddleware(moduleGate("crm_loyalty", handleCRMHolds)))
	http.HandleFunc("/api/v1/crm/holds/{id}/{action}", apiMiddleware(moduleGate("crm_loyalty", handleCRMHolds)))
	http.HandleFunc("/api/v1/crm/pipeline/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMPipelineConfig)))
	http.HandleFunc("/api/v1/crm/leads", apiMiddleware(moduleGate("crm_loyalty", handleCRMLeads)))
	http.HandleFunc("/api/v1/crm/leads/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMLeads)))
	http.HandleFunc("/api/v1/crm/leads/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMLeads)))
	http.HandleFunc("/api/v1/crm/opportunities", apiMiddleware(moduleGate("crm_loyalty", handleCRMOpportunities)))
	http.HandleFunc("/api/v1/crm/opportunities/{id}", apiMiddleware(moduleGate("crm_loyalty", handleCRMOpportunities)))
	http.HandleFunc("/api/v1/crm/opportunities/{id}/{part}", apiMiddleware(moduleGate("crm_loyalty", handleCRMOpportunities)))
	// Public (middleware.go publicRoutes): the customer's own pages, guarded
	// by their link token, and provider callbacks, guarded by the sender's
	// callback key (and WhatsApp's signature).
	http.HandleFunc("/api/v1/crm/public/preferences", apiMiddleware(moduleGate("crm_loyalty", handleCRMPublicPreferences)))
	http.HandleFunc("POST /api/v1/crm/public/unsubscribe", apiMiddleware(moduleGate("crm_loyalty", handleCRMPublicUnsubscribe)))
	http.HandleFunc("/api/v1/crm/public/feedback", apiMiddleware(moduleGate("crm_loyalty", handleCRMPublicFeedback)))
	http.HandleFunc("/api/v1/crm/hooks/whatsapp", apiMiddleware(inboundWebhookGate(moduleGate("crm_loyalty", handleCRMHookWhatsApp))))
	http.HandleFunc("/api/v1/crm/hooks/sms", apiMiddleware(inboundWebhookGate(moduleGate("crm_loyalty", handleCRMHook))))
	http.HandleFunc("/api/v1/crm/hooks/email", apiMiddleware(inboundWebhookGate(moduleGate("crm_loyalty", handleCRMHook))))
	http.HandleFunc("/api/v1/crm/hooks/webhook", apiMiddleware(inboundWebhookGate(moduleGate("crm_loyalty", handleCRMHook))))
	http.HandleFunc("POST /api/v1/integrations/clevertap/segment-sync", apiMiddleware(moduleGate("crm_loyalty", handleCleverTapSegmentSync)))

	// Manufacturing (Stage 14.1: module-gated - "manufacturing")
	http.HandleFunc("POST /api/v1/manufacturing/issue-material", apiMiddleware(moduleGate("manufacturing", handleIssueProductionMaterial)))
	http.HandleFunc("POST /api/v1/manufacturing/complete", apiMiddleware(moduleGate("manufacturing", handleCompleteProductionOrder)))

	// Manufacturing/MRP Maturity Sprint (Stage 26.9, module-gated - "manufacturing")
	http.HandleFunc("POST /api/v1/manufacturing/partial-complete", apiMiddleware(moduleGate("manufacturing", handlePartialCompleteProductionOrder)))
	http.HandleFunc("POST /api/v1/manufacturing/scrap", apiMiddleware(moduleGate("manufacturing", handlePostProductionScrap)))
	http.HandleFunc("POST /api/v1/manufacturing/rework", apiMiddleware(moduleGate("manufacturing", handleSendProductionToRework)))
	// 483.7: keyed, so a resend after a lost answer records one confirmation.
	http.HandleFunc("POST /api/v1/manufacturing/confirm-operation", apiMiddleware(moduleGate("manufacturing", commandKeyed("manufacturing.operation.confirm", handleConfirmProductionOperation))))
	http.HandleFunc("GET /api/v1/manufacturing/confirmations", apiMiddleware(moduleGate("manufacturing", handleListProductionConfirmations))) // 170.10
	http.HandleFunc("POST /api/v1/manufacturing/acknowledge-bom-variance", apiMiddleware(moduleGate("manufacturing", handleAcknowledgeBOMVariance)))
	http.HandleFunc("POST /api/v1/manufacturing/record-actual-cost", apiMiddleware(moduleGate("manufacturing", handleRecordActualProductionCost)))
	http.HandleFunc("GET /api/v1/manufacturing/mrp-suggestions", apiMiddleware(moduleGate("manufacturing", handleMRPSuggestions)))
	http.HandleFunc("GET /api/v1/manufacturing/active-bom", apiMiddleware(moduleGate("manufacturing", handleActiveBOMForItem)))
	http.HandleFunc("GET /api/v1/manufacturing/material-plan", apiMiddleware(moduleGate("manufacturing", handleProductionMaterialPlan))) // Stage 55.12
	// 26.9.10/26.9.11 (P2, go-ahead 2026-07-27): capacity scheduling + subcontracting
	http.HandleFunc("GET /api/v1/manufacturing/production-schedule", apiMiddleware(moduleGate("manufacturing", handleGetProductionSchedule)))
	http.HandleFunc("POST /api/v1/manufacturing/subcontract-order/send", apiMiddleware(moduleGate("manufacturing", commandKeyed("manufacturing.subcontract.send", handleSendSubcontractOrder))))
	http.HandleFunc("POST /api/v1/manufacturing/subcontract-order/receive", apiMiddleware(moduleGate("manufacturing", commandKeyed("manufacturing.subcontract.receive", handleReceiveSubcontractOrder))))
	// Stage 130.16 (74.3.3): job work lines and charges.
	http.HandleFunc("POST /api/v1/manufacturing/subcontract-order/receive-lines", apiMiddleware(moduleGate("manufacturing", commandKeyed("manufacturing.subcontract.receive_lines", handleReceiveJobWorkLines))))
	http.HandleFunc("POST /api/v1/manufacturing/subcontract-order/charge", apiMiddleware(moduleGate("manufacturing", commandKeyed("manufacturing.subcontract.charge", handleJobWorkCharge))))

	// PIM Foundation MVP (Stage 15: module-gated - "pim")
	// Dashboard (Stage 16.5a) reads the existing PIM snapshot/queue state;
	// it is a fixed PIM route, so module gating happens at registration.
	http.HandleFunc("GET /api/v1/pim/dashboard", apiMiddleware(moduleGate("pim", handlePIMDashboard)))
	// Bulk edit (Stage 16.5b) is deliberately a PIM-only endpoint; its
	// handler additionally applies the target doctype's normal update RBAC.
	http.HandleFunc("POST /api/v1/pim/bulk-edit", apiMiddleware(moduleGate("pim", handlePIMBulkEdit)))
	http.HandleFunc("POST /api/v1/pim/items/merge", apiMiddleware(moduleGate("pim", handlePIMItemMerge)))
	http.HandleFunc("GET /api/v1/pim/reports/{name}", apiMiddleware(moduleGate("pim", handlePIMReport)))
	http.HandleFunc("GET /api/v1/pim/workbench", apiMiddleware(moduleGate("pim", handlePIMWorkbench)))
	// Stage 36.1: resolve a saved static/dynamic Product Group on demand.
	http.HandleFunc("GET /api/v1/pim/product-groups/{id}/members", apiMiddleware(moduleGate("pim", handlePIMProductGroupMembers)))
	http.HandleFunc("GET /api/v1/pim/product-groups/{id}/export.csv", apiMiddleware(moduleGate("pim", handlePIMProductGroupExport)))

	// Stage 36.2 - the PIM task & workflow engine. Authoring a template or a
	// workflow definition stays on the generic /api/v1/doc/{doctype} API; what
	// is here is only what the generic API cannot express - the task state
	// machine, template instantiation against a group, and the run lifecycle.
	http.HandleFunc("GET /api/v1/pim/tasks", apiMiddleware(moduleGate("pim", handlePIMTasks)))
	http.HandleFunc("POST /api/v1/pim/tasks", apiMiddleware(moduleGate("pim", handlePIMTasks)))
	http.HandleFunc("POST /api/v1/pim/tasks/bulk", apiMiddleware(moduleGate("pim", handlePIMTaskBulk)))
	http.HandleFunc("POST /api/v1/pim/tasks/{id}/{action}", apiMiddleware(moduleGate("pim", handlePIMTaskAction)))
	http.HandleFunc("GET /api/v1/pim/assignable-users", apiMiddleware(moduleGate("pim", handlePIMAssignableUsers)))
	http.HandleFunc("GET /api/v1/pim/task-templates", apiMiddleware(moduleGate("pim", handlePIMTaskTemplates)))
	http.HandleFunc("POST /api/v1/pim/task-templates/{code}/instantiate", apiMiddleware(moduleGate("pim", handlePIMTaskTemplateInstantiate)))
	http.HandleFunc("GET /api/v1/pim/workflows", apiMiddleware(moduleGate("pim", handlePIMWorkflows)))
	http.HandleFunc("POST /api/v1/pim/workflows/{code}/start", apiMiddleware(moduleGate("pim", handlePIMWorkflowStart)))
	http.HandleFunc("GET /api/v1/pim/workflow-runs", apiMiddleware(moduleGate("pim", handlePIMWorkflowRuns)))
	http.HandleFunc("POST /api/v1/pim/workflow-runs/bulk", apiMiddleware(moduleGate("pim", handlePIMWorkflowRunBulk)))
	http.HandleFunc("POST /api/v1/pim/workflow-runs/{id}/action", apiMiddleware(moduleGate("pim", handlePIMWorkflowRunAction)))
	http.HandleFunc("GET /api/v1/pim/completeness/{itemCode}", apiMiddleware(moduleGate("pim", handlePIMCompleteness)))
	// Declarative data transformation rules (Stage 36.5) - the vocabulary a
	// Channel Field Map or (Stage 36.3) Import Template step editor offers.
	http.HandleFunc("GET /api/v1/pim/transform-rules", apiMiddleware(moduleGate("pim", handlePIMTransformRules)))
	// Content assist (Stage 26.4.11) - local/offline draft generation from the
	// item's own data. Suggest-only: writes no ProductContent.
	http.HandleFunc("GET /api/v1/pim/content-assist/{itemCode}", apiMiddleware(moduleGate("pim", handlePIMContentAssist)))
	// Media Library (Stage 15.2, versioning/alt-text/expiry/thumbnails Stage 26.4.4)
	http.HandleFunc("POST /api/v1/pim/media/upload", apiMiddleware(moduleGate("pim", handlePIMMediaUpload)))
	http.HandleFunc("GET /api/v1/pim/media/{id}/file", apiMiddleware(moduleGate("pim", handlePIMMediaFile)))
	http.HandleFunc("GET /api/v1/pim/media/{id}/thumbnail", apiMiddleware(moduleGate("pim", handlePIMMediaThumbnail)))
	http.HandleFunc("POST /api/v1/pim/media/{id}/metadata", apiMiddleware(moduleGate("pim", handlePIMMediaUpdateMetadata)))
	http.HandleFunc("GET /api/v1/pim/media", apiMiddleware(moduleGate("pim", handlePIMMediaList)))
	http.HandleFunc("POST /api/v1/pim/media/{id}/deactivate", apiMiddleware(moduleGate("pim", handlePIMMediaDeactivate)))
	// DAM depth (Stage 36.6): on-demand transform renditions, bulk zip
	// up/down with filename auto-association, and the catalog-wide search
	// the Media Library browse tab reads.
	http.HandleFunc("GET /api/v1/pim/media/transform-presets", apiMiddleware(moduleGate("pim", handlePIMMediaTransformPresets)))
	http.HandleFunc("GET /api/v1/pim/media/{id}/transform/{preset}", apiMiddleware(moduleGate("pim", handlePIMMediaTransform)))
	http.HandleFunc("POST /api/v1/pim/media/bulk-upload", apiMiddleware(moduleGate("pim", handlePIMMediaBulkUpload)))
	http.HandleFunc("GET /api/v1/pim/media/bulk-download", apiMiddleware(moduleGate("pim", handlePIMMediaBulkDownload)))
	http.HandleFunc("GET /api/v1/pim/media/search", apiMiddleware(moduleGate("pim", handlePIMMediaSearch)))
	http.HandleFunc("POST /api/v1/pim/assortment/bulk", apiMiddleware(moduleGate("pim", handleAssortmentBulk)))
	http.HandleFunc("GET /api/v1/pim/markdown-calendar", apiMiddleware(moduleGate("pim", handleMarkdownCalendar)))
	http.HandleFunc("POST /api/v1/pim/markdowns/aged-stock-drafts", apiMiddleware(moduleGate("pim", handleMarkdownAgedStockDrafts))) // 496.8
	http.HandleFunc("GET /api/v1/pim/listing-drift", apiMiddleware(moduleGate("pim", handleListingDrift)))
	// Channel Publishing (Stage 15.2; validation packs + diff preview Stage 26.4.7)
	http.HandleFunc("POST /api/v1/pim/publish", apiMiddleware(moduleGate("pim", handlePIMPublish)))
	http.HandleFunc("GET /api/v1/pim/publish-preview", apiMiddleware(moduleGate("pim", handlePIMPublishPreview)))
	http.HandleFunc("GET /api/v1/pim/publish/{jobID}", apiMiddleware(moduleGate("pim", handlePIMPublishJobStatus)))
	http.HandleFunc("GET /api/v1/pim/publish-log", apiMiddleware(moduleGate("pim", handlePIMPublishLog)))
	// Import/Export (Stage 15.2)
	http.HandleFunc("POST /api/v1/pim/import/{doctype}/preview", apiMiddleware(moduleGate("pim", handlePIMImportPreview)))
	http.HandleFunc("GET /api/v1/pim/import-jobs/{id}/errors.csv", apiMiddleware(moduleGate("pim", handlePIMImportJobErrors)))
	// Import depth (Stage 36.3): reusable column-mapping templates, driven
	// either by a scheduled directory scan or an inbound webhook token.
	http.HandleFunc("GET /api/v1/pim/import-templates", apiMiddleware(moduleGate("pim", handlePIMImportTemplates)))
	http.HandleFunc("GET /api/v1/pim/import-templates/{id}/preview-mapping", apiMiddleware(moduleGate("pim", handlePIMImportTemplatePreviewMapping)))
	http.HandleFunc("POST /api/v1/pim/import-templates/{id}/preview", apiMiddleware(moduleGate("pim", handlePIMImportTemplateRun(true))))
	http.HandleFunc("POST /api/v1/pim/import-templates/{id}/import", apiMiddleware(moduleGate("pim", handlePIMImportTemplateRun(false))))
	// Stage 146.5.4: one wide product sheet - Item fields, attributes and content.
	http.HandleFunc("POST /api/v1/pim/product-sheet/preview", apiMiddleware(moduleGate("pim", handleProductSheet(false))))
	http.HandleFunc("POST /api/v1/pim/product-sheet/import", apiMiddleware(moduleGate("pim", handleProductSheet(true))))
	http.HandleFunc("GET /api/v1/pim/import-schedules", apiMiddleware(moduleGate("pim", handlePIMImportSchedules)))
	http.HandleFunc("POST /api/v1/pim/import-schedules/{id}/rotate-hook-token", apiMiddleware(moduleGate("pim", handlePIMImportScheduleRotateHookToken)))
	// Public: listed in middleware.go's publicRoutes. An external system
	// authenticates with X-Hook-Token alone (verified inside the handler),
	// never a session - see handlePIMImportHook's own comment.
	http.HandleFunc("POST /api/v1/pim/import/hook", apiMiddleware(moduleGate("pim", handlePIMImportHook)))
	// Export & syndication depth (Stage 36.4): template create/list/edit use
	// the generic document API like every PIM master; running one is the one
	// action that needs logic the generic endpoint doesn't have.
	http.HandleFunc("POST /api/v1/pim/export-templates/{id}/run", apiMiddleware(moduleGate("pim", handlePIMExportTemplateRun)))
	// 146.5.2 / 146.5.5 / 146.5.6: marketplace templates from the marketplace's file,
	// design-level attribute values, and feed runs.
	http.HandleFunc("POST /api/v1/pim/channel-templates/load", apiMiddleware(moduleGate("pim", handlePIMChannelTemplateLoad)))
	http.HandleFunc("GET /api/v1/pim/channel-templates/{id}/coverage", apiMiddleware(moduleGate("pim", handlePIMChannelTemplateCoverage)))
	http.HandleFunc("POST /api/v1/pim/feeds/{id}/run", apiMiddleware(moduleGate("pim", handlePIMFeedRun)))
	http.HandleFunc("GET /api/v1/pim/design-values", apiMiddleware(moduleGate("pim", handlePIMDesignValues)))
	http.HandleFunc("POST /api/v1/pim/design-values", apiMiddleware(moduleGate("pim", handlePIMDesignValues)))
	http.HandleFunc("GET /api/v1/pim/market-harvest", apiMiddleware(moduleGate("pim", handlePIMMarketHarvest)))
	http.HandleFunc("POST /api/v1/pim/market-harvest/runs", apiMiddleware(moduleGate("pim", handlePIMMarketHarvestRun)))
	http.HandleFunc("POST /api/v1/pim/market-harvest/reparse", apiMiddleware(moduleGate("pim", handlePIMMarketHarvestReparse)))
	http.HandleFunc("GET /api/v1/pim/stewardship", apiMiddleware(moduleGate("pim", handlePIMStewardship)))
	http.HandleFunc("GET /api/v1/pim/stewardship/{attribute}", apiMiddleware(moduleGate("pim", handlePIMStewardshipDetail)))
	http.HandleFunc("GET /api/v1/pim/category-rules", apiMiddleware(moduleGate("pim", handlePIMCategoryRules))) // 168.12
	http.HandleFunc("GET /api/v1/pim/media-order", apiMiddleware(moduleGate("pim", handlePIMMediaOrder)))
	http.HandleFunc("POST /api/v1/pim/media-order", apiMiddleware(moduleGate("pim", handlePIMMediaOrder)))
	http.HandleFunc("POST /api/v1/pim/design-tags", apiMiddleware(moduleGate("pim", handlePIMDesignTags)))
	http.HandleFunc("GET /api/v1/pim/checklists", apiMiddleware(moduleGate("pim", handlePIMChecklists)))
	http.HandleFunc("POST /api/v1/pim/checklists", apiMiddleware(moduleGate("pim", handlePIMChecklists)))
	http.HandleFunc("GET /api/v1/pim/checklists/{id}", apiMiddleware(moduleGate("pim", handlePIMChecklist)))
	http.HandleFunc("POST /api/v1/pim/catalogs/{id}/rotate-share-token", apiMiddleware(moduleGate("pim", handlePIMCatalogRotateShareToken)))
	// Public: listed in middleware.go's publicRoutes. A partner holds only
	// the share token (as ?token=, verified inside the handler), never a
	// session - see handlePIMCatalogShare's own comment.
	http.HandleFunc("GET /api/v1/pim/catalog-share", apiMiddleware(moduleGate("pim", handlePIMCatalogShare)))
	// Enrichment & quality (Stage 36.7): related products, UPC/EAN generation.
	http.HandleFunc("GET /api/v1/pim/content-assist-shapes", apiMiddleware(moduleGate("pim", handlePIMContentAssistShapes)))
	http.HandleFunc("GET /api/v1/pim/related-products/{itemCode}", apiMiddleware(moduleGate("pim", handlePIMRelatedProducts)))
	http.HandleFunc("GET /api/v1/pim/live-on/{itemCode}", apiMiddleware(moduleGate("pim", handlePIMLiveOn)))
	http.HandleFunc("POST /api/v1/pim/barcode/generate", apiMiddleware(moduleGate("pim", handlePIMGenerateBarcode)))
	http.HandleFunc("POST /api/v1/pim/translations/seed", apiMiddleware(moduleGate("pim", handlePIMSeedTranslations)))
	// Bulk channel download (36.4.5): pull selected items' live channel
	// state back for a connector that supports it (see engines.ChannelReader).
	http.HandleFunc("POST /api/v1/pim/channels/{code}/pull-state", apiMiddleware(moduleGate("pim", handlePIMChannelPullState)))
	// Real Channel Connector Framework (Stage 16.1) - write-only credential
	// endpoint, HR/Admin only; there is deliberately no matching GET.
	http.HandleFunc("POST /api/v1/pim/channels/{code}/credentials", apiMiddleware(moduleGate("pim", handleSaveChannelCredential)))
	// Taxonomy versioning (Stage 26.4.3) - reads the existing audit_logs trail.
	http.HandleFunc("GET /api/v1/pim/taxonomy-history/{doctype}/{id}", apiMiddleware(moduleGate("pim", handlePIMTaxonomyHistory)))
	// Search/discovery feed export (Stage 26.4.9)
	http.HandleFunc("GET /api/v1/pim/search-feed.csv", apiMiddleware(moduleGate("pim", handlePIMSearchFeedExport)))
	// Content workflow: version history + rollback (Stage 26.4.6)
	http.HandleFunc("GET /api/v1/pim/content/{id}/versions", apiMiddleware(moduleGate("pim", handlePIMContentVersions)))
	http.HandleFunc("POST /api/v1/pim/content/{id}/rollback", apiMiddleware(moduleGate("pim", handlePIMContentRollback)))
	// moduleGate("oms",...) added Stage 27 - this webhook had no gate of any
	// kind before (not even the older feature-flag system).
	http.HandleFunc("POST /api/v1/integration/bigcommerce/webhook/{channelCode}", apiMiddleware(inboundWebhookGate(moduleGate("oms", handleBigCommerceWebhook))))

	// Shopify Integration Webhook APIs. moduleGate("oms",...) (Stage 27) now
	// stacks alongside the pre-existing featureGate("oms_integration",...) -
	// the module gate answers "did this tenant buy the OMS product," the
	// feature flag keeps answering its own narrower "is this specific
	// integration configured" question (see middleware.go's moduleGate/
	// featureGate doc comments for why both stay).
	http.HandleFunc("POST /api/v1/integration/shopify/product/map", apiMiddleware(inboundWebhookGate(moduleGate("oms", featureGate("oms_integration", handleShopifyProductMap)))))
	http.HandleFunc("POST /api/v1/integration/shopify/order", apiMiddleware(inboundWebhookGate(moduleGate("oms", featureGate("oms_integration", handleShopifyOrderWebhook)))))
	// Stage 99: Shopify - the setup page, its actions, and the public webhook; any of PIM, OMS, CRM (386.1).
	http.HandleFunc("POST /api/v1/integration/shopify/webhook", apiMiddleware(inboundWebhookGate(moduleGateAny([]string{"pim", "oms", "crm_loyalty"}, handleShopifyWebhook))))
	http.HandleFunc("GET /api/v1/shopify/{channel}", apiMiddleware(moduleGateAny([]string{"pim", "oms", "crm_loyalty"}, handleShopifyOverview)))
	http.HandleFunc("GET /api/v1/shopify/{channel}/links", apiMiddleware(moduleGateAny([]string{"pim", "oms", "crm_loyalty"}, handleShopifyLinks)))
	http.HandleFunc("GET /api/v1/shopify/{channel}/mismatch", apiMiddleware(moduleGateAny([]string{"pim", "oms", "crm_loyalty"}, handleShopifyMismatch)))
	http.HandleFunc("POST /api/v1/shopify/{channel}/credentials", apiMiddleware(moduleGateAny([]string{"pim", "oms", "crm_loyalty"}, handleShopifyCredentials)))
	http.HandleFunc("POST /api/v1/shopify/{channel}/settings", apiMiddleware(moduleGateAny([]string{"pim", "oms", "crm_loyalty"}, handleShopifySettings)))
	http.HandleFunc("POST /api/v1/shopify/{channel}/do/{action}", apiMiddleware(moduleGateAny([]string{"pim", "oms", "crm_loyalty"}, handleShopifyAction)))
	http.HandleFunc("POST /api/v1/oms/orders/{id}/channel-change-done", apiMiddleware(moduleGate("oms", handleChannelChangeDone)))

	// Store Fulfillment & Returns APIs. moduleGate("wms",...) (Stage 27) now
	// stacks alongside the pre-existing featureGate("wms_integration",...),
	// same reasoning as the Shopify routes above.
	http.HandleFunc("POST /api/v1/fulfillment/task/transition", apiMiddleware(moduleGateAny([]string{"oms", "wms"}, featureGate("wms_integration", handleFulfillmentTaskTransition))))
	http.HandleFunc("POST /api/v1/fulfillment/return", apiMiddleware(moduleGate("wms", featureGate("wms_integration", handleFulfillmentReturn))))

	// Transfer-order lifecycle (Stage 17.6)
	http.HandleFunc("POST /api/v1/transfer/dispatch", apiMiddleware(moduleGate("inventory", handleDispatchTransferOrder)))
	http.HandleFunc("POST /api/v1/transfer/receive", apiMiddleware(moduleGate("inventory", handleReceiveTransferOrder)))
	// Stage 73.1.7: D04 approval, cancel before dispatch, return to source.
	http.HandleFunc("GET /api/v1/transfer/detail", apiMiddleware(moduleGate("inventory", handleTransferDetail)))
	http.HandleFunc("POST /api/v1/transfer/submit", apiMiddleware(moduleGate("inventory", handleSubmitTransferOrder)))
	http.HandleFunc("POST /api/v1/transfer/approve-direct", apiMiddleware(moduleGate("inventory", handleApproveTransferOrderDirect)))
	http.HandleFunc("POST /api/v1/transfer/cancel", apiMiddleware(moduleGate("inventory", handleCancelTransferOrder)))
	http.HandleFunc("POST /api/v1/transfer/return", apiMiddleware(moduleGate("inventory", handleReturnTransferToSource)))
	// 324.1-324.4: stock requests - a location asks, the source accepts, packs and dispatches.
	http.HandleFunc("GET /api/v1/stock-requests", apiMiddleware(moduleGate("inventory", handleListStockRequests)))
	http.HandleFunc("GET /api/v1/stock-requests/reasons", apiMiddleware(moduleGate("inventory", handleStockRequestReasons)))
	http.HandleFunc("POST /api/v1/stock-requests", apiMiddleware(moduleGate("inventory", handleCreateStockRequest)))
	http.HandleFunc("POST /api/v1/stock-requests/sources", apiMiddleware(moduleGate("inventory", handleStockRequestSources)))
	http.HandleFunc("POST /api/v1/stock-requests/accept", apiMiddleware(moduleGate("inventory", handleAcceptStockRequest)))
	http.HandleFunc("POST /api/v1/stock-requests/reject", apiMiddleware(moduleGate("inventory", handleRejectStockRequest)))
	http.HandleFunc("POST /api/v1/stock-requests/auto-run", apiMiddleware(moduleGate("inventory", handleAutoRunStockRequests)))
	// Stage 146.3.12: one allocation upload makes one Draft transfer per store.
	http.HandleFunc("POST /api/v1/transfer/allocation", apiMiddleware(moduleGate("inventory", handleTransferAllocationUpload)))
	http.HandleFunc("GET /api/v1/transfer/allocation", apiMiddleware(moduleGate("inventory", handleTransferAllocationRun)))
	http.HandleFunc("POST /api/v1/transfer/allocation/decide", apiMiddleware(moduleGate("inventory", handleTransferAllocationDecide)))
	// Ask 237.7: the allocation sheet for a posted goods receipt.
	http.HandleFunc("GET /api/v1/transfer/allocation/grn-sheet", apiMiddleware(moduleGate("inventory", handleTransferAllocationGRNSheet)))
	// Stage 73.2.18: supply proposals (reorder / MRP) the planner approves or rejects.
	http.HandleFunc("GET /api/v1/planning/proposals", apiMiddleware(moduleGate("inventory", handleListSupplyProposals)))
	http.HandleFunc("POST /api/v1/planning/proposals/generate", apiMiddleware(moduleGate("inventory", handleGenerateSupplyProposals)))
	http.HandleFunc("POST /api/v1/planning/proposals/approve", apiMiddleware(moduleGate("inventory", handleApproveSupplyProposals)))
	http.HandleFunc("POST /api/v1/planning/proposals/reject", apiMiddleware(moduleGate("inventory", handleRejectSupplyProposals)))
	// Ask 331: the network planning run - runs, readiness, its lines, review and approve.
	http.HandleFunc("GET /api/v1/planning/runs", apiMiddleware(moduleGate("inventory", handleListPlanningRuns)))
	http.HandleFunc("GET /api/v1/planning/runs/{id}", apiMiddleware(moduleGate("inventory", handleGetPlanningRun)))
	http.HandleFunc("POST /api/v1/planning/runs", apiMiddleware(moduleGate("inventory", handlePlanningRunNow)))
	http.HandleFunc("GET /api/v1/planning/readiness", apiMiddleware(moduleGate("inventory", handlePlanningReadiness)))
	http.HandleFunc("POST /api/v1/planning/readiness/exclude", apiMiddleware(moduleGate("inventory", handlePlanningReadinessExclusion(false))))
	http.HandleFunc("POST /api/v1/planning/readiness/clear", apiMiddleware(moduleGate("inventory", handlePlanningReadinessExclusion(true))))
	http.HandleFunc("POST /api/v1/planning/daily-position/rebuild", apiMiddleware(moduleGate("inventory", handleRebuildDailyPosition)))
	http.HandleFunc("GET /api/v1/planning/lines", apiMiddleware(moduleGate("inventory", handleListPlanningLines)))
	http.HandleFunc("POST /api/v1/planning/lines/{id}/review", apiMiddleware(moduleGate("inventory", handleReviewPlanningLine)))
	http.HandleFunc("POST /api/v1/planning/lines/approve", apiMiddleware(moduleGate("inventory", handleApprovePlanningLines)))

	// Purchase requisition conversion (Stage 17.7)
	http.HandleFunc("POST /api/v1/procurement/convert-requisition", apiMiddleware(moduleGate("procurement", handleConvertRequisition)))
	http.HandleFunc("POST /api/v1/procurement/combine-requisitions", apiMiddleware(moduleGate("procurement", handleCombineRequisitions)))
	// Ask 474.8: Purchase to Store - a file becomes a Draft PO, then the job's next steps.
	http.HandleFunc("GET /api/v1/procurement/purchase-jobs", apiMiddleware(moduleGate("procurement", handleListPurchaseJobs)))
	http.HandleFunc("POST /api/v1/procurement/purchase-jobs", apiMiddleware(moduleGate("procurement", handlePurchaseJobUpload)))
	http.HandleFunc("GET /api/v1/procurement/purchase-jobs/{id}", apiMiddleware(moduleGate("procurement", handleGetPurchaseJob)))
	http.HandleFunc("POST /api/v1/procurement/purchase-jobs/{id}/transfer", apiMiddleware(moduleGate("procurement", commandKeyed("procurement.purchase_job.transfer", handlePurchaseJobTransfer))))
	// Stage 57.15: Purchase Return. Create/edit via /api/v1/doc/PurchaseReturn.
	http.HandleFunc("GET /api/v1/procurement/purchase-returns/context", apiMiddleware(moduleGate("procurement", handlePurchaseReturnContext)))
	http.HandleFunc("POST /api/v1/procurement/purchase-returns/{id}/post", apiMiddleware(moduleGate("procurement", handlePostPurchaseReturn)))

	// Purchase Order lines: live pricing preview, the printed vendor copy, and
	// dispatch to the vendor (Stage 40.1). All three keep HSN/GST resolution
	// and the inter-state decision server-side - see handlers_purchase_order.go.
	http.HandleFunc("POST /api/v1/procurement/purchase-order/preview", apiMiddleware(moduleGate("procurement", handlePreviewPurchaseOrder)))
	http.HandleFunc("GET /api/v1/procurement/purchase-order/{id}/print", apiMiddleware(moduleGate("procurement", handlePrintPurchaseOrder)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/send", apiMiddleware(moduleGate("procurement", commandKeyed("procurement.purchase_order.send", handleSendPurchaseOrder))))

	// Stage 62: designs and combinations from inside the PO (read side), the
	// printed GRN and its debit/credit notes, and posting a vendor credit note.
	http.HandleFunc("GET /api/v1/procurement/design-matrix", apiMiddleware(moduleGate("procurement", handleGetDesignMatrix)))
	http.HandleFunc("GET /api/v1/procurement/design/{code}", apiMiddleware(moduleGate("procurement", handleGetDesign)))
	http.HandleFunc("GET /api/v1/procurement/purchase-rate-history", apiMiddleware(moduleGate("procurement", handlePurchaseRateHistory)))
	http.HandleFunc("GET /api/v1/procurement/vendor-scorecard", apiMiddleware(moduleGate("procurement", handleVendorScorecard)))
	http.HandleFunc("POST /api/v1/procurement/design/match", apiMiddleware(moduleGate("procurement", handleMatchDesign)))
	// Stage 74.1.1: reason codes for a picker (handlers_reason_codes.go).
	http.HandleFunc("GET /api/v1/reason-codes", apiMiddleware(handleListReasonCodes))
	// Stage 94: goods receipt in steps (handlers_grn_steps.go).
	http.HandleFunc("GET /api/v1/grn-steps", apiMiddleware(moduleGate("procurement", handleGRNStepsInbox)))
	http.HandleFunc("GET /api/v1/grn-steps/open-pos", apiMiddleware(moduleGate("procurement", handleGRNStepsOpenPOs)))
	http.HandleFunc("GET /api/v1/grn-steps/{id}", apiMiddleware(moduleGate("procurement", handleGRNStepsGet)))
	http.HandleFunc("GET /api/v1/grn-steps/{id}/charges", apiMiddleware(moduleGate("procurement", handleGRNChargeLines)))
	http.HandleFunc("POST /api/v1/grn-steps/{id}/receive", apiMiddleware(moduleGate("procurement", handleGRNStepsReceive)))
	// Stage 146.3.2b - the handheld's Receive pieces screen.
	http.HandleFunc("GET /api/v1/grn-steps/{id}/piece-codes", apiMiddleware(moduleGate("procurement", handleGRNPieceCodesGet)))
	http.HandleFunc("POST /api/v1/grn-steps/{id}/piece-codes", apiMiddleware(moduleGate("procurement", handleGRNPieceCodesSave)))
	http.HandleFunc("POST /api/v1/grn-steps/{id}/verify", apiMiddleware(moduleGate("procurement", handleGRNStepsVerify)))
	http.HandleFunc("POST /api/v1/grn-steps/{id}/price", apiMiddleware(moduleGate("procurement", handleGRNStepsPrice)))
	http.HandleFunc("POST /api/v1/grn-steps/{id}/post/{child}", apiMiddleware(moduleGate("procurement", commandKeyed("procurement.grn.post_child", handleGRNStepsPostChild))))
	http.HandleFunc("POST /api/v1/grn-steps/{id}/post-all", apiMiddleware(moduleGate("procurement", commandKeyed("procurement.grn.post_all", handleGRNStepsPostAll))))
	http.HandleFunc("POST /api/v1/grn-steps/{id}/pay", apiMiddleware(moduleGate("procurement", commandKeyed("procurement.grn.pay", handleGRNStepsPay))))
	http.HandleFunc("POST /api/v1/grn-steps/{id}/correct", apiMiddleware(moduleGate("procurement", handleGRNStepsCorrect)))
	// Stage 65.4: add a value (or a new attribute) to the PIM attributes from the PO.
	http.HandleFunc("POST /api/v1/procurement/design-attribute", apiMiddleware(moduleGate("procurement", handleAddDesignAttributeValue)))
	// Stage 129: Bulk Purchase Upload - POs and goods receipts from one Excel file (bulk_purchase.go).
	http.HandleFunc("GET /api/v1/procurement/bulk-upload/template", apiMiddleware(moduleGate("procurement", handleBulkPurchaseTemplate)))
	http.HandleFunc("POST /api/v1/procurement/bulk-upload/preview", apiMiddleware(moduleGate("procurement", handleBulkPurchasePreview)))
	http.HandleFunc("POST /api/v1/procurement/bulk-upload/apply", apiMiddleware(moduleGate("procurement", handleBulkPurchaseApply)))
	http.HandleFunc("GET /api/v1/procurement/bulk-upload/runs", apiMiddleware(moduleGate("procurement", handleBulkPurchaseRuns)))
	http.HandleFunc("GET /api/v1/procurement/bulk-upload/runs/{id}", apiMiddleware(moduleGate("procurement", handleBulkPurchaseRun)))
	http.HandleFunc("GET /api/v1/procurement/bulk-upload/runs/{id}/file", apiMiddleware(moduleGate("procurement", handleBulkPurchaseRunFile)))
	// Ask 237.6: the upload's rows that did not load, each with its reason.
	http.HandleFunc("GET /api/v1/procurement/bulk-upload/runs/{id}/errors", apiMiddleware(moduleGate("procurement", handleBulkPurchaseRunErrors)))
	// Stage 142.3: Sales from one Excel file (Sales Invoice → Upload from Excel).
	http.HandleFunc("GET /api/v1/sales/bulk-upload/template", apiMiddleware(handleBulkSalesTemplate))
	http.HandleFunc("POST /api/v1/sales/bulk-upload/preview", apiMiddleware(handleBulkSalesPreview))
	http.HandleFunc("POST /api/v1/sales/bulk-upload/apply", apiMiddleware(handleBulkSalesApply))
	http.HandleFunc("GET /api/v1/sales/bulk-upload/runs", apiMiddleware(handleBulkSalesRuns))
	http.HandleFunc("GET /api/v1/sales/bulk-upload/runs/{id}", apiMiddleware(handleBulkSalesRun))
	http.HandleFunc("GET /api/v1/sales/bulk-upload/runs/{id}/file", apiMiddleware(handleBulkSalesRunFile))
	// Stage 148.36: custom-order configurator (module custom_orders).
	http.HandleFunc("GET /api/v1/sales/custom-orders/choices", apiMiddleware(moduleGate("custom_orders", handleCustomOrderChoices)))
	http.HandleFunc("POST /api/v1/sales/custom-orders/quote", apiMiddleware(moduleGate("custom_orders", handleCustomOrderQuote)))
	http.HandleFunc("POST /api/v1/sales/custom-orders", apiMiddleware(moduleGate("custom_orders", commandKeyed("custom_orders.create", handleCreateCustomOrder))))
	// Stage 95: Design and Combination ID images - the PO's Images page, the
	// Design / Item screens' image strip, the image read routes (any module),
	// and the client's own image drive (Configuration -> Integrations).
	http.HandleFunc("GET /api/v1/procurement/purchase-order/{id}/images", apiMiddleware(moduleGate("procurement", handleGetPOImages)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/images", apiMiddleware(moduleGate("procurement", handleUploadPOImage)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/images/main", apiMiddleware(moduleGate("procurement", handlePOImageMain)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/images/remove", apiMiddleware(moduleGate("procurement", handlePOImageRemove)))
	http.HandleFunc("GET /api/v1/images", apiMiddleware(handleListOwnerImages))
	http.HandleFunc("POST /api/v1/images", apiMiddleware(handleUploadOwnerImage))
	http.HandleFunc("POST /api/v1/images/main", apiMiddleware(handleOwnerImageAction(true)))
	http.HandleFunc("POST /api/v1/images/remove", apiMiddleware(handleOwnerImageAction(false)))
	http.HandleFunc("GET /api/v1/images/drop", apiMiddleware(handleGetDropImages))
	http.HandleFunc("POST /api/v1/images/drop", apiMiddleware(handleDropImage))
	http.HandleFunc("GET /api/v1/images/{id}/thumbnail", apiMiddleware(handleImageThumbnail))
	http.HandleFunc("GET /api/v1/images/{id}/file", apiMiddleware(handleImageFile))
	http.HandleFunc("GET /api/v1/admin/image-drive", apiMiddleware(handleGetImageDrive))
	http.HandleFunc("POST /api/v1/admin/image-drive", apiMiddleware(handleSaveImageDrive))
	http.HandleFunc("POST /api/v1/admin/image-drive/test", apiMiddleware(handleTestImageDrive))
	// Ask 413: AI product photos on the client's own OpenRouter account - the
	// setup (admin) and PIM's runs and approval queue.
	http.HandleFunc("GET /api/v1/admin/ai-photos", apiMiddleware(moduleGate("pim", handleGetAIPhotos)))
	http.HandleFunc("POST /api/v1/admin/ai-photos", apiMiddleware(moduleGate("pim", handleSaveAIPhotos)))
	http.HandleFunc("POST /api/v1/admin/ai-photos/test", apiMiddleware(moduleGate("pim", handleTestAIPhotos)))
	http.HandleFunc("GET /api/v1/admin/ai-photos/models", apiMiddleware(moduleGate("pim", handleAIPhotoModels)))
	http.HandleFunc("GET /api/v1/pim/products", apiMiddleware(moduleGate("pim", handleListPIMProducts)))        // 500.2
	http.HandleFunc("GET /api/v1/pim/products/{design}", apiMiddleware(moduleGate("pim", handleGetPIMProduct))) // 500.4
	http.HandleFunc("GET /api/v1/pim/ai-photos/status", apiMiddleware(moduleGate("pim", handleAIPhotoStatus)))
	http.HandleFunc("GET /api/v1/pim/ai-photos/usage", apiMiddleware(moduleGate("pim", handleAIPhotoUsage)))
	http.HandleFunc("POST /api/v1/pim/ai-photos/runs", apiMiddleware(moduleGate("pim", commandKeyed("pim.ai_photos.run", handleStartAIPhotoRun))))
	http.HandleFunc("GET /api/v1/pim/ai-photos/runs/{id}", apiMiddleware(moduleGate("pim", handleAIPhotoRun)))
	http.HandleFunc("GET /api/v1/pim/ai-photos/drafts", apiMiddleware(moduleGate("pim", handleListAIPhotoDrafts)))
	http.HandleFunc("GET /api/v1/pim/ai-photos/drafts/{id}/thumbnail", apiMiddleware(moduleGate("pim", handleAIPhotoDraftFile(true))))
	http.HandleFunc("GET /api/v1/pim/ai-photos/drafts/{id}/file", apiMiddleware(moduleGate("pim", handleAIPhotoDraftFile(false))))
	http.HandleFunc("POST /api/v1/pim/ai-photos/drafts/{id}/approve", apiMiddleware(moduleGate("pim", handleApproveAIPhoto)))
	http.HandleFunc("POST /api/v1/pim/ai-photos/drafts/{id}/reject", apiMiddleware(moduleGate("pim", handleRejectAIPhoto)))
	http.HandleFunc("GET /api/v1/admin/image-drive/copy", apiMiddleware(handleImageDriveCopyPreview))
	http.HandleFunc("POST /api/v1/admin/image-drive/copy", apiMiddleware(handleImageDriveCopyStart))
	http.HandleFunc("POST /api/v1/finance/vendor-credit-note/{id}/post", apiMiddleware(handlePostVendorCreditNote))
	// Stage 63: designed transaction prints and the Vendor PO in Excel.
	http.HandleFunc("GET /api/v1/print/document/{txn}/{id}", apiMiddleware(handlePrintDocument))
	http.HandleFunc("POST /api/v1/print/document/{txn}/{id}/send", apiMiddleware(handlePrintDocumentSend))
	// Stage 127.6: every document print recorded; Setup > Printing > Reprint.
	http.HandleFunc("POST /api/v1/print/document/{txn}/{id}/log", apiMiddleware(handlePrintDocumentLog))
	http.HandleFunc("POST /api/v1/print/document/{txn}/{id}/reprint-request", apiMiddleware(commandKeyed("print.reprint.request", handleRequestReprint))) // Stage 130.16
	http.HandleFunc("GET /api/v1/print/templates/{id}/versions", apiMiddleware(handlePrintTemplateVersions))                                              // Stage 130.16
	http.HandleFunc("POST /api/v1/print/templates/{id}/versions/{version}", apiMiddleware(handlePrintTemplateVersionAction))                              // Stage 130.16
	http.HandleFunc("GET /api/v1/print/history", apiMiddleware(handleDocumentPrintHistory))
	// Stage 130.16 (74.4): e-way bills.
	http.HandleFunc("GET /api/v1/gst/ewaybills", apiMiddleware(handleListEWBs))
	http.HandleFunc("POST /api/v1/gst/ewaybills/{doctype}/{id}/{action}", apiMiddleware(commandKeyed("gst.ewaybill.action", handleEWBAction)))
	http.HandleFunc("GET /api/v1/print/catalog", apiMiddleware(handlePrintCatalog))
	http.HandleFunc("GET /api/v1/procurement/purchase-order/{id}/excel", apiMiddleware(moduleGate("procurement", handleVendorPOExcel)))
	// Stage 73.2.4 (D05): PO reconciliation and short-close.
	http.HandleFunc("GET /api/v1/procurement/purchase-order/{id}/reconciliation", apiMiddleware(moduleGate("procurement", handlePOReconciliation)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/short-close", apiMiddleware(moduleGate("procurement", handlePOShortClose)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/cancel", apiMiddleware(moduleGate("procurement", handlePOCancel))) // 484.3
	// Stage 148.11: PO line control, and cancelling lines of a transfer.
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/line/{n}/control", apiMiddleware(moduleGate("procurement", handlePOLineControl)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/line/{n}/stop", apiMiddleware(moduleGate("procurement", handlePOLineStop)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/line/{n}/close-rest", apiMiddleware(moduleGate("procurement", handlePOLineCloseRest)))
	http.HandleFunc("/api/v1/procurement/vendor-link/public", apiMiddleware(moduleGate("procurement", handleVendorLinkPublic)))
	http.HandleFunc("/api/v1/procurement/vendor-link/public/proposal", apiMiddleware(moduleGate("procurement", handleVendorLinkPublicProposal)))
	http.HandleFunc("/api/v1/procurement/vendor-link/public/invoice", apiMiddleware(moduleGate("procurement", handleVendorLinkPublicInvoice)))
	http.HandleFunc("GET /api/v1/procurement/purchase-order/{id}/vendor-link", apiMiddleware(moduleGate("procurement", handleVendorLinkState)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/vendor-link", apiMiddleware(moduleGate("procurement", handleVendorLinkCreate)))
	http.HandleFunc("POST /api/v1/procurement/purchase-order/{id}/vendor-link/revoke", apiMiddleware(moduleGate("procurement", handleVendorLinkRevoke)))
	http.HandleFunc("POST /api/v1/procurement/vendor-link/proposal/{id}/apply", apiMiddleware(moduleGate("procurement", handleVendorLinkApply)))
	http.HandleFunc("POST /api/v1/procurement/vendor-link/proposal/{id}/reject", apiMiddleware(moduleGate("procurement", handleVendorLinkReject)))
	http.HandleFunc("GET /api/v1/procurement/vendor-link/file/{id}", apiMiddleware(moduleGate("procurement", handleVendorLinkFile)))
	http.HandleFunc("POST /api/v1/procurement/vendor-link/file/{id}/review", apiMiddleware(moduleGate("procurement", handleVendorLinkFileReview)))
	http.HandleFunc("POST /api/v1/transfer/cancel-lines", apiMiddleware(moduleGate("inventory", handleCancelTransferLines)))

	// Vendor invoice 3-way match + payment (Stage 17.8)
	http.HandleFunc("POST /api/v1/procurement/vendor-invoice/match", apiMiddleware(moduleGate("procurement", handleMatchVendorInvoice)))
	http.HandleFunc("POST /api/v1/procurement/contract/{id}/activate", apiMiddleware(moduleGate("procurement", handleActivatePurchaseContract)))
	http.HandleFunc("POST /api/v1/procurement/contract/{id}/close", apiMiddleware(moduleGate("procurement", handleClosePurchaseContract)))
	http.HandleFunc("GET /api/v1/procurement/contract/{id}/summary", apiMiddleware(moduleGate("procurement", handlePurchaseContractSummary)))
	http.HandleFunc("POST /api/v1/procurement/service-entry/{id}/accept", apiMiddleware(moduleGate("procurement", handleAcceptServiceEntrySheet)))
	http.HandleFunc("GET /api/v1/procurement/service-entry/po/{id}", apiMiddleware(moduleGate("procurement", handleServiceBalance)))
	http.HandleFunc("POST /api/v1/procurement/vendor-invoice/pay", apiMiddleware(moduleGate("procurement", handlePayVendorInvoice)))
	// Bills with no PO (148.19)
	http.HandleFunc("POST /api/v1/procurement/expense-bills", apiMiddleware(moduleGate("procurement", handleCreateExpenseBill)))
	http.HandleFunc("POST /api/v1/procurement/expense-bills/{id}/link-po", apiMiddleware(moduleGate("procurement", handleLinkExpenseBill)))
	http.HandleFunc("GET /api/v1/procurement/expense-bills", apiMiddleware(moduleGate("procurement", handleListExpenseBills)))
	// Vendor advances (148.15) and volume rebate claims (148.17)
	http.HandleFunc("GET /api/v1/finance/summary-invoices/preview", apiMiddleware(moduleGate("wholesale", handlePreviewSummaryInvoices)))
	http.HandleFunc("POST /api/v1/finance/summary-invoices", apiMiddleware(moduleGate("wholesale", handleCreateSummaryInvoices)))
	http.HandleFunc("GET /api/v1/procurement/dropship-lines", apiMiddleware(moduleGate("wholesale", handleOpenDropShipLines)))
	http.HandleFunc("POST /api/v1/procurement/dropship-confirm", apiMiddleware(moduleGate("wholesale", handleConfirmDropShip)))
	http.HandleFunc("POST /api/v1/procurement/vendor-onboarding/request", apiMiddleware(moduleGate("procurement", handleVendorOnboardingRequest)))
	http.HandleFunc("GET /api/v1/supplier-portal/orders", apiMiddleware(moduleGate("procurement", handleSupplierPortalOrders)))
	http.HandleFunc("GET /api/v1/supplier-portal/asns", apiMiddleware(moduleGate("procurement", handleSupplierPortalASNs)))
	http.HandleFunc("GET /api/v1/supplier-portal/bills", apiMiddleware(moduleGate("procurement", handleSupplierPortalBills)))
	http.HandleFunc("GET /api/v1/supplier-portal/payments", apiMiddleware(moduleGate("procurement", handleSupplierPortalPayments)))
	http.HandleFunc("POST /api/v1/supplier-portal/asn", apiMiddleware(moduleGate("procurement", handleSupplierPortalSendASN)))
	http.HandleFunc("POST /api/v1/procurement/vendor-advances", apiMiddleware(moduleGate("procurement", handleGiveVendorAdvance)))
	http.HandleFunc("POST /api/v1/procurement/vendor-advances/{id}/apply", apiMiddleware(moduleGate("procurement", handleApplyVendorAdvance)))
	http.HandleFunc("POST /api/v1/procurement/vendor-advances/{id}/refund", apiMiddleware(moduleGate("procurement", handleRefundVendorAdvance)))
	http.HandleFunc("POST /api/v1/procurement/vendor-advances/{id}/cancel", apiMiddleware(moduleGate("procurement", handleCancelVendorAdvance)))
	http.HandleFunc("POST /api/v1/procurement/vendor-rebates/calculate", apiMiddleware(moduleGate("procurement", handleCalculateVendorRebates)))
	http.HandleFunc("POST /api/v1/procurement/vendor-rebates/{id}/submit", apiMiddleware(moduleGate("procurement", handleSubmitVendorRebateClaim)))
	http.HandleFunc("POST /api/v1/procurement/vendor-rebates/{id}/settle", apiMiddleware(moduleGate("procurement", handleSettleVendorRebateClaim)))

	// Administration Scale Test APIs
	http.HandleFunc("POST /api/v1/admin/scale-test", apiMiddleware(handleScaleTest))

	// Marketplace & Logistics Integration APIs. moduleGate("oms",...) (Stage
	// 27) stacks alongside the pre-existing featureGate("oms_integration",...).
	http.HandleFunc("POST /api/v1/marketplace/settlement/reconcile", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleMarketplaceReconcile))))
	http.HandleFunc("POST /api/v1/marketplace/logistics/book", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleLogisticsBook))))
	// Stage 26.12.4 (Courier/Shipment/Manifest): serviceability preview,
	// manifest generation/handover, tracking sync, RTO, and label printing -
	// same moduleGate/featureGate pair as the pre-existing logistics/book
	// route above, since this is the same Shipment engine.
	http.HandleFunc("GET /api/v1/marketplace/logistics/serviceability", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleCourierServiceability))))
	http.HandleFunc("POST /api/v1/marketplace/logistics/manifest", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleGenerateManifest))))
	http.HandleFunc("POST /api/v1/marketplace/logistics/manifest/handover", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleHandoverManifest))))
	http.HandleFunc("POST /api/v1/marketplace/logistics/tracking", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleShipmentTracking))))
	http.HandleFunc("POST /api/v1/marketplace/logistics/rto", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleShipmentRTO))))
	http.HandleFunc("GET /api/v1/marketplace/logistics/label", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleShippingLabel))))
	// Stage 35.5: encrypted courier credentials, real provider AWB/pickup/
	// cancellation calls, rate shopping, a vector Code128 PDF label, signed
	// tracking intake and NDR resolution. The provider is path-scoped so a
	// new adapter adds no new route family.
	http.HandleFunc("POST /api/v1/marketplace/couriers/{provider}/credentials", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleCourierCredentials))))
	http.HandleFunc("GET /api/v1/marketplace/couriers/{provider}/credentials", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleCourierCredentials))))
	http.HandleFunc("POST /api/v1/marketplace/couriers/{provider}/awb", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleCourierAllocateAWB))))
	http.HandleFunc("POST /api/v1/marketplace/couriers/{provider}/pickup", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleCourierPickup))))
	http.HandleFunc("POST /api/v1/marketplace/couriers/{provider}/cancel", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleCourierCancel))))
	http.HandleFunc("POST /api/v1/marketplace/couriers/{provider}/resolve", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleCourierResolveBooking)))) // 47.11.8a
	http.HandleFunc("GET /api/v1/marketplace/couriers/rates", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleCourierRates))))
	http.HandleFunc("POST /api/v1/integration/courier/{provider}/tracking", apiMiddleware(inboundWebhookGate(moduleGate("oms", featureGate("oms_integration", handleCourierTrackingWebhook)))))
	http.HandleFunc("POST /api/v1/marketplace/ndr/{id}/resolve", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleNDRResolve))))
	http.HandleFunc("GET /api/v1/marketplace/logistics/label.pdf", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleShippingLabelPDF))))
	// Stage 35.6: the full connector SDK and its operational surface.
	http.HandleFunc("GET /api/v1/marketplace/connectors", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleConnectorDescriptors))))
	http.HandleFunc("GET /api/v1/marketplace/channels/{channel}/credentials", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelConnectorCredentials))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/credentials", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelConnectorCredentials))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/pull-orders", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelOrderPull))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/sync-inventory", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelInventorySync))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/push-status", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelStatusPush))))
	http.HandleFunc("GET /api/v1/marketplace/sku-mappings", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelSKUMappings))))
	http.HandleFunc("POST /api/v1/marketplace/sku-mappings", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelSKUMappings))))
	http.HandleFunc("GET /api/v1/marketplace/sku-exceptions", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelSKUExceptions))))
	http.HandleFunc("GET /api/v1/marketplace/connectors/health", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleConnectorHealth))))
	http.HandleFunc("GET /api/v1/marketplace/channels/{channel}/setup-check", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelSetupCheck)))) // Stage 130.19
	// Stage 146.4.5: a channel's listings - pull, link by SKU or barcode, per-listing stock switch.
	http.HandleFunc("GET /api/v1/marketplace/channels/{channel}/listings", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelListings))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/listings/pull", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelListingsPull))))
	http.HandleFunc("GET /api/v1/marketplace/channels/{channel}/listings/link-preview", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelListingsLinkPreview))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/listings/link", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelListingsLink))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/listings/stock-sync", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelListingsStockSync))))
	// 405.4 Online selling and 405.5 the Channels dashboard.
	http.HandleFunc("GET /api/v1/oms/online-selling", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleOnlineSelling))))
	http.HandleFunc("POST /api/v1/oms/online-selling/stock-sync", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleOnlineStockSync))))
	http.HandleFunc("POST /api/v1/oms/online-selling/csv", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleOnlineStockCSV))))
	http.HandleFunc("GET /api/v1/oms/channels-dashboard", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelsDashboard))))
	http.HandleFunc("GET /api/v1/oms/channels-dashboard/{channel}/drift", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelStockDrift))))
	// 402.4: a channel that runs on files - order report in, stock and dispatch sheets out.
	http.HandleFunc("GET /api/v1/marketplace/channels/{channel}/file-profile", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelFileProfile))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/file-profile", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelFileProfileSave))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/file-profile/sample", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelFileSample))))
	http.HandleFunc("POST /api/v1/marketplace/channels/{channel}/order-file", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelOrderFile))))
	http.HandleFunc("GET /api/v1/marketplace/channels/{channel}/stock-sheet", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelStockSheet))))
	http.HandleFunc("GET /api/v1/marketplace/channels/{channel}/dispatch-sheet", apiMiddleware(moduleGate("oms", featureGate("oms_integration", handleChannelDispatchSheet))))
	// Stage 35.7: virtual-bundle availability and stocked-kit warehouse moves.
	http.HandleFunc("GET /api/v1/oms/bundles/{sku}/availability", apiMiddleware(moduleGate("oms", handleBundleAvailability)))
	http.HandleFunc("POST /api/v1/wms/bundles/{operation}", apiMiddleware(moduleGate("wms", handleBundleAssembly)))

	// Optimization & Advanced Forecasting APIs (gated by the "advanced_forecasting" flag)
	http.HandleFunc("GET /api/v1/optimization/replenishment-suggestions", apiMiddleware(featureGate("advanced_forecasting", handleReplenishmentSuggestions)))
	http.HandleFunc("GET /api/v1/optimization/sla-breaches", apiMiddleware(featureGate("advanced_forecasting", handleSLABreaches)))
	http.HandleFunc("POST /api/v1/optimization/forecast", apiMiddleware(featureGate("advanced_forecasting", handleDemandForecast)))

	// Stage 9.1: Unicommerce Integration APIs. moduleGate("oms",...) added
	// Stage 27 - this entire surface had no gate of any kind before.
	http.HandleFunc("POST /api/v1/unicommerce/credentials", apiMiddleware(moduleGate("oms", handleUnicommerceCredentials)))
	http.HandleFunc("GET /api/v1/unicommerce/credentials", apiMiddleware(moduleGate("oms", handleGetUnicommerceCredentials)))
	http.HandleFunc("POST /api/v1/unicommerce/order", apiMiddleware(moduleGate("oms", handleUnicommerceOrder)))
	http.HandleFunc("GET /api/v1/unicommerce/orders", apiMiddleware(moduleGate("oms", handleListUnicommerceOrders)))
	http.HandleFunc("GET /api/v1/unicommerce/inventory-syncs", apiMiddleware(moduleGate("oms", handleListUnicommerceInventorySyncs)))

	// Stage 9.1: Pine Labs Plutus Integration APIs
	http.HandleFunc("POST /api/v1/pinelabs/credentials", apiMiddleware(handlePineLabsCredentials))
	http.HandleFunc("GET /api/v1/pinelabs/credentials", apiMiddleware(handleGetPineLabsCredentials))
	http.HandleFunc("POST /api/v1/pinelabs/transaction", apiMiddleware(handlePineLabsTransaction))
	http.HandleFunc("POST /api/v1/pinelabs/reconcile", apiMiddleware(handlePineLabsReconcile))
	http.HandleFunc("GET /api/v1/pinelabs/transactions", apiMiddleware(handleListPineLabsTransactions))

	// 49.8.5: Disconnect any connector credential (channel, courier, Pine Labs, CleverTap, Unicommerce).
	http.HandleFunc("POST /api/v1/integrations/credentials/disconnect", apiMiddleware(handleConnectorDisconnect))
	http.HandleFunc("GET /api/v1/integrations/credentials", apiMiddleware(handleListConnectorCredentials))
	http.HandleFunc("POST /api/v1/integrations/credentials/rotate", apiMiddleware(handleRotateConnectorCredential))
	http.HandleFunc("POST /api/v1/integrations/credentials/active", apiMiddleware(handleSetConnectorCredentialActive))

	// Stage 9.1: CleverTap Integration APIs
	http.HandleFunc("POST /api/v1/clevertap/credentials", apiMiddleware(handleCleverTapCredentials))
	http.HandleFunc("GET /api/v1/clevertap/credentials", apiMiddleware(handleGetCleverTapCredentials))
	http.HandleFunc("GET /api/v1/clevertap/logs", apiMiddleware(handleListCleverTapLogs))

	// Integration Logs and Retry APIs
	http.HandleFunc("GET /api/v1/integration/logs", apiMiddleware(handleGetIntegrationLogs))
	http.HandleFunc("POST /api/v1/integration/retry", apiMiddleware(handleRetryIntegrationEvent))

	// Stage 38.6: the async job runner's visibility/control surface.
	// Stage 47.0.4/47.0.5: the environment banner endpoint the UI reads to
	// show whether this instance is LIVE or SIMULATED.
	http.HandleFunc("GET /api/v1/system/environment", apiMiddleware(handleGetEnvironment))

	http.HandleFunc("GET /api/v1/jobs", apiMiddleware(handleListJobs))
	http.HandleFunc("POST /api/v1/jobs/{id}/retry", apiMiddleware(handleRetryJob))
	http.HandleFunc("POST /api/v1/jobs/{id}/cancel", apiMiddleware(handleCancelJob))
	// 297.3: the caller's own long tasks, for the top bar's tasks list.
	http.HandleFunc("GET /api/v1/me/tasks", apiMiddleware(handleMyTasks))
	http.HandleFunc("POST /api/v1/me/tasks/{id}/cancel", apiMiddleware(handleCancelMyTask))

	// Stage 38.7: self-service sandbox tenant provisioning for integrators.
	http.HandleFunc("POST /api/v1/admin/sandbox-tenants", apiMiddleware(handleProvisionSandboxTenant))
	http.HandleFunc("GET /api/v1/admin/sandbox-tenants", apiMiddleware(handleListSandboxTenants))
	http.HandleFunc("POST /api/v1/admin/sandbox-tenants/{id}/reset", apiMiddleware(handleResetSandboxTenant))
	http.HandleFunc("DELETE /api/v1/admin/sandbox-tenants/{id}", apiMiddleware(handleDeleteSandboxTenant))

	// Tenant Provisioning and SaaS Control APIs
	http.HandleFunc("POST /api/v1/admin/tenant/provision", apiMiddleware(handleProvisionTenant))
	http.HandleFunc("POST /api/v1/admin/tenant/feature-flag", apiMiddleware(handleSetFeatureFlag))
	// Stage 26.1.4: tenant registry list, for the entitlement admin screen's tenant picker.
	http.HandleFunc("GET /api/v1/admin/tenants", apiMiddleware(handleListTenants))
	// Stage 60.6: platform data console - any client's tables, masked and audited.
	http.HandleFunc("GET /api/v1/platform/me", apiMiddleware(handlePlatformMe))
	http.HandleFunc("GET /api/v1/platform/tenants", apiMiddleware(handlePlatformTenants))
	http.HandleFunc("GET /api/v1/platform/control-panel", apiMiddleware(handleControlPanel))                                   // Stage 65.5
	http.HandleFunc("POST /api/v1/platform/tenants/{tenant}/status", apiMiddleware(handleControlPanelTenantStatus))            // Stage 65.6
	http.HandleFunc("POST /api/v1/platform/tenants/{tenant}/trial", apiMiddleware(handleControlPanelTenantTrial))              // Stage 65.6
	http.HandleFunc("POST /api/v1/platform/tenants/{tenant}/open", apiMiddleware(handleControlPanelOpenTenant))                // Stage 125.2
	http.HandleFunc("POST /api/v1/platform/query-baseline", apiMiddleware(handleControlPanelQueryBaseline))                    // Stage 47.9.3c
	http.HandleFunc("POST /api/v1/platform/tenants/{tenant}/query-plan", apiMiddleware(handleControlPanelQueryPlan))           // Stage 47.9.3d
	http.HandleFunc("GET /api/v1/platform/tenants/{tenant}/query-schema", apiMiddleware(handleControlPanelQuerySchema))        // 349.1
	http.HandleFunc("GET /api/v1/platform/tenants/{tenant}/attribute-library", apiMiddleware(handleAttributeLibrary))          // Stage 81
	http.HandleFunc("POST /api/v1/platform/tenants/{tenant}/attribute-library", apiMiddleware(handleApplyAttributeLibrary))    // Stage 81
	http.HandleFunc("POST /api/v1/platform/tenants/{tenant}/attribute-library/rules", apiMiddleware(handleApplyCategoryRules)) // 168.12
	http.HandleFunc("GET /api/v1/platform/tenants/{tenant}/tables", apiMiddleware(handlePlatformTables))
	http.HandleFunc("GET /api/v1/platform/tenants/{tenant}/tables/{table}", apiMiddleware(handlePlatformRows))
	http.HandleFunc("POST /api/v1/platform/tenants/{tenant}/tables/{table}/row", apiMiddleware(handlePlatformUpdateRow))
	http.HandleFunc("GET /api/v1/platform/tenants/{tenant}/records", apiMiddleware(handlePlatformRecordTypes))
	http.HandleFunc("GET /api/v1/platform/tenants/{tenant}/records/{doctype}", apiMiddleware(handlePlatformRecords))
	http.HandleFunc("POST /api/v1/platform/tenants/{tenant}/records/{doctype}/{id}", apiMiddleware(handlePlatformUpdateRecord))
	// Stage 26.1.5: tenant usage/health dashboard (live concurrency usage + configured limits, per tenant).
	http.HandleFunc("GET /api/v1/admin/tenant-usage", apiMiddleware(handleTenantUsage))

	// Module Registry / Per-Tenant Module Entitlements (Stage 14.1)
	http.HandleFunc("GET /api/v1/admin/modules", apiMiddleware(handleListModules))
	http.HandleFunc("GET /api/v1/admin/tenant/module-entitlements", apiMiddleware(handleGetModuleEntitlements))
	http.HandleFunc("POST /api/v1/admin/tenant/module-entitlement", apiMiddleware(handleSetModuleEntitlement))
	// Product Package catalog + "apply a plan to a tenant" (Stage 26.1.4,
	// reuses Stage 27's engines.ProductPackages/ApplyPackageSelection)
	http.HandleFunc("GET /api/v1/admin/packages", apiMiddleware(handleListProductPackages))
	http.HandleFunc("POST /api/v1/admin/tenant/package", apiMiddleware(handleSetTenantPackage))
	// Stage 44.11: the write path for a tenant's own hostname. Stage 44
	// shipped public.tenants.host_slug with no way to set it short of raw SQL
	// against production, which is not an operator workflow.
	http.HandleFunc("POST /api/v1/admin/tenant/host-slug", apiMiddleware(handleSetTenantHostSlug))

	// Per-Tenant Version Record (Stage 14.6)
	http.HandleFunc("GET /api/v1/admin/tenant/version", apiMiddleware(handleGetTenantVersion))

	// Patch/Bug-Intake Proposals (Stage 14.13-14.16) - a triage queue and
	// decision audit trail, not an auto-executor; see engines/patchintake.go.
	http.HandleFunc("GET /api/v1/admin/patch/proposals", apiMiddleware(handleListPatchProposals))
	http.HandleFunc("POST /api/v1/admin/patch/approve", apiMiddleware(handleApprovePatchProposal))
	http.HandleFunc("POST /api/v1/admin/patch/reject", apiMiddleware(handleRejectPatchProposal))

	// 3rd-Party Extension Isolation (Stage 14.17-14.20) - out-of-process
	// webhook hooks + scoped tokens; see engines/extensions.go.
	http.HandleFunc("POST /api/v1/admin/extension/hooks", apiMiddleware(handleCreateExtensionHook))
	http.HandleFunc("GET /api/v1/admin/extension/hooks", apiMiddleware(handleListExtensionHooks))
	http.HandleFunc("DELETE /api/v1/admin/extension/hooks/{id}", apiMiddleware(handleDeleteExtensionHook))
	http.HandleFunc("GET /api/v1/admin/extension/hooks/{id}/log", apiMiddleware(handleGetExtensionHookLog))
	http.HandleFunc("POST /api/v1/admin/extension/token", apiMiddleware(handleIssueExtensionToken))

	// Stage 38.2: durable public-API credentials. Administration uses a
	// normal human Super Admin session; the generated key is never accepted
	// by apiMiddleware and therefore cannot become a user session by accident.
	http.HandleFunc("POST /api/v1/admin/api-credentials", apiMiddleware(handleIssueAPICredential))
	http.HandleFunc("GET /api/v1/admin/api-credentials", apiMiddleware(handleListAPICredentials))
	http.HandleFunc("POST /api/v1/admin/api-credentials/{id}/rotate", apiMiddleware(handleRotateAPICredential))
	http.HandleFunc("DELETE /api/v1/admin/api-credentials/{id}", apiMiddleware(handleRevokeAPICredential))
	// Stage 38.3/38.9 administration: per-credential budgets and the traffic
	// log. Both stay behind the existing Super Admin human-session gate - an
	// integration key can never read or change its own limits.
	http.HandleFunc("PUT /api/v1/admin/api-credentials/{id}/limits", apiMiddleware(handleSetAPICredentialLimits))
	http.HandleFunc("GET /api/v1/admin/api-credentials/{id}/traffic", apiMiddleware(handleListAPICredentialTraffic))
	http.HandleFunc("GET /api/v1/admin/api-traffic", apiMiddleware(handleListAPICredentialTraffic))
	// 205.3-205.5: API access screen (capability api.share).
	http.HandleFunc("GET /api/v1/api-access/modules", apiMiddleware(handleAPIAccessModules))
	http.HandleFunc("GET /api/v1/api-access/keys", apiMiddleware(handleAPIAccessListKeys))
	http.HandleFunc("POST /api/v1/api-access/keys", apiMiddleware(handleAPIAccessCreateKey))
	http.HandleFunc("GET /api/v1/api-access/keys/{id}", apiMiddleware(handleAPIAccessGetKey))
	http.HandleFunc("PUT /api/v1/api-access/keys/{id}/limits", apiMiddleware(handleAPIAccessSetLimits))
	http.HandleFunc("PUT /api/v1/api-access/keys/{id}/modules", apiMiddleware(handleAPIAccessUpdateModules))
	http.HandleFunc("POST /api/v1/api-access/keys/{id}/rotate", apiMiddleware(handleAPIAccessRotateKey))
	http.HandleFunc("DELETE /api/v1/api-access/keys/{id}", apiMiddleware(handleAPIAccessRevokeKey))
	http.HandleFunc("POST /api/v1/api-access/keys/{id}/take-over", apiMiddleware(handleAPIAccessTakeOver))
	http.HandleFunc("GET /api/v1/api-access/keys/{id}/activity", apiMiddleware(handleAPIAccessActivity))
	http.HandleFunc("GET /api/v1/api-access/openapi.json", apiMiddleware(handleAPIAccessOpenAPI))
	http.HandleFunc("GET /api/v1/api-access/keys/{id}/openapi.json", apiMiddleware(handleAPIAccessKeyOpenAPI))
	http.HandleFunc("GET /api/v1/api-access/openapi.pdf", apiMiddleware(handleAPIAccessOpenAPIPDF))
	http.HandleFunc("GET /api/v1/api-access/keys/{id}/openapi.pdf", apiMiddleware(handleAPIAccessKeyOpenAPIPDF))
	http.HandleFunc("GET /api/v1/api-access/keys/{id}/postman.json", apiMiddleware(handleAPIAccessKeyPostman))
	http.HandleFunc("GET /api/v1/api-access/keys/{id}/share-docs", apiMiddleware(handleAPIAccessShareDocsGet))
	http.HandleFunc("POST /api/v1/api-access/keys/{id}/share-docs", apiMiddleware(handleAPIAccessShareDocsCreate))
	http.HandleFunc("DELETE /api/v1/api-access/keys/{id}/share-docs", apiMiddleware(handleAPIAccessShareDocsWithdraw))
	http.HandleFunc("GET /api/v1/api-access/keys/{id}/webhooks", apiMiddleware(handleAPIAccessWebhooksList))
	http.HandleFunc("POST /api/v1/api-access/keys/{id}/webhooks", apiMiddleware(handleAPIAccessWebhooksCreate))
	http.HandleFunc("DELETE /api/v1/api-access/keys/{id}/webhooks/{sub}", apiMiddleware(handleAPIAccessWebhooksDelete))
	http.HandleFunc("GET /api/v1/api-access/keys/{id}/webhooks/deliveries", apiMiddleware(handleAPIAccessWebhookDeliveries))
	http.HandleFunc("POST /api/v1/api-access/keys/{id}/webhooks/deliveries/{d}/resend", apiMiddleware(handleAPIAccessWebhookResend))
	http.HandleFunc("GET /api/v1/api-access/attention", apiMiddleware(handleAPIAccessAttention))
	http.HandleFunc("POST /api/v1/api-access/keys/{id}/fix", apiMiddleware(handleAPIAccessFix))
	// 370.18: Settings › Add-ons (capability admin.api-credentials).
	http.HandleFunc("GET /api/v1/addons", apiMiddleware(handleListAddons))
	http.HandleFunc("POST /api/v1/addons", apiMiddleware(handleRequestAddon))
	http.HandleFunc("POST /api/v1/addons/check", apiMiddleware(handleCheckAddon))
	http.HandleFunc("GET /api/v1/addons/{id}", apiMiddleware(handleGetAddon))
	http.HandleFunc("POST /api/v1/addons/{id}/pause", apiMiddleware(handleAddonState("pause")))
	http.HandleFunc("POST /api/v1/addons/{id}/resume", apiMiddleware(handleAddonState("resume")))
	http.HandleFunc("POST /api/v1/addons/{id}/revoke", apiMiddleware(handleAddonState("revoke")))
	http.HandleFunc("POST /api/v1/addons/{id}/rollback", apiMiddleware(handleRollbackAddon))
	http.HandleFunc("POST /api/v1/addons/{id}/handover", apiMiddleware(handleHandOverAddon))
	http.HandleFunc("POST /api/v1/addons/{id}/secret", apiMiddleware(handleRenewAddonSecret)) // 370.18
	http.HandleFunc("GET /api/v1/addons/{id}/export", apiMiddleware(handleExportAddon))
	http.HandleFunc("GET /api/v1/addon-notes/{doctype}/{id}", apiMiddleware(handleListAddonNotes)) // 370.20
	// Stage 38.8: the OpenAPI document, generated from the public route table
	// on every request so it can never be stale.
	http.HandleFunc("GET /api/v1/admin/public-api/openapi.json", apiMiddleware(handlePublicAPIOpenAPISpec))

	// Stage 39.4/39.6: the Knowledge Center. The generated content is embedded
	// in the binary and has no copy under public/, so these handlers are the
	// only way to read an article - "authenticated by default" is a property of
	// where the content lives, not a check that could be forgotten.
	http.HandleFunc("GET /api/v1/help/index", apiMiddleware(handleHelpIndex))
	http.HandleFunc("GET /api/v1/help/search-index", apiMiddleware(handleHelpSearchIndex))
	http.HandleFunc("GET /api/v1/help/article/{slug}", apiMiddleware(handleHelpArticle))
	http.HandleFunc("GET /api/v1/help/img/{name}", apiMiddleware(handleHelpSnapshot))
	// The unauthenticated subset: only articles marked `public: true`.
	http.HandleFunc("GET /api/v1/help/public/index", apiMiddleware(handleHelpPublicIndex))
	http.HandleFunc("GET /api/v1/help/public/search-index", apiMiddleware(handleHelpPublicSearchIndex))
	http.HandleFunc("GET /api/v1/help/public/article", apiMiddleware(handleHelpPublicArticle))

	// Stage 38.1: the curated public API. These are the ONLY routes an
	// integration key can reach - every one of them names its required scope
	// explicitly, and publicAPIMiddleware panics at registration for a route
	// that does not, so "public by accident" is not a reachable state.
	//
	// Read-only by design in this first slice. Writes wait until each specific
	// mutation has been curated on its own terms; the idempotency spine (38.5)
	// is already in place under this middleware for when they land.
	registerPublicAPIV1Routes()

	// DocType Metadata APIs
	http.HandleFunc("GET /api/v1/doc/{doctype}/meta", apiMiddleware(handleGetDocTypeMeta))
	// Field-format specs (Stage 40.2). Read once at boot by the frontend so
	// the input hints, placeholders and keystroke filtering are driven by the
	// same declarations the server validates against - one list, not two.
	http.HandleFunc("GET /api/v1/meta/field-formats", apiMiddleware(handleFieldFormats))
	http.HandleFunc("GET /api/v1/master-codes/{doctype}", apiMiddleware(handleMasterCodeSeries))
	// Stage 93.11: the guided clean-up of a master's old long codes (admin).
	http.HandleFunc("GET /api/v1/master-codes/{doctype}/clean", apiMiddleware(handleMasterCodeClean))
	http.HandleFunc("POST /api/v1/master-codes/{doctype}/clean", apiMiddleware(handleMasterCodeClean))
	// Stage 47.13.5: merge a duplicate supplier or item, and undo it (admin).
	http.HandleFunc("GET /api/v1/admin/master-merges", apiMiddleware(handleMasterMerges))
	http.HandleFunc("POST /api/v1/admin/master-merges", apiMiddleware(handleMasterMerges))
	http.HandleFunc("POST /api/v1/admin/master-merges/{id}/undo", apiMiddleware(handleMasterMergeUndo))
	// Stage 123.3: a store's own code, typed on its Edit form (admin).
	http.HandleFunc("GET /api/v1/master-codes/Location/code", apiMiddleware(handleLocationCodeChange))
	http.HandleFunc("POST /api/v1/master-codes/Location/code", apiMiddleware(handleLocationCodeChange))
	http.HandleFunc("GET /api/v1/meta/doctypes", apiMiddleware(handleGetDocTypes))
	http.HandleFunc("POST /api/v1/meta/doctypes", apiMiddleware(handleSaveDocType))
	http.HandleFunc("POST /api/v1/meta/{doctype}/fields", apiMiddleware(handleSaveFieldDefinition))
	http.HandleFunc("PUT /api/v1/meta/{doctype}/fields/{id}", apiMiddleware(handleUpdateFieldDefinition))
	http.HandleFunc("DELETE /api/v1/meta/{doctype}/fields/{id}", apiMiddleware(handleDeleteFieldDefinition))

	// Core Foundation APIs
	http.HandleFunc("/api/v1/labels", apiMiddleware(handleLabels))
	http.HandleFunc("/api/v1/sequence", apiMiddleware(handleSequence))
	http.HandleFunc("/api/v1/prefix", apiMiddleware(handlePrefix))
	http.HandleFunc("/api/v1/logs/audit", apiMiddleware(handleAuditLogs))
	http.HandleFunc("GET /api/v1/admin/audit-logs/verify", apiMiddleware(handleVerifyAuditLogChain))
	// Stage 47.7: the signed-evidence verifier and checkpoint writer. The
	// legacy chain verifier above stays - it reports on the historical
	// checksum column, which these do not and should not reinterpret.
	http.HandleFunc("GET /api/v1/admin/audit-logs/evidence", apiMiddleware(handleVerifyAuditEvidence))
	http.HandleFunc("POST /api/v1/admin/audit-logs/checkpoint", apiMiddleware(handleWriteAuditCheckpoint))
	http.HandleFunc("POST /api/v1/admin/audit-logs/seal-legacy", apiMiddleware(handleSealLegacyAudit)) // 47.7.4
	// Stage 47.7.6 - the archive half: list/query/export/restore a checkpoint
	// window that has been moved out of audit_logs, and a manual trigger for
	// an operator to run outside the daily schedule (e.g. before an auditor's
	// visit, or with allow_large_windows to process the legacy backlog).
	http.HandleFunc("POST /api/v1/admin/audit-logs/archive", apiMiddleware(handleRunAuditArchive))
	http.HandleFunc("GET /api/v1/admin/audit-logs/archives", apiMiddleware(handleListAuditArchives))
	http.HandleFunc("GET /api/v1/admin/audit-logs/archives/{id}", apiMiddleware(handleReadAuditArchive))
	http.HandleFunc("GET /api/v1/admin/audit-logs/archives/{id}/export", apiMiddleware(handleExportAuditArchive))
	http.HandleFunc("POST /api/v1/admin/audit-logs/archives/{id}/restore", apiMiddleware(handleRestoreAuditArchive))
	// Stage 49.11-49.12: Settings -> Monitoring -> Security Events (handlers_security_ops.go).
	http.HandleFunc("GET /api/v1/admin/audit-logs/forensic-export", apiMiddleware(handleForensicExport))
	http.HandleFunc("GET /api/v1/admin/security/posture", apiMiddleware(handleSecurityPosture))
	http.HandleFunc("GET /api/v1/admin/security/access-reviews", apiMiddleware(handleListAccessReviews))
	http.HandleFunc("POST /api/v1/admin/security/access-reviews", apiMiddleware(handleRecordAccessReview))
	http.HandleFunc("GET /api/v1/admin/security/trail", apiMiddleware(handleSecurityTrail))
	http.HandleFunc("POST /api/v1/admin/security/detections/run", apiMiddleware(handleRunSecurityDetections))
	http.HandleFunc("POST /api/v1/admin/security/sign-out-user", apiMiddleware(handleSignOutUserEverywhere))
	http.HandleFunc("POST /api/v1/admin/security/sign-out-all", apiMiddleware(handleSignOutAllUsers))
	http.HandleFunc("POST /api/v1/admin/security/freeze-exports", apiMiddleware(handleFreezeExports))
	http.HandleFunc("POST /api/v1/admin/security/freeze-integrations", apiMiddleware(handleFreezeIntegrations))
	http.HandleFunc("POST /api/v1/admin/security/read-only", apiMiddleware(handleReadOnlyMode)) // 49.12.3
	http.HandleFunc("GET /api/v1/admin/security/sessions", apiMiddleware(handleListPrivilegedSessions))
	http.HandleFunc("POST /api/v1/admin/security/sessions/end", apiMiddleware(handleEndPrivilegedSession))
	// Stage 49.11.6 / 49.12.5: optional security-event export, notification decisions.
	http.HandleFunc("GET /api/v1/admin/security/export", apiMiddleware(handleSecurityExportStatus))
	http.HandleFunc("POST /api/v1/admin/security/export", apiMiddleware(handleSecurityExportSave))
	http.HandleFunc("POST /api/v1/admin/security/export/test", apiMiddleware(handleSecurityExportTest))
	http.HandleFunc("POST /api/v1/admin/security/export/backfill", apiMiddleware(handleSecurityExportBackfill))
	http.HandleFunc("GET /api/v1/admin/security/notify/matrix", apiMiddleware(handleNotifyMatrix))
	http.HandleFunc("POST /api/v1/admin/security/notify/matrix", apiMiddleware(handleNotifyMatrixSave))
	http.HandleFunc("GET /api/v1/admin/security/notify/decisions", apiMiddleware(handleNotifyDecisions))
	http.HandleFunc("POST /api/v1/admin/security/notify/incidents", apiMiddleware(handleNotifyIncidentOpen))
	http.HandleFunc("POST /api/v1/admin/security/notify/decide", apiMiddleware(handleNotifyDecide))
	http.HandleFunc("POST /api/v1/admin/security/notify/review", apiMiddleware(handleNotifyReview))
	http.HandleFunc("GET /api/v1/admin/security/notify/approvers", apiMiddleware(handleNotifyApprovers))

	// Stage 49.6.8 - data-subject rights request lifecycle (engines/privacy_rights.go).
	http.HandleFunc("POST /api/v1/admin/privacy/requests", apiMiddleware(handleCreateDataSubjectRequest))
	http.HandleFunc("GET /api/v1/admin/privacy/requests", apiMiddleware(handleListDataSubjectRequests))
	http.HandleFunc("POST /api/v1/admin/privacy/requests/{id}/decide", apiMiddleware(handleDecideDataSubjectRequest))
	http.HandleFunc("POST /api/v1/admin/privacy/requests/{id}/execute", apiMiddleware(handleExecuteDataSubjectRequest))
	http.HandleFunc("POST /api/v1/admin/privacy/legal-hold", apiMiddleware(handleSetSubjectLegalHold))

	// Ask 170 group I: retention (170.38), masked copy (170.40), data quality (170.41).
	http.HandleFunc("GET /api/v1/admin/data-governance/retention", apiMiddleware(handleListRetentionPolicies))
	http.HandleFunc("PUT /api/v1/admin/data-governance/retention", apiMiddleware(handleSaveRetentionPolicy))
	http.HandleFunc("POST /api/v1/admin/data-governance/masked-copy", apiMiddleware(handleMaskedCopy))
	http.HandleFunc("GET /api/v1/data-quality", apiMiddleware(handleListDataQuality))
	http.HandleFunc("POST /api/v1/data-quality/scan", apiMiddleware(handleScanDataQuality))
	http.HandleFunc("POST /api/v1/data-quality/{id}/status", apiMiddleware(handleSetDataQualityStatus))
	http.HandleFunc("GET /api/v1/heals", apiMiddleware(handleListHeals))
	http.HandleFunc("GET /api/v1/heals/{id}/records", apiMiddleware(handleHealRecords))
	http.HandleFunc("POST /api/v1/heals/{id}/run", apiMiddleware(handleRunHeal))
	http.HandleFunc("POST /api/v1/heals/past-names/preview", apiMiddleware(handlePastRenamePreview))
	http.HandleFunc("POST /api/v1/heals/past-names/apply", apiMiddleware(handlePastRenameApply))

	// Industry Configuration & Preset Profiler
	http.HandleFunc("GET /api/v1/admin/industries", apiMiddleware(handleGetIndustries))
	http.HandleFunc("POST /api/v1/admin/industry", apiMiddleware(handleSwitchIndustry))
	http.HandleFunc("GET /api/v1/admin/industry/lock", apiMiddleware(handleGetIndustryLock))
	// Stage 66: ranked HSN/SAC codes (and their GST rates) for the item being named.
	http.HandleFunc("GET /api/v1/hsn/suggest", apiMiddleware(handleHSNSuggest))

	// Bulk CSV Import
	http.HandleFunc("POST /api/v1/import/{doctype}", apiMiddleware(handleBulkImport))
	http.HandleFunc("GET /api/v1/import/{doctype}/template", apiMiddleware(handleGetImportTemplate))
	http.HandleFunc("GET /api/v1/import/{doctype}/load-order", apiMiddleware(handleImportLoadOrder))
	// 419.2: a file's columns recognised before it is staged.
	http.HandleFunc("POST /api/v1/import/{doctype}/detect-columns", apiMiddleware(handleImportDetectColumns))
	// Stage 55.11: resume an import from its failed rows.
	http.HandleFunc("GET /api/v1/import-jobs/{id}", apiMiddleware(handleImportJobSummary))
	http.HandleFunc("GET /api/v1/import-jobs/{id}/failed-rows.csv", apiMiddleware(handleImportJobFailedRows))
	http.HandleFunc("POST /api/v1/import-jobs/{id}/resume", apiMiddleware(handleResumeImportJob))
	// Stage 47.13.1: staged imports.
	http.HandleFunc("POST /api/v1/import-batches", apiMiddleware(handleImportBatchCreate))
	http.HandleFunc("GET /api/v1/import-batches", apiMiddleware(handleImportBatchList))
	http.HandleFunc("GET /api/v1/import-batches/{id}", apiMiddleware(handleImportBatchGet))
	http.HandleFunc("GET /api/v1/import-batches/{id}/rows", apiMiddleware(handleImportBatchRows))
	http.HandleFunc("POST /api/v1/import-batches/{id}/validate", apiMiddleware(handleImportBatchValidate))
	http.HandleFunc("POST /api/v1/import-batches/{id}/preview", apiMiddleware(handleImportBatchPreview))
	http.HandleFunc("POST /api/v1/import-batches/{id}/approve", apiMiddleware(handleImportBatchApprove))
	http.HandleFunc("POST /api/v1/import-batches/{id}/commit", apiMiddleware(handleImportBatchCommit))
	http.HandleFunc("POST /api/v1/import-batches/{id}/reconcile", apiMiddleware(handleImportBatchReconcile))
	http.HandleFunc("POST /api/v1/import-batches/{id}/discard", apiMiddleware(handleImportBatchDiscard))
	http.HandleFunc("POST /api/v1/import-batches/{id}/resume", apiMiddleware(handleImportBatchResume))
	// 297.2: a large import file goes up in pieces that survive a dropped line.
	http.HandleFunc("POST /api/v1/uploads", apiMiddleware(handleUploadStart))
	http.HandleFunc("GET /api/v1/uploads/{id}", apiMiddleware(handleUploadGet))
	http.HandleFunc("PUT /api/v1/uploads/{id}", apiMiddleware(handleUploadPiece))
	http.HandleFunc("/api/v1/logs/system", apiMiddleware(handleSystemLogs))
	// 206.3: Resolve on the System Errors fix list (Super Admin).
	http.HandleFunc("POST /api/v1/logs/system/resolve", apiMiddleware(handleResolveSystemFault))
	// 158.3: the app's uncaught browser errors, written to the System Log.
	http.HandleFunc("POST /api/v1/logs/browser-error", apiMiddleware(handleBrowserError))
	// 24.16: the deliberate-panic test endpoint is dev/test tooling only -
	// registered only outside production, matching the ENV-driven pattern
	// environments.json/promote.ps1 (Stage 14) already established.
	if os.Getenv("ENV") != "production" {
		http.HandleFunc("/api/v1/debug/panic", apiMiddleware(handleDebugPanic))
	}

	// Product-namespace SPA fallback (Stage 27): the frontend is one static
	// SPA with no server-rendered pages, so a direct request to a product
	// URL like /wms or /pims would otherwise 404 against the plain
	// http.FileServer below (no file by that name exists in public/). This
	// serves the same index.html for every known product prefix so a client
	// can be handed (or bookmark) a URL like xyzerp.com/wms directly - the
	// frontend then reads location.pathname on boot to decide which
	// product's nav to show (see public/app.js's boot sequence). Driven
	// entirely by engines.ProductPackages, so a future product added there
	// gets a working URL with no route-table edit needed here. This is
	// purely a navigation convenience - actual access control is still
	// enforced server-side by moduleGate on every API route, never by the
	// URL itself.
	spaShell := func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, "./public/index.html") }
	for _, pkg := range engines.ProductPackages {
		prefix := pkg.URLPrefix
		http.HandleFunc("GET "+prefix, spaShell)
		http.HandleFunc("GET "+prefix+"/{rest...}", spaShell)
	}
	// Stage 39.4: /help and /help/<slug> are the Knowledge Center's own URLs,
	// served by the same SPA shell so an article link can be shared, bookmarked
	// or opened cold. The shell then fetches the article through the
	// authenticated help API - the URL carries no content by itself.
	http.HandleFunc("GET /help", spaShell)
	http.HandleFunc("GET /help/{rest...}", spaShell)

	// Serve Static Files. Stage 49.1.2: wrapped so a directory with no
	// index.html 404s instead of returning Go's generated file listing -
	// public/components and public/profiles were both enumerable
	// unauthenticated before this. See static_fileserver.go.
	// 283.1: scripts and stylesheets go out without their comments; the files
	// on disk keep them. See internal/webasset.
	fs := http.FileServer(noDirectoryListing(webasset.FileSystem(http.Dir("./public"))))
	http.Handle("/", onlyReadMethods(fs))
	// 73.D.23: browsers ask for /favicon.ico on every page that names no icon
	// (it 404'd); the icon is public/favicon.png.
	http.HandleFunc("GET /favicon.ico", handleFaviconRedirect)

}

func runHTTPServer(cancelWorkers context.CancelFunc) {
	// Stage 14.9: PORT is what lets dev/test/live (and any throwaway
	// verification instance) run the exact same binary side by side on one
	// machine. Defaults to 8080 so every existing deployment/doc/script that
	// assumes the old hardcoded port keeps working unchanged.
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Stage 28.4: HOST binds the listener to a specific interface. Empty (the
	// default) keeps the historical all-interfaces bind (":"+port); behind Caddy
	// (deploy/Caddyfile) set HOST=127.0.0.1 so only the local reverse proxy can
	// reach the Go process and nothing hits it directly from the network.
	host := os.Getenv("HOST")

	// Stage 96: on Windows an empty HOST binds loopback instead. Windows is only
	// ever a dev/test box (production and the Docker image are Linux), and an
	// all-interfaces bind makes Windows Firewall stop every freshly built
	// erp-server.exe with an "allow public and private networks?" dialog.
	// HOST=0.0.0.0 opts back in, e.g. to reach a dev server from a phone.
	if host == "" && runtime.GOOS == "windows" {
		host = "127.0.0.1"
	}

	// 24.13: explicit timeouts instead of the bare ListenAndServe's
	// unbounded defaults - a slow/stalled client can no longer hold a
	// connection (and the goroutine/DB-conn behind it) open indefinitely.
	// WriteTimeout is generous enough to not clip legitimate long-running
	// report/export requests (Stage 20 Track B.4's async export exists
	// precisely for the ones that would otherwise be too slow for this).
	// Stage 40.4: compression and static caching wrap the whole mux, outside
	// securityHeaders, so every response - static asset and API alike - gets
	// them on every access path (the SSH tunnel straight to this port as much
	// as the Caddy-proxied one). Order matters: staticAssetCache sets headers
	// before the handler runs, compressResponses must see the Content-Type the
	// handler sets, and securityHeaders stays innermost so its headers are on
	// the response either way.
	//
	// Stage 44.10: tenantHostGate sits inside securityHeaders and outside the
	// mux. Inside, so its 404 still carries the security headers; outside the
	// mux, so it covers the SPA shell and the static files too - a browser
	// asks for those first, and they never pass through apiMiddleware. It is
	// inert unless TENANT_BASE_DOMAIN is set.
	// 49.10.5: the connection bounds live in server_limits.go.
	srv := newHTTPServer(host+":"+port, staticAssetCache(appBuildHeader(compressResponses(securityHeaders(tenantHostGate(apiMethodNotAllowed(http.DefaultServeMux)))))))

	// 24.15: graceful shutdown - SIGINT/SIGTERM stops accepting new
	// connections, lets in-flight requests finish (bounded by the context
	// timeout below), and tells every background worker to stop, instead of
	// a process kill dropping everything mid-flight with no warning.
	shutdownComplete := make(chan struct{})
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		sig := <-sigCh
		log.Printf("Received %v, shutting down gracefully...", sig)

		// BLD-052: fail readiness first, so a load balancer stops sending new
		// requests here before srv.Shutdown starts refusing them.
		markShuttingDown()

		cancelWorkers()

		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancelShutdown()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("Graceful shutdown did not complete cleanly: %v", err)
		}
		close(shutdownComplete)
	}()

	log.Printf("Starting ERP Server on http://localhost:%s\n", port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Server failed to start: %v", err)
	}
	<-shutdownComplete
	log.Println("Server stopped.")
}

// REST HANDLERS
