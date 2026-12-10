package engines

import (
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"
)

// 370.15: what an operator must act on, on the Control Panel. Each
// finding comes from a check that already exists - the backup, off-box and
// point-in-time monitors (alerting.go), the restore drill the go-live check
// reads (golive.go), alert delivery, certificates (cert_expiry.go), the
// deployments ledger, and each client's dead-lettered jobs, unsent events and
// failing channel syncs - so the page and the alert channel cannot disagree.
// Every finding names its owner, the next step and the runbook section that
// recovers it. Nothing here changes anything.

// HealthFinding is one row of the Needs action list.
type HealthFinding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"` // HealthCritical or HealthWarning
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	Owner    string `json:"owner"`
	Next     string `json:"next"`
	Runbook  string `json:"runbook,omitempty"` // a docs/ path with its section
	Client   string `json:"client,omitempty"`  // the client it belongs to; empty = the platform
}

const (
	HealthCritical = "critical"
	HealthWarning  = "warning"
)

const (
	runbookBackup   = "docs/operations/backup-restore.md#checking-that-the-nightly-backup-is-actually-running"
	runbookOffsite  = "docs/operations/backup-restore.md#off-box-copy-stage-7514-7516"
	runbookPITR     = "docs/operations/backup-restore.md#point-in-time-recovery-item-2902"
	runbookDrill    = "docs/operations/backup-restore.md#automated-monthly-restore-drill"
	runbookAlerting = "docs/operations/incident-runbook.md#3-automated-alerting"
	runbookRollback = "docs/operations/incident-runbook.md#5-rollback"
	runbookJobs     = "docs/operations/incident-runbook.md#5a-transaction-runbook-stage-13016-brd-141"
)

// PlatformOwner is the person every platform finding names: the alert
// responder the alert channel names too (incident runbook §2).
func PlatformOwner() string {
	if r := redactAndBoundLogField(strings.TrimSpace(os.Getenv(OpsAlertResponderEnv)), 120); r != "" {
		return r
	}
	return "Nobody named (set " + OpsAlertResponderEnv + ")"
}

