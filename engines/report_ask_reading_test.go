package engines

import (
	"strings"
	"testing"
	"time"
)

// Ask 462 (user, 2026-12-05: "Need to make ask much much smarter for human
// language"): questions as people type them - word order, other words for the
// same thing, Hindi in English letters, numbers in words, short forms and
// slips - each with the reading it must get. Today is Saturday 5 Dec 2026.
func TestAskEverydayQuestions(t *testing.T) {
	today := askDay(2026, time.December, 5)
	stores := []StoreOption{{Code: "KOR01", Name: "Koramangala"}, {Code: "HO", Name: "Head Office"}}
	cases := []struct {
		q, topic, from, to, store, item string
		limit                           int
		readAs                          bool // a Read as tag shows what was read
	}{
		// The owner's question, and the same ask in other orders and words.
		{q: "this year best selling product top 3", topic: "top", from: "2026-04-01", to: "2026-12-05", limit: 3},
		{q: "top 3 best selling products this year", topic: "top", from: "2026-04-01", to: "2026-12-05", limit: 3},
		{q: "3 best selling items this month", topic: "top", from: "2026-12-01", to: "2026-12-05", limit: 3},
		{q: "top three products last month", topic: "top", from: "2026-11-01", to: "2026-11-30", limit: 3, readAs: true},
		{q: "top3 items", topic: "top", limit: 3},
		{q: "which product sold the most this week", topic: "top", from: "2026-11-30", to: "2026-12-05", readAs: true},
		{q: "what sold most yesterday", topic: "top", from: "2026-12-04", to: "2026-12-04", readAs: true},
		{q: "highest selling items", topic: "top"},
		{q: "best performing products last 7 days", topic: "top", from: "2026-11-29", to: "2026-12-05"},
		{q: "5 most sold items in november", topic: "top", from: "2026-11-01", to: "2026-11-30", limit: 5},
		{q: "which store sells the most", topic: "sales", readAs: true},
		{q: "store wise sales this month", topic: "sales", from: "2026-12-01", to: "2026-12-05"},
		// Dates said other ways.
		{q: "sales this calendar year", topic: "sales", from: "2026-01-01", to: "2026-12-05"},
		{q: "sales last year", topic: "sales", from: "2025-04-01", to: "2026-03-31"},
		{q: "sales in 2025", topic: "sales", from: "2025-01-01", to: "2025-12-31"},
		{q: "sales fy 2025 26", topic: "sales", from: "2025-04-01", to: "2026-03-31"},
		{q: "sales day before yesterday", topic: "sales", from: "2026-12-03", to: "2026-12-03"},
		{q: "sales past week", topic: "sales", from: "2026-11-29", to: "2026-12-05"},
		{q: "sales last two weeks", topic: "sales", from: "2026-11-22", to: "2026-12-05", readAs: true},
		{q: "sales last 3 months", topic: "sales", from: "2026-09-06", to: "2026-12-05"},
		{q: "sales last30days", topic: "sales", from: "2026-11-06", to: "2026-12-05"},
		{q: "sales since april", topic: "sales", from: "2026-04-01", to: "2026-12-05"},
		{q: "sales april to june", topic: "sales", from: "2026-04-01", to: "2026-06-30"},
		{q: "margin between october and november", topic: "margin", from: "2026-10-01", to: "2026-11-30"},
		{q: "sales on 3rd december", topic: "sales", from: "2026-12-03", to: "2026-12-03"},
		{q: "sales december 1", topic: "sales", from: "2026-12-01", to: "2026-12-01"},
		// Hindi typed in English letters.
		{q: "aaj ki sale", topic: "sales", from: "2026-12-05", to: "2026-12-05", readAs: true},
		{q: "kal kitna becha", topic: "sales", from: "2026-12-04", to: "2026-12-04", readAs: true},
		{q: "is mahine ki bikri", topic: "sales", from: "2026-12-01", to: "2026-12-05", readAs: true},
		{q: "pichle mahine ka munafa", topic: "profit", from: "2026-11-01", to: "2026-11-30", readAs: true},
		{q: "sabse zyada kya bika is hafte", topic: "top", from: "2026-11-30", to: "2026-12-05", readAs: true},
		{q: "kitna maal hai Koramangala mein", topic: "stock", store: "KOR01", readAs: true},
		{q: "kaunsa maal nahi bik raha", topic: "slow", readAs: true},
		{q: "kya mangwana hai", topic: "reorder", readAs: true},
		{q: "udhaar kitna hai", topic: "receivable", readAs: true},
		{q: "kisko paisa dena hai", topic: "payable", readAs: true},
		{q: "pichle 7 din ki wapsi", topic: "returns", from: "2026-11-29", to: "2026-12-05", readAs: true},
		// Short forms and slips.
		{q: "slaes this mnth", topic: "sales", from: "2026-12-01", to: "2026-12-05", readAs: true},
		{q: "sales yesterady", topic: "sales", from: "2026-12-04", to: "2026-12-04", readAs: true},
		{q: "profitt last month", topic: "profit", from: "2026-11-01", to: "2026-11-30", readAs: true},
		{q: "stok at koramangala", topic: "stock", store: "KOR01", readAs: true},
		{q: "inventry value", topic: "worth", readAs: true},
		{q: "sales yday", topic: "sales", from: "2026-12-04", to: "2026-12-04", readAs: true},
		// More everyday words for each topic.
		{q: "what is not moving", topic: "slow"},
		{q: "worst selling items", topic: "slow"},
		{q: "what should i order", topic: "reorder"},
		{q: "items running low", topic: "reorder"},
		{q: "pending payments from customers", topic: "receivable"},
		{q: "supplier outstanding", topic: "payable"},
		{q: "tax payable this month", topic: "gst", from: "2026-12-01", to: "2026-12-05"},
		{q: "how much business today", topic: "sales", from: "2026-12-05", to: "2026-12-05"},
		{q: "average bill this week", topic: "sales", from: "2026-11-30", to: "2026-12-05"},
		{q: "exchanges this month", topic: "returns", from: "2026-12-01", to: "2026-12-05"},
		// Item names stay item names.
		{q: "sales of stick last month", topic: "sales", from: "2026-11-01", to: "2026-11-30", item: "stick"},
		{q: "sales of one piece dress", topic: "sales", item: "one piece dress"},
		{q: "how many bike helmets in stock", topic: "stock", item: "bike helmets"},
		{q: "attendance register", topic: "", item: "attendance register"},
	}
	for _, c := range cases {
		p := askParse(c.q, today, stores)
		if p.topic != c.topic {
			t.Errorf("%q: topic %q, want %q (read %q, scores %v)", c.q, p.topic, c.topic, strings.Join(p.words, " "), p.scores)
		}
		from, to := "", ""
		if p.period != nil {
			from, to = p.period.fromText(), p.period.toText()
		}
		if from != c.from || to != c.to {
			t.Errorf("%q: period %s..%s, want %s..%s (read %q)", c.q, from, to, c.from, c.to, strings.Join(p.words, " "))
		}
		store := ""
		if p.store != nil {
			store = p.store.Code
		}
		if store != c.store {
			t.Errorf("%q: store %q, want %q", c.q, store, c.store)
		}
		if p.item != c.item {
			t.Errorf("%q: item %q, want %q (read %q)", c.q, p.item, c.item, strings.Join(p.words, " "))
		}
		want := c.limit
		if want == 0 {
			want = askDefaultRows
		}
		if p.limit != want {
			t.Errorf("%q: limit %d, want %d", c.q, p.limit, want)
		}
		if (p.readAs != "") != c.readAs {
			t.Errorf("%q: read as %q, want a Read as tag: %v", c.q, p.readAs, c.readAs)
		}
	}
}

