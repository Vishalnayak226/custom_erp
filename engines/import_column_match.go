package engines

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"wholeops_erp/db"
)

// Item 419.2 (ask 419, smart migration): a file's columns are recognised
// instead of having to be the record's field names. Each column is scored
// against every field of the record type, from these, best first:
//
//	97  the same column in an earlier import of this record type the user
//	    confirmed (a column left out then is left out again)
//	100 the header is the field name exactly ("item_name")
//	96  a name other systems export for this record type ("Item Name" is an
//	    Item's name, not its item_name link)
//	95  the field's label; 93 the field name written another way
//	90  a name other systems export for that field ("GSTIN/UIN", "Mobile No")
//	≤75 a similar name, or cells that look like one kind of value (GSTIN,
//	    PAN, IFSC, email, web address, phone, PIN code, date)
//
// A name match whose cells contradict it (a "GSTIN" column of names) loses
// 35. A column takes a field another column scored higher for only as a
// candidate. Below ImportColumnSureAt a column waits for the user's pick:
// nothing is guessed silently. What the user confirms is kept on the staged
// batch (ImportBatchData.Columns) and applied by transformImportRowWith, and it
// is the "used last time" answer for the next file of the same record type -
// no profile table. A file staged without a column map is read as before.

// ImportColumnSureAt is the confidence at and above which a column counts as
// recognised.
const ImportColumnSureAt = 80

// importDetectRows is how many data rows recognition reads.
const importDetectRows = 500

// ImportDetectMaxBytes is the most of a file recognition reads: its header row
// and enough rows to see what the columns hold.
const ImportDetectMaxBytes = 512 << 10

// ImportColumnPick is one column as the user confirmed it: the file's header
// (lower-cased and trimmed, as ImportBatchData.Headers holds it), the field it
// fills - "" leaves the column out - and its reader (ImportReader*). Options
// are a Select field's options for the option reader, filled by the server.
type ImportColumnPick struct {
	Header  string   `json:"header"`
	Field   string   `json:"field"`
	Reader  string   `json:"reader,omitempty"`
	Options []string `json:"options,omitempty"`
}

