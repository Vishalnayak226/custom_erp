package engines

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"wholeops_erp/db"
)

func TestFinancialYearDates(t *testing.T) {
	for _, c := range []struct{ in, start, end, label string }{
		{"2025", "2025-04-01", "2026-03-31", "2025-26"},
		{"2025-26", "2025-04-01", "2026-03-31", "2025-26"},
		{"2025-2026", "2025-04-01", "2026-03-31", "2025-26"},
		{"2099-00", "2099-04-01", "2100-03-31", "2099-00"},
	} {
		s, e, l, err := FinancialYearDates(c.in)
		if err != nil || s != c.start || e != c.end || l != c.label {
			t.Errorf("%q: got %s %s %s %v", c.in, s, e, l, err)
		}
	}
	for _, bad := range []string{"abc", "25", "2025-27", "2025-2027", "1800", "2025-"} {
		if _, _, _, err := FinancialYearDates(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	// "" is the year that holds today: it starts on 1 April and spans a year.
	s, e, _, err := FinancialYearDates("")
	if err != nil || !strings.HasSuffix(s, "-04-01") || !strings.HasSuffix(e, "-03-31") {
		t.Errorf("default year: %s %s %v", s, e, err)
	}
}

// An account the table does not know, or whose type does not fit its line,
// lands on an Unmapped line instead of vanishing, and the sums still add up.
func TestScheduleIIIMappingAndUnmapped(t *testing.T) {
	accts := []s3Acct{
		{Code: "1100", Name: "Cash", Type: "Asset", Close: 700},
		{Code: "9001", Name: "Owner added asset", Type: "Asset", Close: 300},
		{Code: "2100", Name: "Payables", Type: "Liability", Close: -600},
		{Code: "1400", Name: "Fixed assets, retyped", Type: "Liability", Close: -400}, // type does not fit ppe
		{Code: "3000", Name: "Capital", Type: "Equity", Close: -0},
		{Code: "4100", Name: "Sales", Type: "Revenue", Close: -1000, Period: -1000},
		{Code: "9500", Name: "Owner added expense", Type: "Expense", Close: 250, Period: 250},
	}
	y := buildS3Year(accts, "2025-04-01", "2026-03-31")
	if y.Val["cash"] != 700 || y.Val["unmapped_A"] != 300 {
		t.Errorf("assets: %v", y.Val)
	}
	if y.Val["tp"] != 600 || y.Val["unmapped_L"] != 400 || y.Val["ppe"] != 0 {
		t.Errorf("liabilities: %v", y.Val)
	}
	if y.Val["rev_ops"] != 1000 || y.Val["unmapped_X"] != 250 {
		t.Errorf("income and expenses: %v", y.Val)
	}
	if y.ProfitYr != 750 || y.ProfitBF != 0 {
		t.Errorf("profit: year %d bf %d", y.ProfitYr, y.ProfitBF)
	}
	if got := strings.Join(y.Codes["unmapped_A"], ","); got != "9001" {
		t.Errorf("unmapped codes: %q", got)
	}
	if k, ok := scheduleIIILine("3001", "Equity"); !ok || k != "share_capital" {
		t.Errorf("30xx equity should be share capital: %q %v", k, ok)
	}
}

func s3Find(t *testing.T, rows []map[string]interface{}, particulars string) (cur, prev float64, found bool) {
	t.Helper()
	for _, r := range rows {
		if strings.TrimSpace(r["particulars"].(string)) == particulars {
			c, _ := r["current"].(float64)
			p, _ := r["previous"].(float64)
			return c, p, true
		}
	}
	return 0, 0, false
}

func TestScheduleIIIStatements(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID := "default"
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	const docType = "T340S3"
	cleanup := func() {
		db.DB.Exec("DELETE FROM " + schema + ".gl_postings WHERE document_type = '" + docType + "'")
		db.DB.Exec("DELETE FROM " + schema + ".gl_accounts WHERE account_code = '9T07'")
	}
	cleanup()
	defer cleanup()
	if _, err := db.DB.Exec("INSERT INTO " + schema + ".gl_accounts (account_code, account_name, account_type) VALUES ('9T07', 'Test owner-added asset', 'Asset')"); err != nil {
		t.Fatalf("account: %v", err)
	}
	db.DB.Exec("INSERT INTO " + schema + ".gl_accounts (account_code, account_name, account_type) VALUES ('3000', 'Share Capital', 'Equity') ON CONFLICT (account_code) DO NOTHING")

	const year = "2012-13" // 1 Apr 2012 - 31 Mar 2013; last year 2011-12
	baseBS, err := ScheduleIIIBalanceSheet(tenantID, year)
	if err != nil {
		t.Fatalf("baseline balance sheet: %v", err)
	}
	basePL, err := ScheduleIIIProfitAndLoss(tenantID, year)
	if err != nil {
		t.Fatalf("baseline P&L: %v", err)
	}

	post := func(day, id, dr, cr string, paise int) {
		for _, l := range []struct {
			acct   string
			dr, cr int
		}{{dr, paise, 0}, {cr, 0, paise}} {
			if _, err := db.DB.Exec("INSERT INTO "+schema+".gl_postings (account_code, debit, credit, document_type, document_id, created_at) VALUES ($1, $2, $3, $4, $5, $6::timestamp)",
				l.acct, l.dr, l.cr, docType, id, day+" 12:00:00"); err != nil {
				t.Fatalf("posting %s: %v", id, err)
			}
		}
	}
	// Last year (2011-12): capital, a sale, stock bought on credit, cost of that stock sold.
	post("2011-08-10", "P1", "1100", "3000", 1000000)
	post("2011-08-11", "P2", "1100", "4100", 500000)
	post("2011-08-12", "P3", "1200", "2100", 300000)
	post("2011-08-13", "P4", "5100", "1200", 200000)
	// This year (2012-13): a sale, wages, and a spend on an account the table does not know.
	post("2012-08-10", "C1", "1100", "4100", 400000)
	post("2012-08-11", "C2", "5400", "1100", 100000)
	post("2012-08-12", "C3", "9T07", "1100", 50000)

	bs, err := ScheduleIIIBalanceSheet(tenantID, year)
	if err != nil {
		t.Fatalf("balance sheet: %v", err)
	}
	delta := func(rows, base []map[string]interface{}, name string) (float64, float64) {
		c, p, ok := s3Find(t, rows, name)
		if !ok {
			t.Fatalf("line %q missing", name)
		}
		bc, bp, _ := s3Find(t, base, name)
		return c - bc, p - bp
	}
	for _, c := range []struct {
		line     string
		cur, prv float64
	}{
		{"Share capital", 10000, 10000},
		{"Cash and cash equivalents", 17500, 15000},
		{"Inventories", 1000, 1000},
		{"Trade payables", 3000, 3000},
		{"Unmapped asset accounts", 500, 0},
		{"Surplus / (deficit) brought forward", 3000, 0},
		{"Profit / (loss) for the year", 3000, 3000},
	} {
		gc, gp := delta(bs, baseBS, c.line)
		if !near(gc, c.cur) || !near(gp, c.prv) {
			t.Errorf("%s: this year %.2f (want %.2f), last year %.2f (want %.2f)", c.line, gc, c.cur, gp, c.prv)
		}
	}
	// The statement balances exactly as it did before the test's postings.
	ac, ap, _ := s3Find(t, bs, "TOTAL ASSETS")
	lc, lp, _ := s3Find(t, bs, "TOTAL EQUITY AND LIABILITIES")
	bac, bap, _ := s3Find(t, baseBS, "TOTAL ASSETS")
	blc, blp, _ := s3Find(t, baseBS, "TOTAL EQUITY AND LIABILITIES")
	if !near(ac-lc, bac-blc) || !near(ap-lp, bap-blp) {
		t.Errorf("balance sheet no longer balances: assets-liabilities this year %.2f (was %.2f), last year %.2f (was %.2f)", ac-lc, bac-blc, ap-lp, bap-blp)
	}
	// The unmapped line names the account, so the owner can find it.
	for _, r := range bs {
		if r["particulars"] == "Unmapped asset accounts" && !strings.Contains(r["accounts"].(string), "9T07") {
			t.Errorf("unmapped line does not name the account: %v", r["accounts"])
		}
	}

	pl, err := ScheduleIIIProfitAndLoss(tenantID, year)
	if err != nil {
		t.Fatalf("P&L: %v", err)
	}
	for _, c := range []struct {
		line     string
		cur, prv float64
	}{
		{"Revenue from operations", 4000, 5000},
		{"Employee benefits expense", 1000, 0},
		{"Cost of goods sold (purchases and changes in inventories of stock-in-trade)", 0, 2000},
		{"Profit / (loss) for the year (III - IV)", 3000, 3000},
	} {
		gc, gp := delta(pl, basePL, c.line)
		if !near(gc, c.cur) || !near(gp, c.prv) {
			t.Errorf("P&L %s: this year %.2f (want %.2f), last year %.2f (want %.2f)", c.line, gc, c.cur, gp, c.prv)
		}
	}

	// A year with nothing posted still answers, with no profit.
	emptyBS, err := ScheduleIIIBalanceSheet(tenantID, "1995")
	if err != nil || len(emptyBS) == 0 {
		t.Fatalf("empty year balance sheet: %v (%d rows)", err, len(emptyBS))
	}
	emptyPL, err := ScheduleIIIProfitAndLoss(tenantID, "1995")
	if err != nil {
		t.Fatalf("empty year P&L: %v", err)
	}
	if c, p, ok := s3Find(t, emptyPL, "Profit / (loss) for the year (III - IV)"); !ok || c != 0 || p != 0 {
		t.Errorf("empty year profit: %v %v %v", c, p, ok)
	}
	if _, err := ScheduleIIIBalanceSheet(tenantID, "twenty"); err == nil {
		t.Error("a bad year should be refused")
	}
}

func TestAuditorPack(t *testing.T) {
	db.InitDB(testConnStr())
	data, name, err := BuildAuditorPack(context.Background(), "default", RoleAdmin, "admin", "1995-96")
	if err != nil {
		t.Fatalf("pack: %v", err)
	}
	if name != "auditor-pack-FY1995-96.zip" {
		t.Errorf("file name %q", name)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
	}
	contents, ok := files["00-contents.csv"]
	if !ok {
		t.Fatal("00-contents.csv missing")
	}
	// Every item is in the zip, or the contents say why it is not.
	for _, it := range auditorPackItems {
		if _, in := files[it.File]; !in && !strings.Contains(contents, it.File+","+it.Report+",0,Not included") {
			t.Errorf("%s is neither in the pack nor explained in the contents", it.File)
		}
	}
	// The statements and the trial balance are the heart of it: they must be there, with headers, even for a year with no data.
	for _, f := range []string{"01-balance-sheet-schedule-iii.csv", "02-profit-and-loss-schedule-iii.csv", "03-trial-balance.csv", "07-day-book.csv"} {
		body, in := files[f]
		if !in || !strings.Contains(body, "\n") {
			t.Errorf("%s missing or has no header row (contents: %s)", f, contents)
		}
	}
	if !strings.Contains(files["01-balance-sheet-schedule-iii.csv"], "TOTAL ASSETS") {
		t.Error("balance sheet file has no total")
	}
	if _, _, err := BuildAuditorPack(context.Background(), "default", RoleAdmin, "admin", "nonsense"); err == nil {
		t.Error("a bad year should be refused")
	}
	// A role that may not run reports gets a pack that says so, not a half-empty silent one.
	data, _, err = BuildAuditorPack(context.Background(), "default", "NoSuchRole", "nobody", "1995")
	if err != nil {
		t.Fatalf("pack for a refused role: %v", err)
	}
	zr, _ = zip.NewReader(bytes.NewReader(data), int64(len(data)))
	var sawContents bool
	for _, f := range zr.File {
		if f.Name == "00-contents.csv" {
			sawContents = true
		}
	}
	if !sawContents {
		t.Error("a refused role still gets the contents file")
	}
}
