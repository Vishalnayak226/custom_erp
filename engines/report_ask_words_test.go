package engines

import (
	"context"
	"strings"
	"testing"

	"wholeops_erp/db"
)

// 474.7: a taught word is put in whole, longest phrase first.
func TestAskApplyWords(t *testing.T) {
	words := []AskWord{{Word: "topp", Meaning: "top selling product"}, {Word: "topp hsr", Meaning: "top selling product at HSR Layout"}}
	for _, c := range []struct{ in, want string }{
		{"TOPP last month", "top selling product last month"},
		{"topp hsr", "top selling product at hsr layout"},
		{"toppings sales", "toppings sales"}, // not a whole word: unchanged
	} {
		sorted := []AskWord{words[1], words[0]} // askTaughtWords gives longest first
		if got, _ := askApplyWords(c.in, sorted); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
}

// 474.7 end to end: an admin teaches a word, Ask reads it, a question Ask
// could not read is kept with its long number hidden and leaves the list once
// a word makes it readable, and a word that would hide a store is refused.
func TestAskWordsTaughtAndUnread(t *testing.T) {
	spInitDB()
	const tenant = "default"
	schema, err := db.GetTenantSchema(tenant)
	if err != nil {
		t.Fatal(err)
	}
	var have bool
	db.DB.QueryRow(`SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = $1 AND table_name = 'ask_words')`, schema).Scan(&have)
	if !have {
		t.Skip("ask_words is not migrated on this database (migrations_stage474_7_ask_words.sql)")
	}
	cleanup := func() {
		db.DB.Exec(`DELETE FROM ` + schema + `.ask_words WHERE word IN ('zqtopp', 'blorf')`)
		db.DB.Exec(`DELETE FROM ` + schema + `.ask_unread WHERE question LIKE 'zqxv%'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	if _, err := SaveAskWord(tenant, "Admin", "tester", "", "sales"); err == nil {
		t.Error("an empty word was saved")
	}
	stores, _ := ListStores(tenant)
	if len(stores) > 0 {
		if _, err := SaveAskWord(tenant, "Admin", "tester", stores[0].Code, "sales"); err == nil || !strings.Contains(err.Error(), "store") {
			t.Errorf("a store's code was taught as a word: %v", err)
		}
	}
	w, err := SaveAskWord(tenant, "Admin", "tester", "ZqTopp", "top selling product")
	if err != nil || w.Word != "zqtopp" || w.ReadsAs != "Top sellers" {
		t.Fatalf("save: %+v, %v", w, err)
	}
	if _, err := SaveAskWord(tenant, "Admin", "tester", "zqtopp", "sales"); err == nil {
		t.Error("the same word was taught twice")
	}
	a, err := AskQuestion(context.Background(), tenant, "Admin", "tester", "zqtopp last month")
	if err != nil || a.Topic != "top" {
		t.Fatalf("taught word: topic %q, %v", a.Topic, err)
	}
	if !askHasChip(a, "Read as", "top selling product last month") {
		t.Errorf("no Read as tag for the taught word: %+v", a.Understood)
	}

	// A question Ask cannot read is kept, its phone number hidden.
	if a, err := AskQuestion(context.Background(), tenant, "Admin", "tester", "zqxv blorf 9876543210"); err != nil || a.Topic != "search" {
		t.Fatalf("unread question: topic %q, %v", a.Topic, err)
	}
	_, unread, err := ListAskWords(tenant, "Admin", "tester")
	if err != nil || !askHasUnread(unread, "zqxv blorf ######") {
		t.Fatalf("unread list %+v, %v: want the question with its number hidden", unread, err)
	}
	// Teaching "blorf" makes it readable, so it leaves the list.
	if _, err := SaveAskWord(tenant, "Admin", "tester", "blorf", "sales"); err != nil {
		t.Fatal(err)
	}
	if _, unread, _ = ListAskWords(tenant, "Admin", "tester"); askHasUnread(unread, "zqxv blorf ######") {
		t.Error("a question the new word reads is still listed as not understood")
	}

	if err := DeleteAskWord(tenant, "tester", "zqtopp"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteAskWord(tenant, "tester", "zqtopp"); err == nil {
		t.Error("a word was removed twice")
	}
	if a, _ := AskQuestion(context.Background(), tenant, "Admin", "tester", "zqtopp last month"); a != nil && a.Topic == "top" {
		t.Error("a removed word is still read")
	}
}

func askHasChip(a *AskAnswer, label, value string) bool {
	for _, c := range a.Understood {
		if c.Label == label && c.Value == value {
			return true
		}
	}
	return false
}

func askHasUnread(list []AskUnread, q string) bool {
	for _, u := range list {
		if u.Question == q {
			return true
		}
	}
	return false
}
