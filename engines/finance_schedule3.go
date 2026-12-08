package engines

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"wholeops_erp/db"
)

// Item 340.7: the Balance Sheet and the Statement of Profit and Loss in the
// Schedule III layout (Companies Act 2013, Division I), this year beside last
// year. Both are read-only reports off gl_accounts / gl_postings, registered
// through RegisterReport, so the report catalog, export and masking apply.
//
// Each GL account is mapped to one Schedule III line by its code (s3LineByCode).
// An account that is not in the table - one the owner added - is NOT dropped:
// its balance lands on an "Unmapped" line of its own section, shown beside the
// statement, so the statement still adds up and the account is easy to find.
// The same happens when an account's type does not fit the line it is mapped
// to (an Asset account turned into a Liability), because the sign would be wrong.
//
// There is no year-end closing entry in this ledger, so the profit of earlier
// years is the sum of Revenue and Expense up to the day before the year starts;
// it is shown as "Surplus brought forward" and the year's own profit beside it,
// and the Balance Sheet balances without a closing entry.

// s3Section says which statement block a line belongs to, and so which GL
// account types may map to it.
const (
	s3Assets   = "A" // Asset
	s3EqLiab   = "L" // Liability, Equity
	s3Income   = "I" // Revenue
	s3Expenses = "X" // Expense
)

var s3SectionTypes = map[string][]string{
	s3Assets: {"Asset"}, s3EqLiab: {"Liability", "Equity"}, s3Income: {"Revenue"}, s3Expenses: {"Expense"},
}

// s3LineSection is the section of every mapped line key.
var s3LineSection = map[string]string{
	"share_capital": s3EqLiab, "reserves": s3EqLiab, "ltb": s3EqLiab, "oltl": s3EqLiab, "ltp": s3EqLiab,
	"stb": s3EqLiab, "tp": s3EqLiab, "ocl": s3EqLiab, "stp": s3EqLiab,
	"ppe": s3Assets, "cwip": s3Assets, "intang": s3Assets, "nci": s3Assets, "ltla": s3Assets,
	"ci": s3Assets, "inv": s3Assets, "tr": s3Assets, "cash": s3Assets, "stla": s3Assets, "oca": s3Assets,
	"rev_ops": s3Income, "other_income": s3Income,
	"cogs": s3Expenses, "emp": s3Expenses, "fin": s3Expenses, "dep": s3Expenses, "oth_exp": s3Expenses,
}

// s3LineByCode maps the chart of accounts the ERP seeds to Schedule III lines.
var s3LineByCode = map[string]string{
	// Equity
	"3100": "reserves", "3500": "reserves",
	// Liabilities
	"2100": "tp", "2110": "ocl", "2120": "tp", // 2120 Goods Received Not Invoiced (340.20) is owed for goods: a trade payable
	"2200": "ocl", "2201": "ocl", "2202": "ocl", "2300": "ocl",
	"2400": "ocl", "2401": "ocl", "2402": "ocl", "2403": "ocl", "2404": "ocl", "2405": "ocl",
	"2450": "oltl", "2500": "ocl", "2600": "ocl", "2610": "ocl", "2620": "ocl", "2630": "ocl", "2640": "ocl", "2650": "ocl",
	// Assets
	"1100": "cash", "1101": "cash", "1102": "cash",
	"1200": "inv", "1250": "inv", "1300": "tr", "1330": "oca", "1820": "oca",
	"1310": "stla", "1320": "stla", "1500": "stla", "1600": "stla", "1700": "stla", "1800": "stla", "1810": "stla",
	"1400": "ppe", "1410": "ppe", "1420": "ppe", "1421": "ppe", "1450": "cwip",
	// Income
	"4100": "rev_ops", "4110": "rev_ops", "4111": "rev_ops", "4112": "rev_ops", "4150": "rev_ops",
	"4200": "other_income", "4210": "other_income", "4300": "other_income", "4310": "other_income", "4400": "other_income",
	// Expenses
	"5100": "cogs", "5150": "cogs", "5160": "cogs", "5180": "cogs", "5190": "cogs", "5195": "cogs",
	"5320": "cogs", "5330": "cogs", "5340": "cogs", "5350": "cogs", "5360": "cogs", "5370": "cogs", "5420": "cogs",
	"5400": "emp", "5500": "emp", "5450": "emp", "5460": "emp",
	"5312": "fin",
	"5310": "dep", "5311": "dep", "5313": "dep",
	"5170": "oth_exp", "5200": "oth_exp", "5210": "oth_exp", "5230": "oth_exp", "5250": "oth_exp", "5260": "oth_exp",
	"5270": "oth_exp", "5280": "oth_exp", "5290": "oth_exp", "5295": "oth_exp", "5300": "oth_exp", "5314": "oth_exp",
	"5315": "oth_exp", "5430": "oth_exp", "5440": "oth_exp", "5600": "oth_exp", "5610": "oth_exp",
}

