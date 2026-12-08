package engines

// 419.4-419.6 Smart migration: a client's exports from the system they are
// leaving (an Excel workbook, CSVs, a Tally XML, or a zip of them) are read,
// each table is recognised as a record type with its columns matched, the
// masters they name that do not exist yet are listed, and on the owner's
// confirm the masters are made and each table is loaded as a staged import
// batch (validate, preview, approve, commit, reconcile) in load order. The
// report from detection is the one preview of the whole move; each batch
// keeps its own preview, failed rows and reconcile as any staged import does.
// History (opening stock, balances, past documents) is not loaded: that is
// history mode, 419.8.

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"wholeops_erp/db"
)

// MigrationRunKind is the ImportJob kind a migration run is kept as.
const MigrationRunKind = "Migration"

const (
	// MigrationMaxBytes is the most one upload may hold, every file together.
	MigrationMaxBytes   = 10 << 20
	migrationMaxTables  = 40
	migrationSampleRows = 200
	migrationMaxLevels  = 10
	migrationWeakScore  = 30
	migrationLease      = 2 * time.Minute
)

// Migration run statuses.
const (
	MigrationDetected = "Detected"
	MigrationLoading  = "Loading"
	MigrationWaiting  = "Waiting approval"
	MigrationDone     = "Done"
	MigrationFailed   = "Failed"
)

const uploadMigration UploadKind = "file to migrate (.xlsx, .csv, .xml, or a .zip of them)"

// MigrationDoctypes are the record types a migration loads, in load order:
// a master comes before the records that name it.
var MigrationDoctypes = []string{"Location", "UOM", "HSNCode", "Category", "ProductType", "Brand", "Vendor", "Customer", "Employee", "Item"}

var migrationTypeLabels = map[string]string{
	"Location": "Locations", "UOM": "Units", "HSNCode": "HSN codes", "Category": "Categories",
	"ProductType": "Product types", "Brand": "Brands", "Vendor": "Vendors", "Customer": "Customers",
	"Employee": "Employees", "Item": "Items",
}

// migrationRefs: a record type's fields that name a master, and that master.
var migrationRefs = map[string]map[string]string{
	"Item":     {"category": "Category", "product_type": "ProductType", "uom": "UOM", "purchase_unit": "UOM", "hsn_code": "HSNCode"},
	"Category": {"parent": "Category"},
	"Location": {"parent": "Location"},
}

// migrationNameHints: words in a file or sheet name that point at a record type.
var migrationNameHints = map[string][]string{
	"Location": {"location", "godown", "warehouse", "store", "branch"}, "UOM": {"unit", "uom"},
	"HSNCode": {"hsn", "sac"}, "Category": {"category", "categories", "stockgroup", "itemgroup", "group"},
	"ProductType": {"producttype", "itemtype"}, "Brand": {"brand", "make"},
	"Vendor": {"vendor", "supplier", "creditor"}, "Customer": {"customer", "client", "debtor"},
	"Employee": {"employee", "staff", "salesman"}, "Item": {"item", "product", "stock", "sku", "inventory"},
}

// migrationGroupColumns are the headers a ledger or contact list sorts its
// rows into groups by: creditors are vendors, debtors are customers.
var migrationGroupColumns = map[string]bool{"under": true, "group": true, "parent": true, "contacttype": true,
	"type": true, "accountgroup": true, "partygroup": true, "partytype": true, "groupname": true, "ledgergroup": true}

// MigrationFile is one uploaded file.
type MigrationFile struct {
	Name string
	Data []byte
}

// MigrationType is a record type a part may be loaded as.
type MigrationType struct {
	Doctype string `json:"doctype"`
	Label   string `json:"label"`
}

// MigrationPart is one table of the upload: a sheet, a CSV, one kind of Tally
// object, or one group of a ledger list - and, once loading, how far it got.
type MigrationPart struct {
	Key           string              `json:"key"`
	File          string              `json:"file"`
	Sheet         string              `json:"sheet,omitempty"`
	Name          string              `json:"name"`
	HeaderRow     int                 `json:"header_row"`
	Rows          int                 `json:"rows"`
	Doctype       string              `json:"doctype"` // "" = left out
	Guess         string              `json:"guess"`
	Score         int                 `json:"score"`
	Why           string              `json:"why,omitempty"`
	RunnerUp      string              `json:"runner_up,omitempty"`
	RunnerUpScore int                 `json:"runner_up_score,omitempty"`
	Columns       *ImportColumnReport `json:"columns,omitempty"`
	Numbered      bool                `json:"numbered,omitempty"` // codes the file does not give are numbered
	Fill          map[string]string   `json:"fill,omitempty"`     // a field no column fills, the same for every row
	Derive        map[string]string   `json:"derive,omitempty"`   // a field copied from another
	Split         string              `json:"split,omitempty"`
	LeftOut       int                 `json:"left_out,omitempty"`
	Note          string              `json:"note,omitempty"`

	State   string            `json:"state,omitempty"` // Loading, Waiting approval, Done
	Level   int               `json:"level,omitempty"`
	Levels  int               `json:"levels,omitempty"`
	BatchID string            `json:"batch_id,omitempty"`
	Batches []string          `json:"batches,omitempty"`
	Stage   string            `json:"stage,omitempty"`
	Counts  ImportBatchCounts `json:"counts"`
	Result  string            `json:"result,omitempty"`
}

// MigrationMissing is a master the upload names that neither the ERP nor the
// upload holds.
type MigrationMissing struct {
	Doctype   string   `json:"doctype"`
	Value     string   `json:"value"`
	Rows      int      `json:"rows"`
	Parts     []string `json:"parts"`
	CanCreate bool     `json:"can_create"`
	Why       string   `json:"why,omitempty"`
	Created   string   `json:"created,omitempty"`
}

// MigrationReport is what detection found.
type MigrationReport struct {
	Source         string              `json:"source"`
	SourceLabel    string              `json:"source_label"`
	SourceVerified bool                `json:"source_verified"`
	SourceReason   string              `json:"source_reason,omitempty"`
	Parts          []*MigrationPart    `json:"parts"`
	Missing        []*MigrationMissing `json:"missing,omitempty"`
	Notes          []string            `json:"notes,omitempty"`
	Types          []MigrationType     `json:"types"`
}

// MigrationChoice is what the owner changed on one part.
type MigrationChoice struct {
	Doctype string             `json:"doctype,omitempty"` // "-" leaves the part out
	Columns []ImportColumnPick `json:"columns,omitempty"`
	Fill    map[string]string  `json:"fill,omitempty"`
}

// migrationTable is a table as read, before it is recognised.
type migrationTable struct {
	key, file, sheet, name string
	hint, why              string // a record type the source itself names
	preset                 *migrationPreset
	headerRow              int
	header                 []string
	rows                   [][]string
	split                  string
	leftOut                int
	note                   string
}

// ---- reading ---------------------------------------------------------------

// readMigrationUpload reads every table in an upload.
func readMigrationUpload(name string, data []byte) ([]*migrationTable, []string, error) {
	if len(data) == 0 {
		return nil, nil, uploadRefused(uploadMigration, "the file is empty")
	}
	if len(data) > MigrationMaxBytes {
		return nil, nil, uploadRefused(uploadMigration, fmt.Sprintf("it is larger than %d MB - send the masters in smaller files", MigrationMaxBytes>>20))
	}
	tables, notes, err := readMigrationFile(name, data, 0)
	if err != nil {
		return nil, nil, err
	}
	if len(tables) == 0 {
		why := "no sheet or file in it has rows"
		if len(notes) > 0 {
			why = strings.Join(notes, "; ")
		}
		return nil, nil, uploadRefused(uploadMigration, why)
	}
	if len(tables) > migrationMaxTables {
		return nil, nil, uploadRefused(uploadMigration, fmt.Sprintf("it holds %d tables; at most %d at a time", len(tables), migrationMaxTables))
	}
	seen := map[string]int{}
	for _, t := range tables {
		seen[t.key]++
		if n := seen[t.key]; n > 1 {
			t.key += "#" + strconv.Itoa(n)
		}
	}
	return tables, notes, nil
}

