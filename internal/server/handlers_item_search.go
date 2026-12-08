package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/lib/pq"

	"wholeops_erp/db"
	"wholeops_erp/engines"
)

// Ask 363 (user, 2026-11-29: "Add design number and combination id in all
// erp's screen ... POS search should work with design and combination color
// polish size barcode everything. Need universal search and option to search
// by the option also"). Three pieces live here:
//
//   - GET /api/v1/items/describe?skus=A,B is each item's Design No,
//     Combination ID and barcode, so any screen that names an item can show
//     them under its name (363.1).
//   - An Item list search with q_by (363.3, 363.4), wired into the list
//     endpoint's search in handlers_core_doc_engine.go:
//     q_by=all          every word must match, in the item's own fields or in
//     its design's Design No, Design ID, name or design
//     attributes: "D86 red 7" finds design D86's red size-7
//     combination.
//     q_by=design | combination | barcode | name   the whole term in that field.
//     q_by=attr:<CODE>  the term in that attribute's value, on the combination
//     or on its design.
//   - GET /api/v1/items/search-by lists those choices with each product
//     attribute, for the till's "Search by" list.
//
// A field the role cannot read is never matched. On a master over 100k rows
// each word is matched in the identity fields through the trigram index, and
// a design through at most maxDesignNumberMatches designs, so the search
// stays index-led as Stage 47.10 left it.

// maxSearchWords caps the words of one q_by=all search.
const maxSearchWords = 6

// itemSearchFieldModes are the q_by values that name a field, not an attribute.
var itemSearchFieldModes = map[string]bool{"all": true, "design": true, "combination": true, "barcode": true, "name": true}

var attributeCodeRE = regexp.MustCompile(`^[A-Za-z0-9_ -]{1,64}$`)

// itemSearch is what an Item search with q_by puts into the list query.
type itemSearch struct {
	clause string
	// prefilter is the indexed narrowing over $termArg alone, for the count's
	// estimate; "" when there is none.
	prefilter string
	// exact are the fields an exact match is pinned first from (nil: id,
	// code and barcode; empty: none).
	exact []string
}

// sqlBinder appends a value to the query's arguments and names its placeholder.
type sqlBinder struct {
	args *[]interface{}
	next *int
}

func (b sqlBinder) bind(v interface{}) string {
	*b.args = append(*b.args, v)
	p := fmt.Sprintf("$%d", *b.next)
	*b.next++
	return p
}

// designTextAll is what q_by=all finds a design by; designTextNumber what
// q_by=design does. f is the design's row.
var (
	designTextAll = "(coalesce(f.id, '') || " + searchFieldSepSQL + " || coalesce(f.data->>'design_number', '') || " + searchFieldSepSQL +
		" || coalesce(f.data->>'code', '') || " + searchFieldSepSQL + " || coalesce(f.data->>'name', '') || " + searchFieldSepSQL +
		" || coalesce(f.data->>'design_attributes', ''))"
	designTextNumber = "(coalesce(f.id, '') || " + searchFieldSepSQL + " || coalesce(f.data->>'design_number', '') || " + searchFieldSepSQL +
		" || coalesce(f.data->>'code', ''))"
)

// attrPairMatch matches a "K:V;K:V" text column whose pair for the attribute
// (by its code or label, any case) has a value matching pattern.
func attrPairMatch(column, keys, pattern string) string {
	return fmt.Sprintf(`EXISTS (SELECT 1 FROM unnest(string_to_array(coalesce(%s, ''), ';')) p
		WHERE upper(trim(split_part(p, ':', 1))) = ANY(%s::text[]) AND trim(substr(p, strpos(p, ':') + 1)) ILIKE %s AND strpos(p, ':') > 0)`, column, keys, pattern)
}

// designCond is a condition on a design's row f. bind names a further
// argument; pat names the "%term%" pattern.
type designCond func(bind func(interface{}) string, pat string) string

// itemDesignField is a field that names an item's design, written out whole
// (its text and its JSON key) so no name is spliced into SQL.
type itemDesignField struct{ name, text, key string }

var itemDesignFields = []itemDesignField{
	{"family", "data->>'family'", "'family'"},
	{"parent_product_code", "data->>'parent_product_code'", "'parent_product_code'"},
}

