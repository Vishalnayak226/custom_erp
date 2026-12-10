package engines

// 419.8 (ask 437): full history. A migration run of its own kind posts the old
// system's past documents - sales and purchase invoices, receipts, payments,
// credit and debit notes, journals, stock movements - from a start date to the
// cut-over, then ties the result out against the old system's own closing
// figures and locks the periods.
//
// Owner's decisions (2026-12-03, "All recommended approved"):
//   - each past document keeps its original number and date, in a series of
//     its own per source and year (a MigratedVoucher); the ERP's own series go
//     on from cut-over untouched;
//   - the tie-out is ledgers to the paisa, stock quantities exact, stock value
//     within Rs 1 a SKU;
//   - mode, posting context, documents in date order, tie-out and lock, screen.
//
// Opening at cut-over (340.10, finance_opening_balances.go) and history are the
// two modes; loading both is refused both ways: history needs the opening as on
// the day before its start (or none), and an opening at any other date is
// refused while history is loaded (historyOpeningRefusal).
//
// Side effects are off because nothing here passes the document pipeline:
// each past document is written straight in, as the 340.10 opening writes its
// bills, so no hook runs - no message, IRN, e-way bill, loyalty, channel push,
// reorder or approval. What it does write goes through the one point each
// ledger has: PostDoubleEntryTx (closed periods, blocked accounts, idempotency
// key), PostInventoryLedgerWithVoucherTx + writeStockLedgerLinesInTx (stock and
// its ledger, idempotency key) and blendIntoCostTx (moving average). A replay
// posts nothing twice: a voucher is one transaction, keyed by its date, type
// and number, and a voucher already on record is skipped.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"log"
	"math"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"wholeops_erp/db"
)

const (
	MigrationHistoryKind     = "MigrationHistory"
	migrationHistoryFileKind = "MigrationHistoryFile"
	MigratedVoucherDoctype   = "MigratedVoucher"
	// HistoryMaxBytes is one upload: a day book zips to a tenth of its size.
	HistoryMaxBytes    = 20 << 20
	historyMaxUnpacked = 256 << 20
	historySlice       = 20 * time.Second
	// historyValueTolerance is the stock value a SKU may differ by (owner, 2026-12-03).
	historyValueTolerance = 100
)

// History run statuses.
const (
	HistoryChecked   = "Checked"
	HistoryPosting   = "Posting"
	HistoryPosted    = "Posted"
	HistoryMismatch  = "Mismatch"
	HistoryDone      = "Done"
	HistoryDiscarded = "Discarded"
)

// Voucher classes: what a source's voucher type does here.
const (
	vcOpeningStock = "Opening stock"
	vcJournal      = "Journal"
	vcContra       = "Contra"
	vcSales        = "Sales"
	vcPurchase     = "Purchase"
	vcReceipt      = "Receipt"
	vcPayment      = "Payment"
	vcCreditNote   = "Credit note"
	vcDebitNote    = "Debit note"
	vcStock        = "Stock journal"
	vcSkip         = "Not posted"
)

// HistoryClasses are the classes the owner may give a voucher type.
var HistoryClasses = []string{vcJournal, vcContra, vcSales, vcPurchase, vcReceipt, vcPayment, vcCreditNote, vcDebitNote, vcStock, vcSkip}

// historyClassOrder is the order within one day (owner, 2026-12-03): journals,
// invoices (purchases before sales, so stock comes in first), receipts and
// payments, credit and debit notes, stock movements last.
var historyClassOrder = map[string]int{vcOpeningStock: 0, vcJournal: 1, vcContra: 1, vcPurchase: 2, vcSales: 3,
	vcReceipt: 4, vcPayment: 4, vcCreditNote: 5, vcDebitNote: 5, vcStock: 6}

// HistoryLedgerLine is one ledger amount of a past document, in paise
// (Amount > 0 debit, < 0 credit).
type HistoryLedgerLine struct {
	Ledger  string        `json:"ledger"`
	Account string        `json:"account,omitempty"` // an ERP account code the source gave
	Amount  int64         `json:"amount"`
	Bills   []HistoryBill `json:"bills,omitempty"`
}

// HistoryBill is one bill-wise allocation of a party line (Amount as the line's).
type HistoryBill struct {
	Ref    string `json:"ref"`
	Kind   string `json:"kind"` // new, against, advance, onaccount
	Amount int64  `json:"amount"`
}

// HistoryStockLine is one item line: Qty and Value are sizes; Dir is +1 in,
// -1 out, 0 when the source does not say (the class decides).
type HistoryStockLine struct {
	Item   string  `json:"item"`
	Godown string  `json:"godown,omitempty"`
	Qty    float64 `json:"qty"`
	Value  int64   `json:"value"`
	Dir    int     `json:"dir,omitempty"`
}

// HistoryVoucher is one past document as the source gave it.
type HistoryVoucher struct {
	Date      string              `json:"date"`
	Type      string              `json:"type"`
	Number    string              `json:"number"`
	Party     string              `json:"party,omitempty"`
	Narration string              `json:"narration,omitempty"`
	Ledgers   []HistoryLedgerLine `json:"ledgers,omitempty"`
	Stock     []HistoryStockLine  `json:"stock,omitempty"`
	Seq       int                 `json:"seq"`
	Where     string              `json:"where,omitempty"` // file and row, for messages
}

// HistoryChoices are the owner's answers on the screen.
type HistoryChoices struct {
	Ledgers   map[string]string `json:"ledgers,omitempty"`   // ledger name -> ERP account code
	Types     map[string]string `json:"types,omitempty"`     // voucher type -> class
	Items     map[string]string `json:"items,omitempty"`     // item name -> SKU
	Locations map[string]string `json:"locations,omitempty"` // godown -> location code
	Location  string            `json:"location,omitempty"`  // for lines with no godown
}

// HistoryUnknown is a name the run could not place, with how often it appears.
type HistoryUnknown struct {
	Kind  string `json:"kind"` // ledger, type, item, location
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// HistoryReport is what a check found.
type HistoryReport struct {
	Source       string           `json:"source"`
	StartDate    string           `json:"start_date"`
	CutoverDate  string           `json:"cutover_date"`
	Vouchers     int              `json:"vouchers"`
	ByClass      map[string]int   `json:"by_class"`
	First        string           `json:"first,omitempty"`
	Last         string           `json:"last,omitempty"`
	Unknown      []HistoryUnknown `json:"unknown"`
	Problems     []string         `json:"problems"`
	ProblemCount int              `json:"problem_count"`
	Notes        []string         `json:"notes"`
}

// HistoryDiff is one tie-out line that does not agree.
type HistoryDiff struct {
	Kind   string `json:"kind"` // ledger, stock
	Name   string `json:"name"`
	Source string `json:"source"`
	ERP    string `json:"erp"`
	Note   string `json:"note,omitempty"`
}

// HistoryTieOut is the closing comparison at cut-over.
type HistoryTieOut struct {
	At          string        `json:"at"`
	Accounts    int           `json:"accounts"`
	SKUs        int           `json:"skus"`
	Diffs       []HistoryDiff `json:"diffs"`
	ValueOnly   int           `json:"value_only"` // SKUs whose quantity agrees but value does not
	Matched     bool          `json:"matched"`
	OpenBills   string        `json:"open_bills,omitempty"`
	LockedNames []string      `json:"locked,omitempty"`
}

type historyClosingStock struct {
	Item  string  `json:"item"`
	Qty   float64 `json:"qty"`
	Value int64   `json:"value"`
}

type historyClosing struct {
	Ledgers map[string]int64      `json:"ledgers"` // ledger -> closing (Dr +)
	Stock   []historyClosingStock `json:"stock"`
	File    string                `json:"file"`
}

func historyRefusal(format string, a ...interface{}) error {
	return importBatchErr("DATAIM-0494", format, a...)
}

const uploadHistory UploadKind = "history file (.xml, .xlsx, .csv, or a .zip of them)"

// ---- reading -----------------------------------------------------------------

// readHistoryUpload reads every voucher in an upload: Tally XML (vouchers,
// and stock items' opening stock) and sheets with one row per voucher line.
func readHistoryUpload(name string, data []byte) ([]HistoryVoucher, []string, error) {
	if len(data) == 0 {
		return nil, nil, uploadRefused(uploadHistory, "the file is empty")
	}
	if len(data) > HistoryMaxBytes {
		return nil, nil, uploadRefused(uploadHistory, fmt.Sprintf("it is larger than %d MB - zip it, or send a year at a time", HistoryMaxBytes>>20))
	}
	var out []HistoryVoucher
	var notes []string
	add := func(n string, b []byte) error {
		vs, ns, err := readHistoryFile(n, b)
		if err != nil {
			return err
		}
		for i := range vs {
			vs[i].Seq = len(out)
			out = append(out, vs[i])
		}
		notes = append(notes, ns...)
		return nil
	}
	if strings.EqualFold(path.Ext(name), ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, nil, uploadRefused(uploadHistory, "the zip cannot be opened")
		}
		var total uint64
		for _, f := range zr.File {
			if f.FileInfo().IsDir() || strings.HasPrefix(path.Base(f.Name), ".") || strings.Contains(f.Name, "__MACOSX") {
				continue
			}
			total += f.UncompressedSize64
			if total > historyMaxUnpacked {
				return nil, nil, uploadRefused(uploadHistory, fmt.Sprintf("the zip unpacks to more than %d MB", historyMaxUnpacked>>20))
			}
			rc, err := f.Open()
			if err != nil {
				return nil, nil, uploadRefused(uploadHistory, f.Name+" in the zip cannot be read")
			}
			b, err := io.ReadAll(io.LimitReader(rc, historyMaxUnpacked+1))
			rc.Close()
			if err != nil || len(b) > historyMaxUnpacked {
				return nil, nil, uploadRefused(uploadHistory, f.Name+" in the zip cannot be read")
			}
			if err := add(f.Name, b); err != nil {
				return nil, nil, err
			}
		}
	} else if err := add(name, data); err != nil {
		return nil, nil, err
	}
	if len(out) == 0 {
		why := "no vouchers in it"
		if len(notes) > 0 {
			why += " (" + strings.Join(notes, "; ") + ")"
		}
		return nil, nil, uploadRefused(uploadHistory, why)
	}
	return out, notes, nil
}

