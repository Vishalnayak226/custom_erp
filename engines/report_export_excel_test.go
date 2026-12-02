package engines

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

// 424.1: an empty value exports as a blank cell and a large amount keeps its
// digits, in every export that goes through reportRowsToCSV.
func TestReportRowsToCSVBlankNotNil(t *testing.T) {
	def := ReportDefinition{Columns: []ReportColumn{{Key: "a", Label: "A"}, {Key: "b", Label: "B"}, {Key: "c", Label: "C"}}}
	got, err := reportRowsToCSV(def, []map[string]interface{}{{"a": nil, "b": 1500000.0, "c": 2.5}, {"b": float64(7)}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "A,B,C\n,1500000,2.5\n,7,\n"; got != want {
		t.Errorf("csv = %q, want %q", got, want)
	}
	if strings.Contains(got, "<nil>") || strings.Contains(got, "e+") {
		t.Errorf("csv shows <nil> or an exponent: %q", got)
	}
}

// 424.2: the Excel download is the same rows. Amounts are numbers, codes keep
// their digits as text, and the CSV's formula apostrophe is dropped (an Excel
// text cell is never run as a formula).
func TestReportExportCSVToXLSX(t *testing.T) {
	csvText := "Item Code,Mobile,Qty,Amount,Note\n" +
		"0012,9876543210,5,1500000.5,'=SUM(A1)\n" +
		"I00001,,-3,0.25,plain\n"
	book, err := ReportExportCSVToXLSX([]byte(csvText), "Report")
	if err != nil {
		t.Fatal(err)
	}
	sheets, err := ReadXLSX(book)
	if err != nil || len(sheets) != 1 {
		t.Fatalf("read back: %v, %d sheets", err, len(sheets))
	}
	rows := sheets[0].Rows
	if len(rows) != 3 || rows[0][0] != "Item Code" || rows[1][0] != "0012" || rows[1][4] != "=SUM(A1)" || rows[2][2] != "-3" {
		t.Fatalf("rows = %q", rows)
	}
	sheetXML := xlsxPart(t, book, "xl/worksheets/sheet1.xml")
	for _, want := range []string{
		`<c r="A2" s="0" t="inlineStr">`, // a code with a leading zero stays text
		`<c r="B2" s="0" t="inlineStr">`, // so does a mobile number
		`<c r="C2" s="6"><v>5</v></c>`,   // a count is a plain number
		`<c r="D2" s="2"><v>1500000.5</v></c>`,
		`<c r="E2" s="0" t="inlineStr"><is><t xml:space="preserve">=SUM(A1)</t>`,
		`<pane ySplit="1"`,
	} {
		if !strings.Contains(sheetXML, want) {
			t.Errorf("sheet lacks %s", want)
		}
	}
	if strings.Contains(sheetXML, "<f>") {
		t.Error("sheet holds a formula")
	}
}

func TestReportExportNumber(t *testing.T) {
	for cell, want := range map[string]bool{"5": true, "-3": true, "0": true, "0.25": true, "1500000.5": true,
		"0012": false, "": false, " 5": false, "1e5": false, "12345678901234567": false, "5 kg": false, "2026-12-02": false} {
		if _, ok := reportExportNumber(cell); ok != want {
			t.Errorf("reportExportNumber(%q) = %v, want %v", cell, ok, want)
		}
	}
}

func xlsxPart(t *testing.T, book []byte, name string) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(book), int64(len(book)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			b, _ := io.ReadAll(rc)
			return string(b)
		}
	}
	t.Fatalf("no %s in workbook", name)
	return ""
}
