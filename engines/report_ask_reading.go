package engines

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Ask 462 (user, 2026-12-05: "Need to make ask much much smarter for human
// language"). Before the rules in report_ask.go read a question, askReword
// puts everyday phrasing into the words they know: Hindi typed in English
// letters ("aaj ki sale", "is mahine ka munafa"), short forms ("yday",
// "mnth"), numbers in words ("top three") and "top3". When a question still
// reads as nothing, askSpellFix tries the nearest topic or date word for a
// misspelt one ("slaes", "yesterady") and keeps it only if that gives the
// question a topic or a date. The page shows what it read in a Read as tag.
// Still rules only: no model, and nothing leaves the ERP (348.1).

// askRewrites turn a phrase into the words the rules read. They are tried
// longest first, on whole words, so "is mahine" is read before "mahine" and
// the English "is" is left alone.
var askRewrites = map[string]string{
	// Days, weeks, months, years.
	"aaj": "today",
	"kal": "yesterday", "parso": "day before yesterday", "parson": "day before yesterday",
	"is mahine": "this month", "iss mahine": "this month", "is mahina": "this month",
	"pichle mahine": "last month", "pichhle mahine": "last month", "pichla mahina": "last month", "pichhla mahina": "last month",
	"is hafte": "this week", "iss hafte": "this week",
	"pichle hafte": "last week", "pichhle hafte": "last week", "pichla hafta": "last week",
	"is saal": "this year", "iss saal": "this year", "is sal": "this year",
	"pichle saal": "last year", "pichhle saal": "last year", "pichla saal": "last year", "pichle sal": "last year",
	"mahine": "month", "mahina": "month", "hafte": "week", "hafta": "week", "saal": "year", "din": "days",
	"pichle": "last", "pichhle": "last", "pichla": "last", "pichhla": "last", "pichli": "last",
	// Selling.
	"bikri": "sales", "bikree": "sales", "vikri": "sales",
	"becha": "sold", "bechi": "sold", "beche": "sold", "bika": "sold", "biki": "sold", "bikaa": "sold",
	"bikta": "sold", "bikti": "sold", "bikte": "sold", "bikne": "sold", "bechne": "sold", "bik": "sold",
	"nahi bik raha": "not selling", "nahi bik rahe": "not selling", "nahi bik rahi": "not selling", "nahi bika": "not selling",
	"nahi biki": "not selling", "nahi bikta": "not selling", "nahin bika": "not selling", "nahin bik raha": "not selling",
	"sabse zyada": "most", "sabse jyada": "most", "sabse jada": "most", "sabse zada": "most", "sabse adhik": "most",
	"sabse kam": "least", "sabse accha": "best", "sabse acha": "best", "sabse achha": "best", "sabse badhiya": "best",
	// Stock and stores.
	"maal": "stock", "samaan": "stock", "saman": "stock", "purana": "old", "khatam": "running out", "khatm": "running out",
	"dukaan": "store", "dukan": "store", "kaunsi": "which", "kaunsa": "which", "kaun si": "which", "kaun sa": "which",
	"konsi": "which", "konsa": "which", "kon sa": "which", "kon si": "which", "kahan": "where", "kaha": "where", "kidhar": "where",
	"mangwana": "reorder", "mangwane": "reorder", "mangana": "reorder", "mangvana": "reorder", "kharidna": "reorder",
	"keemat": "value", "kimat": "value", "mulya": "value",
	// Money.
	"munafa": "profit", "munafaa": "profit", "nafa": "profit", "fayda": "profit", "faida": "profit", "fayada": "profit",
	"nuksan": "loss", "nuksaan": "loss", "ghata": "loss", "ghaata": "loss", "kamai": "earnings",
	"udhaar": "receivable", "udhar": "receivable", "udhari": "receivable", "baaki": "receivable", "bakaya": "receivable",
	"paisa lena": "owes us", "paise lene": "owes us", "lena hai": "owes us", "lene hai": "owes us",
	"paisa dena": "we owe", "paise dene": "we owe", "dena hai": "we owe", "dene hai": "we owe",
	"grahak": "customers", "graahak": "customers",
	"wapas": "returns", "wapasi": "returns", "wapsi": "returns", "vapas": "returns", "vapsi": "returns",
	"kitna": "how much", "kitne": "how many", "kitni": "how much", "kul": "total",
	// Short forms.
	"yday": "yesterday", "ystd": "yesterday", "ytday": "yesterday", "tdy": "today", "tday": "today",
	"mnth": "month", "mth": "month", "mths": "months", "wk": "week", "wks": "weeks", "yr": "year", "yrs": "years",
	"qtr": "quarter", "prev": "previous", "lst": "last", "thsi": "this", "stok": "stock", "stck": "stock",
	"sals": "sales", "slae": "sale", "sael": "sale", "prft": "profit", "invt": "inventory",
	"week to date": "this week", "wtd": "this week",
	// "Which item sold the most" asks for the top seller.
	"sold the most": "most sold", "sold most": "most sold", "sells the most": "most sold", "sell the most": "most sold",
	"selling the most": "most sold", "sold the maximum": "most sold", "sold maximum": "most sold",
	// 470.2, the owner's own words: "Top Selling Prod", "TOPP", "Underlying Product".
	"prod": "product", "prods": "products", "topp": "top", "tpo": "top",
	"underlying product": "design", "underlying products": "designs", "parent product": "design", "parent products": "designs",
	"base product": "design", "base products": "designs",
	"sales person": "salesperson", "sales persons": "salespeople", "sales people": "salespeople", "sales man": "salesman",
	"sales men": "salesmen", "sales staff": "salespeople", "sales executive": "salesperson", "sales executives": "salespeople",
	"quarter to date": "this quarter", "qtd": "this quarter",
}

// askSoundDeny are English words whose sound key (askSoundKey) is a Hindi
// word's: "mall" is not "maal".
var askSoundDeny = map[string]bool{"mall": true, "maine": true, "hall": true, "mail": true}

// askRewriteSounds are askRewriteKeys' words as sound keys.
var askRewriteSounds [][]string

// askRewriteKeys are askRewrites' phrases as words, longest first.
var askRewriteKeys [][]string

// askNumberWords are numbers said as words, read only beside "top", "last"
// and the like, so an item called "one piece" keeps its name.
var askNumberWords = map[string]string{
	"one": "1", "two": "2", "three": "3", "four": "4", "five": "5", "six": "6", "seven": "7", "eight": "8",
	"nine": "9", "ten": "10", "eleven": "11", "twelve": "12", "fifteen": "15", "twenty": "20", "thirty": "30",
	"forty": "40", "fifty": "50",
}

// askNumberLeads are the words a number in words follows; askNumberUnits the
// ones it comes before.
var askNumberLeads = map[string]bool{"top": true, "best": true, "first": true, "last": true, "past": true, "previous": true, "highest": true}
var askNumberUnits = map[string]bool{"day": true, "days": true, "week": true, "weeks": true, "month": true, "months": true,
	"year": true, "years": true, "best": true, "top": true, "most": true, "items": true, "products": true}

// askGlued splits a word from the number typed onto it: "top3", "last30days".
var (
	askGluedLead = regexp.MustCompile(`\b(top|best|first|last|past|highest)(\d+)`)
	askGluedUnit = regexp.MustCompile(`\b(\d+)(days|day|weeks|week|months|month|years|year)\b`)
	askOrdinal   = regexp.MustCompile(`\b(\d{1,2})(st|nd|rd|th)\b`)
)

// askHindiFiller are the Hindi words around a question's meaning. askReword
// drops them, so "sabse zyada kya bika" reads as "most sold" (unless a store
// is called that).
var askHindiFiller = map[string]bool{}

const askHindiFillerWords = `hai hain ka ki ke ko mein mai ne se tak par pe wala wale wali hua hui hue tha thi kya kaun kon
	kisko kisse kise kisne kiska kiski kiske batao bataiye bata dikhao dikhaiye dikha chahiye karo karna kar aur bhi raha rahi
	rahe hota hoti hote gaya gayi gaye ji yaar bhai sir mujhe hame hamein humko mera meri mere hamara hamari hamare apna apni apne`

// askSpellWords are the topic and date words a misspelt word may be read as;
// askSpellGroup is what each reads as, so a slip as near "profit" as
// "profits" still reads as profit.
var (
	askSpellWords []string
	askSpellGroup = map[string]string{}
)

func init() {
	for k := range askRewrites {
		askRewriteKeys = append(askRewriteKeys, strings.Fields(k))
	}
	sort.Slice(askRewriteKeys, func(i, j int) bool {
		if len(askRewriteKeys[i]) != len(askRewriteKeys[j]) {
			return len(askRewriteKeys[i]) > len(askRewriteKeys[j])
		}
		return strings.Join(askRewriteKeys[i], " ") < strings.Join(askRewriteKeys[j], " ")
	})
	for _, w := range strings.Fields(askHindiFillerWords) {
		askHindiFiller[w] = true
	}
	for _, k := range askRewriteKeys {
		sk := make([]string, len(k))
		for j, w := range k {
			sk[j] = askSoundKey(w)
		}
		askRewriteSounds = append(askRewriteSounds, sk)
	}
	// 470.6: the padding of a question pasted from a chat assistant, and the
	// row words a top list is asked by ("SKUs", "combinations").
	for _, w := range strings.Fields(`hows whos wheres net gross separately separate split ranked ranking sorted hi hello hey dear thanks thank thankyou regards pls plz provide provided detailed detail breakdown breakup including include
		along share generate prepare fetch pull display analysis analyse analyze insights insight regarding related pertaining
		respective corresponding comprehensive metrics metric kpi kpis across help view check quick brief exact accurate latest
		complete full lists status update updates basis level wise etc sku skus barcode barcodes combination combinations
		variant variants product products item items`) {
		askStopWords[w] = true
	}
	add := func(w, group string) {
		if _, seen := askSpellGroup[w]; len(w) >= 5 && !seen {
			askSpellGroup[w] = group
			askSpellWords = append(askSpellWords, w)
		}
	}
	// A word standing alone as a phrase reads as that topic: "profit" is
	// profit, though "gross profit" is margin.
	for _, single := range []bool{true, false} {
		for _, t := range askTopics {
			for _, ph := range t.phrases {
				if ws := strings.Fields(ph); (len(ws) == 1) == single {
					for _, w := range ws {
						add(w, t.id)
					}
				}
			}
		}
	}
	for _, w := range strings.Fields("today yesterday month week year quarter financial calendar previous current") {
		add(w, w)
		add(w+"s", w)
	}
	for m, n := range askMonths {
		add(m, strconv.Itoa(n))
	}
	sort.Strings(askSpellWords)
}

// askReword is the question's words with everyday phrasing put into the
// words the rules read, and whether anything changed. A word in a store's
// code or name is left as it is, so a store called "Mega Maal" is still found.
func askReword(text string, stores []StoreOption) ([]string, bool) {
	text = askGluedLead.ReplaceAllString(text, "$1 $2")
	text = askGluedUnit.ReplaceAllString(text, "$1 $2")
	text = askOrdinal.ReplaceAllString(text, "$1")
	names := map[string]bool{}
	for _, st := range stores {
		for _, w := range strings.Fields(askNormalise(st.Code + " " + st.Name)) {
			names[w] = true
		}
	}
	in := strings.Fields(text)
	var out []string
	for i := 0; i < len(in); {
		matched := false
		for ki, k := range askRewriteKeys {
			if i+len(k) > len(in) {
				continue
			}
			same := true
			for j := range k {
				w := in[i+j]
				if names[w] || w != k[j] && (len(w) < 3 || askSoundDeny[w] || askHindiFiller[w] || askStopWords[w] ||
					len(askRewriteSounds[ki][j]) < 3 || askSoundKey(w) != askRewriteSounds[ki][j]) {
					same = false
					break
				}
			}
			if same {
				out = append(out, strings.Fields(askRewrites[strings.Join(k, " ")])...)
				i += len(k)
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, in[i])
			i++
		}
	}
	if len(out) > 0 {
		kept := out[:0]
		for _, w := range out {
			if !askHindiFiller[w] || names[w] {
				kept = append(kept, w)
			}
		}
		out = kept
	}
	// "lastmonth", "topselling", "storewise": two known words typed as one.
	var split []string
	for _, w := range out {
		if a, b := askSplitGlued(w, names); a != "" {
			split = append(split, a, b)
		} else {
			split = append(split, w)
		}
	}
	out = split
	for i, w := range out {
		n, ok := askNumberWords[w]
		if !ok {
			continue
		}
		if (i > 0 && askNumberLeads[out[i-1]]) || (i+1 < len(out) && askNumberUnits[out[i+1]]) {
			out[i] = n
		}
	}
	return out, strings.Join(out, " ") != strings.Join(strings.Fields(askNormalise(text)), " ")
}

// askSpellFix reads each word nothing else read as the nearest topic or date
// word, when one is near enough and no other is as near. It keeps the reading
// only when that gives the question a topic or a date it lacked, or the word
// joins a phrase ("inventry value"): "sales of stick" stays a question about
// a stick.
func askSpellFix(p askParsed, today time.Time, stores []StoreOption, locs []askLoc) (askParsed, bool) {
	if p.topic != "" && p.period != nil {
		return p, false
	}
	words := append([]string(nil), p.words...)
	var fixed []int
	for i, w := range words {
		if p.used[i] || askStopWords[w] || len(w) < 5 {
			continue
		}
		if _, err := strconv.Atoi(w); err == nil {
			continue
		}
		if fix := askNearestWord(w); fix != "" {
			words[i] = fix
			fixed = append(fixed, i)
		}
	}
	if len(fixed) == 0 {
		return p, false
	}
	np := askParseWords(words, today, stores, locs)
	if p.topic != "" && np.topic != p.topic {
		return p, false
	}
	gain := (p.topic == "" && np.topic != "") || (p.period == nil && np.period != nil)
	for _, i := range fixed {
		gain = gain || np.phrased[i]
	}
	if !gain {
		return p, false
	}
	// 474.6: each change that was read is shown word for word.
	for _, i := range fixed {
		if np.used[i] {
			np.fixes = append(np.fixes, p.words[i]+" → "+words[i])
		}
	}
	return np, true
}

// askNearestWord is the one topic or date word w is a slip of: one letter
// out, in or swapped (two for a long word), and no other word as near.
func askNearestWord(w string) string {
	limit := 1
	if len(w) >= 8 {
		limit = 2
	}
	best, bestD, ties := "", limit+1, 0
	for _, c := range askSpellWords {
		if c == w {
			return ""
		}
		if d := len(c) - len(w); d > limit || -d > limit {
			continue
		}
		d := askEditDistance(w, c, limit)
		switch {
		case d < bestD:
			best, bestD, ties = c, d, 1
		case d == bestD && askSpellGroup[c] != askSpellGroup[best]:
			ties++
		}
	}
	if ties != 1 {
		return ""
	}
	return best
}

// askEditDistance counts the letters added, dropped, changed or swapped to
// turn a into b, or limit+1 when that is more than limit.
func askEditDistance(a, b string, limit int) int {
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			// engines has its own two-number min (wms_labour_billing.go).
			cur[j] = min(min(prev[j]+1, cur[j-1]+1), prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	if prev[len(b)] > limit {
		return limit + 1
	}
	return prev[len(b)]
}

// askScoreTopics gives each topic its score, the longest phrases read first:
// "supplier outstanding" is what we owe even though "outstanding" alone is
// owed to us. On a tie the earlier topic in askTopics wins.
func askScoreTopics(p *askParsed) {
	type hit struct{ topic, at, n, weight int }
	var hits []hit
	for ti, t := range askTopics {
		for _, ph := range t.phrases {
			if at := askFind(p.words, ph); at >= 0 {
				hits = append(hits, hit{ti, at, len(strings.Fields(ph)), t.weight})
			}
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].n > hits[j].n })
	score := make([]int, len(askTopics))
	for _, h := range hits {
		// A phrase overlapping words already read ("selling" inside "top
		// selling") scores nothing, but its words still are not an item.
		if !askAnyUsed(p.used, h.at, h.n) {
			score[h.topic] += h.weight * h.n
			if h.n > 1 {
				askMark(p.phrased, h.at, h.n)
			}
		}
		askMark(p.used, h.at, h.n)
	}
	best := 0
	for ti, t := range askTopics {
		p.scores[t.id] = score[ti]
		if score[ti] > best {
			p.topic, best = t.id, score[ti]
		}
	}
}

// askByStore is a question asked store by store: "which store sells the
// most", "store wise sales".
func askByStore(words []string) bool {
	for _, ph := range []string{"which store", "which stores", "which branch", "which shop", "which outlet", "store wise",
		"storewise", "branch wise", "by store", "per store", "each store", "every store"} {
		if askFind(words, ph) >= 0 {
			return true
		}
	}
	return false
}

// askParseYear reads a year by number: "in 2025" is that calendar year,
// "fy 2025 26" or "2025 26" the financial year from April 2025.
func askParseYear(words []string, used []bool, today time.Time) *askPeriod {
	for i, w := range words {
		y, err := strconv.Atoi(w)
		if err != nil || used[i] {
			continue
		}
		start, n := i, 1
		if i > 0 && words[i-1] == "fy" {
			start, n = i-1, 2
		}
		if y >= 0 && y <= 99 && n == 2 {
			y += 2000
		}
		if y < 2000 || y > 2100 {
			continue
		}
		if i+1 < len(words) {
			if y2, err := strconv.Atoi(words[i+1]); err == nil && (y2 == (y+1)%100 || y2 == y+1) {
				s := askDay(y, time.April, 1)
				if s.After(today) {
					continue
				}
				askMark(used, start, n+1)
				e := s.AddDate(1, 0, -1)
				if e.After(today) {
					e = today
				}
				return &askPeriod{from: s, to: e, label: "financial year " + strconv.Itoa(y) + "-" + strconv.Itoa((y+1)%100)}
			}
		}
		if n == 1 && (i == 0 || !askMonthLead[words[i-1]] && words[i-1] != "year") {
			continue
		}
		s := askDay(y, time.January, 1)
		if s.After(today) {
			continue
		}
		e := askDay(y, time.December, 31)
		if e.After(today) {
			e = today
		}
		askMark(used, start, n)
		return &askPeriod{from: s, to: e, label: strconv.Itoa(y)}
	}
	return nil
}

// askParseMonthRange reads "since april", "april to june" and "between april
// and june"; askParseDay reads one day, "3 december" or "december 3".
func askParseMonthRange(words []string, used []bool, today time.Time) *askPeriod {
	// Beside "since", "to" or "between", even "may" is the month.
	month := func(i int) (time.Time, bool) {
		if i < 0 || i >= len(words) {
			return time.Time{}, false
		}
		m, ok := askMonths[words[i]]
		if !ok {
			return time.Time{}, false
		}
		s := askDay(today.Year(), time.Month(m), 1)
		if s.After(today) {
			s = s.AddDate(-1, 0, 0)
		}
		return s, true
	}
	for i, w := range words {
		if w == "since" || w == "from" {
			if s, ok := month(i + 1); ok {
				if i+3 < len(words) && (words[i+2] == "to" || words[i+2] == "till" || words[i+2] == "until") {
					if e, ok := month(i + 3); ok {
						if e.Before(s) {
							s = s.AddDate(-1, 0, 0)
						}
						askMark(used, i, 4)
						return askMonthsPeriod(s, e, today)
					}
				}
				askMark(used, i, 2)
				return &askPeriod{from: s, to: today, label: "since " + s.Format("January 2006")}
			}
		}
		if w == "between" && i+3 < len(words) && words[i+2] == "and" {
			s, ok1 := month(i + 1)
			e, ok2 := month(i + 3)
			if ok1 && ok2 {
				if e.Before(s) {
					s = s.AddDate(-1, 0, 0)
				}
				askMark(used, i, 4)
				return askMonthsPeriod(s, e, today)
			}
		}
		if (w == "to" || w == "till") && i > 0 && i+1 < len(words) {
			s, ok1 := month(i - 1)
			e, ok2 := month(i + 1)
			if ok1 && ok2 {
				if e.Before(s) {
					s = s.AddDate(-1, 0, 0)
				}
				askMark(used, i-1, 3)
				return askMonthsPeriod(s, e, today)
			}
		}
	}
	return nil
}

// askMonthsPeriod runs from the first of s's month to the end of e's.
func askMonthsPeriod(s, e, today time.Time) *askPeriod {
	end := e.AddDate(0, 1, -1)
	if end.After(today) {
		end = today
	}
	return &askPeriod{from: s, to: end, label: s.Format("Jan") + " to " + e.Format("Jan 2006")}
}

func askParseDay(words []string, used []bool, today time.Time) *askPeriod {
	for i, w := range words {
		m, ok := askMonths[w]
		if !ok {
			continue
		}
		at := -1
		var d int
		if i > 0 && (i < 2 || !askNumberLeads[words[i-2]]) {
			if n, err := strconv.Atoi(words[i-1]); err == nil && n >= 1 && n <= 31 {
				at, d = i-1, n
			}
		}
		if at < 0 && i+1 < len(words) {
			if n, err := strconv.Atoi(words[i+1]); err == nil && n >= 1 && n <= 31 {
				at, d = i, n
			}
		}
		if at < 0 {
			continue
		}
		day := askDay(today.Year(), time.Month(m), d)
		if day.Month() != time.Month(m) {
			continue
		}
		if day.After(today) {
			day = day.AddDate(-1, 0, 0)
		}
		askMark(used, at, 2)
		return &askPeriod{from: day, to: day, label: "on " + day.Format("2 Jan 2006")}
	}
	return nil
}

// --- 470.7: ideas from open projects that read everyday questions -----------

// askSoundKey is how a word sounds, so the spellings of one Hindi word typed
// in English letters read alike: "zyada", "jyada" and "jaada"; "pichle",
// "pichhle" and "pichley"; "bikree" and "bikri". The idea is dhvani's and
// hinglishNorm's (one form for many romanised spellings), in a few rules.
func askSoundKey(w string) string {
	w = strings.NewReplacer("ee", "i", "oo", "u", "ph", "f").Replace(w)
	if strings.HasSuffix(w, "ey") {
		w = strings.TrimSuffix(w, "y")
	}
	var b strings.Builder
	var prev byte
	for i := 0; i < len(w); i++ {
		c := w[i]
		switch c {
		case 'w':
			c = 'v'
		case 'z':
			c = 'j'
		case 'q':
			c = 'k'
		}
		// An h after a letter is breath ("pichhle", "khatam"), and a y between
		// a consonant and a vowel is a glide ("zyada").
		if c == 'h' && i > 0 || c == 'y' && i > 0 && i+1 < len(w) && !askVowel(prev) && askVowel(w[i+1]) || c == prev {
			continue
		}
		b.WriteByte(c)
		prev = c
	}
	return b.String()
}

func askVowel(c byte) bool { return strings.IndexByte("aeiou", c) >= 0 }

// askSegWords are the words a glued word may be split into (askSplitGlued).
var askSegWords = map[string]bool{}

func init() {
	for _, t := range askTopics {
		for _, ph := range t.phrases {
			for _, w := range strings.Fields(ph) {
				askSegWords[w] = true
			}
		}
	}
	for w := range askStopWords {
		askSegWords[w] = true
	}
	for w := range askMonths {
		askSegWords[w] = true
	}
	for w := range askByWords {
		askSegWords[w] = true
	}
	for _, w := range strings.Fields("today yesterday day days week weeks month months year years quarter fortnight wise") {
		askSegWords[w] = true
	}
}

// askSplitGlued splits a word typed without its space into two known words,
// "lastmonth" into "last month" - SymSpell's word segmentation, for two. A
// known word, a store's word or a number is left whole.
func askSplitGlued(w string, names map[string]bool) (string, string) {
	if len(w) < 6 || askSegWords[w] || names[w] || askSpellGroup[w] != "" {
		return "", ""
	}
	if _, err := strconv.Atoi(w); err == nil {
		return "", ""
	}
	bestA, bestB, bestMin := "", "", 0
	for cut := 2; cut <= len(w)-2; cut++ {
		a, b := w[:cut], w[cut:]
		if askSegWords[a] && askSegWords[b] && min(len(a), len(b)) > bestMin {
			bestA, bestB, bestMin = a, b, min(len(a), len(b))
		}
	}
	return bestA, bestB
}

// askFYPart is quarter or half n of the financial year that holds today (the
// year before when it has not begun): Q1 is April to June, H2 October to
// March. Recognizers-Text reads "Q1" and "first half" the same way.
func askFYPart(today time.Time, n, months int, label string) *askPeriod {
	s := askFYStart(today).AddDate(0, months*(n-1), 0)
	if s.After(today) {
		s = s.AddDate(-1, 0, 0)
	}
	e := s.AddDate(0, months, -1)
	if e.After(today) {
		e = today
	}
	fy := askFYStart(s).Year()
	return &askPeriod{from: s, to: e, label: fmt.Sprintf("%s FY %d-%02d", label, fy, (fy+1)%100)}
}

// askParseFYPart reads "q1".."q4", "first quarter".."fourth quarter", "h1",
// "h2", "first half", "second half", and "fortnight" / "last weekend".
func askParseFYPart(words []string, used []bool, today time.Time) *askPeriod {
	ord := map[string]int{"first": 1, "1st": 1, "second": 2, "2nd": 2, "third": 3, "3rd": 3, "fourth": 4, "4th": 4, "last": -1}
	for i, w := range words {
		if used[i] {
			continue
		}
		switch {
		case len(w) == 2 && w[0] == 'q' && w[1] >= '1' && w[1] <= '4':
			askMark(used, i, 1)
			return askFYPart(today, int(w[1]-'0'), 3, strings.ToUpper(w))
		case len(w) == 2 && w[0] == 'h' && (w[1] == '1' || w[1] == '2'):
			askMark(used, i, 1)
			return askFYPart(today, int(w[1]-'0'), 6, strings.ToUpper(w))
		case (w == "quarter" || w == "half") && i > 0 && ord[words[i-1]] > 0 && !used[i-1]:
			n := ord[words[i-1]]
			if w == "half" && n > 2 {
				continue
			}
			askMark(used, i-1, 2)
			if w == "half" {
				return askFYPart(today, n, 6, "H"+strconv.Itoa(n))
			}
			return askFYPart(today, n, 3, "Q"+strconv.Itoa(n))
		case w == "fortnight":
			at, n := i, 1
			if i > 0 && (words[i-1] == "last" || words[i-1] == "past" || words[i-1] == "this") && !used[i-1] {
				at, n = i-1, 2
			}
			askMark(used, at, n)
			return &askPeriod{from: today.AddDate(0, 0, -13), to: today, label: "last 14 days"}
		case w == "weekend" && i > 0 && (words[i-1] == "last" || words[i-1] == "previous") && !used[i-1]:
			s := askWeekStart(today).AddDate(0, 0, -2)
			askMark(used, i-1, 2)
			return &askPeriod{from: s, to: s.AddDate(0, 0, 1), label: "last weekend"}
		}
	}
	return nil
}

// --- 470.2: what a top list is counted by ------------------------------------

// askByWords say what each row of a top list is: the design behind its sizes
// and colours (owner's choice, 470.2), a category or a salesperson. SKU is
// the default.
var askByWords = map[string]string{
	"design": "design", "designs": "design", "style": "design", "styles": "design", "designwise": "design",
	"category": "category", "categories": "category", "categorywise": "category", "department": "category", "departments": "category",
	"salesperson": "salesperson", "salespersons": "salesperson", "salespeople": "salesperson", "salesman": "salesperson",
	"salesmen": "salesperson", "staff": "salesperson", "staffwise": "salesperson",
}

// askByUnits are the words that rank a top list by units, not by value.
var askByUnits = map[string]bool{"units": true, "unit": true, "quantity": true, "qty": true, "pieces": true, "pcs": true, "volume": true}

// askParseBy reads what a list is counted by and ranked by: "top designs",
// "category wise", "by units". It marks what it read.
func askParseBy(words []string, used []bool) (by string, units bool) {
	for i, w := range words {
		if used[i] {
			continue
		}
		if d, ok := askByWords[w]; ok && by == "" {
			by = d
			used[i] = true
			if i+1 < len(words) && words[i+1] == "wise" {
				used[i+1] = true
			}
		}
		if (w == "by" || w == "in") && i+1 < len(words) && askByUnits[words[i+1]] && !used[i+1] {
			units = true
			askMark(used, i, 2)
		}
		if w == "by" && i+1 < len(words) && !used[i+1] {
			switch words[i+1] {
			case "value", "amount", "revenue", "sales", "rupees":
				askMark(used, i, 2)
			}
		}
	}
	return by, units
}

// --- 470.4: a stock location named in a question -----------------------------

// askLoc is a stock location a question may name: Main, Damage, the
// client's own (stock_locations.go).
type askLoc struct{ Code, Name string }

// askLocWords are other words for the built-in locations.
var askLocWords = map[string][]string{
	"MAIN":      {"main", "main location", "shop floor", "sellable location"},
	"INWARD":    {"inward", "inwards"},
	"INTRANSIT": {"in transit", "intransit", "transit"},
	"QCHOLD":    {"qc hold", "qc", "quality hold", "quality check"},
	"DAMAGE":    {"damage", "damaged", "damages", "defective"},
	"ONHOLD":    {"on hold", "hold"},
	"PURCHRET":  {"purchase return", "purchase returns", "rtv", "return to vendor"},
}

// askLocWordSet holds every word of askLocWords: "main" names a location
// before it names a store called "Main Warehouse" by its first word.
var askLocWordSet = map[string]bool{}

func init() {
	for _, list := range askLocWords {
		for _, ph := range list {
			for _, w := range strings.Fields(ph) {
				askLocWordSet[w] = true
			}
		}
	}
}

// askParseLocation is the stock location the question names by name, code
// or another word for it, the longest match on words nothing else read.
func askParseLocation(words []string, free []bool, locs []askLoc) (*askLoc, int, int) {
	var best *askLoc
	at, n := -1, 0
	for i := range locs {
		cands := append([]string{askNormalise(locs[i].Name), strings.ToLower(locs[i].Code)}, askLocWords[locs[i].Code]...)
		for _, c := range cands {
			f := strings.Fields(c)
			if len(f) == 0 || len(c) < 2 {
				continue
			}
			if j := askFindFree(words, free, f); j >= 0 && len(f) > n {
				best, at, n = &locs[i], j, len(f)
			}
		}
	}
	return best, at, n
}

// askFindFree is where phrase starts in words on words not yet read, or -1.
func askFindFree(words []string, used []bool, phrase []string) int {
	for i := 0; i+len(phrase) <= len(words); i++ {
		ok := !askAnyUsed(used, i, len(phrase))
		for j := 0; ok && j < len(phrase); j++ {
			ok = words[i+j] == phrase[j]
		}
		if ok {
			return i
		}
	}
	return -1
}

// --- 470.5: one store or more, by code, name or a slip of it -----------------

// askStoreHit is a store a question names: where, in how many words, and
// whether the words were a slip of its name.
type askStoreHit struct {
	store StoreOption
	at, n int
	slip  bool
}

// askParseStores finds every store the question names, in the order it names
// them: by code or name, a slip of its name ("jaynagar" for Jayanagar), or the
// first word of a longer name no other store starts with ("hsr" for HSR
// Layout). The surest match is taken first, so a slip never takes a name.
func askParseStores(words []string, used []bool, stores []StoreOption) []askStoreHit {
	var out []askStoreHit
	taken := map[int]bool{}
	keys := askStoreKeys(stores)
	for {
		best, at, n, score := -1, -1, 0, 0
		for i := range stores {
			if taken[i] {
				continue
			}
			if j, m, sc := askStoreMatch(words, used, keys[i]); j >= 0 && sc > score {
				best, at, n, score = i, j, m, sc
			}
		}
		if best < 0 {
			break
		}
		taken[best] = true
		askMark(used, at, n)
		out = append(out, askStoreHit{stores[best], at, n, score >= 1000 && score < 2000})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].at < out[j].at })
	return out
}