func readMigrationFile(name string, data []byte, depth int) ([]*migrationTable, []string, error) {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		zr, err := checkUploadZip(uploadMigration, data)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range zr.File {
			if f.Name == "[Content_Types].xml" {
				return readMigrationWorkbook(base, data)
			}
		}
		if depth > 0 {
			return nil, []string{base + ": a zip inside the zip is left out"}, nil
		}
		return readMigrationZip(zr)
	case bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}):
		return nil, nil, uploadRefused(uploadMigration, base+" is an old Excel (.xls) workbook - save it as .xlsx")
	}
	text, err := migrationText(data)
	if err != nil {
		return nil, nil, uploadRefused(uploadMigration, base+": "+err.Error())
	}
	head := strings.ToUpper(strings.TrimSpace(text[:min(len(text), 512)]))
	if strings.HasPrefix(head, "<?XML") || strings.HasPrefix(head, "<ENVELOPE") {
		return readTallyXML(base, text)
	}
	rows, err := readMigrationCSV(text)
	if err != nil {
		return nil, nil, uploadRefused(uploadMigration, base+": "+err.Error())
	}
	t := newMigrationTable(base, "", base, rows, nil)
	if t == nil {
		return nil, []string{base + ": no rows"}, nil
	}
	return []*migrationTable{t}, nil, nil
}

func readMigrationZip(zr *zip.Reader) ([]*migrationTable, []string, error) {
	var tables []*migrationTable
	var notes []string
	for _, f := range zr.File {
		n := strings.ReplaceAll(f.Name, "\\", "/")
		b := path.Base(n)
		if strings.HasSuffix(n, "/") || strings.HasPrefix(n, "__MACOSX/") || strings.HasPrefix(b, ".") || strings.HasPrefix(b, "~$") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			notes = append(notes, b+": cannot be opened")
			continue
		}
		data, err := io.ReadAll(io.LimitReader(rc, MigrationMaxBytes*4+1))
		rc.Close()
		if err != nil || len(data) > MigrationMaxBytes*4 {
			notes = append(notes, b+": too large or unreadable")
			continue
		}
		ts, ns, err := readMigrationFile(b, data, 1)
		if err != nil {
			notes = append(notes, migrationErrText(err))
			continue
		}
		tables, notes = append(tables, ts...), append(notes, ns...)
	}
	return tables, notes, nil
}

func readMigrationWorkbook(base string, data []byte) ([]*migrationTable, []string, error) {
	sheets, err := ReadXLSX(data)
	if err != nil {
		return nil, nil, err
	}
	var tables []*migrationTable
	var notes []string
	for _, s := range sheets {
		name := base
		if len(sheets) > 1 {
			name = s.Name
		}
		if t := newMigrationTable(base, s.Name, name, s.Rows, s.RowNumbers); t != nil {
			tables = append(tables, t)
		} else if len(sheets) > 1 {
			notes = append(notes, fmt.Sprintf("%s: sheet %s has no rows", base, s.Name))
		}
	}
	return tables, notes, nil
}

// migrationText is a file's text as UTF-8: UTF-16 (Tally writes it, with or
// without a byte-order mark), UTF-8, or Windows-1252.
func migrationText(b []byte) (string, error) {
	switch {
	case len(b) >= 2 && ((b[0] == 0xFF && b[1] == 0xFE) || (b[0] == 0xFE && b[1] == 0xFF)):
		return migrationUTF16(b[2:], b[0] == 0xFF), nil
	case len(b) >= 4 && b[0] != 0 && b[1] == 0 && b[2] != 0 && b[3] == 0:
		return migrationUTF16(b, true), nil
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		b = b[3:]
	}
	if bytes.IndexByte(b[:min(len(b), 64<<10)], 0) >= 0 {
		return "", fmt.Errorf("it is not a text, Excel or zip file")
	}
	if utf8.Valid(b) {
		return string(b), nil
	}
	var sb strings.Builder
	for _, c := range b {
		if r, ok := cp1252High[c]; ok {
			sb.WriteRune(r)
		} else {
			sb.WriteRune(rune(c))
		}
	}
	return sb.String(), nil
}

func migrationUTF16(b []byte, le bool) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		if le {
			u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
		} else {
			u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
		}
	}
	return string(utf16.Decode(u))
}

// readMigrationCSV reads delimited text, the delimiter taken from the first
// line (comma, semicolon, tab or bar).
func readMigrationCSV(text string) ([][]string, error) {
	first := text
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		first = text[:i]
	}
	delim, most := ',', -1
	for _, d := range []rune{',', ';', '\t', '|'} {
		if n := strings.Count(first, string(d)); n > most {
			delim, most = d, n
		}
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma, r.LazyQuotes, r.FieldsPerRecord = delim, true, -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("it cannot be read as CSV: %v", err)
	}
	return rows, nil
}

// newMigrationTable finds a table's header row - an export often starts with
// the company name and a report title - and keeps the rows below it that hold
// something, without total rows. nil when there are no data rows.
func newMigrationTable(file, sheet, name string, raw [][]string, rowNumbers []int) *migrationTable {
	filled := func(r []string) int {
		n := 0
		for _, c := range r {
			if strings.TrimSpace(c) != "" {
				n++
			}
		}
		return n
	}
	most := 0
	for i := 0; i < len(raw) && i < 10; i++ {
		most = max(most, filled(raw[i]))
	}
	need := max(2, (most*8+9)/10)
	if most < 2 {
		need = 1
	}
	hi := -1
	for i := 0; i < len(raw) && i < 10; i++ {
		if filled(raw[i]) >= need {
			hi = i
			break
		}
	}
	if hi < 0 {
		return nil
	}
	t := &migrationTable{key: file, file: file, sheet: sheet, name: name, headerRow: hi + 1}
	if sheet != "" {
		t.key = file + "#" + sheet
	}
	if rowNumbers != nil && hi < len(rowNumbers) {
		t.headerRow = rowNumbers[hi]
	}
	width := 0
	for c, h := range raw[hi] {
		if strings.TrimSpace(h) != "" {
			width = c + 1
		}
	}
	used := map[string]int{}
	for c := 0; c < width; c++ {
		h := strings.TrimSpace(raw[hi][c])
		if h == "" {
			h = fmt.Sprintf("Column %d", c+1)
		}
		key := strings.ToLower(h)
		if used[key]++; used[key] > 1 {
			h = fmt.Sprintf("%s %d", h, used[key])
		}
		t.header = append(t.header, h)
	}
	for _, r := range raw[hi+1:] {
		if filled(r) == 0 {
			continue
		}
		row := make([]string, width)
		for c := 0; c < width && c < len(r); c++ {
			row[c] = strings.TrimSpace(r[c])
		}
		if migrationTotalRow(row) {
			continue
		}
		t.rows = append(t.rows, row)
	}
	if len(t.rows) == 0 {
		return nil
	}
	return t
}

func migrationTotalRow(r []string) bool {
	for _, c := range r {
		if c != "" {
			l := strings.ToLower(c)
			return l == "total" || l == "grand total" || l == "totals"
		}
	}
	return false
}

// ---- Tally XML -------------------------------------------------------------

// tallyObjects are the Tally masters a migration reads, and the record type
// each is ("" = a ledger, sorted by its group).
var tallyObjects = map[string]string{"LEDGER": "", "STOCKITEM": "Item", "STOCKGROUP": "Category", "UNIT": "UOM", "GODOWN": "Location"}

var tallyObjectNames = map[string]string{"LEDGER": "Ledgers", "STOCKITEM": "Stock items", "STOCKGROUP": "Stock groups",
	"UNIT": "Units", "GODOWN": "Godowns"}

var tallyCharRef = regexp.MustCompile(`&#(x[0-9a-fA-F]+|[0-9]+);`)

