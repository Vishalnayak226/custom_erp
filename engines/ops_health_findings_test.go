package engines

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 370.15: the Control Panel's Needs action list names an owner, a next step
// and a runbook for each failure, critical first, and includes each client's
// stuck work.

func TestConnectorFindingFlagsOnlyChannelsThatNeedAPerson(t *testing.T) {
	if f, ok := connectorFinding(ChannelHealth{Channel: "amz", CredentialsSet: false}); !ok || f.Code != "CHANNEL_NOT_CONNECTED" {
		t.Fatalf("unconnected channel: %+v %v", f, ok)
	}
	if f, ok := connectorFinding(ChannelHealth{Channel: "amz", CredentialsSet: true, Runs24h: 4, Failures24h: 3, FailureRate: 0.75, LastError: "401"}); !ok || f.Code != "CHANNEL_SYNC_FAILING" || f.Detail != "401" {
		t.Fatalf("failing channel: %+v %v", f, ok)
	}
	if f, ok := connectorFinding(ChannelHealth{Channel: "amz", CredentialsSet: true, Runs24h: 4, Failures24h: 1, FailureRate: 0.25}); ok {
		t.Fatalf("a mostly healthy channel was flagged: %+v", f)
	}
}

func TestSystemHealthFindingsNameOwnerNextStepAndClient(t *testing.T) {
	spInitDB()
	t.Setenv(OpsAlertResponderEnv, "Ops Owner 37015")
	tag := strings.ToLower(NewDocID("t37015"))
	env, job := fmt.Sprintf("t15-%d", time.Now().UnixNano()%1e12), "JOB-"+tag // environment is varchar(20)
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		db.DB.Exec(`DELETE FROM public.deployments WHERE environment = $1`, env)
		db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.async_jobs WHERE id = $1`, schema), job)
	}
	cleanup()
	defer cleanup()
	if _, err := db.DB.Exec(`INSERT INTO public.deployments (environment, git_commit, build_status, notes) VALUES ($1, 'abcdef1234567890', 'failed', 'Health check failed: no answer')`, env); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.async_jobs (id, job_type, status, last_error) VALUES ($1, 'test.37015', 'DeadLettered', 'gave up')`, schema), job); err != nil {
		t.Fatal(err)
	}

	findings := SystemHealthFindings(time.Now())
	var deploy, jobs *HealthFinding
	seenWarning := false
	for i := range findings {
		f := &findings[i]
		if f.Owner == "" || f.Next == "" || f.Title == "" {
			t.Fatalf("finding without owner, next step or title: %+v", f)
		}
		if f.Severity == HealthWarning {
			seenWarning = true
		} else if seenWarning {
			t.Fatalf("critical %q listed after a warning", f.Title)
		}
		switch {
		case f.Code == "DEPLOY_FAILED" && f.Title == "Release to "+env+" failed":
			deploy = f
		case f.Code == "JOBS_DEAD_LETTERED" && f.Client != "" && strings.HasPrefix(f.Title, "Background jobs out of retries"):
			jobs = f
		}
	}
	if deploy == nil || deploy.Severity != HealthCritical || deploy.Owner != "Ops Owner 37015" || deploy.Runbook == "" || !strings.Contains(deploy.Detail, "abcdef1234") {
		t.Fatalf("failed release finding = %+v", deploy)
	}
	if jobs == nil || !strings.HasSuffix(jobs.Owner, " admin") || jobs.Runbook == "" {
		t.Fatalf("dead-lettered job finding = %+v", jobs)
	}

	// Fixed: the release that follows passed, the job is gone, and so are the rows.
	if _, err := db.DB.Exec(`INSERT INTO public.deployments (environment, git_commit, build_status, promoted_at) VALUES ($1, 'fedcba', 'passed', CURRENT_TIMESTAMP + interval '1 minute')`, env); err != nil {
		t.Fatal(err)
	}
	for _, f := range SystemHealthFindings(time.Now()) {
		if f.Code == "DEPLOY_FAILED" && f.Title == "Release to "+env+" failed" {
			t.Fatalf("a release fixed by the next one is still listed: %+v", f)
		}
	}
}
