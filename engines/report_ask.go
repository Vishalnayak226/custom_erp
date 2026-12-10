package engines

// Ask (items 348.1 and 348.2, user 2026-11-29: "Any query by user should be
// able to answer"; "AI should not consume token"). A question about the
// business is answered from the client's own reports, with no AI model and no
// tokens. The question is read by rules: a topic, an item, a store and a
// period. The closest report runs through RunReportContext, so the user's role,
// stores and field masking apply exactly as on the Reports page. Industry
// questions read the notes shipped with the ERP (report_ask_industry.json),
// each set dated with when it was written.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"wholeops_erp/db"
)

// AskChip is one thing the question was read as: "Store: Koramangala".
type AskChip struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// AskFact is one figure in an answer.
type AskFact struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// AskLink opens a report with its filters filled in.
type AskLink struct {
	ReportID string            `json:"report_id"`
	Label    string            `json:"label"`
	Params   map[string]string `json:"params,omitempty"`
}

// AskNote is a titled list of industry points.
type AskNote struct {
	Title  string   `json:"title"`
	Points []string `json:"points"`
}

// AskAnswer is what the Ask page shows for one question.
type AskAnswer struct {
	Question   string                   `json:"question"`
	Topic      string                   `json:"topic"`
	Answer     string                   `json:"answer"`
	Understood []AskChip                `json:"understood,omitempty"`
	Facts      []AskFact                `json:"facts,omitempty"`
	Columns    []ReportColumn           `json:"columns,omitempty"`
	Rows       []map[string]interface{} `json:"rows,omitempty"`
	Source     *AskLink                 `json:"source,omitempty"`
	Points     []string                 `json:"points,omitempty"`
	Notes      []AskNote                `json:"notes,omitempty"`
	Basis      string                   `json:"basis,omitempty"`
	AsOf       string                   `json:"as_of,omitempty"`
	Choices    []string                 `json:"choices,omitempty"`
	SeeAlso    []AskLink                `json:"see_also,omitempty"`
	Hints      []AskHint                `json:"hints,omitempty"` // fill-in questions when it was not read (470.1)
}

const (
	askMaxQuestion  = 300
	askMaxInput     = 2000 // a pasted question; Ask reads one sentence of it (470.6)
	askDefaultRows  = 10
	askMaxRows      = 25
	askMaxStoreRows = 200 // a top list in each store (474.2)
)

// askExamples are offered when a question could not be read.
var askExamples = []string{
	"How much stock do we have?",
	"What is my stock worth?",
	"Where is my stock?",
	"Sales this month",
	"Top selling items last 30 days",
	"What is slow-moving?",
	"What should I reorder?",
	"Who owes us money?",
	"Profit last month",
	"How should we grow?",
	"What is happening in our industry?",
}

type askTopic struct {
	id      string
	weight  int
	phrases []string
}

// askTopics are read in this order; on a tie the earlier one wins, so
// strategy beats industry and margin beats profit.
var askTopics = []askTopic{
	{"strategy", 3, []string{"strategy", "strategies", "strategise", "strategize", "what should i do", "what should we do", "what to do",
		"how to grow", "grow", "growth", "improve", "advice", "advise", "suggest", "suggestion", "suggestions", "focus on",
		"next step", "next steps", "increase sales", "boost"}},
	{"industry", 3, []string{"industry", "market", "markets", "competitor", "competitors", "competition", "benchmark", "benchmarks",
		"trend", "trends", "season", "seasons", "seasonal", "festival", "festivals", "festive", "diwali", "wedding season",
		"regulation", "regulations", "rules for"}},
	{"reorder", 3, []string{"reorder", "re order", "replenish", "replenishment", "running out", "run out", "out of stock", "low stock",
		"stock out", "stockout", "what to buy", "what should i buy", "what should we buy", "buy more", "order more", "shortage",
		"what to order", "what should i order", "what should we order", "need to order", "running low", "low on stock", "almost out",
		"about to finish", "short of", "refill", "restock"}},
	{"slow", 3, []string{"slow", "slow moving", "slow movers", "dead stock", "ageing", "aging", "old stock", "not selling",
		"non moving", "stuck", "not moving", "unsold", "not sold", "least sold", "least selling", "worst selling", "worst seller",
		"worst sellers", "lowest selling", "no sale", "no sales", "zero sale", "zero sales"}},
	{"top_customers", 4, []string{"top customer", "top customers", "best customer", "best customers", "biggest customer",
		"biggest customers", "loyal customer", "loyal customers", "most valuable customer", "most valuable customers"}},
	{"top", 3, []string{"top", "best", "best selling", "best seller", "best sellers", "bestseller", "bestsellers", "fast moving",
		"fast movers", "fast selling", "selling fast", "most sold", "popular", "top selling", "most selling", "highest selling",
		"best performing", "top performing", "best performer", "best performers", "top performer", "top performers", "top seller",
		"top sellers", "highest sales", "highest sale", "maximum sale", "max sale", "hot selling", "hot seller", "hot sellers",
		"trending", "star product", "star products", "moving fast"}},
	{"worth", 3, []string{"worth", "value", "valuation", "stock value", "inventory value", "capital", "money in stock",
		"money stuck", "money tied"}},
	{"where", 3, []string{"where", "which store", "which stores", "which location", "which locations", "located", "location of",
		"which branch", "which shop", "which outlet", "store wise", "storewise", "branch wise", "location wise", "by store",
		"per store", "each store"}},
	{"margin", 3, []string{"margin", "margins", "markup", "gross profit", "gross margin"}},
	{"profit", 3, []string{"profit", "profits", "loss", "losses", "net profit", "earn", "earned", "earning", "earnings",
		"p and l", "pnl", "bottom line"}},
	{"receivable", 3, []string{"owe us", "owes us", "owe me", "owes me", "receivable", "receivables", "debtors", "collect",
		"collection", "collections", "customer dues", "outstanding from", "outstanding", "pending payment", "pending payments",
		"payment pending", "payments pending", "due from", "dues from", "to collect", "money to collect", "customer outstanding",
		"customers outstanding", "credit sales", "to receive"}},
	{"payable", 3, []string{"we owe", "i owe", "payable", "payables", "creditors", "supplier dues", "vendor dues",
		"pay suppliers", "pay vendors", "owe suppliers", "owe vendors", "supplier outstanding", "suppliers outstanding",
		"vendor outstanding", "vendors outstanding", "due to suppliers", "due to vendors", "bills to pay"}},
	{"returns", 3, []string{"return", "returns", "returned", "refund", "refunds", "credit note", "credit notes", "exchange",
		"exchanges", "exchanged"}},
	{"gst", 3, []string{"gst", "tax", "taxes", "itc", "input credit", "input tax", "tax payable", "gstr"}},
	{"tender", 3, []string{"tender", "tenders", "tender wise", "tenderwise", "tender type", "tender types", "payment mode",
		"payment modes", "mode of payment", "modes of payment", "mop", "paymode", "pay mode", "payment type", "payment types",
		"payment method", "payment methods", "cash and card", "cash card upi", "upi", "card payments", "cash sales",
		"card sales", "upi sales"}},
	{"orders", 2, []string{"order", "orders", "open order", "open orders", "pending order", "pending orders", "late order", "late orders", "backlog",
		"dispatch", "fulfil", "fulfill", "fulfilment", "fulfillment", "shipment", "shipments"}},
	{"customers", 2, []string{"customer", "customers", "client", "clients", "buyers", "churn", "repeat", "footfall", "walk ins",
		"walkins", "new customers", "visitors"}},
	{"sales", 2, []string{"sales", "sale", "sold", "sell", "sells", "selling", "revenue", "turnover", "bills", "billing",
		"income", "how much business", "total business", "business done", "average bill", "abv", "atv", "basket size", "takings"}},
	{"stock", 1, []string{"stock", "stocks", "inventory", "on hand", "how many", "quantity", "qty", "available", "pieces", "units",
		"in hand", "closing stock", "stock left"}},
}

var askTopicLabels = map[string]string{
	"stock": "Stock on hand", "where": "Stock by store", "worth": "Stock value", "slow": "Slow stock", "reorder": "Reorder",
	"top": "Top sellers", "top_customers": "Top customers", "sales": "Sales", "margin": "Margin", "profit": "Profit",
	"receivable": "Owed to us", "payable": "We owe", "returns": "Returns", "gst": "GST", "orders": "Orders",
	"customers": "Customers", "industry": "Industry", "strategy": "Strategy", "search": "Reports", "help": "Help",
	"tender": "Tender-wise sales", "ai_report": "Report picked by AI",
}

// askFollowUps are the next questions offered under each kind of answer.
var askFollowUps = map[string][]string{
	"stock":         {"What is my stock worth?", "Where is my stock?", "What is slow-moving?"},
	"where":         {"How much stock do we have?", "What should I reorder?"},
	"worth":         {"What is slow-moving?", "Where is my stock?"},
	"slow":          {"What is my stock worth?", "Top selling items last 30 days"},
	"reorder":       {"Top selling items last 30 days", "What is slow-moving?"},
	"top":           {"What should I reorder?", "Margin this month"},
	"top_customers": {"How are our customers doing?", "Sales this month"},
	"sales":         {"Top selling items last 30 days", "Sales last month", "Margin this month"},
	"margin":        {"Top selling items last 30 days", "Profit this month"},
	"profit":        {"Margin this month", "Who owes us money?"},
	"receivable":    {"What do we owe suppliers?", "Profit this month"},
	"payable":       {"Who owes us money?", "What is my stock worth?"},
	"returns":       {"Sales this month", "Top selling items last 30 days"},
	"gst":           {"Profit last month", "Sales last month"},
	"orders":        {"Sales this month", "What should I reorder?"},
	"tender":        {"Sales this month", "Top selling items last 30 days"},
	"customers":     {"Who are our top customers?", "Sales this month"},
	"industry":      {"How should we grow?", "Sales this month"},
	"strategy":      {"What is happening in our industry?", "What is slow-moving?", "What should I reorder?"},
}

