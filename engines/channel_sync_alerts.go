package engines

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"wholeops_erp/db"
)

// shopifyTokenPattern matches a Shopify access token or secret by its prefix.
var shopifyTokenPattern = regexp.MustCompile(`\bshp[a-z]{2,3}_[A-Za-z0-9]+`)

// Item 404.1 (ask 404, "how i will knw fails"): a failed channel sync tells
// the account's administrators. Each channel part (Order Pull, Price Push,
// Inventory Push, Payout Sync, ...) whose latest run failed is one row in
// their task inbox. The row is read from the run history every time, so there
// is never more than one per channel and part, the next good run clears it,
// and nothing is stored for it (406.5, least space).
//
// Item 404.2 (ask 404, "how much space"): the run history is trimmed every
// night - a run is kept 90 days, a failed run a year.

const (
	// channelSyncAlertDays bounds the runs the inbox reads: a part that has
	// not run for this long (a channel switched off) no longer raises a row.
	channelSyncAlertDays = 30
	// channelSyncRunKeepDays and channelSyncFailedKeepDays are 404.2's
	// retention.
	channelSyncRunKeepDays    = 90
	channelSyncFailedKeepDays = 365
	// channelSyncRunErrorMax caps the error text one run stores (a publish
	// that fails for many products joins every product's error).
	channelSyncRunErrorMax = 1024
	// channelSyncAlertReasonMax caps the error the inbox row shows.
	channelSyncAlertReasonMax = 200
)

// ChannelSyncFailureItems are the inbox rows for the channel parts whose
// latest run failed, on active channels. A Shopify channel's row opens its
// Shopify page; any other channel's opens OMS settings, where its health row
// and buttons are.
func ChannelSyncFailureItems(tenantID string) ([]TaskInboxItem, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	// runs: the window's runs. latest: each part's newest. last_good: each
	// part's newest run that did not fail. A failing part's row counts the
	// failures since its last good run and waits since the first of them.
	rows, err := db.DB.Query(fmt.Sprintf(`
		WITH runs AS (
		    SELECT data->>'channel' AS channel, COALESCE(data->>'operation', '') AS operation,
		           status, COALESCE(data->>'error', '') AS error, created_at
		      FROM %[1]s.documents
		     WHERE doctype = 'ChannelSyncRun' AND deleted_at IS NULL
		       AND created_at >= CURRENT_TIMESTAMP - ($1 || ' days')::interval
		), latest AS (
		    SELECT DISTINCT ON (channel, operation) channel, operation, status, error
		      FROM runs ORDER BY channel, operation, created_at DESC
		), last_good AS (
		    SELECT channel, operation, MAX(created_at) AS at FROM runs WHERE status <> 'Failed' GROUP BY channel, operation
		)
		SELECT l.channel, l.operation, l.error, LOWER(COALESCE(c.data->>'platform', '')), COUNT(*), MIN(r.created_at)
		  FROM latest l
		  JOIN %[1]s.documents c ON c.doctype = 'Channel' AND c.id = l.channel AND c.status = 'Active' AND c.deleted_at IS NULL
		  LEFT JOIN last_good g ON g.channel = l.channel AND g.operation = l.operation
		  JOIN runs r ON r.channel = l.channel AND r.operation = l.operation AND r.status = 'Failed'
		             AND (g.at IS NULL OR r.created_at > g.at)
		 WHERE l.status = 'Failed'
		 GROUP BY l.channel, l.operation, l.error, c.data->>'platform'
		 ORDER BY l.channel, l.operation`, schema), channelSyncAlertDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []TaskInboxItem
	for rows.Next() {
		var channel, operation, runErr, platform string
		var n int
		var since time.Time
		if err := rows.Scan(&channel, &operation, &runErr, &platform, &n, &since); err != nil {
			return nil, err
		}
		title := fmt.Sprintf("%s: %s failed", channel, operation)
		if n > 1 {
			title = fmt.Sprintf("%s: %s failed %d times", channel, operation, n)
		}
		view := "oms:settings"
		if platform == "shopify" {
			view = "shopify"
		}
		items = append(items, TaskInboxItem{
			Source: "Channels", Title: title, Reason: channelSyncAlertReason(runErr),
			DocType: "Channel", DocID: channel, View: view, Count: n,
			WaitingSince: since, Overdue: true, NextStep: "Fix the cause; the next good run clears it",
		})
	}
	return items, rows.Err()
}

// channelSyncAlertReason is the run's error as the inbox shows it: secrets
// masked, one line, short.
func channelSyncAlertReason(runErr string) string {
	runErr = strings.Join(strings.Fields(runErr), " ")
	if runErr == "" {
		return "The run failed with no message"
	}
	return redactAndBoundLogField(maskShopifyTokens(runErr), channelSyncAlertReasonMax)
}

// maskShopifyTokens hides a Shopify access token or secret (shpat_, shpss_,
// shpca_, ...) a provider error might echo; the generic log redaction only
// catches one written as token=... or after "Bearer".
func maskShopifyTokens(s string) string {
	return shopifyTokenPattern.ReplaceAllString(s, "shp…_[REDACTED]")
}

// channelSyncRunError is the error text one run stores: masked and capped.
func channelSyncRunError(runErr error) string {
	if runErr == nil {
		return ""
	}
	return redactAndBoundLogField(maskShopifyTokens(runErr.Error()), channelSyncRunErrorMax)
}

// SweepChannelSyncRuns removes runs past 404.2's retention: 90 days, or a
// year for a failed run. The cut-off is rounded to the start of the day, so
// the hourly sweep removes a day's runs once a night and the record removal
// writes one audit row a day, not one an hour. Nothing goes while the client
// is under legal hold (retentionDelete).
func SweepChannelSyncRuns(tenantID string) (int64, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return 0, err
	}
	return retentionDelete(tenantID, schema, "documents",
		`doctype = 'ChannelSyncRun' AND (created_at < date_trunc('day', LOCALTIMESTAMP) - ($1 || ' days')::interval
		   OR (status <> 'Failed' AND created_at < date_trunc('day', LOCALTIMESTAMP) - ($2 || ' days')::interval))`,
		channelSyncFailedKeepDays, channelSyncRunKeepDays)
}