// itemDesignArm matches the items whose design (by the design fields the
// role may read) satisfies cond. On a small master that is a subquery the
// planner hashes once, sharing the list query's pattern at patPH. On a big
// master the designs are found first in a query of their own (with pattern
// as its argument), at most maxDesignNumberMatches of them in rank order
// (nil: by id), and matched by containment the data GIN index answers. ""
// when no design field is readable or, on a big master, no design matches.
func itemDesignArm(schema string, hidden map[string]bool, big bool, pattern, patPH string, cond designCond, rank func(bind func(interface{}) string) string, b sqlBinder) string {
	var designFields []itemDesignField
	for _, f := range itemDesignFields {
		if !hidden[f.name] {
			designFields = append(designFields, f)
		}
	}
	if len(designFields) == 0 {
		return ""
	}
	if !big {
		refs := fmt.Sprintf(`SELECT v.x FROM %s.documents f CROSS JOIN LATERAL (VALUES (f.id), (f.data->>'code')) v(x)
			WHERE f.doctype = 'ProductFamily' AND f.deleted_at IS NULL AND v.x IS NOT NULL AND %s`, schema, cond(b.bind, patPH))
		arms := make([]string, len(designFields))
		for i, f := range designFields {
			arms[i] = f.text + " IN (" + refs + ")"
		}
		return "(" + strings.Join(arms, " OR ") + ")"
	}
	var local []interface{}
	n := 1
	lb := sqlBinder{&local, &n}
	where := cond(lb.bind, lb.bind(pattern))
	order := "f.id"
	if rank != nil {
		order = rank(lb.bind) + ", f.id"
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT f.id, COALESCE(f.data->>'code', '') FROM %s.documents f
		WHERE f.doctype = 'ProductFamily' AND f.deleted_at IS NULL AND %s ORDER BY %s LIMIT %d`,
		schema, where, order, maxDesignNumberMatches), local...)
	if err != nil {
		return "" // the item's own fields still decide
	}
	defer rows.Close()
	var arms []string
	seen := map[string]bool{}
	for rows.Next() {
		var id, code string
		if rows.Scan(&id, &code) != nil {
			continue
		}
		for _, ref := range []string{id, code} {
			if ref == "" || seen[ref] {
				continue
			}
			seen[ref] = true
			p := b.bind(ref)
			for _, f := range designFields {
				arms = append(arms, "data @> jsonb_build_object("+f.key+", "+p+"::text)")
			}
		}
	}
	if rows.Err() != nil || len(arms) == 0 {
		return ""
	}
	return "(" + strings.Join(arms, " OR ") + ")"
}

// visibleOf is fields without those the role cannot read.
func visibleOf(fields []string, hidden map[string]bool) []string {
	var out []string
	for _, f := range fields {
		if !hidden[f] {
			out = append(out, f)
		}
	}
	return out
}

// itemFieldsMatch matches the term at $termArg in the readable fields, behind
// the trigram pre-filter where the index covers them. ok is false when the
// role can read none of them.
func itemFieldsMatch(fields []string, hidden map[string]bool, term string, termArg int, b sqlBinder) (clause, prefilter string, ok bool) {
	visible := visibleOf(fields, hidden)
	if len(visible) == 0 {
		return "", "", false
	}
	clause = fieldsSearchClause(visible, termArg, b.args, b.next)
	if prefilter = masterSearchPrefilter("Item", visible, term, termArg); prefilter != "" {
		clause = "(" + prefilter + " AND " + clause + ")"
	}
	return clause, prefilter, true
}

// orClauses joins the non-empty clauses with OR; "" when there are none.
func orClauses(parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p != "" {
			keep = append(keep, p)
		}
	}
	if len(keep) == 0 {
		return ""
	}
	return "(" + strings.Join(keep, " OR ") + ")"
}

// itemSearchByClause builds the search for q_by. The list endpoint has bound
// "%term%" at $termArg; every clause refers to it (a statement whose
// argument goes unused does not run). An unknown q_by is an error.
func itemSearchByClause(tenantID, schema, mode, term string, termArg int, hidden map[string]bool, big bool, args *[]interface{}, argIndex *int) (itemSearch, error) {
	b := sqlBinder{args, argIndex}
	term = strings.TrimSpace(term)
	// Matches nothing, while still naming $termArg.
	none := itemSearch{clause: fmt.Sprintf("($%d::text IS NULL)", termArg), exact: []string{}}
	termPH := fmt.Sprintf("$%d", termArg)
	pattern := "%" + term + "%"
	switch mode {
	case "all":
		return itemSearchAllWords(schema, term, termArg, hidden, big, b), nil
	case "design":
		own, pre, ok := itemFieldsMatch([]string{"family", "parent_product_code"}, hidden, term, termArg, b)
		if !ok {
			return none, nil // the design fields are the ones the role cannot read
		}
		design := itemDesignArm(schema, hidden, big, pattern, termPH, func(_ func(interface{}) string, pat string) string {
			return designTextNumber + " ILIKE " + pat
		}, func(bind func(interface{}) string) string {
			return fmt.Sprintf("lower(f.data->>'design_number') = lower(%s) DESC", bind(term)) // the number typed in full first
		}, b)
		if design != "" {
			pre = "" // the design arm reaches rows the pre-filter does not
		}
		return itemSearch{clause: orClauses(own, design), prefilter: pre, exact: []string{}}, nil
	case "combination", "barcode", "name":
		fields := map[string][]string{"combination": {"id", "code"}, "barcode": {"barcode"}, "name": {"name"}}[mode]
		if !big {
			// Fields the trigram index does not cover: fine to scan on a
			// small master.
			fields = append(fields, map[string][]string{"barcode": {"gtin"}, "name": {"item_alias"}}[mode]...)
		}
		clause, pre, ok := itemFieldsMatch(fields, hidden, term, termArg, b)
		if !ok {
			return none, nil
		}
		// The whole term as a Combination ID or barcode comes first.
		exact := append([]string{}, visibleOf(map[string][]string{"combination": {"id", "code"}, "barcode": {"barcode"}}[mode], hidden)...)
		return itemSearch{clause: clause, prefilter: pre, exact: exact}, nil
	}
	code, isAttr := strings.CutPrefix(mode, "attr:")
	code = strings.TrimSpace(code)
	if !isAttr || !attributeCodeRE.MatchString(code) {
		return itemSearch{}, fmt.Errorf("q_by must be all, design, combination, barcode, name or attr:<attribute code>")
	}
	// The pair's key may be written as the attribute's code or its label.
	keys := []string{strings.ToUpper(code)}
	if m, err := engines.GetDesignMatrix(tenantID); err == nil {
		for _, a := range m.Attributes {
			if strings.EqualFold(a.Code, code) && a.Label != "" {
				keys = append(keys, strings.ToUpper(a.Label))
			}
		}
	}
	var arms []string
	if !hidden["variant_option_values"] {
		arms = append(arms, attrPairMatch("data->>'variant_option_values'", b.bind(pq.Array(keys)), termPH))
	}
	// An older item keeps a few attributes in fields of their own (color, size...).
	if field := strings.ToLower(strings.ReplaceAll(code, " ", "_")); !hidden[field] {
		arms = append(arms, fmt.Sprintf("coalesce(data->>%s, '') ILIKE %s", b.bind(field), termPH))
	}
	own := orClauses(arms...)
	if own == "" {
		return none, nil // the role cannot read the combination's values
	}
	pre := ""
	if big {
		// The long name carries every attribute value, so the trigram index
		// narrows a big master before each pair is read.
		if pre = masterSearchPrefilter("Item", []string{"name"}, term, termArg); pre != "" {
			own = "(" + pre + " AND " + own + ")"
		}
	}
	design := itemDesignArm(schema, hidden, big, pattern, termPH, func(bind func(interface{}) string, pat string) string {
		return attrPairMatch("f.data->>'design_attributes'", bind(pq.Array(keys)), pat)
	}, nil, b)
	if design != "" {
		pre = ""
	}
	return itemSearch{clause: orClauses(own, design), prefilter: pre, exact: []string{}}, nil
}

// itemSearchAllWords is q_by=all: each word in the item's readable fields or
// its design's. The first word reuses $termArg, so it is always referred to.
func itemSearchAllWords(schema, term string, termArg int, hidden map[string]bool, big bool, b sqlBinder) itemSearch {
	var words []string
	seen := map[string]bool{}
	for _, w := range strings.Fields(term) {
		if k := strings.ToLower(w); !seen[k] && len(words) < maxSearchWords {
			seen[k] = true
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return itemSearch{clause: fmt.Sprintf("($%d::text IS NOT NULL)", termArg)}
	}
	(*b.args)[termArg-1] = "%" + words[0] + "%"

	// Small master: every readable field, as the plain list search reads it.
	exclusion := ""
	if !big {
		var hiddenKeys []string
		for f, h := range hidden {
			if h {
				hiddenKeys = append(hiddenKeys, b.bind(f))
			}
		}
		if len(hiddenKeys) > 0 {
			exclusion = fmt.Sprintf("kv.key NOT IN (%s) AND ", strings.Join(hiddenKeys, ", "))
		}
	}
	// On a big master a word reaches at most maxDesignNumberMatches designs:
	// those that hold the most of the words come first, so "D86 gold" finds
	// D86 among a thousand gold designs.
	rankByWords := func(bind func(interface{}) string) string {
		parts := make([]string, len(words))
		for i, w := range words {
			parts[i] = fmt.Sprintf("(%s ILIKE %s)::int", designTextAll, bind("%"+w+"%"))
		}
		return "(" + strings.Join(parts, " + ") + ") DESC"
	}
	out := itemSearch{}
	var clauses []string
	for i, w := range words {
		arg := termArg
		if i > 0 {
			*b.args = append(*b.args, "%"+w+"%")
			arg = *b.next
			*b.next++
		}
		// A word the role can read no field for still names its argument.
		own := fmt.Sprintf("($%d::text IS NULL)", arg)
		if big {
			if c, pre, ok := itemFieldsMatch(masterSearchFields["Item"], hidden, w, arg, b); ok {
				own = c
				if i == 0 {
					out.prefilter = pre
				}
			}
		} else {
			own = fmt.Sprintf("EXISTS (SELECT 1 FROM jsonb_each_text(data) kv WHERE %skv.value ILIKE $%d)", exclusion, arg)
		}
		design := itemDesignArm(schema, hidden, big, "%"+w+"%", fmt.Sprintf("$%d", arg), func(_ func(interface{}) string, pat string) string {
			return designTextAll + " ILIKE " + pat
		}, rankByWords, b)
		if design != "" && i == 0 {
			out.prefilter = "" // the design arm reaches rows the pre-filter does not
		}
		clauses = append(clauses, orClauses(own, design))
	}
	out.clause = "(" + strings.Join(clauses, " AND ") + ")"
	return out
}

// handleItemSearchBy lists what an item search can be narrowed to: the fixed
// fields, then each product attribute in the org's order (363.4).
func handleItemSearchBy(w http.ResponseWriter, r *http.Request) {
	if !requireDocPermission(w, r, "Item", "read", "You do not have permission to view items") {
		return
	}
	type choice struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}
	out := []choice{{"all", "All"}, {"design", "Design No"}, {"combination", "Combination ID"}, {"barcode", "Barcode"}, {"name", "Name"}}
	if m, err := engines.GetDesignMatrix(r.Header.Get("Resolved-Tenant-ID")); err == nil {
		for _, a := range m.Attributes {
			if attributeCodeRE.MatchString(a.Code) {
				out = append(out, choice{"attr:" + a.Code, a.Label})
			}
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// handleDescribeItems is each item's Design No, Combination ID and barcode
// (363.1), keyed by the id or code asked for. A field the role cannot read is
// left blank.
func handleDescribeItems(w http.ResponseWriter, r *http.Request) {
	if !requireDocPermission(w, r, "Item", "read", "You do not have permission to view items") {
		return
	}
	var skus []string
	seen := map[string]bool{}
	for _, s := range strings.Split(r.URL.Query().Get("skus"), ",") {
		if s = strings.TrimSpace(s); s != "" && !seen[s] {
			seen[s] = true
			skus = append(skus, s)
		}
	}
	if len(skus) == 0 || len(skus) > engines.MaxDescribeItems {
		writeAPIErrorGeneric(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("'skus' takes 1 to %d items", engines.MaxDescribeItems))
		return
	}
	tenantID := r.Header.Get("Resolved-Tenant-ID")
	items, err := engines.DescribeItems(tenantID, skus)
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	hiddenFields, err := engines.HiddenFieldsForRole(tenantID, r.Header.Get("Resolved-Role"), "Item")
	if err != nil {
		writeAPIErrorGeneric(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	hidden := map[string]bool{}
	for _, f := range hiddenFields {
		hidden[f] = true
	}
	for k, it := range items {
		if hidden["code"] {
			it.Code = k
		}
		if hidden["barcode"] {
			it.Barcode = ""
		}
		if hidden["name"] {
			it.Name = ""
		}
		if hidden["family"] && hidden["parent_product_code"] {
			it.DesignNo = ""
		}
		// 375.1: an attribute goes when the role may not see the combination's
		// values, or that attribute's own field (an older item's "color").
		kept := it.Attrs[:0:0]
		for _, a := range it.Attrs {
			if !hidden["variant_option_values"] && !hidden[strings.ToLower(a.Code)] && !hidden[a.Code] {
				kept = append(kept, a)
			}
		}
		it.Attrs = kept
		items[k] = it
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(items)
}
