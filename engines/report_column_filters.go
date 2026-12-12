package engines

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Report column filters and sort (515.2, 515.3). The report screen sends
// col.<key>=<text> for a column's filter box and sort=<key> (sort=-<key> for
// down) for a column title clicked. They are worked here on every row of the
// run before a page is cut, so every page, the Total line, an export and a
// saved filter agree. They run on the rows the caller is shown (after
// masking), so a hidden value can be neither found nor ranked.
const (
	reportColumnFilterPrefix = "col."
	reportSortParam          = "sort"
)

type reportView struct {
	filters []reportColumnFilter
	sortKey string
	desc    bool
}

type reportColumnFilter struct {
	key  string
	keep func(v interface{}) bool
}

func (v reportView) active() bool { return len(v.filters) > 0 || v.sortKey != "" }

// takeReportView takes the filter and sort keys out of params, so the report
// itself never sees them. Only a column the report has counts; a picture
// column is neither filtered nor sorted.
func takeReportView(params map[string]string, columns []ReportColumn) (reportView, map[string]string) {
	var view reportView
	asked := false
	for k := range params {
		if k == reportSortParam || strings.HasPrefix(k, reportColumnFilterPrefix) {
			asked = true
			break
		}
	}
	if !asked {
		return view, params
	}
	known := map[string]bool{}
	for _, c := range columns {
		if c.Type != "image" {
			known[c.Key] = true
		}
	}
	rest := make(map[string]string, len(params))
	for k, val := range params {
		val = strings.TrimSpace(val)
		switch {
		case k == reportSortParam:
			if key := strings.TrimPrefix(val, "-"); known[key] {
				view.sortKey, view.desc = key, strings.HasPrefix(val, "-")
			}
		case strings.HasPrefix(k, reportColumnFilterPrefix):
			if key := strings.TrimPrefix(k, reportColumnFilterPrefix); val != "" && known[key] {
				view.filters = append(view.filters, reportColumnFilter{key: key, keep: reportFilterTest(val)})
			}
		default:
			rest[k] = params[k]
		}
	}
	return view, rest
}

// cutReportView filters and sorts rows, then cuts the page when one is asked
// for. A sort replaces the report's own order, so "newest first" no longer
// reverses it.
func cutReportView(rows []map[string]interface{}, columns []ReportColumn, masked bool, page *ReportPage, view reportView) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(rows))
	for _, r := range rows {
		keep := true
		for _, f := range view.filters {
			if !f.keep(r[f.key]) {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, r)
		}
	}
	if view.sortKey != "" {
		sortReportRows(out, view.sortKey, view.desc)
	}
	if page != nil && page.Limit > 0 {
		if view.sortKey != "" {
			page.Desc = false
		}
		out = slicePage(out, columns, masked, page)
	}
	return out
}

// sortReportRows sorts by one column: by value when every filled cell in it is
// a number, otherwise as text (dates are written 2026-12-02, so text order is
// date order). Blank cells go last either way; equal cells keep the report's
// order.
func sortReportRows(rows []map[string]interface{}, key string, desc bool) {
	// A column of timestamps sorts by the full time, not the minute the
	// screen shows, so rows within one minute still come in time order.
	numeric, timed := true, true
	for _, r := range rows {
		if v := r[key]; !reportCellBlank(v) {
			if numeric {
				_, numeric = reportCellNumber(v, true)
			}
			if timed {
				_, timed = reportCellTime(v)
			}
			if !numeric && !timed {
				break
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i][key], rows[j][key]
		blankA, blankB := reportCellBlank(a), reportCellBlank(b)
		if blankA || blankB {
			return !blankA && blankB
		}
		var c int
		if numeric {
			x, _ := reportCellNumber(a, true)
			y, _ := reportCellNumber(b, true)
			c = compareFloats(x, y)
		} else if timed {
			x, _ := reportCellTime(a)
			y, _ := reportCellTime(b)
			c = x.Compare(y)
		} else {
			c = strings.Compare(strings.ToLower(reportViewText(a)), strings.ToLower(reportViewText(b)))
		}
		if desc {
			return c > 0
		}
		return c < 0
	})
}

