package engines

// The client's own words for Reports › Ask (474.7, the owner's blueprint
// R06; owner, 2026-12-06, "Approved"). An admin teaches a word or short
// phrase and what Ask reads instead ("topp" -> "top selling product"); Ask
// puts the meaning in before its own rules and the Read as tag shows it. The
// questions Ask could not read are kept 30 days - the question only, long
// numbers and email addresses hidden, no user - so the admin sees what to
// teach. Tables: ask_words, ask_unread (migrations_stage474_7_ask_words.sql).

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"wholeops_erp/db"
)

// AskWord is one taught word, with how Ask reads its meaning.
type AskWord struct {
	Word      string `json:"word"`
	Meaning   string `json:"meaning"`
	ReadsAs   string `json:"reads_as"`
	CreatedBy string `json:"created_by"`
	CreatedAt string `json:"created_at"`
}

// AskUnread is a question Ask could not read.
type AskUnread struct {
	Question  string `json:"question"`
	Times     int    `json:"times"`
	LastAsked string `json:"last_asked"`
}

const (
	askUnreadDays   = 30
	askUnreadListed = 100
	askWordMaxLen   = 60
	askMeaningMax   = 200
)

// ListAskWords is the taught words, and the questions Ask could not read in
// the last 30 days, most recent first.
func ListAskWords(tenantID, role, userID string) ([]AskWord, []AskUnread, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, nil, err
	}
	words, err := askTaughtWords(schema)
	if err != nil {
		return nil, nil, err
	}
	today, _ := time.Parse("2006-01-02", BusinessToday())
	stores, _ := askStores(tenantID, role, userID)
	locs := askLocations(tenantID)
	for i := range words {
		words[i].ReadsAs = askReadsAs(words[i].Meaning, today, stores, locs)
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT question, times, last_asked FROM %s.ask_unread
		WHERE last_asked >= CURRENT_TIMESTAMP - make_interval(days => $1) ORDER BY last_asked DESC LIMIT $2`, schema), askUnreadDays, askUnreadListed)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	unread := []AskUnread{}
	for rows.Next() {
		var u AskUnread
		var at time.Time
		if err := rows.Scan(&u.Question, &u.Times, &at); err != nil {
			return nil, nil, err
		}
		u.LastAsked = at.UTC().Format(time.RFC3339)
		unread = append(unread, u)
	}
	return words, unread, rows.Err()
}

// askReadsAs is how Ask reads a meaning: its topic, or "Report search".
func askReadsAs(text string, today time.Time, stores []StoreOption, locs []askLoc) string {
	p := askParse(text, today, stores, locs...)
	if p.topic == "" {
		return "Report search"
	}
	return askTopicLabels[p.topic]
}

// SaveAskWord teaches Ask a word. A word is refused when it is empty or too
// long, already taught, or part of a store's code or name (Ask would no
// longer find that store).
func SaveAskWord(tenantID, role, userID, word, meaning string) (*AskWord, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	word, meaning = askNormalise(word), strings.TrimSpace(meaning)
	switch {
	case word == "":
		return nil, &ValidationError{Code: "GLOBAL-0001", Message: "Word: type the word or short phrase people use."}
	case meaning == "":
		return nil, &ValidationError{Code: "GLOBAL-0001", Message: "Means: type what Ask should read instead."}
	case len(word) > askWordMaxLen || len(strings.Fields(word)) > 4:
		return nil, &ValidationError{Code: "GLOBAL-0002", Message: fmt.Sprintf("Word: at most 4 words and %d letters.", askWordMaxLen)}
	case len([]rune(meaning)) > askMeaningMax:
		return nil, &ValidationError{Code: "GLOBAL-0002", Message: fmt.Sprintf("Means: at most %d letters.", askMeaningMax)}
	case askNormalise(meaning) == word:
		return nil, &ValidationError{Code: "GLOBAL-0002", Message: "Means: type something other than the word itself."}
	}
	stores, _ := askStores(tenantID, role, userID)
	if all, err := ListStores(tenantID); err == nil {
		stores = all // every store, not only this admin's: a word must not hide any
	}
	for _, s := range stores {
		for _, name := range []string{s.Code, s.Name} {
			if n := askNormalise(name); n != "" && askFind(strings.Fields(n), word) >= 0 {
				return nil, &ValidationError{Code: "GLOBAL-0002", Message: fmt.Sprintf("Word: %q is part of the store %s, so Ask could no longer find that store.", word, askStoreText(&s))}
			}
		}
	}
	res, err := db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.ask_words (word, meaning, created_by) VALUES ($1, $2, $3)
		ON CONFLICT (word) DO NOTHING`, schema), word, meaning, userID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, &ValidationError{Code: "GLOBAL-0003", Message: fmt.Sprintf("Word: %q is already taught. Remove it first to change what it means.", word)}
	}
	LogAuditEvent(tenantID, userID, "REPORTS", "ASK_WORD_ADDED", fmt.Sprintf("Ask reads %q as %q", word, meaning))
	// The questions this word makes readable leave the list.
	today, _ := time.Parse("2006-01-02", BusinessToday())
	locs := askLocations(tenantID)
	if taught, err := askTaughtWords(schema); err == nil {
		if rows, err := db.DB.Query(fmt.Sprintf(`SELECT question FROM %s.ask_unread`, schema)); err == nil {
			var done []string
			for rows.Next() {
				var q string
				if rows.Scan(&q) == nil {
					if text, ok := askApplyWords(q, taught); ok && askParse(text, today, stores, locs...).topic != "" {
						done = append(done, q)
					}
				}
			}
			if err := rows.Err(); err != nil {
				return nil, err
			}
			rows.Close()
			for _, q := range done {
				db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.ask_unread WHERE question = $1`, schema), q)
			}
		}
	}
	return &AskWord{Word: word, Meaning: meaning, ReadsAs: askReadsAs(meaning, today, stores, locs), CreatedBy: userID,
		CreatedAt: time.Now().UTC().Format(time.RFC3339)}, nil
}

// DeleteAskWord stops Ask reading a taught word.
func DeleteAskWord(tenantID, userID, word string) error {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return err
	}
	word = askNormalise(word)
	res, err := db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.ask_words WHERE word = $1`, schema), word)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &ValidationError{Code: "GLOBAL-0004", Message: fmt.Sprintf("%q is not a taught word.", word)}
	}
	LogAuditEvent(tenantID, userID, "REPORTS", "ASK_WORD_REMOVED", fmt.Sprintf("Ask no longer reads %q", word))
	return nil
}