// SystemHealthFindings lists what needs action now, critical first. A check
// that cannot be read becomes a finding of its own rather than silence.
func SystemHealthFindings(now time.Time) []HealthFinding {
	owner := PlatformOwner()
	out := []HealthFinding{}
	add := func(f HealthFinding) {
		if f.Owner == "" {
			f.Owner = owner
		}
		out = append(out, f)
	}
	if db.DB == nil {
		add(HealthFinding{Code: "DB_DOWN", Severity: HealthCritical, Title: "No database connection",
			Next: "Check the database service and the server's DATABASE_URL", Runbook: runbookRollback})
		return out
	}

	// Backups: the same reads the hourly monitor alerts on.
	fresh := CheckBackupFreshness()
	switch {
	case fresh.Err != "":
		add(HealthFinding{Code: "BACKUP_UNREADABLE", Severity: HealthCritical, Title: "Backup record unreadable", Detail: fresh.Err,
			Next: "Check public.backup_runs is reachable", Runbook: runbookBackup})
	case fresh.Configured && !fresh.Found:
		add(HealthFinding{Code: "BACKUP_STALE", Severity: HealthCritical, Title: "No nightly backup recorded",
			Next: "Install the nightly backup cron and run it once", Runbook: runbookBackup})
	case fresh.Found && now.Sub(fresh.Newest) > controlPanelBackupMaxAge:
		f := HealthFinding{Code: "BACKUP_STALE", Severity: HealthCritical,
			Title: fmt.Sprintf("Nightly backup %.0fh old", now.Sub(fresh.Newest).Hours()),
			Next:  "Run the backup by hand and read its log", Runbook: runbookBackup}
		if fresh.LastOutcome == "Failed" {
			f.Detail = "The latest run failed."
		}
		add(f)
	}
	if msg := offsiteBackupStaleMessage(fresh); msg != "" {
		add(HealthFinding{Code: "BACKUP_OFFSITE_STALE", Severity: HealthWarning, Title: "Off-box copy missing or old", Detail: msg,
			Next: "Check the bucket settings and the upload in the backup log", Runbook: runbookOffsite})
	}
	pitr := pitrAlerts(ReadPITRState(), now)
	codes := make([]string, 0, len(pitr))
	for code := range pitr {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		sev, title := HealthWarning, "Point-in-time base backup old"
		if code == "BACKUP_WAL_ARCHIVE_FAILED" {
			sev, title = HealthCritical, "Change log not archived"
		}
		add(HealthFinding{Code: code, Severity: sev, Title: title, Detail: pitr[code],
			Next: "Run pitr.sh status on the host", Runbook: runbookPITR})
	}

	// Restore evidence: a backup nobody has restored is not yet a backup.
	if drill, err := lastOpsRun("restore_drill"); err != nil {
		add(HealthFinding{Code: "DRILL_UNREADABLE", Severity: HealthWarning, Title: "Restore drill record unreadable", Detail: err.Error(),
			Next: "Check public.backup_runs and public.ops_run_log", Runbook: runbookDrill})
	} else if drill == nil && fresh.Configured {
		add(HealthFinding{Code: "DR-0213", Severity: HealthWarning, Title: "No restore drill recorded",
			Next: "Run the restore drill on the host", Runbook: runbookDrill})
	} else if drill != nil && now.Sub(drill.Finished) > drillFreshDay*24*time.Hour {
		add(HealthFinding{Code: "DR-0213", Severity: HealthWarning,
			Title: fmt.Sprintf("Restore drill %d days old", int(now.Sub(drill.Finished).Hours()/24)),
			Next:  "Run the restore drill on the host", Runbook: runbookDrill})
	}

	// Alert delivery: in production an alert must reach a named person.
	if IsProductionEnv() {
		st := OpsAlertDeliveryStatus()
		if !st.WebhookConfigured {
			add(HealthFinding{Code: "OBS-0215", Severity: HealthCritical, Title: "Alerts reach nobody",
				Next: "Set " + OpsAlertWebhookEnv + " on the server and restart", Runbook: runbookAlerting})
		}
		if !st.ResponderConfigured {
			add(HealthFinding{Code: "ALERT_NO_RESPONDER", Severity: HealthWarning, Title: "Alerts name no responder",
				Next: "Set " + OpsAlertResponderEnv + " on the server and restart", Runbook: runbookAlerting})
		}
	}

	// Certificates the server last checked.
	certs, _ := CertificateStatuses()
	for _, c := range certs {
		if !c.Expiring && c.Problem == "" {
			continue
		}
		f := HealthFinding{Code: "CERT_EXPIRING", Severity: HealthWarning, Title: "Certificate for " + c.Host,
			Detail: fmt.Sprintf("%d days left", c.DaysLeft), Next: "Check Caddy renewed it (journalctl -u caddy)", Runbook: runbookAlerting}
		if c.Problem != "" {
			f.Severity, f.Detail = HealthCritical, c.Problem
		}
		add(f)
	}

	// Releases: the newest release to each environment that failed.
	if rows, err := db.DB.Query(`SELECT DISTINCT ON (environment) environment, COALESCE(git_commit, ''), build_status, COALESCE(notes, '')
		FROM public.deployments ORDER BY environment, promoted_at DESC NULLS LAST`); err == nil {
		for rows.Next() {
			var env, commit, status, notes string
			if rows.Scan(&env, &commit, &status, &notes) == nil && status == "failed" {
				if len(commit) > 10 {
					commit = commit[:10]
				}
				add(HealthFinding{Code: "DEPLOY_FAILED", Severity: HealthCritical, Title: "Release to " + env + " failed",
					Detail: strings.TrimSpace(commit + " " + redactAndBoundLogField(notes, 200)),
					Next:   "Roll back to the last good release, then fix and release again", Runbook: runbookRollback})
			}
		}
		if err := rows.Err(); err != nil {
			log.Printf("SystemHealthFindings: rows: %v", err)
		}
		rows.Close()
	}

	out = append(out, clientHealthFindings()...)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Severity == HealthCritical && out[j].Severity != HealthCritical
	})
	return out
}