// reportFilterTest reads what was typed in a filter box:
//   - text finds cells that contain it (any case);
//   - a number finds that number in a number column (and contains it in text);
//   - >, >=, <, <=, = and != compare numbers, dates (2026-12-02) or text;
//     "=" alone finds blank cells and "!=" alone filled ones;
//   - a..b finds a to b, both included.
func reportFilterTest(text string) func(v interface{}) bool {
	if lo, hi, ok := strings.Cut(text, ".."); ok && strings.TrimSpace(lo) != "" && strings.TrimSpace(hi) != "" {
		lo, hi = strings.TrimSpace(lo), strings.TrimSpace(hi)
		return func(v interface{}) bool {
			a, okA := reportCompareCell(v, lo)
			b, okB := reportCompareCell(v, hi)
			return okA && okB && a >= 0 && b <= 0
		}
	}
	for _, op := range []string{">=", "<=", "!=", ">", "<", "="} {
		rest, ok := strings.CutPrefix(text, op)
		if !ok {
			continue
		}
		want := strings.TrimSpace(rest)
		if want == "" {
			return func(v interface{}) bool { return reportCellBlank(v) == (op == "=") }
		}
		return func(v interface{}) bool {
			c, ok := reportCompareCell(v, want)
			switch op {
			case ">=":
				return ok && c >= 0
			case "<=":
				return ok && c <= 0
			case ">":
				return ok && c > 0
			case "<":
				return ok && c < 0
			case "=":
				return ok && c == 0
			default: // !=
				return !ok || c != 0
			}
		}
	}
	lower := strings.ToLower(text)
	n, numErr := strconv.ParseFloat(strings.ReplaceAll(text, ",", ""), 64)
	return func(v interface{}) bool {
		if numErr == nil {
			if x, ok := reportCellNumber(v, false); ok {
				return math.Abs(x-n) < 1e-9
			}
		}
		if strings.Contains(strings.ToLower(reportViewText(v)), lower) {
			return true
		}
		shown := reportViewShownDate(v)
		return shown != "" && strings.Contains(strings.ToLower(shown), lower)
	}
}

// reportViewShownDate is a date as the screen writes it (27 Jul 2026 14:12),
// so typing "Jul" or "27 Jul" finds it as well as 2026-07-27 does.
func reportViewShownDate(v interface{}) string {
	if ts, ok := reportCellTime(v); ok {
		return ts.In(BusinessLocation()).Format("02 Jan 2006 15:04")
	}
	if s, ok := v.(string); ok && len(s) == 10 {
		if d, err := time.Parse("2006-01-02", s); err == nil {
			return d.Format("02 Jan 2006")
		}
	}
	return ""
}

// reportCompareCell compares a cell with what was typed: as numbers when both
// are numbers, as days when a date was typed (2026-12-02 takes in that whole
// day), otherwise as text. ok is false when the cell is blank, or is not a
// number but a number was typed.
func reportCompareCell(v interface{}, want string) (int, bool) {
	if reportCellBlank(v) {
		return 0, false
	}
	if n, err := strconv.ParseFloat(strings.ReplaceAll(want, ",", ""), 64); err == nil {
		x, ok := reportCellNumber(v, true)
		if !ok {
			return 0, false
		}
		return compareFloats(x, n), true
	}
	cell := strings.ToLower(reportViewText(v))
	want = strings.ToLower(want)
	if reportTypedDate.MatchString(want) && len(cell) > len(want) {
		cell = cell[:len(want)]
	}
	return strings.Compare(cell, want), true
}

var reportTypedDate = regexp.MustCompile(`^\d{4}-\d{2}(-\d{2})?$`)

var reportTimestampText = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}`)

// reportViewText is a cell as the screen reads it: a full timestamp in the
// business's time zone as 2026-12-02 18:22; anything else as the export
// writes it (reportCellText).
func reportViewText(v interface{}) string {
	if ts, ok := reportCellTime(v); ok {
		return ts.In(BusinessLocation()).Format("2006-01-02 15:04")
	}
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return reportCellText(v)
}

// reportCellTime reads a timestamp cell: a time, or text like
// 2026-12-02T12:52:00.123Z.
func reportCellTime(v interface{}) (time.Time, bool) {
	switch t := v.(type) {
	case time.Time:
		return t, true
	case string:
		if reportTimestampText.MatchString(t) {
			ts, err := time.Parse(time.RFC3339Nano, t)
			return ts, err == nil
		}
	}
	return time.Time{}, false
}

// reportCellNumber reads a number cell. A number written as text (a code like
// 101012) counts only when text is true: a typed number finds a code by
// what it contains, but compares and sorts it as a number.
func reportCellNumber(v interface{}, text bool) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case int32:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint64:
		return float64(n), true
	case uint32:
		return float64(n), true
	case string:
		if !text {
			return 0, false
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		if s, ok := v.(fmt.Stringer); ok && text {
			f, err := strconv.ParseFloat(s.String(), 64)
			return f, err == nil
		}
		return 0, false
	}
}

func reportCellBlank(v interface{}) bool {
	if v == nil {
		return true
	}
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) == ""
}

func compareFloats(a, b float64) int {
	switch {
	case math.Abs(a-b) < 1e-9:
		return 0
	case a < b:
		return -1
	default:
		return 1
	}
}
