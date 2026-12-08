package releasegate

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// 483.8: deploy/restore_drill.sh records a pass only when the integrity
// checker (erp-server -verify-restore) ran and agreed. It used to warn and
// pass when the binary was missing, so rows coming back counted as a verified
// recovery. The script runs for real here, with stand-ins for psql, openssl
// and pg_restore, and the gate's own Evidence type reads what it wrote.
func TestRestoreDrillPassesOnlyWithTheVerifier(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil || (runtime.GOOS == "windows" && strings.Contains(strings.ToLower(bash), `\system32\`)) {
		t.Skip("needs bash (Git Bash on Windows)")
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "deploy", "restore_drill.sh"))
	if err != nil {
		t.Fatal(err)
	}
	stubs := t.TempDir()
	stub := func(name, body string) string {
		p := filepath.Join(stubs, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	stub("psql", `case "$*" in *COUNT*) echo 5;; esac; exit 0`)
	stub("openssl", `exit 0`)
	stub("pg_restore", `cat >/dev/null; exit 0`)
	verifierOK := stub("erp-server-ok", `[ "$1" = -verify-restore ] || exit 2; echo "checks out"`)
	verifierFails := stub("erp-server-fail", `echo "FAIL: ledger does not balance"; exit 1`)
	verifierOld := stub("erp-server-old", `echo "flag provided but not defined: -verify-restore" >&2; exit 2`)

	run := func(erpBin string) (Evidence, int) {
		t.Helper()
		backups := t.TempDir()
		if err := os.WriteFile(filepath.Join(backups, "wholeops_erp_20261207.dump.enc"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		evidence := filepath.Join(backups, "evidence.json")
		cmd := exec.Command(bash, script)
		cmd.Env = append(os.Environ(),
			"PATH="+filepath.ToSlash(stubs)+string(os.PathListSeparator)+os.Getenv("PATH"),
			"DATABASE_URL=postgres://drill@localhost/live", "BACKUP_ENCRYPTION_KEY=k",
			"BACKUP_DIR="+filepath.ToSlash(backups), "DRILL_EVIDENCE_FILE="+filepath.ToSlash(evidence),
			"ERP_BIN="+filepath.ToSlash(erpBin))
		out, runErr := cmd.CombinedOutput()
		code := 0
		if ee, ok := runErr.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if runErr != nil {
			t.Fatalf("run drill: %v\n%s", runErr, out)
		}
		raw, err := os.ReadFile(evidence)
		if err != nil {
			t.Fatalf("no evidence written (exit %d): %v\n%s", code, err, out)
		}
		var ev Evidence
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatalf("evidence is not JSON: %v\n%s", err, raw)
		}
		return ev, code
	}

	if ev, code := run(verifierOK); ev.Result != "pass" || code != 0 {
		t.Fatalf("verifier ran and agreed: result %q exit %d (%s)", ev.Result, code, ev.Note)
	}
	for name, bin := range map[string]string{
		"missing": filepath.Join(stubs, "no-such-erp-server"),
		"failing": verifierFails,
		"too old": verifierOld,
	} {
		ev, code := run(bin)
		if ev.Result != "fail" || code == 0 {
			t.Errorf("verifier %s: result %q exit %d, want fail (%s)", name, ev.Result, code, ev.Note)
		}
		if name == "missing" && !strings.Contains(ev.Note, "not a verified recovery") {
			t.Errorf("verifier missing: note %q does not say the recovery is unverified", ev.Note)
		}
	}
}
