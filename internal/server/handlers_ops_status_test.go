package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"wholeops_erp/db"
)

// 330.1: minn's System Status said "Recovery-point target is breached" and
// "Restore drill is overdue" while the droplet backed up every night and a
// drill had passed two days before. The nightly writes public.backup_runs and
// the screen read only ops_run_log. Fresh runs in either table clear both
// warnings, and the nightly shows in the history.
func TestBackupStatusReadsTheLinuxNightly(t *testing.T) {
	db.InitDB(testConnStr())
	const host = "test-329-1-status"
	clean := func() {
		db.DB.Exec(`DELETE FROM public.backup_runs WHERE host = $1`, host)
		db.DB.Exec(`DELETE FROM public.ops_run_log WHERE environment = $1`, host)
	}
	clean()
	defer clean()
	now := time.Now().UTC()
	if _, err := db.DB.Exec(`INSERT INTO public.backup_runs (scope, outcome, file_name, host, started_at, finished_at)
		VALUES ('database', 'Success', 'wholeops_erp_test.dump.enc', $1, $2, $2)`, host, now); err != nil {
		t.Fatalf("seed backup_runs: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO public.ops_run_log (run_type, environment, status, detail, started_at, finished_at)
		VALUES ('restore_drill', $1, 'success', 'restores cleanly', $2, $2)`, host, now); err != nil {
		t.Fatalf("seed ops_run_log: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/ops/backup-status", nil)
	req.Header.Set("Resolved-Tenant-ID", "default")
	req.Header.Set("Resolved-Role", "Super Admin")
	rec := httptest.NewRecorder()
	handleBackupStatus(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("backup-status: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		LastBackupAt *string             `json:"last_backup_at"`
		Warnings     []map[string]string `json:"warnings"`
		History      []opsRunRow         `json:"history"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, w := range got.Warnings {
		t.Errorf("fresh backup and drill must clear the warnings, got %s", w["code"])
	}
	if got.LastBackupAt == nil {
		t.Error("last_backup_at must name the nightly")
	}
	var sawBackup bool
	for _, o := range got.History {
		if o.Environment == host && o.RunType == "backup" && o.Status == "success" && o.Detail == "wholeops_erp_test.dump.enc" {
			sawBackup = true
		}
	}
	if !sawBackup {
		t.Errorf("the nightly must show in the history as a successful backup, got %+v", got.History)
	}
}

// 380.2: a drill that failed for any reason showed DR-0212 "checksum
// verification did not match". Only a checksum failure says that now; any
// other failed drill or restore is DR-0215 and its message is its own detail.
func TestFailedRunCodeSaysWhyTheDrillFailed(t *testing.T) {
	cases := []struct {
		runType, detail, code, msg string
	}{
		{"restore_drill", "checksum mismatch - the backup file is corrupted.", "DR-0212", errorCatalog["DR-0212"].UserMessage},
		{"restore", "Checksum verification failed for 'x.dump'", "DR-0212", errorCatalog["DR-0212"].UserMessage},
		{"restore_drill", "  drill stopped before a result  ", "DR-0215", "Restore drill failed: drill stopped before a result"},
		{"restore_drill", "", "DR-0215", errorCatalog["DR-0215"].UserMessage},
		{"backup", "disk full", "DR-0211", errorCatalog["DR-0211"].UserMessage},
		{"tenant_export", "whatever", "", ""},
	}
	for _, c := range cases {
		code, msg := failedRunCode(c.runType, c.detail)
		if code != c.code || msg != c.msg {
			t.Errorf("%s %q: got %s %q, want %s %q", c.runType, c.detail, code, msg, c.code, c.msg)
		}
	}
	if errorCatalog["DR-0215"].UserMessage == "" {
		t.Error("DR-0215 must be in the catalog")
	}
}