func readHistoryFile(name string, data []byte) ([]HistoryVoucher, []string, error) {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if strings.EqualFold(path.Ext(base), ".xml") {
		text, err := migrationText(data)
		if err != nil {
			return nil, nil, uploadRefused(uploadHistory, base+": "+err.Error())
		}
		return readTallyVouchers(base, text)
	}
	tables, notes, err := readMigrationFile(name, data, 1)
	if err != nil {
		return nil, nil, err
	}
	var out []HistoryVoucher
	for _, t := range tables {
		vs, ns := readHistorySheet(t)
		out = append(out, vs...)
		notes = append(notes, ns...)
	}
	return out, notes, nil
}

type tallyBillXML struct {
	Name   string `xml:"NAME"`
	Type   string `xml:"BILLTYPE"`
	Amount string `xml:"AMOUNT"`
}

type tallyLedgerXML struct {
	Name   string         `xml:"LEDGERNAME"`
	Amount string         `xml:"AMOUNT"`
	Bills  []tallyBillXML `xml:"BILLALLOCATIONS.LIST"`
}

type tallyBatchXML struct {
	Godown string `xml:"GODOWNNAME"`
	Qty    string `xml:"ACTUALQTY"`
	Amount string `xml:"AMOUNT"`
	OpenQ  string `xml:"OPENINGBALANCE"`
	OpenV  string `xml:"OPENINGVALUE"`
}

type tallyInvXML struct {
	Item     string           `xml:"STOCKITEMNAME"`
	Positive string           `xml:"ISDEEMEDPOSITIVE"`
	Qty      string           `xml:"ACTUALQTY"`
	Billed   string           `xml:"BILLEDQTY"`
	Amount   string           `xml:"AMOUNT"`
	Batches  []tallyBatchXML  `xml:"BATCHALLOCATIONS.LIST"`
	Ledgers  []tallyLedgerXML `xml:"ACCOUNTINGALLOCATIONS.LIST"`
}

type tallyVoucherXML struct {
	VchType   string           `xml:"VCHTYPE,attr"`
	Date      string           `xml:"DATE"`
	TypeName  string           `xml:"VOUCHERTYPENAME"`
	Number    string           `xml:"VOUCHERNUMBER"`
	Party     string           `xml:"PARTYLEDGERNAME"`
	Narration string           `xml:"NARRATION"`
	Cancelled string           `xml:"ISCANCELLED"`
	Optional  string           `xml:"ISOPTIONAL"`
	Ledgers   []tallyLedgerXML `xml:"ALLLEDGERENTRIES.LIST"`
	Ledgers2  []tallyLedgerXML `xml:"LEDGERENTRIES.LIST"`
	Inv       []tallyInvXML    `xml:"ALLINVENTORYENTRIES.LIST"`
	Inv2      []tallyInvXML    `xml:"INVENTORYENTRIES.LIST"`
	InvIn     []tallyInvXML    `xml:"INVENTORYENTRIESIN.LIST"`
	InvOut    []tallyInvXML    `xml:"INVENTORYENTRIESOUT.LIST"`
}

type tallyStockItemXML struct {
	Name    string          `xml:"NAME,attr"`
	Name2   string          `xml:"NAME"`
	OpenQ   string          `xml:"OPENINGBALANCE"`
	OpenV   string          `xml:"OPENINGVALUE"`
	Batches []tallyBatchXML `xml:"BATCHALLOCATIONS.LIST"`
}

// tallySigned is a Tally XML amount the ERP's way: Tally writes a debit as a
// negative number, so the sign turns.
func tallySigned(s string) (int64, bool) {
	p, ok := historyAmount(s)
	return -p, ok
}

// historyAmount reads "1,180.00", "-1180", "1180.00 Dr", "500 Cr", "(500)" as
// signed paise (Dr and plain positive +, Cr and negative -).
func historyAmount(s string) (int64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, ",", ""), "₹", ""))
	s = strings.TrimSpace(strings.TrimPrefix(s, "Rs."))
	if s == "" {
		return 0, true
	}
	sign := int64(1)
	low := strings.ToLower(s)
	switch {
	case strings.HasSuffix(low, "dr"):
		s = strings.TrimSpace(s[:len(s)-2])
	case strings.HasSuffix(low, "cr"):
		s, sign = strings.TrimSpace(s[:len(s)-2]), -1
	}
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		s, sign = s[1:len(s)-1], -sign
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return sign * int64(math.Round(f*100)), true
}

// historyQty reads "10 Nos", "-2.500 Kg", "12" as a number.
func historyQty(s string) (float64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" {
		return 0, true
	}
	if f := strings.Fields(s); len(f) > 0 {
		s = f[0]
	}
	if i := strings.Index(s, "/"); i > 0 { // "10/Nos" rates are not quantities
		s = s[:i]
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func historyDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) == 8 && strings.Trim(s, "0123456789") == "" { // Tally: 20250401
		if t, err := time.Parse("20060102", s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	if len(s) > 10 && s[4] == '-' { // 2025-04-01T00:00:00 or 2025-04-01 00:00:00
		s = s[:10]
	}
	for _, layout := range []string{"2-1-06", "2/1/06", "2.1.2006", "2-Jan-2006", "2 Jan 2006", "Jan 2, 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	if d, ok := parseTallyDate(s); ok {
		return d, true
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && n > 20000 && n < 80000 { // Excel serial day
		return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n)).Format("2006-01-02"), true
	}
	return "", false
}

func tallyLedgerLines(src []tallyLedgerXML) []HistoryLedgerLine {
	var out []HistoryLedgerLine
	for _, l := range src {
		name := strings.TrimSpace(l.Name)
		amt, ok := tallySigned(l.Amount)
		if name == "" || !ok || amt == 0 {
			continue
		}
		line := HistoryLedgerLine{Ledger: name, Amount: amt}
		for _, b := range l.Bills {
			ba, ok := tallySigned(b.Amount)
			if !ok || ba == 0 {
				continue
			}
			kind := "new"
			switch k := strings.ToLower(strings.TrimSpace(b.Type)); {
			case strings.HasPrefix(k, "agst"), strings.HasPrefix(k, "against"):
				kind = "against"
			case strings.HasPrefix(k, "adv"):
				kind = "advance"
			case strings.HasPrefix(k, "on acc"):
				kind = "onaccount"
			}
			line.Bills = append(line.Bills, HistoryBill{Ref: strings.TrimSpace(b.Name), Kind: kind, Amount: ba})
		}
		out = append(out, line)
	}
	return out
}

func tallyStockLines(src []tallyInvXML, dir int) ([]HistoryStockLine, []HistoryLedgerLine) {
	var out []HistoryStockLine
	var ledgers []HistoryLedgerLine
	for _, e := range src {
		item := strings.TrimSpace(e.Item)
		if item == "" {
			continue
		}
		ledgers = append(ledgers, tallyLedgerLines(e.Ledgers)...)
		d := dir
		if d == 0 {
			switch strings.ToLower(strings.TrimSpace(e.Positive)) {
			case "yes":
				d = 1
			case "no":
				d = -1
			}
		}
		if len(e.Batches) > 0 {
			for _, b := range e.Batches {
				q, _ := historyQty(b.Qty)
				v, _ := historyAmount(b.Amount)
				if q == 0 {
					continue
				}
				out = append(out, HistoryStockLine{Item: item, Godown: strings.TrimSpace(b.Godown), Qty: math.Abs(q), Value: absInt64(v), Dir: d})
			}
			continue
		}
		q, _ := historyQty(firstNonEmpty(e.Qty, e.Billed))
		v, _ := historyAmount(e.Amount)
		if q != 0 {
			out = append(out, HistoryStockLine{Item: item, Qty: math.Abs(q), Value: absInt64(v), Dir: d})
		}
	}
	return out, ledgers
}

// readTallyVouchers reads a Tally XML: every VOUCHER (cancelled and optional
// ones left out), and every STOCKITEM's opening stock as one Opening stock
// voucher dated by the run.
func readTallyVouchers(file, text string) ([]HistoryVoucher, []string, error) {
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
	var out []HistoryVoucher
	opening := HistoryVoucher{Type: vcOpeningStock, Number: "Opening stock", Where: file}
	cancelled, optional, n := 0, 0, 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, uploadRefused(uploadHistory, fmt.Sprintf("%s cannot be read as XML: %v", file, err))
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch strings.ToUpper(se.Name.Local) {
		case "VOUCHER":
			var v tallyVoucherXML
			if err := dec.DecodeElement(&v, &se); err != nil {
				return nil, nil, uploadRefused(uploadHistory, fmt.Sprintf("%s: a voucher cannot be read: %v", file, err))
			}
			n++
			if strings.EqualFold(strings.TrimSpace(v.Cancelled), "yes") {
				cancelled++
				continue
			}
			if strings.EqualFold(strings.TrimSpace(v.Optional), "yes") {
				optional++
				continue
			}
			date, _ := historyDate(v.Date)
			hv := HistoryVoucher{Date: date, Type: strings.TrimSpace(firstNonEmpty(v.TypeName, v.VchType)), Number: strings.TrimSpace(v.Number),
				Party: strings.TrimSpace(v.Party), Narration: strings.TrimSpace(v.Narration), Where: fmt.Sprintf("%s voucher %d", file, n)}
			if date == "" {
				hv.Where += " (date " + strings.TrimSpace(v.Date) + ")"
			}
			hv.Ledgers = append(tallyLedgerLines(v.Ledgers), tallyLedgerLines(v.Ledgers2)...)
			for _, inv := range []struct {
				list []tallyInvXML
				dir  int
			}{{v.Inv, 0}, {v.Inv2, 0}, {v.InvIn, 1}, {v.InvOut, -1}} {
				st, lg := tallyStockLines(inv.list, inv.dir)
				hv.Stock = append(hv.Stock, st...)
				hv.Ledgers = append(hv.Ledgers, lg...)
			}
			out = append(out, hv)
		case "STOCKITEM":
			var s tallyStockItemXML
			if err := dec.DecodeElement(&s, &se); err != nil {
				continue
			}
			item := strings.TrimSpace(firstNonEmpty(s.Name, s.Name2))
			if item == "" {
				continue
			}
			if len(s.Batches) > 0 {
				for _, b := range s.Batches {
					q, _ := historyQty(b.OpenQ)
					v, _ := historyAmount(b.OpenV)
					if q > 0 {
						opening.Stock = append(opening.Stock, HistoryStockLine{Item: item, Godown: strings.TrimSpace(b.Godown), Qty: q, Value: absInt64(v), Dir: 1})
					}
				}
				continue
			}
			q, _ := historyQty(s.OpenQ)
			v, _ := historyAmount(s.OpenV)
			if q > 0 {
				opening.Stock = append(opening.Stock, HistoryStockLine{Item: item, Qty: q, Value: absInt64(v), Dir: 1})
			}
		}
	}
	if len(opening.Stock) > 0 {
		out = append([]HistoryVoucher{opening}, out...)
	}
	var notes []string
	if cancelled+optional > 0 {
		notes = append(notes, fmt.Sprintf("%s: left out %d cancelled and %d optional voucher(s)", file, cancelled, optional))
	}
	return out, notes, nil
}

