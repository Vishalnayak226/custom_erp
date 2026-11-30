package engines

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"time"
)

// Item 340.7: the auditor pack. One zip for a financial year with what a CA
// asks for: the Schedule III statements, trial balance, ledgers, day book, GST
// and TDS registers and the fixed-asset register. Every file is an existing
// report run through RunReportContext as the caller, so the report's own role
// check, masking and row cap apply and nothing is computed twice. A report the
// caller may not run, or that fails, is left out and said so in
// 00-contents.csv - the pack never stops half way and never hides a gap.

type auditorPackItem struct{ File, Report string }

var auditorPackItems = []auditorPackItem{
	{"01-balance-sheet-schedule-iii.csv", "schedule3-balance-sheet"},
	{"02-profit-and-loss-schedule-iii.csv", "schedule3-profit-and-loss"},
	{"03-trial-balance.csv", "cat-trial-balance"},
	{"04-general-ledger.csv", "cat-general-ledger"},
	{"05-vendor-ledger.csv", "cat-vendor-ledger"},
	{"06-customer-ledger.csv", "cat-customer-ledger"},
	{"07-day-book.csv", "day-book"},
	{"08-gst-return-summary.csv", "gst-return-summary"},
	{"09-gstr1-b2b-b2c-summary.csv", "cat-gstr-1-b2b-b2c-summary"},
	{"10-gstr1-hsn-summary.csv", "cat-gstr-1-hsn-summary"},
	{"11-gst-document-tax-detail.csv", "cat-gst-document-tax-detail"},
	{"12-tax-ledger.csv", "tax-ledger"},
	{"13-tds-register.csv", "cat-tds-register"},
	{"14-fixed-asset-register.csv", "cat-fixed-asset-register"},
	{"15-depreciation-schedule.csv", "cat-depreciation-schedule"},
}

// BuildAuditorPack returns the zip bytes and a file name for the year
// ("2025" or "2025-26"; "" = the year that holds today).
func BuildAuditorPack(ctx context.Context, tenantID, role, userID, year string) ([]byte, string, error) {
	start, end, label, err := FinancialYearDates(year)
	if err != nil {
		return nil, "", err
	}
	params := map[string]string{"year": label, "from": start, "to": end, "start": start, "end": end}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, content []byte) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}
	contents := ReportDefinition{Columns: []ReportColumn{
		{Key: "file", Label: "File"}, {Key: "report", Label: "Report"}, {Key: "rows", Label: "Rows"}, {Key: "status", Label: "Status"},
	}}
	var manifest []map[string]interface{}
	for _, it := range auditorPackItems {
		def, rows, _, err := RunReportContext(withReportExport(ctx), tenantID, it.Report, role, userID, params)
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		status, n := "Included", 0
		if err != nil {
			manifest = append(manifest, map[string]interface{}{"file": it.File, "report": it.Report, "rows": 0, "status": "Not included: " + err.Error()})
			continue
		}
		n = len(rows)
		text, err := reportRowsToCSV(*def, rows)
		if err == nil {
			err = add(it.File, []byte(text))
		}
		if err != nil {
			return nil, "", err
		}
		manifest = append(manifest, map[string]interface{}{"file": it.File, "report": it.Report, "rows": n, "status": status})
	}
	text, err := reportRowsToCSV(contents, manifest)
	if err != nil {
		return nil, "", err
	}
	if err := add("00-contents.csv", []byte(text)); err != nil {
		return nil, "", err
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), fmt.Sprintf("auditor-pack-FY%s.zip", label), nil
}
