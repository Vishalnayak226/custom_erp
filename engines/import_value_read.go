package engines

import (
	"regexp"
	"strconv"
	"strings"
)

// Item 419.3 (ask 419, smart migration): a cell is read the way the system
// that exported it wrote it. Each reader takes one cell and returns it the way
// ERP stores it; a cell a reader cannot read comes back exactly as written, so
// the field's own check (ValidateDocument) names the bad value instead of a
// reader hiding it. A reader runs only on a column the user confirmed with it
// (ImportColumnPick.Reader); a file staged without a column map is read as
// before.

// The readers a confirmed column can carry.
const (
	ImportReaderAmount  = "amount"   // 1,23,456.50 · Rs. 500 · (250) · 1,200 Dr · 300 Cr
	ImportReaderDateDMY = "date_dmy" // 03-04-2025 is 3 April
	ImportReaderDateMDY = "date_mdy" // 03-04-2025 is 4 March
	ImportReaderDateYMD = "date_ymd" // 2025-04-03, 2025/04/03
	ImportReaderYesNo   = "yesno"    // Yes / No / Y / N / 1 / 0 / Active / Inactive
	ImportReaderOption  = "option"   // a Select value in any case or spacing
)

// importReaderFieldtype is the field type each reader may be used on.
var importReaderFieldtype = map[string]string{
	ImportReaderAmount: "Number", ImportReaderDateDMY: "Date", ImportReaderDateMDY: "Date",
	ImportReaderDateYMD: "Date", ImportReaderYesNo: "Check", ImportReaderOption: "Select",
}

// importReaderDateOrder is the date order each date reader reads in.
var importReaderDateOrder = map[string]string{
	ImportReaderDateDMY: DateOrderDMY, ImportReaderDateMDY: DateOrderMDY, ImportReaderDateYMD: DateOrderYMD,
}

// ImportReaderLabels names each reader in a few words for the screen.
var ImportReaderLabels = map[string]string{
	ImportReaderAmount: "Amounts", ImportReaderDateDMY: "Day first", ImportReaderDateMDY: "Month first",
	ImportReaderDateYMD: "Year first", ImportReaderYesNo: "Yes / No", ImportReaderOption: "Any case",
}

// readImportCell reads one trimmed cell with a confirmed column's reader.
func readImportCell(p ImportColumnPick, v string) string {
	if v == "" || p.Reader == "" {
		return v
	}
	switch p.Reader {
	case ImportReaderAmount:
		if n, ok := readImportAmount(v); ok {
			return n
		}
	case ImportReaderDateDMY, ImportReaderDateMDY, ImportReaderDateYMD:
		if iso, err := ParseDateInOrder(v, importReaderDateOrder[p.Reader]); err == nil {
			return iso
		}
	case ImportReaderYesNo:
		if b, ok := readImportYesNo(v); ok {
			return b
		}
	case ImportReaderOption:
		if o, ok := readImportOption(v, p.Options); ok {
			return o
		}
	}
	return v
}

var (
	importAmountCurrency = regexp.MustCompile(`(?i)^(₹|rs\.?|inr)\s*|\s*(₹|rs\.?|inr)$`)
	importAmountDrCr     = regexp.MustCompile(`(?i)\s*(dr|cr)\.?$`)
)

// readImportAmount reads an amount as accounting and billing software exports
// it: Indian or western digit grouping, a currency mark before or after, a
// negative in brackets or with a trailing minus, and a Dr / Cr suffix - Dr
// reads as plus, Cr as minus, the way a ledger balance carries its side. The
// result is a plain number (isPlainNumber), with no trailing zeros added.
func readImportAmount(v string) (string, bool) {
	s := strings.TrimSpace(strings.ReplaceAll(v, " ", " "))
	neg := false
	if m := importAmountDrCr.FindStringSubmatch(s); m != nil {
		neg = strings.EqualFold(m[1], "cr")
		s = strings.TrimSpace(s[:len(s)-len(m[0])])
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg = !neg
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	s = strings.TrimSpace(importAmountCurrency.ReplaceAllString(s, ""))
	if strings.HasSuffix(s, "-") && !strings.HasPrefix(s, "-") {
		neg = !neg
		s = strings.TrimSpace(strings.TrimSuffix(s, "-"))
	}
	if strings.HasPrefix(s, "-") {
		neg = !neg
		s = strings.TrimSpace(s[1:])
	}
	s = strings.NewReplacer(",", "", " ", "", "'", "").Replace(s)
	if s == "" || strings.ContainsAny(s, "eE+-") {
		return v, false
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || !isPlainNumber(s) {
		return v, false
	}
	if neg && n != 0 {
		n = -n
	}
	return strconv.FormatFloat(n, 'f', -1, 64), true
}

var importYesNo = map[string]string{
	"yes": "true", "y": "true", "true": "true", "1": "true", "active": "true", "on": "true", "t": "true",
	"no": "false", "n": "false", "false": "false", "0": "false", "inactive": "false", "off": "false", "f": "false",
}

// readImportYesNo reads a yes / no cell as a Check field stores it.
func readImportYesNo(v string) (string, bool) {
	b, ok := importYesNo[strings.ToLower(strings.TrimSpace(v))]
	return b, ok
}

// importOptionKey is a Select value reduced to its letters and digits, lower
// case, so "Non GST", "non-gst" and "NON_GST" are the same value.
func importOptionKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// readImportOption returns the one option a cell names in any case or
// spacing. Two options that reduce to the same key are never chosen between.
func readImportOption(v string, options []string) (string, bool) {
	key := importOptionKey(v)
	if key == "" {
		return v, false
	}
	found := ""
	for _, o := range options {
		if importOptionKey(o) == key {
			if found != "" && found != o {
				return v, false
			}
			found = o
		}
	}
	return found, found != ""
}

// importSelectOptions splits a Select field's options as ValidateDocument does.
func importSelectOptions(options string) []string {
	var out []string
	for _, o := range strings.Split(options, ",") {
		if o = strings.TrimSpace(o); o != "" {
			out = append(out, o)
		}
	}
	return out
}

// importDateEvidence reads a column's numeric NN/NN/YYYY dates: whether some
// can only be day first (first part above 12), some only month first (second
// part above 12), and one example that fits both.
var importNumericDate = regexp.MustCompile(`^(\d{1,2})[-/.](\d{1,2})[-/.](\d{2}|\d{4})$`)

func importDateEvidence(cells []string) (dayFirst, monthFirst bool, ambiguous string) {
	for _, c := range cells {
		m := importNumericDate.FindStringSubmatch(strings.TrimSpace(c))
		if m == nil {
			continue
		}
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		switch {
		case a > 12 && b <= 12:
			dayFirst = true
		case b > 12 && a <= 12:
			monthFirst = true
		case a <= 12 && b <= 12 && a != b && ambiguous == "":
			ambiguous = strings.TrimSpace(c)
		}
	}
	return dayFirst, monthFirst, ambiguous
}
