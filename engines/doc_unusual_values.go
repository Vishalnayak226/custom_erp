package engines

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"wholeops_erp/db"

	"github.com/lib/pq"
)

// Item 496.6 (ask 496, smarter ERP phase 1; docs/product/smarter-erp-plan-2026-12-09.md):
// catch the mistake before it is saved. Just before a save the screen asks
// whether a value is far from its own history and shows the answer as
// "Save anyway?". It is a warning, never a refusal: nothing here stops a save,
// and a failed lookup gives no warning rather than an error in the user's way.
//
//   - a line's quantity or rate on a PO, GRN, transfer or B2B invoice that is
//     outside every recent one for the item (this party's when it has three,
//     else anyone's) and more than the band away from the usual;
//   - a vendor bill or expense claim with the same party and amount as
//     another within 7 days (a bill number used twice is already refused);
//   - a till discount far above what this cashier (else the store) gives;
//   - a journal line to an account the user has never used in a journal.
//
// It reads only what the document's own screen already shows its users: the
// endpoint answers a role that may read, create or change the doctype.

const (
	SettingUnusualValueWarnings = "platform.unusual_value_warnings"
	SettingUnusualValueBand     = "platform.unusual_value_band"
)

func init() {
	RegisterSetting(SettingDefinition{Key: SettingUnusualValueWarnings, Module: "Platform",
		Label: "Ask before saving a value far from its own history", Type: SettingTypeBool, Default: "true",
		Description: "A quantity, rate, discount, amount or account far from the usual asks \"Save anyway?\". It never stops a save."})
	RegisterSetting(SettingDefinition{Key: SettingUnusualValueBand, Module: "Platform",
		Label: "Far from the usual means more than this many times it", Type: SettingTypeFloat, Default: "3", Unit: "x",
		Min: settingBound(1.5), Max: settingBound(100),
		Description: "3: above three times the usual or below a third of it, and outside every recent value."})
}