// clientHealthFindings are each working client's own stuck work: background
// jobs out of retries, events that were not sent, and channels whose syncs are
// failing. The client's admin owns them; the operator sees them first.
func clientHealthFindings() []HealthFinding {
	schemas, err := listTenantSchemas()
	if err != nil {
		return []HealthFinding{{Code: "CLIENTS_UNREADABLE", Severity: HealthWarning, Title: "Client list unreadable", Detail: err.Error(),
			Owner: PlatformOwner(), Next: "Check public.tenants"}}
	}
	names, tenantOf := map[string]string{}, map[string]string{}
	if rows, err := db.DB.Query(`SELECT schema_name, MIN(tenant_id), MIN(COALESCE(NULLIF(name, ''), tenant_id)) FROM public.tenants GROUP BY schema_name`); err == nil {
		for rows.Next() {
			var s, id, n string
			if rows.Scan(&s, &id, &n) == nil {
				names[s], tenantOf[s] = n, id
			}
		}
		if err := rows.Err(); err != nil {
			log.Printf("clientHealthFindings: rows: %v", err)
		}
		rows.Close()
	}
	var out []HealthFinding
	for _, schema := range schemas {
		if !validSQLIdentifier(schema) {
			continue
		}
		client := names[schema]
		if client == "" {
			client = schema
		}
		owner := client + " admin"
		var jobs, events int
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.async_jobs WHERE status IN ('DeadLettered', 'Quarantined')`, schema)).Scan(&jobs)
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.integration_event_outbox WHERE status = 'Failed'`, schema)).Scan(&events)
		if jobs > 0 {
			out = append(out, HealthFinding{Code: "JOBS_DEAD_LETTERED", Severity: HealthWarning, Client: client, Owner: owner,
				Title: fmt.Sprintf("Background jobs out of retries: %d", jobs),
				Next:  "Open Background Jobs, fix the cause, retry", Runbook: runbookJobs})
		}
		if events > 0 {
			out = append(out, HealthFinding{Code: "EVENTS_NOT_SENT", Severity: HealthWarning, Client: client, Owner: owner,
				Title: fmt.Sprintf("Partner events not sent: %d", events),
				Next:  "Open the Integration log, fix the endpoint, replay", Runbook: runbookJobs})
		}
		if tenantOf[schema] == "" {
			continue
		}
		channels, err := GetConnectorHealth(tenantOf[schema])
		if err != nil {
			continue
		}
		for _, h := range channels {
			if f, ok := connectorFinding(h); ok {
				f.Client, f.Owner = client, owner
				out = append(out, f)
			}
		}
	}
	return out
}

// connectorFinding says whether one channel needs a person: it cannot connect,
// or most of its syncs in the last day failed.
func connectorFinding(h ChannelHealth) (HealthFinding, bool) {
	switch {
	case !h.CredentialsSet:
		return HealthFinding{Code: "CHANNEL_NOT_CONNECTED", Severity: HealthWarning, Title: "Channel " + h.Channel + " not connected",
			Next: "Save its credentials in Settings, Integrations"}, true
	case h.Runs24h > 0 && h.FailureRate >= 0.5:
		return HealthFinding{Code: "CHANNEL_SYNC_FAILING", Severity: HealthWarning,
			Title:  fmt.Sprintf("Channel %s: %d of %d syncs failed", h.Channel, h.Failures24h, h.Runs24h),
			Detail: h.LastError, Next: "Run the channel's setup check, then sync again"}, true
	}
	return HealthFinding{}, false
}