// readTallyXML reads a Tally export (ENVELOPE of TALLYMESSAGEs): each master
// becomes a row, its NAME and every leaf tag a column. A GST rate given per
// duty head keeps the highest (the integrated rate).
func readTallyXML(file, text string) ([]*migrationTable, []string, error) {
	// Tally writes control characters (&#4;) that XML does not allow.
	text = tallyCharRef.ReplaceAllStringFunc(text, func(m string) string {
		s := strings.TrimSuffix(strings.TrimPrefix(m, "&#"), ";")
		var n int64
		var err error
		if strings.HasPrefix(s, "x") || strings.HasPrefix(s, "X") {
			n, err = strconv.ParseInt(s[1:], 16, 32)
		} else {
			n, err = strconv.ParseInt(s, 10, 32)
		}
		if err == nil && n < 32 && n != 9 && n != 10 && n != 13 {
			return ""
		}
		return m
	})
	dec := xml.NewDecoder(strings.NewReader(text))
	dec.Strict = false
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	type frame struct {
		name     string
		text     strings.Builder
		children int
	}
	type collected struct {
		order []string
		seen  map[string]bool
		recs  []map[string]string
	}
	var stack []*frame
	var rec map[string]string
	var recOrder []string
	recKind, recDepth := "", 0
	byKind := map[string]*collected{}
	other := map[string]int{}
	envelope := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, uploadRefused(uploadMigration, fmt.Sprintf("%s cannot be read as XML: %v", file, err))
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToUpper(t.Name.Local)
			if len(stack) == 0 && name == "ENVELOPE" {
				envelope = true
			}
			if len(stack) > 0 {
				stack[len(stack)-1].children++
			}
			stack = append(stack, &frame{name: name})
			if rec == nil && len(stack) >= 2 && stack[len(stack)-2].name == "TALLYMESSAGE" {
				if _, ok := tallyObjects[name]; ok {
					rec, recOrder, recKind, recDepth = map[string]string{}, nil, name, len(stack)
					for _, a := range t.Attr {
						if strings.EqualFold(a.Name.Local, "NAME") && strings.TrimSpace(a.Value) != "" {
							rec["Name"], recOrder = strings.TrimSpace(a.Value), append(recOrder, "Name")
						}
					}
				} else {
					other[name]++
				}
			}
		case xml.CharData:
			if rec != nil && len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		case xml.EndElement:
			if len(stack) == 0 {
				continue
			}
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if rec == nil {
				continue
			}
			if len(stack)+1 == recDepth {
				c := byKind[recKind]
				if c == nil {
					c = &collected{seen: map[string]bool{}}
					byKind[recKind] = c
				}
				for _, k := range recOrder {
					if !c.seen[k] {
						c.seen[k], c.order = true, append(c.order, k)
					}
				}
				c.recs = append(c.recs, rec)
				rec = nil
				continue
			}
			if f.children > 0 {
				continue
			}
			v := strings.TrimSpace(f.text.String())
			if v == "" {
				continue
			}
			key := f.name
			if key == "NAME" {
				key = "Name"
			}
			old, ok := rec[key]
			switch {
			case !ok:
				rec[key], recOrder = v, append(recOrder, key)
			case key == "GSTRATE":
				a, _ := strconv.ParseFloat(old, 64)
				if b, err := strconv.ParseFloat(v, 64); err == nil && b > a {
					rec[key] = v
				}
			}
		}
	}
	if !envelope {
		return nil, nil, uploadRefused(uploadMigration, file+" is XML but not a Tally export")
	}
	var tables []*migrationTable
	for _, kind := range []string{"GODOWN", "UNIT", "STOCKGROUP", "LEDGER", "STOCKITEM"} {
		c := byKind[kind]
		if c == nil || len(c.recs) == 0 {
			continue
		}
		t := &migrationTable{key: file + "#" + kind, file: file, sheet: kind, name: tallyObjectNames[kind],
			hint: tallyObjects[kind], why: "Tally " + strings.ToLower(tallyObjectNames[kind]), header: c.order}
		for _, r := range c.recs {
			row := make([]string, len(c.order))
			for i, k := range c.order {
				row[i] = r[k]
			}
			t.rows = append(t.rows, row)
		}
		tables = append(tables, t)
	}
	var notes []string
	if len(other) > 0 {
		kinds := make([]string, 0, len(other))
		for k := range other {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		var parts []string
		for _, k := range kinds {
			parts = append(parts, fmt.Sprintf("%d %s", other[k], strings.ToLower(k)))
		}
		notes = append(notes, fmt.Sprintf("%s: left out %s - past documents are not moved; enter opening balances and stock instead", file, strings.Join(parts, ", ")))
	}
	return tables, notes, nil
}

// ---- recognising -----------------------------------------------------------

// splitMigrationTable sorts a ledger or contact list by its group column:
// creditors become a Vendors part, debtors a Customers part, and rows of other
// groups (banks, expenses, taxes) are left out and counted. A table already
// known as something else (Tally stock items, a file named items.csv) is
// not split, whatever its group column holds.
func splitMigrationTable(t *migrationTable) []*migrationTable {
	if h := migrationHint(t.file, t.sheet); t.sheet != "LEDGER" && (t.hint != "" || (h != "" && h != "Vendor" && h != "Customer")) {
		return []*migrationTable{t}
	}
	for c, h := range t.header {
		if !migrationGroupColumns[importHeaderCompact(h)] {
			continue
		}
		groups := map[string][][]string{}
		names := map[string][]string{}
		other := 0
		for _, r := range t.rows {
			g := migrationGroupOf(r[c])
			if g == "" {
				other++
				continue
			}
			groups[g] = append(groups[g], r)
			if v := r[c]; !containsString(names[g], v) && len(names[g]) < 3 {
				names[g] = append(names[g], v)
			}
		}
		if len(groups) == 0 {
			continue
		}
		var out []*migrationTable
		for _, g := range []string{"Vendor", "Customer"} {
			rows := groups[g]
			if len(rows) == 0 {
				continue
			}
			p := &migrationTable{key: t.key + "#" + g, file: t.file, sheet: t.sheet, name: t.name + " · " + migrationTypeLabels[g],
				hint: g, why: fmt.Sprintf("%s: %s", h, strings.Join(names[g], ", ")), preset: t.preset, headerRow: t.headerRow,
				split: strings.Join(names[g], ", ")}
			for i, hh := range t.header {
				if i != c {
					p.header = append(p.header, hh)
				}
			}
			for _, r := range rows {
				nr := make([]string, 0, len(r)-1)
				nr = append(nr, r[:c]...)
				p.rows = append(p.rows, append(nr, r[c+1:]...))
			}
			out = append(out, p)
		}
		if other > 0 {
			out[0].leftOut = other
			out[0].note = fmt.Sprintf("%d rows of other groups (bank, expense, tax) are left out", other)
		}
		return out
	}
	return []*migrationTable{t}
}

func migrationGroupOf(v string) string {
	l := strings.ToLower(v)
	switch {
	case strings.Contains(l, "creditor"), strings.Contains(l, "vendor"), strings.Contains(l, "supplier"):
		return "Vendor"
	case strings.Contains(l, "debtor"), strings.Contains(l, "customer"):
		return "Customer"
	}
	return ""
}

// migrationNumbered: a record type whose code the importer numbers when the
// file gives none. A unit's code is its name and an HSN code's is the code.
func migrationNumbered(doctype string) bool { return !typedCodeMasters[doctype] }

// migrationHint is the record type a file or sheet name points at: the
// longest hint word wins ("Stock groups" is categories, not items).
func migrationHint(names ...string) string {
	all := ""
	for _, n := range names {
		all += importHeaderCompact(strings.TrimSuffix(n, path.Ext(n)))
	}
	best, bestLen := "", 0
	for _, dt := range MigrationDoctypes {
		for _, w := range migrationNameHints[dt] {
			if strings.Contains(all, w) && len(w) > bestLen {
				best, bestLen = dt, len(w)
			}
		}
	}
	return best
}

type migrationMatcher struct {
	tenantID    string
	schema      string
	clientOrder string
	meta        map[string]map[string]FieldMeta
	index       map[string]*migrationIndex
	legal       []string // LegalEntity ids, at most 2
}