// historyColumns are the header names a voucher sheet's columns go by
// (lower case, letters and digits only).
var historyColumns = map[string][]string{
	"date":      {"date", "voucherdate", "vchdate", "txndate", "transactiondate", "postingdate", "documentdate"},
	"type":      {"vouchertype", "vchtype", "type", "vouchertypename", "doctype", "documenttype"},
	"number":    {"voucherno", "vouchernumber", "vchno", "vchnumber", "number", "no", "docno", "documentno", "documentnumber", "invoiceno", "invoicenumber"},
	"ledger":    {"ledger", "ledgername", "account", "accountname", "particulars", "head", "accounthead"},
	"account":   {"accountcode", "erpaccount", "erpcode", "glcode", "glaccount"},
	"debit":     {"debit", "dr", "debitamount", "debitamt", "debitinr"},
	"credit":    {"credit", "cr", "creditamount", "creditamt", "creditinr"},
	"amount":    {"amount", "ledgeramount", "netamount"},
	"party":     {"party", "partyname", "partyledger", "partyledgername", "customer", "vendor", "supplier"},
	"against":   {"against", "agstref", "againstref", "againstbill", "billref", "settles"},
	"item":      {"item", "itemname", "stockitem", "stockitemname", "sku", "itemcode", "product"},
	"qty":       {"qty", "quantity", "actualqty", "billedqty"},
	"value":     {"value", "stockvalue", "itemvalue", "itemamount", "linevalue"},
	"godown":    {"godown", "godownname", "location", "warehouse", "store", "locationcode"},
	"narration": {"narration", "remarks", "memo", "description"},
}

func historyHeaderKey(h string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(h) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func historyColumnIndex(header []string, names map[string][]string) map[string]int {
	col := map[string]int{}
	for field, aliases := range names {
		for i, h := range header {
			k := historyHeaderKey(h)
			for _, a := range aliases {
				if k == a {
					if _, taken := col[field]; !taken {
						col[field] = i
					}
				}
			}
		}
	}
	return col
}

// readHistorySheet reads one table of voucher lines. A row whose date, type
// and number are blank goes on the voucher above it, as a day book exported
// to Excel leaves them.
func readHistorySheet(t *migrationTable) ([]HistoryVoucher, []string) {
	col := historyColumnIndex(t.header, historyColumns)
	label := t.file
	if t.sheet != "" {
		label += " › " + t.sheet
	}
	_, hasLedger := col["ledger"]
	_, hasItem := col["item"]
	if _, ok := col["date"]; !ok || (!hasLedger && !hasItem) {
		return nil, []string{label + ": no date and ledger or item columns - not a voucher sheet"}
	}
	get := func(r []string, f string) string {
		if i, ok := col[f]; ok && i < len(r) {
			return strings.TrimSpace(r[i])
		}
		return ""
	}
	var out []HistoryVoucher
	var notes []string
	var cur *HistoryVoucher
	keyOf := func(v *HistoryVoucher) string { return v.Date + "|" + v.Type + "|" + v.Number }
	// A voucher with no number runs on while its lines do not balance yet.
	balanced := func(v *HistoryVoucher) bool {
		var sum int64
		for _, l := range v.Ledgers {
			sum += l.Amount
		}
		return len(v.Ledgers) > 0 && sum == 0
	}
	_, hasDebit := col["debit"]
	_, hasCredit := col["credit"]
	for ri, r := range t.rows {
		rowNo := ri + t.headerRow + 2
		dateText, typ, number := get(r, "date"), get(r, "type"), get(r, "number")
		if dateText != "" || typ != "" || number != "" {
			date, ok := historyDate(dateText)
			where := fmt.Sprintf("%s row %d", label, rowNo)
			if !ok {
				where += " (date " + dateText + ")"
			}
			next := HistoryVoucher{Date: date, Type: typ, Number: number, Party: get(r, "party"), Narration: get(r, "narration"), Where: where}
			if cur == nil || keyOf(cur) != keyOf(&next) || (number == "" && balanced(cur)) {
				if cur != nil {
					out = append(out, *cur)
				}
				cur = &next
			}
		}
		if cur == nil {
			continue
		}
		if p := get(r, "party"); p != "" && cur.Party == "" {
			cur.Party = p
		}
		if ledger := get(r, "ledger"); ledger != "" {
			var amt int64
			d, okd := historyAmount(get(r, "debit"))
			c, okc := historyAmount(get(r, "credit"))
			if hasDebit || hasCredit {
				amt = absInt64(d) - absInt64(c)
				if !okd || !okc {
					notes = append(notes, fmt.Sprintf("%s row %d: an amount is not a number", label, rowNo))
				}
			} else if a, ok := historyAmount(get(r, "amount")); ok {
				amt = a
			}
			if amt != 0 {
				line := HistoryLedgerLine{Ledger: ledger, Account: get(r, "account"), Amount: amt}
				if ref := get(r, "against"); ref != "" {
					line.Bills = []HistoryBill{{Ref: ref, Kind: "against", Amount: amt}}
				}
				cur.Ledgers = append(cur.Ledgers, line)
			}
		}
		if item := get(r, "item"); item != "" {
			q, okq := historyQty(get(r, "qty"))
			v, _ := historyAmount(get(r, "value"))
			if !okq {
				notes = append(notes, fmt.Sprintf("%s row %d: quantity %q is not a number", label, rowNo, get(r, "qty")))
				continue
			}
			if q != 0 {
				dir := 0
				if q < 0 {
					dir = -1
				}
				cur.Stock = append(cur.Stock, HistoryStockLine{Item: item, Godown: get(r, "godown"), Qty: math.Abs(q), Value: absInt64(v), Dir: dir})
			}
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out, notes
}

// ---- placing names -------------------------------------------------------------

// historyResolver places a run's names: ledgers on accounts, types on
// classes, items on SKUs, godowns on locations.
type historyResolver struct {
	tenantID, schema string
	m                *migrationMatcher
	accounts         map[string]string // lower code or name -> code
	opening          map[string]string // ledger name key -> account, from the opening's own lines
	choices          HistoryChoices
	customers        *migrationIndex
	vendors          *migrationIndex
	items            *migrationIndex
	locations        *migrationIndex
	defaultLocation  string
}

func newHistoryResolver(tenantID string, ch HistoryChoices) (*historyResolver, error) {
	m, err := newMigrationMatcher(tenantID)
	if err != nil {
		return nil, err
	}
	r := &historyResolver{tenantID: tenantID, schema: m.schema, m: m, accounts: map[string]string{}, opening: map[string]string{}, choices: ch}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT account_code, account_name FROM %s.gl_accounts`, r.schema))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var code, name string
		if rows.Scan(&code, &name) == nil {
			r.accounts[strings.ToLower(code)] = code
			if k := masterNameKey(name); k != "" {
				r.accounts[k] = code
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// The opening (340.10) already named an account for each ledger it carried.
	var plan string
	if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(data->'plan'->>'journal', '[]') FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL
		AND status IN ('Pending Approval', 'Approved') ORDER BY created_at DESC LIMIT 1`, r.schema), TallyOpeningDoctype).Scan(&plan); err == nil {
		var lines []TallyOpeningLine
		if json.Unmarshal([]byte(plan), &lines) == nil {
			for _, l := range lines {
				for _, n := range strings.Split(l.Name, ";") {
					if k := masterNameKey(n); k != "" && l.Account != "" {
						r.opening[k] = l.Account
					}
				}
			}
		}
	}
	for doctype, dst := range map[string]**migrationIndex{"Customer": &r.customers, "Vendor": &r.vendors, "Item": &r.items, "Location": &r.locations} {
		x, err := m.loadIndex(doctype, true)
		if err != nil {
			return nil, err
		}
		*dst = x
	}
	if c := strings.TrimSpace(ch.Location); c != "" {
		if code, _ := r.locations.resolve(c); code != "" {
			r.defaultLocation = code
		}
	} else if len(r.locations.names) == 1 {
		for _, codes := range r.locations.names {
			r.defaultLocation = codes[0]
		}
	}
	return r, nil
}

func historyChoice(m map[string]string, name string) string {
	if len(m) == 0 {
		return ""
	}
	if v := strings.TrimSpace(m[name]); v != "" {
		return v
	}
	k := masterNameKey(name)
	for n, v := range m {
		if masterNameKey(n) == k {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// classOf is the class of a voucher type: the owner's choice, else a guess.
func (r *historyResolver) classOf(typ string) string {
	if c := historyChoice(r.choices.Types, typ); c != "" {
		for _, k := range append([]string{vcOpeningStock}, HistoryClasses...) {
			if strings.EqualFold(c, k) {
				return k
			}
		}
	}
	return historyClassGuess(typ)
}

func historyClassGuess(t string) string {
	k := masterNameKey(t)
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(k, x) {
				return true
			}
		}
		return false
	}
	switch {
	case k == "":
		return ""
	case has("opening stock"):
		return vcOpeningStock
	case has("order", "memorandum", "memo voucher", "quotation", "estimate", "proforma", "optional", "reversing"):
		return vcSkip
	case has("credit note", "sales return", "sale return"):
		return vcCreditNote
	case has("debit note", "purchase return"):
		return vcDebitNote
	case has("stock journal", "manufactur", "delivery note", "receipt note", "rejection", "material in", "material out", "stock transfer", "physical stock"):
		return vcStock
	case has("contra"):
		return vcContra
	case has("journal"):
		return vcJournal
	case has("purchase", "bill"):
		return vcPurchase
	case has("sale", "invoice"):
		return vcSales
	case has("receipt"):
		return vcReceipt
	case has("payment"):
		return vcPayment
	}
	return ""
}

// partyOf says whether a ledger is a customer or vendor, and which.
func (r *historyResolver) partyOf(ledger string) (kind, code string) {
	if c, amb := r.customers.resolve(ledger); c != "" && !amb {
		return "customer", c
	}
	if c, amb := r.vendors.resolve(ledger); c != "" && !amb {
		return "vendor", c
	}
	return "", ""
}

// accountOf is the ERP account a ledger posts to: the owner's choice, the
// account the source named, a chart account of that name or code, the
// party's control account, or the account the opening gave it.
func (r *historyResolver) accountOf(ledger, given string) string {
	for _, c := range []string{historyChoice(r.choices.Ledgers, ledger), given} {
		if code, ok := r.accounts[strings.ToLower(strings.TrimSpace(c))]; ok {
			return code
		}
	}
	if code, ok := r.accounts[masterNameKey(ledger)]; ok {
		return code
	}
	if kind, code := r.partyOf(ledger); kind != "" {
		k := controlKinds[0]
		field := "customer"
		if kind == "vendor" {
			k, field = controlKinds[1], "vendor"
		}
		return groupControlAccount(r.tenantID, k, map[string]interface{}{field: code})
	}
	return r.opening[masterNameKey(ledger)]
}

func (r *historyResolver) skuOf(item string) string {
	if c := historyChoice(r.choices.Items, item); c != "" {
		if code, _ := r.items.resolve(c); code != "" {
			return code
		}
	}
	code, amb := r.items.resolve(item)
	if amb {
		return ""
	}
	return code
}

func (r *historyResolver) locationOf(godown string) string {
	if godown == "" {
		return r.defaultLocation
	}
	if c := historyChoice(r.choices.Locations, godown); c != "" {
		if code, _ := r.locations.resolve(c); code != "" {
			return code
		}
	}
	if code, amb := r.locations.resolve(godown); code != "" && !amb {
		return code
	}
	return ""
}

// ---- checking --------------------------------------------------------------------

// historyPlaced is one voucher ready to post.
type historyPlaced struct {
	v                HistoryVoucher
	class, key, id   string
	debits, credits  map[string]int64
	stock            []historyPlacedStock
	party, partyKind string
	partyName        string // the party's ledger name, when the file has no party column
}

type historyPlacedStock struct {
	sku, location string
	qty           int // signed: + in, - out
	value         int64
}

func historyDayBefore(d string) string {
	t, err := time.Parse("2006-01-02", d)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, -1).Format("2006-01-02")
}

func historyVoucherID(key string) string {
	sum := sha1.Sum([]byte(key))
	return "MIGV-" + strings.ToUpper(hex.EncodeToString(sum[:10]))
}

// historySeries is a document's own series: source, Indian financial year, type.
func historySeries(source, date, typ string) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return source + " " + typ
	}
	y := t.Year()
	if t.Month() < time.April {
		y--
	}
	return fmt.Sprintf("%s %d-%02d %s", source, y, (y+1)%100, typ)
}