// scheduleIIILine is the line an account belongs to ("" with ok false = unmapped:
// not in the table, or its type does not fit the line).
func scheduleIIILine(code, accountType string) (string, bool) {
	key := s3LineByCode[code]
	if key == "" && accountType == "Equity" && strings.HasPrefix(code, "30") {
		key = "share_capital" // 30xx: capital accounts the owner adds
	}
	if key == "" {
		return "", false
	}
	for _, t := range s3SectionTypes[s3LineSection[key]] {
		if t == accountType {
			return key, true
		}
	}
	return "", false
}

func s3Unmapped(accountType string) string {
	switch accountType {
	case "Asset":
		return "unmapped_A"
	case "Revenue":
		return "unmapped_I"
	case "Expense":
		return "unmapped_X"
	}
	return "unmapped_L"
}

// s3Acct is one account: Close is debit minus credit up to the year end,
// Period the same inside the year (both in paise).
type s3Acct struct {
	Code, Name, Type string
	Close, Period    int64
}

// s3Year is one financial year's figures by line key, in paise, each at its
// natural sign (assets and expenses debit-led, the rest credit-led).
type s3Year struct {
	Val       map[string]int64
	Codes     map[string][]string
	ProfitBF  int64 // profit of earlier years
	ProfitYr  int64 // profit of this year
	Start, To string
}

// FinancialYearDates reads "2025" or "2025-26" as 1 April 2025 to 31 March 2026;
// "" is the year that holds today. It also returns the label "2025-26".
func FinancialYearDates(year string) (start, end, label string, err error) {
	year = strings.TrimSpace(year)
	var y int
	switch {
	case year == "":
		today := BusinessToday()
		y, _ = strconv.Atoi(today[:4])
		if m, _ := strconv.Atoi(today[5:7]); m < 4 {
			y--
		}
	default:
		head := year
		if i := strings.IndexAny(year, "-/"); i > 0 {
			head = year[:i]
		}
		v, convErr := strconv.Atoi(head)
		if convErr != nil || len(head) != 4 || v < 1990 || v > 2200 {
			return "", "", "", &ValidationError{Code: "GLOBAL-0002", SubFor: "Financial year", Message: "financial year must look like 2025 or 2025-26"}
		}
		if i := strings.IndexAny(year, "-/"); i > 0 {
			tail := strings.TrimSpace(year[i+1:])
			if n, e := strconv.Atoi(tail); e != nil || (len(tail) != 2 && len(tail) != 4) || (len(tail) == 2 && n != (v+1)%100) || (len(tail) == 4 && n != v+1) {
				return "", "", "", &ValidationError{Code: "GLOBAL-0002", SubFor: "Financial year", Message: "financial year must look like 2025 or 2025-26"}
			}
		}
		y = v
	}
	return fmt.Sprintf("%04d-04-01", y), fmt.Sprintf("%04d-03-31", y+1), fmt.Sprintf("%04d-%02d", y, (y+1)%100), nil
}

