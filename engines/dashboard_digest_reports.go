package engines

import "encoding/json"

// Item 496.11 (ask 496, smarter ERP phase 5): a report widget in a
// dashboard's email. Until now the email said only "Open the dashboard to
// see this report."; it now runs the report as the digest's viewer - their
// role and stores hold, as on the screen - and draws it the way the screen
// does (view-dashboards.js reportResult): a column whose values are all
// numbers is a measure, the others name the rows. The email shows the first
// digestReportRows rows; the CSV carries them all.

const digestReportRows = 20 // the email's table draws 20 rows

func digestReportResult(tenantID string, w DashboardWidget, v DatasetViewer) (DatasetResult, string, error) {
	def, rows, _, err := RunReport(tenantID, w.ReportID, v.Role, v.UserID, w.ReportParams)
	if err != nil {
		return DatasetResult{}, "", err
	}
	csvText, err := reportRowsToCSV(*def, rows)
	if err != nil {
		return DatasetResult{}, "", err
	}
	res := DatasetResult{Rows: rows}
	for _, c := range def.Columns {
		typ := "category"
		if len(rows) > 0 && reportColumnAllNumbers(rows, c.Key) {
			typ = "number"
		}
		res.Columns = append(res.Columns, DatasetColumn{Key: c.Key, Label: c.Label, Type: typ})
	}
	if len(res.Rows) > digestReportRows {
		res.Rows, res.Truncated = res.Rows[:digestReportRows], true
	}
	return res, csvText, nil
}

// reportColumnAllNumbers: every row's value is a number or blank.
func reportColumnAllNumbers(rows []map[string]interface{}, key string) bool {
	for _, r := range rows {
		switch v := r[key].(type) {
		case nil, float64, float32, int, int64, int32, json.Number:
		case string:
			if v != "" {
				return false
			}
		default:
			return false
		}
	}
	return true
}