// placeHistory checks every voucher and places the ones that can post. Dates
// must fall from the start to the cut-over (opening stock: the day before the
// start), amounts must balance, and every name must be known.
func placeHistory(r *historyResolver, vs []HistoryVoucher, start, cutover, source string) ([]*historyPlaced, *HistoryReport) {
	rep := &HistoryReport{Source: source, StartDate: start, CutoverDate: cutover, ByClass: map[string]int{}, Unknown: []HistoryUnknown{}, Problems: []string{}, Notes: []string{}}
	unknown := map[[2]string]int{}
	problem := func(f string, a ...interface{}) {
		rep.ProblemCount++
		if len(rep.Problems) < 50 {
			rep.Problems = append(rep.Problems, fmt.Sprintf(f, a...))
		}
	}
	openDay := historyDayBefore(start)
	seen := map[string]string{}
	var out []*historyPlaced
	for _, v := range vs {
		class := r.classOf(v.Type)
		if class == vcOpeningStock {
			v.Date = openDay
		}
		switch {
		case class == "":
			unknown[[2]string{"type", v.Type}]++
			continue
		case class == vcSkip:
			rep.ByClass[vcSkip]++
			continue
		}
		label := strings.TrimSpace(v.Type + " " + v.Number)
		if v.Date == "" {
			problem("%s (%s): no date", label, v.Where)
			continue
		}
		if class != vcOpeningStock && (v.Date < start || v.Date > cutover) {
			problem("%s of %s (%s) is outside %s to %s", label, v.Date, v.Where, start, cutover)
			continue
		}
		key := v.Date + "|" + masterNameKey(v.Type) + "|" + strings.TrimSpace(v.Number)
		if strings.TrimSpace(v.Number) == "" {
			key += fmt.Sprintf("|#%d", v.Seq)
		}
		if w, dup := seen[key]; dup {
			problem("%s of %s appears twice (%s and %s)", label, v.Date, w, v.Where)
			continue
		}
		seen[key] = v.Where
		p := &historyPlaced{v: v, class: class, key: key, id: historyVoucherID(key), debits: map[string]int64{}, credits: map[string]int64{}}
		ok := true
		var dr, cr int64
		for _, l := range v.Ledgers {
			acct := r.accountOf(l.Ledger, l.Account)
			if acct == "" {
				unknown[[2]string{"ledger", l.Ledger}]++
				ok = false
				continue
			}
			if l.Amount > 0 {
				p.debits[acct] += l.Amount
				dr += l.Amount
			} else {
				p.credits[acct] -= l.Amount
				cr -= l.Amount
			}
			if kind, code := r.partyOf(l.Ledger); kind != "" && p.party == "" {
				p.partyKind, p.party, p.partyName = kind, code, l.Ledger
			}
		}
		if ok && dr != cr {
			problem("%s of %s (%s) does not balance: debits %s, credits %s", label, v.Date, v.Where, tallyMoney(dr), tallyMoney(cr))
			ok = false
		}
		for k := range p.debits { // a ledger on both sides nets to its difference
			if c, both := p.credits[k]; both {
				if d := p.debits[k]; d >= c {
					p.debits[k], p.credits[k] = d-c, 0
				} else {
					p.debits[k], p.credits[k] = 0, c-d
				}
			}
		}
		for _, m := range []map[string]int64{p.debits, p.credits} {
			for k, a := range m {
				if a == 0 {
					delete(m, k)
				}
			}
		}
		for _, s := range v.Stock {
			sku := r.skuOf(s.Item)
			if sku == "" {
				unknown[[2]string{"item", s.Item}]++
				ok = false
				continue
			}
			loc := r.locationOf(s.Godown)
			if loc == "" {
				name := s.Godown
				if name == "" {
					name = "(no godown)"
				}
				unknown[[2]string{"location", name}]++
				ok = false
				continue
			}
			if s.Qty != math.Trunc(s.Qty) {
				problem("%s of %s (%s): %s quantity %g is not whole - stock here is counted in whole units", label, v.Date, v.Where, s.Item, s.Qty)
				ok = false
				continue
			}
			dir := historyStockDir(class, v.Type, s.Dir)
			if dir == 0 {
				problem("%s of %s (%s): %s - it does not say whether the stock came in or went out", label, v.Date, v.Where, s.Item)
				ok = false
				continue
			}
			p.stock = append(p.stock, historyPlacedStock{sku: sku, location: loc, qty: dir * int(s.Qty), value: s.Value})
		}
		if !ok {
			continue
		}
		if len(p.debits) == 0 && len(p.stock) == 0 {
			continue // nothing to post: a zero voucher
		}
		rep.ByClass[class]++
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.v.Date != b.v.Date {
			return a.v.Date < b.v.Date
		}
		if historyClassOrder[a.class] != historyClassOrder[b.class] {
			return historyClassOrder[a.class] < historyClassOrder[b.class]
		}
		return a.v.Seq < b.v.Seq
	})
	rep.Vouchers = len(out)
	if len(out) > 0 {
		rep.First, rep.Last = out[0].v.Date, out[len(out)-1].v.Date
	}
	for k, n := range unknown {
		rep.Unknown = append(rep.Unknown, HistoryUnknown{Kind: k[0], Name: k[1], Count: n})
	}
	sort.Slice(rep.Unknown, func(i, j int) bool {
		if rep.Unknown[i].Kind != rep.Unknown[j].Kind {
			return rep.Unknown[i].Kind < rep.Unknown[j].Kind
		}
		return rep.Unknown[i].Count > rep.Unknown[j].Count
	})
	return out, rep
}

// historyStockDir is +1 for stock coming in, -1 for going out.
func historyStockDir(class, typ string, given int) int {
	switch class {
	case vcSales, vcDebitNote:
		return -1
	case vcPurchase, vcCreditNote, vcOpeningStock:
		return 1
	}
	if given != 0 {
		return given
	}
	k := masterNameKey(typ)
	switch {
	case strings.Contains(k, "delivery"), strings.Contains(k, "out"):
		return -1
	case strings.Contains(k, "receipt"), strings.Contains(k, " in"):
		return 1
	}
	return 0
}

// ---- runs ------------------------------------------------------------------------------

// historyRefusalForStart refuses a history run when an opening at another
// date is loaded, or another history run is not discarded.
func historyRefusalForStart(schema, start, exceptRun string) error {
	var openID, openAsOn, openStatus string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT id, COALESCE(data->>'as_on', ''), status FROM %s.documents WHERE doctype = $1 AND deleted_at IS NULL
		AND status IN ('Pending Approval', 'Approved') ORDER BY created_at DESC LIMIT 1`, schema), TallyOpeningDoctype).Scan(&openID, &openAsOn, &openStatus)
	if openID != "" && openAsOn != historyDayBefore(start) {
		return historyRefusal("an opening as on %s is loaded (%s, %s). History from %s needs the opening as on %s, or none: an opening at cut-over already holds these balances, and both would count them twice",
			openAsOn, openID, openStatus, start, historyDayBefore(start))
	}
	var other, otherStatus string
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT id, COALESCE(data->>'status', '') FROM %s.documents WHERE doctype = 'ImportJob' AND data->>'doctype_name' = $1
		AND deleted_at IS NULL AND id <> $2 AND COALESCE(data->>'status', '') <> $3 ORDER BY created_at DESC LIMIT 1`, schema),
		MigrationHistoryKind, exceptRun, HistoryDiscarded).Scan(&other, &otherStatus)
	if other != "" {
		return historyRefusal("history run %s is %s. A company loads its history once: discard that run first if it posted nothing", other, otherStatus)
	}
	return nil
}