// ImportColumnCandidate is a field a column may fill, and why.
type ImportColumnCandidate struct {
	Field      string `json:"field"`
	Label      string `json:"label"`
	Type       string `json:"type,omitempty"`
	Confidence int    `json:"confidence,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Mandatory  bool   `json:"mandatory,omitempty"` // in ImportColumnReport.Fields: a column must fill it
}

// ImportColumnGuess is one column as recognised.
type ImportColumnGuess struct {
	Header     string                  `json:"header"` // as the file writes it
	Key        string                  `json:"key"`    // ImportColumnPick.Header
	Field      string                  `json:"field"`
	Label      string                  `json:"label"`
	Reader     string                  `json:"reader,omitempty"`
	Confidence int                     `json:"confidence"`
	Reason     string                  `json:"reason"`
	Note       string                  `json:"note,omitempty"` // something to check, such as a date that reads both ways
	NeedsPick  bool                    `json:"needs_pick"`
	Candidates []ImportColumnCandidate `json:"candidates,omitempty"`
	Examples   []string                `json:"examples,omitempty"`
}

// ImportColumnReport is a file's columns as recognised for one record type.
type ImportColumnReport struct {
	Doctype   string                  `json:"doctype"`
	Columns   []ImportColumnGuess     `json:"columns"`
	Missing   []string                `json:"missing"` // mandatory fields no recognised column fills
	NeedsPick int                     `json:"needs_pick"`
	Rows      int                     `json:"rows"` // data rows read
	AsIs      bool                    `json:"as_is"`
	Fields    []ImportColumnCandidate `json:"fields"`
	Readers   map[string]string       `json:"readers"`
	ReaderFor map[string]string       `json:"reader_for"` // reader -> the field type it reads
}

// importHeaderWords is a header as lower-case words: punctuation is a word
// break and a bracketed unit or note ("Rate (Rs.)") is dropped.
func importHeaderWords(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	if i := strings.IndexAny(s, "(["); i > 0 {
		s = s[:i]
	}
	return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// importHeaderCompact is a header with every break removed, so "Item Name",
// "item_name", "ItemName" and "ITEM-NAME" are the same key.
func importHeaderCompact(s string) string { return strings.Join(importHeaderWords(s), "") }

// importDoctypeAliases are the names exports give a record type's own fields,
// where the generic meaning would be wrong ("Category Name" in an Item file is
// its category, in a Category file its name).
var importDoctypeAliases = compactAliasMap(map[string]map[string][]string{
	"Item": {
		"name":              {"item name", "product name", "item", "product", "stock item", "stock item name", "name of item", "title", "particulars", "product title"},
		"code":              {"item code", "product code", "sku", "variant sku", "part no", "part number", "article no", "article number", "style code", "style no", "stock item code", "item id", "product id"},
		"category":          {"category name", "item group", "stock group", "group", "product category", "under", "item category"},
		"uom":               {"unit", "units", "base unit", "unit of measure", "unit of measurement", "primary unit", "uom name"},
		"purchase_unit":     {"purchase uom", "alternate unit", "buying unit"},
		"sale_price":        {"selling price", "sales price", "rate", "price", "sp", "sales rate", "selling rate", "variant price"},
		"standard_cost":     {"cost", "cost price", "purchase price", "purchase rate", "landing cost", "landed cost", "cp", "buying price"},
		"mrp":               {"m r p", "maximum retail price", "retail price", "list price"},
		"hsn_code":          {"hsn", "hsn sac", "hsn sac code", "sac", "sac code", "hsn no", "hsn number"},
		"gst_rate":          {"gst", "gst percent", "gst percentage", "tax rate", "tax", "igst rate", "igst", "rate of tax", "gst slab"},
		"barcode":           {"bar code", "ean", "upc", "ean code", "barcode no", "variant barcode"},
		"default_vendor":    {"vendor", "supplier", "preferred vendor", "default supplier", "preferred supplier"},
		"weight":            {"net weight", "weight kg", "variant grams"},
		"country_of_origin": {"origin", "made in"},
	},
	"Customer": {
		"name":           {"customer name", "customer", "party name", "party", "ledger name", "name of party", "client name", "client", "buyer name", "buyer", "debtor", "debtor name", "account name", "full name"},
		"code":           {"customer code", "customer id", "party code", "ledger code", "client code", "account code", "customer no", "customer number"},
		"customer_group": {"group", "under", "customer category", "category"},
	},
	"Vendor": {
		"name":                {"vendor name", "vendor", "supplier name", "supplier", "party name", "party", "ledger name", "name of party", "creditor", "creditor name", "account name"},
		"code":                {"vendor code", "vendor id", "supplier code", "supplier id", "party code", "ledger code", "account code"},
		"bank_account_number": {"account no", "bank account", "bank account no", "a c no", "account number", "bank a c no"},
		"vendor_group":        {"group", "supplier group", "under"},
		"msme":                {"msme registered", "udyam", "msme status"},
	},
	"Location": {
		"name": {"location name", "store name", "branch name", "warehouse name", "godown", "godown name", "store", "branch"},
		"code": {"location code", "store code", "branch code", "warehouse code", "godown code", "store id"},
	},
	"Category": {
		"name":   {"category name", "group name", "stock group", "category", "group"},
		"code":   {"category code", "group code"},
		"parent": {"parent category", "parent group", "under"},
	},
	"Brand": {
		"name": {"brand name", "brand", "make"},
		"code": {"brand code"},
	},
	"UOM": {
		"code":        {"unit", "uom", "unit name", "symbol", "unit symbol"},
		"description": {"formal name", "unit description", "name"},
	},
	"HSNCode": {
		"hsn":      {"hsn code", "hsn sac", "hsn sac code", "sac", "hsn no"},
		"gst_rate": {"gst", "gst percent", "tax rate", "igst rate", "rate"},
	},
	"Employee": {
		"name": {"employee name", "emp name", "staff name", "full name"},
		"code": {"employee code", "emp code", "employee id", "emp id", "staff code", "staff id"},
	},
})

// importColumnAliases are names exports give a field in any record type. A
// name may point at several fields; the first the record type has wins.
var importColumnAliases = func() map[string][]string {
	src := []struct {
		fields []string
		names  []string
	}{
		{[]string{"gstin"}, []string{"gst no", "gst number", "gstin uin", "gstin no", "gst in", "gst registration no", "gst reg no", "gstin number", "gst id"}},
		{[]string{"pan"}, []string{"pan no", "pan number", "it pan", "income tax pan", "pan card"}},
		{[]string{"email", "contact_email"}, []string{"email id", "e mail", "mail id", "email address", "mail"}},
		{[]string{"phone", "contact_phone", "customer_phone"}, []string{"mobile", "mobile no", "mobile number", "phone no", "phone number", "contact no", "contact number", "telephone", "telephone no", "tel", "whatsapp", "whatsapp no", "cell", "cell no"}},
		{[]string{"address", "shipping_address"}, []string{"address 1", "address line 1", "billing address", "street", "street address", "addr"}},
		{[]string{"address_line2", "shipping_address_line2"}, []string{"address 2", "address line 2", "landmark", "area"}},
		{[]string{"city", "shipping_city"}, []string{"town", "city name"}},
		{[]string{"state", "shipping_state"}, []string{"state name", "province"}},
		{[]string{"pincode", "shipping_pincode"}, []string{"pin", "pin code", "zip", "zip code", "postal code", "postcode", "post code"}},
		{[]string{"bank_ifsc"}, []string{"ifsc", "ifsc code", "bank ifsc code"}},
		{[]string{"date_of_birth"}, []string{"dob", "birth date", "birthday", "d o b"}},
		{[]string{"date_of_anniversary"}, []string{"anniversary", "anniversary date", "marriage anniversary"}},
		{[]string{"gender"}, []string{"sex"}},
		{[]string{"loyalty_points"}, []string{"points", "reward points", "loyalty balance", "points balance"}},
		{[]string{"barcode"}, []string{"bar code", "ean", "upc"}},
		{[]string{"credit_limit"}, []string{"credit amount", "credit limit amount"}},
	}
	out := map[string][]string{}
	for _, s := range src {
		for _, n := range s.names {
			k := importHeaderCompact(n)
			out[k] = append(out[k], s.fields...)
		}
	}
	return out
}()

func compactAliasMap(in map[string]map[string][]string) map[string]map[string]string {
	out := make(map[string]map[string]string, len(in))
	for dt, fields := range in {
		m := map[string]string{}
		for field, names := range fields {
			for _, n := range names {
				m[importHeaderCompact(n)] = field
			}
		}
		out[dt] = m
	}
	return out
}

// importFieldKind is the kind of value a field holds, for checking a column's
// cells against it: a format key (gstin, pan, ifsc, email, pincode, url,
// phone), "date", "number", "check", or "" when any text fits.
func importFieldKind(f FieldMeta) string {
	switch f.Fieldtype {
	case "Date":
		return "date"
	case "Number":
		return "number"
	case "Check":
		return "check"
	case "Data":
		if spec, ok := DetectFieldFormat(f.Fieldname); ok {
			return spec.Key
		}
	}
	return ""
}

// importCellFits reports whether one non-empty cell looks like kind.
func importCellFits(kind, v string) bool {
	up := strings.ToUpper(v)
	switch kind {
	case "gstin":
		return gstinPattern.MatchString(up)
	case "pan":
		return panPattern.MatchString(up)
	case "ifsc":
		return ifscPattern.MatchString(up)
	case "email":
		return emailPattern.MatchString(v)
	case "pincode":
		return pincodePattern.MatchString(v)
	case "url":
		return urlPattern.MatchString(v)
	case "phone":
		if phoneLetterPattern.MatchString(v) {
			return false
		}
		d := 0
		for _, r := range v {
			if r >= '0' && r <= '9' {
				d++
			}
		}
		return d >= 10 && d <= 13
	case "date":
		if _, err := ParseDateInOrder(v, DateOrderDMY); err == nil {
			return true
		}
		_, err := ParseDateInOrder(v, DateOrderMDY)
		return err == nil
	case "number":
		_, ok := readImportAmount(v)
		return ok
	case "check":
		_, ok := readImportYesNo(v)
		return ok
	}
	return true
}

// importFitShare is the share of cells that look like kind.
func importFitShare(kind string, cells []string) float64 {
	if len(cells) == 0 {
		return 0
	}
	n := 0
	for _, c := range cells {
		if importCellFits(kind, c) {
			n++
		}
	}
	return float64(n) / float64(len(cells))
}

// importSniffKinds are the kinds a column with no name match is tried
// against, most telling first, with the confidence a single field gets.
var importSniffKinds = []struct {
	kind string
	conf int
}{{"gstin", 88}, {"email", 86}, {"pan", 85}, {"ifsc", 85}, {"url", 80}, {"phone", 80}, {"pincode", 72}, {"date", 72}}

var importKindLabels = map[string]string{
	"gstin": "GSTINs", "email": "email addresses", "pan": "PANs", "ifsc": "IFSC codes", "url": "web addresses",
	"phone": "phone numbers", "pincode": "PIN codes", "date": "dates", "number": "numbers", "check": "yes / no",
}

type importPriorPick struct{ field, reader, batch string }

// importPriorPicks is how the user confirmed each column header in the latest
// staged imports of this record type: the most recent answer for a header wins.
func importPriorPicks(tenantID, doctype string) map[string]importPriorPick {
	out := map[string]importPriorPick{}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return out
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, data->'columns' FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL
		AND data->>'doctype_name' = $2 AND status <> 'Rejected' AND jsonb_typeof(data->'columns') = 'array'
		ORDER BY created_at DESC LIMIT 20`, schema), ImportBatchDoctype, doctype)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		if rows.Scan(&id, &raw) != nil {
			continue
		}
		var picks []ImportColumnPick
		if json.Unmarshal(raw, &picks) != nil {
			continue
		}
		for _, p := range picks {
			if _, seen := out[p.Header]; !seen && p.Header != "" {
				out[p.Header] = importPriorPick{field: p.Field, reader: p.Reader, batch: id}
			}
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("importPriorPicks: rows: %v", err)
	}
	return out
}