// UnusualValue is one warning. Line is 1-based; 0 is the document itself.
type UnusualValue struct {
	Line    int    `json:"line,omitempty"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type unusualLineDoc struct {
	lines     string   // the lines key
	party     []string // the party keys, first non-blank wins
	rate      string   // the line's rate key; "" = no rate
	statuses  []string // the documents that count as history
	noun      string   // "POs"
	partyNoun string   // "this vendor's"
}

var unusualLineDocs = map[string]unusualLineDoc{
	"PurchaseOrder": {lines: "items", party: []string{"vendor", "vendor_id"}, rate: "rate", statuses: lastRatePOStatuses, noun: "POs", partyNoun: "this vendor's"},
	"GRN":           {lines: "received_items", party: []string{"vendor", "vendor_id"}, rate: "invoice_rate", statuses: []string{"Posted", "Completed", "Received"}, noun: "GRNs", partyNoun: "this vendor's"},
	"TransferOrder": {lines: "items", party: []string{"to_warehouse"}, statuses: []string{"Approved", "Packed", "Dispatched", "Partially Received", "Received"}, noun: "transfers", partyNoun: "this store's"},
	"SalesInvoice":  {lines: "items", party: []string{"customer", "customer_id"}, rate: "rate", statuses: []string{"Approved", "Paid"}, noun: "invoices", partyNoun: "this customer's"},
}

const (
	unusualHistoryLines = 10 // the recent lines a value is compared with
	unusualMinHistory   = 3  // fewer than this says nothing
	unusualSameAmtDays  = 7
	unusualTillDays     = 30
	unusualTillMinBills = 20
	unusualJournalMin   = 5 // a user with fewer journals is still new to them all
)

// UnusualCheckDoctype says whether CheckUnusualValues has anything to say
// about this doctype.
func UnusualCheckDoctype(doctype string) bool {
	if _, ok := unusualLineDocs[doctype]; ok {
		return true
	}
	switch doctype {
	case "VendorInvoice", "ExpenseClaim", "POSCart", "JournalVoucher":
		return true
	}
	return false
}

// CheckUnusualValues lists the values of a document about to be saved that
// are far from their own history. id is the document being edited ("" for a
// new one), which is never its own history.
func CheckUnusualValues(tenantID, userID, doctype, id string, doc map[string]interface{}) ([]UnusualValue, error) {
	if !UnusualCheckDoctype(doctype) || !GetSettingBool(tenantID, SettingUnusualValueWarnings) {
		return nil, nil
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	band := GetSettingFloat(tenantID, SettingUnusualValueBand)
	if band < 1.5 {
		band = 3
	}
	if spec, ok := unusualLineDocs[doctype]; ok {
		return unusualLineValues(schema, doctype, id, spec, doc, band)
	}
	switch doctype {
	case "VendorInvoice", "ExpenseClaim":
		return unusualSameAmount(schema, doctype, id, doc)
	case "POSCart":
		return unusualTillDiscount(schema, userID, doc, band)
	case "JournalVoucher":
		return unusualJournalAccounts(schema, userID, id, doc)
	}
	return nil, nil
}

// unusualLinesOf reads a lines value that is an array or a JSON string of one.
func unusualLinesOf(v interface{}) []map[string]interface{} {
	var raw []interface{}
	switch x := v.(type) {
	case []interface{}:
		raw = x
	case string:
		if json.Unmarshal([]byte(x), &raw) != nil {
			return nil
		}
	}
	out := make([]map[string]interface{}, 0, len(raw))
	for _, r := range raw {
		if m, ok := r.(map[string]interface{}); ok {
			out = append(out, m)
		}
	}
	return out
}

func unusualFirst(doc map[string]interface{}, keys []string) string {
	for _, k := range keys {
		if s := strings.TrimSpace(pimString(doc[k])); s != "" {
			return s
		}
	}
	return ""
}

func unusualNum(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// unusualNumOf reads a number from a document value: a JSON number, an
// integer from Go code, or a number typed as text.
func unusualNumOf(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	case string:
		return unusualNum(n)
	}
	return 0
}

func unusualQtyText(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// unusualBand says whether x is far from hist: outside every value in it and
// more than band times the median away. It returns the range for the message.
func unusualBand(x float64, hist []float64, band float64) (bool, float64, float64) {
	if x <= 0 || len(hist) < unusualMinHistory {
		return false, 0, 0
	}
	s := append([]float64(nil), hist...)
	sort.Float64s(s)
	lo, hi := s[0], s[len(s)-1]
	med := s[len(s)/2]
	if len(s)%2 == 0 {
		med = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	if med <= 0 {
		return false, 0, 0
	}
	return (x > hi && x > med*band) || (x < lo && x < med/band), lo, hi
}

type unusualPast struct {
	party     string
	qty, rate float64
}

func unusualLineValues(schema, doctype, id string, spec unusualLineDoc, doc map[string]interface{}, band float64) ([]UnusualValue, error) {
	lines := unusualLinesOf(doc[spec.lines])
	var skus []string
	seen := map[string]bool{}
	for _, l := range lines {
		if sku := strings.TrimSpace(pimString(l["sku"])); sku != "" && !seen[sku] {
			seen[sku] = true
			skus = append(skus, sku)
		}
	}
	if len(skus) == 0 {
		return nil, nil
	}
	partyKey2 := ""
	if len(spec.party) > 1 {
		partyKey2 = spec.party[1]
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT li->>'sku', COALESCE(NULLIF(d.data->>$5::text, ''), d.data->>$6::text, ''), COALESCE(li->>'qty', ''), COALESCE(li->>$7::text, '')
		  FROM %s.documents d
		 CROSS JOIN LATERAL jsonb_array_elements(CASE
		         WHEN jsonb_typeof(d.data->$4::text) = 'array' THEN d.data->$4::text
		         WHEN jsonb_typeof(d.data->$4::text) = 'string' AND d.data->>$4::text LIKE '[%%' THEN (d.data->>$4::text)::jsonb
		         ELSE '[]'::jsonb END) li
		 WHERE d.doctype = $1 AND d.deleted_at IS NULL AND d.status = ANY($2) AND d.id <> $3
		   AND d.created_at >= now() - interval '365 days'
		   AND EXISTS (SELECT 1 FROM unnest($8::text[]) s WHERE strpos(d.data->>$4::text, '"' || s || '"') > 0)
		   AND li->>'sku' = ANY($8)
		 ORDER BY d.created_at DESC
		 LIMIT 5000`, schema),
		doctype, pq.Array(spec.statuses), id, spec.lines, spec.party[0], partyKey2, spec.rate, pq.Array(skus))
	if err != nil {
		return nil, err
	}
	past := map[string][]unusualPast{}
	for rows.Next() {
		var sku, party, qty, rate string
		if err := rows.Scan(&sku, &party, &qty, &rate); err != nil {
			rows.Close()
			return nil, err
		}
		past[sku] = append(past[sku], unusualPast{party: party, qty: unusualNum(qty), rate: unusualNum(rate)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	party := unusualFirst(doc, spec.party)
	var out []UnusualValue
	for i, l := range lines {
		sku := strings.TrimSpace(pimString(l["sku"]))
		if sku == "" || len(past[sku]) == 0 {
			continue
		}
		// This party's recent lines when there are enough, else anyone's.
		var own, anyone []unusualPast
		for _, p := range past[sku] {
			if party != "" && p.party == party && len(own) < unusualHistoryLines {
				own = append(own, p)
			}
			if len(anyone) < unusualHistoryLines {
				anyone = append(anyone, p)
			}
		}
		use, whose := anyone, "the"
		if len(own) >= unusualMinHistory {
			use, whose = own, spec.partyNoun
		}
		check := func(field, label string, x float64, of func(unusualPast) float64, text func(float64) string) {
			var hist []float64
			for _, p := range use {
				if v := of(p); v > 0 {
					hist = append(hist, v)
				}
			}
			if far, lo, hi := unusualBand(x, hist, band); far {
				out = append(out, UnusualValue{Line: i + 1, Field: field, Message: fmt.Sprintf("Line %d (%s): %s %s - %s last %d %s for it had %s to %s.",
					i+1, sku, label, text(x), whose, len(hist), spec.noun, text(lo), text(hi))})
			}
		}
		check("qty", "qty", unusualNumOf(l["qty"]), func(p unusualPast) float64 { return p.qty }, unusualQtyText)
		if spec.rate != "" {
			check(spec.rate, "rate", unusualNumOf(l[spec.rate]), func(p unusualPast) float64 { return p.rate }, rupeeText)
		}
	}
	return out, nil
}

// unusualSameAmount: a vendor bill or expense claim with the same party and
// amount as another of the same kind within unusualSameAmtDays.
func unusualSameAmount(schema, doctype, id string, doc map[string]interface{}) ([]UnusualValue, error) {
	partyKeys, dateKey, refKey, partyWord, docWord := []string{"vendor_id", "vendor"}, "invoice_date", "invoice_number", "vendor", "bill"
	if doctype == "ExpenseClaim" {
		partyKeys, dateKey, refKey, partyWord, docWord = []string{"employee_id"}, "expense_date", "claim_number", "employee", "claim"
	}
	party := unusualFirst(doc, partyKeys)
	amount := unusualDocAmount(doctype, doc)
	if party == "" || amount <= 0 {
		return nil, nil
	}
	day := time.Now()
	if d, err := time.Parse("2006-01-02", leftN(pimString(doc[dateKey]), 10)); err == nil {
		day = d
	}
	partyKey2 := ""
	if len(partyKeys) > 1 {
		partyKey2 = partyKeys[1]
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT COALESCE(NULLIF(d.data->>$4::text, ''), d.id), left(COALESCE(NULLIF(d.data->>$5::text, ''), to_char(d.created_at, 'YYYY-MM-DD')), 10), d.data::text
		  FROM %s.documents d
		 WHERE d.doctype = $1 AND d.deleted_at IS NULL AND d.status NOT IN ('Cancelled', 'Rejected') AND d.id <> $2
		   AND COALESCE(NULLIF(d.data->>$6::text, ''), d.data->>$7::text, '') = $3
		   AND d.created_at >= now() - interval '90 days'
		 ORDER BY d.created_at DESC
		 LIMIT 500`, schema),
		doctype, id, party, refKey, dateKey, partyKeys[0], partyKey2)
	if err != nil {
		return nil, err
	}
	var out []UnusualValue
	for rows.Next() {
		var ref, date, text string
		if err := rows.Scan(&ref, &date, &text); err != nil {
			rows.Close()
			return nil, err
		}
		if len(out) > 0 {
			continue // one is enough to ask; keep reading so rows.Err below sees the whole read
		}
		var other map[string]interface{}
		if json.Unmarshal([]byte(text), &other) != nil {
			continue
		}
		d, err := time.Parse("2006-01-02", date)
		if err != nil || math.Abs(d.Sub(day).Hours()) > 24*unusualSameAmtDays {
			continue
		}
		if math.Abs(unusualDocAmount(doctype, other)-amount) < 1 {
			out = append(out, UnusualValue{Field: "amount", Message: fmt.Sprintf("Same %s and amount (%s) as %s %s of %s.",
				partyWord, rupeeText(amount), docWord, ref, lastRateDay(date))})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// unusualDocAmount is what a vendor bill or expense claim comes to.
func unusualDocAmount(doctype string, doc map[string]interface{}) float64 {
	if doctype == "ExpenseClaim" {
		return round2(unusualNumOf(doc["amount"]) + unusualNumOf(doc["gst_amount"]))
	}
	if v := unusualNumOf(doc["invoice_amount"]); v > 0 {
		return round2(v)
	}
	// An expense bill as its screen sends it: lines of amount and GST rate.
	var total float64
	for _, l := range unusualLinesOf(doc["lines"]) {
		a := unusualNumOf(l["amount"])
		total += a + round2(a*unusualNumOf(l["gst_rate"])/100)
	}
	return round2(total)
}

func leftN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// unusualTillDiscount: a bill discount far above what this cashier gave on
// their bills of the last unusualTillDays (else the store's, when the cashier
// has too few).
func unusualTillDiscount(schema, userID string, doc map[string]interface{}, band float64) ([]UnusualValue, error) {
	pct := unusualNumOf(doc["manual_discount_pct"])
	if pct <= 0 {
		pct = unusualNumOf(doc["discount_pct"])
	}
	if pct <= 0 {
		return nil, nil
	}
	// byCashier: arg is the cashier's user id; else it is the store's code.
	read := func(byCashier bool, arg string) ([]float64, error) {
		rows, err := db.DB.Query(fmt.Sprintf(`
			SELECT COALESCE(d.data->>'manual_discount_pct', ''), COALESCE(d.data->>'discount_pct', '')
			  FROM %s.documents d
			 WHERE d.doctype = 'POSCart' AND d.deleted_at IS NULL AND d.status IN ('Paid', 'Settled')
			   AND d.created_at >= now() - interval '30 days'
			   AND (($2 AND d.created_by = $1) OR (NOT $2 AND d.data->>'location' = $1))
			 ORDER BY d.created_at DESC
			 LIMIT 2000`, schema), arg, byCashier)
		if err != nil {
			return nil, err
		}
		var out []float64
		for rows.Next() {
			var m, p string
			if err := rows.Scan(&m, &p); err != nil {
				rows.Close()
				return nil, err
			}
			v := unusualNum(m)
			if v <= 0 {
				v = unusualNum(p)
			}
			out = append(out, math.Max(v, 0))
		}
		rows.Close()
		return out, rows.Err()
	}
	whose := "your"
	hist, err := read(true, userID)
	if err != nil {
		return nil, err
	}
	if loc := strings.TrimSpace(pimString(doc["location"])); len(hist) < unusualTillMinBills && loc != "" {
		whose = "this store's"
		if hist, err = read(false, loc); err != nil {
			return nil, err
		}
	}
	if len(hist) < unusualTillMinBills {
		return nil, nil
	}
	sort.Float64s(hist)
	usual := hist[int(math.Ceil(0.95*float64(len(hist))))-1] // what 19 bills in 20 stay within
	if pct <= math.Max(usual*band, usual+5) {
		return nil, nil
	}
	return []UnusualValue{{Field: "discount_pct", Message: fmt.Sprintf("Discount %s%% - %s bills of the last %d days gave up to %s%%.",
		unusualQtyText(round2(pct)), whose, unusualTillDays, unusualQtyText(round2(usual)))}}, nil
}

// unusualJournalAccounts: a journal line to an account this user has not used
// in any of their own journals (once they have made unusualJournalMin).
func unusualJournalAccounts(schema, userID, id string, doc map[string]interface{}) ([]UnusualValue, error) {
	lines := unusualLinesOf(doc["lines"])
	if len(lines) == 0 || userID == "" {
		return nil, nil
	}
	var made int
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT count(*) FROM %s.documents
		 WHERE doctype = 'JournalVoucher' AND deleted_at IS NULL AND created_by = $1 AND id <> $2
		   AND status NOT IN ('Draft', 'Rejected', 'Cancelled')`, schema), userID, id).Scan(&made); err != nil {
		return nil, err
	}
	if made < unusualJournalMin {
		return nil, nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(`
		SELECT DISTINCT li->>'account_code'
		  FROM %s.documents d
		 CROSS JOIN LATERAL jsonb_array_elements(CASE
		         WHEN jsonb_typeof(d.data->'lines') = 'array' THEN d.data->'lines'
		         WHEN jsonb_typeof(d.data->'lines') = 'string' AND d.data->>'lines' LIKE '[%%' THEN (d.data->>'lines')::jsonb
		         ELSE '[]'::jsonb END) li
		 WHERE d.doctype = 'JournalVoucher' AND d.deleted_at IS NULL AND d.created_by = $1 AND d.id <> $2
		   AND d.status NOT IN ('Draft', 'Rejected', 'Cancelled')`, schema), userID, id)
	if err != nil {
		return nil, err
	}
	used := map[string]bool{}
	for rows.Next() {
		var code *string
		if err := rows.Scan(&code); err != nil {
			rows.Close()
			return nil, err
		}
		if code != nil {
			used[strings.TrimSpace(*code)] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []UnusualValue
	warned := map[string]bool{}
	for i, l := range lines {
		code := strings.TrimSpace(pimString(l["account_code"]))
		if code == "" || used[code] || warned[code] {
			continue
		}
		warned[code] = true
		out = append(out, UnusualValue{Line: i + 1, Field: "account_code", Message: fmt.Sprintf("Line %d: account %s - not in any of your %d journals.", i+1, code, made)})
	}
	return out, nil
}
