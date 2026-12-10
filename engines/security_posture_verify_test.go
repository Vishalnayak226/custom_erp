package engines

import (
	"fmt"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 496.15: the Security pane's "Verifier last ran" reads the scheduled
// verifier's runs from async_jobs. It read a "jobs" table no schema has, so
// a run that passed never showed.
func TestSecurityPostureShowsTheScheduledVerifierRun(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("job-496-15-%d", time.Now().UnixNano())
	// A day ahead, so it is later than any verifier event another test wrote.
	if _, err := db.DB.Exec(`INSERT INTO `+schema+`.async_jobs (id, job_type, status, result, completed_at, updated_at)
		VALUES ($1, $2, 'Succeeded', '{"intact": true, "verified": 3}', CURRENT_TIMESTAMP + INTERVAL '1 day', CURRENT_TIMESTAMP + INTERVAL '1 day')`,
		id, AuditVerifyJobType); err != nil {
		t.Fatalf("seed verifier run: %v", err)
	}
	t.Cleanup(func() { db.DB.Exec(`DELETE FROM `+schema+`.async_jobs WHERE id = $1`, id) })

	p, err := GetSecurityPosture("default")
	if err != nil {
		t.Fatalf("posture: %v", err)
	}
	if p.LastVerify == nil || p.LastVerify.Outcome != "Passed" {
		t.Fatalf("last verify = %+v, want the scheduled run that passed", p.LastVerify)
	}
}