// importColumnCandidates scores every field one column may fill, best first.
func importColumnCandidates(doctype string, fields []FieldMeta, byName map[string]FieldMeta, header string, cells []string) []ImportColumnCandidate {
	key := strings.TrimSpace(strings.ToLower(header))
	compact := importHeaderCompact(header)
	best := map[string]ImportColumnCandidate{}
	fromName := map[string]bool{}
	add := func(field string, conf int, reason string, name bool) {
		f, ok := byName[field]
		if !ok {
			return
		}
		if c, seen := best[field]; seen && c.Confidence >= conf {
			return
		}
		best[field] = ImportColumnCandidate{Field: field, Label: f.Label, Type: f.Fieldtype, Confidence: conf, Reason: reason}
		fromName[field] = name
	}
	if compact != "" {
		for _, f := range fields {
			switch {
			case key == strings.ToLower(f.Fieldname):
				add(f.Fieldname, 100, "field name", true)
			case f.Label != "" && compact == importHeaderCompact(f.Label):
				add(f.Fieldname, 95, "field label", true)
			case compact == importHeaderCompact(f.Fieldname):
				add(f.Fieldname, 93, "field name", true)
			}
		}
		if field, ok := importDoctypeAliases[doctype][compact]; ok {
			add(field, 96, "name other systems use", true)
		}
		first := true
		for _, field := range importColumnAliases[compact] {
			if _, ok := byName[field]; !ok {
				continue
			}
			if first {
				add(field, 90, "name other systems use", true)
				first = false
			} else {
				add(field, 70, "name other systems use", true)
			}
		}
	}
	// A similar name: shared words with a field's label or name.
	if len(best) == 0 && compact != "" {
		hw := importHeaderWords(header)
		for _, f := range fields {
			for _, name := range []string{f.Label, f.Fieldname} {
				if j := importWordOverlap(hw, importHeaderWords(name)); j >= 0.5 {
					add(f.Fieldname, 50+int(25*j), "similar name", true)
				}
			}
		}
	}
	// Nothing in the name: what the cells hold.
	if len(best) == 0 && len(cells) > 0 {
		for _, s := range importSniffKinds {
			if importFitShare(s.kind, cells) < 0.8 {
				continue
			}
			var match []FieldMeta
			for _, f := range fields {
				if importFieldKind(f) == s.kind {
					match = append(match, f)
				}
			}
			for _, f := range match {
				conf := s.conf
				if len(match) > 1 {
					conf -= 20
				}
				add(f.Fieldname, conf, "cells look like "+importKindLabels[s.kind], false)
			}
			if len(match) > 0 {
				break
			}
		}
	}
	// A name match its cells contradict.
	for field, c := range best {
		kind := importFieldKind(byName[field])
		if !fromName[field] || kind == "" || len(cells) < 3 || importFitShare(kind, cells) >= 0.5 {
			continue
		}
		c.Confidence -= 35
		c.Reason += "; cells are not " + importKindLabels[kind]
		best[field] = c
	}
	out := make([]ImportColumnCandidate, 0, len(best))
	for _, c := range best {
		out = append(out, c)
	}
	order := map[string]int{}
	for i, f := range fields {
		order[f.Fieldname] = i
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence > out[j].Confidence
		}
		return order[out[i].Field] < order[out[j].Field]
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// importWordOverlap is the share of words two names have in common (Jaccard),
// counting only words of three letters or more.
func importWordOverlap(a, b []string) float64 {
	set := map[string]int{}
	for _, w := range a {
		if len(w) >= 3 {
			set[w] |= 1
		}
	}
	for _, w := range b {
		if len(w) >= 3 {
			set[w] |= 2
		}
	}
	both := 0
	for _, v := range set {
		if v == 3 {
			both++
		}
	}
	if len(set) == 0 {
		return 0
	}
	return float64(both) / float64(len(set))
}

// importChooseReader is how a column's cells must be read to fill f, and a
// note when the user should check it.
func importChooseReader(f FieldMeta, cells []string, clientOrder, prior string) (string, string) {
	switch f.Fieldtype {
	case "Number":
		plain, readable, cr := true, 0, false
		for _, c := range cells {
			if !isPlainNumber(c) {
				plain = false
			}
			if _, ok := readImportAmount(c); ok {
				readable++
			}
			if strings.HasSuffix(strings.ToLower(strings.TrimRight(c, ". ")), "cr") {
				cr = true
			}
		}
		if plain || readable == 0 {
			return "", ""
		}
		if cr {
			return ImportReaderAmount, "Cr reads as minus"
		}
		return ImportReaderAmount, ""
	case "Date":
		dayFirst, monthFirst, ambiguous := importDateEvidence(cells)
		byOrder := map[string]string{DateOrderDMY: ImportReaderDateDMY, DateOrderMDY: ImportReaderDateMDY, DateOrderYMD: ImportReaderDateYMD}
		switch {
		case dayFirst && monthFirst:
			return byOrder[clientOrder], "dates are mixed: some day first, some month first"
		case dayFirst:
			return ImportReaderDateDMY, ""
		case monthFirst:
			return ImportReaderDateMDY, ""
		case ambiguous != "":
			if importReaderDateOrder[prior] != "" {
				return prior, ""
			}
			r := byOrder[clientOrder]
			if r == ImportReaderDateYMD {
				r = ImportReaderDateDMY
			}
			iso, _ := ParseDateInOrder(ambiguous, importReaderDateOrder[r])
			return r, fmt.Sprintf("%s reads as %s - check the order", ambiguous, iso)
		}
		return "", ""
	case "Check":
		need := false
		for _, c := range cells {
			if _, ok := readImportYesNo(c); !ok {
				return "", ""
			}
			if c != "true" && c != "false" {
				need = true
			}
		}
		if need {
			return ImportReaderYesNo, ""
		}
	case "Select":
		opts := importSelectOptions(f.Options)
		exact := map[string]bool{}
		for _, o := range opts {
			exact[o] = true
		}
		for _, c := range cells {
			if !exact[c] {
				if _, ok := readImportOption(c, opts); ok {
					return ImportReaderOption, ""
				}
			}
		}
	}
	return "", ""
}

// importWithIDField adds the record ID to a record type's fields when its
// meta does not list it. A file that carries our own IDs updates those
// records (the "id" column of an export), so the map must be able to keep it.
func importWithIDField(fields []FieldMeta) []FieldMeta {
	for _, f := range fields {
		if f.Fieldname == "id" {
			return fields
		}
	}
	return append(append([]FieldMeta(nil), fields...), FieldMeta{Fieldname: "id", Label: "Record ID", Fieldtype: "Data"})
}

// MatchImportColumns recognises each column of a file for doctype, from its
// header row and some of its data rows.
func MatchImportColumns(tenantID, doctype string, header []string, rows [][]string) (*ImportColumnReport, error) {
	doctype = strings.TrimSpace(doctype)
	if doctype == "" || doctype == ImportBatchDoctype {
		return nil, importBatchErr("DATAIM-0481", "choose the record type to import")
	}
	fields, err := GetDocTypeMeta(tenantID, doctype)
	if err != nil {
		return nil, err
	}
	if len(fields) == 0 {
		return nil, importBatchErr("DATAIM-0481", "%s is not a record type that can be imported", doctype)
	}
	fields = importWithIDField(fields)
	byName := make(map[string]FieldMeta, len(fields))
	rep := &ImportColumnReport{Doctype: doctype, Rows: len(rows), Readers: ImportReaderLabels, ReaderFor: importReaderFieldtype}
	for _, f := range fields {
		byName[f.Fieldname] = f
		rep.Fields = append(rep.Fields, ImportColumnCandidate{Field: f.Fieldname, Label: f.Label, Type: f.Fieldtype,
			Mandatory: f.Mandatory && f.Fieldname != "id" && f.Fieldname != "status"}) // as missingMandatoryColumns
	}
	prior := importPriorPicks(tenantID, doctype)
	clientOrder := ClientDateOrder(tenantID)

	type col struct {
		i     int
		g     ImportColumnGuess
		cells []string
	}
	cols := make([]*col, len(header))
	for i, h := range header {
		c := &col{i: i, g: ImportColumnGuess{Header: strings.TrimSpace(h), Key: strings.TrimSpace(strings.ToLower(h))}}
		seen := map[string]bool{}
		for _, r := range rows {
			if i < len(r) {
				if v := strings.TrimSpace(r[i]); v != "" {
					c.cells = append(c.cells, v)
					if !seen[v] && len(c.g.Examples) < 3 {
						seen[v] = true
						c.g.Examples = append(c.g.Examples, importTruncate(v, 40))
					}
				}
			}
		}
		c.g.Candidates = importColumnCandidates(doctype, fields, byName, h, c.cells)
		if p, ok := prior[c.g.Key]; ok && (p.field == "" || byName[p.field].Fieldname != "") {
			reason := "as in your import " + p.batch
			if p.field == "" {
				reason = "left out in your import " + p.batch
			}
			pc := ImportColumnCandidate{Field: p.field, Label: byName[p.field].Label, Type: byName[p.field].Fieldtype, Confidence: 97, Reason: reason}
			rest := []ImportColumnCandidate{pc}
			for _, x := range c.g.Candidates {
				if x.Field != p.field {
					rest = append(rest, x)
				}
			}
			c.g.Candidates = rest
		}
		cols[i] = c
	}

	// The best-scored columns take their field first.
	byConf := append([]*col(nil), cols...)
	top := func(c *col) int {
		if len(c.g.Candidates) == 0 {
			return 0
		}
		return c.g.Candidates[0].Confidence
	}
	sort.SliceStable(byConf, func(a, b int) bool { return top(byConf[a]) > top(byConf[b]) })
	taken := map[string]string{}
	for _, c := range byConf {
		if len(c.g.Candidates) == 0 {
			c.g.Reason = "no field matches - left out"
			continue
		}
		first := c.g.Candidates[0]
		if first.Field == "" { // left out last time
			c.g.Confidence, c.g.Reason = first.Confidence, first.Reason
			c.g.Candidates = c.g.Candidates[1:]
			continue
		}
		for _, x := range c.g.Candidates {
			if x.Field == "" {
				continue
			}
			if by, ok := taken[x.Field]; ok {
				if x.Field == first.Field {
					c.g.Reason = fmt.Sprintf("%s is filled by column %q", x.Label, by)
				}
				continue
			}
			c.g.Field, c.g.Label, c.g.Confidence = x.Field, x.Label, x.Confidence
			if x.Field != first.Field {
				if c.g.Confidence > ImportColumnSureAt-10 {
					c.g.Confidence = ImportColumnSureAt - 10
				}
			} else {
				c.g.Reason = x.Reason
			}
			break
		}
		if c.g.Field == "" {
			continue
		}
		taken[c.g.Field] = c.g.Header
		c.g.NeedsPick = c.g.Confidence < ImportColumnSureAt
		c.g.Reader, c.g.Note = importChooseReader(byName[c.g.Field], c.cells, clientOrder, prior[c.g.Key].reader)
	}

	rep.AsIs = true
	var sure []string
	for _, c := range cols {
		rep.Columns = append(rep.Columns, c.g)
		if c.g.NeedsPick {
			rep.NeedsPick++
		} else if c.g.Field != "" {
			sure = append(sure, c.g.Field)
		}
		if c.g.Field != c.g.Key || c.g.Reader != "" || c.g.NeedsPick {
			rep.AsIs = false
		}
	}
	rep.Missing = missingMandatoryColumns(tenantID, doctype, sure)
	if rep.Missing == nil {
		rep.Missing = []string{}
	}
	return rep, nil
}

// DetectImportColumnsFromHead recognises the columns of a CSV from its first
// bytes - the screen sends at most a few hundred KB, so a file of any size is
// recognised before it is uploaded. A row cut short at the end is read as it
// is; it only feeds the examples.
func DetectImportColumnsFromHead(ctx context.Context, tenantID, doctype string, head []byte) (*ImportColumnReport, error) {
	if len(head) >= 2 && ((head[0] == 0xFF && head[1] == 0xFE) || (head[0] == 0xFE && head[1] == 0xFF)) {
		if len(head)%2 != 0 {
			head = head[:len(head)-1]
		}
	} else {
		// A cut through a character: drop its first bytes so the rest stays UTF-8.
		for i := 0; i < 3 && len(head) > 0 && !utf8.Valid(head); i++ {
			head = head[:len(head)-1]
		}
	}
	text, _, err := normalizeImportEncoding(head)
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(text))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var recs [][]string
	for len(recs) <= importDetectRows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(recs) >= 2 {
				break
			}
			return nil, &ValidationError{Code: "DATAIM-0163", Message: fmt.Sprintf("the file could not be read as CSV: %v", err)}
		}
		recs = append(recs, rec)
	}
	if len(recs) < 2 {
		return nil, &ValidationError{Code: "DATAIM-0163", Message: "CSV is empty or missing data rows"}
	}
	return MatchImportColumns(tenantID, doctype, recs[0], recs[1:])
}