func newMigrationMatcher(tenantID string) (*migrationMatcher, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	m := &migrationMatcher{tenantID: tenantID, schema: schema, clientOrder: ClientDateOrder(tenantID),
		meta: map[string]map[string]FieldMeta{}, index: map[string]*migrationIndex{}}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = 'LegalEntity' AND deleted_at IS NULL ORDER BY created_at LIMIT 2`, schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			m.legal = append(m.legal, id)
		}
	}
	return m, rows.Err()
}

func (m *migrationMatcher) fields(doctype string) (map[string]FieldMeta, error) {
	if f, ok := m.meta[doctype]; ok {
		return f, nil
	}
	list, err := GetDocTypeMeta(m.tenantID, doctype)
	if err != nil {
		return nil, err
	}
	f := map[string]FieldMeta{}
	for _, x := range list {
		f[x.Fieldname] = x
	}
	m.meta[doctype] = f
	return f, nil
}

// columns matches a table's columns for doctype: the generic matcher, then
// the preset, then the codes a unit or HSN code takes from another column.
// presetOut counts the columns the preset leaves out.
func (m *migrationMatcher) columns(t *migrationTable, doctype string) (*ImportColumnReport, *MigrationPart, int, error) {
	sample := t.rows
	if len(sample) > migrationSampleRows {
		sample = sample[:migrationSampleRows]
	}
	rep, err := MatchImportColumns(m.tenantID, doctype, t.header, sample)
	if err != nil {
		return nil, nil, 0, err
	}
	fields, err := m.fields(doctype)
	if err != nil {
		return nil, nil, 0, err
	}
	out := 0
	if t.preset != nil || len(migrationLeftOut) > 0 {
		for i := range rep.Columns {
			g := &rep.Columns[i]
			f, ok := t.preset.presetField(doctype, importHeaderCompact(g.Header))
			if !ok {
				continue
			}
			label := "Usual export"
			if t.preset != nil {
				label = t.preset.Label
			}
			if f == "" {
				g.Field, g.Label, g.Reader, g.Note, g.NeedsPick = "", "", "", "", false
				g.Confidence, g.Reason = 95, label+": not migrated"
				out++
				continue
			}
			fm, ok := fields[f]
			if !ok {
				continue
			}
			m.setColumn(g, fm, t, i, 95, label+" export")
		}
	}
	part := &MigrationPart{Numbered: migrationNumbered(doctype)}
	switch doctype {
	case "UOM":
		if !migrationFills(rep, "code") {
			for i := range rep.Columns {
				g := &rep.Columns[i]
				switch importHeaderCompact(g.Header) {
				case "name", "unit", "uom", "symbol", "unitname", "units", "uomname", "uomcode":
					m.setColumn(g, fields["code"], t, i, 90, "a unit's name is its code")
				}
				if migrationFills(rep, "code") {
					break
				}
			}
		}
		if migrationFills(rep, "code") && !migrationFills(rep, "description") {
			part.Derive = map[string]string{"description": "code"}
		}
	case "HSNCode":
		switch {
		case !migrationFills(rep, "code") && migrationFills(rep, "hsn"):
			part.Derive = map[string]string{"code": "hsn"}
		case migrationFills(rep, "code") && !migrationFills(rep, "hsn"):
			part.Derive = map[string]string{"hsn": "code"}
		}
	}
	migrationOneColumnPerField(rep)
	m.missing(rep, part)
	return rep, part, out, nil
}

// setColumn gives column i the field fm.
func (m *migrationMatcher) setColumn(g *ImportColumnGuess, fm FieldMeta, t *migrationTable, i, confidence int, reason string) {
	var cells []string
	for _, r := range t.rows {
		if i < len(r) && r[i] != "" {
			cells = append(cells, r[i])
			if len(cells) >= migrationSampleRows {
				break
			}
		}
	}
	g.Field, g.Label, g.Confidence, g.Reason, g.NeedsPick = fm.Fieldname, fm.Label, confidence, reason, false
	g.Reader, g.Note = importChooseReader(fm, cells, m.clientOrder, "")
}

func migrationFills(rep *ImportColumnReport, field string) bool {
	for _, g := range rep.Columns {
		if g.Field == field && !g.NeedsPick {
			return true
		}
	}
	return false
}

// migrationOneColumnPerField keeps one column per field: the surest.
func migrationOneColumnPerField(rep *ImportColumnReport) {
	best := map[string]int{}
	for i, g := range rep.Columns {
		if g.Field == "" {
			continue
		}
		if j, ok := best[g.Field]; !ok || g.Confidence > rep.Columns[j].Confidence {
			best[g.Field] = i
		}
	}
	for i := range rep.Columns {
		g := &rep.Columns[i]
		if g.Field != "" && best[g.Field] != i {
			g.Reason = fmt.Sprintf("%s is filled by column %q", g.Label, rep.Columns[best[g.Field]].Header)
			g.Field, g.Label, g.Reader, g.NeedsPick = "", "", "", false
		}
	}
}

// missing recomputes the mandatory fields nothing fills: no sure column, no
// copy, no value to fill, and not a code the importer numbers.
func (m *migrationMatcher) missing(rep *ImportColumnReport, part *MigrationPart) {
	var filled []string
	for _, g := range rep.Columns {
		if g.Field != "" && !g.NeedsPick {
			filled = append(filled, g.Field)
		}
	}
	for f := range part.Derive {
		filled = append(filled, f)
	}
	for f, v := range part.Fill {
		if strings.TrimSpace(v) != "" {
			filled = append(filled, f)
		}
	}
	if part.Numbered {
		filled = append(filled, "code")
	}
	rep.Missing = missingMandatoryColumns(m.tenantID, rep.Doctype, filled)
	if rep.Missing == nil {
		rep.Missing = []string{}
	}
	rep.NeedsPick = 0
	for _, g := range rep.Columns {
		if g.NeedsPick {
			rep.NeedsPick++
		}
	}
}

// migrationScore is how well a table fits a record type: the mean
// confidence over the columns the preset does not leave out, less 15 for
// each mandatory field nothing fills, plus 25 when the file or sheet name
// points at it.
func migrationScore(rep *ImportColumnReport, presetOut int, hinted bool) (score, matched, counted int) {
	sum := 0
	for _, g := range rep.Columns {
		counted++
		if g.Field != "" && !g.NeedsPick {
			sum += g.Confidence
			matched++
		}
	}
	counted -= presetOut
	if counted > 0 {
		score = sum / counted
	}
	score -= 15 * len(rep.Missing)
	if hinted {
		score += 25
	}
	return score, matched, counted
}

// classify recognises one table.
func (m *migrationMatcher) classify(t *migrationTable, ch *MigrationChoice) (*MigrationPart, error) {
	type scored struct {
		dt             string
		score, matched int
		counted        int
		rep            *ImportColumnReport
		part           *MigrationPart
	}
	hint := migrationHint(t.file, t.sheet)
	var all []scored
	for _, dt := range MigrationDoctypes {
		rep, part, out, err := m.columns(t, dt)
		if err != nil {
			return nil, err
		}
		s, matched, counted := migrationScore(rep, out, t.hint == "" && hint == dt)
		all = append(all, scored{dt, s, matched, counted, rep, part})
	}
	sort.SliceStable(all, func(a, b int) bool { return all[a].score > all[b].score })
	p := &MigrationPart{Key: t.key, File: t.file, Sheet: t.sheet, Name: t.name, HeaderRow: t.headerRow, Rows: len(t.rows),
		Split: t.split, LeftOut: t.leftOut, Note: t.note}
	pick := all[0]
	if t.hint != "" {
		for _, s := range all {
			if s.dt == t.hint {
				pick = s
			}
		}
		p.Why = t.why
	} else {
		p.Why = fmt.Sprintf("%d of %d columns match", pick.matched, pick.counted)
		if hint == pick.dt {
			p.Why += ", and the name says so"
		}
	}
	p.Guess, p.Score = pick.dt, pick.score
	for _, s := range all {
		if s.dt != pick.dt {
			p.RunnerUp, p.RunnerUpScore = s.dt, s.score
			break
		}
	}
	p.Doctype = p.Guess
	if t.hint == "" && pick.score < migrationWeakScore {
		p.Doctype = ""
		p.Note = strings.TrimSpace(p.Note + " Nothing here clearly fits a record type - choose one, or it is left out.")
	}
	if ch != nil && ch.Doctype != "" {
		p.Doctype = ""
		if ch.Doctype != "-" {
			for _, dt := range MigrationDoctypes {
				if dt == ch.Doctype {
					p.Doctype = dt
				}
			}
		}
	}
	if p.Doctype == "" {
		return p, nil
	}
	var chosen scored
	for _, s := range all {
		if s.dt == p.Doctype {
			chosen = s
		}
	}
	p.Columns, p.Numbered, p.Derive = chosen.rep, chosen.part.Numbered, chosen.part.Derive
	fields, err := m.fields(p.Doctype)
	if err != nil {
		return nil, err
	}
	if ch != nil {
		for _, pk := range ch.Columns {
			key := strings.TrimSpace(strings.ToLower(pk.Header))
			for i := range p.Columns.Columns {
				g := &p.Columns.Columns[i]
				if g.Key != key {
					continue
				}
				if pk.Field == "" {
					g.Field, g.Label, g.Reader, g.Note, g.NeedsPick = "", "", "", "", false
					g.Confidence, g.Reason = 100, "left out by you"
					continue
				}
				fm, ok := fields[pk.Field]
				if !ok {
					continue
				}
				m.setColumn(g, fm, t, i, 100, "chosen by you")
				if r := strings.TrimSpace(pk.Reader); r != "" && importReaderFieldtype[r] == fm.Fieldtype {
					g.Reader = r
				}
			}
		}
		migrationOneColumnPerField(p.Columns)
	}
	// What no column fills, the same for every row: the owner's value, or a
	// suggestion where there is one sure answer.
	p.Fill = map[string]string{}
	if p.Doctype == "Location" {
		if len(m.legal) == 1 {
			p.Fill["legal_entity"] = m.legal[0]
		}
		p.Fill["type"] = "Store"
	}
	if ch != nil {
		for f, v := range ch.Fill {
			if fm, ok := fields[f]; ok {
				p.Fill[f] = migrationOption(fm, strings.TrimSpace(v))
			}
		}
	}
	for f := range p.Fill {
		if migrationFills(p.Columns, f) || p.Fill[f] == "" {
			delete(p.Fill, f)
		}
	}
	m.missing(p.Columns, p)
	return p, nil
}

// migrationOption is a Select value in the field's own spelling.
func migrationOption(fm FieldMeta, v string) string {
	if fm.Fieldtype != "Select" {
		return v
	}
	for _, o := range importSelectOptions(fm.Options) {
		if strings.EqualFold(o, v) {
			return o
		}
	}
	return v
}

// ---- masters named but missing (419.6) ------------------------------------

// migrationIndex is the live records of one type, by what a file may call them.
type migrationIndex struct {
	codes map[string]string   // lower-case id or code -> code
	names map[string][]string // name key -> codes
	keys  map[string]string   // phone:, email:, gstin: -> code ("" when two share it)
}

func (m *migrationMatcher) loadIndex(doctype string, fresh bool) (*migrationIndex, error) {
	if x, ok := m.index[doctype]; ok && !fresh {
		return x, nil
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id, COALESCE(data->>'code', ''), COALESCE(data->>'name', ''),
		COALESCE(data->>'description', ''), COALESCE(data->>'hsn', ''), COALESCE(data->>'phone', ''),
		COALESCE(data->>'email', ''), COALESCE(data->>'gstin', '')
		FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL`, m.schema), doctype)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	x := &migrationIndex{codes: map[string]string{}, names: map[string][]string{}, keys: map[string]string{}}
	key := func(k, code string) {
		if old, ok := x.keys[k]; ok && old != code {
			x.keys[k] = ""
			return
		}
		x.keys[k] = code
	}
	for rows.Next() {
		var id, code, name, desc, hsn, phone, email, gstin string
		if err := rows.Scan(&id, &code, &name, &desc, &hsn, &phone, &email, &gstin); err != nil {
			return nil, err
		}
		code = firstNonEmpty(code, id)
		x.codes[strings.ToLower(id)] = code
		x.codes[strings.ToLower(code)] = code
		if hsn != "" {
			x.codes[strings.ToLower(hsn)] = code
		}
		if doctype == "UOM" {
			name = desc
		}
		if k := masterNameKey(name); k != "" && !containsString(x.names[k], code) {
			x.names[k] = append(x.names[k], code)
		}
		if d := migrationPhone(phone); d != "" {
			key("phone:"+d, code)
		}
		if e := strings.ToLower(strings.TrimSpace(email)); e != "" {
			key("email:"+e, code)
		}
		if g := strings.ToUpper(strings.TrimSpace(gstin)); g != "" {
			key("gstin:"+g, code)
		}
	}
	m.index[doctype] = x
	return x, rows.Err()
}

