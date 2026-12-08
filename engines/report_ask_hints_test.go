package engines

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// Ask 470 (user, 2026-12-05): "I will type Top selling SKU or Top Selling Prod
// or TOPP or Underlying Product, HSR Tenderwise Sales or Main Location
// Inventory across all store or HSR and Jaynagar store ... So, User will never
// complain I am not getting answer." Each question with the reading it must
// get. Today is Saturday 5 Dec 2026.

var askTestStores = []StoreOption{{Code: "HSR01", Name: "HSR Layout"}, {Code: "JAY01", Name: "Jayanagar"},
	{Code: "KOR01", Name: "Koramangala"}, {Code: "HO", Name: "Head Office"}}

var askTestLocs = []askLoc{{"MAIN", "Main"}, {"INWARD", "Inward"}, {"INTRANSIT", "In Transit"}, {"QCHOLD", "QC Hold"},
	{"DAMAGE", "Damaged"}, {"ONHOLD", "On Hold"}, {"PURCHRET", "Purchase Return"}, {"ALTER", "Alteration Room"}}

func TestAskOwnersWords(t *testing.T) {
	today := askDay(2026, time.December, 5)
	cases := []struct {
		q, topic, by, stores, loc, period, item string
		limit                                   int
		units, per                              bool
		or, fixes                               string // the other scope of an "or"; words corrected
	}{
		// The owner's own questions (470.2-470.5).
		{q: "Top selling SKU", topic: "top"},
		{q: "Top Selling Prod", topic: "top"},
		{q: "TOPP", topic: "top"},
		{q: "Underlying Product", topic: "top", by: "design"},
		{q: "top selling underlying product last month", topic: "top", by: "design", period: "last month"},
		{q: "HSR Tenderwise Sales", topic: "tender", stores: "HSR01"},
		{q: "Main Location Inventory across all store", topic: "stock", loc: "MAIN"},
		{q: "HSR and Jaynagar store", topic: "sales", stores: "HSR01,JAY01", fixes: "jaynagar → Jayanagar"},
		// The same asks in other words.
		{q: "payment mode wise sales this month", topic: "tender", period: "this month"},
		{q: "cash card upi split at koramangala yesterday", topic: "tender", stores: "KOR01", period: "yesterday"},
		{q: "damaged stock", topic: "stock", loc: "DAMAGE"},
		{q: "how much is in qc hold at jayanagar", topic: "stock", loc: "QCHOLD", stores: "JAY01"},
		{q: "stock in alteration room", topic: "stock", loc: "ALTER"},
		{q: "category wise sales last month", topic: "top", by: "category", period: "last month"},
		{q: "top 5 salesman this week", topic: "top", by: "salesperson", limit: 5, period: "this week"},
		{q: "top 10 designs by units", topic: "top", by: "design", limit: 10, units: true},
		{q: "sales hsr koramangla jaynagar this month", topic: "sales", stores: "HSR01,KOR01,JAY01", period: "this month",
			fixes: "koramangla → Koramangala, jaynagar → Jayanagar"},
		// Hindi said other ways, words run together, financial-year parts.
		{q: "sabse jyada bikne wala design", topic: "top", by: "design"},
		{q: "topselling designs lastmonth", topic: "top", by: "design", period: "last month"},
		{q: "sales q1", topic: "sales", period: "Q1 FY 2026-27"},
		{q: "h1 profit", topic: "profit", period: "H1 FY 2026-27"},
		{q: "sales last fortnight", topic: "sales", period: "last 14 days"},
		// The blueprint (ask 474): a list in each store, "or" between scopes,
		// corrections shown word for word.
		{q: "top 10 designs per store last month", topic: "top", by: "design", period: "last month", per: true},
		{q: "store wise top 5 items", topic: "top", limit: 5, per: true},
		{q: "Main Location Inventory across all store or HSR and Jaynagar store", topic: "stock", loc: "MAIN", or: "HSR01,JAY01",
			fixes: "jaynagar → Jayanagar"},
		{q: "HSR or Jayanagar sales", topic: "sales", stores: "HSR01", or: "JAY01"},
		{q: "sales jaynagar last month", topic: "sales", stores: "JAY01", period: "last month", fixes: "jaynagar → Jayanagar"},
		{q: "Share top 20 product designs by net sale, Jayanagar and HSR, November 2026, separately by store.", topic: "top", by: "design",
			stores: "JAY01,HSR01", period: "November 2026", limit: 20, per: true},
		// A question pasted from a chat tool.
		{q: "Hi! Can you please provide me a detailed breakdown of the top 10 best-selling designs across our HSR and Jayanagar stores for the last quarter, ranked by units sold? Thanks.",
			topic: "top", by: "design", stores: "HSR01,JAY01", period: "last quarter", limit: 10, units: true},
	}
	for _, c := range cases {
		q := c.q
		if len([]rune(q)) > askMaxQuestion {
			q = askPickSentence(q, today, askTestStores, askTestLocs)
		}
		p := askParse(q, today, askTestStores, askTestLocs...)
		var codes []string
		for _, s := range p.named {
			codes = append(codes, s.Code)
		}
		loc, period := "", ""
		if p.location != nil {
			loc = p.location.Code
		}
		if p.period != nil {
			period = p.period.label
		}
		limit := c.limit
		if limit == 0 {
			limit = askDefaultRows
		}
		got := []string{p.topic, p.by, strings.Join(codes, ","), loc, period, p.item, strconv.Itoa(p.limit), strconv.FormatBool(p.byUnits),
			strconv.FormatBool(p.perStore), askStoreCodes(p.orNamed), strings.Join(p.fixes, ", ")}
		want := []string{c.topic, c.by, c.stores, c.loc, c.period, c.item, strconv.Itoa(limit), strconv.FormatBool(c.units),
			strconv.FormatBool(c.per), c.or, c.fixes}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%q\n read as  %q\n got  %v\n want %v", c.q, strings.Join(p.words, " "), got, want)
		}
	}
}

