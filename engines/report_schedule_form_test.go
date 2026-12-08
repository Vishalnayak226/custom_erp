package engines

import (
	"encoding/json"
	"testing"
	"time"
	"wholeops_erp/db"
)

// 424.4 / 424.6: a saved Period is worked out on the day a scheduled run goes
// out, by the same rules the report screen uses (reportPeriodDates in
// public/view-reports.js).
func TestReportPeriodRange(t *testing.T) {
	cases := []struct {
		now, period, from, to string
	}{
		{"2026-12-02", "today", "2026-12-02", "2026-12-02"},
		{"2026-12-02", "yesterday", "2026-12-01", "2026-12-01"},
		{"2026-12-02", "this_week", "2026-11-30", "2026-12-02"}, // a Wednesday; weeks start on Monday
		{"2026-12-06", "this_week", "2026-11-30", "2026-12-06"}, // a Sunday ends its week
		{"2026-12-02", "last_week", "2026-11-23", "2026-11-29"},
		{"2026-12-02", "last_7", "2026-11-26", "2026-12-02"},
		{"2026-12-02", "this_month", "2026-12-01", "2026-12-02"},
		{"2026-12-02", "last_month", "2026-11-01", "2026-11-30"},
		{"2027-01-15", "last_month", "2026-12-01", "2026-12-31"},
		{"2026-03-10", "last_month", "2026-02-01", "2026-02-28"},
		{"2026-12-02", "last_30", "2026-11-03", "2026-12-02"},
		{"2026-12-02", "this_quarter", "2026-10-01", "2026-12-02"},
		{"2026-12-02", "last_quarter", "2026-07-01", "2026-09-30"},
		{"2027-01-15", "last_quarter", "2026-10-01", "2026-12-31"},
		{"2026-12-02", "this_fy", "2026-04-01", "2026-12-02"},
		{"2027-01-15", "this_fy", "2026-04-01", "2027-01-15"},
		{"2026-12-02", "last_fy", "2025-04-01", "2026-03-31"},
		{"2026-04-01", "last_fy", "2025-04-01", "2026-03-31"},
		{"2026-12-02", "this_year", "2026-01-01", "2026-12-02"},
		{"2026-12-02", "last_year", "2025-01-01", "2025-12-31"},
	}
	for _, c := range cases {
		now, _ := time.Parse("2006-01-02", c.now)
		from, to, ok := reportPeriodRange(c.period, now.Add(15*time.Hour))
		if !ok || from != c.from || to != c.to {
			t.Errorf("%s on %s: got %s..%s (%v), want %s..%s", c.period, c.now, from, to, ok, c.from, c.to)
		}
	}
	if _, _, ok := reportPeriodRange("someday", time.Now()); ok {
		t.Error("an unknown period was read as one")
	}
}

func TestResolveReportPeriods(t *testing.T) {
	now, _ := time.Parse("2006-01-02", "2026-12-02")
	params := map[string]string{"_period:from": "yesterday", "_period:start": "someday", "store": "S1,S2"}
	resolveReportPeriods(params, now)
	want := map[string]string{"from": "2026-12-01", "to": "2026-12-01", "store": "S1,S2"}
	if len(params) != len(want) {
		t.Fatalf("got %v, want %v", params, want)
	}
	for k, v := range want {
		if params[k] != v {
			t.Errorf("%s = %q, want %q (all: %v)", k, params[k], v, params)
		}
	}
}

// A run date moves past every slot already come, in one step, and a slot
// still to come today stays.
func TestAdvanceScheduleRun(t *testing.T) {
	loc := BusinessLocation()
	today, _ := time.ParseInLocation("2006-01-02", BusinessToday(), loc)
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	if got := advanceScheduleRun(day(-1), "", "Daily"); got != day(1) {
		t.Errorf("daily from yesterday, no time: got %s, want %s", got, day(1))
	}
	if got := advanceScheduleRun(day(-14), "00:00", "Weekly"); got != day(7) {
		t.Errorf("weekly from two weeks ago: got %s, want %s", got, day(7))
	}
	if got := advanceScheduleRun("2999-01-01", "08:00", "Monthly"); got != "2999-01-01" {
		t.Errorf("a start still to come moved to %s", got)
	}
	if got := advanceScheduleRun(day(-40), "", "Monthly"); got <= day(0) || got > day(31) {
		t.Errorf("monthly from 40 days ago: got %s", got)
	}
	if scheduleNow()[11:] < "23:59" {
		if got := advanceScheduleRun(day(0), "23:59", "Daily"); got != day(0) {
			t.Errorf("tonight's run was skipped: got %s", got)
		}
	}
}