// askTaughtWords are a client's words, longest first so a phrase is put in
// before a word inside it. A client without the table (not yet migrated)
// has none.
func askTaughtWords(schema string) ([]AskWord, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT word, meaning, created_by, created_at FROM %s.ask_words`, schema))
	if err != nil {
		if strings.Contains(err.Error(), "does not exist") {
			return []AskWord{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	out := []AskWord{}
	for rows.Next() {
		var w AskWord
		var at time.Time
		if err := rows.Scan(&w.Word, &w.Meaning, &w.CreatedBy, &at); err != nil {
			return nil, err
		}
		w.CreatedAt = at.UTC().Format(time.RFC3339)
		out = append(out, w)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := len(strings.Fields(out[i].Word)), len(strings.Fields(out[j].Word)); a != b {
			return a > b
		}
		return out[i].Word < out[j].Word
	})
	return out, rows.Err()
}

// askTenantWords are the words a client taught, for reading a question; none
// when they cannot be read, so Ask still answers.
func askTenantWords(tenantID string) []AskWord {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil
	}
	words, err := askTaughtWords(schema)
	if err != nil {
		return nil
	}
	return words
}

// askApplyWords puts each taught word's meaning in place of the word, whole
// words only, and says whether anything changed.
func askApplyWords(question string, words []AskWord) (string, bool) {
	if len(words) == 0 {
		return question, false
	}
	in := strings.Fields(askNormalise(question))
	var out []string
	changed := false
	for i := 0; i < len(in); {
		hit := false
		for _, w := range words {
			f := strings.Fields(w.Word)
			if len(f) == 0 || i+len(f) > len(in) {
				continue
			}
			same := true
			for j := range f {
				same = same && in[i+j] == f[j]
			}
			if same {
				out = append(out, strings.Fields(askNormalise(w.Meaning))...)
				i += len(f)
				hit, changed = true, true
				break
			}
		}
		if !hit {
			out = append(out, in[i])
			i++
		}
	}
	if !changed {
		return question, false
	}
	return strings.Join(out, " "), true
}

var (
	askLongNumber = regexp.MustCompile(`\d{6,}`)
	askEmail      = regexp.MustCompile(`\S+@\S+`)
)

// askRecordUnread keeps a question Ask could not read: the question only,
// long numbers and email addresses hidden, one row per question. Rows past
// 30 days go as new ones arrive. A failure here never stops the answer.
func askRecordUnread(tenantID, question string) {
	q := askEmail.ReplaceAllString(question, "[email]")
	q = askLongNumber.ReplaceAllString(q, "######")
	q = strings.Join(strings.Fields(strings.ToLower(q)), " ")
	if r := []rune(q); len(r) > askMaxQuestion {
		q = string(r[:askMaxQuestion])
	}
	if q == "" {
		return
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return
	}
	db.DB.Exec(fmt.Sprintf(`INSERT INTO %s.ask_unread AS u (question) VALUES ($1)
		ON CONFLICT (question) DO UPDATE SET times = u.times + 1, last_asked = CURRENT_TIMESTAMP`, schema), q)
	db.DB.Exec(fmt.Sprintf(`DELETE FROM %s.ask_unread WHERE last_asked < CURRENT_TIMESTAMP - make_interval(days => $1)`, schema), askUnreadDays)
}