// resolve is the code of the record v names; ambiguous when two records
// share that name ignoring case (Settings › Data Healer joins them).
func (x *migrationIndex) resolve(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if c, ok := x.codes[strings.ToLower(v)]; ok {
		return c, false
	}
	switch c := x.names[masterNameKey(v)]; len(c) {
	case 0:
		return "", false
	case 1:
		return c[0], false
	}
	return "", true
}

func migrationPhone(s string) string {
	var d []rune
	for _, r := range s {
		if r >= '0' && r <= '9' {
			d = append(d, r)
		}
	}
	if len(d) < 10 {
		return ""
	}
	return string(d[len(d)-10:])
}

// migrationCol is a column that is loaded.
type migrationCol struct {
	i             int
	field, reader string
}

func migrationLoadedColumns(p *MigrationPart) []migrationCol {
	var out []migrationCol
	if p.Columns == nil {
		return nil
	}
	for i, g := range p.Columns.Columns {
		if g.Field != "" && !g.NeedsPick {
			out = append(out, migrationCol{i, g.Field, g.Reader})
		}
	}
	return out
}

// missingMasters lists the masters the parts name that neither the ERP nor
// another part of the upload holds; notes name the ones two records share.
func (m *migrationMatcher) missingMasters(parts []*MigrationPart, tables map[string]*migrationTable) ([]*MigrationMissing, []string, error) {
	inUpload := map[string]map[string]bool{}
	for _, p := range parts {
		if p.Doctype == "" {
			continue
		}
		set := inUpload[p.Doctype]
		if set == nil {
			set = map[string]bool{}
			inUpload[p.Doctype] = set
		}
		t := tables[p.Key]
		for _, c := range migrationLoadedColumns(p) {
			if c.field == "code" || c.field == "name" || c.field == "hsn" || (p.Doctype == "UOM" && c.field == "description") {
				for _, r := range t.rows {
					if v := r[c.i]; v != "" {
						set[strings.ToLower(v)], set["n:"+masterNameKey(v)] = true, true
					}
				}
			}
		}
	}
	found := map[string]*MigrationMissing{}
	var order []string
	var notes []string
	twice := map[string]bool{}
	for _, p := range parts {
		refs := migrationRefs[p.Doctype]
		if len(refs) == 0 {
			continue
		}
		t := tables[p.Key]
		for _, c := range migrationLoadedColumns(p) {
			ref, ok := refs[c.field]
			if !ok {
				continue
			}
			idx, err := m.loadIndex(ref, false)
			if err != nil {
				return nil, nil, err
			}
			for _, r := range t.rows {
				v := strings.TrimSpace(r[c.i])
				if v == "" {
					continue
				}
				if _, amb := idx.resolve(v); amb {
					if !twice[ref+v] {
						twice[ref+v] = true
						notes = append(notes, fmt.Sprintf("Two %s are named %q, ignoring case - join them in Settings › Data Healer first, or rows naming it will fail.", strings.ToLower(migrationTypeLabels[ref]), v))
					}
					continue
				}
				if c, _ := idx.resolve(v); c != "" {
					continue
				}
				if s := inUpload[ref]; s[strings.ToLower(v)] || s["n:"+masterNameKey(v)] {
					continue
				}
				k := ref + "\x00" + masterNameKey(v)
				mm := found[k]
				if mm == nil {
					mm = &MigrationMissing{Doctype: ref, Value: v, CanCreate: true}
					switch ref {
					case "HSNCode":
						if !regexp.MustCompile(`^\d{4,8}$`).MatchString(strings.ReplaceAll(v, " ", "")) {
							mm.CanCreate, mm.Why = false, "not an HSN code (4 to 8 digits)"
						}
					case "Location":
						if len(m.legal) != 1 {
							mm.CanCreate, mm.Why = false, fmt.Sprintf("the business has %d legal entities - make the location in Masters first", len(m.legal))
						}
					}
					found[k] = mm
					order = append(order, k)
				}
				mm.Rows++
				if !containsString(mm.Parts, p.Name) {
					mm.Parts = append(mm.Parts, p.Name)
				}
			}
		}
	}
	rank := map[string]int{}
	for i, dt := range MigrationDoctypes {
		rank[dt] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return rank[found[order[a]].Doctype] < rank[found[order[b]].Doctype] })
	out := make([]*MigrationMissing, 0, len(order))
	for _, k := range order {
		out = append(out, found[k])
	}
	return out, notes, nil
}

// ---- detection -------------------------------------------------------------

// migrationTables reads an upload and readies its tables: the source each
// comes from, its own tidying, and the split of ledger lists.
func migrationTables(name string, data []byte) ([]*migrationTable, *migrationPreset, string, []string, error) {
	raw, notes, err := readMigrationUpload(name, data)
	if err != nil {
		return nil, nil, "", nil, err
	}
	count := map[*migrationPreset]int{}
	reason := map[*migrationPreset]string{}
	tally := migrationPresetByKey("tally")
	for _, t := range raw {
		if t.hint != "" || strings.HasSuffix(t.key, "#LEDGER") {
			t.preset = tally // a Tally XML table
			count[tally]++
			reason[tally] = "Tally XML export (ENVELOPE)"
			continue
		}
		if p, sig := migrationPresetFor(t.header); p != nil {
			t.preset = p
			count[p]++
			if reason[p] == "" {
				reason[p] = "headers " + strings.Join(sig, " + ")
			}
		}
	}
	var source *migrationPreset
	for _, p := range migrationPresets {
		if count[p] > 0 && (source == nil || count[p] > count[source]) {
			source = p
		}
	}
	var tables []*migrationTable
	for _, t := range raw {
		// A table no preset knows is matched as a plain table, even when the
		// rest of the upload comes from one system.
		if t.preset != nil && t.preset.Prepare != nil {
			t.preset.Prepare(t)
		}
		if len(t.rows) == 0 {
			continue
		}
		tables = append(tables, splitMigrationTable(t)...)
	}
	return tables, source, reason[source], notes, nil
}

