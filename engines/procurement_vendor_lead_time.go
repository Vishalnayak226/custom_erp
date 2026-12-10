package engines

// Item 323.5 (asks 323 and 331): vendor lead time as measured, not as typed.
//
// For every purchase-order line received in the window, the lead time is the
// days from the order's approval (its last Approved in the approval log, or
// its creation when it needed none) to the first goods receipt of that item
// against it. Promised against actual compares the receipt date with the
// order's expected delivery date. The figures are kept per vendor x item, per
// vendor x category and per vendor, and the planning run reads the most
// specific one with at least planningLeadMinReceipts receipts.

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"
	"wholeops_erp/db"

	"github.com/lib/pq"
)

const (
	planningLeadMinReceipts = 3
	vendorLeadDefaultDays   = 365
)

// leadStat is the running total behind one row.
type leadStat struct {
	n, late         int
	sum, sumSq      float64
	min, max        float64
	lateSum         float64
	promisedSamples int
	days            []float64 // each sample, for on time against the measured mean (323.14)
}

func (s *leadStat) add(days float64, lateDays float64, promised bool) {
	if s.n == 0 || days < s.min {
		s.min = days
	}
	if s.n == 0 || days > s.max {
		s.max = days
	}
	s.n++
	s.sum += days
	s.sumSq += days * days
	s.days = append(s.days, days)
	if promised {
		s.promisedSamples++
		if lateDays > 0 {
			s.late++
			s.lateSum += lateDays
		}
	}
}

func (s *leadStat) mean() float64 {
	if s.n == 0 {
		return 0
	}
	return s.sum / float64(s.n)
}

// sd is the sample standard deviation (0 below two receipts).
func (s *leadStat) sd() float64 {
	if s.n < 2 {
		return 0
	}
	v := (s.sumSq - s.sum*s.sum/float64(s.n)) / float64(s.n-1)
	if v < 0 {
		return 0
	}
	return math.Sqrt(v)
}

// VendorLeadTimeRow is one vendor x item, vendor x category or vendor.
type VendorLeadTimeRow struct {
	Vendor       string  `json:"vendor"`
	Level        string  `json:"level"` // Item, Category, Vendor
	Sku          string  `json:"sku"`
	Category     string  `json:"category"`
	Receipts     int     `json:"receipts"`
	MeanDays     float64 `json:"mean_days"`
	SDDays       float64 `json:"sd_days"`
	MinDays      float64 `json:"min_days"`
	MaxDays      float64 `json:"max_days"`
	WithPromise  int     `json:"with_promise"`
	Late         int     `json:"late"`
	LatePct      float64 `json:"late_pct"`
	MeanLateDays float64 `json:"mean_late_days"`
}

// vendorLeadTimes is every lead-time figure for a schema, keyed
// "item|vendor|sku", "cat|vendor|category" and "vendor|vendor".
func vendorLeadTimes(schema string, days int) (map[string]*leadStat, map[string]string, error) {
	if days <= 0 {
		days = vendorLeadDefaultDays
	}
	type po struct {
		vendor   string
		approved time.Time
		expected string
	}
	pos := map[string]po{}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT p.id, COALESCE(p.data->>'vendor', ''), COALESCE(p.data->>'expected_delivery_date', ''),
		       COALESCE((SELECT MAX(a.created_at) FROM %[1]s.approval_log a
		                  WHERE a.doctype = 'PurchaseOrder' AND a.document_id = p.id AND a.action = 'Approved'),
		                p.created_at)::timestamptz
		  FROM %[1]s.documents p
		 WHERE p.doctype = 'PurchaseOrder' AND p.deleted_at IS NULL
		   AND p.created_at > CURRENT_TIMESTAMP - make_interval(days => $1 + 180)`, schema), days)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var id string
		var p po
		if rows.Scan(&id, &p.vendor, &p.expected, &p.approved) == nil && p.vendor != "" {
			pos[id] = p
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	first := map[string]time.Time{} // po|sku -> first receipt
	grows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(data->>'po_id', ''), COALESCE(data->>'received_items', ''),
		       COALESCE(NULLIF(data->>'received_at', '')::timestamptz, created_at::timestamptz)
		  FROM %s.documents
		 WHERE doctype = 'GRN' AND deleted_at IS NULL AND COALESCE(status, '') NOT IN ('Cancelled', 'Rejected', 'Draft')
		   AND created_at > CURRENT_TIMESTAMP - make_interval(days => $1)`, schema), days)
	if err != nil {
		return nil, nil, err
	}
	for grows.Next() {
		var headerPO, raw string
		var at time.Time
		if grows.Scan(&headerPO, &raw, &at) != nil || raw == "" {
			continue
		}
		var lines []grnReceivedLine
		if json.Unmarshal([]byte(raw), &lines) != nil {
			continue
		}
		for _, l := range lines {
			poID := l.POID
			if poID == "" {
				poID = headerPO
			}
			if poID == "" || l.Sku == "" || l.Qty <= 0 {
				continue
			}
			k := poID + "|" + l.Sku
			if cur, ok := first[k]; !ok || at.Before(cur) {
				first[k] = at
			}
		}
	}
	grows.Close()
	if err := grows.Err(); err != nil {
		return nil, nil, err
	}

	skuSet := map[string]bool{}
	for k := range first {
		skuSet[k[strings.Index(k, "|")+1:]] = true
	}
	skus := make([]string, 0, len(skuSet))
	for s := range skuSet {
		skus = append(skus, s)
	}
	cats := itemCategories(schema, skus)

	stats := map[string]*leadStat{}
	bump := func(key string, d, late float64, promised bool) {
		s := stats[key]
		if s == nil {
			s = &leadStat{}
			stats[key] = s
		}
		s.add(d, late, promised)
	}
	loc := BusinessLocation()
	for k, at := range first {
		i := strings.Index(k, "|")
		p, ok := pos[k[:i]]
		if !ok {
			continue
		}
		sku := k[i+1:]
		d := at.Sub(p.approved).Hours() / 24
		if d < 0 {
			d = 0
		}
		d = math.Round(d*10) / 10
		late, promised := 0.0, false
		if exp, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(p.expected), loc); err == nil {
			promised = true
			got := at.In(loc)
			gotDay := time.Date(got.Year(), got.Month(), got.Day(), 0, 0, 0, 0, loc)
			late = math.Round(gotDay.Sub(exp).Hours() / 24)
		}
		bump("item|"+p.vendor+"|"+sku, d, late, promised)
		if c := cats[sku]; c != "" {
			bump("cat|"+p.vendor+"|"+c, d, late, promised)
		}
		bump("vendor|"+p.vendor, d, late, promised)
	}
	return stats, cats, nil
}

