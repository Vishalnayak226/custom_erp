package engines

import (
	"context"
	"strings"
	"testing"
	"time"

	"wholeops_erp/db"
)

// Items 348.1 / 348.2: the Ask page reads a question by rules. These cases
// pin how a question is read; today is a Sunday, 29 Nov 2026.
func TestAskParse(t *testing.T) {
	today := askDay(2026, time.November, 29)
	stores := []StoreOption{{Code: "KOR01", Name: "Koramangala"}, {Code: "WH1", Name: "Main Warehouse"}}
	cases := []struct {
		q, topic, from, to, store, item string
		limit                           int
	}{
		{q: "How much stock do we have?", topic: "stock"},
		{q: "What is my stock worth?", topic: "worth"},
		{q: "Where is my stock?", topic: "where"},
		{q: "Sales this month", topic: "sales", from: "2026-11-01", to: "2026-11-29"},
		{q: "Top selling items last 30 days", topic: "top", from: "2026-10-31", to: "2026-11-29"},
		{q: "top 5 items this week", topic: "top", from: "2026-11-23", to: "2026-11-29", limit: 5},
		{q: "What is slow-moving?", topic: "slow"},
		{q: "What should I reorder at Koramangala?", topic: "reorder", store: "KOR01"},
		{q: "Who owes us money?", topic: "receivable"},
		{q: "What do we owe suppliers?", topic: "payable"},
		{q: "Profit last month", topic: "profit", from: "2026-10-01", to: "2026-10-31"},
		{q: "gross margin last quarter", topic: "margin", from: "2026-07-01", to: "2026-09-30"},
		{q: "How should we grow?", topic: "strategy"},
		{q: "What is happening in our industry?", topic: "industry"},
		{q: "Who are our top customers?", topic: "top_customers"},
		{q: "How are our customers doing?", topic: "customers"},
		// The user guide's §9.3 examples.
		{q: "Open orders", topic: "orders"},
		{q: "GST this month", topic: "gst", from: "2026-11-01", to: "2026-11-29"},
		{q: "Returns last week", topic: "returns", from: "2026-11-16", to: "2026-11-22"},
		{q: "Stock value at Koramangala", topic: "worth", store: "KOR01"},
		{q: "Margin this quarter", topic: "margin", from: "2026-10-01", to: "2026-11-29"},
		{q: "Top 5 items this year", topic: "top", from: "2026-04-01", to: "2026-11-29", limit: 5},
		{q: "sales of kurta in October", topic: "sales", from: "2026-10-01", to: "2026-10-31", item: "kurta"},
		{q: "which store sells the most", topic: "sales"},
		{q: "How many red kurtas in stock at main warehouse", topic: "stock", store: "WH1", item: "red kurtas"},
		{q: "sales of blue jeans last week", topic: "sales", from: "2026-11-16", to: "2026-11-22", item: "blue jeans"},
		{q: "sales in october", topic: "sales", from: "2026-10-01", to: "2026-10-31"},
		{q: "sales in december", topic: "sales", from: "2025-12-01", to: "2025-12-31"},
		{q: "returns in may", topic: "returns", from: "2026-05-01", to: "2026-05-31"},
		{q: "may I see GST for october 2025", topic: "gst", from: "2025-10-01", to: "2025-10-31"},
		{q: "sales last financial year", topic: "sales", from: "2025-04-01", to: "2026-03-31"},
		{q: "turnover ytd", topic: "sales", from: "2026-04-01", to: "2026-11-29"},
		{q: "attendance register", topic: "", item: "attendance register"},
	}
	for _, c := range cases {
		p := askParse(c.q, today, stores)
		if p.topic != c.topic {
			t.Errorf("%q: topic %q, want %q (scores %v)", c.q, p.topic, c.topic, p.scores)
		}
		from, to := "", ""
		if p.period != nil {
			from, to = p.period.fromText(), p.period.toText()
		}
		if from != c.from || to != c.to {
			t.Errorf("%q: period %s..%s, want %s..%s", c.q, from, to, c.from, c.to)
		}
		store := ""
		if p.store != nil {
			store = p.store.Code
		}
		if store != c.store {
			t.Errorf("%q: store %q, want %q", c.q, store, c.store)
		}
		if p.item != c.item {
			t.Errorf("%q: item %q, want %q", c.q, p.item, c.item)
		}
		want := c.limit
		if want == 0 {
			want = askDefaultRows
		}
		if p.limit != want {
			t.Errorf("%q: limit %d, want %d", c.q, p.limit, want)
		}
	}
	if p := askParse("gold price trends", today, nil); p.topic != "industry" || p.industry != "JEWELRY" {
		t.Errorf("gold price trends: topic %q industry %q, want industry JEWELRY", p.topic, p.industry)
	}
	if p := askParse("how much gold stock", today, nil); p.industry != "" || p.item != "gold" {
		t.Errorf("how much gold stock: industry %q item %q, want no industry and item gold", p.industry, p.item)
	}
}

// The period a figure is compared with.
func TestAskPeriodBefore(t *testing.T) {
	today := askDay(2026, time.November, 29)
	cases := []struct {
		p              *askPeriod
		from, to, says string
	}{
		{askMonthPeriod(askDay(2026, time.November, 1), today, "this month"), "2026-10-01", "2026-10-29", "the same days a month before"},
		{askMonthPeriod(askDay(2026, time.October, 1), today, "last month"), "2026-09-01", "2026-09-30", "the month before"},
		{askMonthPeriod(askDay(2026, time.March, 1), askDay(2026, time.March, 30), "this month"), "2026-02-01", "2026-02-28", "the same days a month before"},
		{&askPeriod{from: askDay(2026, time.November, 23), to: today}, "2026-11-16", "2026-11-22", "the 7 days before"},
	}
	for _, c := range cases {
		b, says := c.p.before()
		if b.fromText() != c.from || b.toText() != c.to || says != c.says {
			t.Errorf("%s..%s: before %s..%s %q, want %s..%s %q", c.p.fromText(), c.p.toText(), b.fromText(), b.toText(), says, c.from, c.to, c.says)
		}
	}
}

