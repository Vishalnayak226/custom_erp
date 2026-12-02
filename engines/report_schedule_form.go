package engines

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// 424.6 / 424.7: a scheduled report starts on a date (start_date), goes out
// at a time of day (run_time, "HH:MM" on the business clock) and either runs
// until it is stopped or ends on a date (end_date; blank is never).
// next_run_date is worked out here on every save and moved on by the worker
// after each run - nobody types it. The filters are the report's own, saved
// as the report screen saves them: a chosen Period is kept as
// "_period:<from key>" instead of fixed dates and is worked out on the day
// each run goes out, so "Yesterday" is always the day before the run.

// scheduleNow is the business clock as "2006-01-02 15:04": the stamp
// scheduleDueSQL compares a schedule's next run and time against.
func scheduleNow() string { return time.Now().In(BusinessLocation()).Format("2006-01-02 15:04") }

// scheduleSlot is one run's date and time in scheduleNow's form. A schedule
// with no time (one made before 424.6, or a dashboard digest) runs from the
// start of its day, as it always did.
func scheduleSlot(date, runTime string) string {
	if runTime == "" {
		runTime = "00:00"
	}
	return date + " " + runTime
}

// stepSchedule moves a run date one period on.
func stepSchedule(t time.Time, frequency string) time.Time {
	switch frequency {
	case "Weekly":
		return t.AddDate(0, 0, 7)
	case "Monthly":
		return t.AddDate(0, 1, 0)
	}
	return t.AddDate(0, 0, 1) // Daily, and the default
}

// advanceScheduleRun moves a run date past every slot that has already come
// - the run that just went out and any missed while the server was down - in
// one step, so a schedule never sends the same slot twice and never catches
// up in a burst. A slot still to come today stays: Run now in the morning
// does not skip the evening's run.
func advanceScheduleRun(from, runTime, frequency string) string {
	t, err := time.Parse("2006-01-02", from)
	if err != nil {
		t, _ = time.Parse("2006-01-02", BusinessToday())
	}
	now := scheduleNow()
	for scheduleSlot(t.Format("2006-01-02"), runTime) <= now {
		t = stepSchedule(t, frequency)
	}
	return t.Format("2006-01-02")
}

// prepareScheduledReport checks a ScheduledReport as it is saved (the form,
// a CSV import and the API all pass ValidateDocument) and works out its next
// run from its start, time and frequency.
func prepareScheduledReport(tenantID string, data map[string]interface{}) error {
	bad := func(field, format string, args ...interface{}) error {
		return &ValidationError{Code: "GLOBAL-0002", SubFor: field, Message: fmt.Sprintf(format, args...)}
	}
	if id := strings.TrimSpace(strField(data, "report_id")); id != "" {
		if _, ok := reportRegistry[id]; !ok {
			return bad("Report", "Choose a report from the list - %q is not one", id)
		}
	}
	if raw := strings.TrimSpace(strField(data, "params_json")); raw != "" {
		var params map[string]string
		if json.Unmarshal([]byte(raw), &params) != nil {
			return bad("Filters", "The filters cannot be read - choose them again")
		}
		for k, v := range params {
			if strings.HasPrefix(k, "_period:") {
				if _, _, ok := reportPeriodRange(v, time.Now()); !ok {
					return bad("Filters", "%q is not a period", v)
				}
			}
		}
	}
	order := ""
	isoDate := func(field, label string) (string, error) {
		v := strings.TrimSpace(strField(data, field))
		if v == "" {
			return "", nil
		}
		if order == "" {
			order = ClientDateOrder(tenantID)
		}
		iso, err := ParseDateInOrder(v, order)
		if err != nil {
			return "", bad(label, "%s: %v", label, err)
		}
		return iso, nil
	}
	start, err := isoDate("start_date", "Starts On")
	if err != nil {
		return err
	}
	if start == "" {
		// A schedule made before 424.6 carried only its next run date.
		if legacy, lerr := time.Parse("2006-01-02", strings.TrimSpace(strField(data, "next_run_date"))); lerr == nil {
			start = legacy.Format("2006-01-02")
		} else {
			start = BusinessToday()
		}
	}
	data["start_date"] = start
	runTime := strings.TrimSpace(strField(data, "run_time"))
	if runTime != "" {
		if len(runTime) == 8 {
			runTime = runTime[:5] // a time box may send seconds
		}
		t, terr := time.Parse("15:04", runTime)
		if terr != nil {
			return bad("Time", "The time must look like 08:30")
		}
		runTime = t.Format("15:04")
	}
	data["run_time"] = runTime
	end, err := isoDate("end_date", "Ends On")
	if err != nil {
		return err
	}
	if end != "" && end < start {
		return bad("Ends On", "The schedule ends on %s, before it starts on %s", end, start)
	}
	data["end_date"] = end
	data["next_run_date"] = advanceScheduleRun(start, runTime, strField(data, "frequency"))
	return nil
}

// reportDatePairs are the From/To filter pairs a Period fills - the same
// list as REPORT_DATE_PAIRS in public/view-reports.js.
var reportDatePairs = [][2]string{{"from", "to"}, {"start", "end"}, {"from_date", "to_date"}, {"period_from", "period_to"}}

// reportPeriodRange is a Period's From and To on the day now falls on - the
// same rules as reportPeriodDates in public/view-reports.js: a "This ..."
// period runs to today, a week starts on Monday, the financial year in April.
func reportPeriodRange(period string, now time.Time) (string, string, bool) {
	y, m, d := now.Date()
	day := func(yy int, mm time.Month, dd int) string {
		return time.Date(yy, mm, dd, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	}
	today := day(y, m, d)
	dow := (int(now.Weekday()) + 6) % 7
	q := m - (m-1)%3
	fy := y
	if m < time.April {
		fy = y - 1
	}
	switch period {
	case "today":
		return today, today, true
	case "yesterday":
		return day(y, m, d-1), day(y, m, d-1), true
	case "this_week":
		return day(y, m, d-dow), today, true
	case "last_week":
		return day(y, m, d-dow-7), day(y, m, d-dow-1), true
	case "last_7":
		return day(y, m, d-6), today, true
	case "this_month":
		return day(y, m, 1), today, true
	case "last_month":
		return day(y, m-1, 1), day(y, m, 0), true
	case "last_30":
		return day(y, m, d-29), today, true
	case "this_quarter":
		return day(y, q, 1), today, true
	case "last_quarter":
		return day(y, q-3, 1), day(y, q, 0), true
	case "this_fy":
		return day(fy, time.April, 1), today, true
	case "last_fy":
		return day(fy-1, time.April, 1), day(fy, time.March, 31), true
	case "this_year":
		return day(y, time.January, 1), today, true
	case "last_year":
		return day(y-1, time.January, 1), day(y-1, time.December, 31), true
	}
	return "", "", false
}

// resolveReportPeriods turns each saved Period into its From and To dates as
// of now, and drops the period keys the report itself does not take.
func resolveReportPeriods(params map[string]string, now time.Time) {
	for _, pair := range reportDatePairs {
		key := "_period:" + pair[0]
		if period, ok := params[key]; ok {
			if from, to, ok := reportPeriodRange(period, now); ok {
				params[pair[0]], params[pair[1]] = from, to
			}
		}
	}
	for k := range params {
		if strings.HasPrefix(k, "_period:") {
			delete(params, k)
		}
	}
}