// askPerStore says a top list is ranked inside each store: "top 10 per
// store", "store wise top 5", "separately by store" (474.2). "Which store
// sells the most" ranks the stores themselves.
func askPerStore(words []string) bool {
	for _, ph := range []string{"which store", "which stores", "which branch", "which shop", "which outlet"} {
		if askFind(words, ph) >= 0 {
			return false
		}
	}
	for _, ph := range []string{"per store", "each store", "store wise", "storewise", "by store", "store by store", "separately",
		"per branch", "each branch", "branch wise", "per shop", "each shop", "per outlet", "each outlet"} {
		if askFind(words, ph) >= 0 {
			return true
		}
	}
	return false
}

// askAllStores says a question names every store: "across all stores".
func askAllStores(words []string) bool {
	for _, ph := range []string{"all store", "all stores", "every store", "all shops", "all branches", "all outlets", "all locations"} {
		if askFind(words, ph) >= 0 {
			return true
		}
	}
	return false
}

// askStoreKey is a store's code and name as a question's words, worked out
// once per question (a store's first word is checked against every other).
type askStoreKey struct {
	code, name  string
	nameLen     int  // the name as kept, for the slip score
	firstShared bool // another store's name starts with the same word
}

func askStoreKeys(stores []StoreOption) []askStoreKey {
	keys := make([]askStoreKey, len(stores))
	firsts := map[string]int{}
	for i, st := range stores {
		keys[i] = askStoreKey{code: askNormalise(st.Code), name: askNormalise(st.Name), nameLen: len(st.Name)}
		if f := strings.Fields(keys[i].name); len(f) > 0 {
			firsts[f[0]]++
		}
	}
	for i := range keys {
		if f := strings.Fields(keys[i].name); len(f) > 0 && firsts[f[0]] > 1 {
			keys[i].firstShared = true
		}
	}
	return keys
}

