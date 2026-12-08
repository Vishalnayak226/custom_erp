package engines

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// Items 404.1 and 404.2: a failed channel sync is one inbox row per channel
// and part, cleared by the next good run; the run history is trimmed nightly.
func TestChannelSyncFailureTellsAdmins(t *testing.T) {
	tenantID, schema, cleanup, insert := gateEntryTestTenant(t)
	defer cleanup()
	insert("SHOP-A", "Channel", "Active", map[string]interface{}{"code": "SHOP-A", "platform": "Shopify"})
	insert("MYN-A", "Channel", "Active", map[string]interface{}{"code": "MYN-A", "platform": "Myntra"})
	insert("OLD-A", "Channel", "Inactive", map[string]interface{}{"code": "OLD-A", "platform": "Shopify"})
	run := func(channel, op, status, errText string, ago time.Duration) {
		t.Helper()
		id := NewDocID("CSR")
		body, _ := json.Marshal(map[string]interface{}{"code": id, "channel": channel, "operation": op, "status": status, "error": errText})
		if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by, created_at) VALUES ($1, 'ChannelSyncRun', $2, $3, 'system', CURRENT_TIMESTAMP - $4::interval)",
			id, body, status, fmt.Sprintf("%d seconds", int(ago.Seconds()))); err != nil {
			t.Fatal(err)
		}
	}
	items := func() []TaskInboxItem {
		t.Helper()
		got, err := ChannelSyncFailureItems(tenantID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := items(); len(got) != 0 {
		t.Fatalf("no runs, no rows: %+v", got)
	}

	run("SHOP-A", "Price Push", "Success", "", 3*time.Hour)
	run("SHOP-A", "Price Push", "Failed", "boom", 2*time.Hour)
	run("SHOP-A", "Price Push", "Failed", "Shopify said 401: invalid token shpat_abcdef0123456789 for this shop", time.Hour)
	run("SHOP-A", "Inventory Push", "Failed", "timeout", 2*time.Hour) // then a good run: cleared
	run("SHOP-A", "Inventory Push", "Success", "", time.Hour)
	run("MYN-A", "Inventory Push", "Failed", "timeout", 2*time.Hour) // then held for review: not a failure
	run("MYN-A", "Inventory Push", "Held", "", time.Hour)
	run("MYN-A", "Order Pull", "Failed", "", 30*time.Minute)
	run("OLD-A", "Price Push", "Failed", "boom", time.Hour)         // channel switched off
	run("SHOP-A", "Payout Sync", "Failed", "boom", 40*24*time.Hour) // not run for 40 days

	got := items()
	if len(got) != 2 {
		t.Fatalf("one row per failing part of an active channel, got %d: %+v", len(got), got)
	}
	myn, shop := got[0], got[1]
	if myn.Title != "MYN-A: Order Pull failed" || myn.View != "oms:settings" || myn.DocID != "MYN-A" || myn.Count != 1 ||
		myn.Reason != "The run failed with no message" || myn.Source != "Channels" || !myn.Overdue {
		t.Errorf("Myntra row: %+v", myn)
	}
	if shop.Title != "SHOP-A: Price Push failed 2 times" || shop.View != "shopify" || shop.DocID != "SHOP-A" || shop.DocType != "Channel" || shop.Count != 2 {
		t.Errorf("Shopify row: %+v", shop)
	}
	if !strings.Contains(shop.Reason, "401") || strings.Contains(shop.Reason, "abcdef0123456789") {
		t.Errorf("the reason is the latest error with the token hidden: %q", shop.Reason)
	}
	var firstFail time.Time
	if err := db.DB.QueryRow("SELECT created_at FROM " + schema + ".documents WHERE doctype = 'ChannelSyncRun' AND data->>'channel' = 'SHOP-A' AND data->>'operation' = 'Price Push' AND data->>'error' = 'boom'").Scan(&firstFail); err != nil {
		t.Fatal(err)
	}
	if !shop.WaitingSince.Equal(firstFail) {
		t.Errorf("waiting since the first failure in a row (%v), got %v", firstFail, shop.WaitingSince)
	}
	if shop.NextStep == "" {
		t.Errorf("the row says what to do")
	}

	// The next good run clears it; a new failure starts the count again.
	run("SHOP-A", "Price Push", "Success", "", 20*time.Minute)
	if got := items(); len(got) != 1 || got[0].DocID != "MYN-A" {
		t.Fatalf("the good run cleared Shopify's row: %+v", got)
	}
	run("SHOP-A", "Price Push", "Failed", "boom", 10*time.Minute)
	if got := items(); len(got) != 2 || got[1].Title != "SHOP-A: Price Push failed" || got[1].Count != 1 {
		t.Fatalf("a new failure is counted from the good run: %+v", got)
	}

	// The inbox lists them only for the scope that asks (administrators).
	countChannels := func(scope TaskInboxScope) int {
		inbox, err := ListTaskInbox(tenantID, scope)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, it := range inbox.Items {
			if it.Source == "Channels" {
				n++
			}
		}
		if n != inbox.Counts["channels"] {
			t.Errorf("count %d, rows %d", inbox.Counts["channels"], n)
		}
		return n
	}
	if n := countChannels(TaskInboxScope{Role: "Admin", Channels: true}); n != 2 {
		t.Errorf("administrators see 2 rows, got %d", n)
	}
	if n := countChannels(TaskInboxScope{Role: "Cashier"}); n != 0 {
		t.Errorf("others see none, got %d", n)
	}

	// A run is its own record: making one writes no audit row (406.5).
	var auditRows int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".audit_logs WHERE entity_type = 'ChannelSyncRun'").Scan(&auditRows)
	if auditRows != 0 {
		t.Errorf("a sync run writes no audit row, got %d", auditRows)
	}

	// The stored error is masked and capped (404.2).
	recordChannelSyncRun(tenantID, "SHOP-A", "Product Publish", "Failed", 0, 1, time.Now(),
		errors.New("token shpss_secret0123 refused; "+strings.Repeat("product failed. ", 400)))
	var stored string
	if err := db.DB.QueryRow("SELECT data->>'error' FROM " + schema + ".documents WHERE doctype = 'ChannelSyncRun' AND data->>'operation' = 'Product Publish'").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) > channelSyncRunErrorMax || strings.Contains(stored, "secret0123") || !strings.Contains(stored, "refused") {
		t.Errorf("stored error is masked and at most %d bytes: %d bytes %.40q", channelSyncRunErrorMax, len(stored), stored)
	}

	// 404.2: 90 days, a failed run a year, rounded to the day.
	run("SHOP-A", "Price Push", "Success", "", 100*24*time.Hour) // goes
	run("SHOP-A", "Price Push", "Held", "", 95*24*time.Hour)     // goes
	run("SHOP-A", "Price Push", "Success", "", 80*24*time.Hour)  // stays
	run("SHOP-A", "Price Push", "Failed", "x", 200*24*time.Hour) // stays: failed, under a year
	run("SHOP-A", "Price Push", "Failed", "x", 400*24*time.Hour) // goes
	var before int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".documents WHERE doctype = 'ChannelSyncRun'").Scan(&before)
	n, err := SweepChannelSyncRuns(tenantID)
	if err != nil || n != 3 {
		t.Fatalf("swept %d (%v), want 3", n, err)
	}
	var after int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".documents WHERE doctype = 'ChannelSyncRun'").Scan(&after)
	if after != before-3 {
		t.Errorf("%d runs left of %d, want 3 fewer", after, before)
	}
	if n, _ := SweepChannelSyncRuns(tenantID); n != 0 {
		t.Errorf("a second sweep the same day removes nothing, got %d", n)
	}
	// One audit row for the night's removal, naming the retention job.
	var who, details string
	var purgeRows int
	_ = db.DB.QueryRow("SELECT COUNT(*) FROM " + schema + ".audit_logs WHERE action = 'DELETE_ChannelSyncRun'").Scan(&purgeRows)
	_ = db.DB.QueryRow("SELECT user_id, details FROM "+schema+".audit_logs WHERE action = 'DELETE_ChannelSyncRun' ORDER BY created_at DESC LIMIT 1").Scan(&who, &details)
	if purgeRows != 1 || who != retentionActor || !strings.HasPrefix(details, "Removed for good 3 records: ") {
		t.Errorf("one removal row by %s, got %d rows: %q %q", retentionActor, purgeRows, who, details)
	}
}
