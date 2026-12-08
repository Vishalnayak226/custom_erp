package engines

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"wholeops_erp/db"
)

// 370.14: Server load meters each kind of load separately and splits the
// month's cost over active clients and completed transactions.

func TestServerCostSharesSplitTheMonth(t *testing.T) {
	perClient, per1000 := serverCostShares(30000, 3, 700) // 700 a week is 3,000 a month
	if perClient != 10000 || math.Abs(per1000-10000) > 0.001 {
		t.Fatalf("shares = %v per client, %v per 1,000", perClient, per1000)
	}
	if a, b := serverCostShares(0, 3, 700); a != 0 || b != 0 {
		t.Fatalf("an unset cost still split: %v %v", a, b)
	}
	if a, b := serverCostShares(30000, 0, 0); a != 0 || b != 0 {
		t.Fatalf("nothing to divide by still gave %v %v", a, b)
	}
}

func TestServerLoadCountsDueJobsAndCompletedTransactions(t *testing.T) {
	spInitDB()
	tag := strings.ToLower(NewDocID("t37014"))
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	job, key := "JOB-"+tag, "test.load:"+tag
	cleanup := func() {
		db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.async_jobs WHERE id = $1`, schema), job)
		db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.command_idempotency WHERE idempotency_key = $1`, schema), key)
	}
	cleanup()
	defer cleanup()

	before := ServerLoadNow()
	if before.PoolMax <= 0 {
		t.Fatalf("pool size not read: %+v", before)
	}
	if before.StatementSource != "off" && before.StatementSource != "pg_stat_statements" {
		t.Fatalf("statement source = %q", before.StatementSource)
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.async_jobs (id, job_type, status, next_attempt_at)
		VALUES ($1, 'test.37014', 'Pending', CURRENT_TIMESTAMP - interval '90 minutes')`, schema), job); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.command_idempotency (idempotency_key, command, request_digest, status, lease_expires_at, completed_at)
		VALUES ($1, 'test.load', 'd', 'Completed', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`, schema), key); err != nil {
		t.Fatal(err)
	}
	after := ServerLoadNow()
	if after.JobsDue < before.JobsDue+1 || after.OldestDueMins < 89 {
		t.Fatalf("due job not counted: before %d, after %d, oldest %.1f min", before.JobsDue, after.JobsDue, after.OldestDueMins)
	}
	if after.Transactions7d < before.Transactions7d+1 || after.ActiveClients < 1 {
		t.Fatalf("completed transaction not counted: before %d, after %d, active %d", before.Transactions7d, after.Transactions7d, after.ActiveClients)
	}
	var sum int64
	for _, c := range after.Clients {
		sum += c.Transactions7d
	}
	if sum != after.Transactions7d {
		t.Fatalf("clients add to %d, total says %d", sum, after.Transactions7d)
	}
}