// askStoreMatch is where a store is named, how many words, and how sure: an
// exact code or name beats a slip, which beats a first word.
func askStoreMatch(words []string, used []bool, key askStoreKey) (at, n, score int) {
	at = -1
	for _, cand := range []string{key.code, key.name} {
		f := strings.Fields(cand)
		if len(cand) < 2 || len(f) == 0 || askAllStopWords(f) {
			continue
		}
		if j := askFindFree(words, used, f); j >= 0 && 2000+len(cand) > score {
			at, n, score = j, len(f), 2000+len(cand)
		}
	}
	if score > 0 {
		return at, n, score
	}
	name := strings.Fields(key.name)
	if len(name) > 0 && !askAllStopWords(name) {
		for j := 0; j+len(name) <= len(words); j++ {
			ok := !askAnyUsed(used, j, len(name))
			for k := 0; ok && k < len(name); k++ {
				w, c := words[j+k], name[k]
				ok = w == c || len(c) >= 5 && askEditDistance(w, c, askSlipLimit(c)) <= askSlipLimit(c)
			}
			if ok {
				return j, len(name), 1000 + key.nameLen
			}
		}
	}
	if len(name) > 1 && !key.firstShared {
		first := name[0]
		if len(first) < 3 || askStopWords[first] || askSegWords[first] || askLocWordSet[first] {
			return -1, 0, 0
		}
		for j, w := range words {
			if w == first && !used[j] {
				return j, 1, len(first)
			}
		}
	}
	return -1, 0, 0
}

// askSlipLimit is how many letters may be out in a word: one, two from eight.
func askSlipLimit(w string) int {
	if len(w) >= 8 {
		return 2
	}
	return 1
}

// --- 470.6: a long or pasted question ------------------------------------------

var askSentenceEnd = regexp.MustCompile(`[.?!;\n]+`)

// askPickSentence is the part of a long question Ask reads: the first
// sentence it can read, else the start of it.
func askPickSentence(question string, today time.Time, stores []StoreOption, locs []askLoc) string {
	for _, s := range askSentenceEnd.Split(question, -1) {
		s = strings.TrimSpace(s)
		if r := []rune(s); len(r) > askMaxQuestion {
			s = string(r[:askMaxQuestion])
		}
		if s != "" && askParse(s, today, stores, locs...).topic != "" {
			return s
		}
	}
	r := []rune(question)
	if len(r) > askMaxQuestion {
		r = r[:askMaxQuestion]
	}
	return string(r)
}