func TestAskFormat(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{askMoney(123456), "₹1,23,456"},
		{askMoney(-500), "-₹500"},
		{askMoney(1234.4), "₹1,234"},
		{askQty(12.5), "12.5"},
		{askQty(3), "3"},
		{askPct(1, 3), "33%"},
		{askChange(110, 100), "up 10%"},
		{askChange(80, 100), "down 20%"},
		{askChange(100, 100), "flat"},
		{askChange(5, 0), "new"},
		{strings.Join(askItemWords("red kurtas of xl glass"), " "), "red kurta glass"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// 348.2: every industry profile has its notes, and they say when they were written.
func TestAskIndustryNotes(t *testing.T) {
	if _, err := time.Parse("2006-01", askIndustryNotes.AsOf); err != nil {
		t.Fatalf("as_of %q is not YYYY-MM", askIndustryNotes.AsOf)
	}
	if askIndustryNotes.Basis == "" {
		t.Error("basis is empty")
	}
	codes := []string{"GENERAL", "JEWELRY", "FOOD_BEV", "AUTO", "CLOTHING", "PHARMA", "METAL", "CONSTRUCTION", "MEDICAL", "SEMICONDUCTOR", "AGRICULTURE"}
	for _, code := range codes {
		ind, ok := askIndustryNotes.Industries[code]
		if !ok {
			t.Errorf("no notes for %s", code)
			continue
		}
		if ind.Name == "" || len(ind.Market) == 0 || len(ind.Seasons) == 0 || len(ind.Measures) == 0 || len(ind.Strategy) == 0 || len(ind.Risks) == 0 {
			t.Errorf("%s: a section is empty", code)
		}
	}
	if len(askIndustryNotes.Industries) != len(codes) {
		t.Errorf("%d industries, want %d", len(askIndustryNotes.Industries), len(codes))
	}
	for _, code := range askIndustryWords {
		if _, ok := askIndustryNotes.Industries[code]; !ok {
			t.Errorf("industry word points at %s, which has no notes", code)
		}
	}
}

// AskQuestion on an empty client: every answer is a plain sentence, the
// user's role still applies, and nothing fails.
func TestAskQuestionEmptyTenant(t *testing.T) {
	db.InitDB(testConnStr())
	tenantID, schema := uniqueLifecycleTenant(t)
	defer dropLifecycleTenant(tenantID, schema)
	if _, err := ProvisionTenantSchema(tenantID, schema, "0.1.0-test"); err != nil {
		t.Fatalf("ProvisionTenantSchema: %v", err)
	}
	ctx := context.Background()
	ask := func(role, q string) *AskAnswer {
		t.Helper()
		a, err := AskQuestion(ctx, tenantID, role, "ask-test-user", q)
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		if a.Answer == "" {
			t.Errorf("%q: empty answer", q)
		}
		if strings.Contains(a.Answer, "could not run") {
			t.Errorf("%q: %s", q, a.Answer)
		}
		return a
	}
	if a := ask(RoleAdmin, ""); a.Topic != "help" || len(a.Choices) == 0 {
		t.Errorf("empty question: topic %q choices %d, want help with examples", a.Topic, len(a.Choices))
	}
	if a := ask(RoleAdmin, "How much stock do we have?"); a.Answer != "No stock on hand." || a.Source == nil || a.Source.ReportID != "current-stock" {
		t.Errorf("stock: %q source %+v", a.Answer, a.Source)
	}
	if a := ask(RoleAdmin, "Sales this month"); !strings.HasPrefix(a.Answer, "No sales this month") {
		t.Errorf("sales: %q", a.Answer)
	}
	if a := ask(RoleAdmin, "Who owes us money?"); a.Answer != "No customer owes you anything." {
		t.Errorf("receivables: %q", a.Answer)
	}
	if a := ask(RoleCashier, "Profit last month"); !strings.Contains(a.Answer, "finance role") || a.Source != nil {
		t.Errorf("cashier profit: %q source %+v, want the finance-role refusal", a.Answer, a.Source)
	}
	if a := ask(RoleAdmin, "What is happening in our industry?"); len(a.Notes) == 0 || a.AsOf != askIndustryNotes.AsOf {
		t.Errorf("industry: notes %d as_of %q", len(a.Notes), a.AsOf)
	}
	if a := ask(RoleAdmin, "How should we grow?"); a.Topic != "strategy" || len(a.Notes) == 0 {
		t.Errorf("strategy: topic %q notes %d", a.Topic, len(a.Notes))
	}
	if a := ask(RoleAdmin, "attendance register"); a.Topic != "search" || (len(a.SeeAlso) == 0 && len(a.Choices) == 0) || len(a.Hints) == 0 {
		t.Errorf("search: topic %q, %d reports, %d examples, %d fill-in questions", a.Topic, len(a.SeeAlso), len(a.Choices), len(a.Hints))
	}
	// 470.6: words that match no item never stop the answer.
	if a := ask(RoleAdmin, "sales of zzqxw last week"); a.Answer != `No item matches "zzqxw", so this is for every item. No sales last week.` {
		t.Errorf("unknown item: %q", a.Answer)
	}
}
