package main

import "testing"

// 370.16: -sandbox only ever points at a scratch database named as one.
func TestSandboxURLSwapsOnlyTheDatabase(t *testing.T) {
	got, err := sandboxURL("postgres://dev:pw@localhost:5490/wholeops_erp?sslmode=disable", "erp_synth_sandbox")
	if err != nil || got != "postgres://dev:pw@localhost:5490/erp_synth_sandbox?sslmode=disable" {
		t.Fatalf("sandboxURL = %q, %v", got, err)
	}
	for _, name := range []string{"wholeops_erp", "erp_synth; DROP DATABASE x", "Erp_Synth", ""} {
		if _, err := sandboxURL("postgres://localhost/x", name); err == nil {
			t.Errorf("database %q was accepted", name)
		}
	}
	if _, err := sandboxURL("host=localhost dbname=x", "erp_synth_sandbox"); err == nil {
		t.Error("a key=value DATABASE_URL was accepted")
	}
}
