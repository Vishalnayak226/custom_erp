package engines

import (
	"fmt"
	"wholeops_erp/db"
)

// Item 340.6 (ask 340): the balance sheet carries profit and loss into
// equity the way Tally does, in two rows - "Profit & loss, earlier years"
// (every income and expense posting before the financial year of the as-of
// date) and "Profit & loss, this year" (1 April to the as-of date). Both are
// read from gl_postings when the report runs and are never posted, so a year
// end needs no closing entry and a year's profit cannot be carried forward
// twice (blueprint CL-02). A year is closed by locking its periods (period
// close, 340.4); from 1 April its profit reads as "earlier years" by itself.
// Opening balances from Tally (340.10) bring Tally's Profit & Loss A/c into
// 3100 Retained Earnings, which is an Equity account and lists as one.

const (
	plEarlierYearsLabel = "Profit & loss, earlier years"
	plThisYearLabel     = "Profit & loss, this year"
)

// profitAndLossInEquity returns, in paise, the net profit (income less
// expense) before the financial year of asOf, and from that year's 1 April
// to asOf, narrowed by the same filter as the balance sheet it sits in.
func profitAndLossInEquity(schema, asOf string, filter FinancialReportFilter) (earlier, thisYear int64, err error) {
	if len(asOf) > 10 {
		asOf = asOf[:10]
	}
	_, startYear, err := FinYearOf(asOf)
	if err != nil {
		return 0, 0, err
	}
	dimClause, dimArg := dimensionJoinClause(filter, 3)
	args := []interface{}{fmt.Sprintf("%d-04-01", startYear), asOf}
	if dimArg != nil {
		args = append(args, dimArg)
	}
	err = db.DB.QueryRow(fmt.Sprintf(`
		SELECT COALESCE(SUM(p.credit - p.debit) FILTER (WHERE p.created_at < public.erp_day_start($1::date)), 0),
		       COALESCE(SUM(p.credit - p.debit) FILTER (WHERE p.created_at >= public.erp_day_start($1::date)), 0)
		FROM %[1]s.gl_postings p JOIN %[1]s.gl_accounts a ON a.account_code = p.account_code
		WHERE a.account_type IN ('Revenue', 'Expense')
		  AND p.created_at < public.erp_day_start($2::date + 1)%[2]s`, schema, dimClause), args...).Scan(&earlier, &thisYear)
	return earlier, thisYear, err
}