// ParseImportColumnPicks reads the column map a stage request carries: a JSON
// list of ImportColumnPick. Blank is no map.
func ParseImportColumnPicks(raw string) ([]ImportColumnPick, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var picks []ImportColumnPick
	if err := json.Unmarshal([]byte(raw), &picks); err != nil {
		return nil, importBatchErr("DATAIM-0492", "the column map could not be read")
	}
	return picks, nil
}

// normalizeImportColumnPicks checks a confirmed column map against the file's
// headers and the record type, and returns one pick per header in the file's
// order (a header with no pick is left out), so transformImportRowWith can
// read a row by position. Options of the option reader come from the field.
func normalizeImportColumnPicks(fields []FieldMeta, headers []string, picks []ImportColumnPick) ([]ImportColumnPick, error) {
	if len(picks) == 0 {
		return nil, nil
	}
	byName := make(map[string]FieldMeta, len(fields))
	for _, f := range importWithIDField(fields) {
		byName[f.Fieldname] = f
	}
	byHeader := map[string]ImportColumnPick{}
	for _, p := range picks {
		p.Header = strings.TrimSpace(strings.ToLower(p.Header))
		byHeader[p.Header] = p
	}
	seen := map[string]bool{}
	used := map[string]string{}
	out := make([]ImportColumnPick, 0, len(headers))
	for _, h := range headers {
		if seen[h] {
			return nil, importBatchErr("DATAIM-0492", "the file has two columns named %q - rename one", h)
		}
		seen[h] = true
		p, ok := byHeader[h]
		if !ok {
			out = append(out, ImportColumnPick{Header: h})
			continue
		}
		delete(byHeader, h)
		p.Field, p.Reader, p.Options = strings.TrimSpace(p.Field), strings.TrimSpace(p.Reader), nil
		if p.Field == "" {
			p.Reader = ""
			out = append(out, p)
			continue
		}
		f, ok := byName[p.Field]
		if !ok {
			return nil, importBatchErr("DATAIM-0492", "column %q: there is no field %q", h, p.Field)
		}
		if by, dup := used[p.Field]; dup {
			return nil, importBatchErr("DATAIM-0492", "columns %q and %q both fill %s - leave one out", by, h, f.Label)
		}
		used[p.Field] = h
		if p.Reader != "" {
			if importReaderFieldtype[p.Reader] != f.Fieldtype {
				return nil, importBatchErr("DATAIM-0492", "column %q: %s cannot be read as %q", h, f.Label, p.Reader)
			}
			if p.Reader == ImportReaderOption {
				p.Options = importSelectOptions(f.Options)
			}
		}
		out = append(out, p)
	}
	for h := range byHeader {
		return nil, importBatchErr("DATAIM-0492", "the file has no column %q", h)
	}
	// A map that reads every column as its header says is no map: the batch
	// is staged exactly as before 419.2.
	asIs := true
	for _, p := range out {
		_, isField := byName[p.Header]
		if !(p.Field == p.Header && p.Reader == "") && !(p.Field == "" && !isField) {
			asIs = false
			break
		}
	}
	if asIs {
		return nil, nil
	}
	return out, nil
}