// A long pasted question is read from its first sentence Ask can read (470.6).
func TestAskPickSentence(t *testing.T) {
	today := askDay(2026, time.December, 5)
	q := "Hello team, I am preparing for the monthly review meeting with the owners and need some numbers. " +
		"Nothing complicated, but it has to be right. What were our sales at Koramangala last month? " +
		"Also if possible tell me which designs are not moving. " + strings.Repeat("Some more context here. ", 10)
	got := askPickSentence(q, today, askTestStores, askTestLocs)
	if p := askParse(got, today, askTestStores, askTestLocs...); p.topic != "sales" || p.store == nil || p.store.Code != "KOR01" {
		t.Errorf("picked %q: topic %q store %v", got, p.topic, p.store)
	}
}

// Every fill-in question reads back as what its picks say (470.1): each pick
// of each blank, the others as chosen, parsed again.
func TestAskHintsReadBack(t *testing.T) {
	today := askDay(2026, time.December, 5)
	questions := []string{"", "Top selling SKU", "Underlying Product", "HSR Tenderwise Sales", "Main Location Inventory across all store",
		"HSR and Jaynagar store", "kurta sales", "sales q1", "sales last 45 days at jayanagar", "who owes us money",
		"slow stock", "asdf qwer", "top 7 categories by units at hsr last month", "top 10 designs per store last month",
		"Main Location Inventory across all store or HSR and Jaynagar store", "HSR or Jayanagar sales"}
	for _, question := range questions {
		p := askParse(question, today, askTestStores, askTestLocs...)
		hints := askHints(p, today, askTestStores, askTestLocs)
		if len(hints) == 0 {
			t.Errorf("%q: no fill-in questions", question)
			continue
		}
		for _, h := range hints {
			if h.Question != askHintQuestion(h.Parts) {
				t.Errorf("%q: question %q is not its parts", question, h.Question)
			}
			askCheckHint(t, question, h, h.Parts, today)
			for i, part := range h.Parts {
				for _, o := range part.Options {
					parts := append([]AskHintPart(nil), h.Parts...)
					parts[i].Value = o.Value
					askCheckHint(t, question, h, parts, today)
				}
			}
		}
	}
	// What was typed fills the blanks.
	p := askParse("top 7 categories by units at hsr last month", today, askTestStores, askTestLocs...)
	if got := askHints(p, today, askTestStores, askTestLocs)[0].Question; got != "Top 7 categories by units at HSR Layout last month" {
		t.Errorf("filled hint %q", got)
	}
	p = askParse("HSR and Jaynagar store", today, askTestStores, askTestLocs...)
	if got := askHints(p, today, askTestStores, askTestLocs)[0].Question; got != "Sales at HSR Layout and Jayanagar this month" {
		t.Errorf("two stores hint %q", got)
	}
	p = askParse("sales q1", today, askTestStores, askTestLocs...)
	if got := askHints(p, today, askTestStores, askTestLocs)[0].Question; got != "Sales across all stores q1" {
		t.Errorf("odd period hint %q", got)
	}
}

// askCheckHint parses the question parts make and checks each blank's pick.
func askCheckHint(t *testing.T, question string, h AskHint, parts []AskHintPart, today time.Time) {
	t.Helper()
	text := askHintQuestion(parts)
	p := askParse(text, today, askTestStores, askTestLocs...)
	topic := h.topic
	for _, part := range parts {
		want := ""
		for _, o := range part.Options {
			if o.Value == part.Value {
				want = o.want
			}
		}
		got := "?"
		switch part.Slot {
		case "":
			continue
		case "topic":
			topic = want
			continue
		case "n":
			got = strconv.Itoa(p.limit)
		case "rows":
			got = p.by
		case "rank":
			got = map[bool]string{true: "units"}[p.byUnits]
		case "split":
			got = map[bool]string{true: "per"}[p.perStore]
		case "store":
			var codes []string
			for _, s := range p.named {
				codes = append(codes, s.Code)
			}
			got = strings.Join(codes, ",")
		case "period":
			got = ""
			if p.period != nil {
				got = p.period.label
			}
		case "location":
			got = ""
			if p.location != nil {
				got = p.location.Code
			}
		case "item":
			got = p.item
		}
		if got != want {
			t.Errorf("%q: hint %q reads %s as %q, want %q", question, text, part.Slot, got, want)
		}
	}
	if p.topic != topic {
		t.Errorf("%q: hint %q reads as topic %q, want %q", question, text, p.topic, topic)
	}
}
