package engines

// Fill-in questions for Reports › Ask (470.1). As the user types, the page
// shows a question or two in words Ask always reads, like a query with blanks:
// "Top [10] [designs] [by units] [at HSR Layout] [last month]". Each blank is
// a pick list filled from what was typed, so a user who cannot phrase the
// question picks it instead. Rules only, no report runs (348.1): the page can
// ask on every pause in typing. TestAskHintsReadBack parses every pick back.

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// AskHint is one fill-in question: its parts in order, and the question they
// make as filled.
type AskHint struct {
	Question string        `json:"question"`
	Parts    []AskHintPart `json:"parts"`
	topic    string        // what the question reads as, when no blank picks it
}

// AskHintPart is fixed words, or a blank with its picks and the one chosen.
type AskHintPart struct {
	Text    string          `json:"text,omitempty"`
	Slot    string          `json:"slot,omitempty"`
	Value   string          `json:"value,omitempty"`
	Options []AskHintOption `json:"options,omitempty"`
}

// AskHintOption is one pick: what the list shows and the words it puts in.
type AskHintOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
	want  string // what Ask reads from it: a topic, store codes, a period
}

const (
	askMaxHints   = 3
	askHintStores = 30 // stores offered in a store blank
)

// askHintPeriods are the period picks, as words Ask reads.
var askHintPeriods = []string{"today", "yesterday", "this week", "last week", "this month", "last month", "last 30 days",
	"this quarter", "last quarter", "this financial year", "last financial year", "this calendar year"}

// askHintMoney are the money questions one blank switches between.
var askHintMoney = []struct{ label, topic string }{
	{"Sales", "sales"}, {"Tender-wise sales", "tender"}, {"Margin", "margin"}, {"Profit", "profit"},
	{"Returns", "returns"}, {"GST", "gst"},
}

// askHintStockMore are the other stock questions.
var askHintStockMore = []struct{ label, topic string }{
	{"Stock value", "worth"}, {"Slow stock", "slow"}, {"What to reorder", "reorder"},
}

// askHintMore are the questions with no store or period blank.
var askHintMore = []struct{ label, topic string }{
	{"Who owes us money", "receivable"}, {"What we owe suppliers", "payable"}, {"Open orders", "orders"},
	{"Top customers", "top_customers"}, {"How are our customers doing", "customers"},
	{"How should we grow", "strategy"}, {"What is happening in our industry", "industry"},
}

// askHintRows are what a top list counts.
var askHintRows = []struct{ label, by string }{
	{"items", ""}, {"designs", "design"}, {"categories", "category"}, {"salespeople", "salesperson"},
}