// importFilledFields is the fields a file fills: its headers, or under a
// column map the fields the map gives its columns.
func importFilledFields(headers []string, cols []ImportColumnPick) []string {
	if len(cols) == 0 {
		return headers
	}
	var out []string
	for _, p := range cols {
		if p.Field != "" {
			out = append(out, p.Field)
		}
	}
	return out
}

// importSameColumns refuses to hand back a batch the same file already made
// when the user confirmed other columns for it this time: the rows staged
// there were read the other way. No map asked for is the old flow - the batch
// comes back as it is.
func importSameColumns(fields []FieldMeta, b *ImportBatchData, picks []ImportColumnPick) error {
	if picks == nil {
		return nil
	}
	cols, err := normalizeImportColumnPicks(fields, b.Headers, picks)
	if err != nil {
		return err
	}
	if !importColumnsEqual(b.Columns, cols) {
		return importBatchErr("DATAIM-0493", "this file is already staged as %s with other columns - discard that batch, then stage the file again", b.ID)
	}
	return nil
}

// importColumnsEqual reports whether two column maps are the same.
func importColumnsEqual(a, b []ImportColumnPick) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Header != b[i].Header || a[i].Field != b[i].Field || a[i].Reader != b[i].Reader {
			return false
		}
	}
	return true
}

// transformImportRowWith is transformImportRow under a confirmed column map
// (419.2): each cell goes to its column's field, read by its reader; a column
// left out is dropped. With no map it is transformImportRow.
func transformImportRowWith(headers []string, raw []string, cols []ImportColumnPick) map[string]interface{} {
	if len(cols) == 0 {
		return transformImportRow(headers, raw)
	}
	out := make(map[string]interface{}, len(cols))
	for i, v := range raw {
		if i >= len(headers) || i >= len(cols) {
			break
		}
		p := cols[i]
		if p.Field == "" || p.Header != headers[i] {
			continue
		}
		out[p.Field] = sanitizeCSVCell(readImportCell(p, strings.TrimSpace(v)))
	}
	return out
}