func loadS3Accounts(schema, start, end string) ([]s3Acct, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT a.account_code, a.account_name, a.account_type,
		  COALESCE(SUM(p.debit - p.credit) FILTER (WHERE p.created_at < public.erp_day_start($2::date + 1)), 0),
		  COALESCE(SUM(p.debit - p.credit) FILTER (WHERE p.created_at >= public.erp_day_start($1::date) AND p.created_at < public.erp_day_start($2::date + 1)), 0)
		FROM %[1]s.gl_accounts a LEFT JOIN %[1]s.gl_postings p ON p.account_code = a.account_code
		GROUP BY a.account_code, a.account_name, a.account_type
		ORDER BY a.account_code`, schema), start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []s3Acct
	for rows.Next() {
		var a s3Acct
		if err := rows.Scan(&a.Code, &a.Name, &a.Type, &a.Close, &a.Period); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// buildS3Year folds accounts into lines. Pure: no database.
func buildS3Year(accts []s3Acct, start, end string) s3Year {
	y := s3Year{Val: map[string]int64{}, Codes: map[string][]string{}, Start: start, To: end}
	for _, a := range accts {
		switch a.Type {
		case "Revenue", "Expense":
			y.ProfitBF -= a.Close - a.Period
			y.ProfitYr -= a.Period
		}
		amount := a.Close
		if a.Type == "Revenue" || a.Type == "Expense" {
			amount = a.Period
		}
		if amount == 0 {
			continue
		}
		key, ok := scheduleIIILine(a.Code, a.Type)
		if !ok {
			key = s3Unmapped(a.Type)
		}
		if a.Type == "Liability" || a.Type == "Equity" || a.Type == "Revenue" {
			amount = -amount // credit-led
		}
		y.Val[key] += amount
		y.Codes[key] = append(y.Codes[key], a.Code)
	}
	return y
}

// s3Stmt lays rows out with a current and a previous year.
type s3Stmt struct {
	cur, prev s3Year
	rows      []map[string]interface{}
}

func s3Rupees(p int64) float64 { return PaiseToRupees(p) }

func (s *s3Stmt) emit(kind, ref, label string, cur, prev int64, codes string) {
	row := map[string]interface{}{"kind": kind, "ref": ref, "particulars": label, "accounts": codes}
	if kind != "head" && kind != "title" {
		row["current"], row["previous"] = s3Rupees(cur), s3Rupees(prev)
	} else {
		row["current"], row["previous"] = "", ""
	}
	s.rows = append(s.rows, row)
}

// line emits one mapped line and returns its two amounts.
func (s *s3Stmt) line(ref, label, key string) (int64, int64) {
	c, p := s.cur.Val[key], s.prev.Val[key]
	s.emit("line", ref, label, c, p, s3CodeList(s.cur.Codes[key], s.prev.Codes[key]))
	return c, p
}

// unmapped emits the Unmapped line of a section only when it holds something.
func (s *s3Stmt) unmapped(key, label string) (int64, int64) {
	c, p := s.cur.Val[key], s.prev.Val[key]
	if c == 0 && p == 0 {
		return 0, 0
	}
	s.emit("line", "", label, c, p, s3CodeList(s.cur.Codes[key], s.prev.Codes[key]))
	return c, p
}

func s3CodeList(a, b []string) string {
	seen := map[string]bool{}
	var all []string
	for _, c := range append(append([]string{}, a...), b...) {
		if !seen[c] {
			seen[c] = true
			all = append(all, c)
		}
	}
	sort.Strings(all)
	return strings.Join(all, ", ")
}

func s3Sum(pairs ...[2]int64) (int64, int64) {
	var c, p int64
	for _, x := range pairs {
		c += x[0]
		p += x[1]
	}
	return c, p
}

func pair(c, p int64) [2]int64 { return [2]int64{c, p} }

func s3Load(tenantID, year string) (*s3Stmt, string, error) {
	start, end, label, err := FinancialYearDates(year)
	if err != nil {
		return nil, "", err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, "", err
	}
	pStart, pEnd, _, _ := FinancialYearDates(strconv.Itoa(mustYear(start) - 1))
	curAccts, err := loadS3Accounts(schema, start, end)
	if err != nil {
		return nil, "", err
	}
	prevAccts, err := loadS3Accounts(schema, pStart, pEnd)
	if err != nil {
		return nil, "", err
	}
	return &s3Stmt{cur: buildS3Year(curAccts, start, end), prev: buildS3Year(prevAccts, pStart, pEnd)}, label, nil
}

func mustYear(date string) int { y, _ := strconv.Atoi(date[:4]); return y }

// ScheduleIIIBalanceSheet is the Balance Sheet for the financial year, as at
// its last day, with the year before beside it.
func ScheduleIIIBalanceSheet(tenantID, year string) ([]map[string]interface{}, error) {
	s, _, err := s3Load(tenantID, year)
	if err != nil {
		return nil, err
	}
	s.emit("title", "", fmt.Sprintf("Balance Sheet as at %s (last year: %s) - Schedule III", s.cur.To, s.prev.To), 0, 0, "")

	s.emit("head", "", "EQUITY AND LIABILITIES", 0, 0, "")
	s.emit("head", "1", "Shareholders' funds", 0, 0, "")
	sc := pair(s.line("(a)", "Share capital", "share_capital"))
	rc, rp := s.cur.Val["reserves"], s.prev.Val["reserves"]
	s.emit("line", "(b)", "Reserves and surplus", rc+s.cur.ProfitBF+s.cur.ProfitYr, rp+s.prev.ProfitBF+s.prev.ProfitYr,
		s3CodeList(s.cur.Codes["reserves"], s.prev.Codes["reserves"]))
	s.emit("line", "", "  Reserves", rc, rp, "")
	s.emit("line", "", "  Surplus / (deficit) brought forward", s.cur.ProfitBF, s.prev.ProfitBF, "")
	s.emit("line", "", "  Profit / (loss) for the year", s.cur.ProfitYr, s.prev.ProfitYr, "")
	res := pair(rc+s.cur.ProfitBF+s.cur.ProfitYr, rp+s.prev.ProfitBF+s.prev.ProfitYr)
	c, p := s3Sum(sc, res)
	s.emit("subtotal", "", "Total shareholders' funds", c, p, "")
	funds := pair(c, p)

	s.emit("head", "2", "Non-current liabilities", 0, 0, "")
	nc := []([2]int64){
		pair(s.line("(a)", "Long-term borrowings", "ltb")),
		pair(s.line("(b)", "Other long-term liabilities", "oltl")),
		pair(s.line("(c)", "Long-term provisions", "ltp")),
	}
	c, p = s3Sum(nc...)
	s.emit("subtotal", "", "Total non-current liabilities", c, p, "")
	ncl := pair(c, p)

	s.emit("head", "3", "Current liabilities", 0, 0, "")
	cl := []([2]int64){
		pair(s.line("(a)", "Short-term borrowings", "stb")),
		pair(s.line("(b)", "Trade payables", "tp")),
		pair(s.line("(c)", "Other current liabilities", "ocl")),
		pair(s.line("(d)", "Short-term provisions", "stp")),
	}
	c, p = s3Sum(cl...)
	s.emit("subtotal", "", "Total current liabilities", c, p, "")
	ccl := pair(c, p)
	ul := pair(s.unmapped("unmapped_L", "Unmapped liability and equity accounts"))
	elC, elP := s3Sum(funds, ncl, ccl, ul)
	s.emit("total", "", "TOTAL EQUITY AND LIABILITIES", elC, elP, "")

	s.emit("head", "", "ASSETS", 0, 0, "")
	s.emit("head", "1", "Non-current assets", 0, 0, "")
	na := []([2]int64){
		pair(s.line("(a)", "Property, plant and equipment (net of depreciation)", "ppe")),
		pair(s.line("(b)", "Capital work-in-progress", "cwip")),
		pair(s.line("(c)", "Intangible assets", "intang")),
		pair(s.line("(d)", "Non-current investments", "nci")),
		pair(s.line("(e)", "Long-term loans and advances", "ltla")),
	}
	c, p = s3Sum(na...)
	s.emit("subtotal", "", "Total non-current assets", c, p, "")
	nca := pair(c, p)
	s.emit("head", "2", "Current assets", 0, 0, "")
	ca := []([2]int64){
		pair(s.line("(a)", "Current investments", "ci")),
		pair(s.line("(b)", "Inventories", "inv")),
		pair(s.line("(c)", "Trade receivables", "tr")),
		pair(s.line("(d)", "Cash and cash equivalents", "cash")),
		pair(s.line("(e)", "Short-term loans and advances", "stla")),
		pair(s.line("(f)", "Other current assets", "oca")),
	}
	c, p = s3Sum(ca...)
	s.emit("subtotal", "", "Total current assets", c, p, "")
	cca := pair(c, p)
	ua := pair(s.unmapped("unmapped_A", "Unmapped asset accounts"))
	aC, aP := s3Sum(nca, cca, ua)
	s.emit("total", "", "TOTAL ASSETS", aC, aP, "")
	if aC != elC || aP != elP {
		s.emit("line", "", "Difference (ledger does not balance)", aC-elC, aP-elP, "")
	}
	return s.rows, nil
}

// ScheduleIIIProfitAndLoss is the Statement of Profit and Loss for the
// financial year with the year before beside it.
func ScheduleIIIProfitAndLoss(tenantID, year string) ([]map[string]interface{}, error) {
	s, _, err := s3Load(tenantID, year)
	if err != nil {
		return nil, err
	}
	s.emit("title", "", fmt.Sprintf("Statement of Profit and Loss for the year ended %s (last year: %s) - Schedule III", s.cur.To, s.prev.To), 0, 0, "")
	rev := pair(s.line("I", "Revenue from operations", "rev_ops"))
	oi := pair(s.line("II", "Other income", "other_income"))
	ui := pair(s.unmapped("unmapped_I", "Unmapped income accounts"))
	tiC, tiP := s3Sum(rev, oi, ui)
	s.emit("subtotal", "III", "Total income (I + II)", tiC, tiP, "")
	s.emit("head", "IV", "Expenses", 0, 0, "")
	ex := []([2]int64){
		pair(s.line("(a)", "Cost of goods sold (purchases and changes in inventories of stock-in-trade)", "cogs")),
		pair(s.line("(b)", "Employee benefits expense", "emp")),
		pair(s.line("(c)", "Finance costs", "fin")),
		pair(s.line("(d)", "Depreciation and amortisation expense", "dep")),
		pair(s.line("(e)", "Other expenses", "oth_exp")),
		pair(s.unmapped("unmapped_X", "Unmapped expense accounts")),
	}
	teC, teP := s3Sum(ex...)
	s.emit("subtotal", "", "Total expenses", teC, teP, "")
	s.emit("total", "V", "Profit / (loss) for the year (III - IV)", tiC-teC, tiP-teP, "")
	return s.rows, nil
}

var scheduleIIIColumns = []ReportColumn{
	{Key: "ref", Label: "Ref"}, {Key: "particulars", Label: "Particulars"},
	{Key: "current", Label: "This year", Sensitive: true}, {Key: "previous", Label: "Last year", Sensitive: true},
	{Key: "accounts", Label: "GL accounts"},
}

var scheduleIIIParams = []ReportParam{{Key: "year", Label: "Financial year (e.g. 2025-26)", Type: "text"}}

func init() {
	RegisterReport(ReportDefinition{
		ID: "schedule3-balance-sheet", Label: "Balance Sheet (Schedule III)", Category: "Finance",
		Columns: scheduleIIIColumns, Params: scheduleIIIParams,
		Run: func(tenantID string, p map[string]string) ([]map[string]interface{}, error) {
			return ScheduleIIIBalanceSheet(tenantID, p["year"])
		},
	})
	RegisterReport(ReportDefinition{
		ID: "schedule3-profit-and-loss", Label: "Profit and Loss (Schedule III)", Category: "Finance",
		Columns: scheduleIIIColumns, Params: scheduleIIIParams,
		Run: func(tenantID string, p map[string]string) ([]map[string]interface{}, error) {
			return ScheduleIIIProfitAndLoss(tenantID, p["year"])
		},
	})
}
