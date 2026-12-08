package engines

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// Items 406.1-406.3 and 406.5: every change to a record writes one audit row
// in the change's own transaction, naming the person (or System, a job or
// support); an approval names the decider and leaves the maker in updated_by;
// a log line's own changes write nothing; and the Audit trail report reads it
// all back, filtered, to the audit log right only.
func TestAuditTrailRecordsEveryChange(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.DB.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	maxSeq := func() (n int64) {
		db.DB.QueryRow("SELECT COALESCE(MAX(seq), 0) FROM " + schema + ".audit_logs").Scan(&n)
		return
	}
	type auditRow struct{ user, action, details, entType, entID string }
	rowsSince := func(since int64) []auditRow {
		t.Helper()
		rows, err := db.DB.Query(`SELECT user_id, action, COALESCE(details, ''), COALESCE(entity_type, ''), COALESCE(entity_id, '')
			FROM `+schema+`.audit_logs WHERE seq > $1 ORDER BY seq`, since)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []auditRow
		for rows.Next() {
			var r auditRow
			if err := rows.Scan(&r.user, &r.action, &r.details, &r.entType, &r.entID); err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		return out
	}
	expectOne := func(step string, since int64, want auditRow) {
		t.Helper()
		got := rowsSince(since)
		if len(got) != 1 || got[0] != want {
			t.Fatalf("%s: rows %+v, want exactly %+v", step, got, want)
		}
	}
	const id = "AT406-1"
	makerData := `{"code": "AT406-1", "name": "Red"}`

	// Created: the maker, and no copy of the record's values (406.5).
	since := maxSeq()
	exec(`INSERT INTO `+schema+`.documents (id, doctype, data, status, created_by, updated_by) VALUES ($1, 'Brand', $2, 'Draft', 'maker1', 'maker1')`, id, makerData)
	expectOne("create", since, auditRow{"maker1", "CREATE_Brand", "Created Document ID: " + id, "Brand", id})

	// A change that fails leaves no row: the row is in the change's own transaction.
	since = maxSeq()
	tx, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE `+schema+`.documents SET status = 'Gone', updated_by = 'manager1' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	if got := rowsSince(since); len(got) != 0 {
		t.Fatalf("a rolled-back change left %d audit row(s)", len(got))
	}

	// Deleted and restored, named by the statement.
	since = maxSeq()
	exec(`UPDATE `+schema+`.documents SET deleted_at = CURRENT_TIMESTAMP, updated_by = 'manager1' WHERE id = $1`, id)
	expectOne("soft delete", since, auditRow{"manager1", "DELETE_Brand", "Deleted Document ID: " + id, "Brand", id})
	since = maxSeq()
	exec(`UPDATE `+schema+`.documents SET deleted_at = NULL, updated_by = 'manager1', edit_reason = 'deleted by mistake' WHERE id = $1`, id)
	expectOne("restore", since, auditRow{"manager1", "RESTORE_Brand", "Restored Document ID: " + id + " (reason: deleted by mistake)", "Brand", id})
	exec(`UPDATE `+schema+`.documents SET updated_by = 'maker1' WHERE id = $1`, id) // the maker again, as the approval round expects

	// An approval names the decider in the audit row and leaves updated_by
	// on the maker, which the next round's maker-checker check reads (406.3).
	since = maxSeq()
	if err := setDocumentStatusBy(tenantID, "checker1", "Brand", id, "Approved", map[string]interface{}{"code": id, "name": "Red"}); err != nil {
		t.Fatalf("setDocumentStatusBy: %v", err)
	}
	expectOne("approval", since, auditRow{"checker1", "UPDATE_Brand", `Fields changed: {"status": {"new": "Approved", "old": null}} for Document ID: ` + id, "Brand", id})
	var updatedBy string
	db.DB.QueryRow(`SELECT COALESCE(updated_by, '') FROM `+schema+`.documents WHERE id = $1`, id).Scan(&updatedBy)
	if updatedBy != "maker1" {
		t.Errorf("after the approval updated_by is %q, want the maker, maker1", updatedBy)
	}

	// A job names itself for its transaction; with no name a change is the
	// system's, and the record's last editor stays as it was.
	since = maxSeq()
	tx, err = db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := SetAuditActorTx(tx, "system:job:shopify_sync"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE `+schema+`.documents SET status = 'Active' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	expectOne("job", since, auditRow{"system:job:shopify_sync", "UPDATE_Brand", `Fields changed: {"status": {"new": "Active", "old": "Approved"}} for Document ID: ` + id, "Brand", id})
	since = maxSeq()
	exec(`UPDATE `+schema+`.documents SET status = 'Inactive' WHERE id = $1`, id)
	expectOne("unnamed", since, auditRow{"system", "UPDATE_Brand", `Fields changed: {"status": {"new": "Inactive", "old": "Active"}} for Document ID: ` + id, "Brand", id})
	db.DB.QueryRow(`SELECT COALESCE(updated_by, '') FROM `+schema+`.documents WHERE id = $1`, id).Scan(&updatedBy)
	if updatedBy != "maker1" {
		t.Errorf("an unnamed change moved updated_by to %q", updatedBy)
	}

	// Support's fix shows as support, with its reason.
	since = maxSeq()
	exec(`UPDATE `+schema+`.documents SET data = $2, updated_by = $3, edit_reason = 'typo' WHERE id = $1`, id,
		`{"code": "AT406-1", "name": "Ruby", "status": "Approved"}`, PlatformSupportUsername)
	if got := rowsSince(since); len(got) != 1 || got[0].user != PlatformSupportUsername {
		t.Fatalf("support's change: %+v", got)
	}

	// A log line's own changes are bookkeeping: no row on create or update (406.5).
	since = maxSeq()
	exec(`INSERT INTO ` + schema + `.documents (id, doctype, data, status, created_by) VALUES ('AT406-LOG', 'NotificationLog', '{"to": "x"}', 'Queued', 'system')`)
	exec(`UPDATE ` + schema + `.documents SET status = 'Sent', data = '{"to": "x", "sent": true}' WHERE id = 'AT406-LOG'`)
	if got := rowsSince(since); len(got) != 0 {
		t.Errorf("a notification's create and delivery wrote %d audit row(s): %+v", len(got), got)
	}

	// Removed for good: one row per record type, no data, named by erp.actor.
	since = maxSeq()
	tx, err = db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	SetAuditActorTx(tx, "system:job:retention")
	if _, err := tx.Exec(`DELETE FROM `+schema+`.documents WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	expectOne("purge", since, auditRow{"system:job:retention", "DELETE_Brand", "Removed for good Document ID: " + id, "Brand", id})

	// The report: newest first, with who, from where and old → new in words.
	var wantModule string
	db.DB.QueryRow(`SELECT COALESCE(pm.display_name, '') FROM ` + schema + `.doctype_meta dm
		LEFT JOIN public.modules pm ON pm.module_key = dm.module_key WHERE dm.name = 'Brand'`).Scan(&wantModule)
	if wantModule == "" {
		t.Fatal("Brand has no module in a new client; the trail's Module column would be blank")
	}
	run := func(p map[string]string, limit int) ([]map[string]interface{}, int) {
		t.Helper()
		rows, total, err := auditTrailPage(tenantID, p, ReportPage{Limit: limit})
		if err != nil {
			t.Fatalf("auditTrailPage %v: %v", p, err)
		}
		return rows, total
	}
	rows, total := run(map[string]string{"record": id}, 100)
	wantActs := []string{"Removed for good", "Changed", "Status", "Status", "Status", "Restored", "Deleted", "Created"}
	wantWho := []string{"System · retention", "System · support", "System", "System · shopify_sync", "checker1", "manager1", "manager1", "maker1"}
	wantFrom := []string{"Job", "Support", "System", "Job", "Screen", "Screen", "Screen", "Screen"}
	if len(rows) != len(wantActs) || total != len(wantActs) {
		t.Fatalf("trail for %s: %d rows (total %d), want %d: %+v", id, len(rows), total, len(wantActs), rows)
	}
	for i, r := range rows {
		if r["action"] != wantActs[i] || r["who"] != wantWho[i] || r["source"] != wantFrom[i] || r["module"] != wantModule || r["record_type"] != "Brand" {
			t.Errorf("row %d: %v / %v / %v / %v / %v, want %s / %s / %s / %s / Brand", i, r["action"], r["who"], r["source"], r["module"], r["record_type"],
				wantActs[i], wantWho[i], wantFrom[i], wantModule)
		}
		if r["record_doctype"] != "Brand" || r["record_id"] != id {
			t.Errorf("row %d does not link the record: %v", i, r)
		}
	}
	if rows[1]["change"] != "name: Red → Ruby" || rows[1]["reason"] != "typo" {
		t.Errorf("support's change reads %q, reason %q", rows[1]["change"], rows[1]["reason"])
	}
	if rows[4]["change"] != "status: (blank) → Approved" {
		t.Errorf("the approval reads %q", rows[4]["change"])
	}

	// Filters.
	for _, c := range []struct {
		p    map[string]string
		want int
	}{
		{map[string]string{"record": id, "action": "Status"}, 3},
		{map[string]string{"record": id, "by": "System"}, 3},
		{map[string]string{"record": id, "by": "Support"}, 1},
		{map[string]string{"record": id, "by": "Person"}, 4},
		{map[string]string{"record": id, "who": "CHECKER"}, 1},
		{map[string]string{"record": id, "module": wantModule, "record_type": "bra"}, 8},
		{map[string]string{"record": id, "module": "no such module"}, 0},
		{map[string]string{"record": "at406-1"}, 8},
		{map[string]string{"record_type": "Brand", "from": "2000-01-01", "to": "2000-01-02"}, 0},
		{map[string]string{"record_type": "NotificationLog"}, 0},
	} {
		if rows, total := run(c.p, 100); len(rows) != c.want || total != c.want {
			t.Errorf("filter %v: %d rows (total %d), want %d", c.p, len(rows), total, c.want)
		}
	}
	if rows, total := run(map[string]string{"record": id}, 2); len(rows) != 2 || total != 8 {
		t.Errorf("a page of 2: %d rows, total %d; want 2 of 8", len(rows), total)
	}
	if rows, _, _ := auditTrailPage(tenantID, map[string]string{"record": id}, ReportPage{Limit: 1, Desc: true}); len(rows) != 1 || rows[0]["action"] != "Created" {
		t.Errorf("oldest first starts with %v, want Created", rows)
	}

	// The audit log right: an Auditor reads the trail with old and new
	// values; a cashier is refused.
	_, got, masked, err := RunReport(tenantID, AuditTrailReportID, "Auditor", "auditor1", map[string]string{"record": id})
	if err != nil {
		t.Fatalf("Auditor run: %v", err)
	}
	if len(got) != 8 || masked || got[1]["change"] != "name: Red → Ruby" {
		t.Errorf("Auditor run: %d rows, masked %v, change %v", len(got), masked, got[1]["change"])
	}
	_, _, _, err = RunReport(tenantID, AuditTrailReportID, RoleCashier, "cashier1", map[string]string{"record": id})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Code != "GLOBAL-0011" || !strings.Contains(ve.Message, "audit log right") {
		t.Errorf("a cashier's run: %v, want GLOBAL-0011 naming the audit log right", err)
	}
}

func TestAuditTrailLabels(t *testing.T) {
	for _, c := range []struct{ user, name, who, by, from string }{
		{"", "", "System", "System", "System"},
		{"system", "", "System", "System", "System"},
		{"system:job:report_export", "", "System · report_export", "System", "Job"},
		{"system:shopify_webhook", "", "System · shopify_webhook", "System", "Webhook"},
		{"system:csv_import", "", "System · csv_import", "System", "Import"},
		{PlatformSupportUsername, "", "System · support", "Support", "Support"},
		{"u-17", "asha", "asha", "Person", "Screen"},
		{"manager1", "", "manager1", "Person", "Screen"},
	} {
		who, by := auditTrailWho(c.user, c.name)
		if who != c.who || by != c.by || auditTrailSource(c.user, "") != c.from {
			t.Errorf("%q: who %q by %q from %q, want %q %q %q", c.user, who, by, auditTrailSource(c.user, ""), c.who, c.by, c.from)
		}
	}
	if auditTrailSource("manager1", "Store tablet") != "Store tablet" {
		t.Error("a recorded device is the source")
	}
	for raw, want := range map[string]string{"LOGIN": "Signed in", "LOGIN_FAILED": "Sign-in failed", "COUPON_PRINTED": "Coupon printed",
		"CREATE_ReportExportJob": "Exported", "": "Other"} {
		fallback := "Other"
		if raw == "CREATE_ReportExportJob" {
			fallback = "Exported"
		}
		if got := auditTrailActionLabel(raw, fallback); got != want {
			t.Errorf("%q reads %q, want %q", raw, got, want)
		}
	}
	change, reason := auditTrailChange(`Fields changed: {"mrp": {"new": 120, "old": 100}, "lines": {"new": [1, 2], "old": [1]}, "updated_at": {"new": "x", "old": "y"}} for Document ID: P1 (reason: price fix)`)
	if change != "lines: (1 lines) → (2 lines); mrp: 100 → 120" || reason != "price fix" {
		t.Errorf("change %q reason %q", change, reason)
	}
	if change, _ := auditTrailChange("Signed in from 10.0.0.1"); change != "Signed in from 10.0.0.1" {
		t.Errorf("an event's details read %q", change)
	}
}

// 406.5: a year stays in audit_logs; older hours move to the encrypted
// archive (a client with no policy of its own reads the shipped one), and the
// report reads them back when its dates reach them - checked first, so a
// tampered archive is an error, never a quiet gap.
func TestAuditTrailReadsTheArchive(t *testing.T) {
	tenantID, schema, cleanup, _ := gateEntryTestTenant(t)
	defer cleanup()
	t.Setenv("AUDIT_ARCHIVE_DIR", t.TempDir())

	if p, err := currentRetentionPolicy(schema); err != nil || p == nil || p.Version != 0 || p.HotWindowDays != 365 || p.ArchiveAfterDays != 365 || p.DeleteAfterDays.Valid {
		t.Fatalf("a client with no policy row reads the shipped default (a year, never deleted): %+v %v", p, err)
	}
	// This client archives after the engine's floor, so a row 60 days old moves.
	if _, err := db.DB.Exec("INSERT INTO "+schema+".audit_retention_policy (version, hot_window_days, archive_after_days, approved_by, note) VALUES (1, $1, $1, 'test', '406.5 test')", minArchiveAfterDays); err != nil {
		t.Fatal(err)
	}
	old := time.Now().UTC().AddDate(0, 0, -60)
	// Seal what the setup wrote. In real life that checkpoint came an hour
	// before the old row; date it so, since the report finds an archive's
	// hours from the checkpoints either side.
	if first, err := WriteAuditCheckpoint(tenantID, "Periodic"); err != nil {
		t.Fatal(err)
	} else if first != nil {
		if _, err := db.DB.Exec("UPDATE "+schema+".audit_checkpoints SET created_at = $1 WHERE id = $2", old.Add(-time.Hour), first.ID); err != nil {
			t.Fatal(err)
		}
	}
	writeBackdatedAuditRow(t, tenantID, schema, "system:job:import", "UPDATE_Item", "Success",
		`Fields changed: {"mrp": {"old": 100, "new": 120}} for Document ID: ITM-OLD`, old)
	cp, err := WriteAuditCheckpoint(tenantID, "Periodic")
	if err != nil || cp == nil {
		t.Fatalf("checkpoint over the old row: %v %v", cp, err)
	}
	res, err := RunAuditArchive(tenantID, false)
	if err != nil {
		t.Fatal(err)
	}
	archiveID := ""
	for _, w := range res.Windows {
		if w.CheckpointID == cp.ID && w.Archived {
			archiveID = w.ArchiveID
		}
	}
	if archiveID == "" {
		t.Fatalf("the old hour was not archived: %+v", res.Windows)
	}
	var live int
	_ = db.DB.QueryRow("SELECT count(*) FROM " + schema + ".audit_logs WHERE details LIKE '%ITM-OLD%'").Scan(&live)
	if live != 0 {
		t.Fatalf("the archived row is still in audit_logs (%d)", live)
	}

	read := func(p map[string]string) ([]map[string]interface{}, error) {
		rows, _, err := auditTrailPage(tenantID, p, ReportPage{Limit: 50})
		return rows, err
	}
	around := map[string]string{"from": old.AddDate(0, 0, -2).Format("2006-01-02"), "to": old.AddDate(0, 0, 2).Format("2006-01-02")}
	rows, err := read(around)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["record"] != "ITM-OLD" || rows[0]["action"] != "Changed" ||
		!strings.HasPrefix(rows[0]["who"].(string), "System") || !strings.Contains(rows[0]["change"].(string), "100") || !strings.Contains(rows[0]["change"].(string), "120") {
		t.Fatalf("the archived change reads back like a live one: %+v", rows)
	}
	if rows, err := read(map[string]string{"from": around["from"]}); err != nil || len(rows) != 1 {
		t.Errorf("a From date alone reaches it too: %d rows, %v", len(rows), err)
	}
	if rows, err := read(map[string]string{}); err != nil || len(rows) != 0 {
		t.Errorf("the default 30 days reads no archive: %+v %v", rows, err)
	}
	if rows, err := read(map[string]string{"from": old.AddDate(0, 0, 5).Format("2006-01-02"), "to": old.AddDate(0, 0, 9).Format("2006-01-02")}); err != nil || len(rows) != 0 {
		t.Errorf("dates after the archived hour show nothing from it: %+v %v", rows, err)
	}

	var path string
	if err := db.DB.QueryRow("SELECT file_path FROM "+schema+".audit_archives WHERE id = $1", archiveID).Scan(&path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0xFF
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := read(around); err == nil || !strings.Contains(err.Error(), "failed its check") {
		t.Errorf("a tampered archive is an error, not a gap: %v", err)
	}
}