// itemCategories maps each item (by id and by code) to its category.
func itemCategories(schema string, skus []string) map[string]string {
	out := map[string]string{}
	if len(skus) == 0 {
		return out
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT id, COALESCE(data->>'code', ''), COALESCE(data->>'category', '')
		  FROM %s.documents
		 WHERE doctype = 'Item' AND deleted_at IS NULL AND (id = ANY($1) OR data->>'code' = ANY($1))`, schema), pq.Array(skus))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, code, cat string
		if rows.Scan(&id, &code, &cat) == nil && cat != "" {
			out[id] = cat
			if code != "" {
				out[code] = cat
			}
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("itemCategories: rows: %v", err)
	}
	return out
}

// measuredLead is what the run uses for one vendor and item: the most specific
// figure with enough receipts, else ok=false.
func measuredLead(stats map[string]*leadStat, vendor, sku, category string) (mean, sd float64, level string, ok bool) {
	for _, try := range []struct{ key, level string }{
		{"item|" + vendor + "|" + sku, "vendor x item"},
		{"cat|" + vendor + "|" + category, "vendor x category"},
		{"vendor|" + vendor, "vendor"},
	} {
		if s := stats[try.key]; s != nil && s.n >= planningLeadMinReceipts {
			return s.mean(), s.sd(), try.level, true
		}
	}
	return 0, 0, "", false
}

// VendorLeadTimes is the report: every vendor x item, x category and vendor
// line, optionally for one vendor.
func VendorLeadTimes(tenantID, vendor string, days int) ([]VendorLeadTimeRow, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	stats, _, err := vendorLeadTimes(schema, days)
	if err != nil {
		return nil, err
	}
	vendor = strings.TrimSpace(vendor)
	out := []VendorLeadTimeRow{}
	for k, s := range stats {
		parts := strings.SplitN(k, "|", 3)
		r := VendorLeadTimeRow{Vendor: parts[1], Receipts: s.n, MeanDays: round2(s.mean()), SDDays: round2(s.sd()),
			MinDays: s.min, MaxDays: s.max, WithPromise: s.promisedSamples, Late: s.late}
		switch parts[0] {
		case "item":
			r.Level, r.Sku = "Item", parts[2]
		case "cat":
			r.Level, r.Category = "Category", parts[2]
		default:
			r.Level = "Vendor"
		}
		if vendor != "" && !strings.EqualFold(r.Vendor, vendor) {
			continue
		}
		if s.promisedSamples > 0 {
			r.LatePct = round2(100 * float64(s.late) / float64(s.promisedSamples))
		}
		if s.late > 0 {
			r.MeanLateDays = round2(s.lateSum / float64(s.late))
		}
		out = append(out, r)
	}
	order := map[string]int{"Vendor": 0, "Category": 1, "Item": 2}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Vendor != b.Vendor {
			return a.Vendor < b.Vendor
		}
		if order[a.Level] != order[b.Level] {
			return order[a.Level] < order[b.Level]
		}
		return a.Category+a.Sku < b.Category+b.Sku
	})
	return out, nil
}

func init() {
	RegisterReport(ReportDefinition{
		ID: "vendor-lead-time", Label: "Vendor lead time, measured", Category: "Procurement",
		Columns: []ReportColumn{
			{Key: "vendor", Label: "Vendor"},
			{Key: "level", Label: "Level"},
			{Key: "category", Label: "Category"},
			{Key: "sku", Label: "Item"},
			{Key: "receipts", Label: "Receipts"},
			{Key: "mean_days", Label: "Mean days"},
			{Key: "sd_days", Label: "Spread (days)"},
			{Key: "min_days", Label: "Fastest"},
			{Key: "max_days", Label: "Slowest"},
			{Key: "with_promise", Label: "With a promised date"},
			{Key: "late", Label: "Late"},
			{Key: "late_pct", Label: "Late %"},
			{Key: "mean_late_days", Label: "Mean days late"},
		},
		Params: []ReportParam{
			{Key: "vendor", Label: "Vendor (optional)", Type: "text"},
			{Key: "days", Label: "Days back (optional, 365)", Type: "text"},
		},
		Run: func(tenantID string, params map[string]string) ([]map[string]interface{}, error) {
			days := 0
			fmt.Sscanf(strings.TrimSpace(params["days"]), "%d", &days)
			rows, err := VendorLeadTimes(tenantID, params["vendor"], days)
			if err != nil {
				return nil, err
			}
			return structsToRows(rows)
		},
	})
}