// askStopWords never name an item.
var askStopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the is are was were be been being am do does did done doing have has had having
		i me my mine we us our ours you your it its this that these those there here what whats which who whom whose when
		where why how much many any some all each every per of in on at to for from by with about into over under than then
		so and or but not no yes please show tell give list find get see know want need can could would should will shall
		might must let lets kindly right now currently current today total overall overview summary details detail report
		reports number numbers count amount amounts quantity qty value figure figures info information data going look
		looking like more most less least big biggest small high highest low lowest good bad better worst also just only
		still yet again ever up down out off them they their theirs he she his her store stores shop shops outlet outlets
		branch branches location locations warehouse warehouses item items product products sku skus article articles goods
		thing things stuff business company firm org organisation organization money rs inr rupees lakh lakhs crore crores
		left remaining hand doing happening going whole entire every may last past previous next days day weeks week
		months month year years supplier suppliers vendor vendors`) {
		askStopWords[w] = true
	}
}

var askMonths = map[string]int{
	"january": 1, "jan": 1, "february": 2, "feb": 2, "march": 3, "mar": 3, "april": 4, "apr": 4, "may": 5,
	"june": 6, "jun": 6, "july": 7, "jul": 7, "august": 8, "aug": 8, "september": 9, "sep": 9, "sept": 9,
	"october": 10, "oct": 10, "november": 11, "nov": 11, "december": 12, "dec": 12,
}

// askMonthLead are the words that make "may" a month: "in may", "for may".
var askMonthLead = map[string]bool{"in": true, "for": true, "of": true, "during": true, "since": true}

// askIndustryWords map the words a question may name an industry by to its code.
var askIndustryWords = map[string]string{
	"jewelry": "JEWELRY", "jewellery": "JEWELRY", "jeweller": "JEWELRY", "jewelers": "JEWELRY", "gold": "JEWELRY",
	"food": "FOOD_BEV", "restaurant": "FOOD_BEV", "restaurants": "FOOD_BEV", "grocery": "FOOD_BEV", "fmcg": "FOOD_BEV", "beverage": "FOOD_BEV", "beverages": "FOOD_BEV",
	"auto": "AUTO", "automobile": "AUTO", "automotive": "AUTO", "spares": "AUTO", "tyres": "AUTO",
	"clothing": "CLOTHING", "apparel": "CLOTHING", "fashion": "CLOTHING", "garment": "CLOTHING", "garments": "CLOTHING", "textile": "CLOTHING", "textiles": "CLOTHING",
	"pharma": "PHARMA", "pharmacy": "PHARMA", "pharmaceutical": "PHARMA", "chemist": "PHARMA", "medicines": "PHARMA",
	"metal": "METAL", "metals": "METAL", "steel": "METAL", "aluminium": "METAL", "copper": "METAL",
	"construction": "CONSTRUCTION", "cement": "CONSTRUCTION", "builder": "CONSTRUCTION", "builders": "CONSTRUCTION",
	"medical": "MEDICAL", "hospital": "MEDICAL", "hospitals": "MEDICAL", "surgical": "MEDICAL", "devices": "MEDICAL",
	"semiconductor": "SEMICONDUCTOR", "semiconductors": "SEMICONDUCTOR", "electronics": "SEMICONDUCTOR", "components": "SEMICONDUCTOR", "chips": "SEMICONDUCTOR",
	"agriculture": "AGRICULTURE", "agri": "AGRICULTURE", "farm": "AGRICULTURE", "farming": "AGRICULTURE", "seeds": "AGRICULTURE", "fertiliser": "AGRICULTURE", "fertilizer": "AGRICULTURE",
}

// --- Reading the question --------------------------------------------------

var askNonWord = regexp.MustCompile(`[^a-z0-9]+`)

func askNormalise(s string) string {
	s = strings.ToLower(s)
	s = strings.NewReplacer("&", " and ", "'", "", "’", "").Replace(s)
	return strings.TrimSpace(askNonWord.ReplaceAllString(s, " "))
}

// askFind is where phrase starts in words, or -1.
func askFind(words []string, phrase string) int {
	p := strings.Fields(phrase)
	if len(p) == 0 {
		return -1
	}
	for i := 0; i+len(p) <= len(words); i++ {
		match := true
		for j := range p {
			if words[i+j] != p[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func askMark(used []bool, from, n int) {
	for i := from; i < from+n && i < len(used); i++ {
		used[i] = true
	}
}

// askPeriod is a date range a question named, or the topic's default.
type askPeriod struct {
	from, to time.Time
	label    string
	monthly  bool // a month or month to date: compared with the month before
	// alt is the other way to read the words at..at+n: "this year" is read
	// as the financial year and offered as the calendar year (462.1).
	alt   string
	at, n int
}

func (p *askPeriod) fromText() string { return p.from.Format("2006-01-02") }
func (p *askPeriod) toText() string   { return p.to.Format("2006-01-02") }

// rangeText is "1-29 Nov 2026", "29 Nov 2026" or "1 Oct 2025 - 31 Mar 2026".
func (p *askPeriod) rangeText() string {
	switch {
	case p.from.Equal(p.to):
		return p.to.Format("2 Jan 2006")
	case p.from.Year() == p.to.Year() && p.from.Month() == p.to.Month():
		return fmt.Sprintf("%d-%s", p.from.Day(), p.to.Format("2 Jan 2006"))
	case p.from.Year() == p.to.Year():
		return p.from.Format("2 Jan") + " - " + p.to.Format("2 Jan 2006")
	}
	return p.from.Format("2 Jan 2006") + " - " + p.to.Format("2 Jan 2006")
}

// before is the period to compare with, and how to say it.
func (p *askPeriod) before() (*askPeriod, string) {
	if p.monthly {
		s := p.from.AddDate(0, -1, 0)
		monthEnd := s.AddDate(0, 1, -1)
		if p.to.Equal(p.from.AddDate(0, 1, -1)) {
			return &askPeriod{from: s, to: monthEnd}, "the month before"
		}
		e := s.AddDate(0, 0, int(p.to.Sub(p.from).Hours()/24))
		if e.After(monthEnd) {
			e = monthEnd
		}
		return &askPeriod{from: s, to: e}, "the same days a month before"
	}
	n := int(p.to.Sub(p.from).Hours()/24) + 1
	e := p.from.AddDate(0, 0, -1)
	return &askPeriod{from: e.AddDate(0, 0, -(n - 1)), to: e}, fmt.Sprintf("the %d days before", n)
}

func askDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func askMonthStart(t time.Time) time.Time { return askDay(t.Year(), t.Month(), 1) }

// askFYStart is 1 April of t's Indian financial year.
func askFYStart(t time.Time) time.Time {
	y := t.Year()
	if t.Month() < time.April {
		y--
	}
	return askDay(y, time.April, 1)
}

func askQuarterStart(t time.Time) time.Time {
	return askDay(t.Year(), time.Month((int(t.Month())-1)/3*3+1), 1)
}

func askWeekStart(t time.Time) time.Time {
	wd := int(t.Weekday())
	if wd == 0 {
		wd = 7
	}
	return t.AddDate(0, 0, -(wd - 1))
}

func askMonthPeriod(start, today time.Time, label string) *askPeriod {
	end := start.AddDate(0, 1, -1)
	if end.After(today) {
		end = today
	}
	return &askPeriod{from: start, to: end, label: label, monthly: true}
}

// askParsePeriod finds the period a question names, or nil.
func askParsePeriod(words []string, used []bool, today time.Time) *askPeriod {
	fixed := []struct {
		phrases []string
		make    func() *askPeriod
	}{
		{[]string{"day before yesterday"}, func() *askPeriod {
			d := today.AddDate(0, 0, -2)
			return &askPeriod{from: d, to: d, label: "day before yesterday"}
		}},
		{[]string{"last calendar year", "previous calendar year"}, func() *askPeriod {
			return &askPeriod{from: askDay(today.Year()-1, time.January, 1), to: askDay(today.Year()-1, time.December, 31), label: "last calendar year"}
		}},
		{[]string{"this calendar year", "current calendar year", "calendar year"}, func() *askPeriod {
			return &askPeriod{from: askDay(today.Year(), time.January, 1), to: today, label: "this calendar year"}
		}},
		{[]string{"last financial year", "previous financial year", "last fy", "previous fy", "last year", "previous year"}, func() *askPeriod {
			s := askFYStart(today).AddDate(-1, 0, 0)
			return &askPeriod{from: s, to: s.AddDate(1, 0, -1), label: "last financial year"}
		}},
		{[]string{"this financial year", "current financial year", "this fy", "year to date", "ytd", "this year"}, func() *askPeriod {
			return &askPeriod{from: askFYStart(today), to: today, label: "this financial year"}
		}},
		{[]string{"last quarter", "previous quarter"}, func() *askPeriod {
			s := askQuarterStart(today).AddDate(0, -3, 0)
			return &askPeriod{from: s, to: s.AddDate(0, 3, -1), label: "last quarter"}
		}},
		{[]string{"this quarter", "current quarter"}, func() *askPeriod {
			return &askPeriod{from: askQuarterStart(today), to: today, label: "this quarter"}
		}},
		{[]string{"last month", "previous month"}, func() *askPeriod {
			return askMonthPeriod(askMonthStart(today).AddDate(0, -1, 0), today, "last month")
		}},
		{[]string{"this month", "current month", "month to date", "mtd"}, func() *askPeriod {
			return askMonthPeriod(askMonthStart(today), today, "this month")
		}},
		{[]string{"last week", "previous week"}, func() *askPeriod {
			s := askWeekStart(today).AddDate(0, 0, -7)
			return &askPeriod{from: s, to: s.AddDate(0, 0, 6), label: "last week"}
		}},
		{[]string{"this week", "current week"}, func() *askPeriod {
			return &askPeriod{from: askWeekStart(today), to: today, label: "this week"}
		}},
		{[]string{"yesterday"}, func() *askPeriod {
			d := today.AddDate(0, 0, -1)
			return &askPeriod{from: d, to: d, label: "yesterday"}
		}},
		{[]string{"today", "so far today"}, func() *askPeriod {
			return &askPeriod{from: today, to: today, label: "today"}
		}},
	}
	for _, f := range fixed {
		for _, p := range f.phrases {
			if i := askFind(words, p); i >= 0 {
				n := len(strings.Fields(p))
				askMark(used, i, n)
				per := f.make()
				switch p {
				case "this year":
					per.alt, per.at, per.n = "this calendar year", i, n
				case "last year":
					per.alt, per.at, per.n = "last calendar year", i, n
				}
				return per
			}
		}
	}
	// Q1-Q4, H1/H2 of the financial year, a fortnight, last weekend (470.7).
	if p := askParseFYPart(words, used, today); p != nil {
		return p
	}
	// "last 7 days", "past 3 months", "past week", "last few days"
	for i := 0; i+1 < len(words); i++ {
		if words[i] != "last" && words[i] != "past" && words[i] != "previous" {
			continue
		}
		n, unit, span := 0, "", 3
		if i+2 < len(words) {
			n, unit = -1, words[i+2]
			if v, err := strconv.Atoi(words[i+1]); err == nil {
				n = v
			} else if words[i+1] == "few" {
				n = 7
			}
		}
		if n < 0 || unit == "" {
			// "past week", "past month": the week or month up to today.
			if words[i] != "past" {
				continue
			}
			n, unit, span = 1, words[i+1], 2
		}
		if n < 1 || n > 999 {
			continue
		}
		var from time.Time
		switch strings.TrimSuffix(unit, "s") {
		case "day":
			from = today.AddDate(0, 0, -(n - 1))
		case "week":
			from = today.AddDate(0, 0, -(7*n - 1))
		case "month":
			from = today.AddDate(0, -n, 1)
		case "year":
			from = today.AddDate(-n, 0, 1)
		default:
			continue
		}
		askMark(used, i, span)
		label := fmt.Sprintf("last %d %s", n, unit)
		if span == 2 {
			label = "past " + unit
		}
		return &askPeriod{from: from, to: today, label: label}
	}
	if p := askParseMonthRange(words, used, today); p != nil {
		return p
	}
	if p := askParseDay(words, used, today); p != nil {
		return p
	}
	// A month by name: "in october", "october 2025".
	for i, w := range words {
		m, ok := askMonths[w]
		if !ok || (w == "may" && (i == 0 || !askMonthLead[words[i-1]])) {
			continue
		}
		y, n := today.Year(), 1
		if i+1 < len(words) {
			if yy, err := strconv.Atoi(words[i+1]); err == nil && yy >= 2000 && yy <= 2100 {
				y, n = yy, 2
			}
		}
		s := askDay(y, time.Month(m), 1)
		if n == 1 && s.After(today) {
			s = s.AddDate(-1, 0, 0)
		}
		if s.After(today) {
			continue
		}
		askMark(used, i, n)
		return askMonthPeriod(s, today, s.Format("January 2006"))
	}
	return askParseYear(words, used, today)
}

func askAllStopWords(words []string) bool {
	for _, w := range words {
		if !askStopWords[w] {
			return false
		}
	}
	return true
}

// askTopWords are the words a row count goes with: "top 5", "best 20", and
// before them too, "3 best selling", "5 most sold" (462.1).
var askTopWords = map[string]bool{"top": true, "best": true, "first": true, "highest": true, "biggest": true,
	"leading": true, "fastest": true, "most": true}

// askParseTopN reads the number of rows to show.
func askParseTopN(words []string, used []bool) int {
	for i, w := range words {
		n, err := strconv.Atoi(w)
		if err != nil || n <= 0 || used[i] {
			continue
		}
		if (i > 0 && askTopWords[words[i-1]] && words[i-1] != "most") || (i+1 < len(words) && askTopWords[words[i+1]]) {
			used[i] = true
			return min(n, askMaxRows)
		}
	}
	return askDefaultRows
}

type askParsed struct {
	words    []string
	used     []bool // the words read as a period, store, count or topic
	phrased  []bool // the words read as part of a topic phrase of two or more
	readAs   string // the words read, when askReword or askSpellFix changed them
	topic    string
	scores   map[string]int
	period   *askPeriod
	periodAt string // the words read as the period, for a fill-in question (470.1)
	store    *StoreOption
	named    []StoreOption // every store named; store is set when there is one (470.5)
	location *askLoc       // a stock location named (470.4)
	by       string        // what a top list is counted by: "", design, category, salesperson (470.2)
	byUnits  bool          // a top list ranked by units, not value
	perStore bool          // a top list ranked inside each store (474.2)
	hasOr    bool          // two store scopes joined by "or": the first is answered (474.3)
	orNamed  []StoreOption // the other scope's stores; none means every store
	fixes    []string      // words corrected, "jaynagar → Jayanagar" (474.6)
	item     string
	industry string
	limit    int
}

// askParse reads a question by rules. It needs no database, so tests call it
// directly.
func askParse(question string, today time.Time, stores []StoreOption, locs ...askLoc) askParsed {
	words, reworded := askReword(askNormalise(question), stores)
	p := askParseWords(words, today, stores, locs)
	if fixed, ok := askSpellFix(p, today, stores, locs); ok {
		p, reworded = fixed, true
	}
	if reworded {
		p.readAs = strings.Join(p.words, " ")
	}
	return p
}

// askParseWords reads a question's words once askReword has put them into
// the words the rules know.
func askParseWords(words []string, today time.Time, stores []StoreOption, locs []askLoc) askParsed {
	used := make([]bool, len(words))
	p := askParsed{words: words, used: used, phrased: make([]bool, len(words)), scores: map[string]int{}}
	// Periods and stores first: "last month" must not read as a topic word.
	p.period = askParsePeriod(words, used, today)
	var at []string
	for i, u := range used {
		if u {
			at = append(at, words[i])
		}
	}
	p.periodAt = strings.Join(at, " ")
	hits := askParseStores(words, used, stores)
	for _, h := range hits {
		if h.slip {
			p.fixes = append(p.fixes, strings.Join(words[h.at:h.at+h.n], " ")+" → "+askHintStoreName(h.store))
		}
	}
	// 474.3: "across all stores or HSR and Jayanagar" is two scopes. The first
	// is answered and the other offered, never the two mixed.
	if k := askFind(words, "or"); k > 0 {
		var before, after []askStoreHit
		for _, h := range hits {
			if h.at < k {
				before = append(before, h)
			} else {
				after = append(after, h)
			}
		}
		allBefore, allAfter := askAllStores(words[:k]), askAllStores(words[k+1:])
		if (len(before) > 0 || allBefore) && (len(after) > 0 || allAfter) && !(allBefore && allAfter) {
			p.hasOr, hits = true, before
			for _, h := range after {
				p.orNamed = append(p.orNamed, h.store)
			}
		}
	}
	for _, h := range hits {
		p.named = append(p.named, h.store)
	}
	if len(p.named) == 1 {
		p.store = &p.named[0]
	}
	p.limit = askParseTopN(words, used)
	p.by, p.byUnits = askParseBy(words, used)
	free := append([]bool(nil), used...)
	askScoreTopics(&p)
	// "Which store sells kurtas" is about sales, not where stock sits.
	if p.topic == "where" && (p.scores["sales"] > 0 || p.scores["top"] > 0) {
		p.topic = "sales"
		if p.scores["top"] > 0 {
			p.topic = "top"
		}
	}
	// "Which store sells the most" is sales store by store, not one item;
	// "top 10 per store" is a list in each store (474.2).
	p.perStore = p.topic == "top" && askPerStore(words)
	if p.topic == "top" && askByStore(words) && !p.perStore {
		p.topic = "sales"
	}
	// "Category wise sales" is a list of categories by sales (470.2).
	if p.by != "" && p.topic == "sales" && !askByStore(words) {
		p.topic = "top"
	}
	// "Main location inventory", "damaged stock" (470.4): a location named
	// with stock, or with no other topic, is stock in that location.
	if loc, at, n := askParseLocation(words, free, locs); loc != nil && (p.topic == "" || p.topic == "stock" || p.topic == "where" ||
		p.topic == "worth" || askAnyWord(words, "location", "locations", "inventory", "stock")) {
		p.location, p.topic = loc, "stock"
		askMark(used, at, n)
		if at+n < len(words) && (words[at+n] == "location" || words[at+n] == "locations") {
			used[at+n] = true
		}
	}
	for i, w := range words {
		if code, ok := askIndustryWords[w]; ok && (p.topic == "industry" || p.topic == "strategy") {
			p.industry = code
			used[i] = true
			break
		}
	}
	var left []string
	for i, w := range words {
		if !used[i] && !askStopWords[w] {
			left = append(left, w)
		}
	}
	p.item = strings.Join(left, " ")
	// "Underlying product" names only a design (470.2): top designs.
	if p.topic == "" && (p.by == "design" || p.by == "category") {
		p.topic = "top"
	}
	// "HSR and Jaynagar store": stores and nothing else is sales there (470.5).
	if p.topic == "" && len(p.named) > 0 && p.item == "" {
		p.topic = "sales"
	}
	return p
}

func askAnyUsed(used []bool, from, n int) bool {
	for i := from; i < from+n && i < len(used); i++ {
		if used[i] {
			return true
		}
	}
	return false
}

// askItemWords are the words an item search uses: three letters or more
// (the trigram index needs three), a plural "s" dropped, at most four.
func askItemWords(item string) []string {
	var out []string
	for _, w := range strings.Fields(item) {
		if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") {
			w = strings.TrimSuffix(w, "s")
		}
		if len(w) >= 3 {
			out = append(out, w)
		}
		if len(out) == 4 {
			break
		}
	}
	return out
}

// --- Running it -------------------------------------------------------------

type askQuery struct {
	ctx      context.Context
	tenantID string
	role     string
	userID   string
	today    time.Time
	stores   []StoreOption
	limited  bool // the user sees some stores, not all
	locs     []askLoc
	missed   string // item words that matched no item: the answer covers every item (470.6)
	askParsed
}

type askRun struct {
	def   *ReportDefinition
	rows  []map[string]interface{}
	total int
}

// AskQuestion answers question for this user from their own reports.
// askHelp is the answer to an empty question: what Ask covers, and examples.
func askHelp(a *AskAnswer) {
	a.Topic = "help"
	a.Answer = "Ask about your stock, sales, money owed, what to reorder or your industry."
	a.Choices = askExamples
}

func AskQuestion(ctx context.Context, tenantID, role, userID, question string) (*AskAnswer, error) {
	question = strings.TrimSpace(question)
	if r := []rune(question); len(r) > askMaxInput {
		question = string(r[:askMaxInput])
	}
	a := &AskAnswer{Question: question}
	// The page asks with no question when it opens, for its example chips.
	if question == "" {
		askHelp(a)
		return a, nil
	}
	today, err := time.Parse("2006-01-02", BusinessToday())
	if err != nil {
		return nil, err
	}
	q := &askQuery{ctx: ctx, tenantID: tenantID, role: role, userID: userID, today: today}
	q.stores, q.limited = askStores(tenantID, role, userID)
	q.locs = askLocations(tenantID)
	// 470.6: of a long or pasted question, the first sentence Ask can read.
	if len([]rune(question)) > askMaxQuestion {
		question = askPickSentence(question, today, q.stores, q.locs)
		a.Question = question
	}
	// 474.7: the client's own words go in first; Read as shows them.
	text, taught := askApplyWords(question, askTenantWords(tenantID))
	q.askParsed = askParse(text, today, q.stores, q.locs...)
	if taught && q.readAs == "" {
		q.readAs = strings.Join(q.words, " ")
	}
	if len(q.words) == 0 {
		askHelp(a)
		return a, nil
	}
	// 348.3: a question the rules cannot read may be reworded by the
	// operator's own model (off unless set), then read by the rules again.
	byModel := false
	if q.topic == "" {
		if read := askBrainQuestion(ctx, question); read != "" {
			if p := askParse(read, today, q.stores, q.locs...); p.topic != "" {
				q.askParsed, byModel = p, true
				a.Understood = append(a.Understood, AskChip{"Read as", read})
			}
		}
	}
	// 496.12: still unread, the client's own AI key may pick a report (off
	// unless the client switched it on).
	var aiPick *askAIPick
	if q.topic == "" {
		aiPick = q.askAIPickReport(question)
	}
	if q.readAs != "" && !byModel {
		a.Understood = append(a.Understood, AskChip{"Read as", q.readAs})
	}
	if len(q.fixes) > 0 {
		a.Understood = append(a.Understood, AskChip{"Corrected", strings.Join(q.fixes, ", ")})
	}
	if q.topic == "" {
		askRecordUnread(tenantID, question) // for Reports › Ask words (474.7)
		if aiPick != nil {
			q.topic = "ai_report"
		} else {
			a.Hints = askHints(q.askParsed, today, q.stores, q.locs)
			q.topic = "search"
		}
	}
	a.Topic = q.topic
	a.Understood = append(a.Understood, AskChip{"Topic", askTopicLabels[q.topic]})
	if q.store != nil {
		a.Understood = append(a.Understood, AskChip{"Store", askStoreText(q.store)})
	}
	if len(q.named) > 1 {
		names := make([]string, len(q.named))
		for i := range q.named {
			names[i] = askStoreText(&q.named[i])
		}
		a.Understood = append(a.Understood, AskChip{"Stores", strings.Join(names, " + ")})
	}
	if q.location != nil {
		a.Understood = append(a.Understood, AskChip{"Location", q.location.Name})
	}
	switch q.topic {
	case "tender":
		q.answerTender(a)
	case "stock":
		q.answerStock(a)
	case "where":
		q.answerWhere(a)
	case "worth":
		q.answerWorth(a)
	case "slow":
		q.answerSlow(a)
	case "reorder":
		q.answerReorder(a)
	case "top":
		q.answerTop(a)
	case "top_customers":
		q.answerTopCustomers(a)
	case "sales":
		q.answerSales(a)
	case "margin":
		q.answerMargin(a)
	case "profit":
		q.answerProfit(a)
	case "receivable", "payable", "orders":
		q.answerAgeing(a)
	case "returns":
		q.answerReturns(a)
	case "gst":
		q.answerGST(a)
	case "customers":
		q.answerCustomers(a)
	case "industry":
		q.answerIndustry(a)
	case "strategy":
		q.answerStrategy(a)
	case "ai_report":
		q.answerAIPick(a, aiPick)
	default:
		q.answerSearch(a)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	extra := q.recover(a)
	if byModel {
		a.Answer = askBrainAnswer(ctx, question, a.Answer)
	}
	if q.missed != "" {
		a.Answer = fmt.Sprintf("No item matches %q, so this is for every item. ", q.missed) + a.Answer
	}
	if len(a.Choices) == 0 {
		a.Choices = askFollowUps[q.topic]
	}
	a.Choices = append(extra, a.Choices...)
	// "This year" was read as the financial year: the calendar year is one
	// click away.
	if per := q.period; per != nil && per.alt != "" && per.at+per.n <= len(q.words) {
		alt := append(append(append([]string{}, q.words[:per.at]...), per.alt), q.words[per.at+per.n:]...)
		a.Choices = append([]string{strings.Join(alt, " ")}, a.Choices...)
	}
	return a, nil
}

// askRecoverTopics are the answers a store or period can widen.
var askRecoverTopics = map[string]bool{"sales": true, "top": true, "tender": true, "margin": true, "profit": true,
	"returns": true, "gst": true, "stock": true}

// recover is the questions offered first under an answer: the other scope
// of an "or" (474.3), and for an empty answer the same question over a
// longer period or every store (474.4).
func (q *askQuery) recover(a *AskAnswer) []string {
	var out []string
	if q.hasOr {
		p := q.askParsed
		p.named, p.store, p.hasOr, p.orNamed = q.orNamed, nil, false, nil
		if len(p.named) == 1 {
			p.store = &p.named[0]
		}
		if hints := askHints(p, q.today, q.stores, q.locs); len(hints) > 0 {
			out = append(out, hints[0].Question)
		}
	}
	empty := len(a.Rows) == 0 && (strings.HasPrefix(a.Answer, "No ") || strings.HasPrefix(a.Answer, "Nothing "))
	if !empty || !askRecoverTopics[q.topic] {
		return out
	}
	period := "this financial year"
	if q.period != nil && (q.period.label == period || q.period.to.Sub(q.period.from) > 200*24*time.Hour) {
		period = "last financial year"
	}
	for _, set := range []map[string]string{{"period": period}, {"store": "across all stores"}} {
		if alt := askRephrase(q.askParsed, q.today, q.stores, q.locs, set); alt != "" {
			out = append(out, alt)
		}
	}
	return out
}

// askRephrase is the question a reading makes as its first fill-in question,
// with set changing blanks to values they offer; "" when nothing changed.
func askRephrase(p askParsed, today time.Time, stores []StoreOption, locs []askLoc, set map[string]string) string {
	hints := askHints(p, today, stores, locs)
	if len(hints) == 0 {
		return ""
	}
	parts := append([]AskHintPart(nil), hints[0].Parts...)
	changed := false
	for i := range parts {
		v, ok := set[parts[i].Slot]
		if !ok || parts[i].Slot == "" || parts[i].Value == v {
			continue
		}
		for _, o := range parts[i].Options {
			if o.Value == v {
				parts[i].Value, changed = v, true
			}
		}
	}
	if !changed {
		return ""
	}
	return askHintQuestion(parts)
}

// askStores are the stores this user may see, for reading store names in a
// question and offering a store to pick.
func askStores(tenantID, role, userID string) ([]StoreOption, bool) {
	var stores []StoreOption
	var err error
	access, limited := ReportStoreScopeFor(tenantID, role, userID)
	if limited {
		stores, err = StoresFor(tenantID, access)
	} else {
		stores, err = ListStores(tenantID)
	}
	if err != nil {
		return nil, limited
	}
	return stores, limited
}

func askStoreText(s *StoreOption) string {
	if s.Name == "" || strings.EqualFold(s.Name, s.Code) {
		return s.Code
	}
	return s.Name + " (" + s.Code + ")"
}

func (q *askQuery) storeName(code string) string {
	for _, s := range q.stores {
		if strings.EqualFold(s.Code, code) && s.Name != "" {
			return s.Name
		}
	}
	return code
}

// period is the question's period, else the topic's default.
func (q *askQuery) periodOr(def func() *askPeriod) *askPeriod {
	if q.period != nil {
		return q.period
	}
	q.period = def()
	return q.period
}

func (q *askQuery) thisMonth() *askPeriod {
	return askMonthPeriod(askMonthStart(q.today), q.today, "this month")
}

func (q *askQuery) last30() *askPeriod {
	return &askPeriod{from: q.today.AddDate(0, 0, -29), to: q.today, label: "last 30 days"}
}

func (q *askQuery) periodChip(a *AskAnswer, p *askPeriod) {
	a.Understood = append(a.Understood, AskChip{"Period", p.label + " · " + p.rangeText()})
}

// salesParams are the catalog reports' filters for a period and the store.
func (q *askQuery) salesParams(p *askPeriod) map[string]string {
	params := map[string]string{"from": p.fromText(), "to": p.toText()}
	if q.store != nil {
		params["location"] = q.store.Code
	}
	return params
}

// runQuiet runs one report as this user, every row it has up to the export
// limit, so the sums cover the whole result.
func (q *askQuery) runQuiet(reportID string, params map[string]string) (*askRun, error) {
	page := &ReportPage{Limit: maxReportRunRows}
	def, rows, _, err := RunReportContext(WithReportPage(q.ctx, page), q.tenantID, reportID, q.role, q.userID, params)
	if err != nil {
		return nil, err
	}
	if cut, ok := q.inNamed(def, rows); ok {
		return &askRun{def: def, rows: cut, total: len(cut)}, nil
	}
	return &askRun{def: def, rows: rows, total: max(page.Total, len(rows))}, nil
}

// inNamed keeps the rows of the stores a question named when it named more
// than one (470.5): the report ran for every store. A report with no store
// column is left whole, and the answer says it has no store split.
func (q *askQuery) inNamed(def *ReportDefinition, rows []map[string]interface{}) ([]map[string]interface{}, bool) {
	if len(q.named) < 2 {
		return nil, false
	}
	key := ""
	for _, k := range []string{"store_code", "location_code", "warehouse_id", "store", "location"} {
		for _, c := range def.Columns {
			if c.Key == k {
				key = k
				break
			}
		}
		if key != "" {
			break
		}
	}
	if key == "" {
		return nil, false
	}
	want := map[string]bool{}
	for _, s := range q.named {
		want[strings.ToLower(s.Code)] = true
	}
	out := rows[:0:0]
	for _, r := range rows {
		if want[strings.ToLower(askStr(r[key]))] {
			out = append(out, r)
		}
	}
	return out, true
}

// run is runQuiet that answers with the reason when the report cannot run,
// and points the answer at the report when it can.
func (q *askQuery) run(a *AskAnswer, reportID string, params map[string]string) (*askRun, bool) {
	r, err := q.runQuiet(reportID, params)
	if err != nil {
		a.Answer = askErrorText(err)
		return nil, false
	}
	a.Source = &AskLink{ReportID: reportID, Label: r.def.Label, Params: params}
	if r.total > len(r.rows) {
		a.Facts = append(a.Facts, AskFact{"Counted", fmt.Sprintf("first %s of %s rows", askQty(float64(len(r.rows))), askQty(float64(r.total)))})
	}
	return r, true
}

func askErrorText(err error) string {
	var ve *ValidationError
	if errors.As(err, &ve) && ve.Message != "" {
		return ve.Message
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "That took too long. Ask about one store or a shorter period."
	}
	return "That report could not run just now."
}

// hidden is whether the user's role may not see column key of def.
func (q *askQuery) hidden(def *ReportDefinition, key string) bool {
	for _, c := range def.Columns {
		if c.Key == key {
			return reportColumnMasked(c, q.role)
		}
	}
	return false
}

func (q *askQuery) hiddenAnswer(a *AskAnswer, what string) {
	a.Answer = what + " is hidden for your role."
}

// inStore keeps the rows of the named store.
func (q *askQuery) inStore(rows []map[string]interface{}, key string) []map[string]interface{} {
	if q.store == nil {
		return rows
	}
	out := rows[:0:0]
	for _, r := range rows {
		if strings.EqualFold(askStr(r[key]), q.store.Code) {
			out = append(out, r)
		}
	}
	return out
}

// noStoreSplit says when a figure covers every store although the question
// named one, or the user works at only some: the report has no store split.
func (q *askQuery) noStoreSplit(a *AskAnswer) {
	if q.store != nil || len(q.named) > 1 || q.limited {
		a.Facts = append(a.Facts, AskFact{"Store", "all stores - this report has no store split"})
	}
}

// items keeps the rows of the item the question named, matched by any of
// keys, else by categoryKey. It answers and returns false when nothing matches.
func (q *askQuery) items(a *AskAnswer, rows []map[string]interface{}, categoryKey string, keys ...string) ([]map[string]interface{}, bool) {
	words := askItemWords(q.item)
	if len(words) == 0 {
		return rows, true
	}
	set, n, err := askFindItems(q.ctx, q.tenantID, words)
	if err != nil {
		a.Answer = "The item search could not run just now."
		return nil, false
	}
	out := rows[:0:0]
	if n > 0 {
		for _, r := range rows {
			for _, k := range keys {
				if set[strings.ToLower(askStr(r[k]))] {
					out = append(out, r)
					break
				}
			}
		}
		a.Understood = append(a.Understood, AskChip{"Item", fmt.Sprintf("%q · %s", q.item, askPlural(n, "item"))})
		return out, true
	}
	if categoryKey != "" {
		for _, r := range rows {
			cat := strings.ToLower(askStr(r[categoryKey]))
			all := cat != ""
			for _, w := range words {
				all = all && strings.Contains(cat, w)
			}
			if all {
				out = append(out, r)
			}
		}
		if len(out) > 0 {
			a.Understood = append(a.Understood, AskChip{"Category", strconv.Quote(q.item)})
			return out, true
		}
	}
	// 470.6: words that are no item and no category do not stop the answer;
	// it covers every item and says so.
	q.missed, q.item = q.item, ""
	return rows, true
}

// askItemSearchExpr is the master search trigram index's expression
// (migrations_stage47_10_master_search_trgm.sql, mirrored in
// internal/server masterSearchIndexExpr). It must stay the same text so the
// item search below reads the index instead of every item.
const askItemSearchExpr = `(coalesce(data->>'id', '') || E'\x1f' || coalesce(data->>'code', '') || E'\x1f' || coalesce(data->>'name', '') || E'\x1f' || coalesce(data->>'item_name', '') || E'\x1f' || coalesce(data->>'barcode', '') || E'\x1f' || coalesce(data->>'parent_product_code', '') || E'\x1f' || coalesce(data->>'family', '') || E'\x1f' || coalesce(data->>'phone', '') || E'\x1f' || coalesce(data->>'email', '') || E'\x1f' || coalesce(data->>'pan', '') || E'\x1f' || coalesce(data->>'gstin', '') || E'\x1f' || coalesce(data->>'contact_phone', '') || E'\x1f' || coalesce(data->>'contact_email', ''))`

// askFindItems is every item whose code, name or barcode holds all of words:
// their ids and codes, lower case, and how many items matched.
func askFindItems(ctx context.Context, tenantID string, words []string) (map[string]bool, int, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, 0, err
	}
	conds := make([]string, len(words))
	args := make([]interface{}, len(words))
	for i, w := range words {
		conds[i] = fmt.Sprintf("%s ILIKE $%d", askItemSearchExpr, i+1)
		args[i] = "%" + likeEscape(w) + "%"
	}
	rows, err := db.DB.QueryContext(ctx, fmt.Sprintf(`SELECT id, COALESCE(data->>'code', '') FROM %s.documents
		WHERE doctype = 'Item' AND deleted_at IS NULL AND %s LIMIT 500`, schema, strings.Join(conds, " AND ")), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	set, n := map[string]bool{}, 0
	for rows.Next() {
		var id, code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, 0, err
		}
		n++
		set[strings.ToLower(id)] = true
		if code != "" {
			set[strings.ToLower(code)] = true
		}
	}
	return set, n, rows.Err()
}

// --- Row helpers --------------------------------------------------------------

func askStr(v interface{}) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func askNum(v interface{}) float64 {
	switch n := v.(type) {
	case int64:
		return float64(n)
	case int32:
		return float64(n)
	case float32:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	}
	return numFromInterface(v)
}

func askSum(rows []map[string]interface{}, key string) float64 {
	s := 0.0
	for _, r := range rows {
		s += askNum(r[key])
	}
	return round2(s)
}

func askCount(rows []map[string]interface{}, key string) int {
	seen := map[string]bool{}
	for _, r := range rows {
		if v := askStr(r[key]); v != "" {
			seen[strings.ToLower(v)] = true
		}
	}
	return len(seen)
}

func askSortDesc(rows []map[string]interface{}, key string) {
	sort.SliceStable(rows, func(i, j int) bool { return askNum(rows[i][key]) > askNum(rows[j][key]) })
}

// askGroup folds rows by keys, summing sums, largest first by sums[0]. The
// first row of a group gives its text columns.
func askGroup(rows []map[string]interface{}, keys, texts, sums []string) []map[string]interface{} {
	index := map[string]map[string]interface{}{}
	var out []map[string]interface{}
	for _, r := range rows {
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = strings.ToLower(askStr(r[k]))
		}
		id := strings.Join(parts, "\x1f")
		g, ok := index[id]
		if !ok {
			g = map[string]interface{}{}
			for _, k := range append(append([]string{}, keys...), texts...) {
				g[k] = askStr(r[k])
			}
			for _, s := range sums {
				g[s] = 0.0
			}
			index[id] = g
			out = append(out, g)
		}
		for _, s := range sums {
			g[s] = g[s].(float64) + askNum(r[s])
		}
	}
	for _, g := range out {
		for _, s := range sums {
			g[s] = round2(g[s].(float64))
		}
	}
	if len(sums) > 0 {
		askSortDesc(out, sums[0])
	}
	return out
}

func askHead(rows []map[string]interface{}, n int) []map[string]interface{} {
	if len(rows) > n {
		return rows[:n]
	}
	return rows
}

// askColumns are def's columns for keys, in that order; extra gives the
// label of a column the answer added.
func askColumns(def *ReportDefinition, extra map[string]string, keys ...string) []ReportColumn {
	out := make([]ReportColumn, 0, len(keys))
	for _, k := range keys {
		col := ReportColumn{Key: k, Label: extra[k]}
		if def != nil {
			for _, c := range def.Columns {
				if c.Key == k {
					col.Label, col.Type = c.Label, c.Type
				}
			}
		}
		if l, ok := extra[k]; ok && l != "" {
			col.Label = l
		}
		if col.Label == "" {
			col.Label = k
		}
		out = append(out, col)
	}
	return out
}

// askMoney is "₹1,23,456"; askQty is "1,23,456" or "12.5".
func askMoney(v float64) string {
	if v < 0 {
		return "-₹" + askQty(-v)
	}
	return "₹" + askQty(v)
}

func askQty(v float64) string {
	if v == math.Trunc(v) || math.Abs(v) >= 1000 {
		return strings.TrimSuffix(FormatIndianCurrency(math.Round(v)), ".00")
	}
	return strings.TrimRight(strings.TrimRight(FormatIndianCurrency(round2(v)), "0"), ".")
}

func askPct(part, whole float64) string {
	if whole == 0 {
		return "0%"
	}
	return fmt.Sprintf("%.0f%%", part/whole*100)
}

func askPlural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return askQty(float64(n)) + " " + word + "s"
}

// askChange is "up 12%", "down 8%" or "flat", against before.
func askChange(now, before float64) string {
	if before == 0 {
		if now == 0 {
			return "flat"
		}
		return "new"
	}
	pct := (now - before) / math.Abs(before) * 100
	switch {
	case math.Abs(pct) < 1:
		return "flat"
	case pct > 0:
		return fmt.Sprintf("up %.0f%%", pct)
	}
	return fmt.Sprintf("down %.0f%%", -pct)
}

func (q *askQuery) where() string {
	if q.store != nil {
		return " at " + askStoreText(q.store)
	}
	if len(q.named) > 1 {
		names := make([]string, len(q.named))
		for i := range q.named {
			names[i] = firstNonEmpty(q.named[i].Name, q.named[i].Code)
		}
		return " at " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	return ""
}

// storeParams is the Store filter of a report that sums stores (348.4:
// Inventory Valuation, Stock Ageing). A store-limited user's run is cut to
// their stores by the report itself.
func (q *askQuery) storeParams() map[string]string {
	if q.store == nil {
		return nil
	}
	return map[string]string{"location": q.store.Code}
}

// --- Answers --------------------------------------------------------------------

func (q *askQuery) answerStock(a *AskAnswer) {
	if q.location != nil {
		q.answerStockAt(a)
		return
	}
	r, ok := q.run(a, "current-stock", nil)
	if !ok {
		return
	}
	rows, ok := q.items(a, q.inStore(r.rows, "location_code"), "", "sku")
	if !ok {
		return
	}
	onHand, sellable := askSum(rows, "on_hand"), askSum(rows, "available_to_sell")
	if len(rows) == 0 || onHand == 0 {
		a.Answer = "No stock on hand" + q.where() + "."
		return
	}
	items, stores := askCount(rows, "sku"), askCount(rows, "location_code")
	a.Answer = fmt.Sprintf("%s units on hand%s: %s in %s. %s can be sold.", askQty(onHand), q.where(),
		askPlural(items, "item"), askPlural(stores, "store"), askQty(sellable))
	a.Facts = append(a.Facts, AskFact{"On hand", askQty(onHand)}, AskFact{"Can be sold", askQty(sellable)},
		AskFact{"Reserved", askQty(askSum(rows, "reserved"))}, AskFact{"Items", askQty(float64(items))})
	askSortDesc(rows, "on_hand")
	a.Columns = askColumns(r.def, nil, "sku", "location_code", "on_hand", "available_to_sell")
	a.Rows = askHead(rows, q.limit)
}

func (q *askQuery) answerWhere(a *AskAnswer) {
	params := map[string]string{}
	if q.store != nil {
		params["store"] = q.store.Code
	}
	r, ok := q.run(a, "stock-by-location", params)
	if !ok {
		return
	}
	rows, ok := q.items(a, r.rows, "", "sku")
	if !ok {
		return
	}
	g := askGroup(rows, []string{"location_code"}, nil, []string{"sellable", "main", "in_transit", "damaged"})
	kept := g[:0:0]
	for _, row := range g {
		if askNum(row["sellable"]) != 0 || askNum(row["main"]) != 0 || askNum(row["in_transit"]) != 0 || askNum(row["damaged"]) != 0 {
			row["store_name"] = q.storeName(askStr(row["location_code"]))
			kept = append(kept, row)
		}
	}
	if len(kept) == 0 {
		a.Answer = "None of it is in stock" + q.where() + "."
		return
	}
	top := kept[0]
	what := "Your stock"
	if len(askItemWords(q.item)) > 0 {
		what = strconv.Quote(q.item)
	}
	a.Answer = fmt.Sprintf("%s is in %s. Most is at %s: %s sellable.", what, askPlural(len(kept), "store"),
		askStr(top["store_name"]), askQty(askNum(top["sellable"])))
	for _, row := range askHead(kept, 4) {
		a.Facts = append(a.Facts, AskFact{askStr(row["store_name"]), askQty(askNum(row["sellable"])) + " sellable"})
	}
	a.Columns = askColumns(r.def, map[string]string{"location_code": "Code", "store_name": "Store"},
		"store_name", "location_code", "sellable", "main", "in_transit", "damaged")
	a.Rows = askHead(kept, q.limit)
}

func (q *askQuery) answerWorth(a *AskAnswer) {
	r, ok := q.run(a, "inventory-valuation", q.storeParams())
	if !ok {
		return
	}
	if q.hidden(r.def, "total_value") {
		q.hiddenAnswer(a, "Stock value")
		return
	}
	rows, ok := q.items(a, r.rows, "", "sku")
	if !ok {
		return
	}
	value, qty := askSum(rows, "total_value"), askSum(rows, "qty_on_hand")
	if len(rows) == 0 || qty == 0 {
		a.Answer = "No stock to value."
		return
	}
	uncosted := 0
	for _, row := range rows {
		if askNum(row["qty_on_hand"]) != 0 && !askTruthy(row["costed"]) {
			uncosted++
		}
	}
	a.Answer = fmt.Sprintf("Your stock%s is worth %s at cost: %s units of %s.", q.where(), askMoney(value), askQty(qty), askPlural(askCount(rows, "sku"), "item"))
	a.Facts = append(a.Facts, AskFact{"Value at cost", askMoney(value)}, AskFact{"Units", askQty(qty)})
	if uncosted > 0 {
		a.Facts = append(a.Facts, AskFact{"Items with no cost", askQty(float64(uncosted))})
		a.Points = append(a.Points, fmt.Sprintf("%s have stock but no cost, so the value is low by their worth. Add their purchase price.", askPlural(uncosted, "item")))
	}
	askSortDesc(rows, "total_value")
	if len(rows) > 0 && value > 0 {
		top := askHead(rows, 10)
		a.Points = append(a.Points, fmt.Sprintf("Your top %d items hold %s of the value.", len(top), askPct(askSum(top, "total_value"), value)))
	}
	a.Columns = askColumns(r.def, nil, "sku", "qty_on_hand", "unit_cost", "total_value")
	a.Rows = askHead(rows, q.limit)
}

func askTruthy(v interface{}) bool {
	switch b := v.(type) {
	case bool:
		return b
	case nil:
		return false
	}
	s := strings.ToLower(askStr(v))
	return s == "true" || s == "yes" || s == "1"
}

func (q *askQuery) answerSlow(a *AskAnswer) {
	r, ok := q.run(a, "stock-ageing", q.storeParams())
	if !ok {
		return
	}
	rows, ok := q.items(a, r.rows, "", "sku")
	if !ok {
		return
	}
	var old []map[string]interface{}
	oldUnits, veryOld := 0.0, 0.0
	for _, row := range rows {
		o := askNum(row["band_91_180"]) + askNum(row["band_180_plus"])
		if o <= 0 {
			continue
		}
		row["old_units"] = round2(o)
		old = append(old, row)
		oldUnits += o
		veryOld += askNum(row["band_180_plus"])
	}
	if len(old) == 0 {
		a.Answer = "Nothing has been in stock for more than 90 days."
		return
	}
	a.Answer = fmt.Sprintf("%s units in %s%s are over 90 days old; %s are over 180 days.", askQty(oldUnits),
		askPlural(len(old), "item"), q.where(), askQty(veryOld))
	a.Facts = append(a.Facts, AskFact{"Over 90 days", askQty(oldUnits)}, AskFact{"Over 180 days", askQty(veryOld)},
		AskFact{"Items", askQty(float64(len(old)))})
	a.Points = append(a.Points, "Mark down or move the oldest first, to a store that sells them.",
		"Stop reordering these until they sell.")
	askSortDesc(old, "old_units")
	a.Columns = askColumns(r.def, map[string]string{"old_units": "Over 90 days"}, "sku", "on_hand", "old_units", "band_180_plus", "oldest_received_on")
	a.Rows = askHead(old, q.limit)
}

func (q *askQuery) answerReorder(a *AskAnswer) {
	store := q.store
	if store == nil && len(q.stores) == 1 {
		store = &q.stores[0]
		a.Understood = append(a.Understood, AskChip{"Store", askStoreText(store)})
	}
	if store == nil {
		a.Answer = "Reorder is worked out per store. Which store?"
		for _, s := range askHead2(q.stores, 8) {
			a.Choices = append(a.Choices, "What should I reorder at "+firstNonEmpty(s.Name, s.Code)+"?")
		}
		if len(q.stores) == 0 {
			a.Answer = "Reorder is worked out per store, and you have no store to pick."
		}
		return
	}
	r, ok := q.run(a, "reorder-suggestions", map[string]string{"location_code": store.Code, "default_lead_time_days": "7", "default_safety_stock": "0"})
	if !ok {
		return
	}
	rows, ok := q.items(a, r.rows, "", "sku")
	if !ok {
		return
	}
	var buy []map[string]interface{}
	for _, row := range rows {
		if askNum(row["suggested_qty"]) > 0 {
			buy = append(buy, row)
		}
	}
	if len(buy) == 0 {
		a.Answer = "Nothing at " + askStoreText(store) + " is at its reorder point."
		return
	}
	units := askSum(buy, "suggested_qty")
	a.Answer = fmt.Sprintf("%s at %s are at or below their reorder point. Buy %s units in all.",
		askPlural(len(buy), "item"), askStoreText(store), askQty(units))
	a.Facts = append(a.Facts, AskFact{"Items to buy", askQty(float64(len(buy)))}, AskFact{"Units", askQty(units)},
		AskFact{"Already on order", askQty(askSum(buy, "on_order"))})
	askSortDesc(buy, "suggested_qty")
	a.Columns = askColumns(r.def, nil, "sku", "available", "reorder_point", "on_order", "suggested_qty")
	a.Rows = askHead(buy, q.limit)
}

func askHead2(s []StoreOption, n int) []StoreOption {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// salesLines is the item lines of the period, narrowed to the question's item.
func (q *askQuery) salesLines(a *AskAnswer, reportID string, p *askPeriod) (*askRun, []map[string]interface{}, bool) {
	r, ok := q.run(a, reportID, q.salesParams(p))
	if !ok {
		return nil, nil, false
	}
	rows, ok := q.items(a, r.rows, "category_name", "sku", "item_code")
	return r, rows, ok
}

func (q *askQuery) answerTop(a *AskAnswer) {
	p := q.periodOr(q.last30)
	q.periodChip(a, p)
	r, rows, ok := q.salesLines(a, "cat-sales-itemwise-detail", p)
	if !ok {
		return
	}
	if q.hidden(r.def, "item_net_amount") {
		q.hiddenAnswer(a, "Sales value")
		return
	}
	// 470.2: one row per SKU, or per design, category or salesperson.
	by := askTopBy[q.by]
	if q.by != "" {
		a.Understood = append(a.Understood, AskChip{"By", by.one})
		for _, row := range rows {
			if askStr(row[by.key]) == "" {
				row[by.key] = "(none)"
			}
		}
	}
	var texts []string
	if by.name != "" {
		texts = []string{by.name}
	}
	if q.perStore {
		q.answerTopPerStore(a, r, rows, by.key, texts, by.many)
		return
	}
	g := askGroup(rows, []string{by.key}, texts, []string{"item_net_amount", "sold_qty"})
	measure, of := "item_net_amount", "sales"
	if q.byUnits {
		measure, of = "sold_qty", "units"
		askSortDesc(g, measure)
		a.Understood = append(a.Understood, AskChip{"Ranked by", "units"})
	}
	total := askSum(g, "item_net_amount")
	if len(g) == 0 || total == 0 && askSum(g, "sold_qty") == 0 {
		a.Answer = "No sales " + p.label + q.where() + "."
		return
	}
	top := g[0]
	head := askHead(g, q.limit)
	name := askStr(top[by.key])
	if by.name != "" {
		name = firstNonEmpty(askStr(top[by.name]), name)
	}
	// 462.1: one item sold is said as one, and a top 3 of two items says so;
	// "the top 1 made 100%" said nothing.
	switch {
	case len(g) == 1:
		a.Answer = fmt.Sprintf("Only one %s sold %s%s: %s, %s units for %s.", by.one, p.label, q.where(), name,
			askQty(askNum(top["sold_qty"])), askMoney(askNum(top["item_net_amount"])))
	case len(g) < q.limit:
		a.Answer = fmt.Sprintf("Your %s %s is %s: %s from %s units. Only %d %s sold.", by.best, p.label, name,
			askMoney(askNum(top["item_net_amount"])), askQty(askNum(top["sold_qty"])), len(g), by.many)
	default:
		a.Answer = fmt.Sprintf("Your %s %s is %s: %s from %s units. The top %d made %s of %s.", by.best, p.label, name,
			askMoney(askNum(top["item_net_amount"])), askQty(askNum(top["sold_qty"])), len(head),
			askPct(askSum(head, measure), askSum(g, measure)), of)
	}
	a.Facts = append(a.Facts, AskFact{"Sales", askMoney(total)}, AskFact{"Units", askQty(askSum(g, "sold_qty"))},
		AskFact{by.label, askQty(float64(len(g)))})
	if by.name != "" {
		a.Columns = askColumns(r.def, nil, by.key, by.name, "sold_qty", "item_net_amount")
	} else {
		a.Columns = askColumns(r.def, nil, by.key, "sold_qty", "item_net_amount")
	}
	a.Rows = head
	// The owner's "Underlying Product": the same list by design, one click away.
	if q.by == "" {
		a.Choices = append([]string{strings.Join(q.words, " ") + " by design"}, askFollowUps["top"]...)
	}
}

// answerTopPerStore is a top list ranked inside each store (474.2), stores
// by name, ties broken by the row's code so the same data always reads the
// same.
func (q *askQuery) answerTopPerStore(a *AskAnswer, r *askRun, rows []map[string]interface{}, key string, texts []string, many string) {
	p := q.periodOr(q.last30)
	measure := "item_net_amount"
	if q.byUnits {
		measure = "sold_qty"
	}
	a.Understood = append(a.Understood, AskChip{"Ranked", "in each store"})
	g := askGroup(rows, []string{"store_code", key}, append([]string{"store_name"}, texts...), []string{"item_net_amount", "sold_qty"})
	sort.SliceStable(g, func(i, j int) bool {
		si, sj := strings.ToLower(askStr(g[i]["store_name"])+askStr(g[i]["store_code"])), strings.ToLower(askStr(g[j]["store_name"])+askStr(g[j]["store_code"]))
		if si != sj {
			return si < sj
		}
		if mi, mj := askNum(g[i][measure]), askNum(g[j][measure]); mi != mj {
			return mi > mj
		}
		return askStr(g[i][key]) < askStr(g[j][key])
	})
	var out []map[string]interface{}
	rank := map[string]int{}
	for _, row := range g {
		s := askStr(row["store_code"])
		if rank[s] < q.limit && len(out) < askMaxStoreRows {
			rank[s]++
			row["rank"] = float64(rank[s])
			out = append(out, row)
		}
	}
	if len(out) == 0 {
		a.Answer = "No sales " + p.label + q.where() + "."
		return
	}
	top := out[0]
	name := askStr(top[key])
	if len(texts) > 0 {
		name = firstNonEmpty(askStr(top[texts[0]]), name)
	}
	a.Answer = fmt.Sprintf("Top %d %s in each of %s %s%s. At %s the first is %s: %s from %s units.", q.limit, many,
		askPlural(len(rank), "store"), p.label, q.where(), askStr(top["store_name"]), name,
		askMoney(askNum(top["item_net_amount"])), askQty(askNum(top["sold_qty"])))
	a.Facts = append(a.Facts, AskFact{"Stores", askQty(float64(len(rank)))}, AskFact{"Sales", askMoney(askSum(g, "item_net_amount"))},
		AskFact{"Units", askQty(askSum(g, "sold_qty"))})
	cols := []string{"store_name", "rank", key}
	cols = append(cols, texts...)
	a.Columns = askColumns(r.def, map[string]string{"store_name": "Store", "rank": "#"}, append(cols, "sold_qty", "item_net_amount")...)
	a.Rows = out
}

// askTopBy is how a top list says its rows (470.2): the column it groups by,
// the name column beside it, and its words.
var askTopBy = map[string]struct{ key, name, one, many, best, label string }{
	"":            {"sku", "item_name", "item", "items", "best seller", "Items"},
	"design":      {"design_no", "", "design", "designs", "best selling design", "Designs"},
	"category":    {"category_name", "", "category", "categories", "best selling category", "Categories"},
	"salesperson": {"salesperson_name", "", "salesperson", "salespeople", "top salesperson", "Salespeople"},
}

// answerTender is sales by tender type, cash, card or UPI (470.3).
func (q *askQuery) answerTender(a *AskAnswer) {
	p := q.periodOr(q.thisMonth)
	q.periodChip(a, p)
	r, ok := q.run(a, "cat-sales-tender-summary", q.salesParams(p))
	if !ok {
		return
	}
	if q.hidden(r.def, "tender_amount") {
		q.hiddenAnswer(a, "Tender amounts")
		return
	}
	for _, row := range r.rows {
		if askStr(row["tender_type"]) == "" {
			row["tender_type"] = "Other"
		}
	}
	g := askGroup(r.rows, []string{"tender_type"}, nil, []string{"tender_amount", "bill_count"})
	total := askSum(g, "tender_amount")
	if len(g) == 0 || total == 0 {
		a.Answer = "No sales " + p.label + q.where() + "."
		return
	}
	var parts []string
	for _, row := range askHead(g, 4) {
		amt := askNum(row["tender_amount"])
		parts = append(parts, fmt.Sprintf("%s %s (%s)", askStr(row["tender_type"]), askMoney(amt), askPct(amt, total)))
		a.Facts = append(a.Facts, AskFact{askStr(row["tender_type"]), askMoney(amt)})
	}
	a.Answer = fmt.Sprintf("Sales by tender %s%s: %s.", p.label, q.where(), strings.Join(parts, ", "))
	a.Facts = append([]AskFact{{"Total", askMoney(total)}}, a.Facts...)
	if len(q.named) > 1 {
		a.Columns = askColumns(r.def, nil, "store_name", "tender_type", "bill_count", "tender_amount")
		a.Rows = askHead(askGroup(r.rows, []string{"store_code", "tender_type"}, []string{"store_name"}, []string{"tender_amount", "bill_count"}), askMaxRows)
		return
	}
	a.Columns = askColumns(r.def, nil, "tender_type", "bill_count", "tender_amount")
	a.Rows = askHead(g, q.limit)
}

// askLocColumns are the Stock by Location report's columns for the built-in
// locations; the client's own locations share "own_locations".
var askLocColumns = map[string]string{"MAIN": "main", "INWARD": "inward", "INTRANSIT": "in_transit", "QCHOLD": "qc_hold",
	"DAMAGE": "damaged", "ONHOLD": "on_hold", "PURCHRET": "purchase_return"}

// answerStockAt is the stock in one stock location, store by store (470.4).
func (q *askQuery) answerStockAt(a *AskAnswer) {
	loc := q.location
	col := askLocColumns[loc.Code]
	if col == "" {
		col = "own_locations"
		a.Points = append(a.Points, "Your own locations are counted together here; Stock on Hand shows each one.")
	}
	params := map[string]string{}
	if q.store != nil {
		params["store"] = q.store.Code
	}
	r, ok := q.run(a, "stock-by-location", params)
	if !ok {
		return
	}
	rows, ok := q.items(a, r.rows, "", "sku")
	if !ok {
		return
	}
	g := askGroup(rows, []string{"location_code"}, nil, []string{col})
	kept := g[:0:0]
	for _, row := range g {
		if askNum(row[col]) != 0 {
			row["store_name"] = q.storeName(askStr(row["location_code"]))
			kept = append(kept, row)
		}
	}
	if n := q.storesWithout(loc); n > 0 {
		a.Points = append(a.Points, fmt.Sprintf("%s do not use %s.", askPlural(n, "store"), loc.Name))
	}
	if len(kept) == 0 {
		a.Answer = fmt.Sprintf("Nothing in %s%s.", loc.Name, q.where())
		return
	}
	skus := map[string]bool{}
	for _, row := range rows {
		if askNum(row[col]) != 0 {
			skus[strings.ToLower(askStr(row["sku"]))] = true
		}
	}
	total := askSum(kept, col)
	a.Answer = fmt.Sprintf("%s units in %s%s, at %s. Most is at %s: %s.", askQty(total), loc.Name, q.where(),
		askPlural(len(kept), "store"), askStr(kept[0]["store_name"]), askQty(askNum(kept[0][col])))
	a.Facts = append(a.Facts, AskFact{loc.Name, askQty(total)}, AskFact{"Stores", askQty(float64(len(kept)))},
		AskFact{"Items", askQty(float64(len(skus)))})
	a.Columns = askColumns(r.def, map[string]string{"store_name": "Store", "location_code": "Code", col: loc.Name},
		"store_name", "location_code", col)
	n := q.limit
	if n == askDefaultRows {
		n = askMaxRows
	}
	a.Rows = askHead(kept, n)
}

// storesWithout is how many of the stores asked about do not use loc, so a
// total across stores is not read as complete when it is not (474.5). Main
// is in every store.
func (q *askQuery) storesWithout(loc *askLoc) int {
	schema, err := db.GetTenantSchema(q.tenantID)
	if err != nil {
		return 0
	}
	all, err := listStockLocations(db.DB, schema)
	if err != nil {
		return 0
	}
	var l *StockLocation
	for i := range all {
		if all[i].Code == loc.Code {
			l = &all[i]
		}
	}
	if l == nil || l.Bucket == "available" {
		return 0
	}
	own, err := StoreLocationMatrix(q.tenantID)
	if err != nil {
		return 0
	}
	list := q.named
	if len(list) == 0 {
		list = q.stores
	}
	n := 0
	for _, s := range list {
		codes, saved := own[s.Code]
		uses := l.Active && (!saved && l.DefaultForNew)
		for _, c := range codes {
			uses = uses || l.Active && c == l.Code
		}
		if uses && l.AppliesTo != "Both" && l.AppliesTo != "" && storeKind(schema, s.Code) != l.AppliesTo {
			uses = false
		}
		if !uses {
			n++
		}
	}
	return n
}

// askLocations are the client's active stock locations, for reading their
// names in a question (470.4).
func askLocations(tenantID string) []askLoc {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil
	}
	all, err := listStockLocations(db.DB, schema)
	if err != nil {
		return nil
	}
	out := make([]askLoc, 0, len(all))
	for _, l := range all {
		if l.Active {
			out = append(out, askLoc{Code: l.Code, Name: l.Name})
		}
	}
	return out
}

func (q *askQuery) answerTopCustomers(a *AskAnswer) {
	r, ok := q.run(a, "customer-lifetime-value", nil)
	if !ok {
		return
	}
	if q.hidden(r.def, "lifetime_value") {
		q.hiddenAnswer(a, "Customer spend")
		return
	}
	q.noStoreSplit(a)
	rows := r.rows
	total := askSum(rows, "lifetime_value")
	if len(rows) == 0 || total == 0 {
		a.Answer = "No customer purchases yet."
		return
	}
	askSortDesc(rows, "lifetime_value")
	head := askHead(rows, q.limit)
	top := head[0]
	churned := 0
	for _, row := range head {
		if askTruthy(row["churn_flag"]) {
			churned++
		}
	}
	a.Answer = fmt.Sprintf("Your top customer is %s: %s over %s. The top %d hold %s of customer spend.",
		askStr(top["customer_id"]), askMoney(askNum(top["lifetime_value"])), askPlural(int(askNum(top["order_count"])), "order"),
		len(head), askPct(askSum(head, "lifetime_value"), total))
	if churned > 0 {
		a.Points = append(a.Points, fmt.Sprintf("%d of them have stopped buying. Call them first.", churned))
	}
	a.Columns = askColumns(r.def, nil, "customer_id", "lifetime_value", "order_count", "last_order_at", "churn_flag")
	a.Rows = head
}

// netSales is the period's net sales, bills and units from the net sales summary.
func (q *askQuery) netSales(p *askPeriod) (*askRun, float64, float64, float64, error) {
	r, err := q.runQuiet("cat-net-sales-summary", q.salesParams(p))
	if err != nil {
		return nil, 0, 0, 0, err
	}
	return r, askSum(r.rows, "net_sales_amount"), askSum(r.rows, "bill_count"), askSum(r.rows, "net_sales_qty"), nil
}

func (q *askQuery) answerSales(a *AskAnswer) {
	p := q.periodOr(q.thisMonth)
	// Words that match no item give the whole sales answer (470.6).
	if len(askItemWords(q.item)) > 0 && q.answerItemSales(a, p) {
		return
	}
	q.periodChip(a, p)
	r, net, bills, units, err := q.netSales(p)
	if err != nil {
		a.Answer = askErrorText(err)
		return
	}
	params := q.salesParams(p)
	a.Source = &AskLink{ReportID: "cat-net-sales-summary", Label: r.def.Label, Params: params}
	if q.hidden(r.def, "net_sales_amount") {
		q.hiddenAnswer(a, "Sales value")
		return
	}
	if len(r.rows) == 0 || (net == 0 && bills == 0) {
		a.Answer = "No sales " + p.label + q.where() + "."
		return
	}
	a.Answer = fmt.Sprintf("Net sales %s (%s)%s: %s from %s.", p.label, p.rangeText(), q.where(), askMoney(net), askPlural(int(bills), "bill"))
	if prev, how := p.before(); prev != nil {
		if _, before, _, _, err := q.netSales(prev); err == nil {
			a.Answer += fmt.Sprintf(" That is %s on %s.", askChange(net, before), how)
			a.Facts = append(a.Facts, AskFact{"Before (" + prev.rangeText() + ")", askMoney(before)})
		}
	}
	a.Facts = append([]AskFact{{"Net sales", askMoney(net)}, {"Bills", askQty(bills)}, {"Units", askQty(units)}}, a.Facts...)
	if bills > 0 {
		a.Facts = append(a.Facts, AskFact{"Average bill", askMoney(net / bills)})
	}
	if ret := askSum(r.rows, "sales_return_amount"); ret != 0 {
		a.Facts = append(a.Facts, AskFact{"Returns", askMoney(ret)})
	}
	g := askGroup(r.rows, []string{"store_code"}, []string{"store_name"}, []string{"net_sales_amount", "bill_count", "net_sales_qty"})
	a.Columns = askColumns(r.def, nil, "store_name", "store_code", "bill_count", "net_sales_qty", "net_sales_amount")
	a.Rows = askHead(g, q.limit)
}

// answerItemSales is sales of one item or category, from the item lines.
// answerItemSales is the sales of the items a question names. It is false,
// having said nothing, when the words match no item.
func (q *askQuery) answerItemSales(a *AskAnswer, p *askPeriod) bool {
	r, rows, ok := q.salesLines(a, "cat-sales-itemwise-detail", p)
	if ok && q.missed != "" {
		a.Source, a.Facts = nil, nil
		return false
	}
	q.periodChip(a, p)
	if !ok {
		return true
	}
	if q.hidden(r.def, "item_net_amount") {
		q.hiddenAnswer(a, "Sales value")
		return true
	}
	net, units := askSum(rows, "item_net_amount"), askSum(rows, "sold_qty")
	if len(rows) == 0 {
		a.Answer = fmt.Sprintf("No sales of %q %s%s.", q.item, p.label, q.where())
		return true
	}
	a.Answer = fmt.Sprintf("Sales of %q %s%s: %s from %s units.", q.item, p.label, q.where(), askMoney(net), askQty(units))
	a.Facts = append(a.Facts, AskFact{"Sales", askMoney(net)}, AskFact{"Units", askQty(units)})
	g := askGroup(rows, []string{"store_code"}, []string{"store_name"}, []string{"item_net_amount", "sold_qty"})
	a.Columns = askColumns(r.def, nil, "store_name", "store_code", "sold_qty", "item_net_amount")
	a.Rows = askHead(g, q.limit)
	return true
}

func (q *askQuery) answerMargin(a *AskAnswer) {
	p := q.periodOr(q.thisMonth)
	q.periodChip(a, p)
	r, rows, ok := q.salesLines(a, "cat-sales-margin-analysis", p)
	if !ok {
		return
	}
	if q.hidden(r.def, "margin_amount") {
		q.hiddenAnswer(a, "Margin")
		return
	}
	net, margin := askSum(rows, "item_net_amount"), askSum(rows, "margin_amount")
	if len(rows) == 0 || net == 0 {
		a.Answer = "No sales " + p.label + q.where() + "."
		return
	}
	a.Answer = fmt.Sprintf("Margin %s%s: %s on sales of %s, %s.", p.label, q.where(), askMoney(margin), askMoney(net), askPct(margin, net))
	a.Facts = append(a.Facts, AskFact{"Margin", askMoney(margin)}, AskFact{"Sales", askMoney(net)}, AskFact{"Margin %", askPct(margin, net)})
	g := askGroup(rows, []string{"sku"}, []string{"item_name"}, []string{"margin_amount", "item_net_amount", "sold_qty"})
	for _, row := range g {
		row["margin_pct"] = askPct(askNum(row["margin_amount"]), askNum(row["item_net_amount"]))
	}
	if low := askLowestMargin(g, net); low != nil {
		a.Points = append(a.Points, fmt.Sprintf("Lowest margin among your sellers: %s at %s. Check its price or cost.",
			firstNonEmpty(askStr(low["item_name"]), askStr(low["sku"])), askStr(low["margin_pct"])))
	}
	a.Columns = askColumns(r.def, map[string]string{"margin_pct": "Margin %"}, "sku", "item_name", "item_net_amount", "margin_amount", "margin_pct")
	a.Rows = askHead(g, q.limit)
}

// askLowestMargin is the item with the lowest margin among those that made at
// least 1% of sales, or nil.
func askLowestMargin(g []map[string]interface{}, net float64) map[string]interface{} {
	var low map[string]interface{}
	lowPct := math.Inf(1)
	for _, row := range g {
		sales := askNum(row["item_net_amount"])
		if sales <= 0 || sales < net*0.01 {
			continue
		}
		if pct := askNum(row["margin_amount"]) / sales; pct < lowPct {
			low, lowPct = row, pct
		}
	}
	return low
}

func (q *askQuery) answerProfit(a *AskAnswer) {
	p := q.periodOr(q.thisMonth)
	q.periodChip(a, p)
	r, ok := q.run(a, "profit-and-loss", map[string]string{"start": p.fromText(), "end": p.toText()})
	if !ok {
		return
	}
	if q.hidden(r.def, "amount") {
		q.hiddenAnswer(a, "Profit")
		return
	}
	q.noStoreSplit(a)
	// The report's account rows, then one "Net Profit" summary row
	// (finance_reports.go): income is the Revenue rows, the rest are expenses.
	var revenue, expense float64
	var lines []map[string]interface{}
	for _, row := range r.rows {
		switch askStr(row["account_type"]) {
		case "Summary":
			continue
		case "Revenue":
			revenue += askNum(row["amount"])
		default:
			expense += askNum(row["amount"])
		}
		lines = append(lines, row)
	}
	revenue, expense = round2(revenue), round2(expense)
	net := round2(revenue - expense)
	if revenue == 0 && expense == 0 {
		a.Answer = "Nothing was posted to income or expense " + p.label + "."
		return
	}
	word := "Net profit"
	if net < 0 {
		word = "Net loss"
	}
	a.Answer = fmt.Sprintf("%s %s (%s): %s on income of %s.", word, p.label, p.rangeText(), askMoney(math.Abs(net)), askMoney(revenue))
	a.Facts = append(a.Facts, AskFact{"Income", askMoney(revenue)}, AskFact{"Expenses", askMoney(expense)}, AskFact{word, askMoney(math.Abs(net))})
	if revenue != 0 {
		a.Facts = append(a.Facts, AskFact{"Net margin", askPct(net, revenue)})
	}
	sort.SliceStable(lines, func(i, j int) bool {
		return math.Abs(askNum(lines[i]["amount"])) > math.Abs(askNum(lines[j]["amount"]))
	})
	a.Columns = askColumns(r.def, nil, "account_name", "account_type", "amount")
	a.Rows = askHead(lines, q.limit)
}

// answerAgeing reads the three bucket reports: who owes us, what we owe, open orders.
func (q *askQuery) answerAgeing(a *AskAnswer) {
	reportID, what := "receivables-ageing", "Customers owe you %s on %s."
	unit := "invoice"
	switch q.topic {
	case "payable":
		reportID, what, unit = "payables-ageing", "You owe suppliers %s on %s.", "receipt"
	case "orders":
		reportID, what, unit = "order-aging", "%s in open orders: %s.", "order"
	}
	r, ok := q.run(a, reportID, nil)
	if !ok {
		return
	}
	if q.hidden(r.def, "amount") {
		q.hiddenAnswer(a, "This amount")
		return
	}
	q.noStoreSplit(a)
	amount, count := askSum(r.rows, "amount"), askSum(r.rows, "count")
	if len(r.rows) == 0 || (amount == 0 && count == 0) {
		switch q.topic {
		case "payable":
			a.Answer = "You owe suppliers nothing for goods received."
		case "orders":
			a.Answer = "No open orders."
		default:
			a.Answer = "No customer owes you anything."
		}
		return
	}
	a.Answer = fmt.Sprintf(what, askMoney(amount), askPlural(int(count), unit))
	if oldest := r.rows[len(r.rows)-1]; askNum(oldest["amount"]) != 0 && len(r.rows) > 1 {
		a.Answer += fmt.Sprintf(" %s of it is %s old.", askMoney(askNum(oldest["amount"])), askStr(oldest["bucket"]))
		if q.topic == "receivable" {
			a.Points = append(a.Points, "Chase the oldest first, before giving these customers more credit.")
		}
	}
	for _, row := range r.rows {
		a.Facts = append(a.Facts, AskFact{askStr(row["bucket"]), askMoney(askNum(row["amount"]))})
	}
	a.Columns = askColumns(r.def, nil, "bucket", "count", "amount")
	a.Rows = r.rows
}

func (q *askQuery) answerReturns(a *AskAnswer) {
	p := q.periodOr(q.thisMonth)
	q.periodChip(a, p)
	r, ok := q.run(a, "cat-sales-return-register", q.salesParams(p))
	if !ok {
		return
	}
	if q.hidden(r.def, "net_amount") {
		q.hiddenAnswer(a, "Return value")
		return
	}
	amount, units := askSum(r.rows, "net_amount"), askSum(r.rows, "return_qty")
	if len(r.rows) == 0 {
		a.Answer = "No returns " + p.label + q.where() + "."
		return
	}
	a.Answer = fmt.Sprintf("Returns %s%s: %s on %s (%s units).", p.label, q.where(), askMoney(amount), askPlural(len(r.rows), "return"), askQty(units))
	a.Facts = append(a.Facts, AskFact{"Returned", askMoney(amount)}, AskFact{"Returns", askQty(float64(len(r.rows)))}, AskFact{"Units", askQty(units)})
	g := askGroup(r.rows, []string{"store_code"}, []string{"store_name"}, []string{"net_amount", "return_qty"})
	a.Columns = askColumns(r.def, nil, "store_name", "store_code", "return_qty", "net_amount")
	a.Rows = askHead(g, q.limit)
}

func (q *askQuery) answerGST(a *AskAnswer) {
	p := q.periodOr(func() *askPeriod {
		return askMonthPeriod(askMonthStart(q.today).AddDate(0, -1, 0), q.today, "last month")
	})
	q.periodChip(a, p)
	r, ok := q.run(a, "gst-return-summary", map[string]string{"start": p.fromText(), "end": p.toText()})
	if !ok {
		return
	}
	if len(r.rows) == 0 {
		a.Answer = "No GST figures " + p.label + "."
		return
	}
	row := r.rows[0]
	if q.hidden(r.def, "net_tax_payable") {
		q.hiddenAnswer(a, "GST")
		return
	}
	q.noStoreSplit(a)
	a.Answer = fmt.Sprintf("GST %s (%s): %s payable - tax of %s less input credit of %s.", p.label, p.rangeText(),
		askMoney(askNum(row["net_tax_payable"])), askMoney(askNum(row["total_tax_liability"])), askMoney(askNum(row["input_tax_credit"])))
	for _, k := range []string{"taxable_value", "output_cgst", "output_sgst", "output_igst", "total_tax_liability", "input_tax_credit", "net_tax_payable"} {
		label := k
		for _, c := range r.def.Columns {
			if c.Key == k {
				label = c.Label
			}
		}
		a.Facts = append(a.Facts, AskFact{label, askMoney(askNum(row[k]))})
	}
}

func (q *askQuery) answerCustomers(a *AskAnswer) {
	r, ok := q.run(a, "crm-pulse", nil)
	if !ok {
		return
	}
	if len(r.rows) == 0 {
		a.Answer = "No customer figures yet."
		return
	}
	a.Answer = "How your customers look today."
	for _, row := range askHead(r.rows, 8) {
		value := askStr(row["value"])
		if note := askStr(row["note"]); note != "" {
			value += " · " + note
		}
		a.Facts = append(a.Facts, AskFact{askStr(row["metric"]), value})
	}
}

// --- Industry (348.2) --------------------------------------------------------------

//go:embed report_ask_industry.json
var askIndustryJSON []byte

type askIndustry struct {
	Name     string   `json:"name"`
	Market   []string `json:"market"`
	Seasons  []string `json:"seasons"`
	Measures []string `json:"measures"`
	Strategy []string `json:"strategy"`
	Risks    []string `json:"risks"`
}

type askIndustryFile struct {
	AsOf       string                 `json:"as_of"`
	Basis      string                 `json:"basis"`
	Industries map[string]askIndustry `json:"industries"`
}

var askIndustryNotes = func() askIndustryFile {
	var f askIndustryFile
	if err := json.Unmarshal(askIndustryJSON, &f); err != nil {
		panic("report_ask_industry.json: " + err.Error())
	}
	return f
}()

// pickIndustry is the notes for the industry the question names, else the
// client's industry profile, else the general notes.
func (q *askQuery) pickIndustry() askIndustry {
	code := q.askParsed.industry
	if code == "" {
		if lock, err := GetIndustryLock(q.tenantID); err == nil && lock != nil {
			code = strings.ToUpper(lock.IndustryCode)
		}
	}
	if ind, ok := askIndustryNotes.Industries[code]; ok {
		return ind
	}
	return askIndustryNotes.Industries["GENERAL"]
}

func (q *askQuery) industryNotes(a *AskAnswer, ind askIndustry) {
	a.AsOf, a.Basis = askIndustryNotes.AsOf, askIndustryNotes.Basis
	a.Understood = append(a.Understood, AskChip{"Industry", ind.Name})
}

func (q *askQuery) answerIndustry(a *AskAnswer) {
	ind := q.pickIndustry()
	q.industryNotes(a, ind)
	sections := []AskNote{
		{"Market", ind.Market}, {"Seasons", ind.Seasons}, {"What good looks like", ind.Measures},
		{"What works", ind.Strategy}, {"Watch out for", ind.Risks},
	}
	// The section the question is about goes first.
	lead := ""
	switch {
	case q.scores["industry"] > 0 && askAnyWord(q.words, "season", "seasons", "seasonal", "festival", "festivals", "festive", "diwali", "wedding"):
		lead = "Seasons"
	case askAnyWord(q.words, "benchmark", "benchmarks"):
		lead = "What good looks like"
	case askAnyWord(q.words, "regulation", "regulations", "rules", "compliance", "risk", "risks"):
		lead = "Watch out for"
	}
	if lead != "" {
		sort.SliceStable(sections, func(i, j int) bool { return sections[i].Title == lead && sections[j].Title != lead })
	}
	for _, s := range sections {
		if len(s.Points) > 0 {
			a.Notes = append(a.Notes, s)
		}
	}
	a.Answer = fmt.Sprintf("%s: what to know, as of %s.", ind.Name, askAsOfText())
}

func askAnyWord(words []string, want ...string) bool {
	for _, w := range words {
		for _, x := range want {
			if w == x {
				return true
			}
		}
	}
	return false
}

// askAsOfText is "June 2026" for the notes' "2026-06".
func askAsOfText() string {
	if t, err := time.Parse("2006-01", askIndustryNotes.AsOf); err == nil {
		return t.Format("January 2006")
	}
	return askIndustryNotes.AsOf
}

// answerStrategy reads a few of the client's own reports for what stands
// out, then adds what works in their industry.
func (q *askQuery) answerStrategy(a *AskAnswer) {
	if q.period == nil {
		q.period = q.thisMonth()
	}
	for _, check := range []func() string{q.salesTrendPoint, q.slowStockPoint, q.receivablesPoint} {
		if q.ctx.Err() != nil {
			break
		}
		if p := check(); p != "" {
			a.Points = append(a.Points, p)
		}
	}
	if q.ctx.Err() == nil {
		a.Points = append(a.Points, q.marginPoints()...)
	}
	ind := q.pickIndustry()
	q.industryNotes(a, ind)
	for _, s := range []AskNote{{"What works in " + ind.Name, ind.Strategy}, {"Seasons", ind.Seasons}} {
		if len(s.Points) > 0 {
			a.Notes = append(a.Notes, s)
		}
	}
	if len(a.Points) == 0 {
		a.Answer = "Your reports show nothing to act on yet. Here is what works in " + ind.Name + "."
		return
	}
	a.Answer = fmt.Sprintf("%s stand out in your numbers%s. Then, what works in %s.", askPlural(len(a.Points), "thing"), q.where(), ind.Name)
}

func (q *askQuery) salesTrendPoint() string {
	p := q.thisMonth()
	_, net, _, _, err := q.netSales(p)
	if err != nil {
		return ""
	}
	prev, how := p.before()
	_, before, _, _, err := q.netSales(prev)
	if err != nil || (net == 0 && before == 0) {
		return ""
	}
	change := askChange(net, before)
	switch {
	case strings.HasPrefix(change, "down"):
		return fmt.Sprintf("Sales this month are %s on %s (%s against %s). Push your best sellers and check what stopped selling.", change, how, askMoney(net), askMoney(before))
	case strings.HasPrefix(change, "up"):
		return fmt.Sprintf("Sales this month are %s on %s (%s). Keep your best sellers in stock in every store.", change, how, askMoney(net))
	}
	return fmt.Sprintf("Sales this month are %s on %s (%s).", change, how, askMoney(net))
}

func (q *askQuery) slowStockPoint() string {
	r, err := q.runQuiet("stock-ageing", q.storeParams())
	if err != nil {
		return ""
	}
	units, items := 0.0, 0
	for _, row := range r.rows {
		if o := askNum(row["band_91_180"]) + askNum(row["band_180_plus"]); o > 0 {
			units += o
			items++
		}
	}
	if items == 0 {
		return ""
	}
	return fmt.Sprintf("%s units in %s are over 90 days old. Mark them down or move them before buying more.", askQty(units), askPlural(items, "item"))
}

func (q *askQuery) receivablesPoint() string {
	r, err := q.runQuiet("receivables-ageing", nil)
	if err != nil || len(r.rows) < 2 || q.hidden(r.def, "amount") {
		return ""
	}
	oldest := r.rows[len(r.rows)-1]
	if askNum(oldest["amount"]) <= 0 {
		return ""
	}
	return fmt.Sprintf("%s has been owed to you for %s. Chase it before giving more credit.", askMoney(askNum(oldest["amount"])), askStr(oldest["bucket"]))
}

// marginPoints are the best seller and the lowest margin of the last 30 days.
func (q *askQuery) marginPoints() []string {
	r, err := q.runQuiet("cat-sales-margin-analysis", q.salesParams(q.last30()))
	if err != nil || len(r.rows) == 0 || q.hidden(r.def, "item_net_amount") {
		return nil
	}
	g := askGroup(r.rows, []string{"sku"}, []string{"item_name"}, []string{"item_net_amount", "margin_amount"})
	net := askSum(g, "item_net_amount")
	if len(g) == 0 || net <= 0 {
		return nil
	}
	top := g[0]
	out := []string{fmt.Sprintf("%s is your best seller over the last 30 days (%s). Never let it run out.",
		firstNonEmpty(askStr(top["item_name"]), askStr(top["sku"])), askMoney(askNum(top["item_net_amount"])))}
	if !q.hidden(r.def, "margin_amount") {
		margin := askSum(g, "margin_amount")
		line := fmt.Sprintf("Margin over the last 30 days is %s.", askPct(margin, net))
		if low := askLowestMargin(g, net); low != nil {
			line += fmt.Sprintf(" Lowest among your sellers: %s at %s - check its price or cost.",
				firstNonEmpty(askStr(low["item_name"]), askStr(low["sku"])), askPct(askNum(low["margin_amount"]), askNum(low["item_net_amount"])))
		}
		out = append(out, line)
	}
	return out
}

// --- Anything else: the closest reports ----------------------------------------

func (q *askQuery) answerSearch(a *AskAnswer) {
	var terms []string
	for _, w := range q.words {
		if !askStopWords[w] && len(w) >= 3 {
			terms = append(terms, strings.TrimSuffix(w, "s"))
		}
	}
	type hit struct {
		def   ReportDefinition
		score int
	}
	var hits []hit
	modules := map[string]bool{}
	for _, def := range ListReportDefinitions() {
		if len(terms) == 0 || !ReportAllowedForRole(def, q.role) {
			continue
		}
		label, question := askNormalise(def.Label), askNormalise(def.Question+" "+def.Description)
		score := 0
		for _, t := range terms {
			if strings.Contains(label, t) {
				score += 3
			}
			if strings.Contains(question, t) {
				score++
			}
		}
		if score == 0 {
			continue
		}
		on, seen := modules[def.ModuleKey]
		if !seen {
			on, _ = IsModuleEnabled(q.tenantID, def.ModuleKey)
			modules[def.ModuleKey] = on
		}
		if on {
			hits = append(hits, hit{def, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	if len(hits) == 0 {
		a.Answer = "I could not tell what to look up. Try one of these."
		a.Choices = askExamples
		return
	}
	a.Answer = "No direct answer to that. These reports look closest."
	for _, h := range hits[:min(len(hits), 6)] {
		a.SeeAlso = append(a.SeeAlso, AskLink{ReportID: h.def.ID, Label: h.def.Label})
	}
	a.Choices = askExamples[:5]
}
