package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// 370.9 (ask 449): every keyed command, interrupted at each durable step the
// command key records, is listed on My work under a name a person knows, with
// its reference and the screen that holds it, and leaves the list once the
// same key is retried to the end:
//   - the handler dies part-way (a panic: nothing committed, the claim is failed);
//   - the handler answers 500 (rolled back, failed);
//   - the process stops after the work and before the key is recorded (the
//     claim stays started; past its lease it is "Outcome unknown").
//
// The commands come from routes.go, so a new keyed command is covered the day
// it is wired.
func TestEveryKeyedCommandIsListedWhenInterrupted(t *testing.T) {
	db.InitDB(testConnStr())
	src, err := os.ReadFile("routes.go")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	var commands []string
	for _, m := range regexp.MustCompile(`commandKeyed\("([a-z_.:]+)"`).FindAllStringSubmatch(string(src), -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			commands = append(commands, m[1])
		}
	}
	sort.Strings(commands)
	if len(commands) < 25 {
		t.Fatalf("found only %d keyed commands in routes.go", len(commands))
	}

	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	tenantID, schema := "cmdrec"+suffix, "tenant_cmdrec"+suffix
	defer func() {
		db.DB.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE")
		db.DB.Exec(`DELETE FROM public.tenants WHERE tenant_id = $1`, tenantID)
		db.DB.Exec(`DELETE FROM public.tenant_lifecycle_events WHERE tenant_id = $1`, tenantID)
		engines.InvalidateTenantLifecycleCache(tenantID)
	}()
	if _, err := engines.ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}

	const user = "u3709"
	call := func(command, key string, h http.HandlerFunc) (code int) {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/test/"+command, strings.NewReader(`{"n":1}`))
		r.Header.Set("Resolved-Tenant-ID", tenantID)
		r.Header.Set("Resolved-User-ID", user)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		func() {
			defer func() { _ = recover() }() // the "process" died; the wrapper failed the claim on the way out
			commandKeyed(command, h)(w, r)
		}()
		return w.Code
	}
	rowFor := func(ref string) *engines.TaskInboxItem {
		items, err := engines.RecoveryExceptionItems(tenantID, user, engines.StoreAccess{All: true})
		if err != nil {
			t.Fatalf("RecoveryExceptionItems: %v", err)
		}
		for i := range items {
			if items[i].DocID == ref {
				return &items[i]
			}
		}
		return nil
	}
	check := func(command, ref, state, why string) {
		t.Helper()
		row := rowFor(ref)
		if row == nil {
			t.Errorf("%s %s: not on My work", command, why)
			return
		}
		if row.State != state || strings.HasPrefix(row.Title, command+":") || !strings.HasSuffix(row.Title, ": "+ref) || row.View == "" {
			t.Errorf("%s %s: row %+v, want %s under a person's name for it, its reference and a screen", command, why, *row, state)
		}
		// Only a command with no screen of its own opens the audit log.
		if row.View == "audit-logs" && command != "custom_orders.create" {
			t.Errorf("%s %s: opens the audit log, not its own screen", command, why)
		}
	}
	done := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}

	for i, command := range commands {
		// 1. Dies part-way.
		key := fmt.Sprintf("p%d-%s", i, suffix)
		call(command, key, func(http.ResponseWriter, *http.Request) { panic("killed mid-command") })
		check(command, key, engines.TxnFailed, "that died part-way")
		if code := call(command, key, done); code != http.StatusOK {
			t.Errorf("%s: the retry after a crash answered %d", command, code)
		} else if rowFor(key) != nil {
			t.Errorf("%s: still listed after the retry finished it", command)
		}

		// 2. Answers 500.
		key = fmt.Sprintf("e%d-%s", i, suffix)
		call(command, key, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })
		check(command, key, engines.TxnFailed, "that failed")
		if row := rowFor(key); row != nil && !strings.HasPrefix(row.Reason, "HTTP 500") {
			t.Errorf("%s: the failure's reason is lost: %q", command, row.Reason)
		}
		if call(command, key, done); rowFor(key) != nil {
			t.Errorf("%s: a failed command retried to the end is still listed", command)
		}

		// 3. Stopped after the work, before the key was recorded.
		key = fmt.Sprintf("u%d-%s", i, suffix)
		claim, err := engines.ClaimCommandRecordedAfter(tenantID, command, user+":"+key, engines.CommandDigest(map[string]string{"k": key}), "c3709")
		if err != nil || claim.Outcome != engines.ClaimAcquired {
			t.Fatalf("%s: claim %+v %v", command, claim, err)
		}
		if _, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.command_idempotency SET lease_expires_at = CURRENT_TIMESTAMP - interval '1 hour' WHERE idempotency_key = $1`, schema), claim.Key); err != nil {
			t.Fatal(err)
		}
		check(command, key, engines.TxnOutcomeUnknown, "that never answered")
		if err := engines.CompleteCommand(tenantID, claim.Key, "", map[string]interface{}{"status": 200}); err != nil {
			t.Fatal(err)
		}
		if rowFor(key) != nil {
			t.Errorf("%s: still listed once its outcome was recorded", command)
		}
	}
}