// DetectMigration reads an upload and recognises it, with the owner's
// choices (by part key) applied.
func DetectMigration(tenantID, fileName string, data []byte, choices map[string]MigrationChoice) (*MigrationReport, error) {
	tables, source, why, notes, err := migrationTables(fileName, data)
	if err != nil {
		return nil, err
	}
	m, err := newMigrationMatcher(tenantID)
	if err != nil {
		return nil, err
	}
	rep := &MigrationReport{Source: "plain", SourceLabel: "Excel or CSV", Notes: notes}
	if source != nil {
		rep.Source, rep.SourceLabel, rep.SourceVerified, rep.SourceReason = source.Key, source.Label, source.Verified, why
	}
	for _, dt := range MigrationDoctypes {
		rep.Types = append(rep.Types, MigrationType{Doctype: dt, Label: migrationTypeLabels[dt]})
	}
	byKey := map[string]*migrationTable{}
	for _, t := range tables {
		byKey[t.key] = t
		var ch *MigrationChoice
		if c, ok := choices[t.key]; ok {
			ch = &c
		}
		p, err := m.classify(t, ch)
		if err != nil {
			return nil, err
		}
		rep.Parts = append(rep.Parts, p)
	}
	// Load order: a master before the records that name it; left out last.
	rank := func(dt string) int {
		for i, d := range MigrationDoctypes {
			if d == dt {
				return i
			}
		}
		return len(MigrationDoctypes)
	}
	sort.SliceStable(rep.Parts, func(a, b int) bool { return rank(rep.Parts[a].Doctype) < rank(rep.Parts[b].Doctype) })
	missing, more, err := m.missingMasters(rep.Parts, byKey)
	if err != nil {
		return nil, err
	}
	rep.Missing, rep.Notes = missing, append(rep.Notes, more...)
	return rep, nil
}

// ---- runs ------------------------------------------------------------------

// migrationPack keeps several files as one zip, so a run holds one file.
func migrationPack(files []MigrationFile) (string, []byte, error) {
	if len(files) == 0 {
		return "", nil, uploadRefused(uploadMigration, "no file was sent")
	}
	if len(files) == 1 {
		return files[0].Name, files[0].Data, nil
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	used := map[string]int{}
	first := ""
	for _, f := range files {
		name := path.Base(strings.ReplaceAll(f.Name, "\\", "/"))
		if first == "" {
			first = name
		}
		if used[name]++; used[name] > 1 {
			ext := path.Ext(name)
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), used[name], ext)
		}
		w, err := zw.Create(name)
		if err != nil {
			return "", nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return "", nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return "", nil, err
	}
	// Named by its first file, so the list tells two runs apart; it ends in
	// .zip because that is how the kept upload is read again.
	return fmt.Sprintf("%s + %d more.zip", first, len(files)-1), buf.Bytes(), nil
}

// StartMigrationRun keeps the upload as a run and recognises it.
func StartMigrationRun(tenantID, userID string, files []MigrationFile) (map[string]interface{}, error) {
	total := 0
	for _, f := range files {
		total += len(f.Data)
	}
	if total > MigrationMaxBytes {
		return nil, uploadRefused(uploadMigration, fmt.Sprintf("the files are larger than %d MB together - send the masters in smaller files", MigrationMaxBytes>>20))
	}
	name, data, err := migrationPack(files)
	if err != nil {
		return nil, err
	}
	// Refuse what cannot be read before a run is kept for it.
	rep, err := DetectMigration(tenantID, name, data, nil)
	if err != nil {
		return nil, err
	}
	id, err := CreateWorkbookRun(tenantID, MigrationRunKind, userID, name, data)
	if err != nil {
		return nil, err
	}
	if err := saveMigrationRun(tenantID, id, MigrationDetected, rep, migrationSummary(rep), nil); err != nil {
		return nil, err
	}
	return GetWorkbookRun(tenantID, MigrationRunKind, id)
}

// ListMigrationRuns returns the latest runs, newest first.
func ListMigrationRuns(tenantID string) ([]map[string]interface{}, error) {
	runs, err := ListWorkbookRuns(tenantID, MigrationRunKind, 50)
	for _, r := range runs {
		delete(r, "report") // the list shows the summary
		delete(r, "choices")
	}
	return runs, err
}

// GetMigrationRun returns one run with its report.
func GetMigrationRun(tenantID, id string) (map[string]interface{}, error) {
	return GetWorkbookRun(tenantID, MigrationRunKind, id)
}

func migrationSummary(rep *MigrationReport) string {
	n, rows := 0, 0
	for _, p := range rep.Parts {
		if p.Doctype != "" {
			n++
			rows += p.Rows
		}
	}
	return fmt.Sprintf("%s · %d tables · %d rows", rep.SourceLabel, n, rows)
}

func saveMigrationRun(tenantID, id, status string, rep *MigrationReport, message string, extra map[string]interface{}) error {
	fields := map[string]interface{}{"status": status, "report": rep, "message": message}
	total, ok, failed := 0, 0, 0
	for _, p := range rep.Parts {
		if p.Doctype != "" {
			total += p.Rows
			ok += p.Counts.Committed
			failed += p.Counts.Invalid + p.Counts.Duplicate + p.Counts.Failed
		}
	}
	fields["total_rows"], fields["success_rows"], fields["failed_rows"] = total, ok, failed
	for k, v := range extra {
		fields[k] = v
	}
	return UpdateWorkbookRun(tenantID, MigrationRunKind, id, fields)
}

func loadMigrationRun(tenantID, id string) (map[string]interface{}, *MigrationReport, error) {
	run, err := GetWorkbookRun(tenantID, MigrationRunKind, id)
	if err != nil {
		return nil, nil, err
	}
	raw, _ := json.Marshal(run["report"])
	rep := &MigrationReport{}
	if err := json.Unmarshal(raw, rep); err != nil || len(rep.Parts) == 0 {
		return run, nil, importBatchErr("DATAIM-0481", "migration %s has no report - upload the files again", id)
	}
	return run, rep, nil
}

// MigrationRunDoctypes is every record type a run would write: its parts'
// and the masters it would make. The caller checks the user may import each.
func MigrationRunDoctypes(tenantID, id string) ([]string, error) {
	_, rep, err := loadMigrationRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range rep.Parts {
		if p.Doctype != "" && !containsString(out, p.Doctype) {
			out = append(out, p.Doctype)
		}
	}
	for _, mm := range rep.Missing {
		if mm.CanCreate && !containsString(out, mm.Doctype) {
			out = append(out, mm.Doctype)
		}
	}
	return out, nil
}

// DetectMigrationRun recognises a run's upload again with the owner's
// choices. Only before the run is confirmed.
func DetectMigrationRun(tenantID, id string, choices map[string]MigrationChoice) (map[string]interface{}, error) {
	run, err := GetWorkbookRun(tenantID, MigrationRunKind, id)
	if err != nil {
		return nil, err
	}
	if run["status"] != MigrationDetected {
		return nil, importBatchErr("DATAIM-0481", "migration %s is %v; it can be changed only before it is confirmed", id, run["status"])
	}
	name, data, err := GetWorkbookRunFile(tenantID, MigrationRunKind, id)
	if err != nil {
		return nil, err
	}
	rep, err := DetectMigration(tenantID, name, data, choices)
	if err != nil {
		return nil, err
	}
	if err := saveMigrationRun(tenantID, id, MigrationDetected, rep, migrationSummary(rep), map[string]interface{}{"choices": choices}); err != nil {
		return nil, err
	}
	return GetWorkbookRun(tenantID, MigrationRunKind, id)
}