// historyOpeningRefusal refuses an opening (340.10) at any date but the day
// before a loaded history's start. Called inside SendTallyOpening's lock.
func historyOpeningRefusal(tx *sql.Tx, schema, asOn string) error {
	var id, start string
	_ = tx.QueryRow(fmt.Sprintf(`SELECT id, COALESCE(data->>'start_date', '') FROM %s.documents WHERE doctype = 'ImportJob' AND data->>'doctype_name' = $1
		AND deleted_at IS NULL AND COALESCE(data->>'status', '') <> $2 ORDER BY created_at DESC LIMIT 1`, schema),
		MigrationHistoryKind, HistoryDiscarded).Scan(&id, &start)
	if id == "" || asOn == historyDayBefore(start) {
		return nil
	}
	return tallyOpeningRefusal("FIN-1772", "History from %s is loaded (%s): its opening must be as on %s. An opening as on %s would count those balances twice.", start, id, historyDayBefore(start), asOn)
}

func historyParseDates(start, cutover string) (string, string, error) {
	s, ok1 := historyDate(start)
	c, ok2 := historyDate(cutover)
	if !ok1 || !ok2 {
		return "", "", historyRefusal("give the start date (the first day of the history) and the cut-over date (the last day of the old books)")
	}
	if s > c {
		return "", "", historyRefusal("the start date %s is after the cut-over date %s", s, c)
	}
	return s, c, nil
}

// StartHistoryRun keeps an upload as a history run and checks it.
func StartHistoryRun(tenantID, userID, start, cutover string, files []MigrationFile) (map[string]interface{}, error) {
	start, cutover, err := historyParseDates(start, cutover)
	if err != nil {
		return nil, err
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if err := historyRefusalForStart(schema, start, ""); err != nil {
		return nil, err
	}
	total := 0
	for _, f := range files {
		total += len(f.Data)
	}
	if total > HistoryMaxBytes {
		return nil, uploadRefused(uploadHistory, fmt.Sprintf("the files are larger than %d MB together - zip them, or send a year at a time", HistoryMaxBytes>>20))
	}
	name, data, err := migrationPack(files)
	if err != nil {
		return nil, err
	}
	vs, notes, err := readHistoryUpload(name, data)
	if err != nil {
		return nil, err
	}
	fileID, err := CreateWorkbookRun(tenantID, migrationHistoryFileKind, userID, name, data)
	if err != nil {
		return nil, err
	}
	if err := UpdateWorkbookRun(tenantID, migrationHistoryFileKind, fileID, map[string]interface{}{"status": "Kept"}); err != nil {
		return nil, err
	}
	id, err := CreateWorkbookRun(tenantID, MigrationHistoryKind, userID, name, nil)
	if err != nil {
		return nil, err
	}
	r, err := newHistoryResolver(tenantID, HistoryChoices{})
	if err != nil {
		return nil, err
	}
	_, rep := placeHistory(r, vs, start, cutover, historySource(name, vs))
	rep.Notes = append(rep.Notes, notes...)
	if err := UpdateWorkbookRun(tenantID, MigrationHistoryKind, id, map[string]interface{}{
		"status": HistoryChecked, "file_run": fileID, "start_date": start, "cutover_date": cutover,
		"report": rep, "choices": HistoryChoices{}, "total_rows": rep.Vouchers, "success_rows": 0, "failed_rows": rep.ProblemCount,
		"message": historySummary(rep),
	}); err != nil {
		return nil, err
	}
	return GetWorkbookRun(tenantID, MigrationHistoryKind, id)
}

func historySource(name string, vs []HistoryVoucher) string {
	if strings.EqualFold(path.Ext(name), ".xml") || strings.Contains(strings.ToLower(name), "tally") {
		return "Tally"
	}
	for _, v := range vs {
		if strings.Contains(strings.ToLower(v.Where), ".xml") {
			return "Tally"
		}
	}
	return "Imported"
}

func historySummary(rep *HistoryReport) string {
	s := fmt.Sprintf("%s · %d documents", rep.Source, rep.Vouchers)
	if rep.First != "" {
		s += fmt.Sprintf(" · %s to %s", rep.First, rep.Last)
	}
	if n := len(rep.Unknown) + rep.ProblemCount; n > 0 {
		s += fmt.Sprintf(" · %d to fix", n)
	}
	return s
}

// ListHistoryRuns returns the latest history runs, newest first.
func ListHistoryRuns(tenantID string) ([]map[string]interface{}, error) {
	runs, err := ListWorkbookRuns(tenantID, MigrationHistoryKind, 50)
	for _, r := range runs {
		delete(r, "report")
		delete(r, "choices")
		delete(r, "closing")
		delete(r, "tieout")
	}
	return runs, err
}

// GetHistoryRun returns one run with its report and tie-out.
func GetHistoryRun(tenantID, id string) (map[string]interface{}, error) {
	run, err := GetWorkbookRun(tenantID, MigrationHistoryKind, id)
	if err != nil {
		return nil, err
	}
	delete(run, "closing")
	run["classes"] = HistoryClasses
	if status, _ := run["status"].(string); status == HistoryChecked {
		run["accounts"] = historyAccounts(tenantID) // for the ledger pickers
	}
	return run, nil
}

// historyAccounts is the chart, code and name, for choosing a ledger's account.
func historyAccounts(tenantID string) []map[string]string {
	out := []map[string]string{}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return out
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT account_code, account_name FROM %s.gl_accounts ORDER BY account_code`, schema))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var code, name string
		if rows.Scan(&code, &name) == nil {
			out = append(out, map[string]string{"code": code, "name": name})
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("historyAccounts: rows: %v", err)
	}
	return out
}

type historyRun struct {
	id, status, start, cutover, fileRun, source string
	choices                                     HistoryChoices
	closing                                     *historyClosing
	run                                         map[string]interface{}
}

func loadHistoryRun(tenantID, id string) (*historyRun, error) {
	run, err := GetWorkbookRun(tenantID, MigrationHistoryKind, id)
	if err != nil {
		return nil, importBatchErr("DATAIM-0481", "history run %s was not found", id)
	}
	h := &historyRun{id: id, run: run}
	h.status, _ = run["status"].(string)
	h.start, _ = run["start_date"].(string)
	h.cutover, _ = run["cutover_date"].(string)
	h.fileRun, _ = run["file_run"].(string)
	if rep, ok := run["report"].(map[string]interface{}); ok {
		h.source, _ = rep["source"].(string)
	}
	raw, _ := json.Marshal(run["choices"])
	_ = json.Unmarshal(raw, &h.choices)
	if c, ok := run["closing"]; ok && c != nil {
		raw, _ := json.Marshal(c)
		h.closing = &historyClosing{}
		if json.Unmarshal(raw, h.closing) != nil {
			h.closing = nil
		}
	}
	return h, nil
}

// placed reads the run's file again and places it with the run's choices.
func (h *historyRun) placed(tenantID string) ([]*historyPlaced, *HistoryReport, *historyResolver, error) {
	name, data, err := GetWorkbookRunFile(tenantID, migrationHistoryFileKind, h.fileRun)
	if err != nil {
		return nil, nil, nil, importBatchErr("DATAIM-0481", "history run %s has no file - upload it again", h.id)
	}
	vs, notes, err := readHistoryUpload(name, data)
	if err != nil {
		return nil, nil, nil, err
	}
	r, err := newHistoryResolver(tenantID, h.choices)
	if err != nil {
		return nil, nil, nil, err
	}
	placed, rep := placeHistory(r, vs, h.start, h.cutover, firstNonEmpty(h.source, historySource(name, vs)))
	rep.Notes = append(rep.Notes, notes...)
	return placed, rep, r, nil
}

// CheckHistoryRun checks the run again with the owner's choices. Only before
// posting starts: a choice changed half-way would post the rest differently.
func CheckHistoryRun(tenantID, id string, ch HistoryChoices) (map[string]interface{}, error) {
	h, err := loadHistoryRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	if h.status != HistoryChecked {
		return nil, historyRefusal("history run %s is %s; its choices change only before posting starts", id, h.status)
	}
	h.choices = ch
	_, rep, _, err := h.placed(tenantID)
	if err != nil {
		return nil, err
	}
	if err := UpdateWorkbookRun(tenantID, MigrationHistoryKind, id, map[string]interface{}{
		"choices": ch, "report": rep, "total_rows": rep.Vouchers, "failed_rows": rep.ProblemCount, "message": historySummary(rep),
	}); err != nil {
		return nil, err
	}
	return GetHistoryRun(tenantID, id)
}

// DiscardHistoryRun sets aside a run that posted nothing.
func DiscardHistoryRun(tenantID, id string) (map[string]interface{}, error) {
	h, err := loadHistoryRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	if h.status != HistoryChecked {
		return nil, historyRefusal("history run %s is %s; only a run that posted nothing can be discarded", id, h.status)
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	var posted int
	_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.documents WHERE doctype = $1 AND data->>'run' = $2`, schema), MigratedVoucherDoctype, id).Scan(&posted)
	if posted > 0 {
		return nil, historyRefusal("history run %s has posted %d documents and cannot be discarded", id, posted)
	}
	if err := UpdateWorkbookRun(tenantID, MigrationHistoryKind, id, map[string]interface{}{"status": HistoryDiscarded, "message": "Discarded"}); err != nil {
		return nil, err
	}
	return GetHistoryRun(tenantID, id)
}

// PostHistoryRun posts the next documents, in date order, for up to one
// slice. Each document is one transaction; one already posted is skipped, so
// a second call, a crash half-way or two callers at once post nothing twice.
// A document that cannot post stops the run there, with its reason.
func PostHistoryRun(ctx context.Context, tenantID, id, userID string) (map[string]interface{}, error) {
	return postHistoryRun(ctx, tenantID, id, userID, historySlice)
}

