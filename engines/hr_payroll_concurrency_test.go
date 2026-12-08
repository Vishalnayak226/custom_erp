package engines

import (
	"errors"
	"sync"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 483.4: concurrent payroll runs for one employee and period make one
// payslip, and a recalculation that loses to posting says so. The existing
// Draft check and the insert were separate statements with no lock, and the
// Draft refresh ignored that posting had already taken the row.
func TestPayrollConcurrentRunsKeepOnePayslip(t *testing.T) {
	db.InitDB(testConnStr())
	schema, err := db.GetTenantSchema("default")
	if err != nil {
		t.Fatal(err)
	}
	const emp = "T4834-EMP"
	cleanup := func() {
		db.DB.Exec(`DELETE FROM `+schema+`.gl_postings WHERE document_type = 'Payslip' AND document_id IN (SELECT id FROM `+schema+`.documents WHERE doctype = 'Payslip' AND data->>'employee_id' = $1)`, emp)
		db.DB.Exec(`DELETE FROM `+schema+`.documents WHERE id LIKE 'T4834-%' OR (doctype = 'Payslip' AND data->>'employee_id' = $1)`, emp)
	}
	cleanup()
	defer cleanup()
	from := time.Now().AddDate(0, 0, -10).Format("2006-01-02")
	to := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	insertTestDoc(t, schema, emp, "Employee", map[string]interface{}{"name": "Test Concurrent Run", "bank_account_no": "004834"})
	insertTestDoc(t, schema, "T4834-SAL", "SalaryStructure", map[string]interface{}{"employee_id": emp, "basic": 15000, "hra": 0, "other_allowances": 0, "pf_percent": 12, "esi_percent": 0, "pt_amount": 200, "effective_from": from})
	insertTestDoc(t, schema, "T4834-ATT", "Attendance", map[string]interface{}{"employee_id": emp, "date": to, "status": "Present"})

	// Six first runs released together.
	const runs = 6
	start := make(chan struct{})
	ids := make([]string, runs)
	errs := make([]error, runs)
	var wg sync.WaitGroup
	for i := 0; i < runs; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ids[i], errs[i] = RunPayroll("default", emp, from, to, "system")
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range errs {
		if errs[i] != nil {
			t.Fatalf("run %d: %v", i+1, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("runs returned payslips %s and %s, want one", ids[0], ids[i])
		}
	}
	var n int
	db.DB.QueryRow(`SELECT COUNT(*) FROM `+schema+`.documents WHERE doctype = 'Payslip' AND deleted_at IS NULL AND data->>'employee_id' = $1`, emp).Scan(&n)
	if n != 1 {
		t.Fatalf("%d payslips for one employee and period after %d concurrent runs, want 1", n, runs)
	}

	// A recalculation that reads Draft while posting holds the row, then
	// waits on it: posting commits first, so the recalculation changed
	// nothing and must say the payslip is Posted, not report success.
	slip := ids[0]
	post, err := db.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer post.Rollback()
	if _, err := post.Exec(`SELECT 1 FROM `+schema+`.documents WHERE doctype = 'Payslip' AND id = $1 FOR UPDATE`, slip); err != nil {
		t.Fatal(err)
	}
	if _, err := post.Exec(`UPDATE `+schema+`.documents SET status = 'Posted' WHERE doctype = 'Payslip' AND id = $1`, slip); err != nil {
		t.Fatal(err)
	}
	rerun := make(chan error, 1)
	go func() {
		_, err := RunPayroll("default", emp, from, to, "system")
		rerun <- err
	}()
	waiting := false
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		var w int
		db.DB.QueryRow(`SELECT COUNT(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%SET data = $2, updated_at = NOW()%'`).Scan(&w)
		if waiting = w > 0; waiting {
			break
		}
		select {
		case err := <-rerun:
			t.Fatalf("the recalculation finished before reaching the posted row: %v", err)
		default:
		}
	}
	if !waiting {
		t.Fatal("the recalculation never waited on the row posting holds")
	}
	if err := post.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-rerun:
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Code != "HRPAYR-1323" {
			t.Fatalf("recalculation after posting won: want HRPAYR-1323, got %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the recalculation did not finish after posting committed")
	}
}