// ConfirmMigrationRun starts loading a recognised run: every part that is
// loaded must have its mandatory fields filled; the missing masters that can
// be made are made; then the first step runs.
func ConfirmMigrationRun(ctx context.Context, tenantID, id, userID, role string) (map[string]interface{}, error) {
	run, rep, err := loadMigrationRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	if run["status"] != MigrationDetected {
		return nil, importBatchErr("DATAIM-0481", "migration %s is %v; it is confirmed once", id, run["status"])
	}
	loading := 0
	for _, p := range rep.Parts {
		if p.Doctype == "" {
			continue
		}
		loading++
		if p.Columns != nil && len(p.Columns.Missing) > 0 {
			// Named as the page names them (GSTIN, State), not by field key.
			names := make([]string, 0, len(p.Columns.Missing))
			for _, f := range p.Columns.Missing {
				name := f
				for _, c := range p.Columns.Fields {
					if c.Field == f && c.Label != "" {
						name = c.Label
						break
					}
				}
				names = append(names, name)
			}
			return nil, importBatchErr("DATAIM-0164", "%s: fill %s for every row on the page, or leave the table out", p.Name, strings.Join(names, ", "))
		}
	}
	if loading == 0 {
		return nil, importBatchErr("DATAIM-0481", "every table is left out - choose a record type for one")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	// Confirmed once: the first confirm moves the run on, a second finds it moved.
	res, err := db.DB.ExecContext(ctx, fmt.Sprintf(`UPDATE %s.documents SET status = $1::text, data = data || jsonb_build_object('status', $1::text),
		updated_at = CURRENT_TIMESTAMP, updated_by = $5 WHERE id = $2 AND doctype = 'ImportJob' AND data->>'doctype_name' = $3 AND status = $4`, schema),
		MigrationLoading, id, MigrationRunKind, MigrationDetected, userID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, importBatchErr("DATAIM-0481", "migration %s is already confirmed", id)
	}
	m, err := newMigrationMatcher(tenantID)
	if err != nil {
		return nil, err
	}
	created := m.createMissing(ctx, rep, userID, role)
	for _, p := range rep.Parts {
		if p.Doctype != "" {
			p.State = MigrationLoading
		}
	}
	if err := saveMigrationRun(tenantID, id, MigrationLoading, rep, created, map[string]interface{}{"confirmed_by": userID,
		"confirmed_at": time.Now().UTC().Format(time.RFC3339)}); err != nil {
		return nil, err
	}
	return ContinueMigrationRun(ctx, tenantID, id, userID, role)
}

// createMissing makes the masters the upload names that do not exist, by
// the plain importer: a numbered code, the name, Active.
func (m *migrationMatcher) createMissing(ctx context.Context, rep *MigrationReport, userID, role string) string {
	made := 0
	for _, dt := range MigrationDoctypes {
		var list []*MigrationMissing
		for _, mm := range rep.Missing {
			if mm.Doctype == dt && mm.CanCreate {
				list = append(list, mm)
			}
		}
		if len(list) == 0 {
			continue
		}
		var buf bytes.Buffer
		w := csv.NewWriter(&buf)
		switch dt {
		case "UOM":
			w.Write([]string{"code", "description", "status"})
		case "HSNCode":
			w.Write([]string{"code", "hsn", "status"})
		case "Location":
			w.Write([]string{"code", "name", "type", "legal_entity", "status"})
		default:
			w.Write([]string{"code", "name", "status"})
		}
		for _, mm := range list {
			v := mm.Value
			switch dt {
			case "UOM":
				w.Write([]string{v, v, "Active"})
			case "HSNCode":
				v = strings.ReplaceAll(v, " ", "")
				w.Write([]string{v, v, "Active"})
			case "Location":
				w.Write([]string{"", v, "Store", m.legal[0], "Active"})
			default:
				w.Write([]string{"", v, "Active"})
			}
		}
		w.Flush()
		res, err := BulkImportCSVContext(ctx, m.tenantID, dt, &buf, userID, role, false)
		if err != nil {
			for _, mm := range list {
				mm.Why = migrationErrText(err)
			}
			continue
		}
		failed := map[int]string{}
		for _, e := range res.Errors {
			failed[e.RowNumber] = e.Message
		}
		for i, mm := range list {
			// The importer numbers rows as file lines: the header is line 1.
			if msg, bad := failed[i+2]; bad {
				mm.Why = "not made: " + msg
				continue
			}
			mm.Created = "made"
			made++
		}
	}
	if made == 0 {
		return "Loading"
	}
	return fmt.Sprintf("Loading · %d missing masters made", made)
}

// claimMigrationRun lets one request step a run at a time.
func claimMigrationRun(schema, id, userID string) (bool, error) {
	now := time.Now().UTC()
	res, err := db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('lease_until', $1::text), updated_by = $5
		WHERE id = $2 AND doctype = 'ImportJob' AND data->>'doctype_name' = $3 AND COALESCE(data->>'lease_until', '') < $4`, schema),
		now.Add(migrationLease).Format(time.RFC3339), id, MigrationRunKind, now.Format(time.RFC3339), userID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func releaseMigrationRun(schema, id, userID string) {
	_, _ = db.DB.Exec(fmt.Sprintf(`UPDATE %s.documents SET data = data || '{"lease_until": ""}'::jsonb, updated_by = $3
		WHERE id = $1 AND doctype = 'ImportJob' AND data->>'doctype_name' = $2`, schema), id, MigrationRunKind, userID)
}

// ContinueMigrationRun takes the run's next step: stage, validate, preview,
// approve, commit or reconcile the first part not done. A step that waits
// (a checker's approval, a large batch working in the background) leaves the
// run as it is; the screen asks again.
func ContinueMigrationRun(ctx context.Context, tenantID, id, userID, role string) (map[string]interface{}, error) {
	run, rep, err := loadMigrationRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	if st := run["status"]; st != MigrationLoading && st != MigrationWaiting {
		return run, nil
	}
	m, err := newMigrationMatcher(tenantID)
	if err != nil {
		return nil, err
	}
	ok, err := claimMigrationRun(m.schema, id, userID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return run, nil // another request is stepping it
	}
	defer releaseMigrationRun(m.schema, id, userID)
	var part *MigrationPart
	for _, p := range rep.Parts {
		if p.Doctype != "" && p.State != MigrationDone {
			part = p
			break
		}
	}
	if part == nil {
		done, rows := 0, 0
		for _, p := range rep.Parts {
			done += p.Counts.Committed
			rows += p.Counts.Invalid + p.Counts.Duplicate + p.Counts.Failed
		}
		msg := fmt.Sprintf("Done · %d rows loaded", done)
		if rows > 0 {
			msg += fmt.Sprintf(" · %d rows not loaded", rows)
		}
		if err := saveMigrationRun(tenantID, id, MigrationDone, rep, msg, map[string]interface{}{"finished_at": time.Now().UTC().Format(time.RFC3339)}); err != nil {
			return nil, err
		}
		return GetWorkbookRun(tenantID, MigrationRunKind, id)
	}
	name, _ := run["file_name"].(string)
	status, msg := MigrationLoading, fmt.Sprintf("Loading %s", part.Name)
	waiting, stepErr := m.step(ctx, id, name, part, userID, role)
	if waiting {
		status, msg = MigrationWaiting, fmt.Sprintf("%s waits for approval in Import batches", part.Name)
	}
	if stepErr != nil {
		msg = fmt.Sprintf("%s stopped: %s", part.Name, migrationErrText(stepErr))
	}
	if err := saveMigrationRun(tenantID, id, status, rep, msg, nil); err != nil {
		return nil, err
	}
	if stepErr != nil {
		return nil, stepErr
	}
	return GetWorkbookRun(tenantID, MigrationRunKind, id)
}

func migrationErrText(err error) string {
	if ve, ok := err.(*ValidationError); ok {
		return ve.Message
	}
	return err.Error()
}

// step takes one step on a part. waiting: it waits for a checker.
func (m *migrationMatcher) step(ctx context.Context, runID, fileName string, p *MigrationPart, userID, role string) (bool, error) {
	if p.BatchID == "" {
		return false, m.stage(ctx, runID, fileName, p, userID, role)
	}
	v, err := LoadImportBatch(m.tenantID, p.BatchID)
	if err != nil {
		return false, err
	}
	if v.WorkLive {
		p.Stage = v.Stage
		return false, nil
	}
	if v.Work != nil {
		v, err = ResumeImportBatch(ctx, m.tenantID, p.BatchID, userID, role)
		if err != nil {
			return false, err
		}
		p.Stage = v.Stage
		return false, nil
	}
	switch v.Stage {
	case ImportStageParsed, ImportStageValidating:
		v, err = RunImportBatchStep(ctx, m.tenantID, v.ID, "validate", userID, role)
	case ImportStageValidated:
		if v.Counts.Valid == 0 {
			m.finishBatch(p, v, "no row could be loaded - see the batch's errors")
			return false, nil
		}
		v, err = PreviewImportBatch(ctx, m.tenantID, v.ID)
	case ImportStagePreviewed:
		v, err = ApproveImportBatch(ctx, m.tenantID, v.ID, userID, role)
	case ImportStagePendingApproval:
		p.Stage = v.Stage
		return true, nil
	case ImportStageApproved, ImportStageCommitting:
		v, err = RunImportBatchStep(ctx, m.tenantID, v.ID, "commit", userID, role)
	case ImportStageCommitted:
		v, err = RunImportBatchStep(ctx, m.tenantID, v.ID, "reconcile", userID, role)
	default: // reconciled, rejected, expired
		m.finishBatch(p, v, "")
		return false, nil
	}
	if err != nil {
		return false, err
	}
	p.Stage = v.Stage
	if v.Stage == ImportStageReconciled || v.Stage == ImportStageRejected || v.Stage == ImportStageExpired {
		m.finishBatch(p, v, "")
	}
	return v.Stage == ImportStagePendingApproval, nil
}

// finishBatch adds a finished batch's counts to its part and moves the part
// to its next level, or done.
func (m *migrationMatcher) finishBatch(p *MigrationPart, v *ImportBatchView, why string) {
	c := v.Counts
	p.Counts.Rows += c.Rows
	p.Counts.Valid += c.Valid
	p.Counts.Invalid += c.Invalid
	p.Counts.Duplicate += c.Duplicate
	p.Counts.New += c.New
	p.Counts.Update += c.Update
	p.Counts.Committed += c.Committed
	p.Counts.Failed += c.Failed
	p.Stage, p.BatchID = v.Stage, ""
	if why == "" && v.Stage != ImportStageReconciled {
		why = "batch " + strings.ToLower(v.Stage)
	}
	if p.Level+1 < p.Levels && v.Stage == ImportStageReconciled {
		p.Level++
		return
	}
	p.State = MigrationDone
	p.Result = fmt.Sprintf("%d loaded", p.Counts.Committed)
	if bad := p.Counts.Invalid + p.Counts.Duplicate + p.Counts.Failed; bad > 0 {
		p.Result += fmt.Sprintf(" · %d not loaded", bad)
	}
	if why != "" {
		p.Result += " · " + why
	}
}

// partTable reads a part's table from the run's file again.
func (m *migrationMatcher) partTable(fileName string, data []byte, key string) (*migrationTable, error) {
	tables, _, _, _, err := migrationTables(fileName, data)
	if err != nil {
		return nil, err
	}
	for _, t := range tables {
		if t.key == key {
			return t, nil
		}
	}
	return nil, importBatchErr("DATAIM-0481", "the run's file no longer has the table %s", key)
}

// stage builds the part's current level as a CSV of field-named columns and
// stages it: the names of masters become their codes, codes the file does
// not give come from a record already loaded under the same name (so a
// second run of the same files changes nothing), and a table that names its
// own rows as parents loads parents first, one level per batch.
func (m *migrationMatcher) stage(ctx context.Context, runID, fileName string, p *MigrationPart, userID, role string) error {
	_, data, err := GetWorkbookRunFile(m.tenantID, MigrationRunKind, runID)
	if err != nil {
		return err
	}
	t, err := m.partTable(fileName, data, p.Key)
	if err != nil {
		return err
	}
	cols := migrationLoadedColumns(p)
	var fields []string
	readers := map[string]string{}
	at := map[string]int{}
	for _, c := range cols {
		at[c.field] = len(fields)
		fields, readers[c.field] = append(fields, c.field), c.reader
	}
	addField := func(f string) {
		if _, ok := at[f]; !ok {
			at[f] = len(fields)
			fields = append(fields, f)
		}
	}
	if p.Numbered {
		addField("code")
	}
	for f := range p.Derive {
		addField(f)
	}
	for f := range p.Fill {
		addField(f)
	}
	recs := make([][]string, len(t.rows))
	for i, r := range t.rows {
		rec := make([]string, len(fields))
		for _, c := range cols {
			rec[at[c.field]] = r[c.i]
		}
		for f, from := range p.Derive {
			if rec[at[f]] == "" {
				rec[at[f]] = rec[at[from]]
			}
		}
		for f, v := range p.Fill {
			if rec[at[f]] == "" {
				rec[at[f]] = v
			}
		}
		recs[i] = rec
	}
	// The masters each row names, as their codes.
	for f, ref := range migrationRefs[p.Doctype] {
		j, ok := at[f]
		if !ok || ref == "HSNCode" { // an HSN code is written as itself
			continue
		}
		idx, err := m.loadIndex(ref, true)
		if err != nil {
			return err
		}
		for _, rec := range recs {
			if c, _ := idx.resolve(rec[j]); c != "" {
				rec[j] = c
			}
		}
	}
	// Codes from records already loaded.
	if j, ok := at["code"]; ok && p.Numbered {
		own, err := m.loadIndex(p.Doctype, true)
		if err != nil {
			return err
		}
		val := func(rec []string, f string) string {
			if k, ok := at[f]; ok {
				return rec[k]
			}
			return ""
		}
		for _, rec := range recs {
			if rec[j] != "" {
				continue
			}
			var code string
			switch p.Doctype {
			case "Customer":
				if d := migrationPhone(val(rec, "phone")); d != "" {
					code = own.keys["phone:"+d]
				}
				if e := strings.ToLower(val(rec, "email")); code == "" && e != "" {
					code = own.keys["email:"+e]
				}
			case "Vendor":
				if g := strings.ToUpper(val(rec, "gstin")); g != "" {
					code = own.keys["gstin:"+g]
				}
			}
			if code == "" {
				if c := own.names[masterNameKey(val(rec, "name"))]; len(c) == 1 {
					code = c[0]
				}
			}
			rec[j] = code
		}
	}
	// Levels: a row whose parent is another row of this table loads after it.
	level := make([]int, len(recs))
	p.Levels = 1
	for f, ref := range migrationRefs[p.Doctype] {
		j, ok := at[f]
		if !ok || ref != p.Doctype {
			continue
		}
		byName := map[string]int{}
		for i, rec := range recs {
			for _, k := range []string{"name", "code"} {
				if c, ok := at[k]; ok && rec[c] != "" {
					byName[masterNameKey(rec[c])] = i
				}
			}
		}
		var depth func(i, guard int) int
		depth = func(i, guard int) int {
			if guard >= migrationMaxLevels-1 {
				return migrationMaxLevels - 1
			}
			parent, ok := byName[masterNameKey(recs[i][j])]
			if recs[i][j] == "" || !ok || parent == i {
				return 0
			}
			return depth(parent, guard+1) + 1
		}
		for i := range recs {
			level[i] = depth(i, 0)
			p.Levels = max(p.Levels, level[i]+1)
		}
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write(fields)
	rows := 0
	for i, rec := range recs {
		if level[i] == p.Level {
			w.Write(rec)
			rows++
		}
	}
	w.Flush()
	if rows == 0 {
		p.Level++
		if p.Level >= p.Levels {
			p.State, p.Result = MigrationDone, fmt.Sprintf("%d loaded", p.Counts.Committed)
		}
		return nil
	}
	picks := make([]ImportColumnPick, len(fields))
	for i, f := range fields {
		picks[i] = ImportColumnPick{Header: f, Field: f, Reader: readers[f]}
	}
	batchName := fmt.Sprintf("%s · %s.csv", strings.TrimSuffix(fileName, path.Ext(fileName)), p.Name)
	if p.Levels > 1 {
		batchName = fmt.Sprintf("%s · %s level %d.csv", strings.TrimSuffix(fileName, path.Ext(fileName)), p.Name, p.Level+1)
	}
	v, err := StageImportBatchWithColumns(ctx, m.tenantID, p.Doctype, bytes.NewReader(buf.Bytes()), batchName, userID, role, picks)
	if err != nil {
		p.State, p.Result = MigrationDone, "not loaded: "+migrationErrText(err)
		return nil
	}
	if !containsString(p.Batches, v.ID) {
		p.Batches = append(p.Batches, v.ID)
	}
	p.Stage = v.Stage
	// The same rows were staged before (an earlier run of the same files):
	// that batch's work stands, and is not counted again.
	if v.AlreadyStaged && (v.Stage == ImportStageReconciled || v.Stage == ImportStageRejected || v.Stage == ImportStageExpired) {
		if v.Stage == ImportStageReconciled && p.Level+1 < p.Levels {
			p.Level++
			return nil
		}
		p.State = MigrationDone
		p.Result = fmt.Sprintf("already loaded by batch %s", v.ID)
		if v.Stage != ImportStageReconciled {
			p.Result = fmt.Sprintf("the same rows were %s in batch %s", strings.ToLower(v.Stage), v.ID)
		}
		return nil
	}
	p.BatchID, p.State = v.ID, MigrationLoading
	return nil
}