func postHistoryRun(ctx context.Context, tenantID, id, userID string, slice time.Duration) (map[string]interface{}, error) {
	h, err := loadHistoryRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	if h.status != HistoryChecked && h.status != HistoryPosting {
		return nil, historyRefusal("history run %s is %s; there is nothing left to post", id, h.status)
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	if h.status == HistoryChecked {
		if err := historyRefusalForStart(schema, h.start, id); err != nil {
			return nil, err
		}
	}
	placed, rep, _, err := h.placed(tenantID)
	if err != nil {
		return nil, err
	}
	if len(rep.Unknown) > 0 || rep.ProblemCount > 0 {
		return nil, historyRefusal("history run %s has %d unknown name(s) and %d problem(s) - fix them first", id, len(rep.Unknown), rep.ProblemCount)
	}
	if h.status == HistoryChecked {
		if err := UpdateWorkbookRun(tenantID, MigrationHistoryKind, id, map[string]interface{}{"status": HistoryPosting}); err != nil {
			return nil, err
		}
	}
	done, err := historyPostedKeys(schema, id)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(slice)
	posted, stopped := len(done), ""
	for _, p := range placed {
		if done[p.id] {
			continue
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			break
		}
		if err := postHistoryVoucher(tenantID, schema, id, userID, h.source, p); err != nil {
			stopped = fmt.Sprintf("%s %s of %s: %s", p.v.Type, p.v.Number, p.v.Date, migrationErrText(err))
			break
		}
		posted++
	}
	fields := map[string]interface{}{"success_rows": posted, "total_rows": len(placed), "stopped": stopped,
		"message": fmt.Sprintf("%s · posted %d of %d", rep.Source, posted, len(placed))}
	if stopped == "" && posted >= len(placed) {
		fields["status"] = HistoryPosted
		fields["message"] = fmt.Sprintf("%s · %d documents posted · add the closing figures", rep.Source, posted)
	}
	if stopped != "" {
		fields["message"] = "Stopped at " + stopped
	}
	if err := UpdateWorkbookRun(tenantID, MigrationHistoryKind, id, fields); err != nil {
		return nil, err
	}
	return GetHistoryRun(tenantID, id)
}

func historyPostedKeys(schema, runID string) (map[string]bool, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id FROM %s.documents WHERE doctype = $1 AND data->>'run' = $2`, schema), MigratedVoucherDoctype, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out, rows.Err()
}

// postHistoryVoucher posts one past document in one transaction: the record
// of it, its ledger rows and its stock, all on its own date.
func postHistoryVoucher(tenantID, schema, runID, userID, source string, p *historyPlaced) error {
	tx, err := db.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := db.SetSearchPath(tx, schema); err != nil {
		return err
	}
	if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext($1))`, "mighist:"+schema+":"+p.id); err != nil {
		return err
	}
	var exists bool
	if err := tx.QueryRow(fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s.documents WHERE id = $1 AND doctype = $2)`, schema), p.id, MigratedVoucherDoctype).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	lines := make([]map[string]interface{}, 0, len(p.v.Ledgers))
	for _, l := range p.v.Ledgers {
		line := map[string]interface{}{"ledger": l.Ledger, "debit": 0.0, "credit": 0.0}
		if len(l.Bills) > 0 {
			line["bills"] = l.Bills
		}
		if l.Amount > 0 {
			line["debit"] = PaiseToRupees(l.Amount)
		} else {
			line["credit"] = PaiseToRupees(-l.Amount)
		}
		lines = append(lines, line)
	}
	stock := make([]map[string]interface{}, 0, len(p.stock))
	for _, s := range p.stock {
		stock = append(stock, map[string]interface{}{"sku": s.sku, "location": s.location, "qty": s.qty, "value": PaiseToRupees(s.value)})
	}
	var total int64
	for _, a := range p.debits {
		total += a
	}
	data := map[string]interface{}{
		"id": p.id, "code": p.id, "number": p.v.Number, "series": historySeries(source, p.v.Date, p.v.Type),
		"date": p.v.Date, "type": p.v.Type, "class": p.class, "party": p.v.Party, "narration": p.v.Narration,
		"lines": lines, "stock": stock, "total": PaiseToRupees(total), "run": runID, "source_key": p.key, "status": "Posted",
	}
	if p.partyKind != "" {
		data[p.partyKind] = p.party
	}
	if p.v.Party == "" && p.partyName != "" {
		data["party"] = p.partyName // a day book names the party on its ledger line
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by, created_at)
		VALUES ($1, $2, $3, 'Posted', $4, ($5::text)::date + TIME '12:00')`, schema), p.id, MigratedVoucherDoctype, raw, userID, p.v.Date); err != nil {
		return err
	}
	if len(p.debits) > 0 {
		if err := PostDoubleEntryTx(tx, tenantID, schema, MigratedVoucherDoctype, p.id, p.debits, p.credits, p.v.Date,
			MigratedVoucherDoctype+":"+p.id+":HISTORY", PostingOptions{PostedAt: p.v.Date, ControlChosen: true}); err != nil {
			return err
		}
	}
	if len(p.stock) > 0 {
		if err := postHistoryStockTx(tx, schema, userID, p); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// postHistoryStockTx moves the stock of one past document at each location,
// writes its ledger lines on the document's date, and keeps the moving
// average: receipts with a value blend in, purchase returns take out.
func postHistoryStockTx(tx *sql.Tx, schema, userID string, p *historyPlaced) error {
	byLoc := map[string][]interface{}{}
	var locs []string
	stockIn := map[string]float64{}
	for _, s := range p.stock {
		if _, ok := byLoc[s.location]; !ok {
			locs = append(locs, s.location)
		}
		byLoc[s.location] = append(byLoc[s.location], map[string]interface{}{"sku": s.sku, "qty": s.qty})
		if s.qty > 0 {
			stockIn[s.sku] += float64(s.qty)
		}
	}
	sort.Strings(locs)
	for _, loc := range locs {
		_, lines, err := PostInventoryLedgerWithVoucherTx(tx, schema, loc, byLoc[loc], true)
		if err != nil {
			return err
		}
		if err := writeStockLedgerLinesInTx(tx, schema, loc, MigratedVoucherDoctype, p.id, userID, lines); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`UPDATE %s.documents SET created_at = ($2::text)::date + TIME '12:00', updated_by = $4 WHERE doctype = 'StockLedgerEntry'
		AND data->>'voucher_id' = $1 AND data->>'voucher_type' = $3`, schema), p.id, p.v.Date, MigratedVoucherDoctype, userID); err != nil {
		return err
	}
	for _, s := range p.stock {
		switch {
		case s.qty > 0 && s.value > 0 && p.class != vcCreditNote:
			// A sales return's value is the sale price, not cost: it does not move the average.
			if err := blendIntoCostTx(tx, schema, s.sku, float64(s.qty), s.value, stockIn[s.sku], true); err != nil {
				return err
			}
			stockIn[s.sku] -= float64(s.qty)
		case s.qty < 0 && s.value > 0 && p.class == vcDebitNote:
			if err := takeOutOfCostTx(tx, schema, s.sku, float64(-s.qty), s.value); err != nil {
				return err
			}
		}
	}
	return nil
}