// 424.6 / 424.7: a schedule saved through the form, a CSV import or the API is
// checked and its next run worked out.
func TestPrepareScheduledReport(t *testing.T) {
	db.InitDB(testConnStr())
	const tenantID = "default"
	ok := map[string]interface{}{"report_id": "grn-waiting", "frequency": "Weekly", "start_date": "2999-01-01", "run_time": "08:30:00",
		"params_json": `{"_period:from":"last_month"}`}
	if err := prepareScheduledReport(tenantID, ok); err != nil {
		t.Fatalf("a good schedule was refused: %v", err)
	}
	if ok["run_time"] != "08:30" || ok["next_run_date"] != "2999-01-01" || ok["end_date"] != "" {
		t.Errorf("got run_time %v, next run %v, end %v", ok["run_time"], ok["next_run_date"], ok["end_date"])
	}

	legacy := map[string]interface{}{"report_id": "grn-waiting", "frequency": "Daily", "next_run_date": "2999-02-01"}
	if err := prepareScheduledReport(tenantID, legacy); err != nil || legacy["start_date"] != "2999-02-01" || legacy["next_run_date"] != "2999-02-01" {
		t.Errorf("a schedule made before 424.6 did not keep its date: %v %v", err, legacy)
	}

	fresh := map[string]interface{}{"report_id": "grn-waiting", "frequency": "Daily"}
	if err := prepareScheduledReport(tenantID, fresh); err != nil || fresh["start_date"] != BusinessToday() || fresh["next_run_date"].(string) <= BusinessToday() {
		t.Errorf("a schedule with no start: %v %v", err, fresh)
	}

	refused := []struct {
		name  string
		field string
		data  map[string]interface{}
	}{
		{"unknown report", "Report", map[string]interface{}{"report_id": "no-such-report"}},
		{"bad time", "Time", map[string]interface{}{"report_id": "grn-waiting", "run_time": "25:00"}},
		{"ends before it starts", "Ends On", map[string]interface{}{"report_id": "grn-waiting", "start_date": "2999-01-10", "end_date": "2999-01-09"}},
		{"unknown period", "Filters", map[string]interface{}{"report_id": "grn-waiting", "params_json": `{"_period:from":"someday"}`}},
		{"unreadable filters", "Filters", map[string]interface{}{"report_id": "grn-waiting", "params_json": `{not json`}},
	}
	for _, c := range refused {
		err := prepareScheduledReport(tenantID, c.data)
		verr, isV := err.(*ValidationError)
		if !isV || verr.SubFor != c.field {
			t.Errorf("%s: got %v, want a refusal on %s", c.name, err, c.field)
		}
	}
}

// The worker sends a run at its time, and never after the schedule's end.
func TestScheduleDueAtTimeAndEnd(t *testing.T) {
	db.InitDB(testConnStr())
	schema, _ := db.GetTenantSchema("default")
	const id = "TEST424-6-SCHED"
	cleanup := func() { db.DB.Exec("DELETE FROM "+schema+".documents WHERE id = $1", id) }
	cleanup()
	defer cleanup()
	now := scheduleNow()
	today := now[:10]
	if now[11:] >= "23:59" {
		t.Skip("too close to midnight to have a time still to come")
	}
	raw, _ := json.Marshal(map[string]interface{}{"report_id": "grn-waiting", "frequency": "Daily", "next_run_date": today, "run_time": "23:59"})
	if _, err := db.DB.Exec("INSERT INTO "+schema+".documents (id, doctype, data, status, created_by) VALUES ($1, 'ScheduledReport', $2, 'Active', 'admin')", id, raw); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, ok := claimDueSchedule(schema, "ScheduledReport", id, now); ok {
		t.Fatal("a run due later today was sent early")
	}
	yesterday, _ := time.Parse("2006-01-02", today)
	db.DB.Exec("UPDATE "+schema+".documents SET data = data || jsonb_build_object('run_time', '00:00', 'end_date', $1::text) WHERE id = $2",
		yesterday.AddDate(0, 0, -1).Format("2006-01-02"), id)
	if _, ok := claimDueSchedule(schema, "ScheduledReport", id, now); ok {
		t.Fatal("a schedule past its end date was sent")
	}
	db.DB.Exec("UPDATE "+schema+".documents SET data = data || jsonb_build_object('end_date', $1::text) WHERE id = $2", today, id)
	if _, ok := claimDueSchedule(schema, "ScheduledReport", id, now); !ok {
		t.Fatal("a run on its end date was not sent")
	}
}