// "This year" is the financial year, with the calendar year one click away;
// the words around it are kept.
func TestAskYearOffersTheOtherReading(t *testing.T) {
	today := askDay(2026, time.December, 5)
	p := askParse("this year best selling product top 3", today, nil)
	if p.period == nil || p.period.alt != "this calendar year" {
		t.Fatalf("period %+v: want the calendar year offered", p.period)
	}
	alt := append(append(append([]string{}, p.words[:p.period.at]...), p.period.alt), p.words[p.period.at+p.period.n:]...)
	if got := strings.Join(alt, " "); got != "this calendar year best selling product top 3" {
		t.Errorf("other reading %q", got)
	}
	if q := askParse(strings.Join(alt, " "), today, nil); q.period == nil || q.period.fromText() != "2026-01-01" || q.limit != 3 || q.topic != "top" {
		t.Errorf("the other reading reads as %+v", q)
	}
}

// A store whose name holds a word Ask rewrites or drops keeps its name.
func TestAskRewordKeepsStoreNames(t *testing.T) {
	today := askDay(2026, time.December, 5)
	stores := []StoreOption{{Code: "MM1", Name: "Mega Maal"}, {Code: "SE", Name: "Se Bazaar"}}
	if p := askParse("stock at mega maal", today, stores); p.store == nil || p.store.Code != "MM1" || p.topic != "stock" {
		t.Errorf("mega maal: store %+v topic %q", p.store, p.topic)
	}
	if p := askParse("aaj ki sale se bazaar", today, stores); p.store == nil || p.store.Code != "SE" || p.topic != "sales" || p.period == nil {
		t.Errorf("se bazaar: store %+v topic %q period %+v", p.store, p.topic, p.period)
	}
}

func TestAskEditDistance(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"slaes", "sales", 1}, {"yesterady", "yesterday", 1}, {"profitt", "profit", 1}, {"inventry", "inventory", 1},
		{"stick", "stock", 1}, {"kurta", "sales", 2}, {"abc", "abc", 0},
	} {
		if got := askEditDistance(c.a, c.b, 1); got != c.want && !(c.want > 1 && got == 2) {
			t.Errorf("%s/%s: %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