// SearchHistoryVouchers finds a run's past documents by number, party or type.
func SearchHistoryVouchers(tenantID, id, q string) ([]map[string]interface{}, error) {
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	like := "%" + strings.ToLower(strings.TrimSpace(q)) + "%"
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT data::text FROM %s.documents WHERE doctype = $1 AND data->>'run' = $2
		AND ($3 = '%%' OR lower(data->>'number') LIKE $3 OR lower(COALESCE(data->>'party', '')) LIKE $3 OR lower(data->>'type') LIKE $3)
		ORDER BY data->>'date', id LIMIT 50`, schema), MigratedVoucherDoctype, id, like)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) != nil {
			continue
		}
		m := map[string]interface{}{}
		if json.Unmarshal([]byte(raw), &m) == nil {
			delete(m, "source_key")
			out = append(out, m)
		}
	}
	return out, rows.Err()
}

// ---- tie-out ---------------------------------------------------------------------------

var historyClosingColumns = map[string][]string{
	"section": {"section", "kind"},
	"name":    {"name", "ledger", "ledgername", "particulars", "account", "accountname", "item", "itemname", "stockitem", "sku"},
	"debit":   {"debit", "dr", "closingdebit", "debitamount"},
	"credit":  {"credit", "cr", "closingcredit", "creditamount"},
	"balance": {"closingbalance", "closing", "balance", "amount"},
	"qty":     {"qty", "quantity", "closingqty", "closingquantity"},
	"value":   {"value", "closingvalue", "stockvalue"},
}

// readHistoryClosing reads the old system's closing figures at cut-over: a
// trial balance (ledger, debit, credit - or one balance with Dr / Cr) and a
// stock summary (item, quantity, value). A "section" column (TB, STOCK) may
// hold both in one table; otherwise a table with a quantity column is stock.
func readHistoryClosing(name string, data []byte) (*historyClosing, error) {
	if len(data) == 0 || len(data) > MigrationMaxBytes {
		return nil, uploadRefused(uploadHistory, "send the closing trial balance and stock summary, up to 10 MB")
	}
	tables, _, err := readMigrationFile(name, data, 0)
	if err != nil {
		return nil, err
	}
	c := &historyClosing{Ledgers: map[string]int64{}, File: path.Base(name)}
	stock := map[string]*historyClosingStock{}
	var order []string
	for _, t := range tables {
		col := historyColumnIndex(t.header, historyClosingColumns)
		if _, ok := col["name"]; !ok {
			continue
		}
		get := func(r []string, f string) string {
			if i, ok := col[f]; ok && i < len(r) {
				return strings.TrimSpace(r[i])
			}
			return ""
		}
		_, hasQty := col["qty"]
		for ri, r := range t.rows {
			n := get(r, "name")
			if n == "" || migrationTotalRow(r) || strings.EqualFold(n, "grand total") || strings.EqualFold(n, "total") {
				continue
			}
			sec := strings.ToUpper(get(r, "section"))
			isStock := sec == "STOCK" || (sec == "" && hasQty)
			if isStock {
				q, okq := historyQty(get(r, "qty"))
				v, okv := historyAmount(get(r, "value"))
				if !okq || !okv {
					return nil, historyRefusal("%s row %d: %s has a quantity or value that is not a number", t.file, ri+t.headerRow+2, n)
				}
				k := masterNameKey(n)
				if stock[k] == nil {
					stock[k] = &historyClosingStock{Item: n}
					order = append(order, k)
				}
				stock[k].Qty += q
				stock[k].Value += absInt64(v)
				continue
			}
			var amt int64
			if _, has := col["debit"]; has {
				d, okd := historyAmount(get(r, "debit"))
				cr, okc := historyAmount(get(r, "credit"))
				if !okd || !okc {
					return nil, historyRefusal("%s row %d: %s has an amount that is not a number", t.file, ri+t.headerRow+2, n)
				}
				amt = absInt64(d) - absInt64(cr)
			} else {
				b, ok := historyAmount(get(r, "balance"))
				if !ok {
					return nil, historyRefusal("%s row %d: %s has an amount that is not a number", t.file, ri+t.headerRow+2, n)
				}
				amt = b
			}
			c.Ledgers[n] += amt
		}
	}
	for _, k := range order {
		c.Stock = append(c.Stock, *stock[k])
	}
	if len(c.Ledgers) == 0 && len(c.Stock) == 0 {
		return nil, historyRefusal("%s has no trial balance or stock rows: it needs a name column and debit and credit (or a closing balance), or quantity and value", path.Base(name))
	}
	return c, nil
}

// SetHistoryClosing keeps the old system's closing figures on a posted run
// and ties out against them.
func SetHistoryClosing(tenantID, id, fileName string, data []byte) (map[string]interface{}, error) {
	h, err := loadHistoryRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	if h.status != HistoryPosted && h.status != HistoryMismatch {
		return nil, historyRefusal("history run %s is %s; the closing figures come after every document is posted", id, h.status)
	}
	c, err := readHistoryClosing(fileName, data)
	if err != nil {
		return nil, err
	}
	h.closing = c
	if err := UpdateWorkbookRun(tenantID, MigrationHistoryKind, id, map[string]interface{}{"closing": c}); err != nil {
		return nil, err
	}
	if _, err := historyTieOut(tenantID, h, ""); err != nil {
		return nil, err
	}
	return GetHistoryRun(tenantID, id)
}

// historyTieOut compares the books at cut-over with the source's closing
// figures and saves the result. finishBy non-empty finishes a run that ties
// out: open bills carried, periods locked, run Done.
func historyTieOut(tenantID string, h *historyRun, finishBy string) (*HistoryTieOut, error) {
	if h.closing == nil {
		return nil, historyRefusal("add the old system's closing trial balance and stock summary first")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	r, err := newHistoryResolver(tenantID, h.choices)
	if err != nil {
		return nil, err
	}
	to := &HistoryTieOut{At: h.cutover, Diffs: []HistoryDiff{}}

	source := map[string]int64{}
	for ledger, amt := range h.closing.Ledgers {
		acct := r.accountOf(ledger, "")
		if acct == "" {
			to.Diffs = append(to.Diffs, HistoryDiff{Kind: "ledger", Name: ledger, Source: historyDrCr(amt), Note: "no ERP account"})
			continue
		}
		source[acct] += amt
	}
	erp := map[string]int64{}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT account_code, COALESCE(SUM(debit), 0) - COALESCE(SUM(credit), 0) FROM %s.gl_postings
		WHERE created_at < ($1::text)::date + 1 GROUP BY account_code`, schema), h.cutover)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var code string
		var bal int64
		if rows.Scan(&code, &bal) == nil {
			erp[code] = bal
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	codes := map[string]bool{}
	for c := range source {
		codes[c] = true
	}
	for c := range erp {
		codes[c] = true
	}
	sorted := make([]string, 0, len(codes))
	for c := range codes {
		sorted = append(sorted, c)
	}
	sort.Strings(sorted)
	for _, c := range sorted {
		if source[c] == 0 && erp[c] == 0 {
			continue
		}
		to.Accounts++
		if source[c] != erp[c] {
			to.Diffs = append(to.Diffs, HistoryDiff{Kind: "ledger", Name: c, Source: historyDrCr(source[c]), ERP: historyDrCr(erp[c]),
				Note: "differs by " + historyDrCr(erp[c]-source[c])})
		}
	}

	type skuFig struct {
		qty   float64
		value int64
		name  string
	}
	src := map[string]*skuFig{}
	for _, s := range h.closing.Stock {
		sku := r.skuOf(s.Item)
		if sku == "" {
			to.Diffs = append(to.Diffs, HistoryDiff{Kind: "stock", Name: s.Item, Source: fmt.Sprintf("%g · %s", s.Qty, tallyMoney(s.Value)), Note: "no such item"})
			continue
		}
		if src[sku] == nil {
			src[sku] = &skuFig{name: s.Item}
		}
		src[sku].qty += s.Qty
		src[sku].value += s.Value
	}
	have := map[string]float64{}
	rows, err = db.DB.Query(fmt.Sprintf(`SELECT data->>'item_id', COALESCE(SUM((data->>'qty')::numeric), 0)::float8 FROM %s.documents
		WHERE doctype = 'StockLedgerEntry' AND deleted_at IS NULL AND created_at < ($1::text)::date + 1 GROUP BY 1`, schema), h.cutover)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sku string
		var q float64
		if rows.Scan(&sku, &q) == nil {
			have[sku] = q
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	skus := map[string]bool{}
	for s := range src {
		skus[s] = true
	}
	for s, q := range have {
		if q != 0 {
			skus[s] = true
		}
	}
	list := make([]string, 0, len(skus))
	for s := range skus {
		list = append(list, s)
	}
	sort.Strings(list)
	for _, sku := range list {
		f := src[sku]
		if f == nil {
			f = &skuFig{name: sku}
		}
		var rate int64
		_ = db.DB.QueryRow(fmt.Sprintf(`SELECT COALESCE(avg_unit_cost_paise, 0) FROM %s.item_cost WHERE item_code = $1`, schema), sku).Scan(&rate)
		q := have[sku]
		value := int64(math.Round(q * float64(rate)))
		to.SKUs++
		switch {
		case q != f.qty:
			to.Diffs = append(to.Diffs, HistoryDiff{Kind: "stock", Name: sku, Source: fmt.Sprintf("%g · %s", f.qty, tallyMoney(f.value)),
				ERP: fmt.Sprintf("%g · %s", q, tallyMoney(value)), Note: fmt.Sprintf("quantity differs by %g", q-f.qty)})
		case absInt64(value-f.value) > historyValueTolerance:
			to.ValueOnly++
			to.Diffs = append(to.Diffs, HistoryDiff{Kind: "stock", Name: sku, Source: fmt.Sprintf("%g · %s", f.qty, tallyMoney(f.value)),
				ERP: fmt.Sprintf("%g · %s", q, tallyMoney(value)), Note: "value differs by " + tallyMoney(value-f.value)})
		}
	}
	to.Matched = len(to.Diffs) == 0

	status := HistoryMismatch
	msg := fmt.Sprintf("Tie-out at %s: %d difference(s)", h.cutover, len(to.Diffs))
	if to.Matched {
		status = HistoryPosted
		msg = fmt.Sprintf("Tie-out at %s: every ledger and SKU agrees - finish to lock", h.cutover)
	}
	if to.Matched && finishBy != "" {
		bills, err := carryHistoryBills(tenantID, schema, h, r)
		if err != nil {
			return nil, err
		}
		to.OpenBills = bills
		locked, err := lockHistoryPeriods(tenantID, schema, h, finishBy)
		if err != nil {
			return nil, err
		}
		to.LockedNames = locked
		status = HistoryDone
		msg = fmt.Sprintf("Done: tied out at %s; %s; %d period(s) locked", h.cutover, bills, len(locked))
	}
	if err := UpdateWorkbookRun(tenantID, MigrationHistoryKind, h.id, map[string]interface{}{"tieout": to, "status": status, "message": msg}); err != nil {
		return nil, err
	}
	return to, nil
}

func historyDrCr(p int64) string {
	switch {
	case p > 0:
		return tallyMoney(p) + " Dr"
	case p < 0:
		return tallyMoney(-p) + " Cr"
	}
	return "0.00"
}

// FinishHistoryRun ties out again and, when every ledger and SKU agrees,
// carries the bills still open at cut-over and locks the periods. A
// difference stops it; nothing is locked.
func FinishHistoryRun(tenantID, id, userID string) (map[string]interface{}, error) {
	h, err := loadHistoryRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	if h.status != HistoryPosted && h.status != HistoryMismatch {
		return nil, historyRefusal("history run %s is %s; it finishes after every document is posted", id, h.status)
	}
	// One finish at a time: a second would carry the bills and make the periods again.
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	res, err := execAsActor(userID, fmt.Sprintf(`UPDATE %s.documents SET data = data || jsonb_build_object('lease_until', $1::text)
		WHERE id = $2 AND doctype = 'ImportJob' AND data->>'doctype_name' = $3 AND COALESCE(data->>'lease_until', '') < $4`, schema),
		now.Add(5*time.Minute).Format(time.RFC3339), id, MigrationHistoryKind, now.Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, historyRefusal("history run %s is finishing already", id)
	}
	defer execAsActor(userID, fmt.Sprintf(`UPDATE %s.documents SET data = data || '{"lease_until": ""}'::jsonb
		WHERE id = $1 AND doctype = 'ImportJob' AND data->>'doctype_name' = $2`, schema), id, MigrationHistoryKind)
	if h, err = loadHistoryRun(tenantID, id); err != nil { // as it stands once claimed
		return nil, err
	}
	if h.status != HistoryPosted && h.status != HistoryMismatch {
		return nil, historyRefusal("history run %s is %s; it finishes after every document is posted", id, h.status)
	}
	to, err := historyTieOut(tenantID, h, userID)
	if err != nil {
		return nil, err
	}
	if !to.Matched {
		return nil, importBatchErr("DATAIM-0495", "the books at %s differ from the old system's closing figures in %d place(s); nothing was locked. First: %s %s - %s",
			h.cutover, len(to.Diffs), to.Diffs[0].Kind, to.Diffs[0].Name, firstNonEmpty(to.Diffs[0].Note, "differs"))
	}
	return GetHistoryRun(tenantID, id)
}

// UseSourceStockValues sets the moving average of every SKU whose quantity
// agrees but whose value does not to the old system's closing rate, so stock
// starts at the value the old books closed at. Quantities are never changed.
func UseSourceStockValues(tenantID, id, userID string) (map[string]interface{}, error) {
	h, err := loadHistoryRun(tenantID, id)
	if err != nil {
		return nil, err
	}
	if h.status != HistoryMismatch && h.status != HistoryPosted {
		return nil, historyRefusal("history run %s is %s; stock values are taken before it finishes", id, h.status)
	}
	if h.closing == nil {
		return nil, historyRefusal("add the old system's closing figures first")
	}
	schema, err := db.GetTenantSchema(tenantID)
	if err != nil {
		return nil, err
	}
	r, err := newHistoryResolver(tenantID, h.choices)
	if err != nil {
		return nil, err
	}
	tx, err := db.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	changed := 0
	for _, s := range h.closing.Stock {
		sku := r.skuOf(s.Item)
		if sku == "" || s.Qty <= 0 {
			continue
		}
		var q float64
		if err := tx.QueryRow(fmt.Sprintf(`SELECT COALESCE(SUM((data->>'qty')::numeric), 0)::float8 FROM %s.documents WHERE doctype = 'StockLedgerEntry'
			AND deleted_at IS NULL AND data->>'item_id' = $1 AND created_at < ($2::text)::date + 1`, schema), sku, h.cutover).Scan(&q); err != nil {
			return nil, err
		}
		if q != s.Qty {
			continue
		}
		if _, _, err := lockItemCostTx(tx, schema, sku); err != nil {
			return nil, err
		}
		rate := int64(math.Round(float64(s.Value) / s.Qty))
		if err := writeItemCostTx(tx, schema, sku, rate, 0, 0); err != nil {
			return nil, err
		}
		changed++
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	LogAuditEvent(tenantID, userID, "MIGRATION_HISTORY_STOCK_VALUES", "SUCCESS", fmt.Sprintf("History run %s: %d SKU rate(s) set to the old system's closing value", id, changed))
	if _, err := historyTieOut(tenantID, h, ""); err != nil {
		return nil, err
	}
	return GetHistoryRun(tenantID, id)
}

// carryHistoryBills makes each bill still open at cut-over a bill to settle
// here, as the 340.10 opening does - without a posting: its amount is already
// in the party's ledger from the history. A bill is made by a sales or
// purchase document (or a New Ref), and settled by allocations against it.
func carryHistoryBills(tenantID, schema string, h *historyRun, r *historyResolver) (string, error) {
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT data::text FROM %s.documents WHERE doctype = $1 AND data->>'run' = $2 ORDER BY data->>'date', id`, schema),
		MigratedVoucherDoctype, h.id)
	if err != nil {
		return "", err
	}
	type bill struct {
		kind, party, ref, date string
		amount                 int64
	}
	bills := map[string]*bill{}
	var order []string
	for rows.Next() {
		var raw string
		if rows.Scan(&raw) != nil {
			continue
		}
		var d struct {
			Number string `json:"number"`
			Date   string `json:"date"`
			Class  string `json:"class"`
			Lines  []struct {
				Ledger string        `json:"ledger"`
				Debit  float64       `json:"debit"`
				Credit float64       `json:"credit"`
				Bills  []HistoryBill `json:"bills"`
			} `json:"lines"`
		}
		if json.Unmarshal([]byte(raw), &d) != nil {
			continue
		}
		for _, l := range d.Lines {
			kind, party := r.partyOf(l.Ledger)
			if kind == "" {
				continue
			}
			amt := RupeesToPaise(l.Debit) - RupeesToPaise(l.Credit)
			mine := l.Bills
			if len(mine) == 0 {
				if d.Class != vcSales && d.Class != vcPurchase {
					continue // on account
				}
				mine = []HistoryBill{{Ref: d.Number, Kind: "new", Amount: amt}}
			}
			for _, b := range mine {
				if b.Kind != "new" && b.Kind != "against" {
					continue
				}
				k := kind + "|" + party + "|" + masterNameKey(b.Ref)
				if bills[k] == nil {
					bills[k] = &bill{kind: kind, party: party, ref: b.Ref, date: d.Date}
					order = append(order, k)
				}
				bills[k].amount += b.Amount
			}
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	rows.Close()
	tx, err := db.DB.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	ar, ap := 0, 0
	var arTotal, apTotal int64
	for _, k := range order {
		b := bills[k]
		open := b.amount
		doctype, idTag := "SalesInvoice", "AR"
		if b.kind == "vendor" {
			open, doctype, idTag = -b.amount, "VendorInvoice", "AP"
		}
		if open <= 0 {
			continue
		}
		var id string
		if b.kind == "vendor" {
			ap++
			apTotal += open
			id = fmt.Sprintf("%s-%s-%d", h.id, idTag, ap)
		} else {
			ar++
			arTotal += open
			id = fmt.Sprintf("%s-%s-%d", h.id, idTag, ar)
		}
		rupees := PaiseToRupees(open)
		payload := map[string]interface{}{"invoice_number": b.ref, "invoice_date": b.date, "due_date": b.date,
			"opening_balance": true, "source": "Migration history", "migration_run": h.id}
		status := "Approved"
		if b.kind == "vendor" {
			status = "Matched"
			payload["vendor"], payload["invoice_amount"], payload["gst_amount"] = b.party, rupees, 0.0
			payload["payment_basis_paise"] = map[string]interface{}{groupControlAccount(tenantID, controlKinds[1], map[string]interface{}{"vendor": b.party}): float64(open)}
			payload["payment_basis_exact"] = true
		} else {
			payload["customer"], payload["total_amount"], payload["outstanding_amount"] = b.party, rupees, rupees
		}
		payload["status"] = status
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(fmt.Sprintf(`INSERT INTO %s.documents (id, doctype, data, status, created_by)
			SELECT $1::text, $2::text, $3::text::jsonb, $4::text, 'system'
			WHERE NOT EXISTS (SELECT 1 FROM %s.documents WHERE id = $1::text AND doctype = $2::text)`, schema, schema),
			id, doctype, string(raw), status); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return fmt.Sprintf("%d open customer bill(s) %s, %d open vendor bill(s) %s carried", ar, tallyMoney(arTotal), ap, tallyMoney(apTotal)), nil
}

// lockHistoryPeriods closes every accounting period from the start to the
// cut-over, making a month's period where none covers it. The history's own
// close: the old books were closed there, so the live month's close tasks do
// not apply; the period close log names the run. A period running past the
// cut-over stays open.
func lockHistoryPeriods(tenantID, schema string, h *historyRun, userID string) ([]string, error) {
	start, err := time.Parse("2006-01-02", h.start)
	if err != nil {
		return nil, err
	}
	cut, err := time.Parse("2006-01-02", h.cutover)
	if err != nil {
		return nil, err
	}
	for m := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(cut); m = m.AddDate(0, 1, 0) {
		from, to := m, m.AddDate(0, 1, -1)
		if from.Before(start) {
			from = start
		}
		if to.After(cut) {
			to = cut
		}
		var n int
		if err := db.DB.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s.accounting_periods WHERE start_date <= $2 AND end_date >= $1`, schema),
			from.Format("2006-01-02"), to.Format("2006-01-02")).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			continue
		}
		if _, err := CreateAccountingPeriod(tenantID, m.Format("Jan 2006")+" (history)", from.Format("2006-01-02"), to.Format("2006-01-02"), userID); err != nil {
			return nil, err
		}
	}
	rows, err := db.DB.Query(fmt.Sprintf(`SELECT id::text, period_name, end_date::text, close_round FROM %s.accounting_periods
		WHERE start_date >= $1 AND end_date <= $2 AND status IN ('Open', 'On Hold') ORDER BY start_date`, schema), h.start, h.cutover)
	if err != nil {
		return nil, err
	}
	type period struct {
		id, name, end string
		round         int
	}
	var ps []period
	for rows.Next() {
		var p period
		if rows.Scan(&p.id, &p.name, &p.end, &p.round) == nil {
			ps = append(ps, p)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var locked []string
	who := usernameForUserID(schema, userID)
	for _, p := range ps {
		tx, err := db.DB.Begin()
		if err != nil {
			return locked, err
		}
		res, err := tx.Exec(fmt.Sprintf(`UPDATE %s.accounting_periods SET status = 'Closed', closed_by = $1, closed_at = CURRENT_TIMESTAMP, reopen_area = NULL
			WHERE id::text = $2 AND status IN ('Open', 'On Hold')`, schema), userID, p.id)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 1 {
				if err = writePeriodCloseSnapshot(tx, schema, p.id, p.round, p.end); err == nil {
					err = writePeriodCloseLog(tx, schema, p.id, p.round, "CLOSED", "", who,
						fmt.Sprintf("closed by history migration %s after its tie-out at %s", h.id, h.cutover))
				}
			}
		}
		if err == nil {
			err = tx.Commit()
		}
		tx.Rollback()
		if err != nil {
			return locked, err
		}
		locked = append(locked, p.name)
	}
	LogAuditEvent(tenantID, userID, "MIGRATION_HISTORY_LOCK", "SUCCESS", fmt.Sprintf("History run %s tied out at %s; %d period(s) locked", h.id, h.cutover, len(locked)))
	return locked, nil
}