// AskSuggest is the fill-in questions for what has been typed so far.
func AskSuggest(ctx context.Context, tenantID, role, userID, question string) ([]AskHint, error) {
	today, err := time.Parse("2006-01-02", BusinessToday())
	if err != nil {
		return nil, err
	}
	question = strings.TrimSpace(question)
	if r := []rune(question); len(r) > askMaxInput {
		question = string(r[:askMaxInput])
	}
	stores, _ := askStores(tenantID, role, userID)
	locs := askLocations(tenantID)
	if len([]rune(question)) > askMaxQuestion {
		question = askPickSentence(question, today, stores, locs)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	text, _ := askApplyWords(question, askTenantWords(tenantID))
	return askHints(askParse(text, today, stores, locs...), today, stores, locs), nil
}

// askHints are up to three fill-in questions for a reading: the one for its
// topic first, its blanks filled from it.
func askHints(p askParsed, today time.Time, stores []StoreOption, locs []askLoc) []AskHint {
	var kinds []string
	switch p.topic {
	case "top":
		kinds = []string{"top", "money", "stock"}
	case "sales", "tender", "margin", "profit", "returns", "gst":
		kinds = []string{"money", "top", "stock"}
		if p.item != "" && p.topic == "sales" {
			kinds = []string{"item", "money", "top"}
		}
	case "stock", "where":
		kinds = []string{"stock", "stockmore", "top"}
	case "worth", "slow", "reorder":
		kinds = []string{"stockmore", "stock", "money"}
	case "receivable", "payable", "orders", "top_customers", "customers", "industry", "strategy":
		kinds = []string{"more", "money", "top"}
	default:
		kinds = []string{"money", "top", "stock"}
		if p.item != "" {
			kinds = []string{"item", "top", "stock"}
		}
	}
	h := askHinter{p: p, today: today, stores: stores, locs: locs}
	h.storeOpts, h.locOpts = h.storeOptions(), h.locOptions()
	var out []AskHint
	for _, k := range kinds {
		var hint AskHint
		switch k {
		case "top":
			hint = h.top()
		case "money":
			hint = h.money()
		case "item":
			hint = h.itemSales()
		case "stock":
			hint = h.stock()
		case "stockmore":
			hint = h.pick("topic", askHintStockMore, "worth", true)
		case "more":
			hint = h.pick("topic", askHintMore, "receivable", false)
		}
		hint.Question = askHintQuestion(hint.Parts)
		out = append(out, hint)
		if len(out) == askMaxHints {
			break
		}
	}
	return out
}

// askHintQuestion is the question a hint's parts make as chosen.
func askHintQuestion(parts []AskHintPart) string {
	var words []string
	for _, pt := range parts {
		w := pt.Text
		if pt.Slot != "" {
			w = pt.Value
		}
		if w = strings.TrimSpace(w); w != "" {
			words = append(words, w)
		}
	}
	return strings.Join(words, " ")
}

type askHinter struct {
	p         askParsed
	today     time.Time
	stores    []StoreOption
	locs      []askLoc
	storeOpts []AskHintOption // one per store, read back once per call
	locOpts   []AskHintOption
}

func askText(t string) AskHintPart { return AskHintPart{Text: t} }

// blank is a pick list with the option whose want is chosen picked, else the
// first.
func askBlank(slot string, opts []AskHintOption, chosen string) AskHintPart {
	part := AskHintPart{Slot: slot, Options: opts}
	if len(opts) > 0 {
		part.Value = opts[0].Value
	}
	for _, o := range opts {
		if o.want == chosen {
			part.Value = o.Value
			break
		}
	}
	return part
}

// top: Top [10] [item words] [designs] [by units] [store] [period].
func (h askHinter) top() AskHint {
	var ns []AskHintOption
	limit, seen := h.p.limit, false
	if limit <= 0 {
		limit = askDefaultRows
	}
	for _, n := range []int{3, 5, 10, 20, 25} {
		seen = seen || n == limit
		ns = append(ns, AskHintOption{Label: strconv.Itoa(n), Value: strconv.Itoa(n), want: strconv.Itoa(n)})
	}
	if !seen {
		ns = append(ns, AskHintOption{Label: strconv.Itoa(limit), Value: strconv.Itoa(limit), want: strconv.Itoa(limit)})
	}
	var rows []AskHintOption
	for _, r := range askHintRows {
		rows = append(rows, AskHintOption{Label: r.label, Value: r.label, want: r.by})
	}
	units := ""
	if h.p.byUnits {
		units = "units"
	}
	parts := []AskHintPart{askText("Top"), askBlank("n", ns, strconv.Itoa(limit))}
	if item := h.item(""); item != nil {
		parts = append(parts, *item)
	}
	split := ""
	if h.p.perStore {
		split = "per"
	}
	parts = append(parts, askBlank("rows", rows, h.p.by),
		askBlank("rank", []AskHintOption{{Label: "by sales", Value: "by sales"}, {Label: "by units", Value: "by units", want: "units"}}, units),
		askBlank("split", []AskHintOption{{Label: "all together", Value: ""}, {Label: "per store", Value: "per store", want: "per"}}, split),
		h.store(), h.period("last 30 days"))
	return AskHint{Parts: parts, topic: "top"}
}

// money: [Sales / Tender-wise sales / Margin / ...] [store] [period].
func (h askHinter) money() AskHint {
	var opts []AskHintOption
	for _, m := range askHintMoney {
		opts = append(opts, AskHintOption{Label: m.label, Value: m.label, want: m.topic})
	}
	return AskHint{Parts: []AskHintPart{askBlank("topic", opts, h.p.topic), h.store(), h.period("this month")}}
}

// itemSales: Sales [of kurta] [store] [period].
func (h askHinter) itemSales() AskHint {
	parts := []AskHintPart{askText("Sales")}
	if item := h.item("of "); item != nil {
		parts = append(parts, *item)
	}
	parts = append(parts, h.store(), h.period("this month"))
	return AskHint{Parts: parts, topic: "sales"}
}

// stock: Stock [of kurta] [in Main location] [store].
func (h askHinter) stock() AskHint {
	parts := []AskHintPart{askText("Stock")}
	if item := h.item("of "); item != nil {
		parts = append(parts, *item)
	}
	opts := append([]AskHintOption{{Label: "in every location", Value: ""}}, h.locOpts...)
	chosen := ""
	if h.p.location != nil {
		chosen = h.p.location.Code
	}
	parts = append(parts, askBlank("location", opts, chosen), h.store())
	return AskHint{Parts: parts, topic: "stock"}
}

// locOptions are the locations as words that read back as each one.
func (h askHinter) locOptions() []AskHintOption {
	var opts []AskHintOption
	for _, l := range h.locs {
		v := "in " + l.Name
		if !strings.HasSuffix(strings.ToLower(l.Name), "location") {
			v += " location"
		}
		if h.readsAs("stock "+v, "", l.Code) {
			opts = append(opts, AskHintOption{Label: v, Value: v, want: l.Code})
		}
	}
	return opts
}

// pick is a question chosen from a list, with a store blank when it takes one.
func (h askHinter) pick(slot string, list []struct{ label, topic string }, def string, withStore bool) AskHint {
	var opts []AskHintOption
	chosen := def
	for _, m := range list {
		opts = append(opts, AskHintOption{Label: m.label, Value: m.label, want: m.topic})
		if m.topic == h.p.topic {
			chosen = m.topic
		}
	}
	parts := []AskHintPart{askBlank(slot, opts, chosen)}
	if withStore {
		parts = append(parts, h.store())
	}
	return AskHint{Parts: parts}
}

// item is the item words typed, or none: words that match no item can be
// dropped with one pick.
func (h askHinter) item(lead string) *AskHintPart {
	if h.p.item == "" {
		return nil
	}
	part := askBlank("item", []AskHintOption{{Label: h.p.item, Value: lead + h.p.item, want: h.p.item}, {Label: "any item", Value: ""}}, h.p.item)
	return &part
}

// store: every store, the stores named together, or one store.
func (h askHinter) store() AskHintPart {
	opts := []AskHintOption{{Label: "across all stores", Value: "across all stores"}}
	chosen := askStoreCodes(h.p.named)
	if len(h.p.named) > 1 {
		opts = append(opts, askHintStoreList(h.p.named))
	}
	// 474.3: the other scope of an "or", and the two together.
	if h.p.hasOr && len(h.p.orNamed) > 1 {
		opts = append(opts, askHintStoreList(h.p.orNamed))
	}
	if both := append(append([]StoreOption(nil), h.p.named...), h.p.orNamed...); h.p.hasOr && len(h.p.named) > 0 && len(h.p.orNamed) > 0 {
		opts = append(opts, askHintStoreList(both))
	}
	return askBlank("store", append(opts, h.storeOpts...), chosen)
}

// askHintStoreList is one pick for several stores: "at HSR Layout and Jayanagar".
func askHintStoreList(list []StoreOption) AskHintOption {
	names := make([]string, len(list))
	for i, s := range list {
		names[i] = askHintStoreName(s)
	}
	v := "at " + strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	return AskHintOption{Label: v, Value: v, want: askStoreCodes(list)}
}

func askStoreCodes(list []StoreOption) string {
	codes := make([]string, len(list))
	for i, s := range list {
		codes[i] = s.Code
	}
	return strings.Join(codes, ",")
}

// storeOptions are the stores as words that read back as each one: its name,
// else its code. The stores named are always among them.
// readsAs is whether a pick's words read back as the one store or location
// they name, by the reader's own steps for those: the full reading of every
// pick is TestAskHintsReadBack's, and too slow to run per store as the user
// types (474.1: under 300 ms with 100 stores).
func (h askHinter) readsAs(text, store, loc string) bool {
	words, _ := askReword(askNormalise(text), h.stores)
	used := make([]bool, len(words))
	if askParsePeriod(words, used, h.today) != nil {
		return false
	}
	hits := askParseStores(words, used, h.stores)
	if store != "" {
		return len(hits) == 1 && hits[0].store.Code == store
	}
	l, _, _ := askParseLocation(words, used, h.locs)
	return len(hits) == 0 && l != nil && l.Code == loc
}

func (h askHinter) storeOptions() []AskHintOption {
	var opts []AskHintOption
	named := map[string]bool{}
	for _, s := range append(append([]StoreOption(nil), h.p.named...), h.p.orNamed...) {
		named[s.Code] = true
	}
	n := 0
	for _, s := range h.stores {
		if n >= askHintStores && !named[s.Code] {
			continue
		}
		for _, name := range []string{askHintStoreName(s), s.Code} {
			v := "at " + name
			if h.readsAs("sales "+v, s.Code, "") {
				opts = append(opts, AskHintOption{Label: v, Value: v, want: s.Code})
				n++
				break
			}
		}
	}
	return opts
}

func askHintStoreName(s StoreOption) string {
	if strings.TrimSpace(s.Name) != "" {
		return strings.TrimSpace(s.Name)
	}
	return s.Code
}

// period: the usual periods, and the one typed when it is another ("Q1",
// "last 45 days"), chosen.
func (h askHinter) period(def string) AskHintPart {
	var opts []AskHintOption
	label := func(words string) string {
		f := strings.Fields(words)
		if per := askParsePeriod(f, make([]bool, len(f)), h.today); per != nil {
			return per.label
		}
		return ""
	}
	have := map[string]bool{}
	for _, w := range askHintPeriods {
		if l := label(w); l != "" {
			opts = append(opts, AskHintOption{Label: w, Value: w, want: l})
			have[l] = true
		}
	}
	chosen := label(def)
	if per := h.p.period; per != nil {
		chosen = per.label
		if !have[per.label] && h.p.periodAt != "" && label(h.p.periodAt) == per.label {
			opts = append(opts, AskHintOption{Label: h.p.periodAt, Value: h.p.periodAt, want: per.label})
		}
	}
	return askBlank("period", opts, chosen)
}