// checkCutHistoryTieOut is the cutover pack's history line (moved here from
// 419.5: masters carry no money total, a history run does). It passes once the
// run is Done - every ledger and SKU agreed at the cut-over and the periods
// are locked - stays open while the run is checked, posting or differs, and is
// out of scope when no history was loaded (the opening at cut-over is the start).
func checkCutHistoryTieOut(c *goLiveCtx) lineResult {
	const src = "Migration history · tie-out at cut-over"
	rows, err := goLiveQuery(c, `SELECT data - 'file_b64', COALESCE(data->>'status', '') FROM %s.documents
		WHERE doctype = 'ImportJob' AND data->>'doctype_name' = $1 AND COALESCE(data->>'status', '') <> $2 AND deleted_at IS NULL
		ORDER BY created_at DESC`, MigrationHistoryKind, HistoryDiscarded)
	if err != nil {
		return errLine(src, err)
	}
	if len(rows) == 0 {
		return notApplicable(src, "No history was loaded.")
	}
	var run struct {
		Start   string `json:"start_date"`
		Cutover string `json:"cutover_date"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(rows[0].data, &run)
	if rows[0].status == HistoryDone {
		return pass(src, "History %s to %s: %s.", run.Start, run.Cutover, run.Message)
	}
	return fail(src, "History %s to %s is %s: %s. Finish it on Migration history.", run.Start, run.Cutover, rows[0].status, run.Message)
}
